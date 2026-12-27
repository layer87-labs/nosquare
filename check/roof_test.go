package check_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/survey"
)

func TestTwoRoofWindowsInOnePlaceAndPanelsUnderOne(t *testing.T) {
	h := houses.Example(t, "detached-house")
	if err := h.Write(t.Context(), "model/elements/more.yaml", []byte(`elements:
  - {id: "e-double", type: "core:roof_window", placement: {host: {element: "e-roof", edge: ["p-roof-5", "p-roof-6"]}, anchor: "p-roof-6", from: "slope"}}
  - {id: "e-solar-there", type: "core:solar_panels", panels: {roof: "e-roof", plane: "north", size: [1134, 1762], gap: 20, edge: 300, clearance: 200, places: [[-5000, 1000]]}}
`)); err != nil {
		t.Fatal(err)
	}
	// a larger one planned in the place of another is an ordinary plan
	if err := h.Write(t.Context(), "model/elements/plan.yaml", []byte(`elements:
  - {id: "e-larger", type: "core:roof_window", state: "planned", placement: {host: {element: "e-roof", edge: ["p-roof-5", "p-roof-6"]}, anchor: "p-roof-6", from: "slope"}}
`)); err != nil {
		t.Fatal(err)
	}
	h.Add(houses.Row{"kind": "dimension", "target": "e-larger", "param": "width", "value": 900}, houses.Row{"kind": "dimension", "target": "e-larger", "param": "height", "value": 1200},
		houses.Row{"kind": "position", "target": "e-larger", "along": 5665, "height": 1700, "depth": 0})
	h.Edit("model/elements/solar.yaml", "panels:", "panels:\n      without: [[1, 1]]")
	h.Add(houses.Row{"kind": "dimension", "target": "e-double", "param": "width", "value": 550}, houses.Row{"kind": "dimension", "target": "e-double", "param": "height", "value": 780},
		houses.Row{"kind": "position", "target": "e-double", "along": 5900, "height": 2100, "depth": 0}) // the one of the landing is at 5665 and 1900
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(found, func(f check.Finding) bool {
		return f.Rule == "roof_windows_overlap" && slices.Contains(f.Objects, "e-larger")
	}) {
		t.Error("a planned window contradicts the one it replaces")
	}
	for _, rule := range []string{"panels_beyond_roof", "panels_left_out_unmet", "roof_windows_overlap"} {
		if !slices.ContainsFunc(found, func(f check.Finding) bool { return f.Rule == rule }) {
			t.Errorf("no finding %s", rule)
		}
	}
}

func TestLayersOfARoofAndItsMeasuredThickness(t *testing.T) {
	for _, test := range []struct {
		name string
		rows []houses.Row
		want []string // objects of the finding
	}{
		{"fits", nil, nil}, // 250 mm in the example, layers and plan
		{"thicker layer", []houses.Row{{"kind": "dimension", "target": "e-roof/rafters", "param": "thickness", "value": 240, "sigma": 1}}, []string{"e-roof"}},
		{"one side was measured", []houses.Row{{"kind": "dimension", "target": "e-roof/street", "param": "thickness", "value": 400, "sigma": 3}}, []string{"e-roof/street"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := houses.Example(t, "terraced-house")
			h.Add(test.rows...)
			b, r := h.Derive()
			found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range found {
				if f.Rule == "roof_layers_mismatch" {
					got = append(got, f.Objects...)
				}
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestRoofFromInsideOfUnknownThickness(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    corners: \"inside\"")
	has := func() bool {
		b, r := h.Derive()
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(found, func(f check.Finding) bool {
			return f.Rule == "roof_thickness_missing" && f.Class == check.Undetermined && slices.Equal(f.Objects, []string{"e-roof"})
		})
	}
	if has() {
		t.Error("a plan says how thick it is")
	}
	h.DropLines("observations/plan.jsonl", "o-plan-0273")
	if !has() {
		t.Error("nobody is told that the heights of ridge and eaves are not known")
	}
}

// Moved panels keep their places. If something recorded later is in the way, both the plan and check say so.
func TestMovedPanelsWithoutRoom(t *testing.T) {
	for places, bad := range map[string]bool{"[-5000, 1000]": true, "[477, 448]": false} {
		h := houses.Example(t, "detached-house")
		h.Edit("model/elements/solar.yaml", "panels:", "panels:\n      places: ["+places+"]")
		b, r := h.Derive()
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		rules := map[string]bool{}
		for _, f := range found {
			if slices.Contains(f.Objects, "e-solar-1") {
				rules[f.Rule] = true
			}
		}
		if rules["planned_panels_no_room"] != bad || rules["panels_collide"] || rules["panels_beyond_roof"] {
			t.Errorf("%s: %v", places, rules)
		}
	}
}

// In the north a window reaches up to where the box would be. In the south there is room, until the eaves ends flush with the wall.
func TestLevelBoxWithoutRoom(t *testing.T) {
	const level = "\n    trim: {below: \"level\"}"
	for _, test := range []struct {
		name, fields string
		flush, wide  bool
		want         []string
	}{
		{"nothing said", "", true, false, nil},
		{"along the slope", "\n    trim: {below: \"slope\"}", true, false, nil},
		{"level", level, false, false, []string{"roof_box_opening"}},
		{"level, and flush in the south", level, true, false, []string{"roof_box_no_wall", "roof_box_opening"}},
		{"level, and the roof goes on over a carport", level, false, true, []string{"roof_box_no_wall"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			h.Edit("model/elements/roof.yaml", `type: "core:roof"`, `type: "core:roof"`+test.fields)
			if test.flush {
				h.Edit("observations/plan.jsonl", `[-300, -500, 3696.2]`, `[-300, -20, 4080.2]`)
				h.Edit("observations/plan.jsonl", `[11020, -500, 3696.2]`, `[11020, -20, 4080.2]`)
			}
			if test.wide {
				h.Edit("observations/plan.jsonl", `"value": [11020, `, `"value": [17000, `)
			}
			b, r := h.Derive()
			found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range found {
				if strings.HasPrefix(f.Rule, "roof_box_") {
					got = append(got, f.Rule)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, test.want) {
				t.Errorf("%v, want %v", got, test.want)
			}
		})
	}
}

// All corners have a place, so it does not help to measure: they lie on one line.
func TestASideOfARoofWithoutAnAreaIsNamed(t *testing.T) {
	h := houses.Open(t, filepath.Join(houses.Root(), "geometry", "testdata", "smaller-attic"))
	h.Edit("model/elements/roof.yaml", `["p-roof-3-0", "p-roof-6-0", "p-roof-6-4", "p-roof-3-4"]`, `["p-roof-3-0", "p-roof-6-0", "p-roof-0-0"]`)
	b, r := h.Derive()
	if len(r.Geometry.Roofs) != 1 || len(r.Geometry.Roofs[0].Planes) != 1 {
		t.Fatalf("%+v", r.Geometry.Roofs[0].Planes)
	}
	found, err := check.Run(t.Context(), b, r, "")
	if err != nil {
		t.Fatal(err)
	}
	rules := map[string]bool{}
	for _, f := range found {
		rules[f.Rule] = rules[f.Rule] || slices.Contains(f.Objects, "e-roof")
	}
	if !rules["roof_side_without_area"] || rules["undetermined"] {
		t.Errorf("%v", rules)
	}
}

// There is nothing to measure about a roof that goes on through a storey.
func TestNextStepForARoofThroughAStorey(t *testing.T) {
	found := []check.Finding{{ID: "f-1", Rule: "roof_through_storey", Class: check.Recheck, Status: check.Open}}
	for lang, want := range map[string]string{"en": "look at which storey the roof belongs to, and whether its height is right: f-1", "de": "nachsehen, zu welchem Geschoss das Dach gehört und ob seine Höhe stimmt: f-1"} {
		if got := check.NextStep(found, survey.TextsFor(lang)); got != want {
			t.Errorf("%s: %s", lang, got)
		}
	}
}
