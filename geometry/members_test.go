package geometry_test

import (
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

func TestARowOfMembersIsNoBetterKnownThanItsSpacing(t *testing.T) {
	const (
		file    = "observations/plan.jsonl"
		spacing = `"target": "e-rafters-south", "param": "spacing", "value": 750, "sigma": 5, "instrument": "plan", "source": "plan"`
	)
	for source, want := range map[string]geometry.Provenance{"assumption": observation.Assumed, "plan": observation.Plan, "survey": observation.Plan} {
		h := houses.Example(t, "detached-house") // the points of the rafters come from a plan
		h.Edit(file, spacing, `"target": "e-rafters-south", "param": "spacing", "value": 750, "sigma": 5, "source": "`+source+`"`)
		_, r := h.Derive()
		if got := houses.By(t, r.Geometry.Elements, func(e *geometry.Element) string { return e.ID }, "e-rafters-south").Provenance; got != want {
			t.Errorf("spacing from %s: the row is %s, want %s", source, got, want)
		}
	}
}
