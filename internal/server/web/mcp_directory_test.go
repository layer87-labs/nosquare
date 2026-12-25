package web_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// orders are words with which a text tells a model how to behave instead of what a tool does. Directories of connectors
// refuse such descriptions. Advice belongs into the answer of a tool or into the guide.
var orders = regexp.MustCompile(`(?i)\b(never|always|must|you|your|do not|don't|tell|ask|pass on|make sure|say (so|that|it)|show that|read the guide)\b`)

func TestToolsAreDescribedForADirectory(t *testing.T) {
	i := start(t)
	i.publish()
	ai := i.person("ada@example.org").mayCreate()
	list, err := ai.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	reading := strings.Fields(readTools)
	reading = slices.DeleteFunc(reading, func(name string) bool { return name == "sheet_link" }) // keeps a record, see below
	if len(list.Tools) != len(strings.Fields(writeTools))+1 {
		t.Errorf("%d tools", len(list.Tools))
	}
	if found := orders.FindString(ai.InitializeResult().Instructions); found != "" {
		t.Errorf("the instructions order: %q", found)
	}
	for _, tool := range list.Tools {
		if len(tool.Name) > 64 || tool.Title == "" || tool.Description == "" {
			t.Errorf("%s: name, title or description", tool.Name)
		}
		if found := orders.FindString(tool.Description); found != "" {
			t.Errorf("%s orders: %q", tool.Name, found)
		}
		var schema any
		data, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		for _, text := range described(schema) {
			if found := orders.FindString(text); found != "" {
				t.Errorf("%s orders: %q in %q", tool.Name, found, text)
			}
		}
		hints := tool.Annotations
		if hints == nil || hints.Title == "" || hints.DestructiveHint == nil {
			t.Errorf("%s has no hints", tool.Name)
			continue
		}
		// everything that writes can replace or remove something, but for a new building
		reads := slices.Contains(reading, tool.Name)
		if hints.ReadOnlyHint != reads || *hints.DestructiveHint != (!reads && tool.Name != "create_building") {
			t.Errorf("%s: read only %v, destructive %v", tool.Name, hints.ReadOnlyHint, *hints.DestructiveHint)
		}
	}
}

// described are all descriptions in a schema.
func described(schema any) (texts []string) {
	switch v := schema.(type) {
	case map[string]any:
		if text, ok := v["description"].(string); ok {
			texts = append(texts, text)
		}
		for _, x := range v {
			texts = append(texts, described(x)...)
		}
	case []any:
		for _, x := range v {
			texts = append(texts, described(x)...)
		}
	}
	return texts
}

// The hint of sheet_link says that it keeps something. A connection that may only read has it as before, and the building
// stays as it is.
func TestSheetLinkOfAReadOnlyConnection(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, head := ada.create("detached-house")
	ai := ada.connect(false, house)
	list, err := ai.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	n := slices.IndexFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == "sheet_link" })
	if n < 0 || list.Tools[n].Annotations.ReadOnlyHint {
		t.Fatalf("sheet_link: %d", n)
	}
	if a := ai.must("sheet_link", map[string]any{"building_id": house}); a["link"] == nil {
		t.Errorf("no link: %v", a)
	}
	if at(ai.must("list_buildings", nil), "buildings.0.head_version") != head {
		t.Error("the sheet made a version")
	}
}

// What a description no longer orders to say, the answer says itself: that it is computed this way at present, that nobody
// can rely on it and that a professional has to check it.
func TestEstimatesSayWhatTheyAre(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("house")
	ai := ada.connect(false, house)
	english := []string{"Rough estimate, the way Nosquare computes it at present", "Nobody can rely on it", "by a professional"}
	german := []string{"Grobe Schätzung, so wie Nosquare sie derzeit rechnet", "Darauf verlassen kann sich niemand", "von einer Fachkraft prüfen"}
	says := func(what, note string, parts []string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(note, part) {
				t.Errorf("%s does not say %q: %q", what, part, note)
			}
		}
	}
	for _, name := range []string{"heat_loss", "radio_coverage"} {
		note, _ := at(ai.must(name, map[string]any{"building_id": house}), "result.note").(string)
		says(name, note, english)
	}
	says("heat", heat.Note("de"), german)
	says("radio", survey.RadioNote("de"), german)
	note, _ := at(ai.must("read_plan", map[string]any{"building_id": house}), "result.note").(string)
	says("read_plan", note, []string{"A planning aid, not a design", "by a professional", "look for lines before you drill or dig"})
	guide, _ := at(ai.must("read_model", map[string]any{"part": "guide", "id": "estimates"}), "result.text").(string)
	says("the guide", guide, []string{"Name no costs", "Never fill in a value", "Never say that it is safe to dig"})
}

// Without a building a wrong part is still what is wrong.
func TestAnUnknownPartIsNamed(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("house")
	ai := ada.connect(false, house)
	for _, args := range []map[string]any{{"part": "cellar"}, {"part": "cellar", "building_id": house}} {
		if _, problem := ai.call("read_model", args); !strings.Contains(problem, `there is no part "cellar"`) || !strings.Contains(problem, "overview, storey") {
			t.Errorf("%v: %s", args, problem)
		}
	}
	if _, problem := ai.call("read_model", map[string]any{"part": "overview"}); !strings.Contains(problem, "no such building") {
		t.Errorf("a known part without a building: %s", problem)
	}
	for _, part := range []string{"overview", "storey", "object", "observations", "shutters", "roof", "roof_layers", "floor_layers", "objects", "properties", "schema", "types", "guide"} {
		if _, problem := ai.call("read_model", map[string]any{"part": part, "building_id": house}); strings.Contains(problem, "there is no part") {
			t.Errorf("%s: %s", part, problem)
		}
	}
}
