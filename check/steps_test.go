package check_test

import (
	"fmt"

	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

const (
	hallWall  = `{host: {room: "r-hall", edge: ["p-hall-4", "p-hall-1"]}, anchor: "p-hall-1"}`
	studyWall = `{host: {room: "r-study", edge: ["p-study-2", "p-study-3"]}, anchor: "p-study-2"}`
	flight    = `object: {name: "Steps", type: "core:object"}
params:
  - {name: "width", default: 1100}
  - {name: "depth", default: 1500}
  - {name: "height", default: 540}
parts:
  - {name: "landing", shape: "box", size: ["width", 900, "height"]}
  - {name: "second", shape: "box", at: [0, 900, 0], size: ["width", 300, "height * 2 / 3"]}
  - {name: "first", shape: "box", at: [0, 1200, 0], size: ["width", 300, "height / 3"]}
`
	block = `object: {name: "Block", type: "core:object"}
params:
  - {name: "width", default: 1100}
  - {name: "depth", default: 900}
  - {name: "height", default: 540}
parts:
  - {name: "body", shape: "box", size: ["width", "depth", "height"]}
`
)

// raised is the detached house with the study at another height than the hall. Its door is 885 wide and begins 107.5 mm
// from the southern wall of both.
func raised(t *testing.T, by float64) *houses.House {
	h := houses.Example(t, "detached-house")
	lift(h, by)
	put(t, h, "model/objects/flight.yaml", flight)
	put(t, h, "model/objects/block.yaml", block)
	return h
}

// lift gives the study a height of its own; its floor stays level.
func lift(h *houses.House, by float64) {
	h.Edit("observations/assumed.jsonl", `{"room": "r-study", "surface": "floor"}, "sigma": 10, "to": "s-ground"`, `{"room": "r-study", "surface": "floor"}, "sigma": 10`)
	h.Add(houses.Row{"kind": "level_transfer", "from": "s-ground", "to": "p-study-1", "value": by, "sigma": 2})
}

func TestStepsInFrontOfADoor(t *testing.T) {
	left := func(value float64) []string {
		if value == 0 {
			return nil
		}
		return []string{fmt.Sprintf("r-study r-hall op-study-door: %v", value)}
	}
	type steps struct {
		kind, template, state string
		along, depth          float64
		sizes                 []any
		fixed                 string
	}
	const step, object = "core:step", "core:object"
	entered := []any{"height", 540}
	for _, c := range []struct {
		name  string
		steps *steps
		want  float64
	}{
		{"nothing there", nil, -540},
		{"a landing as high as the study", &steps{step, "flight", "existing", 550, 0, entered, ""}, 0},
		{"one that is 40 mm too low", &steps{step, "flight", "existing", 550, 0, []any{"height", 500}, ""}, -40},
		{"one that is 40 mm too high", &steps{step, "flight", "existing", 550, 0, []any{"height", 580}, ""}, 40},
		{"the same body as furniture", &steps{object, "flight", "existing", 550, 0, entered, ""}, -540},
		{"a table of that height", &steps{"core:table", "block", "existing", 550, 0, entered, ""}, -540},
		{"steps somebody can carry away", &steps{step, "flight", "existing", 550, 0, entered, "fixed: false, "}, -540},
		{"steps that were said to be built in", &steps{step, "flight", "existing", 550, 0, entered, "fixed: true, "}, 0},
		{"planned", &steps{step, "flight", "planned", 550, 0, entered, ""}, -540},
		{"removed", &steps{step, "flight", "removed", 550, 0, entered, ""}, -540},
		{"narrower than the door", &steps{step, "flight", "existing", 550, 0, []any{"height", 540, "width", 600}, ""}, -540},
		{"400 mm in front of it", &steps{step, "flight", "existing", 550, 400, entered, ""}, -540},
		{"a block nobody can climb", &steps{step, "block", "existing", 550, 0, entered, ""}, -540},
		{"a step without a template", &steps{step, "", "existing", 550, 0, []any{"height", 540, "width", 1100, "depth", 900}, ""}, -540},
		{"a height nobody entered", &steps{step, "flight", "existing", 550, 0, []any{"width", 1100}, ""}, -540},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := raised(t, 540)
			if s := c.steps; s != nil {
				template := ""
				if s.template != "" {
					template = fmt.Sprintf("object: %q, ", s.template)
				}
				put(t, h, "model/elements/steps.yaml", fmt.Sprintf("elements: [{id: \"e-steps\", type: %q, state: %q, %splacement: %s}]\n", s.kind, s.state, template+s.fixed, hallWall))
				h.Add(append(dimensions("e-steps", s.sizes...), houses.Row{"kind": "position", "target": "e-steps", "along": s.along, "height": 0, "depth": s.depth})...)
				_, r := h.Derive()
				houses.By(t, r.Geometry.Elements, func(e *geometry.Element) string { return e.ID }, "e-steps")
			}
			same(t, found(t, h, "level_change_between_rooms"), left(c.want)...)
		})
	}
	t.Run("a step on a level floor makes no difference", func(t *testing.T) {
		h := houses.Example(t, "detached-house")
		put(t, h, "model/elements/steps.yaml", "elements: [{id: \"e-steps\", type: \"core:step\", placement: "+hallWall+"}]\n")
		h.Add(append(dimensions("e-steps", "height", 150, "width", 1100, "depth", 300), houses.Row{"kind": "position", "target": "e-steps", "along": 550, "height": 0, "depth": 0})...)
		same(t, found(t, h, "level_change_between_rooms"))
	})
}

// The half landing of the stair lies along the wall to the study.
func TestALandingOfAStairInFrontOfADoor(t *testing.T) {
	for _, state := range []string{"existing", "planned"} {
		h := houses.Example(t, "detached-house")
		if state == "planned" {
			h.Edit("model/elements/stairs.yaml", "    type: \"core:stair\"\n", "    type: \"core:stair\"\n    state: \"planned\"\n")
		}
		h.Edit("observations/plan.jsonl", "[3360, 4467.5]", "[3360, 7440]")
		h.Edit("observations/plan.jsonl", "[3360, 5352.5]", "[3360, 8290]")
		lift(h, 1400)
		var want []string
		if state == "planned" {
			want = []string{"r-study r-hall op-study-door: -1400"}
		}
		same(t, found(t, h, "level_change_between_rooms"), want...)
	}
}

// A landing above the door is reached by its own steps, and nobody goes through the door from there.
func TestALandingAboveTheDoor(t *testing.T) {
	h := raised(t, 540)
	put(t, h, "model/objects/tower.yaml", flight+`  - {name: "climb", shape: "box", at: ["width", 0, 540], size: [250, 900, 180], repeat: [{count: 12, step: [0, 0, 180]}]}
  - {name: "above", shape: "box", at: [0, 0, 2700], size: ["width", 900, 180]}
`)
	put(t, h, "model/elements/steps.yaml", "elements: [{id: \"e-steps\", type: \"core:step\", object: \"tower\", placement: "+hallWall+"}]\n")
	h.Add(append(dimensions("e-steps", "height", 540), houses.Row{"kind": "position", "target": "e-steps", "along": 550, "height": 0, "depth": 0})...)
	same(t, found(t, h, "level_change_between_rooms"))
}

// Steps whose rise rests on a height nobody knows are drawn, but say nothing about a door.
func TestAStairOfUnknownRise(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("observations/plan.jsonl", "[3360, 4467.5]", "[3360, 7440]")
	h.Edit("observations/plan.jsonl", "[3360, 5352.5]", "[3360, 8290]")
	lift(h, 1400)
	b, r := houses.Fresh(t, h)
	r.Geometry.Stairs[0].Rise.Determined = false
	all, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(all, func(f check.Finding) bool { return f.Rule == "level_change_between_rooms" }) {
		t.Error("the landing counts")
	}
}

// Without the height of the sill the door is drawn from the lower floor, and the correct landing stands in its way.
func TestAMissingSillIsNamed(t *testing.T) {
	for _, sill := range []bool{false, true} {
		h := raised(t, -540)
		if h.DropLines("observations/plan.jsonl", `"target": "op-study-door", "param": "sill_height"`); sill {
			h.Add(dimensions("op-study-door", "sill_height", 540)...)
		}
		put(t, h, "model/elements/steps.yaml", "elements: [{id: \"e-steps\", type: \"core:step\", object: \"flight\", placement: "+studyWall+"}]\n")
		h.Add(append(dimensions("e-steps", "height", 540), houses.Row{"kind": "position", "target": "e-steps", "along": 550, "height": 0, "depth": 0})...)
		same(t, found(t, h, "level_change_between_rooms"))
		b, r := h.Derive()
		all, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(all, func(f check.Finding) bool { return f.Rule == "object_blocks_door" })
		if sill && i >= 0 {
			t.Errorf("with a sill: %s", all[i].Message)
		}
		if !sill && (i < 0 || !strings.Contains(all[i].Message, "nobody has recorded how high the sill of this opening is, and the floor of r-hall lies 540 mm higher")) {
			t.Errorf("without a sill: %v", all)
		}
	}
}
