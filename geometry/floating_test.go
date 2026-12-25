package geometry_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// upstairs is what the storey without a height has in the example it is taken from.
var upstairs = []struct{ house, storey string }{
	{"detached-house", "s-upper"}, {"terraced-house", "s-upper"}, {"terraced-house", "s-attic"}, {"office", "s-level-1"}, {"office", "s-level-2"},
}

func derivedWithout(t *testing.T, house, storey string) (known, g *geometry.Geometry) {
	t.Helper()
	_, before := houses.Example(t, house).Derive()
	h := houses.WithoutHeight(t, house, storey)
	if house == "office" && storey == "s-level-1" {
		h.DropLines("observations/plan.jsonl", `"from": "s-level-1", "to": "s-level-2"`)
		h.Add(houses.Row{"kind": "level_transfer", "from": "s-level-0", "to": "s-level-2", "value": 7600})
	}
	_, r := h.Derive()
	if v := houses.By(t, r.Geometry.Storeys, func(s *geometry.Storey) string { return s.ID }, storey).Elevation.Value; v != nil {
		t.Fatalf("%s lies at %g", storey, *v)
	}
	return before.Geometry, r.Geometry
}

// What is in a room of a storey belongs to that storey, whether or not somebody has measured how high it lies.
func TestLinesBelongToTheStoreyOfTheirRooms(t *testing.T) {
	t.Parallel()
	for _, x := range upstairs {
		t.Run(x.house+" "+x.storey, func(t *testing.T) {
			known, g := derivedWithout(t, x.house, x.storey)
			at, there, floating := map[string][]string{}, map[string]bool{}, g.Floating()
			for _, s := range g.Systems {
				for _, l := range s.Segments {
					at[l.ID], there[l.ID] = l.Storeys, slices.Contains(floating.Along(l), x.storey)
				}
			}
			seen := 0
			for _, s := range known.Systems {
				for _, l := range s.Segments {
					within := slices.Equal(l.Storeys, []string{x.storey})
					if within {
						seen++
					}
					if within && !slices.Equal(at[l.ID], l.Storeys) {
						t.Errorf("%s belongs to %v, want %v", l.ID, at[l.ID], l.Storeys)
					}
					// a drain under the floor of a room there may count to it
					if !slices.Contains(l.Storeys, x.storey) && !there[l.ID] && !slices.Equal(at[l.ID], l.Storeys) {
						t.Errorf("%s belongs to %v, want %v", l.ID, at[l.ID], l.Storeys)
					}
				}
			}
			if seen == 0 {
				t.Error("no line runs within the storey")
			}
		})
	}
}

// How long a line is on the way to a floor of unknown height is not known, and the total does not pretend it is.
func TestALineToAStoreyWithoutAHeightCountsOnlyWhatIsKnown(t *testing.T) {
	known, g := derivedWithout(t, "terraced-house", "s-attic")
	line := func(g *geometry.Geometry, id string) *geometry.Segment {
		return houses.By(t, houses.By(t, g.Systems, func(s *geometry.System) string { return s.ID }, "sys-circuit-attic").Segments,
			func(s *geometry.Segment) string { return s.ID }, id)
	}
	up, within := line(g, "g-circuit-attic-1"), line(g, "g-circuit-attic-2")
	if was := line(known, up.ID).Length; up.Determined || up.Length >= was || up.Length < 1000 {
		t.Errorf("the line up is %.0f long and determined: %v; with the height known it is %.0f", up.Length, up.Determined, was)
	}
	if was := line(known, within.ID).Length; !within.Determined || math.Abs(within.Length-was) > 1 {
		t.Errorf("a line on the attic floor is %.0f long, want %.0f", within.Length, was)
	}
}

// The ceiling of a storey of unknown height is not measured from the floor above it.
func TestASlabOverAStoreyWithoutAHeightIsAssumed(t *testing.T) {
	_, g := derivedWithout(t, "terraced-house", "s-upper")
	seen := 0
	for _, s := range g.Slabs {
		if s.Storey != "s-attic" {
			continue
		}
		for _, x := range s.Solids {
			if x.Role != "body" {
				continue
			}
			seen++
			low, high := math.Inf(1), math.Inf(-1)
			for i := range x.Bottom {
				low, high = min(low, x.Bottom[i][2]), max(high, x.Top[i][2])
			}
			if high-low > 500 || s.Provenance == "survey" {
				t.Errorf("%s is %.0f thick and called %s", s.ID, high-low, s.Provenance)
			}
		}
	}
	if seen == 0 {
		t.Error("the attic has no slab")
	}
}

func TestALintelBelongsToTheStoreyOfItsOpening(t *testing.T) {
	h := houses.WithoutHeight(t, "detached-house", "s-upper")
	h.Edit("model/elements/structure.yaml", "elements:\n", `elements:
  - {id: "e-lintel-bath", type: "core:lintel", over: "op-bath-east"}
`)
	_, r := h.Derive()
	e := houses.By(t, r.Geometry.Elements, func(e *geometry.Element) string { return e.ID }, "e-lintel-bath")
	if e.Storey != "s-upper" || !slices.Equal(e.Storeys, []string{"s-upper"}) {
		t.Errorf("the lintel belongs to %s and %v", e.Storey, e.Storeys)
	}
}

// Windows in the roof, rafters, gutters and solar panels have heights of their own. They stay where they are and belong to
// the storey under the roof.
func TestWhatIsOnTheRoofOfAStoreyWithoutAHeightStays(t *testing.T) {
	known, g := derivedWithout(t, "detached-house", "s-upper")
	of := func(e *geometry.Element) string { return e.ID }
	for _, id := range []string{"e-window-landing", "e-rafters-south"} {
		was, is := houses.By(t, known.Elements, of, id), houses.By(t, g.Elements, of, id)
		if is.Storey != was.Storey || !slices.Equal(is.Storeys, was.Storeys) || (is.Room == nil) != (was.Room == nil) || is.Room != nil && *is.Room != *was.Room {
			t.Errorf("%s belongs to %s %v and room %v, want %s %v %v", id, is.Storey, is.Storeys, is.Room, was.Storey, was.Storeys, was.Room)
		}
		if len(is.Solids) != len(was.Solids) || len(is.Solids) == 0 {
			t.Errorf("%s has %d solids, want %d", id, len(is.Solids), len(was.Solids))
			continue
		}
		for i := range is.Solids {
			for k, p := range is.Solids[i].Bottom {
				near(t, id+" keeps its height", p[2], was.Solids[i].Bottom[k][2], 1)
			}
		}
	}
	rain := func(g *geometry.Geometry) *geometry.System {
		return houses.By(t, g.Systems, func(s *geometry.System) string { return s.ID }, "sys-rain-water")
	}
	for i, l := range rain(g).Segments {
		if want := rain(known).Segments[i]; !slices.Equal(l.Storeys, want.Storeys) || math.Abs(l.Length-want.Length) > 1 {
			t.Errorf("%s belongs to %v and is %.0f long, want %v and %.0f", l.ID, l.Storeys, l.Length, want.Storeys, want.Length)
		}
	}
}

// Solar panels lie on the roof as before. A window whose height was measured from the unknown floor is not said to miss
// the roof: nobody knows.
func TestPanelsOverAStoreyWithoutAHeight(t *testing.T) {
	_, before := houses.Example(t, "detached-house").Derive()
	_, r := houses.WithoutHeight(t, "detached-house", "s-upper").Derive()
	if len(r.Geometry.Solar) != 1 || len(r.Geometry.Solar[0].Panels) == 0 {
		t.Fatalf("%d fields of panels", len(r.Geometry.Solar))
	}
	was, is := before.Geometry.Solar[0].Panels[0].Solid, r.Geometry.Solar[0].Panels[0].Solid
	if !slices.Equal(is.Bottom, was.Bottom) || !slices.Equal(is.Top, was.Top) {
		t.Errorf("the first panel lies at %v, want %v", is.Bottom, was.Bottom)
	}
	rules := map[string]string{}
	for _, s := range r.Report.Skipped {
		rules[s.ID] = s.Rule
	}
	if rules["e-window-child-1"] != "undetermined" || rules["e-window-bath"] != "undetermined" {
		t.Errorf("the windows are skipped as %v", rules)
	}
}

func TestFloating(t *testing.T) {
	known, g := derivedWithout(t, "detached-house", "s-upper")
	if f := known.Floating(); f.Storey("s-upper") || f.Of("r-bath") != "" {
		t.Error("something floats in a building of which all heights are known")
	}
	f := g.Floating()
	for id, want := range map[string]string{"r-bath": "s-upper", "op-bath-east": "s-upper", "r-hall": "", "e-window-landing": "", "e-rafters-south": "",
		"n-gutter-south-end": "", "n-cistern": ""} {
		if got := f.Of(id); got != want {
			t.Errorf("%s counts from %q, want %q", id, got, want)
		}
	}
}

// How far a window reaches into the wall above is not known when one of the two storeys has no height.
func TestAWindowOverTwoStoreysLeavesTheWallAboveClosed(t *testing.T) {
	const window, above = "op-stair-window", "w-landing-out-1"
	hole := func(x *geometry.Wall) bool {
		return slices.Contains(x.Openings, window) || slices.ContainsFunc(x.Solids, func(s geometry.Solid) bool { return s.Role == "below_opening" || s.Role == "above_opening" })
	}
	said := func(r *geometry.Result) (n int) {
		for _, s := range r.Report.Skipped {
			if s.Rule == "opening_goes_on" && s.ID == window && slices.Equal(s.Objects, []string{window, above}) {
				n++
			}
		}
		return n
	}
	wall := func(r *geometry.Result) *geometry.Wall {
		return houses.By(t, r.Geometry.Walls, func(x *geometry.Wall) string { return x.ID }, above)
	}
	opening := func(r *geometry.Result) *geometry.Opening {
		return houses.By(t, r.Geometry.Openings, func(x *geometry.Opening) string { return x.ID }, window)
	}
	_, known := houses.Example(t, "detached-house").Derive()
	if !hole(wall(known)) || said(known) != 0 || !slices.Equal(opening(known).Storeys, []string{"s-ground", "s-upper"}) {
		t.Errorf("with all heights: %+v, said %d times", opening(known).Storeys, said(known))
	}
	for _, storey := range []string{"s-ground", "s-upper"} {
		h := houses.WithoutHeight(t, "detached-house", "s-upper")
		if storey == "s-ground" { // heights count from upstairs instead
			h.Edit("model/building.yaml", `storey: "s-ground"}`, `storey: "s-upper"}`)
		}
		b, r := h.Derive()
		if v := houses.By(t, r.Geometry.Storeys, func(s *geometry.Storey) string { return s.ID }, storey).Elevation.Value; v != nil {
			t.Fatalf("%s lies at %g", storey, *v)
		}
		if hole(wall(r)) || said(r) != 1 || len(opening(r).Storeys) != 0 || opening(r).Wall != "w-hall-out-1" {
			t.Errorf("without the height of %s: hole %v, said %d times, %+v", storey, hole(wall(r)), said(r), opening(r).Storeys)
		}
		findings, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil || !slices.ContainsFunc(findings, func(f check.Finding) bool {
			return f.Rule == "opening_goes_on" && strings.Contains(f.Message, "nobody knows how far")
		}) {
			t.Errorf("check does not say it: %v", err)
		}
		if slices.ContainsFunc(findings, func(f check.Finding) bool {
			return f.Rule == "opening_above_ceiling" && slices.Contains(f.Objects, window)
		}) {
			t.Error("check says that nobody has said where it goes on")
		}
	}
}
