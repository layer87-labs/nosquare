package web_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnAIGoesBackToAnEarlierVersion(t *testing.T) {
	i := start(t)
	i.publish()
	ada, bob, mallory := i.person("ada@example.org"), i.person("bob@example.org"), i.person("mallory@example.org")
	house, first := ada.create("house")
	other, foreign := ada.create("house")
	hers, _ := mallory.create("house")
	hand := ada.connect(true, house)
	change := func(ai *ai, tool, head string, args map[string]any) (string, map[string]any) {
		t.Helper()
		args["building_id"], args["base_version"] = house, head
		preview := ai.must(tool, args)
		if preview["confirm"] == nil || at(preview, "result.applied") != false {
			t.Fatalf("%s: no preview: %v", tool, preview)
		}
		args["confirm"] = preview["confirm"]
		done := ai.must(tool, args)
		return at(done, "head_version.id").(string), preview
	}
	name := func(id string) any {
		t.Helper()
		return at(hand.must("read_model", map[string]any{"building_id": house, "part": "object", "id": id}), "result.geometry.name")
	}
	was := name("r-living")
	second, _ := change(hand, "edit_model", first, map[string]any{"operations": rename("Salon"), "message": "ask ada@example.org"})
	if name("r-living") != "Salon" {
		t.Fatal("it has no new name")
	}

	list := hand.must("read_model", map[string]any{"building_id": house, "part": "versions"})
	if at(list, "result.total") != 2.0 || at(list, "result.versions.0.id") != second || at(list, "result.versions.0.present") != true || at(list, "result.versions.0.client") != "Claude" ||
		at(list, "result.versions.1.id") != first || at(list, "result.versions.1.number") != 1.0 {
		t.Errorf("versions: %v", list)
	}
	// Threat: the history names members, who are nothing for a model.
	if data, _ := json.Marshal(list); strings.Contains(string(data), "ada@") || strings.Contains(string(data), "author") {
		t.Errorf("somebody is named: %s", data)
	}

	// Threat: a token for one version stores another, a preview stores something, a token works twice.
	preview := hand.must("restore_version", map[string]any{"building_id": house, "base_version": second, "version": first})
	if at(preview, "result.difference.changed.0.fields.name.after") != was || i.count(`select count(*) from versions where building_id = '`+house+`'`) != 2 {
		t.Errorf("preview: %v", preview)
	}
	third, _ := change(hand, "edit_model", second, map[string]any{"operations": rename("Parlour")})
	for what, args := range map[string]map[string]any{
		"E_CONFIRM ":          {"base_version": third, "version": first, "confirm": preview["confirm"]},
		"E_CONFIRM  ":         {"base_version": third, "version": second, "confirm": preview["confirm"]},
		"E_VERSION_CONFLICT ": {"base_version": second, "version": first, "confirm": preview["confirm"]},
		"E_USAGE ":            {"base_version": third, "version": third},
		"E_NOT_FOUND ":        {"base_version": third, "version": foreign},
		"E_NOT_FOUND  ":       {"base_version": third, "version": "1"},
		"E_NOT_FOUND   ":      {"building_id": other, "base_version": foreign, "version": first},
		"E_NOT_FOUND    ":     {"building_id": hers, "base_version": foreign, "version": first},
	} {
		if args["building_id"] == nil {
			args["building_id"] = house
		}
		if _, problem := hand.call("restore_version", args); !strings.HasPrefix(problem, strings.TrimSpace(what)) {
			t.Errorf("%s%v: %q", what, args, problem)
		}
	}

	fourth, _ := change(hand, "restore_version", third, map[string]any{"version": first})
	if name("r-living") != was || i.count(`select count(*) from versions where building_id = '`+house+`'`) != 4 {
		t.Error("it is not as it was, or a version is gone")
	}
	if i.count(`select count(*) from versions a join versions b on a.manifest = b.manifest where a.seq = 1 and b.seq = 4 and a.building_id = b.building_id and b.via = 'mcp' and b.message = 'Back to version 1' and not b.automatic`) != 1 {
		t.Error("the new version does not hold what the first one did, or does not say so")
	}
	if i.count(`select count(*) from audit_log where action = 'version.restore' and target = '`+first+`' and details->>'client' = 'Claude'`) != 1 {
		t.Error("the log does not name it")
	}
	// and forward again
	change(hand, "restore_version", fourth, map[string]any{"version": third})
	if name("r-living") != "Parlour" {
		t.Error("what was changed since does not come back")
	}

	// Threat: somebody who may only read, by the connection or by the role, goes back.
	eve := i.join(ada, house, "eve@example.org", "viewer")
	for who, reader := range map[string]*ai{"read only": ada.connect(false, house), "viewer": eve.connect(true, house)} {
		if strings.Contains(strings.Join(reader.tools(), " "), "restore_version") {
			t.Errorf("%s has the tool", who)
		}
		if _, problem := reader.call("restore_version", map[string]any{"building_id": house, "base_version": fourth, "version": first}); problem == "" {
			t.Errorf("%s goes back", who)
		}
		if list := reader.must("read_model", map[string]any{"building_id": house, "part": "versions"}); at(list, "result.total") != 5.0 || list["remark"] != nil {
			t.Errorf("%s: %v", who, list)
		}
	}
	// Threat: a stranger reads the history.
	his, _ := bob.create("house")
	if _, problem := bob.connect(true, his).call("read_model", map[string]any{"building_id": house, "part": "versions"}); !strings.HasPrefix(problem, "E_NOT_FOUND") {
		t.Errorf("a stranger: %q", problem)
	}
}
