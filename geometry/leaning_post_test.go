package geometry_test

import (
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// The foot and the head of a post in an old house are measured one by one and never lie quite above each other. The
// post leans by that, but it does not turn: its section stays along x and y.
func TestLeaningPostDoesNotTwist(t *testing.T) {
	h := small(t, "posts")
	h.Edit("observations/test.jsonl", "[0, 0, 2500]", "[30, 20, 2500]")
	h.Edit("observations/test.jsonl", `"param": "height", "value": 120`, `"param": "height", "value": 200`)
	_, r := h.Derive()
	e := r.Geometry.Elements[0]
	if e.Direction != (geometry.Point2{1, 0}) {
		t.Errorf("direction %v", e.Direction)
	}
	for _, end := range []struct {
		what  string
		ring  []geometry.Point3
		x, y  float64
		level float64
	}{{"foot", e.Solids[0].Bottom, 0, 0, 0}, {"head", e.Solids[0].Top, 30, 20, 2500}} {
		low, high := plane.PlanRing(end.ring).Bounds()
		near(t, end.what+", from x", low[0], end.x-60, 0.1)
		near(t, end.what+", to x", high[0], end.x+60, 0.1)
		near(t, end.what+", from y", low[1], end.y-100, 0.1)
		near(t, end.what+", to y", high[1], end.y+100, 0.1)
		near(t, end.what+", area", math.Abs(plane.PlanRing(end.ring).DoubleArea()), 2*120*200, 2)
		near(t, end.what+", level", end.ring[0][2], end.level, 0.1)
	}
}
