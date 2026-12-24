package plot

import (
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Survey is how well a point of the plot is known and how to measure it better.
type Survey struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	At         *geometry.Point2 `json:"at"`
	Sigma      float64          `json:"sigma"`
	Determined bool             `json:"determined"`
	Checked    bool             `json:"checked"` // there is more than its place needs, so a mistake would show
	Level      bool             `json:"level"`   // the height of the terrain was measured here
	Line       bool             `json:"line"`    // a line in the ground passes here
	Depth      bool             `json:"depth"`   // and its depth is known
	From       []string         `json:"from"`    // the corners and points from which it is measured well
	Refs       []From           `json:"-"`       // the same as points
}

// Points tells about every point of the plot, in the order of the model.
func Points(b *building.Building, r *geometry.Result) []Survey {
	if b.Plot == nil {
		return nil
	}
	g := r.Geometry
	house, _ := House(g)
	places := NewPlaces(g)
	at := map[string]*geometry.Point{}
	for _, p := range g.Points {
		at[p.ID] = p
	}
	refs := References(b, g)
	levels, depths, lines := map[string]bool{}, map[string]bool{}, map[string]bool{}
	checked := checkedPoints(b.Plot)
	for _, o := range b.Plot.Observations {
		if o.Kind == observation.LevelTransfer {
			levels[o.From], levels[o.To] = true, true
		}
	}
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			for _, p := range x.Ground {
				if p == nil || p.Point == "" || x.State == building.Removed {
					continue
				}
				if _, before := depths[p.Point]; !before {
					depths[p.Point] = true
				}
				lines[p.Point], depths[p.Point] = true, depths[p.Point] && p.Depth != nil
			}
		}
	}
	var out []Survey
	for _, p := range b.Plot.Points {
		s := Survey{ID: p.ID, Name: places.Label(p.ID), Level: levels[p.ID], Line: lines[p.ID], Depth: depths[p.ID], From: []string{}}
		if x := at[p.ID]; x != nil && x.X != nil && x.Y != nil {
			here := geometry.Point2{*x.X, *x.Y}
			s.At, s.Determined = &here, x.Determined
			if x.SigmaXY != nil {
				s.Sigma = *x.SigmaXY
			}
			s.Checked = s.Determined && checked[p.ID]
			s.Refs = Best(here, slices.DeleteFunc(slices.Clone(refs), func(f From) bool { return f.Point == p.ID }), house)
			for _, f := range s.Refs {
				s.From = append(s.From, places.Label(f.Point))
			}
		}
		out = append(out, s)
	}
	return out
}

// checkedPoints are the points with more measurements than their place needs. A measurement to a point that itself has
// only two is used up for the place of that one.
func checkedPoints(p *building.Plot) map[string]bool {
	left := map[string]bool{}
	for _, x := range p.Points {
		left[x.ID] = true
	}
	for changed := true; changed; {
		changed = false
		conditions := map[string]int{}
		for _, x := range p.Points {
			conditions[x.ID] = len(x.On) / 2
		}
		counted := map[string]bool{} // the same length measured twice checks no other
		for _, o := range p.Observations {
			places := o.Mentioned()
			if slices.ContainsFunc(places, func(id string) bool { known, ours := left[id]; return ours && !known }) {
				continue
			}
			key := string(o.Kind) + "|" + strings.Join(slices.Sorted(slices.Values(places)), "|")
			if counted[key] {
				continue
			}
			counted[key] = true
			conditionsOf := map[observation.Kind]int{observation.Distance: 1, observation.Offset: 1, observation.Coordinate: 2}[o.Kind]
			if o.Kind == observation.Offset && o.AlongKnown {
				conditionsOf = 2
			}
			for _, id := range places {
				conditions[id] += conditionsOf
			}
		}
		for id, still := range left {
			if still && conditions[id] <= 2 {
				left[id], changed = false, true
			}
		}
	}
	return left
}

// References are the points to measure from: the corners of the house and the boundary stones that have a place.
func References(b *building.Building, g *geometry.Geometry) []From {
	_, corners := House(g)
	var refs []From
	for _, c := range corners {
		refs = append(refs, From{c.Point, c.At})
	}
	if b.Plot == nil {
		return refs
	}
	stones := map[string]bool{}
	for _, p := range b.Plot.Points {
		stones[p.ID] = p.Kind == "boundary_stone"
	}
	for _, p := range g.Points {
		if stones[p.ID] && p.Determined && p.X != nil && p.Y != nil {
			refs = append(refs, From{p.ID, plane.P2{*p.X, *p.Y}})
		}
	}
	return refs
}

// GroundStorey is the storey whose floor heights in the garden are measured from.
func GroundStorey(b *building.Building) string { return b.Info.Datum.Storey }

// Outwards says on which side of the line a-b the garden lies: 1 to the left, -1 to the right, 0 when the line is no
// wall of the house.
func Outwards(g *geometry.Geometry, a, b string) float64 {
	var p, q *plane.P2
	house, corners := House(g)
	for _, c := range corners {
		at := c.At
		if c.Point == a {
			p = &at
		}
		if c.Point == b {
			q = &at
		}
	}
	if p == nil || q == nil || plane.Dist(*p, *q) == 0 {
		return 0
	}
	u := plane.Unit(*p, *q)
	middle := p.Add(plane.Dist(*p, *q)/2, u)
	inside := func(side float64) bool {
		at := middle.Add(side*2*behind, plane.Left(u))
		return slices.ContainsFunc(house, func(r plane.Ring) bool { return r.Contains(at) })
	}
	switch l, r := inside(1), inside(-1); {
	case l == r:
		return 0
	case l:
		return -1
	}
	return 1
}
