package geometry_test

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// place is a point in the garden behind the invented house: along and away from its front, and the height of the ground
// there, NaN when nobody has measured it.
type place struct {
	id       string
	x, y, up float64
}

var unknown = math.NaN()

// stones are the corners of a plot that rises to the back.
var stones = []place{{"p-s1", -3000, -6000, -700}, {"p-s2", 13000, -6000, -700}, {"p-s3", 13000, 28000, 1300}, {"p-s4", -3000, 28000, 1300}}

// hillside is a plot with a pipe from p-a to p-b, 600 deep at both ends.
func hillside(t *testing.T, elements string, places []place, rows ...houses.Row) *houses.House {
	t.Helper()
	points := ""
	for _, p := range append(append([]place{}, stones...), places...) {
		points += fmt.Sprintf("  - {id: %q, kind: \"site\"}\n", p.id)
		if !math.IsNaN(p.x) {
			rows = append(rows, houses.Row{"kind": "offset", "at": p.id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": p.x, "value": p.y, "sigma": 5})
		}
		if !math.IsNaN(p.up) {
			rows = append(rows, houses.Row{"kind": "level_transfer", "from": "s-ground", "to": p.id, "value": p.up, "sigma": 5})
		}
	}
	h := garden(t, points, elements, rows...)
	h.Edit(plotFile, `{id: "plot-1"}`, `{id: "plot-1", boundary: [p-s1, p-s2, p-s3, p-s4]}`)
	return h
}

func withPipe(t *testing.T, h *houses.House) *houses.House {
	t.Helper()
	err := h.Write(t.Context(), "model/systems/hill-drain.yaml", []byte(`system: {id: "sys-hill", type: "plumb:waste_water", name: "Hill drain", source: "n-hill-a"}
nodes:
  - {id: "n-hill-a", type: "plumb:drain", placement: {host: {point: "p-a"}}, ports: [{id: "out", role: "out"}]}
  - {id: "n-hill-b", type: "plumb:soakaway", placement: {host: {point: "p-b"}}, ports: [{id: "in", role: "in"}]}
segments:
  - {id: "g-hill", type: "plumb:pipe", from: "n-hill-a/out", to: "n-hill-b/in", route: []}
`))
	if err != nil {
		t.Fatal(err)
	}
	h.Add(houses.Row{"kind": "dimension", "target": "g-hill/p-a", "param": "depth", "value": 600, "sigma": 10},
		houses.Row{"kind": "dimension", "target": "g-hill/p-b", "param": "depth", "value": 600, "sigma": 10})
	return h
}

// inPlan is a place in the garden in the coordinates of the drawing.
func inPlan(t *testing.T, g *geometry.Geometry, x, y float64) plane.P2 {
	t.Helper()
	a, b := point(t, g, "p-ground-x1"), point(t, g, "p-ground-x2")
	u := plane.Unit(plane.P2{*a.X, *a.Y}, plane.P2{*b.X, *b.Y})
	return plane.P2{*a.X, *a.Y}.Add(x, u).Add(y, plane.Left(u))
}

// Somebody digs by these depths. Between two points a depth is told only where the ground is known to run straight.
func TestBetweenTwoPointsADepthIsToldOnlyOnStraightGround(t *testing.T) {
	t.Parallel()
	const wall = `  - {id: "e-w", type: "site:garden_wall", line: [p-t1, p-t2], foot: [p-f1, p-f2]}` + "\n"
	step := func(from, to float64) []place {
		return []place{{"p-t1", from, 17000, 900}, {"p-t2", to, 17000, 900}, {"p-f1", from, 16700, 50}, {"p-f2", to, 16700, 50}}
	}
	const low = wall // a step of 5 cm in ground that is level otherwise
	lowStep := []place{{"p-t1", 6000, 17000, 480}, {"p-t2", 11000, 17000, 480}, {"p-f1", 6000, 16700, 430}, {"p-f2", 11000, 16700, 430}}
	said := strings.Replace(wall, "foot: [p-f1, p-f2]", "props: {site.level: true}", 1)
	top := func(a, b float64) []place { return []place{{"p-t1", 0, 17000, a}, {"p-t2", 11000, 17000, b}} }
	level := func(x float64) []place { return []place{{"p-a", x, 14000, 300}, {"p-b", x, 20000, 300}} }
	across := func(x float64) []place { return []place{{"p-a", x, 14000, 50}, {"p-b", x, 20000, 900}} }
	for _, c := range []struct {
		name, elements string
		places         [][]place
		at             [2]float64 // where somebody wants to dig
		known          bool
	}{
		{"straight ground", "", [][]place{across(4000)}, [2]float64{4000, 17000}, true},
		{"at the point itself", wall, [][]place{across(4000), step(0, 11000)}, [2]float64{4000, 14000}, true},
		{"across a wall", wall, [][]place{across(4000), step(0, 11000)}, [2]float64{4000, 17500}, false},
		{"past a wall that ends just before the boundary", wall, [][]place{across(12900), step(0, 12800)}, [2]float64{12900, 17200}, false},
		{"past the end of a wall in the garden", wall, [][]place{across(4000), step(4400, 11000)}, [2]float64{4000, 17200}, false},
		{"far from the end of a wall", wall, [][]place{across(-2000), {{"p-t1", 6000, 17000, 480}, {"p-t2", 11000, 17000, 480}, {"p-f1", 6000, 16700, 430}, {"p-f2", 11000, 16700, 430}}}, [2]float64{-2000, 17200}, true},
		{"across a wall whose foot nobody entered", strings.Replace(wall, ", foot: [p-f1, p-f2]", "", 1), [][]place{across(4000), step(0, 11000)[:2]}, [2]float64{4000, 17500}, false},
		{"across a bank whose foot nobody entered", `  - {id: "e-w", type: "site:bank", line: [p-t1, p-t2]}` + "\n", [][]place{across(4000), step(0, 11000)[:2]}, [2]float64{4000, 17500}, false},
		{"across a wall with a point of its foot that has no place", wall, [][]place{across(4000), step(0, 11000)[:3], {{"p-f2", unknown, unknown, unknown}}}, [2]float64{4000, 17500}, false},
		{"where a wall lies somewhere", wall, [][]place{across(4000), {step(0, 11000)[0], {"p-t2", unknown, unknown, unknown}, step(0, 11000)[2], {"p-f2", unknown, unknown, unknown}}}, [2]float64{4000, 17500}, false},
		{"across a wall without heights", wall, [][]place{across(4000), step(0, 11000)[:3], {{"p-f2", 11000, 16700, unknown}}}, [2]float64{4000, 17500}, false},
		{"below a mound without a wall", "", [][]place{across(4000), {{"p-m", 4000, 17000, 1900}}}, [2]float64{4000, 17000}, false},
		{"beside a mound", "", [][]place{across(4000), {{"p-m", 4400, 17000, 1900}}}, [2]float64{4000, 17000}, false},
		{"beside a mound that no edge of the terrain leads over", "", [][]place{{{"p-a", 4000, 16000, 330}, {"p-b", 4000, 17000, 470}, {"p-m", 4900, 16500, 2500}}}, [2]float64{4000, 16500}, false},
		{"beside a low mound", "", [][]place{{{"p-a", 4000, 16000, 330}, {"p-b", 4000, 17000, 470}, {"p-m", 4900, 16500, 600}}}, [2]float64{4000, 16500}, true},
		{"within the wall itself", wall, [][]place{step(0, 11000), {{"p-a", 4000, 17000, 900}, {"p-b", 4000, 16700, 50}}}, [2]float64{4000, 16850}, false},
		{"across a wall that is being built", strings.Replace(wall, "foot:", `state: "under_construction", foot:`, 1), [][]place{across(4000), step(0, 11000)}, [2]float64{4000, 17500}, false},
		{"where a wall was removed", strings.Replace(wall, "foot:", `state: "removed", foot:`, 1), [][]place{across(4000), step(0, 11000)}, [2]float64{4000, 17500}, false},
		{"where a wall was entered by mistake", strings.Replace(wall, "foot:", `state: "removed", props: {site.mistake: true}, foot:`, 1), [][]place{across(4000), {{"p-t1", 0, 17000, unknown}, {"p-t2", 11000, 17000, unknown}, {"p-f1", 0, 16700, -900}, {"p-f2", 11000, 16700, -900}}}, [2]float64{4000, 17500}, true},
		{"a planned wall changes nothing", strings.Replace(wall, "foot:", `state: "planned", foot:`, 1), [][]place{across(4000), step(0, 11000)}, [2]float64{4000, 17500}, true},
		{"just within reach of the end of a wall", low, [][]place{across(5060), lowStep}, [2]float64{5060, 16850}, false},
		{"just out of reach of the end of a wall", low, [][]place{across(4940), lowStep}, [2]float64{4940, 16850}, true},
		{"below a garden wall that is said to stand on level ground", said, [][]place{level(4000), top(unknown, unknown)}, [2]float64{4000, 17500}, true},
		{"below a garden wall of which nobody said anything", strings.Replace(wall, ", foot: [p-f1, p-f2]", "", 1), [][]place{across(4000), {{"p-t1", 0, 17000, unknown}, {"p-t2", 11000, 17000, unknown}}}, [2]float64{4000, 17500}, false},
		{"along the foot of a wall", wall, [][]place{step(0, 11000), {{"p-a", 1000, 16300, 50}, {"p-b", 10000, 16300, 50}}}, [2]float64{5000, 16300}, true},
		{"below a garden wall on level ground", strings.Replace(wall, ", foot: [p-f1, p-f2]", "", 1), [][]place{
			{{"p-a", 1000, 14000, 300}, {"p-b", 1000, 15000, 300}, {"p-t1", 0, 14500, 300}, {"p-t2", 9000, 14500, 300}},
		}, [2]float64{1000, 14500}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var places []place
			for _, x := range c.places {
				places = append(places, x...)
			}
			_, r := withPipe(t, hillside(t, c.elements, places)).Derive()
			g := r.Geometry
			answer := dig.At(g, dig.Place{At: inPlan(t, g, c.at[0], c.at[1]), Certain: true}, 200, nil)
			found := false
			for _, x := range answer.Found {
				if x.ID != "g-hill" {
					continue
				}
				if found = true; (x.Depth != nil) != c.known {
					t.Errorf("known %t, want %t", x.Depth != nil, c.known)
				}
			}
			if !found {
				t.Error("the pipe was not found")
			}
			if marked := groundOf(t, g, "g-hill", "p-a").StepAfter; marked && g.Version != "1.10" {
				t.Error("a file with step_after says", g.Version)
			}
		})
	}
}

func TestAMissingFootIsSaid(t *testing.T) {
	t.Parallel()
	top := []place{{"p-t1", 0, 17000, 900}, {"p-t2", 11000, 17000, 900}, {"p-a", 4000, 14000, 50}, {"p-b", 4000, 20000, 900}}
	_, r := hillside(t, `  - {id: "e-w", type: "site:bank", line: [p-t1, p-t2]}`+"\n", top).Derive()
	if !skipped(r, "step_foot_missing", "e-w") {
		t.Error("a bank has a foot")
	}
	const wall = `  - {id: "e-w", type: "site:garden_wall", line: [p-t1, p-t2]}` + "\n"
	if _, r = hillside(t, wall, top).Derive(); skipped(r, "step_foot_missing", "e-w") {
		t.Error("a garden wall may stand on level ground, and no line passes it")
	}
	if _, r = withPipe(t, hillside(t, wall, top)).Derive(); !skipped(r, "wall_ground_missing", "e-w") || skipped(r, "step_foot_missing", "e-w") {
		t.Error("a line passes it, and its depth is not known because of the wall")
	}
	for state, want := range map[string]bool{"under_construction": true, "removed": true, "planned": false} {
		text := strings.Replace(wall, "line:", `state: "`+state+`", line:`, 1)
		if _, r = withPipe(t, hillside(t, text, top)).Derive(); skipped(r, "step_unsettled", "e-w") != want {
			t.Errorf("%s: said %t", state, !want)
		}
	}
}

// One corner that was measured says nothing about the others: they keep the height that was known for the house.
func TestOneMeasuredCornerDoesNotMoveTheOthers(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.DropLines("observations/plan.jsonl", `"param": "ground"`)
	h.Add(houses.Row{"kind": "level_transfer", "from": "s-ground", "to": "p-ground-x4", "value": -600, "sigma": 5})
	points := ""
	for i, at := range [][2]float64{{-3000, -6000}, {9000, -6000}, {9000, 16000}, {-3000, 16000}} {
		id := fmt.Sprintf("p-s%d", i+1)
		points += fmt.Sprintf("  - {id: %q, kind: \"site\"}\n", id)
		h.Add(houses.Row{"kind": "offset", "at": id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": at[0], "value": at[1]})
	}
	if err := h.Write(t.Context(), plotFile, []byte("plot: {id: \"plot-1\"}\npoints:\n"+points)); err != nil {
		t.Fatal(err)
	}
	_, r := h.Derive()
	if r.Geometry.Site.Terrain.AtHouse || !skipped(r, "ground_missing", r.Geometry.Building.ID) {
		t.Error("nobody has said how high the ground is at the other corners")
	}
	h.Add(houses.Row{"kind": "dimension", "target": r.Geometry.Building.ID, "param": "ground", "value": -150, "source": "plan", "sigma": 50})
	_, r = h.Derive()
	g := r.Geometry
	for id, z := range map[string]float64{"p-ground-x1": -150, "p-ground-x2": -150, "p-ground-x3": -150, "p-ground-x4": -600} {
		p := point(t, g, id)
		near(t, "at "+id, ground(g, *p.X, *p.Y), z, 5)
	}
	if !g.Site.Terrain.AtHouse || g.Building.Ground == nil || g.Building.Ground.Provenance != "plan" || skipped(r, "ground_missing", g.Building.ID) {
		t.Errorf("%+v", g.Building.Ground)
	}
}

// terraces are walls one behind the other.
func terraces(count int) (elements string, places []place) {
	for i := range count {
		y, up := 12500+float64(i)*15000/float64(count), float64(i)*15
		n := fmt.Sprint(i)
		places = append(places, place{"p-t" + n, -2000, y + 30, up + 15}, place{"p-u" + n, 12000, y + 30, up + 15}, place{"p-f" + n, -2000, y, up}, place{"p-g" + n, 12000, y, up})
		elements += fmt.Sprintf("  - {id: \"e-w%[1]d\", type: \"site:garden_wall\", line: [p-t%[1]d, p-u%[1]d], foot: [p-f%[1]d, p-g%[1]d]}\n", i)
	}
	return elements, places
}

// asked is a context that counts how often the terrain looks at it: once before the height of each corner.
type asked struct {
	context.Context
	heights int
}

func (c *asked) Err() error {
	var stack [8]uintptr
	frames := runtime.CallersFrames(stack[:runtime.Callers(2, stack[:])])
	for more := true; more; {
		var f runtime.Frame
		if f, more = frames.Next(); strings.Contains(f.Function, ".siteTerrain") {
			c.heights++
			break
		}
	}
	return c.Context.Err()
}

// The time a test takes says little, so this looks at the order: too many corners are refused before the height of any
// corner is computed, and with it before the ground is cut into triangles.
func TestManyWallsKeepTheirGroundAndTooManyAreRefusedAtOnce(t *testing.T) {
	derive := func(walls int) (*geometry.Result, int) {
		b, err := building.Load(t.Context(), hillside(t, first(terraces(walls)), second(terraces(walls))), building.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		ctx := &asked{Context: t.Context()}
		r, err := geometry.Derive(ctx, b, geometry.Options{})
		if err != nil {
			t.Fatal(err)
		}
		houses.Sound(t, r)
		return r, ctx.heights
	}
	r, heights := derive(70)
	if skipped(r, "terrain_too_detailed", "plot-1") || len(r.Geometry.Site.Terrain.Facets) == 0 {
		t.Error("the ends of a wall count once: 70 walls have 284 corners")
	}
	if heights < 280 {
		t.Fatalf("the test sees only %d heights being computed", heights)
	}
	r, heights = derive(200)
	if !skipped(r, "terrain_too_detailed", "plot-1") || len(r.Geometry.Site.Terrain.Facets) > 0 {
		t.Error("804 corners are too many")
	}
	if heights > 0 {
		t.Errorf("%d heights were computed before the plot was refused", heights)
	}
	if b := r.Geometry.Site.Boundary; b == nil || len(b.Ring) != 4 {
		t.Errorf("the boundary is known all the same: %+v", b)
	}
}

func first(elements string, _ []place) string { return elements }
func second(_ string, places []place) []place { return places }

// Trenches and lines that somebody came across follow the same rule as lines with a route.
func TestTrenchesAndFoundLinesBreakAtAWallToo(t *testing.T) {
	places := []place{{"p-a", 4000, 14000, 50}, {"p-b", 4000, 20000, 900}, {"p-t1", 0, 17000, 900}, {"p-t2", 11000, 17000, 900}, {"p-f1", 0, 16700, 50}, {"p-f2", 11000, 16700, 50}}
	const trench = `  - {id: "e-trench", type: "site:trench", line: [p-a, p-b]}` + "\n"
	const wall = `  - {id: "e-w", type: "site:garden_wall", line: [p-t1, p-t2], foot: [p-f1, p-f2]}` + "\n"
	for elements, want := range map[string]bool{trench: false, trench + wall: true} {
		h := hillside(t, elements, places[:2+4*(len(elements)/len(trench+wall))], houses.Row{"kind": "dimension", "target": "e-trench", "param": "depth", "value": 600, "sigma": 10},
			houses.Row{"kind": "dimension", "target": "p-a", "param": "depth", "value": 600, "sigma": 10}, houses.Row{"kind": "dimension", "target": "p-b", "param": "depth", "value": 600, "sigma": 10})
		if err := h.Write(t.Context(), "model/found.yaml", []byte(`found:
  - {id: "found-1", kind: "cable", live: "unknown", date: "2026-12-01", spots: [{point: "p-a"}, {point: "p-b"}]}
`)); err != nil {
			t.Fatal(err)
		}
		_, r := h.Derive()
		site := r.Geometry.Site
		if len(site.Trenches) != 1 || len(site.Found) != 1 {
			t.Fatalf("%d trenches, %d found lines", len(site.Trenches), len(site.Found))
		}
		for name, ground := range map[string][]*geometry.Ground{"trench": site.Trenches[0].Ground, "found": site.Found[0].Ground} {
			if ground[0].Depth == nil || ground[1].Depth == nil || ground[0].StepAfter != want {
				t.Errorf("%s with a wall %t: %+v", name, want, ground[0])
			}
		}
	}
}

// However uncertain the depths are, ground that rises by more than 10 cm in between is said. A height that was measured
// close by counts also where no edge of the terrain crosses the line.
func TestHowFarTheGroundMayLeaveTheStraightWay(t *testing.T) {
	for _, c := range []struct {
		name    string
		sigma   float64
		mound   place
		doubted bool
	}{
		{"8 cm with an exact depth", 5, place{"p-m", 4000, 17000, 555}, true},
		{"8 cm with a rough depth", 200, place{"p-m", 4000, 17000, 555}, false},
		{"13 cm with a rough depth", 200, place{"p-m", 4000, 17000, 605}, true},
	} {
		h := withPipe(t, hillside(t, "", []place{{"p-a", 4000, 14000, 50}, {"p-b", 4000, 20000, 900}, c.mound}))
		h.DropLines("observations/test.jsonl", `"param":"depth"`)
		h.Add(houses.Row{"kind": "dimension", "target": "g-hill", "param": "depth", "value": 600, "sigma": c.sigma})
		_, r := h.Derive()
		if g := groundOf(t, r.Geometry, "g-hill", "p-a"); g.Depth == nil || g.StepAfter != c.doubted {
			t.Errorf("%s: %+v", c.name, g)
		}
	}
}

// Somebody says that the ground is as high on both sides of a wall. That is taken from a click, and garden walls are
// built or filled up later: measured heights count more.
func TestLevelGroundIsOnlyBelievedWhereNoHeightSpeaksAgainstIt(t *testing.T) {
	t.Parallel()
	const wall = `  - {id: "e-w", type: "site:garden_wall", line: [p-t1, p-t2], props: {site.level: true}}` + "\n"
	line := func(a, b float64) []place { return []place{{"p-a", 4000, 14000, a}, {"p-b", 4000, 20000, b}} }
	top := func(a, b float64) []place { return []place{{"p-t1", 0, 17000, a}, {"p-t2", 11000, 17000, b}} }
	for name, c := range map[string]struct {
		places [][]place
		known  bool
	}{
		"no height near it":                        {[][]place{line(300, 300), top(unknown, unknown)}, true},
		"the ends of the line differ":              {[][]place{line(50, 900), top(unknown, unknown)}, false},
		"its own ends are higher than one side":    {[][]place{line(300, 300), top(900, 900), {{"p-c", 9000, 16700, 300}}}, false},
		"the two sides differ far from the line":   {[][]place{line(300, 300), top(unknown, unknown), {{"p-c", 9500, 16700, 300}, {"p-d", 9500, 17300, 700}}}, false},
		"its ground runs down with it, both sides": {[][]place{line(700, 700), top(300, 1400), {{"p-c", 10000, 16700, 1300}, {"p-d", 10000, 17300, 1300}}}, true},
		"heights across, but not at one place":     {[][]place{line(300, 300), top(unknown, unknown), {{"p-c", 8000, 16700, 300}, {"p-d", 9500, 17300, 700}}}, false},
		"heights further away say nothing of it":   {[][]place{line(300, 300), top(300, 300), {{"p-c", 9500, 15000, 100}}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			_, r := withPipe(t, hillside(t, wall, slices.Concat(c.places...))).Derive()
			g := r.Geometry
			if unknown := groundOf(t, g, "g-hill", "p-a").StepAfter; unknown == c.known {
				t.Errorf("unknown %t", unknown)
			}
			if skipped(r, "level_contradicted", "e-w") == c.known {
				t.Error("the contradiction is said:", !c.known)
			}
			if level, _ := g.Site.Barriers[0].Props["site.level"].(bool); level != c.known {
				t.Error("the file still says that the ground is level:", level)
			}
		})
	}
}

// With one of the two heights measured, nothing says that the statement is wrong. The depth stays unknown all the same.
func TestOneMeasuredHeightIsNoContradiction(t *testing.T) {
	const wall = `  - {id: "e-w", type: "site:garden_wall", line: [p-t1, p-t2], props: {site.level: true}}` + "\n"
	_, r := withPipe(t, hillside(t, wall, []place{{"p-a", 4000, 14000, -400}, {"p-b", 4000, 20000, unknown},
		{"p-t1", 0, 17000, unknown}, {"p-t2", 11000, 17000, unknown}})).Derive()
	if !groundOf(t, r.Geometry, "g-hill", "p-a").StepAfter {
		t.Error("a depth is told beside the wall")
	}
	if skipped(r, "level_contradicted", "e-w") || !skipped(r, "level_unmeasured", "e-w") {
		t.Errorf("%+v", groundOf(t, r.Geometry, "g-hill", "p-b"))
	}
	if r.Geometry.Site.Barriers[0].Props["site.level"] != true {
		t.Error("the statement is gone, though no height speaks against it")
	}
}

// A shaft entered by mistake is not there, unless a line ends at it.
func TestAShaftEnteredByMistake(t *testing.T) {
	const alone, mistake = "model/systems/shafts.yaml", `state: "removed", props: {site.mistake: true}, `
	there := func(h *houses.House, id string) bool {
		_, r := h.Derive()
		return slices.ContainsFunc(r.Geometry.Systems, func(s *geometry.System) bool {
			return slices.ContainsFunc(s.Nodes, func(n *geometry.Node) bool { return n.ID == id })
		})
	}
	h := houses.Slope(t)
	err := h.Write(t.Context(), alone, []byte(`system: {id: "sys-shafts", type: "plumb:drainage", name: "Shafts"}
nodes:
  - {id: "n-alone", type: "plumb:inspection_chamber", placement: {host: {point: "p-r1"}}, ports: [{id: "in", role: "in"}]}
segments: []
`))
	if err != nil {
		t.Fatal(err)
	}
	if !there(h, "n-alone") {
		t.Fatal("no shaft")
	}
	h.Edit(alone, "ports:", mistake+"ports:")
	h.Edit("model/systems/drain.yaml", `name: "Inspection shaft", `, mistake)
	if there(h, "n-alone") {
		t.Error("it is still there")
	}
	if !there(h, "n-shaft") {
		t.Error("the lines at it have lost their end")
	}
}

// The wall of the slope house without its foot: the heights of the points that were its foot are still there.
func TestAStepIsNotTalkedAway(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, `name: "Garden wall", foot: [p-m1, p-m2]`, `name: "Garden wall", props: {site.level: true}`)
	_, r := h.Derive()
	if !skipped(r, "level_contradicted", "e-wall") {
		t.Error("nobody says that the heights differ")
	}
	for _, y := range []float64{17400, 17800} {
		for _, x := range dig.At(r.Geometry, dig.Place{At: inPlan(t, r.Geometry, 7000, y), Certain: true}, 300, nil).Found {
			if x.ID == "g-garden" && x.Depth != nil {
				t.Errorf("at %g: %g mm", y, *x.Depth)
			}
		}
	}
}
