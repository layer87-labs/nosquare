package geometry_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func shape(p geometry.RoofPlane) []any {
	return []any{p.Ring, p.Underside, p.Thickness, p.Eaves, p.Area}
}

func roofOfHouse(t *testing.T, h *houses.House) (*geometry.Geometry, *geometry.Roof) {
	t.Helper()
	_, r := h.Derive()
	return r.Geometry, houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof")
}

// The file has only what somebody has said about the look of a roof, and is as before without it.
func TestLookOfARoofInTheFile(t *testing.T) {
	g, r := roofOfHouse(t, eavesHouse(t))
	if g.Version != "1.10" || r.Trim != nil || r.CoveringColor != "" || r.Planes[0].Trims != nil {
		t.Errorf("%s %+v", g.Version, r)
	}
	before := r.Planes
	g, r = roofOfHouse(t, eavesHouse(t, onRoof(`covering_color: "anthracite", trim: {front: "wood", below: "slope"}, trims: [{edge: ["p-r-2", "p-r-1"], front: "metal", color: "#aabbcc"}]`)))
	if g.Version != "1.11" || r.CoveringColor != "anthracite" || r.Trim == nil || r.Trim.Front != building.TrimWood {
		t.Fatalf("%s %+v", g.Version, r)
	}
	count := 0
	for _, p := range r.Planes {
		for _, x := range p.Trims {
			count++
			if x.Trim != (building.Trim{Front: "metal", Below: "slope", Color: "#aabbcc"}) || x.Box != nil || x.Instead != "" {
				t.Errorf("%+v", x)
			}
		}
	}
	if count != 1 {
		t.Errorf("%d edges that differ", count)
	}
	for i, p := range r.Planes {
		if p.Trims = nil; !reflect.DeepEqual(shape(p), shape(before[i])) {
			t.Errorf("the look changes the roof itself: %+v", p)
		}
	}
}

func TestLevelBoxBelowTheEaves(t *testing.T) {
	// the covering ends at 2900, 500 mm in front of the wall; cut square its underside ends 212 mm lower and further in
	const thick = 300.0
	low := 2900 - thick*math.Sqrt2/2
	level := onRoof(`trim: {below: "level"}`)
	_, r := roofOfHouse(t, eavesHouse(t, level))
	boxes := 0
	for _, p := range r.Planes {
		for _, x := range p.Trims {
			if x.Box == nil {
				t.Fatalf("no box: %+v", x)
			}
			boxes++
			ring := plane.PlanRing(x.Box.Bottom)
			if ring.DoubleArea() <= 0 {
				t.Error("clockwise")
			}
			a := p.Ring[x.Side].Plan()
			for i, q := range x.Box.Bottom {
				if math.Abs(q[2]-low) > 1 || x.Box.Top[i][2] < q[2] {
					t.Errorf("corner %d at %v, the front ends at %.0f", i, q, low)
				}
			}
			if depth := math.Abs(x.Box.Bottom[2].Plan()[1] - a[1]); math.Abs(depth-499) > 1 {
				t.Errorf("%.0f mm deep", depth)
			}
		}
	}
	if boxes != 2 {
		t.Errorf("%d boxes", boxes)
	}
	for name, c := range map[string]struct {
		change func(*houses.House)
		want   string
	}{
		"wall flush with the eaves":              {eavesAt(20), geometry.BoxNoRoom},
		"window up to the roof":                  {window(1000, 1700), geometry.BoxOpening},
		"window below it":                        {window(1000, 1600), ""},
		"wall far away":                          {eavesAt(1700), geometry.BoxNoRoom},
		"usual verge":                            {vergeAt(9000), ""},
		"roof goes on over a carport or terrace": {vergeAt(16000), geometry.BoxNoRoom},
	} {
		t.Run(name, func(t *testing.T) {
			_, r := roofOfHouse(t, eavesHouse(t, level, c.change))
			x := r.Planes[0].Trims
			if len(x) != 1 || (x[0].Box != nil) != (c.want == "") || x[0].Instead != c.want {
				t.Errorf("%+v", x)
			}
		})
	}
}

// vergeAt moves the verge in the east to a place; the wall ends at 8000.
func vergeAt(x float64) func(*houses.House) {
	return func(h *houses.House) {
		for id, p := range map[string][2]float64{"p-r-2": {-500, 2900}, "p-r-3": {3500, 6900}, "p-r-5": {7500, 2900}} {
			h.DropLines("observations/test.jsonl", `"at":"`+id+`"`)
			h.Add(houses.Row{"id": "o-moved-" + id[4:], "kind": "coordinate", "at": id, "value": []float64{x, p[0], p[1]}, "sigma": 5, "source": "plan"})
		}
	}
}

// window is one in the front wall of the ground floor.
func window(sill, height float64) func(*houses.House) {
	return func(h *houses.House) {
		h.Edit("model/storeys/low.yaml", "openings: []\npoints:\n", `openings:
  - {id: "op-low", type: "core:window", host: "w-low-1", reference: "finished", jambs: {inside: ["p-low-w1", "p-low-w2"]}}
points:
  - {id: "p-low-w1", kind: "opening_edge", on: ["p-lowi-1", "p-lowi-2"]}
  - {id: "p-low-w2", kind: "opening_edge", on: ["p-lowi-1", "p-lowi-2"]}
`)
		h.Add(houses.Row{"kind": "coordinate", "at": "p-low-w1", "value": []float64{2000, 300}, "sigma": 5, "source": "plan"}, houses.Row{"kind": "coordinate", "at": "p-low-w2", "value": []float64{3000, 300}, "sigma": 5, "source": "plan"},
			houses.Row{"kind": "dimension", "target": "op-low", "param": "height", "value": height}, houses.Row{"kind": "dimension", "target": "op-low", "param": "sill_height", "value": sill})
	}
}

// A box that cannot be computed is left out and named, and the roof keeps the rest of its look.
func TestALevelBoxThatFailsIsNamed(t *testing.T) {
	b, _ := eavesHouse(t, onRoof(`covering_color: "grey", trim: {front: "wood", below: "level"}`)).Derive()
	n := 0
	r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(k *plane.Kit, rule, id string) {
		if rule == geometry.LookMissing && id == "e-roof" {
			if n++; n == 1 {
				k.Broken(fault.New(fault.Geometry, id, "spoiled"))
			}
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	roof := houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof")
	boxes, without := 0, 0
	for _, p := range roof.Planes {
		for _, x := range p.Trims {
			if x.Box != nil {
				boxes++
			} else {
				without++
			}
		}
	}
	if n != 2 || boxes != 1 || without != 1 || roof.CoveringColor != "grey" || roof.Trim == nil {
		t.Errorf("%d tried, %d boxes, %d without: %+v", n, boxes, without, roof)
	}
	if x := r.Geometry.Broken; len(x) != 1 || x[0].ID != "e-roof" || x[0].Rule != geometry.LookMissing || r.Geometry.Incomplete("en") != "" {
		t.Errorf("%+v", x)
	}
}
