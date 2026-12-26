package draw

import (
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// furnished is the detached house with something from a template at a wall of the kitchen, 1 m away from its corner.
func furnished(t *testing.T, element string, sizes map[string]float64) *geometry.Geometry {
	t.Helper()
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", `elements:
  - {id: "e-new", `+element+`, placement: {host: {room: "r-kitchen", edge: ["p-kitchen-1", "p-kitchen-2"]}, anchor: "p-kitchen-2", align: "side"}}
`)
	h.Add(houses.Row{"kind": "position", "target": "e-new", "along": 1000, "height": 0, "depth": 0})
	for param, value := range sizes {
		h.Add(houses.Row{"kind": "dimension", "target": "e-new", "param": param, "value": value})
	}
	_, r := h.Derive()
	return r.Geometry
}

func drawnParts(d *Canvas, id string) (layers, words []string) {
	for _, x := range d.Items {
		if x.Look().ID != id {
			continue
		}
		layers = append(layers, x.Look().Layer)
		if text, ok := x.(Text); ok {
			words = append(words, text.Value)
		}
	}
	return layers, words
}

func TestStepsInARoomAreInPlanAndSection(t *testing.T) {
	sizes := map[string]float64{"width": 1200, "depth": 1500, "height": 540, "risers": 3, "landing": 900}
	steps := `type: "core:step", object: "steps"`
	plan := Request{Types: []string{"plan"}, Storey: "s-ground"}
	layers, words := drawnParts(sheets(t, modelOf(t, furnished(t, steps, sizes), "en", 0), plan)[0].Drawing, "e-new")
	if !slices.Contains(layers, "A-STAIR") || !slices.Contains(layers, "A-STAIR-LINE") || slices.Contains(layers, "A-FURNITURE") {
		t.Errorf("without furniture the plan has %v", layers)
	}
	if !slices.Contains(words, "3 R 18/30") {
		t.Errorf("written: %q", words)
	}
	delete(sizes, "risers")
	m := modelOf(t, furnished(t, steps, sizes), "en", 0)
	if _, words = drawnParts(sheets(t, m, plan)[0].Drawing, "e-new"); !slices.Contains(words, "~ 3 R 18/30") {
		t.Errorf("nobody counted the risers, but the plan says %q", words)
	}
	seen := false
	for _, s := range sheets(t, m, Request{Types: []string{"room"}, Storey: "s-ground"}) {
		layers, _ := drawnParts(s.Drawing, "e-new")
		seen = seen || slices.Contains(layers, "A-ELEMENT")
	}
	if !seen {
		t.Error("the walls of the kitchen are drawn without the steps in front of them")
	}
	if cut := modelOf(t, furnished(t, steps, sizes), "en", 0); len(cut.steps("s-ground")) != 1 || len(cut.steps("s-upper")) != 0 {
		t.Error("steps belong to one storey")
	}
}

func TestSectionCutsStepsInARoom(t *testing.T) {
	sizes := map[string]float64{"width": 1200, "depth": 2700, "height": 1050, "risers": 7, "landing": 900}
	m := modelOf(t, furnished(t, `type: "core:step", object: "steps"`, sizes), "en", 0)
	e := houses.By(t, m.elements, func(e *geometry.Element) string { return e.ID }, "e-new")
	into := p2{-e.Direction[1], e.Direction[0]}
	line := [2][2]float64{e.Position.Plan().Add(-20000, into), e.Position.Plan().Add(20000, into)}
	found := sheets(t, m, Request{Types: []string{"section"}, Section: &line})
	if _, words := drawnParts(found[0].Drawing, "e-new"); !slices.Contains(words, "7 R 15/30") {
		t.Errorf("a section along the steps says %q about them", words)
	}
}

func TestFurnitureIsNotCut(t *testing.T) {
	m := modelOf(t, furnished(t, `type: "core:object", object: "box"`, nil), "en", 0)
	if e := houses.By(t, m.elements, func(e *geometry.Element) string { return e.ID }, "e-new"); len(e.Solids) != 0 {
		t.Error("a box is furniture and has no body in drawings")
	}
}

func TestPaneOfADoorInTheElevationAndOnTheRoomSheet(t *testing.T) {
	rings := func(rows ...houses.Row) (inside, across int) {
		h := houses.Example(t, "detached-house")
		h.Add(rows...)
		_, r := h.Derive()
		m := modelOf(t, r.Geometry, "en", 0)
		door := houses.By(t, m.openings, func(o *geometry.Opening) string { return o.ID }, "op-study-door")
		for _, i := range []int{0, 1} {
			for _, s := range sheets(t, m, Request{Types: []string{"room"}, Room: *door.Rooms[i]}) {
				for _, x := range s.Drawing.Items {
					if x.Look().ID == door.ID && x.Look().Layer == "A-OPENING" {
						inside++
					}
				}
			}
		}
		quad := door.QuadInside
		v := m.newStanding(frame{quad[0].Plan(), plane.Left(plane.Unit(quad[0].Plan(), quad[1].Plan()))}, 50)
		pieces, _ := v.panels(math.Inf(-1))
		for _, x := range pieces {
			if x.id == door.ID && x.tag == "glass" {
				across++
			}
		}
		return inside, across
	}
	said := func(kind string) houses.Row {
		return houses.Row{"kind": "property", "target": "op-study-door", "param": "core.door_glass", "value": kind}
	}
	size := func(param string, value float64) houses.Row {
		return houses.Row{"kind": "dimension", "target": "op-study-door", "param": param, "value": value}
	}
	before, none := rings(said("part"))
	if none != 0 {
		t.Error("a pane is drawn although nobody knows its size")
	}
	after, some := rings(said("part"), size("glass_width", 300), size("glass_height", 1200), size("glass_sill", 600))
	if after != before+2 || some == 0 { // seen from both rooms
		t.Errorf("%d instead of %d lines on the room sheets, %d faces of glass", after, before, some)
	}
}

func TestPartitionIsAlwaysInThePlan(t *testing.T) {
	lines := func(sizes map[string]float64) (result []Style) {
		m := modelOf(t, furnished(t, `type: "core:partition", object: "partition"`, sizes), "en", 0)
		for _, x := range sheets(t, m, Request{Types: []string{"plan"}, Storey: "s-ground"})[0].Drawing.Items {
			if look := x.Look(); look.ID == "e-new" && look.Pen == "visible" {
				result = append(result, look)
			}
		}
		return result
	}
	known := lines(map[string]float64{"width": 75, "depth": 1400})
	if len(known) == 0 || known[0].Layer != "A-ELEMENT" || known[0].Dash != "" {
		t.Errorf("drawn as %+v", known)
	}
	if guessed := lines(map[string]float64{"depth": 1400}); len(guessed) == 0 || guessed[0].Dash != "undetermined" {
		t.Errorf("nobody knows how thick it is, drawn as %+v", guessed)
	}
}

func TestTerraceRoofHidesNothingOnTheSitePlan(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/plot.yaml", "\nelements:\n", "\nelements:\n  - {id: \"e-roof-new\", type: \"core:terrace_roof\", object: \"terrace-roof\", at: \"p-terrace-1\", towards: \"p-terrace-2\"}\n")
	_, r := h.Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	c := sheets(t, m, Request{Types: []string{"site"}})[0].Drawing
	dashed, terrace := false, 0
	for _, x := range c.Items {
		look := x.Look()
		dashed = dashed || look.ID == "e-roof-new" && look.Dash == "above"
		if look.ID == "e-roof-new" && look.Dash != "above" && look.Layer == "P-OUTBUILDING" {
			t.Errorf("drawn over what lies below: %+v", look)
		}
		if look.ID == "e-terrace" {
			terrace++
		}
	}
	if !dashed || terrace == 0 {
		t.Errorf("dashed %v, %d parts of the terrace", dashed, terrace)
	}
}
