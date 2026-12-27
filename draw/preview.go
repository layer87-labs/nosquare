package draw

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
)

// Size of one picture in Previews.
const (
	previewWidth  = 400.0
	previewHeight = 300.0
	previewMargin = 12.0
	previewBytes  = 200_000 // a drawing with more lines than that is left out, with a word: nobody would see them
)

// Previews is one SVG with a small picture of the first drawing of every type, one below the other. There is an empty
// place where a building has no such drawing, and a sentence where a drawing has too many lines for a small picture.
// Otherwise only lines and areas are in it: no text, no dimensions and no hatches, so nothing somebody has written gets
// into a page with it. Panics are those that cost a picture, for the log.
func (m *Model) Previews(ctx context.Context, types ...string) (picture []byte, defects []*fault.Panic, err error) {
	defer fault.Recover(&err)
	var out strings.Builder
	defects = slices.Clone(m.Defects())
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g" fill="none" stroke-linecap="round" stroke-linejoin="round">`,
		previewWidth, previewHeight*float64(len(types)))
	for i, kind := range types {
		fork, top := m.fork(ctx), float64(i)*previewHeight
		work, err := fork.jobs(Request{Types: []string{kind}})
		if fault.CodeOf(err) == fault.Empty {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		var picture string
		failed := cmp.Or(work[0].lost, fork.kit.Try(func() {
			if work[0].lost != nil {
				return
			}
			var d *drawing
			if d, err = work[0].draw(fork); err != nil || fork.kit.Err() != nil {
				return
			}
			if picture = d.canvas.preview(top); len(picture) > previewBytes {
				picture = m.instead("too_fine", top)
			}
		}))
		if broken := fork.kit.Err(); broken != nil {
			return nil, nil, broken
		}
		defects = append(defects, fork.kit.Defects...)
		if failed != nil { // the document says why
			picture = m.instead("no_picture", top)
		} else if err != nil {
			return nil, nil, err
		}
		out.WriteString(picture)
	}
	out.WriteString("</svg>")
	return []byte(out.String()), defects, ctx.Err()
}

// instead says in the middle of a place why there is no picture, in letters that can be read where it is 140 px wide.
func (m *Model) instead(word string, top float64) string {
	const size = 34.0
	rows := wrap(m.t.word[word], previewWidth-8*previewMargin, size*0.72) // the height of capitals
	var out strings.Builder
	fmt.Fprintf(&out, `<text font-family="Helvetica, Arial, sans-serif" font-size="%g" text-anchor="middle" fill="#404040">`, size)
	for i, row := range rows {
		y := top + previewHeight/2 + (float64(i)-float64(len(rows)-1)/2)*size*1.25 + size*0.35
		fmt.Fprintf(&out, `<tspan x="%g" y="%.1f">%s</tspan>`, previewWidth/2, y, escaped(row))
	}
	out.WriteString("</text>")
	return out.String()
}

func (c *Canvas) preview(top float64) string {
	small := Canvas{Scale: c.Scale}
	for _, item := range c.Items {
		switch item.(type) {
		case Path, Arc:
			if layer := item.Look().Layer; !strings.Contains(layer, "TEXT") && layer != "A-SECTION-MARK" && layer != "A-LEVELS" {
				small.Items = append(small.Items, item)
			}
		}
	}
	low, high := small.bounds()
	if math.IsInf(low[0], 0) {
		return ""
	}
	wide, tall := max(high[0]-low[0], 1), max(high[1]-low[1], 1)
	scale := min((previewWidth-2*previewMargin)/wide, (previewHeight-2*previewMargin)/tall)
	left, bottom := (previewWidth-wide*scale)/2, top+(previewHeight+tall*scale)/2
	var out strings.Builder
	for _, item := range small.Items {
		var points []p2
		closed, fill, stroke := false, "", true
		switch x := item.(type) {
		case Path:
			points, closed, fill, stroke = x.Points, x.Closed, x.Fill, x.Stroke
		case Arc:
			points, closed, fill = x.points(), x.Full(), x.Fill
		}
		style := item.Look()
		var path strings.Builder
		last := ""
		for _, p := range points {
			at := fmt.Sprintf("%.1f %.1f", left+(p[0]-low[0])*scale, bottom-(p[1]-low[1])*scale)
			if at == last { // too small to be seen
				continue
			}
			if last == "" {
				path.WriteByte('M')
			} else {
				path.WriteByte('L')
			}
			path.WriteString(at)
			last = at
		}
		if strings.Count(path.String(), "L") == 0 {
			continue
		}
		if closed {
			path.WriteByte('Z')
		}
		fmt.Fprintf(&out, `<path d="%s"`, path.String())
		if fill != "" {
			fmt.Fprintf(&out, ` fill="%s"`, escaped(fill))
		}
		if stroke {
			fmt.Fprintf(&out, ` stroke="%s" stroke-width="%.1f"`, escaped(style.Color), 0.4+2*penWidth(style, c.Scale))
		}
		if style.Dash != "" {
			out.WriteString(` stroke-dasharray="4 3"`)
		}
		out.WriteString("/>")
	}
	return out.String()
}
