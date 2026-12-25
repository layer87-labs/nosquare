package heat

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func mm(v float64) geometry.Quantity { return geometry.Quantity{Value: &v, Determined: true} }

func layer(function, material string, thickness float64) geometry.WallLayer {
	return geometry.WallLayer{Function: function, Material: material, Thickness: mm(thickness)}
}

func rafters(thickness, width, spacing float64, between string) geometry.WallLayer {
	l := layer("rafters", "spruce", thickness)
	w, s := mm(width), mm(spacing)
	l.Between, l.Width, l.Spacing = &between, &w, &s
	return l
}

func conducting(m map[string]float64) *valuer {
	return &valuer{lang: "en", materials: m, given: map[string]*building.UValue{}}
}

// Values worked out by hand from U = 1 / (Rsi + d1/λ1 + d2/λ2 + Rse).
func TestUValueOfLayers(t *testing.T) {
	v := conducting(map[string]float64{"plaster": 0.7, "brick": 0.8, "wool": 0.04, "spruce": 0.13, "board": 0.25})
	foil := geometry.WallLayer{Function: "membrane", Material: "foil"}
	brick := []geometry.WallLayer{layer("plaster", "plaster", 15), layer("structure", "brick", 240)}
	wool := []geometry.WallLayer{rafters(140, 90, 600, "wool")}
	for name, x := range map[string]struct {
		layers    []geometry.WallLayer
		part      Part
		low, high float64
	}{
		// 0.13 + 0.04 + 0.015/0.7 + 0.24/0.8 = 0.4914
		"brick wall": {brick, Part{Kind: Wall, Other: Outside}, 1 / 0.49143, 1 / 0.49143},
		// to a cold room no wind blows on the other side: from 0.17 to 0.26 for both surfaces
		"brick wall to the cellar": {brick, Part{Kind: InnerWall, Other: Unheated}, 1 / 0.58143, 1 / 0.49143},
		// ground lies against the wall: 0.13 + 0.3214
		"brick wall in the ground": {brick, Part{Kind: Wall, Other: Ground}, 1 / 0.45143, 1 / 0.45143},
		// an example of our own, worked out by hand: 14 cm, 0.04 and 0.13, 15 % of wood, surfaces 0.14.
		// upwards 1/(0.15/(0.14+0.14/0.13) + 0.85/(0.14+3.5)) = 2.803, downwards 0.14 + 1/(0.15*0.13/0.14 + 0.85*0.04/0.14) = 2.757
		"rafters": {wool, Part{Kind: RoofPart, Other: Outside}, 1 / 2.8029, 1 / 2.7568},
		// below tiles it is sheltered: at best 0.20 for the surfaces, 1/(0.15/(0.20+0.14/0.13) + 0.85/(0.20+3.5)) = 2.880
		"battens and tiles": {append(slices.Clone(wool), foil, layer("air", "air", 40), battens("air"), layer("covering", "tiles", 20)), Part{Kind: RoofPart, Other: Outside}, 1 / 2.8806, 1 / 2.7568},
	} {
		low, high, unknown, why := v.through(x.layers, &x.part)
		if why != "" || len(unknown) > 0 {
			t.Errorf("%s: %v %s", name, unknown, why)
			continue
		}
		near(t, name+", at best", low, x.low, 0.0005)
		near(t, name+", at worst", high, x.high, 0.0005)
	}
	_, _, unknown, _ := conducting(nil).through([]geometry.WallLayer{layer("structure", "brick", 240), rafters(140, 90, 600, "wool")}, &Part{Kind: RoofPart, Other: Outside})
	if !slices.Equal(unknown, []string{"brick", "spruce", "wool"}) {
		t.Errorf("without conductivities: %v", unknown)
	}
}

func battens(between string) geometry.WallLayer {
	l := rafters(30, 50, 330, between)
	l.Function = "battens"
	return l
}

// Where the truth could lie outside of what can be computed, or something is not known, there is no U-value, and a reason.
func TestLayersWithoutAUValue(t *testing.T) {
	v := conducting(map[string]float64{"plaster": 0.7, "brick": 0.8, "wool": 0.04, "spruce": 0.13, "board": 0.25})
	thin, open := layer("structure", "brick", 0), rafters(140, 90, 600, "wool")
	thin.Thickness, open.Between = geometry.Quantity{}, nil
	for name, x := range map[string]struct {
		layers []geometry.WallLayer
		why    string
	}{
		"thickness not known":          {[]geometry.WallLayer{thin}, NoU},
		"filling not known":            {[]geometry.WallLayer{layer("boards", "board", 25), open, layer("covering", "tiles", 20)}, NoFilling},
		"two leaves with air between":  {[]geometry.WallLayer{layer("structure", "brick", 240), layer("air", "air", 60), layer("structure", "brick", 115)}, NoAir},
		"a gap for cables":             {[]geometry.WallLayer{layer("boards", "board", 12.5), layer("air", "air", 40), layer("insulation", "wool", 100)}, NoAir},
		"rafters with nothing between": {[]geometry.WallLayer{layer("boards", "board", 25), rafters(140, 90, 600, "air"), layer("covering", "tiles", 20)}, NoAir},
	} {
		if low, high, _, why := v.through(x.layers, &Part{Kind: RoofPart, Other: Outside}); why != x.why || low != 0 || high != 0 {
			t.Errorf("%s: %g to %g, %q", name, low, high, why)
		}
	}
	p := Part{Kind: RoofPart, Other: Outside, Area: 10, Why: NoFilling}
	e := &Envelope{Parts: []Part{p}}
	e.lose(cold(), nil)
	e.sum("en")
	if len(e.Total.Missing) != 1 || !strings.Contains(e.Total.Missing[0].Text, "what lies between the rafters") {
		t.Errorf("%+v", e.Total.Missing)
	}
}

func TestWhereAUValueComesFrom(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	b.Heat = all(r.Geometry, always)
	wall := func() (Part, *Envelope) {
		e := skin(t, b, r.Geometry)
		i := slices.IndexFunc(e.Parts, func(p Part) bool { return p.Object == "w-study-out-2" })
		return e.Parts[i], e
	}
	p, e := wall()
	if p.U != nil || len(p.Conductivity) == 0 {
		t.Fatalf("nobody has said anything: %+v", p)
	}
	for _, x := range e.Groups {
		if x.U != nil && x.U.Text == "recorded at the part" { // the windows of the example
			continue
		}
		if x.U != nil || math.Abs(x.WithoutU-x.Area) > 0.05 {
			t.Errorf("%s has a U-value from nowhere", x.Name)
		}
	}
	for _, m := range p.Conductivity {
		b.Heat.Materials = append(b.Heat.Materials, building.Conductivity{Material: m, Conductivity: 0.5})
	}
	if p, _ = wall(); p.U == nil || p.U.Source != Layers || !p.U.Estimated || !strings.Contains(p.U.Text, "not checked in the original") {
		t.Fatalf("from the layers: %+v", p.U)
	}
	near(t, "36 cm at 0.5", p.U.High, 1/(0.17+0.36/0.5), 0.002)
	b.Heat.Values = []building.UValue{{Objects: []string{"w-study-out-2"}, U: 1.4, Typical: "banz-2026/2/7/1958", Added: &building.Insulation{Thickness: 140, Conductivity: 0.035}}}
	if p, _ = wall(); p.U.Source != Layers || !strings.Contains(p.U.Text, "14 cm of insulation added later are not counted") { // a typical value never hides what the house itself says
		t.Errorf("chosen, but the layers are known: %+v", p.U)
	}
	b.Heat.Materials = nil
	if p, _ = wall(); p.U.Source != Listed || len(p.Conductivity) == 0 || !p.U.Estimated || !strings.Contains(p.U.Text, "table 2, row 7") || !strings.Contains(p.U.Text, "14 cm") {
		t.Errorf("chosen: %+v", p.U)
	}
	near(t, "1.4 with 14 cm at 0.035", p.U.High, 1/(1/1.4+4), 0.001)
	for _, x := range []building.UValue{{U: 0.05, Typical: "banz-2026/2/7/1958"}, {U: 1.4, To: 1.5, Typical: "banz-2026/2/7/1958"}, {U: 1.4, Typical: "nobody/1/1/1"}, {U: 1.4, Typical: "banz-2026/2/1/1958"}} {
		x.Objects = []string{"w-study-out-2"}
		b.Heat.Values = []building.UValue{x}
		if p, _ = wall(); p.U.Source != Entered || !p.U.Estimated || !strings.HasPrefix(p.U.Text, "where the value comes from is not known") {
			t.Errorf("%+v passes for a published value: %+v", x, p.U)
		}
	}
	b.Heat.Values = []building.UValue{{Objects: []string{"w-study-out-2"}, U: 1.2, To: 1.5}}
	if p, _ = wall(); p.U.Source != Entered || p.U.Estimated || p.U.Low != 1.2 || p.U.High != 1.5 {
		t.Errorf("entered: %+v", p.U)
	}
}

func TestRecordedUValueCounts(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "property", "target": "op-study-north", "param": "core.u_value", "value": 1.3, "source": "assumption", "supersedes": "o-2026-01-12-properties-016"})
	b, r := h.Derive()
	b.Heat = all(r.Geometry, always)
	b.Heat.Values = []building.UValue{{Objects: []string{"op-study-north"}, U: 2.7, Typical: "banz-2026/3/2/to1978"}}
	for _, p := range skin(t, b, r.Geometry).Parts {
		if p.Object == "op-study-north" && (p.U == nil || p.U.Low != 1.3 || !p.U.Estimated || p.U.Source != Recorded) {
			t.Errorf("%+v", p.U)
		}
	}
}

func TestLayersThatDoNotAddUpAreNotUsed(t *testing.T) {
	for _, whole := range []float64{250, 400} {
		h := houses.Example(t, "terraced-house")
		h.Add(houses.Row{"kind": "dimension", "target": "e-roof/street", "param": "thickness", "value": whole, "sigma": 3})
		b, r := h.Derive()
		b.Heat = all(r.Geometry, always)
		for _, m := range Materials(r.Geometry) {
			b.Heat.Materials = append(b.Heat.Materials, building.Conductivity{Material: m, Conductivity: 0.5})
		}
		found := false
		for _, p := range skin(t, b, r.Geometry).Parts {
			if p.Kind == RoofPart && p.Object == "e-roof/street" {
				if found = true; (p.Why == NoSum) != (whole == 400) || (p.U == nil) != (whole == 400) {
					t.Errorf("%g mm: %+v, %s", whole, p.U, p.Why)
				}
			}
		}
		if !found {
			t.Fatal("no roof")
		}
	}
}

func TestWallLayersThatDoNotAddUpAreNotUsed(t *testing.T) {
	b, r := houses.Fresh(t, houses.Example(t, "detached-house"))
	b.Heat = all(r.Geometry, always)
	for _, m := range Materials(r.Geometry) {
		b.Heat.Materials = append(b.Heat.Materials, building.Conductivity{Material: m, Conductivity: 0.5})
	}
	i := slices.IndexFunc(r.Geometry.Walls, func(w *geometry.Wall) bool { return w.ID == "w-study-out-2" })
	for _, bad := range []bool{false, true} {
		if bad {
			r.Geometry.Walls[i].Layers = append(r.Geometry.Walls[i].Layers, layer("insulation", "wool", 200))
		}
		for _, p := range skin(t, b, r.Geometry).Parts {
			if p.Object == "w-study-out-2" && ((p.Why == NoSum) != bad || (p.U == nil) != bad) {
				t.Errorf("20 cm too much %v: %+v, %s", bad, p.U, p.Why)
			}
		}
	}
}

func TestMaterialsAndAirOfLayers(t *testing.T) {
	outer := "r-one"
	wall := func(layers ...geometry.WallLayer) *geometry.Geometry {
		return &geometry.Geometry{Walls: []*geometry.Wall{{ID: "w-one", Layers: layers, Faces: []geometry.WallFace{{Room: &outer}, {}}}}}
	}
	brick, air, strange := layer("structure", "brick", 240), layer("air", "air", 40), layer("structure", "unknown", 100)
	g := wall(brick, air, strange)
	if got := Materials(g); !slices.Equal(got, []string{"brick"}) {
		t.Errorf("materials: %v", got)
	}
	p := Part{Kind: Wall, Object: "w-one", Room: "r-one", Other: Outside}
	for name, x := range map[string]struct {
		g    *geometry.Geometry
		want bool
	}{"brick": {wall(brick), false}, "air": {g, true}, "covering": {wall(brick, layer("covering", "slate", 10)), true}} {
		if v := conducting(nil); (&valuer{g: x.g, lang: "en", materials: v.materials, given: v.given}).air(&p) != x.want {
			t.Errorf("%s: air is not %v", name, x.want)
		}
	}
	if _, _, unknown, why := conducting(nil).through([]geometry.WallLayer{strange}, &p); len(unknown) != 0 || why != NoU {
		t.Errorf("asked for the conductivity of a material that nobody knows: %v %s", unknown, why)
	}
}

const invented = `source: {id: "test", names: {en: "Invented", de: "Erfunden"}, link: "https://example.org", licence: "none"}
tables:
  - table: 1
    classes: [{id: "old", names: {en: "old", de: "alt"}}, {id: "new", names: {en: "new", de: "neu"}}]
    rows:
      - {row: 1, page: 1, kinds: ["wall", "inner_wall"], names: {en: "Wall", de: "Wand"}, u: [2, null]}
      - {row: 2, page: 1, kinds: ["inner_wall"], names: {en: "Thin wall", de: "Dünne Wand"}, u: [0.7, 0.5]}
`

func TestTypicalValues(t *testing.T) {
	file := func(text string) fstest.MapFS { return fstest.MapFS{"data/typical.yaml": {Data: []byte(text)}} }
	list, err := readTypical(file(invented))
	if err != nil {
		t.Fatal(err)
	}
	u, place, err := list.Value(Choice{Table: 1, Row: 1, Class: "old"})
	if err != nil || u != (Range{2, 2}) || place != "test/1/1/old" || list.Describe(place, "de") != "Wand, alt (Tabelle 1, Zeile 1)" {
		t.Errorf("%v %s %v %s", u, place, err, list.Describe(place, "de"))
	}
	// somebody who does not know the stone gets the lowest and the highest value
	u, place, err = list.Value(Choice{Table: 1, Kind: "inner_wall", Class: "old"})
	if err != nil || u != (Range{0.7, 2}) || place != "test/1/inner_wall/old" || list.Describe(place, "de") != "alle Bauarten, alt (Tabelle 1)" {
		t.Errorf("%v %s %v %s", u, place, err, list.Describe(place, "de"))
	}
	for name, c := range map[string]Choice{"a gap": {Table: 1, Row: 1, Class: "new"}, "no such row": {Table: 1, Row: 5, Class: "old"}, "no such time": {Table: 1, Row: 1, Class: "x"},
		"no such kind": {Table: 1, Kind: "roof", Class: "old"}, "only gaps": {Table: 1, Kind: "wall", Class: "new"}, "nothing": {Table: 1, Class: "old"}, "both": {Table: 1, Row: 1, Kind: "wall", Class: "old"}} {
		if u, _, err = list.Value(c); err == nil {
			t.Errorf("%s has a value: %v", name, u)
		}
	}
	if _, err = readTypical(file(strings.Replace(invented, "[2, null]", "[2]", 1))); err == nil {
		t.Error("a row with a missing value was read")
	}
	// the file can be taken out
	if none, err := readTypical(fstest.MapFS{}); err != nil || len(none.Tables) != 0 || none.Describe(place, "en") != place {
		t.Errorf("without the file: %v %v", none, err)
	}
}

// The values of the source, as far as they are there: none added, none lost.
func TestTheListIsThatOfTheSource(t *testing.T) {
	if _, err := os.Stat("data/typical.yaml"); err != nil {
		t.Log("the list was taken out")
		return
	}
	list := TypicalValues()
	values, gaps := 0, 0
	for _, table := range list.Tables {
		for _, r := range table.Rows {
			for _, u := range r.U {
				if u == nil {
					gaps++
				} else if values++; *u < 0.05 || *u > 10 {
					t.Errorf("row %d: %g", r.Row, *u)
				}
			}
			if r.Names["de"] == "" || r.Names["en"] == "" || len(r.Kinds) == 0 {
				t.Errorf("row %d: %+v", r.Row, r)
			}
		}
	}
	if values != 245 || gaps != 72 {
		t.Errorf("%d values and %d gaps, the source has 245 and 72", values, gaps)
	}
	for _, x := range []struct {
		choice Choice
		want   float64
	}{{Choice{Table: 2, Row: 7, Class: "1958"}, 1.4}, {Choice{Table: 2, Row: 30, Class: "from2002"}, 0.85}, {Choice{Table: 3, Row: 1, Class: "to1978"}, 5}, {Choice{Table: 2, Row: 14, Class: "1995"}, 0.5}} {
		if u, _, err := list.Value(x.choice); err != nil || u != (Range{x.want, x.want}) {
			t.Errorf("%+v: %v %v, the source has %g", x.choice, u, err, x.want)
		}
	}
	if list.Source.Link == "" || list.Source.Licence == "" {
		t.Errorf("%+v", list.Source)
	}
}
