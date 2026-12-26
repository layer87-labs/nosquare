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
	Depth   float64 `json:"depth"`   // mm by which the underside ends further in than the covering, seen from above
	// Stops says that the cut goes less far than it should: a wall stands there, or the plane is too small.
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
	type cut struct {
		plane *RoofPlane
		under []Point3
		eaves []Eaves
	}
	var all []cut
	tails := w.tails()
	for _, r := range w.out.Roofs {
		if e := w.b.Element(r.ID); !w.glass(r.Type) {
			w.At(r.ID)
			for i := range r.Planes {
				if eaves := w.eavesOfPlane(r, e, &r.Planes[i], tails); len(eaves) > 0 {
					all = append(all, cut{&r.Planes[i], cutUnderside(&r.Planes[i], eaves), eaves})
				}
				if w.Err() != nil {
					return
				}
			}
		}
	}
	for _, c := range all { // each was worked out beside the others as they were
		c.plane.Underside, c.plane.Eaves = c.under, c.eaves
	}
}

func (w *work) glass(kind string) bool {
	t, _ := w.b.Registry.Type(kind)
	return t.Appearance == "glass"
}

// likeRafters is how an eaves is cut when nobody has said it: like the rafters there, when it is known of them and all are
// alike. Else they would stick out of the roof. Without them it is square.
func likeRafters(r *Roof, x *RoofPlane, side int, tails []tail) string {
	cut := ""
	for _, t := range tails {
		switch {
		case t.cut == "" || t.cut == cut || !t.of(r, x, side, 0):
		case cut != "":
			return building.CutSquare
		default:
			cut = t.cut
		}
	}
	return cmp.Or(cut, building.CutSquare)
}

func (w *work) eavesOfPlane(r *Roof, e *building.Element, x *RoofPlane, tails []tail) []Eaves {
	ring := plane.PlanRing(x.Ring)
	top, soffit := plane.Fit(x.Ring), x.Soffit()
	gradient, n := top.Gradient(), len(ring)
	thick := x.Thickness.number()
	if x.Pitch < leastPitch || n < 3 || thick < 1 { // nothing to cut
		return nil
	}
	up := Point2{top.A / gradient, top.B / gradient}
	var fronts []plane.Shape
	var result []Eaves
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
		one := Eaves{Side: k, Cut: said}
		switch {
		case against && !byItself: // whatever the rest of the roof has
			one.Cut, one.Assumed = building.CutPlumb, true
		case said == "":
			one.Cut, one.Assumed = likeRafters(r, x, k, tails), true
		}
		full := 0.0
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
			depth := w.roomToCut(ring, k, full, fronts)
			one.Depth, one.Stops = r1(depth), depth < full-1
		}
		result = append(result, one)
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
	for _, f := range w.fronts(r, plane.Polygon(plane.PlanRing(x.Ring)), soffit, closeToRoof) {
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
// the way up the sides of the plane.
func (w *work) roomToCut(ring plane.Ring, k int, full float64, fronts []plane.Shape) float64 {
	n := len(ring)
	a, c := ring[k], ring[(k+1)%n]
	u, length := plane.Unit(a, c), plane.Dist(a, c)
	in := plane.Left(u)
	for _, side := range [][2]Point2{{a, ring[(k+n-1)%n]}, {c, ring[(k+2)%n]}} {
		if rise := side[1].Sub(side[0]).Dot(in); rise > slightBend*plane.Dist(side[0], side[1]) { // else it is eaves as well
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

// cutUnderside is the underside with the edges at the eaves moved up the slope. Its other edges stay on their lines, also
// where the corners of a crooked roof do not lie in one plane. It has as many corners as the covering.
func cutUnderside(x *RoofPlane, eaves []Eaves) []Point3 {
	ring, below, fit := plane.PlanRing(x.Ring), x.Inside(), plane.Fit(x.Ring)
	n := len(ring)
	depths := make([]float64, n)
	for _, e := range eaves {
		depths[e.Side] = e.Depth
	}
	result := slices.Clone(x.Underside)
	for i, p := range ring {
		before, after := (i+n-1)%n, (i+1)%n
		a, b := depths[before], depths[i]
		if a == 0 && b == 0 {
			continue
		}
		u, v := plane.Unit(ring[before], p), plane.Unit(p, ring[after])
		turn := u.Cross(v)
		along := func(to int, travel float64) Point3 { // on the edge that stays
			var at Point3
			f := travel / plane.Dist(p, ring[to])
			for k := range at {
				at[k] = below[i][k] + (below[to][k]-below[i][k])*f
			}
			return at.Round()
		}
		switch {
		case math.Abs(turn) < 0.02: // straight on: the cut that goes less far counts for the corner
			at := p.Add(min(a, b), plane.Left(u))
			result[i] = at.At(below[i][2] + fit.Z(at) - fit.Z(p)).Round()
		case a == 0:
			result[i] = along(before, b/turn)
		case b == 0:
			result[i] = along(after, a/turn)
		default:
			at := p.Add(a, plane.Left(u)).Add((a*u.Dot(v)-b)/turn, u)
			result[i] = at.At(below[i][2] + fit.Z(at) - fit.Z(p)).Round()
		}
	}
	return result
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
				if e.Depth == 0 {
					return endCut{word: building.CutPlumb}
				}
				u, slope := t.slope()
				a := x.Ring[e.Side].Plan()
				in := plane.Left(plane.Unit(a, x.Ring[(e.Side+1)%len(x.Ring)].Plan()))
				along := max(in.Dot(u), 0.1)
				far := e.Depth / along // from the edge along the rafter, seen from above
				thick, slant := x.Thickness.number(), math.Hypot(1, slope)
				back := 0.0
				if at := t.at.Plan(); at.Sub(a).Dot(in) > -touching {
					deep := (plane.Fit(x.Ring).Z(at) - t.at[2]) / (thick * slant) // 0 at the covering, 1 at the underside
					back = max(e.Depth*deep-at.Sub(a).Dot(in), 0) / along * slant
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
		if along < 0 || along > length || depth >= e.Depth {
			continue
		}
		edge := a[2] + (c[2]-a[2])*along/length
		return edge + (x.Soffit().Z(q.Add(e.Depth-depth, in))-edge)*max(depth, 0)/e.Depth
	}
	return soffit
}
