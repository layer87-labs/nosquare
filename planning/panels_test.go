package planning_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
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

// A side in two pieces, and a second row that a slightly smaller edge would let in, are said beside the field.
func TestWhatKeepsPanelsAwayIsSaid(t *testing.T) {
	if f := field(t, house(t), south); f.Pieces != 0 || f.Closer != nil {
		t.Errorf("a side in one piece with three rows: %+v, %+v", f.Pieces, f.Closer)
	}
	files := house(t)
	const roof = "model/elements/roof.yaml"
	text := strings.Replace(string(files[roof]), "elements:\n", `  - {id: "p-m-1", kind: "roof"}
  - {id: "p-m-2", kind: "roof"}
elements:
`, 1)
	text = strings.Replace(text, `{id: "south", points: ["p-roof-1", "p-roof-2", "p-roof-3", "p-roof-4"]`, `{id: "above", points: ["p-m-1", "p-m-2", "p-roof-3", "p-roof-4"]}
      - {id: "south", points: ["p-roof-1", "p-roof-2", "p-m-2", "p-m-1"]`, 1)
	files[roof] = []byte(text)
	files["observations/more.jsonl"] = []byte(`{"id": "o-m-1", "kind": "coordinate", "at": "p-m-1", "value": [-300, 2704.7, 6260], "sigma": 5, "source": "survey"}
{"id": "o-m-2", "kind": "coordinate", "at": "p-m-2", "value": [11020, 2704.7, 6260], "sigma": 5, "source": "survey"}
`)
	// 4104 mm up the slope and two rows of 3544: they have their place with 280 mm to the edges, and not with 300
	f := field(t, files, south)
	if f.Pieces != 2 || f.Closer == nil || f.Closer.Edge != 280 || f.Closer.More <= 0 {
		t.Errorf("%d pieces, %+v", f.Pieces, f.Closer)
	}
}

func TestNamesAndShares(t *testing.T) {
	var names []string
	for n := range 12 {
		names = append(names, fmt.Sprintf("T%d", n+1))
	}
	for want, got := range map[string]string{
		"T1, T2, T3, T4, T5, T6, T7, T8, T9, T10 and 2 more":    planning.Names("en", names),
		"T1, T2, T3, T4, T5, T6, T7, T8, T9, T10 und 2 weitere": planning.Names("de", names),
		"T1, T2":                      planning.Names("en", names[:2]),
		strings.Repeat("ü", 60) + "…": planning.Names("en", []string{strings.Repeat("ü", 90)}),
		"0":                           planning.Percent("en", 0), "less than 1": planning.Percent("en", 0.002), "weniger als 1": planning.Percent("de", 0.002), "1": planning.Percent("en", 0.01), "23": planning.Percent("en", 0.234),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
