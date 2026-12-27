package geometry_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// The roof of the detached house rises 0.8 per 1: its slope is 1.2806 times as long as its plan.
const slant = 1.280625

const panels = `  - {id: "e-solar", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "%s", size: [1134, 1762], power: 440, upright: %t, gap: 20, edge: %d, clearance: 200%s}}
`

func roofed(t *testing.T, elements string, rows ...houses.Row) (*geometry.Geometry, *geometry.Result) {
	t.Helper()
	h := houses.Example(t, "detached-house")
	if err := h.Write(t.Context(), "model/elements/on-roof.yaml", []byte("elements:\n"+elements)); err != nil {
		t.Fatal(err)
	}
	const roof = "model/elements/roof.yaml" // the example has windows of its own, below the roof
	text, _, found := strings.Cut(h.Text(roof), "  - id: \"e-window-")
	if err := h.Write(t.Context(), roof, []byte(text)); err != nil || !found {
		t.Fatal(err, "no windows in the example")
	}
	h.DropLines("observations/2026-12-12-roof-windows.jsonl", "e-window-")
	if err := h.Write(t.Context(), "model/elements/solar.yaml", []byte("elements: []\n")); err != nil {
		t.Fatal(err)
	}
	h.Add(rows...)
	_, r := h.Derive()
	return r.Geometry, r
}

func size(id string, width, height float64) []houses.Row {
	return []houses.Row{
		{"kind": "dimension", "target": id, "param": "width", "value": width, "sigma": 3},
		{"kind": "dimension", "target": id, "param": "height", "value": height, "sigma": 3},
	}
}

func element(t *testing.T, g *geometry.Geometry, id string) *geometry.Element {
	t.Helper()
	return houses.By(t, g.Elements, func(x *geometry.Element) string { return x.ID }, id)
}

func TestRoofWindowMeasuredOnTheRoof(t *testing.T) {
	g, _ := roofed(t, `  - {id: "e-pane", type: "core:roof_window", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-2", from: "slope"}}
`, append(size("e-pane", 1140, 1180), houses.Row{"kind": "position", "target": "e-pane", "along": 3000, "height": 2000, "depth": 0, "sigma": 10})...)
	e := element(t, g, "e-pane")
	// 3 m from the right end of the eaves, 2 m up the slope: 2000 / 1.280625 = 1561.7 in plan, 1249.4 higher
	near(t, "x", e.Position[0], 8020, 0.2)
	near(t, "y", e.Position[1], 1061.7, 0.2)
	near(t, "z", e.Position[2], 4945.6, 0.2)
	if e.Room == nil || *e.Room != "r-child-1" || e.Storey != "s-upper" || *e.On != (geometry.OnRoof{Roof: "e-roof", Plane: "south"}) || !e.Determined {
		t.Errorf("it is in %v of %s, on %v", e.Room, e.Storey, e.On)
	}
	hole := g.Roofs[0].Planes[0].Holes
	if len(hole) != 1 || len(hole[0]) != 4 {
		t.Fatalf("the roof has the holes %v", hole)
	}
	near(t, "width of the hole", plane.Dist3(hole[0][0], hole[0][1]), 1140, 0.2)
	near(t, "length of the hole", plane.Dist3(hole[0][1], hole[0][2]), 1180, 0.2)
	if len(g.Roofs[0].Planes[1].Holes) != 0 {
		t.Error("the other side of the roof has a hole as well")
	}
}

func TestRoofWindowMeasuredInTheRoom(t *testing.T) {
	window := `  - {id: "e-pane", type: "core:roof_window", placement: {host: {room: "r-child-2", edge: ["p-child-2-4", "p-child-2-5"]}, anchor: "%s"}}
`
	for _, anchor := range []string{"p-child-2-4", "p-child-2-5"} {
		g, _ := roofed(t, fmt.Sprintf(window, anchor), append(size("e-pane", 780, 1180),
			houses.Row{"kind": "dimension", "target": "e-pane", "param": "offset", "value": 900, "sigma": 5},
			houses.Row{"kind": "dimension", "target": "e-pane", "param": "sill_height", "value": 1400, "sigma": 5})...)
		e := element(t, g, "e-pane")
		// The slope inside begins 1.2 m above the floor and reaches 1.4 m after 250 mm. From there it is 300 mm through the
		// roof, 187.4 of them towards the eaves.
		x := map[string]float64{"p-child-2-4": 3360 - 900 - 390, "p-child-2-5": 360 + 900 + 390}[anchor]
		near(t, "x", e.Position[0], x, 0.2)
		near(t, "y", e.Position[1], 8360-250+187.4, 0.3)
		near(t, "z", e.Position[2], 7584.2-0.8*(8297.4-4360), 0.3)
		if *e.Room != "r-child-2" || e.On.Plane != "north" {
			t.Errorf("it is in %s, on %v", *e.Room, e.On)
		}
	}
	// 30 cm above the floor there is a wall, not the roof
	g, r := roofed(t, fmt.Sprintf(window, "p-child-2-4"), append(size("e-pane", 780, 1180),
		houses.Row{"kind": "dimension", "target": "e-pane", "param": "offset", "value": 900, "sigma": 5},
		houses.Row{"kind": "dimension", "target": "e-pane", "param": "sill_height", "value": 300, "sigma": 5})...)
	if slices.ContainsFunc(g.Elements, func(e *geometry.Element) bool { return e.ID == "e-pane" }) ||
		!slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.ID == "e-pane" && s.Rule == "not_in_roof" }) {
		t.Errorf("a window below the slope is drawn, left out are %v", r.Report.Skipped)
	}
}

func TestPanelsFillARoof(t *testing.T) {
	// 11320 mm along the eaves and 6223.9 up the slope, 300 to every edge: 10720 × 5623.9.
	for _, c := range []struct {
		upright       bool
		edge          int
		columns, rows int
	}{
		{true, 300, 9, 3},   // 9 × 1154 - 20 = 10366; 3 × 1782 - 20 = 5326
		{false, 300, 6, 4},  // 6 × 1782 - 20 = 10672; 4 × 1154 - 20 = 4596, a fifth would need 5750
		{false, 200, 6, 5},  // 5750 of 5823.9
		{true, 2300, 5, 0},  // 1623.9 is not enough for 1762
		{false, 2300, 3, 1}, // 3 × 1782 - 20 = 5326 of 6720
	} {
		g, _ := roofed(t, fmt.Sprintf(panels, "south", c.upright, c.edge, ""))
		f := g.Solar[0]
		if len(f.Panels) != c.columns*c.rows {
			t.Errorf("%+v: %d panels", c, len(f.Panels))
		}
		if len(f.Panels) > 0 {
			last := f.Panels[len(f.Panels)-1]
			if f.Panels[0].Row != 1 || f.Panels[0].Column != 1 || last.Row != c.rows || last.Column != c.columns {
				t.Errorf("%+v: counted from %d/%d to %d/%d", c, f.Panels[0].Row, f.Panels[0].Column, last.Row, last.Column)
			}
		}
	}
}

// low and high ends of a panel or an outline: x, and the way up the slope from the eaves in the south.
func span(ring []geometry.Point3) (low, high [2]float64) {
	low, high = [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, p := range ring {
		for k, v := range [2]float64{p[0], (p[1] + 500) * slant} {
			low[k], high[k] = min(low[k], v), max(high[k], v)
		}
	}
	return low, high
}

func TestPanelsGoAroundWindowsAndChimneys(t *testing.T) {
	const things = `  - {id: "e-pane", type: "core:roof_window", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1", from: "slope"}}
  - {id: "e-stack", type: "core:chimney", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1", from: "slope"}}
`
	rows := append(size("e-pane", 1140, 1180),
		houses.Row{"kind": "position", "target": "e-pane", "along": 3000, "height": 2500, "depth": 0, "sigma": 10},
		houses.Row{"kind": "position", "target": "e-stack", "along": 8000, "height": 4800, "depth": 0, "sigma": 10})
	g, _ := roofed(t, things+fmt.Sprintf(panels, "south", true, 300, ""), rows...)
	f := g.Solar[0]
	if len(f.KeptFree) != 2 {
		t.Fatalf("%d things are kept free", len(f.KeptFree))
	}
	if n := len(f.Panels); n >= 27 || n < 22 {
		t.Errorf("%d panels, the roof alone takes 27", n)
	}
	for i, p := range f.Panels {
		low, high := span(p.Solid.Top)
		if low[0] < -300+300-0.5 || high[0] > 11020-300+0.5 || low[1] < 300-0.5 || high[1] > 6223.9-300+0.5 {
			t.Errorf("panel %d/%d is too near to an edge", p.Row, p.Column)
		}
		apart := func(other []geometry.Point3, least float64, what string) {
			a, b := span(other)
			dx, dy := max(a[0]-high[0], low[0]-b[0], 0), max(a[1]-high[1], low[1]-b[1], 0)
			if math.Hypot(dx, dy) < least-0.5 {
				t.Errorf("panel %d/%d is %.1f mm from %s", p.Row, p.Column, math.Hypot(dx, dy), what)
			}
		}
		for _, k := range f.KeptFree {
			apart(k.Ring, 200, k.ID)
		}
		for _, o := range f.Panels[:i] {
			apart(o.Solid.Top, 20, "another panel")
		}
	}
	// taken away, a panel leaves its place to nobody
	first := f.Panels[0]
	x := planeOf(t, g, f)
	at := x.Place(first)
	empty := fmt.Sprintf(", without: [[%v, %v]]", at[0]+500, at[1]+500)
	g, _ = roofed(t, things+fmt.Sprintf(panels, "south", true, 300, empty), rows...)
	again := g.Solar[0]
	if len(again.Panels) != len(f.Panels)-1 || len(again.Without) != 1 || again.Without[0].Solid.Top[0] != first.Solid.Top[0] || again.Unmet != 0 {
		t.Errorf("%d panels are left and %d places empty", len(again.Panels), len(again.Without))
	}
	// the place is one of the roof: when a window moves the panels, there is still none over it
	g, _ = roofed(t, things+pane2+fmt.Sprintf(panels, "south", true, 300, empty), append(size("e-pane-2", 700, 900), append(rows,
		houses.Row{"kind": "position", "target": "e-pane-2", "along": 400, "height": 2500, "depth": 0, "sigma": 10})...)...)
	moved := g.Solar[0]
	if moved.Panels[0].Solid.Top[0] == again.Panels[0].Solid.Top[0] && len(moved.Panels) == len(again.Panels) {
		t.Fatal("the second window changes nothing, so nothing is tested")
	}
	for _, p := range moved.Panels {
		if c := x.Place(p); c[0] <= at[0]+500 && c[0]+1134 >= at[0]+500 && c[1] <= at[1]+500 && c[1]+1762 >= at[1]+500 {
			t.Errorf("panel %d/%d lies where none was wanted", p.Row, p.Column)
		}
	}
	// a place at which there is no panel anyway is told
	g, _ = roofed(t, things+fmt.Sprintf(panels, "south", true, 300, ", without: [[10, 10]]"), rows...)
	if g.Solar[0].Unmet != 1 || len(g.Solar[0].Panels) != len(f.Panels) {
		t.Errorf("%d places meet nothing", g.Solar[0].Unmet)
	}
}

func TestPanelsReachTheEdgeAndNotBeyond(t *testing.T) {
	g, r := roofed(t, `  - {id: "e-solar", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "south", size: [200, 200], gap: 0, edge: 0, clearance: 0}}
`) // 11320 / 200 and 6223.8 / 200
	if len(g.Solar) != 1 || len(g.Solar[0].Panels) != 56*31 {
		t.Fatalf("%d fields, %d panels, left out %v", len(g.Solar), len(g.Solar[0].Panels), r.Report.Skipped)
	}
}

func TestPanelsKeepAwayFromAValley(t *testing.T) {
	_, r := houses.TwoWings(t).Derive()
	for _, id := range []string{"e-solar-main-south", "e-solar-main-north", "e-solar-wing-west"} {
		f := r.Geometry.Solar[slices.IndexFunc(r.Geometry.Solar, func(f *geometry.SolarField) bool { return f.ID == id })]
		_, x := r.Geometry.RoofSide(f.OnRoof)
		lay, least := x.Flat(), math.Inf(1)
		for _, p := range f.Panels {
			for _, c := range p.Solid.Bottom {
				for i, a := range x.Ring {
					q, from, to := lay(c), lay(a), lay(x.Ring[(i+1)%len(x.Ring)])
					run := to.Sub(from)
					least = min(least, math.Abs(run[0]*(q[1]-from[1])-run[1]*(q[0]-from[0]))/math.Hypot(run[0], run[1]))
				}
			}
		}
		if len(f.Panels) == 0 || least < f.Edge-1 {
			t.Errorf("%s: %d panels, the nearest %.0f mm from an edge of its side, want %v", id, len(f.Panels), least, f.Edge)
		}
	}
}

func TestTooManyPanelsAreLeftOutAndSaid(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/solar.yaml", "size: [1134, 1762]", "size: [200, 200]")
	h.Edit("observations/plan.jsonl", "[11020, -500, 3696.2]", "[25020, -500, 3696.2]")
	h.Edit("observations/plan.jsonl", "[11020, 4360, 7584.2]", "[25020, 4360, 7584.2]") // 126 × 31
	_, r := h.Derive()
	if len(r.Geometry.Solar) != 0 || !slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.ID == "e-solar-1" && s.Rule == "solar_too_many" }) {
		t.Errorf("%d fields, left out %v", len(r.Geometry.Solar), r.Report.Skipped)
	}
}

func TestPanelsStayBesideADormer(t *testing.T) {
	h := houses.Example(t, "detached-house")
	if err := h.Write(t.Context(), "model/elements/dormer.yaml", []byte(`points: [{id: "p-d-1", kind: "roof"}, {id: "p-d-2", kind: "roof"}, {id: "p-d-3", kind: "roof"}, {id: "p-d-4", kind: "roof"}]
elements: [{id: "e-dormer", type: "core:roof", planes: [{id: "top", points: ["p-d-1", "p-d-2", "p-d-3", "p-d-4"]}]}]
`)); err != nil {
		t.Fatal(err)
	}
	// it runs level into the slope: at its back end it is as high as the roof
	for i, p := range [][]float64{{5000, 1500, 6500}, {8000, 1500, 6500}, {8000, 3000, 6500}, {5000, 3000, 6500}} {
		h.Add(houses.Row{"kind": "coordinate", "at": fmt.Sprintf("p-d-%d", i+1), "value": p, "sigma": 5})
	}
	_, r := h.Derive()
	f := r.Geometry.Solar[0]
	i := slices.IndexFunc(f.KeptFree, func(k geometry.KeptFree) bool { return k.ID == "e-dormer" })
	if i < 0 {
		t.Fatal("the dormer is not kept free")
	}
	low, high := span(f.KeptFree[i].Ring)
	near(t, "its front on the slope", low[1], 2000*slant, 1)
	for _, p := range f.Panels {
		a, b := span(p.Solid.Top)
		if dx, dy := max(low[0]-b[0], a[0]-high[0], 0), max(low[1]-b[1], a[1]-high[1], 0); math.Hypot(dx, dy) < 199.5 {
			t.Errorf("panel %d/%d is %.0f mm from the dormer", p.Row, p.Column, math.Hypot(dx, dy))
		}
	}
}

func planeOf(t *testing.T, g *geometry.Geometry, f *geometry.SolarField) *geometry.RoofPlane {
	t.Helper()
	r := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, f.Roof)
	i := slices.IndexFunc(r.Planes, func(x geometry.RoofPlane) bool { return x.ID == f.Plane })
	return &r.Planes[i]
}

const pane2 = `  - {id: "e-pane-2", type: "core:roof_window", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1", from: "slope"}}
`

// What is built is a fact: neither a window recorded later nor another field moves or takes a panel.
func TestBuiltPanelsStayWhereTheyAre(t *testing.T) {
	const built = `  - {id: "e-there", type: "core:solar_panels", panels: {roof: "e-roof", plane: "south", size: [1134, 1762], gap: 20, edge: 300, clearance: 200, upright: true, places: [[1000, 400], [2154, 400], [9000, 5000]]}}
`
	g, _ := roofed(t, built)
	f := g.Solar[0]
	x := planeOf(t, g, f)
	want := [][2]float64{{1000, 400}, {2154, 400}, {9000, 5000}}
	same := func(f *geometry.SolarField) {
		t.Helper()
		if f.ID != "e-there" || len(f.Panels) != 3 {
			t.Fatalf("%s has %d panels", f.ID, len(f.Panels))
		}
		for i, p := range f.Panels {
			if at := x.Place(p); math.Abs(at[0]-want[i][0]) > 0.3 || math.Abs(at[1]-want[i][1]) > 0.3 {
				t.Errorf("panel %d lies at %v", i, at)
			}
		}
	}
	same(f)
	if !slices.Equal(f.Collides, []string{"e-roof"}) { // the third one is higher than the ridge
		t.Errorf("collides with %v", f.Collides)
	}
	// "a" sorts before it, and the window lies where the first two are
	g, _ = roofed(t, strings.ReplaceAll(fmt.Sprintf(panels, "south", true, 300, ""), "e-solar", "e-a")+pane2+built, append(size("e-pane-2", 700, 900),
		houses.Row{"kind": "position", "target": "e-pane-2", "along": 1500, "height": 600, "depth": 0, "sigma": 10})...)
	same(g.Solar[0])
	if !slices.Contains(g.Solar[0].Collides, "e-pane-2") {
		t.Errorf("collides with %v", g.Solar[0].Collides)
	}
	for _, p := range g.Solar[1].Panels { // the planned ones keep away from those that are there
		for _, at := range want[:2] {
			if c := x.Place(p); c[0] < at[0]+1134+19 && c[0]+1134+19 > at[0] && c[1] < at[1]+1762+19 && c[1]+1762+19 > at[1] {
				t.Errorf("panel %d/%d lies on one that is there", p.Row, p.Column)
			}
		}
	}
}

// Fields count together, so that no building takes longer than a person waits.
func TestManyFieldsAreRefusedBeforeTheyTakeLong(t *testing.T) {
	var many strings.Builder
	for i := range 60 {
		fmt.Fprintf(&many, "  - {id: \"e-solar-%d\", type: \"core:solar_panels\", state: \"planned\", panels: {roof: \"e-roof\", plane: \"south\", size: [200, 200], gap: 0, edge: 0, clearance: 0}}\n", i+1)
	}
	began := time.Now()
	g, r := roofed(t, many.String())
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("took %s", took)
	}
	n := 0
	for _, f := range g.Solar {
		n += len(f.Panels)
	}
	if n < 1700 || n > 3000 || !slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.Rule == "solar_too_many" }) {
		t.Errorf("%d panels, skipped %v", n, r.Report.Skipped)
	}
}

// The south side rises 4 in 5 from the eaves at y = -500 and z = 3696. What only comes near to it in the box around it, or
// lies beside it, takes no panel.
func TestPanelsGoAroundWhatStandsOutOfTheRoof(t *testing.T) {
	const unit = `system: {id: "sys-ac", type: "hvac:refrigerant", name: "Cooling"}
nodes: [{id: "n-ac", type: %q, state: %q, placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1", from: "slope"}, ports: [{id: "power", role: "in"}]}]
segments: []
`
	const mast = `object: {name: "Mast", type: "core:object"}
params: [{name: "width", default: 600}, {name: "depth", default: 600}, {name: "height", default: 5000}]
parts: [{name: "body", shape: "box", size: ["width", "depth", "height"]}]
`
	const beam = `points: [{id: "p-x-1", kind: "structure"}, {id: "p-x-2", kind: "structure"}]
elements: [{id: "e-x", type: "core:beam", line: ["p-x-1", "p-x-2"]}]
`
	at := houses.Row{"kind": "position", "target": "n-ac", "along": 3000, "height": 2500, "depth": 0}
	bar := func(a, b []float64, width, height float64) []houses.Row {
		return append(size("e-x", width, height), houses.Row{"kind": "coordinate", "at": "p-x-1", "value": a}, houses.Row{"kind": "coordinate", "at": "p-x-2", "value": b})
	}
	const over = `system: {id: "sys-over", type: %q, name: "Over"}
nodes:
  - {id: "n-a", type: "elec:junction_box", placement: {host: {room: "r-bedroom", edge: ["p-bedroom-1", "p-bedroom-2"]}, anchor: "p-bedroom-1"}, ports: [{id: "p", role: "in"}]}
  - {id: "n-b", type: "elec:junction_box", placement: {host: {room: "r-bedroom", edge: ["p-bedroom-1", "p-bedroom-2"]}, anchor: "p-bedroom-1"}, ports: [{id: "p", role: "in"}]}
segments: [{id: "g-over", type: %q, from: "n-a/p", to: "n-b/p", route: [], props: {core.size: [110]}}]
`
	ends := []houses.Row{{"kind": "position", "target": "n-a", "along": -1000, "height": 2700, "depth": 600}, {"kind": "position", "target": "n-b", "along": 11000, "height": 2700, "depth": 600}}
	type files map[string]string
	const systems, elements = "model/systems/ac.yaml", "model/elements/x.yaml"
	for _, c := range []struct {
		name   string
		files  files
		rows   []houses.Row
		around string // "" when nothing takes a panel
	}{
		{"a beam that runs out below the eaves", files{elements: beam}, bar([]float64{1500, -2000, 2600}, []float64{1500, 3000, 2600}, 120, 200), ""},
		{"a railing in front of the eaves", files{elements: beam}, bar([]float64{1400, -520, 3500}, []float64{5600, -520, 3500}, 140, 150), ""},
		{"a beam that comes out of the roof", files{elements: beam}, bar([]float64{1500, 1000, 3000}, []float64{1500, 1000, 7000}, 300, 300), "e-x"},
		{"a leaning one that comes out of it", files{elements: beam}, bar([]float64{1500, 1000, 4000}, []float64{4500, 1500, 7000}, 120, 200), "e-x"},
		{"a unit on the roof", files{systems: fmt.Sprintf(unit, "hvac:outdoor_unit", "existing")}, []houses.Row{at}, "n-ac"},
		{"one that is planned", files{systems: fmt.Sprintf(unit, "hvac:outdoor_unit", "planned")}, []houses.Row{at}, "n-ac"},
		{"one that is gone", files{systems: fmt.Sprintf(unit, "hvac:outdoor_unit", "removed")}, []houses.Row{at}, ""},
		{"a box for the cables below the panels", files{systems: fmt.Sprintf(unit, "elec:junction_box", "existing")}, []houses.Row{at}, ""},
		{"an object from a template", files{"model/objects/mast.yaml": mast,
			elements: `elements: [{id: "e-x", type: "core:object", object: "mast", placement: {host: {room: "r-bedroom", edge: ["p-bedroom-1", "p-bedroom-2"]}, anchor: "p-bedroom-1"}}]` + "\n"},
			[]houses.Row{{"kind": "position", "target": "e-x", "along": 2500, "height": 0, "depth": 1500}}, "e-x"},
		{"an object that stands on the roof", files{"model/objects/mast.yaml": mast,
			elements: `elements: [{id: "e-x", type: "core:object", object: "mast", placement: {host: {element: "e-roof", edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1", from: "slope"}}]` + "\n"},
			[]houses.Row{{"kind": "position", "target": "e-x", "along": 3000, "height": 2500, "depth": 0}}, "e-x"},
		{"a pipe over the roof", files{systems: fmt.Sprintf(over, "hvac:refrigerant", "hvac:refrigerant_line")}, ends, "g-over"},
		{"a cable over the roof", files{systems: fmt.Sprintf(over, "elec:circuit", "elec:cable")}, ends, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			for name, text := range c.files {
				if err := h.Write(t.Context(), name, []byte(text)); err != nil {
					t.Fatal(err)
				}
			}
			h.Add(c.rows...)
			_, r := h.Derive()
			f := r.Geometry.Solar[0]
			want := []string{"e-window-child-1"}
			if c.around != "" {
				want = append(want, c.around)
			}
			var got []string
			for _, k := range f.KeptFree {
				got = append(got, k.ID)
			}
			if !slices.Equal(got, want) {
				t.Errorf("they go around %v, want %v", got, want)
			}
			if c.around == "" && len(f.Panels) != 25 || c.around != "" && len(f.Panels) >= 25 {
				t.Errorf("%d panels, without it there are 25", len(f.Panels))
			}
		})
	}
}

// Things with very many parts are not joined, which would take long; panels still go around every one of them.
func TestPanelsGoAroundManyParts(t *testing.T) {
	for n, joined := range map[int]bool{8: true, 9: false} {
		h := houses.Example(t, "detached-house")
		for name, text := range map[string]string{"model/objects/posts.yaml": fmt.Sprintf(`object: {name: "Posts", type: "core:object"}
params: [{name: "width", default: 1200}, {name: "depth", default: 1200}, {name: "height", default: 6000}]
parts: [{name: "post", shape: "box", size: [150, 150, "height"], repeat: [{count: %d, span: ["width - 150", 0, 0]}, {count: %d, span: [0, "depth - 150", 0]}]}]
`, n, n), "model/elements/x.yaml": `elements: [{id: "e-x", type: "core:object", object: "posts", placement: {host: {room: "r-bedroom", edge: ["p-bedroom-1", "p-bedroom-2"]}, anchor: "p-bedroom-1"}}]
`} {
			if err := h.Write(t.Context(), name, []byte(text)); err != nil {
				t.Fatal(err)
			}
		}
		h.Add(houses.Row{"kind": "position", "target": "e-x", "along": 2500, "height": 0, "depth": 900})
		_, r := h.Derive()
		f := r.Geometry.Solar[0]
		kept := 0
		for _, k := range f.KeptFree {
			if k.ID == "e-x" {
				kept++
			}
		}
		if joined && kept != 1 || !joined && kept != n*n {
			t.Errorf("%d parts make %d places", n*n, kept)
		}
		if len(f.Panels) >= 25 || len(f.Panels) < 15 {
			t.Errorf("%d parts: %d panels, without them there are 25", n*n, len(f.Panels))
		}
	}
}

// What is under a roof casts no shade on it.
func TestWhatDoesNotStandInTheOpen(t *testing.T) {
	h := houses.Example(t, "detached-house")
	for name, text := range map[string]string{"model/objects/post.yaml": `object: {name: "Post", type: "core:object"}
params: [{name: "width", default: 300}, {name: "depth", default: 300}, {name: "height", default: 1000}]
parts: [{name: "body", shape: "box", size: ["width", "depth", "height"]}]
`, "model/elements/x.yaml": `elements:
  - {id: "e-inside", type: "core:object", object: "post", placement: {host: {room: "r-bedroom", edge: ["p-bedroom-1", "p-bedroom-2"]}, anchor: "p-bedroom-1"}}
  - {id: "e-through", type: "core:object", object: "post", placement: {host: {room: "r-bedroom", edge: ["p-bedroom-1", "p-bedroom-2"]}, anchor: "p-bedroom-1"}}
`} {
		if err := h.Write(t.Context(), name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"e-inside", "e-through"} {
		h.Add(houses.Row{"kind": "position", "target": id, "along": 1000 + 1000*i, "height": 0, "depth": 1500})
	}
	h.Add(houses.Row{"kind": "dimension", "target": "e-through", "param": "height", "value": 4000})
	_, r := h.Derive()
	var got []string
	for _, x := range r.Geometry.InTheOpen() {
		if strings.HasPrefix(x.ID, "e-") {
			got = append(got, x.ID)
		}
		if slices.ContainsFunc(r.Geometry.Systems, func(s *geometry.System) bool {
			return strings.HasPrefix(s.Type, "elec:") && slices.ContainsFunc(s.Segments, func(g *geometry.Segment) bool { return g.ID == x.ID && strings.HasPrefix(g.Type, "elec:") })
		}) {
			t.Errorf("%s is a cable", x.ID)
		}
	}
	if !slices.Equal(got, []string{"e-through"}) {
		t.Errorf("%v stand in the open", got)
	}
}
