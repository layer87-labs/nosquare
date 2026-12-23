package geometry_test

import (
	"math"
	"reflect"
	"slices"
	"testing"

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
	if want := []string{"g-power-gate", "g-power-garage", "g-control-gate"}; !slices.Equal(slices.Sorted(slices.Values(trench.Segments)), slices.Sorted(slices.Values(want))) {
		t.Error(trench.Segments)
	}
}

func TestLinesThatCross(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	all := r.Geometry.Site.Crossings
	if len(all) != 1 || all[0].Segments != [2]string{"g-irrigation-main", "g-rain-1"} {
		t.Fatalf("%+v", all)
	}
	near(t, "clearance", *all[0].Clearance, 106, 20)
	near(t, "x", all[0].At[0], 11500, 60)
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
	garage := houses.By(t, s.Objects, func(x *geometry.SiteObject) string { return x.ID }, "e-garage")
	// everything but house and garage is covered exactly once, whichever way round the outline goes
	near(t, "sum", sum, *s.Boundary.Area.Value-10.72*8.72-area(garage.Ring)/1e6, 0.1)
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
