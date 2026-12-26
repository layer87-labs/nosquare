package planning_test

import (
	"bytes"
	"flag"
	"os"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/planning"
)

var update = flag.Bool("update", false, "write the files that the viewer has to agree with")

// overviewFile has roofs with panels and what they add up to; viewer/tests/panels.test.ts reads it too.
const overviewFile = "testdata/panels-overview.json"

func TestAllPanelsAtAGlance(t *testing.T) {
	b, r := houses.TwoWings(t).Derive()
	var sun planning.Sunshine
	for i, f := range r.Geometry.Solar {
		sun.Fields = append(sun.Fields, planning.FieldSun{ID: f.ID, Lost: float64(i) / 50})
	}
	type situation struct {
		Name string             `json:"name"`
		Sun  *planning.Sunshine `json:"sun"`
		Want *planning.Overview `json:"want"`
		G    *geometry.Geometry `json:"-"`
		In   map[string]any     `json:"geometry"`
	}
	changed := func(change func(all []*geometry.SolarField) []*geometry.SolarField) *geometry.Geometry {
		g := *r.Geometry
		g.Solar = make([]*geometry.SolarField, len(r.Geometry.Solar))
		for i, f := range r.Geometry.Solar {
			copied := *f
			g.Solar[i] = &copied
		}
		g.Solar = change(g.Solar)
		return &g
	}
	split := changed(func(all []*geometry.SolarField) []*geometry.SolarField {
		// the panels of the south side in two fields, one of them there already and without a yield; another side without power
		first, second := all[0], *all[0]
		second.ID, second.State, second.Yield = "e-solar-second", building.Existing, nil
		second.Panels, first.Panels = first.Panels[:5], first.Panels[5:]
		all[1].Power = nil
		all[2].State = building.Removed
		return append(all, &second)
	})
	blind := changed(func(all []*geometry.SolarField) []*geometry.SolarField { return all })
	blind.Building.North = nil
	cases := []situation{
		{Name: "eight sides", Sun: &sun, G: r.Geometry},
		{Name: "no shade worked out", G: r.Geometry},
		{Name: "two fields on one side, one is there already, one without power", Sun: &sun, G: split},
		{Name: "north not known", G: blind},
	}
	for i := range cases {
		c := &cases[i]
		c.Want = planning.List(b, c.G, "en").Overview
		c.Want.Shade(c.G, c.Sun)
		c.In = map[string]any{"roofs": c.G.Roofs, "solar": c.G.Solar, "north_deg": c.G.Building.North}
	}
	o := cases[0].Want
	if o.Panels != 42 || len(o.Sides) != 8 || o.Built != 0 || o.WithoutPower != 0 || o.Yearly == nil || o.WithoutYearly != 14 {
		t.Errorf("%+v", o)
	}
	if s := o.Sides[0]; s.Roof != "e-roof-main" || s.Faces != "faces south" || s.Panels != 15 || s.Share == nil || s.Lost == nil {
		t.Errorf("the largest side is not first: %+v", s)
	}
	panels, power, shares := 0, 0.0, 0.0
	for _, s := range o.Sides {
		panels, power, shares = panels+s.Panels, power+*s.Kilowatts, shares+*s.Share
	}
	if panels != o.Panels || power-*o.Kilowatts > 0.001 || shares < 0.99 || shares > 1.01 {
		t.Errorf("the sides do not add up: %d panels, %v kWp, shares %v", panels, power, shares)
	}
	if o = cases[1].Want; o.Sides[0].Lost != nil {
		t.Error("shade that nobody has worked out")
	}
	o = cases[2].Want
	i := slices.IndexFunc(o.Sides, func(s planning.PanelSide) bool { return len(s.Fields) == 2 })
	if i < 0 || o.Sides[i].Panels != 15 || o.Sides[i].WithoutYearly != 5 || o.Sides[i].Lost != nil || o.Built != 5 || o.WithoutPower == 0 || o.Sides[i].Share != nil || len(o.Sides) != 7 {
		t.Errorf("two fields on one side: %+v", o)
	}
	if cases[3].Want.Sides[0].Faces != "" {
		t.Error("a direction although nobody knows where north is")
	}

	got, err := canon.JSON(cases)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(overviewFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want, err := os.ReadFile(overviewFile); err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is not what was found (%v); go test ./planning -run TestAllPanelsAtAGlance -update writes it", overviewFile, err)
	}
}
