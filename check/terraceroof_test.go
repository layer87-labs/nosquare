package check_test

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// It hangs on the wall of a room and stands outside: the ceiling and the walls of the room are not its limits.
func TestTerraceRoofIsOutside(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", `elements:
  - {id: "e-new", type: "core:terrace_roof", object: "terrace-roof", placement: {host: {room: "r-living", edge: ["p-living-1", "p-living-2"]}, anchor: "p-living-1", align: "side", turn: 180}}
`)
	h.Add(houses.Row{"kind": "position", "target": "e-new", "along": 500, "height": -150, "depth": -360},
		houses.Row{"kind": "dimension", "target": "e-new", "param": "height", "value": 2900})
	_, r := h.Derive()
	roof := houses.By(t, r.Geometry.Elements, func(e *geometry.Element) string { return e.ID }, "e-new")
	for _, s := range r.Geometry.ObjectSolids(roof) {
		for _, p := range slices.Concat(s.Bottom, s.Top) {
			if p[1] > 5 { // the house begins at 0
				t.Fatalf("a corner in the house, at %v", p)
			}
		}
	}
	for name, f := range findings(t, h) {
		if slices.Contains(f.Objects, "e-new") {
			t.Error(name)
		}
	}
}
