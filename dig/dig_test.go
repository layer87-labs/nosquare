package dig_test

import (
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

func depth(v float64) *float64 { return &v }

// A line along the x axis, 750 mm deep at its start and 450 mm at its end, 3 m long.
func garden(change func(*geometry.Segment)) *geometry.Geometry {
	s := &geometry.Segment{
		ID: "g-1", Type: "elec:cable", State: building.Existing,
		Polyline: []geometry.Point3{{0, 0, -750}, {3000, 0, -450}},
		Ground: []*geometry.Ground{
			{Point: "p-a", Depth: depth(750), DepthSigma: depth(30), DepthProvenance: observation.Survey, Sigma: 40},
			{Point: "p-b", Depth: depth(450), DepthSigma: depth(50), DepthProvenance: observation.Survey, Sigma: 30},
		},
	}
	if change != nil {
		change(s)
	}
	return &geometry.Geometry{
		Points:  []*geometry.Point{{ID: "p-a", Determined: true}, {ID: "p-b", Determined: true}, {ID: "p-c"}},
		Systems: []*geometry.System{{ID: "sys", Segments: []*geometry.Segment{s}}},
	}
}

func place(x, y float64) dig.Place {
	return dig.Place{At: geometry.Point2{x, y}, Sigma: 30, Certain: true}
}

func only(t *testing.T, a dig.Answer) dig.Buried {
	t.Helper()
	if len(a.Found) != 1 {
		t.Fatalf("found %+v, want one", a.Found)
	}
	return a.Found[0]
}

func TestDepthBetweenTwoPoints(t *testing.T) {
	b := only(t, dig.At(garden(nil), place(1000, 500), 1000, nil))
	if b.Distance != 500 || *b.Depth != 650 || *b.DepthSigma != 50 || b.Sigma != 50 || b.DepthSource != observation.Survey || !b.Certain {
		t.Errorf("%+v", b)
	}
}

// What nobody measured must not look measured.
func TestWhatIsNotKnownIsSaid(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*geometry.Segment)
		right  func(dig.Buried) bool
	}{
		"unknown at one end": {func(s *geometry.Segment) { s.Ground[1].Depth = nil }, func(b dig.Buried) bool { return b.Depth == nil }},
		"assumed at one end": {func(s *geometry.Segment) { s.Ground[1].DepthProvenance = observation.Assumed },
			func(b dig.Buried) bool { return b.DepthSource == observation.Assumed }},
		"place not certain": {func(s *geometry.Segment) { s.Ground[1].Point = "p-c" }, func(b dig.Buried) bool { return !b.Certain }},
		"planned":           {func(s *geometry.Segment) { s.State = building.Planned }, func(b dig.Buried) bool { return b.State == building.Planned }},
	} {
		if b := only(t, dig.At(garden(c.change), place(1000, 500), 1000, nil)); !c.right(b) {
			t.Errorf("%s: %+v", name, b)
		}
	}
}

func TestUncertaintyWidensTheCircle(t *testing.T) {
	near, far := 1000+2*math.Hypot(40, 30)-1, 1000+2*math.Hypot(40, 30)+1
	if len(dig.At(garden(nil), place(1000, near), 1000, nil).Found) != 1 || len(dig.At(garden(nil), place(1000, far), 1000, nil).Found) != 0 {
		t.Error("a line is listed when it may lie within the distance, and no further")
	}
}

func TestWhatIsLeftOut(t *testing.T) {
	removed := garden(func(s *geometry.Segment) { s.State = building.Removed })
	inside := garden(func(s *geometry.Segment) { s.Ground = []*geometry.Ground{nil, nil} })
	for name, g := range map[string]*geometry.Geometry{"removed": removed, "inside the house": inside} {
		if a := dig.At(g, place(1000, 0), 1000, nil); len(a.Found) != 0 {
			t.Errorf("%s: %+v", name, a.Found)
		}
	}
	house := []plane.Ring{{{0, 0}, {4000, 0}, {4000, 4000}, {0, 4000}}}
	if !dig.At(inside, place(1000, 1000), 1000, house).House {
		t.Error("it does not say that the place is in the house")
	}
}

func TestTrenchAndDevice(t *testing.T) {
	g := garden(nil)
	line := g.Systems[0].Segments[0]
	trench := &geometry.Trench{Line: line.Polyline, Ground: line.Ground, Segments: []string{"g-1"}}
	trench.ID, trench.State = "e-trench", building.Existing
	g.Site = &geometry.Site{Trenches: []*geometry.Trench{trench}}
	if b := only(t, dig.At(g, place(1000, 0), 1000, nil)); b.Kind != dig.Line {
		t.Errorf("the trench of a listed line: %+v", b)
	}
	g.Systems = nil
	if b := only(t, dig.At(g, place(1000, 0), 1000, nil)); b.Kind != dig.Trench || *b.Depth != 650 {
		t.Errorf("a trench alone: %+v", b)
	}
	tap := &geometry.Node{ID: "n-tap", State: building.Existing, Position: geometry.Point3{5000, 0, 0}, Size: [3]float64{200, 200, 30}, Ground: &geometry.Ground{Point: "p-a"}}
	lamp := &geometry.Node{ID: "n-lamp", State: building.Existing, Position: geometry.Point3{5000, 0, 900}, Size: [3]float64{200, 200, 800}, MountingHeight: 900, Ground: &geometry.Ground{Point: "p-a"}}
	g.Systems = []*geometry.System{{ID: "sys", Nodes: []*geometry.Node{tap, lamp}}}
	if b := only(t, dig.At(g, place(5000, 600), 1000, nil)); b.ID != "n-tap" || b.Depth != nil || b.Distance != 458.6 {
		t.Errorf("a device whose depth nobody knows: %+v", b)
	}
}

// The nearest leg lies 1100 mm away for sure; another one at 1150 mm may be off by 800 mm.
func TestAnUncertainLegFurtherAwayCounts(t *testing.T) {
	leg := func(sigma float64, ends ...geometry.Point3) *geometry.Segment {
		g := &geometry.Ground{Point: "p-a", Depth: depth(500), DepthProvenance: observation.Survey, Sigma: sigma}
		return &geometry.Segment{ID: "g-1", State: building.Existing, Polyline: ends, Ground: []*geometry.Ground{g, g}}
	}
	near, vague := leg(5, geometry.Point3{0, 1100}, geometry.Point3{30_000, 1100}), leg(400, geometry.Point3{30_000, -1150}, geometry.Point3{0, -1150})
	both := leg(0)
	both.Polyline, both.Ground = append(near.Polyline, vague.Polyline...), append(near.Ground, vague.Ground...)
	g := garden(nil)
	g.Systems[0].Segments[0] = near
	if a := dig.At(g, place(1500, 0), 1000, nil); len(a.Found) != 0 {
		t.Errorf("1100 mm away for sure: %+v", a.Found)
	}
	g.Systems[0].Segments[0] = both
	if b := only(t, dig.At(g, place(1500, 0), 1000, nil)); b.Distance != 1150 {
		t.Errorf("may lie here: %+v", b)
	}
}

func TestATrenchTellsTheDepthItsLineDoesNot(t *testing.T) {
	g := garden(nil)
	line := g.Systems[0].Segments[0]
	trench := &geometry.Trench{Line: line.Polyline, Ground: line.Ground, Segments: []string{"g-1"}}
	trench.ID, trench.State = "e-trench", building.Existing
	g.Site = &geometry.Site{Trenches: []*geometry.Trench{trench}}
	line.Ground = []*geometry.Ground{{Point: "p-a", Sigma: 30}, {Point: "p-b", Sigma: 30}}
	if a := dig.At(g, place(1000, 0), 1000, nil); len(a.Found) != 2 || a.Found[0].ID != "e-trench" || *a.Found[0].Depth != 650 || a.Found[1].Depth != nil {
		t.Errorf("%+v", a.Found)
	}
}

func TestWhatHasNoPlaceIsAlwaysNamed(t *testing.T) {
	g := garden(nil)
	g.Site = &geometry.Site{Unplaced: []geometry.Unplaced{{ID: "g-lost", Kind: dig.Line}}}
	if a := dig.At(g, place(90_000, 0), 1000, nil); len(a.Found) != 0 || len(a.Unplaced) != 1 || a.Notice == "" {
		t.Errorf("%+v", a)
	}
}

// Two points of it were measured, the way into the house was not.
func TestTheKnownPartOfALineIsListed(t *testing.T) {
	g := garden(nil)
	whole := g.Systems[0].Segments[0]
	g.Systems = nil
	missing := []geometry.MissingPlace{{ID: "p-wall", Kind: "point"}}
	g.Site = &geometry.Site{Unplaced: []geometry.Unplaced{{
		ID: "g-1", Kind: dig.Line, Type: "elec:cable", State: building.Existing, Missing: missing,
		Runs: []geometry.KnownRun{{Line: []geometry.Point3{{9000, 0, 0}}, Ground: whole.Ground[1:]}, {Line: whole.Polyline, Ground: whole.Ground}},
	}}}
	a := dig.At(g, place(1000, 500), 1000, nil)
	if b := only(t, a); !b.Partly || b.ID != "g-1" || b.Kind != dig.Line || b.Distance != 500 || *b.Depth != 650 {
		t.Errorf("%+v", b)
	}
	if len(a.Unplaced) != 1 || len(a.Unplaced[0].Missing) != 1 {
		t.Errorf("the rest of it may lie anywhere: %+v", a.Unplaced)
	}
	if b := only(t, dig.At(g, place(9000, 700), 1000, nil)); b.Distance != 700 || *b.Depth != 450 { // a single point
		t.Errorf("%+v", b)
	}
	if a := dig.At(g, place(6000, 0), 1000, nil); len(a.Found) != 0 || len(a.Unplaced) != 1 { // in the gap
		t.Errorf("%+v", a)
	}
	// the trench tells about the place where the line is not known
	g.Site.Trenches = []*geometry.Trench{{SiteItem: geometry.SiteItem{ID: "e-trench", State: building.Existing}, Line: whole.Polyline, Ground: whole.Ground, Segments: []string{"g-1"}}}
	if a := dig.At(g, place(1000, 500), 1000, nil); len(a.Found) != 2 {
		t.Errorf("%+v", a.Found)
	}
}

// A cable was seen 3 m away. Where it goes from there nobody knows.
func TestAFoundLineNearbyMayPassHere(t *testing.T) {
	g := garden(nil)
	g.Systems = nil
	g.Site = &geometry.Site{Found: []geometry.FoundLine{{ID: "found-1", Kind: "cable", Spots: []geometry.Point3{{3000, 0, 0}}, Ground: []*geometry.Ground{{Point: "p-a", Sigma: 40}}}}}
	a := dig.At(g, place(0, 0), 1000, nil)
	if len(a.Found) != 0 || len(a.Passing) != 1 || a.Passing[0].Distance != 3000 || a.Passing[0].ID != "found-1" {
		t.Errorf("3 m away: %+v %+v", a.Found, a.Passing)
	}
	if a := dig.At(g, place(2500, 0), 1000, nil); len(a.Found) != 1 || len(a.Passing) != 0 {
		t.Errorf("within the distance: %+v %+v", a.Found, a.Passing)
	}
	if a := dig.At(g, place(-9000, 0), 1000, nil); len(a.Passing) != 0 {
		t.Errorf("12 m away: %+v", a.Passing)
	}
}

// Its two spots lie 30 m apart and the way between them 5 m from here; it was seen twice more, elsewhere.
func TestAFoundLineIsNamedOnceByWhereItWasSeen(t *testing.T) {
	g := garden(nil)
	g.Systems = nil
	at := func(id string, spots ...geometry.Point3) geometry.FoundLine {
		f := geometry.FoundLine{ID: id, Kind: "pipe", Spots: spots}
		for range spots {
			f.Ground = append(f.Ground, &geometry.Ground{Point: "p-a", Sigma: 40})
		}
		return f
	}
	g.Site = &geometry.Site{Found: []geometry.FoundLine{at("found-2", geometry.Point3{-15_000, 5000}, geometry.Point3{15_000, 5000}), at("found-2", geometry.Point3{0, 9000}), at("found-1", geometry.Point3{0, 3000})}}
	want := []dig.Seen{{ID: "found-1", Type: "pipe", Distance: 3000}, {ID: "found-2", Type: "pipe", Distance: 9000}}
	if got := dig.At(g, place(0, 0), 1000, nil).Passing; !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	g.Site.Found = g.Site.Found[:1]
	if got := dig.At(g, place(0, 0), 1000, nil).Passing; len(got) != 1 || got[0].Distance != 15811.4 {
		t.Errorf("only the way between comes near: %+v", got)
	}
}

// A wall or bank between two points: only at the points themselves the depth is known.
func TestAStepBetweenTwoPointsHidesTheDepth(t *testing.T) {
	g := garden(func(s *geometry.Segment) { s.Ground[0].StepAfter = true })
	a, b := g.Systems[0].Segments[0].Polyline[0], g.Systems[0].Segments[0].Polyline[1]
	if x := only(t, dig.At(g, place((a[0]+b[0])/2, (a[1]+b[1])/2), 300, nil)); x.Depth != nil || x.DepthSource != "" {
		t.Errorf("%+v", x)
	}
	if x := only(t, dig.At(g, place(a[0], a[1]), 300, nil)); x.Depth == nil {
		t.Errorf("%+v", x)
	}
}

// The depth counts from the ground above the line. Behind a wall that is another height than where somebody stands.
func TestAWallBetweenHereAndTheLineIsSaid(t *testing.T) {
	wall := func(state building.State, foot bool, props map[string]any) *geometry.Barrier {
		b := &geometry.Barrier{SiteItem: geometry.SiteItem{ID: "e-w", Type: geometry.WallType, State: state, Props: props}, Line: []geometry.Point3{{0, 400, 0}, {3000, 400, 0}}}
		if foot {
			b.Foot = []geometry.Point3{{0, 600, 0}, {3000, 600, 0}}
		}
		return b
	}
	for name, c := range map[string]struct {
		wall *geometry.Barrier
		y    float64
		want bool
	}{
		"behind it":             {wall(building.Existing, true, nil), 900, true},
		"on it":                 {wall(building.Existing, true, nil), 500, true},
		"on the same side":      {wall(building.Existing, true, nil), 300, false},
		"above the line":        {wall(building.Existing, true, nil), 0, false},
		"without a foot":        {wall(building.Existing, false, nil), 900, true},
		"on level ground":       {wall(building.Existing, false, map[string]any{"site.level": true}), 900, false},
		"one that is planned":   {wall(building.Planned, true, nil), 900, false},
		"one that was removed":  {wall(building.Removed, true, nil), 900, true},
		"a fence":               {&geometry.Barrier{SiteItem: geometry.SiteItem{Type: "site:fence", State: building.Existing}, Line: []geometry.Point3{{0, 400, 0}, {3000, 400, 0}}}, 900, false},
		"beyond the end of all": {&geometry.Barrier{SiteItem: geometry.SiteItem{Type: geometry.WallType, State: building.Existing}, Line: []geometry.Point3{{2000, 400, 0}, {3000, 400, 0}}}, 900, false},
	} {
		g := garden(nil)
		g.Site = &geometry.Site{Barriers: []*geometry.Barrier{c.wall}}
		if x := only(t, dig.At(g, place(1500, c.y), 1000, nil)); x.Depth == nil || x.BehindStep != c.want {
			t.Errorf("%s: %+v", name, x)
		}
	}
	g := garden(nil)
	g.Site = &geometry.Site{Banks: []*geometry.Bank{{SiteItem: geometry.SiteItem{State: building.Existing}, Top: []geometry.Point3{{0, 400, 0}, {3000, 400, 0}}, Foot: []geometry.Point3{}}}}
	if x := only(t, dig.At(g, place(1500, 900), 1000, nil)); !x.BehindStep {
		t.Error("a bank without a foot")
	}
}
