package geometry

import (
	"cmp"
	"math"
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
		w.undersides = append(w.undersides, underside{plane.Polygon(ring), plane.Fit(one.Underside), given})
	}
	return result
}

const leastSide = 1000.0 // mm² seen from above; corners on one line leave a little of rounding

const cheek = 100.0 // mm, thickness of what closes a gap

// standing is a wall solid as an obstacle.
type standing struct {
	low, high float64
	top       plane.Plane
	shape     plane.Shape
	state     building.State
}

// cheeks closes the upright gaps where one roof plane ends above another, as at the sides of dormers and cross
// gables. Where a wall stands in the gap only the part below its foot is added. Eaves outside the plan stay open, and so
// does an overhang: there the wall behind it closes the gap.
func (w *work) cheeks() {
	type slope struct {
		owner       *Roof
		ring        plane.Ring
		shape       plane.Shape
		top, soffit plane.Plane
	}
	var slopes []slope
	for _, r := range w.out.Roofs {
		for _, p := range r.Planes {
			ring := plane.PlanRing(p.Ring)
			slopes = append(slopes, slope{r, ring, plane.Polygon(ring), plane.Fit(p.Ring), plane.Fit(p.Underside)})
		}
	}
	if len(slopes) == 0 {
		return
	}
	var plan []plane.Ring
	for _, s := range w.b.Storeys {
		plan = append(plan, w.outlines[s.ID]...)
	}
	var outline plane.Shape
	if !w.addition(ClosingsMissing, w.out.Roofs[0].ID, func() { outline = union(w, plan) }) {
		return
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
	close := func(upper slope) {
		solids := slices.DeleteFunc(slices.Clone(solids), func(s standing) bool { return absent(s.state, upper.owner) })
		fill := func(foot plane.Shape, lower slope) {
			for _, part := range w.freeOfWalls(w.Intersection(foot, outline), solids, lower.soffit, upper.soffit) {
				ring := part.shape.Outline()
				low := liftTo(ring, lower.soffit.Z)
				if part.above != nil {
					low = liftTo(ring, func(p Point2) float64 { return max(lower.soffit.Z(p), part.above.Z(p)) })
				}
				high := make([]Point3, len(ring))
				tallest := 0.0
				for k, p := range ring {
					high[k] = p.At(max(low[k][2], min(upper.soffit.Z(p), part.limit)))
					tallest = max(tallest, high[k][2]-low[k][2])
				}
				if tallest > 10 {
					upper.owner.Cheeks = append(upper.owner.Cheeks, w.prism("body", low, high))
				}
			}
		}
		overhangs := make([]*overhang, len(slopes)) // over each lower plane
		for i, a := range upper.ring {
			c := upper.ring[(i+1)%len(upper.ring)]
			u, length := plane.Unit(a, c), plane.Dist(a, c)
			outside := plane.Polygon(plane.Rectangle(a, u, plane.Left(u), [2]float64{0, length}, [2]float64{-5, -1}))
			for k, lower := range slopes {
				if w.Err() != nil {
					return
				}
				if !lower.shape.Near(outside, 0) {
					continue
				}
				for _, beside := range w.Parts(w.Intersection(outside, lower.shape)) {
					from, to, ok := gapBetween(beside, a, u, length, upper.soffit, lower.top)
					if !ok {
						continue
					}
					if overhangs[k] == nil {
						overhangs[k] = w.overhang(upper.ring, w.fronts(upper.owner, upper.shape, upper.soffit, cheek), lowerRoof{lower.shape, lower.top})
					}
					strip := func(depth [2]float64) plane.Shape {
						return plane.Polygon(plane.Rectangle(a, u, plane.Left(u), [2]float64{from, to}, depth))
					}
					foot := strip([2]float64{0, cheek})
					if open := overhangs[k]; !open.shape.Empty() {
						foot = w.Difference(foot, open.shape)
						for _, x := range open.back[i] {
							if from-1 <= x.at && x.at <= to+1 {
								fill(w.Difference(x.shape, open.shape), lower)
							}
						}
						if under := open.under[i]; !under.Empty() { // what is below the wall behind the edge
							fill(w.Intersection(w.Intersection(under, strip([2]float64{cheek, open.deepest + cheek})), w.Offset(lower.shape, cheek)), lower)
						}
					}
					fill(foot, lower)
				}
			}
		}
	}
	for _, upper := range slopes {
		w.At(upper.owner.ID)
		before := len(upper.owner.Cheeks)
		if !w.addition(ClosingsMissing, upper.owner.ID, func() { close(upper) }) {
			upper.owner.Cheeks = upper.owner.Cheeks[:before]
		}
	}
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
				result, found = append(result, limited{shape: p, limit: s.low}), true
			}
		}
		if found {
			foot, tall = w.Difference(foot, s.shape), append(tall, s)
		} else if s.high > soffit.Z(s.shape.Inside())+10 && s.shape.Near(whole, 0) { // on the one before it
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
			result = append(result, limited{shape: p, limit: math.Inf(1), above: &s.top})
			covered = w.Difference(covered, p)
		}
	}
	return result
}
