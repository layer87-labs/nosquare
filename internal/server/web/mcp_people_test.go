package web_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// Threat: an AI client learns the e-mail address of a member. An account without a name is written into the files with it,
// so it would come back with every measurement and entry, also for people who have left.
func TestNoAddressOfAMemberInAnAnswer(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, first := ada.create("house")
	head := func(ai *ai) string { return at(ai.must("list_buildings", nil), "buildings.0.head_version").(string) }
	works := func(ai *ai, text string) {
		t.Helper()
		ai.must("add_observations", map[string]any{"building_id": house, "base_version": head(ai), "message": "from " + text,
			"observations": []any{map[string]any{"kind": "note", "note": text}}})
		ai.must("write_entry", map[string]any{"building_id": house, "base_version": head(ai), "kind": "job", "text": text})
	}
	mine := ada.connect(true, house)
	works(mine, "one of ada")
	mails := map[string]string{"bob": "bob+house@example.org", "carol": "carol@example.org"}
	for name, mail := range mails {
		works(i.join(ada, house, mail, "editor").connect(true, house), "one of "+name)
	}
	// addresses also stand where somebody has typed them
	mine.must("write_entry", map[string]any{"building_id": house, "base_version": head(mine), "kind": "job", "text": "ask BOB+house@example.org\nada@example.org too, not bada@example.org", "who": mails["bob"]})
	if a := ada.post("/buildings/"+house+"/members/"+i.account(mails["carol"]), "action", "remove"); a.Status != 303 {
		t.Fatal(a.Status)
	}
	if page := ada.get("/buildings/" + house + "/todo").Body; !strings.Contains(page, mails["carol"]) {
		t.Error("the page no longer says who it was")
	}
	answers := map[string]string{}
	for name, args := range map[string]map[string]any{"read_model": {"part": "observations"}, "todo_list": {}, "building_status": {}, "check": {"all": true}, "read_plan": {}, "found_lines": {}, "boards": {}} {
		args["building_id"] = house
		data, _ := json.Marshal(mine.must(name, args))
		answers[name] = string(data)
	}
	_, answers["conflict"] = mine.call("edit_model", map[string]any{"building_id": house, "base_version": first, "operations": rename("X")})
	if !strings.Contains(answers["conflict"], "E_VERSION_CONFLICT") {
		t.Errorf("no conflict: %s", answers["conflict"])
	}
	preview := mine.must("write_entry", map[string]any{"building_id": house, "base_version": head(mine), "number": 1, "state": "cleared"})
	data, _ := json.Marshal(preview)
	answers["write_entry"] = string(data)
	for name, answer := range answers {
		if rest := strings.ReplaceAll(answer, "bada@example.org", ""); strings.Contains(strings.ToLower(rest), "@example.org") {
			at := strings.Index(strings.ToLower(rest), "@example.org")
			t.Errorf("%s has an address: …%s", name, rest[max(0, at-80):at+12])
		}
	}
	for _, name := range []string{"read_model", "todo_list"} {
		for _, who := range []string{"the person of this connection", "another member", "somebody else"} {
			if !strings.Contains(answers[name], `by":"`+who+`"`) {
				t.Errorf("%s does not name %s", name, who)
			}
		}
	}
	if !strings.Contains(answers["todo_list"], `ask another member\nthe person of this connection too, not bada@example.org`) {
		t.Errorf("typed: %s", answers["todo_list"])
	}
	// what stands for the person can come back, what stands for nobody in particular cannot
	mine.must("write_entry", map[string]any{"building_id": house, "base_version": head(mine), "kind": "job", "text": "mine", "who": "the person of this connection"})
	if list := mine.must("todo_list", map[string]any{"building_id": house, "who": "the person of this connection"}); at(list, "result.count") != 1.0 {
		t.Errorf("mine: %v", list)
	}
	if _, problem := mine.call("write_entry", map[string]any{"building_id": house, "base_version": head(mine), "kind": "job", "text": "x", "who": "another member"}); !strings.Contains(problem, "E_WHO") {
		t.Errorf("a stand-in was stored: %s", problem)
	}
	// a name that somebody has now is not told for what was written without it
	i.count(`with named as (update accounts set name = 'Bob' where email = $1 returning 1) select count(*) from named`, mails["bob"])
	if data, _ := json.Marshal(mine.must("todo_list", map[string]any{"building_id": house})); strings.Contains(string(data), "Bob") || strings.Contains(strings.ReplaceAll(string(data), "bada@example.org", ""), "@example.org") {
		t.Errorf("with a name: %s", data)
	}
}
