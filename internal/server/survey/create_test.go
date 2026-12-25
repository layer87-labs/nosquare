package survey

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/skill"
	"github.com/layer87-labs/nosquare/todo"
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
		len(p.Openings) != 2 || *p.Openings[0].Width != 885 || len(p.Openings[0].Rooms) != 2 || len(p.Openings[1].Rooms) != 1 || len(p.Notices) == 0 || p.Questions == "" || len(preview.Entries) != 1 {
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

func onTheList(t *testing.T, p *Pool, files map[string][]byte) []todo.Item {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolTodo, Args: []byte(`{"state":"all"}`), Language: "en"})
	var a TodoAnswer
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	return a.Entries
}

// The questions of a drawing get onto the to-do list together with it, once, however often it is entered.
func TestQuestionsOfAPlanAreOnTheList(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "Haus"}`)
	plan := func(revision, clear string, questions ...string) []byte {
		quoted, _ := json.Marshal(questions)
		args, _ := json.Marshal(PlanArgs{Replace: true, Plan: "draft: 1\ndrawing: {number: g, revision: " + revision + ", issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [W, A, B, E], values: [300, 4000, 300]}\n  - {axis: y, marks: [S, K, N, O], values: [300, 3000, 300]}\n" +
			"walls:\n  - {id: outer, thickness: 300}\nstoreys:\n  - {id: ground, elevation: 0, " + clear + "outline: {box: [W, S, E, O]}, rooms: [{id: hall, name: Hall, box: [A, K, B, N]}]}\nquestions: " + string(quoted) + "\n"})
		return args
	}
	enter := func(files map[string][]byte, args []byte) (map[string]any, map[string][]byte) {
		t.Helper()
		answer, r := asked(t, p, files, Tool{Name: ToolPlan, Args: args, Language: "en", Confirmed: true, Via: "ai"})
		return answer, r.Files
	}
	is := func(files map[string][]byte, want ...string) []todo.Item {
		t.Helper()
		list, got := onTheList(t, p, files), []string{}
		for _, x := range list {
			got = append(got, fmt.Sprintf("%d %s %s", x.Number, x.Now, x.Text))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("the list has %q, want %q", got, want)
		}
		return list
	}
	answer, files := enter(files, plan("a", "", "Is there a door?", "How high is it?", "How high is it?", " "))
	expect(t, answer, "entries.0", 1, "entries.1", 2, "entries.2", nil)
	list := is(files, "1 open Is there a door?", "2 open How high is it?")
	if e := list[0]; e.Kind != "question" || e.By != "Ada" || e.ChangedVia != "ai" || !strings.HasPrefix(e.Finding, "f-open-question-o-drawing-g-a-") {
		t.Errorf("%+v", e)
	}
	// the rows move down by one, and a question is gone: the other one stays the same entry
	answer, files = enter(files, plan("a", "clear_height: 2500, ", "How high is it?"))
	expect(t, answer, "entries.0", nil, "remarks.0", "the drawing no longer asks this, so it is cleared on the to-do list: 1")
	is(files, "1 cleared Is there a door?", "2 open How high is it?")
	// a question that takes the row of another one
	_, files = enter(files, plan("a", "clear_height: 2500, ", "Which floor?"))
	list = is(files, "1 cleared Is there a door?", "2 cleared How high is it?", "3 open Which floor?")
	if list[1].Finding != "" {
		t.Errorf("an entry follows a question it is not about: %+v", list[1])
	}
	// a question that comes back is open again, one that somebody has answered stays answered
	_, r := asked(t, p, files, Tool{Name: ToolEntry, Args: []byte(`{"number": 3, "state": "cleared", "answer": "The upper one."}`), Language: "en", Confirmed: true})
	_, files = enter(r.Files, plan("a", "", "Is there a door?", "Which floor?"))
	is(files, "1 cleared Is there a door?", "2 cleared How high is it?", "3 cleared Which floor?", "4 open Is there a door?")
	// so it is when the next revision asks the same
	_, files = enter(files, plan("b", "", "Which floor?"))
	is(files, "1 cleared Is there a door?", "2 cleared How high is it?", "3 cleared Which floor?", "4 open Is there a door?")
	// Threat: a sheet that fills the list
	var many []string
	for n := range 70 {
		many = append(many, fmt.Sprintf("Question %d?", n))
	}
	many[0] = strings.Repeat("ä", 5000)
	answer, files = enter(files, plan("c", "", many...))
	if entries, _ := pick(answer, "entries").([]any); len(entries) != 50 || !strings.Contains(fmt.Sprint(answer["remarks"]), "left with the drawing only: 20") {
		t.Errorf("%d entries, remarks %v", len(entries), answer["remarks"])
	}
	if list := onTheList(t, p, files); len(list) != 54 || len([]rune(list[4].Text)) != 4000 {
		t.Errorf("%d entries", len(list))
	}
}

// A question that a person has settled does not come back when a drawing drops it and asks again, and one that a person
// wrote down is not asked twice.
func TestSettledQuestionsStaySettled(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "Haus"}`)
	do := func(tool, args string) {
		t.Helper()
		_, r := asked(t, p, files, Tool{Name: tool, Args: []byte(args), Language: "de", Confirmed: true, Via: "ai"})
		files = r.Files
	}
	enter := func(drawing, storey string, questions ...string) {
		t.Helper()
		quoted, _ := json.Marshal(questions)
		args, _ := json.Marshal(PlanArgs{Replace: true, Plan: "draft: 1\ndrawing: {number: " + drawing + ", issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [W, A, B, E], values: [300, 4000, 300]}\n  - {axis: y, marks: [S, K, N, O], values: [300, 3000, 300]}\n" +
			"walls:\n  - {id: outer, thickness: 300}\nstoreys:\n  - {id: " + storey + ", outline: {box: [W, S, E, O]}, rooms: [{id: hall-" + drawing + ", name: Hall, box: [A, K, B, N]}]}\nquestions: " + string(quoted) + "\n"})
		do(ToolPlan, string(args))
	}
	is := func(when string, want ...string) {
		t.Helper()
		var got []string
		for _, x := range onTheList(t, p, files) {
			got = append(got, fmt.Sprintf("%d %s %s", x.Number, x.Now, x.Text))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: the list has %q, want %q", when, got, want)
		}
	}
	do(ToolEntry, `{"new": [{"kind": "question", "text": "Own?"}]}`)
	enter("g", "ground, elevation: 0", "Drop?", "Clear?", "Own?", "Open?")
	is("entered", "1 open Own?", "2 open Drop?", "3 open Clear?", "4 open Open?")
	enter("g", "ground, elevation: 0", "Open?", "Own?", "Clear?", "Drop?")
	is("in another order", "1 open Own?", "2 open Drop?", "3 open Clear?", "4 open Open?")
	do(ToolEntry, `{"number": 2, "state": "dropped"}`)
	do(ToolEntry, `{"number": 3, "state": "cleared"}`)
	enter("g", "ground, elevation: 0", "Own?")
	enter("g", "ground, elevation: 0", "Drop?", "Clear?", "Own?", "Open?")
	is("asked again", "1 open Own?", "2 dropped Drop?", "3 cleared Clear?", "4 cleared Open?", "5 open Open?")
	enter("h", "upper, elevation: 3000", "Open?")
	is("asked by another drawing", "1 open Own?", "2 dropped Drop?", "3 cleared Clear?", "4 cleared Open?", "5 open Open?", "6 open Open?")
	enter("h", "upper, elevation: 3000", "Other?")
	is("only the other drawing asks", "1 open Own?", "2 dropped Drop?", "3 cleared Clear?", "4 cleared Open?", "5 open Open?", "6 cleared Open?", "7 open Other?")
}

// A plan is checked without a building, within the limits of an upload, and nothing comes back that could be stored.
func TestCheckPlan(t *testing.T) {
	guide, err := skill.Files.ReadFile("nosquare/drawings.md")
	if err != nil {
		t.Fatal(err)
	}
	_, example, _ := strings.Cut(string(guide), "```yaml\n")
	example, _, _ = strings.Cut(example, "```")
	check := func(l Limits, plan string) (*Result, error) {
		args, _ := json.Marshal(CheckPlanArgs{plan})
		return pool(l).Derive(t.Context(), "ada", Input{Tool: &Tool{Name: ToolCheckPlan, Args: args, Language: "en", Confirmed: true}})
	}
	r, err := check(usual(), example)
	if err != nil {
		t.Fatal(err)
	}
	var a PlanChecked
	if err := json.Unmarshal(r.Answer, &a); err != nil || len(a.Plan.Rooms) == 0 || len(a.Plan.Openings) == 0 {
		t.Errorf("%v: %s", err, r.Answer)
	}
	if len(r.Files) > 0 || r.Geometry != nil {
		t.Error("the answer holds a building")
	}
	// a chain that does not add up to the total printed beside it is told here, not only when the plan is entered
	if strings.Count(example, "total: 5600") != 1 {
		t.Fatal("the example has changed")
	}
	if len(a.Findings.Opened) != 0 {
		t.Errorf("the example: %+v", a.Findings.Opened)
	}
	wrong := strings.Replace(example, "total: 5600", "total: 5700", 1)
	if r, err = check(usual(), wrong); err != nil {
		t.Fatal(err)
	}
	var here PlanChecked
	var there Change
	if err := json.Unmarshal(r.Answer, &here); err != nil {
		t.Fatal(err)
	}
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House"}`)
	args, _ := json.Marshal(PlanArgs{Plan: wrong})
	if r, err = p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolPlan, Args: args, Language: "en"}}); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(r.Answer, &there); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(here.Findings.Opened), "5700") || !reflect.DeepEqual(here.Findings, there.Findings) {
		t.Errorf("check_plan: %+v\nenter_plan: %+v", here.Findings, there.Findings)
	}
	small := usual()
	small.Bytes = 1000
	if _, err := check(small, example); fault.CodeOf(err) != fault.Limit {
		t.Errorf("a sheet over the limit: %v", err)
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
	if _, err := enter("og"); fault.CodeOf(err) != fault.Ref || !strings.Contains(err.Error(), "Without rooms so far: basement, ground, upper.") {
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
