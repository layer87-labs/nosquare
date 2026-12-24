package geometry_test

import (
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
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

func hung(t *testing.T, end float64) (*geometry.Geometry, *geometry.Result) {
	t.Helper()
	h := houses.Example(t, "terraced-house")
	if err := h.Write(t.Context(), "model/systems/rain.yaml", []byte(gutter)); err != nil {
		t.Fatal(err)
	}
	at := func(id string, along, height, depth float64) houses.Row {
		return houses.Row{"kind": "position", "target": id, "along": along, "height": height, "depth": depth, "sigma": 10}
	}
	h.Add(at("n-end", end, -50, -60), at("n-outlet", 100, -70, -60), at("n-foot", 100, 0, 300))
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

// The roof counts as seen from above, and only the part whose eaves have a gutter.
func TestCatchment(t *testing.T) {
	area := func(end float64) float64 {
		g, _ := hung(t, end)
		c := segment(t, g, "g-gutter").Catchment
		if c == nil || c.Roof != "e-roof" || c.Plane != "yard" {
			t.Fatalf("%+v", c)
		}
		return c.Area
	}
	g, _ := hung(t, 0)
	ring := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Planes[1].Ring
	flat, width := 0.0, math.Hypot(ring[2][0]-ring[3][0], ring[2][1]-ring[3][1])
	for i, p := range ring {
		q := ring[(i+1)%len(ring)]
		flat += (p[0]*q[1] - q[0]*p[1]) / 2e6
	}
	if flat < 0 {
		flat = -flat
	}
	near(t, "all but the last 100 mm", area(0), flat*(width-100)/width, 0.1)
	near(t, "half of the eaves", area(width/2), flat*(width/2-100)/width, 0.1)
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
