package web_test

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestHeatLossInTheBrowserAndByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=row", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	house := field(t, made, "building")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	path := "/buildings/" + house + "/heat"
	page, head := "", ""
	read := func(query string) string {
		t.Helper()
		a := ada.get(path + query)
		if a.Status != http.StatusOK {
			t.Fatalf("%s: %d %s", query, a.Status, a.Body)
		}
		if m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body); m != nil {
			head = m[1]
		}
		page = html.UnescapeString(a.Body)
		return page
	}
	send := func(form url.Values) string {
		t.Helper()
		form.Set("head", head)
		a := ada.postForm(path, form)
		if a.Status != http.StatusSeeOther {
			t.Fatalf("%v: %d %s", form, a.Status, a.Body)
		}
		return strings.TrimPrefix(a.Header.Get("Location"), path)
	}
	has := func(wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Errorf("the page does not say %q", want)
			}
		}
	}
	read("")
	has("Which rooms are not heated?")
	if strings.Contains(page, `name="cold" value="r-cellar" checked`) {
		t.Error("a room is cold although nobody said so")
	}
	rooms := url.Values{"do": {"rooms"}}
	for _, m := range regexp.MustCompile(`name="room" value="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		rooms.Add("room", m[1])
	}
	if len(rooms["room"]) < 5 {
		t.Fatalf("rooms: %v", rooms)
	}
	// Threat: a viewer writes.
	if a := eve.post(path, "head", head, "do", "rooms", "room", rooms["room"][0]); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Fatalf("viewer writes: %d", a.Status)
	}
	old := head
	next := send(rooms)
	// Threat: a lost update from a page that was open before.
	if a := ada.post(path, "head", old, "do", "rooms", "room", rooms["room"][0]); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	read(next)
	has("What is behind these walls and ceilings?", "Outer wall, side B", "Outer wall, side A", `<option value="assumed" selected>outside (assumed)</option><option value="unknown">not known</option>`)
	sides := url.Values{"do": {"beyond"}}
	for _, m := range regexp.MustCompile(`name="part" value="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		sides.Add("part", m[1])
		sides.Add("is", map[bool]string{true: "neighbour_heated", false: "unknown"}[strings.HasPrefix(m[1], "wall/B") || strings.HasPrefix(m[1], "wall/D")])
		if strings.HasPrefix(m[1], "wall/A") || strings.HasPrefix(m[1], "wall/C") {
			sides["is"][len(sides["is"])-1] = "assumed"
		}
	}
	read(send(sides))
	has("How warm is it?", `name="inside" value=""`, `name="outside" value=""`)
	read(send(url.Values{"do": {"temperatures"}, "inside": {"20"}, "outside": {"-12"}, "ground": {"10"}}))
	if strings.Contains(page, "the most goes through") {
		t.Error("the most of nothing")
	}
	has("neighbour, heated", "0\u00a0W", "Enter the next U-value", "no U-value", "Rough estimate, the way Nosquare computes it at present.")
	read("?step=temperatures")
	send(url.Values{"do": {"temperatures"}, "inside": {"20"}, "ground": {""}})
	if read("?step=temperatures"); !strings.Contains(page, `name="ground" value=""`) || !strings.Contains(page, `name="outside" value="-12"`) {
		t.Error("an emptied field is not empty, or one that was not sent is")
	}
	send(url.Values{"do": {"temperatures"}, "ground": {"10"}})
	read("?part=" + url.QueryEscape("wall/A/outside"))
	has("The U-value is not known.", "What if you insulate here?", `name="conductivity" value=""`)
	read(send(url.Values{"do": {"value"}, "part": {"wall/A/outside"}, "u": {"1.4"}, "also": {"wall/C/outside"}}))
	has("Computed with 20 °C inside, -12 °C outside. When it is milder, less goes out.", "come from sizes that are estimated")
	for _, side := range []string{"A", "C"} {
		read("?part=" + url.QueryEscape("wall/"+side+"/outside"))
		has("U-value 1.4", "entered", "Computed with 20 °C inside, -12 °C outside.")
	}
	read(send(url.Values{"do": {"value"}, "part": {"wall/A/outside"}, "u": {"1,2"}}))
	has("What is known so far", "Of what is known, the most goes through: ")
	if strings.Contains(page, "The whole house") {
		t.Error("most of the area is missing, and the page calls it the whole house")
	}
	try := "?part=" + url.QueryEscape("wall/A/outside") + "&way=outside_wall&thickness=14&conductivity=0%2C035"
	read(try)
	has("The walls grow from", "Have this checked first", "Difference: about", "Computed with 20 °C inside, -12 °C outside. When it is milder", "Nosquare checks none of this", "Keep this measure", " before, about")
	if before := head; send(url.Values{"do": {"keep"}, "part": {"wall/A/outside"}, "way": {"outside_wall"}, "thickness": {"14"}, "conductivity": {"0,035"}}) != "?saved=1&step=result" {
		t.Error("not back to the result")
	} else if read(""); head == before {
		t.Error("nothing was stored")
	}
	has("With your measures", "Insulate walls outside · 14 cm", `value="measure-1"`)
	read("?part=" + url.QueryEscape("wall/B/neighbour_heated") + "&way=inside_wall&thickness=6&conductivity=0.04")
	has("Insulation saves nothing in this estimate.")
	for what, query := range map[string]string{"letters": "&way=outside_wall&thickness=thick&conductivity=0.04", "five kilometres": "&way=outside_wall&thickness=500000&conductivity=0.04", "nothing": "&way=outside_wall", "no way": "&way=magic&thickness=14&conductivity=0.04"} {
		if a := ada.get(path + "?part=" + url.QueryEscape("wall/A/outside") + query); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	if a := ada.get(path + "?part=wall/Z/outside"); a.Status != http.StatusNotFound {
		t.Errorf("no such side: %d", a.Status)
	}
	for what, x := range map[string]struct {
		form url.Values
		want int
	}{
		"strange room":  {url.Values{"do": {"rooms"}, "room": {"r-elsewhere"}}, 422},
		"strange part":  {url.Values{"do": {"value"}, "part": {"w-elsewhere"}, "u": {"1"}}, 422},
		"strange side":  {url.Values{"do": {"beyond"}, "part": {"wall/A/outside"}, "is": {"sea"}}, 422},
		"no value":      {url.Values{"do": {"value"}, "part": {"wall/A/outside"}}, 422},
		"huge value":    {url.Values{"do": {"value"}, "part": {"wall/A/outside"}, "u": {"99"}}, 422},
		"half a layer":  {url.Values{"do": {"value"}, "part": {"wall/A/outside"}, "u": {"1"}, "conductivity": {"0.035"}}, 422},
		"lost layer":    {url.Values{"do": {"value"}, "part": {"wall/A/outside"}, "material": {"brick"}, "lambda": {"0.5"}, "thickness": {"8"}, "conductivity": {"0.04"}}, 422},
		"heat of a sun": {url.Values{"do": {"temperatures"}, "inside": {"5500"}}, 422},
		"no measure":    {url.Values{"do": {"drop"}, "id": {"measure-7"}}, 422},
		"nothing":       {url.Values{"do": {"explode"}}, 400},
		"uneven":        {url.Values{"do": {"beyond"}, "part": {"a", "b"}, "is": {"outside"}}, 400},
	} {
		x.form.Set("head", head)
		if a := ada.postForm(path, x.form); a.Status != x.want {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	// a viewer sees the result and no forms
	if a := eve.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, `method="post" action="`+path) || !strings.Contains(a.Body, "With your measures") {
		t.Errorf("viewer: %d", a.Status)
	}
	read(send(url.Values{"do": {"drop"}, "id": {"measure-1"}}))
	if strings.Contains(page, "With your measures") {
		t.Error("still planned")
	}

	ai := ada.connect(true, house)
	answer := ai.must("heat_loss", map[string]any{"building_id": house,
		"try": []any{map[string]any{"kind": "outside_wall", "objects": []string{"wall/A/outside"}, "thickness": 140, "conductivity": 0.035}}})
	raw, _ := json.Marshal(answer)
	for _, want := range []string{`"plan":`, `"dangers":`, `"note":"Rough estimate,`, `"unchecked":`, `"text":"about `, `"at":"Computed with 20 °C inside, -12 °C outside."`, `"day":"When it is milder`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("heat_loss does not have %s", want)
		}
	}
	if strings.Contains(string(raw), `"parts":`) || strings.Contains(string(raw), `"said":`) {
		t.Error("more than an AI needs")
	}
	if again := ai.must("heat_loss", map[string]any{"building_id": house}); at(again, "result.plan") != nil {
		t.Error("trying has stored something")
	}
	change := map[string]any{"building_id": house, "base_version": at(answer, "head_version.id"), "measures": []any{map[string]any{"kind": "inside_wall", "objects": []string{"wall/A/outside"}, "thickness": 60, "conductivity": 0.04}}}
	preview := ai.must("write_heat", change)
	if at(preview, "result.applied") != false || at(preview, "result.difference.changed.0.kind") != "heat" || at(preview, "result.heat.plan.measures.0.id") != "measure-1" {
		t.Fatalf("preview: %v", preview)
	}
	if read(""); strings.Contains(page, "With your measures") {
		t.Error("stored before the person agreed")
	}
	change["confirm"] = preview["confirm"]
	ai.must("write_heat", change)
	if read(""); !strings.Contains(page, "Insulate walls inside · 6 cm") {
		t.Error("not stored")
	}
	// Threat: a connection that may only read writes.
	if _, problem := ada.connect(false, house).call("write_heat", change); problem == "" {
		t.Error("written without permission")
	}
	// Threat: a stranger reads.
	if a := i.person("mallory@example.org").get(path); a.Status != http.StatusNotFound {
		t.Errorf("stranger: %d", a.Status)
	}
}

// warm uploads the terraced house and says that all of it is heated and how cold it is.
func warm(t *testing.T, i *instance, ada *browser) (house, path string) {
	t.Helper()
	house = field(t, ada.api("POST", "/buildings?name=row", archive(t, "terraced-house", nil), "Content-Type", "application/zip"), "building")
	path = "/buildings/" + house + "/heat"
	rooms := url.Values{"do": {"rooms"}}
	for _, m := range regexp.MustCompile(`name="room" value="([^"]+)"`).FindAllStringSubmatch(ada.get(path).Body, -1) {
		rooms.Add("room", m[1])
	}
	saved(t, ada, path, rooms)
	saved(t, ada, path, url.Values{"do": {"temperatures"}, "inside": {"20"}, "outside": {"-10"}, "ground": {"10"}, "loft": {"0"}})
	return house, path
}

// saved sends a form of the heat page and returns the page of a part, or the result.
func saved(t *testing.T, p *browser, path string, form url.Values) {
	t.Helper()
	m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(p.get(path + "?step=rooms").Body)
	if m == nil {
		t.Fatal("no form")
	}
	form.Set("head", m[1])
	if a := p.postForm(path, form); a.Status != http.StatusSeeOther {
		t.Fatalf("%v: %d %s", form, a.Status, a.Body)
	}
}

// Windows have a U-value and no insulation. Every way that leads to them is walked once, for windows and for doors.
// A total without a whole storey is not that of the house: the page says so in its heading and beside the figure. Here nobody
// knows how high the upper floor lies, so the storey above it has no place.
func TestHeatWithoutAStoreyIsNotTheWholeHouse(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	plan, err := os.ReadFile("../../../examples/detached-house/observations/plan.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, row := range strings.Split(string(plan), "\n") {
		if !strings.Contains(row, `"kind": "level_transfer", "from": "s-ground", "to": "s-upper"`) {
			rows = append(rows, row)
		}
	}
	made := ada.api("POST", "/buildings?name=row", archive(t, "detached-house", map[string]string{"observations/plan.jsonl": strings.Join(rows, "\n")}), "Content-Type", "application/zip")
	path := "/buildings/" + field(t, made, "building") + "/heat"
	page := func(query string) string {
		t.Helper()
		a := ada.get(path + query)
		if a.Status != http.StatusOK {
			t.Fatalf("%s: %d %s", query, a.Status, a.Body)
		}
		return html.UnescapeString(a.Body)
	}
	send := func(form url.Values) {
		t.Helper()
		form.Set("head", regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(page("?step=rooms"))[1])
		if a := ada.postForm(path, form); a.Status != http.StatusSeeOther {
			t.Fatalf("%v: %d %s", form, a.Status, a.Body)
		}
	}
	rooms := url.Values{"do": {"rooms"}}
	for _, m := range regexp.MustCompile(`name="room" value="([^"]+)"`).FindAllStringSubmatch(page("?step=rooms"), -1) {
		rooms.Add("room", m[1])
	}
	send(rooms)
	send(url.Values{"do": {"temperatures"}, "inside": {"20"}, "outside": {"-10"}})
	part := regexp.MustCompile(`\?part=([^"]*wall[^"]*)"`).FindStringSubmatch(page("?step=result"))
	if part == nil {
		t.Fatal("no walls")
	}
	id, _ := url.QueryUnescape(part[1])
	send(url.Values{"do": {"value"}, "part": {id}, "u": {"1"}})
	for _, query := range []string{"?step=result", "?part=" + part[1]} {
		if got := page(query); !strings.Contains(got, "Not in the figures, because it could not be computed or its dimensions are missing: Attic storey.") {
			t.Errorf("%s does not say what is missing", query)
		}
	}
	if got := page("?step=result"); !strings.Contains(got, "What is known so far") || strings.Contains(got, "The whole house") || !strings.Contains(got, ", without Attic storey") {
		t.Errorf("it looks like the whole house: %.3000s", got)
	}
}

func TestNewWindowsAndDoors(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, path := warm(t, i, ada)
	saved(t, ada, path, url.Values{"do": {"value"}, "part": {"window/A"}, "u": {"2.8"}})
	if a := ada.get(path + "?part=" + url.QueryEscape("window/A")); !strings.Contains(a.Body, "edge of the glass") {
		t.Error("nothing about the glass at a window")
	}
	if a := ada.get(path + "?part=" + url.QueryEscape("wall/A/outside")); strings.Contains(a.Body, "edge of the glass") {
		t.Error("the glass at a wall")
	}
	saved(t, ada, path, url.Values{"do": {"keep"}, "part": {"door/A"}, "way": {"windows"}, "u": {"0.9"}})
	if a := ada.get(path); !strings.Contains(a.Body, "No figure for your measures yet.") || !strings.Contains(a.Body, "New windows and doors: not computed for") || strings.Contains(a.Body, "about the same") || strings.Contains(a.Body, " before, about") {
		t.Error("a measure without a figure looks like one that changes nothing")
	}
	saved(t, ada, path, url.Values{"do": {"drop"}, "id": {"measure-1"}})
	if a := ada.get(path + "?part=" + url.QueryEscape("wall/A/outside") + "&way=inside_wall&thickness=6&conductivity=0.035"); a.Status != http.StatusOK || strings.Contains(a.Body, "at most about") {
		t.Errorf("a bound for insulation inside: %d", a.Status)
	}
	if a := ada.get(path + "?part=" + url.QueryEscape("wall/A/outside") + "&way=outside_wall&thickness=14&conductivity=0.035"); !strings.Contains(a.Body, "if the insulation has no gaps and no air moves behind it") {
		t.Error("no bound for a wall that nobody knows")
	}
	for _, part := range []string{"window/A", "door/A"} {
		query := "?part=" + url.QueryEscape(part) + "&way=windows&u=0.9"
		a := ada.get(path + query)
		if a.Status != http.StatusOK || !strings.Contains(a.Body, "New windows and doors · 0.9 W/(m²·K)") {
			t.Fatalf("%s: %d", part, a.Status)
		}
		if known := strings.Contains(a.Body, " before, about"); known != (part == "window/A") {
			t.Errorf("%s: before and after are shown: %v", part, known)
		}
		saved(t, ada, path, url.Values{"do": {"keep"}, "part": {part}, "way": {"windows"}, "u": {"0.9"}})
	}
	a := ada.get(path)
	if a.Status != http.StatusOK || strings.Count(a.Body, "New windows and doors · 0.9") != 2 || !strings.Contains(a.Body, "are left out here") {
		t.Fatalf("the result: %d", a.Status)
	}
	ai := ada.connect(true, house)
	windows := []any{map[string]any{"kind": "windows", "objects": []string{"window/A", "door/A"}, "u": 0.8}}
	answer := ai.must("heat_loss", map[string]any{"building_id": house, "try": windows})
	if at(answer, "result.plan.measures.0.u") != 0.8 {
		t.Errorf("tried: %v", at(answer, "result.plan"))
	}
	// a shutter at a window changes nothing here, and is still there afterwards
	total := at(answer, "result.total.watts.high")
	window := regexp.MustCompile(`edit=(op-[a-z0-9-]+)`).FindStringSubmatch(ada.get("/buildings/" + house + "/shutters").Body)
	if window == nil {
		t.Fatal("no window for a shutter")
	}
	edit := map[string]any{"building_id": house, "base_version": at(answer, "head_version.id"), "operations": []any{map[string]any{"op": "set_properties", "id": window[1],
		"values": map[string]any{"core.shutter": "roller", "core.shutter_box": "in_wall"}}}}
	edit["confirm"] = ai.must("edit_model", edit)["confirm"]
	ai.must("edit_model", edit)
	if answer = ai.must("heat_loss", map[string]any{"building_id": house, "try": windows}); total == nil || at(answer, "result.total.watts.high") != total {
		t.Errorf("with a shutter: %v instead of %v", at(answer, "result.total"), total)
	}
	change := map[string]any{"building_id": house, "base_version": at(answer, "head_version.id"), "measures": windows}
	change["confirm"] = ai.must("write_heat", change)["confirm"]
	if stored := ai.must("write_heat", change); at(stored, "result.applied") != true {
		t.Errorf("not stored: %v", stored)
	}
	if list, _ := json.Marshal(ai.must("read_model", map[string]any{"building_id": house, "part": "shutters"})); !strings.Contains(string(list), `"box":"in_wall"`) {
		t.Errorf("the shutter is gone: %s", list)
	}
}
