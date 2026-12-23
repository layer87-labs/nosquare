// Package draw makes scaled drawings of a building from its geometry: floor plans, sections, elevations, a site
// sketch, sheets of single rooms, services and structure plans, as SVG, PDF and DXF.
//
// Views draw in millimetres of the building, y up, on a Canvas that knows its scale. Everything that belongs to the
// paper (text height, tick length, distance of a dimension line) is given in millimetres on paper and converted with
// Canvas.mm.
package draw

import (
	"embed"
	"math"
	"sync"

	"github.com/layer87-labs/nosquare/internal/pdf"
	"github.com/layer87-labs/nosquare/internal/plane"
)

type (
	p2    = plane.P2
	p3    = plane.P3
	ring  = plane.Ring
	line  = plane.Line
	area  = plane.Area
	shape = plane.Shape
)

const (
	regularName = "BarlowSemiCondensed-Regular"
	boldName    = "BarlowSemiCondensed-Medium"
	capHeight   = 0.7 // of the em; text heights on drawings are heights of capitals
)

//go:embed fonts/*.ttf fonts/OFL.txt
var fontFiles embed.FS

// faces are the regular and the bold font.
var faces = sync.OnceValue(func() [2]*pdf.Face {
	var result [2]*pdf.Face
	for i, name := range []string{regularName, boldName} {
		data, err := fontFiles.ReadFile("fonts/" + name + ".ttf")
		if err == nil {
			result[i], err = pdf.LoadFace(name, data)
		}
		if err != nil {
			panic("embedded font " + name + ": " + err.Error()) // a build defect, caught by every test
		}
	}
	return result
})

// textWidth is the width of a text with capitals of the given height.
func textWidth(value string, height float64, bold bool) float64 {
	face := faces()[0]
	if bold {
		face = faces()[1]
	}
	return face.Width(value) * height / capHeight
}

// pens are line widths in mm on paper by scale. Convention of DIN 1356-1:1995 (line groups), source textbook.
var pens = map[int]map[string]float64{
	50:  {"cut": 0.70, "visible": 0.35, "thin": 0.25, "dim": 0.18, "hatch": 0.13},
	100: {"cut": 0.50, "visible": 0.25, "thin": 0.18, "dim": 0.18, "hatch": 0.13},
	200: {"cut": 0.35, "visible": 0.18, "thin": 0.13, "dim": 0.13, "hatch": 0.09},
}

func penWidth(s Style, scale float64) float64 {
	switch {
	case scale <= 50:
		return pens[50][s.Pen]
	case scale <= 100:
		return pens[100][s.Pen]
	}
	return pens[200][s.Pen]
}

// dashNames keeps the order of the line types in a DXF file.
var dashNames = []string{"above", "hidden", "axis", "section", "undetermined"}

var dashes = map[string][]float64{
	"above":        {2.0, 1.0}, // lies above the cut plane
	"hidden":       {1.2, 0.8},
	"axis":         {6.0, 1.0, 0.8, 1.0},
	"section":      {8.0, 1.5, 1.0, 1.5},
	"undetermined": {0.8, 0.8},
}

const (
	black = "#000000"
	white = "#ffffff"
)

// Style says on which layer something lies and how its lines look. ID names the object it belongs to.
type Style struct {
	Layer, Pen, Dash, Color, ID string
}

// ink is a black style.
func ink(layer, pen string) Style { return Style{Layer: layer, Pen: pen, Color: black} }

func (s Style) dashed(dash string) Style { s.Dash = dash; return s }
func (s Style) of(id string) Style       { s.ID = id; return s }
func (s Style) in(color string) Style    { s.Color = color; return s }

// Item is anything on a canvas.
type Item interface {
	Look() Style
	moved(by p2) Item
	each(func(p2)) // the points that decide how far it reaches
}

// Path is a line or an area with straight sides.
type Path struct {
	Points []p2
	Style  Style
	Closed bool
	Fill   string // colour, empty for none
	Stroke bool
}

// Arc runs counter-clockwise, angles in degrees; 0 to 360 is a full circle.
type Arc struct {
	Center             p2
	Radius, Start, End float64
	Style              Style
	Fill               string
}

// Full reports whether the arc is a circle.
func (a Arc) Full() bool { return a.End-a.Start >= 360 }

func (a Arc) points() []p2 {
	n := max(2, int(math.Ceil(settled((a.End-a.Start)/5))))
	result := make([]p2, n+1)
	for i := range result {
		sin, cos := sincos(a.Start + (a.End-a.Start)*float64(i)/float64(n))
		result[i] = p2{a.Center[0] + a.Radius*cos, a.Center[1] + a.Radius*sin}
	}
	return result
}

// Align says where the anchor of a text is, along it.
type Align int

const (
	Center Align = iota
	Left
	Right
)

// Text is one line. At is its anchor: the middle of the capitals, or a point on the base line.
type Text struct {
	At     p2
	Value  string
	Height float64 // of the capitals, building mm
	Style  Style
	Angle  float64
	Align  Align
	Base   bool // At lies on the base line
	Bold   bool
}

func (t Text) width() float64 { return textWidth(t.Value, t.Height, t.Bold) }

// Origin is the left end of the base line.
func (t Text) Origin() p2 {
	along, up := 0.0, 0.0
	switch t.Align {
	case Center:
		along = -t.width() / 2
	case Right:
		along = -t.width()
	}
	if !t.Base {
		up = -t.Height / 2
	}
	sin, cos := sincos(t.Angle)
	return p2{t.At[0] + along*cos - up*sin, t.At[1] + along*sin + up*cos}
}

// box is the space a text needs, counter-clockwise.
func (t Text) box(margin float64) ring {
	at, width := t.Origin(), t.width()
	sin, cos := sincos(t.Angle)
	low, high := -t.Height*0.25-margin, t.Height+margin
	corner := func(a, b float64) p2 { return p2{at[0] + a*cos - b*sin, at[1] + a*sin + b*cos} }
	return ring{corner(-margin, low), corner(width+margin, low), corner(width+margin, high), corner(-margin, high)}
}

// wide is the place of a text with some space in front of it and behind it.
func (t Text) wide(gap float64) ring {
	b := t.box(0)
	u := plane.Unit(b[0], b[1])
	return ring{b[0].Add(-gap, u), b[1].Add(gap, u), b[2].Add(gap, u), b[3].Add(-gap, u)}
}

// halo is a white area behind the text; it ends just below the base line, so that a dimension line stays whole.
func (t Text) halo() Path {
	slim := t
	slim.Height *= 0.9
	return Path{Points: slim.box(t.Height * 0.1), Style: t.Style, Closed: true, Fill: white}
}

// Hatch is a filled or hatched area. Lines are ready to draw; a CAD export uses the pattern instead.
type Hatch struct {
	Areas   []area
	Pattern string
	Lines   []line
	Style   Style
	Fill    string
}

// Dimension is one dimension. P and Q are the measured points, Base a point on the dimension line, Angle its
// direction. Marks and Label are what a drawing shows.
type Dimension struct {
	P, Q, Base p2
	Angle      float64
	Marks      []Path
	Label      Text
	Style      Style
	Step       float64 // mm to which the text is rounded
}

func (x Path) Look() Style      { return x.Style }
func (x Arc) Look() Style       { return x.Style }
func (x Text) Look() Style      { return x.Style }
func (x Hatch) Look() Style     { return x.Style }
func (x Dimension) Look() Style { return x.Style }

func movedAll(points []p2, by p2) []p2 {
	result := make([]p2, len(points))
	for i, p := range points {
		result[i] = p.Add(1, by)
	}
	return result
}

func (x Path) moved(by p2) Item { x.Points = movedAll(x.Points, by); return x }
func (x Arc) moved(by p2) Item  { x.Center = x.Center.Add(1, by); return x }
func (x Text) moved(by p2) Item { x.At = x.At.Add(1, by); return x }

func (x Hatch) moved(by p2) Item {
	areas, lines := x.Areas, x.Lines
	x.Areas, x.Lines = make([]area, len(areas)), make([]line, len(lines))
	for i, a := range areas {
		x.Areas[i] = a.Moved(by)
	}
	for i, l := range lines {
		x.Lines[i] = movedAll(l, by)
	}
	return x
}

func (x Dimension) moved(by p2) Item {
	x.P, x.Q, x.Base = x.P.Add(1, by), x.Q.Add(1, by), x.Base.Add(1, by)
	marks := x.Marks
	x.Marks = make([]Path, len(marks))
	for i, m := range marks {
		m.Points = movedAll(m.Points, by)
		x.Marks[i] = m
	}
	x.Label.At = x.Label.At.Add(1, by)
	return x
}

func all(points []p2, do func(p2)) {
	for _, p := range points {
		do(p)
	}
}

func (x Path) each(do func(p2)) { all(x.Points, do) }
func (x Arc) each(do func(p2))  { all(x.points(), do) }
func (x Text) each(do func(p2)) { all(x.box(0), do) }

func (x Hatch) each(do func(p2)) {
	for _, a := range x.Areas {
		all(a[0], do)
	}
}

func (x Dimension) each(do func(p2)) {
	for _, m := range x.Marks {
		m.each(do)
	}
	x.Label.each(do)
}

func sincos(degrees float64) (sin, cos float64) { return math.Sincos(degrees * math.Pi / 180) }

// angleOf is the direction of a vector in degrees.
func angleOf(u p2) float64 { return math.Atan2(u[1], u[0]) * 180 / math.Pi }

// remainder is never negative.
func remainder(a, b float64) float64 {
	r := math.Mod(a, b)
	if r < 0 {
		r += b
	}
	return r
}

// upright is the same direction, readable from below or from the right; walls a little out of square read like
// square ones.
func upright(angle float64) float64 {
	angle = remainder(angle+180, 360) - 180
	switch {
	case angle > 95:
		return angle - 180
	case angle <= -85:
		return angle + 180
	}
	return angle
}

// Canvas collects the items of a view.
type Canvas struct {
	Scale   float64
	Numbers Numbers
	Items   []Item
	claims  []claim
	texts   []ring // boxes of what is written
}

func newCanvas(scale float64, numbers Numbers) *Canvas {
	return &Canvas{Scale: scale, Numbers: numbers}
}

func (c *Canvas) mm(paper float64) float64 { return paper * c.Scale }

// textHeight is the standard height of dimensions, paper mm.
func (c *Canvas) textHeight() float64 {
	switch {
	case c.Scale <= 50:
		return 2.5
	case c.Scale <= 100:
		return 2.0
	}
	return 1.8
}

func (c *Canvas) add(x Item) { c.Items = append(c.Items, x) }

func (c *Canvas) line(style Style, points ...p2) {
	if len(points) > 1 {
		c.add(Path{Points: points, Style: style, Stroke: true})
	}
}

// ring draws a closed line, filled when a colour is given.
func (c *Canvas) ring(style Style, fill string, points ...p2) {
	if len(points) > 1 {
		c.add(Path{Points: points, Style: style, Closed: true, Fill: fill, Stroke: true})
	}
}

func (c *Canvas) lines(lines []line, style Style) {
	for _, l := range lines {
		if l.Closed() {
			c.ring(style, "", l[:len(l)-1]...)
		} else {
			c.line(style, l...)
		}
	}
}

// outline draws the outer and inner edges of areas.
func (c *Canvas) outline(s shape, style Style) {
	for _, a := range s.Areas() {
		for _, r := range a {
			c.ring(style, "", r...)
		}
	}
}

func (c *Canvas) arc(center p2, radius, start, end float64, style Style, fill string) {
	for end <= start {
		end += 360
	}
	c.add(Arc{center, radius, start, end, style, fill})
}

func (c *Canvas) circle(center p2, radius float64, style Style, fill string) {
	c.arc(center, radius, 0, 360, style, fill)
}

func (c *Canvas) fill(s shape, color, layer string) {
	if areas := solidAreas(s); len(areas) > 0 {
		c.add(Hatch{Areas: areas, Pattern: "SOLID", Style: ink(layer, "visible"), Fill: color})
	}
}

func (c *Canvas) hatch(s shape, pattern, layer, id string) {
	areas := solidAreas(s)
	if len(areas) == 0 {
		return
	}
	c.add(Hatch{
		Areas: areas, Pattern: pattern, Lines: hatchLines(areas, pattern, c.Scale),
		Style: ink(layer, "hatch").of(id), Fill: patterns[pattern].background,
	})
}

// letter returns a text with a height in mm on paper; 0 is the standard height.
func (c *Canvas) letter(at p2, value string, height float64, style Style) Text {
	if height == 0 {
		height = c.textHeight()
	}
	return Text{At: at, Value: value, Height: c.mm(height), Style: style}
}

// text writes and marks the place as used.
func (c *Canvas) text(t Text) {
	c.add(t)
	c.takeText(t)
}

func (c *Canvas) takeText(t Text) {
	c.takeRing(t.box(0), 3, 1)
	c.texts = append(c.texts, t.box(0))
}

func (c *Canvas) paste(other *Canvas, by p2) {
	for _, x := range other.Items {
		c.add(x.moved(by))
	}
}

// bounds is how far the items reach.
func (c *Canvas) bounds() (low, high p2) {
	low, high = p2{math.Inf(1), math.Inf(1)}, p2{math.Inf(-1), math.Inf(-1)}
	for _, x := range c.Items {
		x.each(func(p p2) {
			for i := range p {
				low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
			}
		})
	}
	return low, high
}

// Flat returns all items with dimensions taken apart. Texts of dimensions inside rooms come last: no line runs
// through them.
func (c *Canvas) Flat() []Item {
	var result, last []Item
	for _, x := range c.Items {
		d, ok := x.(Dimension)
		if !ok {
			result = append(result, x)
			continue
		}
		for _, m := range d.Marks {
			result = append(result, m)
		}
		if d.Style.Layer == "A-DIMS-INSIDE" {
			last = append(last, d.Label.halo(), d.Label)
		} else {
			result = append(result, d.Label)
		}
	}
	return append(result, last...)
}
