package geometry

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// leaningFace is a face that is out of plumb.
type leaningFace struct {
	a, b   Point2
	normal Point2 // away from the room
	lean   float64
}

func (w *work) leansAt(storey string, ring plane.Ring) bool {
	return slices.ContainsFunc(w.leaning[storey], func(f leaningFace) bool {
		return slices.ContainsFunc(ring, func(p Point2) bool { return plane.SegmentDistance(p, f.a, f.b) < 1 })
	})
}

// shift moves a point with the faces it lies on when they lean.
func (w *work) shift(storey string, p Point2, height float64) Point2 {
	moved := p
	for _, f := range w.leaning[storey] {
		if plane.SegmentDistance(p, f.a, f.b) < 1 {
			moved = moved.Add(f.lean*height/1000, f.normal)
		}
	}
	return moved
}

// wallShape is a wall in the plan. Places along it are measured in direction u from the origin.
type wallShape struct {
	wall     *building.Wall
	lines    [2]plane.Ring // the bends of both faces, both running along u
	u        Point2
	origin   Point2
	from, to float64   // the part where both faces lie opposite each other
	marks    []float64 // from, bends, to
	pieces   []plane.Shape
}

func (s *wallShape) along(p Point2) float64 { return p.Sub(s.origin).Dot(s.u) }

// at is the point of a face at a distance along the wall.
func (s *wallShape) at(side int, t float64) Point2 {
	line := s.lines[side]
	for i := 1; ; i++ {
		p, q := line[i-1], line[i]
		a, b := s.along(p), s.along(q)
		if t > b && i < len(line)-1 {
			continue
		}
		if a == b {
			return p
		}
		return p.Add((t-a)/(b-a), q.Sub(p)).Round()
	}
}

func (s *wallShape) thickness(t float64) float64 { return plane.Dist(s.at(0, t), s.at(1, t)) }

func (s *wallShape) cell(from, to float64) plane.Ring {
	ring := plane.Ring{s.at(0, from), s.at(0, to), s.at(1, to), s.at(1, from)}
	if ring.DoubleArea() <= 0 {
		slices.Reverse(ring)
	}
	return ring
}

// wallShape is nil when the two faces lie past each other.
func (w *work) wallShape(wall *building.Wall) *wallShape {
	s := &wallShape{wall: wall}
	for i, f := range wall.Faces[:2] {
		s.lines[i] = w.at(w.straight(w.face(f)))
	}
	direction := func(line plane.Ring) Point2 { return plane.Unit(line[0], line[len(line)-1]) }
	s.u, s.origin = direction(s.lines[0]), s.lines[0][0]
	if s.u.Dot(direction(s.lines[1])) < 0 {
		slices.Reverse(s.lines[1])
	}
	s.from, s.to = math.Inf(-1), math.Inf(1)
	for _, line := range s.lines {
		s.from, s.to = max(s.from, s.along(line[0])), min(s.to, s.along(line[len(line)-1]))
	}
	if s.to-s.from < 1 {
		return nil
	}
	s.marks = []float64{s.from}
	var bends []float64
	for _, line := range s.lines {
		for _, p := range line[1 : len(line)-1] {
			if t := r1(s.along(p)); s.from+1 < t && t < s.to-1 {
				bends = append(bends, t)
			}
		}
	}
	slices.Sort(bends)
	s.marks = append(append(s.marks, slices.Compact(bends)...), s.to)
	for i, t := range s.marks[1:] {
		s.pieces = append(s.pieces, w.Sound(s.cell(s.marks[i], t)))
	}
	return s
}

// wallLine leaves out the points of a ring that only lie on a side of it, as the edges of a window do: of a room, or of the
// outline when there is none. The adjustment leaves them some millimetres off that side, and the walls run straight past
// them: with them, a thin sheet would stand in front of the wall. A point where a wall ends stays, because the walls bend
// there too.
func (w *work) wallLine(s *building.Storey, room string, ring []string) []string {
	ends := map[string]bool{}
	for _, wall := range s.Walls {
		for _, f := range wall.Faces {
			if f.Room == room {
				ends[f.Edge[0]], ends[f.Edge[1]] = true, true
			}
		}
	}
	line := slices.DeleteFunc(slices.Clone(ring), func(p string) bool { return !w.turns(ring, p) && !ends[p] })
	if len(line) < 3 {
		return ring
	}
	return line
}

// turns reports whether a side of a ring ends at a point: not when the points before and after it are on its line too, on
// which there may be more of them, such as the corners of a recess, or some that were placed between others.
func (w *work) turns(ring []string, p string) bool {
	line := slices.Clone(w.b.Point(p).On)
	if len(line) != 2 {
		return true
	}
	for more := true; more; { // two points of three on the line: so is the third
		more = false
		for _, q := range ring {
			three := append([]string{q}, w.b.Point(q).On...)
			if len(three) != 3 {
				continue
			}
			beside := slices.DeleteFunc(three, func(x string) bool { return slices.Contains(line, x) })
			if len(beside) == 1 {
				line, more = append(line, beside[0]), true
			}
		}
	}
	i, n := slices.Index(ring, p), len(ring)
	return !slices.Contains(line, ring[(i+n-1)%n]) || !slices.Contains(line, ring[(i+1)%n])
}

func external(wall *building.Wall) bool { return slices.ContainsFunc(wall.Faces, outward) }

type faceLean struct {
	lean        Quantity
	assumptions []string
}

func (w *work) walls(s *building.Storey) {
	var shapes []*wallShape
	leans := map[string][2]faceLean{}
	for _, wall := range s.Walls {
		w.At(wall.ID)
		if !w.known(slices.Concat(w.face(wall.Faces[0]), w.face(wall.Faces[1]))...) {
			w.skip(wall.ID, "undetermined", wall.ID)
			continue
		}
		var shape *wallShape
		if !w.part(NotComputed, wall.ID, func() { shape = w.wallShape(wall) }) {
			if w.Err() != nil {
				return
			}
			continue
		}
		if shape == nil {
			w.skip(wall.ID, "wall_impossible", wall.ID)
			continue
		}
		shapes = append(shapes, shape)
		var found [2]faceLean
		for side, face := range wall.Faces {
			q, assumptions := w.lean(wall, face)
			found[side] = faceLean{q, assumptions}
			if q.number() == 0 {
				continue
			}
			middle := (shape.from + shape.to) / 2
			normal := plane.Left(shape.u)
			// positive leans away from the room, on the outside away from the building
			if (shape.at(1-side, middle).Sub(shape.at(side, middle)).Dot(normal) > 0) == outward(face) {
				normal = Point2{-normal[0], -normal[1]}
			}
			line := shape.lines[side]
			w.leaning[s.ID] = append(w.leaning[s.ID], leaningFace{line[0], line[len(line)-1], normal, q.number()})
		}
		leans[wall.ID] = found
	}
	var junctions map[string][]plane.Shape
	if !w.addition(JunctionsMissing, s.ID, func() { junctions = w.junctions(s, shapes) }) {
		junctions = nil
	}
	for _, shape := range shapes {
		w.At(shape.wall.ID)
		if w.Err() != nil {
			return
		}
		w.part(NotComputed, shape.wall.ID, func() { w.wall(s, shape, junctions[shape.wall.ID], leans[shape.wall.ID]) })
	}
}

// junctions gives what is left of the storey after rooms and walls to the wall it touches most.
func (w *work) junctions(s *building.Storey, shapes []*wallShape) map[string][]plane.Shape {
	result := map[string][]plane.Shape{}
	outlines := w.outlines[s.ID]
	if len(outlines) == 0 {
		return result
	}
	w.At(s.ID)
	var rooms, straight []plane.Ring
	for _, r := range s.Rooms {
		if ring, ok := w.rings[r.ID]; ok {
			rooms, straight = append(rooms, ring), append(straight, w.at(w.wallLine(s, r.ID, r.Boundary)))
		}
	}
	solid := w.Difference(union(w, outlines), union(w, rooms))
	between := w.Difference(union(w, outlines), union(w, straight)) // the same with the sides of the rooms as the walls run
	type core struct {
		shape    plane.Shape
		id       string
		external bool
	}
	var cores []core
	var all []plane.Shape
	for _, shape := range shapes {
		c := core{w.Union(shape.pieces...), shape.wall.ID, external(shape.wall)}
		cores = append(cores, c)
		all = append(all, c.shape)
	}
	slices.SortFunc(cores, func(a, b core) int { return cmp.Compare(a.id, b.id) })
	var pieces []plane.Shape
	for _, piece := range w.WithoutHoles(w.Difference(solid, w.Offset(w.Union(all...), 0.2))) {
		pieces = append(pieces, w.withoutSheet(piece, between)...)
	}
	for _, piece := range pieces {
		// grow back what the offset removed, but stay outside the rooms
		grown := w.Intersection(w.Offset(piece, 0.2), solid)
		best, bestArea, bestOutside := "", -1.0, false
		around, visible := w.Offset(piece, 0.5), 0.0
		for _, ring := range outlines {
			visible += around.Covers(ring)
		}
		for _, c := range cores {
			if !c.shape.Near(piece, 2) || c.shape.Gap(piece) >= 2 {
				continue
			}
			area := math.Round(w.Intersection(w.Offset(c.shape, 2), piece).Area())
			// what shows outside belongs to an outer wall, not to the inner wall that ends there
			facade := visible > 50 && c.external
			if best == "" || facade && !bestOutside || facade == bestOutside && area > bestArea {
				best, bestArea, bestOutside = c.id, area, facade
			}
		}
		if best == "" {
			at := piece.Outline()[0]
			w.skip(s.ID+":"+formatPoint(at), "wall_gap", s.ID)
			continue
		}
		result[best] = append(result[best], w.Parts(grown)...)
	}
	return result
}

// withoutSheet leaves the part of a piece that lies between the sides of the walls. What is cut off is a thin sheet in the
// room, in front of a wall that runs straight past the edge of a window. A piece that loses next to nothing stays as it is.
func (w *work) withoutSheet(piece, between plane.Shape) []plane.Shape {
	if kept := w.Intersection(piece, between); kept.Area() < 0.99*piece.Area() {
		return w.WithoutHoles(kept)
	}
	return []plane.Shape{piece}
}

// piece is a part of the plan with the height that ends it.
type piece struct {
	shape plane.Shape
	z     func(Point2) float64
	roof  Provenance // of the plane that it follows; empty where it is level
	// foot is set when the plan is that of the top of a leaning wall: the point below, on the foot of the wall, and how far
	// the wall leans on a metre of height there.
	foot func(Point2) (at, lean Point2)
}

// underside of a roof plane.
type underside struct {
	roof  string
	state building.State
	shape plane.Shape
	plane plane.Plane
	class Provenance
}

func constant(z float64) func(Point2) float64 { return func(Point2) float64 { return z } }

// claim is a part of the plan and the roof plane that a storey ends at there.
type claim struct {
	shape plane.Shape
	i     int // of undersides
}

// roofsOver parts a shape among the roof planes over it. Where roofs lie one over the other, only one counts: that of its
// own storey. state is that of the wall or room, and walls go on up to a storey above them.
func (w *work) roofsOver(storey string, state building.State, shape plane.Shape, wall bool) []claim {
	const speck = 1.0 // mm²
	var above plane.Shape
	floor, known := w.heights.values[heightVar{level, storey}]
	if known && wall {
		var outlines []plane.Ring
		for _, s := range w.b.Storeys {
			if z, ok := w.heights.values[heightVar{level, s.ID}]; ok && z > floor && w.levelKnown(s.ID) {
				outlines = append(outlines, w.outlines[s.ID]...)
			}
		}
		above = union(w, outlines)
	}
	var claims []claim
	for i, u := range w.undersides {
		if !u.shape.Near(shape, 1) {
			continue
		}
		mine := w.Intersection(shape, u.shape)
		for n := range claims {
			c := &claims[n]
			common := w.Intersection(mine, c.shape)
			if common.Area() < speck {
				continue
			}
			o := w.undersides[c.i]
			low, high := common.Bounds()
			isLower := w.Intersection(common, plane.Plane{A: u.plane.A - o.plane.A, B: u.plane.B - o.plane.B, C: u.plane.C - o.plane.C}.Below(0, low, high))
			for _, part := range []struct {
				shape     plane.Shape
				low, high int
			}{{isLower, i, c.i}, {w.Difference(common, isLower), c.i, i}} {
				if part.shape.Area() < speck {
					continue
				}
				winner := w.endsAt(storey, state, part.shape, above, part.low, part.high)
				for index, won := range winner {
					if index == i {
						c.shape = w.Difference(c.shape, won)
					} else {
						mine = w.Difference(mine, won)
					}
				}
			}
		}
		claims = append(claims, claim{mine, i})
	}
	// a wall that stands a few mm in front of the eaves does not go up to another roof that is planned or gone
	if slices.ContainsFunc(claims, func(c claim) bool { return counts(state, w.undersides[c.i].state) }) {
		claims = slices.DeleteFunc(claims, func(c claim) bool { return !counts(state, w.undersides[c.i].state) && w.open(c.shape, 10).Empty() })
	}
	return claims
}

// endsAt says which of two roof planes a storey ends at. It is the upper one unless there is a good reason for the lower
// one: a wall that is missing is worse than one that is too high.
func (w *work) endsAt(storey string, state building.State, shape, above plane.Shape, low, high int) map[int]plane.Shape {
	lower, upper := w.undersides[low], w.undersides[high]
	floor, known := w.heights.values[heightVar{level, storey}]
	if known && !slices.ContainsFunc(shape.Outline(), func(p Point2) bool { return lower.plane.Z(p) > floor }) {
		return map[int]plane.Shape{high: shape} // nothing of the storey ends at a roof below its floor
	}
	if one, two := counts(state, lower.state), counts(state, upper.state); one != two {
		if one {
			return map[int]plane.Shape{low: shape}
		}
		return map[int]plane.Shape{high: shape}
	}
	if !known {
		return map[int]plane.Shape{high: shape}
	}
	// The upper roof is that of a storey above this one, as over the front of a dormer or a wing below the eaves of the house.
	next, ok := w.storeyBelowRoof(storey, floor, upper.roof)
	if !ok || upper.plane.Z(shape.Inside()) <= next || w.onlyReachesIn(storey, lower.roof) {
		if w.through == nil {
			w.through = map[through]bool{}
		}
		w.through[through{storey, low, high}] = true
		return map[int]plane.Shape{high: shape}
	}
	if above.Empty() {
		return map[int]plane.Shape{low: shape}
	}
	// a wall below that storey goes on up to it, also where it is a few mm off; the plan says that, as a part of a wall below
	// a roof can be thin itself
	free := w.Intersection(w.open(w.Difference(w.Union(union(w, w.outlines[storey]), shape), above), 10), shape)
	return map[int]plane.Shape{low: free, high: w.Difference(shape, free)}
}

// counts says whether a wall or room of a state ends at a roof of another one. A roof that is planned or gone does not
// change what is there.
func counts(state, roof building.State) bool {
	switch roof.Or() {
	case building.Removed:
		return state.Or() == building.Removed
	case building.Planned:
		return state.Or() == building.Planned
	}
	return true
}

// roofPlan is the plan of all planes of a roof.
func (w *work) roofPlan(roof string) plane.Shape {
	if known, ok := w.roofPlans[roof]; ok {
		return known
	}
	var shapes []plane.Shape
	for _, u := range w.undersides {
		if u.roof == roof {
			shapes = append(shapes, u.shape)
		}
	}
	if w.roofPlans == nil {
		w.roofPlans = map[string]plane.Shape{}
	}
	all := w.Union(shapes...)
	if w.Err() == nil { // what a failure has left is not kept
		w.roofPlans[roof] = all
	}
	return all
}

// roofOver is a roof and a storey below it.
type roofOver struct{ storey, roof string }

// storeyBelowRoof is the floor of the lowest storey above a storey that a roof covers too.
func (w *work) storeyBelowRoof(storey string, floor float64, roof string) (float64, bool) {
	key := roofOver{storey, roof}
	next, known := w.nextBelow[key]
	if !known {
		next = math.Inf(1)
		for _, s := range w.b.Storeys {
			if z, ok := w.heights.values[heightVar{level, s.ID}]; ok && z > floor && z < next && w.levelKnown(s.ID) &&
				w.Intersection(w.roofPlan(roof), union(w, w.outlines[s.ID])).Area() > 1e5 {
				next = z
			}
		}
		if w.nextBelow == nil {
			w.nextBelow = map[roofOver]float64{}
		}
		if w.Err() == nil {
			w.nextBelow[key] = next
		}
	}
	return next, !math.IsInf(next, 1)
}

// onlyReachesIn says of a roof that it leans against a storey and only goes into its walls.
func (w *work) onlyReachesIn(storey, roof string) bool {
	key := roofOver{storey, roof}
	reaches, known := w.reachesIn[key]
	if !known {
		reaches = w.thin(w.Intersection(w.roofPlan(roof), union(w, w.outlines[storey])))
		if w.reachesIn == nil {
			w.reachesIn = map[roofOver]bool{}
		}
		if w.Err() == nil {
			w.reachesIn[key] = reaches
		}
	}
	return reaches
}

func (w *work) thin(shape plane.Shape) bool { return w.Offset(shape, -leansTo/2).Empty() }

// through are two roof planes one over the other, by their number, of which a storey ends at the upper one.
type through struct {
	storey    string
	low, high int
}

// roofsThrough looks at them once everything stands.
func (w *work) roofsThrough() {
	type pair struct{ storey, lower, upper string }
	seen := map[pair]bool{}
	for _, x := range slices.SortedFunc(maps.Keys(w.through), func(a, b through) int {
		return cmp.Or(cmp.Compare(a.storey, b.storey), cmp.Compare(a.low, b.low), cmp.Compare(a.high, b.high))
	}) {
		lower, upper := w.undersides[x.low], w.undersides[x.high]
		if key := (pair{x.storey, lower.roof, upper.roof}); lower.roof != upper.roof && !seen[key] {
			seen[key] = true
			if floor, known := w.heights.values[heightVar{level, x.storey}]; known && w.goesThrough(x.storey, floor, lower, upper) && w.Err() == nil {
				w.skip(lower.roof, "roof_through_storey", x.storey, lower.roof, upper.roof)
			}
		}
	}
}

// goesThrough finds a roof that goes on through a storey whose walls end at the roof above it, as below a tower that
// stands in a flat roof. It keeps silent unless that is plain: the lower roof lies below the upper one in all of the
// storey, and one could stand between them. So a dormer, the eaves above a garage or two shells of a roof are none, and
// neither is a roof that a planned one takes the place of.
func (w *work) goesThrough(storey string, floor float64, lower, upper underside) bool {
	const (
		standing = 2200.0 // mm
		clear    = 500.0  // mm above the floor, a flat roof is not the one that the storey stands on
		level    = 0.1    // gradient; no main roof of a dormer is so flat
	)
	if lower.state.Or() != upper.state.Or() || lower.state.Or() == building.Removed {
		return false
	}
	outline := union(w, w.outlines[storey])
	var covered []plane.Shape
	between := 0.0 // the two roofs
	for _, u := range w.undersides {
		if u.roof != lower.roof {
			continue
		}
		least := floor + standing
		if u.plane.Gradient() < level {
			least = floor + clear
		}
		for _, o := range w.undersides {
			if o.roof != upper.roof || !o.shape.Near(u.shape, 1) {
				continue
			}
			common := w.Intersection(w.Intersection(u.shape, o.shape), outline)
			low, high := common.Bounds()
			common = w.Intersection(common, plane.Plane{A: u.plane.A - o.plane.A, B: u.plane.B - o.plane.B, C: u.plane.C - o.plane.C}.Below(0, low, high))
			for _, ring := range common.Rings() {
				for _, p := range ring {
					if u.plane.Z(p) < least {
						return false
					}
					between = max(between, o.plane.Z(p)-u.plane.Z(p))
				}
			}
			covered = append(covered, common)
		}
	}
	return between >= standing && w.thin(w.Difference(outline, w.Union(covered...)))
}

// belowRoof cuts a part of a storey into pieces that end at the underside of the roof or, if lower, at the limit. Where
// roofs lie one over the other, only one of them counts.
func (w *work) belowRoof(storey string, state building.State, shape plane.Shape, limit *float64, wall bool) []piece {
	var pieces []piece
	add := func(s plane.Shape, z func(Point2) float64, roof Provenance) {
		for _, part := range w.Parts(s) {
			pieces = append(pieces, piece{shape: part, z: z, roof: roof})
		}
	}
	open := shape
	low, high := shape.Bounds()
	for _, c := range w.roofsOver(storey, state, shape, wall) {
		u, under := w.undersides[c.i], c.shape
		if limit != nil {
			below := w.Intersection(under, u.plane.Below(*limit, low, high))
			add(w.Difference(under, below), constant(*limit), "")
			under = below
			open = w.Difference(open, u.shape)
		}
		add(under, u.plane.Z, u.class)
	}
	if limit != nil {
		add(open, constant(*limit), "")
	}
	return pieces
}

// extent knows where a wall begins and ends in height.
type extent struct {
	*work
	storey   string
	state    building.State
	top      string
	external bool
	bottom   float64
	upper    *float64 // the storey above
	ceilings []*plane.Surface
	fixed    float64
	above    plane.Shape // plan of the storey above
	sunk     []underside // floors of the storey above, where they lie lower than their storey
}

func (w *work) extent(storey string, wall *building.Wall) *extent {
	e := &extent{work: w, storey: storey, state: wall.State, top: wall.Top, external: external(wall), bottom: w.elevation(storey)}
	if e.top == "" {
		e.top = "storey"
	}
	base := e.bottom
	for _, f := range wall.Faces {
		if f.Room == "" {
			continue
		}
		if s := w.floors[f.Room]; !s.Empty() {
			for _, facet := range s.Facets {
				for _, p := range facet {
					e.bottom = min(e.bottom, p[2])
				}
			}
		}
		if s := w.ceilings[f.Room]; !s.Empty() {
			e.ceilings = append(e.ceilings, s)
		}
	}
	// how high this storey or the next one lies may not be known yet; the wall then ends at its ceiling
	known := w.levelKnown(storey)
	if e.top == "roof" && !known {
		e.top = "ceiling"
	}
	if next := w.nextStorey(storey); next != "" && known && w.levelKnown(next) {
		e.upper = pointer(w.elevation(next))
		if e.top == "roof" && e.external {
			e.above = union(w, w.outlines[next])
		}
		if e.top == "roof" || e.top == "storey" {
			e.sunk = w.sunkFloors(next)
		}
	}
	if e.top == "storey" && e.upper == nil {
		e.top = "ceiling"
	}
	if e.top == "height" {
		e.fixed = base + 1000
		if q := w.aboveFloor(wall.ID, "height", referenceRoom(wall)); q != nil {
			e.fixed = base + q.number()
		}
	}
	return e
}

// sunkFloors are the parts of the floors of a storey that lie lower than the storey itself, such as a sagging floor
// of an old house.
func (w *work) sunkFloors(storey string) []underside {
	if sunk, ok := w.sunk[storey]; ok {
		return sunk
	}
	var sunk []underside
	if !w.addition(JunctionsMissing, storey, func() {
		level := w.elevation(storey) - 1
		for _, r := range w.b.Storey(storey).Rooms {
			ring, drawn := w.rings[r.ID]
			if !drawn || !w.floorKnown(r.ID) {
				continue
			}
			room := w.Sound(ring)
			for _, facet := range w.floors[r.ID].Facets {
				if !slices.ContainsFunc(facet, func(p Point3) bool { return p[2] < level }) {
					continue
				}
				fit := plane.Fit(facet)
				outline := w.Sound(plane.PlanRing(facet))
				low, high := outline.Bounds()
				if part := w.Intersection(w.Intersection(outline, fit.Below(level, low, high)), room); !part.Empty() {
					sunk = append(sunk, underside{shape: part, plane: fit})
				}
			}
		}
	}) {
		sunk = nil // the walls go up to the storey as if the floor were level, and that is said once
	}
	w.sunk[storey] = sunk
	return sunk
}

// belowFloors ends the parts of a wall inside the slab where the floor above it lies lower than its storey. Otherwise
// the wall would come out of that floor. A wall that leans is cut where its top is and not where its foot is: a strip of
// the foot under a floor that the top does not reach would become a body that turns inside out on its way up.
func (e *extent) belowFloors(parts []piece) []piece {
	if len(e.sunk) == 0 {
		return parts
	}
	var result []piece
	for _, x := range parts {
		shape, foot := e.atTop(x)
		z := x.z
		if foot != nil {
			z = func(p Point2) float64 {
				at, _ := foot(p)
				return x.z(at)
			}
		}
		rest, cut := shape, false
		for _, floor := range e.sunk {
			if !floor.shape.Near(shape, 0) {
				continue
			}
			under := e.Intersection(shape, floor.shape)
			if under.Area() <= 1e3 {
				continue
			}
			rest, cut = e.Difference(rest, floor.shape), true
			below := func(p Point2) float64 { return min(z(p), floor.plane.Z(p)-thinnestSlab) }
			for _, p := range e.WithoutHoles(under) {
				result = append(result, piece{p, below, x.roof, foot})
			}
		}
		if !cut {
			result = append(result, x)
			continue
		}
		for _, p := range e.WithoutHoles(rest) {
			if p.Area() > 1e3 {
				result = append(result, piece{p, z, x.roof, foot})
			}
		}
	}
	return result
}

// atTop is the plan of the upper end of a part of the wall, and the way back to its foot. There is none when the part
// stands upright: then both are the same.
func (e *extent) atTop(x piece) (plane.Shape, func(Point2) (at, lean Point2)) {
	foot := x.shape.Outline()
	top, leans := make(plane.Ring, len(foot)), make(plane.Ring, len(foot))
	upright := true
	for i, p := range foot {
		leans[i] = e.shift(e.storey, p, 1000).Sub(p)
		top[i] = p.Add((x.z(p)-e.bottom)/1000, leans[i])
		upright = upright && leans[i] == Point2{}
	}
	if upright {
		return x.shape, nil
	}
	return e.Sound(top), func(p Point2) (at, lean Point2) {
		for i, weight := range top.Weights(p) {
			at, lean = at.Add(weight, foot[i]), lean.Add(weight, leans[i])
		}
		return at, lean
	}
}

func (e *extent) ceiling(p Point2) float64 {
	best, height := math.Inf(1), e.bottom+usualClearance
	for _, s := range e.ceilings {
		d, z := s.Nearest(p)
		if d = r1(d); d < best || d == best && z > height {
			best, height = d, z
		}
	}
	return height
}

func (e *extent) end(p Point2) float64 {
	switch e.top {
	case "storey":
		return *e.upper
	case "height":
		return e.fixed
	default:
		return e.ceiling(p)
	}
}

type capped struct {
	shape plane.Shape
	limit *float64
}

// underRoof splits a wall where the storey above does not stand on it: there it goes on up to the roof.
func (e *extent) underRoof(shape plane.Shape) []capped {
	whole := []capped{{shape, e.upper}}
	if e.upper == nil || e.above.Empty() || !e.external {
		return whole
	}
	// a storey above that is a few mm off must not leave a thin fin beside it
	free := e.Intersection(e.open(e.Difference(shape, e.above), 10), shape)
	if free.Area() <= 1e3 {
		return whole
	}
	var result []capped
	for _, p := range e.WithoutHoles(free) {
		result = append(result, capped{p, nil})
	}
	if len(result) == 0 {
		return whole
	}
	for _, p := range e.WithoutHoles(e.Difference(shape, free)) {
		result = append(result, capped{p, e.upper})
	}
	return result
}

// open removes strips that are thinner than twice the width.
func (w *work) open(s plane.Shape, width float64) plane.Shape {
	return w.Offset(w.Offset(s, -width), width)
}

// solids fills a part of the wall; low and high replace its bottom and top.
func (e *extent) solids(role string, shape plane.Shape, low, high func(Point2) float64) []Solid {
	parts := []piece{{shape: shape, z: e.end}}
	if high != nil {
		parts[0].z = high
	} else if e.top == "roof" {
		parts = nil
		for _, c := range e.underRoof(shape) {
			parts = append(parts, e.belowRoof(e.storey, e.state, c.shape, c.limit, true)...)
		}
		slices.SortStableFunc(parts, func(a, b piece) int { return a.shape.Outline().Compare(b.shape.Outline()) })
	}
	if high == nil {
		parts = e.belowFloors(parts)
	}
	if low == nil {
		low = constant(e.bottom)
	}
	var result []Solid
	for _, part := range parts {
		ring := part.shape.Outline()
		bottom, top := make([]Point3, len(ring)), make([]Point3, len(ring))
		tallest := 0.0
		for i, p := range ring {
			if part.foot != nil {
				at, lean := part.foot(p)
				from := low(at)
				to := max(part.z(p), from)
				tallest = max(tallest, to-from)
				bottom[i] = at.Add((from-e.bottom)/1000, lean).At(from)
				top[i] = at.Add((to-e.bottom)/1000, lean).At(to)
				continue
			}
			from := low(p)
			to := max(part.z(p), from)
			tallest = max(tallest, to-from)
			bottom[i] = e.shift(e.storey, p, from-e.bottom).At(from)
			top[i] = e.shift(e.storey, p, to-e.bottom).At(to)
		}
		if tallest >= 1 {
			result = append(result, e.prism(role, bottom, top))
		}
	}
	return result
}

// hole is an opening along a wall.
type hole struct {
	opening   string
	jambs     [2]Point2
	from, to  float64
	low, high func(Point2) float64
}

func (w *work) wall(s *building.Storey, shape *wallShape, junctions []plane.Shape, leans [2]faceLean) {
	wall := shape.wall
	e := w.extent(s.ID, wall)
	var holes []hole
	result := &Wall{
		ID: wall.ID, Named: wall.Named, Type: wall.Type, Storey: s.ID, External: e.external, BuildUp: wall.BuildUp,
		Props: wall.Props, State: wall.State.Or(),
	}
	cut := func(h hole) bool {
		t := [2]float64{shape.along(h.jambs[0]), shape.along(h.jambs[1])}
		h.from, h.to = min(t[0], t[1]), max(t[0], t[1])
		inside := h.from >= shape.from-1 && h.to <= shape.to+1
		h.from, h.to = max(h.from, shape.from), min(h.to, shape.to)
		if h.to-h.from > 1 {
			holes = append(holes, h)
		}
		return inside
	}
	for _, o := range s.Openings {
		if o.Host != wall.ID {
			continue
		}
		w.At(o.ID)
		// before the wall is measured both jambs sit on the same spot: there is no opening to draw yet
		if !w.known(o.Jambs.Inside...) || plane.Dist(w.xy[o.Jambs.Inside[0]], w.xy[o.Jambs.Inside[1]]) < 1 {
			w.skip(o.ID, "undetermined", o.ID)
			continue
		}
		opening, h := w.opening(s, shape, o)
		if !cut(h) && w.determined(o.Jambs.Inside...) { // nobody measured where it sits: nothing contradicts
			w.skip(o.ID, "opening_outside_wall", o.ID, wall.ID)
		}
		w.out.Openings = append(w.out.Openings, opening)
		result.Openings = append(result.Openings, o.ID)
		for _, upper := range o.Continues {
			if !w.reaches(s.ID, upper) {
				w.skip(o.ID, "opening_goes_on", o.ID, upper)
				continue
			}
			w.spans[upper] = append(w.spans[upper], h)
		}
	}
	for _, h := range w.spans[wall.ID] {
		if !cut(h) {
			w.skip(h.opening, "opening_outside_wall", h.opening, wall.ID)
		}
		result.Openings = append(result.Openings, h.opening)
	}
	niches := w.niches(shape)
	w.overlaps(niches, holes)
	w.At(wall.ID)
	edges := slices.Clone(shape.marks)
	for _, h := range holes {
		edges = append(edges, h.from, h.to)
	}
	for _, n := range niches {
		w.recesses[n.e.ID] = n
		if n.to-n.from > 1 { // one that lies past the end of its wall is reported and takes nothing out
			edges = append(edges, n.from, n.to)
		}
	}
	slices.Sort(edges)
	for i, to := range edges[1:] {
		from := edges[i]
		if to-from < 1 {
			continue
		}
		middle := (from + to) / 2
		cell := w.Sound(shape.cell(from, to))
		at := slices.IndexFunc(holes, func(h hole) bool { return h.from <= middle && middle <= h.to })
		here := slices.DeleteFunc(slices.Clone(niches), func(n *niche) bool { return middle < n.from || middle > n.to })
		add := func(role string, low, high func(Point2) float64) {
			result.Solids = append(result.Solids, w.recessed(e, role, cell, low, high, here)...)
		}
		switch {
		case at >= 0:
			add("below_opening", nil, holes[at].low)
			add("above_opening", holes[at].high, nil)
		case len(holes) > 0:
			add("pier", nil, nil)
		default:
			add("body", nil, nil)
		}
	}
	for _, p := range junctions {
		result.Solids = append(result.Solids, e.solids("junction", p, nil, nil)...)
	}
	// a seam between two pieces must not split the footprint
	var parts []plane.Shape
	for _, p := range slices.Concat(shape.pieces, junctions) {
		parts = append(parts, w.Offset(p, 0.3))
	}
	// the footprint stays whole: what is under and over a wall rests on it, and a niche is above or below that
	for _, p := range w.WithoutHoles(w.Offset(w.Union(parts...), -0.3).Simplify(0.3)) {
		result.Footprint = append(result.Footprint, p.Outline())
	}
	result.Thickness = w.wallThickness(shape)
	result.Provenance, result.Determined = result.Thickness.Provenance, result.Thickness.Determined
	result.Layers = w.wallLayers(wall, result.Thickness)
	if carries, ok := wall.Props["Pset_WallCommon.LoadBearing"].(bool); ok {
		result.LoadBearing = &carries
	}
	for side, f := range wall.Faces {
		face := WallFace{Points: w.face(f), Lean: leans[side].lean, Assumptions: leans[side].assumptions}
		if f.Room != "" {
			face.Room = pointer(f.Room)
		}
		for _, t := range shape.marks {
			face.Line = append(face.Line, shape.at(side, t))
		}
		result.Faces = append(result.Faces, face)
	}
	w.out.Walls = append(w.out.Walls, result)
}

func (w *work) wallThickness(shape *wallShape) WallThickness {
	var values []float64
	mean := 0.0
	for _, t := range shape.marks {
		values = append(values, shape.thickness(t))
		mean += values[len(values)-1] / float64(len(shape.marks))
	}
	var measured []*observation.Observation
	for _, o := range w.b.WallObservations(shape.wall.ID) {
		if o.Kind == observation.Thickness {
			measured = append(measured, o)
		}
	}
	ends := slices.Concat(shape.wall.Faces[0].Edge, shape.wall.Faces[1].Edge)
	corners := w.weakest(ends...)
	provenance, told := corners, 0.0
	if len(measured) > 0 {
		provenance = observation.Dominant(measured)
		if provenance != observation.Survey && corners != observation.Survey {
			// nobody measured the corners either, so the wall is known no better than it was told or read off
			told = slices.MinFunc(measured, func(a, b *observation.Observation) int { return cmp.Compare(a.Sigma, b.Sigma) }).Sigma
		}
	}
	off := 0.0
	if c := w.thicknessConflict(shape, mean); c != nil {
		// measured at one end, and only drawn or stated otherwise at the other: as a whole it is not a measured wall
		provenance, off = c.provenance, c.off
		if c.explained {
			w.thickness = append(w.thickness, *c)
		}
	}
	// propagated from the four ends of the faces to the middle of the wall
	normal := plane.Left(shape.u)
	middle := (shape.from + shape.to) / 2
	var gradient [][2]float64
	for side, face := range shape.wall.Faces {
		a, b := shape.along(w.xy[face.Edge[0]]), shape.along(w.xy[face.Edge[1]])
		if a == b {
			b++
		}
		k, sign := (middle-a)/(b-a), float64(2*side-1)
		gradient = append(gradient,
			Point2{}.Add((1-k)*sign, normal), Point2{}.Add(k*sign, normal))
	}
	return WallThickness{
		Min: r1(slices.Min(values)), Max: r1(slices.Max(values)), Mean: r1(mean),
		Sigma: r1(max(told, math.Hypot(w.plan.Propagate(ends, gradient), off))), Provenance: provenance, Determined: w.determined(ends...),
	}
}

func (w *work) wallLayers(wall *building.Wall, thickness WallThickness) []WallLayer {
	buildUp := w.b.BuildUp(wall)
	if buildUp == nil {
		return nil
	}
	layers := w.layers(wall.ID, buildUp)
	fillRemainder(layers, quantity(thickness.Mean, thickness.Sigma, thickness.Provenance), func(*WallLayer) bool { return true })
	return layers
}

// formatPoint names a gap that has no id of its own by its first corner.
func formatPoint(p Point2) string { return fmt.Sprintf("(%.1f, %.1f)", p[0], p[1]) }
