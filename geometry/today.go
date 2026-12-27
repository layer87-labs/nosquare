package geometry

import (
	"context"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Facets and Area of a SiteArea leave out everything that was recorded on top of it, also what is only planned there or was
// removed. The surface as it is today has that part as well.

func thereToday(s building.State) bool {
	return s.Or() == building.Existing || s.Or() == building.UnderConstruction
}

// BelowPlan is the part of an area that is there today although its facets leave it out: only something planned or removed
// lies on it.
func (g *Geometry) BelowPlan(k *plane.Kit, a *SiteArea) plane.Shape {
	s := g.Site
	if s == nil || !thereToday(a.State) {
		return plane.Shape{}
	}
	var gone, there []plane.Shape
	add := func(x *SiteItem, ring []Point3) {
		switch {
		case x == &a.SiteItem || len(ring) < 3:
		case thereToday(x.State):
			there = append(there, k.Sound(plane.PlanRing(ring)))
		default:
			gone = append(gone, k.Sound(plane.PlanRing(ring)))
		}
	}
	at := slices.Index(s.Areas, a)
	for i, x := range s.Areas {
		if i > at { // the later one lies on top
			add(&x.SiteItem, x.Ring)
		}
	}
	for _, x := range s.Objects {
		if !Overhead(x.Type) && x.Object == "" {
			add(&x.SiteItem, x.Ring)
		}
	}
	if len(gone) == 0 {
		return plane.Shape{}
	}
	for _, f := range a.Facets {
		there = append(there, k.Sound(plane.PlanRing(f)))
	}
	there = append(there, g.houseOnGround(k))
	return k.Difference(k.Intersection(k.Sound(plane.PlanRing(a.Ring)), k.Union(gone...)), k.Union(there...))
}

// AreaToday is the area of a surface in m²: of one that is there as it is today, otherwise the recorded one. Nil when it is
// not known.
func (g *Geometry) AreaToday(ctx context.Context, a *SiteArea) *float64 {
	if a.Area.Value == nil || !thereToday(a.State) {
		return a.Area.Value
	}
	k := plane.NewKit(ctx)
	below := g.BelowPlan(k, a).Area() / 1e6
	if k.Err() != nil || below < 0.005 {
		return a.Area.Value
	}
	return pointer(plane.Round(*a.Area.Value+below, 2))
}

// FacetsToday are the pieces of a surface as it is today, on the ground.
func (g *Geometry) FacetsToday(k *plane.Kit, a *SiteArea) [][]Point3 {
	below := g.BelowPlan(k, a)
	if below.Empty() {
		return a.Facets
	}
	facets := slices.Clone(a.Facets)
	for _, f := range g.Site.Terrain.Facets {
		ground := plane.Fit(f)
		for _, part := range k.WithoutHoles(k.Intersection(k.Sound(plane.PlanRing(f)), below)) {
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
