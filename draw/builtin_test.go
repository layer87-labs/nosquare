package draw

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/object"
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

func TestTerraceRoofAtTheHouseIsDashedInThePlan(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", `elements:
  - {id: "e-new", type: "core:terrace_roof", object: "terrace-roof", placement: {host: {room: "r-living", edge: ["p-living-1", "p-living-2"]}, anchor: "p-living-1", align: "side", turn: 180}}
`)
	h.Add(houses.Row{"kind": "position", "target": "e-new", "along": 500, "height": 0, "depth": -360})
	_, r := h.Derive()
	posts, corners := 0, 0
	for _, x := range sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"plan"}, Storey: "s-ground"})[0].Drawing.Items {
		if line, ok := x.(Path); ok && line.Style.ID == "e-new" {
			if line.Style.Dash == "above" {
				for _, p := range line.Points {
					if corners++; p[1] > 5 || p[1] < -3005 { // the house begins at 0, and nothing of the rafters shows
						t.Errorf("a corner at %v", p)
					}
				}
			} else if line.Style.Layer == "A-ELEMENT" {
				posts++
			}
		}
	}
	if posts != 2 || corners < 4 {
		t.Errorf("%d posts, %d corners of the roof", posts, corners)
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

func TestDetectorSaysWhatItDetects(t *testing.T) {
	words := func(rows ...houses.Row) (plan, legend []string) {
		h := houses.Example(t, "detached-house")
		light := "    names: {de: \"Licht Küche\"}\n    type: "
		h.Edit("model/systems/circuit-lights.yaml", light+"\"elec:luminaire\"", light+"\"elec:detector\"")
		h.Add(rows...)
		_, r := h.Derive()
		m := modelOf(t, r.Geometry, "en", 0)
		written := func(c *Canvas) (result []string) {
			for _, x := range c.Items {
				if text, ok := x.(Text); ok {
					result = append(result, text.Value)
				}
			}
			return result
		}
		for _, s := range sheets(t, m, Request{Types: []string{"systems"}, Storey: "s-ground"}) {
			plan, legend = append(plan, written(s.Drawing)...), append(legend, written(s.Paper)...)
		}
		return plan, legend
	}
	plan, legend := words()
	if !slices.Contains(plan, "M") || !slices.Contains(legend, "Detector") || slices.Contains(plan, "RM") {
		t.Errorf("nobody knows what it detects: %q and %q", plan, legend)
	}
	plan, legend = words(houses.Row{"kind": "property", "target": "n-light-kitchen", "param": "elec.detects", "value": "smoke"})
	if !slices.Contains(plan, "RM") || !slices.Contains(legend, "Detector: Smoke") {
		t.Errorf("a smoke detector: %q and %q", plan, legend)
	}
}

func TestBowlsAndTapsInThePlanAsCounted(t *testing.T) {
	marks := func(rows ...houses.Row) int {
		h := houses.Example(t, "detached-house")
		h.Add(rows...)
		_, r := h.Derive()
		n := 0
		for _, x := range sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"plan"}, Storey: "s-ground"})[0].Drawing.Items {
			if look := x.Look(); look.ID == "n-basin-shower" || look.ID == "n-kitchen-sink" {
				n++
			}
		}
		return n
	}
	count := func(target, key string) houses.Row {
		return houses.Row{"kind": "property", "target": target, "param": key, "value": 2}
	}
	before := marks()
	if n := marks(count("n-basin-shower", "plumb.bowls"), count("n-basin-shower", "plumb.taps")); n != before+3 {
		t.Errorf("a double washbasin with two taps adds %d marks", n-before)
	}
	if n := marks(count("n-kitchen-sink", "plumb.bowls")); n != before-3 { // the drainer goes, one bowl comes
		t.Errorf("a double sink adds %d marks", n-before)
	}
}

// A railing made from a box is missing in a plan without furniture, until somebody says that it is built in.
func TestABuiltInBoxIsInEveryPlan(t *testing.T) {
	for fixed, want := range map[string]bool{"": false, ", fixed: true": true} {
		h := houses.Example(t, "detached-house")
		h.Edit("model/elements/furniture.yaml", "elements:\n", `elements:
  - {id: "e-new", type: "core:object", object: "box"`+fixed+`, placement: {host: {room: "r-living", edge: ["p-living-1", "p-living-2"]}, anchor: "p-living-1", align: "side"}}
`)
		h.Add(houses.Row{"kind": "position", "target": "e-new", "along": 500, "height": 0, "depth": 0})
		_, r := h.Derive()
		drawn := slices.ContainsFunc(sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"plan"}, Storey: "s-ground"})[0].Drawing.Items, func(x Item) bool { return x.Look().ID == "e-new" })
		if drawn != want {
			t.Errorf("%q: drawn %v", fixed, drawn)
		}
	}
}

// Only what is part of the house is in a plan without furniture. A car or a bench is not, although it is no furniture
// by its type, and no plan of an older building changes.
func TestWhichTemplatesArePartOfTheHouse(t *testing.T) {
	always := []string{"partition", "shower-screen", "steps", "terrace-roof"}
	plan := func(fixed string, names []string) *Canvas {
		h := houses.Example(t, "detached-house")
		if len(names) > 0 {
			text := "elements:\n"
			for _, name := range names {
				text += fmt.Sprintf(`  - {id: "e-new-%s", type: "%s", object: "%s"%s, placement: {host: {room: "r-kitchen", edge: ["p-kitchen-1", "p-kitchen-2"]}, anchor: "p-kitchen-2", align: "side"}}
`, name, object.Library()[name].Object.Type, name, fixed)
				h.Add(houses.Row{"kind": "position", "target": "e-new-" + name, "along": 1000, "height": 0, "depth": 0})
			}
			h.Edit("model/elements/furniture.yaml", "elements:\n", text)
		}
		_, r := h.Derive()
		return sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{"plan"}, Storey: "s-ground"})[0].Drawing
	}
	all := slices.Sorted(maps.Keys(object.Library()))
	others := slices.DeleteFunc(slices.Clone(all), func(name string) bool { return slices.Contains(always, name) })
	drawn := func(d *Canvas) (names []string) {
		for _, name := range all {
			if layers, _ := drawnParts(d, "e-new-"+name); len(layers) > 0 {
				names = append(names, name)
			}
		}
		return names
	}
	if got := drawn(plan("", all)); !slices.Equal(got, always) {
		t.Errorf("without furniture the plan has %v", got)
	}
	if got := drawn(plan(", fixed: true", all)); !slices.Equal(got, all) {
		t.Errorf("of what is said to be built in the plan has %v", got)
	}
	empty := len(plan("", nil).Items)
	for fixed, names := range map[string][]string{"": others, ", fixed: false": all} {
		if d := plan(fixed, names); len(drawn(d)) > 0 || len(d.Items) != empty {
			t.Errorf("fixed %q: the plan has %v and %d parts instead of %d", fixed, drawn(d), len(d.Items), empty)
		}
	}
}
