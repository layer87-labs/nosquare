package web_test

import (
	"strings"
	"testing"
)

func TestVersionsSayWhatChanged(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, head := ada.create("detached-house")
	ai := ada.connect(true, house)
	measure := func(value int) {
		t.Helper()
		a := ai.must("add_observations", map[string]any{"building_id": house, "base_version": head,
			"observations": []any{map[string]any{"kind": "distance", "from": "p-living-1", "to": "p-living-2", "value": value, "instrument": "laser"}}})
		head, _ = at(a, "head_version.id").(string)
	}
	edit := map[string]any{"building_id": house, "base_version": head, "operations": rename("Salon")}
	edit["confirm"] = ai.must("edit_model", edit)["confirm"]
	first := head
	head, _ = at(ai.must("edit_model", edit), "head_version.id").(string)
	renamed := head

	page := ada.get("/buildings/" + house).Body
	if !strings.Contains(page, "<p>Changed: 1 room</p>") || !strings.Contains(page, "<p>Building created</p>") {
		t.Error("the change is not named")
	}
	if strings.Contains(page, "older</summary>") {
		t.Error("two versions are folded")
	}
	measure(6402)
	measure(6401)
	page = ada.get("/buildings/" + house).Body
	latest, older, folded := strings.Cut(page, "<summary>Show 1 older</summary>")
	if !folded || strings.Count(latest, "<p>New: 1 measurement</p>") != 2 || !strings.Contains(latest, "Changed: 1 room") || !strings.Contains(older, "Building created") {
		t.Error("not the latest three first")
	}
	if strings.Contains(latest, `class="older" open`) {
		t.Error("the older ones are open without need")
	}
	if page := ada.get("/buildings/" + house + "?version=" + first).Body; !strings.Contains(page, `class="older" open`) {
		t.Error("the version that is shown is hidden in the list")
	}

	// an older server has stored no changes: the totals say how many more there are, and a rename stays without words
	ownerExec(i, `update versions set summary = summary - 'changes'`)
	page = ada.get("/buildings/" + house).Body
	if strings.Count(page, "<p>1 measurement more than before</p>") != 2 || strings.Contains(page, "Changed:") {
		t.Error("versions of an older server")
	}
	if a := ada.post("/buildings/"+house+"/versions/"+renamed, "action", "delete", "head", head); a.Status != 303 {
		t.Fatalf("delete: %d", a.Status)
	}
	if page = ada.get("/buildings/" + house).Body; strings.Count(page, "<p>1 measurement more than before</p>") != 1 {
		t.Error("compared with a version that is gone")
	}
}
