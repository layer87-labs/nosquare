package geometry_test

import (
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// The walls of the ground floor of the old terraced house carry floors that sag. None of them comes out of a floor.
func TestWallsEndBelowASaggingFloor(t *testing.T) {
	_, r := houses.Example(t, "terraced-house").Derive()
	checked := 0
	for _, x := range []struct{ room, below string }{{"r-bedroom", "s-ground"}, {"r-studio", "s-upper"}} {
		upper := room(t, r.Geometry, x.room)
		polygon := plane.Ring(upper.Polygon)
		for _, facet := range upper.Floor.Facets {
			floor, inside := plane.Fit(facet), plane.PlanRing(facet)
			for _, w := range r.Geometry.Walls {
				if w.Storey != x.below {
					continue
				}
				for _, s := range w.Solids {
					top := plane.Fit(s.Top)
					middle := middleOf(s.Top)
					if !inside.Contains(middle) || !polygon.Contains(middle) {
						continue
					}
					checked++
					if over := top.Z(middle) - floor.Z(middle); over > 0.5 {
						t.Errorf("%s comes %.1f mm out of the floor of %s at %v", w.ID, over, x.room, middle)
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Error("no wall below these floors")
	}
}

func middleOf(pts []geometry.Point3) geometry.Point2 {
	var sum geometry.Point2
	for _, p := range pts {
		sum = sum.Add(1/float64(len(pts)), p.Plan())
	}
	return sum
}
