package web_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// An AI client reads, tries without storing, and plans only after somebody has agreed.
func TestPlanRadioByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("house")
	head := func() string {
		return regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(ada.get("/buildings/" + house + "/radio").Body)[1]
	}
	ai := ada.connect(true, house)
	change := func(more map[string]any) {
		t.Helper()
		more["building_id"], more["base_version"] = house, head()
		preview := ai.must("change_plan", more)
		if preview["applied"] == true || preview["confirm"] == nil {
			t.Fatalf("stored without asking: %v", preview)
		}
		more["confirm"] = preview["confirm"]
		ai.must("change_plan", more)
	}
	figures := map[string]any{"power_is": "eirp", "radio_source": "invented", "bands": []any{map[string]any{"band": "wlan_24", "power": 18}}}
	given := map[string]any{"device": "n-ap-ground"}
	for k, v := range figures {
		given[k] = v
	}
	change(map[string]any{"radio": given})
	read := func(args map[string]any) map[string]any {
		t.Helper()
		args["building_id"] = house
		result, _ := ai.must("radio_coverage", args)["result"].(map[string]any)
		return result
	}
	before := read(map[string]any{"storey": "s-upper"})
	if note, _ := before["note"].(string); !strings.Contains(note, "estimate") || before["map"] != nil || before["band"] != "wlan_24" || before["kinds"] == nil {
		t.Errorf("%v", before)
	}
	// the weakest place of a room is a place that can be tried
	rooms, _ := before["rooms"].([]any)
	if len(rooms) == 0 {
		t.Fatal("no room that is not good everywhere")
	}
	worst := rooms[0].(map[string]any)["worst"].([]any)
	try := map[string]any{"storey": "s-upper", "x": worst[0], "y": worst[1], "height": 2000}
	for k, v := range figures {
		if k != "radio_source" {
			try[k] = v
		}
	}
	version := head()
	good := func(answer map[string]any) float64 {
		t.Helper()
		v, err := answer["shares"].(map[string]any)["good"].(json.Number).Float64()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tried := read(map[string]any{"storey": "s-upper", "try": []any{try}})
	if good(tried) <= good(before) {
		t.Errorf("one more device: %v, before %v", good(tried), good(before))
	}
	if head() != version {
		t.Error("trying a place stored something")
	}
	change(map[string]any{"device": map[string]any{"type": "net:access_point", "storey": "s-upper", "x": worst[0], "y": worst[1], "height": 2000, "same_as": "n-ap-ground"}})
	if stored := read(map[string]any{"storey": "s-upper"}); good(stored) != good(tried) {
		t.Errorf("stored it is %v, tried it was %v", good(stored), good(tried))
	}
	// Threat: a client of somebody else.
	other := i.person("other@example.org")
	own, _ := other.create("own")
	if _, problem := other.connect(false, own).call("radio_coverage", map[string]any{"building_id": house}); problem == "" {
		t.Error("a stranger's client reads the radio map")
	}
}

// Signals an AI client has written down stop counting once the device has other figures.
func TestRadioSignalsOfAnAIGetStale(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("house")
	ai := ada.connect(true, house)
	store := func(tool string, args map[string]any) {
		t.Helper()
		args["building_id"], args["base_version"] = house, hiddenField(t, ada.get("/buildings/"+house+"/radio"), "head")
		if a := ai.must(tool, args); a["confirm"] != nil {
			args["confirm"] = a["confirm"]
			ai.must(tool, args)
		}
	}
	power := func(v int) {
		t.Helper()
		store("change_plan", map[string]any{"radio": map[string]any{"device": "n-ap-ground", "power_is": "eirp", "radio_source": "invented", "bands": []any{map[string]any{"band": "wlan_5", "power": v}}}})
	}
	read := func() map[string]any {
		t.Helper()
		return ai.must("radio_coverage", map[string]any{"building_id": house, "storey": "s-ground", "band": "wlan_5"})["result"].(map[string]any)
	}
	power(20)
	var rows []any
	for _, at := range [][2]int{{6060, 5060}, {4900, 5060}, {7200, 5060}, {6060, 6200}, {6060, 3900}, {4900, 6200}} {
		rows = append(rows, map[string]any{"kind": "signal", "target": "n-ap-ground", "param": "wlan_5", "value": -20, "place": map[string]any{"storey": "s-ground", "x": at[0], "y": at[1]}, "height": 1000})
	}
	store("add_observations", map[string]any{"session": "2026-12-25-a", "message": "signals", "observations": rows})
	if a := read(); a["measured"] == nil || a["unused_signals"] != nil {
		t.Fatalf("%v %v", a["measured"], a["unused_signals"])
	}
	power(-10)
	if a := read(); a["measured"] != nil || len(a["unused_signals"].([]any)) != len(rows) {
		t.Errorf("%v %v", a["measured"], a["unused_signals"])
	}
}
