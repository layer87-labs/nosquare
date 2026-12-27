package geometry

import (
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
	upper     []onTop // by the place of an area: what lies on top of it; built from the last one on
}

// onTop is what lies on top of an area.
type onTop struct{ there, gone plane.Shape }

// Today begins with the areas of a plot.
func (g *Geometry) Today(k *plane.Kit) *Today {
	t := &Today{g: g, k: k}
	if g.Site == nil {
		return t
	}
	add := func(x *SiteItem, ring []Point3) {
		if thereToday(x.State) || len(ring) < 3 {
			return
		}
		low, high := plane.PlanRing(ring).Bounds()
		if !t.some {
			t.low, t.high, t.some = low, high, true
			return
		}
		t.low = plane.P2{min(t.low[0], low[0]), min(t.low[1], low[1])}
		t.high = plane.P2{max(t.high[0], high[0]), max(t.high[1], high[1])}
	}
	for _, x := range g.Site.Areas {
		add(&x.SiteItem, x.Ring)
	}
	for _, x := range g.Site.Objects {
		if stands(x) {
			add(&x.SiteItem, x.Ring)
		}
	}
	return t
}

// Err is what made something impossible to compute.
func (t *Today) Err() error { return t.k.Err() }

// stands reports whether an object covers the ground below it.
func stands(x *SiteObject) bool { return !Overhead(x.Type) && x.Object == "" }

// touches is false for most of what has nothing to do with a plan.
func (t *Today) touches(ring []Point3) bool {
	return t.some && len(ring) > 2 && boxesMeet(plane.PlanRing(ring), t.low, t.high)
}

func boxesMeet(r plane.Ring, low, high plane.P2) bool {
	from, to := r.Bounds()
	return from[0] < high[0] && to[0] > low[0] && from[1] < high[1] && to[1] > low[1]
}

// above is what lies on top of the area at a place in the list: objects and every later area.
func (t *Today) above(at int) onTop {
	areas := t.g.Site.Areas
	if t.upper == nil {
		var there, gone []plane.Shape
		for _, x := range t.g.Site.Objects {
			switch {
			case !stands(x) || !t.touches(x.Ring):
			case thereToday(x.State):
				there = append(there, t.k.Sound(plane.PlanRing(x.Ring)))
			default:
				gone = append(gone, t.k.Sound(plane.PlanRing(x.Ring)))
			}
		}
		t.upper = []onTop{{t.k.Union(there...), t.k.Union(gone...)}}
	}
	for n := len(t.upper); n < len(areas)-at; n++ { // upper[n] holds for areas[len(areas)-1-n]
		c, x := t.upper[n-1], areas[len(areas)-n]
		if t.touches(x.Ring) {
			if shape := t.k.Sound(plane.PlanRing(x.Ring)); thereToday(x.State) {
				c.there = t.k.Union(c.there, shape)
			} else {
				c.gone = t.k.Union(c.gone, shape)
			}
		}
		t.upper = append(t.upper, c)
	}
	return t.upper[len(areas)-1-at]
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
	if t.g.Site == nil || !thereToday(a.State) || !t.touches(a.Ring) {
		return plane.Shape{}
	}
	at := slices.Index(t.g.Site.Areas, a)
	if at < 0 {
		return plane.Shape{}
	}
	on := t.above(at)
	below := t.k.Intersection(t.k.Sound(plane.PlanRing(a.Ring)), on.gone)
	if below.Empty() {
		return below
	}
	return t.k.Difference(below, t.k.Union(on.there, t.onGround()))
}

// Extent is a surface as it is today. One that is planned or gone has all its outline but the house and what stands there or
// is planned to: it does not matter which other surfaces were recorded after it.
func (t *Today) Extent(a *SiteArea) plane.Shape {
	if thereToday(a.State) {
		all := []plane.Shape{t.belowPlan(a)}
		for _, f := range a.Facets {
			all = append(all, t.k.Sound(plane.PlanRing(f)))
		}
		return t.k.Union(all...)
	}
	off := []plane.Shape{t.onGround()}
	for _, x := range t.g.Site.Objects {
		if x.State.Or() != building.Removed && stands(x) && len(x.Ring) > 2 {
			off = append(off, t.k.Sound(plane.PlanRing(x.Ring)))
		}
	}
	return t.k.Difference(t.k.Sound(plane.PlanRing(a.Ring)), t.k.Union(off...))
}

// visible is a planned surface without the planned ones that were recorded after it, so that a sum counts no place twice.
// What is there today or gone takes nothing off it, although the recorded area leaves that out too. False when the recorded
// one is right.
func (t *Today) visible(a *SiteArea) (plane.Shape, bool) {
	if a.State.Or() != building.Planned || t.g.Site == nil || len(a.Ring) < 3 {
		return plane.Shape{}, false
	}
	low, high := plane.PlanRing(a.Ring).Bounds()
	on := func(ring []Point3) bool { return len(ring) > 2 && boxesMeet(plane.PlanRing(ring), low, high) }
	var later []plane.Shape
	wrong := slices.ContainsFunc(t.g.Site.Objects, func(x *SiteObject) bool { return x.State.Or() == building.Removed && stands(x) && on(x.Ring) })
	for _, x := range t.g.Site.Areas[slices.Index(t.g.Site.Areas, a)+1:] {
		switch {
		case !on(x.Ring):
		case x.State.Or() == building.Planned:
			later = append(later, t.k.Sound(plane.PlanRing(x.Ring)))
		default:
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
	case area-*a.Area.Value >= least:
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

// OnTerrain cuts a shape along the pieces of the ground as it is.
func (t *Today) OnTerrain(s plane.Shape) (facets [][]Point3) {
	if s.Empty() {
		return nil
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
