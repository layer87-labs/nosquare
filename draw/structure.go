package draw

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Structure plans show what carries a floor and the roof, with position numbers and a list of the members. They are
// drawn from the elements whose type belongs to the group "structure" (geometry format 1.2). A geometry without such
// elements gives no sheet.

var memberOrder = []string{
	"column", "post", "beam", "boxed_beam", "upstand_beam", "ring_beam", "lintel", "joists", "trimmer", "brace",
	"wall_plate", "purlin", "rafter", "collar_tie",
}

const memberColor = "#1f4e79" // members stand out from the building without a second meaning

func ofRoof(kind string) bool {
	return slices.Contains([]string{"rafter", "purlin", "collar_tie", "wall_plate"}, kind)
}

// maybeRoof members belong to the roof at the height of the rafters.
func maybeRoof(kind string) bool {
	return slices.Contains([]string{"post", "brace", "trimmer", "beam"}, kind)
}

func standsUp(e *geometry.Element) bool { return e.Type == "core:column" || e.Type == "core:post" }

// position is a group of equal members under one number.
type position struct {
	number                int
	kind, material        string
	length, width, height float64
	step                  float64
	members               []*geometry.Element
}

type structure struct {
	m         *Model
	members   []*geometry.Element
	roof      map[string]bool // ids of the members that belong to the roof
	positions []*position
	of        map[string]*position
}

func count(e *geometry.Element) int { return cmp.Or(e.Count, len(e.Solids)) }

func (m *Model) structure() *structure {
	s := &structure{m: m, roof: map[string]bool{}, of: map[string]*position{}}
	eaves := math.Inf(1)
	for _, e := range m.elements {
		if m.g.Types[e.Type].Group != "structure" {
			continue
		}
		s.members = append(s.members, e)
		if shortType(e.Type) == "rafter" {
			low, _ := heightsOf(e.Solids)
			eaves = min(eaves, low)
		}
	}
	for _, e := range s.members {
		low, _ := heightsOf(e.Solids)
		kind := shortType(e.Type)
		s.roof[e.ID] = ofRoof(kind) || maybeRoof(kind) && low >= eaves
	}
	s.number()
	return s
}

// number gives equal members the same position.
func (s *structure) number() {
	rank := func(e *geometry.Element) int {
		if i := slices.Index(memberOrder, shortType(e.Type)); i >= 0 {
			return i
		}
		return len(memberOrder)
	}
	type key struct {
		kind, material        string
		width, height, length float64
	}
	found := map[key]*position{}
	sorted := slices.Clone(s.members)
	slices.SortStableFunc(sorted, func(a, b *geometry.Element) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Type, b.Type))
	})
	for _, e := range sorted {
		p := &position{kind: e.Type, material: material(e.Props), step: 1}
		p.length, p.width, p.height = e.Extent()
		switch e.SizeProvenance {
		case observation.Assumed:
			p.step = 10
		case observation.Survey:
			p.step = 5
		}
		k := key{
			p.kind, p.material, even(p.width / p.step), even(p.height / p.step),
			even(p.length / 10),
		}
		if found[k] == nil {
			s.positions = append(s.positions, p)
			found[k], p.number = p, len(s.positions)
		}
		found[k].members = append(found[k].members, e)
		s.of[e.ID] = found[k]
	}
}

// on returns the members of a storey: those of the roof, or those of the floor.
func (s *structure) on(storey string, roof bool) []*geometry.Element {
	return slices.DeleteFunc(slices.Clone(s.members), func(e *geometry.Element) bool {
		return e.Storey != storey || s.roof[e.ID] != roof
	})
}

func (s *structure) size(p *position) string {
	return s.m.numbers.metres(p.width, p.step) + "/" + s.m.numbers.metres(p.height, p.step)
}

func (s *structure) rows(members []*geometry.Element) [][]string {
	var rows [][]string
	for _, p := range s.positions {
		n := 0
		for _, e := range p.members {
			if slices.Contains(members, e) {
				n += count(e)
			}
		}
		if n == 0 {
			continue
		}
		stuff := "–"
		if p.material != "" {
			stuff = s.m.materialName(p.material)
		}
		rows = append(rows, []string{
			strconv.Itoa(p.number), s.m.typeName(p.kind), s.size(p), s.m.numbers.decimal(p.length/1000, 2),
			strconv.Itoa(n), s.m.numbers.decimal(p.length*float64(n)/1000, 1), stuff,
		})
	}
	return rows
}

// framePlan shows the building pale, walls that carry darker and members in colour.
type framePlan struct {
	*plan
	s                 *structure
	members           []*geometry.Element
	roof              bool
	bearing, openings bool
}

func (v *framePlan) draw() {
	v.highOpenings()
	v.walls()
	if v.roof {
		v.roofEdges()
		v.drawMembers()
		v.spacing()
		v.labels()
		return
	}
	v.bearingWalls()
	v.drawStairs()
	v.floors()
	v.drawOpenings()
	v.slabOpenings()
	v.drawMembers()
	v.labels()
	v.stamps()
}

func (v *framePlan) bearingWalls() {
	var parts []shape
	for _, w := range v.m.wallsOn(v.id) {
		if w.LoadBearing != nil && *w.LoadBearing {
			for _, s := range w.Solids {
				parts = append(parts, v.m.inner(s.Bottom))
			}
		}
	}
	if s := v.m.kit.Intersection(v.m.joined(parts), v.solid); !s.Empty() {
		v.bearing = true
		v.fill(s, "#a8a8a8", "A-WALL-BEARING")
		v.outline(v.solid.Simplify(0.5), v.style("A-WALL", "thin", "", ""))
	}
}

func (v *framePlan) roofEdges() {
	var lines []line
	for _, r := range v.m.roofs {
		for _, x := range r.Planes {
			for i, p := range x.Ring {
				lines = append(lines, line{p.Plan(), x.Ring[(i+1)%len(x.Ring)].Plan()})
			}
		}
	}
	v.lines(plane.Merge(lines), v.style("A-ROOF", "thin", "", ""))
}

// slabOpenings are those in the slab above.
func (v *framePlan) slabOpenings() {
	ids := v.m.storeyIDs()
	i := slices.Index(ids, v.id) + 1
	if i >= len(ids) {
		return
	}
	for _, o := range v.m.g.SlabOpenings {
		if !shown(o.State) || len(o.Outline) == 0 || !slices.Contains(o.Storeys, ids[i]) {
			continue
		}
		s, style := v.m.kit.Inner(o.Outline), Style{"S-SLAB-OPENING", "thin", "", memberColor, o.ID}
		v.outline(s, style)
		style.Pen = "dim"
		r := plane.RectangleAround(o.Outline)
		v.line(style, r[0], r[2])
		v.line(style, r[1], r[3])
		v.take(s, 2, 0.5)
		v.openings = true
	}
}

// footprints are the outlines of each member of an element in plan.
func (v *framePlan) footprints(e *geometry.Element) []shape {
	if e.Type == "core:ring_beam" { // its solids are parts of one member
		var parts []shape
		for _, s := range e.Solids {
			parts = append(parts, v.m.inner(s.Bottom))
		}
		return separate(v.m.joined(parts))
	}
	var result []shape
	for _, s := range e.Solids {
		if len(s.Bottom) == 4 {
			result = append(result, plane.Hull(append(plane.PlanRing(s.Bottom), plane.PlanRing(s.Top)...)...))
		} else {
			result = append(result, v.m.footOf([]geometry.Solid{s}))
		}
	}
	return result
}

// drawMembers shows the roof from above: what lies below another member is dashed there. Below a slab all outlines
// are dashed.
func (v *framePlan) drawMembers() {
	type member struct {
		element *geometry.Element
		shape   shape
		top     float64
	}
	var all []member
	for _, e := range v.members {
		_, top := heightsOf(e.Solids)
		for _, s := range v.footprints(e) {
			all = append(all, member{e, s, top})
		}
	}
	slices.SortStableFunc(all, func(a, b member) int { return compare(b.top, a.top) })
	pen := "visible"
	if v.Scale > 100 {
		pen = "thin"
	}
	k := v.m.kit
	for i, x := range all {
		k.At(x.element.ID)
		layer := "S-" + strings.ReplaceAll(strings.ToUpper(shortType(x.element.Type)), "_", "-")
		style := Style{layer, "thin", "", memberColor, x.element.ID}
		switch {
		case standsUp(x.element):
			v.fill(x.shape, memberColor, layer)
			v.outline(x.shape, style)
		case !v.roof:
			style.Pen, style.Dash = pen, "hidden"
			v.outline(x.shape, style)
		default:
			var above []shape
			for _, o := range all[:i] {
				if !standsUp(o.element) && o.shape.Near(x.shape, 1) {
					above = append(above, o.shape)
				}
			}
			cover := k.Union(above...)
			var free, hidden []line
			for _, l := range plane.Outlines(x.shape.Areas()) {
				_, outside := l.Split(cover.Areas())
				inside, _ := l.Split(k.Grow(cover, -1).Areas())
				free, hidden = append(free, outside...), append(hidden, inside...)
			}
			v.lines(plane.Merge(free), style)
			style.Pen, style.Dash = "dim", "hidden"
			v.lines(plane.Merge(hidden), style)
		}
		if !v.roof {
			v.take(x.shape, 0.6, 0.2)
		}
	}
}

// spacing measures the rafters from centre to centre, on each side of the roof.
func (v *framePlan) spacing() {
	low, high := v.bounds()
	middle := plane.Mid(low, high)
	var done [][]float64
	for _, e := range v.members {
		if shortType(e.Type) != "rafter" || len(e.Solids) < 2 {
			continue
		}
		d := e.Direction
		u := plane.Left(d)
		if u[0] < -0.01 || math.Abs(u[0]) <= 0.01 && u[1] < 0 {
			u = p2{-u[0], -u[1]}
		}
		var foot p2
		farthest := math.Inf(-1)
		for _, s := range e.Solids {
			for _, p := range s.Bottom {
				if far := even(plane.Dist(p.Plan(), middle)); far > farthest {
					farthest, foot = far, p.Plan()
				}
			}
		}
		out := d
		if foot.Sub(middle).Dot(d) < 0 {
			out = p2{-d[0], -d[1]}
		}
		var places []float64
		for _, s := range v.footprints(e) {
			centre, _ := s.Centroid()
			places = append(places, centre.Dot(u))
		}
		if places = distinct(places, 20); len(places) < 2 {
			continue
		}
		key := []float64{even(places[0]/100) * 100}
		for i := 1; i < len(places); i++ {
			key = append(key, even((places[i]-places[i-1])/10))
		}
		if slices.ContainsFunc(done, func(o []float64) bool { return slices.Equal(o, key) }) {
			continue
		}
		done = append(done, key)
		edge := math.Inf(-1)
		for _, p := range rectangle(low[0], low[1], high[0], high[1]) {
			edge = max(edge, p.Dot(out))
		}
		start := p2{}.Add(edge, out)
		v.chain(rowAlong(start, u, places, start.Add(v.mm(9), out), step(ofElement(e))))
	}
}

func (v *framePlan) label(e *geometry.Element) string {
	write, by := v.Numbers, step(ofElement(e))
	text := v.m.typeName(e.Type) + " " + v.s.size(v.s.of[e.ID])
	if e.Spacing != nil && *e.Spacing != 0 && len(e.Solids) > 1 && !standsUp(e) {
		text += ", e = " + write.metres(*e.Spacing, by)
	}
	if !v.roof && !standsUp(e) && e.Type != "core:ring_beam" {
		low, _ := heightsOf(e.Solids)
		text += ", " + v.m.t.word["beam_underside"] + " " + write.level(low-v.zero, by)
	}
	return text
}

// labels are the position number in a circle and what it is, beside the member; equal members near each other share
// one.
func (v *framePlan) labels() {
	var done []written
	sorted := slices.Clone(v.members)
	slices.SortStableFunc(sorted, func(a, b *geometry.Element) int { // a ring beam has space all round
		last := func(e *geometry.Element) int {
			if e.Type == "core:ring_beam" {
				return 1
			}
			return 0
		}
		return last(a) - last(b)
	})
	for _, e := range sorted {
		number := strconv.Itoa(v.s.of[e.ID].number)
		shapes := v.footprints(e)
		s := shapes[len(shapes)/2]
		at, _ := s.Centroid()
		if standsUp(e) && nearby(done, number, at, v.mm(60)) {
			continue
		}
		texts := []string{v.label(e), v.s.size(v.s.of[e.ID])}
		if standsUp(e) && nearby(done, number, at, math.Inf(1)) {
			texts = []string{""} // the number is enough from the second one on
		}
		done = append(done, written{number, at})
		v.writeLabel(e, number, texts, s)
	}
}

func (v *framePlan) writeLabel(e *geometry.Element, number string, texts []string, s shape) {
	h := v.textHeight()
	r := v.mm(h * 0.95)
	outline := s.Areas()[0][0]
	axis, half := longestSide(outline), 0.0
	if e.Type != "core:ring_beam" {
		axis = middleLine(outline)
		n := plane.Left(plane.Unit(axis.p, axis.q))
		from, to := math.Inf(1), math.Inf(-1)
		for _, p := range outline {
			from, to = min(from, p.Dot(n)), max(to, p.Dot(n))
		}
		half = (to - from) / 2
	}
	angle := upright(angleOf(plane.Unit(axis.p, axis.q)))
	sin, cos := sincos(angle)
	along, up := p2{cos, sin}, p2{-sin, cos}
	away, least := half+r+v.mm(0.6), math.Inf(1)
	var text string
	var start p2 // left end of the label
	var box ring
	for n, value := range texts {
		width := 2 * r
		if value != "" {
			width += v.mm(0.8) + textWidth(value, v.mm(h), false)
		}
		for _, f := range []float64{0.5, 0.35, 0.65, 0.2, 0.8} {
			for _, side := range []float64{1, -1} {
				for _, far := range []float64{1, 1.9, 2.8} {
					from := axis.at(f).Add(side*away*far, up).Add(-width/2, along)
					place := strip(from, from.Add(width, along), r)
					if cost := v.cost(place) + 0.35*float64(n); cost < least-1e-6 {
						least, text, start, box = cost, value, from, place
					}
				}
			}
		}
	}
	style := Style{"S-POSITION", "thin", "", memberColor, e.ID}
	v.fill(plane.Polygon(box), white, "S-POSITION")
	centre := start.Add(r, along)
	v.circle(centre, r, style, white)
	size := h
	if len(number) > 1 {
		size *= 0.8
	}
	name := v.letter(centre, number, size, style)
	name.Angle, name.Bold = angle, true
	v.add(name)
	if text != "" {
		label := v.letter(centre.Add(r+v.mm(0.8), along), text, h, style)
		label.Angle, label.Align = angle, Left
		v.add(label)
	}
	v.takeRing(box, 3, 0.6)
}

// middleLine runs along the middle of the rectangle around a ring, that of a square from left to right.
func middleLine(r ring) side {
	c := plane.RectangleAround(r)
	a := downwards(side{plane.Mid(c[0], c[1]), plane.Mid(c[2], c[3])})
	b := downwards(side{plane.Mid(c[1], c[2]), plane.Mid(c[3], c[0])})
	level := math.Abs(b.q[0]-b.p[0]) > math.Abs(a.q[0]-a.p[0])
	if d := even(b.length()) - even(a.length()); d > 0 || d == 0 && level {
		return b
	}
	return a
}

// longestSide of a ring, of several the highest one on the plan.
func longestSide(r ring) side {
	var best side
	for i, p := range r {
		s := side{p, r[(i+1)%len(r)]}
		d := even(s.length()) - even(best.length())
		if d > 0 || d == 0 && s.p[1]+s.q[1] > best.p[1]+best.q[1]+1 {
			best = s
		}
	}
	return downwards(best)
}

// downwards turns a line so that it runs down on the plan, a level one to the right.
func downwards(s side) side {
	d := s.q.Sub(s.p)
	if d[1] > 0.1 || math.Abs(d[1]) <= 0.1 && d[0] < 0 {
		return side{s.q, s.p}
	}
	return s
}

func (v *framePlan) blocks() []*Canvas {
	word := v.m.t.word
	box := func(color string) func(*Canvas, p2) {
		return func(c *Canvas, at p2) {
			c.fill(plane.Polygon(rectangle(at[0]-3, at[1]-1.5, at[0]+3, at[1]+1.5)), color, "A-SHEET")
		}
	}
	rows := []legendRow{{stroke("visible", "hidden", memberColor), word["member"]}}
	if v.roof {
		rows = []legendRow{
			{stroke("thin", "", memberColor), word["member"]}, {stroke("dim", "hidden", memberColor), word["member_below"]},
		}
	}
	if slices.ContainsFunc(v.members, standsUp) {
		rows = append(rows, legendRow{box(memberColor), word["upright"]})
	}
	if v.bearing {
		rows = append(rows, legendRow{box("#a8a8a8"), word["load_bearing"]})
	}
	if v.openings {
		rows = append(rows, legendRow{func(c *Canvas, at p2) {
			style, r := ink("A-SHEET", "dim").in(memberColor), rectangle(at[0]-3, at[1]-1.8, at[0]+3, at[1]+1.8)
			c.ring(style, "", r...)
			c.line(style, r[0], r[2])
			c.line(style, r[3], r[1])
		}, word["slab_opening"]})
	}
	head := []string{
		word["position"], word["part"], word["cross_section"], word["length"] + " m", word["count"], word["total"] + " m",
		word["material"],
	}
	return []*Canvas{
		table(word["members"], head, v.s.rows(v.members), []float64{12, 46, 28, 22, 16, 24, 32}),
		legend(word["legend"], rows, 2),
	}
}

func (m *Model) structureDrawing(storey string, scale float64, roof bool) *drawing {
	s := m.structure()
	v := &framePlan{plan: m.newBase(storey, scale), s: s, members: s.on(storey, roof), roof: roof}
	v.draw()
	d := &drawing{
		canvas: v.Canvas, title: m.t.word["structure"], name: "structure-" + shortID(storey, "s-"), storeys: []string{storey},
		subtitle: m.name(m.storey[storey].Named), north: true, blocks: v.blocks(), notes: append([]string{m.t.word["structure_note"]}, m.leftOut()...),
	}
	if roof {
		d.title, d.name = m.t.word["roof_framing"], "structure-roof-"+shortID(storey, "s-")
		if !slices.ContainsFunc(s.members, func(e *geometry.Element) bool { return s.roof[e.ID] && e.Storey != storey }) {
			d.name, d.subtitle = "structure-roof", ""
		}
	}
	return d
}
