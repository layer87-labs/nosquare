package draw

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func slopeSheet(t *testing.T, kind, name string, change func(*houses.House)) *Sheet {
	t.Helper()
	h := houses.Slope(t)
	if change != nil {
		change(h)
	}
	_, r := h.Derive()
	return named(t, sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{kind}, Show: "plot"}), name)
}

func TestABankAndAWallOnTheSitePlan(t *testing.T) {
	s := slopeSheet(t, "site", "site", nil)
	missing(t, "texts", writtenOn(s.Drawing), "Bank", "2.67 m high", "+3.54", "+0.86", "+0.82", "-0.14")
	if n := onLayers(s.Drawing, "P-BANK"); n < 20 {
		t.Error("strokes of the bank:", n)
	}
}

// The facade ends at the ground as it was measured, not at one height all around.
func TestAnElevationFollowsTheGround(t *testing.T) {
	s := slopeSheet(t, "elevation", "elevation-2", nil)
	missing(t, "levels", writtenOn(s.Drawing), "Ground -0.50", "Ground -0.12")
	if slices.ContainsFunc(writtenOn(s.Drawing), func(x string) bool { return strings.Contains(x, "-0.15") }) {
		t.Error("the one height of the building is wrong on a slope")
	}
	dashed := 0
	for _, x := range s.Drawing.Items {
		if style := x.Look(); style.Layer == "A-FACADE" && style.Dash == "undetermined" {
			dashed++
		}
	}
	if dashed != 1 || !strings.Contains(onPaper(s), "nobody has recorded") {
		t.Errorf("%d dashed edges between the wall and the lower ground", dashed)
	}
}

// The roof reaches further than the walls; the height beside a section is that of the ground at the wall.
func TestASectionTellsTheGroundAtTheWalls(t *testing.T) {
	_, r := houses.Slope(t).Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	s := named(t, sheets(t, m, Request{Types: []string{"section"}, Show: "plot", Section: &[2][2]float64{{4000, -2000}, {4000, 12000}}}), "section-a")
	missing(t, "levels", writtenOn(s.Drawing), "Ground -0.51", "Ground -0.11")
	for _, x := range writtenOn(s.Drawing) {
		if strings.Contains(x, "Ground -0.6") || strings.Contains(x, "Ground -0.15") {
			t.Error("not the ground at the wall:", x)
		}
	}
	labels, halos := 0, 0
	for _, x := range s.Drawing.Items {
		switch x := x.(type) {
		case Text:
			if strings.HasPrefix(x.Value, "Ground") {
				labels++
			}
		case Path:
			if x.Fill == white && x.Closed && len(x.Points) == 4 && x.Style.Layer == "A-LEVELS" {
				halos++
			}
		}
	}
	if labels != 2 || halos < labels {
		t.Errorf("%d labels, %d of them free of the hatching", labels, halos)
	}
}

func TestASectionTellsNoDepthInAStep(t *testing.T) {
	p, q := &geometry.Ground{Depth: new(float64), StepAfter: true}, &geometry.Ground{Depth: new(float64)}
	m := modelOf(t, load(t, "terraced-house"), "en", 0)
	if got := m.depthBetween(p, q, 0.5); got != "?" {
		t.Error(got)
	}
	if got := m.depthBetween(p, q, 0); got == "?" {
		t.Error("at the point itself it is known")
	}
}

// surfaces plans the driveway anew and measures the ground above the drain.
func surfaces(h *houses.House) {
	h.Edit("model/plot.yaml", "outline: [p-e1, p-e2, p-e3, p-e4]", `outline: [p-e1, p-e2, p-e3, p-e4], state: "planned", grade: {from: "p-e4", to: "p-e1", fall: 2}`)
	for id, z := range map[string]int{"p-d1": 220, "p-d2": 410, "p-d3": 620} {
		h.Add(houses.Row{"kind": "level_transfer", "from": id, "to": "s-ground", "value": z, "sigma": 10, "time": "2026-12-24"})
	}
}

func TestFallsOnTheSitePlan(t *testing.T) {
	missing(t, "texts", writtenOn(slopeSheet(t, "site", "site", nil).Drawing), "Fall 4.2 % (measured)", "Steps: 15, 17.8 cm each")
	h := houses.Slope(t)
	surfaces(h)
	_, r := h.Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	for planned, want := range map[bool]bool{true: true, false: false} {
		s := named(t, sheets(t, m, Request{Types: []string{"site"}, Show: "plot", Planned: planned}), "site")
		if slices.Contains(writtenOn(s.Drawing), "Fall 2.0 % (wanted)") != want {
			t.Errorf("with planned things %t", planned)
		}
		if !strings.Contains(onPaper(s), "Ask a professional") {
			t.Error("the sentence is missing")
		}
	}
}

// Whoever digs reads the depth from the ground as it is; the one after the work stands apart.
func TestDepthsBelowAPlannedSurface(t *testing.T) {
	h := houses.Slope(t)
	surfaces(h)
	_, r := h.Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	s := named(t, sheets(t, m, Request{Types: []string{"outdoor"}, Show: "plot", Planned: true}), "outdoor-water")
	missing(t, "texts", writtenOn(s.Drawing), "D2: 69 / 70", "Fall 5.8 %", "Cover ?")
	missing(t, "table", textsOf(s.Paper, ""), "– below the planned surface", "81")
	section := named(t, sheets(t, m, Request{Types: []string{"section"}, Show: "plot", Planned: true, Section: &[2][2]float64{{2000, -2000}, {9500, -2000}}}), "section-a")
	if !strings.Contains(onPaper(section), "Dash-dotted: the surface that is planned.") {
		t.Error("the planned surface is not in the section")
	}
}

// Too many walls leave the surface of the ground away, not the plot.
func TestAPlotWithTooManyWallsIsDrawnWithoutItsSurface(t *testing.T) {
	h := houses.Slope(t)
	points, elements := "", ""
	for i := range 130 {
		for k, at := range [][3]int{{-1000, 8, 20}, {8000, 8, 20}, {-1000, 0, 0}, {8000, 0, 0}} {
			id := "p-x" + strconv.Itoa(i) + "-" + strconv.Itoa(k)
			points += "  - {id: \"" + id + "\", kind: \"site\"}\n"
			h.Add(houses.Row{"kind": "offset", "at": id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": at[0], "value": 12000 + 30*i + at[1]},
				houses.Row{"kind": "level_transfer", "from": "s-ground", "to": id, "value": at[2]})
		}
		n := "p-x" + strconv.Itoa(i)
		elements += "  - {id: \"e-x" + strconv.Itoa(i) + "\", type: \"site:garden_wall\", line: [" + n + "-0, " + n + "-1], foot: [" + n + "-2, " + n + "-3]}\n"
	}
	h.Edit("model/plot.yaml", "elements:\n", points+"elements:\n"+elements)
	_, r := h.Derive()
	if len(r.Geometry.Site.Terrain.Facets) > 0 || len(r.Geometry.Site.Boundary.Ring) != 4 {
		t.Fatalf("%d facets, %d corners", len(r.Geometry.Site.Terrain.Facets), len(r.Geometry.Site.Boundary.Ring))
	}
	m := modelOf(t, r.Geometry, "en", 0)
	named(t, sheets(t, m, Request{Types: []string{"site"}, Show: "plot"}), "site")
}

func TestAPipeThatRisesIsNamedSo(t *testing.T) {
	s := slopeOutdoors(t, 1000)
	missing(t, "texts", writtenOn(s.Drawing), "Rises 2.7 % along the pipe")
	if slices.Contains(writtenOn(s.Drawing), "Fall 2.7 %") {
		t.Error("it does not fall")
	}
}

// slopeOutdoors is the plan of the pipes with the drain so deep at its upper end.
func slopeOutdoors(t *testing.T, deep int) *Sheet {
	return slopeSheet(t, "outdoor", "outdoor-water", func(h *houses.House) {
		for id, z := range map[string]int{"p-d1": 220, "p-d2": 410, "p-d3": 620} {
			h.Add(houses.Row{"kind": "level_transfer", "from": id, "to": "s-ground", "value": z, "sigma": 10})
		}
		h.DropLines("observations/slope.jsonl", `"target": "g-drain/p-d1"`)
		h.Add(houses.Row{"kind": "dimension", "target": "g-drain/p-d1", "param": "depth", "value": deep, "sigma": 10})
	})
}
