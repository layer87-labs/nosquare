package survey

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/skill"
)

func created(t *testing.T, p *Pool, args string) (map[string][]byte, *Result) {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Tool: &Tool{Name: ToolCreate, Language: "de", Args: []byte(args)}})
	if err != nil {
		t.Fatal(err)
	}
	return r.Files, r
}

func TestNewBuilding(t *testing.T) {
	p := pool(usual())
	files, r := created(t, p, `{"name": "Haus: \"Mühle\"\n# x", "storeys": 3, "basement": true}`)
	if r.Summary.Name != "Haus: \"Mühle\"\n# x" || r.Summary.Storeys != 4 || r.Summary.Rooms != 0 {
		t.Errorf("%+v", r.Summary)
	}
	outline, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolOutline, Language: "de"}})
	if err != nil {
		t.Fatal(err)
	}
	var list []OutlineStorey
	if err := json.Unmarshal(outline.Answer, &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range list {
		names = append(names, s.ID+"="+s.Name)
	}
	if got := strings.Join(names, " "); got != "s-basement=Keller s-ground=Erdgeschoss s-upper=1. Obergeschoss s-upper-2=2. Obergeschoss" {
		t.Errorf("storeys: %s", got)
	}
	for _, args := range []string{`{"name": ""}`, `{"name": "x", "storeys": 13}`} {
		if _, err := p.Derive(t.Context(), "ada", Input{Tool: &Tool{Name: ToolCreate, Args: []byte(args)}}); fault.CodeOf(err) != fault.Usage {
			t.Errorf("%s: %v", args, err)
		}
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolSheet, Args: []byte(`{}`)}}); fault.CodeOf(err) != fault.Empty {
		t.Errorf("a sheet without rooms: %v", err)
	}
}

// The example of the guide is what an AI starts from, so it has to work, in a building that has just been created.
func TestPlanOfTheGuide(t *testing.T) {
	guide, err := skill.Files.ReadFile("nosquare/drawings.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, _ := strings.Cut(string(guide), "```yaml\n")
	example, _, _ = strings.Cut(example, "```")
	p := pool(usual())
	files, _ := created(t, p, `{"name": "Haus", "storeys": 2, "basement": true}`)
	args, _ := json.Marshal(PlanArgs{Plan: example})
	answer, _ := asked(t, p, files, Tool{Name: ToolPlan, Args: args, Language: "de"})
	expect(t, answer, "needs_confirmation", true, "before.rooms", 0, "after.rooms", 2, "after.storeys", 3)
	raw, _ := json.Marshal(answer)
	var preview Change
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	if p := preview.Plan; p == nil || len(p.Rooms) != 2 || p.Rooms[0].Name != "Living room" || p.Rooms[0].Width != 3970 || p.Rooms[0].Depth == 0 || p.Rooms[0].Height != 2505 ||
		len(p.Openings) != 2 || *p.Openings[0].Width != 885 || len(p.Openings[0].Rooms) != 2 || len(p.Openings[1].Rooms) != 1 || len(p.Notices) == 0 || p.Questions == "" {
		t.Errorf("%+v", p)
	}
	answer, r := asked(t, p, files, Tool{Name: ToolPlan, Args: args, Language: "de", Confirmed: true})
	expect(t, answer, "needs_confirmation", false)
	// a corrected drawing shows what changes, not only what is new
	wider := strings.NewReplacer("revision: a", "revision: b", "[300, 4000, 175, 3000, 300], total: 7775", "[300, 4500, 175, 2500, 300], total: 7775").Replace(example)
	second, _ := json.Marshal(PlanArgs{Plan: wider, Replace: true})
	corrected, _ := asked(t, p, r.Files, Tool{Name: ToolPlan, Args: second, Language: "de"})
	raw, _ = json.Marshal(corrected)
	preview = Change{}
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	if p := preview.Plan; len(p.Rooms) != 2 || p.Rooms[0].Before == nil || p.Rooms[0].Before.Width != 3970 || p.Rooms[0].Width != 4470 || p.Unchanged != 2-len(p.Openings) {
		t.Errorf("%+v", p)
	}
	sheet, document := paper(t, p, r.Files, `{}`)
	if sheet.Fields < 20 || len(document) == 0 {
		t.Errorf("%d fields", sheet.Fields)
	}
	// the first room measured on site; the one next door still has its area from the plan, whatever the door is known by
	_, measured := asked(t, p, r.Files, Tool{Name: ToolAdd, Language: "de", Confirmed: true, Args: []byte(`{"observations":[{"kind":"distance","from":"p-living-1","to":"p-living-2","value":3975,"instrument":"laser"}]}`)})
	counted, _ := asked(t, p, measured.Files, Tool{Name: ToolQuantities, Args: []byte(`{"group":"surfaces"}`), Language: "de"})
	if text, _ := json.Marshal(counted); strings.Contains(string(text), "Bodenfläche: Fläche nicht erfasst") || !strings.Contains(string(text), "Küche") && !strings.Contains(string(text), "Kitchen") {
		t.Errorf("%s", text)
	}
	// a door that only moves is a change too
	moved := strings.NewReplacer("revision: a", "revision: b", `"K+500"`, `"K+900"`, `"K+1385"`, `"K+1785"`).Replace(example)
	third, _ := json.Marshal(PlanArgs{Plan: moved, Replace: true})
	shifted, _ := asked(t, p, r.Files, Tool{Name: ToolPlan, Args: third, Language: "de"})
	raw, _ = json.Marshal(shifted)
	preview = Change{}
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	if p := preview.Plan; len(p.Rooms) != 0 || len(p.Openings) != 1 || p.Openings[0].ID != "op-door" || math.Abs(p.Openings[0].From[1]-p.Openings[0].Before.From[1]) != 400 || p.Unchanged != 3 {
		t.Errorf("%+v", p)
	}
	for name, plan := range map[string]string{"no YAML": "{", "not closed": strings.Replace(example, "box: [A, K, B, N]", "box: [A, K, Q, N]", 1), "bomb": "a: &a [x,x]\nb: &b [*a,*a]\n"} {
		args, _ := json.Marshal(PlanArgs{Plan: plan})
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolPlan, Args: args}}); fault.CodeOf(err) == "" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A building that began empty has no lines. An AI client starts them, puts the box on a wall and says what is in it.
func TestFirstLinesOfANewBuilding(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "Haus", "storeys": 2}`)
	plan, _ := json.Marshal(PlanArgs{Plan: "draft: 1\ndrawing: {number: g, title: g, issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [W, A, B, E], values: [300, 4000, 300]}\n  - {axis: y, marks: [S, K, N, O], values: [300, 3000, 300]}\n" +
		"walls:\n  - {id: outer, thickness: 300}\nstoreys:\n  - id: ground\n    elevation: 0\n    clear_height: 2500\n    outline: {box: [W, S, E, O]}\n    rooms:\n      - {id: hall, name: Hall, box: [A, K, B, N]}\n"})
	_, r := asked(t, p, files, Tool{Name: ToolPlan, Args: plan, Language: "en", Confirmed: true})
	change := edits(`{"op": "add", "kind": "system", "values": {"id": "sys-supply", "type": "elec:supply", "name": "Supply"}},
		{"op": "add", "kind": "node", "in": "sys-supply", "values": {"id": "n-board", "type": "elec:board", "name": "Box", "ports": [{"id": "out", "role": "out"}], "placement": {"host": {"room": "r-hall", "edge": ["p-hall-1", "p-hall-2"]}, "anchor": "p-hall-1"}}}`)
	change.Confirmed = true
	answer, r := asked(t, p, r.Files, change)
	expect(t, answer, "needs_confirmation", false)
	board, _ := json.Marshal(map[string]any{"board": "Box", "devices": []any{
		map[string]any{"kind": "rcd", "label": "Q1", "poles": 3, "neutral": true}, map[string]any{"kind": "rcd", "label": "Q2", "poles": 3, "neutral": true},
		map[string]any{"kind": "breaker", "label": "F1", "poles": 3}, map[string]any{"kind": "breaker", "label": "F2", "poles": 3}, map[string]any{"kind": "breaker", "label": "F3"}}})
	answer, r = asked(t, p, r.Files, Tool{Name: ToolBoard, Args: board, Language: "en", Confirmed: true})
	// twelve modules a row: 4 + 4 + 3, then the next row
	expect(t, answer, "box.rows", 2, "devices.2.device.row", 1, "devices.2.device.slot", 9, "devices.3.device.row", 2, "devices.3.device.slot", 1, "devices.4.device.row", 2, "devices.4.device.slot", 4)
	// a box that is recorded does not grow by itself: what does not fit is named
	more, _ := json.Marshal(map[string]any{"board": "Box", "devices": []any{map[string]any{"kind": "rcd", "label": "Q3", "row": 2, "poles": 3, "neutral": true}, map[string]any{"kind": "rcd", "label": "Q4", "poles": 3, "neutral": true}, map[string]any{"kind": "breaker", "label": "F4"}}})
	answer, _ = asked(t, p, r.Files, Tool{Name: ToolBoard, Args: more, Language: "en"})
	if text, _ := json.Marshal(answer); fmt.Sprint(pick(answer, "box.rows")) != "2" || !strings.Contains(string(text), "F4 lies beyond the box of 2 rows") {
		t.Errorf("%s", text)
	}
	for operation, code := range map[string]fault.Code{
		`{"op": "add", "kind": "system", "values": {"id": "sys-supply", "type": "elec:supply", "name": "Again"}}`:                         fault.Exists,
		`{"op": "add", "kind": "system", "values": {"id": "sys-../../nosquare", "type": "elec:supply", "name": "Out"}}`:                   fault.Usage, // Threat: a path
		`{"op": "add", "kind": "system", "values": {"id": "sys-` + strings.Repeat("a", 61) + `", "type": "elec:supply", "name": "Long"}}`: fault.Usage,
		`{"op": "remove", "kind": "system", "id": "sys-supply"}`:                                                                          fault.Usage,
	} {
		tool := edits(operation)
		if _, err := p.Derive(t.Context(), "ada", Input{Files: r.Files, Tool: &tool}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", operation, err)
		}
	}
}

// The first plan of a new building is the one of its upper floor. No storey that the person has asked for goes away.
func TestPlanOfTheUpperFloorFirst(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "Haus", "storeys": 2, "basement": true}`)
	enter := func(id string) (*Result, error) {
		args, _ := json.Marshal(PlanArgs{Plan: "draft: 1\ndrawing: {number: g, issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [A, B], values: [4000]}\n  - {axis: y, marks: [K, N], values: [3000]}\n" +
			"walls:\n  - {id: outer, thickness: 300}\nstoreys:\n  - {id: " + id + ", elevation: 2800, rooms: [{id: hall, name: Hall, box: [A, K, B, N]}]}\n"})
		return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolPlan, Args: args, Language: "en", Confirmed: true}})
	}
	if _, err := enter("og"); fault.CodeOf(err) != fault.Ref || !strings.Contains(err.Error(), "storeys without rooms: basement, ground, upper.") {
		t.Errorf("an unknown storey: %v", err)
	}
	r, err := enter("upper")
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Storeys != 3 || r.Summary.Rooms != 1 || !strings.Contains(string(r.Files["model/building.yaml"]), `storey: "s-ground"`) {
		t.Errorf("%+v\n%s", r.Summary, r.Files["model/building.yaml"])
	}
}
