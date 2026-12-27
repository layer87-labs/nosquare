package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/internal/server/survey/program"
	"github.com/layer87-labs/nosquare/internal/server/web"
)

// smaller is the same instance with room for fewer values, as after somebody has lowered the limit.
func (i *instance) smaller(values int) *instance {
	c := i.auth.Config
	c.Limits.Values = values
	limits := survey.LimitsOf(c.Limits)
	limits.Program = program.Path
	log := obs.NewLogger(i.Log)
	server := httptest.NewServer(web.New(web.Server{Config: c, Viewer: []byte("export {}"), Store: i.Store, Auth: i.auth,
		Pool: survey.NewPool(limits, log, i.seen.Meter), Clients: i.clients, Log: log, Meter: i.seen.Meter, Tracer: i.seen.Tracer}))
	i.t.Cleanup(server.Close)
	next := *i
	next.URL = server.URL
	return &next
}

// A building that is too large to open: its pages lead to the earlier versions, when there are any.
func TestPagesOfABuildingThatIsTooLargeNameTheWayBack(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("house")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	small := i.smaller(10)
	const own, reader = "Then go back to an earlier version", "somebody who may change it can go back"
	link := `href="/buildings/` + house + `#versions"`
	page := func(b *browser, path string) answer {
		r, _ := http.NewRequest("GET", small.URL+path, nil)
		return b.do(r)
	}
	todo := "/buildings/" + house + "/todo"
	if a := page(ada, todo); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "too large") || strings.Contains(a.Body, link) {
		t.Errorf("there is no earlier version: %d %s", a.Status, a.Body)
	}
	made := ada.api("POST", "/buildings/"+house+"/versions?message=second", archive(t, "detached-house", map[string]string{"observations/more.jsonl": ""}),
		"Content-Type", "application/zip", "If-Match", `"`+field(t, ada.api("GET", "/buildings/"+house, nil), "head")+`"`)
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	// a wrong question about a building that opens is no reason to go back
	if a := ada.get("/buildings/" + house + "/floors?room=r-nowhere"); a.Status != http.StatusUnprocessableEntity || strings.Contains(a.Body, own) || strings.Contains(a.Body, link) {
		t.Errorf("a room that is not there: %d %s", a.Status, words(a.Body))
	}
	for _, path := range []string{todo, "/buildings/" + house + "/sheets", "/buildings/" + house + "/ground", "/buildings/" + house + "/quantities"} {
		if a := page(ada, path); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, own) || !strings.Contains(a.Body, link) {
			t.Errorf("%s: %d %s", path, a.Status, a.Body)
		}
	}
	// what the page for the ground shows before it is stored
	head := field(t, ada.api("GET", "/buildings/"+house, nil), "head")
	for name, values := range map[string][]string{
		"a guessed boundary":  {"do", "rough", "area_m2", "400", "width", "16", "street", "5", "wall", "A,B"},
		"a bank":              {"do", "step", "kind", "bank", "from", "p-ground-x1", "to", "p-ground-x2", "side", "house", "edge", "lower", "source", "survey", "pitch", "50 %", "away", "4m"},
		"the day of the work": {"do", "built", "area", "e-path", "day", "2026-12-01"},
	} {
		form := url.Values{"head": {head}}
		for k := 0; k < len(values); k += 2 {
			form.Set(values[k], values[k+1])
		}
		r, _ := http.NewRequest("POST", small.URL+"/buildings/"+house+"/ground", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", small.URL)
		if a := ada.do(r); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, own) || !strings.Contains(a.Body, link) {
			t.Errorf("%s: %d %s", name, a.Status, words(a.Body))
		}
	}
	ada.post("/language", "language", "de")
	if a := page(ada, todo); !strings.Contains(a.Body, "auf eine frühere Version zurück") {
		t.Errorf("German: %s", a.Body)
	}
	if a := page(eve, todo); !strings.Contains(a.Body, reader) || strings.Contains(a.Body, own) || !strings.Contains(a.Body, link) {
		t.Errorf("a reader: %s", a.Body)
	}
	// Threat: a stranger learns from the page that there is such a building.
	if a := page(i.person("eve@example.org"), todo); a.Status != http.StatusNotFound || strings.Contains(a.Body, link) {
		t.Errorf("a stranger: %d %s", a.Status, a.Body)
	}
	if a := page(ada, "/buildings/"+house); a.Status != http.StatusOK || !strings.Contains(a.Body, "Auf diese Version zurückgehen") {
		t.Errorf("the way back itself: %d", a.Status)
	}
}
