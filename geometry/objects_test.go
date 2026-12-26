package geometry_test

import (
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const kitchenWall = `{host: {room: "r-kitchen", edge: ["p-kitchen-1", "p-kitchen-2"]}, anchor: "p-kitchen-2", align: "side"`

// furnish replaces the furniture of the detached house; its kitchen reaches from (6965, 360) to (10360, 4155).
func furnish(t *testing.T, elements string, rows ...houses.Row) *geometry.Geometry {
	t.Helper()
	return furnishHouse(t, houses.Example(t, "detached-house"), elements, rows...)
}

// furnishHouse puts the elements into a detached house in the place of its own furniture.
func furnishHouse(t *testing.T, h *houses.House, elements string, rows ...houses.Row) *geometry.Geometry {
	t.Helper()
	if err := h.Write(t.Context(), "observations/2026-01-12-objects.jsonl", nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Write(t.Context(), "model/elements/furniture.yaml", []byte("elements:\n"+elements)); err != nil {
		t.Fatal(err)
	}
	h.Add(rows...)
	_, r := h.Derive()
	return r.Geometry
}

func bounds(solids []geometry.Solid) (low, high geometry.Point3) {
	low, high = geometry.Point3{1e9, 1e9, 1e9}, geometry.Point3{-1e9, -1e9, -1e9}
	for _, s := range solids {
		for _, p := range slices.Concat(s.Bottom, s.Top) {
			for i := range p {
				low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
			}
		}
	}
	return low, high
}

func TestObjectStandsInItsCorner(t *testing.T) {
	g := furnish(t, `  - {id: "e-a", type: "core:bench", object: "corner-bench", placement: `+kitchenWall+`}}
  - {id: "e-b", type: "core:bench", object: "corner-bench", mirror: true, placement: {host: {room: "r-kitchen", edge: ["p-kitchen-1", "p-kitchen-2"]}, anchor: "p-kitchen-1", align: "side"}}
`,
		houses.Row{"kind": "position", "target": "e-a", "along": 0, "height": 0, "depth": 0},
		houses.Row{"kind": "dimension", "target": "e-a", "param": "width", "value": 2000},
		houses.Row{"kind": "position", "target": "e-b", "along": 0, "height": 0, "depth": 0},
	)
	for _, c := range []struct {
		id        string
		low, high geometry.Point3
		width     float64
		short     plane.P2 // a place over the seat of the short side
	}{
		{"e-a", geometry.Point3{8360, 360, 0}, geometry.Point3{10360, 1860, 900}, 2000, plane.P2{10150, 1700}},
		{"e-b", geometry.Point3{6965, 360, 0}, geometry.Point3{8865, 1860, 900}, 1900, plane.P2{7180, 1700}},
	} {
		e := houses.By(t, g.Elements, func(e *geometry.Element) string { return e.ID }, c.id)
		solids := g.ObjectSolids(e)
		if low, high := bounds(solids); low != c.low || high != c.high {
			t.Errorf("%s from %v to %v", c.id, low, high)
		}
		if e.Size != [3]float64{c.width, 1500, 900} || e.SizeProvenance != "assumed" || len(e.Solids) != 0 {
			t.Errorf("%s: %v %s %v", c.id, e.Size, e.SizeProvenance, e.Solids)
		}
		if !slices.ContainsFunc(solids, func(s geometry.Solid) bool { return plane.PlanRing(s.Bottom).Contains(c.short) }) {
			t.Errorf("%s: the short side is on the wrong end", c.id)
		}
		for _, s := range solids {
			if plane.PlanRing(s.Bottom).DoubleArea() <= 0 {
				t.Errorf("%s: %v runs clockwise", c.id, s.Bottom)
			}
		}
	}
}

func TestObjectsOfOneShapeShareIt(t *testing.T) {
	place := func(id, more string) string {
		return `  - {id: "` + id + `", type: "core:chair", object: "chair", placement: ` + kitchenWall + more + "}}\n"
	}
	at := func(id string, along float64) houses.Row {
		return houses.Row{"kind": "position", "target": id, "along": along, "height": 0, "depth": 1000}
	}
	g := furnish(t, place("e-a", "")+place("e-b", ", turn: 90")+place("e-c", ""), at("e-a", 0), at("e-b", 600), at("e-c", 1200),
		houses.Row{"kind": "dimension", "target": "e-c", "param": "height", "value": 1000})
	if len(g.Objects) != 2 || g.Objects["chair"] == nil || g.Objects["chair-2"] == nil {
		t.Fatalf("%d shapes", len(g.Objects))
	}
	b := houses.By(t, g.Elements, func(e *geometry.Element) string { return e.ID }, "e-b")
	low, high := bounds(g.ObjectSolids(b))
	if b.Object != "chair" || math.Abs(high[0]-low[0]-500) > 0.5 || math.Abs(high[1]-low[1]-450) > 0.5 {
		t.Errorf("turned by 90 degrees it reaches from %v to %v", low, high)
	}
}

func TestImpossibleObjectIsLeftOut(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "dimension", "target": "e-table-1", "param": "width", "value": -5, "supersedes": "o-2026-01-12-objects-005"})
	_, r := h.Derive()
	if !slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.ID == "e-table-1" && s.Rule == "object_impossible" }) {
		t.Error(r.Report.Skipped)
	}
}

func TestRecordedPropertyCounts(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "property", "target": "op-living-south", "param": "core.glazing", "value": "double", "source": "statement"},
		houses.Row{"kind": "property", "target": "op-living-west", "param": "core.glazing", "value": nil, "source": "statement"},
		houses.Row{"kind": "property", "target": "op-living-west", "param": "my.paint", "value": "peeling"})
	_, r := h.Derive()
	g := r.Geometry
	south := houses.By(t, g.Openings, func(o *geometry.Opening) string { return o.ID }, "op-living-south")
	west := houses.By(t, g.Openings, func(o *geometry.Opening) string { return o.ID }, "op-living-west")
	if south.Props["core.glazing"] != "double" || g.PropertySources["op-living-south"]["core.glazing"] != "statement" {
		t.Error(south.Props, g.PropertySources["op-living-south"])
	}
	if value, there := west.Props["core.glazing"]; !there || value != nil || west.Props["my.paint"] != "peeling" {
		t.Error(west.Props)
	}
	if names := g.Properties["core.glazing"].Choices; len(names) != 2 || names["double"]["de"] != "Zweifach" {
		t.Error(names)
	}
}

func TestRisersAndStringersOfAStair(t *testing.T) {
	t.Parallel()
	count := func(rows ...houses.Row) map[string]int {
		h := houses.Example(t, "detached-house")
		h.Add(rows...)
		_, r := h.Derive()
		roles := map[string]int{}
		for _, s := range r.Geometry.Stairs[0].Solids {
			roles[s.Role]++
		}
		return roles
	}
	set := func(key, value string) houses.Row {
		return houses.Row{"kind": "property", "target": "e-stair", "param": key, "value": value}
	}
	solid := count()
	open := count(set("core.risers", "open"))
	closed := count(set("core.risers", "closed"), set("core.stringers", "two"))
	bare := count(set("core.risers", "open"), set("core.stringers", "none"))
	if solid["riser"] != 0 || solid["string"] != 0 || open["string"] == 0 || open["riser"] != 0 || bare["string"] != 0 {
		t.Error(solid, open, bare)
	}
	// one below every tread, and the one up to the floor above each flight ends at
	if closed["riser"] < closed["step"] || closed["string"] != open["string"] {
		t.Error(closed)
	}
}
