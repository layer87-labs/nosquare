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
	t.Parallel()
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

// A line that somebody recorded must not vanish because one of its points was not measured.
func TestDigNamesLinesWithoutAPlace(t *testing.T) {
	root := house(t, "detached-house")
	edit := func(name, old, changed string) {
		path := filepath.Join(root, name)
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), old) {
			t.Fatalf("%s: %v, %q is not there", name, err, old)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), old, changed, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("model/plot.yaml", "elements:\n", "  - {id: \"p-new\", kind: \"site\"}\nelements:\n")
	edit("model/systems/rain-water.yaml", `{via: "p-rain-1"}`, `{via: "p-rain-1"}, {via: "p-new"}`)
	edit("model/plot.yaml", `line: ["p-water-out", "p-water-1", "p-water-2"]`, `line: ["p-water-out", "p-new"]`)
	for _, lang := range []string{"en", "de"} {
		var out, errs strings.Builder
		if code := Main(t.Context(), []string{"dig", root, "--at", "D1", "--lang", lang}, Streams{In: strings.NewReader(""), Out: &out, Err: &errs}); code != 0 ||
			!strings.Contains(out.String(), "(g-rain-1)") || !strings.Contains(out.String(), "(e-trench-water)") {
			t.Errorf("%d\n%s%s", code, out.String(), errs.String())
		}
	}
}

// A trench that is drawn far away may lie here too: two places fit the measurements of its end.
func TestDigNamesWhatMayLieAtASecondPlace(t *testing.T) {
	root := house(t, "detached-house")
	path := filepath.Join(root, "model/plot.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(data), "elements:\n", "  - {id: \"p-new\", kind: \"site\"}\nelements:\n  - {id: \"e-second\", type: \"site:trench\", line: [\"p-water-out\", \"p-new\"]}\n", 1)
	for name, text := range map[string]string{path: text, filepath.Join(root, "observations/new.jsonl"): `{"id":"o-new-1","kind":"distance","from":"p-ground-x2","to":"p-new","value":4724,"sigma":10,"source":"survey"}
{"id":"o-new-2","kind":"distance","from":"p-ground-x3","to":"p-new","value":7967,"sigma":10,"source":"survey"}
{"id":"o-new-3","kind":"coordinate","at":"p-new","value":[15000,2000],"sigma":1000,"source":"assumption"}
`} {
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for lang, want := range map[string]string{"en": "(e-second), one more distance settles it: p-new", "de": "(e-second), ein weiterer Abstand klärt es: p-new"} {
		var out, errs strings.Builder
		if code := Main(t.Context(), []string{"dig", root, "--at", "D1", "--lang", lang}, Streams{In: strings.NewReader(""), Out: &out, Err: &errs}); code != 0 || !strings.Contains(out.String(), want) || strings.Contains(out.String(), "no place yet") {
			t.Errorf("%d\n%s%s", code, out.String(), errs.String())
		}
	}
}

// Somebody saw a cable at two spots of the garden, and a pipe at one that was never measured.
func TestDigNamesFoundLines(t *testing.T) {
	root := house(t, "detached-house")
	plotFile := filepath.Join(root, "model/plot.yaml")
	data, err := os.ReadFile(plotFile)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(data), "elements:\n", "  - {id: \"p-new\", kind: \"site\"}\nelements:\n", 1)
	found := `found:
  - {id: "found-1", kind: "cable", live: "dead", spots: [{point: "p-lawn-1"}, {point: "p-lawn-2"}]}
  - {id: "found-2", kind: "pipe", live: "unknown", spots: [{point: "p-new"}]}
`
	if os.WriteFile(plotFile, []byte(text), 0o644) != nil || os.WriteFile(filepath.Join(root, "model/found.yaml"), []byte(found), 0o644) != nil {
		t.Fatal("cannot write")
	}
	var out, errs strings.Builder
	// in the middle between both spots, far from both
	code := Main(t.Context(), []string{"dig", root, "--at", "3.8,-10", "--within", "50cm", "--lang", "de"}, Streams{In: strings.NewReader(""), Out: &out, Err: &errs})
	if code != 0 || !strings.Contains(out.String(), "Tiefe unbekannt  Fund 1 (found-1), nur stellenweise gesehen") || !strings.Contains(out.String(), "  Fund 2 (found-2)") {
		t.Errorf("%d\n%s%s", code, out.String(), errs.String())
	}
}

// The list of found lines says so when nobody can tell whether a line above the ceiling runs through another storey.
func TestFoundListWhenAHeightIsMissing(t *testing.T) {
	root := house(t, "detached-house")
	found := `found:
  - {id: "found-1", kind: "cable", live: "unknown", spots: [{room: "r-hall", edge: ["p-hall-2", "p-hall-3"], anchor: "p-hall-2", along: 1500, height: 3200}]}
`
	if err := os.WriteFile(filepath.Join(root, "model/found.yaml"), []byte(found), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, missing := range []bool{false, true} {
		if missing {
			files, _ := filepath.Glob(filepath.Join(root, "observations/*.jsonl"))
			for _, name := range files {
				data, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				var kept []string
				for _, row := range strings.SplitAfter(string(data), "\n") {
					if !strings.Contains(row, `"to": "s-upper"`) {
						kept = append(kept, row)
					}
				}
				if err := os.WriteFile(name, []byte(strings.Join(kept, "")), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		for lang, words := range map[string]string{"en": "the height of a storey is missing", "de": "die Höhe eines Geschosses fehlt"} {
			var out, errs strings.Builder
			code := Main(t.Context(), []string{"found", "list", root, "--lang", lang}, Streams{In: strings.NewReader(""), Out: &out, Err: &errs})
			if code != 0 || strings.Contains(out.String(), words) != missing {
				t.Errorf("height missing %v: %d\n%s%s", missing, code, out.String(), errs.String())
			}
		}
	}
}
