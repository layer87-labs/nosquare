package geometry_test

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

func TestBattensBelowPanels(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	b := geometry.BattensUnder(r.Geometry, "e-solar-main-south")
	if b == nil || !b.Layers || b.Counter == nil || b.Battens == nil {
		t.Fatalf("%+v", b)
	}
	if b.Counter.Placed != geometry.OnRafters || b.Counter.Basis != observation.Plan || b.Counter.Spacing.Value != nil {
		t.Errorf("counter battens: %+v", b.Counter)
	}
	rafters := geometry.RaftersUnder(r.Geometry, "e-solar-main-south")
	var places []float64
	for _, s := range b.Counter.Strips {
		if !slices.Contains(places, s.At[0]) {
			places = append(places, s.At[0])
		}
	}
	if len(places) != len(rafters.Under) {
		t.Errorf("counter battens at %v, but %d rafters", places, len(rafters.Under))
	}
	for i, x := range rafters.Under {
		near(t, "a counter batten lies on its rafter", places[i], x.At, 0.1)
	}
	// 340 mm are those on the rafters; the 500 mm inside, below the boards of the room, are not meant
	if b.Battens.Layer != "battens" || b.Battens.Placed != geometry.FromLowerEdge || b.Battens.Basis != observation.Assumed {
		t.Errorf("battens: %+v", b.Battens)
	}
	near(t, "spacing of the battens", *b.Battens.Spacing.Value, 340, 0.1)
	if len(b.Battens.Strips) == 0 {
		t.Fatal("no battens")
	}
	for _, s := range b.Battens.Strips {
		steps := (s.At[0] - 25) / 340
		near(t, "place of a batten in whole steps from the lower edge", steps, float64(int(steps+0.5)), 0.01)
		if s.At[0] < rafters.Low[1]-12 || s.At[0] > rafters.High[1]+12 || s.From < rafters.Low[0]-0.2 || s.To > rafters.High[0]+0.2 {
			t.Errorf("a batten beyond the panels: %+v", s)
		}
		if s.From < 7000 && s.To > 4000 && s.At[0] < 1700 {
			t.Errorf("a batten below the gable, where no panel lies: %+v", s)
		}
	}
}

func TestNothingIsMadeUpAboutBattens(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	b := geometry.BattensUnder(r.Geometry, "e-solar-wing-east")
	if !b.Layers || b.Battens == nil || b.Counter == nil {
		t.Fatalf("%+v", b)
	}
	for _, x := range []*geometry.Batten{b.Battens, b.Counter} {
		if x.Thickness.Value == nil || x.Thickness.Provenance != observation.Assumed || x.Width.Value != nil || x.Spacing.Value != nil || x.Placed != "" || x.Strips != nil {
			t.Errorf("%+v", x)
		}
	}
	if b = geometry.BattensUnder(r.Geometry, "e-solar-gable-west"); b == nil || b.Layers || b.Battens != nil || b.Counter != nil {
		t.Errorf("battens of a roof without layers: %+v", b)
	}
	if geometry.BattensUnder(r.Geometry, "e-none") != nil {
		t.Error("battens below a field that is not there")
	}
}

// withLayers is a copy in which every side of a roof has these layers.
func withLayers(g *geometry.Geometry, roof string, layers []geometry.WallLayer) *geometry.Geometry {
	changed := *g
	changed.Roofs = slices.Clone(g.Roofs)
	for i, x := range g.Roofs {
		if x.ID == roof {
			copied := *x
			copied.Planes = slices.Clone(x.Planes)
			for k := range copied.Planes {
				copied.Planes[k].Layers = layers
			}
			changed.Roofs[i] = &copied
		}
	}
	return &changed
}

func TestBattensInARoomAreNotThoseOfTheRoof(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	layers := func(kinds ...string) (battens, counter bool) {
		var layers []geometry.WallLayer
		for _, kind := range kinds {
			layers = append(layers, geometry.WallLayer{ID: kind, Function: kind})
		}
		b := geometry.BattensUnder(withLayers(r.Geometry, "e-roof-main", layers), "e-solar-main-south")
		return b.Battens != nil, b.Counter != nil
	}
	for _, x := range []struct {
		layers           []string
		battens, counter bool
	}{
		{[]string{"boards", "battens", "rafters", "covering"}, false, false},
		{[]string{"boards", "battens", "membrane", "insulation", "covering"}, false, false},
		{[]string{"boards", "battens"}, false, false},
		{[]string{"insulation", "battens", "covering"}, true, false},
		{[]string{"rafters", "sarking", "membrane", "counter_battens", "battens", "covering"}, true, true},
	} {
		if battens, counter := layers(x.layers...); battens != x.battens || counter != x.counter {
			t.Errorf("%v: battens %v, counter battens %v", x.layers, battens, counter)
		}
	}
}

// battensFile has fields of panels with the battens below them; viewer/tests/battens.test.ts reads it too and has to find
// the same.
const battensFile = "testdata/battens-below-panels.json"

func TestTheViewerFindsTheSameBattens(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	_, turned := withRafters(t, member{id: "slight", x0: -260, y0: -480, x1: -57, y1: 4360, width: 80, spacing: 750, to: 10980, source: "survey"}).Derive()
	var layers []geometry.WallLayer
	for _, x := range r.Geometry.Roofs {
		for _, p := range x.Planes {
			if x.ID == "e-roof-main" && p.ID == "south" {
				layers = p.Layers
			}
		}
	}
	// what the others leave of the roof is a sum, and nobody has measured the battens
	rest := slices.Clone(layers)
	for i := range rest {
		rest[i].Remainder = rest[i].Function == "battens"
	}
	type found struct {
		Name     string `json:"name"`
		Field    string `json:"field"`
		Geometry struct {
			Roofs    []*geometry.Roof       `json:"roofs"`
			Solar    []*geometry.SolarField `json:"solar"`
			Elements []*geometry.Element    `json:"elements"`
		} `json:"geometry"`
		Want    *geometry.Battens `json:"want"`
		Counter []geometry.Strip  `json:"counter"`
		Battens []geometry.Strip  `json:"battens"`
	}
	var all []found
	for _, x := range []struct {
		name, field string
		in          *geometry.Geometry
	}{
		{"all measures and a gap at the gable", "e-solar-main-south", r.Geometry},
		{"only an assumed thickness", "e-solar-wing-east", r.Geometry},
		{"no layers", "e-solar-gable-west", r.Geometry},
		{"on rafters that are slightly turned", "e-solar-1", withLayers(turned.Geometry, "e-roof", layers)},
		{"battens that take up the rest of the roof", "e-solar-main-south", withLayers(r.Geometry, "e-roof-main", rest)},
	} {
		c := found{Name: x.name, Field: x.field, Want: geometry.BattensUnder(x.in, x.field)}
		for _, f := range x.in.Solar {
			if f.ID == x.field {
				c.Geometry.Solar = append(c.Geometry.Solar, f)
			}
		}
		for _, y := range x.in.Roofs {
			if y.Type != geometry.RoofWindowType {
				c.Geometry.Roofs = append(c.Geometry.Roofs, y)
			}
		}
		for _, e := range x.in.Elements {
			if e.Type == "core:rafter" {
				c.Geometry.Elements = append(c.Geometry.Elements, e)
			}
		}
		if c.Want.Counter != nil {
			c.Counter = c.Want.Counter.Strips
		}
		if c.Want.Battens != nil {
			c.Battens = c.Want.Battens.Strips
		}
		all = append(all, c)
	}
	if s := all[3].Counter; len(s) == 0 || s[0].At[1]-s[0].At[0] < 50 {
		t.Errorf("counter battens do not follow a turned rafter: %+v", s)
	}
	if b := all[4].Want.Battens; b == nil || b.Thickness.Value != nil || b.Spacing.Value == nil {
		t.Errorf("the rest of the roof counts as an entered thickness: %+v", b)
	}
	got, err := canon.JSON(all)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(battensFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want, err := os.ReadFile(battensFile); err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is not what was found (%v); go test ./geometry -run TestTheViewerFindsTheSameBattens -update writes it", battensFile, err)
	}
}
