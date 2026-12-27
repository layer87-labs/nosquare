package web_test

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestSolarPanelsInTheBrowserAndByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	path := "/buildings/" + house + "/solar"
	read := func() (page, head string) {
		t.Helper()
		a := ada.get(path)
		m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body)
		if a.Status != http.StatusOK || m == nil {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		return a.Body, m[1]
	}
	if a := eve.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, "<form method=\"post\" action=\""+path) || !strings.Contains(a.Body, "25 panels · 11.0 kWp") || !strings.Contains(a.Body, "read off a plan") {
		t.Fatalf("viewer: %d %s", a.Status, a.Body)
	}
	page, head := read()
	for _, want := range []string{"faces south-east", "Window south", "have not been looked at", "This is a size many panels have", `value="e-roof north"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	lay := []string{"head", head, "do", "lay", "side", "e-roof north", "width", "1000", "length", "1650", "power", "", "edge", "250", "gap", "20", "clearance", "150"}
	// Threat: a viewer plans.
	if a := eve.post(path, lay...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Fatalf("viewer writes: %d", a.Status)
	}
	if a := ada.post(path, lay...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// Threat: a lost update from a page that was open before.
	if a := ada.post(path, lay...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	page, head = read()
	if strings.Count(page, `<section class="card" id="e-`) != 2 || strings.Count(page, `class="big"`) != 3 || // each field has its sum, and all panels together
		!strings.Contains(page, "faces north-west") || !strings.Contains(page, "Fill another side") {
		t.Fatalf("no second field: %s", page)
	}
	if a := ada.postForm(path, url.Values{"head": {head}, "do": {"single"}, "id": {"e-solar-1"}, "take": {"1,1", "1,2"}}); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page, head = read()
	if !strings.Contains(page, "23 panels · 10.1 kWp") || !strings.Contains(page, `name="put" value="1,2"`) {
		t.Error("two panels were not left out", regexp.MustCompile(`class="big">[^<]*|name="put"[^>]*`).FindAllString(page, -1))
	}
	for what, values := range map[string][]string{
		"size":  {"do", "lay", "side", "e-roof north", "width", "wide", "length", "1650"},
		"tiny":  {"do", "lay", "side", "e-roof north", "width", "1", "length", "1650"},
		"side":  {"do", "lay", "side", "e-roof west", "width", "1000", "length", "1650"},
		"place": {"do", "single", "id", "e-solar-1", "take", "99,1"},
		"wall":  {"do", "remove", "id", "w-living-hall"},
	} {
		if a := ada.post(path, append([]string{"head", head}, values...)...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	// the flats next door take sun from the panels beside them
	if !strings.Contains(page, "lose less than 20 % of the direct sun") || !strings.Contains(page, "Flats next door · 14.0 m") || !strings.Contains(page, "A · 10.7 m · faces south-east") {
		t.Error("the page says nothing about the sun")
	}
	if a := ada.post(path, "head", head, "do", "remove", "id", "e-next-door"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read(); strings.Contains(page, "Flats next door") || !strings.Contains(page, "All panels lose less than 20 %") {
		t.Error("still shaded")
	}
	if a := ada.post(path, "head", head, "do", "next", "name", "<b>Hall</b>", "side", "D", "start", "-1,5", "distance", "1", "width", "12", "depth", "8", "height", "15"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read(); !strings.Contains(page, "&lt;b&gt;Hall&lt;/b&gt; · 15.0 m") || !strings.Contains(page, `name="take" value="1,3"`) {
		t.Error("the hall casts no shade")
	}
	if a := ada.post(path, "head", head, "do", "tree", "side", "A", "start", "5", "distance", "4", "crown", "8", "height", "12"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	_, head = read()
	if a := ada.post(path, "head", head, "do", "sky", "latitude", "48,1", "side", "A", "degrees", "270", "rough", "1"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read(); !strings.Contains(page, "only estimated") || !strings.Contains(page, "A · 10.7 m · faces west") || !strings.Contains(page, `value="48.1"`) {
		t.Error("the new direction is not there")
	}
	for what, values := range map[string][]string{
		"no height": {"do", "next", "side", "D", "width", "12", "depth", "8", "height", ""},
		"far":       {"do", "tree", "side", "A", "start", "9999999", "crown", "8", "height", "12"},
		"latitude":  {"do", "sky", "latitude", "95"},
		"nothing":   {"do", "sky"},
		"rough":     {"do", "sky", "latitude", "50", "rough", "1"},
	} {
		if a := ada.post(path, append([]string{"head", head}, values...)...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	if a := ada.post(path, "head", head, "do", "remove", "id", "e-solar-1"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read(); strings.Contains(page, "e-solar-1") {
		t.Error("still planned")
	}

	ai := ada.connect(true, house)
	plan := ai.must("read_plan", map[string]any{"building_id": house})
	raw, _ := json.Marshal(plan)
	if !strings.Contains(string(raw), `"count":`) || !strings.Contains(string(raw), `"panels_note"`) || !strings.Contains(string(raw), `"plane":"south"`) {
		t.Fatalf("read_plan: %s", raw)
	}
	if !strings.Contains(string(raw), `"north_assumed":true`) || !strings.Contains(string(raw), `"sides":`) || !strings.Contains(string(raw), "highest") {
		t.Errorf("read_plan says nothing about the sun: %s", raw)
	}
	fields, _ := at(plan, "result.panels").([]any)
	for _, f := range fields {
		if below, _ := f.(map[string]any)["rafters"].(map[string]any); below != nil && below["recorded"] == true {
			under, _ := below["under"].([]any)
			rows, _ := below["rows"].([]any)
			if len(under) == 0 || len(rows) != 1 || fmt.Sprint(under[0].(map[string]any)["number"]) != "1" || !strings.Contains(below["text"].(string), "from middle to middle") {
				t.Errorf("read_plan does not say where the rafters lie: %v", below)
			}
		}
	}
	if len(fields) == 0 || !strings.Contains(string(raw), `"rows":`) {
		t.Errorf("no rafters in read_plan: %s", raw)
	}
	change := map[string]any{"building_id": house, "base_version": head, "panels": map[string]any{"roof": "e-roof", "plane": "south", "width": 1134, "length": 1762}}
	preview := ai.must("change_plan", change)
	if preview["applied"] == true {
		t.Fatalf("stored without asking: %v", preview)
	}
	change["confirm"] = preview["confirm"]
	ai.must("change_plan", change)
	if page, _ = read(); !strings.Contains(page, "25 panels") {
		t.Error("the panels of the AI are not there")
	}
}

// The drawing of one field is a button away, for everybody who may read, also where nobody has recorded rafters.
func TestThePanelPlanAsPDF(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	button := regexp.MustCompile(`<a class="btn" href="(/buildings/[^"]*/drawings/pdf\?type=panels&amp;field=[^"]+)">Panel plan as PDF</a>`)
	links := func(b *browser, house string) (all []string) {
		for _, m := range button.FindAllStringSubmatch(b.get("/buildings/"+house+"/solar").Body, -1) {
			all = append(all, html.UnescapeString(m[1]))
		}
		return all
	}
	pages := func(document []byte) int { return len(regexp.MustCompile(`/Type\s*/Page\b[^s]`).FindAll(document, -1)) }
	lay := func(house, side string) {
		head := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(ada.get("/buildings/" + house + "/solar").Body)[1]
		if a := ada.post("/buildings/"+house+"/solar", "head", head, "do", "lay", "side", side, "width", "1000", "length", "1650", "edge", "250"); a.Status != http.StatusSeeOther {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
	}
	house, _ := ada.create("detached-house")
	lay(house, "e-roof north")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	found := links(eve, house)
	if len(found) != 2 || !strings.HasSuffix(strings.Join(found, " "), "field=e-solar-1") {
		t.Fatalf("no button for each of two fields: %v", found)
	}
	for _, link := range found {
		if n := pages(eve.pdf(link)); n != 1 {
			t.Errorf("%s has %d pages", link, n)
		}
	}
	if n := pages(eve.pdf("/buildings/" + house + "/drawings/pdf?type=panels")); n != 2 {
		t.Errorf("all fields on %d pages", n)
	}
	if view := eve.get("/buildings/" + house + "/view").Body; !strings.Contains(view, `panels-href="/buildings/`+house+`/drawings/pdf?type=panels&amp;field="`) {
		t.Error("the 3D view does not know where the panel plan is")
	}
	if a := eve.get("/buildings/" + house + "/drawings/pdf?type=panels&field=e-none"); a.Status == http.StatusOK || a.Status >= 500 {
		t.Errorf("a field that is not there: %d", a.Status)
	}
	// Threat: somebody else asks for the drawing.
	if a := i.person("mallory@example.org").get(found[0]); a.Status != http.StatusNotFound {
		t.Errorf("a stranger: %d", a.Status)
	}
	made := ada.connect(true, house).must("drawing_link", map[string]any{"building_id": house, "type": "panels", "field": "e-solar-1", "battens": true})
	if link := made["link"].(string); !strings.Contains(link, "field=e-solar-1") || !strings.Contains(link, "battens=on") {
		t.Errorf("drawing_link: %v", made)
	}

	bare := field(t, ada.api("POST", "/buildings?name=Row", archive(t, "terraced-house", nil), "Content-Type", "application/zip"), "building")
	side := regexp.MustCompile(`<option value="(\S+ \S+)"`).FindStringSubmatch(ada.get("/buildings/" + bare + "/solar").Body)
	if side == nil {
		t.Fatal("no roof")
	}
	lay(bare, side[1])
	page := ada.get("/buildings/" + bare + "/solar").Body
	if found = links(ada, bare); len(found) != 1 || !strings.Contains(page, "Rafters: not entered") {
		t.Fatalf("without rafters: %v %v", found, regexp.MustCompile(`[^>]*[Rr]afters[^<]*`).FindAllString(page, -1))
	}
	ada.pdf(found[0])
}

func TestMovePanelsAndChangeWhatStandsNextDoor(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	mallory := i.person("mallory@example.org")
	path := "/buildings/" + house + "/solar"
	version := regexp.MustCompile(`name="head" value="([^"]+)"`)
	page := ada.get(path).Body
	head := version.FindStringSubmatch(page)[1]
	for _, want := range []string{`<option value="3,9">Row 3, column 9</option>`, `>Row 1, all</option>`, "Move single panels", `name="height" value="14"`, `name="name" value="Flats next door"`, "have a professional check them"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if strings.Contains(page, "Lay this side in straight rows again") {
		t.Error("they are in straight rows")
	}
	if strings.Contains(page, `class="slides"`) != strings.Contains(page, "slide it sideways") {
		t.Error("only a picture that slides says so")
	}
	next := regexp.MustCompile(`(?s)name="id" value="e-next-door">\s*<label>.*?</form>`).FindString(page)
	typed := func(name string) string {
		m := regexp.MustCompile(`name="` + name + `" value="([^"]*)"`).FindStringSubmatch(next)
		if m == nil {
			t.Fatalf("no %s in %q", name, next)
		}
		return m[1]
	}
	side := regexp.MustCompile(`value="([A-Z])" selected`).FindStringSubmatch(next)
	if side == nil {
		t.Fatalf("no side is chosen: %s", next)
	}
	move := []string{"do", "move", "id", "e-solar-1", "panels", "3,9", "way", "up", "far", "30"}
	change := []string{"do", "next", "id", "e-next-door", "name", "Flats next door", "side", side[1], "start", typed("start"), "distance", typed("distance"), "width", typed("width"), "depth", typed("depth"), "height", "9,5"}
	straight := []string{"do", "straight", "id", "e-solar-1"}
	at := func(head string, values []string) []string { return append([]string{"head", head}, values...) }
	for name, values := range map[string][]string{"move": move, "change": change, "straight": straight} {
		// Threat: somebody who may only read plans, and somebody who may not even know that the building is there.
		if a := eve.post(path, at(head, values)...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
			t.Errorf("%s by a viewer: %d", name, a.Status)
		}
		if a := mallory.post(path, at(head, values)...); a.Status != http.StatusNotFound {
			t.Errorf("%s by a stranger: %d", name, a.Status)
		}
	}
	// a reason beside the form, which keeps what was typed
	a := ada.post(path, at(head, []string{"do", "move", "id", "e-solar-1", "panels", "1,6", "way", "right", "far", "400"})...)
	if a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, `role="alert">The panel in row 1, column 6 has no room there: it would lie on something else on the roof (Window south)`) ||
		!strings.Contains(a.Body, `<option value="1,6" selected>`) || !strings.Contains(a.Body, `name="far" value="400"`) || !strings.Contains(a.Body, `<option value="right" selected>`) {
		t.Errorf("%d %s", a.Status, regexp.MustCompile(`role="alert">[^<]*`).FindString(a.Body))
	}
	for what, values := range map[string][]string{
		"no panel": {"do", "move", "id", "e-solar-1", "panels", "", "way", "up", "far", "30"},
		"no way":   {"do", "move", "id", "e-solar-1", "panels", "3,9", "way", "", "far", "30"},
		"wall":     {"do", "move", "id", "w-living-hall", "panels", "3,9", "way", "up", "far", "30"},
		"not next": {"do", "next", "id", "w-living-hall", "height", "9"},
	} {
		if a := ada.post(path, at(head, values)...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	a = ada.post(path, at(head, move)...)
	if a.Status != http.StatusSeeOther || !strings.HasSuffix(a.Header.Get("Location"), "&moved=e-solar-1#e-solar-1") {
		t.Fatalf("%d %s", a.Status, a.Header.Get("Location"))
	}
	old := head
	// Threat: a lost update from a page that was open before.
	for name, values := range map[string][]string{"move": move, "change": change, "straight": straight} {
		if a := ada.post(path, at(old, values)...); a.Status != http.StatusPreconditionFailed {
			t.Errorf("stale %s: %d", name, a.Status)
		}
	}
	page = ada.get(path).Body
	head = version.FindStringSubmatch(page)[1]
	if !strings.Contains(page, "Lay this side in straight rows again") || !strings.Contains(page, "25 panels") {
		t.Error("nothing says that panels were moved")
	}
	if a := ada.post(path, at(head, change)...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page = ada.get(path).Body
	head = version.FindStringSubmatch(page)[1]
	if !strings.Contains(page, "Flats next door · 9.5 m") || strings.Contains(page, "Flats next door · 14.0 m") || strings.Count(page, `value="e-next-door"`) != 2 {
		t.Error("it is not 9.5 m high")
	}
	if a := ada.post(path, at(head, straight)...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page = ada.get(path).Body; strings.Contains(page, "Lay this side in straight rows again") {
		t.Error("not in straight rows")
	}
	// eaves of 0 are a roof down to the ground, no flat one, also after saving what the page shows
	eaves := func() string {
		t.Helper()
		page = ada.get(path).Body
		head = version.FindStringSubmatch(page)[1]
		next = regexp.MustCompile(`(?s)name="id" value="e-next-door">\s*<label>.*?</form>`).FindString(page)
		return typed("eaves")
	}
	_ = eaves()
	for range 2 {
		same := []string{"do", "next", "id", "e-next-door", "name", "Flats next door", "side", side[1], "start", typed("start"), "distance", typed("distance"), "width", typed("width"), "depth", typed("depth"), "height", typed("height"), "eaves", "0"}
		if v := typed("eaves"); v != "" {
			same[len(same)-1] = v
		}
		if a := ada.post(path, at(head, same)...); a.Status != http.StatusSeeOther {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		if v := eaves(); v != "0" {
			t.Fatalf("eaves of %q, not 0", v)
		}
	}
	// a field that is emptied on the page is gone
	bare := []string{"do", "next", "id", "e-next-door", "name", "", "side", side[1], "start", typed("start"), "distance", typed("distance"), "width", typed("width"), "depth", typed("depth"), "height", typed("height"), "eaves", ""}
	if a := ada.post(path, at(head, bare)...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if v := eaves(); v != "" || typed("name") != "" {
		t.Errorf("emptied: eaves %q, name %q", v, typed("name"))
	}
	if strings.Contains(eve.get(path).Body, "Move single panels") {
		t.Error("a viewer is offered to move panels")
	}
}

// The shade is read like the building itself: by whom it is shared with, and by nobody else.
func TestShadeForTheViewer(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	mallory := i.person("mallory@example.org")
	m := regexp.MustCompile(` sun="([^"]+)"`).FindStringSubmatch(eve.get("/buildings/" + house + "/view").Body)
	if m == nil {
		t.Fatal("the viewer is not told where the shade is")
	}
	a := eve.get(m[1])
	var sun struct {
		Fields []struct {
			ID     string
			Shaded []struct{ Row, Column int }
		}
	}
	if err := json.Unmarshal([]byte(a.Body), &sun); err != nil || a.Status != http.StatusOK || len(sun.Fields) != 1 || sun.Fields[0].ID != "e-solar-1" || len(sun.Fields[0].Shaded) == 0 {
		t.Fatalf("%d %v %s", a.Status, err, a.Body)
	}
	if a.Header.Get("ETag") == "" || !strings.Contains(a.Header.Get("Cache-Control"), "private") {
		t.Errorf("%v", a.Header)
	}
	again, _ := http.NewRequest("GET", i.URL+m[1], nil)
	again.Header.Set("If-None-Match", a.Header.Get("ETag"))
	if b := eve.do(again); b.Status != http.StatusNotModified || b.Body != "" {
		t.Errorf("asked again: %d", b.Status)
	}
	// Threat: a stranger who has the tag learns that the building is there.
	theirs, _ := http.NewRequest("GET", i.URL+m[1], nil)
	theirs.Header.Set("If-None-Match", a.Header.Get("ETag"))
	if b := mallory.do(theirs); b.Status != http.StatusNotFound {
		t.Errorf("a stranger with the tag: %d", b.Status)
	}
	for name, a := range map[string]answer{"a stranger": mallory.get(m[1]), "a stranger's version": mallory.get(strings.Replace(m[1], "/sun", "/geometry", 1))} {
		if a.Status != http.StatusNotFound {
			t.Errorf("%s: %d", name, a.Status)
		}
	}
	if a := i.browser().get(m[1]); a.Status == http.StatusOK {
		t.Error("anybody reads the shade")
	}
}

// A change that takes panels from another field says so first. Everything else is saved at once.
func TestAChangeThatCostsPanelsAsksFirst(t *testing.T) {
	i := start(t)
	ada, eve := i.person("ada@example.org"), i.person("eve@example.org")
	house, _ := ada.create("detached-house")
	path := "/buildings/" + house + "/solar"
	head := func() string { return hiddenField(t, ada.get(path), "head") }
	// send keeps several values of one name, as a browser does
	send := func(c *browser, head string, values ...string) answer {
		form := url.Values{"head": {head}}
		for i := 0; i < len(values); i += 2 {
			form.Add(values[i], values[i+1])
		}
		return c.postForm(path, form)
	}
	saved := func(values ...string) {
		t.Helper()
		if a := send(ada, head(), values...); a.Status != http.StatusSeeOther {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
	}
	single := func(kind string) []string {
		return []string{"do", "single", "id", "e-solar-1", kind, "1,9", kind, "2,9", kind, "3,9"}
	}
	saved(single("take")...)
	saved("do", "lay", "side", "e-roof south", "width", "500", "length", "500", "edge", "300", "gap", "20", "clearance", "200")
	was := head()
	a := send(ada, was, single("put")...)
	if a.Status != http.StatusUnprocessableEntity || !regexp.MustCompile(`Faces south-east: \d+ panels instead of \d+`).MatchString(a.Body) || !strings.Contains(a.Body, "Nothing is saved yet") ||
		strings.Count(a.Body, `name="put"`) != 3 || strings.Contains(a.Body, "Solar panels south:") {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if head() != was {
		t.Error("it was saved before anybody agreed")
	}
	anyway := append(single("put"), "anyway", "1")
	// Threat: a stranger, or a page that was open before, agrees in the name of somebody else.
	if a := send(eve, was, anyway...); a.Status != http.StatusNotFound {
		t.Errorf("stranger: %d", a.Status)
	}
	if a := send(ada, was, anyway...); a.Status != http.StatusSeeOther || head() == was {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := send(ada, was, anyway...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	// Threat: what somebody typed comes back as part of the page.
	saved(single("take")...)
	if a := send(ada, head(), append(single("put"), "note", `"><script>alert(1)</script>`)...); a.Status != http.StatusUnprocessableEntity || strings.Contains(a.Body, "<script>alert") {
		t.Errorf("%d %s", a.Status, a.Body)
	}
}

// The question names a field as its card does, and nothing in a name turns the numbers around. A field that the limit of
// panels leaves out says so on its card.
func TestWhatPanelsCostIsSaidPlainly(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	path := "/buildings/" + house + "/solar"
	send := func(want int, values ...string) string {
		t.Helper()
		form := url.Values{"head": {hiddenField(t, ada.get(path), "head")}}
		for i := 0; i < len(values); i += 2 {
			form.Add(values[i], values[i+1])
		}
		a := ada.postForm(path, form)
		if a.Status != want {
			t.Fatalf("%d, not %d: %s", a.Status, want, a.Body)
		}
		return a.Body
	}
	small := []string{"do", "lay", "width", "200", "length", "200", "edge", "0", "gap", "0", "clearance", "0"}
	send(http.StatusSeeOther, append(small, "side", "e-roof south", "id", "e-solar-1")...)
	north := append(small, "side", "e-roof north")
	if body := send(http.StatusUnprocessableEntity, north...); !strings.Contains(body, "Solar panels south · faces south-east: no panels any more") {
		t.Error(body)
	}
	send(http.StatusSeeOther, append(north, "anyway", "1")...)
	for _, address := range []string{path, "/buildings/" + house + "/planning"} {
		if body := ada.get(address).Body; !strings.Contains(body, "The building has more panels than the program can lay") || strings.Contains(body, "are not known yet") {
			t.Errorf("%s does not name the limit", address)
		}
	}
}

// Threat: the name of a field, which is the heading of its card, turns the text around or fills the page.
func TestTheHeadingOfAFieldIsHarmless(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	const file, persian = "model/elements/solar.yaml", "می\u200cخواهم"
	data, err := os.ReadFile("../../../examples/detached-house/" + file)
	if err != nil {
		t.Fatal(err)
	}
	named := strings.Replace(string(data), `name: "Solar panels south"`, `name: "`+persian+`\u202E `+strings.Repeat("long ", 1000)+`"`, 1)
	a := ada.api("POST", "/buildings?name=odd", archive(t, "detached-house", map[string]string{file: named}), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated {
		t.Fatalf("%d %.500s", a.Status, a.Body)
	}
	m := regexp.MustCompile(`<section class="card" id="e-solar-1"><h2>(.*?)</h2>`).FindStringSubmatch(ada.get("/buildings/" + field(t, a, "building") + "/solar").Body)
	if m == nil || !strings.HasPrefix(m[1], persian+" long") || strings.Contains(m[1], "\u202e") || len([]rune(m[1])) > 2000 {
		t.Errorf("%.200q", m)
	}
}

// Threat: panels are planned over a window whose place nobody knows, or a line on its way to a storey of unknown height
// counts as looked at, and no page says so.
func TestPagesNameWhatNobodyKnowsWithoutTheHeightOfAStorey(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	const file = "observations/plan.jsonl"
	data, err := os.ReadFile("../../../examples/detached-house/" + file)
	if err != nil {
		t.Fatal(err)
	}
	lines := slices.DeleteFunc(strings.SplitAfter(string(data), "\n"), func(l string) bool { return strings.Contains(l, `"to": "s-upper"`) })
	made := ada.api("POST", "/buildings?name=House", archive(t, "detached-house", map[string]string{file: strings.Join(lines, "")}), "Content-Type", "application/zip")
	house := "/buildings/" + field(t, made, "building")
	page := ada.get(house + "/solar")
	if strings.Count(page.Body, "Nobody knows where in the roof the window “Window bath” is") != 1 {
		t.Errorf("%s", page.Body)
	}
	request := `{"type":"elec:cable","from":{"type":"elec:socket","storey":"s-ground","x":2000,"y":2000,"height":300},"to":{"type":"elec:socket","storey":"s-upper","x":5000,"y":3000,"height":300}}`
	head := hiddenField(t, ada.get(house+"/planning"), "head")
	if a := ada.post(house+"/planning", "head", head, "do", "line", "request", request); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := ada.get(house + "/planning"); strings.Count(a.Body, "the planned line was compared with nothing") != 1 || strings.Contains(a.Body, "0 m<") ||
		!strings.Contains(a.Body, " · length not known<br>") || !strings.Contains(a.Body, `, length not known</td><td class="num">1 pcs</td>`) {
		t.Errorf("%s", a.Body)
	}
	other := "/buildings/" + field(t, ada.api("POST", "/buildings?name=Whole", archive(t, "detached-house", nil), "Content-Type", "application/zip"), "building")
	if a := ada.get(other + "/solar"); strings.Contains(a.Body, "Nobody knows where in the roof") {
		t.Error("all windows have a place")
	}
}

// The page and the AI have the same sums over the whole building, and a page with one field has no sums.
func TestAllPanelsOfABuilding(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house := field(t, ada.api("POST", "/buildings?name=Wings", archive(t, "../internal/houses/testdata/two-wings", nil), "Content-Type", "application/zip"), "building")
	page := ada.get("/buildings/" + house + "/solar").Body
	for _, want := range []string{"42 panels · 18.5 kWp", "The yield covers 28 of 42 panels", "Roof of the main house, faces south", "15 panels · 40° · ", "36 % · 6270 kWh", "Roof of the garage, flat roof",
		`sel=e-solar-wing-west&amp;mark=e-solar-wing-west`, "PVGIS"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if strings.Count(page, "% shade") != 8 || !strings.Contains(page, "less than 1 % shade") {
		t.Errorf("%d sides with their shade", strings.Count(page, "% shade"))
	}
	client := ada.connect(true, house)
	all, _ := at(client.must("read_plan", map[string]any{"building_id": house}), "result.panels_overview").(map[string]any)
	if fmt.Sprintf("%v %v %v %v", all["panels"], all["kilowatts"], all["yearly"], all["without_yearly"]) != "42 18.48 10960 14" || len(all["sides"].([]any)) != 8 {
		t.Errorf("read_plan: %v", all)
	}
	// the picture of the house names the fields of all sides
	_, answer := shown(t, client, map[string]any{"building_id": house})
	seen := map[any]bool{}
	for _, x := range at(answer, "result.planned").([]any) {
		seen[at(x, "id")] = true
	}
	for _, side := range all["sides"].([]any) {
		for _, id := range at(side, "fields").([]any) {
			if !seen[id] {
				t.Errorf("show_building does not name %v: %v", id, answer)
			}
		}
	}

	names := map[string]bool{}
	for _, field := range []string{"e-solar-main-south", "e-solar-wing-east", "e-solar-gable-east"} {
		a := ada.get("/buildings/" + house + "/drawings/pdf?type=panels&field=" + field)
		names[a.Header.Get("Content-Disposition")] = a.Status == http.StatusOK
	}
	if len(names) != 3 || !names["attachment; filename*=UTF-8''Panel%20plan-faces-south-Wings.pdf"] {
		t.Errorf("files with the plans of three sides: %v", names)
	}
	// Threat: a page that was open before names panels that are gone.
	if a := ada.get("/buildings/" + house + "/drawings/pdf?type=panels&field=e-none"); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "This building no longer has these solar panels") || strings.Contains(a.Body, "do not fit together") {
		t.Errorf("%d %s", a.Status, a.Body)
	}

	single, _ := ada.create("House")
	if page = ada.get("/buildings/" + single + "/solar").Body; strings.Contains(page, `id="all"`) {
		t.Error("sums although there is only one field")
	}
}

// What the shade leaves out goes for the whole page, so it is said once, with a few names. Before, every field had a line
// for every thing.
func TestWhatTheShadeLeavesOutIsSaidOnce(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	const file = "model/elements/solar.yaml"
	data, err := os.ReadFile("../../../examples/detached-house/" + file)
	if err != nil {
		t.Fatal(err)
	}
	two := string(data) + `  - {id: "e-solar-2", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "north", size: [1134, 1762], upright: true, gap: 20, edge: 300, clearance: 200}}
`
	knots := "elements:\n"
	for n := range 14 {
		knots += fmt.Sprintf(`  - {id: "e-knot-%d", name: "Barn %d", type: "core:neighbour", shade: {outline: [[-5000, 0], [-9000, 4000], [-5000, 4000], [-9000, 0]], height: 9000}}
`, n+1, n+1)
	}
	a := ada.api("POST", "/buildings?name=knots", archive(t, "detached-house", map[string]string{file: two, "model/elements/around.yaml": knots}), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated {
		t.Fatalf("%d %.500s", a.Status, a.Body)
	}
	page := ada.get("/buildings/" + field(t, a, "building") + "/solar").Body
	const said = "No shade is counted from Barn 1, Barn 2, Barn 3, Barn 4, Barn 5, Barn 6, Barn 7, Barn 8, Barn 9, Barn 10 and 4 more: the outline crosses itself."
	if fields := strings.Count(page, `<section class="card" id="e-`); fields != 2 || strings.Count(page, "No shade is counted from") != 1 || !strings.Contains(page, said) {
		t.Errorf("%d fields, said %d times: %v", fields, strings.Count(page, "No shade is counted from"), regexp.MustCompile("No shade is counted.*").FindString(page))
	}
}
