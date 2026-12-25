package heat

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// Insulation that is built and still planned counts twice, and nobody but a person knows whether it is the same work. A layer
// that is thinner, on the other side or not in the U-value is no reason to ask.
func TestAMeasureThatMayBeBuilt(t *testing.T) {
	house := func() *houses.House {
		h := cellarHouse(t, wool+","+concrete, "")
		h.Add(thick("o-c-1", "r-west/floor/slab", 120), thick("o-b-1", "r-west/floor/wool", 100))
		return h
	}
	entered := func(b *building.Building) {
		b.Heat.Values = []building.UValue{{Objects: []string{"r-west/floor"}, U: 0.4}}
	}
	unnamed := func(b *building.Building) { b.Heat.Materials = nil }
	between := insulation(FloorOnTop, 100, 0.04, "r-west/floor")
	between.Rafters = &building.Rafters{Share: 0.15, Conductivity: 0.13}
	for name, x := range map[string]struct {
		warm    string
		measure building.Measure
		more    func(*building.Building)
		object  string
		thicker bool // only said right after a change that built it
	}{
		"as thick":                      {"r-west", insulation(FloorOnTop, 100, 0.04, "r-west/floor"), nil, "r-west/floor", false},
		"thicker than planned":          {"r-west", insulation(FloorOnTop, 80, 0.04, "r-west/floor"), nil, "r-west/floor", true},
		"no conductivity yet":           {"r-west", insulation(FloorOnTop, 100, 0.04, "r-west/floor"), unnamed, "r-west/floor", false},
		"recorded in the room above":    {"r-cellar", insulation(TopCeiling, 100, 0.04, "r-cellar/ceiling"), nil, "r-cellar/ceiling", false},
		"a little thinner":              {"r-west", insulation(FloorOnTop, 110, 0.04, "r-west/floor"), nil, "r-west/floor", false},
		"thinner":                       {"r-west", insulation(FloorOnTop, 120, 0.04, "r-west/floor"), nil, "", false},
		"below the slab":                {"r-west", insulation(CellarCeiling, 100, 0.04, "r-west/floor"), nil, "", false},
		"in the room below":             {"r-cellar", insulation(CeilingBelow, 100, 0.04, "r-cellar/ceiling"), nil, "", false},
		"a U-value somebody has given":  {"r-west", insulation(FloorOnTop, 100, 0.04, "r-west/floor"), entered, "", false},
		"between beams that are not in": {"r-west", between, nil, "", false},
	} {
		b, r := house().Derive()
		b.Heat = all(r.Geometry, func(id string) bool { return id == x.warm })
		b.Heat.Temperatures = &building.Temperatures{Inside: degree(20), Unheated: degree(10), Outside: degree(-10)}
		b.Heat.Materials = []building.Conductivity{{Material: "mineral wool", Conductivity: 0.04}, {Material: "concrete", Conductivity: 2}}
		b.Heat.Measures = []building.Measure{x.measure}
		if x.more != nil {
			x.more(b)
		}
		e := skin(t, b, r.Geometry)
		got := e.Plan.Measures[0].Twice
		if x.object == "" {
			if len(got) != 0 || len(e.Again(nil)) != 0 {
				t.Errorf("%s: %+v %+v", name, got, e.Again(nil))
			}
			continue
		}
		if x.thicker {
			if len(got) != 0 {
				t.Errorf("%s: it may have been there for ever: %+v", name, got)
			}
			got = e.Again(nil)
		}
		if len(got) != 1 || !slices.Equal(got[0].Objects, []string{x.object}) || got[0].Measure != "measure-1" || !strings.Contains(got[0].Text, "Mineral wool, 10 cm, is built there already.") {
			t.Errorf("%s: %+v", name, got)
			continue
		}
		built := Insulated(b, r.Geometry)
		if again := e.Again(built); len(again) != 0 {
			t.Errorf("%s: new, although it was there before: %+v", name, again)
		}
		if again := e.Again(nil); len(again) != 1 {
			t.Errorf("%s: not new: %+v", name, again)
		}
	}
}
