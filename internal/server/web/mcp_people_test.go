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

// Threat: an address gets through because of the characters beside it, or because JSON or a link writes them in another way.
func TestAddressesInEveryForm(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, first := ada.create("house")
	i.join(ada, house, "bob@example.org", "editor")
	ai := ada.connect(true, house)
	head := func() string { return at(ai.must("list_buildings", nil), "buildings.0.head_version").(string) }
	forms := []string{"Bob <bob@example.org>", "&bob@example.org&", "a\u2028bob@example.org\u2028b", "-bob@example.org", "_bob@example.org_", "bob@example.org.Then",
		"bob@example.org-", "bob%40example.org", "mailto%3Abob%40example.org", "BOB@Example.ORG", "line\nbob@example.org", "\"bob@example.org\"", "'bob@example.org'", "x bob@example.org,ada@example.org"}
	var rows, entries []any
	for _, form := range forms {
		rows = append(rows, map[string]any{"kind": "note", "note": form, "by": form})
		entries = append(entries, map[string]any{"kind": "job", "text": form, "who": form})
	}
	clean := func(what string, answer any) {
		t.Helper()
		data, _ := json.Marshal(answer)
		text := strings.ToLower(string(data))
		for _, sign := range []string{"bob@", "ada@", "bob%40", "@example.org", "%40example.org"} {
			if n := strings.Index(text, sign); n >= 0 {
				t.Errorf("%s: %q in …%s", what, sign, text[max(0, n-60):min(len(text), n+40)])
			}
		}
		if what != "write_entry" && !strings.Contains(text, "another member") { // that answer has only the numbers of new entries
			t.Errorf("%s names nobody: %.300s", what, text)
		}
	}
	clean("add_observations", ai.must("add_observations", map[string]any{"building_id": house, "base_version": head(), "observations": rows}))
	clean("write_entry", ai.must("write_entry", map[string]any{"building_id": house, "base_version": head(), "new": entries}))
	clean("read_model", ai.must("read_model", map[string]any{"building_id": house, "part": "observations"}))
	clean("todo_list", ai.must("todo_list", map[string]any{"building_id": house}))
	clean("preview", ai.must("write_entry", map[string]any{"building_id": house, "base_version": head(), "number": 1, "state": "cleared"}))
	if _, problem := ai.call("edit_model", map[string]any{"building_id": house, "base_version": first, "message": "x", "operations": rename("X")}); !strings.Contains(problem, "E_VERSION_CONFLICT") {
		t.Error(problem)
	} else if strings.Contains(strings.ToLower(problem), "bob@") {
		t.Errorf("conflict: %s", problem)
	}
	// the message of a version stands in a conflict
	ai.must("write_entry", map[string]any{"building_id": house, "base_version": head(), "kind": "job", "text": "x", "message": "for Bob <bob@example.org>"})
	_, problem := ai.call("edit_model", map[string]any{"building_id": house, "base_version": first, "operations": rename("X")})
	clean("conflict", problem)
}

// What stands for an account in an answer is nobody who can vouch for something.
func TestStandInsAreNotStoredAsAPerson(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, head := ada.create("house")
	ai := ada.connect(true, house)
	call := func(name, by string) string {
		t.Helper()
		args := map[string]map[string]any{
			"write_found_line": {"look": "grey cable", "live": "dead", "by": by},
			"import_sheet":     {"by": by, "date": "2026-12-25", "entries": []any{map[string]any{"field": "1", "value": "370"}}},
			"add_observations": {"observations": []any{map[string]any{"kind": "note", "note": "seen", "by": by}}},
		}[name]
		args["building_id"], args["base_version"], args["dry_run"] = house, head, true
		_, problem := ai.call(name, args)
		return problem
	}
	for _, name := range []string{"write_found_line", "import_sheet", "add_observations"} {
		for _, by := range []string{"another member", "Somebody else "} {
			if problem := call(name, by); !strings.Contains(problem, "E_WHO") {
				t.Errorf("%s by %q: %s", name, by, problem)
			}
		}
		if problem := call(name, "the person of this connection"); strings.Contains(problem, "E_WHO") {
			t.Errorf("%s by the person: %s", name, problem)
		}
	}
	ai.must("add_observations", map[string]any{"building_id": house, "base_version": head, "observations": []any{map[string]any{"kind": "note", "note": "seen", "by": "the person of this connection"}}})
	head = at(ai.must("list_buildings", nil), "buildings.0.head_version").(string)
	if page := i.count(`select count(*) from versions where id = $1`, head); page != 1 {
		t.Error("nothing was stored")
	}
}
