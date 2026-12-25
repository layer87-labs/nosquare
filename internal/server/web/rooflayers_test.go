package web_test

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// layersForm is what the form sends: the fields of the page and one row for each layer, from outside to inside.
func layersForm(head, do string, rows [][9]string, more ...string) url.Values {
	v := url.Values{"head": {head}, "do": {do}, "roof": {"e-roof"}}
	for _, row := range rows {
		for i, name := range []string{"id", "kind", "material", "thickness", "from", "between", "width", "spacing", "ribs_from"} {
			v.Add(name, row[i])
		}
	}
	for i := 0; i < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

// Somebody enters the layers of the roof, asks what insulation below the rafters does, and only then stores it.
func TestRoofLayersByHand(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	id, roof, path := strings.TrimPrefix(home, "/buildings/"), home+"/roof", home+"/roof/layers"
	if a := ada.get(path); a.Status != http.StatusSeeOther || a.Location != roof {
		t.Errorf("no roof yet: %d %s", a.Status, a.Location)
	}
	if a := ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := ada.postForm(roof, url.Values{"head": {hiddenField(t, ada.get(roof+"?shape=gable&heights=inside"), "head")}, "shape": {"gable"}, "heights": {"inside"}, "over": {"s-ground"}, "side": {"A"},
		"eaves": {"300"}, "eaves_from": {"survey"}, "ridge": {"600"}, "ridge_from": {"survey"}}); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(roof); !strings.Contains(page.Body, `href="`+path+`"`) {
		t.Error("the roof does not lead to its layers")
	}
	page := ada.get(path)
	if page.Status != http.StatusOK || !strings.Contains(page.Body, "Thickness now: not known") || strings.Contains(page.Body, " selected") || strings.Contains(page.Body, `name="stays"`) {
		t.Fatalf("a roof of which nobody knows the layers: %d %s", page.Status, page.Body)
	}
	head := hiddenField(t, page, "head")
	rows := [][9]string{
		{"", "covering", "Clay <b>tiles", "60", "assumption"},
		{"", "rafters", "Spruce", "180", "survey", "Mineral wool", "80", "700", "plan"},
		{}, // left empty
	}
	// Threat: a button of a row, or a look at what would change, stores something.
	for do, want := range map[string]string{"below:0": `id="layer-3"`, "above:0": `id="layer-3"`, "up:1": `id="layer-0"><fieldset><legend>1 · Rafters`, "down:0": `id="layer-0"><fieldset><legend>1 · Rafters`, "remove:0": `id="layer-0"><fieldset><legend>1 · Rafters`,
		"look": "Nothing is stored yet", "": "Nothing is stored yet", "up:x": "Nothing is stored yet", "remove:9": "Nothing is stored yet"} {
		a := ada.postForm(path, layersForm(head, do, rows))
		if a.Status != http.StatusOK || !strings.Contains(a.Body, want) || !strings.Contains(a.Body, `value="Mineral wool"`) {
			t.Errorf("%q: %d %s", do, a.Status, a.Body)
		}
		if hiddenField(t, ada.get(path), "head") != head {
			t.Fatalf("%q has stored something", do)
		}
	}
	for what, x := range map[string]url.Values{
		"words":      layersForm(head, "save", [][9]string{{"", "covering", "Slate", "thick", "survey"}}),
		"no source":  layersForm(head, "save", [][9]string{{"", "covering", "Slate", "60", ""}}),
		"no kind":    layersForm(head, "look", [][9]string{{"", "", "Slate", "60", "survey"}}),
		"other kind": layersForm(head, "save", [][9]string{{"", "<script>", "Slate", "60", "survey"}}),
		"endless":    layersForm(head, "save", [][9]string{{"", "covering", "Slate", "Inf", "survey"}}),
		"no layer":   layersForm(head, "save", [][9]string{{"x", "covering", "Slate", "60", "survey"}}),
		"no side":    layersForm(head, "save", rows, "stays", "top"),
		"whole":      layersForm(head, "save", rows, "total", "3000", "total_from", "plan"),
	} {
		if a := ada.postForm(path, x); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, `role="alert"`) || strings.Contains(a.Body, "<script>") {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	good := layersForm(head, "save", rows)
	// Threat: somebody who may only read, or a stranger, writes.
	vic, eve := i.join(ada, id, "viewer@example.org", "viewer"), i.person("eve@example.org")
	if a := vic.postForm(path, good); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer writes: %d", a.Status)
	}
	if a, b := eve.get(path), eve.postForm(path, good); a.Status != http.StatusNotFound || b.Status != http.StatusNotFound {
		t.Errorf("stranger: %d %d", a.Status, b.Status)
	}
	// Threat: another page sends the form in the name of somebody who is signed in.
	if a := ada.from("127.0.0.1", "POST", path, good.Encode(), "Origin", "https://evil.example.com"); a.Status != http.StatusForbidden {
		t.Errorf("from another page: %d", a.Status)
	}
	if a := ada.postForm(path, good); a.Status != http.StatusSeeOther || a.Location != path+"?roof=e-roof&saved=1" {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// Threat: a lost update from a page that was open before.
	for _, do := range []string{"save", "look", "up:1"} {
		if a := ada.postForm(path, layersForm(head, do, rows)); a.Status != http.StatusPreconditionFailed {
			t.Errorf("stale %s: %d", do, a.Status)
		}
	}
	page = ada.get(path)
	for _, want := range []string{"Thickness now: 24.0\u00a0cm (at least partly estimated)", `value="Clay &lt;b&gt;tiles"`, `value="Mineral wool"`, `<option value="survey" selected>`, `name="stays"`} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page does not say %q: %s", want, page.Body)
		}
	}
	// Threat: a name breaks out of the drawing.
	if text := "from inside to outside: Rafters, 180\u00a0mm, Spruce, between them Mineral wool; Covering, 60\u00a0mm, estimated, Clay &lt;b&gt;tiles."; strings.Count(page.Body, `<svg class="section layered"`) != 1 || !strings.Contains(page.Body, text) || !strings.Contains(vic.get(path).Body, text) {
		t.Errorf("no section, or it does not say what is in it: %s", page.Body)
	}
	if a := vic.get(home + "/view"); !strings.Contains(a.Body, `roof-href="`+path+`?roof="`) {
		t.Error("the 3D view does not know where the layers of a roof are")
	}
	if a := vic.get(home + "/view?version=" + head); a.Status != http.StatusOK || strings.Contains(a.Body, "roof-href") {
		t.Errorf("an earlier version leads to the layers of today: %d", a.Status)
	}
	if a := vic.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, `name="kind"`) || !strings.Contains(a.Body, "between them Mineral wool, 80 mm wide, 700 mm from middle to middle") {
		t.Errorf("viewer: %d %s", a.Status, a.Body)
	}
	if a := ada.get(roof); !strings.Contains(a.Body, "24.0\u00a0cm <small>from its layers, at least one of them estimated") {
		t.Errorf("the page of the roof: %s", a.Body)
	}

	// 60 mm below the rafters: the slope in the room comes down by 60 mm / cos of the pitch, the covering stays.
	ids := regexp.MustCompile(`name="id" value="([^"]*)"`).FindAllStringSubmatch(page.Body, -1)
	if len(ids) != 2 {
		t.Fatalf("%d layers", len(ids))
	}
	rows[0][0], rows[1][0], rows[2] = ids[0][1], ids[1][1], [9]string{"", "insulation", "Wood fibre", "60", "assumption"}
	head = hiddenField(t, page, "head")
	work := ada.postForm(path, layersForm(head, "look", rows, "stays", "outside"))
	for _, want := range []string{"24.0\u00a0cm (at least partly estimated) → 30.0\u00a0cm (at least partly estimated)", "<dd>stays</dd>", "<dd>7.5 cm lower</dd>", "<figcaption>Before</figcaption>", "<figcaption>After</figcaption>", "from inside to outside: Insulation, 60\u00a0mm, estimated, Wood fibre; Rafters", `name="do" value="save"`} {
		if !strings.Contains(work.Body, want) {
			t.Errorf("the page does not say %q: %s", want, work.Body)
		}
	}
	if a := ada.postForm(path, layersForm(head, "save", rows, "stays", "outside")); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := ada.get(path); !strings.Contains(a.Body, "Thickness now: 30.0\u00a0cm") {
		t.Errorf("%s", a.Body)
	}
	if a := ada.get(roof); !strings.Contains(a.Body, "292.5 cm <small>estimated") {
		t.Errorf("the height at the eaves has not moved along, or an estimate has become a measurement: %s", a.Body)
	}
}

// An AI client enters layers as the page does: it shows them first, stores them with the token, and only where it may.
func TestRoofLayersByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=Terrace", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	house, head := field(t, made, "building"), field(t, made, "id")
	client := ada.connect(true, house)
	asked := client.must("read_model", map[string]any{"building_id": house, "part": "roof_layers"})
	layers := at(asked, "result.layers").([]any)
	if len(layers) != 7 || at(asked, "result.roof") != "e-roof" || at(asked, "result.layers.2.between") != "Wood fibre" {
		t.Fatalf("%v", asked)
	}
	op := map[string]any{"roof": "e-roof", "work": "inside", "total": at(asked, "result.total"),
		"layers": append([]any{map[string]any{"function": "insulation", "material": "Hemp", "thickness": map[string]any{"value": 40, "source": "assumption"}}}, layers...)}
	change := func(more ...any) map[string]any {
		a := map[string]any{"building_id": house, "base_version": head, "operations": []any{map[string]any{"op": "roof_layers", "roof_layers": op}}}
		for i := 0; i < len(more); i += 2 {
			a[more[i].(string)] = more[i+1]
		}
		return a
	}
	preview := client.must("edit_model", change())
	if at(preview, "result.applied") != false || at(preview, "result.roof_layers.withdrawn.value") != 250.0 || at(preview, "result.roof_layers.after.known") != true {
		t.Fatalf("%v", preview)
	}
	if n := i.count(`select count(*) from versions`); n != 1 {
		t.Fatalf("stored without asking: %d versions", n)
	}
	// Threat: a token for one change stores another one.
	op["work"] = "outside"
	if _, problem := client.call("edit_model", change("confirm", preview["confirm"])); !strings.HasPrefix(problem, "E_CONFIRM") {
		t.Errorf("%q", problem)
	}
	op["work"] = "inside"
	// Threat: a connection that may only read, or one of somebody who may only read, changes the roof.
	vic := i.join(ada, house, "viewer@example.org", "viewer")
	for _, only := range []*ai{ada.connect(false, house), vic.connect(true, house)} {
		if _, problem := only.call("edit_model", change()); problem == "" {
			t.Error("changed by somebody who may only read")
		}
		if a := only.must("read_model", map[string]any{"building_id": house, "part": "roof_layers"}); len(at(a, "result.layers").([]any)) != 7 {
			t.Error("cannot read the layers")
		}
	}
	op["plan"] = "keep"
	if kept := client.must("edit_model", change()); at(kept, "result.applied") != false || !strings.Contains(fmt.Sprint(at(kept, "result.remarks")), "this is kept as a plan") {
		t.Errorf("%v", kept)
	}
	delete(op, "plan")
	if done := client.must("edit_model", change("confirm", preview["confirm"])); at(done, "result.applied") != true {
		t.Fatalf("%v", done)
	}
	if page := ada.get("/buildings/" + house + "/roof/layers"); !strings.Contains(page.Body, "Insulation, 40\u00a0mm, estimated, Hemp; Boards") {
		t.Errorf("the page does not show the new layer: %s", page.Body)
	}
	// What was read before is no longer the present state.
	if _, problem := client.call("edit_model", change()); !strings.Contains(problem, "E_VERSION_CONFLICT") {
		t.Errorf("%q", problem)
	}
}

// One side of a roof gets layers of its own in the browser, and gives them up again.
func TestLayersOfOneSideByHand(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=Terrace", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	house := field(t, made, "building")
	path := "/buildings/" + house + "/roof/layers"
	link := `href="` + path + `?roof=e-roof&amp;side=yard"`
	page := ada.get(path)
	if !strings.Contains(page.Body, link) || strings.Count(page.Body, "like the roof</small>") != 2 || strings.Contains(page.Body, `name="side"`) || strings.Contains(page.Body, `value="like"`) {
		t.Fatalf("the usual case: %s", page.Body)
	}
	if a := ada.get(path + "?side=<b>"); a.Status == http.StatusOK || strings.Contains(a.Body, "<b>") {
		t.Errorf("a side that is not there: %d", a.Status)
	}
	side := ada.get(path + "?roof=e-roof&side=yard")
	if side.Status != http.StatusOK || !strings.Contains(side.Body, "This side has the layers of the roof so far") || hiddenField(t, side, "side") != "yard" || strings.Contains(side.Body, `value="like"`) {
		t.Fatalf("%d %s", side.Status, side.Body)
	}
	head := hiddenField(t, side, "head")
	form := func(do string, rows ...[9]string) url.Values {
		return layersForm(head, do, rows, "side", "yard")
	}
	if !strings.Contains(side.Body, "This whole side, mm") || strings.Contains(side.Body, "Whole roof, mm") || !strings.Contains(side.Body, "does not count for a side with layers of its own") {
		t.Error("the thickness is asked for as that of the roof")
	}
	rows := [][9]string{{"", "covering", "Zinc", "5", "plan"}, {"", "boards", "Spruce", "24", "survey"}}
	total := []string{"total", "29", "total_from", "plan"}
	look := ada.postForm(path, layersForm(head, "look", rows, append(total, "side", "yard")...))
	if n := strings.Count(look.Body, "Nothing is said here about heat, damp or load"); n != 1 || strings.Index(look.Body, "about heat, damp or load") > strings.Index(look.Body, `value="look"`) {
		t.Errorf("the sentence about heat, damp and load is there %d times, or not beside the button that saves", n)
	}
	for _, want := range []string{"Side yard", "25.0\u00a0cm → 2.9\u00a0cm", "Nothing is stored yet", `<input type="hidden" name="side" value="yard">`} {
		if !strings.Contains(look.Body, want) {
			t.Errorf("the page does not say %q: %s", want, look.Body)
		}
	}
	if a := ada.postForm(path, layersForm(head, "save", rows, append(total, "side", "yard")...)); a.Status != http.StatusSeeOther || a.Location != path+"?roof=e-roof&saved=1&side=yard" {
		t.Fatalf("%d %s %s", a.Status, a.Location, a.Body)
	}
	if a := ada.get(path); !strings.Contains(a.Body, "layers of its own</small>") || !strings.Contains(a.Body, `value="Clay tiles"`) || strings.Contains(a.Body, `value="Zinc"`) {
		t.Errorf("the roof: %s", a.Body)
	}
	side = ada.get(path + "?roof=e-roof&side=yard")
	head = hiddenField(t, side, "head")
	if !strings.Contains(side.Body, `value="Zinc"`) || !strings.Contains(side.Body, `value="like"`) {
		t.Errorf("the side: %s", side.Body)
	}
	like := ada.postForm(path, layersForm(head, "like", rows, append(total, "side", "yard")...))
	if !strings.Contains(like.Body, "The 29 mm that were given for this side") || !strings.Contains(like.Body, `name="total" value=""`) || !strings.Contains(like.Body, "layers of the roof again") || !strings.Contains(like.Body, "2.9\u00a0cm → 25.0\u00a0cm") || strings.Count(like.Body, `<svg class="section layered"`) != 2 {
		t.Errorf("%s", like.Body)
	}
	if a := ada.postForm(path, form("save")); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := ada.get(path); strings.Count(a.Body, "like the roof</small>") != 2 {
		t.Errorf("not like the roof again: %s", a.Body)
	}
}

// Threat: the preview refuses in another language than the page, or keeps quiet about layers of a side that do not add up
// to the thickness that was given for the whole roof and still counts for it.
func TestLayersOfOneSideAgainstTheRoof(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	path := "/buildings/" + house + "/roof/layers"
	address := path + "?roof=e-roof&side=north"
	head := hiddenField(t, ada.get(path), "head")
	if a := ada.postForm(path, layersForm(head, "save", nil, "total", "300", "total_from", "plan")); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	side := ada.get(address)
	if head = hiddenField(t, side, "head"); !strings.Contains(side.Body, "if it is better known than the layers") {
		t.Errorf("the hint: %s", side.Body)
	}
	const warning = "add up to 400 mm, but 300 mm were given for the whole roof"
	rows := [][9]string{{"", "rafters", "Spruce", "400", "assumption"}}
	if a := ada.postForm(path, layersForm(head, "look", rows, "side", "north")); a.Status != http.StatusOK || strings.Count(a.Body, warning) != 1 {
		t.Errorf("before it is saved: %d %s", a.Status, a.Body)
	}
	ada.post("/language", "language", "de")
	for _, do := range []string{"look", "save"} {
		a := ada.postForm(path, layersForm(head, do, [][9]string{{"", "rafters", "Spruce", "4000", "survey"}}, "side", "north"))
		if a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "eine Schicht ist zwischen 0.1 und 1000 mm dick") {
			t.Errorf("%s: %d %s", do, a.Status, a.Body)
		}
	}
	ada.post("/language", "language", "en")
	if a := ada.postForm(path, layersForm(head, "save", rows, "side", "north")); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := ada.get(address); strings.Count(a.Body, warning) != 1 {
		t.Errorf("once it is saved: %s", a.Body)
	}
	if a := ada.get(path); strings.Contains(a.Body, "add up to") {
		t.Errorf("the roof itself has no layers: %s", a.Body)
	}
}

// Somebody keeps insulation as a plan, changes it, and enters it as built when the work is done.
func TestAPlannedRoofByHand(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=Terrace", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	house := field(t, made, "building")
	path := "/buildings/" + house + "/roof/layers"
	page := ada.get(path)
	if strings.Contains(page.Body, `id="plan"`) {
		t.Fatal("a plan that nobody has made")
	}
	today := regexp.MustCompile(`Thickness now: [^<]*`).FindString(page.Body)
	// send gives back the form of a page with more fields, as a browser does.
	send := func(page answer, do string, more ...string) answer {
		t.Helper()
		v := url.Values{}
		form := page.Body[strings.LastIndex(page.Body, `<form method="post" action="`+path):]
		for _, x := range regexp.MustCompile(`<input[^>]*name="([a-z_]*)"[^>]*>|<select name="([a-z_]*)">(?s:(.*?))</select>`).FindAllStringSubmatch(form, -1) {
			value := regexp.MustCompile(`value="([^"]*)"`).FindStringSubmatch(x[0])
			if x[2] != "" {
				if value = regexp.MustCompile(`value="([^"]*)" selected`).FindStringSubmatch(x[3]); value == nil {
					value = []string{"", ""}
				}
				v.Add(x[2], html.UnescapeString(value[1]))
			} else if !strings.Contains(x[0], `type="radio"`) || strings.Contains(x[0], " checked") {
				v.Add(x[1], html.UnescapeString(value[1]))
			}
		}
		v.Set("do", do)
		for i := 0; i < len(more); i += 2 {
			if name, before := strings.CutPrefix(more[i], "-"); before { // of the layer before the last one
				v[name][len(v[name])-2] = more[i+1]
			} else if values := v[more[i]]; len(values) > 1 {
				values[len(values)-1] = more[i+1]
			} else {
				v.Set(more[i], more[i+1])
			}
		}
		return ada.postForm(path, v)
	}
	last := strings.Count(page.Body, `<li id="layer-`) - 1
	page = send(page, "below:"+strconv.Itoa(last))
	page = send(page, "look", "kind", "insulation", "material", "Hemp", "thickness", "40", "from", "assumption", "stays", "outside")
	if page.Status != http.StatusOK || !strings.Contains(page.Body, `name="do" value="keep"`) || !strings.Contains(page.Body, "Keep as a plan") {
		t.Fatalf("%d %s", page.Status, page.Body)
	}
	if a := send(page, "keep", "stays", ""); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("a plan without work: %d", a.Status)
	}
	if a := send(page, "keep"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page = ada.get(path)
	for _, want := range []string{`id="plan"`, today, "This is a plan.", "Insulation, 40\u00a0mm, estimated, Hemp", "Work inside", "<dt>Slope in the room, vertically</dt>"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page does not say %q: %s", want, page.Body)
		}
	}
	if strings.Contains(page.Body, `value="Hemp"`) {
		t.Error("the plan is among the layers that are built")
	}
	if a := ada.get("/buildings/" + house + "/roof"); !strings.Contains(a.Body, "A rebuilding of this roof is planned") {
		t.Error("the page of the roof does not lead to the plan")
	}
	// Threat: somebody who may only read gives the plan up.
	vic := i.join(ada, house, "viewer@example.org", "viewer")
	drop := url.Values{"head": {hiddenField(t, page, "head")}, "roof": {"e-roof"}, "do": {"drop"}}
	if a := vic.get(path); !strings.Contains(a.Body, `id="plan"`) || strings.Contains(a.Body, `value="drop"`) || strings.Contains(vic.get(path+"?plan=1").Body, `name="plan"`) {
		t.Errorf("viewer: %s", a.Body)
	}
	if a := vic.postForm(path, drop); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer discards: %d", a.Status)
	}
	// Threat: a plan that is done replaces what was measured since, and nobody is told. The boards are measured again.
	if a := send(page, "save", "thickness", "24"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	const changed = "The layers of the roof have changed since this plan was made."
	page = ada.get(path + "?roof=e-roof&plan=1")
	if !strings.Contains(page.Body, changed) || !strings.Contains(page.Body, `name="thickness" value="24"`) || strings.Contains(page.Body, "different in the plan") {
		t.Errorf("the plan does not have the boards of today: %s", page.Body)
	}
	if a := send(page, "look", "-thickness", "30"); !strings.Contains(a.Body, "different in the plan") || !strings.Contains(a.Body, "Boards, thickness: today 24\u00a0mm (measured), in the plan 30\u00a0mm (measured)") {
		t.Errorf("%s", a.Body)
	}
	if a := ada.get(path); !strings.Contains(a.Body, changed) {
		t.Errorf("%s", a.Body)
	}
	// Changed, it is still the plan.
	if !strings.Contains(page.Body, "Here you change the plan.") || !strings.Contains(page.Body, `value="Hemp"`) {
		t.Fatalf("%s", page.Body)
	}
	if page = send(page, "look", "thickness", "60"); page.Status != http.StatusOK || !strings.Contains(page.Body, "Insulation, 60") {
		t.Fatalf("%d %s", page.Status, page.Body)
	}
	if a := send(page, "keep"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page = ada.get(path)
	today = regexp.MustCompile(`Thickness now: [^<]*`).FindString(page.Body)
	if !strings.Contains(page.Body, "Insulation, 60") || strings.Contains(page.Body, changed) {
		t.Errorf("%s", page.Body)
	}
	// Done, it is what is built, and no plan is left.
	page = send(ada.get(path+"?roof=e-roof&plan=1"), "look")
	if a := send(page, "save"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page = ada.get(path); strings.Contains(page.Body, `id="plan"`) || !strings.Contains(page.Body, `value="Hemp"`) || strings.Contains(page.Body, today) {
		t.Errorf("%s", page.Body)
	}
	drop.Set("head", hiddenField(t, page, "head"))
	if a := ada.postForm(path, drop); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("no plan to discard: %d", a.Status)
	}
}
