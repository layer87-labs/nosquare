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

// Pieces says of how many planes a side of a roof consists: those that go on in the same slope, seam to seam. No panel
// crosses a seam, because each plane is laid by itself.
func (g *Geometry) Pieces(on OnRoof) int {
	_, start := g.sideOf(on)
	if start == nil {
		return 0
	}
	outline := func(x *RoofPlane) plane.Ring { // all of them the same way round
		ring := plane.PlanRing(x.Ring)
		if ring.DoubleArea() < 0 {
			slices.Reverse(ring)
		}
		return ring
	}
	top := plane.Fit(start.Ring)
	var level []plane.Ring // the other planes as high as this one
	for _, r := range g.Roofs {
		if r.State == building.Removed || r.Type == RoofWindowType || g.Types[r.Type].Appearance == "glass" {
			continue
		}
		for i := range r.Planes {
			x := &r.Planes[i]
			if x != start && !slices.ContainsFunc(x.Ring, func(p Point3) bool { return math.Abs(p[2]-top.Z(p.Plan())) > standsOut }) {
				level = append(level, outline(x))
			}
		}
	}
	kit := plane.NewKit(context.Background())
	over := func(a, b plane.Ring) bool { // such as a new roof on the old one
		return kit.Intersection(plane.Polygon(a), plane.Polygon(b)).Area() > 0.1*plane.Polygon(b).Area()
	}
	side := []plane.Ring{outline(start)}
	for before := 0; len(side) > before; {
		before = len(side)
		level = slices.DeleteFunc(level, func(x plane.Ring) bool {
			if !slices.ContainsFunc(side, func(y plane.Ring) bool { return seam(y, x) }) || slices.ContainsFunc(side, func(y plane.Ring) bool { return over(y, x) }) {
				return false
			}
			side = append(side, x)
			return true
		})
	}
	return len(side)
}

// seam reports whether two outlines that run the same way round lie side by side at an edge.
func seam(a, b plane.Ring) bool {
	const (
		apart = 50.0  // mm between the two edges
		least = 100.0 // mm that they run along each other
	)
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
			if min(long, far.Dot(u))-max(0, near.Dot(u)) >= least && max(math.Abs(far.Dot(plane.Left(u))), math.Abs(near.Dot(plane.Left(u)))) <= apart {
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
