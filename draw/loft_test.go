package draw

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

const loft = `storey: {id: "s-loft", outline: []}
points:
  - {id: "p-loft-1", kind: "corner"}
  - {id: "p-loft-2", kind: "corner"}
  - {id: "p-loft-3", kind: "corner"}
  - {id: "p-loft-4", kind: "corner"}
rooms:
  - id: "r-loft"
    name: "Loft room"
    type: "core:room"
    lod: 1
    boundary: ["p-loft-1", "p-loft-2", "p-loft-3", "p-loft-4"]
    floor: {surface: "level"}
    ceiling: {surface: "level"}
walls: []
openings: []
`

// withLoft is the detached house with a loft that somebody has just begun: nobody has measured how high it is.
func withLoft(t *testing.T) *houses.House {
	t.Helper()
	h := houses.Example(t, "detached-house")
	const upper = `  - {id: "s-upper", name: "Attic storey", names: {de: "Dachgeschoss"}}
`
	h.Edit("model/building.yaml", upper, upper+`  - {id: "s-loft", name: "Loft"}
`)
	if err := h.Write(t.Context(), "model/storeys/loft.yaml", []byte(loft)); err != nil {
		t.Fatal(err)
	}
	return h
}

func derived(h *houses.House) *geometry.Geometry {
	_, r := h.Derive()
	return r.Geometry
}

// notedOn draws everything and returns the notes of the plans, sections, elevations and framing plans.
func notedOn(t *testing.T, g *geometry.Geometry) map[string]string {
	t.Helper()
	notes := map[string]string{}
	for _, s := range sheets(t, modelOf(t, g, "en", 0), Request{Types: Types()}) {
		if slices.ContainsFunc([]string{"plan-", "section-", "elevation-", "structure-"}, func(kind string) bool { return strings.HasPrefix(s.Name, kind) }) {
			notes[s.Name] = onPaper(s)
		}
	}
	if len(notes) != 10 { // two plans, two sections, four elevations, the ceiling and the roof
		t.Errorf("%d sheets, want 10", len(notes))
	}
	return notes
}

func draws(all []*Sheet, id string) bool {
	return slices.ContainsFunc(all, func(s *Sheet) bool {
		return slices.ContainsFunc(s.Drawing.Flat(), func(x Item) bool { return x.Look().ID == id })
	})
}

// A storey without a height is named, and everything else is drawn: also a rafter that belongs to it, which lies between
// points with heights of their own.
func TestARafterOfAStoreyWithoutAHeightStopsNoDrawing(t *testing.T) {
	h := withLoft(t)
	h.Edit("model/elements/structure.yaml", `line: ["p-rafters-south-1", "p-rafters-south-2"]`, `line: ["p-rafters-south-1", "p-rafters-south-2"]
    passes: ["s-loft"]`)
	h.Add(houses.Row{"kind": "distance", "from": "p-loft-1", "to": "p-loft-2", "value": 4000},
		houses.Row{"kind": "distance", "from": "p-loft-2", "to": "p-loft-3", "value": 3000})
	g := derived(h)
	if e := houses.By(t, g.Elements, func(e *geometry.Element) string { return e.ID }, "e-rafters-south"); e.Storey != "s-loft" {
		t.Fatalf("the rafters belong to %s", e.Storey)
	}
	for name, notes := range notedOn(t, g) {
		if !strings.Contains(notes, "Not drawn because the height is not known: Loft.") {
			t.Errorf("%s does not name the loft: %s", name, notes)
		}
	}
	if !draws(sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"structure"}, Scale: 50}), "e-rafters-south") {
		t.Error("the framing plan lacks the rafters")
	}
}

// What counts its height from a floor whose height nobody knows is left out and named, not drawn at a wrong height.
func TestWhatStandsOnAStoreyWithoutAHeightIsNamed(t *testing.T) {
	h := withLoft(t)
	for path, text := range map[string]string{
		"model/elements/loft.yaml": `points:
  - {id: "p-ladder-1", kind: "stair"}
  - {id: "p-ladder-2", kind: "stair"}
elements:
  - {id: "e-ladder", name: "Ladder", type: "core:stair", from: "s-upper", to: "s-loft", flights: [{line: ["p-ladder-1", "p-ladder-2"], risers: 12}]}
  - {id: "e-loft-bed", type: "core:bed", object: "bed", placement: {host: {room: "r-loft", edge: ["p-loft-1", "p-loft-2"]}, anchor: "p-loft-1"}}
  - {id: "e-chimney", type: "core:chimney", passes: ["s-ground", "s-upper", "s-loft"], placement: {host: {room: "r-living", edge: ["p-living-4", "p-living-1"]}, anchor: "p-living-1"}}
`,
		"model/systems/circuit-loft.yaml": `system: {id: "sys-loft", type: "elec:circuit", name: "Sockets loft", source: "n-so-study-1"}
points: []
nodes:
  - {id: "n-loft", type: "elec:socket", placement: {host: {room: "r-loft", edge: ["p-loft-1", "p-loft-2"]}, anchor: "p-loft-1"}, ports: [{id: "in", role: "in"}]}
segments:
  - {id: "g-loft", type: "elec:cable", from: "n-so-study-1/out", to: "n-loft/in", route: []}
`,
	} {
		if err := h.Write(t.Context(), path, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	for id, at := range map[string][]float64{"p-loft-1": {3000, 3000}, "p-loft-2": {7000, 3000}, "p-loft-3": {7000, 6000},
		"p-loft-4": {3000, 6000}, "p-ladder-1": {4000, 4500}, "p-ladder-2": {6500, 4500}} {
		h.Add(houses.Row{"kind": "coordinate", "at": id, "value": at})
	}
	for _, id := range []string{"e-loft-bed", "e-chimney", "n-loft"} {
		h.Add(houses.Row{"kind": "position", "target": id, "along": 1000, "height": 0, "depth": 0})
	}
	h.Add(houses.Row{"kind": "dimension", "target": "e-chimney", "param": "height", "value": 8500})
	g := derived(h)
	g.Found = []*geometry.Found{{ID: "found-9", Number: 9, Live: "unknown", Points: []*geometry.FoundPoint{
		{P: geometry.Point3{4000, 500, 300}, Storey: "s-ground", Room: "r-living", Joined: true},
		{P: geometry.Point3{4000, 3000, 300}, Storey: "s-loft", Room: "r-loft"}}}}
	for name, notes := range notedOn(t, g) {
		if !strings.Contains(notes, "Not drawn because the height is not known: Loft, Ladder, Sockets loft.") {
			t.Errorf("%s does not name what is missing: %s", name, notes)
		}
		if !strings.HasPrefix(name, "structure-") && !strings.Contains(notes, "Found 9 (Loft room).") {
			t.Errorf("%s does not warn of the found line: %s", name, notes)
		}
	}
	all := sheets(t, modelOf(t, g, "en", 0), Request{Types: Types(), Furniture: true})
	for _, id := range []string{"r-loft", "e-ladder", "e-loft-bed", "n-loft", "g-loft"} {
		if draws(all, id) {
			t.Errorf("%s is drawn, and nobody knows how high", id)
		}
	}
	if !draws(all, "e-chimney") {
		t.Error("the chimney stands on the ground floor and is missing")
	}
}
