package draw

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/pdf"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Formats a sheet can be written in.
func Formats() []string { return []string{"svg", "pdf", "dxf"} }

// Write writes the sheet. SVG and PDF show the same primitives; DXF keeps the building in mm at 1:1.
func (s *Sheet) Write(out io.Writer, format string) error {
	switch format {
	case "svg":
		return s.svg(out)
	case "pdf":
		return PDF(out, s)
	case "dxf":
		return s.dxf(out)
	}
	return fault.New(fault.Usage, format, "no such format; known: %s", strings.Join(Formats(), ", "))
}

// stratum is one of the two canvases of a sheet with the way from its places to the paper.
type stratum struct {
	*Canvas
	origin p2
}

func (s *stratum) to(p p2) p2 { return s.origin.Add(1/s.Scale, p) }

// strata are the building and, on top of it, the paper.
func (s *Sheet) strata() []stratum { return []stratum{{s.Drawing, s.Origin}, {s.Paper, p2{}}} }

// thousandths writes a number with up to three decimals. Processors differ in the last bits of a sum of products;
// rounding twice keeps that from deciding about a value half way between two thousandths.
func thousandths(value float64) string {
	text := strconv.FormatFloat(plane.Round(value, 6), 'f', 3, 64)
	text = strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
	if text == "-0" {
		return "0"
	}
	return text
}

func escaped(text string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(text)) // a strings.Builder never fails
	return out.String()
}

func (s *Sheet) svg(out io.Writer) error {
	n := thousandths
	w := &svgWriter{height: s.Height}
	w.printf(`<svg xmlns="http://www.w3.org/2000/svg" width="%smm" height="%smm" viewBox="0 0 %[1]s %[2]s">`+"\n",
		n(s.Width), n(s.Height))
	w.printf("<title>%s</title>\n<style>", escaped(s.Title))
	for i, name := range []string{regularName, boldName} {
		w.printf("@font-face{font-family:'%s';src:url(data:font/ttf;base64,%s)}", name,
			base64.StdEncoding.EncodeToString(faces()[i].Data()))
	}
	w.printf("text{font-family:'%s','Arial Narrow',sans-serif}.b{font-family:'%s','Arial Narrow',sans-serif}</style>\n",
		regularName, boldName)
	w.printf(`<rect width="%s" height="%s" fill="#ffffff"/>`+"\n", n(s.Width), n(s.Height))
	for i, x := range s.strata() {
		w.stratum = x
		w.printf(`<g fill="none" stroke-linecap="round" stroke-linejoin="round"`)
		if i == 0 {
			w.printf(` data-scale="%s" data-origin="%s %s"`, n(x.Scale), n(s.Origin[0]), n(s.Height-s.Origin[1]))
		}
		w.printf(">\n")
		layer := ""
		for _, item := range x.Flat() {
			if l := item.Look().Layer; l != layer {
				if layer != "" {
					w.printf("</g>\n")
				}
				w.printf("<g data-layer=\"%s\">\n", escaped(l))
				layer = l
			}
			w.item(item)
		}
		if layer != "" {
			w.printf("</g>\n")
		}
		w.printf("</g>\n")
	}
	w.printf("</svg>\n")
	_, err := io.WriteString(out, w.String())
	return err
}

type svgWriter struct {
	strings.Builder
	stratum stratum
	height  float64
}

func (w *svgWriter) printf(format string, values ...any) { fmt.Fprintf(w, format, values...) }

// at is a place on the sheet with y down.
func (w *svgWriter) at(p p2) string {
	q := w.stratum.to(p)
	return thousandths(q[0]) + " " + thousandths(w.height-q[1])
}

func (w *svgWriter) path(points []p2, closed bool) string {
	var out strings.Builder
	for i, p := range points {
		if i == 0 {
			out.WriteByte('M')
		} else {
			out.WriteByte('L')
		}
		out.WriteString(w.at(p))
	}
	if closed {
		out.WriteByte('Z')
	}
	return out.String()
}

func (w *svgWriter) item(item Item) {
	n, k := thousandths, w.stratum.Scale
	style := item.Look()
	stroke := fmt.Sprintf(` stroke="%s" stroke-width="%s"`, style.Color, n(penWidth(style, k)))
	if style.Dash != "" {
		var parts []string
		for _, d := range dashes[style.Dash] {
			parts = append(parts, n(d))
		}
		stroke += fmt.Sprintf(` stroke-dasharray="%s"`, strings.Join(parts, " "))
	}
	filled := func(color string) string {
		if color == "" {
			return ""
		}
		return fmt.Sprintf(` fill="%s"`, color)
	}
	mark := ""
	if style.ID != "" {
		mark = fmt.Sprintf(` data-id="%s"`, escaped(style.ID))
	}
	switch x := item.(type) {
	case Path:
		if !x.Stroke {
			stroke = ""
		}
		w.printf("<path d=\"%s\"%s%s%s/>\n", w.path(x.Points, x.Closed), filled(x.Fill), stroke, mark)
	case Arc:
		r := n(x.Radius / k)
		if x.Full() {
			c := w.stratum.to(x.Center)
			w.printf("<circle cx=\"%s\" cy=\"%s\" r=\"%s\"%s%s%s/>\n", n(c[0]), n(w.height-c[1]), r, filled(x.Fill), stroke, mark)
			return
		}
		points, large := x.points(), 0
		if settled(x.End-x.Start) > 180 {
			large = 1
		}
		w.printf("<path d=\"M%sA%s %s 0 %d 0 %s\"%s%s%s/>\n", w.at(points[0]), r, r, large, w.at(points[len(points)-1]),
			filled(x.Fill), stroke, mark)
	case Text:
		at := w.stratum.to(x.Origin())
		turn, bold := "", ""
		if x.Angle > 1e-6 || x.Angle < -1e-6 {
			turn = fmt.Sprintf(` transform="rotate(%s %s)"`, n(-x.Angle), w.at(x.Origin()))
		}
		if x.Bold {
			bold = ` class="b"`
		}
		w.printf("<text x=\"%s\" y=\"%s\" font-size=\"%s\"%s%s fill=\"%s\"%s>%s</text>\n", n(at[0]), n(w.height-at[1]),
			n(x.Height/k/capHeight), turn, bold, style.Color, mark, escaped(x.Value))
	case Hatch:
		if x.Fill != "" {
			d := ""
			for _, a := range x.Areas {
				for _, r := range a {
					d += w.path(r, true)
				}
			}
			w.printf("<path d=\"%s\" fill=\"%s\" fill-rule=\"evenodd\"%s/>\n", d, x.Fill, mark)
		}
		if len(x.Lines) > 0 {
			w.printf(`<path d="`)
			for _, l := range x.Lines {
				w.printf("%s", w.path(l, false))
			}
			w.printf("\"%s data-hatch=\"%s\"%s/>\n", stroke, escaped(x.Pattern), mark)
		}
	}
}

// PDF writes sheets as the pages of one document.
func PDF(out io.Writer, sheets ...*Sheet) error {
	f := faces()
	plot := pdf.NewPlot(f[0], f[1])
	plot.Creator = "nosquare"
	if len(sheets) > 0 {
		plot.Title = sheets[0].Title
	}
	for _, s := range sheets {
		page := plot.AddSheet(s.Width*points, s.Height*points)
		for _, x := range s.strata() {
			for _, item := range x.Flat() {
				plotItem(plot, page, &x, item)
			}
		}
	}
	return plot.Write(out)
}

const points = 72 / 25.4 // per mm

func rgb(color string) uint32 {
	value, _ := strconv.ParseUint(strings.TrimPrefix(color, "#"), 16, 32)
	return uint32(value)
}

func pdfColor(color string) *pdf.Color {
	if color == "" {
		return nil
	}
	v := rgb(color)
	return &pdf.Color{R: float64(v>>16&255) / 255, G: float64(v>>8&255) / 255, B: float64(v&255) / 255}
}

func plotItem(plot *pdf.Plot, page *pdf.Sheet, s *stratum, item Item) {
	place := func(p p2) pdf.Point {
		q := s.to(p)
		return pdf.Point{X: q[0] * points, Y: q[1] * points}
	}
	path := func(line []p2, closed bool) pdf.Path {
		result := pdf.Path{Points: make([]pdf.Point, len(line)), Closed: closed}
		for i, p := range line {
			result.Points[i] = place(p)
		}
		return result
	}
	style := item.Look()
	pen := &pdf.Pen{Width: penWidth(style, s.Scale) * points, Color: *pdfColor(style.Color)}
	for _, d := range dashes[style.Dash] {
		pen.Dash = append(pen.Dash, d*points)
	}
	switch x := item.(type) {
	case Path:
		if !x.Stroke {
			pen = nil
		}
		page.Draw([]pdf.Path{path(x.Points, x.Closed)}, pen, pdfColor(x.Fill))
	case Arc:
		page.Draw([]pdf.Path{path(x.points(), x.Full())}, pen, pdfColor(x.Fill))
	case Text:
		face := 0
		if x.Bold {
			face = 1
		}
		plot.Text(page, place(x.Origin()), x.Angle, x.Value, face, x.Height/s.Scale/capHeight*points, *pdfColor(style.Color))
	case Hatch:
		var outlines, lines []pdf.Path
		for _, a := range x.Areas {
			for _, r := range a {
				outlines = append(outlines, path(r, true))
			}
		}
		for _, l := range x.Lines {
			lines = append(lines, path(l, false))
		}
		if x.Fill != "" {
			page.Draw(outlines, nil, pdfColor(x.Fill))
		}
		if len(lines) > 0 {
			page.Draw(lines, pen, nil)
		}
	}
}
