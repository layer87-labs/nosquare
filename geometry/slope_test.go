package geometry_test

import (
	"math"
	"reflect"
	"strings"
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
	h.Edit("model/systems/drain.yaml", `to: "n-street/in", route: []`, `to: "n-street/in", route: [{via: "p-v1"}, {via: "p-v2"}]`)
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

func outdoorArea(t *testing.T, g *geometry.Geometry, id string) *geometry.SiteArea {
	t.Helper()
	for _, a := range g.Site.Areas {
		if a.ID == id {
			return a
		}
	}
	t.Fatal("no area", id)
	return nil
}

func groundOf(t *testing.T, g *geometry.Geometry, line, point string) *geometry.Ground {
	t.Helper()
	for _, x := range segment(t, g, line).Ground {
		if x != nil && x.Point == point {
			return x
		}
	}
	t.Fatal(line, "does not pass", point)
	return nil
}

func TestTheFallOfADriveway(t *testing.T) {
	h := houses.Slope(t)
	_, r := h.Derive()
	// 44 cm on 10.5 m
	f := outdoorArea(t, r.Geometry, "e-drive").Fall
	if f == nil || f.Provenance != "survey" || f.Wanted || f.Sigma == nil {
		t.Fatalf("%+v", f)
	}
	near(t, "percent", f.Percent, 4.2, 0.15)
	near(t, "towards the street", f.Direction[1], -1, 0.02)
	if outdoorArea(t, r.Geometry, "e-lawn").Fall != nil {
		t.Error("nobody measured the lawn")
	}
	h.DropLines("observations/slope.jsonl", `"from": "p-e1"`)
	h.DropLines("observations/slope.jsonl", `"from": "p-e2"`)
	if _, r = h.Derive(); outdoorArea(t, r.Geometry, "e-drive").Fall != nil {
		t.Error("two heights do not make a fall")
	}
}

// drains are two pipes under the driveway with their depth and, at one more point, the height of the ground.
func levelsAlongTheDrain(h *houses.House) {
	for id, z := range map[string]int{"p-d1": 220, "p-d2": 410, "p-d3": 620} {
		h.Add(houses.Row{"kind": "level_transfer", "from": id, "to": "s-ground", "value": z, "sigma": 10, "time": "2026-12-24"})
	}
}

func TestTheFallOfADrain(t *testing.T) {
	h := houses.Slope(t)
	_, r := h.Derive()
	if groundOf(t, r.Geometry, "g-drain", "p-d1").FallAfter != nil {
		t.Error("the height of the ground above it is only interpolated")
	}
	levelsAlongTheDrain(h)
	_, r = h.Derive()
	f := groundOf(t, r.Geometry, "g-drain", "p-d1").FallAfter
	if f == nil {
		t.Fatal("no fall")
	}
	near(t, "percent", *f, 100*(410+690-220-620)/4504.4, 0.1)
	if groundOf(t, r.Geometry, "g-cable", "p-c1").FallAfter != nil {
		t.Error("a cable needs none")
	}
}

const planned = `outline: [p-e1, p-e2, p-e3, p-e4], state: "planned", grade: {from: "p-e4", to: "p-e1", fall: 2`

func TestAPlannedSurfaceMovesNoLine(t *testing.T) {
	h := houses.Slope(t)
	levelsAlongTheDrain(h)
	_, r := h.Derive()
	before := segment(t, r.Geometry, "g-drain")
	h.Edit(plotFile, "outline: [p-e1, p-e2, p-e3, p-e4]", planned+"}")
	_, r = h.Derive()
	after := segment(t, r.Geometry, "g-drain")
	if !reflect.DeepEqual(before.Polyline, after.Polyline) {
		t.Errorf("%v %v", before.Polyline, after.Polyline)
	}
	x := groundOf(t, r.Geometry, "g-drain", "p-d2")
	if *x.Depth != 690 || x.Planned == nil || x.Planned.Area != "e-drive" {
		t.Fatalf("%+v", x)
	}
	// from -180 at y 3500 down to the street with 2 %: -290 at y -2000, where the pipe lies at -410 - 690
	near(t, "below the planned surface", *x.Planned.Depth, 810, 3)
	near(t, "ground as it is", ground(r.Geometry, 6600, -2000), -410, 3)
	f := outdoorArea(t, r.Geometry, "e-drive")
	if !f.Fall.Wanted || f.Fall.Percent != 2 || len(f.Planned) != 4 {
		t.Errorf("%+v %+v", f.Fall, f.Planned)
	}
	// at the cable nobody measured the ground
	if x := groundOf(t, r.Geometry, "g-cable", "p-c1"); *x.Depth != 600 || x.Planned.Depth != nil || x.Planned.Terrain == nil {
		t.Errorf("%+v", x)
	}
}

// Something planned lies below the surface that is planned, not below the one that is there.
func TestAPlannedLineCountsFromThePlannedSurface(t *testing.T) {
	h := houses.Slope(t)
	levelsAlongTheDrain(h)
	h.Edit(plotFile, "outline: [p-e1, p-e2, p-e3, p-e4]", planned+"}")
	h.Edit("model/systems/drain.yaml", `{id: "g-drain",`, `{id: "g-drain", state: "planned",`)
	_, r := h.Derive()
	x := groundOf(t, r.Geometry, "g-drain", "p-d2")
	near(t, "below the planned surface", *x.Planned.Depth, 690, 0.1)
	near(t, "below the ground as it is", *x.Depth, 570, 3)
}

func TestASurfaceThatIsBuiltChangesTheDepthNotThePlace(t *testing.T) {
	h := houses.Slope(t)
	levelsAlongTheDrain(h)
	_, r := h.Derive()
	line := func() []geometry.Point3 { // without the ends at the devices, which stand on the ground
		p := segment(t, r.Geometry, "g-drain").Polyline
		return p[1 : len(p)-1]
	}
	before := line()
	h.Edit(plotFile, "outline: [p-e1, p-e2, p-e3, p-e4]", strings.Replace(planned, "planned", "existing", 1)+`, since: "2027-05-01"}`)
	_, r = h.Derive()
	x := groundOf(t, r.Geometry, "g-drain", "p-d2")
	if x.Depth != nil || !reflect.DeepEqual(before, line()) {
		t.Errorf("nobody has measured the new surface: %+v", x)
	}
	near(t, "new ground", ground(r.Geometry, 6600, -2000), -290, 15)
	// measured again: 12 cm higher
	h.Add(houses.Row{"kind": "level_transfer", "from": "p-d2", "to": "s-ground", "value": 290, "sigma": 10, "time": "2027-05-02"})
	_, r = h.Derive()
	x = groundOf(t, r.Geometry, "g-drain", "p-d2")
	if x.Depth == nil {
		t.Fatal("now it is known")
	}
	near(t, "deeper", *x.Depth, 810, 1)
	if !reflect.DeepEqual(before, line()) || len(r.Report.Conflicts) > 0 {
		t.Error("the pipe has moved", r.Report.Conflicts)
	}
	// a depth measured since counts from the surface that is there
	h.Add(houses.Row{"kind": "dimension", "target": "g-drain/p-d1", "param": "depth", "value": 700, "time": "2027-06-01"})
	h.DropLines("observations/slope.jsonl", `"target": "g-drain/p-d1"`)
	if _, r = h.Derive(); *groundOf(t, r.Geometry, "g-drain", "p-d1").Depth != 700 {
		t.Error("measured on the new surface")
	}
}

func TestADepthDoesNotReachIntoANewSurface(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, "outline: [p-e1, p-e2, p-e3, p-e4]", strings.Replace(planned, "planned", "existing", 1)+`, since: "2020-01-01"}`)
	_, r := h.Derive()
	if x := groundOf(t, r.Geometry, "g-cable", "p-c1"); x.StepAfter || x.Depth == nil {
		t.Errorf("both ends lie under the driveway: %+v", x)
	}
	h.Edit("model/systems/yard-power.yaml", `to: "n-yard-b/in", route: []`, `to: "n-yard-b/in", route: [{via: "p-w1"}]`)
	h.Add(houses.Row{"kind": "dimension", "target": "g-cable/p-w1", "param": "depth", "value": 600})
	if _, r = h.Derive(); !groundOf(t, r.Geometry, "g-cable", "p-c1").StepAfter {
		t.Error("the edge of the driveway can be a step")
	}
}

func TestTheCoverOfAShaft(t *testing.T) {
	h := houses.Slope(t)
	cover := func() *geometry.Quantity {
		t.Helper()
		_, r := h.Derive()
		for _, s := range r.Geometry.Systems {
			for _, n := range s.Nodes {
				if n.ID == "n-shaft" {
					return n.Cover
				}
			}
		}
		t.Fatal("no shaft")
		return nil
	}
	if q := cover(); q == nil || q.Value != nil {
		t.Fatalf("nobody has measured it: %+v", q)
	}
	levelsAlongTheDrain(h)
	h.Add(houses.Row{"kind": "dimension", "target": "n-shaft", "param": "height_above_ground", "value": 0})
	if q := cover(); q.Value == nil || *q.Value != -410 || q.Provenance != "survey" {
		t.Errorf("%+v", q)
	}
}

func TestStepsOutside(t *testing.T) {
	h := houses.Slope(t)
	_, r := h.Derive()
	x := outdoorArea(t, r.Geometry, "e-steps")
	if len(x.Marks) != 16 || len(x.Solids) != 15 || x.Rise == nil {
		t.Fatalf("%d marks, %d solids", len(x.Marks), len(x.Solids))
	}
	near(t, "rise", *x.Rise, 178, 0.1)
	near(t, "the highest step", x.Solids[14].Top[0][2], 3520, 1)
	h.Edit(plotFile, "site.steps: 15", "site.steps: 2.5")
	if _, r = h.Derive(); !skipped(r, "steps_impossible", "e-steps") {
		t.Error("half a step")
	}
}
