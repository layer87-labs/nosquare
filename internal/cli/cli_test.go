package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/homeassistant"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// runMain runs the program and returns exit code, standard output and standard error.
func runMain(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := Main(t.Context(), args, Streams{In: strings.NewReader(stdin), Out: &out, Err: &errs})
	return code, out.String(), errs.String()
}

func TestInitAndAdd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home")
	if code, out, errs := runMain(t, "", "init", dir, "--name", "Home"); code != 0 || !strings.Contains(out, "created "+dir) {
		t.Fatalf("init: %d %s %s", code, out, errs)
	}
	code, out, _ := runMain(t, "", "init", dir, "--json")
	if code != 2 || !strings.HasPrefix(out, "{\n \"ok\": false,\n \"errors\": [\n  {\n   \"code\": \"E_EXISTS\"") {
		t.Errorf("second init: %d %s", code, out)
	}
	row := `{"kind":"distance","from":"p-datum","to":"p-datum-x","value":5000,"instrument":"laser"}`
	code, out, errs := runMain(t, row, "obs", "add", filepath.Join(dir, "model"), "--session", "a", "--json")
	if want := "{\n \"ok\": true,\n \"added\": [\n  \"o-a-001\"\n ],\n \"next\": \"nosquare plan\"\n}\n"; code != 0 || out != want {
		t.Errorf("obs add: %d %s %s", code, out, errs)
	}
}

func TestUsage(t *testing.T) {
	for _, test := range []struct {
		args string
		code int
		want string
	}{
		{"", 0, "usage: nosquare <command>"},
		{"version", 0, "0."},
		{"fly", 2, "E_USAGE"},
		{"init --wings", 2, "E_USAGE"},
		{"init a b", 2, "E_USAGE"},
		{"obs add", 2, "--session"},
		{"obs add --help", 0, "-session"},
		{"obs add --session a /", 2, "E_NO_BUILDING"},
	} {
		code, out, errs := runMain(t, "", strings.Fields(test.args)...)
		if code != test.code || !strings.Contains(out+errs, test.want) {
			t.Errorf("nosquare %s: %d\n%s%s", test.args, code, out, errs)
		}
	}
}

func TestDerivedCommands(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(houses.Root(), "geometry", "testdata", "surveyed-room"))); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		args string
		code int
		want string
	}{
		{"check", 0, "0 contradiction(s), 0 other open finding(s)"},
		{"status --json", 0, `"open_findings": []`},
		{"trace n-sink", 2, "E_REF n-sink: is not part of a system"},
	} {
		words := strings.Fields(test.args)
		code, out, errs := runMain(t, "", append(words, dir)...)
		if code != test.code || !strings.Contains(out+errs, test.want) {
			t.Errorf("nosquare %s: %d\n%s%s", test.args, code, out, errs)
		}
	}
	row := `{"kind":"distance","from":"p-a2","to":"p-a4","value":5001,"instrument":"laser"}`
	if code, _, errs := runMain(t, row, "obs", "add", dir, "--session", "b"); code != 0 {
		t.Fatal(errs)
	}
	if code, out, _ := runMain(t, "", "check", dir); code != 1 || !strings.Contains(out, "next: nosquare derive") {
		t.Errorf("old geometry is not noticed: %d %s", code, out)
	}
	if code, out, errs := runMain(t, "", "derive", dir); code != 0 || !strings.Contains(out, "1 storeys, 1 rooms") {
		t.Errorf("derive: %d %s%s", code, out, errs)
	}
	if code, out, _ := runMain(t, "", "check", dir); code != 0 {
		t.Errorf("check after derive: %d %s", code, out)
	}
}

func TestServerRefusesOtherPages(t *testing.T) {
	handler := onlyLocal("127.0.0.1:4000", http.NotFoundHandler())
	for _, c := range []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"own page", map[string]string{"Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors"}, 404},
		{"typed address", map[string]string{"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate"}, 404},
		{"link from another page", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}, 404},
		{"frame in another page", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe"}, 403},
		{"script of another page", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "no-cors"}, 403},
		{"another port of this computer", map[string]string{"Sec-Fetch-Site": "same-site", "Sec-Fetch-Mode": "cors"}, 403},
		{"other origin", map[string]string{"Origin": "http://127.0.0.1:5000"}, 403},
		{"own origin", map[string]string{"Origin": "http://127.0.0.1:4000"}, 404},
	} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:4000/states/building.json", nil)
		for name, value := range c.headers {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
}

func TestServerAnswersOnlyUnderItsOwnName(t *testing.T) {
	handler := onlyLocal("127.0.0.1:4000", http.NotFoundHandler())
	for host, want := range map[string]int{"127.0.0.1:4000": 404, "localhost:4000": 404, "example.org:4000": 403} {
		r := httptest.NewRequest("GET", "http://"+host+"/", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: %d, want %d", host, w.Code, want)
		}
	}
}

func TestBrowserDoesNotGetTheToken(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the browser is started with another program here")
	}
	dir := t.TempDir()
	seen := filepath.Join(dir, "seen")
	script := "#!/bin/sh\n/usr/bin/env > '" + seen + ".part'; /bin/mv '" + seen + ".part' '" + seen + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv(homeassistant.TokenVariable, "invented")
	t.Setenv(homeassistant.AddressVariable, "http://home.example")
	openBrowser(t.Context(), "http://127.0.0.1:4000/")
	for range 200 {
		if found, err := os.ReadFile(seen); err == nil {
			if !strings.Contains(string(found), "PATH=") || strings.Contains(string(found), "NOSQUARE_HOME_ASSISTANT") {
				t.Errorf("the browser gets\n%s", found)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the browser was not started")
}
