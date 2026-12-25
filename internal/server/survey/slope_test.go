package survey

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/plot"
)

// An AI client begins the plot of a house that has none, and finds again what it has added.
func TestTheFirstThingOnThePlot(t *testing.T) {
	p, files := pool(usual()), example(t, "terraced-house")
	if files[plot.File] != nil {
		t.Fatal("this house has a plot")
	}
	edit := func(args string) *Result {
		t.Helper()
		r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", By: "Ada", Time: "2026-12-24T03:00:00Z", Confirmed: true, Args: []byte(args)}})
		if err != nil {
			t.Fatal(err)
		}
		files = r.Files
		return r
	}
	edit(`{"operations": [
		{"op": "add", "kind": "point", "in": "plot", "values": {"id": "p-u1", "kind": "site", "label": "U1"}},
		{"op": "add", "kind": "point", "in": "plot", "values": {"id": "p-u2", "kind": "site", "label": "U2"}},
		{"op": "add", "kind": "element", "values": {"id": "e-low-wall", "type": "site:garden_wall", "line": ["p-u1", "p-u2"]}}]}`)
	if text := string(files[plot.File]); !strings.Contains(text, "e-low-wall") || !strings.Contains(text, "p-u2") {
		t.Fatalf("%s", text)
	}
	r := edit(`{"operations": [{"op": "set", "kind": "element", "id": "e-low-wall", "values": {"name": "Low wall"}}]}`)
	var c Change
	if err := json.Unmarshal(r.Answer, &c); err != nil || len(c.Difference.Changed) != 1 {
		t.Errorf("%v %s", err, r.Answer)
	}
	edit(`{"operations": [
		{"op": "add", "kind": "point", "in": "plot", "values": {"id": "p-u3", "kind": "site", "label": "U3"}},
		{"op": "add", "kind": "point", "in": "plot", "values": {"id": "p-u4", "kind": "site", "label": "U4"}},
		{"op": "add", "kind": "element", "values": {"id": "e-few", "type": "site:steps", "outline": ["p-u1", "p-u2", "p-u3", "p-u4"]}}]}`)
	_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", By: "Ada", Time: "2026-12-24T03:00:00Z", Confirmed: true,
		Args: []byte(`{"operations": [{"op": "set_properties", "id": "e-few", "values": {"site.since": "2026-12-25"}}]}`)}})
	if err == nil || !strings.Contains(err.Error(), "still to come") {
		t.Errorf("steps since a day to come: %v", err)
	}
}
