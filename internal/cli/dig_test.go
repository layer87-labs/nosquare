package cli

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/dig"
)

func TestDig(t *testing.T) {
	root := house(t, "detached-house")
	ask := func(want int, args ...string) dig.Answer {
		t.Helper()
		var out, errs strings.Builder
		code := Main(t.Context(), append(append([]string{"dig", root}, args...), "--json"), Streams{In: strings.NewReader(""), Out: &out, Err: &errs})
		var a dig.Answer
		if err := json.Unmarshal([]byte(out.String()), &a); err != nil || code != want {
			t.Fatalf("%v: %d %v %s%s", args, code, err, out.String(), errs.String())
		}
		return a
	}
	at := func(a dig.Answer, id string) *dig.Buried {
		for i := range a.Found {
			if a.Found[i].ID == id {
				return &a.Found[i]
			}
		}
		return nil
	}
	// 1.5 m beside the east wall both lines to the gate and the garage lie in the ground; one depth is not recorded
	beside := ask(0, "--line", "B,C", "--along", "2m", "--out", "1.5m")
	gate, garage := at(beside, "g-power-gate"), at(beside, "g-power-garage")
	if gate == nil || gate.Depth == nil || math.Abs(gate.Distance-630) > 30 || math.Abs(*gate.Depth-740) > 30 || garage == nil || garage.Depth != nil {
		t.Errorf("beside the wall: %+v %+v", gate, garage)
	}
	if !beside.Certain || beside.House || beside.Sigma < 10 {
		t.Errorf("the place: %+v", beside.Place)
	}
	if a := ask(0, "--at", "5,4"); !a.House {
		t.Error("in the living room")
	}
	if a := ask(0, "--at", "R3", "--within", "10cm"); at(a, "g-zone-north-1") == nil || at(a, "g-irrigation-main") != nil {
		t.Errorf("at the corner of the lawn: %+v", a.Found)
	}
	ask(2, "--from", "A=4m") // one distance is not a place
	ask(2)
	ask(2, "--at", "R3", "--from", "A=4m")
	ask(2, "--at", "R3", "--within", "0m")
	if err := filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if data, _ := os.ReadFile(path); strings.Contains(string(data), digHere) {
			t.Errorf("%s holds the place somebody asked for", path)
		}
		return err
	}); err != nil {
		t.Error(err)
	}
}
