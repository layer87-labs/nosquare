package board

import (
	"math"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
)

// Locate gives the places of a found line in the coordinates of the geometry, in the order of its spots. A spot whose
// position cannot be worked out, e.g. one without a distance, is left out.
func Locate(g *geometry.Result, f *building.Found) []geometry.Point3 {
	points := map[string]*geometry.Point{}
	for _, p := range g.Geometry.Points {
		points[p.ID] = p
	}
	result := []geometry.Point3{}
	for _, s := range f.Spots {
		if s.Point != "" {
			if p := points[s.Point]; p != nil && p.X != nil && p.Y != nil {
				z := 0.0
				if p.Z != nil {
					z = *p.Z
				}
				result = append(result, geometry.Point3{*p.X, *p.Y, z})
			}
			continue
		}
		if len(s.Edge) != 2 || s.Along == nil {
			continue
		}
		from, to := s.Anchor, s.Edge[0]
		if to == from {
			to = s.Edge[1]
		}
		a, b := points[from], points[to]
		if a == nil || b == nil || a.X == nil || a.Y == nil || b.X == nil || b.Y == nil {
			continue
		}
		dx, dy := *b.X-*a.X, *b.Y-*a.Y
		length := math.Hypot(dx, dy)
		if length == 0 {
			continue
		}
		z := 0.0
		if a.ZFloor != nil {
			z = *a.ZFloor
		}
		if s.Height != nil {
			z += *s.Height
		}
		result = append(result, geometry.Point3{math.Round(*a.X + dx/length**s.Along), math.Round(*a.Y + dy/length**s.Along), math.Round(z)})
	}
	return result
}
