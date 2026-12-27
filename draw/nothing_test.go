package draw

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// namesOf draws everything and gives the names of the sheets.
func namesOf(t *testing.T, g *geometry.Geometry) (names []string) {
	t.Helper()
	m := modelOf(t, g, "en", 0)
	for _, s := range sheets(t, m, Request{Types: Types()}) {
		names = append(names, s.Name)
	}
	if _, _, err := m.Previews(context.Background(), Types()...); err != nil {
		t.Error(err)
	}
	return names
}

// Nobody has said yet where anything is, neither the rooms nor the garden, but how high the ground lies is known.
func TestAPlotWithoutAnyPlaceStopsNoDrawing(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.DropLines("observations/plan.jsonl", `"kind": "coordinate"`)
	names := namesOf(t, derived(h))
	for _, name := range names {
		if name == "site" || strings.HasPrefix(name, "elevation") {
			t.Errorf("%s shows nothing", name)
		}
	}
	if !slices.Contains(names, "plan-ground") || !slices.Contains(names, "section-a") {
		t.Errorf("only %q", names)
	}
}

// bare is the example without its house.
func bare(t *testing.T) *geometry.Geometry {
	g := load(t, "detached-house")
	g.Rooms, g.Walls, g.Openings, g.Slabs, g.Roofs, g.Stairs, g.Elements, g.SlabOpenings, g.Systems, g.Solar = nil, nil, nil, nil, nil, nil, nil, nil, nil, nil
	for _, s := range g.Storeys {
		s.Outline, s.OutlineParts, s.Rooms = nil, nil, nil
	}
	return g
}

// The garden is measured before the house: its plan is there.
func TestTheGardenAloneHasASitePlan(t *testing.T) {
	if names := namesOf(t, bare(t)); !slices.Contains(names, "site") {
		t.Errorf("only %q", names)
	}
}

// Everything that is known lies below the ground. The elevations show the ground and how deep the floor lies.
func TestElevationsOfACellarAlone(t *testing.T) {
	g := load(t, "detached-house")
	high := 9000.0
	g.Building.Ground = &geometry.Quantity{Value: &high}
	g.Site, g.Openings = nil, nil
	all := sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"elevation"}, Scale: 100})
	if len(all) != 4 {
		t.Errorf("%d elevations", len(all))
	}
	for _, s := range all {
		if low, high := s.Drawing.bounds(); !fits(low, high, 100) || len(s.Drawing.Items) == 0 {
			t.Errorf("%s: from %v to %v", s.Name, low, high)
		}
	}
}

// A pattern between bounds that are not numbers, or beyond every sheet of paper, has no lines.
func TestHatchesOnlyWherePaperCanBe(t *testing.T) {
	inf, nan := math.Inf(1), math.NaN()
	for _, r := range []ring{
		rectangle(-inf, -100, inf, 0), rectangle(inf, -100, -inf, 0), rectangle(0, nan, 100, nan), rectangle(nan, nan, nan, nan),
		rectangle(1e300, 0, 1.1e300, 100), rectangle(1e19, 1e19, 1e19+1e5, 1e19+1e5), rectangle(0, 0, 1e12, 1e12),
	} {
		for name := range patterns {
			if lines := hatchLines([]area{{r}}, name, 50); len(lines) > 0 {
				t.Errorf("%v: %d lines", r, len(lines))
			}
		}
		if lines := zigzag(r, p2{1, 0}, []area{{r}}, 50); len(lines) > 0 {
			t.Errorf("%v: %d lines of insulation", r, len(lines))
		}
	}
	if len(hatchLines([]area{{rectangle(0, 0, 20_000, 200)}}, "earth", 50)) == 0 {
		t.Error("a usual one is gone")
	}
}
