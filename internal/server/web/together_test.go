package web_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/survey/program"
)

// Several connections ask everything about the same building at once. Each gets what it gets when it asks alone.
func TestQuestionsAtOnce(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	grace := i.join(ada, house, "grace@example.org", "viewer")
	clients := []*ai{ada.connect(true, house), ada.connect(false, house), grace.connect(false, house)}
	questions := []struct { // an account may have nine at a time

		tool string
		args map[string]any
	}{
		{"check", map[string]any{}}, {"next_measurements", map[string]any{}}, {"read_model", map[string]any{"part": "object", "id": "r-living"}},
		{"read_model", map[string]any{"part": "object", "id": "nothing"}},
	}
	type reply struct {
		answer  map[string]any
		problem string
	}
	alone := map[string]reply{}
	key := func(client, question int) string { return fmt.Sprint(client, " ", question) }
	for c, client := range clients {
		for q, x := range questions {
			x.args["building_id"] = house
			answer, problem := client.call(x.tool, x.args)
			alone[key(c, q)] = reply{answer, problem}
			if (problem != "") != (x.args["id"] == "nothing") {
				t.Errorf("%s: %s", x.tool, problem)
			}
		}
	}
	var calls sync.WaitGroup
	for c, client := range clients {
		for q, x := range questions {
			calls.Go(func() {
				answer, problem := client.call(x.tool, x.args)
				if !reflect.DeepEqual(reply{answer, problem}, alone[key(c, q)]) {
					t.Errorf("client %d, %s: something else than alone: %.300s", c, x.tool, problem)
				}
			})
		}
	}
	calls.Wait()
}

// Threat: somebody loses access while their questions wait or are being answered. The process stops when it has been
// started, which is after the files were read with the rights of before, and goes on when these have ended.
func TestAccessEndsWhileQuestionsWait(t *testing.T) {
	dir, whole := t.TempDir(), program.Path
	script := `#!/bin/sh
if [ -e DIR/hold ]; then
	echo x >> DIR/held
	while [ -e DIR/hold ]; do sleep 0.05; done
fi
exec PROGRAM "$@"
`
	path := filepath.Join(dir, "program")
	if err := os.WriteFile(path, []byte(strings.NewReplacer("DIR", dir, "PROGRAM", whole).Replace(script)), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	program.Path = path
	t.Cleanup(func() { program.Path = whole })
	i := start(t, func(c *config.Config) { // also on a machine that is busy
		c.Limits.DeriveTimeout, c.Limits.DeriveWait = 2*time.Minute, 2*time.Minute
	})
	i.publish()
	ada := i.person("ada@example.org")
	connection := regexp.MustCompile(`/account/connections/[0-9a-f-]{36}`)
	for name, end := range map[string]func(house, other, connection string) answer{
		"the member is removed": func(house, _, _ string) answer {
			ownerExec(i, `delete from building_members where role = 'viewer' and building_id = '`+house+`'`)
			return answer{Status: 303}
		},
		"the connection is revoked": func(_, _, connection string) answer { return ada.post(connection, "action", "revoke") },
		"the building is unticked":  func(_, other, connection string) answer { return ada.post(connection, "building", other) },
		"the building is deleted":   func(house, _, _ string) answer { return ada.api("DELETE", "/buildings/"+house, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			house, _ := ada.create("detached-house")
			other, _ := ada.create("detached-house")
			asks, own := ada, ""
			if name == "the member is removed" {
				asks = i.join(ada, house, "grace@example.org", "viewer")
			}
			before := ada.get("/account").Body
			client := asks.connect(false, house)
			for _, path := range connection.FindAllString(ada.get("/account").Body, -1) {
				if !strings.Contains(before, path) {
					own = path
				}
			}
			hold, held := filepath.Join(dir, "hold"), filepath.Join(dir, "held")
			if err := os.WriteFile(hold, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			goOn := func() { _, _ = os.Remove(hold), os.Remove(held) }
			var calls sync.WaitGroup
			defer calls.Wait()
			defer goOn() // also when the test ends early
			for range 3 {
				calls.Go(func() {
					if answer, problem := client.call("check", map[string]any{"building_id": house}); answer != nil || !strings.HasPrefix(problem, "E_NOT_FOUND") {
						t.Errorf("gets %.300v, %q", answer, problem)
					}
				})
			}
			for begin := time.Now(); ; time.Sleep(10 * time.Millisecond) { // one has the process, two wait with it
				if _, err := os.Stat(held); err == nil && strings.Contains(i.metrics(), "\nnosquare.derive.waiting 2\n") {
					break
				}
				if time.Since(begin) > time.Minute {
					t.Fatal("the questions do not wait")
				}
			}
			if a := end(house, other, own); a.Status >= 400 {
				t.Fatalf("%d %.300s", a.Status, a.Body)
			}
			answers := i.computed()
			goOn()
			calls.Wait()
			if n := i.computed() - answers; n != 3 {
				t.Errorf("%d answers were computed, want 3 that nobody gets", n)
			}
		})
	}
}

// computed counts the answers of all processes.
func (i *instance) computed() (n int) {
	_, line, _ := strings.Cut(i.metrics(), "\nnosquare.derive.runs{result=\"ok\"} ")
	_, _ = fmt.Sscan(line, &n)
	return n
}

// Threat: an answer names one version and was computed from another one.
func TestNewVersionsWhileQuestionsWait(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, first := ada.create("detached-house")
	client := ada.connect(true, house)
	change := map[string]any{"building_id": house, "base_version": first, "operations": rename("Salon")}
	change["confirm"] = client.must("edit_model", change)["confirm"]
	second := fmt.Sprint(at(client.must("edit_model", change), "head_version.id"))

	done := make(chan struct{})
	var calls sync.WaitGroup
	var mu sync.Mutex
	seen := map[float64]bool{}
	for range 6 {
		calls.Go(func() {
			for {
				answer, problem := client.call("read_model", map[string]any{"building_id": house, "part": "object", "id": "r-living"})
				number, _ := at(answer, "head_version.number").(float64)
				if want := []string{"Salon", "Living room"}[int(number)%2]; problem != "" || at(answer, "result.values.name") != want {
					t.Errorf("version %v: %v, want %s; %s", number, at(answer, "result.values.name"), want, problem)
				}
				mu.Lock()
				seen[number] = true
				mu.Unlock()
				select {
				case <-done:
					return
				default:
				}
			}
		})
	}
	head := second
	for n := range 6 { // the first state again, then the second one, and so on
		if a := ada.post("/buildings/"+house+"/versions/"+[]string{first, second}[n%2], "action", "restore", "head", head); a.Status != 303 {
			t.Errorf("restore: %d %.300s", a.Status, a.Body)
		}
		head = fmt.Sprint(at(client.must("list_buildings", nil), "buildings.0.head_version"))
		time.Sleep(300 * time.Millisecond)
	}
	close(done)
	calls.Wait()
	if len(seen) < 2 {
		t.Errorf("only versions %v were asked about", seen)
	}
}
