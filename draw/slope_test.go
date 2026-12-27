package draw

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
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
	labels, halos, sides := 0, 0, map[string]float64{}
	low, high := math.Inf(1), math.Inf(-1)
	for _, x := range s.Drawing.Items {
		switch x := x.(type) {
		case Text:
			if strings.HasPrefix(x.Value, "Ground") {
				labels++
				sides[x.Value] = x.At[0]
			}
		case Path:
			if x.Fill == white && x.Closed && len(x.Points) == 4 && x.Style.Layer == "A-LEVELS" {
				halos++
			}
			if x.Style.Layer == "A-SECTION" {
				for _, p := range x.Points {
					low, high = min(low, p[0]), max(high, p[0])
				}
			}
		}
	}
	if left, right := min(sides["Ground -0.51"], sides["Ground -0.11"]), max(sides["Ground -0.51"], sides["Ground -0.11"]); left > low || right < high {
		t.Errorf("each side of the house has its own height: %v, the house from %g to %g", sides, low, high)
	}
	if math.IsInf(low, 0) {
		t.Fatal("the house is not in the section")
	}
	if labels != 2 || halos < labels {
		t.Errorf("%d labels, %d of them free of the hatching", labels, halos)
	}
}

// The line through the wall of the garden is 60 cm deep at both ends, and nobody can tell how deep in between.
func TestALineThroughAWallIsDrawnWithoutADepth(t *testing.T) {
	s := slopeSheet(t, "outdoor", "outdoor-power", nil)
	missing(t, "texts", writtenOn(s.Drawing), "W1: 60", "W2: 60")
	dashes := map[string][]string{}
	for _, x := range s.Drawing.Items {
		if p, ok := x.(Path); ok && strings.HasPrefix(p.Style.ID, "g-") && p.Style.Pen == "visible" {
			dashes[p.Style.ID] = append(dashes[p.Style.ID], p.Style.Dash)
		}
	}
	if got := dashes["g-garden"]; !slices.Equal(got, []string{"undetermined"}) {
		t.Errorf("through the wall: %q", got)
	}
	if got := dashes["g-cable"]; !slices.Equal(got, []string{""}) {
		t.Errorf("on straight ground: %q", got)
	}
	if paper := onPaper(s); !strings.Contains(paper, "does not run straight, as at a wall or bank") || !strings.Contains(paper, "depth not known") {
		t.Error("the sheet does not say what a dashed line means")
	}
}

func TestASectionThroughALineAtAWallHasNoDepth(t *testing.T) {
	_, r := houses.Slope(t).Derive()
	at := map[string]plane.P2{}
	for _, p := range r.Geometry.Points {
		if p.X != nil && p.Y != nil {
			at[p.ID] = plane.P2{*p.X, *p.Y}
		}
	}
	middle, along := plane.Mid(at["p-w1"], at["p-w2"]), plane.Unit(at["p-m1"], at["p-m2"])
	s := named(t, sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"section"}, Show: "plot", Section: &[2][2]float64{middle.Add(-2500, along), middle.Add(2500, along)}}), "section-a")
	missing(t, "texts", writtenOn(s.Drawing), "Garden light ?")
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

// What is planned on the plot stands beside what is there: both with their area, and nothing hides the new one.
func TestNewAndOldSurfaceOnTheSitePlan(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", old, old+`
  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4], name: "New", props: {site.surface: "grass pavers"}}
  - {id: "e-garage", type: "site:outbuilding", state: "planned", outline: [p-m1, p-m2, p-r3], name: "Garage"}`)
	_, r := h.Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	s := named(t, sheets(t, m, Request{Types: []string{"site"}, Show: "plot", Planned: true}), "site")
	missing(t, "texts", writtenOn(s.Drawing), "New, planned", "Garage, planned", "Driveway", "33.6 m²")
	missing(t, "table", textsOf(s.Paper, ""), "New, planned", "grass pavers", "33.6 m² ±0.4")
	if slices.Contains(writtenOn(s.Drawing), "0.0 m²") {
		t.Error("the old driveway is still there")
	}
	s = named(t, sheets(t, m, Request{Types: []string{"site"}, Show: "plot"}), "site")
	if strings.Contains(onPaper(s), "planned") || !slices.Contains(writtenOn(s.Drawing), "33.6 m²") {
		t.Error("without the plan only what is there is drawn")
	}
}

// Many planned things do not fill the sheet with their names.
func TestAnElevationNamesOnlySomeOfWhatIsPlanned(t *testing.T) {
	h := houses.Slope(t)
	drive := `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	sheds := ""
	for i := range 12 {
		sheds += fmt.Sprintf("\n  - {id: \"e-shed-%d\", type: \"site:outbuilding\", name: \"Shed %c\", state: \"planned\", outline: [p-e1, p-e2, p-e3, p-e4]}", i, 'A'+i)
	}
	h.Edit("model/plot.yaml", drive, drive+sheds)
	_, r := h.Derive()
	s := named(t, sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"elevation"}, Show: "plot", Planned: true}), "elevation-1")
	if text := onPaper(s); !strings.Contains(text, "Shed A, Shed B, Shed C, Shed D, Shed E, and 7 more.") || strings.Contains(text, "Shed F") {
		t.Error(text)
	}
}

// A driveway and a garage that are planned are on the elevation only when the plan is asked for, in their own way and with
// their names.
func TestAnElevationShowsWhatIsPlannedOutside(t *testing.T) {
	h := houses.Slope(t)
	drive := `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	h.Edit("model/plot.yaml", drive, drive+`
  - {id: "e-new", type: "site:driveway", name: "New drive", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4], grade: {from: "p-e4", to: "p-e1", fall: 2, height: -180}}
  - {id: "e-garage", type: "site:outbuilding", name: "New garage", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`)
	_, r := h.Derive()
	for _, planned := range []bool{false, true} {
		// from the street
		s := named(t, sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"elevation"}, Show: "plot", Planned: planned}), "elevation-1")
		drawn := map[string]bool{}
		for _, x := range s.Drawing.Items {
			if style := x.Look(); style.ID == "e-new" || style.ID == "e-garage" {
				if drawn[style.ID] = true; style.Dash != plannedDash {
					t.Errorf("%s looks as if it were there", style.ID)
				}
			}
		}
		if drawn["e-new"] != planned || drawn["e-garage"] != planned || strings.Contains(onPaper(s), "not there yet: New garage, New drive.") != planned {
			t.Errorf("planned %v: %v", planned, drawn)
		}
	}
}

// Threat: a tree, a fence or a bank somebody plans is missing from the site plan, and nothing says so.
func TestEverythingPlannedOutsideIsOnTheSitePlan(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", old, old+`
  - {id: "e-tree-new", type: "site:tree", name: "New tree", state: "planned", at: "p-m1", props: {site.crown: 3000}}
  - {id: "e-fence-new", type: "site:fence", name: "New fence", state: "planned", line: [p-e1, p-e2]}
  - {id: "e-hedge-new", type: "site:hedge", name: "New hedge", state: "planned", line: [p-e2, p-e3]}
  - {id: "e-kerb-new", type: "site:garden_wall", name: "New kerb", state: "planned", line: [p-e3, p-e4]}
  - {id: "e-gate-new", type: "site:gate", name: "New gate", state: "planned", line: [p-e4, p-e1]}
  - {id: "e-bank-new", type: "site:bank", name: "New bank", state: "planned", line: [p-m1, p-m2], foot: [p-r3, p-e3]}`)
	_, r := h.Derive()
	ids := []string{"e-tree-new", "e-fence-new", "e-hedge-new", "e-kerb-new", "e-gate-new", "e-bank-new"}
	for _, planned := range []bool{false, true} {
		for _, view := range []struct {
			kind, name string
			ids        []string
		}{{"site", "site", ids}, {"elevation", "elevation-1", ids[:5]}, {"plan", "plan-ground", ids}, {"outdoor", "outdoor-power", ids}, {"systems", "services-power-ground", ids}} { // the bank is level
			s := named(t, sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{view.kind}, Show: "plot", Planned: planned}), view.name)
			dashed := map[string]bool{}
			for _, x := range s.Drawing.Items {
				if style := x.Look(); strings.HasSuffix(style.ID, "-new") {
					dashed[style.ID] = dashed[style.ID] || style.Dash == plannedDash
				}
			}
			if !planned {
				if len(dashed) > 0 || strings.Contains(onPaper(s), "not there yet") {
					t.Errorf("%s: %v without being asked", view.kind, dashed)
				}
				continue
			}
			for _, id := range view.ids {
				if !dashed[id] {
					t.Errorf("%s: %s is not drawn as planned", view.kind, id)
				}
			}
			if view.kind != "elevation" && !strings.Contains(onPaper(s), "not there yet: New tree, New fence, New hedge, New kerb, New gate, New bank.") {
				t.Error("the list does not name them all:", onPaper(s))
			}
		}
	}
}
