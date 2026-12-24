package geometry_test

import (
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

// The source of a size stands beside its numbers, so it covers them and nothing else.
func TestSourceOfASizeCoversItsNumbers(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.DropLines("observations/2026-01-10-a.jsonl", `"target": "e-parlour-beam", "param": "underside"`)
	b, r := h.Derive()
	beam := houses.By(t, r.Geometry.Elements, func(e *geometry.Element) string { return e.ID }, "e-parlour-beam")
	if beam.SizeProvenance != observation.Survey {
		t.Errorf("width and height of the beam were measured, its size is %q", beam.SizeProvenance)
	}
	if got := geometry.Sources(b)("e-parlour-beam", "underside"); got != observation.Assumed {
		t.Errorf("nobody measured the underside, it is %q", got)
	}

	h = houses.Example(t, "detached-house")
	garden := h.Text("observations/2026-04-18-garden.jsonl")
	id := func(o *geometry.SiteObject) string { return o.ID }
	_, r = h.Derive()
	if garage := houses.By(t, r.Geometry.Site.Objects, id, "e-garage"); garage.SizeProvenance != observation.Survey {
		t.Errorf("all of the garage was measured, its size is %q", garage.SizeProvenance)
	}
	for _, line := range strings.Split(garden, "\n") {
		if strings.Contains(line, `"p-garage-`) {
			h.Edit("observations/2026-04-18-garden.jsonl", line, strings.Replace(line, `"source": "survey"`, `"source": "plan"`, 1))
		}
	}
	_, r = h.Derive()
	garage := houses.By(t, r.Geometry.Site.Objects, id, "e-garage")
	if garage.SizeProvenance != observation.Plan {
		t.Errorf("width and depth of the garage are from a plan (%s), its size is %q", garage.Provenance, garage.SizeProvenance)
	}
}
