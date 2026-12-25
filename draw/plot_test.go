package draw

import (
	"math"
	"slices"
	"strconv"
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
	// water at two depths, the cables to the gate, garage, cistern and wallbox, those to the shed, those along the path
	if circles != 1+1+5+5+2+2+1+1+1+1+3+3+1+2+3+3+2+1 {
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
		{p2{13_000, 12_000}, "A 13.60 · B 5.00", "AB"}, // the other place cannot see A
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

// Two tapes fit two places. Whoever holds them must not be able to end up at the wrong one.
func TestTapesLeadToOnePlace(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	for name, outline := range map[string]ring{
		"rectangle": rectangle(0, 0, 10_000, 8000),
		"angle":     {{0, 0}, {12_000, 0}, {12_000, 5000}, {6000, 5000}, {6000, 11_000}, {0, 11_000}},
	} {
		house := plane.Polygon(outline)
		corners, none := m.corners(house), 0
		where := map[string]p2{}
		for _, c := range corners {
			where[c.name] = c.at
		}
		for x := -14_750.0; x < 27_000; x += 500 {
			for y := -14_750.0; y < 27_000; y += 500 {
				at := p2{x, y}
				if house.Areas()[0].Contains(at) {
					continue
				}
				text := m.taped(at, corners, house.Areas(), map[string]bool{})
				if text == "–" {
					none++
				}
				if text == "–" || strings.Contains(text, "out") {
					continue
				}
				var from []p2
				var tape []float64
				for part := range strings.SplitSeq(text, " · ") {
					corner, length, _ := strings.Cut(part, " ")
					metres, err := strconv.ParseFloat(length, 64)
					if err != nil {
						t.Fatal(text)
					}
					from, tape = append(from, where[corner]), append(tape, metres*1000)
				}
				// both places by the law of cosines
				base := plane.Dist(from[0], from[1])
				u := plane.Unit(from[0], from[1])
				along := (tape[0]*tape[0] - tape[1]*tape[1] + base*base) / (2 * base)
				away := math.Sqrt(max(0, tape[0]*tape[0]-along*along))
				fitting := 0
				for _, side := range []float64{away, -away} {
					place := from[0].Add(along, u).Add(side, plane.Left(u))
					reached := true
					for i, corner := range from {
						inside, _ := line{place, corner.Add(1, plane.Unit(corner, place))}.Split(house.Areas())
						reached = reached && len(inside) == 0 && math.Abs(plane.Dist(place, corner)-tape[i]) < 300
					}
					if !reached {
						continue
					}
					fitting++
					if d := plane.Dist(place, at); d > 100 {
						t.Errorf("%s: %s also leads to %.0f, meant is %v", name, text, place, at)
					}
				}
				if fitting != 1 {
					t.Errorf("%s: %s fits %d places", name, text, fitting)
				}
			}
		}
		t.Logf("%s: %d places without tapes", name, none)
	}
}

func TestAssumedDepthIsMarked(t *testing.T) {
	assume := func(g *geometry.Geometry) {
		for _, s := range g.Systems {
			for _, x := range s.Segments {
				for _, ground := range x.Ground {
					if ground != nil && ground.Depth != nil {
						ground.DepthProvenance = "assumed"
					}
				}
			}
		}
		for _, x := range g.Site.Trenches {
			for _, ground := range x.Ground {
				ground.DepthProvenance = "assumed"
			}
		}
	}
	power := gardenSheet(t, "outdoor", "", "outdoor-power", assume)
	missing(t, "plan", writtenOn(power.Drawing), "E1: ~75", "E3: ~62")
	water := gardenSheet(t, "outdoor", "", "outdoor-water", assume)
	missing(t, "crossings", writtenOn(water.Paper), "~71", "~60")
	trench := gardenSheet(t, "outdoor", "", "outdoor-trenches", assume)
	missing(t, "dimensions in the trench", values(dimensions(trench, "P-DIMS")), "~75", "~45", "30", "25")
	if !slices.ContainsFunc(writtenOn(trench.Drawing), func(s string) bool { return strings.HasPrefix(s, "~75 ±") }) {
		t.Error("a line in the trench looks measured")
	}
}

// A line that comes out of the wall just beside the section must not be missing there.
func TestSectionBesideTheWallShowsLines(t *testing.T) {
	g := load(t, "detached-house")
	for _, x := range []float64{10_800, 11_200} {
		m := modelOf(t, g, "en", 0)
		s := sheets(t, m, Request{Types: []string{"section"}, Show: Plot, Section: &[2][2]float64{{x, -3000}, {x, 12_000}}})[0]
		found := map[string]bool{}
		for _, item := range s.Drawing.Items {
			found[item.Look().ID] = true
		}
		for _, id := range []string{"g-power-gate", "g-irrigation-main"} {
			if !found[id] {
				t.Errorf("the section at %.0f does not show %s", x, id)
			}
		}
	}
}

// A gutter is a part of the house: the elevation along the eaves shows it, the site plan even without the plot, and a
// floor plan the downpipe it cuts.
func TestGuttersInTheDrawings(t *testing.T) {
	t.Parallel()
	has := func(kind, name, layer, id string) bool {
		return slices.ContainsFunc(gardenSheet(t, kind, House, name, nil).Drawing.Flat(), func(x Item) bool {
			return x.Look().ID == id && x.Look().Layer == layer
		})
	}
	facade := func(without string) int {
		return onLayers(gardenSheet(t, "elevation", House, "elevation-south-east", func(g *geometry.Geometry) {
			for _, s := range g.Systems {
				s.Segments = slices.DeleteFunc(s.Segments, func(x *geometry.Segment) bool { return x.ID == without })
			}
		}).Drawing, "A-FACADE")
	}
	all := facade("")
	if facade("g-gutter-south") >= all || facade("g-downpipe-south") >= all {
		t.Error("the elevation does not show the gutter and the downpipe in front")
	}
	if facade("g-gutter-north") != all {
		t.Error("the elevation shows the gutter behind the house")
	}
	if !has("site", "site", "A-GUTTER", "g-gutter-north") {
		t.Error("no gutter in the site plan")
	}
	if !has("plan", "plan-ground", "A-DOWNPIPE", "g-downpipe-south") {
		t.Error("no downpipe in the floor plan")
	}
}

// Parking spaces say how many they are, furniture without a name says nothing and parked cars are not on the plan.
func TestCampusOnTheSitePlan(t *testing.T) {
	g := load(t, "office")
	all := sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"site"}})
	texts := writtenOn(all[0].Drawing)
	count := map[string]int{}
	for _, x := range texts {
		count[x]++
	}
	for text, want := range map[string]int{"Charging": 1, "Spaces: 8": 1, "Table": 0, "Vehicle": 0, "Bicycle stand": 1, "Shade sail": 1} {
		if count[text] != want {
			t.Errorf("%q stands %d times on the plan, want %d", text, count[text], want)
		}
	}
	for _, x := range all[0].Drawing.Items {
		if x.Look().ID == "e-car-1" {
			t.Fatalf("%s is on the plan", x.Look().ID)
		}
	}
}
