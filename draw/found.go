package draw

import (
	"cmp"
	"math"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
)

// Found lines in a floor plan: magenta, broken where the height or the way on is not known, grey for what is said to be
// dead. The label says which line it is, so that the to-do list and the record can be looked up.
const (
	foundColor = "#c2187a"
	deadColor  = "#808080"
)

// foundLines draws the cables and pipes that somebody came across on this storey.
func (p *plan) foundLines() {
	word := p.m.t.word
	for _, f := range p.m.g.Found {
		style := Style{Layer: "A-FOUND", Pen: "visible", Color: foundColor, ID: f.ID}
		if f.Live == "dead" {
			style = style.in(deadColor).dashed("hidden")
		}
		on := func(x *geometry.FoundPoint) bool { return x.Storey == p.id }
		var first *p2
		var heights []string
		for i, x := range f.Points {
			if !on(x) {
				continue
			}
			at := p2{x.P[0], x.P[1]}
			if first == nil {
				first = &at
			}
			p.circle(at, p.mm(0.7), style, "")
			if x.HeightKnown {
				heights = append(heights, p.Numbers.decimal((x.P[2]-p.zero)/1000, 2))
			} else {
				heights = append(heights, "?")
			}
			if i+1 < len(f.Points) && on(f.Points[i+1]) {
				line := style
				if !x.Joined || !x.HeightKnown || !f.Points[i+1].HeightKnown {
					line = line.dashed("undetermined")
				}
				p.line(line, at, p2{f.Points[i+1].P[0], f.Points[i+1].P[1]})
			}
		}
		if first == nil {
			continue
		}
		// the way on, where the direction is known; else the label says it
		stub := func(end, from int) {
			a, b := f.Points[end], f.Points[from]
			dx, dy := a.P[0]-b.P[0], a.P[1]-b.P[1]
			if length := math.Hypot(dx, dy); on(a) && length > 1 {
				tip := p2{a.P[0] + dx/length*350, a.P[1] + dy/length*350}
				p.line(style.dashed("undetermined"), p2{a.P[0], a.P[1]}, tip)
				p.text(p.letter(tip, "?", 3, style))
			}
		}
		if n := len(f.Points); n > 1 && f.OpenStart {
			stub(0, 1)
		}
		if n := len(f.Points); n > 1 && f.OpenEnd {
			stub(n-1, n-2)
		}
		parts := []string{word["found"] + " " + strconv.Itoa(f.Number), strings.TrimSpace(f.Look + " " + f.Size),
			"h " + strings.Join(heights, " / ") + " m"}
		if f.Live == "dead" {
			parts = append(parts, strings.ReplaceAll(word["found_dead"], "{who}", cmp.Or(f.By, word["found_nobody"])))
		}
		if f.OpenStart || f.OpenEnd {
			parts = append(parts, word["found_on"])
		}
		var label []string
		for _, part := range parts {
			if part != "" {
				label = append(label, part)
			}
		}
		text := strings.Join(label, " · ")
		var spots []spot
		for _, d := range []float64{3, -3, 7, -7, 11, -11} {
			spots = append(spots, spot{at: p2{first[0], first[1] + p.mm(d)}, value: text})
		}
		p.place(spots, lettering{style: style, mask: true, apart: true})
	}
}

// lostLines is the note about the found lines of a storey whose place is not known.
func (m *Model) lostLines(storey string) []string {
	var lines []string
	for _, f := range m.g.FoundUnplaced {
		if f.Storey == storey {
			lines = append(lines, m.t.word["found"]+" "+strconv.Itoa(f.Number)+" ("+f.RoomName+")")
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return []string{m.t.fill("found_lost", "lines", strings.Join(lines, ", "))}
}
