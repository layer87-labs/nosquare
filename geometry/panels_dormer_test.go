package geometry_test

import (
	"encoding/json"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Panels on a roof with a dormer lie clear of it, and what closes the dormer, now and with its planned wall, is the same
// with them and without.
func TestPanelsBesideADormerWithAPlannedWall(t *testing.T) {
	var closing []string
	for _, panels := range []bool{false, true} {
		c := dormer(func(c *cottage) { c.state = "planned" })
		c.change = func(h *houses.House) {
			if !panels {
				return
			}
			if err := h.Write(t.Context(), "model/elements/solar.yaml", []byte(`elements:
  - {id: "e-solar", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "south", size: [1134, 1762], upright: true, gap: 20, edge: 200, clearance: 100}}
`)); err != nil {
				t.Fatal(err)
			}
		}
		_, r := c.build(t).Derive()
		x := houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer")
		text, err := json.Marshal([]any{x.Cheeks, x.CheeksPlanned, r.Geometry.Walls})
		if err != nil {
			t.Fatal(err)
		}
		closing = append(closing, string(text))
		if !panels {
			continue
		}
		if len(r.Geometry.Solar) != 1 || len(r.Geometry.Solar[0].Panels) == 0 {
			t.Fatal("no panels")
		}
		over := plane.PlanRing(x.Planes[0].Ring)
		for _, p := range r.Geometry.Solar[0].Panels {
			low, high := plane.PlanRing(p.Solid.Bottom).Bounds()
			from, to := over.Bounds()
			if low[0] < to[0] && high[0] > from[0] && low[1] < to[1] && high[1] > from[1] {
				t.Errorf("panel %d,%d lies in the dormer: %v to %v", p.Row, p.Column, low, high)
			}
		}
	}
	if closing[0] != closing[1] {
		t.Error("the panels change what closes the dormer")
	}
}
