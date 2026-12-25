package web

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

func TestAFindingSaysWhatMeetsAndWhere(t *testing.T) {
	things := map[string]survey.Thing{
		"g-plan-1": {Kind: "planned", Rooms: "Cable", To: "Wallbox", Floor: "s-ground", At: [][2]float64{{0, 0}, {4000, 0}}},
		"g-old":    {Kind: "line", Name: "Kitchen", Floor: "s-ground", At: [][2]float64{{1000, -1000}, {1000, 1000}}},
		"e-tree":   {Kind: "tree", Name: "Oak", At: [][2]float64{{2000, 500}}},
	}
	near := 40.0
	for _, c := range []struct {
		rule, other   string
		value         *float64
		message, show string
	}{
		{"planned_crosses_line", "g-old", nil, "Cable to Wallbox touches or crosses the line Kitchen. Look for it before you drill or dig.", "s-ground|1000|0"},
		{"planned_near_line", "g-old", &near, "Cable to Wallbox comes within 40 mm of the line Kitchen.", "s-ground|1000|0"},
		{"planned_may_meet", "g-old", nil, "Cable to Wallbox may meet the line Kitchen. One of the two leads to or past a storey whose height nobody knows. Look for it before you drill, or measure how high that storey lies.", "s-ground|1000|0"},
		{"planned_under_tree", "e-tree", nil, "Cable to Wallbox passes under the crown of a tree (Oak).", "|2000|500"},
		{"a_new_rule", "g-old", nil, "Cable to Wallbox: something is odd", "s-ground|1000|0"},
	} {
		f := check.Finding{Rule: c.rule, Objects: []string{"g-plan-1", c.other}, Value: c.value, Message: "something is odd"}
		got, _ := finding("en", f, things, func(float64) string { return "40" })
		if got.Message != c.message || got.Show != c.show {
			t.Errorf("%s: %q %q", c.rule, got.Message, got.Show)
		}
	}
}

// Threat: one line is lost where several meet at one place, or two places are shown as one.
func TestSeveralLinesAtOnePlaceAreOneEntry(t *testing.T) {
	across := func(x float64) [][2]float64 { return [][2]float64{{x, -1000}, {x, 1000}} }
	things := map[string]survey.Thing{
		"g-plan-1": {Kind: "planned", Rooms: "Cable", To: "Wallbox", Floor: "s-ground", At: [][2]float64{{0, 0}, {9000, 0}}},
		"g-plan-2": {Kind: "planned", Rooms: "Pipe", Floor: "s-ground", At: [][2]float64{{0, 100}, {9000, 100}}},
		"g-a":      {Kind: "line", Name: "Kitchen", Floor: "s-ground", At: across(1000)},
		"g-b":      {Kind: "line", Rooms: "Pipe", Floor: "s-ground", At: across(1200)},
		"g-c":      {Kind: "line", Rooms: "Pipe", Floor: "s-ground", At: across(1300)},
		"g-d":      {Kind: "line", Name: "Bath", Floor: "s-ground", At: across(1900)},
		"g-e":      {Kind: "line", Name: "Bath", Floor: "s-ground", At: across(1900)},
		"g-far":    {Kind: "line", Name: "Hall", Floor: "s-ground", At: across(6000)},
		"g-lost":   {Kind: "line", Name: "Lost"},
		"g-lost-2": {Kind: "line", Name: "Lost too"},
		"o-door":   {Kind: "door", Name: "Hall", Floor: "s-ground", At: [][2]float64{{1000, 0}}},
	}
	value, further := 40.0, 60.0
	meets := func(rule, line, other string, value *float64) check.Finding {
		return check.Finding{Rule: rule, Objects: []string{line, other}, Value: value, Message: "odd"}
	}
	got := findings("en", []check.Finding{
		meets("planned_crosses_line", "g-plan-1", "g-a", nil),
		meets("planned_crosses_line", "g-plan-1", "g-b", nil),
		meets("planned_crosses_line", "g-plan-2", "g-a", nil),
		meets("planned_crosses_line", "g-plan-1", "g-far", nil),
		meets("planned_crosses_line", "g-plan-1", "g-lost", nil),
		meets("planned_crosses_line", "g-plan-1", "g-lost-2", nil),
		meets("planned_crosses_line", "g-plan-1", "g-c", nil),
		meets("planned_near_line", "g-plan-1", "g-d", &further),
		meets("planned_near_line", "g-plan-1", "g-e", &value),
		meets("planned_at_opening", "g-plan-1", "o-door", nil),
	}, things, func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) })
	want := []string{
		"Cable to Wallbox: 5 lines at one place. Look for them before you drill or dig. | touches or crosses the line Kitchen | 2 × touches or crosses a line (Pipe) | 2 × comes close to the line Bath: 40, 60 mm",
		"Pipe touches or crosses the line Kitchen. Look for it before you drill or dig.",
		"Cable to Wallbox touches or crosses the line Hall. Look for it before you drill or dig.",
		"Cable to Wallbox touches or crosses the line Lost. Look for it before you drill or dig.",
		"Cable to Wallbox touches or crosses the line Lost too. Look for it before you drill or dig.",
		"Cable to Wallbox runs through the door Hall.",
	}
	var texts []string
	for _, x := range got {
		texts = append(texts, strings.Join(append([]string{x.Message}, x.Several...), " | "))
	}
	if !slices.Equal(texts, want) {
		t.Errorf("got\n%s", strings.Join(texts, "\n"))
	}
	if len(got) > 0 && got[0].Show != "s-ground|1000|0" {
		t.Errorf("shown at %q", got[0].Show)
	}
}
