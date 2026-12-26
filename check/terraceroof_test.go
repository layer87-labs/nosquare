package check_test

import (
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/internal/houses"
)

// It hangs on the wall of a room and stands outside: the ceiling and the walls of the room are not its limits.
func TestTerraceRoofIsOutside(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", `elements:
  - {id: "e-new", type: "core:terrace_roof", object: "terrace-roof", placement: {host: {room: "r-living", edge: ["p-living-3", "p-living-4"]}, anchor: "p-living-3", align: "side", turn: 180}}
`)
	h.Add(houses.Row{"kind": "position", "target": "e-new", "along": 500, "height": -150, "depth": -360},
		houses.Row{"kind": "dimension", "target": "e-new", "param": "height", "value": 2900})
	for name, f := range findings(t, h) {
		if slices.Contains(f.Objects, "e-new") {
			t.Error(name)
		}
	}
}
