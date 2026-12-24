package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/config"
)

// Threat: another application under the same domain. To a browser it is the same site, so SameSite cookies go along
// with its requests, and it may set cookies for the whole domain.
func TestSiblingSubdomainGetsNothing(t *testing.T) {
	base, _ := url.Parse("https://nosquare.example.org")
	i := start(t, func(c *config.Config) { c.BaseURL = base })
	i.account("admin@example.org")
	var session *http.Cookie
	send := func(method, path, origin string, cookies ...*http.Cookie) answer {
		r, err := http.NewRequest(method, i.URL+path, strings.NewReader("x=1"))
		if err != nil {
			t.Fatal(err)
		}
		r.Host = "nosquare.example.org"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		return i.browser().do(r)
	}
	link, err := i.auth.ConsoleLink(t.Context(), "admin@example.org")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := http.NewRequest("POST", i.URL+"/sign-in/link", strings.NewReader("token="+linkPattern.FindStringSubmatch(link)[1]))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", base.String())
	a := i.browser().do(r)
	for _, line := range a.Header.Values("Set-Cookie") {
		if strings.Contains(strings.ToLower(line), "domain=") {
			t.Errorf("a cookie for the whole domain: %s", line)
		}
		if c, err := http.ParseSetCookie(line); err == nil && c.Name == "__Host-session" && c.Secure && c.Path == "/" {
			session = &http.Cookie{Name: c.Name, Value: c.Value}
		}
	}
	if session == nil {
		t.Fatalf("no session: %d %v", a.Status, a.Header)
	}
	if got := a.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" { // the operator decides about other hosts
		t.Errorf("Strict-Transport-Security: %q", got)
	}
	id := "01a2a393-c197-7eff-aeb1-5cd7d6f2b708"
	for _, step := range []string{
		"POST /sign-out", "POST /language", "POST /account", "POST /account/sessions/others/revoke", "POST /buildings/new", "POST /buildings/ask",
		"POST /buildings/" + id + "/delete", "POST /buildings/" + id + "/invitations", "POST /invitations/" + id, "POST /invitation", "POST /sign-in/link/open", "POST /admin/accounts/" + id, "POST /admin/accounts/" + id + "/delete", "POST /admin/accounts/" + id + "/erase", "POST /admin/people",
		"POST /invitation/opened", "POST /invitation/stop", "POST /account/invitations", "POST /buildings/" + id + "/invitations/" + id + "/again",
		"POST /api/v1/buildings", "PATCH /api/v1/buildings/" + id, "DELETE /api/v1/buildings/" + id, "PUT /api/v1/buildings/" + id + "/versions/" + id + "/pin",
	} {
		method, path, _ := strings.Cut(step, " ")
		for _, origin := range []string{"https://other.example.org", "https://example.org", "http://nosquare.example.org", "https://nosquare.example.org.evil.example", "null", ""} {
			if a := send(method, path, origin, session); a.Status != 403 || !strings.Contains(a.Body, "E_CROSS_SITE") && !strings.Contains(a.Body, "another site") {
				t.Errorf("%s from %q: %d %.200s", step, origin, a.Status, a.Body)
			}
		}
	}
	if a := send("GET", "/account", "", session); a.Status != 200 {
		t.Errorf("the session is gone: %d", a.Status)
	}
	// browsers refuse __Host- cookies with a domain; what a sibling can set has another name and counts for nothing
	for _, name := range []string{"session", "nosquare-session", "Host-session"} {
		if a := send("GET", "/account", "", &http.Cookie{Name: name, Value: session.Value}); a.Status != 303 {
			t.Errorf("cookie %s signs in: %d", name, a.Status)
		}
	}
}
