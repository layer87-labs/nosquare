package geometry_test

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

// The gable is at x = -600 and the first rafter at x = -260 with 80 mm of width; viewer/tests/rafters.test.ts wants the
// same numbers.
func TestRaftersBelowPanels(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	under := geometry.RaftersUnder(r.Geometry, "e-solar-1")
	if under == nil || !under.Recorded || under.Along != 0 || len(under.Under) != 14 {
		t.Fatalf("%+v", under)
	}
	for i, x := range under.Under {
		if x.Element != "e-rafters-south" || x.Basis != observation.Plan || x.State != building.Existing {
			t.Errorf("rafter %d: %+v", i, x)
		}
		near(t, "place of the rafter from the left edge of the roof", x.At, 790+750*float64(i), 1)
		near(t, "its width", x.Width, 80, 0.5)
	}
	rows := under.Rows()
	if len(rows) != 1 || len(rows[0].Numbers) != 14 {
		t.Fatalf("rows: %+v", rows)
	}
	steps := rows[0].Steps
	if len(steps) != 15 {
		t.Fatalf("%d steps", len(steps))
	}
	sum := 0.0
	for _, s := range steps {
		sum += s.Length
	}
	near(t, "from the first to the last rafter and to both edges of the panels", sum, under.High[0]-under.Low[0], 0.5)
	near(t, "from the edge of the panels to the first rafter", steps[0].Length, 790-under.Low[0], 1)
	if len(under.Openings) != 1 || under.Openings[0].Element != "e-window-child-1" {
		t.Errorf("roof windows: %+v", under.Openings)
	}
	if geometry.RaftersUnder(r.Geometry, "e-none") != nil {
		t.Error("rafters below a field that is not there")
	}
}

func TestOnlyRecordedRaftersAreNamed(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	without := func(ids ...string) *geometry.Rafters {
		g := *r.Geometry
		g.Elements = slices.DeleteFunc(slices.Clone(g.Elements), func(e *geometry.Element) bool { return slices.Contains(ids, e.ID) })
		return geometry.RaftersUnder(&g, "e-solar-1")
	}
	if x := without("e-rafters-south"); x == nil || x.Recorded || len(x.Under) != 0 {
		t.Errorf("rafters of the other side count for this one, or some are made up: %+v", x)
	}
	if x := without("e-rafters-north", "e-collar-ties"); len(x.Under) != 14 {
		t.Errorf("%d rafters", len(x.Under))
	}
}
