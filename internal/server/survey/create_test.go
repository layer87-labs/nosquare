package survey

import (
	"encoding/json"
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
