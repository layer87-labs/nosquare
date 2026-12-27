// Package heat estimates how much heat a measured house loses through its walls, windows, roof and floors, and what
// insulation would change. It is a rough estimate: air, thermal bridges and the sun are not in it. Whatever nobody has
// said stays unknown and is named instead of being filled in.
package heat

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/planning"
)

// Kinds of parts.
const (
	Wall       = "wall"
	InnerWall  = "inner_wall"
	Window     = "window"
	Door       = "door"
	RoofPart   = "roof"
	RoofWindow = "roof_window"
	Ceiling    = "ceiling"
	Floor      = "floor"
	Step       = "step"        // upright, between a higher and a lower roof or ceiling
	ShutterBox = "shutter_box" // not computed yet, a box in the wall counts as wall; the kind is there for its U-value
)

// What is on the other side of a part.
const (
	Outside           = "outside"
	Ground            = "ground"
	Loft              = "loft"
	Unheated          = "unheated" // a room of this house
	NeighbourHeated   = "neighbour_heated"
	NeighbourUnheated = "neighbour_unheated"
	Unknown           = "unknown"
)

const (
	leastPart = 0.005 // m²; less than that comes from rounding
	leastStep = 100.0 // mm; ceilings that differ by less count as one
	sliver    = 50.0  // mm; storeys drawn above each other never fit exactly
	thickest  = 800.0 // mm; what is farther from every room than that is no wall
	aside     = 5.0   // mm from a line, to ask what is on each side of it
	// The next two are assumptions of this program, from no publication.
	leastRise = 1000.0 // mm; storeys whose floors differ by less stand beside each other, not on each other
	mostSlab  = 1500.0 // mm from a ceiling to the floor above; with more there is air between, as below an overhang
	mostSides = 4      // storeys that stand against one place of an outer wall
)

// face is a piece of surface between a room and something else. Every piece is there once.
type face struct {
	kind   string
	object string
	// room is inside. beside is the room on the other side, if one is there; from its side the piece is besideObject.
	room, beside, besideObject string
	storeys                    bool // the other side is in a storey beside this one
	paired                     bool // on the other side is a part of this house, maybe one without a recorded room
	storey                     string
	side                       string   // letter of the side of the house
	direction                  *float64 // of the outside, counter-clockwise from the x axis
	other                      string   // what the model knows
	area                       float64  // m²
}

type cell struct {
	room  *geometry.Room // nil: a part of the storey of which no room is recorded
	shape plane.Shape
}

func (c *cell) id() string {
	if c.room == nil {
		return ""
	}
	return c.room.ID
}

// lid is a piece of what closes a cell on top.
type lid struct {
	cell    int
	kind    string // RoofPart, Ceiling, or empty where a storey stands on it
	roof    *geometry.Roof
	slope   *geometry.RoofPlane
	area    plane.Area
	surface plane.Plane
	open    bool // a ceiling with no roof recorded above it
	up      int  // the storey that stands on it
}

type level struct {
	storey    *geometry.Storey
	bottom    float64
	top       float64  // of its highest lid
	low, high plane.P2 // corners of the rectangle around it
	outline   plane.Shape
	under     []plane.Shape // what lies on storeys below
	areas     []plane.Area
	cells     []cell
	lids      []lid
	walls     []*geometry.Wall
}

type builder struct {
	*plane.Kit
	b      *building.Building
	g      *geometry.Geometry
	levels []*level // from below
	sides  []planning.Side
	faces  []face
	index  map[faceKey]int
	gaps   []Gap
	on     Gap             // what is worked on: it is left out when that cannot be computed
	lost   map[string]bool // what has been left out
}

type faceKey struct{ kind, object, room, beside, other string }

// Gap is something the areas do not contain.
type Gap struct {
	Object string `json:"object"`
	Name   string `json:"name"`
	// Why is outline, elevation, room, rooms, or floor: it is in the areas, but its other level is not. What could not be
	// computed is lost, and lost_window for a window whose area counts as roof.
	Why  string `json:"why"`
	Text string `json:"text"`
}

// outdoors reports whether a storey is nothing but a terrace or a balcony. It has no walls of its own, so nothing is missing.
func (w *builder) outdoors(s *geometry.Storey) bool {
	found := false
	for _, r := range w.g.Rooms {
		if r.Storey == s.ID && r.State != building.Removed {
			if !w.b.Registry.Outdoor(r.Type) {
				return false
			}
			found = true
		}
	}
	return found
}

func (w *builder) add(f face) {
	if f.area == 0 {
		return
	}
	key := faceKey{f.kind, f.object, f.room, f.beside, f.other}
	if i, ok := w.index[key]; ok {
		w.faces[i].area += f.area
		return
	}
	w.index[key] = len(w.faces)
	w.faces = append(w.faces, f)
}

// faces cuts the surface of all rooms of the house into pieces. Lengths are those of the outside of the house, inner walls
// belong half to each side, and heights run from floor to floor.
func faces(ctx context.Context, b *building.Building, g *geometry.Geometry) (*Surface, error) {
	kit := plane.NewKit(ctx)
	sides, lost := planning.Sides(g, ""), map[string]bool{}
	var gaps []Gap
	for {
		w := &builder{Kit: kit, b: b, g: g, sides: sides, index: map[faceKey]int{}, lost: lost}
		failed := kit.Try(w.all)
		if err := kit.Err(); err != nil {
			return nil, err
		}
		if failed == nil {
			w.faces = slices.DeleteFunc(w.faces, func(f face) bool { return f.area < leastPart })
			return &Surface{w.faces, append(w.gaps, gaps...), kit.Defects}, nil
		}
		// Storeys and rooms are cut out of each other, so everything is done again without the one that failed.
		if w.on.Object == "" || lost[w.on.Object] {
			return nil, failed
		}
		lost[w.on.Object], gaps = true, append(gaps, w.on)
	}
}

func (w *builder) all() {
	for _, s := range w.g.Storeys {
		if len(s.Rooms) == 0 || w.lost[s.ID] {
			continue
		}
		w.at(s.ID)
		switch {
		case w.outdoors(s):
		case s.Elevation.Value == nil:
			w.gaps = append(w.gaps, Gap{Object: s.ID, Why: "elevation"})
		case len(s.Outline) < 3:
			w.gaps = append(w.gaps, Gap{Object: s.ID, Why: "outline"})
		default:
			w.level(s)
		}
	}
	slices.SortStableFunc(w.levels, func(a, b *level) int { return cmp.Compare(a.bottom, b.bottom) })
	for i, l := range w.levels {
		w.at(l.storey.ID)
		w.lidsOf(i)
		w.measure(l)
	}
	for i, l := range w.levels {
		w.at(l.storey.ID)
		w.upright(i)
		w.between(i)
		w.above(i)
		w.below(i)
		w.openings(i)
	}
	w.roofWindows()
}

// at names the storey or room that is worked on, until something fails: that one is left out.
func (w *builder) at(id string) { w.working(id, "lost") }

func (w *builder) working(id, why string) {
	if w.Err() == nil {
		w.At(id)
		w.on = Gap{Object: id, Why: why}
	}
}

func (w *builder) together(cells []cell) plane.Shape {
	shapes := make([]plane.Shape, len(cells))
	for i, c := range cells {
		shapes[i] = c.shape
	}
	return w.Union(shapes...)
}

// level divides a storey among its rooms.
func (w *builder) level(s *geometry.Storey) {
	l := &level{storey: s, bottom: *s.Elevation.Value, outline: w.Sound(s.Outline)}
	for _, part := range s.OutlineParts {
		l.outline = w.Union(l.outline, w.Sound(part))
	}
	l.areas = l.outline.Areas()
	sum := 0.0
	for _, r := range w.g.Rooms {
		if r.Storey != s.ID || r.State == building.Removed || w.b.Registry.Outdoor(r.Type) || w.lost[r.ID] {
			continue
		}
		if len(r.Polygon) < 3 {
			w.gaps = append(w.gaps, Gap{Object: r.ID, Why: "room"})
			continue
		}
		if r.Floor != nil && slices.ContainsFunc(r.Floor.Facets, func(f []geometry.Point3) bool {
			return slices.ContainsFunc(f, func(p geometry.Point3) bool { return math.Abs(p[2]-l.bottom) >= leastStep })
		}) {
			w.gaps = append(w.gaps, Gap{Object: r.ID, Why: "floor"})
		}
		w.at(r.ID)
		if shape := w.Intersection(w.Sound(r.Polygon), l.outline); !shape.Empty() {
			sum += shape.Area()
			l.cells = append(l.cells, cell{r, shape})
		}
	}
	w.at(s.ID)
	all := w.together(l.cells)
	if sum > all.Area()+1e3 { // two rooms in one place: the first one has it
		for i := range l.cells {
			w.at(l.cells[i].id())
			for _, c := range l.cells[:i] {
				if c.shape.Near(l.cells[i].shape, 0) {
					l.cells[i].shape = w.Difference(l.cells[i].shape, c.shape)
				}
			}
		}
	}
	w.at(s.ID)
	free := w.Difference(l.outline, all)
	halves := make([][]plane.Shape, len(l.cells))
	for _, x := range w.g.Walls {
		if x.Storey != s.ID || x.State == building.Removed || len(x.Faces) != 2 {
			continue
		}
		l.walls = append(l.walls, x)
		for k := range x.Faces {
			own, line, opposite := x.Faces[k].Room, x.Faces[k].Line, x.Faces[1-k].Line
			if own == nil || len(line) < 2 || len(opposite) < 2 {
				continue
			}
			i := slices.IndexFunc(l.cells, func(c cell) bool { return c.id() == *own })
			if i < 0 {
				continue
			}
			share := 0.5
			if x.Faces[1-k].Room == nil {
				share = 1
			}
			first, last := line[0], line[len(line)-1]
			p, q := opposite[0], opposite[len(opposite)-1]
			if plane.Dist(first, p)+plane.Dist(last, q) > plane.Dist(first, q)+plane.Dist(last, p) {
				p, q = q, p
			}
			ring := append(plane.Ring(slices.Clone(line)), last.Add(share, q.Sub(last)), first.Add(share, p.Sub(first)))
			halves[i] = append(halves[i], w.Sound(ring))
		}
	}
	taken := make([]plane.Shape, len(l.cells)) // kept apart until the end: cutting each one out of all that is free takes long
	for i := range l.cells {
		w.at(l.cells[i].id())
		half := w.Intersection(w.Union(halves[i]...), free)
		for _, other := range taken[:i] {
			if other.Near(half, 0) {
				half = w.Difference(half, other)
			}
		}
		if taken[i] = half; !half.Empty() {
			l.cells[i].shape = w.Union(l.cells[i].shape, half)
		}
	}
	w.at(s.ID)
	free = w.Difference(free, w.Union(taken...))
	// what is left are the places where walls meet, and parts without a room
	for _, rest := range w.Parts(free) {
		type neighbour struct {
			cell int
			gap  float64
		}
		var near []neighbour
		for i, c := range l.cells {
			if c.shape.Near(rest, 500) {
				near = append(near, neighbour{i, c.shape.Gap(rest)})
			}
		}
		slices.SortStableFunc(near, func(a, b neighbour) int { return cmp.Compare(a.gap, b.gap) })
		touching := 0
		for touching < len(near) && near[touching].gap < 1 {
			touching++
		}
		steps := []float64{100, 200, 500}
		if touching == 1 {
			steps = []float64{thickest}
		}
		for _, step := range steps {
			for _, n := range near[:touching] {
				if rest.Empty() {
					break
				}
				if part := w.Intersection(w.Offset(l.cells[n.cell].shape, step), rest); !part.Empty() {
					l.cells[n.cell].shape, rest = w.Union(l.cells[n.cell].shape, part), w.Difference(rest, part)
				}
			}
		}
		if rest.Empty() {
			continue
		}
		if len(near) == 0 || rest.Area() > 0.5e6 {
			l.cells = append(l.cells, cell{shape: rest})
			continue
		}
		l.cells[near[0].cell].shape = w.Union(l.cells[near[0].cell].shape, rest)
	}
	w.levels = append(w.levels, l)
}

// ceilingOf is the highest place of the ceiling of a room, or nil.
func ceilingOf(r *geometry.Room, bottom float64) *float64 {
	if r == nil {
		return nil
	}
	top := math.Inf(-1)
	if r.Ceiling != nil {
		for _, f := range r.Ceiling.Facets {
			for _, p := range f {
				top = max(top, p[2])
			}
		}
	}
	if math.IsInf(top, -1) {
		if r.ClearHeight.Max <= 0 {
			return nil
		}
		top = bottom + r.ClearHeight.Max
	}
	return &top
}

// opened leaves out strips that are narrower than two slivers.
func (w *builder) opened(s plane.Shape) plane.Shape {
	if s.Empty() {
		return s
	}
	return w.Intersection(w.Offset(w.Offset(s, -sliver), sliver+1), s)
}

// measure finds the box a storey is in.
func (w *builder) measure(l *level) {
	l.low, l.high = l.outline.Bounds()
	l.top = l.bottom
	for _, x := range l.lids {
		for _, ring := range x.area {
			for _, p := range ring {
				l.top = max(l.top, x.surface.Z(p))
			}
		}
	}
}

func level0(z float64) plane.Plane { return plane.Plane{C: z} }

// lidsOf says what closes the rooms of a storey on top: the storey above, a slope of the roof or a ceiling.
func (w *builder) lidsOf(i int) {
	l := w.levels[i]
	for n, c := range l.cells {
		w.at(cmp.Or(c.id(), l.storey.ID))
		add := func(s plane.Shape, x lid) {
			x.cell = n
			for _, a := range s.Areas() {
				if a.Size() > 1e3 {
					x.area = a
					l.lids = append(l.lids, x)
				}
			}
		}
		open := c.shape
		limit := ceilingOf(c.room, l.bottom)
		if limit == nil {
			for _, other := range l.cells {
				if z := ceilingOf(other.room, l.bottom); z != nil && (limit == nil || *z > *limit) {
					limit = z
				}
			}
		}
		for k := i + 1; k < len(w.levels) && !open.Empty(); k++ {
			next := w.levels[k]
			if next.bottom-l.bottom < leastRise || limit != nil && next.bottom-*limit > mostSlab || !next.outline.Near(open, 0) {
				continue
			}
			free := w.opened(w.Difference(open, next.outline))
			covered := w.Difference(open, free)
			add(covered, lid{surface: level0(next.bottom), up: k})
			next.under = append(next.under, covered)
			open = free
		}
		if open.Empty() {
			continue
		}
		if limit == nil {
			why := "elevation"
			if c.room == nil {
				why = "rooms"
			}
			w.gaps = append(w.gaps, Gap{Object: cmp.Or(c.id(), l.storey.ID), Why: why})
			continue
		}
		type under struct {
			roof  *geometry.Roof
			slope *geometry.RoofPlane
			fit   plane.Plane
			shape plane.Shape
			z     float64
		}
		var all []under
		for _, r := range w.g.Roofs {
			if r.State == building.Removed || r.State == building.Planned {
				continue
			}
			for k := range r.Planes {
				p := &r.Planes[k]
				u := under{roof: r, slope: p, fit: p.Soffit(), shape: plane.Polygon(plane.PlanRing(p.Ring))}
				if !u.shape.Near(open, 0) {
					continue
				}
				u.shape = w.Intersection(u.shape, open)
				at, ok := u.shape.Centroid()
				if !ok || u.shape.Area() < 1e3 {
					continue
				}
				if u.z = plane.R1(u.fit.Z(at)); u.z > l.bottom+300 {
					all = append(all, u)
				}
			}
		}
		slices.SortStableFunc(all, func(a, b under) int { return cmp.Compare(a.z, b.z) })
		low, high := open.Bounds()
		cover := func(u under, here plane.Shape) {
			open = w.Difference(open, here)
			roof := lid{kind: RoofPart, roof: u.roof, slope: u.slope, surface: u.fit}
			if u.slope.Pitch < 10 && u.z-*limit < 1000 { // a flat roof with its ceiling
				add(here, roof)
				return
			}
			below := w.Intersection(here, u.fit.Below(*limit, low, high))
			add(below, roof)
			add(w.Difference(here, below), lid{kind: Ceiling, surface: level0(*limit)})
		}
		for _, u := range all {
			if here := w.Intersection(u.shape, open); !here.Empty() {
				cover(u, here)
			}
		}
		if len(all) > 0 && !open.Empty() { // a roof that ends a finger's breadth before the wall goes on to it
			for _, strip := range w.Parts(w.Difference(open, w.opened(open))) {
				near, gap := -1, sliver
				for k, u := range all {
					if d := u.shape.Gap(strip); d < gap {
						near, gap = k, d
					}
				}
				if near >= 0 {
					cover(all[near], strip)
				}
			}
		}
		add(open, lid{kind: Ceiling, surface: level0(*limit), open: true})
	}
}

// lidAt finds the lid above a place, -1 without one.
func (l *level) lidAt(p plane.P2) int {
	return slices.IndexFunc(l.lids, func(x lid) bool { return x.area.Contains(p) })
}

// nearLid is lidAt for a place that may lie a little outside.
func (l *level) nearLid(p plane.P2) int {
	if i := l.lidAt(p); i >= 0 {
		return i
	}
	best, gap := -1, 2*sliver
	for i, x := range l.lids {
		for _, r := range x.area {
			if _, d := r.Nearest(p); d < gap {
				best, gap = i, d
			}
		}
	}
	return best
}

// runs cuts a line where the answer of a question changes along it.
func runs[T comparable](p, q plane.P2, ask func(plane.P2) T, use func(from, to plane.P2, answer T)) {
	length := plane.Dist(p, q)
	if length < 0.1 {
		return
	}
	d := q.Sub(p)
	at := func(t float64) plane.P2 { return p.Add(t, d) }
	n := int(math.Ceil(length / 50))
	start, before, answer := 0.0, 0.5/float64(n), ask(at(0.5/float64(n)))
	for i := 1; i < n; i++ {
		t := (float64(i) + 0.5) / float64(n)
		now := ask(at(t))
		if now == answer {
			before = t
			continue
		}
		low, high := before, t
		for (high-low)*length > 0.01 {
			if mid := (low + high) / 2; ask(at(mid)) == answer {
				low = mid
			} else {
				high = mid
			}
		}
		cut := (low + high) / 2
		use(at(start), at(cut), answer)
		start, before, answer = cut, t, now
	}
	use(at(start), at(1), answer)
}

// integrate adds up a height along a line, in m².
func integrate(p, q plane.P2, height func(plane.P2) float64) float64 {
	length, d := plane.Dist(p, q), q.Sub(p)
	n := int(math.Ceil(length/25)) + 1
	sum := 0.0
	for i := range n {
		sum += height(p.Add((float64(i)+0.5)/float64(n), d))
	}
	return sum / float64(n) * length / 1e6
}

// place is what is known about a place on the outline of a storey.
type place struct {
	cell, lid int
	wall      string
	beside    [mostSides]neighbour // what stands against it from outside
	count     int
}

// neighbour is a storey that stands against the outer wall of another one. Step: a storey below that goes on under this one and
// ends lower than its floor there; the wall then begins at its lid.
type neighbour struct {
	level, lid int
	step       bool
}

func (w *builder) place(i int, p, out plane.P2) place {
	l := w.levels[i]
	in := p.Add(-aside, out)
	r := place{cell: -1, lid: l.nearLid(in)}
	if r.lid >= 0 {
		r.cell = l.lids[r.lid].cell
	}
	beyond := p.Add(2*sliver, out)
	for k, o := range w.levels {
		if k == i || r.count == mostSides || o.bottom >= l.top || beyond[0] < o.low[0] || beyond[1] < o.low[1] || beyond[0] > o.high[0] || beyond[1] > o.high[1] {
			continue
		}
		n := o.lidAt(beyond)
		if n < 0 || o.lids[n].kind == "" && o.lids[n].surface.C <= l.bottom {
			continue
		}
		step := false
		if o.lids[n].kind != "" && k < i {
			m := o.lidAt(in)
			step = m >= 0 && o.lids[m].kind == "" && o.lids[m].up == i
		}
		if step || o.top > l.bottom {
			r.beside[r.count] = neighbour{k, n, step}
			r.count++
		}
	}
	if r.cell >= 0 {
		r.wall = l.wallAt(p, plane.Left(out), l.cells[r.cell].id(), "")
	}
	return r
}

// wallAt is the wall of a room next to a place that runs along it: an outer one, or the one to another room. Asked for the room itself it is the
// next inner wall: where walls meet, two rooms touch that have none together.
func (l *level) wallAt(p, along plane.P2, room, other string) string {
	best, gap := "", 1500.0
	for _, x := range l.walls {
		inside, far := -1, -1
		for k, f := range x.Faces {
			switch {
			case f.Room != nil && *f.Room == room:
				inside = k
			case f.Room == nil && other == "", f.Room != nil && (*f.Room == other || room == other):
				far = k
			}
		}
		if inside < 0 || far < 0 || len(x.Faces[far].Line) < 2 {
			continue
		}
		line := plane.Line(x.Faces[far].Line)
		if u := plane.Unit(line[0], line[len(line)-1]); math.Abs(u.Dot(along)) < 0.7 {
			continue
		}
		if d := line.Distance(p); plane.Round(d, 3) < plane.Round(gap, 3) {
			best, gap = x.ID, d
		}
	}
	return best
}

// divided reports whether a wall is recorded between two rooms.
func (l *level) divided(one, two string) bool {
	return slices.ContainsFunc(l.walls, func(x *geometry.Wall) bool {
		a, b := x.Faces[0].Room, x.Faces[1].Room
		return a != nil && b != nil && (*a == one && *b == two || *a == two && *b == one)
	})
}

// span is from where to where the wall goes at a place on the outline.
func (w *builder) span(i int, at *place, p plane.P2) (low, high float64) {
	l := w.levels[i]
	low, high = l.bottom, l.bottom
	if at.lid >= 0 {
		high = l.lids[at.lid].surface.Z(p)
	}
	for _, x := range at.beside[:at.count] {
		if x.step {
			low = min(low, w.levels[x.level].lids[x.lid].surface.Z(p))
		}
	}
	return low, max(low, high)
}

// within divides the wall at a place on the outline, as far as it lies between two heights: what is outside, what stands in the
// ground, and what stands against other storeys.
func (w *builder) within(i int, at *place, p plane.P2, from, to float64) (outside, earth float64, shared [mostSides]float64) {
	low, high := w.span(i, at, p)
	ground := low + w.earth(low, high)
	part := func(a, b float64) float64 { return max(min(b, to)-max(a, from), 0) }
	outside, earth = part(ground, high), part(low, ground)
	for k, x := range at.beside[:at.count] {
		o := w.levels[x.level]
		a, b := max(low, o.bottom), min(high, o.lids[x.lid].surface.Z(p))
		if b <= a {
			continue
		}
		shared[k] = part(a, b)
		outside -= part(max(a, ground), b)
		earth -= part(a, min(b, ground))
	}
	return outside, earth, shared
}

func (w *builder) ground() *float64 {
	if q := w.g.Building.Ground; q != nil {
		return q.Value
	}
	return nil
}

// earth is how much of a wall stands in the ground. A plinth does not count.
func (w *builder) earth(low, high float64) float64 {
	if g := w.ground(); g != nil && *g-low >= 200 {
		return min(*g, high) - low
	}
	return 0
}

// outward is the direction away from the storey, at a side of its outline.
func (l *level) outward(p, q plane.P2) plane.P2 {
	out := plane.Left(plane.Unit(p, q))
	if slices.ContainsFunc(l.areas, func(a plane.Area) bool { return a.Contains(plane.Mid(p, q).Add(aside, out)) }) {
		return plane.P2{-out[0], -out[1]}
	}
	return out
}

// upright adds the outer walls, without cutting out windows yet.
func (w *builder) upright(i int) {
	l := w.levels[i]
	for _, line := range plane.Outlines(l.areas) {
		for k := 1; k < len(line); k++ {
			p, q := line[k-1], line[k]
			if plane.Dist(p, q) < 0.1 {
				continue
			}
			out := l.outward(p, q)
			side, direction := w.sideOf(plane.Mid(p, q), out), degrees(out)
			runs(p, q, func(at plane.P2) place { return w.place(i, at, out) }, func(from, to plane.P2, at place) {
				if at.cell < 0 {
					return
				}
				f := face{kind: Wall, object: cmp.Or(at.wall, l.storey.ID+"/side-"+cmp.Or(side, "0")), room: l.cells[at.cell].id(), storey: l.storey.ID,
					side: side, direction: &direction}
				inf := math.Inf(1)
				f.area = integrate(from, to, func(p plane.P2) float64 { free, _, _ := w.within(i, &at, p, -inf, inf); return free })
				w.add(f)
				f.other = Ground
				f.area = integrate(from, to, func(p plane.P2) float64 { _, earth, _ := w.within(i, &at, p, -inf, inf); return earth })
				w.add(f)
				for k, x := range at.beside[:at.count] {
					if x.level < i { // it has added the wall already
						continue
					}
					o := w.levels[x.level]
					room := o.cells[o.lids[x.lid].cell].id()
					theirs := cmp.Or(o.wallAt(plane.Mid(from, to), plane.Left(out), room, ""), f.object)
					w.add(face{kind: InnerWall, object: cmp.Or(at.wall, theirs), besideObject: theirs, room: f.room, beside: room, paired: true, storeys: true, storey: l.storey.ID,
						area: integrate(from, to, func(p plane.P2) float64 { _, _, shared := w.within(i, &at, p, -inf, inf); return shared[k] })})
				}
			})
		}
	}
}

// between adds the walls between rooms, and the upright pieces where one ceiling or roof ends above another.
func (w *builder) between(i int) {
	l := w.levels[i]
	type beside struct {
		lid  int
		wall string
	}
	for n, a := range l.lids {
		for _, line := range plane.Outlines([]plane.Area{a.area}) {
			for k := 1; k < len(line); k++ {
				p, q := line[k-1], line[k]
				if plane.Dist(p, q) < 0.1 {
					continue
				}
				out := plane.Left(plane.Unit(p, q))
				if a.area.Contains(plane.Mid(p, q).Add(aside, out)) {
					out = plane.P2{-out[0], -out[1]}
				}
				ask := func(at plane.P2) beside {
					m := l.lidAt(at.Add(aside, out))
					if m <= n { // every pair once
						return beside{lid: -1}
					}
					r := beside{lid: m}
					if one, two := l.cells[a.cell].id(), l.cells[l.lids[m].cell].id(); one != two && one != "" && two != "" {
						r.wall = l.wallAt(at, plane.Left(out), one, two)
					}
					return r
				}
				runs(p, q, ask, func(from, to plane.P2, at beside) {
					if at.lid < 0 {
						return
					}
					b := l.lids[at.lid]
					one, two := l.cells[a.cell].id(), l.cells[b.cell].id()
					// where walls meet, the line between two rooms goes a finger's breadth across the wall: that is no wall
					jog := at.wall == "" && plane.Dist(from, to) < thickest/2 && l.divided(one, two)
					if a.cell != b.cell && !jog {
						object := cmp.Or(at.wall, l.wallAt(from, plane.Left(out), one, one), l.wallAt(from, plane.Left(out), two, two), l.storey.ID+"/inside")
						w.add(face{kind: InnerWall, object: object, room: one, beside: two, besideObject: object, paired: true, storey: l.storey.ID,
							area: integrate(from, to, func(p plane.P2) float64 { return max(min(a.surface.Z(p), b.surface.Z(p))-l.bottom, 0) })})
					}
					if a.kind == "" || b.kind == "" { // the wall of the storey above begins there
						return
					}
					for _, x := range [][2]lid{{a, b}, {b, a}} {
						upper, lower := x[0], x[1]
						area := integrate(from, to, func(p plane.P2) float64 {
							if d := upper.surface.Z(p) - lower.surface.Z(p); d >= leastStep {
								return d
							}
							return 0
						})
						f := face{kind: Step, room: l.cells[upper.cell].id(), storey: l.storey.ID, area: area, other: lower.other()}
						if f.object = f.room + "/step"; upper.roof != nil {
							f.object = upper.roof.ID + "/cheeks"
						}
						w.add(f)
					}
				})
			}
		}
	}
}

// other is what the model knows about the other side of a lid.
func (x *lid) other() string {
	switch {
	case x.kind == RoofPart:
		return Outside
	case x.kind == Ceiling && !x.open:
		return Loft
	}
	return ""
}

func name(room, storey, part string) string { return cmp.Or(room, storey) + "/" + part }

// above adds roofs, ceilings and the floors between two storeys.
func (w *builder) above(i int) {
	l := w.levels[i]
	covered := map[[2]int][]plane.Area{}
	for _, x := range l.lids {
		room := l.cells[x.cell].id()
		switch x.kind {
		case RoofPart:
			f := face{kind: RoofPart, object: x.roof.ID + "/" + x.slope.ID, room: room, storey: l.storey.ID, other: Outside, direction: x.slope.Azimuth,
				area: x.area.Size() / 1e6 * math.Hypot(1, x.surface.Gradient())}
			if x.roof.Type == "core:skylight" {
				f.kind = RoofWindow
			}
			w.add(f)
		case Ceiling:
			w.add(face{kind: Ceiling, object: name(room, l.storey.ID, "ceiling"), room: room, storey: l.storey.ID, other: x.other(), area: x.area.Size() / 1e6})
		default:
			key := [2]int{x.cell, x.up}
			covered[key] = append(covered[key], x.area)
		}
	}
	for n := range l.cells {
		for k := i + 1; k < len(w.levels); k++ {
			shape := plane.Collect(covered[[2]int{n, k}])
			if shape.Empty() {
				continue
			}
			up := w.levels[k]
			for _, c := range up.cells {
				if !c.shape.Near(shape, 0) {
					continue
				}
				area := w.Intersection(shape, c.shape).Area() / 1e6
				low, high := l.cells[n].id(), c.id()
				w.add(face{kind: Ceiling, object: name(low, l.storey.ID, "ceiling"), room: low, beside: high, paired: true,
					besideObject: name(high, up.storey.ID, "floor"), storey: l.storey.ID, area: area})
			}
		}
	}
}

// below adds the floors with no storey under them.
func (w *builder) below(i int) {
	l := w.levels[i]
	other := ""
	if g := w.ground(); g != nil && l.bottom-*g < 1000 || g == nil && l.bottom-w.levels[0].bottom < leastRise {
		other = Ground
	}
	for _, c := range l.cells {
		free := c.shape
		cut := false
		for _, u := range l.under {
			if u.Near(free, 0) {
				free, cut = w.Difference(free, u), true
			}
		}
		if cut {
			free = w.opened(free)
		}
		w.add(face{kind: Floor, object: name(c.id(), l.storey.ID, "floor"), room: c.id(), storey: l.storey.ID, other: other, area: free.Area() / 1e6})
	}
}

// openings cuts windows and doors out of the walls they are in.
func (w *builder) openings(i int) {
	l := w.levels[i]
	for _, o := range w.g.Openings {
		walls := o.Walls
		if len(walls) == 0 {
			walls = []string{o.Wall}
		}
		if o.State == building.Removed || o.State == building.Planned {
			continue
		}
		for _, x := range l.walls {
			if !slices.Contains(walls, x.ID) {
				continue
			}
			p, q := o.QuadOutside[0].Plan(), o.QuadOutside[1].Plan()
			low, high := o.QuadOutside[0][2], o.QuadOutside[3][2]
			if low >= high || plane.Dist(p, q) < 1 {
				continue
			}
			kind := Door
			if glazed(o.Type) {
				kind = Window
			}
			// the pieces of this wall
			for n := range w.faces {
				f := &w.faces[n]
				across := f.kind == InnerWall && f.besideObject == x.ID && f.object != x.ID // the wall of the storey beside
				if f.object != x.ID && !across || f.kind != Wall && f.kind != InnerWall || f.area <= 0 {
					continue
				}
				if f.storeys {
					if _, done := w.index[faceKey{kind, o.ID, f.room, f.beside, f.other}]; done { // it is in both walls
						continue
					}
				}
				area := integrate(p, q, func(at plane.P2) float64 {
					if f.kind == InnerWall && !f.storeys {
						to := l.bottom
						if k := l.nearLid(at); k >= 0 {
							to = l.lids[k].surface.Z(at)
						}
						return max(min(high, to)-max(low, l.bottom), 0)
					}
					on, out := l.onOutline(at)
					where := w.place(i, on, out)
					if where.cell < 0 {
						return 0
					}
					room := l.cells[where.cell].id()
					outside, earth, shared := w.within(i, &where, on, low, high)
					switch {
					case f.storeys:
						sum := 0.0
						for k, x := range where.beside[:where.count] {
							o := w.levels[x.level]
							if other := o.cells[o.lids[x.lid].cell].id(); room == f.room && other == f.beside || room == f.beside && other == f.room {
								sum += shared[k]
							}
						}
						return sum
					case room != f.room:
						return 0
					case f.other == Ground:
						return earth
					}
					return outside
				})
				if area = min(area, f.area); area < leastPart {
					continue
				}
				f.area -= area
				cut := *f
				cut.kind, cut.object, cut.area = kind, o.ID, area
				if cut.other == Ground { // a window in the ground has a shaft in front of it
					cut.other = Outside
				}
				if cut.besideObject != "" {
					cut.besideObject = o.ID
				}
				w.add(cut)
			}
		}
	}
}

func glazed(kind string) bool {
	return kind == "core:window" || kind == "core:glass_wall" || kind == "core:curtain_wall"
}

// onOutline is the next place on the outline of a storey and the direction out of the house there.
func (l *level) onOutline(p plane.P2) (at, out plane.P2) {
	gap := math.Inf(1)
	for _, line := range plane.Outlines(l.areas) {
		for k := 1; k < len(line); k++ {
			a, b := line[k-1], line[k]
			if plane.Dist(a, b) < 0.1 {
				continue
			}
			on, d := plane.Ring{a, b}.Nearest(p)
			if d < gap {
				at, gap, out = on, d, l.outward(a, b)
			}
		}
	}
	return at, out
}

// roofWindows cuts the windows out of the slopes over rooms. One over a cold loft is no part of the heated house.
func (w *builder) roofWindows() {
	for _, e := range w.g.Elements {
		if w.lost[e.ID] || e.On == nil || e.Size[0] <= 0 || e.Size[1] <= 0 || e.State != "" && e.State != building.Existing && e.State != building.UnderConstruction {
			continue
		}
		w.working(e.ID, "lost_window")
		var middle plane.P2
		cut := false
		for _, r := range w.g.Roofs {
			for _, p := range r.Planes {
				for _, h := range p.Holes {
					if r.ID == e.On.Roof && p.ID == e.On.Plane && len(h) == 4 && plane.Dist(plane.Mid(h[0].Plan(), h[1].Plan()), e.Position.Plan()) < 5 {
						middle, cut = plane.Mid(h[0].Plan(), h[2].Plan()), true
					}
				}
			}
		}
		if !cut {
			continue
		}
		for _, l := range w.levels {
			k := l.lidAt(middle)
			if k < 0 || l.lids[k].roof == nil || l.lids[k].roof.ID != e.On.Roof || l.lids[k].slope.ID != e.On.Plane {
				continue
			}
			room := l.cells[l.lids[k].cell].id()
			n, ok := w.index[faceKey{RoofPart, e.On.Roof + "/" + e.On.Plane, room, "", Outside}]
			if !ok {
				continue
			}
			f := w.faces[n]
			f.kind, f.object, f.area = RoofWindow, e.ID, min(e.Size[0]*e.Size[1]/1e6, f.area)
			w.faces[n].area -= f.area
			w.add(f)
		}
	}
}

func degrees(v plane.P2) float64 {
	d := plane.Round(math.Atan2(v[1], v[0])*180/math.Pi, 1)
	if d < 0 {
		d += 360
	}
	return d
}

// sideOf is the side of the house that looks the same way, the nearest one if there are several, or empty.
func (w *builder) sideOf(at, out plane.P2) string {
	letter, best := "", math.Inf(1)
	for _, s := range w.sides {
		p, q := plane.P2(s.From), plane.P2(s.To)
		u := plane.Unit(p, q)
		if out.Dot(plane.P2{u[1], -u[0]}) < math.Cos(30*math.Pi/180) {
			continue
		}
		if d := plane.Round(plane.SegmentDistance(at, p, q), 0); d < best {
			letter, best = s.Letter, d
		}
	}
	return letter
}
