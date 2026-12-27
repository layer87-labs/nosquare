package web_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// The cut of the eaves is under "More" on the page of the roof, for the whole roof and for one eaves.
func TestCutOfTheEavesOnThePage(t *testing.T) {
	i := start(t)
	ada, bob := i.person("ada@example.org"), i.person("bob@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30")
	if a := ada.post(home+"/roof", "head", hiddenField(t, ada.get(home+"/roof?shape=gable&heights=inside"), "head"), "shape", "gable", "heights", "inside", "over", "s-ground", "side", "A",
		"eaves", "100", "eaves_from", "survey", "ridge", "500", "ridge_from", "survey", "overhang", "50", "overhang_from", "survey", "thickness", "30", "thickness_from", "survey"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page := ada.get(home + "/roof")
	if n := strings.Count(page.Body, "In the model: Square to the slope, assumed"); n != 2 || !strings.Contains(page.Body, `<select name="cut"><option value="" selected>Not known`) {
		t.Fatalf("%d eaves: %s", n, page.Body)
	}
	edges := regexp.MustCompile(`name="edge" value="([^"]+)"><select name="eaves_cut"`).FindAllStringSubmatch(page.Body, -1)
	if len(edges) != 2 {
		t.Fatalf("%v", edges)
	}
	path, head := home+"/roof/eaves", hiddenField(t, page, "head")
	form := func(head, cut, one, other string) url.Values {
		return url.Values{"head": {head}, "roof": {"e-roof"}, "cut": {cut}, "edge": {edges[0][1], edges[1][1]}, "eaves_cut": {one, other}}
	}
	if a := ada.postForm(path, form(head, "plumb", "", "level")); a.Status != http.StatusSeeOther || a.Location != home+"/roof?saved=1" {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page = ada.get(home + "/roof")
	for _, want := range []string{`<option value="plumb" selected>`, `<option value="level" selected>`, "In the model: Plumb<", "In the model: Level<", `<details class="choice" open><summary>Set each eaves by itself`} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("no %q in %s", want, page.Body)
		}
	}
	if a := ada.postForm(path, form(head, "", "", "")); a.Status != http.StatusPreconditionFailed {
		t.Errorf("an old version: %d", a.Status)
	}
	head = hiddenField(t, page, "head")
	if a := ada.postForm(path, form(head, "crooked", "", "")); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("another word: %d", a.Status)
	}
	short := form(head, "", "", "")
	short.Del("edge")
	if a := ada.postForm(path, short); a.Status != http.StatusBadRequest {
		t.Errorf("eaves without their points: %d", a.Status)
	}
	if a := bob.postForm(path, form(head, "", "", "")); a.Status != http.StatusNotFound {
		t.Errorf("somebody else: %d", a.Status)
	}
	if a := ada.postForm(path, form(head, "", "", "")); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page = ada.get(home + "/roof"); strings.Count(page.Body, "In the model: Square to the slope, assumed") != 2 {
		t.Errorf("not as before: %s", page.Body)
	}
}
