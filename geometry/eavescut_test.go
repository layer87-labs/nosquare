package geometry_test

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const southPlane = `planes: [{id: "south"`

// eavesHouse is the cottage without a dormer: 45 degrees, 300 mm thick, the covering ends 500 mm in front of the wall at
// a height of 2900.
func eavesHouse(t *testing.T, changes ...func(*houses.House)) *houses.House {
	t.Helper()
	h := dormer(func(c *cottage) { c.eaves = 0 }).build(t)
	for _, change := range changes {
		change(h)
	}
	return h
}

// onRoof writes fields of the roof.
func onRoof(fields string) func(*houses.House) {
	return func(h *houses.House) { h.Edit("model/elements/roof.yaml", southPlane, fields+", "+southPlane) }
}

// eavesAt moves the eaves in the south along the slope, to so many mm in front of the wall.
func eavesAt(overhang float64) func(*houses.House) {
	return func(h *houses.House) {
		for id, x := range map[string]float64{"p-r-1": -300, "p-r-2": 8300} {
			h.DropLines("observations/test.jsonl", `"at":"`+id+`"`)
			h.Add(houses.Row{"id": "o-moved-" + id[4:], "kind": "coordinate", "at": id, "value": []float64{x, -overhang, 3400 - overhang}, "sigma": 5, "source": "plan"})
		}
	}
}

func add(fileOf, text string) func(*houses.House) {
	return func(h *houses.House) {
		name := "model/elements/" + fileOf + ".yaml"
		if err := h.Write(context.Background(), name, []byte(text)); err != nil {
			panic(err)
		}
	}
}

func roofPlanes(t *testing.T, h *houses.House, id string) []geometry.RoofPlane {
	t.Helper()
	_, r := h.Derive()
	return houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, id).Planes
}

func TestCutOfTheEaves(t *testing.T) {
	const thick, drop = 300.0, 300 * math.Sqrt2
	next := func(height, state string) func(*houses.House) {
		return add("next", `elements:
  - {id: "e-next", type: "core:neighbour", state: "`+state+`", shade: {outline: [[0, -4000], [8000, -4000], [8000, -530], [0, -530]], height: `+height+"}}\n")
	}
	// a lower roof that begins at the eaves and goes on in front of them
	porch := func(top float64, state string) func(*houses.House) {
		return func(h *houses.House) {
			text := "points:\n"
			for i, p := range [][]float64{{-300, -2500, top - 300}, {8300, -2500, top - 300}, {8300, -500, top}, {-300, -500, top}} {
				id := "p-q-" + string(rune('1'+i))
				text += `  - {id: "` + id + `", kind: "roof"}` + "\n"
				h.Add(houses.Row{"id": "o-porch-" + id[4:], "kind": "coordinate", "at": id, "value": p, "sigma": 5, "source": "plan"})
			}
			add("porch", text+`elements:
  - {id: "e-porch", type: "core:roof", state: "`+state+`", planes: [{id: "top", points: ["p-q-1", "p-q-2", "p-q-3", "p-q-4"]}]}
`)(h)
			h.Add(houses.Row{"id": "o-porch-9", "kind": "dimension", "target": "e-porch", "param": "thickness", "value": 100})
		}
	}
	for _, test := range []struct {
		name    string
		change  []func(*houses.House)
		cut     string
		assumed bool
		depth   float64
		stops   bool
	}{
		{"nobody has said it", nil, "square", true, thick / math.Sqrt2, false},
		{"square", []func(*houses.House){onRoof(`eaves_cut: "square"`)}, "square", false, thick / math.Sqrt2, false},
		{"plumb", []func(*houses.House){onRoof(`eaves_cut: "plumb"`)}, "plumb", false, 0, false},
		{"level", []func(*houses.House){onRoof(`eaves_cut: "level"`)}, "level", false, drop, false},
		{"this one is another", []func(*houses.House){onRoof(`eaves_cut: "level", eaves: [{edge: ["p-r-2", "p-r-1"], cut: "plumb"}]`)}, "plumb", false, 0, false},
		{"the other one is another", []func(*houses.House){onRoof(`eaves: [{edge: ["p-r-5", "p-r-6"], cut: "plumb"}]`)}, "square", true, thick / math.Sqrt2, false},
		{"planned roof", []func(*houses.House){onRoof(`state: "planned"`)}, "square", true, thick / math.Sqrt2, false},

		{"the wall is nearer", []func(*houses.House){eavesAt(150)}, "square", true, 150, true},
		{"the wall is nearer than a level cut goes", []func(*houses.House){eavesAt(300), onRoof(`eaves_cut: "level"`)}, "level", false, 300, true},
		{"no overhang", []func(*houses.House){eavesAt(0)}, "square", true, 0, true},

		{"a building next door", []func(*houses.House){next("6000", "existing")}, "plumb", true, 0, false},
		{"a building next door, said for the whole roof", []func(*houses.House){next("6000", "existing"), onRoof(`eaves_cut: "square"`)}, "plumb", true, 0, false},
		{"a building next door, said for this eaves", []func(*houses.House){next("6000", "existing"), onRoof(`eaves: [{edge: ["p-r-1", "p-r-2"], cut: "square"}]`)}, "square", false, thick / math.Sqrt2, false},
		{"a building next door that is lower", []func(*houses.House){next("2000", "existing")}, "square", true, thick / math.Sqrt2, false},
		{"a building next door that is only planned", []func(*houses.House){next("6000", "planned")}, "square", true, thick / math.Sqrt2, false},
		{"a lower roof", []func(*houses.House){porch(2700, "existing")}, "plumb", true, 0, false},
		{"a lower roof that does not touch it", []func(*houses.House){porch(2300, "existing")}, "square", true, thick / math.Sqrt2, false},
		{"a lower roof that is only planned", []func(*houses.House){porch(2700, "planned")}, "square", true, thick / math.Sqrt2, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			x := roofPlanes(t, eavesHouse(t, test.change...), "e-roof")[0]
			if len(x.Eaves) != 1 || x.Eaves[0].Side != 0 {
				t.Fatalf("%+v", x.Eaves)
			}
			e := x.Eaves[0]
			if e.Cut != test.cut || e.Assumed != test.assumed || e.Stops != test.stops {
				t.Errorf("%+v", e)
			}
			near(t, "depth", e.Depth, test.depth, 0.1)
			for i, p := range x.Ring {
				q := x.Underside[i]
				in := 0.0
				if i < 2 { // the eaves
					in = test.depth
				}
				near(t, "seen from above, x", q[0], p[0], 0)
				near(t, "seen from above, y", q[1], p[1]+in, 0.1)
				near(t, "height", q[2], p[2]-drop+in, 0.2)
			}
		})
	}
}

// The slope itself stays, however its lower edge is cut: rooms, walls, the area and the covering are the same.
func TestTheCutChangesNothingButTheEdge(t *testing.T) {
	rest := func(cut string) string {
		_, r := eavesHouse(t, onRoof(`eaves_cut: "`+cut+`"`)).Derive()
		g := *r.Geometry
		roof := *g.Roofs[0]
		var planes []geometry.RoofPlane
		for _, p := range roof.Planes {
			p.Underside, p.Eaves = nil, nil
			planes = append(planes, p)
		}
		roof.Planes, g.Roofs, g.InputHash = planes, []*geometry.Roof{&roof}, ""
		data, err := json.Marshal(g)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	plumb := rest("plumb")
	for _, cut := range []string{"square", "level"} {
		if rest(cut) != plumb {
			t.Errorf("a %s cut changes something else", cut)
		}
	}
}

func TestNoEavesToCut(t *testing.T) {
	level := func(h *houses.House) { h.Edit("observations/test.jsonl", `,6900]`, `,3000]`) }
	inside := func(h *houses.House) { onRoof(`corners: "inside"`)(h); level(h) }
	for name, change := range map[string]func(*houses.House){
		"given inside": inside,
		"glass":        func(h *houses.House) { h.Edit("model/elements/roof.yaml", `"core:roof"`, `"core:skylight"`) },
		"no thickness": func(h *houses.House) { h.Edit("observations/test.jsonl", `"value":300`, `"value":0`) },
		"flat":         level,
	} {
		h := eavesHouse(t, change)
		_, r := h.Derive()
		for _, p := range r.Geometry.Roofs[0].Planes {
			if len(p.Eaves) != 0 || p.Underside[0][1] != p.Ring[0][1] {
				t.Errorf("%s: %+v", name, p.Eaves)
			}
		}
		want := "1.7"
		if name == "given inside" { // that is what the file has since 1.8
			want = "1.8"
		}
		if r.Geometry.Version != want {
			t.Errorf("%s: written as %s, and its eaves say nothing", name, r.Geometry.Version)
		}
	}
}

// At a hip the undersides of both sides end in the same place, so nothing is open there.
func TestTheCutGoesAroundAHip(t *testing.T) {
	h := eavesHouse(t, func(h *houses.House) {
		h.Edit("model/elements/roof.yaml", `{id: "north", points: ["p-r-4", "p-r-3", "p-r-5", "p-r-6"]}`,
			`{id: "north", points: ["p-r-4", "p-r-3", "p-r-5", "p-r-6"]}, {id: "east", points: ["p-r-2", "p-r-5", "p-r-3"]}, {id: "west", points: ["p-r-6", "p-r-1", "p-r-4"]}`)
		h.Edit("observations/test.jsonl", `[8300,3500,6900]`, `[4300,3500,6900]`)
		h.Edit("observations/test.jsonl", `[-300,3500,6900]`, `[3700,3500,6900]`)
	})
	corners := map[[2]float64][][3]float64{}
	planes := roofPlanes(t, h, "e-roof")
	for _, p := range planes {
		if len(p.Eaves) != 1 {
			t.Fatalf("%s: %+v", p.ID, p.Eaves)
		}
		for i, q := range p.Ring {
			corners[[2]float64{q[0], q[1]}] = append(corners[[2]float64{q[0], q[1]}], p.Underside[i])
		}
	}
	for at, under := range corners {
		for _, q := range under[1:] {
			if plane.Dist3(geometry.Point3(q), geometry.Point3(under[0])) > 0.3 {
				t.Errorf("the undersides part at %v: %v", at, under)
			}
		}
	}
	if len(corners) != 6 {
		t.Error(corners)
	}
}

const rafter = `points:
  - {id: "p-t-1", kind: "structure"}
  - {id: "p-t-2", kind: "structure"}
elements:
  - {id: "e-rafter", type: "core:rafter", line: ["p-t-1", "p-t-2"]%s}
`

// rafterAt lies on the underside of the south slope, from its lower to its upper end. Extra are more fields.
func rafterAt(extra string, turned bool) func(*houses.House) {
	return func(h *houses.House) {
		add("rafter", strings.Replace(rafter, "%s", extra, 1))(h)
		low, high := []float64{4000, -500, 2900 - 300*math.Sqrt2}, []float64{4000, 3000, 6400 - 300*math.Sqrt2}
		if turned {
			low, high = high, low
		}
		h.Add(houses.Row{"id": "o-rafter-1", "kind": "coordinate", "at": "p-t-1", "value": low}, houses.Row{"id": "o-rafter-2", "kind": "coordinate", "at": "p-t-2", "value": high},
			houses.Row{"id": "o-rafter-3", "kind": "dimension", "target": "e-rafter", "param": "height", "value": 200})
	}
}

// lean says for both ends of the rafter, the lower one first, which way its cut goes from below up: along y and up.
func lean(t *testing.T, h *houses.House) (low, high [2]float64) {
	t.Helper()
	_, r := h.Derive()
	x := houses.By(t, r.Geometry.Elements, func(x *geometry.Element) string { return x.ID }, "e-rafter")
	if len(x.Solids) != 1 {
		t.Fatalf("%+v", x)
	}
	s := x.Solids[0]
	way := func(i int) [2]float64 {
		return [2]float64{math.Round(s.Top[i][1] - s.Bottom[i][1]), math.Round(s.Top[i][2] - s.Bottom[i][2])}
	}
	return way(0), way(2)
}

func TestEndsOfARafter(t *testing.T) {
	square, plumb, level := [2]float64{-141, 141}, [2]float64{0, 283}, [2]float64{-283, 0}
	for _, test := range []struct {
		name, ends, roof string
		turned           bool
		low, high        [2]float64
	}{
		{"nothing is said", "", "", false, square, square},
		{"like a plumb eaves", "", `eaves_cut: "plumb"`, false, plumb, square},
		{"like a level eaves", "", `eaves_cut: "level"`, false, level, square},
		{"like a plumb eaves, drawn from the ridge", "", `eaves_cut: "plumb"`, true, plumb, square},
		{"one word", `, ends: "plumb"`, "", false, plumb, plumb},
		{"a pair", `, ends: ["square", "plumb"]`, "", false, square, plumb},
		{"a pair, drawn from the ridge", `, ends: ["plumb", "square"]`, "", true, square, plumb},
		{"level below", `, ends: ["level", "plumb"]`, "", false, level, plumb},
		{"its own word counts more than the eaves", `, ends: "square"`, `eaves_cut: "plumb"`, false, square, square},
	} {
		t.Run(test.name, func(t *testing.T) {
			changes := []func(*houses.House){rafterAt(test.ends, test.turned)}
			if test.roof != "" {
				changes = append(changes, onRoof(test.roof))
			}
			if low, high := lean(t, eavesHouse(t, changes...)); low != test.low || high != test.high {
				t.Errorf("below %v, above %v, want %v and %v", low, high, test.low, test.high)
			}
		})
	}
}

// A cut that ends at the wall is steeper, and the rafter goes along with it.
func TestARafterFollowsACutThatStops(t *testing.T) {
	h := eavesHouse(t, eavesAt(150), rafterAt("", false), func(h *houses.House) {
		h.Edit("observations/test.jsonl", `[4000,-500,2475.7`, `[4000,-150,2825.7`)
	})
	x := roofPlanes(t, h, "e-roof")[0]
	low, _ := lean(t, h)
	run, rise := x.Ring[0][1]-x.Underside[0][1], x.Ring[0][2]-x.Underside[0][2]
	near(t, "as steep as the roof", low[0]/low[1], run/rise, 0.01)
}

// A rafter that does not reach the eaves, or that lies in no roof, keeps its square end.
func TestARafterElsewhereIsSquare(t *testing.T) {
	for name, move := range map[string]func(*houses.House){
		"further up":     func(h *houses.House) { h.Edit("observations/test.jsonl", `[4000,-500,2475.7`, `[4000,1000,3975.7`) },
		"another slope":  func(h *houses.House) { h.Edit("observations/test.jsonl", `[4000,3000,5975.7`, `[4000,3000,3975.7`) },
		"a planned roof": onRoof(`state: "planned"`),
	} {
		h := eavesHouse(t, onRoof(`eaves_cut: "plumb"`), rafterAt("", false), move)
		if low, _ := lean(t, h); low[0] == 0 {
			t.Errorf("%s: %v", name, low)
		}
	}
}

// When it is known how the rafters end and nobody has said it of the roof, the roof ends like them. They would stick out
// of it otherwise.
func TestTheEavesFollowTheRafters(t *testing.T) {
	for _, test := range []struct {
		name, ends, roof, want string
		assumed                bool
	}{
		{"plumb rafters", `, ends: "plumb"`, "", "plumb", true},
		{"plumb at the ridge only", `, ends: ["square", "plumb"]`, "", "square", true},
		{"rafters that say nothing", "", "", "square", true},
		{"the roof says it", `, ends: "plumb"`, `eaves_cut: "square"`, "square", false},
		{"planned rafters", `, ends: "plumb", state: "planned"`, "", "square", true},
	} {
		changes := []func(*houses.House){rafterAt(test.ends, false)}
		if test.roof != "" {
			changes = append(changes, onRoof(test.roof))
		}
		planes := roofPlanes(t, eavesHouse(t, changes...), "e-roof")
		if e := planes[0].Eaves[0]; e.Cut != test.want || e.Assumed != test.assumed {
			t.Errorf("%s: %+v", test.name, e)
		}
		if e := planes[1].Eaves[0]; test.roof == "" && e.Cut != "square" {
			t.Errorf("%s: no rafter is on the other side: %+v", test.name, e)
		}
	}
}

// The gutter stays at the edge of the covering, and the downpipe goes past whatever is below it.
func TestGutterAndDownpipeAtACutEaves(t *testing.T) {
	var gutters []geometry.Point3
	for _, cut := range []string{"plumb", "square", "level"} {
		g, _ := hung(t, 0, func(h *houses.House) {
			h.Edit("model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    eaves_cut: \""+cut+`"`)
			h.Add(houses.Row{"kind": "dimension", "target": "e-roof", "param": "thickness", "value": 400})
		})
		gutters = append(gutters, segment(t, g, "g-gutter").Polyline[0])
		x := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Planes[1]
		e := x.Eaves[0]
		a, c := x.Ring[e.Side], x.Ring[(e.Side+1)%len(x.Ring)]
		in := plane.Left(plane.Unit(a.Plan(), c.Plan()))
		covering, under := plane.Fit(x.Ring), x.Soffit()
		for _, s := range segment(t, g, "g-pipe").Body() {
			for i, low := range s.Bottom {
				for k := range 201 {
					f := float64(k) / 200
					p := geometry.Point3{low[0] + f*(s.Top[i][0]-low[0]), low[1] + f*(s.Top[i][1]-low[1]), low[2] + f*(s.Top[i][2]-low[2])}
					depth := p.Plan().Sub(a.Plan()).Dot(in)
					if depth < 0 {
						continue
					}
					bottom := under.Z(p.Plan())
					if depth < e.Depth { // in front of the underside: below the cut
						edge := p.Plan().Add(-depth, in)
						bottom = covering.Z(edge) + (under.Z(edge.Add(e.Depth, in))-covering.Z(edge))*depth/e.Depth
					}
					if p[2] > bottom+0.5 {
						t.Fatalf("%s: the pipe is in the roof at %v, which begins at %.0f", cut, p, bottom)
					}
				}
			}
		}
	}
	for _, p := range gutters[1:] {
		if p != gutters[0] {
			t.Errorf("the gutter moves with the cut: %v", gutters)
		}
	}
}

// The dormer has a small overhang; at its sides, where the main roof rises to it, its cheeks stand at the edge.
func TestCutOfTheEavesOfADormer(t *testing.T) {
	h := dormer(nil).build(t)
	x := roofPlanes(t, h, "e-dormer")[0]
	if len(x.Eaves) != 1 || x.Eaves[0].Cut != "square" || x.Eaves[0].Stops {
		t.Fatalf("%+v", x.Eaves)
	}
	near(t, "150 mm in a slope of 11.3 degrees", x.Eaves[0].Depth, 150*math.Sin(math.Atan(0.2)), 0.1)

	x = roofPlanes(t, dormer(func(c *cottage) { c.eaves = 1000 }).build(t), "e-dormer")[0]
	if len(x.Eaves) != 1 || x.Eaves[0].Depth != 0 || !x.Eaves[0].Stops {
		t.Errorf("it ends at the wall: %+v", x.Eaves)
	}
}

// A thickness that grows moves the inside by the same height everywhere, however the eaves is cut.
func TestOtherLayersBelowACutEaves(t *testing.T) {
	for _, cut := range []string{"square", "plumb", "level"} {
		h := eavesHouse(t, onRoof(`eaves_cut: "`+cut+`"`))
		_, before, _ := roofOf(t, h)
		h.Edit("observations/test.jsonl", `"value":300`, `"value":400`)
		e, after, _ := roofOf(t, h)
		change, err := geometry.ChangeRoof(e, before, after, geometry.RoofInside)
		if err != nil {
			t.Fatal(cut, err)
		}
		for id, up := range change.Corners {
			near(t, cut+" "+id, up, 100*math.Sqrt2, 0.2)
		}
	}
}

// Threat: the lower ends of rafters stick out below the cut of the roof, because their line goes up to the edge of the
// covering. Worked out by hand for a roof of 300 mm at 45 degrees whose edge lies at y = -500 and 2900 mm high.
func TestARafterDoesNotStickOutOfTheCut(t *testing.T) {
	half := 300 / math.Sqrt2
	for _, test := range []struct {
		name, ends, roof string
		turned           bool
		move             string
		y, z             float64 // of its lower end on the underside
	}{
		{"square", "", "", false, "", -500 + half, 2900 - half},
		{"square, drawn from the ridge", "", "", true, "", -500 + half, 2900 - half},
		{"level", "", `eaves_cut: "level"`, false, "", -500 + 2*half, 2900},
		{"plumb", "", `eaves_cut: "plumb"`, false, "", -500, 2900 - 2*half},
		{"its ends are recorded", `, ends: "square"`, "", false, "", -500, 2900 - 2*half},
		{"it goes on beyond the edge", "", "", false, `[4000,-600,2375.7`, -600, 2800 - 2*half},
		{"it ends before the cut", "", "", false, `[4000,-200,2775.7`, -200, 3200 - 2*half},
	} {
		h := eavesHouse(t, onRoof(cmp.Or(test.roof, `corners: "outside"`)), rafterAt(test.ends, test.turned), func(h *houses.House) {
			if test.move != "" {
				h.Edit("observations/test.jsonl", `[4000,-500,2475.7`, test.move)
			}
		})
		_, r := h.Derive()
		x := houses.By(t, r.Geometry.Elements, func(x *geometry.Element) string { return x.ID }, "e-rafter")
		end := x.Solids[0].Bottom[0]
		near(t, test.name+", out", end[1], test.y, 0.5)
		near(t, test.name+", up", end[2], test.z, 0.5)
	}
}

// Eaves are hardly ever quite straight. Two sides that meet in a slight bend are both eaves, and none is a wall to the
// other: both are cut as far as a straight one. Only where the side of the roof turns off the cut has an end.
func TestTheCutGoesOnAroundASlightBend(t *testing.T) {
	const full = 300 / math.Sqrt2
	for _, bend := range []struct{ x, out float64 }{{4000, 60}, {1500, 60}, {7000, 60}, {4000, -60}, {1200, -60}, {4000, 200}, {4000, -200}} {
		x := roofPlanes(t, eavesHouse(t, eavesAt(900), func(h *houses.House) {
			h.Edit("model/elements/roof.yaml", `points: ["p-r-1", "p-r-2", `, `points: ["p-r-1", "p-bend", "p-r-2", `)
			h.Edit("model/elements/roof.yaml", "points:\n", "points:\n  - {id: \"p-bend\", kind: \"roof\"}\n")
			h.Add(houses.Row{"id": "o-bend-1", "kind": "coordinate", "at": "p-bend", "value": []float64{bend.x, -900 - bend.out, 2500 - bend.out}, "sigma": 5, "source": "plan"})
		}), "e-roof")[0]
		if len(x.Eaves) != 2 {
			t.Fatalf("%+v: %+v", bend, x.Eaves)
		}
		for _, e := range x.Eaves {
			if e.Stops || e.Cut != "square" {
				t.Errorf("%+v: %+v", bend, e)
			}
			near(t, "depth", e.Depth, full, 2)
		}
	}
}
