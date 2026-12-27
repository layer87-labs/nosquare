package web_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// The look of a roof is on its page: covering, eaves and verge, colour, and the rest under "More".
func TestLookOfTheRoofOnThePage(t *testing.T) {
	i := start(t)
	ada, bob := i.person("ada@example.org"), i.person("bob@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30")
	if a := ada.post(home+"/roof", "head", hiddenField(t, ada.get(home+"/roof?shape=gable&heights=inside"), "head"), "shape", "gable", "heights", "inside", "over", "s-ground", "side", "A",
		"eaves", "100", "eaves_from", "survey", "ridge", "500", "ridge_from", "survey", "overhang", "50", "overhang_from", "survey", "thickness", "30", "thickness_from", "survey"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page := ada.get(home + "/roof")
	for _, want := range []string{`name="covering" value="=" checked`, `name="trim" value="" checked`, `name="color" value="" checked`, `value="=clay tiles">`} {
		if !strings.Contains(page.Body, want) {
			t.Fatalf("no %q in %s", want, page.Body)
		}
	}
	edges := regexp.MustCompile(`name="edge" value="([^"]+)"><select name="edge_trim"`).FindAllStringSubmatch(page.Body, -1)
	if len(edges) != 6 {
		t.Fatalf("%v", edges)
	}
	path := home + "/roof/look"
	form := func(page answer, more ...string) url.Values {
		f := url.Values{"head": {hiddenField(t, page, "head")}, "roof": {"e-roof"}, "covering": {"=slate"}, "trim": {"wood|||"}, "color": {"red"}}
		for k, e := range edges {
			f.Add("edge", e[1])
			f.Add("edge_trim", map[int]string{0: "metal|||"}[k])
		}
		for k := 0; k < len(more); k += 2 {
			f.Set(more[k], more[k+1])
		}
		return f
	}
	if a := ada.postForm(path, form(page, "below", "level", "own_color", "7A3B2E")); a.Status != http.StatusSeeOther || a.Location != home+"/roof?saved=1" {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page = ada.get(home + "/roof")
	for _, want := range []string{`value="=slate" checked`, `value="wood|||" checked`, `value="#7a3b2e" checked`, `value="level" selected`, `value="metal|||" selected`} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("no %q in %s", want, page.Body)
		}
	}
	for name, c := range map[string]struct {
		form url.Values
		want int
	}{
		"another front":  {form(page, "trim", "gold|||"), http.StatusUnprocessableEntity},
		"half a trim":    {form(page, "trim", "wood"), http.StatusBadRequest},
		"no hex colour":  {form(page, "own_color", "#12"), http.StatusUnprocessableEntity},
		"an old version": {form(page, "head", "01a00000-0000-7000-8000-000000000000"), http.StatusPreconditionFailed},
	} {
		if a := ada.postForm(path, c.form); a.Status != c.want {
			t.Errorf("%s: %d", name, a.Status)
		}
	}
	if a := bob.postForm(path, form(page)); a.Status != http.StatusNotFound {
		t.Errorf("somebody else: %d", a.Status)
	}
}
