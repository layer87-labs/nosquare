package draft_test

import (
	"cmp"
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

const innerWall, westWall = "w-living-kitchen", "w-living-out-3"

func across(wall, at string, value, sigma float64, source string) string {
	return fmt.Sprintf(`"kind": "thickness", "source": %q, "wall": %q, "at": %q, "value": %g, "sigma": %g, "reference": "finished"`, source, wall, at, value, sigma)
}

func tape(at string, value float64) string { return across(innerWall, at, value, 3, "survey") }

func length(from, to string, value float64) string {
	return fmt.Sprintf(`"kind": "distance", "source": "survey", "from": %q, "to": %q, "value": %.1f, "sigma": 3`, from, to, value)
}

// detail is a later drawing that shows one corner of the kitchen elsewhere: the wall is thinner at that end.
func detail(x float64) string {
	return fmt.Sprintf(`"kind": "coordinate", "source": "plan", "at": "p-kitchen-4", "value": [%g, 4300], "sigma": 10, "drawing": "A-102", "revision": "a", "issued": "2026-07-02"`, x)
}

// measuredRooms are all sides and one or two diagonals of both rooms, the lower ends of the rooms shorter by some mm.
func measuredRooms(shorter float64) []string {
	living, kitchen := 4000-shorter, 3000-shorter
	return []string{
		length("p-living-1", "p-living-2", living), length("p-living-4", "p-living-3", 4000), length("p-living-1", "p-living-4", 4000),
		length("p-living-1", "p-living-3", math.Hypot(4000, 4000)), length("p-living-2", "p-living-4", math.Hypot(living, 4000)),
		length("p-kitchen-1", "p-kitchen-2", kitchen), length("p-kitchen-4", "p-kitchen-3", 3000), length("p-kitchen-2", "p-kitchen-3", 4000),
		length("p-kitchen-1", "p-kitchen-3", math.Hypot(kitchen, 4000)), length("p-kitchen-2", "p-kitchen-4", math.Hypot(3000, 4000)),
	}
}

// A wall is called measured only when measurements support its thickness at both ends. Its shape is not touched.
func TestAWallMeasuredAtOneEndOnlyIsNotCalledMeasured(t *testing.T) {
	const drawn115, told115 = "at the other only the drawing says something: 115 mm", "for the other somebody only stated 115 mm"
	for name, c := range map[string]struct {
		wall          string // the inner one when empty
		drawn, west   int
		sigma         int // of the drawing
		rows          []string
		low, high     float64 // the ends of the wall
		source        string
		atLeast, most float64 // sigma
		found         string
	}{
		"at one corner":             {"", 115, 300, 10, []string{tape("p-living-2", 235)}, 113.8, 234.6, "plan", 55, 65, drawn115},
		"at the other corner":       {"", 115, 300, 10, []string{tape("p-living-3", 235)}, 113.8, 234.6, "plan", 55, 65, drawn115},
		"from the other room":       {"", 115, 300, 10, []string{tape("p-kitchen-1", 235)}, 113.8, 234.5, "plan", 55, 65, drawn115},
		"in the door":               {"", 115, 300, 10, []string{tape("p-door-j1", 235)}, 117.7, 304.4, "plan", 23, 26, drawn115},
		"a rough drawing":           {"", 115, 300, 50, []string{tape("p-living-2", 235)}, 99.3, 234.6, "plan", 60, 75, drawn115},
		"twice at one end":          {"", 115, 300, 10, []string{tape("p-living-2", 235), length("p-living-2", "p-kitchen-1", 235)}, 113.8, 234.8, "plan", 55, 65, drawn115},
		"square rooms do not help":  {"", 115, 300, 10, append(measuredRooms(0), tape("p-living-2", 235)), 137, 233.8, "plan", 45, 60, drawn115},
		"an outside wall":           {westWall, 240, 365, 10, []string{across(westWall, "p-living-1", 300, 3, "survey")}, 301.1, 363.5, "plan", 28, 40, "says something: 365 mm"},
		"stated at the other end":   {"", 115, 300, 10, []string{tape("p-living-2", 235), across(innerWall, "p-living-3", 115, 20, "statement")}, 114.2, 234.6, "assumed", 55, 65, told115},
		"three times as thick":      {"", 115, 300, 10, []string{tape("p-living-2", 365)}, 114.4, 365.5, "plan", 120, 130, drawn115},
		"stated the same there":     {"", 115, 300, 10, []string{tape("p-living-2", 235), across(innerWall, "p-living-3", 235, 20, "statement")}, 123.6, 234.6, "plan", 50, 60, drawn115},
		"stated at the same corner": {"", 365, 300, 10, []string{tape("p-living-2", 235), across(innerWall, "p-living-2", 115, 20, "statement")}, 235.1, 366.1, "plan", 60, 70, "says something: 365 mm"},
		"at both ends":              {"", 115, 300, 10, []string{tape("p-living-2", 235), tape("p-living-3", 233)}, 232.5, 234.5, "survey", 1, 5, ""},
		"on both sides of the door": {"", 115, 300, 10, []string{tape("p-door-j1", 235), tape("p-door-j2", 235)}, 233.5, 235, "survey", 1, 5, ""},
		"thin at the other end":     {"", 115, 300, 10, []string{tape("p-living-2", 235), tape("p-living-3", 115)}, 115, 234.6, "survey", 1, 5, ""},
		"thin by a distance":        {"", 115, 300, 10, []string{tape("p-living-2", 235), length("p-living-3", "p-kitchen-4", 115)}, 115, 234.6, "survey", 1, 5, ""},
		"thin by a diagonal":        {"", 115, 300, 10, []string{tape("p-living-2", 235), length("p-living-1", "p-kitchen-4", math.Hypot(4115, 4000))}, 113.8, 234.6, "survey", 1, 5, ""},
		"thin by both rooms":        {"", 115, 300, 10, append(measuredRooms(60), tape("p-living-2", 235)), 107.2, 233.1, "survey", 1, 6, ""},
		"thin as it is drawn":       {"", 235, 300, 10, []string{tape("p-living-2", 235), detail(4415)}, 115, 235.1, "survey", 1, 5, ""},
		"thin as drawn and stated":  {"", 235, 300, 10, []string{tape("p-living-2", 235), detail(4415), across(innerWall, "p-living-3", 115, 20, "statement")}, 115, 235.1, "survey", 1, 5, ""},
		"the drawing agrees":        {"", 240, 300, 10, []string{tape("p-living-2", 235)}, 235.2, 240.6, "survey", 3, 4, ""},
		"read off a photo":          {"", 115, 300, 10, []string{across(innerWall, "p-living-2", 160, 50, "photo")}, 114.6, 117.9, "survey", 5, 6, ""},
		"a slip and the right one":  {"", 240, 300, 10, []string{tape("p-living-2", 2350), tape("p-living-2", 235)}, 235.3, 240.6, "survey", 3, 4, ""},
	} {
		t.Run(name, func(t *testing.T) {
			store := house(t)
			apply(t, store, twoRooms("a", "2026-03-02", c.drawn, c.west, c.sigma), false)
			var rows strings.Builder
			for i, r := range c.rows {
				fmt.Fprintf(&rows, "{\"id\": \"o-tape-%d\", %s}\n", i+1, r)
			}
			if err := store.Write(ctx, "observations/tape.jsonl", []byte(rows.String())); err != nil {
				t.Fatal(err)
			}
			wall, found := thickness(t, store, cmp.Or(c.wall, innerWall))
			w := wall.Thickness
			if math.Abs(w.Min-c.low) > 1 || math.Abs(w.Max-c.high) > 1 {
				t.Errorf("the wall itself has changed: %+v", w)
			}
			if string(w.Provenance) != c.source || w.Sigma < c.atLeast || w.Sigma > c.most {
				t.Errorf("%+v", w)
			}
			if (found == "") != (c.found == "") || !strings.Contains(found, c.found) {
				t.Errorf("finding %q, want %q", found, c.found)
			}
		})
	}
}

// Where a third wall joins, the face of the living room goes on behind it and is longer than the wall.
func TestAWallMeasuredAtOneEndOnlyWithAJoint(t *testing.T) {
	const bathWall, drawn115 = "w-living-bath", "at the other only the drawing says something: 115 mm"
	joint := func(wall, sigma int) []byte {
		s := string(twoRooms("a", "2026-03-02", wall, 300, sigma))
		for _, x := range [][2]string{
			{"marks: [S, K, N, O], values: [300, 4000, 300]", "marks: [S, K, P, Q, N, O], values: [300, 1900, 116, 1984, 300]"},
			{"box: [C, K, D, N]}", "box: [C, K, D, P]}\n      - {id: bath, name: \"Bath\", box: [C, Q, D, N]}"},
			{"storeys:", "  - {id: thin, name: \"Thin wall\", thickness: 116}\nstoreys:"},
			{"K+1500", "K+500"}, {"K+2400", "K+1400"},
		} {
			if !strings.Contains(s, x[0]) {
				t.Fatalf("the sheet has no %q", x[0])
			}
			s = strings.Replace(s, x[0], x[1], 1)
		}
		return []byte(s)
	}
	bath := func(value float64) string { return across(bathWall, "p-living-3", value, 3, "survey") }
	stated := func(value, sigma float64) string { return across(innerWall, "p-living-3", value, sigma, "statement") }
	const drawn205 = "205 mm"
	const drawn365 = "at the other only the drawing says something: 365 mm"
	for name, c := range map[string]struct {
		drawn         int
		rows          []string
		kitchen, bath string // what is found at the wall to that room
		source        string // of the wall to the kitchen
		atLeast, most float64
		sigma         int // of the drawing, 10 when it is 0
	}{
		"at the corner":            {115, []string{tape("p-living-2", 235)}, drawn115, "", "plan", 50, 70, 0},
		"from the kitchen":         {115, []string{tape("p-kitchen-1", 235)}, drawn115, "", "plan", 50, 70, 0},
		"in the door":              {115, []string{tape("p-door-j1", 235)}, drawn115, "", "plan", 30, 45, 0},
		"at the joint":             {115, []string{tape("p-kitchen-4", 235)}, drawn115, "", "plan", 50, 70, 0},
		"at the joint, drawn 365":  {365, []string{tape("p-kitchen-4", 235)}, "says something: 365 mm", "", "plan", 55, 75, 0},
		"corner and joint":         {115, []string{tape("p-kitchen-1", 235), tape("p-kitchen-4", 235)}, "", "", "survey", 1, 5, 0},
		"both walls, outside":      {115, []string{tape("p-living-2", 235), bath(235)}, drawn115, drawn115, "plan", 50, 70, 0},
		"both walls, drawn 365":    {365, []string{tape("p-living-2", 175), bath(175)}, drawn365, drawn365, "plan", 90, 100, 0},
		"only one is as drawn":     {365, []string{tape("p-living-2", 365), bath(115)}, "", drawn365, "survey", 1, 10, 0},
		"as stated":                {205, []string{tape("p-living-2", 240), stated(205, 10)}, drawn205, "", "assumed", 17, 30, 10},
		"as stated, roughly":       {205, []string{tape("p-living-2", 240), stated(205, 20)}, drawn205, "", "assumed", 17, 30, 10},
		"as stated, rough sheet":   {205, []string{tape("p-living-2", 240), stated(205, 20)}, drawn205, "", "assumed", 17, 30, 30},
		"stated as measured":       {205, []string{tape("p-living-2", 240), stated(240, 20)}, "", "", "survey", 1, 10, 10},
		"stated nearly so":         {205, []string{tape("p-living-2", 240), stated(235, 5)}, "", "", "survey", 1, 10, 30},
		"stated, from the kitchen": {205, []string{tape("p-kitchen-1", 240), stated(205, 10)}, drawn205, "", "assumed", 17, 30, 10},
		"stated, but measured":     {205, []string{tape("p-living-2", 240), tape("p-kitchen-4", 240), stated(205, 10)}, "", "", "survey", 1, 10, 10},
		"stated, but diagonals":    {205, append(measuredRooms(0)[:5:5], tape("p-living-2", 240), length("p-living-1", "p-kitchen-4", math.Hypot(4240, 1900)), length("p-living-2", "p-kitchen-4", math.Hypot(240, 1900)), stated(205, 10)), "", "", "survey", 1, 10, 10},
		"the drawing agrees":       {240, []string{tape("p-living-2", 235)}, "", "", "survey", 1, 10, 0},
	} {
		t.Run(name, func(t *testing.T) {
			store := house(t)
			apply(t, store, joint(c.drawn, cmp.Or(c.sigma, 10)), false)
			var rows strings.Builder
			for i, r := range c.rows {
				fmt.Fprintf(&rows, "{\"id\": \"o-tape-%d\", %s}\n", i+1, r)
			}
			if err := store.Write(ctx, "observations/tape.jsonl", []byte(rows.String())); err != nil {
				t.Fatal(err)
			}
			wall, found := thickness(t, store, innerWall)
			if w := wall.Thickness; string(w.Provenance) != c.source || w.Sigma < c.atLeast || w.Sigma > c.most {
				t.Errorf("%+v", w)
			}
			_, foundAtBath := thickness(t, store, bathWall)
			for _, x := range [][2]string{{found, c.kitchen}, {foundAtBath, c.bath}} {
				if (x[0] == "") != (x[1] == "") || !strings.Contains(x[0], x[1]) {
					t.Errorf("finding %q, want %q", x[0], x[1])
				}
			}
		})
	}
}

// A corner that has a name is named, others are only "the other".
func TestTheEndToMeasureIsNamed(t *testing.T) {
	store := house(t)
	apply(t, store, twoRooms("a", "2026-03-02", 115, 300, 10), false)
	const ground = "model/storeys/ground.yaml"
	model := content(t, store)[ground]
	const corner = `{id: "p-living-3", kind: "corner"`
	if !strings.Contains(model, corner) {
		t.Fatalf("no corner in %s", model)
	}
	if err := store.Write(ctx, ground, []byte(strings.Replace(model, corner, corner+`, label: "C"`, 1))); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, "observations/tape.jsonl", []byte("{\"id\": \"o-tape-1\", "+tape("p-living-2", 235)+"}\n")); err != nil {
		t.Fatal(err)
	}
	if _, found := thickness(t, store, innerWall); found != "was measured 235 mm thick at one place, at corner C only the drawing says something: 115 mm. Measure there too" {
		t.Errorf("finding %q", found)
	}
}

// The example of the issue: drawn, measured, and drawn again otherwise.
func TestALaterPlanContradictsAMeasuredThickness(t *testing.T) {
	store := house(t)
	apply(t, store, twoRooms("a", "2026-03-02", 240, 300, 10), false)
	if err := store.Write(ctx, "observations/tape.jsonl", []byte("{\"id\": \"o-tape-1\", "+tape("p-living-2", 235)+"}\n")); err != nil {
		t.Fatal(err)
	}
	if w, found := thickness(t, store, innerWall); w.Thickness.Provenance != "survey" || w.Thickness.Sigma > 5 || found != "" {
		t.Errorf("before: %+v, %q", w.Thickness, found)
	}
	apply(t, store, twoRooms("b", "2026-06-02", 115, 300, 10), false)
	w, found := thickness(t, store, innerWall)
	if w.Thickness.Provenance != "plan" || w.Thickness.Sigma < 55 {
		t.Errorf("after: %+v", w.Thickness)
	}
	if want := "was measured 235 mm thick at one place, at the other only the drawing says something: 115 mm. Measure there too"; found != want {
		t.Errorf("finding %q", found)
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
