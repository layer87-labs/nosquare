package geometry_test

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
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

// A terrace is built across an older driveway. The heights of the driveway say nothing about the ground there any more.
func TestAnOlderDrivewayDoesNotBreakTheSurfaceBuiltAcrossIt(t *testing.T) {
	h := withPipe(t, hillside(t, `  - {id: "e-drive", type: "site:driveway", outline: [p-d1, p-d2, p-d3, p-d4]}
  - {id: "e-terrace", type: "site:terrace", outline: [p-t1, p-t2, p-t3, p-t4], grade: {from: "p-t1", to: "p-t2", fall: 0, height: -650, since: "2026-06-01"}}
`, []place{
		{"p-d1", 0, 14000, unknown}, {"p-d2", 4000, 14000, unknown}, {"p-d3", 4000, 22000, unknown}, {"p-d4", 0, 22000, unknown},
		{"p-t1", -2000, 17000, unknown}, {"p-t2", 6000, 17000, unknown}, {"p-t3", 6000, 20000, unknown}, {"p-t4", -2000, 20000, unknown},
		{"p-a", -1000, 18500, unknown}, {"p-b", 5000, 18500, unknown}}))
	h.DropLines("observations/test.jsonl", `"param":"depth"`)
	for _, id := range []string{"p-d1", "p-d2", "p-d3", "p-d4"} {
		h.Add(houses.Row{"kind": "level_transfer", "from": "s-ground", "to": id, "value": -150, "sigma": 5, "time": "2026-01-05"})
	}
	for _, id := range []string{"p-a", "p-b"} {
		h.Add(houses.Row{"kind": "level_transfer", "from": "s-ground", "to": id, "value": -650, "sigma": 5, "time": "2026-07-01"},
			houses.Row{"kind": "dimension", "target": "g-hill/" + id, "param": "depth", "value": 600, "sigma": 10, "time": "2026-07-01"})
	}
	_, r := h.Derive()
	if x := groundOf(t, r.Geometry, "g-hill", "p-a"); x.Depth == nil || *x.Depth != 600 || x.StepAfter {
		t.Errorf("both ends were measured on the terrace: %+v", x)
	}
	at := inPlan(t, r.Geometry, 2000, 18500)
	near(t, "the terrace above the pipe", ground(r.Geometry, at[0], at[1]), -650, 5)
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

// spot is a point of an invented plot with the height of the ground there.
type spot struct {
	id      string
	x, y, z float64
}

// withoutBoundary is the terraced house on a plot of which nobody has entered the boundary.
func withoutBoundary(t *testing.T, elements string, places ...spot) *geometry.Geometry {
	t.Helper()
	points := ""
	var rows []houses.Row
	for _, p := range places {
		points += "  - {id: \"" + p.id + "\", kind: \"site\"}\n"
		rows = append(rows, houses.Row{"kind": "coordinate", "at": p.id, "value": []float64{p.x, p.y}, "sigma": 20},
			houses.Row{"kind": "level_transfer", "from": "s-ground", "to": p.id, "value": p.z})
	}
	_, r := garden(t, points, elements, rows...).Derive()
	if len(r.Report.Conflicts) > 0 || r.Geometry.Site.Boundary != nil {
		t.Fatalf("%+v", r.Report)
	}
	return r.Geometry
}

// besideTheEdge compares the strip around a plot without a boundary with the edge it goes along.
func besideTheEdge(t *testing.T, g *geometry.Geometry) {
	t.Helper()
	edge := g.Site.Terrain.Outline
	if len(edge) < 3 {
		t.Fatalf("no outline: %v", edge)
	}
	surface := plane.NewSurface(g.Site.Terrain.Facets)
	for i, a := range edge {
		b := edge[(i+1)%len(edge)]
		u := plane.Unit(a.Plan(), b.Plan())
		length := plane.Dist(a.Plan(), b.Plan())
		for _, share := range []float64{0.01, 0.25, 0.5, 0.75, 0.99} {
			on := a.Plan().Add(share*length, u)
			z, wall := a[2]+share*(b[2]-a[2]), false
			for _, w := range g.Site.Barriers { // it stands upright at its foot, and so does the ground beyond its end
				ring := plane.PlanRing(w.Line)
				for _, p := range slices.Backward(w.Foot) {
					ring = append(ring, p.Plan())
				}
				wall = wall || len(w.Foot) > 0 && ring.Contains(on.Add(-0.5, geometry.Point2{u[1], -u[0]}))
			}
			for _, out := range []float64{-0.3, 0.3, 500, 990} {
				if wall && out < 0 {
					continue // inside the wall
				} else if wall {
					z = max(a[2], b[2])
				}
				at := on.Add(out, geometry.Point2{u[1], -u[0]})
				if away, got := surface.Nearest(at); away > 0.2 && out > 0 || math.Abs(got-z) > 3 {
					t.Errorf("%.0f mm beyond %v: %.0f mm from the ground, height %.0f, the edge has %.0f", out, on, away, got, z)
				}
			}
			if away, _ := surface.Nearest(on.Add(1010, geometry.Point2{u[1], -u[0]})); away < 5 {
				t.Errorf("the strip goes on beyond a metre at %v", on)
			}
		}
	}
}

func TestTheStripFollowsTheEdgeBesideABank(t *testing.T) {
	corners := []spot{
		{"p-street-1", 0, -4000, -150}, {"p-street-2", 12000, -4000, -150},
		{"p-foot-1", 0, 18000, -150}, {"p-foot-2", 12000, 18000, -150},
		{"p-top-1", 0, 24000, 2350}, {"p-top-2", 12000, 24000, 2350},
	}
	for _, kind := range []string{"bank", "garden_wall"} {
		t.Run(kind, func(t *testing.T) {
			g := withoutBoundary(t, `  - {id: "e-step", type: "site:`+kind+`", line: [p-top-1, p-top-2], foot: [p-foot-1, p-foot-2]}`+"\n", corners...)
			besideTheEdge(t, g)
			if g.Version != "1.9" {
				t.Error(g.Version)
			}
			for _, x := range []float64{-900, -500, 12500, 12900} {
				near(t, "beside the level garden", ground(g, x, 9000), -150, 2)
				near(t, "beside the foot", ground(g, x, 17900), -150, 2)
				if kind == "bank" {
					near(t, "half way up", ground(g, x, 21000), 1100, 5)
				} else { // as the wall itself, which is as high as its top up to its face
					near(t, "beside the wall", ground(g, x, 21000), 2350, 2)
					near(t, "just behind its face", ground(g, x, 18005), 2350, 2)
				}
				near(t, "beside the top", ground(g, x, 23990), 2350, 10)
			}
			near(t, "in front", ground(g, 6000, -4900), -150, 2)
			near(t, "behind", ground(g, 6000, 24900), 2350, 2)
			near(t, "around the corner behind", ground(g, 12900, 24900), 2350, 2)
		})
	}
}

// The foot ends a little inside the line of the outer points, as a tape has it.
func TestTheStripTakesAFootThatEndsShortOfTheEdge(t *testing.T) {
	g := withoutBoundary(t, `  - {id: "e-step", type: "site:bank", line: [p-top-1, p-top-2], foot: [p-foot-1, p-foot-2]}`+"\n",
		spot{"p-street-1", 0, -4000, -150}, spot{"p-street-2", 12000, -4000, -150},
		spot{"p-foot-1", 120, 18000, -150}, spot{"p-foot-2", 11850, 18000, -150},
		spot{"p-top-1", 0, 24000, 2350}, spot{"p-top-2", 12000, 24000, 2350})
	besideTheEdge(t, g)
	near(t, "beside the level garden", ground(g, -500, 17500), -150, 2)
	near(t, "beside the bank", ground(g, 12500, 21000), 1100, 5)
}

// Both ends of an edge that stop short of the boundary go on up to it, each to its own side.
func TestBothEndsOfAFootReachTheBoundary(t *testing.T) {
	points := ""
	var rows []houses.Row
	for _, p := range []spot{
		{"p-a", -3000, -4000, -150}, {"p-b", 9000, -4000, -150}, {"p-c", 9000, 24000, 2350}, {"p-d", -3000, 24000, 2350},
		{"p-foot-1", -2880, 18000, -150}, {"p-foot-2", 8850, 18000, -150},
	} {
		points += "  - {id: \"" + p.id + "\", kind: \"site\"}\n"
		rows = append(rows, houses.Row{"kind": "coordinate", "at": p.id, "value": []float64{p.x, p.y}, "sigma": 20},
			houses.Row{"kind": "level_transfer", "from": "s-ground", "to": p.id, "value": p.z})
	}
	h := garden(t, points, `  - {id: "e-step", type: "site:bank", line: [p-d, p-c], foot: [p-foot-1, p-foot-2]}`+"\n", rows...)
	h.Edit(plotFile, `{id: "plot-1"}`, `{id: "plot-1", boundary: [p-a, p-b, p-c, p-d]}`)
	_, r := h.Derive()
	near(t, "on the left", ground(r.Geometry, -2990, 17900), -150, 2)
	near(t, "on the right", ground(r.Geometry, 8990, 17900), -150, 2)
	if n := len(r.Geometry.Site.Boundary.Edge); n != 6 {
		t.Errorf("%d places on the boundary", n)
	}
}

// Where the boundary is only guessed, a bank that stops a metre or two before it does not end there: the ground beside it
// would be a steep wedge that nobody has measured.
func TestABankGoesOnToAGuessedBoundary(t *testing.T) {
	points := ""
	var rows []houses.Row
	for i, p := range []spot{
		{"p-a", -4500, -4000, -150}, {"p-b", 9000, -4000, -150}, {"p-c", 9000, 24000, 2350}, {"p-d", -4500, 24000, 2350},
		{"p-foot-1", -3000, 18000, -150}, {"p-foot-2", 7500, 18000, -150}, {"p-top-1", -3000, 22500, 2350}, {"p-top-2", 7500, 22500, 2350},
	} {
		points += "  - {id: \"" + p.id + "\", kind: \"site\"}\n"
		row := houses.Row{"kind": "coordinate", "at": p.id, "value": []float64{p.x, p.y}, "sigma": 20}
		if i < 4 {
			row["sigma"], row["source"] = 2800, "assumption"
		}
		if rows = append(rows, row); i > 3 {
			rows = append(rows, houses.Row{"kind": "level_transfer", "from": "s-ground", "to": p.id, "value": p.z})
		}
	}
	h := garden(t, points, `  - {id: "e-step", type: "site:bank", line: [p-top-1, p-top-2], foot: [p-foot-1, p-foot-2]}`+"\n", rows...)
	h.Edit(plotFile, `{id: "plot-1"}`, `{id: "plot-1", boundary: [p-a, p-b, p-c, p-d]}`)
	_, r := h.Derive()
	for _, x := range []float64{-4400, 8900} {
		near(t, "level before the bank", ground(r.Geometry, x, 17500), -150, 5)
		near(t, "half way up", ground(r.Geometry, x, 20250), 1100, 20)
	}
}

func TestTheStripFollowsADriveAndAHeightOnTheEdge(t *testing.T) {
	g := withoutBoundary(t, `  - {id: "e-drive", type: "site:driveway", outline: [p-street-1, p-street-2, p-gate-2, p-gate-1]}`+"\n",
		spot{"p-street-1", -4000, -9000, -1100}, spot{"p-street-2", -500, -9000, -1100},
		spot{"p-gate-1", -4000, -3000, -150}, spot{"p-gate-2", -500, -3000, -150},
		spot{"p-back-1", -4000, 20000, -150}, spot{"p-side", -4000, 9000, 500}, spot{"p-back-2", 9000, 20000, -150})
	besideTheEdge(t, g)
	near(t, "beside the drive", ground(g, -4500, -6000), -625, 5)
	near(t, "in front of the drive", ground(g, -2000, -9500), -1100, 2)
	near(t, "beside the height on the edge", ground(g, -4900, 9000), 500, 2)
}

// A wall of the house stands on the outer edge, where its ground is higher than at the corners of the plot.
func TestTheStripTakesTheGroundAtAWallOnTheEdge(t *testing.T) {
	g := withoutBoundary(t, "", spot{"p-a", 0, -10000, -1100}, spot{"p-b", 0, 20000, -1100}, spot{"p-c", 12000, 20000, -1100}, spot{"p-d", 12000, -10000, -1100})
	besideTheEdge(t, g)
	near(t, "beside the corner of the house", ground(g, -900, 0), -150, 5)
	near(t, "half way to the street", ground(g, -900, -5000), -625, 5)
}

func TestTheOutlineIsOnlyThereWithoutABoundary(t *testing.T) {
	_, r := houses.Slope(t).Derive()
	if len(r.Geometry.Site.Terrain.Outline) > 0 {
		t.Error("a plot with a boundary has nothing around it")
	}
	g := withoutBoundary(t, "", spot{"p-a", -3000, -3000, -150})
	besideTheEdge(t, g)
	for _, p := range g.Site.Terrain.Outline {
		near(t, "level ground", p[2], -150, 0.1)
	}
}

// A garden that is another one on every side: a driveway that falls to the street along the right edge, a wall that holds a
// second level on the left only, and a bank behind it that is higher on the left and whose foot runs aslant.
func TestTheStripAroundAnUnevenGarden(t *testing.T) {
	g := withoutBoundary(t, `  - {id: "e-lawn", type: "site:lawn", outline: [p-street-1, p-drive-1, p-drive-4, p-drive-3, p-top-2, p-top-1]}
  - {id: "e-drive", type: "site:driveway", outline: [p-drive-1, p-drive-2, p-drive-3, p-drive-4]}
  - {id: "e-wall", type: "site:garden_wall", line: [p-wall-1, p-wall-2, p-wall-3], foot: [p-low-1, p-low-2, p-low-3]}
  - {id: "e-bank", type: "site:bank", line: [p-top-1, p-top-2], foot: [p-foot-1, p-wall-3, p-low-3, p-foot-2]}
`,
		spot{"p-street-1", 0, -5000, -450}, spot{"p-drive-1", 10000, -5000, -750}, spot{"p-drive-2", 15000, -5000, -750},
		spot{"p-drive-3", 15000, 3000, -150}, spot{"p-drive-4", 10000, 3000, -150},
		spot{"p-wall-1", 0, 12000, 450}, spot{"p-wall-2", 6000, 12000, 450}, spot{"p-wall-3", 6000, 15600, 450},
		spot{"p-low-1", 0, 11800, -150}, spot{"p-low-2", 6200, 11800, -150}, spot{"p-low-3", 6200, 13600, -150},
		spot{"p-foot-1", 0, 15000, 450}, spot{"p-foot-2", 15000, 18000, -150},
		spot{"p-top-1", 0, 21000, 2250}, spot{"p-top-2", 15000, 21500, 950})
	besideTheEdge(t, g)
	for _, c := range []struct {
		where   string
		x, y, z float64
	}{
		{"left: beside the house", -900, 5000, -150},
		{"left: before the wall", -900, 11700, -150},
		{"left: before the face of the wall", -900, 11798, -150},
		{"left: behind the face of the wall", -900, 11802, 450},
		{"left: on the second level", -900, 13500, 450},
		{"left: at the foot", -900, 14950, 450},
		{"left: half way up", -900, 18000, 1350},
		{"left: at the top", -900, 20990, 2250},
		{"right: beside the driveway at the street", 15900, -4900, -743},
		{"right: half way along the driveway", 15900, -1000, -450},
		{"right: beside the garden", 15900, 14000, -150},
		{"right: at the foot", 15900, 17900, -150},
		{"right: half way up", 15900, 19750, 400},
		{"right: at the top", 15900, 21490, 950},
		{"behind, in the middle", 7480, 21800, 1600},
		{"in front of the driveway", 12500, -5900, -750},
		{"in front of the garden", 5000, -5900, -600},
		{"on the second level", 5500, 14000, 450},
		{"beside the second level", 7000, 13000, -150},
		{"the middle of the driveway", 12500, -3000, -600},
	} {
		near(t, c.where, ground(g, c.x, c.y), c.z, 8)
	}
	if f := outdoorArea(t, g, "e-drive").Fall; f == nil || f.Percent != 7.5 {
		t.Errorf("fall of the driveway: %+v", f)
	}
}

func TestAPlotTooFarAwaySaysSo(t *testing.T) {
	points, rows := "", []houses.Row{}
	for id, at := range map[string][]float64{"p-a": {-1e9, -1e9}, "p-b": {1e9, -1e9}, "p-c": {0, 1e9}} {
		points += "  - {id: \"" + id + "\", kind: \"site\"}\n"
		rows = append(rows, houses.Row{"kind": "coordinate", "at": id, "value": at, "sigma": 20})
	}
	b, err := building.Load(t.Context(), garden(t, points, "", rows...), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = geometry.Derive(t.Context(), b, geometry.Options{})
	if err == nil || !strings.Contains(err.Error(), "lies more than 10 km from the datum") {
		t.Error(err)
	}
}
