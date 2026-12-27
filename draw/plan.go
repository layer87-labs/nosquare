package draw

import (
	"cmp"
	"slices"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	cutHeight   = 1000 // mm above the finished floor of the storey
	highestSill = 1800 // openings that begin higher are drawn dashed
)

// framing is left to the structure plans.
var framing = map[string]bool{
	"core:rafter": true, "core:purlin": true, "core:collar_tie": true, "core:wall_plate": true, "core:trimmer": true,
	"core:ring_beam": true, "core:lintel": true, "core:upstand_beam": true, "core:brace": true,
}

// Marker is where a section runs: from P to Q, seen in the direction Look.
type Marker struct {
	Letter     string
	P, Q, Look p2
}

// plan is a floor plan: a horizontal cut 1.0 m above the finished floor, looking down.
type plan struct {
	*Canvas
	m       *Model
	id      string
	storey  *geometry.Storey
	base    bool // a pale background for services: no hatching, no dimensions
	markers []Marker
	clip    shape // limits walls to an area and leaves out the outer dimensions, for a single room
	color   string

	zero, z  float64
	high     map[string]shape // openings where the cut jumps up
	solid    shape            // everything cut
	solids   []area
	used     usedPatterns
	later    []laterText // labels that give way to dimensions
	doors    map[side][]float64
	outside  []*facade
	axisList []namedAxis
}

type laterText struct {
	spots []spot
	style Style
}

func (m *Model) newPlan(storey string, scale float64) *plan {
	p := &plan{
		Canvas: newCanvas(scale, m.numbers), m: m, id: storey, storey: m.storey[storey], zero: m.elevation(storey),
		color: black, used: usedPatterns{}, doors: map[side][]float64{},
	}
	p.z = p.zero + cutHeight
	return p
}

func (m *Model) newBase(storey string, scale float64) *plan {
	p := m.newPlan(storey, scale)
	p.base, p.color = true, "#8c8c8c"
	return p
}

func (p *plan) style(layer, pen, dash, id string) Style {
	return Style{Layer: layer, Pen: pen, Dash: dash, Color: p.color, ID: id}
}

func (p *plan) draw() *plan {
	p.building()
	p.heightLines()
	p.roofBelow()
	if !p.base {
		if p.clip.Empty() {
			p.outerDimensions()
		}
		p.openingLabels()
		p.innerDimensions()
		for _, x := range p.later {
			p.place(x.spots, lettering{style: x.style, mask: true, apart: true})
		}
	}
	p.stamps()
	if !p.base {
		p.sectionMarks()
		p.foundLines()
	}
	return p
}

// building draws everything but texts and dimensions.
func (p *plan) building() {
	p.highOpenings()
	p.walls()
	p.elements()
	p.drawStairs()
	p.stepsInside()
	p.floors()
	p.drawOpenings()
	p.fixtures()
	p.downpipes()
	if p.m.furniture && !p.base {
		p.furniture()
	}
}

const highestFurniture = 2300 // mm above the floor; what hangs higher is not in the way

// furniture draws free objects as seen from above, in thin lines: a part hides what lies below it.
func (p *plan) furniture() {
	m, k := p.m, p.m.kit
	for _, e := range m.elements {
		if e.Object == "" || len(e.Solids) > 0 || e.Direction == (p2{}) || !slices.Contains(e.Storeys, p.id) {
			continue
		}
		k.At(e.ID)
		solids := slices.DeleteFunc(m.g.ObjectSolids(e), func(s geometry.Solid) bool {
			low, _ := heights(s)
			return low >= p.zero+highestFurniture
		})
		slices.SortStableFunc(solids, func(a, b geometry.Solid) int {
			_, x := heights(a)
			_, y := heights(b)
			return compare(y, x)
		})
		hidden := p.solid
		for _, s := range solids {
			foot := k.Union(m.inner(s.Bottom), m.inner(s.Top))
			p.outline(k.Difference(foot, hidden).Simplify(0.5), p.style("A-FURNITURE", "dim", "", e.ID))
			hidden = k.Union(hidden, k.Offset(foot, 1))
		}
		p.take(m.footOf(solids), 0.3, 0.1)
	}
}

// highOpenings finds windows whose sill lies above the cut: the cut jumps up there, otherwise the plan would show no
// window.
func (p *plan) highOpenings() {
	p.high = map[string]shape{}
	for _, o := range p.m.openingsOn(p.id) {
		if sill := o.QuadInside[0][2]; p.z < sill && sill <= p.zero+highestSill {
			p.high[o.ID] = p.m.inner([]p3{o.QuadInside[0], o.QuadInside[1], o.QuadOutside[1], o.QuadOutside[0]})
		}
	}
}

// hatched identifies a hatch in the legend.
type hatched struct{ pattern, material string }

type insulated struct {
	area      shape
	direction p2
}

func carries(w *geometry.Wall) bool {
	return w.External || len(w.Layers) == 0 ||
		slices.ContainsFunc(w.Layers, func(x geometry.WallLayer) bool { return x.Function == "structure" })
}

type partOf struct {
	id   string
	area shape
}

func (p *plan) walls() {
	m, k := p.m, p.m.kit
	var core, light, whole []shape
	var loose, lower []partOf
	layers := map[hatched][]shape{}
	detailed := p.Scale <= 50 && !p.base
	var gaps []shape
	for _, w := range m.wallsOn(p.id) {
		k.At(w.ID)
		// a partition that carries nothing gets thinner lines than a wall that does
		edge := &light
		if carries(w) {
			edge = &core
		}
		var solid []string
		for _, b := range m.layers[w.ID] {
			if b.layer.Function != "plaster" && b.layer.Function != "insulation" {
				solid = append(solid, b.layer.ID)
			}
		}
		gaps = gaps[:0]
		for _, id := range w.Openings {
			if gap, high := p.high[id]; high {
				gaps = append(gaps, k.Offset(gap, 0.5))
			}
		}
		for _, s := range w.Solids {
			pieces := cutLevel(s, p.z)
			if len(pieces) == 0 {
				if _, high := heights(s); high <= p.z+1 {
					foot := m.inner(s.Bottom)
					if !p.clip.Empty() {
						foot = k.Intersection(foot, p.clip)
					}
					lower = append(lower, partOf{w.ID, foot})
				}
				continue
			}
			if !p.clip.Empty() || len(gaps) > 0 {
				rest := k.Union(pieces...)
				if !p.clip.Empty() {
					rest = k.Intersection(rest, p.clip)
				}
				if len(gaps) > 0 {
					rest = k.Difference(rest, k.Union(gaps...))
				}
				pieces = pieces[:0]
				for _, a := range solidAreas(rest) {
					pieces = append(pieces, a.Shape())
				}
			}
			for _, piece := range pieces {
				if !m.stands(w) {
					loose = append(loose, partOf{w.ID, piece})
					continue
				}
				whole = append(whole, piece)
				if !detailed {
					main := m.mainLayer(w)
					*edge = append(*edge, piece)
					key := hatched{m.pattern(main.Material, main.Function), main.Material}
					layers[key] = append(layers[key], piece)
					continue
				}
				for _, x := range m.split(w, piece, s.Role == "junction") {
					key := hatched{m.pattern(x.layer.Material, x.layer.Function), x.layer.Material}
					layers[key] = append(layers[key], x.area)
					if len(solid) == 0 || slices.Contains(solid, x.layer.ID) {
						*edge = append(*edge, x.area)
					}
				}
			}
		}
	}
	grown := make([]shape, 0, len(whole)+len(loose))
	for _, s := range whole {
		grown = append(grown, k.Offset(s, 0.3))
	}
	for _, x := range loose {
		grown = append(grown, k.Offset(x.area, 0.3))
	}
	p.solid = k.Union(grown...)
	p.solids = p.solid.Areas()
	pen := "visible"
	if p.base {
		pen = "thin"
	}
	for _, x := range lower {
		p.outline(k.Difference(x.area, p.solid).Simplify(0.5), p.style("A-WALL-BELOW", pen, "", x.id))
	}
	if p.base {
		p.fill(p.solid, "#d9d9d9", "A-WALL")
		p.outline(p.solid.Simplify(0.5), p.style("A-WALL", "thin", "", ""))
	} else {
		var strips []insulated
		for _, w := range m.wallsOn(p.id) {
			for _, b := range m.layers[w.ID] {
				if detailed && b.layer.Function == "insulation" {
					strips = append(strips, insulated{b.area, along(w)})
				}
			}
		}
		p.hatchLayers(layers, detailed, strips)
		p.outline(k.Difference(m.joined(light), k.Grow(m.joined(core), 1)), p.style("A-WALL", "visible", "", ""))
		p.outline(m.joined(core), p.style("A-WALL", "cut", "", ""))
		if detailed {
			p.outline(m.joined(whole), p.style("A-WALL", "thin", "", ""))
		}
	}
	for i := 0; i < len(loose); { // the solids of one wall follow each other
		wall := i
		var parts []shape
		for ; i < len(loose) && loose[i].id == loose[wall].id; i++ {
			parts = append(parts, loose[i].area)
		}
		p.assumed(m.joined(parts), loose[wall].id)
	}
	p.take(p.solid, 4, 0)
}

// joined is the union of neighbours that touch, without the seams between them.
func (m *Model) joined(parts []shape) shape {
	grown := make([]shape, len(parts))
	for i, s := range parts {
		grown[i] = m.kit.Offset(s, 0.5)
	}
	return m.kit.Offset(m.kit.Union(grown...), -0.5).Simplify(0.3)
}

// thinner reports whether all parts of a shape are thinner than twice a distance.
func (m *Model) thinner(s shape, distance float64) bool {
	return !slices.ContainsFunc(s.Areas(), func(a area) bool { return !m.kit.Grow(a.Shape(), -distance).Empty() })
}

func sortedHatches(layers map[hatched][]shape) []hatched {
	keys := make([]hatched, 0, len(layers))
	for key := range layers {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b hatched) int {
		return cmp.Or(cmp.Compare(a.pattern, b.pattern), cmp.Compare(a.material, b.material))
	})
	return keys
}

// usedPatterns collects the materials per pattern for the legend.
type usedPatterns map[string]map[string]bool

func (u usedPatterns) add(m *Model, pattern, material string) {
	if u[pattern] == nil {
		u[pattern] = map[string]bool{}
	}
	if material != "" && pattern != "unknown" {
		u[pattern][m.materialName(material)] = true
	}
}

func (p *plan) hatchLayers(layers map[hatched][]shape, detailed bool, strips []insulated) {
	k := p.m.kit
	for _, key := range sortedHatches(layers) {
		var parts []shape
		for _, s := range layers[key] {
			for _, a := range solidAreas(s) {
				parts = append(parts, a.Shape())
			}
		}
		if len(parts) == 0 {
			continue
		}
		union := p.m.joined(parts)
		// a layer thinner than half a millimetre on paper is its two edges, nothing fits between them
		thin := detailed && p.m.thinner(union, p.mm(0.25))
		switch {
		case thin:
		case p.Scale >= 200 && key.pattern != "unknown":
			p.hatch(union, "solid", "A-WALL-HATCH", "")
		case key.pattern == "insulation" && len(strips) > 0:
			var lines []line
			rest := union
			for _, s := range strips {
				lines = append(lines, zigzag(s.area.Areas()[0][0], s.direction, k.Intersection(rest, s.area).Areas(), p.Scale)...)
				rest = k.Difference(rest, s.area)
			}
			p.add(Hatch{Areas: union.Areas(), Pattern: key.pattern, Lines: lines, Style: ink("A-WALL-HATCH", "hatch")})
			p.used.add(p.m, key.pattern, key.material)
		default:
			p.hatch(union, key.pattern, "A-WALL-HATCH", "")
			p.used.add(p.m, key.pattern, key.material)
		}
		if detailed {
			p.outline(union, p.style("A-WALL-LAYER", "dim", "", ""))
		}
	}
}

const assumedFill = "#ececec"

// assumed is something cut whose place nobody knows: pale, with a dashed edge.
func (c *Canvas) assumed(s shape, id string) {
	c.fill(s, assumedFill, "A-UNDETERMINED")
	c.outline(s.Simplify(0.5), ink("A-UNDETERMINED", "visible").dashed("undetermined").of(id))
}

func (p *plan) undetermined(s shape, id string) {
	p.outline(s, p.style("A-UNDETERMINED", "visible", "undetermined", id))
	low, high := s.Bounds()
	for _, l := range []line{{low, high}, {{low[0], high[1]}, {high[0], low[1]}}} {
		inside, _ := l.Split(s.Areas())
		p.lines(inside, p.style("A-UNDETERMINED", "dim", "undetermined", id))
	}
}

// footOf is the plan of solids seen from above.
func (m *Model) footOf(solids []geometry.Solid) shape {
	var parts []shape
	for _, s := range solids {
		parts = append(parts, m.inner(s.Bottom), m.inner(s.Top))
	}
	return m.kit.Union(parts...)
}

func (p *plan) elements() {
	m, k := p.m, p.m.kit
	top := p.zero + 10000
	if h := p.storey.Height; h != nil && h.Value != nil {
		top = p.zero + *h.Value
	}
	for _, e := range m.elements {
		if e.Type == "core:ceiling_void" || len(e.Solids) == 0 || e.Steps != nil || framing[e.Type] || slices.Contains(m.gone, e.Storey) {
			continue
		}
		k.At(e.ID)
		low, high := heightsOf(e.Solids)
		if high <= p.zero+1 || low >= top || (!slices.Contains(e.Storeys, p.id) && low < p.zero-500) {
			continue
		}
		var cut []shape
		for _, s := range e.Solids {
			cut = append(cut, cutLevel(s, p.z)...)
		}
		foot := m.footOf(e.Solids)
		if !p.clip.Empty() && m.carries(e) { // on the sheet of a room the joists do not run on through the house
			foot = k.Intersection(foot, p.clip)
		}
		switch {
		case len(cut) > 0:
			p.cutElement(e, m.joined(cut))
			if geometry.Overhead(e.Type) {
				var corners []p2
				for _, s := range e.Solids {
					for _, x := range slices.Concat(s.Bottom, s.Top) {
						corners = append(corners, x.Plan())
					}
				}
				p.outline(k.Difference(plane.Hull(corners...), p.solid), p.style("A-ABOVE", "thin", "above", e.ID))
			}
		case e.Type == "core:post":
		case high <= p.z:
			p.outline(k.Difference(foot, p.solid), p.style("A-ELEMENT-BELOW", "thin", "", e.ID))
			p.take(foot, 0.6, 0)
		case !p.base:
			p.outline(k.Difference(foot, p.solid), p.style("A-ABOVE", "thin", "above", e.ID))
			p.takeLines(p.mm(0.3), 0.15, plane.Outlines(foot.Areas())...)
			if e.Axis != nil && p.Scale <= 100 {
				p.beamLabel(e, low)
			}
		}
	}
}

func (p *plan) cutElement(e *geometry.Element, s shape) {
	lift := p.m.symbol(e.Type) == "core:lift"
	p.fill(s, white, "A-ELEMENT")
	if p.base {
		p.fill(s, "#d9d9d9", "A-ELEMENT")
	} else if !lift {
		stuff := material(e.Props)
		pattern := p.m.pattern(stuff, "")
		if e.Type == "core:chimney" {
			pattern = "masonry"
		}
		if p.Scale < 200 {
			p.hatch(s, pattern, "A-ELEMENT-HATCH", e.ID)
			p.used.add(p.m, pattern, stuff)
		} else {
			p.hatch(s, "solid", "A-ELEMENT-HATCH", e.ID)
		}
	}
	pen, dash := "cut", ""
	if p.m.g.Group(e) == geometry.FixedGroup {
		pen = "visible"
		if e.Guessed("width", "depth") { // thickness and length
			dash = "undetermined"
		}
	}
	if lift {
		p.crossed(s, "A-ELEMENT", e.ID)
	}
	if lift || p.base {
		pen = "thin"
	}
	p.outline(s, p.style("A-ELEMENT", pen, dash, e.ID))
	p.take(s, 4, 0)
}

func (p *plan) beamLabel(e *geometry.Element, low float64) {
	a, b := e.Axis[0].Plan(), e.Axis[1].Plan()
	if a == b {
		return
	}
	if !p.clip.Empty() { // beside what the sheet of the room shows of it
		inside, _ := line{a, b}.Split(p.clip.Areas())
		if len(inside) == 0 {
			return
		}
		a, b = inside[0][0], inside[0][1]
	}
	angle := upright(angleOf(plane.Unit(a, b)))
	floor := p.zero
	if e.Room != nil {
		if r := p.m.room[*e.Room]; r != nil && r.Storey == p.id && shown(r.State) {
			if level, ok := p.m.floorLevel(r); ok {
				floor = level
			}
		}
	}
	width, height, by := e.Size[1], e.Size[2], step(ofElement(e))
	write := p.Numbers.metres
	text := write(width, by) + "/" + write(height, by) + ", " + p.m.t.word["beam_underside"] + " " + write(low-floor, by)
	away := width/2 + p.mm(0.7+p.textHeight()/2)
	var spots []spot
	for _, further := range []float64{0, 1.5, 3} {
		for _, s := range []float64{1, -1} {
			for _, f := range []float64{0.5, 0.3, 0.7, 0.15, 0.85} {
				d := s * (away + further*p.mm(p.textHeight()))
				spots = append(spots, spot{side{a, b}.at(f).Add(d, upOf(angle)), text, angle})
			}
		}
	}
	p.later = append(p.later, laterText{spots, p.style("A-ABOVE-TEXT", "thin", "", e.ID)})
}

// upOf is the direction that is up for a text at an angle.
func upOf(angle float64) p2 {
	sin, cos := sincos(angle)
	return p2{-sin, cos}
}

// crossed marks an opening by its diagonals.
func (p *plan) crossed(s shape, layer, id string) {
	for _, a := range s.Areas() {
		r := plane.RectangleAround(a[0])
		for _, l := range []line{{r[0], r[2]}, {r[1], r[3]}} {
			inside, _ := l.Split([]area{a})
			p.lines(inside, p.style(layer, "dim", "", id))
		}
	}
}

// floors draws the edges of floor openings, voids, and rooms nobody measured.
func (p *plan) floors() {
	m, k := p.m, p.m.kit
	var feet []shape
	for _, s := range m.stairs {
		if p.id == s.From || p.id == s.To {
			feet = append(feet, k.Inner(s.Footprint))
		}
	}
	stairs := k.Union(feet...)
	for _, r := range m.roomsOn(p.id) {
		k.At(r.ID)
		room := k.Inner(r.Polygon)
		if m.knows(r) == unmeasured {
			p.undetermined(k.Difference(room, p.solid), r.ID)
			continue
		}
		if !m.placed(r.Points) {
			p.outline(k.Difference(room, p.solid), p.style("A-UNDETERMINED", "visible", "undetermined", r.ID))
		}
		if r.Floor.Kind == "none" {
			p.crossed(k.Difference(room, p.solid), "A-VOID", r.ID)
			continue
		}
		var facets []shape
		for _, f := range r.Floor.Facets {
			facets = append(facets, k.Offset(m.inner(f), 1))
		}
		hole := k.Difference(room, k.Union(facets...))
		edge := k.Difference(k.Grow(room, 5), k.Grow(room, -5)).Areas()
		for _, a := range k.Offset(k.Grow(hole, -3), 3).Areas() {
			if a.Size() <= 20000 {
				continue
			}
			part := a.Shape()
			for _, l := range plane.Outlines([]area{a}) {
				_, free := l.Split(edge)
				p.lines(free, p.style("A-FLOOR", "visible", "", r.ID))
			}
			if k.Intersection(part, stairs).Area() < a.Size()/3 {
				p.crossed(part, "A-VOID", r.ID)
			}
		}
	}
}

func (p *plan) fixtures() {
	for _, s := range p.m.systems {
		for _, n := range s.Nodes {
			if sanitary[n.Type] && n.Storey == p.id && shown(n.State) {
				p.takeRing(orient(p.footprint(n, p.style("A-SANITARY", "thin", "", n.ID))), 1, 0.3)
			}
		}
	}
}

// orient turns a ring counter-clockwise.
func orient(r ring) ring {
	if r.DoubleArea() < 0 {
		r = slices.Clone(r)
		slices.Reverse(r)
	}
	return r
}

// heightLines are lines of equal clear height below a slope, where 1 m and 2 m are reached.
func (p *plan) heightLines() {
	for _, r := range p.m.roomsOn(p.id) {
		floor, ok := p.m.floorLevel(r)
		if !ok || p.m.knows(r) == unmeasured {
			continue
		}
		for _, h := range []float64{1000, 2000} {
			if r.ClearHeight.Min >= h-20 || r.ClearHeight.Max <= h+20 {
				continue
			}
			var parts []line
			for _, f := range r.Ceiling.Facets {
				parts = append(parts, contour(f, floor+h)...)
			}
			for _, l := range plane.Merge(parts) {
				if l.Length() >= 300 {
					p.heightLine(l.Simplify(2), h, r.ID)
				}
			}
		}
	}
}

func (p *plan) heightLine(l line, h float64, id string) {
	_, free := l.Split(p.solids)
	p.lines(free, p.style("A-ABOVE", "thin", "above", id))
	if p.base {
		return
	}
	whole := side{l[0], l[len(l)-1]}
	angle := upright(angleOf(plane.Unit(whole.p, whole.q)))
	away := p.mm(0.7 + p.textHeight()/2)
	text := p.m.t.fill("height_line", "value", p.Numbers.metres(h, 1))
	var spots []spot
	for _, f := range []float64{0.5, 0.25, 0.75} {
		for _, s := range []float64{1, -1} {
			spots = append(spots, spot{whole.at(f).Add(away*s, upOf(angle)), text, angle})
		}
	}
	p.later = append(p.later, laterText{spots, p.style("A-ABOVE-TEXT", "thin", "", id)})
	p.takeLines(p.mm(0.3), 0.3, l)
}

func contour(facet []p3, z float64) []line {
	var result []line
	for _, t := range triangles(facet) {
		var cut line
		for i := range t {
			a, b := facet[t[i]], facet[t[(i+1)%3]]
			if (a[2] < z) != (b[2] < z) {
				cut = append(cut, crossing(a, b, z-a[2], z-b[2]).Plan().Round())
			}
		}
		if len(cut) == 2 && cut[0] != cut[1] {
			result = append(result, cut)
		}
	}
	return result
}

// roofBelow draws roof surfaces that end below the cut, seen from above.
func (p *plan) roofBelow() {
	outline := p.m.kit.Grow(p.m.kit.Union(p.m.outlines(p.storey)...), 1).Areas()
	for _, r := range p.m.roofs {
		for _, x := range r.Planes {
			for i, a := range x.Ring {
				b := x.Ring[(i+1)%len(x.Ring)]
				if min(a[2], b[2]) >= p.z || max(a[2], b[2]) < p.zero {
					continue
				}
				if a[2] > b[2] {
					a, b = b, a
				}
				if b[2] > p.z {
					b = crossing(a, b, p.z-a[2], p.z-b[2])
				}
				_, free := line{a.Plan(), b.Plan()}.Split(outline)
				p.lines(free, p.style("A-ROOF-BELOW", "thin", "", r.ID))
			}
		}
	}
}
