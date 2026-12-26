package geometry_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

const stepsInKitchen = `  - {id: "e-steps", type: "core:step", object: "steps", placement: ` + kitchenWall + `}}
`

func measured(target string, sizes map[string]float64) []houses.Row {
	rows := []houses.Row{{"kind": "position", "target": target, "along": 0, "height": 0, "depth": 0}}
	for _, param := range slices.Sorted(maps.Keys(sizes)) {
		rows = append(rows, houses.Row{"kind": "dimension", "target": target, "param": param, "value": sizes[param]})
	}
	return rows
}

// withoutEaves is the detached house with a roof of glass. The cut of its eaves is new in format 1.10 as well; without it
// the file is written as 1.10 only for what a test adds.
func withoutEaves(t *testing.T) *houses.House {
	t.Helper()
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/roof.yaml", `"core:roof"`, `"core:skylight"`)
	if _, r := h.Derive(); r.Geometry.Version == "1.10" {
		t.Fatal("the house itself needs format 1.10")
	}
	return h
}

func TestStepsSayWhatNobodyEntered(t *testing.T) {
	g := furnishHouse(t, withoutEaves(t), stepsInKitchen, measured("e-steps", map[string]float64{"width": 1200, "height": 540})...)
	e := element(t, g, "e-steps")
	if !slices.Equal(e.Assumed, []string{"depth", "risers", "landing"}) || g.Version != "1.10" {
		t.Errorf("not entered: %v in version %s", e.Assumed, g.Version)
	}
	if e.Steps == nil || e.Steps.Risers != 3 || e.Steps.Rise != 180 || e.Steps.Going == nil || *e.Steps.Going != 300 || e.Steps.Landing != 900 {
		t.Fatalf("%+v", e.Steps)
	}
	room := houses.By(t, g.Rooms, func(r *geometry.Room) string { return r.ID }, "r-kitchen")
	if !room.ClearHeight.Determined || e.Steps.ClearHeight == nil || *e.Steps.ClearHeight != room.ClearHeight.Min-540 {
		t.Errorf("clear height above the landing %v in a room of %+v", e.Steps.ClearHeight, room.ClearHeight)
	}

	all := map[string]float64{"width": 1200, "depth": 2100, "height": 720, "risers": 4, "landing": 1200}
	e = element(t, furnish(t, stepsInKitchen, measured("e-steps", all)...), "e-steps")
	if e.Assumed != nil || e.Steps.Risers != 4 || e.Steps.Rise != 180 || *e.Steps.Going != 300 || e.Steps.Landing != 1200 {
		t.Errorf("all measures entered: %v %+v", e.Assumed, e.Steps)
	}
}

func TestFurnitureIsWrittenAsBefore(t *testing.T) {
	g := furnishHouse(t, withoutEaves(t), `  - {id: "e-a", type: "core:table", object: "table", placement: `+kitchenWall+`}}
`, measured("e-a", nil)...)
	e := element(t, g, "e-a")
	if g.Version == "1.10" || g.BuiltIn(e) {
		t.Errorf("built in %v in version %s", g.BuiltIn(e), g.Version)
	}
	text, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"assumed":`, `"fixed":`, `"steps":`} {
		if strings.Contains(string(text), key) {
			t.Errorf("%s in %s", key, text)
		}
	}
}

func TestNoClearHeightBelowAnUnknownCeiling(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", "elements:\n"+stepsInKitchen)
	h.DropLines("observations/plan.jsonl", `"clear_height", "at": "p-kitchen-1"`)
	h.Add(measured("e-steps", nil)...)
	_, r := h.Derive()
	room := houses.By(t, r.Geometry.Rooms, func(r *geometry.Room) string { return r.ID }, "r-kitchen")
	if e := element(t, r.Geometry, "e-steps"); room.ClearHeight.Determined || e.Steps == nil || e.Steps.ClearHeight != nil {
		t.Errorf("%+v in a room of %+v", e.Steps, room.ClearHeight)
	}
}

func TestPartitionIsNoFurnitureAndLeavesTheRoomAlone(t *testing.T) {
	before := houses.Example(t, "detached-house")
	_, plain := before.Derive()
	for kind, template := range map[string]string{"core:partition": "partition", "core:shower_screen": "shower-screen"} {
		g := furnishHouse(t, withoutEaves(t), `  - {id: "e-a", type: "`+kind+`", object: "`+template+`", placement: `+kitchenWall+`}}
`, measured("e-a", map[string]float64{"depth": 1400})...)
		e := element(t, g, "e-a")
		if !g.BuiltIn(e) || e.Steps != nil || e.Size[1] != 1400 || !slices.Equal(e.Assumed, []string{"width", "height"}) || g.Version != "1.10" {
			t.Errorf("%s: %+v in version %s", kind, e, g.Version)
		}
		if len(g.Rooms) != len(plain.Geometry.Rooms) || len(g.Walls) != len(plain.Geometry.Walls) {
			t.Fatalf("%s changes the number of rooms or walls", kind)
		}
		for i, r := range g.Rooms {
			if *r.Area.Value != *plain.Geometry.Rooms[i].Area.Value {
				t.Errorf("%s changes the floor area of %s", kind, r.ID)
			}
		}
	}
}

// What somebody said, built in or to be carried away, counts more than the type.
func TestFixedSaysWhetherAnObjectIsPartOfTheHouse(t *testing.T) {
	for _, c := range []struct {
		kind, template, fixed string
		movable               bool
		group                 string
	}{
		{"core:object", "box", "", true, "furniture"},
		{"core:object", "box", ", fixed: true", false, "fixed"},
		{"core:partition", "partition", ", fixed: false", true, "furniture"},
		{"core:step", "steps", ", fixed: false", true, "furniture"},
		{"core:partition", "partition", ", fixed: true", false, "fixed"},
	} {
		g := furnishHouse(t, withoutEaves(t), `  - {id: "e-a", type: "`+c.kind+`", object: "`+c.template+`"`+c.fixed+`, placement: `+kitchenWall+`}}
`, measured("e-a", nil)...)
		e := element(t, g, "e-a")
		if g.BuiltIn(e) == c.movable || g.Group(e) != c.group || c.movable == (e.Assumed != nil) || (c.fixed != "") != (e.Fixed != nil) {
			t.Errorf("%s%s: group %s, assumed %v, fixed %v", c.kind, c.fixed, g.Group(e), e.Assumed, e.Fixed)
		}
		if (g.Version == "1.10") != (c.fixed != "") {
			t.Errorf("%s%s: version %s", c.kind, c.fixed, g.Version)
		}
	}
}

// Two people counted differently: that is no half step. Who wrote 2.5 gets no steps, and the check says why.
func TestCountedStepsStayWhole(t *testing.T) {
	for _, c := range []struct {
		counts []float64
		steps  int
	}{{[]float64{3, 4}, 4}, {[]float64{2.5}, 0}, {[]float64{2.5, 3.5}, 0}} {
		var rows []houses.Row
		for _, n := range c.counts {
			rows = append(rows, houses.Row{"kind": "dimension", "target": "e-a", "param": "risers", "value": n, "sigma": 1})
		}
		g := furnish(t, `  - {id: "e-a", type: "core:step", object: "steps", placement: `+kitchenWall+`}}
`, append(rows, houses.Row{"kind": "position", "target": "e-a", "along": 1000, "height": 0, "depth": 0})...)
		got := 0
		for _, e := range g.Elements {
			if e.ID == "e-a" && e.Steps != nil {
				got = e.Steps.Risers
			}
		}
		if got != c.steps {
			t.Errorf("%v: %d steps, expected %d", c.counts, got, c.steps)
		}
	}
}
