package survey

import (
	"encoding/json"
	"fmt"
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
		{"op": "add", "kind": "element", "values": {"id": "e-few", "type": "site:steps", "outline": ["p-u1", "p-u2", "p-u3", "p-u4"]}}],
		"observations": [{"kind": "offset", "at": "p-u1", "chord": ["p-ground-x1", "p-ground-x2"], "along": 12000, "value": -3000, "sigma": 20, "source": "survey"}, {"kind": "offset", "at": "p-u2", "chord": ["p-ground-x1", "p-ground-x2"], "along": 13000, "value": -3000, "sigma": 20, "source": "survey"}, {"kind": "offset", "at": "p-u3", "chord": ["p-ground-x1", "p-ground-x2"], "along": 13000, "value": -1000, "sigma": 20, "source": "survey"}, {"kind": "offset", "at": "p-u4", "chord": ["p-ground-x1", "p-ground-x2"], "along": 12000, "value": -1000, "sigma": 20, "source": "survey"}, {"kind": "level_transfer", "from": "p-u1", "to": "s-ground", "value": 300, "sigma": 20, "source": "survey"}]}`)
	// Threat: the day since when steps are there is written past the question what was measured on it.
	for name, args := range map[string]string{
		ToolEdit + " properties": `{"operations": [{"op": "set_properties", "id": "e-few", "values": {"site.since": "%s"}}]}`,
		ToolEdit + " set":        `{"operations": [{"op": "set", "kind": "element", "id": "e-few", "values": {"props": {"site.since": "%s"}}}]}`,
		ToolAdd + " rows":        `{"observations": [{"kind": "property", "target": "e-few", "param": "site.since", "value": "%s", "source": "statement"}]}`,
	} {
		tool, _, _ := strings.Cut(name, " ")
		for day, want := range map[string]string{"2026-12-25": "still to come", "2026-12-24": "was measured here at this time", "2026-12-20": ""} {
			_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: tool, Language: "en", By: "Ada", Time: "2026-12-24T03:00:00Z", Confirmed: true, Args: fmt.Appendf(nil, args, day)}})
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("%s, %s: %v", name, day, err)
			}
		}
	}
}
