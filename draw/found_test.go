package draw

import (
	"strings"
	"testing"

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
