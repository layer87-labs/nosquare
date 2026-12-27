package geometry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

// raftersFile has the cases below with what has to be found in each. viewer/tests/rafters.test.ts reads it too: the viewer
// has the same rules in its own language.
const raftersFile = "testdata/rafters-below-panels.json"

type raftersCase struct {
	Name     string `json:"name"`
	Field    string `json:"field"`
	Geometry struct {
		Roofs    []*geometry.Roof       `json:"roofs"`
		Solar    []*geometry.SolarField `json:"solar"`
		Elements []*geometry.Element    `json:"elements"`
	} `json:"geometry"`
	Want struct {
		*geometry.Rafters
		Rows    []geometry.RafterRow `json:"rows"`
		Planned int                  `json:"planned"`
		Usual   []geometry.Step      `json:"usual"`
		Wide    []geometry.Step      `json:"wide"`
	} `json:"want"`
}

// member is a row of rafters, or a single one without spacing, on the south side of the detached house: x and y of its
// ends in mm. It lies in the depth of the rafters of the example.
type member struct {
	id                 string
	x0, y0, x1, y1     float64
	width, spacing, to float64
	source, more       string
	pitch              float64 // of its rise per length in plan, when it is not that of the roof
}

func withRafters(t *testing.T, members ...member) *houses.House {
	h := houses.Example(t, "detached-house")
	const file = "model/elements/structure.yaml"
	text := h.Text(file)
	start := strings.Index(text, `  - id: "e-rafters-south"`)
	end := strings.Index(text, `  - id: "e-rafters-north"`)
	var points, elements strings.Builder
	for _, m := range members {
		rise := 0.8
		if m.pitch > 0 {
			rise = m.pitch
		}
		z := func(y float64) float64 { return 3358 + (y+480)*rise }
		at := func(n int, x, y float64) {
			id := fmt.Sprintf("p-%s-%d", m.id, n)
			fmt.Fprintf(&points, "  - {id: %q, kind: \"structure\"}\n", id)
			h.Add(houses.Row{"kind": "coordinate", "at": id, "value": []float64{x, y, z(y)}, "source": m.source, "sigma": 10})
		}
		at(1, m.x0, m.y0)
		at(2, m.x1, m.y1)
		fmt.Fprintf(&elements, "  - id: \"e-%[1]s\"\n    type: \"core:rafter\"\n    line: [\"p-%[1]s-1\", \"p-%[1]s-2\"]\n    ends: \"plumb\"\n%[2]s", m.id, m.more)
		sizes := map[string]float64{"width": m.width, "height": 220}
		if m.spacing > 0 {
			at(3, m.to, m.y0)
			fmt.Fprintf(&elements, "    towards: \"p-%s-3\"\n", m.id)
			sizes["spacing"] = m.spacing
		}
		for param, v := range sizes {
			h.Add(houses.Row{"kind": "dimension", "target": "e-" + m.id, "param": param, "value": v, "source": m.source})
		}
	}
	text = text[:start] + elements.String() + text[end:]
	text = strings.Replace(text, "points:\n", "points:\n"+points.String(), 1)
	for n := 1; n <= 3; n++ {
		text = strings.Replace(text, fmt.Sprintf("  - {id: \"p-rafters-south-%d\", kind: \"structure\"}\n", n), "", 1)
	}
	if err := h.Write(context.Background(), file, []byte(text)); err != nil {
		t.Fatal(err)
	}
	h.DropLines("observations/plan.jsonl", "rafters-south")
	return h
}

// withDormer puts a dormer on the south side, with panels, by the heights of its front and its back.
func withDormer(h *houses.House, front, back float64) *houses.House {
	points := ""
	for i, p := range [][3]float64{{3000, 1000, front}, {7000, 1000, front}, {7000, 3400, back}, {3000, 3400, back}} {
		id := fmt.Sprintf("p-dormer-%d", i+1)
		points += fmt.Sprintf("  - {id: %q, kind: \"roof\"}\n", id)
		h.Add(houses.Row{"kind": "coordinate", "at": id, "value": p, "source": "plan", "sigma": 30})
	}
	h.Edit("model/elements/roof.yaml", "elements:\n", points+"elements:\n  - id: \"e-dormer\"\n    type: \"core:roof\"\n    planes:\n      - {id: \"front\", points: [\"p-dormer-1\", \"p-dormer-2\", \"p-dormer-3\", \"p-dormer-4\"]}\n")
	h.Edit("model/elements/solar.yaml", "elements:\n", "elements:\n  - id: \"e-solar-dormer\"\n    type: \"core:solar_panels\"\n    state: \"planned\"\n    panels: {roof: \"e-dormer\", plane: \"front\", size: [1000, 1650], upright: true, gap: 20, edge: 100, clearance: 100, places: [[200, 200], [1300, 200]]}\n")
	return h
}

// onTheEdge is a side of a roof in any direction, rounded as a building is, with rafters whose edges lie just where those
// of the panels do.
func onTheEdge(name string, degrees float64) raftersCase {
	turn, rise := degrees*math.Pi/180, math.Tan(35*math.Pi/180)
	slant := math.Hypot(1, rise)
	up := geometry.Point2{math.Cos(turn), math.Sin(turn)}
	at := func(x, y, above float64) geometry.Point3 {
		p := y / slant
		return geometry.Point3{x*up[1] + p*up[0], -x*up[0] + p*up[1], 3000 + p*rise + above*slant}.Round()
	}
	box := func(x, y, width, height, above, thick float64) geometry.Solid {
		s := geometry.Solid{Role: "body"}
		for _, c := range [][2]float64{{x, y}, {x + width, y}, {x + width, y + height}, {x, y + height}} {
			s.Bottom, s.Top = append(s.Bottom, at(c[0], c[1], above)), append(s.Top, at(c[0], c[1], above+thick))
		}
		return s
	}
	c := raftersCase{Name: name, Field: "e-solar"}
	c.Geometry.Roofs = []*geometry.Roof{{ID: "e-roof", Type: "core:roof", Provenance: observation.Survey, Determined: true,
		Planes: []geometry.RoofPlane{{ID: "s", Pitch: 35, Ring: []geometry.Point3{at(0, 0, 0), at(9000, 0, 0), at(9000, 6000, 0), at(0, 6000, 0)}}}}}
	f := &geometry.SolarField{ID: "e-solar", OnRoof: geometry.OnRoof{Roof: "e-roof", Plane: "s"}, Provenance: observation.Survey, Determined: true, State: building.Planned}
	for k := range 4 {
		f.Panels = append(f.Panels, geometry.Panel{Row: 1, Column: k + 1, Solid: box(1000+1154*float64(k), 500, 1134, 1762, 80, 40)})
	}
	c.Geometry.Solar = []*geometry.SolarField{f}
	e := &geometry.Element{ID: "e-rafters", Type: "core:rafter", Direction: geometry.Point2{math.Round(up[0]*1e4) / 1e4, math.Round(up[1]*1e4) / 1e4},
		Provenance: observation.Survey, SizeProvenance: observation.Survey, Determined: true, State: building.Existing}
	for _, x := range []float64{920, 921, 2000, 2010, 3005, 3000, 5596} {
		e.Solids = append(e.Solids, box(x, 0, 80, 6000, -330, 200))
	}
	e.Count = len(e.Solids)
	c.Geometry.Elements = []*geometry.Element{e}
	return c
}

func (c raftersCase) with(found *geometry.Rafters) raftersCase {
	found.Openings = nil // the viewer does not ask for them
	c.Want.Rafters, c.Want.Rows, c.Want.Planned = found, found.Rows(), found.Planned()
	c.Want.Usual, c.Want.Wide = found.Spacing()
	return c
}

func TestRaftersOfAllKindsBelowPanels(t *testing.T) {
	const low, high, solar = -480.0, 4360.0, "model/elements/solar.yaml"
	numbers := func(r *geometry.Rafters) (n []int) {
		for _, x := range r.Under {
			n = append(n, x.Number)
		}
		return n
	}
	is := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	var cases []raftersCase
	for _, x := range []struct {
		name  string
		field string
		house func(t *testing.T) *houses.House
		look  func(t *testing.T, r *geometry.Rafters)
	}{
		{"a rafter in two pieces with a window between them", "", func(t *testing.T) *houses.House {
			h := withRafters(t, member{id: "below", x0: 7600, y0: low, x1: 7600, y1: 300, width: 80, source: "plan"},
				member{id: "above", x0: 7600, y0: 1600, x1: 7600, y1: high, width: 120, source: "survey"})
			h.Edit(solar, "size: [1134, 1762]", "size: [900, 1700]")
			h.Edit(solar, "upright: true", "upright: false\n      places: [[7100, 300], [7100, 2600], [7100, 3600]]")
			h.Edit(solar, "clearance: 200", "clearance: 20")
			return h
		}, func(t *testing.T, r *geometry.Rafters) {
			is(t, "numbers", numbers(r), []int{1, 1})
			if len(r.Under) == 2 {
				a, b := r.Under[0], r.Under[1]
				is(t, "elements", []string{a.Element, b.Element}, []string{"e-below", "e-above"})
				is(t, "widths", []float64{a.Width, b.Width}, []float64{80, 120})
				is(t, "sources", []geometry.Provenance{a.Basis, a.Size, b.Basis, b.Size}, []geometry.Provenance{observation.Plan, observation.Plan, observation.Survey, observation.Survey})
				if b.From-a.To < 1200 {
					t.Errorf("no gap at the window: %v to %v, %v to %v", a.From, a.To, b.From, b.To)
				}
			}
		}},
		{"a row turned by 4.7 degrees", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "turned", x0: -260, y0: low, x1: 140, y1: high, width: 80, spacing: 750, to: 10980, source: "plan"})
		}, func(t *testing.T, r *geometry.Rafters) {
			is(t, "with a distance", len(r.Under), 0)
			is(t, "at an angle", r.Askew, []string{"e-turned"})
		}},
		{"a row turned by 2.4 degrees", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "slight", x0: -260, y0: low, x1: -57, y1: high, width: 80, spacing: 750, to: 10980, source: "survey"})
		}, func(t *testing.T, r *geometry.Rafters) {
			if len(r.Under) == 0 || r.Under[0].Ends == nil {
				t.Fatalf("both ends of a crooked rafter are not told: %+v", r.Under)
			}
			near(t, "from end to end", r.Crooked(), 203, 3)
			near(t, "the end at the eaves from the left edge", r.Under[0].Ends[0], 790, 5)
		}},
		{"straight ones and one at an angle", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "straight", x0: -260, y0: low, x1: -260, y1: high, width: 80, spacing: 750, to: 4200, source: "plan"},
				member{id: "angle", x0: 5000, y0: low, x1: 8000, y1: high, width: 100, source: "plan"})
		}, func(t *testing.T, r *geometry.Rafters) {
			is(t, "at an angle", r.Askew, []string{"e-angle"})
			if len(r.Under) < 5 {
				t.Errorf("%d straight ones", len(r.Under))
			}
		}},
		{"two rows one above the other", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "lower", x0: 0, y0: low, x1: 0, y1: 1900, width: 80, spacing: 800, to: 10800, source: "survey"},
				member{id: "upper", x0: 100, y0: 1950, x1: 100, y1: high, width: 80, spacing: 800, to: 10900, source: "survey"})
		}, func(t *testing.T, r *geometry.Rafters) {
			rows := r.Rows()
			is(t, "rows", len(rows), 2)
			for _, row := range rows {
				for _, s := range row.Steps[1 : len(row.Steps)-1] {
					near(t, "distance of neighbours", s.Length, 800*float64(1+s.Between), 1)
				}
			}
		}},
		{"a planned one among them", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "there", x0: -260, y0: low, x1: -260, y1: high, width: 80, spacing: 750, to: 10980, source: "plan"},
				member{id: "new", x0: 2400, y0: low, x1: 2400, y1: high, width: 80, source: "plan", more: "    state: \"planned\"\n"})
		}, func(t *testing.T, r *geometry.Rafters) { is(t, "planned", r.Planned(), 1) }},
		{"a single one", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "one", x0: 5000, y0: low, x1: 5000, y1: high, width: 80, source: "survey"})
		}, func(t *testing.T, r *geometry.Rafters) { is(t, "numbers", numbers(r), []int{1}) }},
		{"doubled ones", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "first", x0: 0, y0: low, x1: 0, y1: high, width: 80, spacing: 900, to: 10000, source: "survey"},
				member{id: "second", x0: 80, y0: low, x1: 80, y1: high, width: 80, spacing: 900, to: 10080, source: "survey"})
		}, func(t *testing.T, r *geometry.Rafters) {
			is(t, "rows", len(r.Rows()), 1)
			for i, l := range r.Lines()[1:] {
				if d := l.At - r.Lines()[i].At; min(max(d-80, 80-d), max(d-820, 820-d)) > 1 {
					t.Errorf("%v from one to the next", d)
				}
			}
		}},
		{"a hip roof with hip rafters and jack rafters", "", func(t *testing.T) *houses.House {
			// the ridge ends 3 m from the eaves at both sides
			members := []member{{id: "hip-left", x0: -300, y0: low, x1: 2700, y1: high, width: 120, source: "plan"},
				{id: "hip-right", x0: 11020, y0: low, x1: 8020, y1: high, width: 120, source: "plan"}}
			for i := range 5 { // each ends at the hip
				x, y := 200+500*float64(i), low+(500+500*float64(i))*(high-low)/3000
				members = append(members, member{id: fmt.Sprintf("jack-%d", i+1), x0: x, y0: low, x1: x, y1: y, width: 80, source: "plan"})
			}
			members = append(members, member{id: "common", x0: 2700, y0: low, x1: 2700, y1: high, width: 80, spacing: 760, to: 8100, source: "plan"})
			h := withRafters(t, members...)
			h.Edit("observations/plan.jsonl", `"at": "p-roof-3", "value": [11020,`, `"at": "p-roof-3", "value": [8020,`)
			h.Edit("observations/plan.jsonl", `"at": "p-roof-4", "value": [-300,`, `"at": "p-roof-4", "value": [2700,`)
			return h
		}, func(t *testing.T, r *geometry.Rafters) {
			is(t, "rows", len(r.Rows()), 1)
			if !slices.ContainsFunc(r.Under, func(x geometry.Rafter) bool { return strings.HasPrefix(x.Element, "e-jack") }) {
				t.Error("no jack rafters")
			}
			for _, id := range r.Askew {
				if !strings.HasPrefix(id, "e-hip") {
					t.Errorf("%s runs straight up", id)
				}
			}
		}},
		{"rafters entered eight degrees too flat", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "flat", x0: -260, y0: low, x1: -260, y1: high, width: 80, spacing: 750, to: 10980, source: "plan", pitch: 0.59})
		}, func(t *testing.T, r *geometry.Rafters) { is(t, "rafters", len(r.Under), 14) }},
		{"rafters shortened at a valley", "e-solar-main-south", func(t *testing.T) *houses.House { return houses.TwoWings(t) }, func(t *testing.T, r *geometry.Rafters) {
			is(t, "numbers", numbers(r), []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
			is(t, "at an angle", len(r.Askew), 0)
			for i, x := range r.Under[10:] { // the valley runs up over 3.5 m
				near(t, "where a jack rafter begins at the valley", x.From, (float64(120+820*i+500-250)*4500/3500+60)*1.3054, 3)
				near(t, "where it ends at the ridge", x.To, 5874.3, 1)
			}
			is(t, "rows", len(r.Rows()), 1)
			usual, wide := r.Spacing()
			if len(usual) != 10 || len(wide) != 1 || math.Abs(wide[0].Length-5400) > 1 {
				t.Errorf("usual %v, wide %v", usual, wide)
			}
		}},
		{"a valley rafter beside the panels", "e-solar-wing-west", func(t *testing.T) *houses.House { return houses.TwoWings(t) }, func(t *testing.T, r *geometry.Rafters) {
			if r.Recorded || len(r.Askew) > 0 {
				t.Errorf("a valley rafter that lies below no panel: %+v", r)
			}
		}},
		{"one place without rafters", "", func(t *testing.T) *houses.House {
			return withRafters(t, member{id: "left", x0: -260, y0: low, x1: -260, y1: high, width: 80, spacing: 750, to: 3500, source: "plan"},
				member{id: "right", x0: 5740, y0: low, x1: 5740, y1: high, width: 80, spacing: 750, to: 10990, source: "plan"})
		}, func(t *testing.T, r *geometry.Rafters) {
			usual, wide := r.Spacing()
			if len(wide) != 1 || len(usual) < 6 || math.Abs(wide[0].Length-2250) > 1 {
				t.Errorf("usual %v, wide %v", usual, wide)
			}
		}},
		{"a dormer with nearly the pitch of the main roof", "e-solar-dormer", func(t *testing.T) *houses.House {
			return withDormer(withRafters(t, member{id: "main", x0: -260, y0: low, x1: -260, y1: high, width: 80, spacing: 750, to: 10980, source: "plan"}), 5300, 7028)
		}, func(t *testing.T, r *geometry.Rafters) {
			if r.Recorded || len(r.Under) > 0 {
				t.Errorf("the rafters of the main roof count for the dormer: %+v", r.Under)
			}
		}},
		{"a dormer over the rafters of the main roof", "e-solar-dormer", func(t *testing.T) *houses.House {
			// its front stands half a metre over the slope, its back lies on it
			return withDormer(withRafters(t, member{id: "main", x0: -260, y0: low, x1: -260, y1: high, width: 80, spacing: 750, to: 10980, source: "plan"}), 5400, 6816)
		}, func(t *testing.T, r *geometry.Rafters) {
			if r.Recorded || len(r.Under) > 0 {
				t.Errorf("the rafters of the main roof count for the dormer: %+v", r.Under)
			}
		}},
	} {
		t.Run(x.name, func(t *testing.T) {
			b, r := x.house(t).Derive()
			field := x.field
			if field == "" {
				field = "e-solar-1"
			}
			found := geometry.RaftersUnder(r.Geometry, field)
			if found == nil {
				t.Fatalf("no panels: %v %+v %+v", b.Info.ID, r.Geometry.Solar[0], r.Report)
			}
			x.look(t, found)
			c := raftersCase{Name: x.name, Field: field}
			for _, f := range r.Geometry.Solar {
				if f.ID == field {
					c.Geometry.Solar = append(c.Geometry.Solar, f)
				}
			}
			for _, e := range r.Geometry.Elements {
				if e.Type == "core:rafter" && e.State != building.Removed {
					c.Geometry.Elements = append(c.Geometry.Elements, e)
				}
			}
			for _, y := range r.Geometry.Roofs {
				if y.Type != geometry.RoofWindowType {
					c.Geometry.Roofs = append(c.Geometry.Roofs, y)
				}
			}
			cases = append(cases, c.with(found))
		})
	}
	for _, degrees := range []int{0, 28, 64, 116, 152, 212, 264, 332} {
		name := fmt.Sprintf("a roof turned by %d degrees whose rafters only touch the panels", degrees)
		t.Run(name, func(t *testing.T) {
			c := onTheEdge(name, float64(degrees))
			g := geometry.Geometry{}
			g.Roofs, g.Solar, g.Elements = c.Geometry.Roofs, c.Geometry.Solar, c.Geometry.Elements
			found := geometry.RaftersUnder(&g, c.Field)
			// those at the left and at the right edge only touch; 1 mm reaches below; 10 mm apart are two, 5 mm one
			is(t, "numbers", numbers(found), []int{1, 2, 3, 4, 4})
			var at []float64
			for _, x := range found.Under {
				at = append(at, math.Round(x.At))
			}
			is(t, "places", at, []float64{961, 2040, 2050, 3040, 3045})
			cases = append(cases, c.with(found))
		})
	}
	if t.Failed() {
		return
	}
	got, err := canon.JSON(cases)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(raftersFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(raftersFile)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(want) || !bytes.Equal(got, want) {
		t.Errorf("%s is not what was found; go test ./geometry -run TestRaftersOfAllKindsBelowPanels -update writes it", raftersFile)
	}
}
