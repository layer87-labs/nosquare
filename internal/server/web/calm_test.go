package web_test

import (
	"net/http"
	"strings"
	"testing"
)

// The page of a building shows a picture; the 3D view has the whole window, and links lead there with their marks.
func TestThePageShowsAPictureOfTheBuilding(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("Lake+%3CHouse%3E")
	page := ada.get("/buildings/" + house)
	for _, want := range []string{"<title>Lake &lt;House&gt; ·", "<nosquare-viewer still ", `href="/buildings/` + house + `/view" data-tab`, `<svg class="plan"`, "Open 3D view"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page has no %s", want)
		}
	}
	full := ada.get("/buildings/" + house + "/view")
	if full.Status != http.StatusOK || strings.Contains(full.Body, " still") || !strings.Contains(full.Body, `href="/buildings/`+house+`" title="Back to the page of the building"`) || !strings.Contains(full.Body, "<span>Lake &lt;House&gt;</span>") {
		t.Errorf("full view: %d %.2000s", full.Status, full.Body)
	}
	if dig := ada.get("/buildings/" + house + "/dig"); !strings.Contains(dig.Body, `full-href="/buildings/`+house+`/view"`) {
		t.Error("what lies here has no way to the full view")
	}
}
