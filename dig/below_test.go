package dig

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

var square = []geometry.Point3{{0, 0, 0}, {4000, 0, 0}, {4000, 4000, 0}, {0, 4000, 0}}

func TestReasonsHaveAGermanText(t *testing.T) {
	for _, text := range []string{Notice, noDepth, noDepths, unevenWay, fromDevice, noSurface, noGround, noGrounds, otherPlace, noPlace, partPlace, foundLine, foundNear, loosePlace, besideIt} {
		if !i18n.Has(text) {
			t.Errorf("no German text for %q", text)
		}
	}
}

func at(point string, depth float64) *geometry.Ground {
	return &geometry.Ground{Point: point, Depth: &depth, DepthSigma: new(10.0), DepthProvenance: observation.Survey, Sigma: 20}
}

func with(line []geometry.Point3, ground ...*geometry.Ground) *geometry.Geometry {
	return &geometry.Geometry{Systems: []*geometry.System{{ID: "sys", Segments: []*geometry.Segment{{ID: "g-1", Type: "elec:cable", State: building.Existing, Polyline: line, Ground: ground}}}}}
}

func one(t *testing.T, g *geometry.Geometry) Below {
	t.Helper()
	all := Under(g, square, Surface{ID: "e-new"})
	if len(all) != 1 {
		t.Fatalf("%+v", all)
	}
	return all[0]
}

func reasons(x Below) (all []string) {
	for _, s := range x.Points {
		all = append(all, s.Unknown)
	}
	return all
}

func TestALineOutOfTheHouseHasAReason(t *testing.T) {
	x := one(t, with([]geometry.Point3{{2000, -2000, 0}, {2000, 2000, 0}}, nil, at("p-1", 600)))
	if len(x.Points) != 2 || x.Points[0].At != "p-1" || *x.Points[0].Depth != 600 || x.Points[1].Unknown != fromDevice {
		t.Errorf("%+v", x)
	}
}

// Both ends are known, and still nobody knows how deep it lies behind the wall between them.
func TestAStepBetweenTwoKnownPointsIsSaid(t *testing.T) {
	p := at("p-1", 600)
	p.StepAfter = true
	x := one(t, with([]geometry.Point3{{1000, 1000, 0}, {3000, 1000, 0}}, p, at("p-2", 600)))
	if !slices.Contains(reasons(x), unevenWay) || x.Layers != Unsaid {
		t.Errorf("%+v", x)
	}
}

// A line of many points is cut to those that lie highest, and the number of the others is there.
func TestALineOfManyPointsKeepsTheHighest(t *testing.T) {
	var line []geometry.Point3
	var ground []*geometry.Ground
	for i := range 40 {
		line, ground = append(line, geometry.Point3{100 * float64(i), 1000, 0}), append(ground, at("p", 1000-10*float64(i)))
	}
	x := one(t, with(line, ground...))
	if len(x.Points) != mostSpots || x.More != 40-mostSpots || *x.Points[0].Depth != 610 {
		t.Errorf("%d points, %d more, first %+v", len(x.Points), x.More, x.Points[0])
	}
}

func TestADeviceCountsToItsEdge(t *testing.T) {
	g := &geometry.Geometry{Systems: []*geometry.System{{ID: "sys", Nodes: []*geometry.Node{{ID: "n-1", Type: "plumb:inspection_chamber", State: building.Existing, Position: geometry.Point3{4300, 2000, -500}, Size: [3]float64{600, 600, 1000}, Ground: at("p-1", 0)}}}}}
	if x := one(t, g); x.Kind != Device || len(x.Points) != 1 {
		t.Errorf("%+v", x)
	}
	g.Systems[0].Nodes[0].Position[0] = 5000
	if all := Under(g, square, Surface{}); len(all) != 0 {
		t.Errorf("60 cm beside: %+v", all)
	}
	g.Systems[0].Nodes[0].State = building.Removed
	g.Systems[0].Nodes[0].Position[0] = 2000
	if all := Under(g, square, Surface{}); len(all) != 0 {
		t.Errorf("it is gone: %+v", all)
	}
}

func TestAPlaceThatIsNotSettledClearsNothing(t *testing.T) {
	g := with([]geometry.Point3{{1000, 1000, 0}, {3000, 1000, 0}}, at("p-1", 600), at("p-2", 600))
	g.Points = []*geometry.Point{{ID: "p-1"}, {ID: "p-2", Determined: true}}
	if x := one(t, g); !slices.Contains(x.Unknown, loosePlace) {
		t.Errorf("%+v", x)
	}
}

// layered is the square with a flat new surface at 0 and layers.
func layered(thickness, sigma float64) Surface {
	return Surface{ID: "e-new", Level: &plane.Plane{}, Thickness: &geometry.Quantity{Value: &thickness, Sigma: &sigma}}
}

// below puts a cable with two known ends below the square, its place off by sigma and x mm to the right of its left edge.
func below(x, sigma, depth float64) *geometry.Geometry {
	end := func(id string) *geometry.Ground {
		g := at(id, depth)
		g.Sigma = sigma
		g.Planned = &geometry.PlannedGround{Area: "e-new", Depth: &depth, DepthSigma: new(10.0), DepthProvenance: observation.Survey}
		return g
	}
	g := with([]geometry.Point3{{x, -1000, 0}, {x, 5000, 0}}, end("p-1"), end("p-2"))
	for _, p := range []string{"p-1", "p-2"} {
		g.Points = append(g.Points, &geometry.Point{ID: p, Determined: true})
	}
	return g
}

func TestANoNeedsCertainty(t *testing.T) {
	verdict := func(g *geometry.Geometry, on Surface) string {
		t.Helper()
		all := Under(g, square, on)
		if len(all) != 1 {
			t.Fatalf("%+v", all)
		}
		return all[0].Layers
	}
	g := below(2000, 20, 600)
	if got := verdict(g, layered(450, 20)); got != No {
		t.Error("150 mm deeper than the layers:", got)
	}
	if got := verdict(g, layered(450, 100)); got != Unsaid {
		t.Error("the thickness is only roughly known:", got)
	}
	g.Points[0].Determined = false
	if got := verdict(g, layered(450, 20)); got != Unsaid {
		t.Error("its place is not settled:", got)
	}
	g.Points[0].Determined = true
	two := layered(450, 20)
	two.Two = map[string]bool{"p-2": true}
	if got := verdict(g, two); got != Unsaid {
		t.Error("it has a second possible place:", got)
	}
}

// What lies beside the outline is listed up to twice the uncertainty of its place.
func TestBesideTheOutlineCountsTwiceTheUncertainty(t *testing.T) {
	for away, want := range map[float64]int{50: 1, 150: 1, 199: 1, 201: 0} {
		all := Under(below(-away, 100, 600), square, layered(450, 20))
		if len(all) != want || want > 0 && (all[0].Layers != Unsaid || all[0].Beside == nil) {
			t.Errorf("%v mm beside: %+v", away, all)
		}
	}
}

func TestAPointWithTwoPlacesNamesFoundLinesAndTrenches(t *testing.T) {
	spots := func(ids ...string) (line []geometry.Point3, ground []*geometry.Ground) {
		for i, id := range ids {
			line, ground = append(line, geometry.Point3{20000, 1000 * float64(i), 0}), append(ground, at(id, 600))
		}
		return line, ground
	}
	g := &geometry.Geometry{Site: &geometry.Site{}}
	line, ground := spots("p-1", "p-2")
	other, sure := spots("p-3")
	g.Site.Found = []geometry.FoundLine{{ID: "found-1", Kind: "cable", Spots: line, Ground: ground}, {ID: "found-2", Kind: "pipe", Spots: other, Ground: sure}}
	g.Site.Trenches = []*geometry.Trench{{SiteItem: geometry.SiteItem{ID: "e-ditch", State: building.Existing}, Line: line, Ground: ground}, {SiteItem: geometry.SiteItem{ID: "e-gone", State: building.Removed}, Line: line, Ground: ground}}
	answer := At(g, Place{}, Within, nil)
	answer.Beside(g, map[string]bool{"p-2": true})
	if x := answer.Elsewhere; len(x) != 2 || x[0].ID != "found-1" || x[0].Kind != Found || x[1].ID != "e-ditch" || len(x[0].Missing) != 1 || x[0].Missing[0].ID != "p-2" {
		t.Errorf("%+v", x)
	}
	near := At(g, Place{At: plane.P2{20000, 0}}, Within, nil)
	near.Beside(g, map[string]bool{"p-2": true})
	if slices.ContainsFunc(near.Elsewhere, func(x geometry.Unplaced) bool { return x.ID == "found-1" }) {
		t.Error("it is listed here already")
	}
}

// Straight down between two known points: both depths count, and a single spot is listed once.
func TestALineStraightDownHasBothDepths(t *testing.T) {
	x := one(t, with([]geometry.Point3{{2000, 2000, -100}, {2000, 2000, -900}}, at("p-1", 900), at("p-2", 100)))
	if len(x.Points) != 2 || *x.Points[0].Depth != 900 || *x.Points[1].Depth != 100 {
		t.Errorf("%+v", x)
	}
	g := &geometry.Geometry{Site: &geometry.Site{Found: []geometry.FoundLine{{ID: "found-1", Kind: "cable", Spots: []geometry.Point3{{2000, 2000, 0}}, Ground: []*geometry.Ground{at("p-1", 600)}}}}}
	if x := one(t, g); len(x.Points) != 1 {
		t.Errorf("%+v", x)
	}
}
