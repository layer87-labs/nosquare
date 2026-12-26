package geometry_test

import (
	"fmt"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// southSide is the ground floor of a cottage without a dormer, with more points in the south side of its outline. Other
// walls there meet at p-mi inside.
func southSide(t *testing.T, outline, points, wall string, rows ...houses.Row) (*geometry.Storey, *geometry.Geometry) {
	t.Helper()
	const low = "model/storeys/low.yaml"
	h := dormer(func(c *cottage) { c.eaves = 0 }).build(t)
	h.Edit(low, `outline: ["p-low-1", `, `outline: ["p-low-1", `+outline+", ")
	h.Edit(low, "points:\n", "points:\n"+points)
	if wall != "" {
		h.Edit(low, `boundary: ["p-lowi-1", `, `boundary: ["p-lowi-1", "p-mi", `)
		h.DropLines(low, `"w-low-1"`)
		h.Edit(low, "walls:\n", wall)
	}
	h.Add(rows...)
	_, r := h.Derive()
	return houses.By(t, r.Geometry.Storeys, func(x *geometry.Storey) string { return x.ID }, "s-low"), r.Geometry
}

func measuredAt(id string, x, y float64) houses.Row {
	return houses.Row{"kind": "coordinate", "at": id, "value": []float64{x, y}, "sigma": 1}
}

func onLine(id, a, b string) string {
	return fmt.Sprintf("  - {id: %q, kind: \"opening_edge\", on: [%q, %q]}\n", id, a, b)
}

// The edges of a window lie on the side of the house. When they were measured some millimetres in front of it, nothing
// stands in front of the wall.
func TestNoSheetInFrontOfAWall(t *testing.T) {
	storey, g := southSide(t, `"p-o1", "p-o2"`, onLine("p-o1", "p-low-1", "p-low-2")+onLine("p-o2", "p-low-1", "p-low-2"), "",
		measuredAt("p-o1", 1200, -20), measuredAt("p-o2", 2700, -20))
	if len(storey.Outline) != 4 {
		t.Errorf("the outline bends on its side: %v", storey.Outline)
	}
	noSheets(t, g)
}

// noSheets looks at the four corners of the ground floor: nothing else is left between its rooms and walls.
func noSheets(t *testing.T, g *geometry.Geometry) {
	t.Helper()
	junctions := 0
	for _, w := range g.Walls {
		for _, s := range w.Solids {
			if w.Storey != "s-low" || s.Role != "junction" {
				continue
			}
			junctions++
			low, high := plane.PlanRing(s.Bottom).Bounds()
			if min(high[0]-low[0], high[1]-low[1]) < 200 {
				t.Errorf("a sheet at %s: %v", w.ID, s.Bottom)
			}
		}
	}
	if junctions != 4 {
		t.Errorf("%d pieces at the corners, want 4", junctions)
	}
}

// The same holds in the room.
func TestNoSheetInFrontOfAWallInARoom(t *testing.T) {
	wall := `walls:
  - {id: "w-low-1", type: "core:wall", top: "roof", faces: [{room: "r-low", edge: ["p-lowi-1", "p-lowi-2"]}, {outline: "s-low", edge: ["p-low-1", "p-low-2"]}]}
`
	for _, at := range [][2]float64{{350, 320}, {2700, 320}, {7600, 320}, {350, 420}, {7600, 420}} { // near both corners and between them
		_, g := southSide(t, `"p-o1"`, onLine("p-o1", "p-low-1", "p-low-2")+onLine("p-mi", "p-lowi-1", "p-lowi-2"), wall,
			measuredAt("p-o1", 1200, 0), measuredAt("p-mi", at[0], at[1]))
		noSheets(t, g) // however large the sheet, the corner beside it stays
	}
}

// Two walls that meet in a point of a side bend there, so the outline does as well.
func TestTheOutlineBendsWhereAWallEnds(t *testing.T) {
	face := `  - {id: "w-low-%s", type: "core:wall", top: "roof", faces: [{room: "r-low", edge: ["%s", "%s"]}, {outline: "s-low", edge: ["%s", "%s"]}]}` + "\n"
	storey, g := southSide(t, `"p-m"`, onLine("p-m", "p-low-1", "p-low-2")+onLine("p-mi", "p-lowi-1", "p-lowi-2"),
		"walls:\n"+fmt.Sprintf(face, "a", "p-lowi-1", "p-mi", "p-low-1", "p-m")+fmt.Sprintf(face, "b", "p-mi", "p-lowi-2", "p-m", "p-low-2"),
		measuredAt("p-m", 4000, 20), measuredAt("p-mi", 4000, 300))
	if len(storey.Outline) != 5 {
		t.Fatalf("the outline runs past the end of a wall: %v", storey.Outline)
	}
	noSheets(t, g)
}

// The corners of a recess lie on the line of the side, and the outline bends there all the same.
func TestARecessStaysInTheOutline(t *testing.T) {
	storey, _ := southSide(t, `"p-n1", "p-n2", "p-n3", "p-n4"`,
		onLine("p-n1", "p-low-1", "p-low-2")+onLine("p-n4", "p-low-1", "p-low-2")+"  - {id: \"p-n2\", kind: \"corner\"}\n  - {id: \"p-n3\", kind: \"corner\"}\n", "",
		measuredAt("p-n1", 3000, 0), measuredAt("p-n2", 3000, 100), measuredAt("p-n3", 5000, 100), measuredAt("p-n4", 5000, 0))
	if len(storey.Outline) != 8 {
		t.Errorf("%v", storey.Outline)
	}
}

// A window beside a recess, or between points that were placed from others, lies on the side all the same.
func TestNoSheetBesideARecess(t *testing.T) {
	recess := onLine("p-n1", "p-low-1", "p-low-2") + onLine("p-n4", "p-low-1", "p-low-2") + "  - {id: \"p-n2\", kind: \"corner\"}\n  - {id: \"p-n3\", kind: \"corner\"}\n"
	corners := []houses.Row{measuredAt("p-n1", 5000, 0), measuredAt("p-n2", 5000, 100), measuredAt("p-n3", 6000, 100), measuredAt("p-n4", 6000, 0)}
	storey, _ := southSide(t, `"p-o1", "p-o2", "p-n1", "p-n2", "p-n3", "p-n4"`, recess+onLine("p-o1", "p-low-1", "p-low-2")+onLine("p-o2", "p-o1", "p-low-2"), "",
		append(corners, measuredAt("p-o1", 1200, -20), measuredAt("p-o2", 2700, -20))...)
	if len(storey.Outline) != 8 {
		t.Errorf("the outline bends on its side: %v", storey.Outline)
	}
}
