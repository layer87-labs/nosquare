package web_test

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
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

// Threat: somebody loses access while their questions wait or are being answered, together with those of others.
func TestAccessEndsWhileQuestionsWait(t *testing.T) {
	i := start(t, func(c *config.Config) { // also on a machine that is busy
		c.Limits.DeriveTimeout, c.Limits.DeriveWait = 2*time.Minute, 2*time.Minute
	})
	i.publish()
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=office", archive(t, "office", nil), "Content-Type", "application/zip")
	house := field(t, a, "building")
	grace := i.join(ada, house, "grace@example.org", "viewer")
	member, owner := grace.connect(false, house), ada.connect(false, house)
	runs := func() int {
		n := 0
		_, line, _ := strings.Cut(i.metrics(), "\nnosquare.derive.runs{result=\"ok\"} ")
		_, _ = fmt.Sscan(line, &n)
		return n
	}
	before := runs()
	var calls sync.WaitGroup
	for range 6 {
		calls.Go(func() {
			if answer, problem := member.call("check", map[string]any{"building_id": house}); answer != nil || !strings.HasPrefix(problem, "E_NOT_FOUND") {
				t.Errorf("a former member gets %.300v, %q", answer, problem)
			}
		})
	}
	calls.Go(func() {
		if _, problem := owner.call("check", map[string]any{"building_id": house}); problem != "" {
			t.Errorf("the owner: %s", problem)
		}
	})
	time.Sleep(500 * time.Millisecond) // the files are there and the geometry takes much longer than this
	ownerExec(i, `delete from building_members where role = 'viewer'`)
	calls.Wait()
	if n := runs() - before; n < 2 {
		t.Log("the machine is too slow: access ended before the files were there") // the order is certain in TestRightsAreAskedForEveryAnswer
	}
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
