package draw

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// standing is what sections and elevations share: a canvas in (s, z), level marks and terrain.
type standing struct {
	*Canvas
	m       *Model
	frame   frame
	ground  *float64
	toCome  bool     // a planned surface is drawn
	planned []string // names of what is drawn outside and only planned
	hung    bool     // the ground lies deeper than the walls that are recorded
}

func (m *Model) newStanding(f frame, scale float64) standing {
	s := standing{Canvas: newCanvas(scale, m.numbers), m: m, frame: f}
	if g := m.g.Building.Ground; g != nil {
		s.ground = g.Value
	}
	return s
}

// extent is the outline of the building in its main directions: a rectangle, counter-clockwise from the lower left.
func (m *Model) extent() [4]p2 {
	u := m.mainDirection()
	v := plane.Left(u)
	low, high := p2{math.Inf(1), math.Inf(1)}, p2{math.Inf(-1), math.Inf(-1)}
	reach := func(p p2) {
		for i, t := range []float64{p.Dot(u), p.Dot(v)} {
			low[i], high[i] = min(low[i], t), max(high[i], t)
		}
	}
	for _, s := range m.g.Storeys {
		for _, o := range m.outlines(s) {
			for _, a := range o.Areas() {
				all(a[0], reach)
			}
		}
	}
	if math.IsInf(low[0], 1) {
		reach(m.g.Building.Box[0].Plan())
		reach(m.g.Building.Box[1].Plan())
	}
	var result [4]p2
	for i, at := range [4]p2{low, {high[0], low[1]}, high, {low[0], high[1]}} {
		result[i] = p2{}.Add(at[0], u).Add(at[1], v)
	}
	return result
}

// ridge is the highest level edge of a sloping roof.
func (m *Model) ridge() (side, bool) { return m.ridgeOf(m.roofs) }

func (m *Model) ridgeOf(roofs []*geometry.Roof) (side, bool) {
	var best side
	highest := math.Inf(-1)
	for _, r := range roofs {
		if m.glass(r.Type) {
			continue
		}
		for _, x := range r.Planes {
			if x.Pitch < 3 {
				continue
			}
			for i, p := range x.Ring {
				q := x.Ring[(i+1)%len(x.Ring)]
				if math.Abs(p[2]-q[2]) < 100 && plane.Dist(p.Plan(), q.Plan()) > 1000 && min(p[2], q[2]) > highest {
					highest, best = min(p[2], q[2]), side{p.Plan(), q.Plan()}
				}
			}
		}
	}
	return best, !math.IsInf(highest, -1)
}

// symbolLine is a line of an opening symbol at its depth.
type symbolLine struct {
	p, q  p2 // s, z
	plane plane.Plane
	id    string
}

// panels are windows and doors as flat pieces inside the wall, and their opening symbols.
func (v *standing) panels(near float64) (pieces []piece, symbols []symbolLine) {
	m, f := v.m, v.frame
	for _, o := range m.openings {
		kind, w := m.symbol(o.Type), m.wall[o.Wall]
		if kind != "core:window" && kind != "core:door" {
			continue
		}
		across := 0.5
		if outer(o) {
			across = m.glazing(w)
		}
		var quad [4]p3
		for i := range quad {
			quad[i] = between(o.QuadInside[i], o.QuadOutside[i], across)
		}
		width, height := plane.Dist3(quad[0], quad[1]), plane.Dist3(quad[1], quad[2])
		if width < 100 || height < 100 {
			continue
		}
		if math.Abs(plane.Unit(quad[0].Plan(), quad[1].Plan()).Dot(f.look)) > 0.98 { // seen from the edge
			continue
		}
		on := func(x, z, forward float64) p3 { // a little towards the viewer
			p := between(between(quad[0], quad[1], x), between(quad[3], quad[2], x), z)
			return p.Plan().Add(-forward, f.look).At(p[2])
		}
		found := m.flatFaces(quad[:], f, near, "frame", o.ID)
		if len(found) == 0 {
			continue
		}
		pieces = append(pieces, found...)
		tag, usual, foot := "glass", "fixed", 1.0
		if kind == "core:door" {
			tag, usual, foot = "leaf", "leaf", 0
		}
		for _, x := range panesOf(o) {
			glass := []p3{on(x[0], x[1], 10), on(x[2], x[1], 10), on(x[2], x[3], 10), on(x[0], x[3], 10)}
			pieces = append(pieces, m.flatFaces(glass, f, near, "glass", o.ID)...)
		}
		for _, s := range sashesOf(o, usual, nil) {
			fz := min(0.2, 70/height)
			x0, x1 := pane(s, min(0.2, 70/width))
			z0, z1 := fz*foot, 1-fz
			glass := []p3{on(x0, z0, 8), on(x1, z0, 8), on(x1, z1, 8), on(x0, z1, 8)}
			pieces = append(pieces, m.flatFaces(glass, f, near, tag, o.ID)...)
			for _, l := range swings(s, x0, x1, z0, z1) {
				for i := 1; i < len(l); i++ {
					p, q := on(l[i-1][0], l[i-1][1], 12), on(l[i][0], l[i][1], 12)
					a, b := p2{f.s(p.Plan()), p[2]}, p2{f.s(q.Plan()), q[2]}
					slope, depth := 0.0, f.depth(p.Plan())
					if math.Abs(b[0]-a[0]) > 1 {
						slope = (f.depth(q.Plan()) - depth) / (b[0] - a[0])
					}
					symbols = append(symbols, symbolLine{a, b, plane.Plane{A: slope, C: depth - slope*a[0]}, o.ID})
				}
			}
		}
	}
	return pieces, symbols
}

// swings are the lines that show how a sash opens; they meet at the hinges.
func swings(s building.Sash, x0, x1, z0, z1 float64) []line {
	var result []line
	if (s.Kind == "turn" || s.Kind == "tilt_turn") && s.Hinge != nil {
		hinge, free := x0, x1
		if *s.Hinge != 0 {
			hinge, free = x1, x0
		}
		result = append(result, line{{free, z0}, {hinge, (z0 + z1) / 2}, {free, z1}})
	}
	if s.Kind == "tilt" || s.Kind == "tilt_turn" {
		result = append(result, line{{x0, z0}, {(x0 + x1) / 2, z1}, {x1, z0}})
	}
	return result
}

func between(p, q p3, f float64) p3 {
	for i := range p {
		p[i] += (q[i] - p[i]) * f
	}
	return p
}

func roofSolid(x geometry.RoofPlane) geometry.Solid {
	return geometry.Solid{Bottom: x.Underside, Top: x.Ring}
}

// roofGuessed says whether the outer side of a roof is only drawn: it was given from inside, and nobody knows how thick it
// is. A level is a number that people build by, so there is none then for its ridge and eaves.
func roofGuessed(r *geometry.Roof) bool {
	return slices.ContainsFunc(r.Planes, func(p geometry.RoofPlane) bool { return !r.OutsideKnown(&p) })
}

func (m *Model) roofName(r *geometry.Roof) string { return cmp.Or(m.name(r.Named), m.typeName(r.Type)) }

// roofNotes say why levels are missing, and which level roof may not be level.
func (m *Model) roofNotes() []string {
	var notes []string
	for _, r := range m.roofs {
		if roofGuessed(r) {
			notes = append(notes, m.t.fill("roof_guessed", "name", m.roofName(r)))
		}
		if r.FallUnknown {
			notes = append(notes, m.t.fill("roof_fall_unknown", "name", m.roofName(r)))
		}
	}
	slices.Sort(notes)
	return slices.Compact(notes)
}

// roofBand is one layer of a roof as a solid.
type roofBand struct {
	layer *geometry.WallLayer
	solid geometry.Solid
}

// roofBands divides a plane into its layers, from inside to outside: none when a thickness that counts is not known,
// or when they do not fit into the thickness that was recorded for the whole.
func roofBands(x geometry.RoofPlane) []roofBand {
	if _, contradicts := x.Contradicts(); contradicts {
		return nil
	}
	var result []roofBand
	sum := 0.0
	for i := range x.Layers {
		l := &x.Layers[i]
		if !l.Counts() {
			continue
		}
		if l.Thickness.Value == nil {
			return nil
		}
		if *l.Thickness.Value > 0 {
			sum += *l.Thickness.Value
			result = append(result, roofBand{layer: l})
		}
	}
	at := 0.0
	level := func(part float64) []p3 { // where the eaves is cut, every layer ends at the cut
		var ring []p3
		for i, q := range x.Ring {
			ring = append(ring, between(x.Underside[i], q, part))
		}
		return ring
	}
	for i := range result {
		end := at + *result[i].layer.Thickness.Value
		result[i].solid = geometry.Solid{Bottom: level(at / sum), Top: level(end / sum)}
		at = end
	}
	return result
}

// mainRoofLayer stands for a roof when its layers are too thin to draw.
func mainRoofLayer(layers []roofBand) *geometry.WallLayer {
	return slices.MaxFunc(layers, func(a, b roofBand) int {
		return compare(*a.layer.Thickness.Value, *b.layer.Thickness.Value)
	}).layer
}

// roofMaterial is what fills most of a layer: between rafters and battens, whose places are not recorded, the material
// there; empty when nobody knows it.
func roofMaterial(l *geometry.WallLayer) string {
	switch {
	case !l.Ribs():
		return l.Material
	case l.Between != nil:
		return *l.Between
	}
	return ""
}

func (m *Model) roofPattern(l *geometry.WallLayer) string {
	material := roofMaterial(l)
	switch {
	case material == "":
		return "unknown"
	case m.g.Materials[material].Category == "air":
		return "air"
	}
	return m.pattern(material, l.Function)
}

// roofHole is what a roof window takes out of a roof, at right angles to it.
func roofHole(x geometry.RoofPlane, hole []p3) geometry.Solid {
	fit, thick := plane.Fit(x.Ring), 0.0
	for i := range min(len(x.Ring), len(x.Underside)) {
		thick = max(thick, x.Ring[i][2]-x.Underside[i][2])
	}
	const beyond = 60 // mm on both sides
	slant := math.Hypot(1, fit.Gradient())
	out := p3{-fit.A / slant, -fit.B / slant, 1 / slant}
	var s geometry.Solid
	for _, p := range hole {
		low, high := p, p
		for k := range 3 {
			low[k] -= out[k] * (thick/slant + beyond)
			high[k] += out[k] * beyond
		}
		s.Bottom, s.Top = append(s.Bottom, low), append(s.Top, high)
	}
	return s
}

// surfaces are all faces that can be seen from a distance on; inside is false for an elevation.
func (v *standing) surfaces(near float64, inside bool) ([]face, []symbolLine) {
	m := v.m
	var found []piece
	add := func(solids []geometry.Solid, tag, id string) {
		for _, s := range solids {
			found = append(found, m.facesOf(s, v.frame, near, tag, id)...)
		}
	}
	for _, w := range m.walls {
		m.kit.At(w.ID)
		if inside || w.External {
			tag := cmp.Or(m.g.Types[w.Type].Appearance, "opaque")
			if tag == "opaque" {
				tag = "wall"
			}
			add(w.Solids, tag, w.ID)
		}
	}
	for _, e := range m.elements {
		m.kit.At(e.ID)
		switch {
		case e.On != nil: // the pane; what holds it is hidden in the roof
			for _, s := range e.Solids {
				found = append(found, m.flatFaces(s.Top, v.frame, near, "roof window", e.ID)...)
			}
		case e.Type != "core:ceiling_void":
			add(e.Solids, m.tagOf(e), e.ID)
		}
	}
	for _, r := range m.roofs {
		m.kit.At(r.ID)
		tag := "roof"
		if m.g.Types[r.Type].Group == "opening" || m.glass(r.Type) { // flush with the roof, but not a part of it
			tag = "roof window"
		}
		for _, x := range r.Planes {
			add([]geometry.Solid{roofSolid(x)}, tag, r.ID)
			if inside { // seen from the room
				for _, h := range x.Holes {
					found = append(found, m.flatFaces(roofHole(x, h).Bottom, v.frame, near, "roof window", r.ID)...)
				}
			}
		}
	}
	for _, g := range m.drainage() {
		m.kit.At(g.ID)
		add(g.Body(), "gutter", g.ID)
	}
	for _, f := range m.solar() {
		m.kit.At(f.ID)
		tag := "solar"
		if f.State == building.Planned {
			tag = "solar planned"
		}
		for _, x := range f.Panels { // the side that is seen is enough
			found = append(found, m.flatFaces(x.Solid.Top, v.frame, near, tag, f.ID)...)
		}
	}
	slab := "wall"
	if inside {
		slab = "slab"
	}
	for _, s := range m.slabs {
		m.kit.At(s.ID)
		add(s.Solids, slab, s.ID)
	}
	if inside {
		for _, s := range m.built() {
			m.kit.At(s.ID)
			add(s.Solids, "stair", s.ID)
		}
	}
	extra, symbols := v.panels(near)
	return m.merge(append(found, extra...)), symbols
}

type levelName struct {
	z    float64
	name string
}

// levelMark is a triangle that stands on a short line with the value above it, to the right of s.
func (v *standing) levelMark(s, z float64, value string) {
	style, r := ink("A-LEVELS", "thin"), v.mm(1.6)
	width := textWidth(value, v.mm(v.textHeight()), false)
	v.line(ink("A-LEVELS", "dim"), p2{s, z}, p2{s + width + v.mm(7), z})
	x := s + v.mm(3)
	v.ring(style, white, p2{x, z}, p2{x - r*0.9, z + r*1.3}, p2{x + r*0.9, z + r*1.3})
	text := v.letter(p2{x + v.mm(2.4), z + v.mm(0.8)}, value, 0, style)
	text.Align, text.Base = Left, true
	if v.m.around { // the ground may rise behind it
		v.add(text.halo())
	}
	v.text(text)
}

// levelMarks stand one above the other; one without space below the last mark stands further out, below its line.
func (v *standing) levelMarks(s float64, marks []levelName) {
	marks = slices.Clone(marks)
	slices.SortStableFunc(marks, func(a, b levelName) int {
		return cmp.Or(compare(b.z, a.z), cmp.Compare(b.name, a.name))
	})
	place := 0.0
	for i, x := range marks {
		if i > 0 && marks[i-1].z-x.z < v.mm(v.textHeight()+1.4) {
			place++
		} else {
			place = 0
		}
		shift := v.mm(26) * place
		if shift > 0 {
			v.line(ink("A-LEVELS", "dim"), p2{s, x.z}, p2{s + shift, x.z})
		}
		v.levelMark(s+shift, x.z, strings.TrimSpace(x.name+" "+v.Numbers.level(x.z, 10)))
	}
}

// terrain is the ground outside the building with a strip of earth below it.
func (v *standing) terrain(s0, s1 float64, building shape) {
	if v.ground == nil {
		return
	}
	z, depth := *v.ground, v.mm(4)
	_, free := line{{s0, z}, {s1, z}}.Split(v.m.kit.Grow(building, 1).Areas())
	for _, l := range free {
		a, b := l[0][0], l[len(l)-1][0]
		v.hatch(plane.Polygon(rectangle(a, z-depth, b, z)), "earth", "A-TERRAIN", "")
		v.line(ink("A-TERRAIN", "cut"), p2{a, z}, p2{b, z})
	}
}

// heights are the levels worth a mark.
func (v *standing) heights(raw bool) []levelName {
	m, word := v.m, v.m.t.word
	var marks []levelName
	for _, s := range m.g.Storeys {
		marks = append(marks, levelName{value(s.Elevation), word["floor_level"]})
	}
	for _, s := range m.g.Storeys {
		if z, ok := m.rawLevel(s); ok && raw {
			marks = append(marks, levelName{z, word["raw_level"]})
		}
	}
	if v.ground != nil {
		marks = append(marks, levelName{*v.ground, word["terrain"]})
	}
	top, eaves := math.Inf(-1), math.Inf(1)
	roofs := slices.DeleteFunc(slices.Clone(m.roofs), roofGuessed)
	for _, r := range roofs {
		if m.glass(r.Type) {
			continue
		}
		for _, x := range r.Planes {
			for _, p := range x.Ring {
				top = max(top, p[2])
				if x.Pitch >= 3 {
					eaves = min(eaves, p[2])
				}
			}
		}
	}
	if !math.IsInf(top, -1) {
		name := word["roof_edge"]
		if _, ok := m.ridgeOf(roofs); ok {
			name = word["ridge"]
		}
		marks = append(marks, levelName{top, name})
	}
	if !math.IsInf(eaves, 1) {
		marks = append(marks, levelName{eaves, word["eaves"]})
	}
	return marks
}

// verticalChain measures heights beside the drawing; the extension lines start at x.
func (v *standing) verticalChain(x float64, places []float64, at float64) {
	v.chain(rowAlong(p2{x, 0}, p2{0, 1}, places, p2{at, 0}, 10))
}

// levels sorts heights, each once.
func levels(values []float64) []float64 {
	for i, z := range values {
		values[i] = plane.R1(z)
	}
	slices.Sort(values)
	return slices.Compact(values)
}
