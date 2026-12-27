package dig

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
)

var square = []geometry.Point3{{0, 0, 0}, {4000, 0, 0}, {4000, 4000, 0}, {0, 4000, 0}}

func TestReasonsHaveAGermanText(t *testing.T) {
	for _, text := range []string{Notice, noDepth, noDepths, unevenWay, fromDevice, noSurface, noGround, noGrounds, noPlace, partPlace, foundLine, foundNear, loosePlace, besideIt} {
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
