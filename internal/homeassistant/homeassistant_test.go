package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
)

var token = strings.Repeat("invented", 3)

func none(string) string { return "" }

func load(t *testing.T, content string, mode os.FileMode) (Settings, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "home-assistant.yaml")
	if err := os.WriteFile(file, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return Load(none, file, t.TempDir())
}

func TestSettingsAreRefusedWithoutShowingTheToken(t *testing.T) {
	for name, content := range map[string]string{
		"no token":        "url: http://home.example:8123\n",
		"no address":      "token: " + token + "\n",
		"other scheme":    "url: file:///etc/passwd\ntoken: " + token + "\n",
		"login in it":     "url: http://" + token + "@home.example\ntoken: " + token + "\n",
		"unknown key":     "url: http://home.example\ntokn: " + token + "\n",
		"token twice":     "url: http://home.example\ntoken: " + token + "\ntoken: " + token + "\n",
		"not a mapping":   token + "\n",
		"line in a token": "url: http://home.example\ntoken: \"" + token + "\\r\\nX: y\"\n",
	} {
		_, err := load(t, content, 0o600)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), token) {
			t.Errorf("%s: %v shows the token", name, err)
		}
	}
	s, err := load(t, "url: http://home.example:8123/\ntoken: "+token+"\n", 0o600)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if text := fmt.Sprintf(format, s); strings.Contains(text, token) {
			t.Errorf("%s shows the token: %s", format, text)
		}
	}
}

func TestFileHasToBePrivateAndOutsideOfTheBuilding(t *testing.T) {
	good := "url: http://home.example:8123\ntoken: " + token + "\n"
	if runtime.GOOS != "windows" {
		if _, err := load(t, good, 0o640); err == nil || !strings.Contains(err.Error(), "chmod 600") {
			t.Errorf("a file that a group can read: %v", err)
		}
	}
	root := t.TempDir()
	file := filepath.Join(root, "secret.yaml")
	if err := os.WriteFile(file, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(none, file, root); err == nil || !strings.Contains(err.Error(), "outside of the building") {
		t.Errorf("a file in the building: %v", err)
	}
	environment := func(name string) string {
		return map[string]string{AddressVariable: "https://home.example", TokenVariable: token}[name]
	}
	if _, err := Load(environment, filepath.Join(root, "missing"), root); err != nil {
		t.Errorf("from the environment: %v", err)
	}
	half := func(name string) string { return map[string]string{AddressVariable: "https://home.example"}[name] }
	if _, err := Load(half, file, root); err == nil {
		t.Error("an address without a token was accepted")
	}
}

// fake is a Home Assistant that knows a few entities and notes what it is asked.
func fake(t *testing.T, unit, states string) (*Client, *[]string) {
	t.Helper()
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/config":
			_, _ = io.WriteString(w, `{"unit_system": {"temperature": "`+unit+`"}, "location_name": "Home"}`)
		case "/api/states":
			_, _ = io.WriteString(w, states)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return client(t, server.URL, token), &asked
}

func client(t *testing.T, address, token string) *Client {
	t.Helper()
	s, err := newSettings(address, token, "")
	if err != nil {
		t.Fatal(err)
	}
	return New(s)
}

const invented = `[
	{"entity_id": "light.hall", "state": "on", "attributes": {"friendly_name": "Hall"}},
	{"entity_id": "light.desk", "state": "off", "attributes": {}},
	{"entity_id": "light.attic", "state": "unavailable", "attributes": {}},
	{"entity_id": "binary_sensor.window", "state": "on", "attributes": {"device_class": "window"}},
	{"entity_id": "cover.shutter", "state": "open", "attributes": {}},
	{"entity_id": "cover.garage", "state": "closed", "attributes": {}},
	{"entity_id": "valve.water", "state": "open", "attributes": {}},
	{"entity_id": "switch.gas", "state": "off", "attributes": {}},
	{"entity_id": "climate.living", "state": "heat", "attributes": {"current_temperature": 70, "temperature": 71.6}},
	{"entity_id": "sensor.kitchen", "state": "20.46", "attributes": {"unit_of_measurement": "°C"}},
	{"entity_id": "sensor.power", "state": "350", "attributes": {"unit_of_measurement": "W"}},
	{"entity_id": "person.somebody", "state": "not_home", "attributes": {"latitude": 1.5}}
]`

func TestStatesOfBoundObjects(t *testing.T) {
	c, asked := fake(t, "°F", invented)
	bind := func(target, entity, role string) building.Binding {
		return building.Binding{Target: target, Entity: entity, Role: role}
	}
	bindings := []building.Binding{
		bind("n-hall", "light.hall", "state"), bind("n-desk", "light.desk", "state"), bind("n-attic", "light.attic", "state"),
		bind("op-window", "binary_sensor.window", "open"), bind("op-window", "cover.shutter", "state"), bind("op-garage", "cover.garage", "open"),
		bind("n-valve", "valve.water", "open"), bind("n-gas", "switch.gas", "open"),
		bind("n-heating", "climate.living", "setpoint"), bind("r-kitchen", "sensor.kitchen", "temperature"),
		bind("n-socket", "sensor.power", "power"), bind("n-lost", "light.renamed", "state"),
	}
	found, err := c.States(context.Background(), bindings)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, s := range found {
		line, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(line))
	}
	want := `{"id":"n-hall","on":true}
{"id":"n-desk","on":false}
{"id":"n-attic","missing":true}
{"id":"op-window","open":true,"text":"cover: open"}
{"id":"op-garage","open":false}
{"id":"n-valve","open":true}
{"id":"n-gas","open":false}
{"id":"n-heating","temperature":21.1,"target":22}
{"id":"r-kitchen","temperature":20.5}
{"id":"n-socket","text":"350 W"}
{"id":"n-lost","missing":true}`
	if got := strings.Join(lines, "\n"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if _, kept := c.last["person.somebody"]; kept {
		t.Error("keeps an entity that no object is bound to")
	}
	if _, err := c.States(context.Background(), bindings); err != nil {
		t.Error(err)
	}
	if got := strings.Join(*asked, ", "); got != "GET /api/config, GET /api/states" {
		t.Error("asked", got)
	}
}

func TestProblemsNameNeitherAddressNorToken(t *testing.T) {
	elsewhere := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere++ }))
	defer other.Close()
	redirect := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer redirect.Close()
	nonsense := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }))
	defer nonsense.Close()
	closed := httptest.NewServer(nil)
	good, _ := fake(t, "°C", "[]")
	closed.Close() // last, so that none of the others gets its port
	for name, c := range map[string]struct {
		*Client
		want Problem
	}{
		"redirect":     {client(t, redirect.URL, token), Unexpected},
		"nonsense":     {client(t, nonsense.URL, token), Unexpected},
		"nobody there": {client(t, closed.URL, token), Unreachable},
		"wrong token":  {client(t, good.settings.address.String(), "other"), Refused},
	} {
		_, err := c.States(context.Background(), nil)
		if !errors.Is(err, c.want) || err.Error() != string(c.want) {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	if elsewhere > 0 {
		t.Error("followed a redirect with the token")
	}
}

func TestAQuestionEndsWithTheProgram(t *testing.T) {
	asked := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(asked)
		<-r.Context().Done()
	}))
	defer silent.Close()
	ctx, stop := context.WithCancel(context.Background())
	go func() { <-asked; stop() }()
	start := time.Now()
	if _, err := client(t, silent.URL, token).States(ctx, nil); err == nil || time.Since(start) > 12*time.Second {
		t.Errorf("%v after %s", err, time.Since(start))
	}
}

func TestOtherProgramsDoNotGetTheToken(t *testing.T) {
	got := WithoutSettings([]string{"PATH=/bin", TokenVariable + "=" + token, AddressVariable + "=http://home.example", "LANG=C"})
	if strings.Join(got, " ") != "PATH=/bin LANG=C" {
		t.Error(got)
	}
}

// Without TLS the token may only go to this computer or a private network.
func TestPlainHTTPStaysNear(t *testing.T) {
	for address, near := range map[string]bool{
		"127.0.0.1:8123": true, "192.168.1.1:8123": true, "10.1.2.3:80": true, "[fd00::1]:8123": true, "[fe80::1%eth0]:8123": true,
		"100.64.0.1:8123": true, "[::ffff:192.168.1.1]:8123": true, "192.0.2.7:8123": false, "[2001:db8::1]:8123": false, "0.0.0.0:80": false,
	} {
		if err := onlyNear("tcp", address, nil); (err == nil) != near {
			t.Errorf("%s: %v", address, err)
		}
	}
	if c := client(t, "http://192.0.2.7:8123", token); true {
		if _, err := c.States(context.Background(), nil); !errors.Is(err, NotLocal) {
			t.Errorf("a public address without TLS: %v", err)
		}
	}
}

// The states of a home stay in the home: whoever runs a server for others must not be able to have it ask.
func TestTheServerCannotReachAHome(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "../server/...").Output()
	if err != nil {
		t.Skip("go is not there to list the packages:", err)
	}
	packages := string(out)
	if !strings.Contains(packages, "nosquare/internal/server/web\n") {
		t.Fatal("the packages of the server are not in the list")
	}
	if strings.Contains(packages, "nosquare/internal/homeassistant\n") {
		t.Error("the server imports the connection to Home Assistant")
	}
}
