package web_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// The heading of a refusal says what kind of mistake it is; that files do not fit together is said to nobody who sent none.
func TestRefusalsOfToolsSayWhatIsAllowed(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, first := ada.create("house")
	ai := ada.connect(true, house)
	for _, c := range []struct {
		tool  string
		args  map[string]any
		wants []string
	}{
		{"edit_model", map[string]any{"operations": []any{map[string]any{"op": "add", "kind": "element", "values": map[string]any{"id": "e-bench", "type": "core:bench", "object": "bench", "at": "p-apple"}}}}, []string{"E_REF", "in: plot"}},
		{"edit_model", map[string]any{"operations": []any{map[string]any{"op": "add", "kind": "element", "values": map[string]any{"id": "e-lost", "type": "core:table", "object": "table",
			"placement": map[string]any{"host": map[string]any{"point": "p-apple"}}}}}}, []string{"E_REF", "in: plot", "at: p-apple"}},
		{"change_plan", map[string]any{"sky": map[string]any{"latitude": 50}, "remove": []any{"e-x"}}, []string{"E_USAGE", "not several at once"}},
		{"change_plan", map[string]any{"device": map[string]any{"type": "elec:socket", "storey": "s-cellar", "x": 1, "y": 1, "height": 300}}, []string{"E_REF", "s-ground"}},
		{"change_plan", map[string]any{"panels": map[string]any{"roof": "e-roof", "plane": "north", "width": 4900, "length": 5000}}, []string{"no panel fits"}},
	} {
		c.args["building_id"], c.args["base_version"] = house, first
		_, problem := ai.call(c.tool, c.args)
		for _, want := range c.wants {
			if !strings.Contains(problem, want) {
				t.Errorf("%s: %q without %q", c.tool, problem, want)
			}
		}
		if strings.Contains(problem, "files do not fit") || strings.Contains(problem, "E_INTERNAL") {
			t.Errorf("%s: %q", c.tool, problem)
		}
	}
	if head := at(ai.must("list_buildings", nil), "buildings.0.head_version"); head != first {
		t.Error("something was stored")
	}
}

// Threat: an account without a name is written into its measurements by its address, and an answer lists them beside a new
// value.
func TestValuesInAnAnswerNameNobody(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("house")
	bob := i.join(ada, house, "bob@example.org", "editor").connect(true, house)
	mine := ada.connect(true, house)
	head := func() string { return at(mine.must("list_buildings", nil), "buildings.0.head_version").(string) }
	add := func(ai *ai, row map[string]any) map[string]any {
		t.Helper()
		row["kind"], row["target"], row["param"] = "dimension", "e-kitchen-base-1", "width"
		answer := ai.must("add_observations", map[string]any{"building_id": house, "base_version": head(), "observations": []any{row}})
		data, _ := json.Marshal(answer)
		if text := strings.ToLower(string(data)); strings.Contains(text, "@example.org") || strings.Contains(text, "%40example.org") {
			t.Errorf("an address in %s", data)
		}
		return answer
	}
	add(bob, map[string]any{"value": 1800, "sigma": 5, "source": "survey", "instrument": "from bob@example.org"})
	answer := add(mine, map[string]any{"value": 1810, "sigma": 5, "source": "survey"})
	if at(answer, "result.values.0.counts_beside.0.id") == nil || at(answer, "result.values.0.result.value") == nil {
		t.Errorf("%v", at(answer, "result.values"))
	}
	version := head()
	answer = add(mine, map[string]any{"value": 1500, "sigma": 50, "source": "assumption", "replaces": "current", "note": "ask bob@example.org"})
	if answer["confirm"] == nil || at(answer, "result.values.0.no_longer_counts.0.id") == nil || head() != version {
		t.Errorf("an estimate takes the place of a measured value unasked: %v", answer)
	}
}
