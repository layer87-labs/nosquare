package draw

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/property"
)

func isElement(tag string) bool { return strings.HasPrefix(tag, "element") }

// marker is a section from p to q, seen so that the drawing runs from left to right or from bottom to top of the
// plan.
func marker(letter string, p, q p2) Marker {
	u := plane.Unit(p, q)
	if u[0] < -0.7071 || math.Abs(u[0]) <= 0.7071 && u[1] < 0 {
		p, q, u = q, p, p2{-u[0], -u[1]}
	}
	return Marker{letter, p, q, plane.Left(u)}
}

// markers chooses section A through the main stair, and section B across the highest ridge, or across A when A
// already does that.
func (m *Model) markers() []Marker {
	u := m.mainDirection()
	v := plane.Left(u)
	alike := func(d p2) p2 { // the main direction closest to it
		if math.Abs(d.Dot(u)) > 0.7071 {
			return u
		}
		return v
	}
	first, second := v, p2{}
	var through *p2
	if len(m.stairs) > 0 {
		var longest side
		for i, w := 1, m.stairs[0].WalkingLine; i < len(w); i++ {
			s := side{w[i-1].Plan(), w[i].Plan()}
			if i == 1 || even(s.length()) > even(longest.length()) {
				longest = s
			}
		}
		middle := plane.Mid(longest.p, longest.q)
		first, through = alike(plane.Unit(longest.p, longest.q)), &middle
	}
	second = plane.Left(first)
	if r, ok := m.ridge(); ok {
		across := v
		if math.Abs(plane.Left(plane.Unit(r.p, r.q)).Dot(v)) <= 0.7071 {
			across = u
		}
		if math.Abs(across.Dot(first)) < 0.5 {
			second = across
		}
	}
	place := func(letter string, direction p2, at *p2) Marker {
		if at == nil {
			good := m.goodPlace(direction)
			at = &good
		}
		l := m.lineThrough(direction, *at)
		return marker(letter, l[0], l[1])
	}
	result := []Marker{place("A", first, through), place("B", second, nil)}
	if through != nil {
		centre, _ := m.kit.Inner(m.stairs[0].Footprint).Centroid()
		// turned round when the other flight of the stair would lie behind the viewer
		if a := result[0]; centre.Sub(a.P).Dot(a.Look) <= -200 {
			result[0] = Marker{a.Letter, a.Q, a.P, p2{-a.Look[0], -a.Look[1]}}
		}
	}
	return result
}

// lineThrough crosses the whole building.
func (m *Model) lineThrough(direction, through p2) line {
	from, to := math.Inf(1), math.Inf(-1)
	for _, c := range m.extent() {
		t := c.Sub(through).Dot(direction)
		from, to = min(from, t), max(to, t)
	}
	return line{through.Add(from-500, direction), through.Add(to+500, direction)}
}

// goodPlace is where a section shows most: through windows and doors, not lengthwise through a wall.
func (m *Model) goodPlace(direction p2) p2 {
	n := plane.Left(direction)
	from, to, middle := math.Inf(1), math.Inf(-1), 0.0
	for _, c := range m.extent() {
		from, to = min(from, c.Dot(n)), max(to, c.Dot(n))
		middle += c.Dot(direction) / 4
	}
	type footprint struct {
		areas []area
		thick float64
	}
	walls, stairs := make([]footprint, len(m.walls)), make([][]area, len(m.stairs))
	for i, w := range m.walls {
		walls[i].thick = w.Thickness.Mean
		for _, r := range w.Footprint {
			walls[i].areas = append(walls[i].areas, m.kit.Inner(r).Areas()...)
		}
	}
	for i, s := range m.stairs {
		stairs[i] = m.kit.Inner(s.Footprint).Areas()
	}
	least, best := math.Inf(1), p2{}
	const steps = 24
	for i := range steps + 1 {
		f := 0.2 + 0.6*float64(i)/steps
		at := p2{}.Add(from+(to-from)*f, n).Add(middle, direction)
		l := m.lineThrough(direction, at)
		inside, score := 0.0, math.Abs(f-0.5)
		for _, w := range walls {
			if length := covered(l, w.areas); length > 0 {
				inside += length - 1.5*w.thick
			}
		}
		score += max(0, inside) / 500
		for _, o := range m.openings {
			if _, ok := meet(l[0], l[1], o.QuadInside[0].Plan(), o.QuadInside[1].Plan()); ok {
				score--
			}
		}
		for _, s := range stairs {
			if covered(l, s) > 0 {
				score += 1.5
			}
		}
		if score < least-1e-9 {
			least, best = score, at
		}
	}
	return best
}

// covered is the length of a line inside polygons.
func covered(l line, areas []area) float64 {
	inside, _ := l.Split(areas)
	sum := 0.0
	for _, x := range inside {
		sum += x.Length()
	}
	return sum
}

// meet is the point in which two lines cross.
func meet(a, b, c, d p2) (p2, bool) {
	u, v := b.Sub(a), d.Sub(c)
	cross := u.Cross(v)
	if cross == 0 {
		return p2{}, false
	}
	s, t := c.Sub(a).Cross(v)/cross, c.Sub(a).Cross(u)/cross
	return a.Add(s, u), s >= 0 && s <= 1 && t >= 0 && t <= 1
}

type section struct {
	standing
	mark     Marker
	used     usedPatterns
	body     shape // everything that is cut
	inclined []inclined
	notes    []string
}

// inclined is a cut piece of insulation in a roof as it lies, and what other parts leave of it.
type inclined struct {
	ring ring
	free []area
}

// interval is where the section line runs through areas in plan.
func (v *section) interval(s shape) [][2]float64 {
	inside, _ := line{v.mark.P, v.mark.Q}.Split(s.Areas())
	var result [][2]float64
	for _, l := range inside {
		if l.Length() > 0.5 {
			a, b := v.frame.s(l[0]), v.frame.s(l[len(l)-1])
			result = append(result, [2]float64{min(a, b), max(a, b)})
		}
	}
	return result
}

func (v *section) cut(solids ...geometry.Solid) []shape {
	var result []shape
	for _, s := range solids {
		result = append(result, cutVertical(s, v.frame)...)
	}
	return result
}

// cutParts is what the section goes through.
type cutParts struct {
	layers      map[hatched][]shape
	core, light []shape // what carries, and partitions
	loose       []shape // nobody measured these
	others      []shape // slabs, stairs, roofs, elements
	buildUp     []shape // screed, insulation and covering on a slab: thinner lines than what carries
	insulated   [][2]float64
}

func (c *cutParts) add(pattern, material string, parts ...shape) {
	key := hatched{pattern, material}
	c.layers[key] = append(c.layers[key], parts...)
}

func (v *section) draw() {
	detailed := v.Scale <= 50
	c := &cutParts{layers: map[hatched][]shape{}}
	walls := v.cutWalls(c, detailed)
	v.cutOthers(c, walls, detailed)
	k := v.m.kit
	solid := k.Union(append(v.m.grown(c.others, 0.3), walls)...)
	v.cutSlabs(c, solid, detailed)
	v.body = k.Union(append(v.m.grown(slices.Concat(c.others, c.buildUp), 0.3), solid)...)
	v.beyond()
	for _, key := range sortedHatches(c.layers) {
		v.fillLayer(key, c.layers[key], detailed, c.insulated)
	}
	if len(c.loose) > 0 {
		v.assumed(v.m.joined(c.loose), "")
	}
	v.outline(v.m.joined(c.light), ink("A-SECTION", "visible"))
	v.lines(dedupe(plane.Outlines(v.m.joined(c.buildUp).Areas())), ink("A-SECTION-FLOOR", "visible"))
	v.outline(v.m.joined(slices.Concat(c.core, c.others)), ink("A-SECTION", "cut"))
	v.take(v.body, 4, 0)
	v.ceilings()
	v.cutOpenings()
	v.annotate()
}

// cutWalls returns the area of all walls.
func (v *section) cutWalls(c *cutParts, detailed bool) shape {
	m, k := v.m, v.m.kit
	var walls []shape
	for _, w := range m.walls {
		k.At(w.ID)
		main, edge := m.mainLayer(w), &c.light
		if carries(w) {
			edge = &c.core
		}
		for _, s := range w.Solids {
			pieces := v.cut(s)
			switch {
			case len(pieces) == 0:
				continue
			case !m.stands(w):
				c.loose, walls = append(c.loose, pieces...), append(walls, pieces...)
				continue
			}
			walls = append(walls, pieces...)
			if !detailed {
				c.add(m.pattern(main.Material, main.Function), main.Material, pieces...)
				*edge = append(*edge, pieces...)
				continue
			}
			for _, x := range m.split(w, m.inner(s.Bottom), s.Role == "junction") {
				pattern := m.pattern(x.layer.Material, x.layer.Function)
				for _, span := range v.interval(x.area) {
					var parts []shape
					for _, p := range pieces {
						low, high := p.Bounds()
						strip := plane.Polygon(rectangle(span[0]-0.3, low[1]-10, span[1]+0.3, high[1]+10))
						parts = append(parts, separate(k.Intersection(p, strip))...)
					}
					c.add(pattern, x.layer.Material, parts...)
					if pattern == "insulation" {
						c.insulated = append(c.insulated, span)
					}
					if x.layer.Function != "plaster" && x.layer.Function != "insulation" {
						*edge = append(*edge, parts...)
					}
				}
			}
		}
	}
	return k.Union(v.m.grown(walls, 0.3)...)
}

// separate returns the polygons of a shape without slivers, each on its own.
func separate(s shape) []shape {
	var result []shape
	for _, a := range solidAreas(s) {
		result = append(result, a.Shape())
	}
	return result
}

func (m *Model) grown(parts []shape, by float64) []shape {
	result := make([]shape, len(parts))
	for i, s := range parts {
		result[i] = m.kit.Offset(s, by)
	}
	return result
}

func (v *section) cutOthers(c *cutParts, walls shape, detailed bool) {
	m, k := v.m, v.m.kit
	free := func(solids ...geometry.Solid) []shape {
		var result []shape
		for _, p := range v.cut(solids...) {
			result = append(result, separate(k.Difference(p, walls))...)
		}
		return result
	}
	for _, r := range m.roofs {
		k.At(r.ID)
		for _, x := range r.Planes {
			pattern := "unknown"
			if x.Material != nil && m.pattern(*x.Material, "") == "glass" {
				pattern = "glass"
			}
			open := func(parts []shape) []shape {
				for _, h := range x.Holes {
					for _, hole := range v.cut(roofHole(x, h)) {
						for i := range parts {
							parts[i] = k.Difference(parts[i], hole)
						}
					}
				}
				return parts
			}
			parts := open(free(roofSolid(x)))
			c.others = append(c.others, parts...)
			layers := roofBands(x)
			if sum, contradicts := x.Contradicts(); contradicts && len(parts) > 0 {
				if pattern == "unknown" {
					pattern = "contradictory"
				}
				v.notes = append(v.notes, m.t.fill("roof_contradicts", "name", m.roofName(r), "sum", m.length(sum), "total", m.length(*x.Total.Value)))
			}
			switch {
			case len(layers) == 0 || pattern == "glass":
				c.add(pattern, "", parts...)
			case !detailed:
				main := mainRoofLayer(layers)
				c.add(m.roofPattern(main), roofMaterial(main), parts...)
			default:
				for _, l := range layers {
					layer := m.roofPattern(l.layer)
					parts := open(free(l.solid))
					c.add(layer, roofMaterial(l.layer), parts...)
					if layer == "insulation" {
						for _, s := range v.cut(l.solid) {
							for _, a := range s.Areas() {
								v.inclined = append(v.inclined, inclined{a[0], v.within(parts, a[0])})
							}
						}
					}
				}
			}
		}
	}
	for _, e := range m.elements {
		k.At(e.ID)
		if e.Type == "core:ceiling_void" || e.On != nil {
			continue
		}
		stuff, parts := material(e.Props), free(e.Solids...)
		pattern := m.pattern(stuff, "")
		if e.Type == "core:chimney" {
			pattern = "masonry"
		}
		c.add(pattern, stuff, parts...)
		c.others = append(c.others, parts...)
	}
	for _, s := range m.built() {
		k.At(s.ID)
		stuff, parts := material(s.Props), free(s.Solids...)
		c.add(m.pattern(stuff, ""), stuff, parts...)
		c.others = append(c.others, parts...)
	}
}

func (v *section) voids() []shape {
	var result []shape
	for _, e := range v.m.elements {
		if e.Type == "core:ceiling_void" {
			result = append(result, v.cut(e.Solids...)...)
		}
	}
	return result
}

func (v *section) cutSlabs(c *cutParts, solid shape, detailed bool) {
	m, k := v.m, v.m.kit
	voids := k.Union(v.voids()...)
	for _, s := range m.slabs {
		k.At(s.ID)
		// the layers have a solid of their own since geometry format 1.2, before they were part of the slab
		apart := slices.ContainsFunc(s.Solids, func(x geometry.Solid) bool { return x.Role == "build_up" })
		for _, x := range s.Solids {
			layered := !apart || x.Role == "build_up"
			for _, piece := range v.cut(x) {
				piece = k.Difference(k.Difference(piece, solid), voids)
				rest, depth := piece, 0.0
				var floor []shape
				for _, y := range m.room[s.Room].Floor.Layers {
					size := value(y.Thickness)
					if !detailed || !layered || size == 0 || !shown(y.State) || y.Drop != nil {
						continue
					}
					depth += size
					below := moved(piece, p2{0, -depth})
					parts := separate(k.Difference(rest, below))
					rest = k.Intersection(rest, below)
					c.add(m.pattern(y.Material, y.Function), y.Material, parts...)
					if y.Function == "structure" || y.Function == "joists" {
						c.others = append(c.others, parts...)
					} else {
						floor = append(floor, parts...)
					}
				}
				left := separate(rest)
				c.add("unknown", "", left...)
				if apart && layered {
					c.buildUp = append(c.buildUp, left...)
				} else {
					c.others = append(c.others, left...)
				}
				c.buildUp = append(c.buildUp, floor...)
			}
		}
	}
}

func moved(s shape, by p2) shape {
	areas := slices.Clone(s.Areas())
	for i, a := range areas {
		areas[i] = a.Moved(by)
	}
	return plane.Collect(areas)
}

// beyond draws what can be seen behind the cut.
func (v *section) beyond() {
	const joint = 20 // mm
	faces, _ := v.surfaces(1, true)
	var gutters []shape // where they are cut, not their far ends
	for _, g := range v.m.drainage() {
		if g.Type == geometry.GutterType {
			gutters = append(gutters, v.cut(g.Body()...)...)
		}
	}
	s := v.m.newScene(faces, v.m.kit.Union(append(slices.Clone(gutters), v.body)...), joint)
	lines, runs := map[string][]line{}, v.runs()
	for _, x := range s.edges() {
		pen := "thin"
		switch s.faces[x.face].tag {
		case "glass", "frame", "leaf":
			pen = "dim"
		case "stair":
			pen = "visible"
		}
		parts := []line{x.line}
		if tag := s.faces[x.face].tag; tag == "roof" || tag == "roof window" || tag == "gutter" {
			parts = besideRuns(x.line, s.faces[x.face].plane, runs)
		}
		lines[pen] = append(lines[pen], parts...)
	}
	for _, profile := range gutters {
		for _, l := range plane.Outlines(v.m.kit.Difference(profile, v.body).Areas()) {
			_, free := l.Split(v.body.Areas())
			lines["thin"] = append(lines["thin"], free...)
		}
	}
	for _, pen := range sortedKeys(lines) {
		found := dedupe(lines[pen])
		switch pen {
		case "thin":
			found = v.m.thinOut(found, v.mm(0.5))
		case "dim":
			found = v.m.thinOut(found, v.mm(0.35))
		}
		v.lines(found, ink("A-BEYOND", pen))
		for _, l := range found {
			v.takeLines(v.mm(0.1), 0.15, l)
		}
	}
}

// cutOpenings draws the frame of a window or door the section runs through.
func (v *section) cutOpenings() {
	for _, e := range v.m.elements {
		if e.On == nil {
			continue
		}
		v.m.kit.At(e.ID)
		for _, pane := range v.cut(e.Solids...) {
			v.outline(pane, ink("A-OPENING", "thin").of(e.ID))
		}
	}
	for _, o := range v.m.openings {
		kind := v.m.symbol(o.Type)
		if kind != "core:window" && kind != "core:door" {
			continue
		}
		across := 0.5
		if outer(o) {
			across = v.m.glazing(v.m.wall[o.Wall])
		}
		in, out := o.QuadInside, o.QuadOutside
		hit, ok := meet(v.mark.P, v.mark.Q, between(in[0], out[0], across).Plan(), between(in[1], out[1], across).Plan())
		if !ok {
			continue
		}
		s, z0, z1, style := v.frame.s(hit), in[0][2], in[3][2], ink("A-OPENING", "thin").of(o.ID)
		if kind == "core:door" {
			v.ring(style, white, rectangle(s-20, z0, s+20, z1)...)
			continue
		}
		v.ring(style, white, rectangle(s-35, z0, s+35, z0+70)...)
		v.ring(style, white, rectangle(s-35, z1-70, s+35, z1)...)
		for _, x := range []float64{s - 10, s + 10} {
			v.line(style, p2{x, z0 + 70}, p2{x, z1 - 70})
		}
	}
}

func (v *section) fillLayer(key hatched, parts []shape, detailed bool, strips [][2]float64) {
	parts = slices.DeleteFunc(slices.Clone(parts), func(s shape) bool { return s.Area() <= 1 })
	if len(parts) == 0 {
		return
	}
	union := v.m.joined(parts)
	if key.pattern != "air" && !v.m.thinner(union, v.mm(0.25)) {
		if key.pattern == "metal" && !v.m.thinner(union, v.mm(1.5)) {
			return // a housing, not a solid block of metal: outline only
		}
		switch {
		case key.pattern == "insulation" && detailed:
			v.insulation(union, strips)
		case v.Scale < 200 || key.pattern == "glass" || key.pattern == "unknown" || key.pattern == "contradictory":
			v.hatch(union, key.pattern, "A-SECTION-HATCH", "")
		default:
			v.hatch(union, "solid", "A-SECTION-HATCH", "")
		}
		v.used.add(v.m, key.pattern, key.material)
	}
	if detailed {
		v.outline(union, ink("A-SECTION-LAYER", "dim"))
	}
}

func (v *section) insulation(union shape, strips [][2]float64) {
	var lines []line
	rest := union
	low, high := union.Bounds()
	var roofs []shape
	for _, x := range v.inclined {
		lines = append(lines, zigzag(x.ring, alongLongest(x.ring), x.free, v.Scale)...)
		roofs = append(roofs, plane.Polygon(x.ring))
	}
	if len(roofs) > 0 {
		rest = v.m.kit.Difference(rest, v.m.joined(roofs))
	}
	for _, s := range strips {
		strip := rectangle(s[0], low[1], s[1], high[1])
		part := v.m.kit.Intersection(rest, plane.Polygon(strip))
		if !part.Empty() {
			lines = append(lines, zigzag(strip, p2{0, 1}, part.Areas(), v.Scale)...)
			rest = v.m.kit.Difference(rest, plane.Polygon(rectangle(s[0]-0.5, low[1]-1, s[1]+0.5, high[1]+1)))
		}
	}
	for _, a := range solidAreas(rest) { // layers in floors
		lines = append(lines, zigzag(a[0], p2{1, 0}, []area{a}, v.Scale)...)
	}
	v.add(Hatch{
		Areas: solidAreas(union), Pattern: "insulation", Lines: lines, Style: ink("A-SECTION-HATCH", "hatch"),
	})
}

// within are the parts that lie in a ring.
func (v *section) within(parts []shape, r ring) []area {
	var result []area
	for _, p := range parts {
		if p.Near(plane.Polygon(r), 0) {
			result = append(result, solidAreas(v.m.kit.Intersection(p, plane.Polygon(r)))...)
		}
	}
	return result
}

// alongLongest is the direction of the longest side of a ring.
func alongLongest(r ring) p2 {
	var longest line
	for i, p := range r {
		if l := (line{p, r[(i+1)%len(r)]}); longest == nil || plane.R1(l.Length()) > plane.R1(longest.Length()) {
			longest = l
		}
	}
	return plane.Unit(longest[0], longest[1])
}

// surface is a floor or ceiling along the section, each piece from left to right.
func (v *section) surface(facets [][]p3) []side {
	var pieces []line
	depth := func(p p3) float64 { return v.frame.depth(p.Plan()) - off }
	for _, f := range facets {
		for _, t := range triangles(f) {
			var ends []p2
			for i := range t {
				p, q := f[t[i]], f[t[(i+1)%3]]
				if a, b := depth(p), depth(q); (a < 0) != (b < 0) {
					at := crossing(p, q, a, b)
					ends = append(ends, p2{v.frame.s(at.Plan()), at[2]})
				}
			}
			if len(ends) == 2 {
				pieces = append(pieces, line{ends[0].Round(), ends[1].Round()})
			}
		}
	}
	var result []side
	for _, l := range plane.Merge(pieces) { // where the triangles meet does not count
		l = l.Simplify(0.01)
		for i := 1; i < len(l); i++ {
			s := side{l[i-1], l[i]}
			if s.p.Compare(s.q) > 0 {
				s.p, s.q = s.q, s.p
			}
			result = append(result, s)
		}
	}
	slices.SortFunc(result, func(a, b side) int { return cmp.Or(a.p.Compare(b.p), a.q.Compare(b.q)) })
	return result
}

// ceilings draws suspended ceilings, existing ones solid and planned ones dashed, and voids.
func (v *section) ceilings() {
	m := v.m
	body := m.kit.Grow(v.body, 3).Areas()
	for _, r := range m.rooms {
		pieces := v.surface(r.Ceiling.Facets)
		if len(pieces) == 0 {
			continue
		}
		style := ink("A-CEILING", "visible").of(r.ID)
		var free []line // a ceiling below nothing that was recorded, e.g. under the ridge
		for _, s := range pieces {
			_, parts := line{s.p, s.q}.Split(body)
			for _, l := range parts {
				if l.Length() > 20 {
					free = append(free, l)
				}
			}
		}
		v.lines(dedupe(free), style)
		for _, x := range r.Ceiling.Layers {
			if x.Drop != nil && x.State != building.Removed {
				v.suspended(r, x, pieces, style)
			}
		}
	}
	for _, e := range m.elements {
		if e.Type != "core:ceiling_void" {
			continue
		}
		style := ink("A-CEILING-TEXT", "thin").of(e.ID)
		for _, p := range v.cut(e.Solids...) {
			v.outline(p, ink("A-CEILING", "thin").of(e.ID))
			low, high := p.Bounds()
			text := v.letter(plane.Mid(low, high), m.t.word["void"], small, style)
			if high[1]-low[1] <= v.mm(2.2) { // too low for a text: below it, with a line
				middle := text.At
				text.At, text.Align = p2{middle[0] + v.mm(4), low[1] - v.mm(4)}, Left
				v.line(style, middle, text.At.Add(-v.mm(0.5), p2{1, 0}))
			}
			v.text(text)
		}
	}
}

func (v *section) suspended(r *geometry.Room, x geometry.SurfaceLayer, pieces []side, style Style) {
	drop, size := value(*x.Drop), value(x.Thickness)
	if size == 0 {
		size = 12.5
	}
	from, to := math.Inf(1), math.Inf(-1)
	for _, s := range pieces {
		from, to = min(from, s.p[0]), max(to, s.q[0])
		p, q := s.p.Add(-drop, p2{0, 1}), s.q.Add(-drop, p2{0, 1})
		if shown(x.State) {
			v.ring(style, white, p, q, q.Add(size, p2{0, 1}), p.Add(size, p2{0, 1}))
		} else {
			v.line(ink("A-CEILING", "thin").dashed("above").of(r.ID), p, q)
		}
	}
	if !shown(x.State) {
		z := pieces[0].p[1] - drop
		floor, _ := v.m.floorLevel(r)
		label := v.m.t.word["planned"] + ": " + v.Numbers.metres(z-floor, step(ofRoom(r)))
		at := p2{(from + to) / 2, z - v.mm(0.7+v.textHeight()/2)}
		v.text(v.letter(at, label, 0, ink("A-CEILING-TEXT", "thin").of(r.ID)))
	}
}

// heightAt is the height of a floor or ceiling at a place along the section.
func heightAt(pieces []side, s float64) (float64, bool) {
	for _, x := range pieces {
		if x.p[0]-1 <= s && s <= x.q[0]+1 {
			return x.at((s - x.p[0]) / max(x.q[0]-x.p[0], 1e-9))[1], true
		}
	}
	return 0, false
}

// usualRoom is about the least height of a storey, mm.
const usualRoom = 1800

// beside is the height of the ground at the walls on both sides of the house, where it was measured and one height does not
// tell it. A roof reaches further than the walls, and the ground out there is another one.
func (v *section) beside() (ends [2]float64, ok bool) {
	if !v.m.around || !v.m.g.Site.Terrain.AtHouse {
		return ends, false
	}
	walls := v.interval(v.m.house())
	if len(walls) == 0 {
		return ends, false
	}
	from, to := math.Inf(1), math.Inf(-1)
	for _, w := range walls {
		from, to = min(from, w[0]), max(to, w[1])
	}
	var left, right *float64
	for _, l := range v.profile(0) { // it ends at the walls and begins again behind them
		a, b := l[0], l[1]
		if a[0] < from-1 && b[0] >= from-touching {
			left = new(float64)
			*left = heightOn(a, b, min(from, b[0]))
		}
		if right == nil && b[0] > to+1 && a[0] <= to+touching {
			right = new(float64)
			*right = heightOn(a, b, max(to, a[0]))
		}
	}
	if left == nil || right == nil || v.ground != nil && max(math.Abs(*left-*v.ground), math.Abs(*right-*v.ground)) <= unevenFrom {
		return ends, false
	}
	return [2]float64{*left, *right}, true
}

// touching is how far the ground may end before a wall in a section and still count as the ground at it, mm.
const touching = 5.0

// heightOn is the height of a line in a view at a place along it.
func heightOn(a, b p2, s float64) float64 {
	if b[0]-a[0] < 1e-6 {
		return a[1]
	}
	return a[1] + (b[1]-a[1])*(s-a[0])/(b[0]-a[0])
}

func (v *section) annotate() {
	m := v.m
	low, high := v.body.Bounds()
	x0, x1 := low[0], high[0]
	if m.around {
		first := len(v.Items)
		faces, _ := v.surfaces(1, true)
		v.surroundings(0, m.kit.Union(v.body, m.silhouette(faces)), v.body, true)
		v.under(first)
	} else {
		v.terrain(x0-v.mm(7), x1+v.mm(7), v.body)
	}
	type height struct{ s, low, high float64 }
	var first []height
	for _, r := range m.rooms {
		if s, from, to, ok := v.roomHeight(r); ok {
			first = append(first, height{s, from, to})
		}
	}
	v.slopes()
	v.flights()
	// outside: levels on the right, chains on the left
	outer, all := v.heights(v.Scale <= 50), v.heights(false)
	ground, uneven := v.beside()
	apart := uneven && math.Abs(ground[0]-ground[1]) >= unevenFrom
	if uneven {
		outer, all = v.groundMarks(outer, ground[1], ground[1]), v.groundMarks(all, ground[0], ground[1])
	}
	v.levelMarks(x1+v.mm(8), outer)
	var marks []float64
	for _, x := range all {
		marks = append(marks, x.z)
	}
	marks = levels(marks)
	lowest, highest := marks[0], marks[len(marks)-1]
	edge, start := x0-v.mm(20), x0-v.mm(10)
	if len(first) > 0 {
		slices.SortFunc(first, func(a, b height) int {
			return slices.Compare([]float64{a.s, a.low, a.high}, []float64{b.s, b.low, b.high})
		})
		var left []height // the rooms closest to the edge that do not lie beside each other
		places := []float64{lowest, highest}
		for _, x := range first {
			if !slices.ContainsFunc(left, func(o height) bool { return x.low < o.high && x.high > o.low }) {
				left, places = append(left, x), append(places, x.low, x.high)
			}
		}
		places = levels(places)
		var rows []float64
		for i, z := range places {
			if i > 0 && z-places[i-1] <= 5 {
				continue
			}
			// a gap with a whole storey in it is no dimension: nobody knows the rooms there
			room := i > 0 && slices.ContainsFunc(left, func(x height) bool { return x.low < z-5 && x.high > places[i-1]+5 })
			if i > 0 && !room && slices.ContainsFunc(m.g.Storeys, func(s *geometry.Storey) bool {
				level := value(s.Elevation)
				return places[i-1]-5 < level && level+usualRoom < z
			}) {
				v.verticalChain(start, rows, edge)
				rows = nil
			}
			rows = append(rows, z)
		}
		v.verticalChain(start, rows, edge)
		edge -= v.mm(8)
	}
	floors := []float64{lowest, highest}
	for _, s := range m.g.Storeys {
		floors = append(floors, value(s.Elevation))
	}
	floors = levels(floors)
	v.verticalChain(start, floors, edge)
	if len(floors) > 2 {
		edge -= v.mm(8)
		v.verticalChain(start, []float64{floors[0], floors[len(floors)-1]}, edge)
	}
	if apart { // each side has its own, so that nobody takes one for the other
		text := v.m.t.word["terrain"] + " " + v.Numbers.level(ground[0], 10)
		v.levelMark(edge-v.mm(12)-textWidth(text, v.mm(v.textHeight()), false), ground[0], text)
	}
}

// roomHeight writes the clear height and the name of a room, and returns where it begins, its floor and ceiling.
func (v *section) roomHeight(r *geometry.Room) (from, low, high float64, ok bool) {
	v.m.kit.At(r.ID)
	spans := v.interval(v.m.kit.Inner(r.Polygon))
	floors, ceilings := v.surface(r.Floor.Facets), v.surface(r.Ceiling.Facets)
	if len(spans) == 0 || len(floors) == 0 || len(ceilings) == 0 {
		return 0, 0, 0, false
	}
	for _, o := range v.m.openings { // texts keep off the windows and doors one sees
		a, b := o.QuadInside[0], o.QuadInside[2]
		if (sameText(o.Rooms[0], &r.ID) || sameText(o.Rooms[1], &r.ID)) &&
			v.frame.depth(a.Plan()) > 0 && v.frame.depth(b.Plan()) > 0 {
			x, y := v.frame.s(a.Plan()), v.frame.s(b.Plan())
			v.takeRing(rectangle(min(x, y), a[2], max(x, y), b[2]), 0.5, 0.2)
		}
	}
	knows, height := v.m.knows(r), r.ClearHeight
	sure := knows == certain || knows == partial && height.Determined && height.Provenance != observation.Assumed
	span := spans[0]
	for _, x := range spans {
		if x[1]-x[0] > span[1]-span[0] {
			span = x
		}
	}
	from, to := span[0], span[1]
	hang, most := drop(r), r.ClearHeight.Max
	if most == 0 {
		most = 1
	}
	least, at := math.Inf(1), 0.0
	const steps = 16
	for i := 1; i < steps; i++ {
		s := from + (to-from)*float64(i)/steps
		a, found := heightAt(floors, s)
		b, both := heightAt(ceilings, s)
		if b -= hang; !found || !both || b-a < 300 {
			continue
		}
		cost := v.cost(rectangle(s-v.mm(3.2), a+30, s+v.mm(0.6), b-30)) + 1.5*(1-(b-a)/most) +
			0.4*math.Abs(float64(i)/steps-0.25)
		if cost < least-1e-9 {
			least, at, low, high = cost, s, a, b
		}
	}
	if math.IsInf(least, 1) {
		return 0, 0, 0, false
	}
	if sure && to-from > v.mm(9) {
		x := rowAlong(p2{at, 0}, p2{0, 1}, []float64{low, high}, p2{at, 0}, step(ofClear(r.ClearHeight)))
		x.layer, x.inside, x.id = "A-DIMS-INSIDE", true, r.ID
		v.chain(x)
		v.takeRing(rectangle(at-v.mm(3.6), low, at+v.mm(1), high), 1, 0)
	}
	v.roomName(r, span, low, high)
	return from, low, high, sure
}

// roomName stands where it covers nothing, in smaller letters if need be.
func (v *section) roomName(r *geometry.Room, span [2]float64, low, high float64) {
	name, width := v.m.name(r.Named), span[1]-span[0]
	as := lettering{style: ink("A-ROOM-TEXT", "thin").of(r.ID), bold: true, mask: true}
	least, best := math.Inf(1), Text{}
	for _, size := range []float64{v.textHeight() * 1.2, small} {
		room := width - v.mm(2) - textWidth(name, v.mm(size), true)
		if room < 0 {
			continue
		}
		var spots []spot
		for _, g := range []float64{0.55, 0.4, 0.7, 0.25, 0.85} {
			for _, f := range []float64{0, 0.25, -0.25, 0.5, -0.5} {
				spots = append(spots, spot{p2{(span[0]+span[1])/2 + room*f, low + (high-low)*g}, name, 0})
			}
		}
		as.height = size
		if t, used := v.best(spots, as); used < least-0.1 {
			least, best = used, t
		}
	}
	if best.Value != "" {
		v.put(best, as)
	}
}

// flat turns the direction of a line in a section so that a text on it is not upside down.
func flat(angle float64) float64 {
	switch {
	case angle > 90:
		return angle - 180
	case angle < -90:
		return angle + 180
	}
	return angle
}

// flights writes risers and treads along a flight that is cut lengthwise.
func (v *section) flights() {
	for _, s := range slices.Concat(v.m.built(), v.m.steps("")) {
		var parts []area
		if cuts := v.cut(s.Solids...); len(cuts) > 0 {
			parts = v.m.joined(cuts).Areas()
		}
		for i := 1; i < len(s.WalkingLine); i++ {
			p, q := s.WalkingLine[i-1], s.WalkingLine[i]
			a, b := p2{v.frame.s(p.Plan()), p[2]}, p2{v.frame.s(q.Plan()), q[2]}
			run := math.Abs(b[0] - a[0])
			if run < v.mm(24) || run < 0.95*plane.Dist(p.Plan(), q.Plan()) || math.Abs(b[1]-a[1]) < 300 {
				continue
			}
			at := plane.Mid(a, b)
			if !slices.ContainsFunc(parts, func(x area) bool { return x.Shape().Distance(at) < 400 }) {
				continue
			}
			angle := flat(angleOf(b.Sub(a)))
			sin, cos := sincos(angle)
			along, up := p2{cos, sin}, p2{-sin, cos}
			body := 0.0 // clear of the steps: measured across the flight
			for _, x := range parts {
				for _, c := range x[0] {
					if min(a[0], b[0])-1 <= c[0] && c[0] <= max(a[0], b[0])+1 {
						body = max(body, c.Sub(at).Dot(up))
					}
				}
			}
			var spots []spot
			for _, d := range []float64{0, 8, -8, 15, -15} {
				spots = append(spots, spot{
					at.Add(body+v.mm(1+v.textHeight()/2), up).Add(v.mm(d), along), v.m.stairText(s), angle,
				})
			}
			v.place(spots, lettering{style: ink("A-STAIR-TEXT", "thin").of(s.ID), mask: true})
			break
		}
	}
}

// slopes writes the pitch along the cut roof.
func (v *section) slopes() {
	for _, r := range v.m.roofs {
		for _, x := range r.Planes {
			if x.Pitch < 1 {
				continue
			}
			var longest side
			for _, s := range v.surface([][]p3{x.Ring}) {
				if s.q[0]-s.p[0] > longest.q[0]-longest.p[0] {
					longest = s
				}
			}
			d := longest.q.Sub(longest.p)
			angle := angleOf(d)
			// cut at a slant the line does not show the pitch
			if d[0] < v.mm(15) || math.Abs(math.Abs(angle)-x.Pitch) > 3 {
				continue
			}
			at := plane.Mid(longest.p, longest.q).Add(v.mm(1.2+v.textHeight()/2), upOf(angle))
			var spots []spot
			for _, f := range []float64{0, 0.15, -0.15, 0.3, -0.3} {
				spots = append(spots, spot{at.Add(f, d), v.Numbers.decimal(x.Pitch, 1) + "°", angle})
			}
			v.place(spots, lettering{style: ink("A-LEVELS", "thin").of(r.ID), mask: true})
		}
	}
}

// buildUps lists the floors of the rooms the section passes, from top to bottom; nil when nothing is known.
func (v *section) buildUps() *Canvas {
	m := v.m
	var rows [][]string
	names := map[string][]string{}
	for _, r := range m.rooms {
		var layers []string
		for _, x := range r.Floor.Layers {
			if !shown(x.State) {
				continue
			}
			size := "?"
			if x.Thickness.Value != nil {
				size = m.numbers.metres(*x.Thickness.Value, 1)
			}
			layers = append(layers, m.materialName(x.Material)+" "+size)
		}
		if len(layers) == 0 || len(v.interval(m.kit.Inner(r.Polygon))) == 0 {
			continue
		}
		text, name := strings.Join(layers, " / "), m.name(r.Named)
		if names[text] == nil {
			rows = append(rows, []string{text})
		}
		if !slices.Contains(names[text], name) {
			names[text] = append(names[text], name)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	for i, r := range rows {
		rows[i] = append(r, strings.Join(names[r[0]], ", "))
	}
	return table(m.t.word["build_up"], []string{m.t.word["build_up_head"], m.t.word["rooms"]}, rows, []float64{100, 80})
}

// length is a length in mm as the drawings write numbers.
func (m *Model) length(mm float64) string {
	return strings.Replace(strconv.FormatFloat(settled(mm), 'f', -1, 64), ".", m.t.word["decimal"], 1)
}

// roofLayers lists the layers of the roofs that the section goes through, a table for each kind.
func (v *section) roofLayers() []*Canvas {
	m, lang := v.m, v.m.language
	var result []*Canvas
	var seen []string
	for _, r := range m.roofs {
		for _, x := range r.Planes {
			if len(x.Layers) == 0 || len(v.cut(roofSolid(x))) == 0 {
				continue
			}
			var rows [][]string
			size := func(q geometry.Quantity) string {
				if q.Value == nil {
					return "?"
				}
				return m.length(*q.Value)
			}
			for i := range x.Layers {
				l := &x.Layers[i]
				text := l.Kind(lang) + ": " + m.materialName(l.Material)
				if l.Ribs() {
					ribs, between := m.t.word["ribs_unknown"], m.t.word["between_unknown"]
					if l.Width.Value != nil || l.Spacing.Value != nil {
						ribs = m.t.fill("ribs", "width", size(*l.Width), "spacing", size(*l.Spacing))
					}
					if l.Between != nil {
						between = m.t.fill("between", "material", m.materialName(*l.Between))
					}
					text += " (" + ribs + "; " + between + ")"
				}
				source := ""
				switch {
				case l.Remainder:
					source = m.t.word["remainder"]
				case l.Thickness.Value != nil:
					source = property.SourceName(l.Source, lang)
				case !l.Counts():
					source = m.t.word["not_counted"]
				}
				rows = append(rows, []string{text, size(l.Thickness), source})
			}
			sum, complete := x.LayerSum()
			switch {
			case complete && x.Total != nil: // both, whichever the roof is drawn with
				rows = append(rows, []string{m.t.word["layers_sum"], m.length(sum), ""},
					[]string{m.t.word["roof_total"], size(*x.Total), property.SourceName(x.TotalSource, lang)})
			case complete:
				rows = append(rows, []string{m.t.word["total"], m.length(sum), ""})
			case x.Total != nil:
				rows = append(rows, []string{m.t.word["roof_total"], size(*x.Total), property.SourceName(x.TotalSource, lang)})
			default:
				rows = append(rows, []string{m.t.word["total"], "?", ""})
			}
			key := fmt.Sprint(rows)
			if slices.Contains(seen, key) {
				continue
			}
			seen = append(seen, key)
			title := m.t.fill("roof_layers", "name", m.roofName(r))
			result = append(result, table(title, []string{m.t.word["build_up_head"], "mm", m.t.word["source"]}, rows, []float64{120, 15, 45}))
		}
	}
	return result
}

func (m *Model) sectionDrawing(mark Marker, scale float64) *drawing {
	v := &section{standing: m.newStanding(frame{mark.P, mark.Look}, scale), mark: mark, used: usedPatterns{}}
	v.draw()
	word := m.t.word
	d := &drawing{
		canvas: v.Canvas, title: word["section"] + " " + mark.Letter + "–" + mark.Letter,
		name: "section-" + strings.ToLower(mark.Letter), storeys: m.storeyIDs(),
		blocks: []*Canvas{m.materialLegend(v.used, scale <= 50)}, notes: []string{word["foundation"]},
	}
	if extra := v.buildUps(); extra != nil {
		d.blocks = append(d.blocks, extra)
	}
	d.blocks = append(d.blocks, v.roofLayers()...)
	d.blocks = append(d.blocks, m.keyPlan(&mark, nil, ""))
	if v.ground == nil {
		d.notes = append(d.notes, word["terrain_unknown"])
	}
	if v.toCome {
		d.notes = append(d.notes, word["planned_surface_line"])
	}
	d.notes = append(d.notes, v.m.plannedNote(v.planned, 5)...)
	slices.Sort(v.notes)
	d.notes = slices.Concat(d.notes, m.roofNotes(), slices.Compact(v.notes), m.notShown())
	return d
}
