package web_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnAIPlansSeveralThingsAtOnce(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, first := ada.create("detached-house")
	ai := ada.connect(true, house)
	device := map[string]any{"type": "elec:socket", "storey": "s-ground", "x": 3000, "y": 3000, "height": 300}
	steps := func(second map[string]any) map[string]any {
		return map[string]any{"building_id": house, "base_version": first, "steps": []any{map[string]any{"device": device, "as": "a"}, second}}
	}
	line := map[string]any{"line": map[string]any{"type": "elec:cable", "from": map[string]any{"node": "$a"}, "to": map[string]any{"type": "elec:luminaire", "storey": "s-ground", "x": 3000, "y": 3500, "height": 2300}}}

	// one step fails: nothing of it is there, and there is no token
	answer, problem := ai.call("change_plan", steps(map[string]any{"remove": []any{"$b"}}))
	if !strings.Contains(problem, "step 2") || answer["confirm"] != nil {
		t.Errorf("%q %v", problem, answer)
	}
	change := steps(line)
	preview := ai.must("change_plan", change)
	unit, _ := at(preview, "result.names.a").(string)
	if unit == "" || i.count(`select count(*) from versions`) != 1 {
		t.Fatalf("preview: %v", preview)
	}
	// Threat: the token of a preview stores other steps, or fewer.
	for _, other := range []map[string]any{steps(map[string]any{"device": device}), {"building_id": house, "base_version": first, "device": device}} {
		other["confirm"] = preview["confirm"]
		if _, problem := ai.call("change_plan", other); !strings.HasPrefix(problem, "E_CONFIRM") {
			t.Errorf("%q", problem)
		}
	}
	change["confirm"] = preview["confirm"]
	done := ai.must("change_plan", change)
	if at(done, "result.applied") != true || at(done, "head_version.number") != 2.0 {
		t.Errorf("stored: %v", done)
	}
	if raw, _ := json.Marshal(ai.must("read_plan", map[string]any{"building_id": house})); !strings.Contains(string(raw), unit) {
		t.Error("the plan does not have it")
	}

	// one thing alone, as before there were steps, is read as strictly
	head := at(done, "head_version.id")
	for want, alone := range map[string]map[string]any{
		"colour":              {"device": map[string]any{"type": "elec:socket", "colour": "red"}},
		"type":                {"line": map[string]any{"type": 5}},
		"give steps":          {},
		"without steps":       {"discard": true, "steps": []any{map[string]any{"discard": true}}},
		"not several at once": {"discard": true, "remove": []any{unit}},
	} {
		alone["building_id"], alone["base_version"] = house, head
		if _, problem := ai.call("change_plan", alone); !strings.Contains(problem, want) {
			t.Errorf("%s: %q", want, problem)
		}
	}
	if alone := ai.must("change_plan", map[string]any{"building_id": house, "base_version": head, "remove": []any{unit}, "discard": false}); alone["confirm"] == nil {
		t.Errorf("one thing alone: %v", alone)
	}
	tools, err := ai.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	all := 0
	for _, tool := range tools.Tools {
		data, _ := json.Marshal(tool)
		if all += len(data); tool.Name == "change_plan" || tool.Name == "restore_version" {
			t.Logf("%s: %d bytes", tool.Name, len(data))
		}
	}
	t.Logf("all: %d bytes", all)
}
