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
	profile := v.uneven(faces)
	seen := v.aboveGround(profile)
	lines := map[string][]line{}
	for _, x := range s.edges() {
		parts := seen(x.line)
		if len(parts) == 0 {
			continue
		}
		pen := "visible"
		switch s.faces[x.face].tag {
		case "glass", "leaf":
			pen = "dim"
		case "frame":
			pen = "thin"
		case "roof window", "solar", "solar planned":
			pen = s.faces[x.face].tag
		default:
			if isTimber(s.faces[x.face].tag) {
				pen = "timber"
			}
		}
		lines[pen] = append(lines[pen], parts...)
	}
	lines["visible"] = append(lines["visible"], s.crossings(isElement, "roof")...)
	v.lines(dedupe(lines["dim"]), ink("A-GLAZING", "dim"))
	v.lines(dedupe(lines["thin"]), ink("A-OPENING", "thin"))
	v.lines(dedupe(lines["roof window"]), ink("A-ROOF-WINDOW", "thin"))
	v.lines(dedupe(lines["solar"]), ink("A-SOLAR", "thin"))
	v.lines(dedupe(lines["solar planned"]), ink("A-SOLAR", "thin").dashed(plannedDash))
	// Of two lines as long as each other that are too close together, the one of the timber stays.
	visible := append(dedupe(lines["timber"]), dedupe(lines["visible"])...)
	v.lines(v.m.thinOut(visible, v.mm(0.9)), ink("A-FACADE", "visible"))
	for _, x := range symbols {
		v.lines(s.visible(x.p, x.q, x.plane, -1), ink("A-GLAZING-SYMBOL", "hatch").dashed("hidden").of(x.id))
	}
	v.plinth(faces, profile)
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
	if len(profile) > 0 { // one height would be wrong: the ground at both ends of the house
		marks = v.groundMarks(marks, profile[0][0][1], profile[len(profile)-1][1][1])
	}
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

// groundMarks puts the height of the ground at both ends of the house in place of the one for the building.
func (v *standing) groundMarks(marks []levelName, left, right float64) []levelName {
	name := v.m.t.word["terrain"]
	marks = slices.DeleteFunc(marks, func(x levelName) bool { return x.name == name })
	ends := levels([]float64{left, right})
	if ends[len(ends)-1]-ends[0] < unevenFrom {
		ends = ends[:1]
	}
	for _, z := range ends {
		marks = append(marks, levelName{z, name})
	}
	return marks
}

// unevenFrom is how much the ground along a side of the house has to differ from the one height recorded for it before the
// facade ends at the ground as it was measured, mm.
const unevenFrom = 100

// uneven is the ground in front of the facade from its left to its right end, nil where one height tells enough.
func (v *standing) uneven(faces []face) []line {
	if !v.m.around || len(faces) == 0 || !v.m.g.Site.Terrain.AtHouse {
		return nil
	}
	from, to := math.Inf(1), math.Inf(-1)
	for _, x := range faces {
		if x.tag == "wall" {
			low, high := x.outline.Bounds()
			from, to = min(from, low[0]), max(to, high[0])
		}
	}
	var found []line
	differs := v.ground == nil
	for _, l := range v.profile(-50) {
		a, b := l[0], l[1]
		if b[0]-a[0] < 1 || b[0] <= from || a[0] >= to {
			continue
		}
		at := func(s float64) p2 { return p2{s, a[1] + (b[1]-a[1])*(s-a[0])/(b[0]-a[0])} }
		l = line{at(max(a[0], from)), at(min(b[0], to))}
		for _, p := range l {
			differs = differs || math.Abs(p[1]-*v.ground) > unevenFrom
		}
		found = append(found, l)
	}
	if !differs {
		return nil
	}
	return found
}

// aboveGround cuts lines of the facade at the ground in front of it.
func (v *standing) aboveGround(profile []line) func(line) []line {
	if len(profile) == 0 {
		return func(l line) []line {
			if v.ground != nil {
				if l = above(l, *v.ground); l == nil {
					return nil
				}
			}
			return []line{l}
		}
	}
	const deep = 1e5
	var earth []area
	for i, l := range profile {
		a, b := l[0], l[1]
		if i == 0 {
			a = p2{a[0] - 1000, a[1]}
		}
		if i == len(profile)-1 {
			b = p2{b[0] + 1000, b[1]}
		}
		earth = append(earth, plane.Polygon(ring{{a[0], -deep}, {b[0], -deep}, b, a}).Areas()...)
	}
	return func(l line) []line {
		_, free := l.Split(earth)
		return free
	}
}

// plinth goes on from the lower end of the facade down to the ground where that lies deeper. Nobody has recorded what the
// wall looks like there, so its edges are dashed.
func (v *standing) plinth(faces []face, profile []line) {
	if len(profile) == 0 {
		return
	}
	style := ink("A-FACADE", "thin")
	style.Dash = "undetermined"
	for _, end := range []p2{profile[0][0], profile[len(profile)-1][1]} {
		bottom := math.Inf(1)
		for _, x := range faces {
			if x.tag != "wall" {
				continue
			}
			for _, r := range x.outline {
				for _, p := range r {
					if math.Abs(p[0]-end[0]) < 100 {
						bottom = min(bottom, p[1])
					}
				}
			}
		}
		if !math.IsInf(bottom, 1) && bottom-end[1] > 10 {
			v.line(style, p2{end[0], bottom}, end)
			v.hung = true
		}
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
	if v.hung {
		d.notes = append(d.notes, m.t.word["plinth_note"])
	}
	d.notes = append(d.notes, v.m.plannedNote(v.planned, 5)...)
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
