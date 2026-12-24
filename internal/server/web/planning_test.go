package web_test

import (
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestPlanningInTheBrowserAndByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	path := "/buildings/" + house + "/planning"
	head := regexp.MustCompile(`name="head" value="([^"]+)"`)
	read := func() (string, string) {
		t.Helper()
		page := ada.get(path)
		m := head.FindStringSubmatch(page.Body)
		if page.Status != http.StatusOK || m == nil {
			t.Fatalf("%d %s", page.Status, page.Body)
		}
		return page.Body, m[1]
	}
	// what somebody who only looks gets: the plan to see, nothing to send
	if page := eve.get(path); page.Status != http.StatusOK || strings.Contains(page.Body, `id="plansave"`) {
		t.Fatalf("viewer: %d", page.Status)
	}
	first, version := read()
	data := regexp.MustCompile(`data-plan="([^"]*)"`).FindStringSubmatch(first)
	var drawn struct {
		Floors []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(data[1])), &drawn); err != nil || len(drawn.Floors) != 3 {
		t.Fatalf("storeys and the plot: %v %+v", err, drawn)
	}
	// every word of the page is one in words, not its key
	if strings.Contains(first, "planning.draw_line") || !strings.Contains(first, "Draw a line") {
		t.Error("the script gets keys instead of words")
	}
	line := `{"type":"elec:cable","size":6,"from":{"node":"n-board"},"via":[{"storey":"s-ground","x":1000,"y":1000,"height":2200}],"to":{"type":"elec:wallbox","x":-3000,"y":2000,"depth":600}}`
	values := []string{"head", version, "do", "line", "request", line}
	// Threat: a viewer writes a plan.
	if a := eve.post(path, values...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Fatalf("viewer writes: %d", a.Status)
	}
	if a := ada.post(path, values...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// Threat: a lost update from a page that was open before.
	if a := ada.post(path, values...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	page, version := read()
	id := regexp.MustCompile(`name="id" value="(g-plan-\d+)"`).FindStringSubmatch(page)
	if id == nil || !strings.Contains(page, "Wallbox") || !strings.Contains(page, "planning aid") {
		t.Fatalf("no planned line on the page: %s", page)
	}

	// what is built is no longer planned
	if a := ada.post(path, "head", version, "do", "built", "id", id[1]); a.Status != http.StatusSeeOther {
		t.Fatalf("built: %d %s", a.Status, a.Body)
	}
	page, version = read()
	if strings.Contains(page, `name="id" value="`+id[1]+`"`) {
		t.Error("built and still planned")
	}
	if a := ada.post(path, "head", version, "do", "line", "request", line); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page, version = read()
	id = regexp.MustCompile(`name="id" value="(g-plan-\d+)"`).FindStringSubmatch(page)

	// an AI sees the same and drops it after the person has agreed
	ai := ada.connect(true, house)
	read1 := ai.must("read_plan", map[string]any{"building_id": house})
	if raw, _ := json.Marshal(read1); !strings.Contains(string(raw), id[1]) || !strings.Contains(string(raw), "planning aid") {
		t.Fatalf("read_plan: %s", raw)
	}
	change := map[string]any{"building_id": house, "base_version": version, "discard": true}
	preview := ai.must("change_plan", change)
	if preview["applied"] == true {
		t.Fatalf("stored without asking: %v", preview)
	}
	change["confirm"] = preview["confirm"]
	ai.must("change_plan", change)
	if page, _ := read(); strings.Contains(page, id[1]) {
		t.Error("still planned")
	}
}

// The campus has more to draw than an answer for an AI client may hold; the page has to open all the same.
func TestThePlanningPageOfTheLargestExampleOpens(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=office", archive(t, "office", nil), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated {
		t.Fatalf("create: %d %.500s", a.Status, a.Body)
	}
	if page := ada.get("/buildings/" + field(t, a, "building") + "/planning"); page.Status != http.StatusOK {
		t.Fatalf("%d %.500s", page.Status, page.Body)
	}
}
