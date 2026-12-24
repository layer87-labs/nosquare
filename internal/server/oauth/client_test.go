package oauth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestOnlyPublicAddresses(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "255.255.255.255",
		"224.0.0.1", "192.0.2.1", "198.18.0.1", "240.0.0.1", "::", "::1", "fe80::1", "fc00::1", "fd12::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"64:ff9b::7f00:1", "2002:7f00:1::", "2001:db8::1", "fec0::1"} {
		if Public(netip.MustParseAddr(address)) {
			t.Errorf("%s counts as public", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if !Public(netip.MustParseAddr(address)) {
			t.Errorf("%s does not count as public", address)
		}
	}
	if onlyPublic("tcp", "8.8.8.8:80", nil) == nil || onlyPublic("tcp", "8.8.8.8:443", nil) != nil {
		t.Error("only port 443 is allowed")
	}
}

// localhost is a name that resolves to this computer: the check has to happen after that.
func TestNamesOfInternalServers(t *testing.T) {
	f := NewFetcher()
	for _, id := range []string{"https://localhost/client.json", "https://127.0.0.1/client.json", "https://[::1]/client.json", "https://169.254.169.254/latest"} {
		if _, err := f.Client(t.Context(), id); !errors.Is(err, ErrClient) || !strings.Contains(err.Error(), "dial") {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestClientIDs(t *testing.T) {
	for _, id := range []string{"", "claude", "http://a.example.com/c.json", "https://a.example.com", "https://a.example.com/", "https://a.example.com:8443/c.json",
		"https://user@a.example.com/c.json", "https://a.example.com/c.json#x", "https://a.example.com/x/../c.json", "https://a.example.com/" + strings.Repeat("x", 500)} {
		if IsDocument(id) {
			t.Errorf("%s is accepted", id)
		}
	}
	if !IsDocument("https://a.example.com/oauth/client.json") {
		t.Error("a normal address is refused")
	}
}

type answers func(*http.Request) (*http.Response, error)

func (f answers) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDocuments(t *testing.T) {
	const id = "https://a.example.com/client.json"
	good := `{"client_id":"` + id + `","client_name":"A","redirect_uris":["https://a.example.com/back"]}`
	status, body, header, asked := 200, good, http.Header{}, 0
	f := NewFetcher()
	f.HTTP.Transport = answers(func(r *http.Request) (*http.Response, error) {
		asked++
		for _, name := range []string{"Traceparent", "Tracestate", "Baggage"} { // a stranger learns nothing about our traces
			if r.Header.Get(name) != "" {
				t.Errorf("%s is sent along", name)
			}
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	now := time.Now()
	f.Now = func() time.Time { return now }
	for name, wrong := range map[string]string{
		"other client":     strings.Replace(good, "client.json", "other.json", 1),
		"secret":           strings.Replace(good, `"client_name"`, `"token_endpoint_auth_method":"client_secret_post","client_name"`, 1),
		"no address":       `{"client_id":"` + id + `"}`,
		"plain http":       strings.Replace(good, "https://a.example.com/back", "http://a.example.com/back", 1),
		"script":           strings.Replace(good, "https://a.example.com/back", "javascript:alert(1)", 1),
		"no JSON":          "<html>",
		"much too long":    good + strings.Repeat(" ", 70<<10),
		"header injection": strings.Replace(good, "/back", "/back; script-src *", 1),
	} {
		body = wrong
		if _, err := f.Client(t.Context(), id); !errors.Is(err, ErrClient) {
			t.Errorf("%s: %v", name, err)
		}
	}
	body, status = good, 302
	header.Set("Location", "https://10.0.0.1/client.json")
	asked = 0
	if _, err := f.Client(t.Context(), id); !errors.Is(err, ErrClient) || asked != 1 {
		t.Errorf("a redirect: %v, %d requests", err, asked)
	}
	status, asked = 200, 0
	header.Set("Cache-Control", "public, max-age=99999999")
	for range 3 {
		if c, err := f.Client(t.Context(), id); err != nil || c.Name != "A" {
			t.Fatal(c, err)
		}
	}
	if asked != 1 {
		t.Errorf("%d requests, want 1", asked)
	}
	now = now.Add(24*time.Hour + time.Second)
	if _, err := f.Client(t.Context(), id); err != nil || asked != 2 {
		t.Errorf("after a day: %v, %d requests", err, asked)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	for range maxFetches {
		f.fetches <- struct{}{}
	}
	if _, err := f.Client(ended, "https://a.example.com/another.json"); !errors.Is(err, context.Canceled) {
		t.Errorf("with all places taken: %v", err)
	}
}

func TestRedirects(t *testing.T) {
	c := Client{RedirectURIs: []string{"https://a.example.com/back", "http://127.0.0.1/cb", "http://localhost:3000/cb"}}
	for uri, want := range map[string]bool{
		"https://a.example.com/back": true, "http://127.0.0.1:5123/cb": true, "http://localhost:9/cb": true,
		"https://a.example.com/back/": false, "https://a.example.com/back?x=1": false, "https://a.example.com:444/back": false,
		"https://a.example.com.evil.example/back": false, "http://a.example.com/back": false, "http://127.0.0.1:5123/other": false,
		"http://127.0.0.1.evil.example/cb": false, "http://user@127.0.0.1/cb": false, "https://127.0.0.1/cb": false, "": false,
	} {
		if _, ok := c.Redirect(uri); ok != want {
			t.Errorf("%s: %v", uri, ok)
		}
	}
}
