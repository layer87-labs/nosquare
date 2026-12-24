package draw

import (
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
)

func TestFoundLineInPlan(t *testing.T) {
	g := load(t, "detached-house")
	storey, zero := g.Storeys[0], 0.0
	g.Found = []*geometry.Found{{
		ID: "found-1", Number: 1, Kind: "cable", Look: "NYM", Live: "dead", By: "a neighbour", OpenStart: true, OpenEnd: true,
		Points: []*geometry.FoundPoint{
			{P: geometry.Point3{1000, 1000, zero + 300}, HeightKnown: true, Storey: storey.ID},
			{P: geometry.Point3{3000, 1000, zero}, Storey: storey.ID},
		},
	}}
	var label string
	for _, x := range sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"plan"}, Storey: storey.ID, Scale: 50})[0].Drawing.Flat() {
		if text, ok := x.(Text); ok && strings.HasPrefix(text.Value, "Found ") {
			label = text.Value
		}
	}
	want := "Found 1 · NYM · h 0.30 / ? m · said to be dead (a neighbour) · goes on, unknown"
	if label != want {
		t.Errorf("label %q, want %q", label, want)
	}
}

// notesOf are the texts of the title block as one line, because long notes are wrapped.
func notesOf(t *testing.T, g *geometry.Geometry, r Request) string {
	t.Helper()
	var all []string
	for _, x := range sheets(t, modelOf(t, g, "en", 0), r)[0].Paper.Flat() {
		if text, ok := x.(Text); ok {
			all = append(all, text.Value)
		}
	}
	return strings.Join(all, " ")
}

// What a drawing cannot show is named on it: a line behind the plaster that is missing silently is the worst case.
func TestWhatIsMissingIsNamed(t *testing.T) {
	g := load(t, "detached-house")
	g.FoundUnplaced = []geometry.FoundUnplaced{{ID: "found-7", Number: 7, Storey: g.Storeys[0].ID, Room: "r-kitchen", RoomName: "Kitchen"}}
	attic := "Attic"
	g.Storeys = append(g.Storeys, &geometry.Storey{ID: "s-attic", Named: building.Named{Name: &attic}})
	up := *g.Stairs[0]
	ladder := "Ladder"
	up.ID, up.To, up.Name, up.Names, up.Rise = "st-attic", "s-attic", &ladder, nil, geometry.Quantity{}
	g.Stairs = append(g.Stairs, &up)
	lines, height := "whose place has not been measured yet: Found 7 (Kitchen).", "Not drawn because the height is not known: Attic, Ladder."
	for kind, want := range map[string][]string{"plan": {lines, height}, "section": {height}, "elevation": {height}} {
		notes := notesOf(t, g, Request{Types: []string{kind}, Scale: 50})
		for _, w := range want {
			if !strings.Contains(notes, w) {
				t.Errorf("%s lacks %q: %s", kind, w, notes)
			}
		}
	}
}
