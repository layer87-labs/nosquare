package survey

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
)

// floorsOf is what the page shows, by storey and line.
func floorsOf(b *building.Building, r *geometry.Result) map[string]map[string]FloorLine {
	result := map[string]map[string]FloorLine{}
	for _, f := range floors(b, r.Geometry, "en", func(id, _ string) string { return id }) {
		result[f.ID] = map[string]FloorLine{}
		for _, l := range f.Lines {
			result[f.ID][l.ID] = l
		}
	}
	return result
}

// How high a line runs above a floor nobody has measured is not known, and the page does not say a number. The line stays
// on the floor where it is.
func TestLinesOnAStoreyWithoutAHeightHaveNoHeight(t *testing.T) {
	for _, x := range []struct{ house, storey, within string }{
		{"detached-house", "s-upper", "g-circuit-bedrooms-2"}, {"terraced-house", "s-attic", "g-circuit-attic-2"}, {"terraced-house", "s-upper", "g-circuit-upper-2"},
	} {
		t.Run(x.house+" "+x.storey, func(t *testing.T) {
			known, unknown := floorsOf(houses.Example(t, x.house).Derive()), floorsOf(houses.WithoutHeight(t, x.house, x.storey).Derive())
			if len(known[x.storey]) == 0 || unknown[x.storey][x.within].ID == "" {
				t.Fatalf("%d lines on %s, %s: %+v", len(known[x.storey]), x.storey, x.within, unknown[x.storey][x.within])
			}
			for storey, lines := range known {
				for id, was := range lines {
					is, there := unknown[storey][id]
					if _, up := unknown[x.storey][id]; !there && up { // a drain in the floor of its room
						continue
					}
					if !there {
						t.Errorf("%s is missing on %q", id, storey)
						continue
					}
					if len(is.Points) != len(was.Points) {
						t.Errorf("%s has %d points on %q, want %d", id, len(is.Points), storey, len(was.Points))
						continue
					}
					for i, p := range is.Points {
						if storey == x.storey && p.Height != nil {
							t.Errorf("%s runs %.0f mm above a floor of unknown height", id, *p.Height)
						}
						if h := p.Height; storey != x.storey && h != nil && (was.Points[i].Height == nil || math.Abs(*h-*was.Points[i].Height) > 2) {
							t.Errorf("%s runs %.0f mm above %s", id, *h, storey)
						}
					}
				}
			}
			if lines := unknown["s-ground"]; lines[x.within].ID != "" {
				t.Errorf("%s runs on the ground floor", x.within)
			}
		})
	}
}

func TestAPlannedLineOnAStoreyWithoutAHeight(t *testing.T) {
	h := houses.WithoutHeight(t, "terraced-house", "s-attic")
	names, err := h.List(t.Context(), ".")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, name := range names {
		files[name] = []byte(h.Text(name))
	}
	b, r := h.Derive()
	out, done, err := planning.Apply(b, r.Geometry, files, planning.Request{Line: &planning.Line{Type: "elec:cable",
		From: planning.End{Node: "n-so-attic-1"}, To: planning.End{Node: "n-so-attic-3"}}}, "2026-12-24")
	if err != nil {
		t.Fatal(err)
	}
	if b, err = building.Load(t.Context(), storage.NewMemory(out), building.Limits{}); err != nil {
		t.Fatal(err)
	}
	if r, err = geometry.Derive(t.Context(), b, geometry.Options{}); err != nil {
		t.Fatal(err)
	}
	houses.Sound(t, r)
	var on []string
	for storey, lines := range floorsOf(b, r) {
		if l, there := lines[done.Created[0]]; there {
			on = append(on, storey)
			if slices.ContainsFunc(l.Points, func(p FloorPoint) bool { return p.Height != nil }) {
				t.Errorf("heights nobody knows: %+v", l.Points)
			}
		}
	}
	if !slices.Equal(on, []string{"s-attic"}) {
		t.Errorf("the planned cable runs on %v", on)
	}
}

// A mark for the direction of writing in a name would show "4 panels instead of 12" the other way round.
func TestCostsKeepTheirDirection(t *testing.T) {
	losses := []planning.Loss{{ID: "e-a", Name: "\u202ea", Before: 12, After: 4}, {ID: "e-b", Name: "b\u2067", Before: 3, TooMany: true}}
	err := costs(losses, []planning.Field{{ID: "e-a", Name: "\u202eRow\u2066", Where: "faces south"}}, "en")
	if got := err.Error(); strings.ContainsAny(got, "\u202e\u2066\u2067") || !strings.Contains(got, "Row · faces south: 4 panels instead of 12") || !strings.Contains(got, "b: no panels any more, 3 before") {
		t.Errorf("%q", got)
	}
}
