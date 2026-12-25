package heat

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

func insulation(kind string, thickness, conductivity float64, objects ...string) building.Measure {
	return building.Measure{ID: "measure-1", Kind: kind, Objects: objects, Insulation: &building.Insulation{Thickness: thickness, Conductivity: conductivity}}
}

// 20 m² at 1.2 and 32 K lose 768 W; 14 cm at 0.035 bring the wall to 1/(1/1.2+4) = 0.207 and the loss to 132 W.
func TestInsulationByHand(t *testing.T) {
	p := Part{Kind: Wall, Object: "w-one", Room: "r-one", Other: Outside, Area: 20, U: &U{Low: 1.2, High: 1.2}, Inside: degree(20), Beyond: degree(-12)}
	m := insulation(OutsideWall, 140, 0.035, "w-one")
	then, _ := p.with(&m, "en")
	near(t, "after", then.Watts.High, 132.4, 0.2)
	// 14 cm between empty rafters of a roof with 2.6: wood 0.15 at 0.13, wool 0.85 at 0.04
	m = insulation(OnRoof, 140, 0.04, "w-one")
	m.Rafters = &building.Rafters{Share: 0.15, Conductivity: 0.13}
	u := after(&m, &U{Low: 2.6, High: 2.6}, "en")
	near(t, "straight through", u.Low, 0.15/(1/2.6+0.14/0.13)+0.85/(1/2.6+3.5), 0.001)
	near(t, "spreading", u.High, 1/(1/2.6+1/(0.15*0.13/0.14+0.85*0.04/0.14)), 0.001)
	if u.Low >= u.High {
		t.Error("the bounds are the wrong way round")
	}
}

func planned(t *testing.T, name string, prepare func(*geometry.Geometry, *Envelope, *building.Heat)) (*Envelope, *geometry.Geometry) {
	t.Helper()
	b, r := houses.Example(t, name).Derive()
	b.Heat = all(r.Geometry, always)
	b.Heat.Temperatures = cold()
	e := skin(t, b, r.Geometry)
	b.Heat.Values = everywhere(e, 1.2)
	prepare(r.Geometry, e, b.Heat)
	return skin(t, b, r.Geometry), r.Geometry
}

func sideWalls(e *Envelope, side string) (ids []string) {
	for _, p := range e.Parts {
		if p.Kind == Wall && p.Side == side && !slices.Contains(ids, p.Object) {
			ids = append(ids, p.Object)
		}
	}
	return ids
}

// A neighbour on two sides, thin walls elsewhere. Insulation pays where it is cold behind the wall.
func TestInsulationAgainstANeighbourSavesNothing(t *testing.T) {
	e, _ := planned(t, "terraced-house", func(_ *geometry.Geometry, e *Envelope, h *building.Heat) {
		for _, side := range []string{"B", "D"} {
			for _, id := range sideWalls(e, side) {
				h.Beyond = append(h.Beyond, building.Beyond{Object: id, Is: NeighbourHeated})
			}
		}
		front, party := insulation(OutsideWall, 140, 0.035, sideWalls(e, "A")...), insulation(InsideWall, 60, 0.04, sideWalls(e, "B")...)
		party.ID = "measure-2"
		blocked := insulation(OutsideWall, 140, 0.035, sideWalls(e, "D")...)
		blocked.ID = "measure-3"
		h.Measures = []building.Measure{front, party, blocked}
	})
	if e.Plan == nil || len(e.Plan.Measures) != 3 {
		t.Fatalf("%+v", e.Plan)
	}
	front, party, blocked := e.Plan.Measures[0], e.Plan.Measures[1], e.Plan.Measures[2]
	near(t, "front before", front.Before.Watts.High, front.Area*1.2*32, 1)
	near(t, "front after", front.After.Watts.High, front.Area*32/(1/1.2+4), 1)
	near(t, "front saves", front.Saved.High, front.Before.Watts.High-front.After.Watts.High, 1)
	if party.Area < 40 || party.Saved != (Range{}) || party.Before.Watts != (Range{}) {
		t.Errorf("the wall to the neighbour: %+v", party)
	}
	if blocked.Area != 0 || len(blocked.Unfit) != 1 {
		t.Errorf("insulation in the neighbour's house: %+v", blocked)
	}
	near(t, "all together", e.Plan.Saved.High, front.Saved.High, 1)
	near(t, "before less after", e.Plan.Before.Watts.High-e.Plan.After.Watts.High, e.Plan.Saved.High, 2)
	for _, x := range e.Plan.Groups {
		if saves := x.Saved.High > 0; saves != (x.ID == "wall/A/outside") {
			t.Errorf("%s saves %+v", x.ID, x.Saved)
		}
	}
	// 60 mm along the inside of the wall of the studio, about 4.6 m
	if !slices.ContainsFunc(party.Changes, func(s string) bool { return strings.HasPrefix(s, "Studio: from ") }) {
		t.Errorf("rooms get smaller: %v", party.Changes)
	}
	for _, m := range e.Plan.Measures {
		if len(m.Dangers) == 0 {
			t.Errorf("%s has no dangers", m.Name)
		}
	}
}

func TestWhatAThickerWallChanges(t *testing.T) {
	e, g := planned(t, "detached-house", func(_ *geometry.Geometry, e *Envelope, h *building.Heat) {
		h.Measures = []building.Measure{insulation(OutsideWall, 140, 0.035, sideWalls(e, "A")...), insulation(OutsideWall, 600, 0.035, sideWalls(e, "A")...)}
		h.Measures[1].ID = "measure-2"
	})
	text := strings.Join(e.Plan.Measures[0].Changes, "\n")
	// the walls are 36 cm thick, and the roof ends 50 cm outside of them
	for _, want := range []string{"from 36 to 50 cm", "14 cm deeper", "50 cm over the wall now, 36 cm afterwards", "To the boundary it is"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in\n%s", want, text)
		}
	}
	if text = strings.Join(e.Plan.Measures[1].Changes, "\n"); !strings.Contains(text, "would have to be extended") {
		t.Errorf("60 cm under a roof that reaches 50 cm:\n%s", text)
	}
	around := 0.0
	for _, o := range g.Openings {
		if slices.Contains([]string{"op-terrace", "op-living-south", "op-kitchen-south"}, o.ID) {
			around += 2 * (*o.Width.Value + *o.Height.Value) / 1000
		}
	}
	if want := Decimal(around, 1, "en") + " m around 3 windows"; !strings.Contains(strings.Join(e.Plan.Measures[0].Quantities, "\n"), want) {
		t.Errorf("%v, want %s", e.Plan.Measures[0].Quantities, want)
	}
}

func TestNewWindowsNeedNoOldValue(t *testing.T) {
	e, _ := planned(t, "detached-house", func(_ *geometry.Geometry, e *Envelope, h *building.Heat) {
		h.Values = nil
		h.Measures = []building.Measure{{ID: "measure-1", Kind: NewWindows, U: 0.9, Objects: []string{"op-front-door", "op-study-north"}}}
	})
	m := e.Plan.Measures[0]
	near(t, "one of them is known", m.Before.Watts.High, 2.04*0.9*32, 1)
	near(t, "the door is not", m.Without, 2.42, 0.01)
	// before and after hold the same parts: a window that has a value only afterwards is in neither
	if x := e.Plan; x.Before.Without != x.After.Without || x.Before.Area != x.After.Area || x.Before.Watts.High-x.After.Watts.High != x.Saved.High || len(x.Before.Missing) == 0 {
		t.Errorf("before %+v, after %+v, saved %+v", x.Before, x.After, x.Saved)
	}
	for _, x := range e.Plan.Groups {
		if x.Before.Without != x.After.Without || x.After.Watts.High > x.Before.Watts.High {
			t.Errorf("%s: before %+v, after %+v", x.Name, x.Before, x.After)
		}
	}
}

func TestMeasuresAreChecked(t *testing.T) {
	ctx := context.Background()
	h := houses.Example(t, "detached-house")
	b, _ := h.Derive()
	good := insulation(OnRoof, 200, 0.035, "e-roof/south")
	good.Rafters = &building.Rafters{Share: 0.12, Conductivity: 0.13}
	windows := building.Measure{ID: "measure-2", Kind: NewWindows, Objects: []string{"op-terrace"}, U: 0.9}
	if err := b.SetHeat(ctx, h, building.Heat{Measures: []building.Measure{good, windows}}); err != nil {
		t.Fatal(err)
	}
	b, _ = h.Derive()
	if m := b.Heat.Measures; len(m) != 2 || m[0].Insulation == nil || m[0].Thickness != 200 || m[0].Rafters.Share != 0.12 || m[1].Insulation != nil {
		t.Fatalf("%+v", b.Heat.Measures)
	}
	twice, bare, wooden, thick := windows, windows, windows, insulation(OutsideWall, 5000, 0.035, "w-hall-out-1")
	twice.ID, bare.U, wooden.Rafters = "measure-1", 0, good.Rafters
	for name, m := range map[string]building.Measure{"same id": twice, "no value": bare, "rafters in a window": wooden, "five metres": thick} {
		all := []building.Measure{good, m}
		if name == "five metres" {
			all = []building.Measure{m}
		}
		if err := b.SetHeat(ctx, h, building.Heat{Measures: all}); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
	if math.Abs(good.Thickness-200) > 0 {
		t.Error("changed by writing")
	}
}

func TestWhatToHaveChecked(t *testing.T) {
	for kind, wants := range map[string][]string{
		InsideWall: {"wooden beams", "Tight layers", "Damp"}, OnRoof: {"chimneys and flue pipes", "Air in the roof", "Listed building"}, TopCeiling: {"chimneys and flue pipes"},
		OutsideWall: {"Fire", "Boundary"}, CellarCeiling: {"pipes", "Wooden beams", "Sound"}, CeilingBelow: {"Damp in the ceiling", "Sound"}, FloorOnTop: {"Damp in the floor", "Load", "Sound"}, NewWindows: {"Mould"},
	} {
		text := strings.Join(dangers(kind, "en"), "\n")
		wants = append(wants, "hazardous substances", "This is not everything.")
		for _, claim := range []string{"new windows are tighter,", "the old wall gets colder.", "can keep it from drying"} {
			if strings.Contains(text, claim) {
				t.Errorf("%s: said without a source: %s", kind, claim)
			}
		}
		for _, d := range dangers(kind, "en") { // nothing is claimed about this house, a specialist is asked
			if lower := strings.ToLower(d); !strings.Contains(lower, "have ") && !strings.Contains(lower, "ask ") || strings.Contains(d, "http") {
				t.Errorf("this is a statement: %s", d)
			}
		}
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q is not in\n%s", kind, want, text)
			}
		}
	}
}

// A measure that cannot be computed must not look like one that changes nothing.
func TestAPlanWithoutAFigure(t *testing.T) {
	prepare := func(more ...building.Measure) func(*geometry.Geometry, *Envelope, *building.Heat) {
		return func(_ *geometry.Geometry, e *Envelope, h *building.Heat) {
			h.Values = []building.UValue{{Objects: sideWalls(e, "A"), U: 1.2}}
			windows := building.Measure{ID: "measure-1", Kind: NewWindows, U: 0.9, Objects: []string{"op-front-door"}}
			h.Measures = append([]building.Measure{windows}, more...)
		}
	}
	e, _ := planned(t, "detached-house", prepare())
	if !e.Total.Known() || e.Plan.Before.Known() || e.Plan.Before.Text != "" || e.Plan.After.Text != "" || e.Plan.Text != "" || e.Plan.Saved != (Range{}) {
		t.Errorf("a figure for nothing: %+v", e.Plan.Compared)
	}
	if len(e.Plan.Open) != 1 || e.Plan.Open[0] != "New windows and doors: not computed for 2.4 m² (no U-value)" {
		t.Errorf("not named: %q", e.Plan.Open)
	}
	for _, x := range e.Plan.Groups {
		if strings.HasPrefix(x.ID, "door/") && x.Before.Known() {
			t.Errorf("%s: %+v", x.Name, x.Compared)
		}
	}
	second := insulation(OutsideWall, 140, 0.035, "w-living-out-1")
	second.ID = "measure-2"
	e, _ = planned(t, "detached-house", func(g *geometry.Geometry, e *Envelope, h *building.Heat) {
		second.Objects = sideWalls(e, "A")
		prepare(second)(g, e, h)
	})
	if !e.Plan.Before.Known() || !strings.HasSuffix(e.Plan.Text, "W less") || len(e.Plan.Open) != 1 {
		t.Errorf("one of two is computed: %+v %q", e.Plan.Compared, e.Plan.Open)
	}
}

func TestAtMostWithoutAUValue(t *testing.T) {
	part := func() Part {
		return Part{Kind: Wall, Object: "w-one", Room: "r-one", Other: Outside, Area: 20, Inside: degree(20), Beyond: degree(-12), Basis: "measured"}
	}
	most := func(kind string, change func(*building.Measure), ps ...Part) *Most {
		m := insulation(kind, 140, 0.035, "w-one")
		if change != nil {
			change(&m)
		}
		o := Outcome{Measure: m}
		var on []*Part
		for i := range ps {
			on = append(on, &ps[i])
			o.Area += ps[i].Area
		}
		o.most(on, "de")
		return o.Most
	}
	p := part()
	x := most(OutsideWall, nil, p)
	// 20 m² * 0.035/0.14 * 32 K = 160 W
	if x == nil || x.Watts != 160 || x.Text != "danach höchstens etwa 160 W, wenn die Dämmung lückenlos ist und dahinter keine Luft durchzieht" || x.Rest != "" || x.At == "" {
		t.Fatalf("%+v", x)
	}
	for _, u := range []float64{0.1, 1, 10} { // it holds for every wall
		p.U = &U{Low: u, High: u}
		m := insulation(OutsideWall, 140, 0.035, "w-one")
		if then, _ := p.with(&m, "en"); then.Watts.High > x.Watts {
			t.Errorf("with %g: %g W", u, then.Watts.High)
		}
	}
	if most(OutsideWall, nil, p) != nil {
		t.Error("said although the U-value is known")
	}
	guessed, open := part(), part()
	guessed.Basis, open.Other = observation.Assumed, Unknown
	if most(OutsideWall, nil, guessed) != nil || most(OutsideWall, nil, open) != nil {
		t.Error("said without a size, or without knowing what lies behind")
	}
	if x = most(OutsideWall, nil, part(), guessed); x == nil || x.Area != 20 || !strings.HasPrefix(x.Rest, "Das gilt für 20,0 m². Über die anderen 20,0 m²") {
		t.Errorf("%+v", x)
	}
	if most(OnRoof, func(m *building.Measure) { m.Rafters = &building.Rafters{Share: 0.1, Conductivity: 0.13} }, part()) != nil {
		t.Error("said although the wood goes past the insulation")
	}
	if most(OnRoof, nil, part()) == nil {
		t.Error("nothing about insulation on top of the rafters")
	}
	windy, garage := part(), part()
	windy.air, garage.Other = true, Unheated
	if most(OutsideWall, nil, part(), windy) != nil || most(OutsideWall, nil, garage) != nil {
		t.Error("said with air behind it, or towards a room that gets colder")
	}
	for _, kind := range []string{InsideWall, TopCeiling, CellarCeiling} {
		if most(kind, nil, part()) != nil {
			t.Errorf("%s: said although it does not hold there", kind)
		}
	}
}

func TestWindowsAreOnlyLeftOutOfWalls(t *testing.T) {
	e, _ := planned(t, "detached-house", func(_ *geometry.Geometry, e *Envelope, h *building.Heat) {
		h.Measures = []building.Measure{insulation(OnRoof, 140, 0.035, "e-roof/south"), insulation(OutsideWall, 140, 0.035, sideWalls(e, "A")...)}
		h.Measures[1].ID = "measure-2"
	})
	for i, want := range []bool{false, true} {
		if got := strings.Contains(e.Plan.Measures[i].Quantities[0], "windows and doors left out"); got != want {
			t.Errorf("%s: %s", e.Plan.Measures[i].Name, e.Plan.Measures[i].Quantities[0])
		}
	}
}

// A new door in a large house saves little. The rounded figures of the house cannot show that.
func TestASmallSavingStandsAlone(t *testing.T) {
	door := building.Measure{ID: "measure-1", Kind: NewWindows, U: 2, Objects: []string{"op-front-door"}}
	e, _ := planned(t, "detached-house", func(_ *geometry.Geometry, e *Envelope, h *building.Heat) {
		h.Temperatures = &building.Temperatures{Inside: degree(20), Outside: degree(-8), Ground: degree(9), Loft: degree(0)}
		h.Values = everywhere(e, 1.3)
		h.Values[0].Objects = slices.DeleteFunc(h.Values[0].Objects, func(o string) bool { return o == "op-front-door" })
		h.Values = append(h.Values, building.UValue{Objects: []string{"op-front-door"}, U: 2.2})
		h.Measures = []building.Measure{door}
	})
	near(t, "saved", e.Plan.Saved.High, 2.42*0.2*28, 1)
	if x := e.Plan.Compared; !x.Small || x.Text != "about 14 W less" || x.Before.Text != "" || x.After.Text != "" || x.Before.At == "" {
		t.Errorf("%+v", x)
	}
	m := e.Plan.Measures[0]
	if m.Small || m.Before.Text == "" || m.After.Text == "" || m.Text != "about 14 W less" || m.Quantities[0] != "1 piece, 2.4 m²" {
		t.Errorf("the door alone: %+v %q", m.Compared, m.Quantities)
	}
}

func TestNothingKnownIsNotZero(t *testing.T) {
	e, _ := planned(t, "detached-house", func(_ *geometry.Geometry, e *Envelope, h *building.Heat) {
		h.Values = nil
		h.Measures = []building.Measure{{ID: "measure-1", Kind: NewWindows, U: 0.9, Objects: []string{"op-front-door"}}}
	})
	data, err := canon.JSON(e.Plan)
	if text := strings.Join(strings.Fields(string(data)), ""); err != nil || strings.Contains(text, `{"high":0,"low":0}`) || !strings.Contains(text, `"not_computed":`) {
		t.Errorf("%v %s", err, data)
	}
}

// Insulation between rafters needs room between them. The roof of the example is filled, and air between its battens is no such
// room.
func TestRoomBetweenTheRafters(t *testing.T) {
	text := func(s string) *string { return &s }
	for name, x := range map[string]struct {
		between *string
		thick   float64
		want    string
		says    string
	}{
		"filled":          {text("wood fibre"), 100, "Something lies between the rafters already", ""},
		"empty":           {text("air"), 140, "", "Between the rafters there is room for 14 cm. Nothing grows."},
		"nobody knows":    {nil, 100, "", "Between the rafters there is room for 14 cm. Nothing grows."},
		"nearly fits":     {text("air"), 145, "", "Between the rafters there is room for 14 cm, and the insulation is 14.5 cm thick. Measure again whether it fits."},
		"empty, too high": {text("air"), 200, "Between the rafters there is room for 14 cm. The insulation is thicker.", ""},
	} {
		e, _ := planned(t, "terraced-house", func(g *geometry.Geometry, _ *Envelope, h *building.Heat) {
			g.Roofs = slices.Clone(g.Roofs) // the other tests see them too
			for r := range g.Roofs {
				roof := *g.Roofs[r]
				g.Roofs[r] = &roof
				roof.Planes = slices.Clone(roof.Planes)
				for i := range roof.Planes {
					layers := slices.Clone(roof.Planes[i].Layers)
					for k := range layers {
						if layers[k].Function == "rafters" {
							layers[k].Between = x.between
						}
					}
					roof.Planes[i].Layers = layers
				}
			}
			m := insulation(OnRoof, x.thick, 0.035, "e-roof/street")
			m.Rafters = &building.Rafters{Share: 0.12, Conductivity: 0.13}
			h.Measures = []building.Measure{m}
		})
		o := e.Plan.Measures[0]
		if got := strings.Join(o.Unfit, " "); (o.Area == 0) != (x.want != "") || !strings.Contains(got, x.want) || x.want == "" && got != "" {
			t.Errorf("%s: %g m², %q", name, o.Area, got)
		}
		if got := strings.Join(o.Changes, "\n"); got != x.says {
			t.Errorf("%s: %s", name, got)
		}
	}
}
