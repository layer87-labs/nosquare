package geometry_test

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

const plotFile = "model/plot.yaml"

func segment(t *testing.T, g *geometry.Geometry, id string) *geometry.Segment {
	t.Helper()
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			if x.ID == id {
				return x
			}
		}
	}
	t.Fatal("no segment", id)
	return nil
}

func skipped(r *geometry.Result, rule, id string) bool {
	return slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.Rule == rule && s.ID == id })
}

// garden is the terraced house with a plot of a few points.
func garden(t *testing.T, points, elements string, rows ...houses.Row) *houses.House {
	t.Helper()
	h := houses.Example(t, "terraced-house")
	text := "plot: {id: \"plot-1\"}\npoints:\n" + points
	if elements != "" {
		text += "elements:\n" + elements
	}
	if err := h.Write(t.Context(), plotFile, []byte(text)); err != nil {
		t.Fatal(err)
	}
	h.Add(rows...)
	return h
}

// edited is the detached house with a changed plot, system or other file.
func edited(t *testing.T, name, old, text string) *geometry.Geometry {
	t.Helper()
	h := houses.Example(t, "detached-house")
	h.Edit(name, old, text)
	_, r := h.Derive()
	return r.Geometry
}

func depthAt(t *testing.T, g *geometry.Geometry, id, point string) *float64 {
	t.Helper()
	for _, x := range segment(t, g, id).Ground {
		if x != nil && x.Point == point {
			return x.Depth
		}
	}
	t.Fatal(id, "does not pass", point)
	return nil
}

func TestTheGardenNeverMovesTheHouse(t *testing.T) {
	h := houses.Example(t, "detached-house")
	_, before := h.Derive()
	h.Add(distance("p-ground-x1", "p-stone-4", 15000), houses.Row{"kind": "offset", "at": "p-hydrant",
		"chord": []string{"p-ground-x4", "p-ground-x1"}, "along": 9000, "value": -9000})
	_, after := h.Derive()
	if !reflect.DeepEqual(before.Geometry.Rooms, after.Geometry.Rooms) || !reflect.DeepEqual(before.Geometry.Walls, after.Geometry.Walls) {
		t.Error("the house has changed")
	}
	if len(after.Report.Conflicts) == 0 {
		t.Error("two wrong measurements in the garden were not noticed")
	}
}

func TestAWrongTapeInTheGardenIsNamed(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(distance("p-ground-x2", "p-lawn-3", 5400)) // 3900
	_, r := h.Derive()
	last := "o-test-1"
	if len(r.Report.Conflicts) != 1 || !slices.ContainsFunc(r.Report.Conflicts[0].Suspects, func(s geometry.Suspect) bool { return s.ID == last }) {
		t.Errorf("conflicts: %+v", r.Report.Conflicts)
	}
	p := point(t, r.Geometry, "p-lawn-3")
	near(t, "x", *p.X, 10600, 60)
	near(t, "y", *p.Y, -3900, 60)
}

func TestTwoDistancesTakeThePlaceOutside(t *testing.T) {
	_, plain := houses.Example(t, "terraced-house").Derive()
	corners := plain.Geometry.Storeys[0].Outline
	ids := []string{}
	for _, p := range plain.Geometry.Points {
		if p.Kind == "outline" && p.Storey != nil && *p.Storey == plain.Geometry.Storeys[0].ID {
			ids = append(ids, p.ID)
		}
	}
	at := func(id string) geometry.Point2 { p := point(t, plain.Geometry, id); return geometry.Point2{*p.X, *p.Y} }
	a, b := ids[0], ids[1]
	pa, pb := at(a), at(b)
	mid := geometry.Point2{(pa[0] + pb[0]) / 2, (pa[1] + pb[1]) / 2}
	u := pb.Sub(pa)
	length := math.Hypot(u[0], u[1])
	// outside is to the right of the outline
	want := geometry.Point2{mid[0] + 3000*u[1]/length, mid[1] - 3000*u[0]/length}
	d := math.Hypot(length/2, 3000)
	h := garden(t, "  - {id: \"p-shed\", kind: \"site\"}\n", "", distance(a, "p-shed", d), distance(b, "p-shed", d))
	_, r := h.Derive()
	p := point(t, r.Geometry, "p-shed")
	if len(corners) < 3 || !slices.Contains(ids, a) {
		t.Fatal("no outline")
	}
	near(t, "x", *p.X, want[0], 5)
	near(t, "y", *p.Y, want[1], 5)
	if skipped(r, "plot_point_ambiguous", "p-shed") {
		t.Error("the other place is inside the house: nothing to ask")
	}
}

func TestAPlaceWithoutEnoughMeasurementsIsMissing(t *testing.T) {
	h := garden(t, "  - {id: \"p-shed\", kind: \"site\"}\n", "  - {id: \"e-tree\", type: \"site:tree\", at: \"p-shed\"}\n", distance("p-ground-x1", "p-shed", 4000))
	_, r := h.Derive()
	if p := point(t, r.Geometry, "p-shed"); p.X != nil || !skipped(r, "plot_point_unplaced", "p-shed") {
		t.Errorf("%+v %+v", p, r.Report.Skipped)
	}
	if len(r.Geometry.Site.Objects) != 0 || !skipped(r, "undetermined", "e-tree") {
		t.Error("a tree nobody can place was drawn")
	}
}

func TestDepthOfALine(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	depths := func(id string) []any {
		var result []any
		for _, g := range segment(t, r.Geometry, id).Ground {
			switch {
			case g == nil:
				result = append(result, "house")
			case g.Depth == nil:
				result = append(result, "unknown")
			default:
				result = append(result, *g.Depth)
			}
		}
		return result
	}
	for id, want := range map[string][]any{
		// of the trench, of the point of this line, and of the point
		"g-power-gate": {"house", "house", "house", "house", 750.0, 750.0, 620.0, 550.0, "house"},
		// nobody measured the last one: never the usual depth, and never that of the trench it has left
		"g-power-garage": {"house", "house", "house", "house", 750.0, 750.0, "unknown", "house"},
	} {
		if got := depths(id); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
	}
	g := segment(t, r.Geometry, "g-power-gate")
	near(t, "below the terrain", g.Polyline[5][2], g.Ground[5].Terrain-750, 0.1)
	if segment(t, r.Geometry, "g-power-garage").Determined {
		t.Error("a line of unknown depth counts as determined")
	}
	trench := houses.By(t, r.Geometry.Site.Trenches, func(x *geometry.Trench) string { return x.ID }, "e-trench-power")
	if want := []string{"g-power-gate", "g-power-garage", "g-control-gate", "g-pump-supply", "g-wallbox"}; !slices.Equal(slices.Sorted(slices.Values(trench.Segments)), slices.Sorted(slices.Values(want))) {
		t.Error(trench.Segments)
	}
}

func TestLinesThatCross(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	all := r.Geometry.Site.Crossings
	i := slices.IndexFunc(all, func(c geometry.Crossing) bool { return c.Segments == [2]string{"g-power-gate", "g-rain-2"} })
	if len(all) != 7 || i < 0 {
		t.Fatalf("%+v", all)
	}
	near(t, "clearance", *all[i].Clearance, 59, 20)
	near(t, "x", all[i].At[0], 11591, 60)
	// nobody measured how deep the cable to the garage lies there, and the ground above the water pipe is not straight
	for _, c := range all {
		if (c.Clearance == nil) != (slices.Contains(c.Segments[:], "g-power-garage") || slices.Contains(c.Segments[:], "g-irrigation-main")) {
			t.Errorf("clearance of %v: %v", c.Segments, c.Clearance)
		}
	}
}

func TestTerrainAndAreas(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	s := r.Geometry.Site
	total := 0.0
	for _, f := range s.Terrain.Facets {
		total += area(f)
	}
	house := area([]geometry.Point3{{0, 0}, {10720, 0}, {10720, 8720}, {0, 8720}})
	near(t, "terrain and house make up the plot", (total+house)/1e6, *s.Boundary.Area.Value, 0.1)
	near(t, "plot", *s.Boundary.Area.Value, 561.8, 3)
	p := point(t, r.Geometry, "p-stone-3")
	near(t, "measured height", *p.Z, -720, 1)
	lawn := houses.By(t, s.Areas, func(x *geometry.SiteArea) string { return x.ID }, "e-lawn")
	near(t, "lawn", *lawn.Area.Value, 13.6*6.1, 1)
}

func TestLaterAreasLieOnTop(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit(plotFile, "elements:\n", "elements:\n  - {id: \"e-all\", type: \"site:lawn\", outline: [\"p-stone-1\", \"p-stone-2\", \"p-stone-3\", \"p-stone-4\"]}\n")
	_, r := h.Derive()
	s := r.Geometry.Site
	sum := 0.0
	for _, a := range s.Areas {
		sum += *a.Area.Value
	}
	standing := 0.0
	for _, x := range s.Objects { // garage, shed, raised beds and the like; trees have no outline
		standing += area(x.Ring) / 1e6
	}
	// everything but house and what stands on the plot is covered exactly once, whichever way round the outline goes
	near(t, "sum", sum, *s.Boundary.Area.Value-10.72*8.72-standing, 0.1)
}

func TestSprinklerWatersItsSector(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	for _, s := range r.Geometry.Systems {
		for _, n := range s.Nodes {
			if n.ID == "n-sprinkler-sw" {
				ring := make([]geometry.Point3, len(n.Coverage))
				for i, p := range n.Coverage {
					ring[i] = p.At(0)
				}
				near(t, "quarter of a circle", area(ring)/1e6, math.Pi*64/4, 0.4)
				if n.Storey != "" || n.Room != "" {
					t.Error("stands in the house")
				}
				return
			}
		}
	}
	t.Error("no sprinkler")
}

func TestAPlotWithoutBoundary(t *testing.T) {
	h := garden(t, "  - {id: \"p-a\", kind: \"site\"}\n", "", houses.Row{"kind": "coordinate", "at": "p-a", "value": []float64{-3000, -3000}, "sigma": 20})
	_, r := h.Derive()
	if s := r.Geometry.Site; s.Boundary != nil || len(s.Terrain.Facets) == 0 || s.Terrain.Determined {
		t.Errorf("%+v", s)
	}
}

func TestTheDepthOfADeviceIsNotItsSize(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	for _, s := range r.Geometry.Systems {
		for _, n := range s.Nodes {
			if n.ID != "n-cistern" {
				continue
			}
			if n.Size != [3]float64{2000, 2000, 2000} || n.Mount != "floor" {
				t.Errorf("size %v, mount %s", n.Size, n.Mount)
			}
			if top := n.Position[2] + n.Size[2]/2; math.Abs(n.Ground.Terrain-top-500) > 0.2 {
				t.Errorf("its top lies %.1f below the ground, want 500", n.Ground.Terrain-top)
			}
			return
		}
	}
	t.Error("no cistern")
}

func TestATrenchTellsOnlyTheDepthOfLinesInIt(t *testing.T) {
	const (
		water  = "model/systems/garden-water.yaml"
		trench = "line: [\"p-power-out\", \"p-power-1\", \"p-power-2\", \"p-gate-drive\"]"
	)
	crossing := edited(t, water, "{via: \"p-hydrant-1\"}", "{via: \"p-power-1\"}")
	if d := depthAt(t, crossing, "g-hydrant", "p-power-1"); d != nil {
		t.Errorf("a line that crosses the trench at one point is %v deep, want unknown", *d)
	}
	for _, state := range []string{"planned", "removed"} {
		g := edited(t, plotFile, trench, trench+"\n    state: \""+state+"\"")
		if d := depthAt(t, g, "g-power-gate", "p-power-1"); d != nil || segment(t, g, "g-power-gate").Determined {
			t.Errorf("%s trench: depth %v, want unknown", state, d)
		}
	}
	two := edited(t, plotFile, "  - id: \"e-trench-power\"\n", "  - {id: \"e-other\", type: \"site:trench\", line: [\"p-power-1\", \"p-power-2\"]}\n  - id: \"e-trench-power\"\n")
	if d := depthAt(t, two, "g-power-gate", "p-power-1"); d != nil {
		t.Errorf("two trenches, one of unknown depth: %v", *d)
	}
}

func TestOneOfTwoPlacesIsNotMeasured(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit(plotFile, "elements:\n", "  - {id: \"p-far\", kind: \"site\"}\n  - {id: \"p-next\", kind: \"site\"}\nelements:\n")
	h.Add(distance("p-stone-1", "p-far", 12000), distance("p-stone-2", "p-far", 12000),
		distance("p-far", "p-next", 3000), distance("p-stone-1", "p-next", 12500), distance("p-stone-2", "p-next", 9500))
	_, r := h.Derive()
	if !skipped(r, "plot_point_ambiguous", "p-far") || point(t, r.Geometry, "p-far").Determined {
		t.Error("a place that may be on the other side of the street counts as measured")
	}
	if point(t, r.Geometry, "p-next").Determined {
		t.Error("so does the place measured from it")
	}
	if !point(t, r.Geometry, "p-stone-1").Determined {
		t.Error("the stones have a place")
	}
}

func TestLinesThatCrossNextToTheWall(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/systems/circuit-outdoors.yaml", "      - {via: \"p-power-out\"}\n      - {via: \"p-power-1\"}\n      - {via: \"p-power-2\"}\n", "      - {via: \"p-water-1\"}\n      - {via: \"p-power-2\"}\n")
	h.Edit("model/systems/garden-water.yaml", "{via: \"p-water-out\"}, {via: \"p-water-1\"}", "{via: \"p-power-1\"}")
	_, r := h.Derive()
	for _, c := range r.Geometry.Site.Crossings {
		if c.Segments == [2]string{"g-irrigation-main", "g-power-gate"} && c.At[0] < 11300 {
			if c.Clearance != nil || c.Depths[0] != nil {
				t.Errorf("nobody knows the depth at the wall: %+v", c)
			}
			return
		}
	}
	t.Errorf("%+v", r.Geometry.Site.Crossings)
}

func TestLengthOutsideCountsFromTheWall(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	g := segment(t, r.Geometry, "g-irrigation-main")
	from, to := g.Polyline[1], g.Polyline[2] // from a point inside to the first one outside
	outside := g.Length - math.Hypot(math.Hypot(g.Polyline[0][0]-from[0], g.Polyline[0][1]-from[1]), g.Polyline[0][2]-from[2])
	leg := math.Hypot(math.Hypot(to[0]-from[0], to[1]-from[1]), to[2]-from[2])
	if g.LengthOutside >= outside || g.LengthOutside <= outside-leg {
		t.Errorf("%.1f mm outside, want between %.1f and %.1f", g.LengthOutside, outside-leg, outside)
	}
}

func TestManyMeasurementsOfOnePoint(t *testing.T) {
	h := houses.Example(t, "detached-house")
	var rows []houses.Row
	for range 800 {
		rows = append(rows, distance("p-ground-x2", "p-lawn-3", 3900), houses.Row{"kind": "coordinate", "at": "p-lawn-3", "value": []float64{10620, -3870}, "sigma": 50})
	}
	h.Add(rows...)
	start := time.Now()
	h.Derive()
	if took := time.Since(start); took > 15*time.Second {
		t.Errorf("took %s", took)
	}
}

func TestATerrainWithTooManyCornersLeavesTheHouse(t *testing.T) {
	h := houses.Example(t, "detached-house")
	var points strings.Builder
	var rows []houses.Row
	for i := range 520 {
		id := fmt.Sprintf("p-many-%d", i)
		fmt.Fprintf(&points, "  - {id: %q, kind: \"site\"}\n", id)
		rows = append(rows, houses.Row{"kind": "coordinate", "at": id, "value": []float64{float64(i%26) * 300, -9500 + float64(i/26)*300}, "sigma": 20})
	}
	h.Edit(plotFile, "elements:\n", points.String()+"elements:\n")
	h.Add(rows...)
	_, r := h.Derive() // without a height they say nothing about the terrain
	if len(r.Geometry.Site.Terrain.Facets) == 0 || len(r.Geometry.Rooms) != 11 {
		t.Error("no terrain")
	}
}

// Somebody measured the cable to the gate outside, but not where it goes through the wall of the house.
func TestTheKnownPartOfALineIsKept(t *testing.T) {
	const system = "model/systems/circuit-outdoors.yaml"
	_, plain := houses.Example(t, "detached-house").Derive()
	whole := segment(t, plain.Geometry, "g-power-gate")
	lost := func(g *geometry.Geometry) geometry.Unplaced {
		t.Helper()
		for _, u := range g.Site.Unplaced {
			if u.ID == "g-power-gate" {
				return u
			}
		}
		t.Fatal("the line is not named")
		return geometry.Unplaced{}
	}
	points := func(run geometry.KnownRun) (ids []string) {
		for i, g := range run.Ground {
			if g == nil {
				ids = append(ids, "")
				continue
			}
			ids = append(ids, g.Point)
			if j := slices.IndexFunc(whole.Ground, func(x *geometry.Ground) bool { return x != nil && x.Point == g.Point }); !reflect.DeepEqual(whole.Ground[j], g) || whole.Polyline[j] != run.Line[i] {
				t.Errorf("%s: %+v at %v, want %+v at %v", g.Point, g, run.Line[i], whole.Ground[j], whole.Polyline[j])
			}
		}
		return ids
	}
	hole := "  - {id: \"p-hole\", kind: \"route\", label: \"Hole\", placement: {host: {room: \"r-utility\", edge: [\"p-utility-2\", \"p-utility-3\"]}, anchor: \"p-utility-3\"}}\nnodes:"
	h := houses.Example(t, "detached-house")
	h.Edit(system, "nodes:", hole)
	h.Edit(system, "      - {via: \"p-power-out\"}\n      - {via: \"p-power-1\"}\n      - {via: \"p-power-2\"}", "      - {via: \"p-hole\"}\n      - {via: \"p-power-out\"}\n      - {via: \"p-power-1\"}\n      - {via: \"p-power-2\"}")
	_, r := h.Derive()
	u := lost(r.Geometry)
	if len(u.Runs) != 1 || !slices.Equal(points(u.Runs[0]), []string{"p-power-out", "p-power-1", "p-power-2", "p-gate-drive", ""}) {
		t.Errorf("%+v", u.Runs)
	}
	if len(u.Missing) != 1 || u.Missing[0].ID != "p-hole" || *u.Missing[0].Name != "Hole" || u.Missing[0].Kind != "point" || u.Missing[0].Room != "r-utility" {
		t.Errorf("%+v", u.Missing)
	}
	// a gap in the garden: nothing is drawn across it
	h.Edit(plotFile, "points:\n", "points:\n  - {id: \"p-bend\", kind: \"site\"}\n")
	h.Edit(system, "      - {via: \"p-hole\"}\n      - {via: \"p-power-out\"}\n      - {via: \"p-power-1\"}\n", "      - {via: \"p-power-out\"}\n      - {via: \"p-power-1\"}\n      - {via: \"p-bend\"}\n")
	_, r = h.Derive()
	u = lost(r.Geometry)
	if len(u.Runs) != 2 || !slices.Contains(points(u.Runs[0]), "p-power-1") || !slices.Equal(points(u.Runs[1]), []string{"p-power-2", "p-gate-drive", ""}) {
		t.Errorf("%+v", u.Runs)
	}
	if len(u.Missing) != 1 || u.Missing[0].ID != "p-bend" {
		t.Errorf("%+v", u.Missing)
	}
}

// The front of an object looks to its point, whatever the plan of the house does.
func TestObjectsStandOnThePlot(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit(plotFile, "elements:\n", `  - {id: "p-bench", kind: "site"}
  - {id: "p-view", kind: "site"}
elements:
  - {id: "e-bench-east", type: "core:bench", object: "bench", at: "p-bench", towards: "p-view"}
  - {id: "e-bench-south", type: "core:bench", object: "bench", at: "p-bench"}
`)
	h.Add(houses.Row{"kind": "coordinate", "at": "p-bench", "value": []float64{14000, 3000}},
		houses.Row{"kind": "coordinate", "at": "p-view", "value": []float64{16000, 3000}})
	for _, id := range []string{"e-bench-east", "e-bench-south"} {
		h.Add(houses.Row{"kind": "dimension", "target": id, "param": "height", "value": 800})
	}
	_, r := h.Derive()
	g := r.Geometry
	for _, c := range []struct {
		id                     string
		x0, x1, y0, y1         float64
		backX0, backX1, backY0 float64
	}{
		{"e-bench-east", 13800, 14200, 2300, 3700, 13800, 13830, 2300}, // the back is in the west
		{"e-bench-south", 13300, 14700, 2800, 3200, 13300, 14700, 3170},
	} {
		o := houses.By(t, g.Site.Objects, func(o *geometry.SiteObject) string { return o.ID }, c.id)
		if len(o.Solids) != 0 || o.Object == "" {
			t.Fatalf("%s: %+v", c.id, o)
		}
		low, high := bounds(g.SolidsOf(o))
		near(t, c.id+" x", low[0], c.x0, 1)
		near(t, c.id+" x", high[0], c.x1, 1)
		near(t, c.id+" y", low[1], c.y0, 1)
		near(t, c.id+" y", high[1], c.y1, 1)
		near(t, c.id+" height", high[2]-o.Position[2], 800, 0.2)
		var back []geometry.Solid
		for _, s := range g.SolidsOf(o) {
			if s.Top[0][2]-o.Position[2] > 700 {
				back = append(back, s)
			}
		}
		low, high = bounds(back)
		near(t, c.id+" back", low[0], c.backX0, 1)
		near(t, c.id+" back", high[0], c.backX1, 1)
		near(t, c.id+" back", low[1], c.backY0, 1)
	}
}

func TestParkingSpacesAreMarked(t *testing.T) {
	g := edited(t, plotFile, "elements:\n", `elements:
  - {id: "e-row", type: "site:parking", outline: ["p-lawn-1", "p-lawn-2", "p-lawn-3", "p-lawn-4"], props: {site.bays: 3}}
`)
	row := houses.By(t, g.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-row")
	if len(row.Marks) != 4 {
		t.Fatalf("%d lines for 3 spaces", len(row.Marks))
	}
	place := func(id string) [2]float64 {
		p := houses.By(t, g.Points, func(p *geometry.Point) string { return p.ID }, id)
		return [2]float64{*p.X, *p.Y}
	}
	a, b, d := place("p-lawn-1"), place("p-lawn-2"), place("p-lawn-4")
	for i := range 2 {
		near(t, "first line", row.Marks[0][0][i], a[i], 0.2)
		near(t, "first line, other end", row.Marks[0][1][i], d[i], 0.2)
		near(t, "second line", row.Marks[1][0][i], a[i]+(b[i]-a[i])/3, 0.2)
	}
}

func TestARowNobodyCanDivideHasNoSpaces(t *testing.T) {
	const four = `"p-lawn-1", "p-lawn-2", "p-lawn-3", "p-lawn-4"`
	for name, row := range map[string]string{
		"too many": "[" + four + "], props: {site.bays: 1000000}", "a half": "[" + four + "], props: {site.bays: 2.5}",
		"none": "[" + four + "], props: {site.bays: 0}", "three corners": `["p-lawn-1", "p-lawn-2", "p-lawn-3"], props: {site.bays: 3}`,
	} {
		h := houses.Example(t, "detached-house")
		h.Edit(plotFile, "elements:\n", "elements:\n  - {id: \"e-row\", type: \"site:parking\", outline: "+row+"}\n")
		_, r := h.Derive()
		if a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-row"); a.Bays() != 0 || !skipped(r, "spaces_impossible", "e-row") {
			t.Errorf("%s: %d spaces, %+v", name, a.Bays(), r.Report.Skipped)
		}
	}
}

// The solver holds every point a little. An estimate must not look better for it, and a measurement still counts.
func TestAnEstimateIsAsRoughAsItWasGiven(t *testing.T) {
	estimate := func(id, at string, sigma float64) houses.Row {
		return houses.Row{"id": id, "kind": "coordinate", "at": at, "value": []float64{-9000, -7000}, "sigma": sigma, "source": "assumption"}
	}
	points := "  - {id: \"p-one\", kind: \"site\"}\n  - {id: \"p-two\", kind: \"site\"}\n  - {id: \"p-far\", kind: \"site\"}\n"
	_, r := garden(t, points, "", estimate("o-e-1", "p-one", 1000), estimate("o-e-2", "p-two", 1000), estimate("o-e-3", "p-two", 1000),
		estimate("o-e-4", "p-far", 4000)).Derive()
	for id, want := range map[string]float64{"p-one": 1000, "p-two": 707.1, "p-far": 4000} {
		p := houses.By(t, r.Geometry.Points, func(p *geometry.Point) string { return p.ID }, id)
		near(t, id, *p.SigmaXY, want, 0.1)
	}
}
