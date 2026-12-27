package geometry

import (
	"cmp"
	"math"
	"reflect"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// fallUnknown reports whether a roof was entered as a flat one, and no fall with it. Its corners were made level then.
func (w *work) fallUnknown(e *building.Element) bool {
	choice, _ := e.Props["core.simple_roof"].(map[string]any)
	return choice["shape"] == "flat" && w.dims.get(e.ID, "fall") == nil && !slices.ContainsFunc(e.Planes, func(p building.RoofPlane) bool {
		return slices.ContainsFunc(p.Points, func(id string) bool { return math.Abs(w.freeZ[id]-w.freeZ[p.Points[0]]) > 1 })
	})
}

func (w *work) roof(e *building.Element) *Roof {
	var ids []string
	for _, p := range e.Planes {
		ids = append(ids, p.Points...)
	}
	if !w.known(ids...) || slices.ContainsFunc(ids, func(p string) bool { _, ok := w.freeZ[p]; return !ok }) {
		w.skip(e.ID, "undetermined", e.ID)
		return nil
	}
	given := w.weakest(ids...) // what lies below a roof that was given from inside does not depend on its thickness
	result := &Roof{
		ID: e.ID, Named: e.Named, Type: e.Type, Props: building.ShownProps(e.Props), State: e.State.Or(), Provenance: given,
		Determined: w.determined(ids...), sigmas: map[string]float64{},
	}
	result.FallUnknown = w.fallUnknown(e)
	if e.Corners == RoofInside {
		result.Corners = RoofInside
	}
	for _, id := range ids {
		result.sigmas[id] = w.freeSigma[id]
	}
	for i := range e.Planes {
		p := &e.Planes[i]
		named := map[Point2]string{}
		for _, id := range p.Points {
			named[w.xy[id]] = id
		}
		ring := w.at(p.Points)
		if ring.DoubleArea() < 0 {
			slices.Reverse(ring)
		}
		ring = ring.Clean()
		if len(ring) < 3 || ring.DoubleArea() < 2*leastSide {
			w.skip(e.ID, "roof_side_without_area", e.ID) // its points have places, so nothing is missing
			continue
		}
		corners := liftTo(ring, func(at Point2) float64 { return w.freeZ[named[at]] })
		of := w.roofThickness(e, p)
		outside, inside, fit := roofSides(corners, e.Corners, of.thickness.number())
		slant := math.Hypot(1, fit.Gradient())
		if e.Corners == RoofInside {
			result.Determined = result.Determined && of.thickness.Determined
			result.Provenance = observation.Weakest(result.Provenance, of.thickness.Provenance)
		}
		one := RoofPlane{
			ID: p.ID, Ring: outside, Underside: inside, Thickness: of.thickness, BuildUp: of.buildUp, Layers: of.layers, Total: of.total, TotalSource: of.source, Material: of.material, Pitch: r1(math.Atan(fit.Gradient()) * 180 / math.Pi),
			Area: plane.Round(ring.SquareMetres()*slant, 2),
		}
		for i, q := range corners {
			one.points = append(one.points, roofPoint{named[ring[i]], q})
		}
		one.below = inside
		if fit.Gradient() >= 1e-3 {
			one.Azimuth = pointer(direction(-fit.A, -fit.B))
		}
		result.Planes = append(result.Planes, one)
		w.undersides = append(w.undersides, underside{e.ID, e.State, plane.Polygon(ring), plane.Fit(one.Underside), given})
	}
	return result
}

const (
	leastSide = 1000.0 // mm² seen from above; corners on one line leave a little of rounding
	cheek     = 100.0  // mm, thickness of what closes a gap
	leansTo   = 500.0  // mm, a lower roof that ends so near a wall leans against it
	deepest   = 2000.0 // mm, no roof hangs out further in front of a house
)

// standing is a wall solid as an obstacle.
type standing struct {
	low, high float64
	top       plane.Plane
	shape     plane.Shape
	state     building.State
}

// closeRoofs adds the cheeks. Those of the house with the plan are there when a planned wall takes the place of one.
func (w *work) closeRoofs() {
	now, _ := w.cheeks(false)
	then := now
	if slices.ContainsFunc(w.out.Walls, func(x *Wall) bool { return x.State == building.Planned }) ||
		slices.ContainsFunc(w.out.Roofs, func(x *Roof) bool { return x.State == building.Planned }) {
		var lost map[*Roof]bool
		then, lost = w.cheeks(true)
		for r := range lost { // named already; what is there now stays better than a part
			then[r] = now[r]
		}
	}
	for _, r := range w.out.Roofs {
		if r.Cheeks = now[r]; !reflect.DeepEqual(now[r], then[r]) {
			r.CheeksPlanned = pointer(append([]Solid{}, then[r]...))
		}
	}
}

// cheeks closes the upright gaps where one roof plane ends above another, as at the sides of dormers and cross
// gables. Where a wall stands in the gap only the part below its foot is added. Eaves outside the plan stay open, and so
// does an overhang: there the wall behind it closes the gap. Above a roof
// that is only planned, or gone, nothing is closed in the house as it is. planned: with the walls and roofs that are only
// planned.
func (w *work) cheeks(planned bool) (result map[*Roof][]Solid, lost map[*Roof]bool) {
	result, lost = map[*Roof][]Solid{}, map[*Roof]bool{}
	var slopes []roofSlope
	eaves := map[*Roof]plane.Ring{}
	for _, r := range w.out.Roofs {
		var shapes []plane.Shape
		for _, p := range r.Planes {
			ring := plane.PlanRing(p.Ring)
			slopes = append(slopes, roofSlope{r, ring, plane.Polygon(ring), plane.Fit(p.Ring), plane.Fit(p.Underside)})
			shapes = append(shapes, plane.Polygon(ring))
		}
		if len(r.Planes) == 1 {
			eaves[r] = slopes[len(slopes)-1].ring
			continue
		}
		w.At(r.ID)
		w.addition(ClosingsMissing, r.ID, func() {
			if parts := w.Parts(w.Union(shapes...)); len(parts) == 1 {
				eaves[r] = parts[0].Outline().Clean()
			}
		})
	}
	if len(slopes) == 0 {
		return result, lost
	}
	var plan []plane.Ring
	for _, s := range w.b.Storeys {
		plan = append(plan, w.outlines[s.ID]...)
	}
	var outline plane.Shape
	if !w.addition(ClosingsMissing, w.out.Roofs[0].ID, func() { outline = union(w, plan) }) {
		for _, r := range w.out.Roofs {
			lost[r] = true
		}
		return result, lost
	}
	var solids []standing
	for _, x := range w.out.Walls {
		if !w.levelKnown(x.Storey) {
			continue
		}
		for _, s := range x.Solids {
			low, high := math.Inf(1), math.Inf(-1)
			for i := range s.Bottom {
				low, high = min(low, s.Bottom[i][2]), max(high, s.Top[i][2])
			}
			solids = append(solids, standing{low, high, plane.Fit(s.Top), plane.Polygon(plane.PlanRing(s.Bottom)), x.State})
		}
	}
	states := map[string]building.State{}
	for _, x := range w.out.Walls {
		states[x.ID] = x.State
	}
	for _, o := range w.out.Openings { // a door stands on its threshold and not in the air below the wall above it
		if at := openingRing(o); w.levelKnown(o.Storey) && at.Simple() {
			top := plane.Fit([]Point3{o.QuadInside[3], o.QuadInside[2], o.QuadOutside[2], o.QuadOutside[3]})
			solids = append(solids, standing{min(o.QuadInside[0][2], o.QuadOutside[0][2]), max(o.QuadInside[2][2], o.QuadOutside[2][2]), top, plane.Polygon(at), states[o.Wall]})
		}
	}
	slices.SortStableFunc(solids, func(a, b standing) int { return cmp.Or(cmp.Compare(a.low, b.low), cmp.Compare(a.high, b.high)) })
	shared := map[*Roof][]*overhang{}
	close := func(upper roofSlope) {
		solids := slices.DeleteFunc(slices.Clone(solids), func(s standing) bool { return !closes(s.state, upper.owner, planned) })
		below := func(foot plane.Shape, lower roofSlope, soffit plane.Plane) {
			for _, part := range w.freeOfWalls(w.Intersection(foot, outline), solids, lower.soffit, soffit) {
				if w.Offset(part.shape, -5).Empty() && !w.inAnyRoom(part.shape.Inside()) && slices.ContainsFunc(solids, func(s standing) bool { return s.shape.Near(part.shape, 1) }) {
					continue // a wall stands there, a few mm behind the outline of the house
				}
				from := func(p Point2) float64 {
					if part.above != nil {
						return max(lower.soffit.Z(p), part.above.Z(p))
					}
					return lower.soffit.Z(p)
				}
				to := func(p Point2) float64 { return max(from(p), min(soffit.Z(p), part.limit)) }
				w.withoutPieces(part.shape, result[upper.owner], from, to, func(shape plane.Shape, from, to func(Point2) float64) {
					ring := shape.Outline()
					if slices.ContainsFunc(ring, func(p Point2) bool { return to(p)-from(p) > 10 }) {
						result[upper.owner] = append(result[upper.owner], w.prism("body", liftTo(ring, from), liftTo(ring, to)))
					}
				})
			}
		}
		fill := func(foot plane.Shape, lower roofSlope) { // up to the plane that is there: behind an edge a hip leads to another
			for _, o := range slopes {
				if o.owner == upper.owner && o.shape.Near(foot, 0) {
					if part := w.Intersection(foot, o.shape); part.Area() > 1 {
						below(part, lower, o.soffit)
						foot = w.Difference(foot, o.shape)
					}
				}
			}
			if whole := eaves[upper.owner]; whole != nil {
				foot = w.Intersection(foot, plane.Polygon(whole)) // at a sharp corner a piece is wider than the roof
			}
			below(foot, lower, upper.soffit)
		}
		overhangs := make([]*overhang, len(slopes)) // over each lower plane; the sides of a roof with one outline share them
		if eaves[upper.owner] != nil {
			if known := shared[upper.owner]; known != nil {
				overhangs = known
			}
			shared[upper.owner] = overhangs
		}
		for i, a := range upper.ring {
			c := upper.ring[(i+1)%len(upper.ring)]
			u, length := plane.Unit(a, c), plane.Dist(a, c)
			outside := plane.Polygon(plane.Rectangle(a, u, plane.Left(u), [2]float64{0, length}, [2]float64{-5, -1}))
			for _, o := range slopes { // the roof goes on there, as behind its ridge
				if at := plane.Mid(a, c); o.owner == upper.owner && math.Abs(o.soffit.Z(a)-upper.soffit.Z(a)) < 50 && math.Abs(o.soffit.Z(at)-upper.soffit.Z(at)) < 50 {
					outside = w.Difference(outside, o.shape)
				}
			}
			for k, lower := range slopes {
				if w.Err() != nil {
					return
				}
				if !closes(lower.owner.State, upper.owner, planned) || !lower.shape.Near(outside, 0) {
					continue
				}
				for _, beside := range w.Parts(w.withoutBetween(w.Intersection(outside, lower.shape), upper, lower, slopes, planned)) {
					from, to, ok := gapBetween(beside, a, u, length, upper.soffit, lower.top)
					if !ok {
						continue
					}
					if overhangs[k] == nil {
						ring, at := upper.ring, lowerRoof{shape: lower.shape, top: lower.top}
						if whole := eaves[upper.owner]; whole != nil {
							ring = whole
						}
						at.below = func(p Point2) (tops []plane.Plane) {
							for _, o := range slopes {
								if o.owner != upper.owner && closes(o.owner.State, upper.owner, planned) && o.top.Z(p) < upper.soffit.Z(p) && o.shape.Near(plane.Polygon(square(p)), 0) {
									tops = append(tops, o.top)
								}
							}
							return tops
						}
						at.roofed = w.roofed(plane.Polygon(ring), upper, slopes, planned)
						overhangs[k] = w.overhang(ring, w.fronts(upper.owner, plane.Polygon(ring), at, planned), at, upper.owner.State)
					}
					strip := func(depth [2]float64) plane.Shape {
						return plane.Polygon(plane.Rectangle(a, u, plane.Left(u), [2]float64{from, to}, depth))
					}
					foot := strip([2]float64{0, cheek})
					for _, x := range w.closedByWalls(w.Intersection(strip([2]float64{0, thinnest}), outline), solids, lower.soffit, upper.soffit, a, u) {
						// also where that wall is thinner than a piece: behind it there could be a window
						foot = w.Difference(foot, plane.Polygon(plane.Rectangle(a, u, plane.Left(u), x, [2]float64{0, cheek})))
					}
					if open := overhangs[k]; !open.shape.Empty() {
						foot = w.Difference(foot, open.shape)
						for _, x := range open.back {
							if at, _, ok := x.along(a, u); ok && from-1 <= at && at <= to+1 {
								fill(w.Difference(x.shape, open.shape), lower)
							}
						}
						for _, x := range open.under { // what is below the wall behind the edge
							if _, _, ok := x.along(a, u); ok {
								fill(w.Intersection(w.Intersection(x.shape, strip([2]float64{cheek, open.deepest + cheek})), w.Offset(lower.shape, leansTo)), lower)
							}
						}
					}
					fill(foot, lower)
					done := []plane.Shape{overhangs[k].shape}
					for _, x := range overhangs[k].under {
						done = append(done, x.shape)
					}
					fill(w.Difference(w.atHouse(outline, a, u, from, to), w.Union(done...)), lower)
				}
			}
		}
	}
	for _, upper := range slopes {
		w.At(upper.owner.ID)
		before := len(result[upper.owner])
		if !w.addition(ClosingsMissing, upper.owner.ID, func() { close(upper) }) {
			result[upper.owner], lost[upper.owner] = result[upper.owner][:before], true
			delete(shared, upper.owner) // it can be half finished
		}
	}
	return result, lost
}

// roofSlope is a plane of a roof.
type roofSlope struct {
	owner       *Roof
	ring        plane.Ring
	shape       plane.Shape
	top, soffit plane.Plane
}

// withoutPieces gives the parts of a piece that no other one fills yet, as at a corner: beside it, below it and above it.
func (w *work) withoutPieces(shape plane.Shape, pieces []Solid, from, to func(Point2) float64, add func(shape plane.Shape, from, to func(Point2) float64)) {
	for i, x := range pieces {
		there := plane.Polygon(plane.PlanRing(x.Bottom))
		both := w.Intersection(shape, there)
		if both.Area() < 1 {
			continue
		}
		low, high := plane.Fit(x.Bottom), plane.Fit(x.Top)
		if !slices.ContainsFunc(both.Outline(), func(p Point2) bool { return min(high.Z(p), to(p))-max(low.Z(p), from(p)) > 10 }) {
			continue // one above the other
		}
		for _, part := range w.Parts(both) {
			w.withoutPieces(part, pieces[i+1:], from, func(p Point2) float64 { return max(from(p), min(low.Z(p), to(p))) }, add)
			w.withoutPieces(part, pieces[i+1:], func(p Point2) float64 { return min(to(p), max(high.Z(p), from(p))) }, to, add)
		}
		shape = w.Difference(shape, there)
	}
	for _, part := range w.Parts(shape) {
		add(part, from, to)
	}
}

// withoutBetween leaves out where another roof lies between the upper and the lower one: the gap ends at that one. Nor is
// there one inside a room, where another roof goes on from the upper one, higher or level with it.
func (w *work) withoutBetween(beside plane.Shape, upper, lower roofSlope, slopes []roofSlope, planned bool) plane.Shape {
	for _, o := range slopes {
		if !closes(o.owner.State, upper.owner, planned) || !o.shape.Near(beside, 0) {
			continue
		}
		if at := w.Intersection(beside, o.shape); at.Area() > 1 {
			if p := at.Inside(); o.owner != upper.owner && o.top.Z(p) > lower.top.Z(p)+10 && (o.soffit.Z(p) < upper.soffit.Z(p)-10 || w.overRoom(at)) {
				beside = w.Difference(beside, o.shape)
			}
		}
	}
	return beside
}

// roofed is where a roof lies and others beside it that stand above a lower one too: the parts of a dormer in steps.
func (w *work) roofed(ring plane.Shape, upper roofSlope, slopes []roofSlope, planned bool) plane.Shape {
	there := func(o roofSlope) bool { return closes(o.owner.State, upper.owner, planned) }
	shapes := []plane.Shape{ring}
	for _, o := range slopes {
		at := o.shape.Inside()
		if there(o) && slices.ContainsFunc(slopes, func(x roofSlope) bool {
			return x.owner != o.owner && there(x) && x.top.Z(at) < o.soffit.Z(at) && x.shape.Near(plane.Polygon(square(at)), 0)
		}) {
			shapes = append(shapes, o.shape)
		}
	}
	for _, part := range w.Parts(w.Union(shapes...)) {
		if part.Near(ring, 0) {
			return part
		}
	}
	return ring
}

// atHouse is where the gap below the edge of a roof is closed when the edge lies in front of the house: along the outside
// of the house, behind the edge from one place on it to another.
func (w *work) atHouse(outline plane.Shape, a, u Point2, from, to float64) plane.Shape {
	n := plane.Left(u)
	var result []plane.Shape
	for _, ring := range outline.Rings() {
		for i, p := range ring {
			q := ring[(i+1)%len(ring)]
			if outline.Distance(plane.Mid(p, q).Add(1, plane.Left(plane.Unit(p, q)))) > 0 { // the house lies to the left
				p, q = q, p
			}
			if plane.Unit(p, q).Dot(u) < 0.2 { // another side
				continue
			}
			start, end := max(from, p.Sub(a).Dot(u)), min(to, q.Sub(a).Dot(u))
			if end-start < 1 {
				continue
			}
			depth := func(s float64) float64 {
				return p.Sub(a).Dot(n) + q.Sub(p).Dot(n)*(s-p.Sub(a).Dot(u))/q.Sub(p).Dot(u)
			}
			near, far := depth(start), depth(end)
			if min(near, far) < 0 || max(near, far) < 1 || max(near, far) > deepest {
				continue
			}
			at := func(s, d float64) Point2 { return a.Add(s, u).Add(d, n) }
			if free := w.Sound(plane.Ring{at(start, 0), at(end, 0), at(end, far), at(start, near)}); w.Intersection(free, outline).Area() > 1e3 {
				continue // another side of the house stands before it
			}
			result = append(result, w.Sound(plane.Ring{at(start, near), at(end, far), at(end, far+cheek), at(start, near+cheek)}))
		}
	}
	// the strip at the edge itself is there already
	return w.Difference(w.Union(result...), plane.Polygon(plane.Rectangle(a, u, n, [2]float64{from, to}, [2]float64{0, cheek})))
}

// gapBetween finds the part of an edge along which one roof plane ends above another.
func gapBetween(beside plane.Shape, a, u Point2, length float64, soffit, top plane.Plane) (from, to float64, ok bool) {
	from, to = math.Inf(1), math.Inf(-1)
	for _, r := range beside.Rings() {
		for _, p := range r {
			t := p.Sub(a).Dot(u)
			from, to = min(from, t), max(to, t)
		}
	}
	from, to = max(from, 0), min(to, length)
	p, q := a.Add(from, u), a.Add(to, u)
	atFrom, atTo := soffit.Z(p)-top.Z(p), soffit.Z(q)-top.Z(q)
	if max(atFrom, atTo) < 10 || to-from < 50 {
		return 0, 0, false
	}
	if min(atFrom, atTo) < 0 { // the planes meet on the way
		meet := from + (to-from)*atFrom/(atFrom-atTo)
		if atFrom < 0 {
			from = meet
		} else {
			to = meet
		}
	}
	return from, to, true
}

type limited struct {
	shape plane.Shape
	limit float64
	above *plane.Plane // the top of a wall that ends below the upper roof
}

func (w *work) inAnyRoom(p Point2) bool {
	return slices.ContainsFunc(w.b.Storeys, func(s *building.Storey) bool { return w.inRoom(s.ID, p) })
}

// overRoom reports whether a part of a shape lies in the plan of a room.
func (w *work) overRoom(shape plane.Shape) bool {
	return slices.ContainsFunc(w.b.Storeys, func(s *building.Storey) bool {
		return slices.ContainsFunc(s.Rooms, func(r *building.Room) bool { return w.Intersection(shape, w.Sound(w.rings[r.ID])).Area() > 1 })
	})
}

// thinnest is how much of a wall has to stand below the edge of a roof to close it, in mm.
const thinnest = 40

// closedByWalls are the parts of a strip, along the edge from a in direction u, where walls stand all the way from the lower
// roof up to the upper one and are as thick as the strip.
func (w *work) closedByWalls(foot plane.Shape, solids []standing, soffit, upper plane.Plane, a, u Point2) (result [][2]float64) {
	if !slices.ContainsFunc(solids, func(s standing) bool { return s.shape.Near(foot, 0) }) {
		return nil
	}
	along := func(s plane.Shape) [2]float64 {
		from, to := math.Inf(1), math.Inf(-1)
		for _, p := range s.Outline() {
			from, to = min(from, p.Sub(a).Dot(u)), max(to, p.Sub(a).Dot(u))
		}
		return [2]float64{from, to}
	}
	closed := foot
	for _, part := range w.freeOfWalls(foot, solids, soffit, upper) {
		if slices.ContainsFunc(part.shape.Outline(), func(p Point2) bool {
			low := soffit.Z(p)
			if part.above != nil {
				low = max(low, part.above.Z(p))
			}
			return min(upper.Z(p), part.limit)-low > 10
		}) {
			closed = w.Difference(closed, plane.Polygon(plane.Rectangle(a, u, plane.Left(u), along(part.shape), [2]float64{-1, thinnest + 1})))
		}
	}
	for _, part := range w.Parts(closed) {
		result = append(result, along(part))
	}
	return result
}

// freeOfWalls cuts a strip into pieces with the height up to which no wall stands there, and those above a wall that does
// not reach the upper roof.
func (w *work) freeOfWalls(foot plane.Shape, solids []standing, soffit, upper plane.Plane) []limited {
	var result []limited
	whole := foot
	var tall []standing
	for _, s := range solids {
		if !s.shape.Near(whole, 0) {
			continue
		}
		found := false
		for _, p := range w.Parts(w.Intersection(foot, s.shape)) {
			lowest := math.Inf(1)
			for _, q := range p.Outline() {
				lowest = min(lowest, soffit.Z(q))
			}
			// a wall that ends below the lower roof does not close the gap above it
			if s.high > lowest+10 {
				from, to := p.Bounds()
				for _, gap := range w.Parts(w.Intersection(p, soffit.Below(s.low, from, to))) { // elsewhere its foot is above no gap
					result = append(result, limited{shape: gap, limit: s.low})
				}
				found = true
			}
		}
		if found {
			foot, tall = w.Difference(foot, s.shape), append(tall, s)
		} else if on := w.Intersection(whole, s.shape); on.Area() > 1 && s.high > soffit.Z(on.Inside())+10 { // on the one before it
			tall = append(tall, s)
		}
	}
	for _, p := range w.Parts(foot) {
		result = append(result, limited{shape: p, limit: math.Inf(1)})
	}
	covered := w.Difference(whole, foot)
	reaches := func(s standing, p plane.Shape) bool {
		return !slices.ContainsFunc(p.Outline(), func(q Point2) bool { return upper.Z(q)-s.top.Z(q) > 10 })
	}
	for _, s := range tall {
		for _, p := range w.Parts(w.Intersection(covered, s.shape)) {
			if reaches(s, p) {
				covered = w.Difference(covered, p)
			}
		}
	}
	for _, s := range tall {
		for _, p := range w.Parts(w.Intersection(covered, s.shape)) {
			at := p.Inside()
			if slices.ContainsFunc(tall, func(o standing) bool { return o.top.Z(at) > s.top.Z(at) && o.shape.Distance(at) < 1e-6 }) {
				continue // a taller one stands here
			}
			// the wall ends below the lower roof at one side and inside it at the other: a piece for each, as its foot is flat
			from, to := p.Bounds()
			higher := w.Intersection(p, plane.Plane{A: soffit.A - s.top.A, B: soffit.B - s.top.B, C: soffit.C - s.top.C}.Below(0, from, to))
			for _, part := range append(w.Parts(higher), w.Parts(w.Difference(p, higher))...) {
				result = append(result, limited{shape: part, limit: math.Inf(1), above: &s.top})
			}
			covered = w.Difference(covered, p)
		}
	}
	return result
}
