package geometry_test

import (
	"maps"
	"slices"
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

func TestStepsSayWhatNobodyEntered(t *testing.T) {
	g := furnish(t, stepsInKitchen, measured("e-steps", map[string]float64{"width": 1200, "height": 540})...)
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
	g := furnish(t, `  - {id: "e-a", type: "core:table", object: "table", placement: `+kitchenWall+`}}
`, measured("e-a", nil)...)
	if e := element(t, g, "e-a"); e.Assumed != nil || e.Steps != nil || g.Version == "1.10" || !g.Movable(e) {
		t.Errorf("%v %v in version %s", e.Assumed, e.Steps, g.Version)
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
