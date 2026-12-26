package geometry_test

import (
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// glazedDoor is a door of the detached house with something said about its glass.
func glazedDoor(t *testing.T, said map[string]any, sizes ...float64) (*geometry.Geometry, *geometry.Opening) {
	t.Helper()
	h := houses.Example(t, "detached-house")
	for key, value := range said {
		h.Add(houses.Row{"kind": "property", "target": "op-study-door", "param": key, "value": value})
	}
	for i, size := range sizes {
		h.Add(houses.Row{"kind": "dimension", "target": "op-study-door", "param": geometry.DoorGlassMeasures[i], "value": size})
	}
	_, r := h.Derive()
	return r.Geometry, houses.By(t, r.Geometry.Openings, func(o *geometry.Opening) string { return o.ID }, "op-study-door")
}

func TestGlassInADoor(t *testing.T) {
	_, plain := glazedDoor(t, nil)
	wide, high := *plain.Width.Value, *plain.Height.Value
	for _, c := range []struct {
		name  string
		said  any
		sizes []float64
		panes int
	}{
		{"nothing said", nil, nil, -1},
		{"none", "none", nil, -1},
		{"a pane without its size", "part", nil, 0},
		{"a pane without its place", "part", []float64{400, 1200}, 0},
		{"a pane", "part", []float64{400, 1200, 600}, 1},
		{"a pane wider than the door", "part", []float64{wide, 1200, 600}, 0},
		{"a pane higher than the door", "part", []float64{400, high, 600}, 0},
		{"the whole door", "full", nil, 1},
	} {
		said := map[string]any{"core.glazing": "double"}
		if c.said != nil {
			said[geometry.DoorGlassKey] = c.said
		}
		g, door := glazedDoor(t, said, c.sizes...)
		if c.panes < 0 {
			if door.Glass != nil || g.Version == "1.10" {
				t.Errorf("%s: %+v in version %s", c.name, door.Glass, g.Version)
			}
			continue
		}
		if door.Glass == nil || door.Glass.Kind != c.said || len(door.Glass.Panes) != c.panes || g.Version != "1.10" {
			t.Errorf("%s: %+v in version %s", c.name, door.Glass, g.Version)
			continue
		}
		if c.name == "a pane" {
			if p := door.Glass.Panes[0]; p[2]-p[0] != 400 || p[0]+p[2] < wide-0.2 || p[0]+p[2] > wide+0.2 || p[1] != 600 || p[3] != 1800 {
				t.Errorf("the pane is at %v in a door of %v", p, wide)
			}
		}
	}
}
