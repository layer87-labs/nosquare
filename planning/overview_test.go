package planning_test

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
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
	type text struct {
		Name  string `json:"name"`
		Power string `json:"power"`
		Share string `json:"share"`
		Lost  string `json:"lost"`
	}
	type situation struct {
		Name string             `json:"name"`
		Sun  *planning.Sunshine `json:"sun"`
		Want *planning.Overview `json:"want"`
		Text map[string][]text  `json:"text"` // what is shown of the sides, by language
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
	// sums that end in a half, which is no exact number for a computer, and shares and losses close to nothing
	halves := changed(func(all []*geometry.SolarField) []*geometry.SolarField {
		for i, watts := range []float64{6100, 1650, 4350, 3650, 1450, 2350, 350, 100} {
			power := watts / float64(len(all[i].Panels))
			all[i].Power = &power
		}
		return all
	})
	var little planning.Sunshine
	for i, lost := range []float64{0.145, 0.285, 0.005, 0.0099, 0.0004, 0, 0.01, 0.015} {
		little.Fields = append(little.Fields, planning.FieldSun{ID: r.Geometry.Solar[i].ID, Lost: lost})
	}
	some := changed(func(all []*geometry.SolarField) []*geometry.SolarField {
		first, second := all[0], *all[0]
		second.ID, second.Power = "e-solar-second", nil
		second.Panels, first.Panels = first.Panels[:5], first.Panels[5:]
		return append(all, &second)
	})
	cases := []situation{
		{Name: "eight sides", Sun: &sun, G: r.Geometry},
		{Name: "no shade worked out", G: r.Geometry},
		{Name: "two fields on one side, one is there already, one without power", Sun: &sun, G: split},
		{Name: "north not known", G: blind},
		{Name: "halves and next to nothing", Sun: &little, G: halves},
		{Name: "one side with a power for some of its panels only", Sun: &sun, G: some},
	}
	for i := range cases {
		c := &cases[i]
		c.Want = planning.List(b, c.G, "en").Overview
		c.Want.Shade(c.G, c.Sun)
		c.Text = map[string][]text{}
		for _, lang := range []string{"en", "de"} {
			o := planning.List(b, c.G, lang).Overview
			o.Shade(c.G, c.Sun)
			for _, s := range o.Sides {
				x := text{Name: s.Name, Power: s.PowerText(lang)}
				if s.Share != nil {
					x.Share = planning.Percent(lang, *s.Share) + " %"
				}
				if s.Lost != nil {
					x.Lost = planning.Percent(lang, *s.Lost) + " %"
				}
				c.Text[lang] = append(c.Text[lang], x)
			}
		}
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
	names := map[string]bool{}
	for _, x := range cases[3].Text["en"] {
		if names[x.Name] || strings.Contains(x.Name, "south") {
			t.Errorf("two sides are called the same, or by their id: %q", x.Name)
		}
		names[x.Name] = true
	}
	if x := cases[4].Text["en"][0]; x.Power != "6.1 kWp" || x.Share != "31 %" || x.Lost != "15 %" {
		t.Errorf("a half is rounded up: %+v", x)
	}
	if i := slices.IndexFunc(cases[4].Text["en"], func(x text) bool { return x.Power == "1.7 kWp" && x.Lost == "29 %" }); i < 0 {
		t.Errorf("1.65 kWp are 1.7: %+v", cases[4].Text["en"])
	}
	if x := cases[4].Text["en"]; !slices.ContainsFunc(x, func(x text) bool { return x.Power == "1.5 kWp" && x.Lost == "less than 1 %" }) {
		t.Errorf("a little shade is not none: %+v", x)
	}
	if x := cases[5].Text["en"]; !slices.ContainsFunc(x, func(x text) bool { return strings.HasSuffix(x.Power, "for 10 of 15") }) {
		t.Errorf("a power that covers only some panels does not say so: %+v", x)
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

// A number for people is rounded as by hand, whatever the computer has for a half.
func TestNumberRoundsHalvesUp(t *testing.T) {
	for n := range 20000 {
		want := (n + 50) / 100 // tenths out of thousandths
		if got := planning.Number("en", float64(n)/1000, 1); got != fmt.Sprintf("%d.%d", want/10, want%10) {
			t.Fatalf("%d thousandths are %s", n, got)
		}
	}
	if got := planning.Number("de", 10960, 0) + " " + planning.Number("de", 4.35, 1) + " " + planning.Number("de", 14, -1) + " " + planning.Number("de", 7.125, -1); got != "10960 4,4 14 7,125" {
		t.Error(got)
	}
}
