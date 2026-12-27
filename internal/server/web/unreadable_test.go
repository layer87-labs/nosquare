package web_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/store"
)

// A version that this program cannot compute, however it got there: whoever opens it learns what stops it, what can be
// done and the number to report it with. Its other pages and its files stay.
func TestAVersionThatCannotBeComputedSaysWhatToDo(t *testing.T) {
	i := start(t)
	b := i.person("ada@example.org")
	house, first := b.create("house")
	// Each corner of this lawn has a single measurement: where there are more, a far one is outvoted, and the house opens.
	plot, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "detached-house", "model", "plot.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lawn := strings.Replace(string(plot), "\nelements:\n", `
  - {id: "p-far-1", kind: "site"}
  - {id: "p-far-2", kind: "site"}
  - {id: "p-far-3", kind: "site"}
elements:
  - {id: "e-far", type: "site:lawn", outline: ["p-far-1", "p-far-2", "p-far-3"]}
`, 1)
	corners := func(first int) string {
		return fmt.Sprintf(`{"id": "o-far-1", "kind": "coordinate", "at": "p-far-1", "value": [%d, 30000], "sigma": 1, "source": "survey"}
{"id": "o-far-2", "kind": "coordinate", "at": "p-far-2", "value": [0, 30000], "sigma": 1, "source": "survey"}
{"id": "o-far-3", "kind": "coordinate", "at": "p-far-3", "value": [0, 31000], "sigma": 1, "source": "survey"}
`, first)
	}
	made := b.api("POST", "/buildings/"+house+"/versions?message=second", archive(t, "detached-house", map[string]string{"model/plot.yaml": lawn, "observations/more.jsonl": corners(1000)}),
		"Content-Type", "application/zip", "If-Match", `"`+first+`"`)
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	version := field(t, made, "id")
	far := []byte(corners(90_000_000))
	hash := sha256.Sum256(far)
	if n := i.count(`with blob as (insert into blobs (building_id, hash, raw_size, data) values ($1, $2, $3, $4) returning 1),
		old as (delete from geometries where building_id = $1 returning 1),
		new as (update versions set input_hash = 'changed', manifest = jsonb_set(manifest, '{observations/more.jsonl}', jsonb_build_object('hash', encode($2, 'hex'), 'size', $3::bigint)) where id = $5 returning 1)
		select (select count(*) from blob) + (select count(*) from new)`, house, hash[:], len(far), store.Pack(far), version); n != 2 {
		t.Fatalf("%d rows", n)
	}
	a := b.api("GET", "/buildings/"+house+"/versions/"+version+"/geometry", nil)
	var said struct {
		Code, Detail, Next string
		Trace              string `json:"trace_id"`
		Errors             []struct{ Code, Message, Place string }
	}
	if err := json.Unmarshal([]byte(a.Body), &said); err != nil {
		t.Fatal(err)
	}
	if a.Status != http.StatusUnprocessableEntity || said.Code != "E_GEOMETRY" || said.Detail != "The shape of this building cannot be computed" || said.Next == "" || said.Trace == "" {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	if len(said.Errors) != 1 || said.Errors[0].Place != "e-far" || !strings.Contains(said.Errors[0].Message, "km from the datum") {
		t.Fatalf("does not say what stops it: %s", a.Body)
	}
	todo := b.get("/buildings/" + house + "/todo")
	for _, want := range []string{said.Errors[0].Place, said.Errors[0].Message, "Then go back to an earlier version", "can be downloaded there", `href="/buildings/` + house + `#versions"`} {
		if !strings.Contains(todo.Body, want) {
			t.Errorf("the page does not say %q: %s", want, todo.Body)
		}
	}
	if p := b.get("/buildings/" + house); p.Status != http.StatusOK || !strings.Contains(p.Body, "data-unreadable hidden") {
		t.Errorf("the page of the building: %d", p.Status)
	}
	if p := b.api("GET", "/buildings/"+house+"/versions/"+version+"/archive", nil); p.Status != http.StatusOK {
		t.Errorf("its files: %d", p.Status)
	}
	if p := b.api("GET", "/buildings/"+house+"/versions/"+first+"/geometry", nil); p.Status != http.StatusOK {
		t.Errorf("the version before: %d %s", p.Status, p.Body)
	}
	b.post("/language", "language", "de")
	if a := b.api("GET", "/buildings/"+house+"/versions/"+version+"/geometry", nil); !strings.Contains(a.Body, "liegt mehr als 10 km vom Bezugspunkt entfernt") || strings.Contains(a.Body, "km from the datum") {
		t.Errorf("no German reason: %s", a.Body)
	}
}
