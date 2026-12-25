package web

import (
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
		{"planned_crosses_line", "g-old", nil, "Cable to Wallbox crosses the line Kitchen. Look for it before you drill or dig.", "s-ground|1000|0"},
		{"planned_near_line", "g-old", &near, "Cable to Wallbox comes within 40 mm of the line Kitchen.", "s-ground|1000|0"},
		{"planned_may_meet", "g-old", nil, "Cable to Wallbox may meet the line Kitchen. One of the two leads to or past a storey whose height nobody knows. Look for it before you drill, or measure how high that storey lies.", "s-ground|1000|0"},
		{"planned_under_tree", "e-tree", nil, "Cable to Wallbox passes under the crown of a tree (Oak).", "|2000|500"},
		{"a_new_rule", "g-old", nil, "Cable to Wallbox: something is odd", "s-ground|1000|0"},
	} {
		f := check.Finding{Rule: c.rule, Objects: []string{"g-plan-1", c.other}, Value: c.value, Message: "something is odd"}
		got := finding("en", f, things, func(float64) string { return "40" })
		if got.Message != c.message || got.Show != c.show {
			t.Errorf("%s: %q %q", c.rule, got.Message, got.Show)
		}
	}
}
