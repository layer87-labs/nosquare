package web_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func hiddenField(t *testing.T, a answer, name string) string {
	t.Helper()
	m := regexp.MustCompile(`name="` + name + `" value="([^"]+)"`).FindStringSubmatch(a.Body)
	if m == nil {
		t.Fatalf("%d: no %s", a.Status, name)
	}
	return m[1]
}

// Somebody without an AI client gets from an empty building to solar panels on its roof.
func TestRoofByHand(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	id := strings.TrimPrefix(home, "/buildings/")
	path := home + "/roof"
	if page := ada.get(home + "/solar"); !strings.Contains(page.Body, `href="`+path+`"`) {
		t.Error("the page for solar panels does not lead to the roof")
	}
	if page := ada.get(path); page.Status != http.StatusOK || !strings.Contains(page.Body, `href="`+home+`/rooms/new"`) || strings.Contains(page.Body, `name="shape"`) {
		t.Errorf("%d: a roof without walls", page.Status)
	}
	if a := ada.post(home+"/rooms/new", "storey", "s-ground", "name", "<b>Hall</b>", "width", "1000", "depth", "800", "height", "250", "outer", "30"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(home); !strings.Contains(page.Body, `href="`+path+`"`) {
		t.Error("the building does not lead to the roof")
	}
	if page := ada.get(path); strings.Count(page.Body, `name="shape"`) != 4 || strings.Contains(page.Body, `name="shape" value="gable" required checked`) {
		t.Error("the first step does not ask for the shape, or answers itself")
	}
	form := path + "?shape=gable&heights=outside"
	page := ada.get(form)
	head := hiddenField(t, page, "head")
	if page.Status != http.StatusOK || !strings.Contains(page.Body, "A and C · 10.6\u00a0m") || strings.Contains(page.Body, "<b>Hall") || strings.Contains(page.Body, " selected") || strings.Contains(page.Body, `name="eaves" value="0`) {
		t.Fatalf("%d %s", page.Status, page.Body)
	}
	good := map[string]string{"head": head, "shape": "gable", "heights": "outside", "over": "s-ground", "side": "A", "eaves": "300", "eaves_from": "plan", "pitch": "38,5", "ridge_from": "assumption"}
	send := func(change ...string) url.Values {
		v := url.Values{}
		for k, x := range good {
			v.Set(k, x)
		}
		for i := 0; i < len(change); i += 2 {
			v.Set(change[i], change[i+1])
		}
		return v
	}
	for what, change := range map[string][]string{
		"words":         {"eaves", "high"},
		"metres":        {"eaves", "2,5"},
		"nothing":       {"eaves", "", "pitch", ""},
		"both":          {"ridge", "600"},
		"no source":     {"eaves_from", ""},
		"other source":  {"eaves_from", "survey<script>"},
		"no side":       {"side", ""},
		"steep":         {"pitch", "89"},
		"not a number":  {"pitch", "NaN"},
		"endless":       {"pitch", "Inf"},
		"overhang":      {"overhang", "900", "overhang_from", "plan"},
		"lonely number": {"overhang", "50"},
		"shape":         {"shape", "mansard"},
		"storey":        {"from", "s-other"},
	} {
		a := ada.postForm(path, send(change...))
		if a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
		if what == "steep" && (!strings.Contains(a.Body, `name="pitch" value="89"`) || !strings.Contains(a.Body, `name="eaves" value="300"`) || !strings.Contains(a.Body, `<option value="plan" selected>`) || !strings.Contains(a.Body, "between 3 and 75 degrees")) {
			t.Errorf("what was typed is gone: %s", a.Body)
		}
	}
	// Threat: somebody who may only read, or a stranger, writes.
	vic := i.join(ada, id, "viewer@example.org", "viewer")
	if a := vic.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, "<form method=\"post\" action=\""+path) || strings.Contains(a.Body, `name="shape"`) {
		t.Errorf("viewer: %d", a.Status)
	}
	if a := vic.postForm(path, send()); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer writes: %d", a.Status)
	}
	eve := i.person("eve@example.org")
	if a, b := eve.get(path), eve.postForm(path, send()); a.Status != http.StatusNotFound || b.Status != http.StatusNotFound {
		t.Errorf("stranger: %d %d", a.Status, b.Status)
	}
	// Threat: another page sends the form in the name of somebody who is signed in.
	if a := ada.from("127.0.0.1", "POST", path, send().Encode(), "Origin", "https://evil.example.com"); a.Status != http.StatusForbidden {
		t.Errorf("from another page: %d", a.Status)
	}
	if a := ada.postForm(path, send()); a.Status != http.StatusSeeOther || a.Location != path+"?saved=1" {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// Threat: a lost update from a page that was open before.
	if a := ada.postForm(path, send("eaves", "400")); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	page = ada.get(path + "?saved=1")
	for _, want := range []string{"300 cm <small>from a plan", "38.5° <small>estimated", "not known", `href="` + home + `/solar"`, path + "?change=1"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if a := vic.get(path + "?change=1"); a.Status != http.StatusOK || strings.Contains(a.Body, `name="eaves"`) {
		t.Errorf("viewer sees the form: %d", a.Status)
	}
	solar := ada.get(home + "/solar")
	if !strings.Contains(solar.Body, `value="e-roof 1"`) {
		t.Fatal("no roof to lay panels on")
	}
	if a := ada.post(home+"/solar", "head", hiddenField(t, solar, "head"), "do", "lay", "side", "e-roof 1", "width", "1134", "length", "1762", "edge", "300", "gap", "20", "clearance", "200"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// panels on such a roof move like all others
	solar = ada.get(home + "/solar")
	field := regexp.MustCompile(`name="do" value="move"><input type="hidden" name="id" value="([^"]+)"`).FindStringSubmatch(solar.Body)
	if field == nil {
		t.Fatal("no panels to move")
	}
	if a := ada.post(home+"/solar", "head", hiddenField(t, solar, "head"), "do", "move", "id", field[1], "panels", "2,1", "way", "up", "far", "500"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	const fixed, beyond = "Panels on this side of the roof were moved", "Moved panels lie too near to the edge"
	if body := ada.get(home + "/solar").Body; !strings.Contains(body, fixed) || strings.Contains(body, beyond) {
		t.Error("the panel was not moved")
	}
	change := ada.get(path + "?change=1")
	if !strings.Contains(change.Body, `name="pitch" value="38.5"`) || !strings.Contains(change.Body, `name="side" value="A" required checked`) {
		t.Errorf("the form is not filled in: %s", change.Body)
	}
	if a := ada.postForm(path, send("head", hiddenField(t, change, "head"), "shape", "shed")); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "are on this roof") {
		t.Errorf("the panels lost their roof: %d", a.Status)
	}
	if a := ada.postForm(path, send("head", hiddenField(t, change, "head"), "eaves", "320", "eaves_from", "survey")); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(path); !strings.Contains(page.Body, "320 cm <small>measured") {
		t.Error("the change is not there")
	}
	// other heights leave them where they are, and a slope that got too short says so
	if body := ada.get(home + "/solar").Body; !strings.Contains(body, fixed) || strings.Contains(body, beyond) {
		t.Error("higher eaves changed the panels")
	}
	if a := ada.postForm(path, send("head", hiddenField(t, ada.get(path+"?change=1"), "head"), "pitch", "10")); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if body := ada.get(home + "/solar").Body; !strings.Contains(body, beyond) {
		t.Error("nothing says that a panel lies beyond the edge now")
	}
	if a := ada.get("/buildings/not-one/roof"); a.Status != http.StatusNotFound {
		t.Errorf("%d", a.Status)
	}
}

func TestRoofFromFilesStays(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, head := ada.create("detached-house")
	path := "/buildings/" + house + "/roof"
	for _, address := range []string{path, path + "?change=1", path + "?change=1&shape=gable&heights=inside"} {
		if a := ada.get(address); a.Status != http.StatusOK || strings.Contains(a.Body, `name="eaves"`) || strings.Contains(a.Body, `name="shape"`) || !strings.Contains(a.Body, "leaves it alone") {
			t.Errorf("%s: %d", address, a.Status)
		}
	}
	if a := ada.post(path, "head", head, "shape", "gable", "heights", "outside", "side", "A", "eaves", "300", "eaves_from", "plan", "pitch", "30", "ridge_from", "plan"); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("%d", a.Status)
	}
	if a := ada.get("/buildings/" + house + "/solar"); !strings.Contains(a.Body, `value="`+head+`"`) {
		t.Error("there is another version")
	}
}

// A roof with a thickness that somebody measured to the millimetre can be saved again as it is, and a mistake in the
// first step is named.
// Two numbers are enough for a flat roof, and what is not known is called so.
func TestFlatRoofByHand(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30")
	path := home + "/roof"
	form := ada.get(path + "?shape=flat&heights=inside")
	if form.Status != http.StatusOK || !strings.Contains(form.Body, `name="side" value="" required checked`) || !strings.Contains(form.Body, "Fall, %") ||
		strings.Contains(form.Body, `name="pitch"`) || strings.Contains(form.Body, `name="ridge"`) || strings.Contains(form.Body, `name="sides"`) {
		t.Fatalf("%d %s", form.Status, form.Body)
	}
	send := func(more ...string) answer {
		return ada.post(path, append([]string{"head", hiddenField(t, ada.get(path+"?change=1&shape=flat&heights=inside"), "head"), "shape", "flat", "heights", "inside", "over", "s-ground", "eaves", "250", "eaves_from", "survey"}, more...)...)
	}
	for want, more := range map[string][]string{
		"that the roof falls to": {"fall", "2", "fall_from", "plan"},
		"a shed roof":            {"fall", "20", "fall_from", "plan", "side", "A"},
		"say for every measure":  {"fall", "2", "side", "A"},
	} {
		if a := send(more...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, want) || !strings.Contains(a.Body, `name="fall" value="`+more[1]+`"`) {
			t.Errorf("%s: %d", want, a.Status)
		}
	}
	if a := send(); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page := ada.get(path)
	for _, want := range []string{"<h2>Flat roof</h2>", "Roof height</dt><dd>250 cm <small>measured", "Fall</dt><dd>not known <small>the model is level", "Overhang</dt><dd>not known"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if strings.Contains(page.Body, "Falls to") || strings.Contains(page.Body, "Pitch") || strings.Contains(page.Body, `class="notice"`) {
		t.Errorf("the page says too much: %s", page.Body)
	}
	if solar := ada.get(home + "/solar"); !strings.Contains(solar.Body, "m² · fall not known") || strings.Contains(solar.Body, "0°") || strings.Contains(solar.Body, ">1 · flat roof") {
		t.Errorf("the page for panels gives the roof a pitch that nobody knows: %s", solar.Body)
	}
	if a := send("fall", "1.5", "fall_from", "survey", "side", "B"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(path); !strings.Contains(page.Body, "Falls to</dt><dd>B") || !strings.Contains(page.Body, "Fall</dt><dd>1.5 % <small>measured") {
		t.Errorf("%s", page.Body)
	}
	if change := ada.get(path + "?change=1"); !strings.Contains(change.Body, `name="fall" value="1.5"`) || !strings.Contains(change.Body, `name="side" value="B" required checked`) {
		t.Errorf("the form is not filled in: %s", change.Body)
	}
	if solar := ada.get(home + "/solar"); !strings.Contains(solar.Body, `value="e-roof 1"`) {
		t.Error("no roof to lay panels on")
	}
}

func TestRoofTakesMillimetresAndNamesMistakes(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30")
	path := home + "/roof"
	values := func(more ...string) []string {
		head := hiddenField(t, ada.get(path+"?change=1&shape=gable&heights=inside"), "head")
		return append([]string{"head", head, "shape", "gable", "heights", "inside", "over", "s-ground", "side", "A", "eaves_from", "survey", "ridge", "390", "ridge_from", "survey"}, more...)
	}
	for _, x := range []string{"shape", "heights"} {
		send := values("eaves", "110", x, "none")
		if a := ada.post(path, send...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, `role="alert"`) || !strings.Contains(a.Body, "Not saved yet") {
			t.Errorf("%s: %d without a word", x, a.Status)
		}
	}
	// 2.5 could be metres
	for name, wrong := range map[string]string{"eaves": "2.5", "overhang": "2,5", "thickness": "0.2"} {
		send := values("overhang_from", "survey", "thickness_from", "survey")
		if name != "eaves" {
			send = append(send, "eaves", "110")
		}
		if a := ada.post(path, append(send, name, wrong)...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "2.5 m is 250") {
			t.Errorf("%s %s: %d %s", name, wrong, a.Status, a.Body)
		}
	}
	if a := ada.post(path, values("eaves", "110", "thickness", "24.53", "thickness_from", "survey", "overhang", "50,5", "overhang_from", "survey")...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page := ada.get(path + "?change=1")
	if !strings.Contains(page.Body, `name="thickness" value="24.53"`) || !strings.Contains(page.Body, `name="overhang" value="50.5"`) || !strings.Contains(ada.get(path).Body, "24.53 cm") {
		t.Error("a measured value was rounded")
	}
	// somebody else has measured the knee wall to the millimetre
	house := strings.TrimPrefix(home, "/buildings/")
	ai := ada.connect(true, house)
	added, failed := ai.call("add_observations", map[string]any{"building_id": house, "base_version": hiddenField(t, page, "head"), "session": "knee",
		"observations": []any{map[string]any{"kind": "dimension", "target": "e-roof", "param": "eaves_height_inside", "value": 455, "sigma": 2, "source": "survey"}}})
	if failed != "" {
		t.Fatal(failed, added)
	}
	page = ada.get(path + "?change=1")
	if !strings.Contains(page.Body, `name="eaves" value="45.5"`) {
		t.Fatalf("the measured value is not there: %s", page.Body)
	}
	if a := ada.post(path, values("eaves", "45.5", "thickness", "24.53", "thickness_from", "survey", "overhang", "50.5", "overhang_from", "survey")...); a.Status != http.StatusSeeOther {
		t.Errorf("%d: a value of the roof cannot come back as it was: %s", a.Status, a.Body)
	}
	// and the ceiling 8 cm below the slope: the page says so, and leads to the form
	if page := ada.get(path); strings.Contains(page.Body, "lies lower than the roof") {
		t.Error("a difference that nobody measured")
	}
	var rows []any
	for n := range 4 {
		rows = append(rows, map[string]any{"kind": "clear_height", "at": "p-hall-" + itoa(n+1), "value": 375, "sigma": 5, "source": "survey"})
	}
	send := map[string]any{"building_id": house, "base_version": hiddenField(t, ada.get(path+"?change=1"), "head"), "session": "ceiling", "observations": rows}
	added = ai.must("add_observations", send)
	if added["confirm"] != nil {
		send["confirm"] = added["confirm"]
		ai.must("add_observations", send)
	}
	if page := ada.get(path); !strings.Contains(page.Body, "lies lower than the roof here: Hall (8 cm)") || !strings.Contains(page.Body, `href="`+path+`?change=1"`) {
		t.Errorf("%v: the page is silent: %s", added, page.Body)
	}
}

// Another shape has no place for some values. The page names those of somebody else before anything is stored.
func TestRoofSaysWhatAnotherShapeDrops(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30")
	path := home + "/roof"
	if a := ada.post(path, "head", hiddenField(t, ada.get(path+"?shape=gable&heights=outside"), "head"), "shape", "gable", "heights", "outside", "over", "s-ground", "side", "A",
		"eaves", "300", "eaves_from", "plan", "pitch", "38", "ridge_from", "plan"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	const says = "Somebody else has recorded for this roof"
	if a := ada.get(path + "?change=1&shape=flat&heights=outside"); a.Status != http.StatusOK || strings.Contains(a.Body, says) {
		t.Errorf("the values of the form itself: %d %s", a.Status, a.Body)
	}
	head := hiddenField(t, ada.get(path+"?change=1"), "head")
	if a := ada.api("POST", home+"/observations", []byte(`{"session": "2026-12-23-a", "message": "pitch", "confirmed": true, "observations": [{"kind": "dimension", "target": "e-roof", "param": "pitch", "value": 38.4, "sigma": 1, "source": "survey"}]}`), "Content-Type", "application/json", "If-Match", `"`+head+`"`); a.Status >= 300 {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	for _, x := range [][2]string{{"?change=1&shape=flat&heights=outside", says + ": Pitch 38.4° (measured)."}, {"?change=1&shape=shed&heights=outside", says}, {"?change=1&shape=gable&heights=inside", says}} {
		if a := ada.get(path + x[0]); !strings.Contains(a.Body, x[1]) {
			t.Errorf("%s: %s", x[0], a.Body)
		}
	}
	if a := ada.get(path + "?change=1"); strings.Contains(a.Body, says) || !strings.Contains(a.Body, `name="pitch" value="38.4"`) {
		t.Errorf("%s", a.Body)
	}
}

// Four measures are enough for a hipped roof, and what is not known about its short sides is said.
func TestHippedRoofByHand(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30")
	path := home + "/roof"
	if a := ada.get(path + "?change=kind"); !strings.Contains(a.Body, `value="hip"`) || !strings.Contains(a.Body, "Hipped roof") {
		t.Fatalf("%s", a.Body)
	}
	form := ada.get(path + "?shape=hip&heights=outside")
	if form.Status != http.StatusOK || strings.Contains(form.Body, `name="side"`) || strings.Contains(form.Body, `name="sides"`) || !strings.Contains(form.Body, `name="hip_pitch"`) || !strings.Contains(form.Body, "The ridge runs along the longer sides") {
		t.Fatalf("%d %s", form.Status, form.Body)
	}
	send := func(more ...string) answer {
		return ada.post(path, append([]string{"head", hiddenField(t, ada.get(path+"?change=1&shape=hip&heights=outside"), "head"), "shape", "hip", "heights", "outside", "over", "s-ground",
			"eaves", "300", "eaves_from", "plan", "pitch", "45", "ridge_from", "plan"}, more...)...)
	}
	if a := send("hip_pitch", "50"); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "say for every measure") || !strings.Contains(a.Body, `name="hip_pitch" value="50"`) || !strings.Contains(a.Body, "<details class=\"choice\" open>") {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	if a := send(); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page := ada.get(path)
	for _, want := range []string{"<h2>Hipped roof</h2>", "Pitch</dt><dd>45° <small>from a plan", "Pitch of the short sides</dt><dd>not known <small>as the long sides in the model", "Overhang</dt><dd>not known"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page does not say %q: %s", want, page.Body)
		}
	}
	if strings.Contains(page.Body, "Eaves</dt>") || strings.Contains(page.Body, "Gable") {
		t.Errorf("the page says too much: %s", page.Body)
	}
	if a := send("hip_pitch", "52.5", "hip_pitch_from", "survey"); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "the short sides have 52.5 degrees and the long ones 45") {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	if a := send("hip_pitch", "45.2", "hip_pitch_from", "survey"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if change := ada.get(path + "?change=1"); !strings.Contains(change.Body, `name="hip_pitch" value="45.2"`) {
		t.Errorf("%s", change.Body)
	}
	if solar := ada.get(home + "/solar"); strings.Count(solar.Body, `<option value="e-roof `) != 4 {
		t.Errorf("%s", solar.Body)
	}
}
