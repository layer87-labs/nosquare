package web_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestSolarPanelsInTheBrowserAndByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	path := "/buildings/" + house + "/solar"
	read := func() (page, head string) {
		t.Helper()
		a := ada.get(path)
		m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body)
		if a.Status != http.StatusOK || m == nil {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		return a.Body, m[1]
	}
	if a := eve.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, "<form method=\"post\" action=\""+path) || !strings.Contains(a.Body, "25 panels · 11.0 kWp") || !strings.Contains(a.Body, "read off a plan") {
		t.Fatalf("viewer: %d %s", a.Status, a.Body)
	}
	page, head := read()
	for _, want := range []string{"faces south-east", "Window south", "have not been looked at", "This is a size many panels have", `value="e-roof north"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	lay := []string{"head", head, "do", "lay", "side", "e-roof north", "width", "1000", "length", "1650", "power", "", "edge", "250", "gap", "20", "clearance", "150"}
	// Threat: a viewer plans.
	if a := eve.post(path, lay...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Fatalf("viewer writes: %d", a.Status)
	}
	if a := ada.post(path, lay...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// Threat: a lost update from a page that was open before.
	if a := ada.post(path, lay...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	page, head = read()
	if strings.Count(page, `class="big"`) != 2 || !strings.Contains(page, "faces north-west") {
		t.Fatalf("no second field: %s", page)
	}
	if a := ada.postForm(path, url.Values{"head": {head}, "do": {"single"}, "id": {"e-solar-1"}, "take": {"1,1", "1,2"}}); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page, head = read()
	if !strings.Contains(page, "23 panels · 10.1 kWp") || !strings.Contains(page, `name="put" value="1,2"`) {
		t.Error("two panels were not left out", regexp.MustCompile(`class="big">[^<]*|name="put"[^>]*`).FindAllString(page, -1))
	}
	for what, values := range map[string][]string{
		"size":  {"do", "lay", "side", "e-roof north", "width", "wide", "length", "1650"},
		"tiny":  {"do", "lay", "side", "e-roof north", "width", "1", "length", "1650"},
		"side":  {"do", "lay", "side", "e-roof west", "width", "1000", "length", "1650"},
		"place": {"do", "single", "id", "e-solar-1", "take", "99,1"},
		"wall":  {"do", "remove", "id", "w-living-hall"},
	} {
		if a := ada.post(path, append([]string{"head", head}, values...)...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	if a := ada.post(path, "head", head, "do", "remove", "id", "e-solar-1"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read(); strings.Contains(page, "e-solar-1") {
		t.Error("still planned")
	}

	ai := ada.connect(true, house)
	plan := ai.must("read_plan", map[string]any{"building_id": house})
	raw, _ := json.Marshal(plan)
	if !strings.Contains(string(raw), `"count":`) || !strings.Contains(string(raw), `"panels_note"`) || !strings.Contains(string(raw), `"plane":"south"`) {
		t.Fatalf("read_plan: %s", raw)
	}
	change := map[string]any{"building_id": house, "base_version": head, "panels": map[string]any{"roof": "e-roof", "plane": "south", "width": 1134, "length": 1762}}
	preview := ai.must("change_plan", change)
	if preview["applied"] == true {
		t.Fatalf("stored without asking: %v", preview)
	}
	change["confirm"] = preview["confirm"]
	ai.must("change_plan", change)
	if page, _ = read(); !strings.Contains(page, "25 panels") {
		t.Error("the panels of the AI are not there")
	}
}
