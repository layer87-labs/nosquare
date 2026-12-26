package draw

import (
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// timberAt is a straight member in the wall between the study and the living room of the detached house, seen from the
// study: from and to in x and z, its front so many mm in front of the plaster at y = 4360 (negative: behind it).
func timberAt(g *geometry.Geometry, id, kind, material string, from, to p2, width, front float64) *geometry.Element {
	back := front - 100
	side := func(a, b p2) []p3 {
		return []p3{{a[0], 4360 + front, a[1]}, {a[0], 4360 + back, a[1]}, {b[0], 4360 + back, b[1]}, {b[0], 4360 + front, b[1]}}
	}
	u := p2{to[0] - from[0], to[1] - from[1]}
	half := width / 2 / math.Hypot(u[0], u[1])
	n := p2{-u[1] * half, u[0] * half}
	solid := geometry.Solid{Role: "body", Bottom: side(from.Sub(n), to.Sub(n)), Top: side(from.Add(1, n), to.Add(1, n))}
	if u[0] == 0 {
		solid.Bottom, solid.Top = side(from.Sub(n), from.Add(1, n)), side(to.Sub(n), to.Add(1, n))
	}
	e := &geometry.Element{
		ID: id, Type: kind, Storey: "s-ground", Storeys: []string{"s-ground"}, Determined: true, State: "existing",
		Axis:   &[2]p3{{from[0], 4300, from[1]}, {to[0], 4300, to[1]}},
		Solids: []geometry.Solid{solid},
		Props:  map[string]any{"core.material": material},
	}
	description := g.Types["core:post"]
	g.Types[kind] = description
	g.Elements = append(g.Elements, e)
	return e
}

func drawnMembers(t *testing.T, g *geometry.Geometry) map[string][]line {
	t.Helper()
	m := modelOf(t, g, "en", 0)
	for _, w := range m.wallsOf(m.room["r-study"]) {
		if w.frame.look[1] > -0.99 {
			continue
		}
		found := map[string][]line{}
		for _, x := range w.draw(25, map[string]int{}).Flat() {
			if path, ok := x.(Path); ok && path.Style.Layer == "A-ELEMENT" {
				points := path.Points
				if path.Closed {
					points = append(points[:len(points):len(points)], points[0])
				}
				found[path.Style.ID] = append(found[path.Style.ID], points)
			}
		}
		return found
	}
	t.Fatal("the study has no wall in the south")
	return nil
}

func TestFrameOnTheSheetOfARoom(t *testing.T) {
	g := load(t, "detached-house")
	timberAt(g, "e-a-post", "core:post", "oak", p2{1800, 0}, p2{1800, 2100}, 160, 2)
	timberAt(g, "e-a-rail", "core:beam", "oak", p2{360, 1000}, p2{3360, 1000}, 120, 6)
	timberAt(g, "e-a-brace", "core:brace", "oak", p2{1000, 0}, p2{1800, 1600}, 120, 8)
	timberAt(g, "e-a-head", "core:beam", "oak", p2{360, 2180}, p2{3360, 2180}, 160, -12)
	timberAt(g, "e-a-ring", "core:ring_beam", "concrete", p2{360, 2380}, p2{3360, 2380}, 160, -10)
	drawn := drawnMembers(t, g)
	for _, id := range []string{"e-a-post", "e-a-rail", "e-a-brace", "e-a-head"} {
		if len(drawn[id]) == 0 {
			t.Errorf("%s is missing", id)
		}
	}
	if len(drawn["e-a-ring"]) > 0 {
		t.Error("a ring beam under the plaster is drawn")
	}
	w := modelOf(t, g, "en", 0)
	var s func(x float64) float64
	for _, side := range w.wallsOf(w.room["r-study"]) {
		if side.frame.look[1] < -0.99 {
			s = func(x float64) float64 { return side.frame.s(p2{x, 4360}) }
		}
	}
	// The rail was measured 4 mm and the brace 6 mm in front of the post. Both end at it all the same.
	low, high := min(s(1720), s(1880)), max(s(1720), s(1880))
	for _, id := range []string{"e-a-rail", "e-a-brace"} {
		for _, l := range drawn[id] {
			for i := 1; i < len(l); i++ {
				if middle := (l[i-1][0] + l[i][0]) / 2; middle > low+3 && middle < high-3 {
					t.Errorf("%s runs across the post: %v", id, l)
				}
			}
		}
	}
}

// A joist that does not meet the wall at a right angle is as wide on the sheet as it is, and no wider by the way it
// moves along the room.
func TestJoistsOnTheSheetOfARoomAreCut(t *testing.T) {
	m := modelOf(t, load(t, "terraced-house"), "en", 0)
	joists := 0
	for _, w := range m.wallsOf(m.room["r-kitchen"]) {
		if math.Abs(w.frame.look[0]) < 0.9 {
			continue // the first and the last joist run along these walls
		}
		for _, x := range w.draw(25, map[string]int{}).Flat() {
			path, ok := x.(Path)
			if !ok || path.Style.ID != "e-kitchen-joists" {
				continue
			}
			joists++
			low, high := ring(path.Points).Bounds()
			if width := high[0] - low[0]; width > 150 {
				t.Errorf("wall %s: a joist of 140 mm is drawn %.0f mm wide", w.letter, width)
			}
		}
	}
	if joists < 8 {
		t.Errorf("%d joists", joists)
	}
}

// A rail of an old front lies a few mm in front of the wall at one end and a few mm behind it at the other. Its edges
// are drawn from end to end, and those of the post in front of it too.
func TestEdgesOfATimberDoNotBreakOff(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	flat := func(x0, y0, x1, y1 float64, at plane.Plane, tag string) face {
		return face{outline: area{rectangle(x0, y0, x1, y1)}, plane: at, tag: tag, id: tag}
	}
	s := m.newScene([]face{
		flat(0, 0, 4000, 3000, plane.Plane{A: 0, B: 0, C: 0}, "wall"),
		flat(0, 1000, 4000, 1120, plane.Plane{A: 0.005, B: 0, C: -9}, "element rail"+timber), // from 9 in front to 11 behind
		flat(3500, 0, 3660, 3000, plane.Plane{A: 0, B: 0, C: 14}, "element post"+timber),     // behind the rail all the way
		flat(0, 2000, 4000, 2160, plane.Plane{A: 0, B: 0, C: 14}, "element ring"),
	}, shape{}, 60)
	length := map[string]float64{}
	for _, x := range s.edges() {
		length[s.faces[x.face].tag] += x.line.Length()
	}
	if got := length["element rail"+timber]; math.Abs(got-2*4000-2*120) > 330 || got < 2*3830 {
		t.Errorf("%.0f mm of the rail are seen", got)
	}
	if length["element ring"] > 0 {
		t.Error("what lies behind the plaster is seen")
	}
}
