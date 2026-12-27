package geometry

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	leastBox   = 50.0   // mm between an eaves and the wall, below which there is nothing to close
	mostBox    = 1500.0 // mm; a wall further back does not end a box
	leastFront = 150.0  // mm, height of a box in front, also where the rafters are cut level
	behindEdge = 20.0   // mm below the covering, where a box begins
	evenWall   = 30.0   // mm by which the wall behind an eaves may step back
	mostBeside = 1000.0 // mm that an eaves may go on beside the wall, over a verge; at a hip as far as in front of the wall
)

// Why a level box is not built.
const (
	BoxNoRoom  = "room"    // no wall stands close behind the eaves along all of it
	BoxOpening = "opening" // it would lie in front of a window or door
)

// SideTrim is how one edge of a roof plane is clad.
type SideTrim struct {
	Side int `json:"side"` // from this corner of the ring to the next one
	building.Trim
	// Box is the body below an eaves that is closed level.
	Box *Solid `json:"box,omitempty"`
	// Instead says why there is no box although somebody has asked for one: BoxNoRoom or BoxOpening. The underside is
	// closed along the slope then.
	Instead string `json:"instead,omitempty"`
}

// looks reports whether the file needs the format 1.11: somebody has said what a roof looks like, or a shed lies below a
// surface where something is planned or gone.
func (g *Geometry) looks() bool {
	if g.Site != nil && slices.ContainsFunc(g.Site.Objects, func(x *SiteObject) bool { return x.AreasBelow != nil }) {
		return true
	}
	return slices.ContainsFunc(g.Roofs, func(r *Roof) bool {
		return r.CoveringColor != "" || r.Trim != nil || slices.ContainsFunc(r.Planes, func(p RoofPlane) bool { return len(p.Trims) > 0 })
	})
}

// trims adds what somebody has said about the look of the roofs. What is only usual is not written.
func (w *work) trims() {
	for _, r := range w.out.Roofs {
		e := w.b.Element(r.ID)
		if w.glass(r.Type) {
			continue
		}
		w.At(r.ID)
		sides := make([][]SideTrim, len(r.Planes))
		for i := range r.Planes {
			x := &r.Planes[i]
			for k := range x.Ring {
				one, edge := SideTrim{Side: k}, x.Edge(k)
				own := slices.IndexFunc(e.Trims, func(t building.EdgeTrim) bool { return t.At(edge[0], edge[1]) })
				if own >= 0 {
					one.Trim = e.Trims[own].Trim
				}
				one.Trim = one.Over(e.Trim)
				if one.Below == building.BelowLevel && slices.ContainsFunc(x.Eaves, func(e Eaves) bool { return e.Side == k }) {
					if !w.addition(LookMissing, r.ID, func() { one.Box, one.Instead = w.box(r, x, k) }) {
						one.Box, one.Instead = nil, ""
					}
				} else if own < 0 {
					continue
				}
				sides[i] = append(sides[i], one)
			}
		}
		r.CoveringColor, r.Trim = e.CoveringColor, e.Trim
		for i, trims := range sides {
			r.Planes[i].Trims = trims
		}
	}
}

// plain takes the look of the roofs away again, so that nothing half done is left.
func (w *work) plain() {
	for _, r := range w.out.Roofs {
		r.CoveringColor, r.Trim = "", nil
		for i := range r.Planes {
			r.Planes[i].Trims = nil
		}
	}
}

// box closes the room between an eaves and the wall behind it, from the lower edge of the front straight back.
func (w *work) box(r *Roof, x *RoofPlane, k int) (*Solid, string) {
	ring, soffit := plane.PlanRing(x.Ring), x.Soffit()
	n := len(ring)
	next := (k + 1) % n
	a, c := ring[k], ring[next]
	u, length := plane.Unit(a, c), plane.Dist(a, c)
	in := plane.Left(u)
	low := min(x.Underside[k][2], x.Underside[next][2], x.Ring[k][2]-leastFront, x.Ring[next][2]-leastFront)

	strip := w.Intersection(plane.Polygon(plane.Rectangle(a, u, in, [2]float64{0, length}, [2]float64{0, mostBox})), plane.Polygon(ring))
	type piece struct{ from, to, depth float64 }
	var walls []piece
	for _, f := range w.closing(r, x, soffit) {
		if !f.Near(strip, 0) {
			continue
		}
		for _, p := range w.Parts(w.Intersection(strip, f)) {
			if p.Area() < 1 {
				continue
			}
			one := piece{math.Inf(1), math.Inf(-1), math.Inf(1)}
			for _, q := range p.Outline() {
				s := q.Sub(a).Dot(u)
				one = piece{min(one.from, s), max(one.to, s), min(one.depth, q.Sub(a).Dot(in))}
			}
			walls = append(walls, one)
		}
	}
	if len(walls) == 0 {
		return nil, BoxNoRoom
	}
	slices.SortFunc(walls, func(p, q piece) int { return cmp.Compare(p.from, q.from) })
	depth := slices.MinFunc(walls, func(p, q piece) int { return cmp.Compare(p.depth, q.depth) }).depth
	start := walls[0].from
	reached, end := start, start
	for _, p := range walls {
		if end = max(end, p.to); p.depth <= depth+evenWall && p.from <= reached+evenWall {
			reached = max(reached, p.to)
		}
	}
	beside := max(mostBeside, depth+evenWall)
	if depth < leastBox || reached < end-evenWall || start > beside || length-reached > beside {
		return nil, BoxNoRoom
	}
	for _, o := range w.out.Openings {
		if !w.levelKnown(o.Storey) || absent(o.State, r) || max(o.QuadOutside[2][2], o.QuadOutside[3][2]) < low+1 ||
			min(o.QuadOutside[0][2], o.QuadOutside[1][2]) > max(x.Ring[k][2], x.Ring[next][2]) {
			continue
		}
		for _, q := range openingRing(o) {
			if at := q.Sub(a); at.Dot(u) > 0 && at.Dot(u) < length && at.Dot(in) > 0 && at.Dot(in) < depth+evenWall {
				return nil, BoxOpening
			}
		}
	}

	// along the edge beside it, so that two boxes meet below a hip
	depth-- // clear of the wall
	corner := func(from, to Point2) (Point2, bool) {
		along, rise := plane.Unit(from, to), 0.0
		if plane.Dist(from, to) >= leastEaves {
			rise = along.Dot(in)
		}
		if rise < slightBend {
			return from.Add(depth, in), true
		}
		return from.Add(depth/rise, along), depth/rise <= plane.Dist(from, to)
	}
	back, one := corner(a, ring[(k+n-1)%n])
	front, other := corner(c, ring[(next+1)%n])
	if !one || !other || front.Sub(back).Dot(u) < 0 {
		return nil, BoxNoRoom
	}
	outline := []Point2{a, c, front, back}
	heights := [4]float64{x.Ring[k][2] - behindEdge, x.Ring[next][2] - behindEdge, soffit.Z(front), soffit.Z(back)}
	box := &Solid{Role: "body"}
	for i, p := range outline {
		box.Bottom = append(box.Bottom, p.At(low).Round())
		box.Top = append(box.Top, p.At(max(heights[i], low)).Round())
	}
	return box, ""
}
