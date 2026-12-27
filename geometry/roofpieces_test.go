package geometry_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// A lodge with a roof of 30° far from the house. Its corners are given along the eaves and up the slope, in mm, and how
// much higher or lower than the slope they lie.
type lodge struct {
	points, elements strings.Builder
	rows             []houses.Row
	count            int
}

func (s *lodge) roof(id, kind string, planes ...[]([3]float64)) {
	fmt.Fprintf(&s.elements, "  - {id: %q, type: %q, planes: [", id, kind)
	for n, corners := range planes {
		var names []string
		for _, c := range corners {
			s.count++
			name := fmt.Sprintf("p-lodge-%d", s.count)
			fmt.Fprintf(&s.points, "  - {id: %q, kind: \"roof\"}\n", name)
			up := c[1]
			s.rows = append(s.rows, houses.Row{"kind": "coordinate", "at": name, "sigma": 5,
				"value": []float64{c[0], -30000 + up*math.Cos(math.Pi/6), 3000 + up*math.Sin(math.Pi/6) + c[2]}})
			names = append(names, fmt.Sprintf("%q", name))
		}
		if n > 0 {
			s.elements.WriteString(", ")
		}
		fmt.Fprintf(&s.elements, "{id: \"side-%d\", points: [%s]}", n+1, strings.Join(names, ", "))
	}
	s.elements.WriteString("]}\n")
}

func (s *lodge) gone(id string) {
	text := s.elements.String()
	s.elements.Reset()
	s.elements.WriteString(strings.Replace(text, fmt.Sprintf("{id: %q,", id), fmt.Sprintf("{id: %q, state: \"removed\",", id), 1))
}

func quad(x0, x1, y0, y1, z float64) [][3]float64 {
	return [][3]float64{{x0, y0, z}, {x1, y0, z}, {x1, y1, z}, {x0, y1, z}}
}

func (s *lodge) panels(id string, width, length, edge float64, more string) {
	fmt.Fprintf(&s.elements, "  - {id: %q, type: \"core:solar_panels\", state: \"planned\", panels: {roof: \"e-lodge\", plane: \"side-1\", size: [%g, %g], upright: true, gap: 20, edge: %g, clearance: 150%s}}\n", id, width, length, edge, more)
}

func (s *lodge) derive(t *testing.T) *geometry.Geometry {
	t.Helper()
	h := houses.Example(t, "detached-house")
	if err := h.Write(t.Context(), "model/elements/lodge.yaml", []byte("points:\n"+s.points.String()+"elements:\n"+s.elements.String())); err != nil {
		t.Fatal(err)
	}
	h.Add(s.rows...)
	_, r := h.Derive()
	return r.Geometry
}

func fieldOf(t *testing.T, g *geometry.Geometry, id string) *geometry.SolarField {
	t.Helper()
	return houses.By(t, g.Solar, func(x *geometry.SolarField) string { return x.ID }, id)
}

// A glass roof keeps panels away also when it is level with the roof around it. One far below the roof does not.
func TestPanelsGoAroundASkylightThatIsLevel(t *testing.T) {
	for _, c := range []struct {
		z      float64
		kept   []string
		panels int
	}{
		{60, []string{"e-glass-1", "e-glass-2"}, 26},
		{0, []string{"e-glass-1", "e-glass-2"}, 26},
		{-40, []string{"e-glass-1", "e-glass-2"}, 26},
		{-1500, nil, 30},
	} {
		var s lodge
		s.roof("e-lodge", "core:roof", quad(0, 12000, 0, 7000, 0))
		s.roof("e-glass-1", "core:skylight", quad(1000, 2200, 2600, 4200, c.z))
		s.roof("e-glass-2", "core:skylight", quad(9800, 11000, 2600, 4200, c.z))
		s.panels("e-field", 1100, 1900, 100, "")
		f := fieldOf(t, s.derive(t), "e-field")
		var kept []string
		for _, k := range f.KeptFree {
			kept = append(kept, k.ID)
		}
		if !slices.Equal(kept, c.kept) || len(f.Panels) != c.panels {
			t.Errorf("glass %g mm above the roof: %d panels around %v, want %d around %v", c.z, len(f.Panels), kept, c.panels, c.kept)
		}
	}
}

// Only the part of the glass that is not below the roof is in the way: here it sinks to 240 mm below, from 10 mm above or
// from so high that it stands out.
func TestPanelsGoAroundTheLevelPartOfASkylight(t *testing.T) {
	for _, top := range []float64{10, 30} {
		var s lodge
		s.roof("e-lodge", "core:roof", quad(0, 12000, 0, 7000, 0))
		s.roof("e-glass", "core:skylight", [][3]float64{{5000, 2600, top}, {6200, 2600, top}, {6200, 5100, -240}, {5000, 5100, -240}})
		s.panels("e-field", 1100, 1900, 100, "")
		g := s.derive(t)
		f := fieldOf(t, g, "e-field")
		if len(f.KeptFree) != 1 || f.KeptFree[0].ID != "e-glass" {
			t.Fatalf("they go around %v", f.KeptFree)
		}
		low, high := math.Inf(1), math.Inf(-1)
		for _, p := range f.KeptFree[0].Ring {
			low, high = min(low, (p[1]+30000)/math.Cos(math.Pi/6)), max(high, (p[1]+30000)/math.Cos(math.Pi/6))
		}
		deep := *planeOf(t, g, f).Thickness.Value / math.Cos(math.Pi/6) // straight down, as the glass is given
		near(t, "where the glass begins", low, 2600, 1)
		near(t, "where it is below the roof", high, 2600+2500*(top+deep)/(top+240), 2)
	}
}

// A roof window with planes of its own is one wherever it lies, here 400 mm below the roof.
func TestPanelsGoAroundARoofWindowWithPlanes(t *testing.T) {
	var s lodge
	s.roof("e-lodge", "core:roof", quad(0, 12000, 0, 7000, 0))
	s.roof("e-window", "core:roof_window", quad(5000, 6200, 2600, 3800, -400))
	s.panels("e-field", 1100, 1900, 100, "")
	f := fieldOf(t, s.derive(t), "e-field")
	if len(f.KeptFree) != 1 || f.KeptFree[0].ID != "e-window" || len(f.Panels) != 28 {
		t.Errorf("%d panels around %v", len(f.Panels), f.KeptFree)
	}
}

// The sides of one glass roof can overlap a little. They are no skylight in each other.
func TestPanelsOnAGlassRoof(t *testing.T) {
	var s lodge
	s.roof("e-lodge", "core:skylight", quad(0, 6005, 0, 7000, 0), quad(6000, 12000, 0, 7000, 0))
	s.panels("e-field", 1100, 1900, 100, "")
	g := s.derive(t)
	if f := fieldOf(t, g, "e-field"); len(f.Panels) != 15 || len(f.KeptFree) != 0 {
		t.Errorf("%d panels around %v", len(f.Panels), f.KeptFree)
	}
	side := geometry.OnRoof{Roof: "e-lodge", Plane: "side-1"}
	if n := g.Pieces([]geometry.OnRoof{side})[side]; n != 2 {
		t.Errorf("the side has %d pieces", n)
	}
}

func TestASideOfSeveralPieces(t *testing.T) {
	var s lodge
	s.roof("e-lodge", "core:roof", quad(0, 3000, 0, 7000, 0), quad(3000, 6000, 0, 7000, 0), quad(6000, 9000, 0, 3000, 0),
		quad(12000, 9000, 7000, 0, 0),                                      // runs the other way round, and only the next one leads to it
		quad(6000, 9000, 3000, 7000, 10),                                   // a little out of the plane
		quad(9000, 12000, 7000, 9000, 400), quad(13000, 15000, 0, 7000, 0)) // higher, and with a way between
	s.roof("e-glass", "core:skylight", quad(0, 3000, 7000, 8000, 0))
	s.roof("e-over", "core:roof", quad(0, 3000, 0, 6000, 5)) // lies on the first one
	s.roof("e-gone", "core:roof", quad(-3000, 0, 0, 7000, 0))
	s.gone("e-gone")
	g := s.derive(t)
	pieces := func(roof, plane string) int {
		on := geometry.OnRoof{Roof: roof, Plane: plane}
		return g.Pieces([]geometry.OnRoof{on})[on]
	}
	for plane, want := range map[string]int{"side-1": 5, "side-4": 5, "side-6": 1, "side-7": 1, "side-9": 0} {
		if n := pieces("e-lodge", plane); n != want {
			t.Errorf("%s belongs to a side of %d pieces, want %d", plane, n, want)
		}
	}
	if n := pieces("e-roof", "south"); n != 1 {
		t.Errorf("the roof of the house has %d pieces on one side", n)
	}
}

// 12000 × 7000 mm, panels of 1100 × 1900 with 20 between them: three rows need 5740 and four 7660, ten columns 11180.
func TestASlightlySmallerEdgeWithRoomForMore(t *testing.T) {
	const length = 5740 + 2*270 // of a side on which the third row has its place with 270 mm
	for _, c := range []struct {
		name   string
		edge   float64
		length float64
		more   string
		also   func(*lodge)
		want   geometry.CloserEdge
	}{
		{"a third row", 300, length, "", nil, geometry.CloserEdge{Edge: 270, More: 10}},
		{"the third row is there", 270, length, "", nil, geometry.CloserEdge{}},
		{"too far away", 400, length, "", nil, geometry.CloserEdge{}},
		{"less than half", 100, 5740 + 2*40, "", nil, geometry.CloserEdge{}},
		{"places left out are no gain", 270, length, ", without: [[1500, 1500]]", nil, geometry.CloserEdge{}},
		{"glass in the middle", 270, length, "", func(s *lodge) {
			s.roof("e-glass", "core:skylight", quad(2000, 10000, 2800, 3500, 0))
		}, geometry.CloserEdge{}},
		{"another field in the middle", 270, length, "", func(s *lodge) {
			s.panels("e-other", 1100, 1900, 270, ", places: [[3000, 2300], [6000, 2300], [8500, 2300]]")
		}, geometry.CloserEdge{}},
	} {
		var s lodge
		s.roof("e-lodge", "core:roof", quad(0, 12000, 0, c.length, 0))
		s.panels("e-field", 1100, 1900, c.edge, c.more)
		if c.also != nil {
			c.also(&s)
		}
		g := s.derive(t)
		if f := fieldOf(t, g, "e-field"); len(f.Panels) == 0 || c.also != nil && len(f.Panels) >= 30 || c.more != "" && len(f.Without) != 1 {
			t.Fatalf("%s: %d panels and %d left out", c.name, len(f.Panels), len(f.Without))
		}
		all := g.CloserEdges([]string{"e-field"})
		if got := all["e-field"]; got != c.want || len(all) > 1 {
			t.Errorf("%s: %+v, want %+v", c.name, all, c.want)
		}
	}
}

// Things on one slope are joined only as far as that is quick, and panels go around the parts of the others one by one.
func TestVeryManyThingsOnOneSlope(t *testing.T) {
	h := houses.Example(t, "detached-house")
	var elements strings.Builder
	for n := range 40 {
		id := fmt.Sprintf("e-x-%d", n)
		fmt.Fprintf(&elements, "  - {id: %q, type: \"core:object\", object: \"posts\", placement: {host: {room: \"r-bedroom\", edge: [\"p-bedroom-1\", \"p-bedroom-2\"]}, anchor: \"p-bedroom-1\"}}\n", id)
		h.Add(houses.Row{"kind": "position", "target": id, "along": 300 + 600*(n%15), "height": 0, "depth": 300 + 350*(n/15)})
	}
	for name, text := range map[string]string{"model/objects/posts.yaml": `object: {name: "Posts", type: "core:object"}
params: [{name: "width", default: 400}, {name: "depth", default: 300}, {name: "height", default: 6000}]
parts:
  - {name: "bar", shape: "box", at: [0, 0, 5000], size: [3, "depth", 1000], repeat: [{count: 8, span: ["width - 3", 0, 0]}]}
  - {name: "rod", shape: "box", at: [0, 0, 5000], size: ["width", 3, 1000], repeat: [{count: 8, span: [0, "depth - 3", 0]}]}
`, "model/elements/x.yaml": "elements:\n" + elements.String()} {
		if err := h.Write(t.Context(), name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	_, r := h.Derive()
	rings := map[string]int{}
	for _, k := range r.Geometry.Solar[0].KeptFree {
		rings[k.ID]++
	}
	// a grating that is joined falls into 8 pieces between its holes, one that is not has its 16 bars
	if first, last := rings["e-x-0"], rings["e-x-39"]; first != 8 || last != 16 {
		t.Errorf("the first grating has %d pieces, the last one %d", first, last)
	}
}
