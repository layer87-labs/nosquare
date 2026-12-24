package building_test

import (
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func TestOneRowReplacesSeveral(t *testing.T) {
	const window, param = "op-kitchen-south", "outside_width_top"
	width := func(value int) houses.Row {
		return houses.Row{"kind": "dimension", "target": window, "param": param, "value": value, "sigma": 3}
	}
	h := houses.Example(t, "detached-house")
	h.Add(width(1900), width(1910), width(1920))
	add := func(row *canon.Node) *building.Building {
		t.Helper()
		b, _ := h.Derive()
		if _, err := b.Add(t.Context(), h, "2026-12-24-new", building.Replace(row, b.Values(window, param), "replaced by a new value"), building.AddOptions{Confirmed: true}); err != nil {
			t.Fatal(err)
		}
		b, _ = h.Derive()
		return b
	}
	row := &canon.Node{Kind: canon.Map}
	for _, f := range [][2]string{{"kind", "dimension"}, {"target", window}, {"param", param}, {"source", "survey"}} {
		row.Set(f[0], canon.NewString(f[1]))
	}
	row.Set("value", canon.NewNumber(1812))
	row.Set("sigma", canon.NewNumber(3))
	if left := add(row).Values(window, param); len(left) != 1 || left[0].Value.Number() != 1812 {
		t.Errorf("%+v", left)
	}
	if left := add(nil).Values(window, param); len(left) != 0 {
		t.Errorf("taken back, but there is still %+v", left)
	}
}
