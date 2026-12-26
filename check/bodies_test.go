package check_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
)

const (
	bedroom = `{host: {room: "r-bedroom", edge: ["p-bedroom-1", "p-bedroom-2"]}, anchor: "p-bedroom-1"}`
	living  = `{host: {room: "r-living", edge: ["p-living-1", "p-living-2"]}, anchor: "p-living-1"}`
)

func put(t *testing.T, h *houses.House, name, text string) {
	t.Helper()
	if err := h.Write(t.Context(), name, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

func dimensions(id string, sizes ...any) (rows []houses.Row) {
	for i := 0; i < len(sizes); i += 2 {
		rows = append(rows, houses.Row{"kind": "dimension", "target": id, "param": sizes[i], "value": sizes[i+1]})
	}
	return rows
}

func corner(id string, value ...float64) houses.Row {
	return houses.Row{"kind": "coordinate", "at": id, "value": value}
}

// found are the findings of one rule as "objects: value".
func found(t *testing.T, h *houses.House, rule string) []string {
	t.Helper()
	b, r := h.Derive()
	all, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	result := []string{}
	for _, f := range all {
		if f.Rule == rule {
			text := strings.Join(f.Objects, " ")
			if f.Value != nil {
				text += fmt.Sprintf(": %v", *f.Value)
			}
			result = append(result, text)
		}
	}
	return result
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

// planLine plans a line through the bedroom. Its places are along the wall in the south, above the floor and away from
// the wall; the rafters above lie across it, at a rise of 4 in 5.
func planLine(t *testing.T, h *houses.House, size string, places ...[3]float64) {
	last := len(places) - 1
	points, via := "", []string{}
	for i, p := range places {
		id := fmt.Sprintf("p-new-%d", i)
		switch i {
		case 0:
			id = "n-new-a"
		case last:
			id = "n-new-b"
		default:
			points += fmt.Sprintf("  - {id: %q, kind: \"route\", placement: %s}\n", id, bedroom)
			via = append(via, fmt.Sprintf("{via: %q}", id))
		}
		h.Add(houses.Row{"kind": "position", "target": id, "along": p[0], "height": p[1], "depth": p[2]})
	}
	put(t, h, "model/systems/new.yaml", fmt.Sprintf(`system: {id: "sys-new", type: "elec:circuit", name: "New"}
points:
%snodes:
  - {id: "n-new-a", type: "elec:junction_box", state: "planned", placement: %s, ports: [{id: "p", role: "in"}]}
  - {id: "n-new-b", type: "elec:junction_box", state: "planned", placement: %s, ports: [{id: "p", role: "in"}]}
segments:
  - {id: "g-new", type: "elec:cable", state: "planned", from: "n-new-a/p", to: "n-new-b/p", %sroute: [%s]}
`, points, bedroom, bedroom, size, strings.Join(via, ", ")))
}

// A line below rafters lies in the box around them, but not in the rafters.
func TestAPlannedLineAndTheBodyOfAMember(t *testing.T) {
	const pipe = `props: {core.size: [110]}, `
	level := func(z, depth float64) [][3]float64 {
		return [][3]float64{{1000, z, depth}, {2500, z, depth}, {4000, z, depth}}
	}
	for _, c := range []struct {
		name, size string
		places     [][3]float64
		want       []string
	}{
		{"two metres below the rafters", "", level(1000, 1500), nil},
		{"right below them", "", level(2300, 1500), nil},
		{"through rafters and collar ties", "", level(2500, 1500), []string{"g-new e-collar-ties", "g-new e-rafters-south"}},
		{"a thick pipe whose middle is 40 mm below the collar ties", pipe, level(2375, 2600), []string{"g-new e-collar-ties"}},
		{"a thick pipe that only touches them", pipe, level(2360, 2600), nil},
		{"a flat duct 40 mm below", `props: {core.size: [50, 110]}, `, level(2375, 2600), []string{"g-new e-collar-ties"}},
		{"a flat duct that lies lower than it is wide", `props: {core.size: [110, 50]}, `, level(2375, 2600), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			planLine(t, h, c.size, c.places...)
			same(t, found(t, h, "planned_at_member"), c.want...)
		})
	}
	t.Run("across a board thinner than the steps in which it was once looked for", func(t *testing.T) {
		h := houses.Example(t, "detached-house")
		planLine(t, h, "", level(800, 2600)...)
		put(t, h, "model/elements/board.yaml", `points: [{id: "p-t-1", kind: "structure"}, {id: "p-t-2", kind: "structure"}]
elements: [{id: "e-thin", type: "core:beam", line: ["p-t-1", "p-t-2"]}]
`)
		h.Add(append(dimensions("e-thin", "width", 6, "height", 200), corner("p-t-1", 1503, 600, 3500), corner("p-t-2", 1503, 3900, 3500))...)
		same(t, found(t, h, "planned_at_member"), "g-new e-thin")
	})
}

const (
	gable = `object: {name: "Gable board", type: "core:object"}
params:
  - {name: "width", default: 100}
  - {name: "depth", default: 1500}
  - {name: "height", default: 2400}
parts:
  - {name: "board", shape: "prism", along: "x", length: "width", outline: [[0, 0], ["depth", 0], ["depth", "height"], [0, "height - 1200"]]}
`
	cupboard = `object: {name: "Cupboard", type: "core:object"}
params:
  - {name: "width", default: 500}
  - {name: "depth", default: 600}
  - {name: "height", default: 1200}
parts:
  - {name: "body", shape: "box", size: ["width", "depth", "height"]}
`
	ladder = `object: {name: "Loft ladder", type: "core:object"}
params:
  - {name: "width", default: 500}
  - {name: "depth", default: 1200}
  - {name: "height", default: 3600}
parts:
  - {name: "side", shape: "prism", along: "x", length: 30, outline: [["depth", 0], ["depth - 80", 0], [0, "height"], [80, "height"]], repeat: [{count: 2, span: ["width - 30", 0, 0]}]}
`
)

// free places objects of a template: id, template, where, and its place along the wall, above the floor and away from it.
type thing struct {
	id, template, at     string
	along, height, depth float64
}

func placed(t *testing.T, h *houses.House, things ...thing) {
	text := "elements:\n"
	for _, x := range things {
		text += fmt.Sprintf("  - {id: %q, type: \"core:object\", object: %q, placement: %s}\n", x.id, x.template, x.at)
		h.Add(houses.Row{"kind": "position", "target": x.id, "along": x.along, "height": x.height, "depth": x.depth})
	}
	put(t, h, "model/elements/things.yaml", text)
	put(t, h, "model/objects/gable.yaml", gable)
	put(t, h, "model/objects/cupboard.yaml", cupboard)
	put(t, h, "model/objects/ladder.yaml", ladder)
}

// The ceiling of the bedroom begins 1200 mm above the floor and rises 4 in 5.
func TestThingsUnderASlope(t *testing.T) {
	for _, c := range []struct {
		name  string
		what  thing
		sizes []any
		want  []string
	}{
		{"a board that follows the slope", thing{"e-x", "gable", bedroom, 4000, 0, 0}, nil, nil},
		{"the same, 50 mm too high", thing{"e-x", "gable", bedroom, 4000, 50, 0}, nil, []string{"e-x ceiling: 50"}},
		{"low in the middle, too high at the wall", thing{"e-x", "cupboard", bedroom, 4000, 0, 0}, []any{"depth", 1400, "height", 1760}, []string{"e-x ceiling: 560"}},
		{"a thin board through the ceiling", thing{"e-x", "cupboard", bedroom, 4000, 0, 700}, []any{"depth", 12, "height", 2400}, []string{"e-x ceiling: 640"}},
		{"through the floor", thing{"e-x", "cupboard", bedroom, 4000, -60, 700}, nil, []string{"e-x floor: 60"}},
		// 1500 mm from the wall the slope ends and the level part begins, 2400 mm above the floor; at the lower edge of the pole it is a little less
		{"a pole 25 mm wide on the line between two facets", thing{"e-x", "cupboard", bedroom, 2500, 0, 1487.5}, []any{"width", 25, "depth", 25, "height", 2800}, []string{"e-x ceiling: 410"}},
		{"one 30 mm wide", thing{"e-x", "cupboard", bedroom, 2500, 0, 1485}, []any{"width", 30, "depth", 30, "height", 2800}, []string{"e-x ceiling: 412"}},
		{"one 38 mm wide", thing{"e-x", "cupboard", bedroom, 2500, 0, 1481}, []any{"width", 38, "depth", 38, "height", 2800}, []string{"e-x ceiling: 415"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			placed(t, h, c.what)
			h.Add(dimensions("e-x", c.sizes...)...)
			same(t, found(t, h, "fixture_through_surface"), c.want...)
		})
	}
}

// The ladder stands in the living room and reaches 1100 mm above its ceiling, which it goes through 1370 to 1450 mm from
// the outside in the south.
func TestALadderThroughAHatch(t *testing.T) {
	through := []string{"e-ladder ceiling: 1100"}
	hatch := func(state string, x0, x1, y0, y1 float64) func(*testing.T, *houses.House) {
		return func(t *testing.T, h *houses.House) {
			put(t, h, "model/elements/hatch.yaml", fmt.Sprintf(`points: [{id: "p-h-1", kind: "structure"}, {id: "p-h-2", kind: "structure"}, {id: "p-h-3", kind: "structure"}, {id: "p-h-4", kind: "structure"}]
elements: [{id: "e-hatch", type: "core:slab_opening", state: %q, outline: ["p-h-1", "p-h-2", "p-h-3", "p-h-4"], slabs: ["s-upper"]}]
`, state))
			h.Add(corner("p-h-1", x0, y0), corner("p-h-2", x1, y0), corner("p-h-3", x1, y1), corner("p-h-4", x0, y1))
		}
	}
	for _, c := range []struct {
		name  string
		hatch func(*testing.T, *houses.House)
		want  []string
	}{
		{"none", nil, through},
		{"there", hatch("existing", 1500, 2500, 800, 2300), nil},
		{"only planned", hatch("planned", 1500, 2500, 800, 2300), through},
		{"removed", hatch("removed", 1500, 2500, 800, 2300), through},
		{"in another place", hatch("existing", 1500, 2500, 1900, 2300), through},
		{"large enough for the ceiling, not for the floor above", hatch("existing", 1500, 2500, 1340, 2300), through},
		{"for one side of the ladder only", hatch("existing", 1500, 1900, 800, 2300), through},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			if c.hatch != nil {
				c.hatch(t, h)
			}
			placed(t, h, thing{"e-ladder", "ladder", living, 1780, 0, 640})
			same(t, found(t, h, "fixture_through_surface"), c.want...)
			// in the room above it stands in the bed there, by the thickness of one side
			same(t, found(t, h, "objects_overlap"), "e-ladder e-bed-1: 30")
		})
	}
}

func TestThingsBelowALeaningOne(t *testing.T) {
	for _, c := range []struct {
		name  string
		depth float64
		hit   bool
	}{{"in front of its foot", 900, false}, {"into it", 1500, true}} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			placed(t, h, thing{"e-ladder", "ladder", living, 1780, 0, 640}, thing{"e-low", "cupboard", living, 1780, 0, 0})
			h.Add(dimensions("e-low", "depth", c.depth)...)
			hit := slices.ContainsFunc(found(t, h, "objects_overlap"), func(f string) bool { return strings.Contains(f, "e-low") })
			if hit != c.hit {
				t.Errorf("found: %v", hit)
			}
		})
	}
}

// The ceiling rises 250 mm on 6400: things stand level below it, so its height in their middle counts.
func TestACeilingOutOfTrue(t *testing.T) {
	for _, c := range []struct {
		name   string
		height float64
		want   []string
	}{{"up to the ceiling in its middle", 2617, nil}, {"40 mm higher", 2657, []string{"e-x ceiling: 40"}}} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			h.Edit("model/storeys/ground.yaml", "ceiling: {surface: \"level\"}\n    props: {core.use: \"living\"}", "ceiling: {surface: \"points\"}\n    props: {core.use: \"living\"}")
			h.DropLines("observations/assumed.jsonl", `{"room": "r-living", "surface": "ceiling"}`)
			for id, z := range map[string]float64{"p-living-2": 2750, "p-living-3": 2750, "p-living-4": 2500} {
				h.Add(houses.Row{"kind": "clear_height", "at": id, "value": z, "sigma": 5})
			}
			placed(t, h, thing{"e-x", "cupboard", living, 3000, 0, 1500})
			h.Add(dimensions("e-x", "width", 2000, "height", c.height)...)
			same(t, found(t, h, "fixture_through_surface"), c.want...)
		})
	}
}

// What lies above the ceiling in pieces of its own came there through it, or through the hole beside it.
func TestPiecesAboveTheCeiling(t *testing.T) {
	const post = `  - {name: "post", shape: "box", at: [200, 200, 0], size: [60, 60, "height"]}
`
	for _, c := range []struct {
		name, post string
		want       []string
	}{{"nothing goes through", "", []string{"e-x ceiling: 200"}}, {"a post goes through a hatch", post, nil}} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			put(t, h, "model/objects/loose.yaml", `object: {name: "Loose", type: "core:object"}
params: [{name: "width", default: 1200}, {name: "depth", default: 400}, {name: "height", default: 2700}]
parts:
  - {name: "low", shape: "box", size: ["width", "depth", 100]}
  - {name: "high", shape: "box", at: [900, 0, 2600], size: [300, "depth", 100]}
`+c.post)
			placed(t, h, thing{"e-x", "loose", living, 3000, 0, 1500})
			if c.post != "" {
				put(t, h, "model/elements/hatch.yaml", `points: [{id: "p-h-1", kind: "structure"}, {id: "p-h-2", kind: "structure"}, {id: "p-h-3", kind: "structure"}, {id: "p-h-4", kind: "structure"}]
elements: [{id: "e-hatch", type: "core:slab_opening", state: "existing", outline: ["p-h-1", "p-h-2", "p-h-3", "p-h-4"], slabs: ["s-upper"]}]
`)
				h.Add(corner("p-h-1", 3500, 1900), corner("p-h-2", 3900, 1900), corner("p-h-3", 3900, 2300), corner("p-h-4", 3500, 2300))
			}
			same(t, found(t, h, "fixture_through_surface"), c.want...)
		})
	}
}

// How high the storey above lies nobody has said, so what is there is not compared with a ladder below.
func TestAStoreyWithoutAHeightIsNotReached(t *testing.T) {
	h := houses.WithoutHeight(t, "detached-house", "s-upper")
	placed(t, h, thing{"e-ladder", "ladder", living, 1780, -500, 640}) // the bed is computed 984 to 84 mm below the floor of the living room
	same(t, found(t, h, "objects_overlap"))
}
