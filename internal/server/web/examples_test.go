package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/examples"
	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

func withExamples(c *config.Config) {
	c.Examples, c.PrivacyURL, c.ImprintURL = true, "https://example.org/privacy", "https://example.org/imprint"
}

// Visitors see the examples without an account, and no request of theirs reaches the database.
func TestExamplesNeedNoAccountAndNoDatabase(t *testing.T) {
	i := start(t, withExamples)
	if page := i.browser().get("/sign-in"); !strings.Contains(page.Body, `href="/examples"`) || !strings.Contains(page.Body, "https://example.org/privacy") ||
		!strings.Contains(page.Body, "https://example.org/imprint") {
		t.Error("the page to sign in has no link to examples, privacy notice or imprint")
	}
	if page := i.browser().get("/request-access"); strings.Count(page.Body, "https://example.org/privacy") != 2 { // form and footer
		t.Error("the form has no link to the privacy notice")
	}
	i.Store.Close() // whoever needs the database now gets an error
	visitor := i.browser()
	home, _ := url.Parse(i.URL)
	visitor.Jar.SetCookies(home, []*http.Cookie{{Name: "__Host-session", Value: "x", Path: "/", Secure: true}})
	if page := visitor.get("/examples"); page.Status != 200 || strings.Count(page.Body, `<svg class="plan"`) != 3 {
		t.Fatalf("list: %d, %d drawings", page.Status, strings.Count(page.Body, `<svg class="plan"`))
	}
	// Search engines may list the examples, and nothing else of the server.
	const hidden = `<meta name="robots" content="noindex">`
	if strings.Contains(visitor.get("/examples").Body, hidden) || !strings.Contains(i.browser().get("/request-access").Body, hidden) {
		t.Error("the list of examples is hidden from search engines, or the form to ask for access is not")
	}
	for _, name := range examples.Names {
		if page := visitor.get("/examples/" + name); page.Status != 200 || strings.Contains(page.Body, hidden) {
			t.Errorf("%s: %d, or hidden from search engines", name, page.Status)
		}
		want, err := examples.Geometry(name)
		if err != nil {
			t.Fatal(err)
		}
		a := visitor.get("/examples/" + name + "/geometry")
		if a.Status != 200 || a.Body != string(want) || a.Header.Get("Cache-Control") != "public, max-age=3600" || a.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: geometry %d, %d bytes, %v", name, a.Status, len(a.Body), a.Header)
		}
	}
	for _, path := range []string{"/examples/generator", "/examples/x/geometry", "/examples/..%2fbuildings"} {
		if a := visitor.get(path); a.Status != 404 {
			t.Errorf("%s: %d", path, a.Status)
		}
	}
}

func TestExamplesCanBeSwitchedOff(t *testing.T) {
	i := start(t)
	if a := i.browser().get("/examples"); a.Status != 404 {
		t.Errorf("list: %d", a.Status)
	}
	if a := i.browser().get("/examples/office/geometry"); a.Status != 404 {
		t.Errorf("geometry: %d", a.Status)
	}
	if page := i.browser().get("/sign-in"); strings.Contains(page.Body, "/examples") {
		t.Error("a link to examples that are not there")
	}
}

// An administrator uploads a building and hands it over to somebody who has never been here.
func TestHandOver(t *testing.T) {
	i := start(t)
	admin := i.signIn("admin@example.org")
	building, _ := admin.create("House")
	path := "/buildings/" + building
	if a := admin.post(path+"/invitations", "email", "grace@example.org", "role", store.HandOver); a.Status != 303 {
		t.Fatalf("offer: %d %s", a.Status, a.Body)
	}
	i.nextMail()
	grace := i.signIn("grace@example.org")
	if a := grace.get(path); a.Status != 404 {
		t.Errorf("before accepting: %d", a.Status)
	}
	if a := grace.post(invitationPath.FindString(grace.get("/buildings").Body), "action", "accept"); a.Location != path {
		t.Fatalf("accept: %d %s", a.Status, a.Body)
	}
	if a := grace.api("GET", path, nil); field(t, a, "role") != "owner" {
		t.Errorf("the new owner: %s", a.Body)
	}
	if a := admin.api("GET", path, nil); field(t, a, "role") != "editor" {
		t.Errorf("the old owner: %s", a.Body)
	}
	if a := admin.api("DELETE", path, nil); a.Status != 403 {
		t.Errorf("the old owner deletes: %d", a.Status)
	}
	// somebody who does not administer the instance cannot approve accounts by handing over
	owner := i.person("owner@example.org")
	second, _ := owner.create("Second")
	if a := owner.invite(second, "heidi@example.org", store.HandOver); a.Status != 201 {
		t.Fatal(a.Status, a.Body)
	}
	i.nextMail()
	heidi := i.signIn("heidi@example.org")
	if a := heidi.post(invitationPath.FindString(heidi.get("/buildings").Body), "action", "accept"); a.Status != 403 {
		t.Errorf("an account nobody has approved: %d", a.Status)
	}
	if a := owner.api("GET", "/buildings/"+second, nil); field(t, a, "role") != "owner" {
		t.Errorf("after the refusal: %s", a.Body)
	}
	editor := i.join(owner, second, "editor@example.org", "editor")
	if a := editor.invite(second, "ivan@example.org", store.HandOver); a.Status != 403 {
		t.Errorf("an editor hands over: %d", a.Status)
	}
}
