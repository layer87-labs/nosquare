package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestShutterPage(t *testing.T) {
	i := start(t)
	ada, bo := i.person("ada@example.org"), i.person("bo@example.org")
	house, _ := ada.create("detached-house")
	home := "/buildings/" + house
	base := home + "/shutters"
	has := func(page answer, wanted ...string) {
		t.Helper()
		for _, want := range wanted {
			if page.Status != http.StatusOK || !strings.Contains(page.Body, want) {
				t.Errorf("%d: no %s", page.Status, want)
			}
		}
	}
	at := func(page answer, id string) string { // what the list says about a window
		found := regexp.MustCompile(`(?s)<li id="` + id + `">.*?</li>`).FindString(page.Body)
		return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(found, " ")), " ")
	}
	const window = "op-kitchen-south"
	has(ada.get(home), `href="`+base+`"`)
	page := ada.get(base)
	has(page, "Measured sizes, no order sizes", "Windows nobody has recorded yet: ")
	if text := at(page, window); !strings.Contains(text, "No. 15 · Kitchen · Window") || !strings.Contains(text, "Not recorded yet") {
		t.Error(text)
	}
	if strings.Contains(page.Body, `name="kind"`) || strings.Contains(page.Body, `id="op-living-door"`) {
		t.Error("a form nobody asked for, or a door between two rooms")
	}

	head := func() string { return headField.FindStringSubmatch(ada.get(base + "?edit=" + window).Body)[1] }
	form := func(more ...string) []string {
		return append([]string{"head", head(), "opening", window, "kind", "roller", "state", "planned", "box", "in_reveal", "drive", "belt", "side", "left"}, more...)
	}
	if a := ada.post(base, form("also", "op-kitchen-east")...); a.Status != http.StatusSeeOther || a.Location != base+"?saved=1#"+window {
		t.Fatalf("%d %s %s", a.Status, a.Location, a.Body)
	}
	page = ada.get(base)
	if text := at(page, window); !strings.Contains(text, "planned Roller shutter · Box: Outside in the reveal Drive: Belt, left, seen from inside") ||
		!strings.Contains(text, "Width top ? Width middle ? Width bottom ? Height left ? Height right ? Reveal depth ?") {
		t.Error(text)
	}
	if text := at(page, "op-kitchen-east"); !strings.Contains(text, "Roller shutter") || strings.Contains(text, "left, seen from inside") {
		t.Error(text)
	}
	has(page, "Windows with a missing measure: 2")
	edit := ada.get(base + "?edit=" + window)
	has(edit, `value="roller" required checked`, `value="in_reveal" checked`, `value="left" checked`, "Electrical work is for a qualified electrician", `<option value="n-board">`)

	if a := ada.post(base, form("outside_width_top", "1812", "outside_width_mid", "1805,5", "outside_width_bottom", "1809", "reveal_depth_outside", "140")...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if text := at(ada.get(base), window); !strings.Contains(text, "Width middle 1805.5 mm measured") || !strings.Contains(text, "Width outside: smallest 1805.5 mm, largest 1812 mm") ||
		!strings.Contains(text, "Height left ? Height right ? Reveal depth 140 mm measured") {
		t.Error(text)
	}
	// a new value takes the place of the old one, and says where it comes from
	if a := ada.post(base, form("outside_width_top", "1820", "source", "statement")...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if text := at(ada.get(base), window); !strings.Contains(text, "Width top 1820 mm somebody told me") {
		t.Error(text)
	}

	// Threat: centimetres that are taken for millimetres, and whatever else is no measure.
	for _, value := range []string{"181", "18.1", "x", "NaN", "1e9", "-1800"} {
		if a := ada.post(base, form("outside_width_top", value)...); a.Status != http.StatusUnprocessableEntity && a.Status != http.StatusBadRequest {
			t.Errorf("%s mm: %d", value, a.Status)
		}
	}
	for name, change := range map[string][]string{
		"a kind nobody knows": {"head", head(), "opening", window, "kind", "<b>"}, "no kind": {"head", head(), "opening", window},
		"no such window": {"head", head(), "opening", "op-nowhere", "kind", "roller"}, "a door between rooms": {"head", head(), "opening", "op-living-door", "kind", "roller"},
	} {
		if a := ada.post(base, change...); a.Status < 400 || a.Status >= 500 {
			t.Errorf("%s: %d", name, a.Status)
		}
	}
	// Threat: too many windows at once.
	many := form()
	for n := range 201 {
		many = append(many, "also", fmt.Sprint("op-", n))
	}
	if a := ada.post(base, many...); a.Status < 400 || a.Status >= 500 {
		t.Errorf("201 windows: %d", a.Status)
	}

	// Threat: lost update.
	old := form("kind", "none")
	if a := ada.post(base, "head", head(), "opening", "op-study-north", "kind", "none"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if text := at(ada.get(base), "op-study-north"); !strings.Contains(text, "No shutter") {
		t.Error(text)
	}
	motor := []string{"head", head(), "do", "motor", "opening", window, "from", "n-board"}
	if a := ada.post(base, old...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("a change of an old state: %d", a.Status)
	}
	if a := ada.post(base, append([]string{"head", old[1]}, motor[2:]...)...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("a motor for an old state: %d", a.Status)
	}
	// Threat: a stranger reads or writes, and somebody who may only read writes.
	if a := bo.get(base); a.Status != http.StatusNotFound {
		t.Errorf("a stranger reads: %d", a.Status)
	}
	for _, change := range [][]string{form(), motor} {
		if a := bo.post(base, change...); a.Status != http.StatusNotFound {
			t.Errorf("a stranger writes: %d", a.Status)
		}
	}
	reader := i.join(ada, house, "reader@example.org", "viewer")
	page = reader.get(base)
	has(page, "Measured sizes, no order sizes")
	if strings.Contains(page.Body, "?edit=") || strings.Contains(reader.get(base+"?edit="+window).Body, `name="kind"`) {
		t.Error("a reader is offered to change something")
	}
	for _, change := range [][]string{form(), motor} {
		if a := reader.post(base, change...); a.Status != http.StatusForbidden {
			t.Errorf("a reader writes: %d", a.Status)
		}
	}

	if a := ada.post(base, motor...); a.Status != http.StatusSeeOther || a.Location != base+"?motor=1#"+window {
		t.Fatalf("%d %s %s", a.Status, a.Location, a.Body)
	}
	page = ada.get(base)
	if text := at(page, window); !strings.Contains(text, "motor planned") || !strings.Contains(text, "Belt") {
		t.Error(text)
	}
	has(ada.get(home+"/planning"), "Shutter motor", "no. 15 on the measuring sheet")
	if a := ada.get(base + "?edit=" + window); strings.Contains(a.Body, `value="motor"><input type="hidden" name="opening"`) {
		t.Error("a second motor is offered")
	}
}

func TestShuttersForAnAIClient(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, version := ada.create("detached-house")
	ai := ada.connect(true, house)
	edit := map[string]any{"building_id": house, "base_version": version, "operations": []any{
		map[string]any{"op": "set_properties", "id": "op-kitchen-south", "values": map[string]any{"core.shutter": "blind", "core.shutter_box": "in_wall", "core.shutter_drive": "crank"}},
	}}
	a := ai.must("edit_model", edit)
	edit["confirm"] = a["confirm"]
	a = ai.must("edit_model", edit)
	version, _ = at(a, "head_version.id").(string)
	list := fmt.Sprint(ai.must("read_model", map[string]any{"building_id": house, "part": "shutters"}))
	for _, want := range []string{"missing:[shutter_box_height shutter_box_depth]", "kind:blind", "no order sizes"} {
		if !strings.Contains(list, want) {
			t.Errorf("no %s in %s", want, list)
		}
	}
	plan := map[string]any{"building_id": house, "base_version": version, "device": map[string]any{"type": "elec:shutter_motor", "opening": "op-kitchen-south"}}
	a = ai.must("change_plan", plan)
	plan["confirm"] = a["confirm"]
	if a = ai.must("change_plan", plan); at(a, "result.applied") != true {
		t.Error(a)
	}
	if list = fmt.Sprint(ai.must("read_model", map[string]any{"building_id": house, "part": "shutters"})); !strings.Contains(list, "motor_planned:true") {
		t.Error(list)
	}
}
