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
	Two        bool             `json:"two"`       // two places fit, here or at a point from which this one was measured
	Other      *geometry.Point2 `json:"other"`     // the other place, where two distances leave two and an estimate has picked one
	Perhaps    bool             `json:"perhaps"`   // a second place may fit and only an estimate has picked this one
	Estimated  bool             `json:"estimated"` // without what was estimated it has no place
	Checked    bool             `json:"checked"`   // there is more than its place needs, so a mistake would show
	Level      bool             `json:"level"`     // the height of the terrain was measured here
	Line       bool             `json:"line"`      // a line in the ground passes here
	Depth      bool             `json:"depth"`     // and its depth is known
	From       []string         `json:"from"`      // the corners and points from which it is measured well
	Refs       []From           `json:"-"`         // the same as points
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
	two, held := twoPlaces(b.Plot, r.Report.Skipped), standing(b.Plot)
	var out []Survey
	for _, p := range b.Plot.Points {
		s := Survey{ID: p.ID, Name: places.Label(p.ID), Level: levels[p.ID], Line: lines[p.ID], Depth: depths[p.ID], From: []string{}}
		if x := at[p.ID]; x != nil && x.X != nil && x.Y != nil {
			here := geometry.Point2{*x.X, *x.Y}
			s.At, s.Determined = &here, x.Determined
			s.Two = !s.Determined && two[p.ID]
			s.Estimated = !s.Two && !held[p.ID]
			s.Perhaps = !s.Two && !s.Estimated && PerhapsTwo(b.Plot, p.ID)
			if s.Two {
				s.Other = mirrored(b.Plot, p.ID, here, at)
			}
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

// PerhapsTwo reports whether a second place may fit the measurements of a point that somebody has estimated as well: it is
// held by at most two of them, and one is a distance. That holds in whatever order points and measurements were entered.
func PerhapsTwo(p *building.Plot, id string) bool {
	estimate, distance := false, false
	held := map[string]int{}
	for _, x := range p.Points {
		if x.ID == id && len(x.On) == 2 {
			held["on"] = 1
		}
	}
	for _, o := range p.Observations {
		places, conditions := o.Mentioned(), conditionsOf(o)
		if conditions == 0 || !slices.Contains(places, id) {
			continue
		}
		if guessedAt(o) {
			estimate = estimate || o.Kind == observation.Distance || o.At == id
			continue
		}
		if o.Kind != observation.Distance && o.At != id { // tells where the other one is
			continue
		}
		distance = distance || o.Kind == observation.Distance
		key := string(o.Kind) + "|" + strings.Join(slices.Sorted(slices.Values(places)), "|") // twice the same counts once
		held[key] = max(held[key], conditions)
	}
	sum := 0
	for _, n := range held {
		sum += n
	}
	return estimate && distance && sum <= 2
}

// mirrored is the other place of a point that two measured distances and an estimate hold.
func mirrored(p *building.Plot, id string, here geometry.Point2, at map[string]*geometry.Point) *geometry.Point2 {
	var from []geometry.Point2
	guess := false
	for _, o := range p.Observations {
		if !slices.Contains(o.Mentioned(), id) || o.Kind == observation.LevelTransfer {
			continue
		}
		if guessedAt(o) {
			guess = guess || conditionsOf(o) > 0
			continue
		}
		if o.Kind != observation.Distance {
			if conditionsOf(o) > 0 && o.At == id {
				return nil
			}
			continue
		}
		q := at[o.From]
		if o.From == id {
			q = at[o.To]
		}
		if q != nil && q.X != nil && q.Y != nil && !slices.Contains(from, geometry.Point2{*q.X, *q.Y}) {
			from = append(from, geometry.Point2{*q.X, *q.Y})
		}
	}
	if !guess || len(from) != 2 {
		return nil
	}
	u := plane.Unit(from[0], from[1])
	other := here.Add(-2*u.Cross(here.Sub(from[0])), plane.Left(u)).Round()
	return &other
}

// guessedAt reports whether somebody only estimated a value.
func guessedAt(o *observation.Observation) bool { return o.Source == "assumption" }

// conditionsOf is how much of a place in the plan an observation tells: a place needs two.
func conditionsOf(o *observation.Observation) int {
	switch {
	case o.Kind == observation.Coordinate, o.Kind == observation.Offset && o.AlongKnown:
		return 2
	case o.Kind == observation.Distance, o.Kind == observation.Offset:
		return 1
	}
	return 0
}

// twoPlaces are the points for which two places fit, and those that have no place without such a point.
func twoPlaces(p *building.Plot, skipped []geometry.Skipped) map[string]bool {
	two := map[string]bool{}
	for _, s := range skipped {
		if s.Rule == "plot_point_ambiguous" {
			two[s.ID] = true
		}
	}
	return hanging(p, two)
}

// hanging adds the points that have no place without one of these.
func hanging(p *building.Plot, two map[string]bool) map[string]bool {
	if len(two) == 0 {
		return two
	}
	sure := reached(p, func(id string) bool { return !two[id] }, func(*observation.Observation) bool { return true })
	for _, x := range p.Points {
		if !sure[x.ID] {
			two[x.ID] = true
		}
	}
	return two
}

// TwoPlaces are the points for which the measurements may allow a second place, and those that hang on such a one.
func TwoPlaces(b *building.Building, r *geometry.Result) map[string]bool {
	two := map[string]bool{}
	if b.Plot == nil {
		return two
	}
	for _, s := range r.Report.Skipped {
		if s.Rule == "plot_point_ambiguous" {
			two[s.ID] = true
		}
	}
	guessed := map[string]bool{}
	for _, o := range b.Plot.Observations {
		if guessedAt(o) {
			for _, id := range o.Mentioned() {
				guessed[id] = true
			}
		}
	}
	for _, x := range b.Plot.Points {
		if guessed[x.ID] && PerhapsTwo(b.Plot, x.ID) {
			two[x.ID] = true
		}
	}
	return hanging(b.Plot, two)
}

// standing are the points that have a place without anything that was estimated.
func standing(p *building.Plot) map[string]bool {
	return reached(p, func(string) bool { return true }, func(o *observation.Observation) bool { return !guessedAt(o) })
}

// reached are the points that can be placed one after the other, beginning at the house.
func reached(p *building.Plot, may func(id string) bool, counts func(*observation.Observation) bool) map[string]bool {
	open := map[string]bool{}
	for _, x := range p.Points {
		open[x.ID] = true
	}
	found := map[string]bool{}
	for progress := true; progress; {
		progress = false
		for _, x := range p.Points {
			if found[x.ID] || !may(x.ID) {
				continue
			}
			conditions := 0
			ready := func(id string) bool { return id == x.ID || !open[id] || found[id] }
			if len(x.On) == 2 && ready(x.On[0]) && ready(x.On[1]) {
				conditions++
			}
			for _, o := range p.Observations {
				if counts(o) && slices.Contains(o.Mentioned(), x.ID) && !slices.ContainsFunc(o.Mentioned(), func(id string) bool { return !ready(id) }) {
					conditions += conditionsOf(o)
				}
			}
			if conditions >= 2 {
				found[x.ID], progress = true, true
			}
		}
	}
	return found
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
			if guessedAt(o) { // checks nothing
				continue
			}
			places := o.Mentioned()
			if slices.ContainsFunc(places, func(id string) bool { known, ours := left[id]; return ours && !known }) {
				continue
			}
			key := string(o.Kind) + "|" + strings.Join(slices.Sorted(slices.Values(places)), "|")
			if counted[key] {
				continue
			}
			counted[key] = true
			for _, id := range places {
				conditions[id] += conditionsOf(o)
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
