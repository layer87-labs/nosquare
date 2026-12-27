package geometry

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	leastPitch   = 5.0   // degrees; a flatter roof has an edge and no eaves that anybody would cut
	leastEaves   = 100.0 // mm, length of an edge
	acrossSlope  = 0.9   // cosine between the way down and the way out over an eaves; that of a hip or a valley is about 0.7
	beyondEaves  = 50.0  // mm in front of the edge, where something can stand against it
	closeToRoof  = 500.0 // mm below a roof; a wall that ends deeper is not opened when the eaves is cut
	touching     = 10.0  // mm of height between two things that still touch
	sameHeight   = 30.0  // mm between two coverings where a roof goes on
	slightBend   = 0.2   // sine between two sides that are the same eaves
	alongRafters = 3.0   // degrees by which a rafter may differ from its roof
)

const rafterType = "core:rafter"

// Eaves is how an edge of a roof plane is cut where the water runs off. The covering ends at the same place with every
// cut; what differs is the edge of the underside.
type Eaves struct {
	Side    int     `json:"side"`    // from this corner of the ring to the next one
	Cut     string  `json:"cut"`     // square, plumb or level
	Assumed bool    `json:"assumed"` // nobody has said it
	Depth   float64 `json:"depth"`   // mm by which the underside ends further in than the covering at its deeper end, seen from above
	// Stops says that the cut goes less far than it should, everywhere or at one end: a wall stands there, the plane is too
	// small, or the eaves goes on almost straight with another cut.
	Stops bool `json:"stops,omitempty"`
}

// Inside are the places of the underside straight below the corners of the covering, however the eaves are cut. They say
// how far apart both sides are, and how far one of them moves.
func (x *RoofPlane) Inside() []Point3 {
	if x.below != nil {
		return slices.Clone(x.below)
	}
	drop := x.Thickness.number() * math.Hypot(1, plane.Fit(x.Ring).Gradient())
	result := slices.Clone(x.Ring)
	for i := range result {
		result[i][2] = r1(result[i][2] - drop)
	}
	return result
}

// Soffit is the plane of the underside. It does not depend on where the underside ends: in a crooked roof its corners do
// not lie in one plane, and others would give another one.
func (x *RoofPlane) Soffit() plane.Plane {
	fit := plane.Fit(x.Ring)
	fit.C -= x.Thickness.number() * math.Hypot(1, fit.Gradient())
	return fit
}

// Edge are the points at both ends of a side of the ring. Only a roof that comes from Derive knows them.
func (x *RoofPlane) Edge(side int) [2]string {
	if len(x.points) != len(x.Ring) {
		return [2]string{}
	}
	return [2]string{x.points[side].id, x.points[(side+1)%len(x.points)].id}
}

// eavesCuts moves the lower edge of the undersides. That comes after everything that ends at a roof is there: the slope
// itself stays where it is, and a cut stops at the wall.
func (w *work) eavesCuts() {
	var all []*cut
	tails := w.tails()
	for _, r := range w.out.Roofs {
		if e := w.b.Element(r.ID); !w.glass(r.Type) {
			w.At(r.ID)
			for i := range r.Planes {
				var one *cut
				if w.addition(EavesNotCut, r.ID, func() { one = w.eavesOfPlane(r, e, &r.Planes[i], tails) }) && len(one.eaves) > 0 {
					all = append(all, one)
				}
				if w.Err() != nil {
					return
				}
			}
		}
	}
	closeCorners(all)
	for _, c := range all { // each was worked out beside the others as they were
		c.plane.Underside, c.plane.Eaves = c.under, c.eaves
	}
}

// cut is what the eaves of a roof plane are to be.
type cut struct {
	roof   *Roof
	plane  *RoofPlane
	eaves  []Eaves
	depths []float64 // how far each of them should go
	stops  []bool    // and that this is less than its cut needs
	free   []bool    // nothing says how it is cut
	under  []Point3
}

func (c *cut) work() { c.under = cutUnderside(c.plane, c.eaves, c.depths, c.stops) }

// at are the eaves that end at a corner of the plane.
func (c *cut) at(corner int) (which []int) {
	for i, e := range c.eaves {
		if e.Side == corner || (e.Side+1)%len(c.plane.Ring) == corner {
			which = append(which, i)
		}
	}
	return which
}

// closeCorners makes eaves plumb that meet at a corner of the roof and would leave a notch there, such as those of a hip
// with two pitches. Only what nobody has said is chosen in this way.
func closeCorners(all []*cut) {
	plumb := func(c *cut, i int) bool { return c.eaves[i].Cut == building.CutPlumb }
	for again := true; again; {
		again = false
		for i, c := range all {
			for _, o := range all[:i] {
				if o.roof != c.roof {
					continue
				}
				for k, p := range c.plane.Ring {
					for m, q := range o.plane.Ring {
						if plane.Dist3(p, q) > touching || plane.Dist(c.under[k].Plan(), o.under[m].Plan()) <= sameHeight {
							continue
						}
						here, there := c.at(k), o.at(m)
						said := func(c *cut) func(int) bool { return func(i int) bool { return !c.free[i] && !plumb(c, i) } }
						if len(here) == 0 || len(there) == 0 || slices.ContainsFunc(here, said(c)) || slices.ContainsFunc(there, said(o)) {
							continue
						}
						for x, which := range map[*cut][]int{c: here, o: there} {
							for _, i := range which {
								if !plumb(x, i) {
									x.eaves[i].Cut, x.stops[i], x.depths[i], again = building.CutPlumb, false, 0, true
								}
							}
							x.work()
						}
					}
				}
			}
		}
	}
}

func (w *work) glass(kind string) bool {
	t, _ := w.b.Registry.Type(kind)
	return t.Appearance == "glass"
}

// likeRafters is how an eaves is cut when nobody has said it: like the rafters there, when it is known of them and all are
// alike. Else they would stick out of the roof. Without them it is empty.
func likeRafters(r *Roof, x *RoofPlane, side int, tails []tail) string {
	cut := ""
	for _, t := range tails {
		switch {
		case t.cut == "" || t.cut == cut || !t.of(r, x, side, 0):
		case cut != "":
			return ""
		default:
			cut = t.cut
		}
	}
	return cut
}

func (w *work) eavesOfPlane(r *Roof, e *building.Element, x *RoofPlane, tails []tail) *cut {
	ring := plane.PlanRing(x.Ring)
	top, soffit := plane.Fit(x.Ring), x.Soffit()
	gradient, n := top.Gradient(), len(ring)
	result := &cut{roof: r, plane: x}
	thick := x.Thickness.number()
	if x.Pitch < leastPitch || n < 3 || thick < 1 { // nothing to cut
		return result
	}
	up := Point2{top.A / gradient, top.B / gradient}
	var fronts []plane.Shape
	isEaves := make([]bool, n)
	for k, a := range ring {
		c := ring[(k+1)%n]
		length := plane.Dist(a, c)
		if length < leastEaves {
			continue
		}
		u := plane.Unit(a, c)
		in := plane.Left(u)
		steep := in.Dot(up)
		said, byItself := cutOf(e, x.Edge(k))
		if steep < acrossSlope && !(byItself && steep > acrossSlope/2) {
			continue
		}
		against, joint := w.meets(r, x, a, u, length, top, soffit)
		if joint {
			continue
		}
		one, free := Eaves{Side: k, Cut: said}, false
		switch {
		case against && !byItself: // whatever the rest of the roof has
			one.Cut, one.Assumed = building.CutPlumb, true
		case said == "":
			one.Cut, one.Assumed = likeRafters(r, x, k, tails), true
			free = one.Cut == ""
			one.Cut = cmp.Or(one.Cut, building.CutSquare)
		}
		isEaves[k] = true
		result.eaves, result.free = append(result.eaves, one), append(result.free, free)
	}
	for i := range result.eaves {
		one := &result.eaves[i]
		full, stops, steep := 0.0, false, plane.Left(plane.Unit(ring[one.Side], ring[(one.Side+1)%n])).Dot(up)
		switch one.Cut {
		case building.CutSquare:
			full = thick * gradient / math.Hypot(1, gradient) * steep
		case building.CutLevel:
			full = thick * math.Hypot(1, gradient) / (gradient * steep)
		}
		if full > 0 {
			if fronts == nil {
				fronts = w.closing(r, x, soffit)
			}
			depth := w.roomToCut(ring, one.Side, full, fronts, isEaves)
			full, stops = r1(depth), depth < full-1
		}
		result.depths, result.stops = append(result.depths, full), append(result.stops, stops)
	}
	if len(result.eaves) > 0 {
		result.work()
	}
	return result
}

// cutOf is what somebody has said about an eaves, by itself or for the whole roof.
func cutOf(e *building.Element, edge [2]string) (cut string, byItself bool) {
	for _, x := range e.Eaves {
		if x.At(edge[0], edge[1]) {
			return x.Cut, true
		}
	}
	return e.EavesCut, false
}

// meets reports whether something stands against an eaves: another plane, a wall or the building next door. It is a joint
// and no eaves at all where the roof goes on in another plane.
func (w *work) meets(r *Roof, x *RoofPlane, a, u Point2, length float64, top, soffit plane.Plane) (against, joint bool) {
	in := plane.Left(u)
	ends := [2]float64{min(beyondEaves, length/4), max(length-beyondEaves, length*3/4)}
	strip := func(depth [2]float64) plane.Shape { return plane.Polygon(plane.Rectangle(a, u, in, ends, depth)) }
	touches := func(depth [2]float64, shape plane.Shape, low, high func(Point2) float64) (yes, level bool) {
		if s := strip(depth); shape.Near(s, 0) {
			for _, p := range w.Parts(w.Intersection(s, shape)) {
				below, above, same := true, true, true
				for _, q := range p.Outline() {
					below = below && high(q) < soffit.Z(q)-touching
					above = above && low(q) > top.Z(q)+touching
					same = same && math.Abs(high(q)-top.Z(q)) <= sameHeight
				}
				if p.Area() > 1 && !below && !above {
					yes, level = true, level || same
				}
			}
		}
		return yes, level
	}
	for _, o := range w.out.Roofs {
		if o.ID != r.ID && absent(o.State, r) {
			continue
		}
		for i := range o.Planes {
			if p := &o.Planes[i]; p != x {
				yes, level := touches([2]float64{-5, -1}, plane.Polygon(plane.PlanRing(p.Ring)), p.Soffit().Z, plane.Fit(p.Ring).Z)
				against, joint = against || yes, joint || level
			}
		}
	}
	if against {
		return against, joint
	}
	solid := func(s Solid) bool {
		ring := plane.PlanRing(s.Bottom)
		if ring.DoubleArea() < 0 {
			slices.Reverse(ring)
		}
		if len(ring) < 3 || !ring.Simple() {
			return false
		}
		yes, _ := touches([2]float64{-beyondEaves, -1}, plane.Polygon(ring), plane.Fit(s.Bottom).Z, plane.Fit(s.Top).Z)
		return yes
	}
	for _, o := range w.out.Walls {
		if w.levelKnown(o.Storey) && !absent(o.State, r) && slices.ContainsFunc(o.Solids, solid) {
			return true, false
		}
	}
	for _, o := range w.out.Around {
		if !absent(o.State, r) && slices.ContainsFunc(o.Solids, solid) {
			return true, false
		}
	}
	return false, false
}

// closing is what carries or closes a roof plane from below: the walls with their openings, and the cheeks.
func (w *work) closing(r *Roof, x *RoofPlane, soffit plane.Plane) []plane.Shape {
	result := []plane.Shape{} // not nil: looked for
	near := func(_ plane.Ring, top []Point3) bool {
		return !slices.ContainsFunc(top, func(p Point3) bool { return p[2] < soffit.Z(p.Plan())-closeToRoof })
	}
	for _, f := range w.wallsBelow(r, plane.Polygon(plane.PlanRing(x.Ring)), false, near) {
		result = append(result, plane.Polygon(f.ring))
	}
	for _, s := range r.Cheeks {
		if ring := plane.PlanRing(s.Bottom); len(ring) > 2 && ring.Simple() {
			if ring.DoubleArea() < 0 {
				slices.Reverse(ring)
			}
			result = append(result, plane.Polygon(ring))
		}
	}
	return result
}

// roomToCut is how far the underside can end behind an eaves, seen from above: up to the wall, and no further than half
// the way up the sides of the plane that are no eaves themselves.
func (w *work) roomToCut(ring plane.Ring, k int, full float64, fronts []plane.Shape, isEaves []bool) float64 {
	n := len(ring)
	a, c := ring[k], ring[(k+1)%n]
	u, length := plane.Unit(a, c), plane.Dist(a, c)
	in := plane.Left(u)
	for _, step := range []int{n - 1, 1} {
		side := (k + step) % n
		long := func() float64 { return plane.Dist(ring[side], ring[(side+1)%n]) }
		for long() < leastEaves && !isEaves[side] && (side+step)%n != k { // a short piece moves along with the eaves
			side = (side + step) % n
		}
		from, to := ring[side], ring[(side+1)%n]
		if step > 1 {
			from, to = to, from
		}
		if rise := to.Sub(from).Dot(in); rise > slightBend*long() && !isEaves[side] {
			full = min(full, rise/2)
		}
	}
	behind := w.Intersection(plane.Polygon(plane.Rectangle(a, u, in, [2]float64{0, length}, [2]float64{0, full})), plane.Polygon(ring))
	for _, f := range fronts {
		if !f.Near(behind, 0) {
			continue
		}
		for _, p := range w.Parts(w.Intersection(behind, f)) {
			if p.Area() < 1 {
				continue
			}
			for _, q := range p.Outline() {
				full = min(full, max(0, q.Sub(a).Dot(in)))
			}
		}
	}
	return full
}

// cutUnderside moves the edges at the eaves up the slope, each as far as depths says, and writes down how far each of them
// really goes. The other edges stay on their lines, also where the corners of a crooked roof do not lie in one plane.
// Whatever is asked for, the underside has as many corners as the covering, lies below it and does not cross itself. Where
// that cannot be had, all of its edges stay straight below the covering.
func cutUnderside(x *RoofPlane, eaves []Eaves, depths []float64, stops []bool) []Point3 {
	ring, below, fit := plane.PlanRing(x.Ring), x.Inside(), plane.Fit(x.Ring)
	n := len(ring)
	wanted := make([]float64, n)
	for i, e := range eaves {
		wanted[e.Side] = depths[i]
	}
	result := slices.Clone(x.Underside)
	ends := make([][2]float64, n)  // of each side, how deep it is at its two corners
	short := func(side int) bool { // so short that it says nothing about where the others end
		return plane.Dist(ring[side], ring[(side+1)%n]) < leastEaves && !slices.ContainsFunc(eaves, func(e Eaves) bool { return e.Side == side })
	}
	for i, p := range ring {
		before, last := (i+n-1)%n, i
		if short(before) {
			continue // comes with the corner before
		}
		for short(last) && (last+1)%n != before {
			last = (last + 1) % n
		}
		after := (last + 1) % n
		u, v := plane.Unit(ring[before], p), plane.Unit(ring[last], ring[after])
		a, b := atCorner(u, v, [2]float64{plane.Dist(ring[before], p), plane.Dist(ring[last], ring[after])}, wanted[before], wanted[last])
		ends[before][1], ends[last][0] = a, b
		if a == 0 && b == 0 {
			continue
		}
		if last != i { // the short sides between them move along and keep their shape
			back, _ := shift(u, v, a, b)
			for k := i; ; k = (k + 1) % n {
				at := ring[k].Add(a, plane.Left(u)).Add(back, u)
				result[k] = at.At(below[k][2] + fit.Z(at) - fit.Z(ring[k])).Round()
				if k == last {
					break
				}
			}
			continue
		}
		along := func(to int, travel float64) Point3 { // on the edge that stays
			var at Point3
			f := travel / plane.Dist(p, ring[to])
			for k := range at {
				at[k] = below[i][k] + (below[to][k]-below[i][k])*f
			}
			return at.Round()
		}
		switch turn := u.Cross(v); {
		case a == 0:
			result[i] = along(before, b/turn)
		case b == 0:
			result[i] = along(after, a/turn)
		default:
			back, _ := shift(u, v, a, b)
			at := p.Add(a, plane.Left(u)).Add(back, u)
			result[i] = at.At(below[i][2] + fit.Z(at) - fit.Z(p)).Round()
		}
	}
	if !liesBelow(result, ring) {
		result, ends = slices.Clone(x.Underside), make([][2]float64, n)
	}
	for i := range eaves {
		e, end := &eaves[i], ends[eaves[i].Side]
		e.Depth, e.Stops = r1(max(end[0], end[1])), stops[i] || min(end[0], end[1]) < depths[i]-1
	}
	return result
}

// liesBelow reports whether the underside is an area below the covering, seen from above.
func liesBelow(under []Point3, covering plane.Ring) bool {
	ring, shape := plane.PlanRing(under), plane.Polygon(covering)
	return ring.Simple() && ring.DoubleArea() > 0 && !slices.ContainsFunc(ring, func(p Point2) bool { return shape.Distance(p) > 1 })
}

// atCorner is how far the two sides at a corner can go up the slope there, when before and after are what they should do.
// They have the directions u and v and these lengths.
// Sides that go on almost straight end at the same place, where the one that goes less far does: their edges would meet
// far away from the corner. No corner moves further along a side than half its length, so two of them never pass.
func atCorner(u, v Point2, lengths [2]float64, before, after float64) (a, b float64) {
	least := min(before, after)
	apart := max(0, min(1, math.Abs(u.Cross(v))/slightBend-1))
	if u.Dot(v) < 0 {
		apart = 1
	}
	a, b = least+(before-least)*apart, least+(after-least)*apart
	room := [2]float64{lengths[0]/2 + 0.1, lengths[1]/2 + 0.1}
	fits := func(a, b float64) bool {
		s, t := shift(u, v, a, b)
		return math.Abs(s) <= room[0] && math.Abs(t) <= room[1]
	}
	if a == b && a == 0 || fits(a, b) {
		return a, b
	}
	// as much of it as there is room for: first less of the difference, then less of both
	part := func(ok func(float64) bool) float64 {
		low, high := 0.0, 1.0
		for range 30 {
			if mid := (low + high) / 2; ok(mid) {
				low = mid
			} else {
				high = mid
			}
		}
		return low
	}
	if fits(least, least) {
		f := part(func(f float64) bool { return fits(least+(a-least)*f, least+(b-least)*f) })
		return least + (a-least)*f, least + (b-least)*f
	}
	f := part(func(f float64) bool { return fits(least*f, least*f) })
	return least * f, least * f
}

// shift is how far a corner between two sides in the directions u and v moves along each of them when the first goes in by
// a and the second by b.
func shift(u, v Point2, a, b float64) (alongU, alongV float64) {
	turn, cos := u.Cross(v), u.Dot(v)
	if a != b {
		alongU = (a - b) / turn
	}
	alongU -= a * turn / (1 + cos)
	return alongU, alongU*cos + a*turn
}

// depthAt is how far behind an eaves its lower edge lies at a place along it.
func (x *RoofPlane) depthAt(e Eaves, along float64) float64 {
	next := (e.Side + 1) % len(x.Ring)
	a, u := x.Ring[e.Side].Plan(), plane.Unit(x.Ring[e.Side].Plan(), x.Ring[next].Plan())
	from, to := x.Underside[e.Side].Plan().Sub(a), x.Underside[next].Plan().Sub(a)
	s, near, far := from.Dot(u), from.Dot(plane.Left(u)), to.Dot(plane.Left(u))
	if length := to.Dot(u) - s; math.Abs(far-near) > 1 && length > 1 {
		return max(0, near+(far-near)*max(0, min(1, (along-s)/length)))
	}
	return e.Depth
}

// tail is the lower end of a rafter.
type tail struct {
	state        building.State
	at, up       Point3 // the lower and the upper end of its line
	height, down float64
	cut          string // empty when nobody has said it
}

// tails are the lower ends of all rafters; of repeated ones the first stands for all.
func (w *work) tails() []tail {
	var result []tail
	for _, e := range w.b.Elements {
		if e.Type != rafterType || len(e.Line) != 2 || e.Closed {
			continue
		}
		line := w.memberLine(e, nil)
		if line == nil {
			continue
		}
		height, _ := w.dims.value(e.ID, "height", usualMember)
		one := tail{e.State.Or(), line[0], line[1], height, belowLine(e.Level, height), e.Ends[0]}
		if line[0][2] > line[1][2] {
			one.at, one.up, one.cut = line[1], line[0], e.Ends[1]
		}
		result = append(result, one)
	}
	return result
}

// slope is how much the rafter rises for each millimetre seen from above, and which way.
func (t *tail) slope() (u Point2, slope float64) {
	run := plane.Dist(t.at.Plan(), t.up.Plan())
	if run < 1 {
		return Point2{}, 0
	}
	return plane.Unit(t.at.Plan(), t.up.Plan()), (t.up[2] - t.at[2]) / run
}

// of reports whether the rafter ends at a side of a roof plane, and as steep as the plane is. deep is how far behind the
// edge it may end there.
func (t *tail) of(r *Roof, x *RoofPlane, side int, deep float64) bool {
	if absent(r.State, &Roof{State: t.state}) || absent(t.state, r) {
		return false
	}
	u, slope := t.slope()
	top, thick, slant := plane.Fit(x.Ring), x.Thickness.number(), math.Hypot(1, slope)
	if slope == 0 || math.Abs(math.Atan(top.A*u[0]+top.B*u[1])-math.Atan(slope))*180/math.Pi > alongRafters {
		return false
	}
	at := t.at.Plan()
	covering, middle := top.Z(at), t.at[2]+(t.height/2-t.down)*slant
	if middle > covering+touching || middle < covering-(thick+t.height)*slant {
		return false // it belongs to another roof, or to none
	}
	a, c := x.Ring[side].Plan(), x.Ring[(side+1)%len(x.Ring)].Plan()
	v := plane.Unit(a, c)
	along, depth := at.Sub(a).Dot(v), at.Sub(a).Dot(plane.Left(v))
	return along >= -touching && along <= plane.Dist(a, c)+touching && depth >= -beyondEaves-t.height && depth <= max(thick, deep)+beyondEaves
}

// likeEaves is how the lower end of a rafter is cut when nobody has said it: like the eaves above it, else square. Its
// line is often given up to the edge of the covering, so it is drawn only as far as the cut of the roof and does not stick
// out below. One that goes on beyond the edge, or ends before the cut, is as long as somebody has said.
func (w *work) likeEaves(t tail) endCut {
	for _, r := range w.out.Roofs {
		for i := range r.Planes {
			x := &r.Planes[i]
			for _, e := range x.Eaves {
				if !t.of(r, x, e.Side, e.Depth) {
					continue
				}
				a := x.Ring[e.Side].Plan()
				v := plane.Unit(a, x.Ring[(e.Side+1)%len(x.Ring)].Plan())
				in, depth := plane.Left(v), x.depthAt(e, t.at.Plan().Sub(a).Dot(v))
				if depth == 0 {
					return endCut{word: building.CutPlumb}
				}
				u, slope := t.slope()
				along := max(in.Dot(u), 0.1)
				far := depth / along // from the edge along the rafter, seen from above
				thick, slant := x.Thickness.number(), math.Hypot(1, slope)
				back := 0.0
				if at := t.at.Plan(); at.Sub(a).Dot(in) > -touching {
					deep := (plane.Fit(x.Ring).Z(at) - t.at[2]) / (thick * slant) // 0 at the covering, 1 at the underside
					back = max(depth*deep-at.Sub(a).Dot(in), 0) / along * slant
				}
				if e.Cut == building.CutSquare && !e.Stops {
					return endCut{word: building.CutSquare, back: back}
				}
				return endCut{shift: slope - far*slant/thick, back: back}
			}
		}
	}
	return endCut{}
}

// cutAt is the height of the cut above a place between the edge of the covering and that of the underside; elsewhere it is
// soffit, the height of the underside there.
func (x *RoofPlane) cutAt(q Point2, soffit float64) float64 {
	for _, e := range x.Eaves {
		a, c := x.Ring[e.Side], x.Ring[(e.Side+1)%len(x.Ring)]
		u, length := plane.Unit(a.Plan(), c.Plan()), plane.Dist(a.Plan(), c.Plan())
		in := plane.Left(u)
		along, depth := q.Sub(a.Plan()).Dot(u), q.Sub(a.Plan()).Dot(in)
		cut := x.depthAt(e, along)
		if along < 0 || along > length || depth >= cut {
			continue
		}
		edge := a[2] + (c[2]-a[2])*along/length
		return edge + (x.Soffit().Z(q.Add(cut-depth, in))-edge)*max(depth, 0)/cut
	}
	return soffit
}
