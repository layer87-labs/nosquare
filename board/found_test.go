package board_test

import (
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// A spot lies on its wall, so far from the anchor and so high above the floor.
func TestLocate(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	points := map[string]*geometry.Point{}
	for _, p := range r.Geometry.Points {
		points[p.ID] = p
	}
	from, to := points["p-kitchen-4"], points["p-kitchen-3"]
	along, height := 1200.0, 1100.0
	spot := building.Spot{Room: "r-kitchen", Edge: []string{from.ID, to.ID}, Anchor: from.ID, Along: &along, Height: &height}
	got := board.Locate(r, &building.Found{Spots: []building.Spot{spot, {Room: "r-kitchen", Edge: spot.Edge, Anchor: from.ID}}})
	if len(got) != 1 { // a spot without a distance has no place
		t.Fatalf("%v", got)
	}
	wall := math.Hypot(*to.X-*from.X, *to.Y-*from.Y)
	a, b := math.Hypot(got[0][0]-*from.X, got[0][1]-*from.Y), math.Hypot(got[0][0]-*to.X, got[0][1]-*to.Y)
	if math.Abs(a-1200) > 1 || math.Abs(a+b-wall) > 1 || math.Abs(got[0][2]-*from.ZFloor-1100) > 1 {
		t.Errorf("%v: %.0f from the anchor, %.0f from the other end of %.0f", got[0], a, b, wall)
	}
}
