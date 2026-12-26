package object

import (
	"flag"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/registry"
)

var update = flag.Bool("update", false, "write the library in canonical form")

const head = `object: {name: "Test", type: "core:object"}
params:
  - {name: "width", default: 1000, min: 100}
  - {name: "depth", default: 400}
  - {name: "height", default: 800}
  - {name: "count", default: 3}
colors: {body: "white"}
parts:
`

func parse(t *testing.T, parts string) (*Template, error) {
	t.Helper()
	tpl, _, err := Parse([]byte(head+parts), "test.yaml")
	return tpl, err
}

// volume of a solid whose rings are level.
func volume(s Solid) float64 {
	low, high := plane.PlanRing(s.Bottom), plane.PlanRing(s.Top)
	middle := make(plane.Ring, len(low))
	for i := range low {
		middle[i] = plane.Mid(low[i], high[i])
	}
	return (low.DoubleArea() + 4*middle.DoubleArea() + high.DoubleArea()) / 12 * (s.Top[0][2] - s.Bottom[0][2])
}

func total(s *Shape) float64 {
	sum := 0.0
	for _, p := range s.Parts {
		for _, x := range p.Solids {
			sum += volume(x)
		}
	}
	return sum
}

func TestArithmetic(t *testing.T) {
	v := values{"width": 1000, "n": 4}
	for text, want := range map[string]float64{
		"1 + 2 * 3": 7, "(1 + 2) * 3": 9, "-width / n": -250, "10 - 2 - 3": 5, "(width - 40) / (n - 1)": 320, ".5*n": 2, "2*-3": -6,
	} {
		if got, err := Expr(text).eval(v); err != nil || got != want {
			t.Errorf("%s = %v %v, want %v", text, got, err, want)
		}
	}
	for _, text := range []string{
		"1 +", "(1", "1)", "with", "1 / 0", "1e9", "exec(1)", "1 2", "$x", "99999 * 99999", strings.Repeat("(", 30) + "1" + strings.Repeat(")", 30),
		"1.2.3", strings.Repeat("1", 201),
	} {
		if got, err := Expr(text).eval(v); err == nil {
			t.Errorf("%s gives %v instead of an error", text, got)
		}
	}
}

func TestVolumesOfTheShapes(t *testing.T) {
	for _, c := range []struct {
		parts string
		want  float64
		off   float64
	}{
		{`  - {shape: "box", size: [100, 200, 300]}`, 6e6, 1},
		{`  - {shape: "board", lies: "side", size: [200, 300], thickness: 10}`, 6e5, 1},
		{`  - {shape: "wedge", size: [100, 200, 300], front: 100}`, 4e6, 1.1e4},
		{`  - {shape: "wedge", size: [100, 200, 300], front: 0}`, 3e6, 1.6e4}, // its ridge is 1 mm wide
		{`  - {shape: "prism", along: "x", outline: [[0, 0], [300, 0], [300, 100], [100, 100], [100, 300], [0, 300]], length: 10}`, 5e5, 1},
		{`  - {shape: "prism", along: "y", outline: [[0, 0], [0, 300], [300, 0]], length: 10}`, 4.5e5, 1600},
		{`  - {shape: "prism", outline: [[0, 0], [0, 300], [300, 0]], length: 10}`, 4.5e5, 1},
		{`  - {shape: "cylinder", radius: 100, length: 10}`, math.Pi * 1e5, 0.05 * math.Pi * 1e5},
		{`  - {shape: "tube", at: [0, 0, 500], to: [300, 400, 500], radius: 100}`, math.Pi * 5e6, 0.05 * math.Pi * 5e6},
		{`  - {shape: "tube", at: [0, 0, 500], to: [0, 0, 0], radius: 100}`, math.Pi * 5e6, 0.05 * math.Pi * 5e6},
		{`  - {shape: "box", size: [10, 10, 10], repeat: [{count: 1, span: [100, 0, 0]}, {count: 5, span: [0, 100, 0]}]}`, 5000, 0.1},
		{`  - {shape: "box", size: [10, 10, 10], repeat: [{count: "count", step: [20, 0, 0]}, {count: 2, step: [0, 20, 0]}]}`, 6000, 0.1},
	} {
		tpl, err := parse(t, c.parts)
		if err != nil {
			t.Errorf("%s: %v", c.parts, err)
			continue
		}
		shape, err := tpl.Build(nil, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := total(shape); math.Abs(got-c.want) > c.off {
			t.Errorf("%s: volume %g, want %g", c.parts, got, c.want)
		}
	}
}

func TestLeftAsSeenFromTheFront(t *testing.T) {
	tpl, err := parse(t, `  - {shape: "box", at: [0, 0, 0], size: [100, 50, 10], color: "body"}`)
	if err != nil {
		t.Fatal(err)
	}
	// Who faces the wall sees the ring of the room run from right to left.
	for _, c := range []struct {
		mirror bool
		x      float64
	}{{false, 450}, {true, -450}} {
		shape, err := tpl.Build(map[string]float64{"width": 1000}, map[string]string{"body": "black"}, c.mirror)
		if err != nil {
			t.Fatal(err)
		}
		if shape.Parts[0].Color != "black" {
			t.Error(shape.Parts[0].Color)
		}
		ring := plane.PlanRing(shape.Parts[0].Solids[0].Bottom)
		if middle, _ := plane.Polygon(ring).Centroid(); plane.Dist(middle, plane.P2{c.x, 25}) > 0.001 || ring.DoubleArea() <= 0 {
			t.Errorf("mirror %v: %v at %v", c.mirror, ring, middle)
		}
	}
}

func TestRefused(t *testing.T) {
	for parts, code := range map[string]fault.Code{
		`  - {shape: "box", size: [1, 1, 1], repeat: [{count: 1001, step: [1, 0, 0]}]}`:                               fault.Limit,
		`  - {shape: "box", size: [1, 1, 1], repeat: [{count: 900, step: [1, 0, 0]}, {count: 900, step: [0, 1, 0]}]}`: fault.Limit,
		`  - {shape: "box", size: [1, 1, 1], repeat: [{count: 900, step: [100, 0, 0]}]}`:                              fault.Limit,
		`  - {shape: "box", size: [1, 1]}`:                                               fault.Schema,
		`  - {shape: "box", size: [1, 1, "0 - 5"]}`:                                      fault.Schema,
		`  - {shape: "sphere", size: [1, 1, 1]}`:                                         fault.Schema,
		`  - {shape: "box", size: [1, 1, 1], color: "pink"}`:                             fault.Schema,
		`  - {shape: "prism", outline: [[0, 0], [10, 10], [10, 0], [0, 10]], length: 5}`: fault.Geometry,
		strings.Repeat(`  - {shape: "box", size: [1, 1, 1]}`+"\n", 201):                  fault.Schema,
		strings.Repeat(" ", MaxBytes) + `  - {shape: "box", size: [1, 1, 1]}`:            fault.Limit,
	} {
		if _, err := parse(t, parts); fault.CodeOf(err) != code {
			t.Errorf("%.80s: %v, want %s", parts, err, code)
		}
	}
}

// Every template of the library works over the whole range of its sizes and stays inside its box.
func TestLibrary(t *testing.T) {
	for name, tpl := range Library() {
		data, _ := Source(name)
		node, err := canon.ParseYAML(data, name)
		if err != nil {
			t.Fatal(err)
		}
		if string(node.YAML()) != string(data) {
			if !*update {
				t.Errorf("%s is not written canonically; run the test with -update", name)
			} else if err := os.WriteFile("library/"+name+".yaml", node.YAML(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if tpl.Object.Names["de"] == "" {
			t.Errorf("%s has no German name", name)
		}
		for _, given := range []map[string]float64{nil, {"width": 1200, "depth": 1200, "height": 1100}, {"width": 3000, "depth": 3000}} {
			for _, p := range tpl.Params { // a partition is never that thick
				if v, ok := given[p.Name]; ok {
					given[p.Name] = min(max(v, *p.Min), *p.Max)
				}
			}
			shape, err := tpl.Build(given, nil, false)
			if err != nil {
				t.Errorf("%s %v: %v", name, given, err)
				continue
			}
			for _, p := range shape.Parts {
				for _, s := range p.Solids {
					if len(s.Bottom) != len(s.Top) || plane.PlanRing(s.Bottom).DoubleArea() <= 0 {
						t.Errorf("%s: %v", name, s)
					}
					for _, q := range slices.Concat(s.Bottom, s.Top) {
						if math.Abs(q[0]) > shape.Size[0]/2+20 || q[1] < -1 || q[1] > shape.Size[1]+30 || q[2] < -200 || q[2] > shape.Size[2]+1 {
							t.Errorf("%s %v: %v leaves the box %v", name, given, q, shape.Size)
						}
					}
				}
			}
		}
	}
}

// A terrace roof keeps its posts and stays in its box, whichever of its limits meet each other.
func TestLimitsOfTerraceRoof(t *testing.T) {
	tpl := Library()["terrace-roof"]
	for corner := range 1 << len(tpl.Params) {
		given := map[string]float64{}
		for i, p := range tpl.Params {
			given[p.Name] = *p.Min
			if corner>>i&1 == 1 {
				given[p.Name] = *p.Max
			}
		}
		shape, err := tpl.Build(given, nil, false)
		if err != nil {
			t.Fatalf("%v: %v", given, err)
		}
		lowest := math.Inf(1)
		for _, p := range shape.Parts {
			for _, s := range p.Solids {
				lowest = min(lowest, s.Bottom[0][2])
				for _, q := range slices.Concat(s.Bottom, s.Top) {
					if math.Abs(q[0]) > given["width"]/2+1 || q[1] < -1 || q[1] > given["depth"]+1 || q[2] < -1 || q[2] > given["height"]+1 {
						t.Fatalf("%v: %v leaves the box", given, q)
					}
				}
			}
		}
		if lowest != 0 || shape.Size != [3]float64{given["width"], given["depth"], given["height"]} {
			t.Fatalf("%v: starts at %v, size %v", given, lowest, shape.Size)
		}
	}
}

// Whatever sizes within the limits meet each other, the object can be built, stays in its box and fills it.
func TestLimitsOfFurniture(t *testing.T) {
	types, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		template string
		size     [3]float64
	}{
		{"desk", [3]float64{1400, 700, 740}},
		{"fridge", [3]float64{600, 650, 1850}},
		{"chest-of-drawers", [3]float64{800, 450, 900}},
	} {
		tpl := Library()[c.template]
		if tpl == nil {
			t.Errorf("there is no template %s", c.template)
			continue
		}
		if shape, err := tpl.Build(nil, nil, false); err != nil || shape.Size != c.size {
			t.Errorf("%s: %v %v", c.template, shape, err)
		}
		if known := types.Size(tpl.Object.Type); known != c.size {
			t.Errorf("%s: the size of its type %s is %v", c.template, tpl.Object.Type, known)
		}
		for mix := range 1 << len(tpl.Params) {
			given := map[string]float64{}
			for i, p := range tpl.Params {
				given[p.Name] = *p.Min
				if mix>>i&1 == 1 {
					given[p.Name] = *p.Max
				}
			}
			shape, err := tpl.Build(given, nil, false)
			if err != nil {
				t.Errorf("%s %v: %v", c.template, given, err)
				continue
			}
			low, high := plane.P3{math.Inf(1), math.Inf(1), math.Inf(1)}, plane.P3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
			for _, p := range shape.Parts {
				for _, s := range p.Solids {
					for _, q := range slices.Concat(s.Bottom, s.Top) {
						for i := range q {
							low[i], high[i] = min(low[i], q[i]), max(high[i], q[i])
						}
					}
				}
			}
			want := [2]plane.P3{{-given["width"] / 2, 0, 0}, {given["width"] / 2, given["depth"], given["height"]}}
			if low != want[0] || high != want[1] {
				t.Errorf("%s %v reaches from %v to %v", c.template, given, low, high)
			}
		}
	}
}

func FuzzObject(f *testing.F) {
	entries, _ := library.ReadDir("library")
	for _, e := range entries {
		data, _ := library.ReadFile("library/" + e.Name())
		f.Add(data, 1234.5, 77.0)
	}
	f.Add([]byte(head+`  - {shape: "tube", to: ["width", 5, "0 - depth"], radius: 9, turn: 33, repeat: [{count: "count", step: [1, 2, 3]}]}`), 0.0, -1.0)
	f.Fuzz(func(t *testing.T, data []byte, width, depth float64) {
		tpl, _, err := Parse(data, "fuzz.yaml")
		if err != nil {
			return
		}
		for _, mirror := range []bool{false, true} {
			shape, err := tpl.Build(map[string]float64{"width": width, "depth": depth}, nil, mirror)
			if err != nil {
				continue
			}
			if n := shape.Count(); n == 0 || n > MaxSolids {
				t.Fatal(n)
			}
			for _, p := range shape.Parts {
				for _, s := range p.Solids {
					if len(s.Bottom) < 3 || len(s.Bottom) != len(s.Top) {
						t.Fatal(s)
					}
					for _, q := range slices.Concat(s.Bottom, s.Top) {
						if !(max(math.Abs(q[0]), math.Abs(q[1]), math.Abs(q[2])) <= 2*MaxExtent) {
							t.Fatal(q)
						}
					}
				}
			}
		}
	})
}
