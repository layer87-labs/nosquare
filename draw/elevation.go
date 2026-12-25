package draw

import (
	"math"
	"slices"
	"strconv"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// view is one side of the building.
type view struct {
	name, key string
	frame     frame
}

// views are the four sides of the building. Without a direction of north they have numbers.
func (m *Model) views() []view {
	keys := []string{"north", "north-east", "east", "south-east", "south", "south-west", "west", "north-west"}
	u := m.mainDirection()
	v := plane.Left(u)
	var result []view
	for i, corner := range m.extent() {
		look := [4]p2{v, {-u[0], -u[1]}, {-v[0], -v[1]}, u}[i]
		number := strconv.Itoa(i + 1)
		x := view{m.t.word["elevation"] + " " + number, number, frame{corner, look}}
		if north := m.g.Building.North; north != nil {
			facing := angleOf(p2{-look[0], -look[1]})
			turn := int(even(remainder(*north-facing, 360)/45)) % 8 // clockwise from north
			x.name, x.key = m.t.facing[turn], keys[turn]
		}
		result = append(result, x)
	}
	return result
}

// nothingStands reports whether there is nothing yet that could be seen from outside, as long as no room has a place.
func (m *Model) nothingStands() bool {
	return len(m.walls)+len(m.slabs)+len(m.roofs) == 0 &&
		!slices.ContainsFunc(m.elements, func(e *geometry.Element) bool { return len(e.Solids) > 0 })
}

func (v *standing) drawElevation() {
	const storeyJoint = 60 // mm; storeys set back by the thickness of plaster are one facade
	faces, symbols := v.surfaces(math.Inf(-1), false)
	s := v.m.newScene(faces, shape{}, storeyJoint)
	lines := map[string][]line{}
	for _, x := range s.edges() {
		l := x.line
		if v.ground != nil {
			if l = above(l, *v.ground); l == nil {
				continue
			}
		}
		pen := "visible"
		switch s.faces[x.face].tag {
		case "glass", "leaf":
			pen = "dim"
		case "frame":
			pen = "thin"
		case "roof window", "solar", "solar planned":
			pen = s.faces[x.face].tag
		}
		lines[pen] = append(lines[pen], l)
	}
	lines["visible"] = append(lines["visible"], s.crossings(isElement, "roof")...)
	v.lines(dedupe(lines["dim"]), ink("A-GLAZING", "dim"))
	v.lines(dedupe(lines["thin"]), ink("A-OPENING", "thin"))
	v.lines(dedupe(lines["roof window"]), ink("A-ROOF-WINDOW", "thin"))
	v.lines(dedupe(lines["solar"]), ink("A-SOLAR", "thin"))
	v.lines(dedupe(lines["solar planned"]), ink("A-SOLAR", "thin").dashed(plannedDash))
	v.lines(v.m.thinOut(dedupe(lines["visible"]), v.mm(0.9)), ink("A-FACADE", "visible"))
	for _, x := range symbols {
		v.lines(s.visible(x.p, x.q, x.plane, -1), ink("A-GLAZING-SYMBOL", "hatch").dashed("hidden").of(x.id))
	}
	low, high := v.bounds()
	if low[0] > high[0] { // everything lies below the ground, as in a house of which only the cellar is known
		for _, p := range v.m.extent() {
			low[0], high[0] = min(low[0], v.frame.s(p)), max(high[0], v.frame.s(p))
		}
	}
	if v.m.around {
		first := len(v.Items)
		v.surroundings(-50, v.m.silhouette(faces), shape{}, false)
		v.under(first)
	} else {
		v.terrain(low[0]-v.mm(7), high[0]+v.mm(7), shape{})
	}
	marks := v.heights(false)
	v.levelMarks(high[0]+v.mm(8), marks)
	var places []float64
	for _, x := range marks {
		if x.name != v.m.t.word["floor_level"] {
			places = append(places, x.z)
		}
	}
	if places = levels(places); len(places) > 1 {
		v.verticalChain(low[0]-v.mm(8), places, low[0]-v.mm(18))
	}
}

// silhouette is everything that faces cover.
func (m *Model) silhouette(faces []face) shape {
	outlines := make([]shape, len(faces))
	for i, x := range faces {
		outlines[i] = x.outline.Shape()
	}
	return m.kit.Union(outlines...)
}

// above is the part of a straight line over a height.
func above(l line, z float64) line {
	p, q := l[0], l[1]
	if p[1] <= z && q[1] <= z && p[1] != q[1] || max(p[1], q[1]) < z {
		return nil
	}
	at := func() p2 { return p.Add((z-p[1])/(q[1]-p[1]), q.Sub(p)) }
	switch {
	case p[1] < z:
		return line{at(), q}
	case q[1] < z:
		return line{p, at()}
	}
	return l
}

func (m *Model) elevationDrawing(x view, scale float64) *drawing {
	v := m.newStanding(x.frame, scale)
	v.drawElevation()
	d := &drawing{
		canvas: v.Canvas, title: x.name, name: "elevation-" + x.key, storeys: m.storeyIDs(),
		blocks: []*Canvas{m.keyPlan(nil, &x.frame.look, "")},
	}
	if v.ground == nil {
		d.notes = []string{m.t.word["terrain_unknown"]}
	}
	d.notes = append(append(d.notes, m.roofNotes()...), m.notShown()...)
	return d
}

// keyPlan is a small outline of the building that shows where a view is taken from.
func (m *Model) keyPlan(section *Marker, look *p2, room string) *Canvas {
	const height = 40.0
	c := newCanvas(1, m.numbers)
	c.write(3, -4.5, m.t.word["key_plan"], 2.5, bold)
	defer func() { c.ring(sheetInk, "", rectangle(0, -height, blockWidth, 0)...) }()
	var outlines []shape
	for _, s := range m.g.Storeys {
		outlines = append(outlines, m.outlines(s)...)
	}
	whole := m.kit.Union(outlines...)
	if whole.Empty() {
		return c
	}
	low, high := whole.Bounds()
	k, centre, middle := max((high[0]-low[0])/60, (high[1]-low[1])/18), plane.Mid(low, high), p2{90, -21}
	to := func(points []p2) []p2 {
		result := make([]p2, len(points))
		for i, p := range points {
			result[i] = middle.Add(1/k, p.Sub(centre))
		}
		return result
	}
	reach := math.Inf(1)
	for _, a := range whole.Areas() {
		c.ring(sheetInk, "", to(a[0])...)
		for _, p := range a[0] {
			if look != nil {
				reach = min(reach, p.Sub(centre).Dot(*look)/k)
			}
		}
	}
	if room != "" {
		c.ring(sheetInk, "#8c8c8c", to(m.room[room].Polygon)...)
	}
	heavy := ink("A-SHEET", "visible")
	arrow := func(p, d p2) {
		tip, side := p.Add(5, d), plane.Left(d)
		c.line(heavy, p, tip)
		c.ring(heavy, black, tip, tip.Add(-2, d).Add(0.9, side), tip.Add(-2, d).Add(-0.9, side))
	}
	if section != nil {
		ends := to([]p2{section.P, section.Q})
		c.line(heavy.dashed("section"), ends...)
		arrow(ends[0], section.Look)
		arrow(ends[1], section.Look)
	}
	if look != nil {
		arrow(middle.Add(reach-7, *look), *look)
	}
	return c
}
