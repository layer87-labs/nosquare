package web

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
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
		var place *check.Place
		if c.other == "g-old" {
			place = &check.Place{Storey: "s-ground", At: geometry.Point3{1000, 0, 300}, High: true}
		}
		got := finding("en", f, things, place, func(float64) string { return "40" })
		if got.Message != c.message || got.Show != c.show {
			t.Errorf("%s: %q %q", c.rule, got.Message, got.Show)
		}
	}
}

// Threat: one line is lost where several meet at one place, or two places are shown as one and somebody looks at the
// first and drills into the second.
func TestSeveralLinesAtOnePlaceAreOneEntry(t *testing.T) {
	things := map[string]survey.Thing{
		"g-plan-1": {Kind: "planned", Rooms: "Cable", To: "Wallbox", Floor: "s-ground", At: [][2]float64{{0, 0}, {9000, 0}}},
		"g-plan-2": {Kind: "planned", Rooms: "Pipe", Floor: "s-ground", At: [][2]float64{{0, 100}, {9000, 100}}},
		"o-door":   {Kind: "door", Name: "Hall", Floor: "s-ground", At: [][2]float64{{1000, 0}}},
	}
	var list []check.Finding
	var places []*check.Place
	meets := func(rule, line, other string, mm float64, storey string, at geometry.Point3, high bool) {
		f := check.Finding{Rule: rule, Objects: []string{line, other}, Message: "odd"}
		if mm > 0 {
			f.Value = &mm
		}
		list, places = append(list, f), append(places, &check.Place{Storey: storey, At: at, High: high})
	}
	line := func(id, name, floor string) {
		things[id] = survey.Thing{Kind: "line", Name: name, Rooms: "Pipe", Floor: floor}
	}
	const crosses, near, may = "planned_crosses_line", "planned_near_line", "planned_may_meet"
	line("g-a", "Kitchen", "s-ground")
	line("g-b", "", "s-ground")
	line("g-c", "", "s-ground")
	line("g-d", "Bath", "s-ground")
	line("g-e", "Bath", "s-ground")
	line("g-chain", "Chain", "s-ground")
	line("g-low", "Water low", "s-ground")
	line("g-high", "Gas high", "s-upper")
	line("g-attic", "Attic one", "s-attic")
	line("g-attic-2", "Attic two", "s-attic")
	line("g-loose", "Upper", "s-upper")
	meets(crosses, "g-plan-1", "g-a", 0, "s-ground", geometry.Point3{1000, 0, 300}, true)
	meets(crosses, "g-plan-1", "g-b", 0, "s-ground", geometry.Point3{1100, 0, 300}, true)
	meets(crosses, "g-plan-2", "g-a", 0, "s-ground", geometry.Point3{1000, 0, 300}, true)
	meets(crosses, "g-plan-1", "g-c", 0, "s-ground", geometry.Point3{1200, 0, 300}, true)
	meets(near, "g-plan-1", "g-d", 60, "s-ground", geometry.Point3{1200, 0, 400}, true)
	meets(near, "g-plan-1", "g-e", 40, "s-ground", geometry.Point3{1200, 0, 400}, true)
	meets(crosses, "g-plan-1", "g-chain", 0, "s-ground", geometry.Point3{1400, 0, 300}, true) // near to some of them only
	list, places = append(list, check.Finding{Rule: "planned_at_opening", Objects: []string{"g-plan-1", "o-door"}}), append(places, nil)
	// one that goes up: the same place in the plan, two storeys apart, or only in height
	meets(crosses, "g-plan-2", "g-low", 0, "s-ground", geometry.Point3{5000, 0, 200}, true)
	meets(crosses, "g-plan-2", "g-high", 0, "s-upper", geometry.Point3{5000, 0, 5000}, true)
	meets(crosses, "g-plan-2", "g-d", 0, "s-ground", geometry.Point3{5000, 0, 2300}, true)
	// where nobody knows the height only lines of one storey are one place
	meets(may, "g-plan-2", "g-attic", 0, "", geometry.Point3{5000, 0, 200}, false)
	meets(may, "g-plan-2", "g-loose", 0, "", geometry.Point3{5000, 0, 200}, false)
	meets(may, "g-plan-2", "g-attic-2", 0, "", geometry.Point3{5000, 0, 9000}, false)
	got := findings("en", list, things, places, func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) })
	const look, unknown = " Look for it before you drill or dig.", ". One of the two leads to or past a storey whose height nobody knows. Look for it before you drill, or measure how high that storey lies."
	const row = ": nobody knows how high one of their storeys lies. Look for it before you drill, or measure how high that storey lies"
	want := []string{
		"Cable to Wallbox: 5 lines at one place. Look for them before you drill or dig. | touches or crosses the line Kitchen | 2 × touches or crosses a line (Pipe) | 2 × comes close to the line Bath: 40, 60 mm @ s-ground|1000|0",
		"Pipe touches or crosses the line Kitchen." + look + " @ s-ground|1000|0",
		"Cable to Wallbox touches or crosses the line Chain." + look + " @ s-ground|1400|0",
		"Cable to Wallbox runs through the door Hall. @ s-ground|1000|0",
		"Pipe touches or crosses the line Water low." + look + " @ s-ground|5000|0",
		"Pipe touches or crosses the line Gas high." + look + " @ s-upper|5000|0",
		"Pipe touches or crosses the line Bath." + look + " @ s-ground|5000|0",
		"Pipe: 2 lines at one place. Look for them before you drill or dig. | may meet the line Attic one" + row + " | may meet the line Attic two" + row + " @ s-ground|5000|0",
		"Pipe may meet the line Upper" + unknown + " @ s-ground|5000|0",
	}
	var texts []string
	for _, x := range got {
		texts = append(texts, strings.Join(append([]string{x.Message}, x.Several...), " | ")+" @ "+x.Show)
	}
	if !slices.Equal(texts, want) {
		t.Errorf("got\n%s", strings.Join(texts, "\n"))
	}
}
