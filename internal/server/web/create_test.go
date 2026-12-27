package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey/program"
	"github.com/layer87-labs/nosquare/skill"
)

func (b *browser) mayCreate(buildings ...string) *ai {
	b.i.t.Helper()
	form := []string{"request", b.i.ask().Encode(), "decision", "allow", "write", "on", "create", "on"}
	for _, id := range buildings {
		form = append(form, "building", id)
	}
	t := b.i.exchange(back(b.i.t, b.post("/oauth/authorize", form...)).Get("code"))
	if t.Access == "" {
		b.i.t.Fatalf("no token: %s", t.Error)
	}
	return b.i.ai("/mcp", t.Access)
}

func planOfTheGuide(t *testing.T) string {
	guide, err := skill.Files.ReadFile("nosquare/drawings.md")
	if err != nil {
		t.Fatal(err)
	}
	_, plan, _ := strings.Cut(string(guide), "```yaml\n")
	plan, _, _ = strings.Cut(plan, "```")
	return plan
}

func TestStartInTheBrowser(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	a := ada.post("/buildings/new/empty", "name", `Haus "Mühle"`, "storeys", "2", "basement", "on", "language", "de")
	if a.Status != http.StatusSeeOther {
		t.Fatalf("%d %.300s", a.Status, a.Body)
	}
	if page := ada.get(a.Location); page.Status != http.StatusOK || !strings.Contains(page.Body, "Your first three steps") || strings.Contains(page.Body, "<nosquare-viewer") {
		t.Errorf("the page of an empty building: %d", page.Status)
	}
	if n := i.count(`select (summary->>'storeys')::int from versions v join buildings b on b.head_version_id = v.id where b.name = 'Haus "Mühle"'`); n != 3 {
		t.Errorf("%d storeys", n)
	}
	if page := ada.get(a.Location + "/sheets"); page.Status != http.StatusOK || !strings.Contains(page.Body, "has no rooms yet") {
		t.Errorf("sheets: %d", page.Status)
	}
	if page := ada.get(a.Location + "/sheets/pdf"); page.Status != http.StatusUnprocessableEntity {
		t.Errorf("a sheet of nothing: %d", page.Status)
	}
	if a := ada.post("/buildings/new/empty", "name", "", "storeys", "1"); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("no name: %d", a.Status)
	}
	ownerExec(i, `update accounts set building_limit = 1`)
	if a := ada.post("/buildings/new/empty", "name", "Second", "storeys", "1"); a.Status != http.StatusForbidden || i.count(`select count(*) from buildings`) != 1 {
		t.Errorf("over the limit: %d", a.Status)
	}
}

// From nothing to a building with rooms and a sheet to measure with, by an AI client.
func TestCreateByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	if page := ada.get("/oauth/authorize?" + i.ask().Encode()); !strings.Contains(page.Body, `name="create" value="on">`) {
		t.Error("the permission is not offered, or is ticked already")
	}
	ai := ada.mayCreate() // has no building at all
	if got := strings.Join(ai.tools(), " "); !strings.Contains(got, "create_building") || !strings.Contains(got, "enter_plan") {
		t.Errorf("tools: %s", got)
	}
	made := ai.must("create_building", map[string]any{"name": "Mill", "language": "en", "storeys": 1})
	house, head := at(made, "building.id"), at(made, "head_version.id")
	if at(made, "link") != i.URL+"/buildings/"+house.(string) {
		t.Errorf("link: %v", at(made, "link"))
	}
	plan := map[string]any{"building_id": house, "base_version": head, "message": "Ground floor", "plan": planOfTheGuide(t)}
	preview := ai.must("enter_plan", plan)
	if at(preview, "result.after.rooms") != 2.0 || at(preview, "head_version.id") != head {
		t.Errorf("preview: %v", preview)
	}
	plan["confirm"] = preview["confirm"]
	if done := ai.must("enter_plan", plan); at(done, "result.applied") != true || at(done, "head_version.number") != 2.0 {
		t.Errorf("done: %v", done)
	}
	ada.pdf("/buildings/" + house.(string) + "/sheets/pdf")
	// and a roof on it, in one step that is shown first; the page Roof knows it afterwards
	read := map[string]any{"building_id": house, "part": "roof"}
	if part := ai.must("read_model", read); len(at(part, "result.sides").([]any)) != 4 {
		t.Errorf("%v", part)
	}
	roof := map[string]any{"building_id": house, "base_version": at(ai.must("read_model", read), "head_version.id"), "operations": []any{map[string]any{"op": "roof", "roof": map[string]any{
		"shape": "hip", "heights": "outside", "values": map[string]any{"eaves": map[string]any{"value": 3000, "source": "plan"}, "pitch": map[string]any{"value": 35, "source": "plan"}}}}}}
	preview = ai.must("edit_model", roof)
	if at(preview, "result.roof.args.shape") != "hip" || !strings.Contains(fmt.Sprint(at(preview, "result.remarks")), "overhang is not known") || strings.Contains(ada.get("/buildings/"+house.(string)+"/roof").Body, "Hipped roof</h2>") {
		t.Errorf("%v", preview)
	}
	roof["confirm"] = preview["confirm"]
	if done := ai.must("edit_model", roof); at(done, "result.applied") != true {
		t.Errorf("%v", done)
	}
	// what it is clad with is asked for and entered the same way
	part := ai.must("read_model", read)
	look := at(part, "result.looks").([]any)[0]
	edges := at(look, "edges").([]any)
	if len(edges) != 4 || at(edges[0], "kind") != "eaves" {
		t.Fatalf("%v", look)
	}
	clad := map[string]any{"building_id": house, "base_version": at(part, "head_version.id"), "operations": []any{map[string]any{"op": "set", "kind": "element", "id": at(look, "roof"), "values": map[string]any{
		"covering_color": "anthracite", "trims": []any{map[string]any{"edge": at(edges[0], "edge"), "front": "metal"}}}}}}
	clad["confirm"] = ai.must("edit_model", clad)["confirm"]
	ai.must("edit_model", clad)
	if look = at(ai.must("read_model", read), "result.looks").([]any)[0]; at(look, "color") != "anthracite" || at(at(look, "edges").([]any)[0], "own.front") != "metal" {
		t.Errorf("%v", look)
	}
	if page := ada.get("/buildings/" + house.(string) + "/roof?change=1"); !strings.Contains(page.Body, `name="pitch" value="35"`) {
		t.Errorf("%s", page.Body)
	}
	if n := i.count(`select count(*) from building_members m join accounts a on a.id = m.account_id where a.email = 'ada@example.org' and m.role = 'owner' and m.building_id = $1`, house); n != 1 {
		t.Error("the building does not belong to the person")
	}
	other, _ := ada.create("other")
	if list := ai.must("list_buildings", nil); len(list["buildings"].([]any)) != 1 {
		t.Errorf("the connection sees more than it has made: %v (%s)", list, other)
	}
	ownerExec(i, `update accounts set building_limit = 2`)
	if _, problem := ai.call("create_building", map[string]any{"name": "Third"}); !strings.HasPrefix(problem, "E_QUOTA_BUILDINGS") {
		t.Errorf("over the limit: %s", problem)
	}
}

// Threat: a connection that takes more than it was given.
func TestCreateNeedsItsOwnPermission(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	ai := ada.connect(true, house)
	if strings.Contains(strings.Join(ai.tools(), " "), "create_building") {
		t.Error("the tool is offered")
	}
	if _, problem := ai.call("create_building", map[string]any{"name": "X"}); problem == "" {
		t.Error("created without permission")
	}
	if a := ada.post("/oauth/authorize", "request", i.ask().Encode(), "decision", "allow", "create", "on"); a.Status != http.StatusBadRequest || !strings.Contains(a.Body, "needs “Change” as well") {
		t.Errorf("create without change: %d", a.Status)
	}
	if n := i.count(`select count(*) from buildings`); n != 1 {
		t.Errorf("%d buildings", n)
	}
}

// After a problem the ticks are still there. Threat: a link that opens the page with permissions ticked already.
func TestConsentKeepsTicks(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	other, _ := ada.create("Other")
	tick := func(name, value string, on bool) string {
		if on {
			return `name="` + name + `" value="` + value + `" checked>`
		}
		return `name="` + name + `" value="` + value + `">`
	}
	page := ada.post("/oauth/authorize", "request", i.ask().Encode(), "decision", "allow", "create", "on", "building", house)
	for _, want := range []string{tick("create", "on", true), tick("write", "on", false), tick("building", house, true), tick("building", other, false)} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("after a problem: no %s", want)
		}
	}
	page = ada.get("/oauth/authorize?" + i.ask().Encode() + "&write=on&create=on&building=" + house)
	for _, want := range []string{tick("create", "on", false), tick("write", "on", false), tick("building", house, false)} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("from a link: no %s", want)
		}
	}
}

// Two buildings made from the same plan have the same names for everything, but every sheet belongs to one of them.
func TestSheetOfATwinIsRefused(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	ai := ada.mayCreate()
	house := func() string {
		made := ai.must("create_building", map[string]any{"name": "House", "language": "en"})
		id := at(made, "building.id").(string)
		plan := map[string]any{"building_id": id, "base_version": at(made, "head_version.id"), "message": "x", "plan": planOfTheGuide(t)}
		plan["confirm"] = ai.must("enter_plan", plan)["confirm"]
		ai.must("enter_plan", plan)
		return "/buildings/" + id + "/sheets"
	}
	one, two := house(), house()
	sheet := ada.pdf(one + "/pdf?everything=on")
	_, after, _ := strings.Cut(string(sheet), "/T (distance|")
	name, _, _ := strings.Cut(after, ")")
	filled := program.Fill(t, sheet, map[string]string{"distance|" + name: "300"})
	for path, status := range map[string]int{one: 200, two: 422} {
		if a := ada.upload(path, filled, "date", "2026-12-22"); a.Status != status {
			t.Errorf("%s: %d, want %d", path, a.Status, status)
		}
	}
}

// A plan can be looked at before there is a building, also by a client that may only read. Nothing is stored.
func TestCheckAPlanWithoutABuilding(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	everything := `select (select count(*) from buildings) + (select count(*) from versions) + (select count(*) from blobs) + (select count(*) from confirmations)`
	before := i.count(everything)
	reader, plan := ada.connect(false, house), planOfTheGuide(t)
	for name, ai := range map[string]*ai{"reads": reader, "has no building": ada.mayCreate()} {
		a := ai.must("check_plan", map[string]any{"plan": plan})
		if rooms, _ := at(a, "result.plan.rooms").([]any); len(rooms) == 0 || at(a, "confirm") != nil || !strings.Contains(at(a, "remark").(string), "Nothing is stored") {
			t.Errorf("%s: %v", name, a)
		}
		_, said := ai.call("check_plan", map[string]any{"plan": strings.Replace(strings.Replace(plan, "draft: 1", "draft: 1\ncolour: red", 1), "span: [", "span: [Q9, ", 1)})
		if !strings.Contains(said, "colour") {
			t.Errorf("%s: %s", name, said)
		}
	}
	// Threat: somebody brings more than an upload may hold
	if _, said := reader.call("check_plan", map[string]any{"plan": "draft: 1\n#" + strings.Repeat("a", 3<<20)}); !strings.Contains(said, "Too Large") {
		t.Errorf("a sheet of 3 MB: %.200s", said)
	}
	if n := i.count(everything); n != before {
		t.Errorf("%d rows more than before", n-before)
	}
}
