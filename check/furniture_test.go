package check_test

import (
	"context"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// The kitchen of the detached house has a corner bench with a table and two chairs under it, and nothing to complain.
func TestFurnitureInTheWay(t *testing.T) {
	const table, chair = "o-2026-01-12-objects-004", "o-2026-01-12-objects-007"
	position := func(id, before string, along, depth float64) houses.Row {
		return houses.Row{"kind": "position", "target": id, "supersedes": before, "along": along, "height": 0, "depth": depth, "sigma": 10}
	}
	size := func(id, param string, value float64) houses.Row {
		return houses.Row{"kind": "dimension", "target": id, "param": param, "value": value}
	}
	for _, c := range []struct {
		name  string
		rows  []houses.Row
		rule  string
		value float64
		with  []string
	}{
		{name: "as it is"},
		// the legs begin 410 mm from the wall, the seat of the bench ends at 450 and is 30 thick
		{"table leg in the bench", []houses.Row{position("e-table-1", table, 560, 380)}, "objects_overlap", 30, []string{"e-corner-bench-1", "e-table-1"}},
		// it is 450 wide and stands 200 mm in front of the door to the utility room
		{"chair in front of the door", []houses.Row{position("e-chair-1", chair, 2400, 700)}, "object_blocks_door", 450, []string{"e-chair-1", "op-kitchen-utility"}},
		{"bench longer than the room", []houses.Row{{"kind": "dimension", "target": "e-corner-bench-1", "param": "width", "value": 3595,
			"supersedes": "o-2026-01-12-objects-003"}}, "fixture_through_surface", 200, []string{"e-corner-bench-1", "walls"}},
		{"shelf through the ceiling", []houses.Row{size("e-shelf-1", "height", 2600)}, "fixture_through_surface", 100, []string{"e-shelf-1", "ceiling"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			h.Add(c.rows...)
			b, r := h.Derive()
			found, err := check.Run(context.Background(), b, r, r.Geometry.InputHash)
			if err != nil {
				t.Fatal(err)
			}
			hit := false
			for _, f := range found {
				if c.rule != "" && f.Rule == c.rule && slices.Equal(f.Objects, c.with) {
					hit = true
					if *f.Value != c.value {
						t.Errorf("%v, want %v", *f.Value, c.value)
					}
				} else if c.rule == "" && f.Rule != "found_open_end" { // the example has two lines that lead nobody knows where
					t.Error(f)
				}
			}
			if c.rule != "" && !hit {
				t.Errorf("not found: %v", found)
			}
		})
	}
}
