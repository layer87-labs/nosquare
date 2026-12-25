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

// The place of a niche and of a roof window counts from the corner and from the floor: whoever only told one of the two
// told the place. How large it is, is another matter.
func TestSourceOfAPlaceOnTheWall(t *testing.T) {
	t.Parallel()
	const windows = "observations/2026-12-12-roof-windows.jsonl"
	place := func(id, told string) (provenance, size observation.Provenance) {
		h := houses.Example(t, "detached-house")
		h.Edit("model/elements/furniture.yaml", "elements:\n", `elements:
  - id: "e-niche-1"
    type: "core:niche"
    placement: {host: {room: "r-kitchen", edge: ["p-kitchen-3", "p-kitchen-4"]}, anchor: "p-kitchen-3"}
`)
		for param, value := range map[string]float64{"offset": 100, "sill_height": 200, "width": 400, "height": 500, "depth": 100} {
			source := "survey"
			if param == told {
				source = "statement"
			}
			h.Add(houses.Row{"kind": "dimension", "target": "e-niche-1", "param": param, "value": value, "sigma": 5, "source": source})
		}
		for _, line := range strings.Split(h.Text(windows), "\n") {
			if strings.Contains(line, `"e-window-child-1", "param": "`+told+`"`) {
				h.Edit(windows, line, strings.Replace(line, `"source": "survey"`, `"source": "statement"`, 1))
			}
		}
		_, r := h.Derive()
		e := houses.By(t, r.Geometry.Elements, func(e *geometry.Element) string { return e.ID }, id)
		return e.Provenance, e.SizeProvenance
	}
	for _, c := range []struct {
		id, told    string
		place, size observation.Provenance
	}{ // the corners of the rooms are from a plan
		{"e-niche-1", "", observation.Plan, observation.Survey},
		{"e-niche-1", "offset", observation.Assumed, observation.Survey},
		{"e-niche-1", "sill_height", observation.Assumed, observation.Survey},
		{"e-niche-1", "depth", observation.Plan, observation.Assumed},
		{"e-window-child-1", "", observation.Plan, observation.Survey},
		{"e-window-child-1", "offset", observation.Assumed, observation.Survey},
		{"e-window-child-1", "sill_height", observation.Assumed, observation.Survey},
		{"e-window-child-1", "width", observation.Plan, observation.Assumed},
	} {
		if place, size := place(c.id, c.told); place != c.place || size != c.size {
			t.Errorf("%s, told %q: place %q, size %q, want %q and %q", c.id, c.told, place, size, c.place, c.size)
		}
	}
}
