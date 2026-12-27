package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// front is a piece of a wall, or an opening in it, that stands between two roofs.
type front struct {
	storey string
	ring   plane.Ring
}

// absent says of a wall or roof that it has no part in how another roof is built, and closes nothing below it: one that is
// only planned, or that is removed. A planned roof rests on what will be there, and one that is removed on what was.
func absent(wall building.State, roof *Roof) bool {
	return wall == building.Removed && roof.State != building.Removed || wall == building.Planned && roof.State != building.Planned
}

// closes says of a wall or roof whether it counts below a roof. planned: in the house with the plan.
func closes(wall building.State, roof *Roof, planned bool) bool {
	return !absent(wall, roof) || planned && wall == building.Planned
}

// fronts are the walls that stand below a roof and go up past the lower one. Above one that is too low the gap is closed
// too. planned: also walls that are only planned.
func (w *work) fronts(roof *Roof, shape plane.Shape, lower lowerRoof, planned bool) []front {
	reach := w.Offset(lower.shape, leansTo)
	return w.wallsBelow(roof, shape, planned, func(ring plane.Ring, top []Point3) bool {
		end := plane.Fit(top)
		at := w.Intersection(plane.Polygon(ring), reach) // elsewhere there is no lower roof
		return at.Empty() || slices.ContainsFunc(at.Outline(), func(p Point2) bool { return end.Z(p) > lower.top.Z(p)+10 })
	})
}

// wallsBelow are the walls below a roof, and their openings, that go up as far as reaches wants it.
func (w *work) wallsBelow(roof *Roof, shape plane.Shape, planned bool, reaches func(plane.Ring, []Point3) bool) []front {
	var result []front
	add := func(storey string, ring plane.Ring, top []Point3) {
		if ring.DoubleArea() < 0 {
			slices.Reverse(ring)
		}
		if len(ring) > 2 && ring.Simple() && plane.Polygon(ring).Near(shape, 0) && reaches(ring, top) {
			result = append(result, front{storey, ring})
		}
	}
	openings := map[string][]*Opening{}
	for _, o := range w.out.Openings {
		openings[o.Wall] = append(openings[o.Wall], o)
	}
	for _, x := range w.out.Walls {
		if !w.levelKnown(x.Storey) || !closes(x.State, roof, planned) {
			continue
		}
		for _, s := range x.Solids {
			add(x.Storey, plane.PlanRing(s.Bottom), s.Top)
		}
		for _, o := range openings[x.ID] { // one that goes up to the roof has no wall above it
			add(x.Storey, openingRing(o), []Point3{o.QuadInside[3], o.QuadInside[2], o.QuadOutside[2], o.QuadOutside[3]})
		}
	}
	return result
}

// openingRing is where an opening is in the plan.
func openingRing(o *Opening) plane.Ring {
	ring := plane.PlanRing([]Point3{o.QuadInside[0], o.QuadInside[1], o.QuadOutside[1], o.QuadOutside[0]})
	if ring.DoubleArea() < 0 {
		slices.Reverse(ring)
	}
	return ring
}

// overhang is the part of a roof that hangs out over a lower plane, in front of the walls below it.
type overhang struct {
	shape   plane.Shape
	under   []edgeShape // strips in the walls behind an edge, as thick as a cheek
	back    []edgeShape // close the way from the edge back to the end of a wall behind it, past which nothing else stands
	deepest float64
}

// edgeShape belongs to an edge of a roof, from one place on it to another.
type edgeShape struct {
	from, to Point2
	shape    plane.Shape
}

// along is where it lies on an edge of a plane that starts at a, or nothing when it belongs to another edge.
func (x edgeShape) along(a, u Point2) (from, to float64, ok bool) {
	p, q := x.from.Sub(a), x.to.Sub(a)
	if math.Abs(p.Cross(u)) > 1 || math.Abs(q.Cross(u)) > 1 || q.Dot(u) < p.Dot(u) {
		return 0, 0, false
	}
	return p.Dot(u), q.Dot(u), true
}

// lowerRoof is the roof plane below an overhang. It ends at the edge of its shape; past that there is only its plane.
type lowerRoof struct {
	shape  plane.Shape
	top    plane.Plane
	roofed plane.Shape                // where other roofs lie above it, side by side with the one that hangs over
	below  func(Point2) []plane.Plane // the tops of all roofs at a place that lie below the one that hangs over
}

// cover is a part of the edge of a roof with a wall behind it: from and to along the edge, near and far are how deep the
// wall stands there.
type cover struct {
	from, to  float64
	near, far float64
	storey    string
	flush     bool // it stands at the edge itself; it only tells where a wall behind it begins to stand further back
}

func (c *cover) depth(s float64) float64 {
	return c.near + (c.far-c.near)*(s-c.from)/(c.to-c.from)
}

// overhang finds the walls behind the outer edges of a roof that one sees from outside, looking in under the roof. An
// inner wall is none of them: in front of it there is a room, open up into the roof above.
func (w *work) overhang(ring plane.Ring, fronts []front, lower lowerRoof, state building.State) *overhang {
	result := &overhang{}
	if len(fronts) == 0 {
		return result
	}
	covers := make([][]cover, len(ring))
	walls := make([]plane.Shape, len(fronts))
	for i, f := range fronts {
		walls[i] = w.Sound(f.ring)
	}
	standing := w.Union(walls...)
	closed := w.Offset(standing, 2).Areas() // no gap where two walls meet
	at := func(i int, along, depth float64) Point2 {
		a, u := ring[i], plane.Unit(ring[i], ring[(i+1)%len(ring)])
		return a.Add(along, u).Add(depth, plane.Left(u))
	}
	reach := w.Offset(lower.shape, leansTo)
	for i := range ring {
		covers[i] = withoutSteps(w.covers(ring, i, fronts, lower, state), func(s, from, to float64) bool {
			_, free := plane.Line{at(i, s, from), at(i, s, to)}.Split(closed)
			return len(free) == 0
		})
		covers[i] = slices.DeleteFunc(covers[i], func(c cover) bool { return c.flush })
		covers[i] = slices.DeleteFunc(covers[i], func(c cover) bool { // does not stand on or at the lower roof, anywhere along its length
			face := w.Sound(plane.Ring{at(i, c.from, c.near), at(i, c.to, c.far), at(i, c.to, c.far+1), at(i, c.from, c.near+1)})
			return w.Intersection(face, reach).Empty()
		})
	}
	closeBack := func(i int, s, side, depth float64) {
		if depth > cheek+1 {
			result.back = append(result.back, edgeShape{at(i, s, 0), at(i, s, 0), w.Sound(plane.Ring{at(i, s, cheek), at(i, s+side*cheek, cheek), at(i, s+side*cheek, depth), at(i, s, depth)})})
		}
	}
	joined := make([][2]bool, len(ring)) // the first and the last wall behind an edge meet that of the next edge
	var open []plane.Shape
	for i, own := range covers {
		var walls []plane.Shape
		for _, c := range own {
			open = append(open, w.Sound(plane.Ring{at(i, c.from, 0), at(i, c.to, 0), at(i, c.to, c.far), at(i, c.from, c.near)}))
			walls = append(walls, w.Sound(plane.Ring{at(i, c.from, c.near), at(i, c.to, c.far), at(i, c.to, c.far+cheek), at(i, c.from, c.near+cheek)}))
			result.deepest = max(result.deepest, c.near, c.far)
		}
		if len(walls) > 0 {
			result.under = append(result.under, edgeShape{ring[i], ring[(i+1)%len(ring)], w.Intersection(w.Union(walls...), standing)})
		}
		// where the roof hangs over a corner of the house, the corner belongs to both sides
		j := (i + 1) % len(ring)
		if next := covers[j]; len(own) > 0 && len(next) > 0 {
			c, d := own[len(own)-1], next[0]
			corner := at(i, c.to, c.far)
			if plane.Dist(corner, at(j, d.from, d.near)) <= cheek {
				open = append(open, w.Sound(plane.Ring{at(i, c.to, 0), ring[j], at(j, d.from, 0), corner}))
				joined[i][1], joined[j][0] = true, true
			}
		}
	}
	for i, own := range covers {
		length := plane.Dist(ring[i], ring[(i+1)%len(ring)])
		for k, c := range own {
			if first := k == 0; (first && c.from > 0 && !joined[i][0]) || !first && own[k-1].to < c.from {
				closeBack(i, c.from, -1, c.near)
			}
			if last := k == len(own)-1; (last && c.to < length && !joined[i][1]) || !last && c.to < own[k+1].from {
				closeBack(i, c.to, 1, c.far)
			}
		}
	}
	result.shape = w.Union(open...)
	return result
}

// withoutSteps leaves out the walls that stand further back than the one beside them when no wall closes the step between
// the two, as beside a dormer whose side wall is missing or too low: there the gap is closed at the edge of the roof.
func withoutSteps(covers []cover, closed func(s, from, to float64) bool) []cover {
	open := make([]bool, len(covers))
	drop := func(k, step int) { // with what goes on from it at the same depth
		for open[k] = true; k+step >= 0 && k+step < len(covers); k += step {
			a, b := covers[min(k, k+step)], covers[max(k, k+step)]
			if b.from-a.to > 0.5 || math.Abs(a.far-b.near) > 2 {
				return
			}
			open[k+step] = true
		}
	}
	for k := 1; k < len(covers); k++ {
		a, b := covers[k-1], covers[k]
		at := b.from
		if b.near > a.far { // where the nearer one ends
			at = a.to
		}
		switch step := b.near - a.far; {
		case math.Abs(step) <= 2 || closed(at, min(a.far, b.near), max(a.far, b.near)):
		case step > 0:
			drop(k, 1)
		default:
			drop(k-1, -1)
		}
	}
	var result []cover
	for k, c := range covers {
		if !open[k] {
			result = append(result, c)
		}
	}
	return result
}

// covers are the parts of an edge with a wall behind it, in order along the edge.
func (w *work) covers(ring plane.Ring, i int, fronts []front, lower lowerRoof, state building.State) []cover {
	a, b := ring[i], ring[(i+1)%len(ring)]
	u, length := plane.Unit(a, b), plane.Dist(a, b)
	n := plane.Left(u)
	var seen []cover
	var marks []float64
	for _, f := range fronts {
		for k, p := range f.ring {
			q := f.ring[(k+1)%len(f.ring)]
			if plane.Unit(p, q).Dot(u) < 0.2 { // the end of a wall, or its other face
				continue
			}
			c := cover{p.Sub(a).Dot(u), q.Sub(a).Dot(u), p.Sub(a).Dot(n), q.Sub(a).Dot(n), f.storey, false}
			from, to := max(c.from, 0), min(c.to, length)
			if to-from < 1 {
				continue
			}
			c.from, c.to, c.near, c.far = from, to, c.depth(from), c.depth(to)
			middle := (from + to) / 2
			if low, high := min(c.near, c.far), max(c.near, c.far); low > -cheek && high < 1 {
				c.near, c.far, c.flush = 0, 0, true
			} else if low < 1 || !ring.Contains(a.Add(middle, u).Add(c.depth(middle), n)) {
				continue
			}
			seen, marks = append(seen, c), append(marks, from, to)
		}
	}
	slices.Sort(marks)
	// where the edge ends in front of the eaves of the lower roof, nothing can be closed below the next edge there
	before, after := ring[(i+len(ring)-1)%len(ring)], ring[(i+2)%len(ring)]
	atEaves := !lower.shape.Near(plane.Polygon(square(a.Add(-3, plane.Left(plane.Unit(before, a))).Add(3, n))), 0) ||
		!lower.shape.Near(plane.Polygon(square(b.Add(-3, plane.Left(plane.Unit(b, after))).Add(3, n))), 0)
	var result []cover
	for k := 1; k < len(marks); k++ {
		from, to := marks[k-1], marks[k]
		if to-from < 0.5 {
			continue
		}
		middle, nearest := (from+to)/2, -1
		for m, c := range seen {
			if c.from <= middle && middle <= c.to && (nearest < 0 || c.depth(middle) < seen[nearest].depth(middle)) {
				nearest = m
			}
		}
		if nearest < 0 {
			continue
		}
		c := seen[nearest]
		c.from, c.to, c.near, c.far = from, to, c.depth(from), c.depth(to)
		if c.flush || w.outdoors(c, a, u, n, fronts, atEaves, lower, state) {
			result = append(result, c)
		}
	}
	for k := range result { // no slit where two pieces of a wall meet
		if k > 0 && result[k].from-result[k-1].to < 5 {
			result[k-1].far, result[k-1].to = result[k-1].depth(result[k].from), result[k].from
		}
	}
	if len(result) == 0 {
		return nil
	}
	// what closes the side is as thick as this, and meets the end of the wall
	if c := &result[0]; c.from <= cheek {
		c.near, c.from = c.depth(0), 0
	}
	if c := &result[len(result)-1]; length-c.to <= cheek {
		c.far, c.to = c.depth(length), length
	}
	return result
}

// square is a small one around a place.
func square(p Point2) plane.Ring {
	return plane.Ring{p.Add(-1, Point2{1, 1}), p.Add(1, Point2{1, -1}), p.Add(1, Point2{1, 1}), p.Add(1, Point2{-1, 1})}
}

// outdoors reports whether there is no room between a wall and the edge of the roof in front of it, or only one that ends
// below the lower roof.
func (w *work) outdoors(c cover, a, u, n Point2, fronts []front, atEaves bool, lower lowerRoof, state building.State) bool {
	for _, along := range []float64{0.1, 0.5, 0.9} {
		s := c.from + along*(c.to-c.from)
		indoors := false
		for _, into := range []float64{0.1, 0.5, 0.9} {
			p := a.Add(s, u).Add(into*c.depth(s), n)
			if !slices.ContainsFunc(w.outlines[c.storey], func(r plane.Ring) bool { return r.Contains(p) }) {
				continue
			}
			indoors = indoors || w.inRoom(c.storey, p)
			if !(atEaves && w.noWall(c.storey, p, u, fronts)) && !w.endsBelow(c.storey, p, lower.top, state) {
				return false
			}
		}
		if !indoors {
			continue
		}
		behind, ok := w.behind(c, a.Add(s, u), n, s)
		if !ok {
			return false // an outer wall, seen from inside
		}
		if slices.ContainsFunc(lower.below(behind), func(top plane.Plane) bool { return w.endsBelow(c.storey, behind, top, state) }) &&
			w.goesOn(c.storey, a.Add(s, u).Add(c.depth(s)/2, n), u, lower, state) {
			return false // an inner wall between two rooms that both end below a lower roof
		}
	}
	return true
}

// goesOn reports whether a wall that goes up past a lower roof, or the place of one that is not there, crosses the line
// through a place along an edge, as far as roofs lie above it there. So the front of a dormer goes on past an inner wall, and
// ends at the outer one at its side.
func (w *work) goesOn(storey string, p, u Point2, lower lowerRoof, state building.State) bool {
	const far = 1e5
	under, _ := plane.Line{p.Add(-far, u), p, p.Add(far, u)}.Split(lower.roofed.Areas())
	for _, line := range under {
		if plane.Dist(line[0], p)+plane.Dist(p, line[len(line)-1]) > plane.Dist(line[0], line[len(line)-1])+1 {
			continue // past a gap in the roof
		}
		if slices.ContainsFunc(w.out.Walls, func(x *Wall) bool {
			missing := absent(x.State, &Roof{State: state})
			return x.Storey == storey && slices.ContainsFunc(x.Solids, func(s Solid) bool {
				inside, _ := line.Split([]plane.Area{{plane.PlanRing(s.Bottom)}})
				return slices.ContainsFunc(inside, func(l plane.Line) bool {
					return missing || slices.ContainsFunc(lower.below(l[0]), func(top plane.Plane) bool { return plane.Fit(s.Top).Z(l[0]) > top.Z(l[0])+10 })
				})
			})
		}) {
			return true
		}
	}
	return false
}

// behind is a place in the room at the other side of a wall behind an edge.
func (w *work) behind(c cover, from, n Point2, s float64) (p Point2, ok bool) {
	const step = 50.0
	for depth := c.depth(s) + 10; ; depth += step {
		p = from.Add(depth, n)
		if w.inRoom(c.storey, p) {
			return p, true
		}
		if !slices.ContainsFunc(w.outlines[c.storey], func(r plane.Ring) bool { return r.Contains(p) }) {
			return p, false
		}
	}
}

// inRoom reports whether a place lies in a room of a storey.
func (w *work) inRoom(storey string, p Point2) bool {
	return slices.ContainsFunc(w.b.Storey(storey).Rooms, func(r *building.Room) bool { return w.rings[r.ID].Contains(p) })
}

// noWall reports whether a wall that runs along an edge has its place there and is not there, or too low: that is no room.
func (w *work) noWall(storey string, p, u Point2, fronts []front) bool {
	if slices.ContainsFunc(fronts, func(f front) bool { return f.ring.Contains(p) }) {
		return false
	}
	return slices.ContainsFunc(w.out.Walls, func(x *Wall) bool {
		if x.Storey != storey {
			return false
		}
		here := false
		low, high := Point2{math.Inf(1), math.Inf(1)}, Point2{math.Inf(-1), math.Inf(-1)}
		for _, s := range x.Solids {
			ring := plane.PlanRing(s.Bottom)
			here = here || ring.Contains(p)
			for _, q := range ring {
				along, across := q.Dot(u), q.Cross(u)
				low, high = Point2{min(low[0], along), min(low[1], across)}, Point2{max(high[0], along), max(high[1], across)}
			}
		}
		return here && high[0]-low[0] > high[1]-low[1]
	})
}

// endsBelow reports whether the room at a place ends below a roof. Below a dormer a ceiling has two heights, that of the
// main roof and that of the dormer: the room goes up to the higher one. state is that of the roof above: a room that is there
// goes up into a planned dormer only with the plan, and that is what is asked for then.
func (w *work) endsBelow(storey string, p Point2, lower plane.Plane, state building.State) bool {
	for _, r := range w.b.Storey(storey).Rooms {
		ring, known := w.rings[r.ID]
		if !known || !ring.Contains(p) || w.ceilings[r.ID].Empty() {
			continue
		}
		if !counts(r.State, state) && r.Ceiling.Surface == "roof" {
			const near = 10.0 // mm
			for _, c := range w.roofsOver(storey, state, plane.Polygon(plane.Ring{p.Add(-near, Point2{1, 1}), p.Add(near, Point2{1, -1}), p.Add(near, Point2{1, 1}), p.Add(near, Point2{-1, 1})}), false) {
				if !c.shape.Empty() && w.undersides[c.i].plane.Z(p) > lower.Z(p) {
					return false
				}
			}
			return true
		}
		return !slices.ContainsFunc(w.ceilings[r.ID].Facets, func(f []Point3) bool {
			return plane.PlanRing(f).Contains(p) && plane.Fit(f).Z(p) > lower.Z(p)
		})
	}
	return false
}
