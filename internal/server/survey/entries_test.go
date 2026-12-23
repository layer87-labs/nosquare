package survey

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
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
