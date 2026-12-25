package web_test

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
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
		return words(found)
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
		!strings.Contains(text, "Width top ? Width middle ? Width bottom ? Height left, from outside ? Height right, from outside ? Reveal depth ?") {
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
		!strings.Contains(text, "Height left, from outside ? Height right, from outside ? Reveal depth 140 mm measured") {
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
	many := url.Values{"head": {head()}, "opening": {window}, "kind": {"roller"}}
	for range 201 {
		many.Add("also", "op-kitchen-east")
	}
	if a := ada.postForm(base, many); a.Status < 400 || a.Status >= 500 || !strings.Contains(a.Body, "200") {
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
	has(ada.get(home+"/planning"), "straight line only, way not drawn yet", "place assumed")
	if a := ada.get(base + "?edit=" + window); strings.Contains(a.Body, `name="do" value="motor"`) {
		t.Error("a second motor is offered")
	}
}

// Threat: a corrected measure changes nothing, because older values go on counting, or one shows up that nobody measured.
func TestOneMeasureOfAShutterReplacesAllOthers(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, version := ada.create("detached-house")
	base := "/buildings/" + house + "/shutters"
	head := func() string { return headField.FindStringSubmatch(ada.get(base + "?edit=op-kitchen-south").Body)[1] }
	ai := ada.connect(true, house)
	width := func(window string, value int, source string) map[string]any {
		return map[string]any{"kind": "dimension", "target": window, "param": "outside_width_top", "value": value, "sigma": 3, "source": source}
	}
	const twice, guessed = "op-kitchen-south", "op-kitchen-east"
	ai.must("add_observations", map[string]any{"building_id": house, "base_version": version, "observations": []any{
		width(twice, 1900, "survey"), width(twice, 1910, "survey"), width(guessed, 1910, "survey"), width(guessed, 1700, "assumption"),
	}})
	for _, window := range []string{twice, guessed} {
		form := func(more ...string) answer {
			t.Helper()
			a := ada.post(base, append([]string{"head", head(), "opening", window, "kind", "roller", "state", "planned", "box", "on_wall"}, more...)...)
			if a.Status != http.StatusSeeOther {
				t.Fatalf("%s: %d %s", window, a.Status, a.Body)
			}
			return ada.get(base + "?edit=" + window)
		}
		for _, step := range []struct {
			name, want string
			fields     []string
		}{
			{"nothing typed", "So far: 1910 mm, measured", nil},
			{"a new value", "So far: 1812 mm, measured", []string{"outside_width_top", "1812"}},
			{"a guess", "So far: 1800 mm, estimated", []string{"outside_width_top", "1800", "source", "assumption"}},
		} {
			if page := form(step.fields...); !strings.Contains(page.Body, step.want) || strings.Count(page.Body, "So far: ") != 1 {
				t.Errorf("%s, %s: no %q", window, step.name, step.want)
			}
		}
		if page := form("forget", "outside_width_top"); strings.Contains(page.Body, "So far: ") {
			t.Errorf("%s: a value that was taken back is still there", window)
		}
	}
	for name, fields := range map[string][]string{"both": {"outside_width_top", "1812", "forget", "outside_width_top"}, "no measure": {"forget", "width"}} {
		if a := ada.post(base, append([]string{"head", head(), "opening", twice, "kind", "roller", "state", "planned"}, fields...)...); a.Status < 400 || a.Status >= 500 {
			t.Errorf("%s: %d", name, a.Status)
		}
	}
}

func TestTheSameShutterAtOtherWindowsKeepsWhatIsKnown(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	base := "/buildings/" + house + "/shutters"
	page := func(window string) string { return ada.get(base + "?edit=" + window).Body }
	save := func(fields ...string) {
		t.Helper()
		if a := ada.post(base, append([]string{"head", headField.FindStringSubmatch(page("op-kitchen-south"))[1]}, fields...)...); a.Status != http.StatusSeeOther {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
	}
	first := page("op-kitchen-south")
	for _, want := range []string{"What is fitted outside at the window?", "Nothing", "slats that tilt", `name="outside_width_top"`, `name="shutter_box_height"`} {
		if !strings.Contains(first, want) { // before anything is saved
			t.Errorf("no %s", want)
		}
	}
	if fields, more := strings.Index(first, `name="source"`), strings.Index(first, `<details class="choice some">`); fields < 0 || fields > more {
		t.Error("where a measure comes from is asked under More")
	}
	if strings.Contains(first, `name="do" value="motor"`) {
		t.Error("a motor for a shutter that nobody has recorded")
	}
	save("opening", "op-kitchen-east", "kind", "roller", "state", "existing", "box", "in_wall", "access", "inside", "drive", "crank", "side", "left")
	save("opening", "op-kitchen-south", "kind", "roller", "state", "planned", "side", "right", "drive", "motor", "also", "op-kitchen-east")
	east := page("op-kitchen-east")
	for _, want := range []string{`value="planned" checked`, `value="in_wall" checked`, `value="inside" checked`, `value="motor" checked`, `value="left" checked`} {
		if !strings.Contains(east, want) {
			t.Errorf("not copied, or lost: %s", want)
		}
	}
	if !strings.Contains(east, "Now: Roller shutter · Place of the box not known · Drive: Motor, right, seen from inside · planned") {
		t.Error("the tick of the kitchen window in the south does not say what is there")
	}
	if !strings.Contains(east, `name="do" value="motor"`) || !strings.Contains(east, "Plan the motor and its cable") {
		t.Error("a shutter that is to get a motor is not offered one")
	}
	save("opening", "op-kitchen-south", "kind", "none", "also", "op-kitchen-east")
	if east = page("op-kitchen-east"); !strings.Contains(east, `value="none" required checked`) || strings.Contains(east, `value="in_wall" checked`) {
		t.Error("nothing is there any more, but its box is")
	}
}

// Whoever knows the motor and the cable writes down what stands there. It is repeated word for word, at that window only.
func TestWhatIsKnownOfAMotorAndItsCable(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	base := "/buildings/" + house + "/shutters"
	const window, other = "op-kitchen-south", "op-kitchen-east"
	page := func(window string) string { return ada.get(base + "?edit=" + window).Body }
	send := func(fields ...string) int {
		return ada.post(base, append([]string{"head", headField.FindStringSubmatch(page(window))[1], "opening", window}, fields...)...).Status
	}
	first := page(window)
	if more, field := strings.Index(first, `<details class="choice some">`), strings.Index(first, `name="motor"`); more < 0 || field < more || !strings.Contains(first, "Nothing is computed or checked here") {
		t.Error("the motor is not asked under More")
	}
	shutter := []string{"kind", "roller", "state", "existing", "drive", "motor", "also", other}
	if status := send(append(shutter, "motor", strings.Repeat("ä", 201))...); status != http.StatusUnprocessableEntity {
		t.Errorf("a text that is too long: %d", status)
	}
	if status := send(append(shutter, "motor", "\u200b\u2060 \u3164", "cable", "\u200b", "from", "label")...); status != http.StatusSeeOther || strings.Contains(ada.get(base).Body, "Rating plate") {
		t.Error("a text that nobody can see counts as one")
	}
	if status := send(append(shutter, "motor", " 10 Nm,  <b>140 W</b> ", "cable", "NYM-J 4 x 1.5", "from", "label")...); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	list := ada.get(base).Body
	for _, want := range []string{"Motor: 10 Nm, &lt;b&gt;140 W&lt;/b&gt; <small", "Cable: NYM-J 4 x 1.5 <small", "Rating plate or print"} {
		if strings.Count(list, want) < 1 || strings.Contains(want, "Nm") && strings.Count(list, want) != 1 {
			t.Errorf("%q %d times in the list", want, strings.Count(list, want))
		}
	}
	if form := page(window); !strings.Contains(form, `name="motor" value="10 Nm, &lt;b&gt;140 W&lt;/b&gt;"`) || !strings.Contains(form, `value="label" selected`) {
		t.Error("the form has lost what was entered")
	}
	if form := page(other); !strings.Contains(form, `name="motor" value=""`) || !strings.Contains(form, `value="motor" checked`) {
		t.Error("the other window has the motor of this one, or no motor")
	}
	// a planned one is a planned device, with what was entered about it
	shutter[3] = "planned"
	if status := send(append(shutter, "motor", "10 Nm, <b>140 W</b>", "from", "label")...); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	if status := send("do", "motor", "from", "n-board"); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	_, devices, _ := strings.Cut(ada.get("/buildings/"+house+"/planning").Body, "<h2>Planned devices</h2>")
	if devices, _, _ = strings.Cut(devices, "</section>"); strings.Count(devices, "10 Nm, &lt;b&gt;140 W&lt;/b&gt; (Rating plate or print)") != 1 {
		t.Errorf("the planned devices do not say what is known of the motor: %s", words(devices))
	}
	if status := send("kind", "none"); status != http.StatusSeeOther || strings.Contains(ada.get(base).Body, "NYM-J") {
		t.Error("the shutter is gone and its cable is not")
	}
}

// An AI client may enter a longer text than the form takes. The form of that window can still be saved, and names the field
// when somebody makes it longer still.
func TestALongTextAboutAMotorDoesNotLockTheForm(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, version := ada.create("detached-house")
	ai := ada.connect(true, house)
	long := strings.TrimSpace(strings.Repeat("230 V,  50 Hz ", 34))
	edit := map[string]any{"building_id": house, "base_version": version, "operations": []any{map[string]any{"op": "set_properties", "id": "op-kitchen-south",
		"values": map[string]any{"core.shutter": "roller", "core.shutter_motor": long, "core.shutter_cable": "\u200b\u2060"}}}}
	edit["confirm"] = ai.must("edit_model", edit)["confirm"]
	ai.must("edit_model", edit)
	base := "/buildings/" + house + "/shutters"
	send := func(motor string) answer {
		page := ada.get(base + "?edit=op-kitchen-south").Body
		return ada.post(base, "head", headField.FindStringSubmatch(page)[1], "opening", "op-kitchen-south", "kind", "roller", "state", "existing", "drive", "motor", "motor", motor)
	}
	if a := send(long); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, words(a.Body))
	}
	if list := ada.get(base).Body; !strings.Contains(list, long) || strings.Contains(list, "Cable:") {
		t.Error("the text has changed, or a cable that nobody can read is shown")
	}
	if a := send(long + " more"); a.Status != http.StatusUnprocessableEntity || !strings.Contains(words(a.Body), "Shutter motor as given: the text has") {
		t.Errorf("%d %s", a.Status, words(a.Body))
	}
}

// Threat: a text of several lines is changed by a form in which nobody has touched it, because a browser drops the breaks.
func TestSavingTheFormKeepsATextOfSeveralLines(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, version := ada.create("detached-house")
	ai := ada.connect(true, house)
	motor, cable := "10 Nm\n140 W", strings.TrimSpace(strings.Repeat("4 x 1.5\r\nblack\n", 20))
	edit := map[string]any{"building_id": house, "base_version": version, "operations": []any{map[string]any{"op": "set_properties", "id": "op-kitchen-south",
		"values": map[string]any{"core.shutter": "roller", "core.shutter_motor": motor, "core.shutter_cable": cable}}}}
	edit["confirm"] = ai.must("edit_model", edit)["confirm"]
	ai.must("edit_model", edit)
	stored := func() (values [2]any) {
		list, _ := at(ai.must("read_model", map[string]any{"building_id": house, "part": "shutters"}), "result.windows").([]any)
		for _, w := range list {
			if at(w, "id") == "op-kitchen-south" {
				values = [2]any{at(w, "motor_data"), at(w, "cable_data")}
			}
		}
		return values
	}
	before := stored()
	if text, _ := before[0].(string); !strings.Contains(text, "\n") {
		t.Fatalf("%q", before)
	}
	base := "/buildings/" + house + "/shutters"
	page := ada.get(base + "?edit=op-kitchen-south").Body
	field := func(name string) string { // as a browser sends it
		m := regexp.MustCompile(`<input name="` + name + `" value="([^"]*)"`).FindStringSubmatch(page)
		return strings.NewReplacer("\r", "", "\n", "").Replace(html.UnescapeString(m[1]))
	}
	a := ada.post(base, "head", headField.FindStringSubmatch(page)[1], "opening", "op-kitchen-south", "kind", "roller", "state", "existing", "drive", "motor", "motor", field("motor"), "cable", field("cable"))
	if a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, words(a.Body))
	}
	if after := stored(); after != before {
		t.Errorf("%q, was %q", after, before)
	}
}

func TestShuttersForAnAIClient(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, version := ada.create("detached-house")
	ai := ada.connect(true, house)
	edit := map[string]any{"building_id": house, "base_version": version, "operations": []any{
		map[string]any{"op": "set_properties", "id": "op-kitchen-south", "values": map[string]any{"core.shutter": "blind", "core.shutter_box": "in_wall", "core.shutter_drive": "crank",
			"core.shutter_motor": "10 Nm, 140 W", "core.shutter_cable": "4 x 1.5", "core.shutter_motor_from": "data_sheet"}},
	}}
	a := ai.must("edit_model", edit)
	edit["confirm"] = a["confirm"]
	a = ai.must("edit_model", edit)
	version, _ = at(a, "head_version.id").(string)
	list := fmt.Sprint(ai.must("read_model", map[string]any{"building_id": house, "part": "shutters"}))
	for _, want := range []string{"missing:[shutter_box_height shutter_box_depth]", "kind:blind", "no order sizes", "motor_data:10 Nm, 140 W", "cable_data:4 x 1.5", "motor_data_from:data_sheet"} {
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
	if plan := fmt.Sprint(ai.must("read_plan", map[string]any{"building_id": house})); !strings.Contains(plan, "Shutter motor 10 Nm, 140 W (Data sheet)") {
		t.Error(plan)
	}
	if list = fmt.Sprint(ai.must("read_model", map[string]any{"building_id": house, "part": "shutters"})); !strings.Contains(list, "motor_planned:true") {
		t.Error(list)
	}
}

func TestMeasuresThatDoNotBelongToAShutter(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	base := "/buildings/" + house + "/shutters"
	const window, other = "op-kitchen-south", "op-kitchen-east"
	page := func(window string) string { return ada.get(base + "?edit=" + window).Body }
	send := func(fields ...string) answer {
		return ada.post(base, append([]string{"head", headField.FindStringSubmatch(page(window))[1]}, fields...)...)
	}
	save := func(fields ...string) {
		t.Helper()
		if a := send(fields...); a.Status != http.StatusSeeOther {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
	}
	// typed while the box was on the wall, and then the box moved into the reveal: the field is no longer there
	planned := []string{"opening", window, "kind", "roller", "state", "planned", "box", "in_reveal", "outside_width_top", "1812"}
	if a := send(append(planned, "room_above", "240")...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(words(a.Body), "does not belong to what is chosen") {
		t.Errorf("a hidden measure: %d %s", a.Status, words(a.Body))
	}
	save(append(planned, "room_above", "240", "all", "on")...)
	save("opening", window, "kind", "roller", "state", "planned", "box", "in_reveal", "outside_width_mid", "1800", "source", "assumption", "room_above", "230")
	list := words(ada.get(base).Body)
	if want := "Width outside: smallest 1800 mm (estimated), largest 1812 mm"; !strings.Contains(list, want) || strings.Contains(list, want+" (") || !strings.Contains(list, "230 mm estimated") {
		t.Errorf("no %q in %s", want, list)
	}

	// leaves have no box, wherever they come from
	save("opening", other, "kind", "roller", "state", "existing", "box", "on_wall", "shutter_box_height", "200", "shutter_box_depth", "180")
	if !strings.Contains(page(other), "So far: 200 mm") {
		t.Fatal("the box is not recorded")
	}
	if a := send("opening", other, "kind", "hinged", "state", "existing", "shutter_box_width", "1900", "all", "on"); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("the box of a hinged shutter: %d", a.Status)
	}
	save("opening", window, "kind", "hinged", "state", "planned", "also", other)
	for _, kind := range []string{"hinged", "roller"} { // and a new roller shutter does not get the old box
		if text := page(other); strings.Contains(text, "So far: 200 mm") || strings.Contains(text, "So far: 180 mm") {
			t.Errorf("%s: the box that is gone still has its measures", kind)
		}
		if kind == "hinged" {
			save("opening", other, "kind", "roller", "state", "existing", "box", "on_wall")
		}
	}
}

// words is what a page says, without its tags.
func words(body string) string {
	return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(body, " ")), " ")
}
