package web_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// Somebody new sees what to do first, whether the building has rooms or not, and no page is a dead end.
func TestNextSteps(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	has := func(page answer, wanted ...string) {
		t.Helper()
		for _, want := range wanted {
			if page.Status != http.StatusOK || !strings.Contains(page.Body, want) {
				t.Errorf("%d: no %s", page.Status, want)
			}
		}
	}
	a := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1")
	if a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	empty := a.Location
	page := ada.get(empty)
	has(page, "Your first three steps", `id="connect"`, "1 storey<", "Building created", `href="`+empty+`/new"`)
	if strings.Contains(page.Body, `class="ways"`) {
		t.Error("ways to work on rooms that are not there")
	}
	has(ada.get(empty+"/boards"), `href="`+empty+`#connect"`)
	has(ada.get(empty+"/found"), `href="`+empty+`#connect"`)
	has(ada.get(empty+"/sheets"), `href="`+empty+`#connect"`)
	has(ada.get(empty+"/todo"), `<details open id="entry">`, `<option value="job" selected>`, "Nothing is open")

	house, first := ada.create("detached-house")
	home := "/buildings/" + house
	page = ada.get(home)
	ways := strings.Join(regexp.MustCompile(`(?s)<nav class="(?:ways|links)".*?</nav>`).FindAllString(page.Body, -1), "")
	for _, path := range []string{"/sheets", "/found", "/boards", "/todo", "/quantities", "/dig"} {
		if !strings.Contains(ways, `href="`+home+path+`"`) {
			t.Errorf("no way to %s", path)
		}
	}
	if strings.Contains(ways, home+"/new") {
		t.Error("an upload is no next step")
	}
	if name := ada.get("/api/v1" + home + "/versions/" + first + "/archive").Header.Get("Content-Disposition"); !strings.HasSuffix(name, "-1.zip") || strings.Contains(name, first[len(first)-6:]) {
		t.Errorf("the archive is called %s", name)
	}
	if a := ada.post(home+"/todo", "text", "Check the cooker", "kind", "job", "place", ""); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	head := headField.FindStringSubmatch(ada.get(home).Body)[1]
	if a := ada.post(home+"/versions/"+first, "action", "restore", "head", head); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	has(ada.get(home), "<p>Back to version 1</p>")
}
