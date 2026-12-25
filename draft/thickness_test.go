package draft_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
)

// twoRooms is a revision of an invented plan: two rooms with a wall of some thickness and a door between them.
func twoRooms(revision, issued string, wall, outer int, sigma int) []byte {
	return fmt.Appendf(nil, `draft: 1
drawing: {number: "A-101", revision: %s, issued: "%s"}
sizes: finished
sigma: %d
chains:
  - {axis: x, marks: [W, A, B, C, D, E], values: [%d, 4000, %d, 3000, 300]}
  - {axis: y, marks: [S, K, N, O], values: [300, 4000, 300]}
walls:
  - {id: outer, name: "Outer wall", thickness: 300, load_bearing: true}
  - {id: west, name: "West wall", thickness: %d, load_bearing: true}
  - {id: inner, name: "Inner wall", thickness: %d}
storeys:
  - id: ground
    name: "Ground floor"
    elevation: 0
    clear_height: 2500
    outline: {box: [W, S, E, O]}
    rooms:
      - {id: living, name: "Living room", box: [A, K, B, N]}
      - {id: kitchen, name: "Kitchen", box: [C, K, D, N]}
    openings:
      - {id: door, type: door, room: living, to: kitchen, span: ["K+1500", "K+2400"], height: 2010, sill: 0}
`, revision, issued, sigma, outer, wall, outer+1, wall)
}

// A drawing does not pull a measured thickness away, and the result says truthfully where it comes from.
func TestAMeasuredThicknessStaysWhenALaterPlanShowsAnother(t *testing.T) {
	tape := func(wall, at string, value int) string {
		return fmt.Sprintf(`"kind": "thickness", "source": "survey", "wall": %q, "at": %q, "value": %d, "sigma": 3, "reference": "finished"`, wall, at, value)
	}
	const inner, west = "w-living-kitchen", "w-living-out-3"
	for name, c := range map[string]struct {
		wall          string
		later, outer  int // what revision b shows
		sigma         int // of the drawing
		rows          []string
		low, high     float64 // of the mean
		even          float64 // how much the wall may differ along its length
		source        string
		found         string
		atLeast, most float64 // sigma
	}{
		"at one corner":              {inner, 115, 300, 10, []string{tape(inner, "p-living-2", 235)}, 232, 236, 3, "survey", "measured 235 mm thick, the drawing shows 115 mm", 0, 5},
		"at the other corner":        {inner, 115, 300, 10, []string{tape(inner, "p-living-3", 235)}, 232, 236, 3, "survey", "235 mm thick, the drawing shows 115 mm", 0, 5},
		"from the other room":        {inner, 115, 300, 10, []string{tape(inner, "p-kitchen-1", 235)}, 232, 236, 3, "survey", "235 mm thick, the drawing shows 115 mm", 0, 5},
		"both corners of one end":    {inner, 115, 300, 10, []string{tape(inner, "p-kitchen-1", 235), tape(inner, "p-living-2", 236)}, 232, 237, 3, "survey", "236 mm thick, the drawing shows 115 mm", 0, 5},
		"at both ends":               {inner, 115, 300, 10, []string{tape(inner, "p-living-2", 235), tape(inner, "p-living-3", 233)}, 231, 236, 4, "survey", "235 mm thick, the drawing shows 115 mm", 0, 5},
		"in the door":                {inner, 115, 300, 10, []string{tape(inner, "p-door-j1", 235)}, 230, 237, 6, "survey", "235 mm thick, the drawing shows 115 mm", 0, 6},
		"on both sides of the door":  {inner, 115, 300, 10, []string{tape(inner, "p-door-j1", 235), tape(inner, "p-door-j2", 235)}, 230, 237, 6, "survey", "235 mm thick, the drawing shows 115 mm", 0, 15},
		"a rough drawing":            {inner, 115, 300, 50, []string{tape(inner, "p-living-2", 235)}, 232, 236, 3, "survey", "235 mm thick, the drawing shows 115 mm", 0, 5},
		"a very exact drawing":       {inner, 115, 300, 2, []string{tape(inner, "p-living-2", 235)}, 225, 236, 8, "survey", "235 mm thick, the drawing shows 115 mm", 0, 10},
		"thicker in the later plan":  {inner, 365, 300, 10, []string{tape(inner, "p-living-2", 235)}, 234, 238, 3, "survey", "235 mm thick, the drawing shows 365 mm", 0, 5},
		"an outside wall":            {west, 240, 365, 10, []string{tape(west, "p-living-1", 300)}, 299, 305, 4, "survey", "300 mm thick, the drawing shows 365 mm", 0, 5},
		"the plan agrees":            {inner, 240, 300, 10, []string{tape(inner, "p-living-2", 235)}, 237.8, 238, 6, "survey", "", 3.5, 3.7},
		"measured across at the end": {inner, 115, 300, 10, []string{tape(inner, "p-living-2", 235), `"kind": "distance", "source": "survey", "from": "p-living-3", "to": "p-kitchen-4", "value": 115, "sigma": 3`}, 170, 185, 125, "", "235 mm thick, the drawing shows 115 mm", 50, 70},
	} {
		t.Run(name, func(t *testing.T) {
			store := house(t)
			apply(t, store, twoRooms("a", "2026-03-02", 240, 300, c.sigma), false)
			var rows strings.Builder
			for i, r := range c.rows {
				fmt.Fprintf(&rows, "{\"id\": \"o-tape-%d\", %s}\n", i+1, r)
			}
			if err := store.Write(ctx, "observations/tape.jsonl", []byte(rows.String())); err != nil {
				t.Fatal(err)
			}
			apply(t, store, twoRooms("b", "2026-06-02", c.later, c.outer, c.sigma), false)
			wall, found := thickness(t, store, c.wall)
			w := wall.Thickness
			if w.Mean < c.low || w.Mean > c.high || w.Max-w.Min > c.even || w.Sigma < c.atLeast || w.Sigma > c.most {
				t.Errorf("%+v", w)
			}
			if c.source != "" && string(w.Provenance) != c.source {
				t.Errorf("called %s", w.Provenance)
			}
			if (found == "") != (c.found == "") || !strings.Contains(found, c.found) {
				t.Errorf("finding %q, want %q", found, c.found)
			}
			if math.IsNaN(w.Sigma) {
				t.Error("no uncertainty")
			}
		})
	}
}

// Measured counts more than drawn, and drawn more than stated, whichever came first.
func TestMeasuredBeforeDrawnBeforeStated(t *testing.T) {
	const wall = "w-living-kitchen"
	stated := func(revision, issued string, thick int) []byte {
		return []byte(strings.Replace(string(twoRooms(revision, issued, thick, 300, 10)), "3000, 300]}", "3000, 300], stated: [3]}", 1))
	}
	for name, at := range map[string]string{"at the corner that was told": "p-living-2", "at the other end": "p-living-3", "from the other room": "p-kitchen-1", "in the door": "p-door-j1"} {
		t.Run(name, func(t *testing.T) {
			store := house(t)
			tape := fmt.Sprintf(`{"id": "o-tape-1", "kind": "thickness", "source": "survey", "wall": %q, "at": %q, "value": 235, "sigma": 3, "reference": "finished"}`+"\n", wall, at)
			expect := func(step string, low, high float64, source, finding string) {
				t.Helper()
				w, found := thickness(t, store, wall)
				if x := w.Thickness; x.Min < low || x.Max > high || string(x.Provenance) != source || !strings.Contains(found, finding) || (found == "") != (finding == "") {
					t.Errorf("%s: %+v, finding %q", step, x, found)
				}
			}
			apply(t, store, stated("a", "2026-03-02", 115), false)
			expect("told", 114, 116, "assumed", "")
			if err := store.Write(ctx, "observations/tape.jsonl", []byte(tape)); err != nil {
				t.Fatal(err)
			}
			expect("measured", 228, 240, "survey", "somebody had stated 115 mm")
			apply(t, store, twoRooms("b", "2026-06-02", 365, 300, 10), false)
			expect("measured and drawn", 230, 242, "survey", "the drawing shows 365 mm")
			if err := store.Write(ctx, "observations/tape.jsonl", nil); err != nil {
				t.Fatal(err)
			}
			expect("drawn", 364, 366, "plan", "")
		})
	}
}

// Where the drawing shows a wall that gets thinner and the tape agrees with it, nothing is made even.
func TestAWallDrawnThinnerAtOneEndStaysSo(t *testing.T) {
	store := house(t)
	apply(t, store, twoRooms("a", "2026-03-02", 240, 300, 10), false)
	const corner = `{"id": "o-detail-1", "kind": "coordinate", "source": "plan", "at": "p-kitchen-4", "value": [4640, 4300], "sigma": 10, "drawing": "A-102", "revision": "a", "issued": "2026-04-02"}` + "\n"
	if err := store.Write(ctx, "observations/detail.jsonl", []byte(corner)); err != nil {
		t.Fatal(err)
	}
	before, _ := thickness(t, store, "w-living-kitchen")
	row := `{"id": "o-tape-1", "kind": "thickness", "source": "survey", "wall": "w-living-kitchen", "at": "p-living-2", "value": 240, "sigma": 3, "reference": "finished"}` + "\n"
	if err := store.Write(ctx, "observations/tape.jsonl", []byte(row)); err != nil {
		t.Fatal(err)
	}
	after, found := thickness(t, store, "w-living-kitchen")
	if found != "" || math.Abs(before.Thickness.Max-before.Thickness.Min-100) > 1 || math.Abs(after.Thickness.Max-after.Thickness.Min-100) > 1 {
		t.Errorf("before %+v, after %+v, finding %q", before.Thickness, after.Thickness, found)
	}
}

func thickness(t *testing.T, store *storage.Memory, id string) (*geometry.Wall, string) {
	t.Helper()
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := geometry.Derive(ctx, b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	findings, err := check.Run(ctx, b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	message := ""
	for _, f := range findings {
		if strings.HasPrefix(f.Rule, "wall_thickness_") && f.Objects[0] == id {
			message = f.Message
		}
	}
	for _, w := range r.Geometry.Walls {
		if w.ID == id {
			return w, message
		}
	}
	t.Fatalf("no wall %s", id)
	return nil, ""
}
