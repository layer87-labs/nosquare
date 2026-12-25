package survey

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
)

// Threat: a list as long as it may be. A page and an answer hold a part of it and name the rest.
func TestLongToDoList(t *testing.T) {
	files, p := example(t, "terraced-house"), pool(usual())
	text := "entries:\n"
	for n := range 3000 {
		text += fmt.Sprintf("  - {id: td-%d, kind: job, state: open, text: \"%0400d\"}\n", n+1, n)
	}
	files["todo.yaml"] = []byte(text)
	for name, most := range map[string]int{ToolTodo: pageBytes, ToolList: entryBytes} {
		first, r := asked(t, p, files, Tool{Name: name, Language: "en", Args: []byte(`{}`)})
		shown := len(first["entries"].([]any))
		if first["count"] != 3000.0 || shown == 0 || shown > shownEntries || first["next_offset"] != float64(shown) || len(r.Answer) > 2*most {
			t.Errorf("%s: %v entries, %d shown, %v, %d bytes", name, first["count"], shown, first["next_offset"], len(r.Answer))
		}
		rest, _ := asked(t, p, files, Tool{Name: name, Language: "en", Args: []byte(`{"offset":2999}`)})
		if len(rest["entries"].([]any)) != 1 || rest["next_offset"] != nil {
			t.Errorf("%s: the end is %v", name, rest["next_offset"])
		}
	}
	// characters that are written out where they are sent
	text = "entries:\n"
	for n := range 60 {
		text += fmt.Sprintf("  - {id: td-%d, kind: job, state: open, text: \"%s\"}\n", n+1, strings.Repeat("<", 4000))
	}
	wide := maps.Clone(files)
	wide["todo.yaml"] = []byte(text)
	for name, want := range map[string]int{ToolTodo: 1, ToolList: 8} {
		first, _ := asked(t, p, wide, Tool{Name: name, Language: "en", Args: []byte(`{}`)})
		if n := len(first["entries"].([]any)); n != want || first["next_offset"] != float64(want) {
			t.Errorf("%s: %d entries of 24 kB, want %d", name, n, want)
		}
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolList, Args: []byte(`{"format":"pdf"}`)}}); fault.CodeOf(err) != fault.Limit {
		t.Errorf("3000 entries on paper: %v", err)
	}
}

// Another value of the same contradiction is to be repeated first, which changes the id: nothing was opened or closed,
// and the finding goes on the list once.
func TestAContradictionStaysTheSameWhateverIsRepeatedFirst(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	b, _ := h.Derive()
	for _, o := range b.Observations {
		if o.Kind == observation.Distance && o.Source == "survey" && o.From == "p-parlour-1-j1" && o.To == "p-parlour-1-j2" {
			h.Add(houses.Row{"kind": "distance", "from": o.From, "to": o.To, "value": o.Value[0] + 45, "instrument": "laser", "supersedes": o.ID})
			break
		}
	}
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(found, func(f check.Finding) bool { return slices.Contains(f.Objects, "o-test-1") })
	conflict := r.Report.Conflicts[0]
	second := conflict.Suspects[slices.IndexFunc(conflict.Suspects, func(s geometry.Suspect) bool { return s.ID != conflict.RepeatFirst })].ID
	other := "f-measurement-conflict-" + second
	for _, s := range conflict.Suspects {
		if s.ID != second {
			other += "-" + s.ID
		}
	}
	before := slices.Clone(found)
	before[i].ID, before[i].Objects = other, slices.Clone(found[i].Objects)
	slices.Reverse(before[i].Objects)
	if c := compareFindings(b, before, found); other == found[i].ID || len(c.Opened) > 0 || len(c.Closed) > 0 {
		t.Errorf("%s and %s: %+v", other, found[i].ID, c)
	}
	files := example(t, "terraced-house")
	row, err := h.Open(t.Context(), "observations/test.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if files["observations/test.jsonl"], err = io.ReadAll(row); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(EntryArgs{New: []NewEntry{{Finding: found[i].ID}, {Finding: other}}})
	_, err = pool(usual()).Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEntry, Language: "en", By: "Ada", Time: "2026-12-23T10:00:00+00:00", Args: args}})
	if fault.CodeOf(err) != fault.Exists {
		t.Errorf("the same finding twice: %v", err)
	}
}

// Nothing was opened and nothing closed for an AI client either when one of the values is measured again with the same
// result, which gives the contradiction another id.
func TestARepeatedValueNeitherOpensNorClosesAContradiction(t *testing.T) {
	_, r := asked(t, pool(usual()), contradictory(t), Tool{Name: ToolAdd, Language: "en",
		Args: []byte(`{"observations":[{"kind":"distance","from":"p-parlour-1-j2","to":"p-parlour-2-j1","value":559,"instrument":"laser","source":"survey","supersedes":"o-2026-01-10-a-0433"}]}`)})
	var a Change
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	if len(r.Files) == 0 || len(a.Findings.Opened) > 0 || len(a.Findings.Closed) > 0 || a.Findings.Counts.Contradictions != 1 {
		t.Errorf("%.2000s", r.Answer)
	}
}

func contradictory(t *testing.T) map[string][]byte {
	t.Helper()
	files := example(t, "terraced-house")
	files["observations/test.jsonl"] = []byte(`{"id":"o-test-1","kind":"distance","from":"p-parlour-1-j1","to":"p-parlour-1-j2","value":1007,"sigma":3,"instrument":"laser","source":"survey","supersedes":"o-2026-01-10-a-0432"}` + "\n")
	return files
}
