package geometry_test

import (
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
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
		}), "4000..5000 1000..1100, 2500..4000 1000..1100, 5000..5500 1000..1100, 5400..5500 1000..1224, 5400..5500 1300..2059, 2500..2600 1000..1224, 2500..2600 1300..2059"},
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
		{"a gable", dormer(gabled), "2500..2600 1300..1314, 5400..5500 1300..1314"},
		{"a gable without walls", dormer(func(c *cottage) { gabled(c); noWalls(c) }), "2500..4000 500..600, 2500..2600 500..1314, 4000..5500 500..600, 5400..5500 500..1314"},
		{"a hip", dormer(hipped), "2500..2600 1300..1314, 5400..5500 1300..1314"},
		{"a hip without walls", dormer(func(c *cottage) { hipped(c); noWalls(c) }), "2500..5500 500..600, 2500..2636 500..600, 5364..5500 500..600, 2500..2600 500..573, 2500..2600 500..1314, 5400..5500 500..573, 5400..5500 500..1314"},
		{"overhang in front of the house, the wall is too low", dormer(func(c *cottage) {
			c.eaves, c.outline, c.sill, c.head = -300, 0, 500, 1000
			tooLow(c, "w-att-1")
		}), "2500..4000 0..100, 5000..5500 0..100, 4000..5000 0..100, 5400..5500 1300..2059, 5400..5500 0..1300, 2500..2600 1300..2059, 2500..2600 0..1300"},
		{"overhang in front of the house, the wall is removed", dormer(func(c *cottage) { c.eaves, c.outline, c.state = -300, 0, "removed" }), "2500..5500 0..100, 5400..5500 0..2059, 2500..2600 0..2059"},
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

// gabled and hipped are dormers of 150 mm over the front wall, half a metre in front of it, with their ridge at 4000.
func gabled(c *cottage) {
	c.eaves = 0
	c.roof("e-dormer", [][]float64{{2500, 500, 4900}, {4000, 500, 6000}, {4000, 2600, 6000}, {2500, 1500, 4900}},
		[][]float64{{4000, 500, 6000}, {5500, 500, 4900}, {5500, 1500, 4900}, {4000, 2600, 6000}})
}

func hipped(c *cottage) {
	c.eaves = 0
	c.roof("e-dormer", [][]float64{{2500, 500, 4900}, {5500, 500, 4900}, {4000, 1600, 6000}},
		[][]float64{{2500, 500, 4900}, {4000, 1600, 6000}, {4000, 2600, 6000}, {2500, 1500, 4900}},
		[][]float64{{5500, 500, 4900}, {5500, 1500, 4900}, {4000, 2600, 6000}, {4000, 1600, 6000}})
}

// noWalls leaves out the walls of the attic.
func noWalls(c *cottage) {
	c.front = ""
	before := c.change
	c.change = func(h *houses.House) {
		if before != nil {
			before(h)
		}
		h.DropLines("model/storeys/attic.yaml", `id: "w-att-`)
		h.Edit("model/storeys/attic.yaml", "walls:\n", "walls: []\n")
	}
}

// tooLow makes a wall of the attic 1500 mm high.
func tooLow(c *cottage, wall string) {
	before := c.change
	c.change = func(h *houses.House) {
		if before != nil {
			before(h)
		}
		h.Edit("model/storeys/attic.yaml", `id: "`+wall+`", type: "core:wall", top: "roof"`, `id: "`+wall+`", type: "core:wall", top: "height"`)
		h.Add(houses.Row{"kind": "dimension", "target": wall, "param": "height", "value": 1500})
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
func (c *cottage) lowerRoof(planes ...[][]float64) { c.roof("e-wing", planes...) }

func (c *cottage) roof(roof string, planes ...[][]float64) {
	before := c.change
	c.change = func(h *houses.House) {
		if before != nil {
			before(h)
		}
		points, list := "", ""
		for k, corners := range planes {
			name := fmt.Sprintf("%s%d", roof[2:], k)
			var ids []string
			for i, p := range corners {
				id := fmt.Sprintf("p-%s-%d", name, i+1)
				ids = append(ids, id)
				h.Add(houses.Row{"kind": "coordinate", "at": id, "value": p, "sigma": 5, "source": "plan"})
				points += fmt.Sprintf("  - {id: %q, kind: \"roof\"}\n", id)
			}
			list += fmt.Sprintf("{id: %q, points: [%s]}, ", name, strings.Join(ids, ", "))
		}
		h.Edit("model/elements/roof.yaml", "points:\n", "points:\n"+points)
		h.Edit("model/elements/roof.yaml", "elements:\n", "elements:\n  - {id: \""+roof+"\", type: \"core:roof\", planes: ["+strings.TrimSuffix(list, ", ")+"]}\n")
		h.Add(houses.Row{"kind": "dimension", "target": roof, "param": "thickness", "value": 150})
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
	for _, short := range []float64{90, 300, 450} { // it ends in front of the wall
		c := dormer(func(c *cottage) { c.eaves, c.northOf = 0, 3000 })
		c.lowerRoof([][]float64{{0, 6000 + short, 2700}, {8000, 6000 + short, 2700}, {8000, 10000, 1700}, {0, 10000, 1700}})
		all[fmt.Sprintf("eaves over a roof that ends %.0f mm in front of the wall", short)] = house{c, [4]float64{300, 6001, 7700, 10000}}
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

// Where a planned wall closes the gap, the piece that closes it until then is not there with the plan.
func TestAPlannedWallTakesThePlaceOfAPiece(t *testing.T) {
	at := func(solids []geometry.Solid) (places []string) {
		for _, s := range solids {
			low, high := plane.PlanRing(s.Bottom).Bounds()
			places = append(places, fmt.Sprintf("%.0f..%.0f", math.Round(low[1]), math.Round(high[1])))
		}
		return places
	}
	for state, planned := range map[string]string{"planned": "[1300..2059 1300..2059]", "removed": "", "existing": ""} {
		_, r := dormer(func(c *cottage) { c.state = state }).build(t).Derive()
		x := houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer")
		switch {
		case planned == "" && x.CheeksPlanned != nil:
			t.Errorf("%s: %v", state, *x.CheeksPlanned)
		case planned != "" && (x.CheeksPlanned == nil || r.Geometry.Version != "1.10"):
			t.Errorf("%s: nothing for the plan, format %s", state, r.Geometry.Version)
		case planned != "" && (fmt.Sprint(at(*x.CheeksPlanned)) != planned || fmt.Sprint(at(x.Cheeks)) == planned):
			t.Errorf("%s: %v, with the plan %v", state, at(x.Cheeks), at(*x.CheeksPlanned))
		}
	}
}

// Where roofs lie one over the other, a wall ends at one of them and a ceiling follows one of them.
func TestNothingIsBuiltTwice(t *testing.T) {
	wing := func(c *cottage) {
		c.lowerRoof([][]float64{{8000, -1000, 600}, {12000, -1000, 600}, {12000, 2000, 2600}, {8000, 2000, 2600}},
			[][]float64{{8000, 2000, 2600}, {12000, 2000, 2600}, {12000, 5000, 600}, {8000, 5000, 600}})
	}
	flush := func(c *cottage) { c.eaves, c.outline = 0, 0 }
	for name, c := range map[string]cottage{
		"dormer":                                  dormer(nil),
		"dormer flush with the house":             dormer(func(c *cottage) { c.eaves, c.outline = -1, 0 }),
		"gable":                                   dormer(gabled),
		"hip":                                     dormer(hipped),
		"beside a dormer the attic stands back":   beside(300, 200, 200),
		"gable of a wing below":                   dormer(func(c *cottage) { flush(c); wing(c) }),
		"gable of a wing below, the wall is low":  dormer(func(c *cottage) { flush(c); wing(c); tooLow(c, "w-att-2") }),
		"the wall begins above the main roof":     dormer(func(c *cottage) { c.floor, c.sill, c.head = 4200, 300, 900 }),
		"dormer up to the front, the wall behind": dormer(func(c *cottage) { c.eaves = -1 }),
		"gable of a wing below a hip": dormer(func(c *cottage) {
			c.eaves, c.floor = 0, 2500
			c.change = func(h *houses.House) {
				h.Edit("model/elements/roof.yaml", `{id: "north", points: ["p-r-4", "p-r-3", "p-r-5", "p-r-6"]}`,
					`{id: "north", points: ["p-r-4", "p-r-3", "p-r-5", "p-r-6"]}, {id: "east", points: ["p-r-2", "p-r-5", "p-r-3"]}`)
				h.Edit("observations/test.jsonl", `[8300,3500,6900]`, `[4300,3500,6900]`)
			}
			c.lowerRoof([][]float64{{8000, 1000, 1000}, {11000, 1000, 1000}, {11000, 2000, 2400}, {8000, 2000, 2400}},
				[][]float64{{8000, 2000, 2400}, {11000, 2000, 2400}, {11000, 3000, 1000}, {8000, 3000, 1000}})
		}),
		"lean-to in the wall": leanTo(100, "existing"),
		"wing below the eaves": dormer(func(c *cottage) {
			c.eaves = 0
			c.lowerRoof([][]float64{{2000, -3000, 2000}, {6000, -3000, 2000}, {6000, 300, 2300}, {2000, 300, 2300}})
		}),
	} {
		t.Run(name, func(t *testing.T) {
			_, r := c.build(t).Derive()
			kit := plane.NewKit(t.Context())
			type body struct {
				name string
				geometry.Solid
			}
			var all []body
			for _, w := range r.Geometry.Walls {
				for _, s := range w.Solids {
					all = append(all, body{w.ID, s})
				}
			}
			for _, x := range r.Geometry.Roofs {
				for _, s := range x.Cheeks {
					all = append(all, body{"piece of " + x.ID, s})
				}
			}
			common := func(a, b []geometry.Point3) plane.Shape {
				return kit.Intersection(kit.Sound(plane.PlanRing(a)), kit.Sound(plane.PlanRing(b)))
			}
			for i, a := range all {
				for _, b := range all[:i] {
					if strings.HasPrefix(a.name, "piece") && strings.HasPrefix(b.name, "piece") {
						continue // at the corner of a roof they meet
					}
					if both := common(a.Bottom, b.Bottom); both.Area() > 1e3 {
						at := both.Inside()
						from, to := max(plane.Fit(a.Bottom).Z(at), plane.Fit(b.Bottom).Z(at)), min(plane.Fit(a.Top).Z(at), plane.Fit(b.Top).Z(at))
						if to-from > 10 {
							t.Errorf("%s and %s are both at %v from %.0f to %.0f", a.name, b.name, at, from, to)
						}
					}
				}
			}
			facets := houses.By(t, r.Geometry.Rooms, func(x *geometry.Room) string { return x.ID }, "r-att").Ceiling.Facets
			for i, a := range facets {
				for _, b := range facets[:i] {
					if area := common(a, b).Area(); area > 1e4 {
						t.Errorf("two ceilings over %.2f m²", area/1e6)
					}
				}
			}
		})
	}
}

// Where one roof lies over another, a wall ends at the lower one, unless its storey goes up through it.
func TestTheRoofAWallEndsAt(t *testing.T) {
	shed := func(c *cottage, corners ...[]float64) { c.lowerRoof(corners) }
	for _, test := range []struct {
		name  string
		house cottage
		wall  string
		at    plane.P2
		top   float64
	}{
		{"the front of a dormer", dormer(nil), "w-att-1", plane.P2{3000, 1150}, 5277},
		{"beside it", dormer(nil), "w-att-1", plane.P2{1000, 1150}, 4126},
		{"the storey below a dormer that comes up to the front", dormer(func(c *cottage) { c.eaves = -1 }), "w-low-1", plane.P2{4000, 150}, 3126},
		{"a second roof on top of the main one: in doubt it goes up to the upper one", dormer(func(c *cottage) {
			c.eaves = 0
			shed(c, []float64{-300, 2500, 8000}, []float64{2000, 2500, 8000}, []float64{2000, 4500, 8000}, []float64{-300, 4500, 8000})
		}), "w-att-4", plane.P2{150, 3000}, 7850},
		{"the wing below the overhang of the house, however low its roof comes", dormer(func(c *cottage) {
			c.eaves, c.eastOf = 0, 3000
			shed(c, []float64{8000, 0, 1700}, []float64{11000, 0, 1700}, []float64{11000, 7000, 2600}, []float64{8000, 7000, 2600})
		}), "w-low-1", plane.P2{8150, 150}, 1568},
		{"above a lower roof that reaches a little into the house", dormer(func(c *cottage) {
			c.eaves = 0
			shed(c, []float64{2000, 5800, 1700}, []float64{6000, 5800, 1700}, []float64{6000, 6500, 1700}, []float64{2000, 6500, 1700})
		}), "w-att-3", plane.P2{4000, 5850}, 4126},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, r := test.house.build(t).Derive()
			var tops []float64
			for _, s := range houses.By(t, r.Geometry.Walls, func(x *geometry.Wall) string { return x.ID }, test.wall).Solids {
				if plane.PlanRing(s.Bottom).Contains(test.at) {
					tops = append(tops, plane.Fit(s.Top).Z(test.at))
				}
			}
			if len(tops) != 1 || math.Abs(tops[0]-test.top) > 2 {
				t.Errorf("it goes up to %.0f, want %.0f", tops, test.top)
			}
		})
	}
}

// leanTo is a roof beside the attic, from 3100 down to 2800, whose upper end lies so far in the right wall.
func leanTo(into float64, state string) cottage {
	return dormer(func(c *cottage) {
		c.eaves = 0
		if into < 0 {
			return
		}
		c.lowerRoof([][]float64{{8000 - into, 1500, 3100}, {11000, 1500, 2800}, {11000, 5500, 2800}, {8000 - into, 5500, 3100}})
		before := c.change
		c.change = func(h *houses.House) {
			before(h)
			h.Edit("model/elements/roof.yaml", `{id: "e-wing", `, fmt.Sprintf(`{id: "e-wing", state: %q, `, state))
		}
	})
}

func volume(solids []geometry.Solid) (v float64) {
	for _, s := range solids {
		at := plane.PlanRing(s.Bottom)
		c, _ := plane.Polygon(at).Centroid()
		v += math.Abs(at.DoubleArea()) / 2 * (plane.Fit(s.Top).Z(c) - plane.Fit(s.Bottom).Z(c)) / 1e9
	}
	return v
}

// A lean-to whose upper end lies in the wall takes nothing of the wall above it, whether it is there, planned or gone.
func TestALeanToInTheWall(t *testing.T) {
	walls := func(c cottage) (map[string]float64, *geometry.Geometry) {
		_, r := c.build(t).Derive()
		found := map[string]float64{}
		for _, w := range r.Geometry.Walls {
			found[w.ID] = volume(w.Solids)
		}
		return found, r.Geometry
	}
	want, _ := walls(leanTo(-1, ""))
	for _, state := range []string{"existing", "planned", "removed"} {
		for _, into := range []float64{5, 100, 300} {
			t.Run(fmt.Sprintf("%s %.0f", state, into), func(t *testing.T) {
				got, g := walls(leanTo(into, state))
				for id, v := range want {
					if math.Abs(got[id]-v) > 0.005 {
						t.Errorf("%s has %.3f m³, without the lean-to %.3f", id, got[id], v)
					}
				}
				for _, x := range g.Roofs {
					if v := volume(x.Cheeks); v > 0.005 {
						t.Errorf("%s has pieces of %.3f m³", x.ID, v)
					}
				}
				// the section at y = 3500 cuts the wall once at each place, from the floor to the main roof
				for x := 7750.0; x < 8000; x += 100 {
					var cut []string
					for _, w := range g.Walls {
						for _, s := range w.Solids {
							if at := (plane.P2{x, 3495}); w.Storey == "s-attic" && plane.PlanRing(s.Bottom).Contains(at) {
								cut = append(cut, fmt.Sprintf("%.0f..%.0f", plane.Fit(s.Bottom).Z(at), plane.Fit(s.Top).Z(at)))
							}
						}
					}
					if len(cut) != 1 || !strings.HasPrefix(cut[0], "2800..64") {
						t.Errorf("at %.0f the section shows %v", x, cut)
					}
				}
			})
		}
	}
}

// A roof that is planned or gone changes nothing of what is there.
func TestARoofThatIsNotThereShortensNothing(t *testing.T) {
	look := func(low float64, state string) string {
		c := dormer(func(c *cottage) {
			c.eaves = 0
			if state != "" {
				c.roof("e-new", [][]float64{{-300, -500, low}, {8300, -500, low}, {8300, 7500, low}, {-300, 7500, low}})
				before := c.change
				c.change = func(h *houses.House) {
					before(h)
					h.Edit("model/elements/roof.yaml", `{id: "e-new", `, fmt.Sprintf(`{id: "e-new", state: %q, `, state))
				}
			}
		})
		_, r := c.build(t).Derive()
		out := ""
		for _, w := range r.Geometry.Walls {
			out += fmt.Sprintf("%s %.2f\n", w.ID, volume(w.Solids))
		}
		for _, room := range r.Geometry.Rooms {
			highest := math.Inf(-1)
			for _, f := range room.Ceiling.Facets {
				for _, p := range f {
					highest = max(highest, p[2])
				}
			}
			out += fmt.Sprintf("%s %.0f\n", room.ID, highest)
		}
		return out
	}
	want := look(0, "")
	for _, state := range []string{"planned", "removed"} {
		for _, low := range []float64{2500, 5200, 9000} {
			if got := look(low, state); got != want {
				t.Errorf("a %s roof at %.0f: %s, without it %s", state, low, got, want)
			}
		}
	}
}

// A tower whose storey stands in a flat roof that nobody has cut out goes up to its own roof, however low the flat one is.
// A finding says so.
func TestARoofThroughAStorey(t *testing.T) {
	for _, low := range []float64{4300, 4990, 5010, 5500} {
		c := dormer(func(c *cottage) {
			c.eaves = 0
			c.change = func(h *houses.House) {
				h.Edit("observations/test.jsonl", "6900]", "8000]")
				h.Edit("observations/test.jsonl", "2900]", "7999]")
			}
			c.roof("e-flat", [][]float64{{-300, -500, low}, {8300, -500, low}, {8300, 7500, low}, {-300, 7500, low}})
		})
		_, r := c.build(t).Derive()
		for _, s := range houses.By(t, r.Geometry.Walls, func(x *geometry.Wall) string { return x.ID }, "w-att-3").Solids {
			if top := s.Top[0][2]; top < 7600 {
				t.Errorf("flat roof at %.0f: a wall ends at %.0f", low, top)
			}
		}
		found := slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.Rule == "roof_through_storey" && s.ID == "e-flat" })
		if !found {
			t.Errorf("flat roof at %.0f: no finding", low)
		}
	}
	over := func(z float64) [][]float64 {
		return [][]float64{{-300, -500, z}, {8300, -500, z}, {8300, 7500, z}, {-300, 7500, z}}
	}
	// a flat roof 3 m above the floor of the attic and one 2.4 m higher; low and high are fields of the two
	two := func(low, high string) cottage {
		return dormer(func(c *cottage) {
			c.eaves = 0
			c.change = func(h *houses.House) {
				h.Edit("observations/test.jsonl", "6900]", "8200]")
				h.Edit("observations/test.jsonl", "2900]", "8199]")
				h.Edit("model/elements/roof.yaml", `{id: "e-roof", `, `{id: "e-roof", `+high)
			}
			c.roof("e-flat", over(5800))
			before := c.change
			c.change = func(h *houses.House) {
				before(h)
				h.Edit("model/elements/roof.yaml", `{id: "e-flat", `, `{id: "e-flat", `+low)
			}
		})
	}
	for name, c := range map[string]cottage{"new one higher": two(`state: "removed", `, `state: "planned", `), "new one lower": two(`state: "planned", `, `state: "removed", `)} {
		_, r := c.build(t).Derive()
		for _, s := range houses.By(t, r.Geometry.Walls, func(x *geometry.Wall) string { return x.ID }, "w-att-3").Solids {
			if top := s.Top[0][2]; top < 7800 {
				t.Errorf("a roof is renewed, the %s: the wall that is there ends at %.0f", name, top)
			}
		}
	}
	past := dormer(func(c *cottage) { // its underside meets that of the main roof at about 2500
		c.change = func(h *houses.House) {
			h.Edit("observations/test.jsonl", "2250,5650]", "2850,5770]")
		}
	})
	// a bungalow: the only storey goes on by 3 m below a flat roof, and the eaves of the house hang 600 mm over that; the attic is out of the way
	garage := dormer(func(c *cottage) {
		c.eaves, c.eastOf, c.floor = 0, 3000, 20000
		c.lowerRoof([][]float64{{8000, -100, 2500}, {11100, -100, 2500}, {11100, 7100, 2500}, {8000, 7100, 2500}})
		before := c.change
		c.change = func(h *houses.House) {
			before(h)
			h.Edit("observations/test.jsonl", `"value":[8300,`, `"value":[8600,`)
		}
	})
	for name, c := range map[string]cottage{"dormer": dormer(nil), "gable dormer": dormer(gabled), "lean-to in the wall": leanTo(300, "existing"),
		"a roof is renewed, the new one higher": two(`state: "removed", `, `state: "planned", `), "a roof is renewed, the new one lower": two(`state: "planned", `, `state: "removed", `),
		"a planned roof over the one there": two("", `state: "planned", `), "a planned roof below the one there": two(`state: "planned", `, ""), "a removed roof below the one there": two(`state: "removed", `, ""),
		"a dormer that reaches past the main roof": past, "a garage below the eaves": garage} {
		if _, r := c.build(t).Derive(); slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.Rule == "roof_through_storey" }) {
			t.Errorf("%s: a roof goes through a storey", name)
		}
	}
}

// When what closes the roof with the plan cannot be computed, that is said, and the pieces of the house as it is stay.
func TestClosingsOfThePlanFailAlone(t *testing.T) {
	b, whole := dormer(func(c *cottage) { c.state = "planned" }).build(t).Derive()
	roof := func(r *geometry.Result) *geometry.Roof {
		return houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer")
	}
	if roof(whole).CheeksPlanned == nil {
		t.Fatal("the plan changes nothing")
	}
	derive := func(fails func(n int) bool) (*geometry.Result, int) {
		n := 0
		r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(k *plane.Kit, rule, id string) {
			if rule == geometry.ClosingsMissing && id == "e-dormer" {
				if n++; fails(n) {
					k.Broken(fault.New(fault.Geometry, id, "spoiled"))
				}
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		return r, n
	}
	_, all := derive(func(int) bool { return false })
	r, _ := derive(func(n int) bool { return n > all/2 })
	if x := roof(r); !reflect.DeepEqual(x.Cheeks, roof(whole).Cheeks) || x.CheeksPlanned != nil {
		t.Errorf("%d pieces, %d in the whole house, with the plan %v", len(x.Cheeks), len(roof(whole).Cheeks), x.CheeksPlanned)
	}
	if !slices.ContainsFunc(r.Geometry.Broken, func(x *geometry.Broken) bool { return x.ID == "e-dormer" && x.Rule == geometry.ClosingsMissing }) {
		t.Error("nothing says so")
	}
}

// failInside derives a building once for each operation inside a function of the package, and lets that one fail.
func failInside(t *testing.T, b *building.Building, function string, look func(n int, r *geometry.Result)) {
	t.Helper()
	inside := func() bool {
		pc := make([]uintptr, 40)
		frames := runtime.CallersFrames(pc[:runtime.Callers(2, pc)])
		for {
			f, more := frames.Next()
			if strings.HasSuffix(f.Function, "(*work)."+function) {
				return true
			}
			if !more {
				return false
			}
		}
	}
	for n := 1; ; n++ {
		at := 0
		r, err := geometry.Derive(t.Context(), b, geometry.Probed(func(k *plane.Kit) {
			if inside() {
				if at++; at == n {
					k.Broken(fault.New(fault.Geometry, "", "spoiled"))
				}
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		if at < n {
			if n == 1 {
				t.Errorf("nothing is computed in %s", function)
			}
			return
		}
		if len(r.Geometry.Broken) == 0 {
			t.Errorf("operation %d fails and nothing says so", n)
		}
		look(n, r)
	}
}

// The sides of a roof share what is known about its overhang, but nothing that was not finished.
func TestAnOverhangThatFailsIsNotShared(t *testing.T) {
	b, whole := dormer(gabled).build(t).Derive()
	size := func(r *geometry.Result) float64 {
		return volume(houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer").Cheeks)
	}
	most := size(whole)
	failInside(t, b, "overhang", func(n int, r *geometry.Result) {
		if got := size(r); got > most+1e-6 {
			t.Errorf("operation %d fails: closing pieces of %.4f m³, %.4f in the whole house", n, got, most)
		}
	})
}

// A flat roof over a part of the attic goes on through no storey, also when that cannot be computed to the end.
func TestNoRoofThroughAStoreyWhenThatFails(t *testing.T) {
	b, whole := dormer(func(c *cottage) {
		c.eaves = 0
		c.change = func(h *houses.House) {
			h.Edit("observations/test.jsonl", "6900]", "8200]")
			h.Edit("observations/test.jsonl", "2900]", "8199]")
		}
		c.roof("e-flat", [][]float64{{-300, -500, 5400}, {5000, -500, 5400}, {5000, 7500, 5400}, {-300, 7500, 5400}})
	}).build(t).Derive()
	found := func(r *geometry.Result) bool {
		return slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.Rule == "roof_through_storey" })
	}
	if found(whole) {
		t.Fatal("found in the whole house")
	}
	failInside(t, b, "goesThrough", func(n int, r *geometry.Result) {
		if found(r) {
			t.Errorf("operation %d fails: a roof goes through a storey", n)
		}
	})
}
