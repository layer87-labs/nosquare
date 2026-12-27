package geometry

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Facets and Area of a SiteArea leave out everything that was recorded on top of it, also what is only planned there or was
// removed. The surface as it is today has that part as well.

func thereToday(s building.State) bool {
	return s.Or() == building.Existing || s.Or() == building.UnderConstruction
}

// Today tells how large surfaces are without what is only planned on them. It holds for one geometry and is not safe for
// use by several goroutines. What fails is said by its kit.
type Today struct {
	g *Geometry
	k *plane.Kit

	low, high plane.P2 // around everything that is planned or gone
	some      bool     // there is something
	house     *plane.Shape
	all       []outlined // what covers the ground, the last one first
	upper     []onTop    // what lies on top of all[i] and of everything after it in the list
}

// outlined is something that was recorded with an outline, and covers what was recorded before it.
type outlined struct {
	*SiteItem
	ring []Point3
	area bool
	at   int // its place among all of them
}

// outlined is false for what stands at a point, which covers no ground.
func (x *SiteObject) outlined() bool { return x.Object == "" && len(x.Ring) > 2 }

// onTop is what lies on top of an area.
type onTop struct{ there, gone plane.Shape }

// Today begins with the areas of a plot.
func (g *Geometry) Today(k *plane.Kit) *Today {
	t := &Today{g: g, k: k}
	if g.Site == nil {
		return t
	}
	for i, x := range g.Site.Areas {
		if len(x.Ring) > 2 {
			t.all = append(t.all, outlined{&x.SiteItem, x.Ring, true, 2*i + 1})
		}
	}
	for _, x := range g.Site.Objects {
		if x.outlined() {
			below := len(g.Site.Areas)
			if n := cmp.Or(x.below, x.AreasBelow); n != nil {
				below = *n
			}
			t.all = append(t.all, outlined{&x.SiteItem, x.Ring, false, 2 * below})
		}
	}
	slices.SortStableFunc(t.all, func(a, b outlined) int { return b.at - a.at })
	for _, x := range t.all {
		if thereToday(x.State) {
			continue
		}
		low, high := plane.PlanRing(x.ring).Bounds()
		if !t.some {
			t.low, t.high, t.some = low, high, true
			continue
		}
		t.low = plane.P2{min(t.low[0], low[0]), min(t.low[1], low[1])}
		t.high = plane.P2{max(t.high[0], high[0]), max(t.high[1], high[1])}
	}
	return t
}

// Err is what made something impossible to compute.
func (t *Today) Err() error { return t.k.Err() }

// touches is false for most of what has nothing to do with a plan.
func (t *Today) touches(ring []Point3) bool {
	return t.some && len(ring) > 2 && boxesMeet(plane.PlanRing(ring), t.low, t.high)
}

func boxesMeet(r plane.Ring, low, high plane.P2) bool {
	from, to := r.Bounds()
	return from[0] < high[0] && to[0] > low[0] && from[1] < high[1] && to[1] > low[1]
}

// find is the place of an area in the list of all, -1 when it is not there.
func (t *Today) find(a *SiteArea) int {
	return slices.IndexFunc(t.all, func(x outlined) bool { return x.SiteItem == &a.SiteItem })
}

// above is what lies on top of an area: everything with an outline that was recorded after it, as in the derivation.
func (t *Today) above(a *SiteArea) onTop {
	at := t.find(a)
	if at < 0 {
		return onTop{}
	}
	for n := len(t.upper); n <= at; n++ {
		var c onTop
		if n > 0 {
			c = t.upper[n-1]
			if x := t.all[n-1]; t.touches(x.ring) {
				if shape := t.k.Sound(plane.PlanRing(x.ring)); thereToday(x.State) {
					c.there = t.k.Union(c.there, shape)
				} else {
					c.gone = t.k.Union(c.gone, shape)
				}
			}
		}
		t.upper = append(t.upper, c)
	}
	return t.upper[at]
}

func (t *Today) onGround() plane.Shape {
	if t.house == nil {
		t.house = new(t.g.houseOnGround(t.k))
	}
	return *t.house
}

// belowPlan is the part of an area that is there today although its facets leave it out: only something planned or removed
// lies on it.
func (t *Today) belowPlan(a *SiteArea) plane.Shape {
	if !thereToday(a.State) || !t.touches(a.Ring) {
		return plane.Shape{}
	}
	on := t.above(a)
	below := t.k.Intersection(t.k.Sound(plane.PlanRing(a.Ring)), on.gone)
	if below.Empty() {
		return below
	}
	return t.k.Difference(below, t.k.Union(on.there, t.onGround()))
}

// Extent is a surface as it is today, also where the ground is not known. One that is planned or gone has all its outline but
// the house and what stands there or is planned to: it does not matter which other surfaces were recorded after it. It needs
// a geometry that was just derived: a file does not say what lies on top of a shed when nothing is planned or gone.
func (t *Today) Extent(a *SiteArea) plane.Shape {
	off := []plane.Shape{t.onGround()}
	low, high := plane.PlanRing(a.Ring).Bounds()
	at := t.find(a)
	for i, x := range t.all {
		covers := i < at && thereToday(x.State)
		if !thereToday(a.State) {
			covers = !x.area && x.State.Or() != building.Removed && !Overhead(x.Type)
		}
		if covers && boxesMeet(plane.PlanRing(x.ring), low, high) {
			off = append(off, t.k.Sound(plane.PlanRing(x.ring)))
		}
	}
	return t.k.Difference(t.k.Sound(plane.PlanRing(a.Ring)), t.k.Union(off...))
}

// visible is a planned surface without the planned ones that were recorded after it, so that a sum counts no place twice.
// What is there today or gone takes nothing off it, although the recorded area leaves that out too. False when the recorded
// one is right.
func (t *Today) visible(a *SiteArea) (plane.Shape, bool) {
	at := t.find(a)
	if a.State.Or() != building.Planned || at < 0 {
		return plane.Shape{}, false
	}
	low, high := plane.PlanRing(a.Ring).Bounds()
	var later []plane.Shape
	wrong := false
	for i, x := range t.all {
		stands := !x.area && x.State.Or() != building.Removed && !Overhead(x.Type)
		switch {
		case !boxesMeet(plane.PlanRing(x.ring), low, high):
		case i > at: // below it, but something that stands there is no part of a new surface
			wrong = wrong || stands
		case i < at && x.area && x.State.Or() == building.Planned:
			later = append(later, t.k.Sound(plane.PlanRing(x.ring)))
		case i < at && !stands:
			wrong = true
		}
	}
	if !wrong {
		return plane.Shape{}, false
	}
	return t.k.Difference(t.Extent(a), t.k.Union(later...)), true
}

// Area is the area of a surface in m²: of one that is there as it is today, of a planned one what other plans on top leave of
// it, otherwise the recorded one. Nil when it is not known, also when it could not be computed.
func (t *Today) Area(a *SiteArea) *float64 {
	const least = 0.005 // m², less comes from rounding
	if a.Area.Value == nil {
		return nil
	}
	area := *a.Area.Value
	visible, other := t.visible(a)
	if other {
		area = visible.Area() / 1e6
	} else {
		area += t.belowPlan(a).Area() / 1e6
	}
	switch {
	case t.k.Err() != nil && (other || t.touches(a.Ring)):
		return nil
	case math.Abs(area-*a.Area.Value) >= least:
		return new(plane.Round(area, 2))
	}
	return a.Area.Value
}

// Facets are the pieces of a surface on the ground, as Area counts them.
func (t *Today) Facets(a *SiteArea) [][]Point3 {
	if visible, other := t.visible(a); other {
		return t.OnTerrain(visible)
	}
	below := t.belowPlan(a)
	if below.Empty() {
		return a.Facets
	}
	return append(slices.Clone(a.Facets), t.OnTerrain(below)...)
}

// Edge is how far the ground is known: to the boundary, or without one around everything that is recorded. Nil when it is not.
func (s *Site) Edge() plane.Ring {
	if s.Boundary != nil {
		return plane.PlanRing(s.Boundary.Ring)
	}
	return plane.PlanRing(s.Terrain.Outline)
}

// OnTerrain cuts a shape along the pieces of the ground as it is. What lies beyond the Edge has none.
func (t *Today) OnTerrain(s plane.Shape) (facets [][]Point3) {
	if s.Empty() {
		return nil
	}
	if edge := t.g.Site.Edge(); t.g.Site.Terrain.Outline != nil { // without the strip around it, which belongs to nothing
		s = t.k.Intersection(s, t.k.Sound(edge))
	}
	low, high := s.Bounds()
	for _, f := range t.g.Site.Terrain.Facets {
		if !boxesMeet(plane.PlanRing(f), low, high) {
			continue
		}
		ground := plane.Fit(f)
		for _, part := range t.k.WithoutHoles(t.k.Intersection(t.k.Sound(plane.PlanRing(f)), s)) {
			var facet []Point3
			for _, p := range part.Outline() {
				facet = append(facet, p.At(ground.Z(p)).Round())
			}
			facets = append(facets, facet)
		}
	}
	return facets
}

// houseOnGround is the same as in the derivation, from what it found.
func (g *Geometry) houseOnGround(k *plane.Kit) plane.Shape {
	ground := 0.0
	if q := g.Building.Ground; q != nil && q.Value != nil {
		ground = *q.Value
	}
	var parts []plane.Shape
	for _, s := range g.Storeys {
		if s.Elevation.Value == nil {
			continue
		}
		low := *s.Elevation.Value
		high := low + 2500
		if s.Height != nil && s.Height.Value != nil {
			high = low + *s.Height.Value
		}
		if low < ground+1000 && high > ground+1000 {
			for _, r := range append([]plane.Ring{s.Outline}, s.OutlineParts...) {
				if len(r) > 2 {
					parts = append(parts, k.Sound(r))
				}
			}
		}
	}
	return k.Union(parts...)
}
