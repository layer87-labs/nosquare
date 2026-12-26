package planning_test

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/planning"
)

func field(t *testing.T, files map[string][]byte, id string) planning.Field {
	t.Helper()
	b, g := derive(t, files)
	list := planning.List(b, g.Geometry, "en")
	i := slices.IndexFunc(list.Panels, func(f planning.Field) bool { return f.ID == id })
	if i < 0 {
		t.Fatalf("%s is not planned, but %+v", id, list.Panels)
	}
	if list.PanelsNote == "" {
		t.Error("nothing says what has not been looked at")
	}
	return list.Panels[i]
}

func TestPlanPanelsTakeSomeAwayAndBuildThem(t *testing.T) {
	t.Parallel()
	files := house(t)
	files, done := apply(t, files, planning.Request{Panels: &planning.Panels{Roof: "e-roof", Plane: "north", Width: ptr(1134), Length: ptr(1762), Power: ptr(400)}})
	id := done.Created[0]
	f := field(t, files, id)
	if f.Where != "faces north-west" || !f.Upright || f.Edge != 300 || f.Clearance != 200 || f.Gap != 20 || len(f.KeptFree) != 2 {
		t.Errorf("%+v", f)
	}
	all := f.Count
	if all < 20 || all > 25 || *f.Kilowatts != float64(all)*0.4 {
		t.Errorf("%d panels with %v kW", all, *f.Kilowatts)
	}
	at := [2]int{f.Rows[0].Row, f.Rows[0].Columns[0]}
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: id, TakeAway: [][2]int{at}}})
	if f = field(t, files, id); f.Count != all-1 || !slices.Equal(f.Without, [][2]int{at}) {
		t.Errorf("%d of %d panels are left, without %v", f.Count, all, f.Without)
	}
	if err := refused(t, files, planning.Request{Panels: &planning.Panels{ID: id, TakeAway: [][2]int{at}}}); err == nil {
		t.Error("the same panel was taken away twice")
	}
	// the power is no layout: the place stays empty
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: id, Power: ptr(450)}})
	if f = field(t, files, id); f.Count != all-1 || *f.Power != 450 {
		t.Errorf("%+v", f)
	}
	again, _ := apply(t, files, planning.Request{Panels: &planning.Panels{ID: id, PutBack: [][2]int{at}}})
	if f = field(t, again, id); f.Count != all || len(f.Without) != 0 {
		t.Errorf("%+v", f)
	}
	// lying they have other rows, but the place on the roof stays empty
	flat := false
	again, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: id, Upright: &flat}})
	if f = field(t, again, id); len(f.Without) == 0 && f.Unmet == 0 || f.Upright {
		t.Errorf("%+v", f)
	}
	if f.Basis != "plan" {
		t.Errorf("the corners of the roof come from a plan, it says %q", f.Basis)
	}

	built, _ := apply(t, files, planning.Request{Built: []string{id}})
	b, g := derive(t, built)
	if b.Element(id).State.Or() != building.Existing || slices.Contains(planning.Planned(b), id) || len(g.Geometry.Solar) != 2 {
		t.Error("the panels are not there")
	}
	if err := refused(t, built, planning.Request{Remove: []string{id}}); err == nil {
		t.Error("built panels were dropped as if they were planned")
	}
	gone, _ := apply(t, files, planning.Request{Remove: []string{id}})
	if _, there := gone["model/elements/planned-panels.yaml"]; there {
		t.Error("an empty file is left")
	}
	// what somebody wrote into a file of their own can be changed and dropped as well
	files, _ = apply(t, house(t), planning.Request{Panels: &planning.Panels{ID: "e-solar-1", Edge: ptr(500), Name: "South side"}})
	if f = field(t, files, "e-solar-1"); f.Edge != 500 || f.Name != "South side" {
		t.Errorf("%+v", f)
	}
	files, _ = apply(t, files, planning.Request{Discard: true})
	if b, _ := derive(t, files); len(planning.Planned(b)) != 0 {
		t.Error("something is planned still")
	}
}

func TestSidesOfTheRoof(t *testing.T) {
	b, g := derive(t, house(t))
	names := func() (all []string) {
		for _, s := range planning.Slopes(b, g.Geometry, "en") {
			all = append(all, s.Name)
		}
		return all
	}
	if got := names(); !slices.Equal(got, []string{"faces south-east", "faces north-west"}) {
		t.Error(got)
	}
	g.Geometry.Building.North = nil // nobody knows: no direction is made up
	if got := names(); !slices.Equal(got, []string{"sloping side (1)", "sloping side (2)"}) {
		t.Error(got)
	}
}

func TestPanelsNobodyCouldLayAreRefused(t *testing.T) {
	t.Parallel()
	files := house(t)
	for what, p := range map[string]planning.Panels{
		"no size":       {Roof: "e-roof", Plane: "south"},
		"no such plane": {Roof: "e-roof", Plane: "west", Width: ptr(1000), Length: ptr(1700)},
		"a wall":        {Roof: "e-solar-1", Plane: "south", Width: ptr(1000), Length: ptr(1700)},
		"tiny":          {Roof: "e-roof", Plane: "south", Width: ptr(10), Length: ptr(1700)},
		"negative edge": {Roof: "e-roof", Plane: "south", Width: ptr(1000), Length: ptr(1700), Edge: ptr(-1)},
		"no power":      {Roof: "e-roof", Plane: "south", Width: ptr(1000), Length: ptr(1700), Power: ptr(0)},
		"single ones":   {Roof: "e-roof", Plane: "south", Width: ptr(1000), Length: ptr(1700), TakeAway: [][2]int{{1, 1}}},
		"unknown":       {ID: "e-roof", Edge: ptr(100)},
	} {
		if err := refused(t, files, planning.Request{Panels: &p}); err == nil {
			t.Error(what, "was taken")
		}
	}
}

// Built panels stay as they are when another field is planned beside them or an older one is dropped.
func TestBuiltPanelsDoNotChangeWithThePlan(t *testing.T) {
	t.Parallel()
	solids := func(files map[string][]byte, id string) (result []geometry.Point3) {
		_, g := derive(t, files)
		for _, f := range g.Geometry.Solar {
			for _, p := range f.Panels {
				if f.ID == id {
					result = append(result, p.Solid.Top[0])
				}
			}
		}
		return result
	}
	files := house(t)
	files, one := apply(t, files, planning.Request{Panels: &planning.Panels{Roof: "e-roof", Plane: "north", Width: ptr(1134), Length: ptr(1762)}})
	files, two := apply(t, files, planning.Request{Panels: &planning.Panels{Roof: "e-roof", Plane: "north", Width: ptr(600), Length: ptr(900)}})
	planned := solids(files, two.Created[0])
	files, _ = apply(t, files, planning.Request{Built: two.Created})
	near := func(when string) {
		t.Helper()
		now := solids(files, two.Created[0])
		if len(now) != len(planned) || len(now) == 0 {
			t.Fatalf("%s: %d panels, there were %d", when, len(now), len(planned))
		}
		for i := range now {
			for k := range 3 {
				if math.Abs(now[i][k]-planned[i][k]) > 0.3 {
					t.Fatalf("%s: panel %d went from %v to %v", when, i, planned[i], now[i])
				}
			}
		}
	}
	near("built")
	files, _ = apply(t, files, planning.Request{Remove: one.Created})
	near("the first field is gone")
	apply(t, files, planning.Request{Panels: &planning.Panels{Roof: "e-roof", Plane: "north", Width: ptr(1134), Length: ptr(1762)}})
	near("another one is planned")
}

func TestRaftersBelowPanelsAreNamedWithTheirSource(t *testing.T) {
	t.Parallel()
	b, g := derive(t, house(t))
	rafters := func(g *geometry.Geometry, lang string) *planning.Rafters {
		list := planning.List(b, g, lang)
		return list.Panels[slices.IndexFunc(list.Panels, func(f planning.Field) bool { return f.ID == "e-solar-1" })].Rafters
	}
	if x := rafters(g.Geometry, "en"); x == nil || x.Text != "14 rafters below the panels, 750 mm from middle to middle (read off a plan), first one 790 mm from the left edge of the roof (read off a plan)" || len(x.Rows) != 1 || len(x.Rows[0].Steps) != 15 || x.Note != planning.RaftersNote {
		t.Errorf("%+v", x)
	}
	bare := *g.Geometry
	bare.Elements = slices.DeleteFunc(slices.Clone(bare.Elements), func(e *geometry.Element) bool { return e.Type == "core:rafter" })
	if x := rafters(&bare, "en"); x == nil || x.Recorded || x.Text != planning.RaftersMissing || len(x.Rows) != 0 {
		t.Errorf("without rafters: %+v", x)
	}
	if x := rafters(&bare, "de"); x == nil || !strings.HasPrefix(x.Text, "Sparren: nicht eingegeben") || x.Note == planning.RaftersNote {
		t.Errorf("without rafters, German: %+v", x)
	}
}

func TestAWideGapIsNoSpacing(t *testing.T) {
	t.Parallel()
	b, r := houses.TwoWings(t).Derive()
	const want = "12 rafters below the panels, 820 mm from middle to middle (measured), once 5400 mm (no rafter recorded between, measured), first one 340 mm from the left edge of the roof (read off a plan)"
	if x := planning.List(b, r.Geometry, "en").Panels[0]; x.ID != "e-solar-main-south" || x.Rafters.Text != want {
		t.Errorf("%s: %s", x.ID, x.Rafters.Text)
	}
}

func TestRaftersThatAreNotARowSaySo(t *testing.T) {
	t.Parallel()
	b, example := derive(t, house(t))
	for name, want := range map[string]string{
		"a rafter in two pieces with a window between them": "one rafter below the panels, first one 7900 mm from the left edge of the roof (read off a plan)",
		"a row turned by 4.7 degrees":                       "Rafters lie below the panels, but all of them run at an angle to this side of the roof, such as at a hip or a valley. They have no distance here.",
		"a row turned by 2.4 degrees":                       "14 rafters below the panels, 750 mm from middle to middle (measured), first one 892 mm from the left edge of the roof (read off a plan). Not all run quite straight: from one end to the other up to 203 mm. The distances hold halfway between their ends",
		"straight ones and one at an angle":                 "5 rafters below the panels, 750 mm from middle to middle (read off a plan), first one 790 mm from the left edge of the roof (read off a plan). More of them below the panels run at an angle, such as at a hip or a valley, and have no distance here",
		"two rows one above the other":                      "24 rafters below the panels, 800 mm from middle to middle (measured), first one 1100 mm from the left edge of the roof (read off a plan). They lie in 2 rows one above the other, each with places of its own",
		"a planned one among them":                          "15 rafters below the panels, 1 of them only planned, 340–750 mm from middle to middle (read off a plan), first one 790 mm from the left edge of the roof (read off a plan)",
		"a single one":                                      "one rafter below the panels, first one 5300 mm from the left edge of the roof (read off a plan)",
	} {
		g, id := houses.RaftersBelowPanels(t, example.Geometry, name)
		list := planning.List(b, g, "en")
		if x := list.Panels[slices.IndexFunc(list.Panels, func(f planning.Field) bool { return f.ID == id })].Rafters; x == nil || x.Text != want {
			t.Errorf("%s: %+v\nwant %s", name, x, want)
		}
	}
}

// crowded has 93 rafters on the south side instead of 15.
func crowded(g *geometry.Geometry) *geometry.Geometry {
	many := *g
	many.Elements = slices.Clone(g.Elements)
	for i, e := range many.Elements {
		if e.ID != "e-rafters-south" {
			continue
		}
		x := *e
		x.Solids = nil
		for n := range 93 { // 95 mm apart
			solid := geometry.Solid{Role: e.Solids[0].Role, Bottom: slices.Clone(e.Solids[0].Bottom), Top: slices.Clone(e.Solids[0].Top)}
			for _, ring := range [][]geometry.Point3{solid.Bottom, solid.Top} {
				for k := range ring {
					ring[k][0] += 700 + 95*float64(n)
				}
			}
			x.Solids = append(x.Solids, solid)
		}
		x.Count = len(x.Solids)
		many.Elements[i] = &x
	}
	return &many
}

func TestVeryManyRaftersAreSummedUp(t *testing.T) {
	t.Parallel()
	files := house(t)
	const solar = "model/elements/solar.yaml"
	places := ""
	for i := range 8 {
		places += fmt.Sprintf("[%d, 3500], ", 400+1160*i)
	}
	text := "elements:\n"
	for i := range 60 {
		text += fmt.Sprintf("  - id: \"e-solar-%d\"\n    type: \"core:solar_panels\"\n    state: \"planned\"\n    panels: {roof: \"e-roof\", plane: \"south\", size: [1134, 1762], upright: true, gap: 20, edge: 300, clearance: 200, places: [%s]}\n", i+1, strings.TrimSuffix(places, ", "))
	}
	before := files[solar]
	files[solar] = []byte(text)
	b, r := derive(t, files)
	list := planning.List(b, crowded(r.Geometry), "en")
	text = list.Panels[0].Rafters.Text
	if len(list.Panels) != 60 || !strings.HasPrefix(text, "93 rafters") || len(list.Panels[0].Rafters.Under) != 93 {
		t.Fatalf("%d fields, %q", len(list.Panels), text)
	}
	if err := list.Shorten(40_000, "en"); err != nil {
		t.Fatal(err)
	}
	for _, f := range list.Panels {
		if x := f.Rafters; !x.Recorded || x.Text != text || x.Under != nil || x.Rows != nil {
			t.Fatalf("%+v", x)
		}
	}
	data, err := json.Marshal(list.Panels)
	if err != nil || list.RaftersLeftOut == "" || len(data) > 110_000 || strings.Contains(string(data), `"under"`) {
		t.Errorf("%d bytes, said: %q, %v", len(data), list.RaftersLeftOut, err)
	}

	files[solar] = before
	b, r = derive(t, files)
	few := planning.List(b, r.Geometry, "en")
	if err := few.Shorten(40_000, "en"); err != nil || few.RaftersLeftOut != "" || len(few.Panels[0].Rafters.Under) != 14 {
		t.Errorf("a usual house is shortened: %v", err)
	}
}

func TestBattensBelowPanelsAreNamedWithWhatIsMissing(t *testing.T) {
	t.Parallel()
	b, r := houses.TwoWings(t).Derive()
	for id, want := range map[string]struct {
		missing bool
		text    string
	}{
		"e-solar-main-south": {false, "Battens: 30 mm thick (measured), 50 mm wide (measured), 340 mm from one to the next (measured)."},
		"e-solar-wing-east":  {true, "Battens: 30 mm thick (assumed), width not entered, spacing not entered."},
		"e-solar-gable-west": {true, "the layers of this side of the roof are not entered"},
	} {
		list := planning.List(b, r.Geometry, "en")
		x := list.Panels[slices.IndexFunc(list.Panels, func(f planning.Field) bool { return f.ID == id })].Battens
		if x == nil || x.Missing != want.missing || !strings.Contains(strings.Join(x.Text, " "), want.text) || strings.Contains(strings.Join(x.Text, " "), "entered with the layers") != want.missing {
			t.Errorf("%s: %+v", id, x)
		}
	}
}
