package geometry_test

import (
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// Without the rest of the building the heights of the storeys come out as Derive has them.
func TestStoreyHeightsAreThoseOfTheGeometry(t *testing.T) {
	t.Parallel()
	for name, h := range map[string]*houses.House{
		"detached": houses.Example(t, "detached-house"), "terraced": houses.Example(t, "terraced-house"), "office": houses.Example(t, "office"),
		"one missing": houses.WithoutHeight(t, "detached-house", "s-upper"),
		"from room to room": func() *houses.House {
			h := houses.WithoutHeight(t, "detached-house", "s-upper")
			h.Add(houses.Row{"kind": "level_transfer", "from": "p-hall-2", "to": "p-landing-1", "value": 2790})
			return h
		}(),
	} {
		b, r := h.Derive()
		got, err := geometry.StoreyHeights(t.Context(), b, b.Observations)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range r.Geometry.Storeys {
			at, known := got[s.ID]
			if known != (s.Elevation.Value != nil) || known && math.Abs(at-*s.Elevation.Value) > 0.1 {
				t.Errorf("%s, %s: %v %v, want %+v", name, s.ID, at, known, s.Elevation)
			}
		}
	}
}
