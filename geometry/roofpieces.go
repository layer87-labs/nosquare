package geometry

import (
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func (g *Geometry) sideOf(on OnRoof) (*Roof, *RoofPlane) {
	for _, r := range g.Roofs {
		if r.ID != on.Roof {
			continue
		}
		for i := range r.Planes {
			if r.Planes[i].ID == on.Plane {
				return r, &r.Planes[i]
			}
		}
	}
	return nil, nil
}

// Pieces says of how many planes the sides of roofs consist: those that go on in the same slope, seam to seam. No panel
// crosses a seam, because each plane is laid by itself. A side is missing when nobody knows it, or when the building has
// more planes side by side than are worth comparing for a hint.
func (g *Geometry) Pieces(sides []OnRoof) map[OnRoof]int {
	result, _ := g.pieces(sides, 20_000)
	return result
}

// pieces also says how many pairs of planes it has compared.
func (g *Geometry) pieces(sides []OnRoof, most int) (result map[OnRoof]int, compared int) {
	type piece struct {
		on        OnRoof
		at        *RoofPlane
		glass     bool
		ring      plane.Ring // all of them the same way round
		low, high Point2
	}
	var all []*piece
	for _, r := range g.Roofs {
		if r.State == building.Removed || r.Type == RoofWindowType {
			continue
		}
		for i := range r.Planes {
			x := &piece{on: OnRoof{r.ID, r.Planes[i].ID}, at: &r.Planes[i], glass: g.Types[r.Type].Appearance == "glass", ring: plane.PlanRing(r.Planes[i].Ring)}
			if x.ring.DoubleArea() < 0 {
				slices.Reverse(x.ring)
			}
			x.low, x.high = x.ring.Bounds()
			all = append(all, x)
		}
	}
	near := func(a, b *piece) bool {
		for k := range 2 {
			if a.low[k] > b.high[k]+seamApart || b.low[k] > a.high[k]+seamApart {
				return false
			}
		}
		return true
	}
	kit := plane.NewKit(context.Background())
	over := func(a, b *piece) bool { // such as a new roof on the old one
		return kit.Intersection(plane.Polygon(a.ring), plane.Polygon(b.ring)).Area() > 0.1*plane.Polygon(b.ring).Area()
	}
	result = map[OnRoof]int{}
	for _, on := range sides {
		start := slices.IndexFunc(all, func(x *piece) bool { return x.on == on })
		if start < 0 || result[on] > 0 {
			continue
		}
		top := plane.Fit(all[start].at.Ring)
		var rest []*piece // the other planes as high as this one
		for i, x := range all {
			if i != start && x.glass == all[start].glass && !slices.ContainsFunc(x.at.Ring, func(p Point3) bool { return math.Abs(p[2]-top.Z(p.Plan())) > standsOut }) {
				rest = append(rest, x)
			}
		}
		side := []*piece{all[start]}
		for i := 0; i < len(side); i++ { // it grows as long as there are neighbours
			rest = slices.DeleteFunc(rest, func(x *piece) bool {
				if compared > most || !near(side[i], x) {
					return false
				}
				if compared++; !seam(side[i].ring, x.ring) {
					return false
				}
				if !slices.ContainsFunc(side, func(y *piece) bool {
					if !near(y, x) {
						return false
					}
					compared++
					return over(y, x)
				}) {
					side = append(side, x)
				}
				return true
			})
		}
		if compared > most || kit.Err() != nil { // what is only half known is not said
			break
		}
		for _, x := range side {
			result[x.on] = len(side)
		}
	}
	return result, compared
}

const seamApart = 50.0 // mm in plan between two edges that make a seam

// seam reports whether two outlines that run the same way round lie side by side at an edge.
func seam(a, b plane.Ring) bool {
	const least = 100.0 // mm that the two edges run along each other
	for i, p := range a {
		q := a[(i+1)%len(a)]
		long := plane.Dist(p, q)
		if long < least {
			continue
		}
		u := plane.Unit(p, q)
		for k, r := range b {
			// the edge of a neighbour runs the other way
			far, near := r.Sub(p), b[(k+1)%len(b)].Sub(p)
			if min(long, far.Dot(u))-max(0, near.Dot(u)) >= least && max(math.Abs(far.Dot(plane.Left(u))), math.Abs(near.Dot(plane.Left(u)))) <= seamApart {
				return true
			}
		}
	}
	return false
}

// CloserEdge is a slightly smaller distance to the edges of a roof with which more panels have their place.
type CloserEdge struct {
	Edge float64 `json:"edge"` // mm
	More int     `json:"more"` // panels
}

// CloserEdges finds them for fields that are laid in rows. Whether such a distance is allowed it does not say.
func (g *Geometry) CloserEdges(ids []string) map[string]CloserEdge {
	const (
		step  = 10.0  // mm
		most  = 100.0 // mm: with more it is another distance and not a slightly smaller one
		least = 0.5   // of the distance that was wanted
	)
	result := map[string]CloserEdge{}
	budget := &effort{panels: math.MaxInt, tests: maxTests / 3} // it is only a hint
	for _, f := range g.Solar {
		roof, x := g.sideOf(f.OnRoof)
		if !slices.Contains(ids, f.ID) || x == nil {
			continue
		}
		s := newSlope(roof, x)
		var around []blocked
		for _, k := range f.KeptFree {
			o := blocked{id: k.ID, clear: f.Clearance}
			for _, p := range k.Ring {
				o.ring = append(o.ring, s.of(p.Plan()))
			}
			o.low, o.high = o.ring.Bounds()
			around = append(around, o)
		}
		for _, other := range g.Solar {
			if other == f || other.OnRoof != f.OnRoof {
				continue
			}
			for _, p := range other.Panels {
				at := s.of(p.Solid.Bottom[0].Plan())
				around = append(around, rectangleOf(other.ID, [2]Point2{at, at.Add(1, other.Size)}, f.Gap))
			}
		}
		ring := gridRing(&s)
		more := func(edge float64) int {
			found, _ := fill(ring, f.Size, f.Gap, edge, around, budget)
			return len(found) - len(f.Panels) - len(f.Without)
		}
		first := math.Ceil(f.Edge/step)*step - step
		last := math.Ceil(max(f.Edge-most, f.Edge*least)/step) * step
		if last > first || more(last) <= 0 {
			continue
		}
		for edge := first; edge >= last; edge -= step {
			if n := more(edge); n > 0 {
				result[f.ID] = CloserEdge{edge, n}
				break
			}
		}
	}
	return result
}
