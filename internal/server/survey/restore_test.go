package survey

import (
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/storage"
)

func back(files, to map[string][]byte) Input {
	return Input{Files: files, Tool: &Tool{Name: ToolRestore, Args: []byte("{}"), Newer: to, Language: "en", By: "Ada", Time: "2026-12-23T10:00:00+00:00", Via: "ai"}}
}

// A preview that says nothing changes while something is lost is worse than none.
func TestGoingBackNamesEverythingThatDiffers(t *testing.T) {
	p := patient()
	for name, c := range map[string]struct{ house, path, text, says string }{
		"radio":    {"detached-house", "model/radio.yaml", "losses:\n  - {barrier: wall/b-inner, range: \"5\", db: 9, source: \"told by ada@example.org\"}\n", "radio loss"},
		"entries":  {"detached-house", "todo.yaml", "entries:\n  - {id: td-1, kind: question, text: \"Is the lintel of steel?\", state: open, by: \"ada@example.org\", who: \"bob@example.org\"}\n", "entry"},
		"findings": {"terraced-house", "findings.yaml", "", "finding"},
		"fittings": {"terraced-house", "model/fittings.yaml", "", "fittings that are only counted by room"},
		"bindings": {"detached-house", "model/bindings/home-assistant.yaml", "", "links to home automation"},
		"remarks":  {"detached-house", "model/plot.yaml", "# a remark in the file\n", "model/plot.yaml"},
	} {
		present, earlier := example(t, c.house), example(t, c.house)
		if delete(earlier, c.path); c.text != "" {
			present[c.path] = []byte(c.text)
		}
		if name == "remarks" { // the same content, written in another way
			earlier = example(t, c.house)
			present[c.path] = append([]byte(c.text), earlier[c.path]...)
		}
		r, err := p.Derive(t.Context(), "ada", back(present, earlier))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if _, difference, _ := strings.Cut(string(r.Answer), `"difference":`); !strings.Contains(difference, `"`+c.says+`"`) {
			t.Errorf("%s: the preview does not name it: %.600s", name, difference)
		}
	}
}

func TestGoingBackFromOrToWhatCannotBeRead(t *testing.T) {
	p := patient()
	good, bad := example(t, "detached-house"), example(t, "detached-house")
	bad["model/building.yaml"] = []byte("building: [")
	_, err := p.Derive(t.Context(), "ada", back(good, bad))
	if fault.CodeOf(err) == "" || !strings.Contains(err.Error(), "in the earlier version") {
		t.Errorf("which of the two is broken is not said: %v", err)
	}
	r, err := p.Derive(t.Context(), "ada", back(bad, good))
	if err != nil {
		t.Fatalf("nobody can go back from a broken version: %v", err)
	}
	if !strings.Contains(string(r.Answer), `"needs_confirmation":true`) || !strings.Contains(string(r.Answer), "The present version cannot be read") || r.Geometry == nil || string(r.Files["model/building.yaml"]) != string(good["model/building.yaml"]) {
		t.Errorf("%.500s", r.Answer)
	}
}

// Nobody can have measured what is only wanted, whichever way it is changed.
func TestAWishStaysAWish(t *testing.T) {
	p := patient()
	place := func(files map[string][]byte, op string) map[string][]byte {
		t.Helper()
		_, r := asked(t, p, files, edits(op))
		return r.Files
	}
	sources := func(files map[string][]byte, id string) (found []string) {
		t.Helper()
		b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range b.Observations {
			if o.Target.ID == id {
				found = append(found, string(o.Source))
			}
		}
		if len(found) == 0 {
			t.Fatalf("no rows of %s", id)
		}
		return found
	}
	start := place(example(t, "detached-house"), `{"op":"place","place":{"template":"bed","room":"r-study","wall":["1","2"],"distance":"0","sizes":{"width":"900"},"planned":true}}`)
	const id = "e-bed-2"
	for name, op := range map[string]string{
		"place":   `{"op":"place","id":"e-bed-2","place":{"room":"r-study","wall":["1","2"],"distance":"300","sizes":{"width":"1000"}}}`,
		"arrange": `{"op":"arrange","arrange":{"room":"r-study","pieces":[{"id":"e-bed-2","x":1500,"y":1500,"sizes":{"width":"1000"}}]}}`,
	} {
		if got := sources(place(start, op), id); strings.Contains(strings.Join(got, " "), "survey") {
			t.Errorf("%s: a wish has become a measurement: %v", name, got)
		}
	}
	arrived := place(start, `{"op":"place","id":"e-bed-2","place":{"room":"r-study","wall":["1","2"],"distance":"300","sizes":{"width":"1000"},"planned":false}}`)
	if got := sources(arrived, id); !strings.Contains(strings.Join(got, " "), "survey") {
		t.Errorf("what has arrived was measured: %v", got)
	}
}
