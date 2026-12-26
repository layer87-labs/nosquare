package geometry_test

import (
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// gutter is an invented gutter and downpipe at the yard side of the terraced house, which has no plot.
const gutter = `system: {id: "sys-rain", type: "plumb:rain_water", name: "Rain water"}
nodes:
  - {id: "n-end", type: "plumb:gutter_end", placement: {host: {element: "e-roof", edge: ["p-roof-5", "p-roof-6"]}, anchor: "p-roof-6", from: "eaves"}, ports: [{id: "out", role: "out"}]}
  - {id: "n-outlet", type: "plumb:gutter_outlet", placement: {host: {element: "e-roof", edge: ["p-roof-5", "p-roof-6"]}, anchor: "p-roof-5"}, ports: [{id: "in", role: "in"}, {id: "out", role: "out"}]}
  - {id: "n-foot", type: "plumb:downpipe", placement: {host: {element: "e-roof", edge: ["p-roof-5", "p-roof-6"]}, anchor: "p-roof-5", from: "ground"}, ports: [{id: "in", role: "in"}]}
segments:
  - {id: "g-gutter", type: "plumb:gutter", from: "n-end/out", to: "n-outlet/in", route: [], props: {core.size: [125]}}
  - {id: "g-pipe", type: "plumb:rain_pipe", from: "n-outlet/out", to: "n-foot/in", route: []}
`

func hung(t *testing.T, end float64, changes ...func(*houses.House)) (*geometry.Geometry, *geometry.Result) {
	t.Helper()
	h := houses.Example(t, "terraced-house")
	if err := h.Write(t.Context(), "model/systems/rain.yaml", []byte(gutter)); err != nil {
		t.Fatal(err)
	}
	at := func(id string, along, height, depth float64) houses.Row {
		return houses.Row{"kind": "position", "target": id, "along": along, "height": height, "depth": depth, "sigma": 10}
	}
	h.Add(at("n-end", end, -50, -60), at("n-outlet", 100, -70, -60), at("n-foot", 100, 0, 300))
	for _, change := range changes {
		change(h)
	}
	_, r := h.Derive()
	return r.Geometry, r
}

func TestGutterWithoutAPlot(t *testing.T) {
	g, _ := hung(t, 0)
	line, pipe := segment(t, g, "g-gutter"), segment(t, g, "g-pipe")
	yard := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Planes[1]
	eaves := yard.Ring[3] // p-roof-6
	from, to := line.Polyline[0], line.Polyline[len(line.Polyline)-1]
	near(t, "50 mm below the eaves", from[2], eaves[2]-50, 0.2)
	near(t, "20 mm of fall", from[2]-to[2], 20, 0.2)
	middle := 0.0
	for _, p := range yard.Ring {
		middle += p[1] / float64(len(yard.Ring))
	}
	if (from[1]-eaves[1])*(middle-eaves[1]) >= 0 {
		t.Errorf("the gutter at %v hangs under the roof with the eaves %v", from, eaves)
	}
	foot := pipe.Polyline[len(pipe.Polyline)-1]
	near(t, "the foot stands on the recorded ground", foot[2], -150, 0.1)
	if n := pipe.Bends(); n != 2 {
		t.Errorf("%d bends to the wall, want 2", n)
	}
	if !line.Determined || !pipe.Determined || pipe.Catchment != nil {
		t.Errorf("%+v %+v", line, pipe)
	}
}

// above counts the squares of 20 mm of a roof plane, seen from above, whose rain runs to the eaves a-b between two
// places from a on, m².
func above(ring []geometry.Point3, a, b geometry.Point3, low, high float64) float64 {
	length := math.Hypot(b[0]-a[0], b[1]-a[1])
	u := [2]float64{(b[0] - a[0]) / length, (b[1] - a[1]) / length}
	const step = 20.0
	count := 0
	for x := -2000.0; x < 14000; x += step {
		for y := -2000.0; y < 14000; y += step {
			inside := false
			for i, p := range ring {
				q := ring[(i+1)%len(ring)]
				if (p[1] > y) != (q[1] > y) && x < p[0]+(y-p[1])/(q[1]-p[1])*(q[0]-p[0]) {
					inside = !inside
				}
			}
			if along := (x-a[0])*u[0] + (y-a[1])*u[1]; inside && along >= low && along <= high {
				count++
			}
		}
	}
	return float64(count) * step * step / 1e6
}

// The roof counts as seen from above, and only the part straight above the gutter: half of the eaves of a triangle, as
// at a hip, is not half of its area.
func TestCatchment(t *testing.T) {
	t.Parallel()
	triangle := func(h *houses.House) {
		h.Edit("model/elements/roof.yaml", `["p-roof-4", "p-roof-3", "p-roof-5", "p-roof-6"]`, `["p-roof-4", "p-roof-5", "p-roof-6"]`)
	}
	for name, change := range map[string]func(*houses.House){"parallelogram": func(*houses.House) {}, "triangle": triangle} {
		g, _ := hung(t, 0, change)
		ring := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Planes[1].Ring
		a, b := ring[len(ring)-1], ring[len(ring)-2] // p-roof-6 and p-roof-5
		width := math.Hypot(a[0]-b[0], a[1]-b[1])
		for _, end := range []float64{0, width / 2} {
			g, _ := hung(t, end, change)
			c := segment(t, g, "g-gutter").Catchment
			if c == nil || c.Roof != "e-roof" || c.Plane != "yard" {
				t.Fatalf("%s: %+v", name, c)
			}
			near(t, name, c.Area, above(ring, a, b, end, width-100), 0.12)
		}
	}
}

func TestAGutterNobodyMeasuredHasNoPlace(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	if err := h.Write(t.Context(), "model/systems/rain.yaml", []byte(gutter)); err != nil {
		t.Fatal(err)
	}
	_, r := h.Derive()
	if !skipped(r, "position_missing", "n-outlet") {
		t.Error("the outlet has a place nobody measured")
	}
	for _, s := range r.Geometry.Systems {
		for _, x := range s.Segments {
			if x.ID == "g-gutter" {
				t.Errorf("%+v", x)
			}
		}
	}
}

func TestNoCatchmentWhereNobodyCanTell(t *testing.T) {
	swap := func(old, changed string, n int) func(*houses.House) {
		return func(h *houses.House) {
			text := h.Text("model/systems/rain.yaml")
			if err := h.Write(t.Context(), "model/systems/rain.yaml", []byte(strings.Replace(text, old, changed, n))); err != nil {
				t.Fatal(err)
			}
		}
	}
	corner, _ := hung(t, 0, swap(`edge: ["p-roof-5", "p-roof-6"]}, anchor: "p-roof-6"`, `edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1"`, 1))
	if g := segment(t, corner, "g-gutter"); g.Catchment != nil || g.Fall != nil {
		t.Errorf("between two eaves: %+v %+v", g.Catchment, g.Fall)
	}
	ground, _ := hung(t, 0, swap(`from: "eaves"`, `from: "ground"`, 1))
	if g := segment(t, ground, "g-gutter"); g.Fall != nil {
		t.Errorf("the terrain counts as exact: %+v", g.Fall)
	}
	shared, _ := hung(t, 0, swap(`"p-roof-5"`, `"p-roof-3"`, -1), swap(`"p-roof-6"`, `"p-roof-4"`, -1))
	if g := segment(t, shared, "g-gutter"); g.Catchment != nil {
		t.Errorf("at an edge of two planes: %+v", g.Catchment)
	}
}

func TestAnAssumedRoofHasAnAssumedCatchment(t *testing.T) {
	g, _ := hung(t, 0)
	roof := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof")
	c := segment(t, g, "g-gutter").Catchment
	if c.Provenance != roof.Provenance || !c.Determined {
		t.Errorf("%+v, the roof is %s", c, roof.Provenance)
	}
	if f := segment(t, g, "g-gutter").Fall; f == nil || f.Value != 20 || f.Sigma != 14.1 {
		t.Errorf("%+v", f)
	}
}

// A downpipe goes past the edge of the roof before it turns to the wall, however thick the roof is.
func TestADownpipeDoesNotRunThroughTheRoof(t *testing.T) {
	thick := func(h *houses.House) {
		h.Add(houses.Row{"kind": "dimension", "target": "e-roof", "param": "thickness", "value": 400})
	}
	g, _ := hung(t, 0, thick)
	under := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Planes[1].Underside
	roof, below, pipe := plane.Fit(under), plane.PlanRing(under), segment(t, g, "g-pipe")
	for _, s := range pipe.Body() {
		for i, low := range s.Bottom {
			high := s.Top[i]
			for k := range 101 {
				f := float64(k) / 100
				p := geometry.Point3{low[0] + f*(high[0]-low[0]), low[1] + f*(high[1]-low[1]), low[2] + f*(high[2]-low[2])}
				if below.Contains(p.Plan()) && p[2] > roof.Z(p.Plan())+0.1 {
					t.Fatalf("the pipe is in the roof at %v, its underside is at %.0f", p, roof.Z(p.Plan()))
				}
			}
		}
	}
	line := pipe.Polyline
	if len(line) != 4 || pipe.Bends() != 2 {
		t.Fatalf("%v", line)
	}
	edge := math.Inf(1) // where the way to the wall goes below the roof
	for k := range 1001 {
		if p := line[1].Plan().Add(float64(k)/1000, line[2].Plan().Sub(line[1].Plan())); below.Contains(p) {
			edge = min(edge, roof.Z(p))
		}
	}
	near(t, "it turns when the whole pipe is below the edge", line[1][2], edge-50, 1)
	near(t, "at half a right angle", line[1][2]-line[2][2], plane.Dist(line[1].Plan(), line[2].Plan()), 0.2)

	thin, _ := hung(t, 0, func(h *houses.House) {
		h.Add(houses.Row{"kind": "dimension", "target": "e-roof", "param": "thickness", "value": 20})
	})
	line = segment(t, thin, "g-pipe").Polyline
	near(t, "150 mm at least", line[0][2]-line[1][2], 150, 0.1)

	// a foot in front of the edge: the pipe never gets below the roof
	free, _ := hung(t, 0, thick, func(h *houses.House) {
		h.DropLines("observations/test.jsonl", `"depth":300`)
		h.Add(houses.Row{"kind": "position", "target": "n-foot", "along": 100, "height": 0, "depth": -10, "sigma": 10})
	})
	line = segment(t, free, "g-pipe").Polyline
	near(t, "nothing to go past", line[0][2]-line[1][2], 150, 0.1)
}
