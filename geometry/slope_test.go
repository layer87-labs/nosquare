package geometry_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// ground is the height of the terrain at a place in mm.
func ground(g *geometry.Geometry, x, y float64) float64 {
	return plane.NewSurface(g.Site.Terrain.Facets).Z(geometry.Point2{x, y})
}

func TestTheGroundHasAStep(t *testing.T) {
	_, r := houses.Slope(t).Derive()
	g := r.Geometry
	if len(r.Report.Conflicts) > 0 || skipped(r, "step_impossible", "e-wall") || skipped(r, "step_impossible", "e-bank") {
		t.Fatalf("%+v %+v", r.Report.Conflicts, r.Report.Skipped)
	}
	for _, c := range []struct {
		where      string
		x, y, z, d float64
	}{
		{"below the wall on the left edge", -1590, 17380, -140, 10},
		{"below the wall", 2000, 16500, -140, 25},
		{"in front of the wall on the right", 9300, 17380, -160, 15},
		{"above the wall", 2000, 17700, 815, 10},
		{"above the wall on the right", 9390, 17700, 800, 10},
		{"at the foot of the bank", 4000, 21490, 850, 10},
		{"half way up the bank", 4000, 22850, 2185, 30},
		{"above the bank", 4000, 24250, 3525, 10},
	} {
		near(t, c.where, ground(g, c.x, c.y), c.z, c.d)
	}
	bank := g.Site.Banks[0]
	near(t, "height of the bank", *bank.Height.Value, 2670, 5)
	near(t, "its pitch", *bank.Pitch, 44.7, 0.3)
	if !bank.Height.Determined || bank.Height.Provenance != "survey" || g.Version != "1.8" {
		t.Errorf("%+v %s", bank.Height, g.Version)
	}
}

func TestTheWallStandsOnTheLowerGround(t *testing.T) {
	h := houses.Slope(t)
	check := func(height float64) {
		t.Helper()
		_, r := h.Derive()
		w := r.Geometry.Site.Barriers[0]
		if len(w.Solids) != 1 || len(w.Foot) != 2 {
			t.Fatalf("%+v", w)
		}
		for i, p := range w.Solids[0].Bottom {
			near(t, "its foot", p[2], -150, 15)
			near(t, "its top", w.Solids[0].Top[i][2], p[2]+height, 25)
		}
	}
	check(960)
	h.DropLines("observations/slope.jsonl", `"target": "e-wall", "param": "height"`)
	check(960) // as high as the ground behind it, which was measured
	h.Add(houses.Row{"kind": "dimension", "target": "e-wall", "param": "height", "value": 1500})
	check(1500)
}

func TestTheHouseStaysLevelOnASlope(t *testing.T) {
	_, plain := houses.Example(t, "terraced-house").Derive()
	_, r := houses.Slope(t).Derive()
	a, b := plain.Geometry, r.Geometry
	if !reflect.DeepEqual(a.Rooms, b.Rooms) || !reflect.DeepEqual(a.Walls, b.Walls) || !reflect.DeepEqual(a.Storeys, b.Storeys) || !reflect.DeepEqual(a.Roofs, b.Roofs) {
		t.Error("the garden has changed the house")
	}
}

// Between two depths on both sides of a step nobody knows how deep a line lies.
func TestADepthDoesNotReachAcrossAStep(t *testing.T) {
	_, r := houses.Slope(t).Derive()
	line := segment(t, r.Geometry, "g-garden")
	marked := 0
	for _, g := range line.Ground {
		if g != nil && g.StepAfter {
			marked++
		}
	}
	if marked != 1 {
		t.Fatal("no step under the wall")
	}
	for _, g := range segment(t, r.Geometry, "g-cable").Ground {
		if g != nil && g.StepAfter {
			t.Error("there is no step in the driveway")
		}
	}
	h := houses.Slope(t) // the drain crosses the cable right under the wall
	h.Edit(plotFile, "elements:\n", "  - {id: \"p-v1\", kind: \"site\"}\n  - {id: \"p-v2\", kind: \"site\"}\nelements:\n")
	h.Edit("model/systems/drain.yaml", `route: [{via: "p-d2"}, {via: "p-d3"}]`, `route: [{via: "p-d2"}, {via: "p-v1"}, {via: "p-v2"}, {via: "p-d3"}]`)
	for id, x := range map[string]float64{"p-v1": 6000, "p-v2": 8000} {
		h.Add(houses.Row{"kind": "offset", "at": id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": x, "value": 16000},
			houses.Row{"kind": "dimension", "target": "g-drain-2/" + id, "param": "depth", "value": 500})
	}
	_, r = h.Derive()
	found := false
	for _, c := range r.Geometry.Site.Crossings {
		if c.Segments == [2]string{"g-drain-2", "g-garden"} && math.Abs(c.At[1]-16000) < 50 {
			found = true
			if c.Depths[0] == nil || c.Depths[1] != nil || c.Clearance != nil {
				t.Errorf("%+v", c)
			}
		}
	}
	if !found {
		t.Error("the lines do not cross")
	}
}

func TestAStepWithoutHeightsIsNotMadeUp(t *testing.T) {
	h := houses.Slope(t)
	h.DropLines("observations/slope.jsonl", `"kind": "level_transfer", "from": "p-m1"`)
	_, r := h.Derive()
	if !skipped(r, "step_height_missing", "e-wall") {
		t.Errorf("%+v", r.Report.Skipped)
	}
	marked := false
	for _, g := range segment(t, r.Geometry, "g-garden").Ground {
		marked = marked || g != nil && g.StepAfter
	}
	if !marked {
		t.Error("the wall is there, so the depth between the points is not known")
	}
}

func TestAFootAboveItsTopIsSaid(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, "line: [p-m4, p-m3]", "line: [p-m1, p-m2]")
	h.Edit(plotFile, "foot: [p-m1, p-m2]", "foot: [p-m4, p-m3]")
	if _, r := h.Derive(); !skipped(r, "step_impossible", "e-wall") {
		t.Errorf("%+v", r.Report.Skipped)
	}
}

func TestAPlannedWallDoesNotChangeTheGround(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, `name: "Garden wall", `, `name: "Garden wall", state: "planned", `)
	_, r := h.Derive()
	for _, g := range segment(t, r.Geometry, "g-garden").Ground {
		if g != nil && g.StepAfter {
			t.Error("the step is not there yet")
		}
	}
	if z := ground(r.Geometry, 2000, 17380); z < -50 || z > 800 {
		t.Error("the ground has the planned height", z)
	}
	if w := r.Geometry.Site.Barriers[0]; len(w.Solids) != 1 || w.State != "planned" {
		t.Errorf("%+v", w)
	}
}

// A house can lie deeper in the ground on one side than on the other; its corners take a measured height like any point.
func TestTheGroundAtACornerOfTheHouse(t *testing.T) {
	h := houses.Slope(t)
	_, r := h.Derive()
	for id, z := range map[string]float64{"p-ground-x1": -550, "p-ground-x2": -500, "p-ground-x3": -120, "p-ground-x4": -100} {
		p := point(t, r.Geometry, id)
		near(t, "at "+id, ground(r.Geometry, *p.X, *p.Y), z, 5)
	}
	if _, before := houses.Example(t, "terraced-house").Derive(); !reflect.DeepEqual(before.Geometry.Storeys, r.Geometry.Storeys) {
		t.Error("the floors have moved")
	}
}

func TestAHeightOnTheBoundaryCounts(t *testing.T) {
	points := ""
	var rows []houses.Row
	for id, at := range map[string][3]float64{
		"p-a": {-3000, -3000, 0}, "p-b": {9000, -3000, 0}, "p-c": {9000, 20000, 0}, "p-d": {-3000, 20000, 0}, "p-e": {9000, 8000, 700},
	} {
		points += "  - {id: \"" + id + "\", kind: \"site\"}\n"
		rows = append(rows, houses.Row{"kind": "offset", "at": id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": at[0], "value": at[1]},
			houses.Row{"kind": "level_transfer", "from": "s-ground", "to": id, "value": at[2]})
	}
	h := garden(t, points, "", rows...)
	h.Edit(plotFile, `{id: "plot-1"}`, `{id: "plot-1", boundary: [p-a, p-b, p-c, p-d]}`)
	_, r := h.Derive()
	near(t, "between two corners", ground(r.Geometry, 8990, 8000), 700, 5)
	if b := r.Geometry.Site.Boundary; len(b.Ring) != 4 || len(b.Edge) != 5 || len(b.Points) != 4 {
		t.Errorf("%+v", b)
	}
}
