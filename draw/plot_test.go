package draw

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func gardenSheet(t *testing.T, kind, show, name string, change func(*geometry.Geometry)) *Sheet {
	t.Helper()
	g := load(t, "detached-house")
	if change != nil {
		change(g)
	}
	all := sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{kind}, Show: show})
	i := slices.IndexFunc(all, func(s *Sheet) bool { return s.Name == name })
	if i < 0 {
		t.Fatalf("no sheet %s", name)
	}
	return all[i]
}

func writtenOn(c *Canvas) []string {
	var result []string
	for _, x := range c.Flat() {
		if text, ok := x.(Text); ok {
			result = append(result, text.Value)
		}
	}
	return result
}

func onLayers(c *Canvas, prefix string) int {
	n := 0
	for _, x := range c.Items {
		if strings.HasPrefix(x.Look().Layer, prefix) {
			n++
		}
	}
	return n
}

func TestSitePlanMeasuresBoundaryAndSetbacks(t *testing.T) {
	s := gardenSheet(t, "site", "", "site", nil)
	missing(t, "boundary", values(dimensions(s, "A-DIMS")), "21.20", "26.28")
	setbacks := values(dimensions(s, "P-DIMS"))
	if len(setbacks) != 8 { // two for each of the four sides
		t.Errorf("setbacks %q", setbacks)
	}
	missing(t, "setbacks", setbacks, "4.00", "6.07")
	if alone := gardenSheet(t, "site", House, "site", nil); onLayers(alone.Drawing, "P-") > 0 {
		t.Error("the house alone still has parts of the plot")
	}
}

// Whoever digs relies on it: a depth that nobody recorded must not look like one that somebody did.
func TestUnknownDepthStaysUnknown(t *testing.T) {
	forget := func(g *geometry.Geometry) {
		for _, s := range g.Systems {
			for _, x := range s.Segments {
				for _, ground := range x.Ground {
					if ground != nil {
						ground.Depth, ground.DepthSigma, ground.DepthProvenance = nil, nil, ""
					}
				}
			}
		}
		for _, x := range g.Site.Trenches {
			for _, ground := range x.Ground {
				ground.Depth, ground.DepthSigma = nil, nil
			}
		}
		for i := range g.Site.Crossings {
			g.Site.Crossings[i].Depths = [2]*float64{}
		}
	}
	known := writtenOn(gardenSheet(t, "outdoor", "", "outdoor-power", nil).Drawing)
	missing(t, "depths", known, "E1: 75", "E3: 62")
	s := gardenSheet(t, "outdoor", "", "outdoor-power", forget)
	missing(t, "without depths", writtenOn(s.Drawing), "E1: ?", "E3: ?")
	if !slices.Contains(writtenOn(s.Paper), "unknown") {
		t.Error("the table does not say that the depth is unknown")
	}
	for _, x := range s.Drawing.Items {
		if p, ok := x.(Path); ok && strings.HasPrefix(p.Style.ID, "g-") && p.Style.Pen == "visible" && p.Style.Dash != "undetermined" {
			t.Errorf("%s is drawn like a line with a known depth", p.Style.ID)
		}
	}
	trench := gardenSheet(t, "outdoor", "", "outdoor-trenches", forget)
	for _, text := range writtenOn(trench.Drawing) {
		if strings.Contains(text, "Gate") && !strings.HasPrefix(text, "unknown") {
			t.Errorf("the section says %q", text)
		}
	}
}

func TestTrenchShowsEveryLineInIt(t *testing.T) {
	s := gardenSheet(t, "outdoor", "", "outdoor-trenches", nil)
	circles := 0
	for _, x := range s.Drawing.Items {
		if a, ok := x.(Arc); ok && a.Full() {
			circles++
		}
	}
	// water at two depths; three cables where the trench begins, two at the gate at two depths
	if circles != 2+3+2+2 {
		t.Errorf("%d lines", circles)
	}
	missing(t, "depth and width", values(dimensions(s, "P-DIMS")), "75", "45", "30", "25")
}

func TestLinesOutsideDoNotMoveTheFloorPlan(t *testing.T) {
	reach := func(show string) float64 {
		low, high := gardenSheet(t, "systems", show, "services-power-ground", nil).Drawing.bounds()
		return max(high[0]-low[0], high[1]-low[1])
	}
	if x := reach(""); x > 13_000 {
		t.Errorf("the plan of the house is %.0f mm wide", x)
	}
	if x := reach(Plot); x < 20_000 {
		t.Errorf("the plan with the plot is only %.0f mm wide", x)
	}
}

func TestPlacesAreTapedFromTheHouse(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	house := plane.Polygon(rectangle(0, 0, 10_000, 8000))
	corners := m.corners(house) // A upper left, B upper right, C lower right, D lower left
	for _, x := range []struct {
		at   p2
		want string
		used string
	}{
		{p2{2000, 9500}, "A to B: 2.00, then 1.50 out", "AB"},
		{p2{9000, 9500}, "B to A: 1.00, then 1.50 out", "AB"},
		{p2{5000, 20_000}, "A 13.00 · B 13.00", "AB"},
		{p2{13_000, 12_000}, "A 13.60 · C 12.37", "AC"}, // B is nearer, but both tapes would run almost side by side,
	} {
		used := map[string]bool{}
		got := m.taped(x.at, corners, house.Areas(), used)
		if by := strings.Join(sortedKeys(used), ""); got != x.want || by != x.used {
			t.Errorf("%v: %q from %s, want %q from %s", x.at, got, by, x.want, x.used)
		}
	}
}

func TestPlotIsAskedForOnlyWhereThereIsOne(t *testing.T) {
	m := modelOf(t, load(t, "terraced-house"), "en", 0)
	if _, err := m.Count(Request{Types: []string{"plan"}, Show: Plot}); err == nil {
		t.Error("a building without a plot was drawn with one")
	}
	if n, err := m.Count(Request{Types: []string{"site", "outdoor"}}); err != nil || n != 1 {
		t.Errorf("%d sheets, %v", n, err)
	}
}
