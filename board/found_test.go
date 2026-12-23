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
	b, r := houses.Example(t, "detached-house").Derive()
	points := map[string]*geometry.Point{}
	for _, p := range r.Geometry.Points {
		points[p.ID] = p
	}
	from, to := points["p-kitchen-4"], points["p-kitchen-3"]
	along, height, far := 1200.0, 1100.0, 12000.0 // the last two have no place: no distance, and 12 m on a short wall
	spot := building.Spot{Room: "r-kitchen", Edge: []string{from.ID, to.ID}, Anchor: from.ID, Along: &along, Height: &height}
	got := board.Locate(b, r, &building.Found{Spots: []building.Spot{spot, {Room: "r-kitchen", Edge: spot.Edge, Anchor: from.ID, Along: &along},
		{Room: "r-kitchen", Edge: spot.Edge, Anchor: from.ID}, {Room: "r-kitchen", Edge: spot.Edge, Anchor: from.ID, Along: &far}}})
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
	if got[0].Spot != 0 || !got[0].HeightKnown || got[1].Spot != 1 || got[1].HeightKnown {
		t.Errorf("%+v", got)
	}
	wall := math.Hypot(*to.X-*from.X, *to.Y-*from.Y)
	p := got[0].Point
	a, c := math.Hypot(p[0]-*from.X, p[1]-*from.Y), math.Hypot(p[0]-*to.X, p[1]-*to.Y)
	if math.Abs(a-1200) > 1 || math.Abs(a+c-wall) > 1 || math.Abs(p[2]-*from.ZFloor-1100) > 1 {
		t.Errorf("%v: %.0f from the anchor, %.0f from the other end of %.0f", p, a, c, wall)
	}
}
