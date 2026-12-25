package draw

import (
	"math"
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
	t.Parallel()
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
	t.Parallel()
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
		if !strings.Contains(notes, "Not drawn because the height is not known: Loft, Ladder.") {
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

func noteOf(t *testing.T, all []*Sheet, name string) string {
	t.Helper()
	return onPaper(houses.By(t, all, func(s *Sheet) string { return s.Name }, name))
}

// Lines that a plan cannot show are counted and named beside it, in words that do not read as if a storey were missing.
func TestLinesToAStoreyWithoutAHeightAreNamed(t *testing.T) {
	t.Parallel()
	g := derived(houses.WithoutHeight(t, "terraced-house", "s-attic"))
	request := Request{Types: []string{"systems", "room"}}
	english, german := sheets(t, modelOf(t, g, "en", 0), request), sheets(t, modelOf(t, g, "de", 0), request)
	for _, x := range []struct {
		all        []*Sheet
		name, want string
	}{
		{english, "services-power-upper", "Lines missing here because a height is not known: Attic (3 of 3), Upper floor (4 of 15)."},
		{english, "services-power-upper", "The lengths do not count these lines inside the house."},
		{english, "room-corridor", "Lines missing here because a height is not known: Attic (1 of 3), Data network (2 of 5)."},
		{german, "services-power-upper", "Hier fehlen Leitungen, weil eine Höhe nicht bekannt ist: Dachboden (3 von 3), Obergeschoss (4 von 15)."},
		{german, "services-power-upper", "Ihre Länge im Haus ist nicht mitgezählt."},
		{german, "room-corridor", "Hier fehlen Leitungen, weil eine Höhe nicht bekannt ist: Dachboden (1 von 3), "},
	} {
		if notes := noteOf(t, x.all, x.name); !strings.Contains(notes, x.want) {
			t.Errorf("%s lacks %q: %s", x.name, x.want, notes)
		}
	}
	for _, name := range []string{"services-water-upper", "room-parlour"} { // all of its lines are there
		if strings.Contains(noteOf(t, english, name), "Lines missing") {
			t.Errorf("%s misses lines that do not lead to the attic", name)
		}
	}
	for _, s := range english {
		if strings.Contains(onPaper(s), "not known: Attic, Stair, upper floor to attic, ") {
			t.Errorf("%s names a system like a storey that is missing", s.Name)
		}
	}
}

// The lengths in the legend are those of the lines that are drawn.
func TestLengthsWithoutUnknownHeights(t *testing.T) {
	g := derived(houses.WithoutHeight(t, "terraced-house", "s-attic"))
	m := modelOf(t, g, "en", 0)
	for _, s := range m.systems {
		drawn := 0.0
		for _, x := range s.Segments {
			drawn += x.Length
			if slices.Contains(x.Storeys, "s-attic") {
				t.Errorf("%s leads to the attic and is drawn", x.ID)
			}
		}
		if math.Abs(drawn-s.Length) > 1 {
			t.Errorf("%s is %.0f long, and %.0f of it are drawn", s.ID, s.Length, drawn)
		}
	}
}

// What a line to such a storey has in the garden is still there for somebody who digs.
func TestTheOutdoorPartOfALineStays(t *testing.T) {
	h := houses.WithoutHeight(t, "detached-house", "s-upper")
	if err := h.Write(t.Context(), "model/systems/pond.yaml", []byte(`system: {id: "sys-pond", type: "elec:circuit", name: "Pond", source: "n-pond-up"}
points: []
nodes:
  - {id: "n-pond-up", type: "elec:socket", placement: {host: {room: "r-bath", edge: ["p-bath-1", "p-bath-2"]}, anchor: "p-bath-1"}, ports: [{id: "out", role: "out"}]}
  - {id: "n-pond-1", type: "elec:socket", placement: {host: {point: "p-gate-drive"}}, ports: [{id: "in", role: "in"}, {id: "out", role: "out"}]}
  - {id: "n-pond-2", type: "elec:socket", placement: {host: {point: "p-garage-in"}}, ports: [{id: "in", role: "in"}]}
segments:
  - {id: "g-pond-1", type: "elec:cable", from: "n-pond-up/out", to: "n-pond-1/in", route: []}
  - {id: "g-pond-2", type: "elec:cable", from: "n-pond-1/out", to: "n-pond-2/in", route: []}
`)); err != nil {
		t.Fatal(err)
	}
	h.Add(houses.Row{"kind": "position", "target": "n-pond-up", "along": 500, "height": 300, "depth": 0})
	m := modelOf(t, derived(h), "en", 0)
	s := houses.By(t, m.systems, func(s *geometry.System) string { return s.ID }, "sys-pond")
	x := houses.By(t, s.Segments, func(s *geometry.Segment) string { return s.ID }, "g-pond-1")
	house := m.kit.Offset(m.house(), -1)
	for _, p := range x.Polyline {
		if house.Distance(p.Plan()) == 0 {
			t.Errorf("%v lies in the house, and nobody knows how high", p)
		}
	}
	if len(x.Polyline) < 2 || x.Length <= 0 || !draws(sheets(t, m, Request{Types: []string{"outdoor"}}), "g-pond-1") {
		t.Errorf("the outdoor plan lacks the cable: %v, %.0f mm", x.Polyline, x.Length)
	}
}

func TestALintelUpstairsIsNotDrawnBelow(t *testing.T) {
	t.Parallel()
	h := houses.WithoutHeight(t, "detached-house", "s-upper")
	h.Edit("model/elements/structure.yaml", "elements:\n", `elements:
  - {id: "e-lintel-bath", type: "core:lintel", over: "op-bath-east"}
`)
	all := sheets(t, modelOf(t, derived(h), "en", 0), Request{Types: Types()})
	if draws(all, "e-lintel-bath") {
		t.Error("the lintel is drawn, and nobody knows how high")
	}
	for _, s := range all { // the window in the roof is part of the views, not of the floor below
		if strings.HasPrefix(s.Name, "plan-") || strings.HasPrefix(s.Name, "room-") {
			if draws([]*Sheet{s}, "e-window-landing") {
				t.Errorf("%s shows the window in the roof", s.Name)
			}
		}
	}
	if !draws(all, "e-window-landing") {
		t.Error("no view shows the window in the roof")
	}
}
