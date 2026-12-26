package geometry_test

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// cottage is an invented house of 8 by 7 metres with a gable roof of 45 degrees, 300 mm thick. The attic is set back by a
// metre on both long sides. A shed dormer lies over its front wall, which has a window and stands at 1000.
type cottage struct {
	left, right float64 // sides of the dormer
	eaves       float64 // where its roof ends in front; 0 for no dormer
	outline     float64 // where the outline of the attic runs in front
	front       string  // faces of the front wall, none when it is empty
	state       string  // of the front wall
	west        float64 // side of the attic
	floor       float64 // of the attic
	sill, head  float64 // of the window, above that floor
	rooms       string  // more of them
	recessed    bool    // the outline of the attic follows the dormer: knee walls, side walls and the front wall are 1 to 5
	northOf     float64 // how far the ground floor goes on behind the house
	eastOf      float64 // and to the right of it
	flush       bool    // the main roof ends at the walls of the house at the right
	change      func(*houses.House)
}

const frontWall = `[{room: "r-att", edge: ["p-atti-1", "p-atti-2"]}, {outline: "s-attic", edge: ["p-att-1", "p-att-2"]}]`

func ringOf(name string) string {
	return fmt.Sprintf(`["p-%[1]s-1", "p-%[1]s-2", "p-%[1]s-3", "p-%[1]s-4"]`, name)
}

func (c cottage) build(t *testing.T) *houses.House {
	t.Helper()
	h := houses.Open(t, filepath.Join("testdata", "below-roof"))
	write := func(name, text string) {
		if err := h.Write(t.Context(), name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	write("observations/test.jsonl", "")
	at := func(id string, value ...float64) {
		h.Add(houses.Row{"kind": "coordinate", "at": id, "value": value, "sigma": 5, "source": "plan"})
	}
	points := func(kind, name string, places ...[]float64) string {
		text := ""
		for i, p := range places {
			id := fmt.Sprintf("p-%s-%d", name, i+1)
			at(id, p...)
			text += fmt.Sprintf("  - {id: %q, kind: %q}\n", id, kind)
		}
		return text
	}
	box := func(name string, x1, y1, x2, y2 float64) string {
		return points("corner", name, []float64{x1, y1}, []float64{x2, y1}, []float64{x2, y2}, []float64{x1, y2})
	}
	walls := func(storey, room, in, out string, first, last int) string {
		text := ""
		for i := first; i <= last; i++ {
			text += fmt.Sprintf("  - {id: \"w-%[1]s-%[2]d\", type: \"core:wall\", top: \"roof\", faces: [{room: %[3]q, edge: [\"p-%[4]s-%[2]d\", \"p-%[4]s-%[5]d\"]}, {outline: %[6]q, edge: [\"p-%[1]s-%[2]d\", \"p-%[1]s-%[5]d\"]}]}\n",
				out, i, room, in, i%last+1, storey)
		}
		return text
	}
	write("model/storeys/low.yaml", fmt.Sprintf(`storey: {id: "s-low", outline: %s}
rooms:
  - {id: "r-low", name: "Room", type: "core:room", lod: 1, boundary: %s, floor: {surface: "level"}, ceiling: {surface: "level"}}
walls:
%sopenings: []
points:
%s%s`, ringOf("low"), ringOf("lowi"), walls("s-low", "r-low", "lowi", "low", 1, 4), box("low", 0, 0, 8000+c.eastOf, 7000+c.northOf), box("lowi", 300, 300, 7700+c.eastOf, 6700+c.northOf)))

	front, openings := "", "openings: []\n"
	if c.front != "" {
		front = fmt.Sprintf("  - {id: \"w-att-1\", type: \"core:wall\", top: \"roof\", state: %q, faces: %s}\n", c.state, c.front)
		openings = `openings:
  - {id: "op-win", type: "core:window", host: "w-att-1", reference: "finished", jambs: {inside: ["p-win-1", "p-win-2"]}}
`
		at("p-win-1", 4000, 1300)
		at("p-win-2", 5000, 1300)
		h.Add(houses.Row{"kind": "dimension", "target": "op-win", "param": "height", "value": c.head - c.sill}, houses.Row{"kind": "dimension", "target": "op-win", "param": "sill_height", "value": c.sill})
		openings += `points:
  - {id: "p-win-1", kind: "opening_edge", on: ["p-atti-1", "p-atti-2"]}
  - {id: "p-win-2", kind: "opening_edge", on: ["p-atti-1", "p-atti-2"]}
`
	} else {
		openings += "points:\n"
	}
	extra := ""
	if c.rooms != "" {
		extra = box("eaves", c.west+300, c.outline+300, 7700, 1000)
	}
	var attic, inside string
	outline, boundary, sides := ringOf("att"), ringOf("atti"), walls("s-attic", "r-att", "atti", "att", 2, 4)
	if c.recessed {
		attic = points("corner", "att", []float64{0, 2000}, []float64{2500, 2000}, []float64{2500, 1000}, []float64{5500, 1000}, []float64{5500, 2000}, []float64{8000, 2000}, []float64{8000, 6000}, []float64{0, 6000})
		inside = points("corner", "atti", []float64{300, 2300}, []float64{2800, 2300}, []float64{2800, 1300}, []float64{5200, 1300}, []float64{5200, 2300}, []float64{7700, 2300}, []float64{7700, 5700}, []float64{300, 5700})
		more := `", "p-%[1]s-5", "p-%[1]s-6", "p-%[1]s-7", "p-%[1]s-8"]`
		outline, boundary = strings.Replace(outline, `"]`, fmt.Sprintf(more, "att"), 1), strings.Replace(boundary, `"]`, fmt.Sprintf(more, "atti"), 1)
		sides = walls("s-attic", "r-att", "atti", "att", 1, 8)
	} else {
		attic, inside = box("att", c.west, c.outline, 8000, 6000), box("atti", c.west+300, 1300, 7700, 5700)
	}
	write("model/storeys/attic.yaml", fmt.Sprintf(`storey: {id: "s-attic", outline: %s}
rooms:
  - {id: "r-att", name: "Attic", type: "core:room", lod: 1, boundary: %s, floor: {surface: "level"}, ceiling: {surface: "roof"}}
%swalls:
%s%s%s%s%s%s`, outline, boundary, c.rooms, front, sides, openings, attic, inside, extra))

	verge := 8300.0
	if c.flush {
		verge = 8000
	}
	roof := points("roof", "r", []float64{-300, -500, 2900}, []float64{verge, -500, 2900}, []float64{verge, 3500, 6900}, []float64{-300, 3500, 6900}, []float64{verge, 7500, 2900}, []float64{-300, 7500, 2900})
	elements := `elements:
  - {id: "e-roof", type: "core:roof", planes: [{id: "south", points: ["p-r-1", "p-r-2", "p-r-3", "p-r-4"]}, {id: "north", points: ["p-r-4", "p-r-3", "p-r-5", "p-r-6"]}]}
`
	if c.eaves != 0 { // it rises by 200 mm on a metre and meets the main roof at 2250
		z := 5400 - (1000-c.eaves)/5
		roof += points("roof", "d", []float64{c.left, c.eaves, z}, []float64{c.right, c.eaves, z}, []float64{c.right, 2250, 5650}, []float64{c.left, 2250, 5650})
		elements += `  - {id: "e-dormer", type: "core:roof", planes: [{id: "top", points: ` + ringOf("d") + "}]}\n"
		h.Add(houses.Row{"kind": "dimension", "target": "e-dormer", "param": "thickness", "value": 150})
	}
	h.Add(houses.Row{"kind": "dimension", "target": "e-roof", "param": "thickness", "value": 300})
	write("model/elements/roof.yaml", "points:\n"+roof+elements)
	write("model/building.yaml", `building: {id: "bldg-test", name: "Cottage", datum: {point: "p-low-1", x_axis_to: "p-low-2", storey: "s-low"}}
storeys:
  - {id: "s-low", name: "Ground floor"}
  - {id: "s-attic", name: "Attic"}
`)
	h.Add(houses.Row{"kind": "level_transfer", "from": "s-low", "to": "s-attic", "value": c.floor, "sigma": 1}, houses.Row{"kind": "clear_height", "at": "p-lowi-1", "value": 2500})
	level := func(room, surface, to string) {
		row := houses.Row{"kind": "constraint", "relation": "level", "target": map[string]string{"room": room, "surface": surface}}
		if to != "" {
			row["to"] = to
		}
		h.Add(row)
	}
	level("r-low", "floor", "s-low")
	level("r-low", "ceiling", "")
	level("r-att", "floor", "s-attic")
	if c.rooms != "" {
		level("r-eaves", "floor", "s-attic")
	}
	if c.change != nil {
		c.change(h)
	}
	return h
}

// dormer has an overhang of half a metre in front of its wall.
func dormer(change func(*cottage)) cottage {
	c := cottage{left: 2500, right: 5500, eaves: 500, outline: 1000, front: frontWall, state: "existing", floor: 2800, sill: 1700, head: 2300}
	if change != nil {
		change(&c)
	}
	return c
}

// cheeksOf are the pieces that close the dormer, as "x1..x2 y1..y2" in the plan.
func cheeksOf(t *testing.T, c cottage) []string {
	t.Helper()
	_, r := c.build(t).Derive()
	roof := houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer")
	var result []string
	for _, s := range roof.Cheeks {
		low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
		for _, p := range s.Bottom {
			for i := range low {
				low[i], high[i] = min(low[i], math.Round(p[i])), max(high[i], math.Round(p[i]))
			}
		}
		result = append(result, fmt.Sprintf("%.0f..%.0f %.0f..%.0f", low[0], high[0], low[1], high[1]))
	}
	return result
}

func TestCheeksOfADormer(t *testing.T) {
	low := func(wall string) func(*houses.House) {
		return func(h *houses.House) {
			h.Edit("model/storeys/attic.yaml", `id: "`+wall+`", type: "core:wall", top: "roof"`, `id: "`+wall+`", type: "core:wall", top: "height"`)
			h.Add(houses.Row{"kind": "dimension", "target": wall, "param": "height", "value": 1500})
		}
	}
	for _, test := range []struct {
		name   string
		dormer cottage
		want   string
	}{
		{"its roof ends at the wall", dormer(func(c *cottage) { c.eaves = 1000 }), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"overhang", dormer(nil), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"overhang of 50 mm", dormer(func(c *cottage) { c.eaves = 950 }), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"overhang, a window up to the roof", dormer(func(c *cottage) { c.head = 2450 }), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"overhang, a window as high as the wall", dormer(func(c *cottage) { c.head = 2600 }), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"a door, the roof ends at the wall", dormer(func(c *cottage) { c.eaves, c.sill = 1000, 0 }), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"overhang, a door", dormer(func(c *cottage) { c.sill = 0 }), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"overhang, a wall that begins above the main roof", dormer(func(c *cottage) {
			c.floor, c.sill, c.head = 4200, 300, 900
		}), "2500..4000 1000..1100, 5000..5500 1000..1100, 4000..5000 1000..1100, 5400..5500 1000..1300, 5400..5500 1300..2059, 2500..2600 1000..1300, 2500..2600 1300..2059"},
		{"overhang, a wall that does not reach the roof", dormer(func(c *cottage) {
			c.sill, c.head = 500, 1000
			c.change = low("w-att-1")
		}), "2500..5500 500..600, 5400..5500 500..1000, 5400..5500 1300..2059, 5400..5500 1000..1300, 2500..2600 500..1000, 2500..2600 1300..2059, 2500..2600 1000..1300"},
		{"overhang, a wall shorter than the dormer", dormer(func(c *cottage) {
			c.west, c.change = 3500, low("w-att-4")
		}), "5400..5500 1300..2059, 2600..3500 1300..1400, 2500..2600 1300..2059"},
		{"overhang around a corner of the house", dormer(func(c *cottage) { c.left, c.right = 7000, 8250 }), "7000..7100 1300..2059"},
		{"overhang on three sides", dormer(func(c *cottage) { c.left, c.right = -200, 8200 }), ""},
		{"nobody recorded a wall of the attic", dormer(func(c *cottage) {
			c.front, c.change = "", func(h *houses.House) {
				h.DropLines("model/storeys/attic.yaml", `id: "w-att-`)
				h.Edit("model/storeys/attic.yaml", "walls:\n", "walls: []\n")
			}
		}), "2500..5500 500..600, 5400..5500 500..2059, 2500..2600 500..2059"},
		{"no front wall, but the outline says where it is", dormer(func(c *cottage) { c.front = "" }), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"the front wall is only planned", dormer(func(c *cottage) { c.state = "planned" }), "2500..5500 500..600, 5400..5500 500..2059, 2500..2600 500..2059"},
		{"the dormer is planned like its front wall", dormer(func(c *cottage) {
			c.state, c.change = "planned", func(h *houses.House) {
				h.Edit("model/elements/roof.yaml", `id: "e-dormer",`, `id: "e-dormer", state: "planned",`)
			}
		}), "5400..5500 1300..2059, 2500..2600 1300..2059"},
		{"the front wall is removed", dormer(func(c *cottage) { c.state = "removed" }), "2500..5500 500..600, 5400..5500 500..2059, 2500..2600 500..2059"},
		{"an inner wall", dormer(func(c *cottage) {
			c.outline, c.front = 0, `[{room: "r-att", edge: ["p-atti-1", "p-atti-2"]}, {room: "r-eaves", edge: ["p-eaves-4", "p-eaves-3"]}]`
			c.rooms = "  - {id: \"r-eaves\", name: \"Front\", type: \"core:room\", lod: 1, boundary: " + ringOf("eaves") + ", floor: {surface: \"level\"}, ceiling: {surface: \"roof\"}}\n"
		}), "2500..5500 500..600, 5400..5500 500..1000, 5400..5500 1300..2059, 2500..2600 500..1000, 2500..2600 1300..2059"},
		{"a low room below the main roof in front", dormer(func(c *cottage) {
			c.outline, c.front = 0, `[{room: "r-att", edge: ["p-atti-1", "p-atti-2"]}, {room: "r-eaves", edge: ["p-eaves-4", "p-eaves-3"]}]`
			c.rooms = "  - {id: \"r-eaves\", name: \"Eaves\", type: \"core:room\", lod: 1, boundary: " + ringOf("eaves") + ", floor: {surface: \"level\"}, ceiling: {surface: \"level\"}}\n"
			c.change = func(h *houses.House) {
				h.Add(houses.Row{"kind": "clear_height", "at": "p-eaves-1", "value": 600}, houses.Row{"kind": "constraint", "relation": "level", "target": map[string]string{"room": "r-eaves", "surface": "ceiling"}})
			}
		}), "5400..5500 1300..2059, 2500..2600 1300..2059"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := strings.Join(cheeksOf(t, test.dormer), ", "); got != test.want {
				t.Errorf("closed at %s, want %s", got, test.want)
			}
		})
	}
}

// A wall behind the edge closes the gap down to its foot. What is below that foot is closed under the wall and not at the
// edge of the roof.
func TestTheGapBelowAWallBehindTheEdge(t *testing.T) {
	c := dormer(func(c *cottage) { c.floor, c.sill, c.head = 4200, 300, 900 })
	_, r := c.build(t).Derive()
	roof := houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer")
	s := roof.Cheeks[0]
	near(t, "from the underside of the main roof", s.Bottom[0][2], 3975.7, 0.2)
	near(t, "to the foot of the wall", s.Top[0][2], 4200, 0)
}

// lowerRoof adds a roof of 150 mm below the main one. Each plane is given by its corners.
func (c *cottage) lowerRoof(planes ...[][]float64) {
	c.change = func(h *houses.House) {
		points, list := "", ""
		for k, corners := range planes {
			name := fmt.Sprintf("wing%d", k)
			for i, p := range corners {
				id := fmt.Sprintf("p-%s-%d", name, i+1)
				h.Add(houses.Row{"kind": "coordinate", "at": id, "value": p, "sigma": 5, "source": "plan"})
				points += fmt.Sprintf("  - {id: %q, kind: \"roof\"}\n", id)
			}
			list += fmt.Sprintf("{id: %q, points: %s}, ", name, ringOf(name))
		}
		h.Edit("model/elements/roof.yaml", "points:\n", "points:\n"+points)
		h.Edit("model/elements/roof.yaml", "elements:\n", "elements:\n  - {id: \"e-wing\", type: \"core:roof\", planes: ["+strings.TrimSuffix(list, ", ")+"]}\n")
		h.Add(houses.Row{"kind": "dimension", "target": "e-wing", "param": "thickness", "value": 150})
	}
}

// The walls of the main house go up to its roof. Nothing stands in front of them where that roof hangs out over a lower one,
// wherever along the wall that one is, and nothing hangs in the house.
func TestNoPieceBesideTheWallsOverALowerRoof(t *testing.T) {
	type house struct {
		cottage
		free [4]float64 // no piece here: x and y from, x and y to
	}
	// the side walls of the dormer stand far inside the house, where the wing has no roof
	verge := beside(0, 0, 0)
	verge.flush = true
	verge.lowerRoof([][]float64{{8000, 0, 1500}, {11000, 0, 1400}, {11000, 7000, 1400}, {8000, 7000, 1500}})
	all := map[string]house{"verge over a wing beside a dormer": {verge, [4]float64{0, 0, 8000, 7000}}}
	for _, x := range [][2]float64{{1300, 3500}, {4300, 6500}, {500, 850}, {0, 8000}} {
		c := dormer(func(c *cottage) { c.eaves, c.northOf = 0, 3000 })
		c.lowerRoof([][]float64{{x[0], 6000, 2700}, {x[1], 6000, 2700}, {x[1], 10000, 1700}, {x[0], 10000, 1700}})
		all[fmt.Sprintf("eaves over a wing from %.0f to %.0f", x[0], x[1])] = house{c, [4]float64{300, 6001, 7700, 10000}}
	}
	for _, down := range []float64{600, 1500} {
		for _, shift := range []float64{0, 400} { // the ridge beside lies further back
			c := dormer(func(c *cottage) { c.eaves, c.eastOf = 0, 4000 })
			low, ridge := 2900-down, 6900-down
			c.lowerRoof([][]float64{{8000, -500 + shift, low}, {12000, -500 + shift, low}, {12000, 3500 + shift, ridge}, {8000, 3500 + shift, ridge}},
				[][]float64{{8000, 3500 + shift, ridge}, {12000, 3500 + shift, ridge}, {12000, 7500 + shift, low}, {8000, 7500 + shift, low}})
			all[fmt.Sprintf("gable %.0f lower and %.0f further back", down, shift)] = house{c, [4]float64{8001, 1000, 12000, 6000}}
		}
	}
	for name, h := range all {
		t.Run(name, func(t *testing.T) {
			_, r := h.build(t).Derive()
			for _, s := range houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Cheeks {
				low, high := plane.PlanRing(s.Bottom).Bounds()
				if high[0] > h.free[0] && low[0] < h.free[2] && high[1] > h.free[1] && low[1] < h.free[3] {
					t.Errorf("a piece from %v to %v", s.Bottom, s.Top)
				}
			}
		})
	}
}
