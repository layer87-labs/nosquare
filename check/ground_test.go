package check_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

const plotFile, irrigation = "model/plot.yaml", "model/systems/irrigation.yaml"

func hints(t *testing.T, h *houses.House) map[string][]string {
	t.Helper()
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, f := range found {
		if f.Severity == check.Error || f.In("de").Message == f.In("en").Message {
			t.Errorf("not translated, or more than a hint: %+v", f)
		}
		out[f.Rule] = append(out[f.Rule], f.Objects...)
	}
	return out
}

func TestHintsAboutLinesInTheGround(t *testing.T) {
	const boundary = `boundary: ["p-stone-1", "p-stone-2", "p-stone-3", "p-stone-4"]`
	limits := func(text string) func(*houses.House) {
		return func(h *houses.House) { h.Edit(plotFile, boundary, boundary+"\n  hints: {"+text+"}") }
	}
	edit := func(file, old, changed string) func(*houses.House) {
		return func(h *houses.House) { h.Edit(file, old, changed) }
	}
	for name, c := range map[string]struct {
		change func(*houses.House)
		rule   string
		want   []string
	}{
		"deep enough": {limits(`depth: {elec: 250, "elec:boundary_wire": 20}`), "line_shallow", nil},
		"shallow":     {limits("depth: {elec: 600}"), "line_shallow", []string{"g-power-gate", "g-path-light-1", "g-path-light-2", "g-path-light-3", "g-shed-socket", "g-mower-supply", "g-boundary-wire"}},
		"the most exact limit counts": {limits(`depth: {plumb: 900, "plumb:cold_water": 300, "plumb:irrigation": 220, "plumb:rain_water": 100, "plumb:drip_line": 10}`),
			"line_shallow", []string{"g-drip-feed"}},
		"far from the trees": {limits("from_tree: 2300"), "line_near_tree", nil},
		"close to a tree":    {limits("from_tree: 2400"), "line_near_tree", []string{"g-zone-north-2", "e-apple", "g-boundary-wire", "e-apple"}},
		"a bed is planned over the drip line": {edit(plotFile, "    outline: [\"p-bed-1\"", "    state: \"planned\"\n    outline: [\"p-bed-1\""),
			"line_under_planned", []string{"e-bed", "e-bed", "e-bed", "g-drip", "g-drip-feed", "g-zone-south-1"}},
		"sprinklers too small":          {edit(irrigation, "plumb.radius: 8", "plumb.radius: 4"), "lawn_dry", []string{"e-lawn"}},
		"too little water":              {edit(irrigation, "plumb.flow: 60", "plumb.flow: 15"), "zone_flow", []string{"n-valve-north", "n-valve-south"}},
		"nobody knows how much arrives": {edit(irrigation, "    props: {plumb.flow: 60}\n", ""), "zone_flow", nil},
	} {
		t.Run(name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			c.change(h)
			got := hints(t, h)[c.rule]
			slices.Sort(got)
			slices.Sort(c.want)
			if !slices.Equal(got, c.want) {
				t.Errorf("%s: %v, want %v", c.rule, got, c.want)
			}
		})
	}
	h := houses.Example(t, "detached-house")
	limits("depth: {elec: 600}")(h)
	b, r := houses.Fresh(t, h)
	for _, s := range r.Geometry.Systems {
		for _, x := range s.Segments {
			for _, p := range x.Ground {
				if p != nil {
					p.DepthProvenance = observation.Assumed
				}
			}
		}
	}
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	i := slices.IndexFunc(found, func(f check.Finding) bool {
		return f.Rule == "line_shallow" && slices.Contains(f.Objects, "g-power-gate")
	})
	if err != nil || i < 0 || !strings.HasPrefix(found[i].Message, "lies ~ 550 mm") {
		t.Errorf("an assumed depth: %v %+v", err, found)
	}
	got := hints(t, houses.Example(t, "detached-house"))
	for _, rule := range []string{"line_shallow", "line_near_tree", "line_under_planned", "lawn_dry", "zone_flow"} {
		if len(got[rule]) != 0 {
			t.Errorf("without own limits: %s %v", rule, got[rule])
		}
	}
}

func TestAPlannedSurfaceAboveALine(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, "outline: [p-e1, p-e2, p-e3, p-e4]", `outline: [p-e1, p-e2, p-e3, p-e4], state: "planned", grade: {from: "p-e4", to: "p-e1", fall: 2, height: -900}`)
	h.Add(houses.Row{"kind": "level_transfer", "from": "p-d1", "to": "s-ground", "value": 220})
	if got := hints(t, h)["line_bared"]; !slices.Equal(got, []string{"g-drain", "e-drive"}) {
		t.Error("the drain would lie open:", got)
	}
}

func TestAPipeThatRunsUphillIsSaid(t *testing.T) {
	h := houses.Slope(t)
	for id, z := range map[string]int{"p-d1": 220, "p-d2": 410, "p-d3": 620} {
		h.Add(houses.Row{"kind": "level_transfer", "from": id, "to": "s-ground", "value": z, "sigma": 10})
	}
	if got := hints(t, h)["line_uphill"]; got != nil {
		t.Error("it falls:", got)
	}
	h.DropLines("observations/slope.jsonl", `"target": "g-drain/p-d1"`)
	h.Add(houses.Row{"kind": "dimension", "target": "g-drain/p-d1", "param": "depth", "value": 1000, "sigma": 10}) // 120 mm lower than the shaft
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(found, func(f check.Finding) bool { return f.Rule == "line_uphill" })
	if i < 0 || !slices.Equal(found[i].Objects, []string{"g-drain"}) || !strings.HasPrefix(found[i].Message, "rises by 120 mm from D1 to D2") {
		t.Errorf("%+v", found)
	}
	hints(t, h) // in both languages
	h.DropLines("observations/test.jsonl", `"value":1000`)
	h.Add(houses.Row{"kind": "dimension", "target": "g-drain/p-d1", "param": "depth", "value": 940, "sigma": 40})
	if got := hints(t, h)["line_uphill"]; got != nil {
		t.Error("6 cm with an uncertainty of 5 cm say nothing:", got)
	}
}

func TestAMissingFootAndAMissingCornerAreSaid(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, ", foot: [p-b1, p-b2]", "")
	if got := hints(t, h)["step_foot_missing"]; !slices.Equal(got, []string{"e-bank"}) {
		t.Error(got)
	}
	h = houses.Slope(t)
	h.DropLines("observations/plan.jsonl", `"param": "ground"`)
	h.DropLines("observations/slope.jsonl", `"p-ground-x4"`)
	if got := hints(t, h)["ground_missing"]; len(got) != 1 {
		t.Error("one corner is missing:", got)
	}
}

func TestAWallSaidToStandOnLevelGroundWhereHeightsDiffer(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, `name: "Garden wall", foot: [p-m1, p-m2]`, `name: "Garden wall", props: {site.level: true}`)
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(found, func(f check.Finding) bool { return f.Rule == "level_contradicted" })
	if i < 0 || !slices.Equal(found[i].Objects, []string{"e-wall"}) || found[i].Class != check.Contradiction || !strings.Contains(found[i].Message, "take the statement back") {
		t.Errorf("%+v", found)
	}
}

// A single measured height cannot say that the two sides differ. The cable passes the wall and has a height at one end.
func TestAWallOnLevelGroundWithOneMeasuredHeight(t *testing.T) {
	h := houses.Slope(t)
	h.Edit(plotFile, "elements:\n", "elements:\n  - {id: \"e-low\", type: \"site:garden_wall\", line: [p-x1, p-x2], props: {site.level: true}}\n")
	h.Edit(plotFile, "points:\n", "points:\n  - {id: \"p-x1\", kind: \"site\"}\n  - {id: \"p-x2\", kind: \"site\"}\n")
	for id, x := range map[string]float64{"p-x1": 6500, "p-x2": 8500} {
		h.Add(houses.Row{"kind": "offset", "at": id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": x, "value": -2000})
	}
	h.Add(houses.Row{"kind": "level_transfer", "from": "p-c2", "to": "s-ground", "value": 640})
	got := hints(t, h)
	if len(got["level_contradicted"]) > 0 || !slices.Equal(got["level_unmeasured"], []string{"e-low"}) {
		t.Errorf("%v", got)
	}
}
