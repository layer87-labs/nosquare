package check_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// Rafters, joists and beams end at an opening. One that runs through is a dimension that is wrong or a frame nobody drew.
func TestMembersInOpenings(t *testing.T) {
	const south = "o-plan-0282" // the spacing of the rafters in the south
	joists := func(t *testing.T, h *houses.House, state string, along, depth float64) {
		put(t, h, "model/elements/joists.yaml", fmt.Sprintf(`points: [{id: "p-j-1", kind: "structure"}, {id: "p-j-2", kind: "structure"}, {id: "p-j-3", kind: "structure"}]
elements: [{id: "e-joists", type: "core:joists", state: %q, line: ["p-j-1", "p-j-2"], towards: "p-j-3"}]
`, state))
		_, r := h.Derive()
		s := r.Geometry.Stairs[0].Footprint
		low, high := s.Bounds()
		h.Add(append(dimensions("e-joists", "width", 80, "height", 200, "spacing", 600),
			corner("p-j-1", low[0]-along, low[1]-depth, 2500), corner("p-j-2", low[0]-along, high[1]+300, 2500), corner("p-j-3", high[0]+300, low[1]-depth))...)
	}
	for _, c := range []struct {
		name   string
		change func(*testing.T, *houses.House)
		want   []string
	}{
		{"as it is", func(*testing.T, *houses.House) {}, nil},
		{"rafters farther apart", func(t *testing.T, h *houses.House) {
			h.Add(houses.Row{"kind": "dimension", "target": "e-rafters-south", "param": "spacing", "value": 800, "supersedes": south})
		}, []string{"e-rafters-south e-window-child-1: 1"}},
		{"rafters right below the roof", func(t *testing.T, h *houses.House) {
			h.Add(houses.Row{"kind": "dimension", "target": "e-rafters-south", "param": "spacing", "value": 800, "supersedes": south})
			h.Edit("observations/plan.jsonl", "[-260, -303.6, 3499.1]", "[-260, -303.6, 3199.1]")
			h.Edit("observations/plan.jsonl", `"at": "p-rafters-south-2", "value": [-260, 4360, 7230]`, `"at": "p-rafters-south-2", "value": [-260, 4360, 6930]`)
		}, []string{"e-rafters-south e-window-child-1: 1"}},
		{"a window that is gone", func(t *testing.T, h *houses.House) {
			h.Add(houses.Row{"kind": "dimension", "target": "e-rafters-south", "param": "spacing", "value": 800, "supersedes": south})
			h.Edit("model/elements/roof.yaml", `id: "e-window-child-1"`, "id: \"e-window-child-1\"\n    state: \"removed\"")
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "detached-house")
			c.change(t, h)
			same(t, found(t, h, "member_in_opening"), c.want...)
		})
	}
	t.Run("joists through the stair", func(t *testing.T) {
		h := houses.Example(t, "detached-house")
		joists(t, h, "existing", 300, 300)
		got := found(t, h, "member_in_opening")
		if len(got) != 1 || !strings.HasPrefix(got[0], "e-joists e-stair") {
			t.Errorf("found %q", got)
		}
	})
	t.Run("joists that are gone", func(t *testing.T) {
		h := houses.Example(t, "detached-house")
		joists(t, h, "removed", 300, 300)
		same(t, found(t, h, "member_in_opening"))
	})
}

func TestABeamThroughAShaftOrAChimney(t *testing.T) {
	beam := func(h *houses.House, state string, a, b []float64) {
		put(t, h, "model/elements/beam.yaml", fmt.Sprintf(`points: [{id: "p-b-1", kind: "structure"}, {id: "p-b-2", kind: "structure"}]
elements: [{id: "e-beam", type: "core:beam", state: %q, line: ["p-b-1", "p-b-2"]}]
`, state))
		h.Add(append(dimensions("e-beam", "width", 100, "height", 200), corner("p-b-1", a...), corner("p-b-2", b...))...)
	}
	const shaft, chimney = "detached-house", "terraced-house" // 10000 to 10360 and 6605 to 6905; 450 to 880 and 7270 to 7690
	for _, c := range []struct {
		name, house, state string
		a, b               []float64
		want               []string
	}{
		{"through the shaft", shaft, "existing", []float64{10200, 5000, 2550}, []float64{10200, 8000, 2550}, []string{"e-beam e-pipe-shaft: 1"}},
		{"a planned one through it", shaft, "planned", []float64{10200, 5000, 2550}, []float64{10200, 8000, 2550}, []string{"e-beam e-pipe-shaft: 1"}},
		{"beside it", shaft, "existing", []float64{9940, 5000, 2550}, []float64{9940, 8000, 2550}, nil},
		{"a storey higher", shaft, "existing", []float64{10200, 5000, 5000}, []float64{10200, 8000, 5000}, nil},
		{"right below the ceiling, across the hole", shaft, "existing", []float64{10200, 5000, 2250}, []float64{10200, 8000, 2250}, []string{"e-beam e-pipe-shaft: 1"}},
		{"far below it", shaft, "existing", []float64{10200, 5000, 2150}, []float64{10200, 8000, 2150}, nil},
		{"through the chimney", chimney, "existing", []float64{660, 6000, 2550}, []float64{660, 9000, 2550}, []string{"e-beam e-chimney: 1"}},
		{"ends at it", chimney, "existing", []float64{660, 6000, 2550}, []float64{660, 7270, 2550}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, c.house)
			beam(h, c.state, c.a, c.b)
			same(t, found(t, h, "member_in_opening"), c.want...)
		})
	}
}

func TestWhereAMemberRunsThroughIsSaid(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "dimension", "target": "e-rafters-south", "param": "spacing", "value": 800, "supersedes": "o-plan-0282"})
	b, r := h.Derive()
	all, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(all, func(f check.Finding) bool {
		return f.Rule == "member_in_opening" && f.Message == "runs through e-window-child-1: no. 11 of the row"
	}) {
		t.Error(all)
	}
}

// The hole that was left in the slab for a chimney is not said a second time, unless the beam meets only the hole.
func TestTheHoleAroundAChimney(t *testing.T) {
	for _, c := range []struct {
		name string
		x    float64
		want []string
	}{{"through both", 660, []string{"e-beam e-chimney: 1"}}, {"through the hole only", 1000, []string{"e-beam e-hole: 1"}}} {
		t.Run(c.name, func(t *testing.T) {
			h := houses.Example(t, "terraced-house")
			put(t, h, "model/elements/beam.yaml", `points:
  - {id: "p-b-1", kind: "structure"}
  - {id: "p-b-2", kind: "structure"}
elements:
  - {id: "e-beam", type: "core:beam", line: ["p-b-1", "p-b-2"]}
  - {id: "e-hole", type: "core:slab_opening", around: "e-chimney", slabs: ["s-upper"]}
`)
			h.Add(append(dimensions("e-beam", "width", 100, "height", 200), corner("p-b-1", c.x, 6000, 2550), corner("p-b-2", c.x, 9000, 2550))...)
			h.Add(dimensions("e-hole", "clearance", 200)...)
			same(t, slices.DeleteFunc(found(t, h, "member_in_opening"), func(f string) bool { return !strings.HasPrefix(f, "e-beam") }), c.want...)
		})
	}
}

func TestAChimneyInAStoreyWithoutAHeight(t *testing.T) {
	h := houses.WithoutHeight(t, "detached-house", "s-upper")
	put(t, h, "model/elements/beam.yaml", `points: [{id: "p-b-1", kind: "structure"}, {id: "p-b-2", kind: "structure"}]
elements:
  - {id: "e-beam", type: "core:beam", line: ["p-b-1", "p-b-2"]}
  - {id: "e-stack", type: "core:chimney", placement: `+bedroom+`}
`)
	h.Add(append(dimensions("e-beam", "width", 100, "height", 200), corner("p-b-1", 1000, 2000, 1000), corner("p-b-2", 5000, 2000, 1000),
		houses.Row{"kind": "position", "target": "e-stack", "along": 2500, "height": 0, "depth": 1400})...)
	h.Add(dimensions("e-stack", "width", 500, "depth", 500, "height", 1500)...)
	same(t, found(t, h, "member_in_opening"))
}
