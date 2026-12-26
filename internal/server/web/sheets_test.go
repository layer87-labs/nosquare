package web_test

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey/program"
)

const (
	child1 = "distance|p-child-1-4|p-child-1-5" // of the detached house
	living = "distance|p-living-1|p-living-2"   // 6400 mm
)

var hidden = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`)

// hiddenFields returns what a form of a page would send, as name, value, name, value.
func hiddenFields(page string) (form []string) {
	for _, m := range hidden.FindAllStringSubmatch(page, -1) {
		form = append(form, m[1], html.UnescapeString(m[2]))
	}
	return form
}

func (b *browser) pdf(path string) []byte {
	b.i.t.Helper()
	a := b.get(path)
	if a.Status != http.StatusOK || !strings.HasPrefix(a.Body, "%PDF-") {
		b.i.t.Fatalf("%s: %d %.300s", path, a.Status, a.Body)
	}
	return []byte(a.Body)
}

// The whole way of a measuring sheet: print, fill in, upload, look, store.
func TestSheetRound(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, head := ada.create("House")
	base := "/buildings/" + house
	page := ada.get(base + "/sheets")
	for _, want := range []string{`<option value="s-ground">Ground floor`, `name="room" value="r-living"`, `action="` + base + `/sheets/pdf"`, `type="file"`} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	sheet := ada.pdf(base + "/sheets/pdf?everything=on")
	if n := i.count(`select count(*) from versions where building_id = $1`, house); n != 1 {
		t.Errorf("printing a sheet made %d versions", n)
	}
	filled := program.Fill(t, sheet, map[string]string{child1: "38", living: "641"})
	preview := ada.upload(base+"/sheets", filled, "date", "2026-12-22", "by", "Bob")
	for _, want := range []string{"641 cm", "Held back", `name="take" value="distance|p-child-1-4|p-child-1-5"`} {
		if preview.Status != http.StatusOK || !strings.Contains(html.UnescapeString(preview.Body), want) {
			t.Fatalf("preview: %d, %s is missing", preview.Status, want)
		}
	}
	if n := i.count(`select count(*) from versions where building_id = $1`, house); n != 1 {
		t.Errorf("the preview made %d versions", n)
	}
	// with nothing but doubtful values, storing is not what the page asks for first
	only := ada.upload(base+"/sheets", program.Fill(t, sheet, map[string]string{child1: "38"}), "date", "2026-12-22", "by", "Bob")
	if strings.Contains(only.Body, "Store as a new version") || !strings.Contains(only.Body, `<button class="btn">Store what is ticked`) {
		t.Errorf("only a doubtful value: %d %s", only.Status, only.Body)
	}
	form := hiddenFields(preview.Body)
	if a := ada.post(base+"/sheets/values", form...); a.Location != base {
		t.Fatalf("store: %d %s", a.Status, a.Body)
	}
	if n := i.count(`select count(*) from versions where building_id = $1 and message like 'Measuring sheet %'`, house); n != 1 {
		t.Errorf("%d new versions", n)
	}
	version := field(t, ada.api("GET", "/buildings/"+house, nil), "head")
	files := unzip(t, ada.api("GET", "/buildings/"+house+"/versions/"+version+"/archive", nil).Body)
	rows := ""
	for name, content := range files {
		if strings.HasSuffix(name, "observations/2026-12-22-sheet.jsonl") {
			rows = content
		}
	}
	if !strings.Contains(rows, "6410") || strings.Contains(rows, "p-child-1-4") || !strings.Contains(rows, "Bob") {
		t.Errorf("rows: %s", rows)
	}
	// the same page again is about a state that is not the present one any more
	if a := ada.post(base+"/sheets/values", form...); version == head || a.Status != http.StatusPreconditionFailed {
		t.Errorf("twice: %d", a.Status)
	}
	for name, change := range map[string][2]string{"no values": {"values", "x"}, "evidence": {"evidence", "sha256:<b>"}} {
		bad := append([]string{}, form...)
		for n := 0; n < len(bad); n += 2 {
			if bad[n] == change[0] {
				bad[n+1] = change[1]
			}
		}
		if a := ada.post(base+"/sheets/values", bad...); a.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, a.Status)
		}
	}
}

// Threat: rights. Whoever may look may print, but not enter; strangers get nothing.
func TestPaperRights(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	viewer, stranger := i.join(ada, house, "bob@example.org", "viewer"), i.person("eve@example.org")
	base := "/buildings/" + house
	sheet := viewer.pdf(base + "/sheets/pdf?room=r-living&everything=on")
	viewer.pdf(base + "/drawings/pdf?type=plan&storey=s-ground")
	pictures := viewer.get(base + "/drawings/pictures") // before the stranger asks, so they are kept already
	if pictures.Status != http.StatusOK || pictures.Header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(pictures.Body, "<path") {
		t.Errorf("pictures: %d, %.100s", pictures.Status, pictures.Body)
	}
	if a := ada.get(base + "/drawings/pictures"); a.Body != pictures.Body || a.Header.Get("ETag") != pictures.Header.Get("ETag") {
		t.Error("the same version has other pictures")
	}
	if page := viewer.get(base + "/sheets"); page.Status != http.StatusOK || strings.Contains(page.Body, `type="file"`) {
		t.Errorf("a viewer is offered to upload (%d)", page.Status)
	}
	if a := viewer.upload(base+"/sheets", sheet, "date", "2026-12-22"); a.Status != http.StatusForbidden {
		t.Errorf("a viewer uploads: %d", a.Status)
	}
	if a := viewer.post(base+"/sheets/values", "values", "[]"); a.Status != http.StatusForbidden {
		t.Errorf("a viewer stores: %d", a.Status)
	}
	for _, path := range []string{"/sheets", "/sheets/pdf", "/drawings/pdf", "/drawings/pictures"} {
		if a := stranger.get(base + path); a.Status != http.StatusNotFound {
			t.Errorf("a stranger gets %d for %s", a.Status, path)
		}
		if a := i.browser().get(base + path); a.Status == http.StatusOK {
			t.Errorf("nobody gets %s", path)
		}
	}
	if a := stranger.upload(base+"/sheets", sheet, "date", "2026-12-22"); a.Status != http.StatusNotFound {
		t.Errorf("a stranger uploads: %d", a.Status)
	}
	// Ada can enter the sheet that Bob has printed
	filled := program.Fill(t, sheet, map[string]string{living: "641"})
	if a := ada.upload(base+"/sheets", filled, "date", "2026-12-22"); a.Status != http.StatusOK || !strings.Contains(a.Body, "641 cm") {
		t.Errorf("the sheet of another member: %d", a.Status)
	}
}

// A sheet that an AI has asked for, printed by the person, and read from a photo by the AI.
func TestSheetByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, head := ada.create("House")
	ai := ada.connect(true, house)
	made := ai.must("sheet_link", map[string]any{"building_id": house, "rooms": []string{"r-living"}, "everything": true})
	ai.must("sheet_link", map[string]any{"building_id": house, "rooms": []string{"r-kitchen"}, "everything": true})
	link := strings.TrimPrefix(made["link"].(string), i.URL)
	sheet := ada.pdf(link)
	if id := made["sheet"].(string); !strings.Contains(ada.get(link).Header.Get("Content-Disposition"), id) || len(sheet) == 0 {
		t.Errorf("the link leads to another sheet than %s", id)
	}
	if a := i.browser().get(link); a.Status == http.StatusOK {
		t.Error("the link works without a sign-in")
	}
	entry := map[string]any{"building_id": house, "base_version": head, "date": "2026-12-22", "entries": []any{map[string]any{"field": "1", "value": "300"}}}
	if _, problem := ai.call("import_sheet", entry); !strings.HasPrefix(problem, "E_SHEET") {
		t.Errorf("a number without its sheet: %s", problem)
	}
	entry["sheet"], entry["dry_run"] = made["sheet"], true
	if answer := ai.must("import_sheet", entry); at(answer, "result.import") == nil {
		t.Errorf("import: %v", answer)
	}
	plan := ai.must("drawing_link", map[string]any{"building_id": house, "storey": "s-ground"})
	ada.pdf(strings.TrimPrefix(plan["link"].(string), i.URL))
	if _, problem := ai.call("drawing_link", map[string]any{"building_id": house, "storey": "s-none"}); !strings.HasPrefix(problem, "E_REF") {
		t.Errorf("no such storey: %s", problem)
	}
}

func TestPaperProblems(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	base := "/buildings/" + house
	sheet := ada.pdf(base + "/sheets/pdf?room=r-living&everything=on")
	for name, c := range map[string]struct {
		file   []byte
		status int
		text   string
	}{
		"no PDF":     {[]byte("hello"), http.StatusUnprocessableEntity, "This PDF cannot be read"},
		"not a fill": {sheet, http.StatusUnprocessableEntity, "There are no values in the fields"},
		"too large":  {make([]byte, 5<<20), http.StatusRequestEntityTooLarge, "4 MB"},
	} {
		if a := ada.upload(base+"/sheets", c.file, "date", "2026-12-22"); a.Status != c.status || !strings.Contains(a.Body, c.text) {
			t.Errorf("%s: %d %.200s", name, a.Status, a.Body)
		}
	}
	many := "%PDF-1.4\n1 0 obj\n<</Type /Catalog /AcroForm <</Fields [" + strings.Repeat("<</FT /Tx /T (f) /V 2 0 R>>", 500) +
		"]>>>>\nendobj\n2 0 obj\n(" + strings.Repeat(`"`, 8000) + ")\nendobj\ntrailer <</Root 1 0 R>>\n"
	if a := ada.upload(base+"/sheets", []byte(many), "date", "2026-12-22"); a.Status != 422 || !strings.Contains(a.Body, "more text than a measuring sheet") || len(a.Body) > 100_000 {
		t.Errorf("long values: %d, page of %d bytes", a.Status, len(a.Body))
	}
	filled := program.Fill(t, sheet, map[string]string{living: "641"})
	if a := ada.upload(base+"/sheets", filled, "date", "2999-01-01"); a.Status != 422 {
		t.Errorf("measured in the far future: %d", a.Status)
	}
	other, _ := ada.create("Other")
	if a := ada.upload("/buildings/"+other+"/sheets", filled, "date", "2026-12-22"); a.Status != 422 || !strings.Contains(a.Body, "does not belong to this building") {
		t.Errorf("the sheet of a building with the same files: %d", a.Status)
	}
	for path, status := range map[string]int{"/sheets/pdf?room=r-none": 422, "/sheets/pdf?storey=s-none": 422, "/drawings/pdf?type=map": 422, "/drawings/pdf?type=elevation&storey=s-ground": 200, "/drawings/pdf?furniture=on": 200} {
		if a := ada.get(base + path); a.Status != status {
			t.Errorf("%s: %d", path, a.Status)
		}
	}
	a := ada.get(base + "/drawings/pdf?" + url.Values{"type": {"section"}}.Encode())
	if name := a.Header.Get("Content-Disposition"); name != "attachment; filename*=UTF-8''Section-House.pdf" || a.Header.Get("Content-Type") != "application/pdf" {
		t.Errorf("%q", name)
	}
}

// tangle is a building whose floor plan has too many lines for a small picture.
func tangle(t testing.TB) []byte {
	var found strings.Builder
	found.WriteString("found:\n")
	for n := 1; n <= 20; n++ {
		fmt.Fprintf(&found, "  - {id: \"found-%d\", kind: \"cable\", live: \"unknown\", spots: [", n)
		for i := range 50 {
			fmt.Fprintf(&found, `{room: "r-living", edge: ["p-living-1", "p-living-2"], anchor: "p-living-1", along: %d, height: %d}, `, 80*i, 100*n)
		}
		found.WriteString("]}\n")
	}
	return archive(t, "detached-house", map[string]string{"model/found.yaml": found.String()})
}

// The pictures are kept, and one may hold a sentence: each language gets its own.
func TestPicturesSpeakTheLanguageOfThePerson(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=House", tangle(t), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %.500s", made.Status, made.Body)
	}
	path := "/buildings/" + field(t, made, "building") + "/drawings/pictures"
	seen := map[string]bool{}
	for language, want := range map[string]string{"en": ">Too many lines", "de": ">Zu viele Linien"} {
		ada.post("/language", "language", language)
		a := ada.get(path)
		if a.Status != http.StatusOK || !strings.Contains(a.Body, want) {
			t.Errorf("%s: %d %.400s", language, a.Status, a.Body)
		}
		seen[a.Header.Get("ETag")] = true
	}
	if len(seen) != 2 {
		t.Errorf("a browser keeps the other language: %v", seen)
	}
}

// Threat: somebody drills into a line that was found from the room behind. Its walls can be printed in the browser, by
// everybody who may see the building and by nobody else.
func TestWallsOfARoom(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	viewer, stranger := i.join(ada, house, "bob@example.org", "viewer"), i.person("eve@example.org")
	base := "/buildings/" + house
	walls := base + "/drawings/pdf?type=room&room="
	link := func(room string) string { return `href="` + html.EscapeString(walls+room) + `"` }

	page := viewer.get(base + "/sheets")
	for _, want := range []string{`id="walls"`, `<optgroup label="Ground floor"`, `<option value="r-utility">Utility room`, "Check with a detector before drilling"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page of the drawings lacks %s", want)
		}
	}
	empty, _ := ada.create("terraced-house")
	if list := ada.get("/buildings/" + empty + "/found").Body; !strings.Contains(list, "Check with a detector before drilling, also where no line is known") {
		t.Error("the empty page of the found lines does not speak of a detector")
	}
	// found-1 was seen from the kitchen and is in the wall to the utility room
	list := viewer.get(base + "/found").Body
	for _, want := range []string{link("r-kitchen"), link("r-utility"), "Check with a detector before drilling"} {
		if !strings.Contains(list, want) {
			t.Errorf("the page of the found lines lacks %s", want)
		}
	}
	if strings.Contains(list, link("r-bath")) {
		t.Error("the bath has no found line")
	}
	if form := ada.get(base + "/found?room=r-utility").Body; !strings.Contains(form, "Walls of this room as a drawing") {
		t.Error("no way to the walls from the room that was chosen")
	}
	if view := viewer.get(base + "/view").Body; !strings.Contains(view, `walls-href="`+html.EscapeString(walls)+`"`) {
		t.Error("the 3D view does not know where the walls are")
	}

	for _, room := range []string{"r-kitchen", "r-utility"} {
		viewer.pdf(walls + room)
		if a := stranger.get(walls + room); a.Status != http.StatusNotFound {
			t.Errorf("a stranger gets %d", a.Status)
		}
		if a := i.browser().get(walls + room); a.Status == http.StatusOK {
			t.Error("nobody gets the walls")
		}
	}
	if name := ada.get(walls + "r-utility").Header.Get("Content-Disposition"); name != "attachment; filename*=UTF-8''Walls%20of%20a%20room-Utility-room-House.pdf" {
		t.Errorf("%q", name)
	}
	for _, room := range []string{"", "r-none", "Utility room", "../r-utility", "r-utility\x00", "s-ground", "<script>alert(1)</script>", strings.Repeat("r", 5000)} {
		a := ada.get(walls + url.QueryEscape(room))
		if a.Status != http.StatusUnprocessableEntity || strings.Contains(a.Body, "<script>alert") || !strings.Contains(a.Body, "This building has no such room") {
			t.Errorf("room %.40q: %d", room, a.Status)
		}
	}

	ai := ada.connect(true, house)
	// Threat: an AI client answers "nothing in this wall" for a line that was found from the other side of it.
	for room, count := range map[string]float64{"r-hall": 1, "r-utility": 2, "r-kitchen": 1, "r-bath": 0} {
		a := ai.must("found_lines", map[string]any{"building_id": house, "room": room})
		if at(a, "result.count") != count || !strings.Contains(fmt.Sprint(a["remark"]), "detector") {
			t.Errorf("%s: %v lines, %v", room, at(a, "result.count"), a["remark"])
		}
	}
	made := ai.must("drawing_link", map[string]any{"building_id": house, "type": "room", "room": "r-utility", "furniture": true})
	if text := made["link"].(string); !strings.Contains(text, "room=r-utility") || !strings.Contains(fmt.Sprint(made), "detector") {
		t.Errorf("%v", made)
	}
	ada.pdf(strings.TrimPrefix(made["link"].(string), i.URL))
	for args, code := range map[string]string{"r-none": "E_REF", "": "E_USAGE"} {
		if _, problem := ai.call("drawing_link", map[string]any{"building_id": house, "type": "room", "room": args}); !strings.HasPrefix(problem, code) {
			t.Errorf("room %q: %s", args, problem)
		}
	}
	made = ai.must("drawing_link", map[string]any{"building_id": house, "type": "panels"})
	if text := made["link"].(string); !strings.Contains(text, "type=panels") || !strings.Contains(fmt.Sprint(made), "hooks") {
		t.Errorf("%v", made)
	}
	ada.pdf(strings.TrimPrefix(made["link"].(string), i.URL))
	own, _ := stranger.create("detached-house")
	if _, problem := stranger.connect(true, own).call("drawing_link", map[string]any{"building_id": house, "type": "room", "room": "r-utility"}); !strings.HasPrefix(problem, "E_NOT_FOUND") {
		t.Errorf("a stranger: %s", problem)
	}
}
