package heat

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

const (
	groundFile = "model/storeys/ground.yaml"
	cellarFile = "model/storeys/cellar.yaml"
)

// cellarHouse is a warm room over a cold cellar and beside it over the ground. Between cellar and room there are 220 mm.
func cellarHouse(t *testing.T, floor, ceiling string) *houses.House {
	t.Helper()
	h := testdata(t, "small-cellar")
	h.DropLines("observations/test.jsonl", `"o-test-25"`)
	h.Add(houses.Row{"id": "o-clear-1", "kind": "clear_height", "at": "p-cellar-0d3-0d3", "value": 2780, "source": "survey", "sigma": 1},
		houses.Row{"id": "o-even-1", "kind": "constraint", "relation": "level", "target": map[string]string{"room": "r-cellar", "surface": "ceiling"}, "source": "survey", "sigma": 1})
	h.Edit(groundFile, "\"p-ground-0d3-3d7\"]\n    floor: {surface: \"level\"}", "\"p-ground-0d3-3d7\"]\n    floor: {surface: \"level\", layers: ["+floor+"]}")
	h.Edit(cellarFile, `ceiling: {surface: "level"}`, `ceiling: {surface: "level", layers: [`+ceiling+`]}`)
	return h
}

func thick(id, target string, value float64) houses.Row {
	return measured(id, target, "thickness", value)
}

func measured(id, target, param string, value float64) houses.Row {
	return houses.Row{"id": id, "kind": "dimension", "target": target, "param": param, "value": value, "source": "survey", "sigma": 1}
}

const (
	screed   = `{id: "screed", function: "screed", material: "cement screed"}`
	wool     = `{id: "wool", function: "insulation", material: "mineral wool"}`
	concrete = `{id: "slab", function: "structure", material: "concrete"}`
	plaster  = `{id: "plaster", function: "plaster", material: "lime plaster"}`
)

// floorOf is the part of the floor of the room over the cellar, or of the one over the ground beside it.
func floorOf(t *testing.T, h *houses.House, warm, object, other string) Part {
	t.Helper()
	b, r := h.Derive()
	b.Heat = all(r.Geometry, func(id string) bool { return id == warm })
	b.Heat.Beyond = []building.Beyond{{Object: "r-west/floor", Is: Ground}} // beside the cellar
	b.Heat.Materials = []building.Conductivity{{Material: "cement screed", Conductivity: 1.4}, {Material: "mineral wool", Conductivity: 0.04},
		{Material: "concrete", Conductivity: 2}, {Material: "lime plaster", Conductivity: 0.8}, {Material: "spruce", Conductivity: 0.13}}
	e := skin(t, b, r.Geometry)
	i := slices.IndexFunc(e.Parts, func(p Part) bool { return p.Object == object && p.Other == other })
	if i < 0 {
		t.Fatalf("no part %s to %s", object, other)
	}
	return e.Parts[i]
}

// The layers of the floor and those of the ceiling below belong together: 50 mm screed at 1.4, 30 mm wool at 0.04, 130 mm
// concrete at 2 and 10 mm plaster at 0.8 are 0.0357 + 0.75 + 0.065 + 0.0125 = 0.8632.
func TestAFloorIsMadeOfBothSides(t *testing.T) {
	h := cellarHouse(t, screed+","+wool+","+concrete, plaster)
	h.Add(thick("o-a-1", "r-west/floor/screed", 50), thick("o-b-1", "r-west/floor/wool", 30), thick("o-c-1", "r-west/floor/slab", 130), thick("o-d-1", "r-cellar/ceiling/plaster", 10))
	check := func(name string, p Part, low, high float64, says ...string) {
		t.Helper()
		if p.U == nil || p.U.Source != Layers || !p.U.Estimated {
			t.Fatalf("%s: %+v, missing %v", name, p.U, p.Why)
		}
		near(t, name+", at best", p.U.Low, low, 0.001)
		near(t, name+", at worst", p.U.High, high, 0.001)
		for _, s := range says {
			if !strings.Contains(p.U.Text, s) {
				t.Errorf("%s: %q does not say %q", name, p.U.Text, s)
			}
		}
	}
	// downwards to a room without wind: 0.17 + 0.04 to 0.34
	check("floor over the cellar", floorOf(t, h, "r-west", "r-west/floor", Unheated), 1/(0.8632+0.34), 1/(0.8632+0.21), "older edition", "not checked in the original")
	// the same seen from a warm cellar: upwards 0.10 + 0.04 to 0.20
	up := floorOf(t, h, "r-cellar", "r-cellar/ceiling", Unheated)
	check("ceiling of a warm cellar", up, 1/(0.8632+0.20), 1/(0.8632+0.14))
	if strings.Contains(up.U.Text, "older edition") {
		t.Error("heat goes up here:", up.U.Text)
	}
	// beside the cellar the same floor lies on the ground, without the plaster and without any air below
	check("floor on the ground", floorOf(t, h, "r-west", "r-west/floor", Ground), 1/(0.8507+0.17), 1/(0.8507+0.17), "What the ground itself holds back is not counted.")
}

func TestAFloorWithoutAUValue(t *testing.T) {
	joists := func(between string) string {
		return `{id: "beams", function: "joists", material: "spruce"` + between + `}`
	}
	sizes := func(thickness float64) []houses.Row {
		return []houses.Row{thick("o-c-1", "r-west/floor/slab", thickness), thick("o-b-1", "r-west/floor/wool", 30)}
	}
	beams := []houses.Row{thick("o-c-1", "r-west/floor/beams", 190), measured("o-e-1", "r-west/floor/beams", "width", 100), measured("o-f-1", "r-west/floor/beams", "spacing", 700), thick("o-b-1", "r-west/floor/wool", 30)}
	for name, x := range map[string]struct {
		floor, ceiling string
		rows           []houses.Row
		why            string
	}{
		"fits":                   {wool + "," + concrete, "", sizes(190), ""},
		"too thin":               {wool + "," + concrete, "", sizes(150), NoSum},
		"too thick":              {wool + "," + concrete, "", sizes(230), NoSum},
		"too thick, one unknown": {wool + "," + concrete + "," + screed, "", sizes(230), NoSum},
		"nothing carries it":     {wool, "", []houses.Row{thick("o-b-1", "r-west/floor/wool", 30)}, NoCarrier},
		"the slab twice":         {concrete, concrete, []houses.Row{thick("o-c-1", "r-west/floor/slab", 110), thick("o-d-1", "r-cellar/ceiling/slab", 110)}, TwoSided},
		"no thickness":           {wool + "," + concrete, "", []houses.Row{thick("o-b-1", "r-west/floor/wool", 30)}, NoU},
		"thickness of the slab": {wool + "," + concrete, "", []houses.Row{thick("o-b-1", "r-west/floor/wool", 30),
			measured("o-s-1", "s-ground", "slab_thickness", 190)}, ""},
		"not the slab that was measured": {wool + "," + concrete, "", append(sizes(190), measured("o-s-1", "s-ground", "slab_thickness", 160)), NoSum},
		"beams with insulation":          {wool + "," + joists(`, between: "mineral wool"`), "", beams, ""},
		"beams with air":                 {wool + "," + joists(`, between: "air"`), "", beams, NoAir},
		"beams with who knows what":      {wool + "," + joists(""), "", beams, NoFilling},
		"a ceiling that hangs": {concrete, `{id: "board", function: "suspended", material: "gypsum board"}`,
			[]houses.Row{thick("o-c-1", "r-west/floor/slab", 190), thick("o-d-1", "r-cellar/ceiling/board", 30)}, NoAir},
		"a void":             {concrete, plaster + `, {id: "void", function: "air", material: "air"}`, []houses.Row{thick("o-c-1", "r-west/floor/slab", 180), thick("o-d-1", "r-cellar/ceiling/plaster", 10), thick("o-e-1", "r-cellar/ceiling/void", 30)}, NoAir},
		"planned only":       {wool + "," + concrete + `, {id: "later", function: "insulation", material: "mineral wool", state: "planned"}`, "", append(sizes(190), thick("o-l-1", "r-west/floor/later", 100)), ""},
		"unknown insulation": {`{id: "wool", function: "insulation", material: "unknown"},` + concrete, "", sizes(190), NoU},
	} {
		t.Run(name, func(t *testing.T) {
			h := cellarHouse(t, x.floor, x.ceiling)
			h.Add(x.rows...)
			p := floorOf(t, h, "r-west", "r-west/floor", Unheated)
			if (p.U == nil) != (x.why != "") || x.why != NoU && p.Why != x.why {
				t.Errorf("%+v, because of %q, want %q", p.U, p.Why, x.why)
			}
			if p.U == nil && x.why != NoU && MissingText(x.why, "de") == MissingText(x.why, "en") {
				t.Error("no German text")
			}
		})
	}
}

// 190 mm of beams, 100 mm wide and 700 mm apart, with wool between, below 30 mm of wool. Worked out by hand: the wood is
// 1/7. Straight through 1/((1/7)/(0.34+0.75+1.4615) + (6/7)/(0.34+0.75+4.75)); within the layer
// 0.21 + 0.75 + 1/((1/7)/1.4615 + (6/7)/4.75).
func TestAFloorOfBeams(t *testing.T) {
	h := cellarHouse(t, wool+`, {id: "beams", function: "joists", material: "spruce", between: "mineral wool"}`, "")
	h.Add(thick("o-c-1", "r-west/floor/beams", 190), measured("o-e-1", "r-west/floor/beams", "width", 100), measured("o-f-1", "r-west/floor/beams", "spacing", 700), thick("o-b-1", "r-west/floor/wool", 30))
	p := floorOf(t, h, "r-west", "r-west/floor", Unheated)
	if p.U == nil {
		t.Fatal(p.Why)
	}
	near(t, "at best", p.U.Low, (1.0/7)/(1.09+0.19/0.13)+(6.0/7)/(1.09+4.75), 0.001)
	near(t, "at worst", p.U.High, 1/(0.96+1/((1.0/7)/(0.19/0.13)+(6.0/7)/4.75)), 0.001)
	if !strings.Contains(p.U.Text, "method for beams") {
		t.Error(p.U.Text)
	}
	_, r := h.Derive()
	if g := r.Geometry; g.Version != "1.9" || !slices.Contains(Materials(g), "mineral wool") {
		t.Error(g.Version, Materials(g))
	}
}

// Nobody has measured how thick a floor is, and only one side has layers: then nobody notices that something is missing.
func TestOnlyOneSideEntered(t *testing.T) {
	h := cellarHouse(t, concrete, "")
	h.DropLines("observations/test.jsonl", `"o-test-24"`)
	h.Add(thick("o-c-1", "r-west/floor/slab", 190), houses.Row{"id": "o-up-1", "kind": "level_transfer", "from": "s-cellar", "to": "s-ground", "value": 3000, "source": "assumption", "sigma": 100})
	p := floorOf(t, h, "r-west", "r-west/floor", Unheated)
	if p.U == nil || !strings.Contains(p.U.Text, "Only one side has layers entered") || math.IsNaN(p.U.High) {
		t.Errorf("%+v %s", p.U, p.Why)
	}
}

// Insulation on, in and under the floor over the cellar. 50 mm at 0.04 are 1.25.
func TestInsulatingAFloor(t *testing.T) {
	try := func(h *houses.House, warm string, m building.Measure) Outcome {
		t.Helper()
		b, r := h.Derive()
		b.Heat = all(r.Geometry, func(id string) bool { return id == warm })
		b.Heat.Temperatures = &building.Temperatures{Inside: degree(20), Unheated: degree(10)}
		b.Heat.Materials = []building.Conductivity{{Material: "mineral wool", Conductivity: 0.04}, {Material: "concrete", Conductivity: 2}, {Material: "spruce", Conductivity: 0.13}}
		b.Heat.Measures = []building.Measure{m}
		return skin(t, b, r.Geometry).Plan.Measures[0]
	}
	solid := func() *houses.House {
		h := cellarHouse(t, wool+","+concrete, "")
		h.Add(thick("o-c-1", "r-west/floor/slab", 190), thick("o-b-1", "r-west/floor/wool", 30), houses.Row{"id": "o-top-1", "kind": "clear_height", "at": "p-ground-0d3-0d3", "value": 2500, "source": "survey", "sigma": 1},
			houses.Row{"id": "o-even-2", "kind": "constraint", "relation": "level", "target": map[string]string{"room": "r-west", "surface": "ceiling"}, "source": "survey", "sigma": 1})
		return h
	}
	beams := func(between string) *houses.House {
		h := cellarHouse(t, `{id: "beams", function: "joists", material: "spruce", between: "`+between+`"}`, "")
		h.Add(thick("o-c-1", "r-west/floor/beams", 220), measured("o-e-1", "r-west/floor/beams", "width", 100), measured("o-f-1", "r-west/floor/beams", "spacing", 700))
		return h
	}
	between := insulation(CellarCeiling, 100, 0.04, "r-west/floor")
	between.Rafters = &building.Rafters{Share: 0.15, Conductivity: 0.13}
	deep := between
	deep.Insulation = &building.Insulation{Thickness: 240, Conductivity: 0.04}
	half := cellarHouse(t, `{id: "beams", function: "joists", material: "spruce", between: "mineral wool"}, {id: "below", function: "joists", material: "spruce", between: "air"}`, "")
	half.Add(thick("o-c-1", "r-west/floor/beams", 160), thick("o-d-1", "r-west/floor/below", 60))
	for name, x := range map[string]struct {
		house          *houses.House
		warm           string
		measure        building.Measure
		changes, unfit string
	}{
		"on the floor":      {solid(), "r-west", insulation(FloorOnTop, 50, 0.04, "r-west/floor"), "All layers together grow from 22 to 27 cm.|The floor lies 5 cm higher|Below a door 5 cm|r-west: from 2.50 to 2.45 m", ""},
		"under the floor":   {solid(), "r-west", insulation(CellarCeiling, 50, 0.04, "r-west/floor"), "All layers together grow from 22 to 27 cm.|r-cellar: from 2.78 to 2.73 m", ""},
		"under a ceiling":   {solid(), "r-cellar", insulation(CeilingBelow, 50, 0.04, "r-cellar/ceiling"), "The heated rooms get 5 cm lower.|r-cellar: from 2.78 to 2.73 m", ""},
		"on a ceiling":      {solid(), "r-cellar", insulation(TopCeiling, 50, 0.04, "r-cellar/ceiling"), "Doors and stairs up there stay where they are. Below a door 5 cm|r-west: from 2.50 to 2.45 m", ""},
		"between no beams":  {solid(), "r-west", between, "", "No beams are recorded there"},
		"between, but full": {beams("mineral wool"), "r-west", between, "", "Something lies between the beams already"},
		"higher than beams": {beams("air"), "r-west", deep, "", "Between the beams there is room for 22 cm. The insulation is thicker."},
		"the rest is less":  {half, "r-west", between, "", "Between the beams there is room for 6 cm."},
		"not on a ceiling":  {solid(), "r-cellar", insulation(FloorOnTop, 50, 0.04, "r-cellar/ceiling"), "", ""},
	} {
		o := try(x.house, x.warm, x.measure)
		text := strings.Join(o.Changes, "\n")
		for _, want := range strings.Split(x.changes, "|") {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q is not in\n%s", name, want, text)
			}
		}
		if x.changes == "" {
			if o.Area != 0 || !strings.Contains(strings.Join(o.Unfit, " "), x.unfit) {
				t.Errorf("%s: %v m², %v", name, o.Area, o.Unfit)
			}
			continue
		}
		if o.Text == "" || !o.Before.Known() || o.Saved.Low <= 0 {
			t.Errorf("%s: %+v", name, o.Compared)
		}
	}
	// what lies between the beams is not known here, so a person has entered the U-value of today
	h := cellarHouse(t, "", "")
	b, r := h.Derive()
	b.Heat = all(r.Geometry, func(id string) bool { return id == "r-west" })
	b.Heat.Temperatures = &building.Temperatures{Inside: degree(20), Unheated: degree(10)}
	b.Heat.Values = []building.UValue{{Objects: []string{"r-west/floor"}, U: 1}}
	b.Heat.Measures = []building.Measure{between}
	o := skin(t, b, r.Geometry).Plan.Measures[0]
	if text := strings.Join(o.Changes, "\n"); text != "Between the beams nothing grows, as long as they are at least 10 cm high." || o.Saved.Low <= 0 {
		t.Errorf("%s %+v", text, o.Saved)
	}
}

// Below a slope the clear height is that of the lowest place, and the text says so.
func TestRoomBelowASlopeGetsLower(t *testing.T) {
	height := func(low, high float64) string {
		g := &geometry.Geometry{Rooms: []*geometry.Room{{ID: "r-loft", ClearHeight: geometry.ClearHeight{Min: low, Max: high}}}}
		o := Outcome{Measure: insulation(TopCeiling, 100, 0.04, "r-warm/ceiling")}
		o.changes(g, []*Part{{Kind: Ceiling, Room: "r-warm", Beside: "r-loft"}}, "en")
		return o.Changes[len(o.Changes)-1]
	}
	for want, x := range map[string][2]float64{"r-loft, at its lowest place: from 0.54 to 0.44 m": {540, 2600}, "r-loft: from 2.50 to 2.40 m": {2500, 2500}, "r-loft, at its lowest place: from 0.05 to 0.00 m": {50, 2600}} {
		if got := height(x[0], x[1]); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestBeamsWiderThanTheirSpacing(t *testing.T) {
	h := cellarHouse(t, `{id: "beams", function: "joists", material: "spruce", between: "mineral wool"}`, "")
	h.Add(thick("o-c-1", "r-west/floor/beams", 220), measured("o-e-1", "r-west/floor/beams", "width", 700), measured("o-f-1", "r-west/floor/beams", "spacing", 100))
	if p := floorOf(t, h, "r-west", "r-west/floor", Unheated); p.U != nil || p.Why != NoSpace {
		t.Errorf("%+v, %s", p.U, p.Why)
	}
}
