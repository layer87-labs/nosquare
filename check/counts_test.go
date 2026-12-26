package check_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// A file from elsewhere can say 2.5 steps or 1.5 bowls. The check names both; entering them is refused.
func TestCountsAreWholeNumbers(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", `elements:
  - {id: "e-new", type: "core:step", object: "steps", placement: {host: {room: "r-kitchen", edge: ["p-kitchen-1", "p-kitchen-2"]}, anchor: "p-kitchen-2", align: "side"}}
`)
	h.Add(houses.Row{"kind": "position", "target": "e-new", "along": 1000, "height": 0, "depth": 0})
	b, _ := h.Derive()
	var basin string
	for _, s := range b.Systems {
		for _, n := range s.Nodes {
			if n.Type == "plumb:basin" {
				basin = n.ID
			}
		}
	}
	rows := []houses.Row{
		{"kind": "dimension", "target": "e-new", "param": "risers", "value": 2.5, "sigma": 1},
		{"kind": "property", "target": basin, "param": "plumb.bowls", "value": 1.5, "source": "statement"},
	}
	for _, row := range rows {
		if _, err := b.Add(t.Context(), h, "2026-01-20-x", []*canon.Node{rowOf(t, row)}, building.AddOptions{Confirmed: true}); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "is no whole number") {
			t.Errorf("%v: %v", row, err)
		}
	}
	h.Add(rows...)
	var found []string
	for _, f := range findings(t, h) {
		if f.Rule == "count_not_whole" {
			found = append(found, f.Objects...)
		}
	}
	slices.Sort(found)
	want := []string{basin, "e-new"}
	slices.Sort(want)
	if !slices.Equal(found, want) {
		t.Errorf("the check names %v", found)
	}
}

func rowOf(t *testing.T, row houses.Row) *canon.Node {
	t.Helper()
	result := &canon.Node{Kind: canon.Map}
	for _, key := range slices.Sorted(maps.Keys(row)) {
		value, err := canon.FromValue(row[key])
		if err != nil {
			t.Fatal(err)
		}
		result.Set(key, value)
	}
	return result
}
