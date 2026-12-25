package heat

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func degree(v float64) *float64 { return &v }

// cold is a day to compute with; -12 and 20 degrees make 32 K.
func cold() *building.Temperatures {
	return &building.Temperatures{Inside: degree(20), Outside: degree(-12), Ground: degree(10), Loft: degree(-5), Unheated: degree(8), Neighbour: degree(12)}
}

// everywhere gives all parts one U-value.
func everywhere(e *Envelope, u float64) []building.UValue {
	v := building.UValue{U: u}
	for _, p := range e.Parts {
		if !slices.Contains(v.Objects, p.Object) {
			v.Objects = append(v.Objects, p.Object)
		}
	}
	return []building.UValue{v}
}

// 6 x 4 m inside a gable of 45 degrees, all areas known from TestSurfaceIsClosed: with one U-value everywhere the loss is
// area times U times the difference to what is on the other side.
func TestLossByHand(t *testing.T) {
	b, r := testdata(t, "smaller-attic").Derive()
	b.Heat = all(r.Geometry, always)
	e := skin(t, b, r.Geometry)
	b.Heat.Values = everywhere(e, 1.2)
	for _, p := range e.Parts {
		if p.Kind == Wall {
			b.Heat.Beyond = append(b.Heat.Beyond, building.Beyond{Object: p.Object, Is: map[string]string{"A": Outside, "B": Outside, "C": NeighbourHeated, "D": NeighbourUnheated}[p.Side]})
		}
	}
	b.Heat.Temperatures = cold()
	e = skin(t, b, r.Geometry)
	loss := map[string]Range{}
	for _, x := range e.Groups {
		if x.Without != 0 || len(x.Missing) > 0 {
			t.Errorf("%s: %+v", x.Name, x.Missing)
		}
		loss[x.ID] = x.Watts
	}
	for id, want := range map[string]float64{
		"wall/A/outside":            30 * 1.2 * 32,
		"wall/B/outside":            14 * 1.2 * 32,
		"wall/C/neighbour_heated":   0,
		"wall/D/neighbour_unheated": 14 * 1.2 * 8,
		"e-roof/plane-0":            12 * 1.41421 * 1.2 * 32,
		"floor/ground":              24 * 1.2 * 10,
	} {
		got, ok := loss[id]
		if !ok {
			t.Errorf("no group %s in %v", id, loss)
		}
		near(t, id, got.High, want, 1)
	}
	rooms, groups := 0.0, 0.0
	for _, x := range e.Rooms {
		rooms += x.Watts.High
	}
	for _, x := range e.Groups {
		groups += x.Watts.High
	}
	near(t, "rooms add up to the house", rooms, e.Total.Watts.High, 3)
	near(t, "parts add up to the house", groups, e.Total.Watts.High, 5)
}

func TestWhatIsMissingIsNamed(t *testing.T) {
	b, r := houses.Example(t, "terraced-house").Derive()
	b.Heat = all(r.Geometry, always)
	e := skin(t, b, r.Geometry)
	if e.Total.Known() || e.Total.Watts != (Range{}) || !slices.Equal(e.Needs, []string{"inside", "outside", "loft", "ground"}) {
		t.Errorf("nothing said: %+v, needs %v", e.Total, e.Needs)
	}
	b.Heat.Temperatures = cold()
	b.Heat.Values = everywhere(e, 1)
	b.Heat.Values[0].To = 1.5
	e = skin(t, b, r.Geometry)
	sides := 0.0
	for _, p := range e.Parts {
		if p.Other == Unknown {
			sides += p.Area
			if p.Watts != nil || p.PerKelvin == nil || !slices.Equal(p.Missing, []string{NoOther}) {
				t.Errorf("%s: %+v", p.ID, p)
			}
		} else if p.Watts == nil || p.Watts.High <= p.Watts.Low {
			t.Errorf("%s has no range: %+v", p.ID, p.Watts)
		}
	}
	if sides < 90 {
		t.Errorf("only %g m² of walls without a window", sides)
	}
	near(t, "area without a figure", e.Total.Without, sides, 0.01)
	if len(e.Total.Missing) != 1 || e.Total.Missing[0].Why != NoOther || e.Total.Missing[0].Text != "not known what is on the other side" {
		t.Errorf("%+v", e.Total.Missing)
	}
	if e.Note == "" || len(e.Needs) != 0 {
		t.Error(e.Note, e.Needs)
	}
}

func TestRoomsWithTheirOwnTemperature(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	b.Heat = all(r.Geometry, func(id string) bool { return id != "r-utility" })
	e := skin(t, b, r.Geometry)
	b.Heat.Temperatures, b.Heat.Values = cold(), everywhere(e, 2)
	for i := range b.Heat.Rooms {
		switch b.Heat.Rooms[i].Room {
		case "r-utility":
			b.Heat.Rooms[i].Temperature = degree(15)
		case "r-shower":
			b.Heat.Rooms[i].Temperature = degree(24)
		}
	}
	for _, p := range skin(t, b, r.Geometry).Parts {
		if p.Object == "w-utility-shower" && p.Room == "r-shower" {
			near(t, "between them", p.Watts.High, p.Area*2*9, 0.5)
		}
	}
}

// sum adds up parts of 10 m² that look outside at 20 and -12 degrees.
func sum(lang string, us ...U) Sum {
	e := &Envelope{}
	for _, u := range us {
		e.Parts = append(e.Parts, Part{Kind: Wall, Object: "w", Other: Outside, Area: 10, U: &u})
	}
	e.lose(cold(), nil)
	e.sum(lang)
	return e.Total
}

func TestFiguresAreRough(t *testing.T) {
	// all of it estimated, between 6656 and 15872 W: one digit is shown, and its step alone would hide that
	low, most := U{Low: 1, High: 1, Estimated: true}, U{Low: 19.8, High: 48.6, Estimated: true}
	known, wide, guess, span := U{Low: 1.4, High: 1.4}, U{Low: 1.21, High: 1.43}, U{Low: 1.4, High: 1.4, Estimated: true}, U{Low: 1.2, High: 1.4, Estimated: true}
	for _, x := range []struct {
		want, de string
		us       []U
	}{
		{"about 450 W", "etwa 450 W", []U{known}},
		{"380 to 460 W", "380 bis 460 W", []U{wide}}, // 387.2 and 457.6: outwards
		{"about 400 W, estimated", "etwa 400 W, geschätzt", []U{guess}},
		{"300 to 500 W, estimated", "300 bis 500 W, geschätzt", []U{span}}, // 384 and 448
		{"6000 to 20000 W, estimated", "6000 bis 20000 W, geschätzt", []U{low, most}},
		{"800 to 900 W, estimated", "800 bis 900 W, geschätzt", []U{guess, span}},
		// Beside a part with one value too: this test once wanted "about 860 W", and a house between 5300 and 13600 W then read
		// "about 9400 W".
		{"830 to 900 W, about 420 W of it estimated", "830 bis 900 W, davon etwa 420 W geschätzt", []U{known, span}},
		{"830 to 910 W, about 420 W of it estimated", "830 bis 910 W, davon etwa 420 W geschätzt", []U{known, wide}},
		{"about 900 W, about 450 W of it estimated", "etwa 900 W, davon etwa 450 W geschätzt", []U{known, {Low: 1.4, High: 1.42}}}, // no wider than a step
	} {
		if got := sum("en", x.us...); got.Text != x.want {
			t.Errorf("%+v: %s, want %s", x.us, got.Text, x.want)
		}
		if got := sum("de", x.us...); got.Text != x.de {
			t.Errorf("%+v: %s, want %s", x.us, got.Text, x.de)
		}
	}
	if got := sum("de", known); got.At != "Gerechnet mit 20 °C innen, -12 °C draußen." {
		t.Error(got.At)
	}
	if got := (Range{1.01, 1.99}).rounded(0); got != (Range{1, 2}) {
		t.Errorf("rounded inwards: %v", got)
	}
	// What is saved is rounded from its own value. This test once wanted the difference of the two rounded figures: a door that
	// saves 13 W of 10.5 kW then read "about 11000 before, about 10000 after, about 1000 less".
	for _, x := range []struct {
		saved Range
		rough bool
		want  string
	}{
		{Range{636, 636}, false, "about 640 W less"}, {Range{-190, -190}, false, "about 190 W more"}, {Range{-5, 7}, false, "about the same"}, {Range{}, false, "about the same"},
		{Range{601, 702}, false, "600 to 710 W less"}, {Range{13.4, 13.4}, false, "about 13 W less"}, {Range{601, 702}, true, "600 to 800 W less, estimated"},
	} {
		if got := lessText(x.saved, x.rough, "en"); got != x.want {
			t.Errorf("%v: %s, want %s", x.saved, got, x.want)
		}
	}
}
