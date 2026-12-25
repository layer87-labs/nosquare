package web_test

import (
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/houses"
)

// slope is the overlay of the invented house on a slope.
func slope(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	root := filepath.Join(houses.Root(), "internal", "houses", "testdata", "slope")
	err := fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(filepath.Join(root, name))
		files[name] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestTheGroundInTheBrowser(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	files := slope(t)
	files["model/plot.yaml"] = strings.Replace(files["model/plot.yaml"], `label: "W2"`, `label: "<b>W2</b>"`, 1)
	made := ada.api("POST", "/buildings?name=slope", archive(t, "terraced-house", files), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	house := field(t, made, "building")
	path := "/buildings/" + house + "/ground"
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	read := func(want ...string) (page, head string) {
		t.Helper()
		a := ada.get(path)
		m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body)
		if a.Status != http.StatusOK || m == nil {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		for _, w := range want {
			if !strings.Contains(a.Body, w) {
				t.Errorf("the page does not say %q", w)
			}
		}
		return a.Body, m[1]
	}
	page, head := read("Corner A of the house", "cm lower than the floor", "% from E3/E4 to E1/E2", "cm from top to foot", "Ask a professional", "building law")
	for _, empty := range []string{`<select name="point" required><option value=""></option>`, `<select name="source" required><option value=""></option>`} {
		if !strings.Contains(page, empty) {
			t.Error("something is chosen before anybody has:", empty)
		}
	}
	if strings.Contains(page, "<b>W2</b>") {
		t.Error("the name of a point is not escaped")
	}
	if a := eve.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, `action="`+path) || !strings.Contains(a.Body, "falls by") || !strings.Contains(a.Body, "building law") {
		t.Errorf("viewer: %d", a.Status)
	}
	level := []string{"head", head, "do", "ground", "point", "p-ground-x1", "below", "45,5", "source", "survey"}
	// Threats: a viewer or a stranger writes; a stranger reads.
	if a := eve.post(path, level...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer writes: %d", a.Status)
	}
	bob := i.person("bob@example.org")
	if a := bob.post(path, level...); a.Status != http.StatusNotFound {
		t.Errorf("stranger writes: %d", a.Status)
	}
	if a := bob.get(path); a.Status != http.StatusNotFound {
		t.Errorf("stranger reads: %d", a.Status)
	}
	if a := ada.post(path, level...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// Threat: a lost update from a page that was open before.
	if a := ada.post(path, level...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	_, head = read("45.5 cm lower than the floor")
	for typed, want := range map[string]string{"0,6 m": "60", "61 cm": "61", "62": "62", "−630mm": "63"} {
		if a := ada.post(path, "head", head, "do", "ground", "point", "p-r1", "below", typed, "source", "plan"); a.Status != http.StatusSeeOther {
			t.Fatalf("%q: %d %s", typed, a.Status, a.Body)
		}
		side := "lower"
		if strings.HasPrefix(typed, "−") {
			side = "higher"
		}
		_, head = read(want + " cm " + side + " than the floor")
	}
	for what, values := range map[string][]string{
		"metres or cm":     {"do", "ground", "point", "p-e1", "below", "0,6", "source", "survey"},
		"no source":        {"do", "ground", "point", "p-e1", "below", "60"},
		"no place":         {"do", "ground", "point", "", "below", "60", "source", "survey"},
		"an area there":    {"do", "remove", "area", "e-lawn"},
		"no number":        {"do", "ground", "point", "p-e1", "below", "deep"},
		"no value":         {"do", "ground", "point", "p-e1", "below", ""},
		"infinite":         {"do", "ground", "point", "p-e1", "below", "Inf"},
		"too far":          {"do", "ground", "point", "p-e1", "below", "99999", "source", "survey"},
		"inside the house": {"do", "ground", "point", "r-corridor", "below", "10", "source", "survey"},
		"source":           {"do", "ground", "point", "p-e1", "below", "10", "source", "photo:x"},
		"not planned":      {"do", "remove", "area", "e-drive"},
		"a wall inside":    {"do", "remove", "area", "w-living-hall"},
		"day":              {"do", "built", "area", "e-drive", "day", "soon"},
		"steep":            {"do", "fall", "area", "e-drive", "from", "p-e4", "to", "p-e1", "percent", "1e9"},
		"one point":        {"do", "fall", "area", "e-drive", "from", "p-e4", "to", "p-e4", "percent", "2"},
		"no lower":         {"do", "step", "kind", "wall", "from", "p-e1", "to", "p-e2", "down", "0", "away", "24", "side", "away", "source", "survey"},
		"into the house":   {"do", "step", "kind", "wall", "from", "p-e1", "to", "p-e3", "down", "30", "away", "900", "side", "house", "source", "survey"},
		"kind":             {"do", "step", "kind", "tower", "from", "p-e1", "to", "p-e2", "down", "50", "away", "24", "side", "away", "source", "survey"},
	} {
		if a := ada.post(path, append([]string{"head", head}, values...)...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	for want, ends := range map[string][2]string{ // without its heights, or across the bank, it would stand there without a step in the ground
		"enter the height of the ground at both ends of the upper edge first": {"p-w1", "p-w2"},
		"this wall or bank would cross another one":                           {"p-m4", "p-s3"},
	} {
		a := ada.post(path, "head", head, "do", "step", "kind", "wall", "from", ends[0], "to", ends[1], "down", "50", "away", "24", "side", "house", "source", "survey")
		if a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, want) {
			t.Errorf("%v: %d, not refused with %q", ends, a.Status, want)
		}
	}
	if a := ada.post(path, "head", head, "do", "everything"); a.Status != http.StatusBadRequest {
		t.Errorf("unknown: %d", a.Status)
	}
	if a := ada.post(path, "head", head, "do", "fall", "area", "e-drive", "from", "p-e4", "to", "p-e1", "percent", "2,5", "below", ""); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	_, head = read("is to fall by 2.5 % from E4 to E1", `value="e-drive-planned"`)
	if a := ada.post(path, "head", head, "do", "built", "area", "e-drive-planned", "day", time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly)); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("built on a day to come: %d", a.Status)
	}
	if a := ada.post(path, "head", head, "do", "built", "area", "e-drive-planned", "day", "2026-05-01"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read("falls by"); strings.Contains(page, `name="area" value="e-drive-planned"`) {
		t.Error("what is built can still be thrown away")
	}
	// a wall in the free part of the garden, away from the house
	if a := ada.post(path, "head", head, "do", "step", "kind", "wall", "name", "<i>Low</i> wall", "from", "p-r1", "to", "p-r2", "down", "30 cm", "away", "0,24 m", "side", "house", "planned", "1", "source", "survey"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	_, head = read("&lt;i&gt;Low&lt;/i&gt; wall")
	id := regexp.MustCompile(`name="area" value="(e-[^"]*low[^"]*)"`).FindStringSubmatch(ada.get(path).Body)
	if id == nil {
		t.Fatal("the planned wall has no button to take it away")
	}
	if a := ada.post(path, "head", head, "do", "remove", "area", id[1]); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read(); strings.Contains(page, "Low&lt;/i&gt;") {
		t.Error("still there")
	}
	// one that is there, but was entered by mistake
	if a := ada.post(path, "head", head, "do", "remove", "area", "e-bank"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read(); strings.Contains(page, `name="area" value="e-bank"`) {
		t.Error("the bank is still there")
	}

	// the same by an AI client
	ai := ada.connect(true, house)
	change := map[string]any{"building_id": house, "base_version": head, "operations": []any{
		map[string]any{"op": "add", "kind": "element", "values": map[string]any{"id": "e-path-new", "type": "site:path", "state": "planned",
			"outline": []any{"p-r1", "p-r2", "p-r3", "p-r4"}, "grade": map[string]any{"from": "p-r4", "to": "p-r1", "fall": 1.5}}},
		map[string]any{"op": "set", "kind": "element", "id": "e-wall", "values": map[string]any{"foot": nil}}}}
	preview := ai.must("edit_model", change)
	if preview["confirm"] == nil || at(preview, "result.applied") == true {
		t.Fatalf("stored without asking: %v", preview)
	}
	change["confirm"] = preview["confirm"]
	ai.must("edit_model", change)
	page, head = read("is to fall by 1.5 %", "Garden wall", "Is the ground as high on both sides?", `name="do" value="level"`)
	if strings.Contains(page, "cm from top to foot") {
		t.Error("the wall still has a foot")
	}
	if a := eve.post(path, "head", head, "do", "level", "area", "e-wall"); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer: %d", a.Status)
	}
	if a := ada.post(path, "head", head, "do", "level", "area", "e-drive"); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("a driveway has no two sides: %d", a.Status)
	}
	// Threat: a wrong click hides that the ground steps there, and somebody digs into the cable.
	if a := ada.post(path, "head", head, "do", "level", "area", "e-wall"); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "the measured heights on the two sides of this wall differ") {
		t.Errorf("heights that differ: %d", a.Status)
	}
	change = map[string]any{"building_id": house, "base_version": head, "operations": []any{
		map[string]any{"op": "set", "kind": "element", "id": "e-wall", "values": map[string]any{"props": map[string]any{"site.level": true}}},
		map[string]any{"op": "add", "kind": "element", "values": map[string]any{"id": "e-low", "type": "site:garden_wall", "line": []any{"p-c1", "p-c2"}}}}}
	change["confirm"] = ai.must("edit_model", change)["confirm"]
	ai.must("edit_model", change)
	_, head = read("but measured heights differ", `name="do" value="uneven"`)
	if a := ada.post(path, "head", head, "do", "uneven", "area", "e-wall"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	_, head = read()
	if a := ada.post(path, "head", head, "do", "level", "area", "e-low"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	_, head = read("The ground is as high on both sides.", `name="do" value="uneven"`)
	if a := ada.post(path, "head", head, "do", "uneven", "area", "e-low"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	read("Is the ground as high on both sides?")
	if text, _ := at(ai.must("read_model", map[string]any{"building_id": house, "part": "guide", "id": "plot"}), "result.text").(string); !strings.Contains(text, "On a slope") {
		t.Error("the guide says nothing about slopes")
	}
}

func TestStepsAndShaftsInTheBrowser(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=slope", archive(t, "terraced-house", slope(t)), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	house := field(t, made, "building")
	path := "/buildings/" + house + "/ground"
	eve, bob := i.join(ada, house, "viewer@example.org", "viewer"), i.person("bob@example.org")
	page, head := "", ""
	read := func(want ...string) {
		t.Helper()
		a := ada.get(path)
		m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body)
		if a.Status != http.StatusOK || m == nil {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		page, head = a.Body, m[1]
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Errorf("the page does not say %q", w)
			}
		}
	}
	post := func(who *browser, status int, values ...string) string {
		t.Helper()
		a := who.post(path, append([]string{"head", head}, values...)...)
		if a.Status != status {
			t.Fatalf("%v: %d, want %d", values, a.Status, status)
		}
		return a.Body
	}
	const ok, wrong = http.StatusSeeOther, http.StatusUnprocessableEntity
	read("15 steps of 17.8 cm", "Inspection shaft", "How high its cover lies is not known.", "Enter steps", "Enter an inspection shaft")
	if strings.Contains(page, `name="do" value="remove"><input type="hidden" name="area" value="n-shaft"`) {
		t.Error("a shaft with pipes can be taken back")
	}
	stairs := []string{"do", "stairs", "from", "p-t1", "to", "p-t2", "high", "p-t4", "high_to", "p-t3"}
	shaft := []string{"do", "shaft", "water", "any", "point", "p-m1"}
	// Threats: a viewer or a stranger writes, and a form from another site is sent with the cookie of the person.
	for _, form := range [][]string{stairs, shaft, {"do", "count", "area", "e-steps", "count", "3", "source", "survey"}, {"do", "cover", "area", "n-shaft", "above", "0", "source", "survey"}} {
		values := append([]string{"head", head}, form...)
		if a := eve.post(path, values...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
			t.Errorf("viewer: %d", a.Status)
		}
		if a := bob.post(path, values...); a.Status != http.StatusNotFound {
			t.Errorf("stranger: %d", a.Status)
		}
		sent := url.Values{}
		for n := 0; n < len(values); n += 2 {
			sent.Set(values[n], values[n+1])
		}
		if a := ada.from("127.0.0.1", "POST", path, sent.Encode(), "Origin", "https://evil.example.com"); a.Status != http.StatusForbidden {
			t.Errorf("from another site: %d", a.Status)
		}
	}
	for what, form := range map[string][]string{
		"a number without its source": append([]string{"count", "4"}, stairs...),
		"half a step":                 append([]string{"count", "2,5", "source", "survey"}, stairs...),
		"no number":                   append([]string{"count", "many", "source", "survey"}, stairs...),
		"too many steps":              append([]string{"count", "101", "source", "survey"}, stairs...),
		"three points":                {"do", "stairs", "from", "p-t1", "to", "p-t2", "high", "p-t4", "high_to", "p-t1"},
		"no upper edge":               {"do", "stairs", "from", "p-t1", "to", "p-t2"},
		"a height without its source": append([]string{"above", "3"}, shaft...),
		"too high":                    append([]string{"above", "900", "source", "survey"}, shaft...),
		"no kind":                     {"do", "shaft", "point", "p-m1"},
		"no point":                    {"do", "shaft", "water", "any"},
		"a point inside":              {"do", "shaft", "water", "any", "point", "r-corridor"},
		"no number of steps":          {"do", "count", "area", "e-steps", "source", "survey"},
		"steps of a driveway":         {"do", "count", "area", "e-drive", "count", "3", "source", "survey"},
		"no height":                   {"do", "cover", "area", "n-shaft", "source", "survey"},
		"the cover of a drain":        {"do", "cover", "area", "n-gully", "above", "0", "source", "survey"},
		"a shaft with pipes":          {"do", "remove", "area", "n-shaft"},
	} {
		if a := ada.post(path, append([]string{"head", head}, form...)...); a.Status != wrong {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	for _, twice := range [][]string{stairs, {"do", "shaft", "water", "any", "point", "p-d2"}} {
		if body := post(ada, wrong, twice...); !strings.Contains(body, "at this place there is") {
			t.Error("entered twice at one place:", twice[1])
		}
	}

	old := head
	post(ada, ok, "do", "remove", "area", "e-steps")
	if a := ada.post(path, append([]string{"head", old}, stairs...)...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("an old version: %d", a.Status)
	}
	read()
	if strings.Contains(page, "15 steps") {
		t.Error("the steps are still there")
	}
	if body := post(ada, wrong, "do", "stairs", "from", "p-t3", "to", "p-t4", "high", "p-t1", "high_to", "p-t2"); !strings.Contains(body, "check which is which") {
		t.Error("nothing says that the edges are the wrong way round")
	}
	post(ada, ok, append([]string{"name", "<i>Up</i>"}, stairs...)...)
	read("&lt;i&gt;Up&lt;/i&gt;", "Nobody has entered how many steps there are.")
	id := regexp.MustCompile(`value="count"><input type="hidden" name="area" value="([^"]+)"`).FindStringSubmatch(page)
	if id == nil {
		t.Fatal("no form for the number")
	}
	post(ada, ok, "do", "count", "area", id[1], "count", "12", "source", "plan")
	read("12 steps of", `cm <span class="muted small">(from a plan)`)

	const off = "The lower edge has to lie below the upper one"
	if strings.Contains(page, off) {
		t.Error("nothing is wrong with these steps")
	}
	for _, p := range []string{"p-t3", "p-t4"} { // the upper edge is measured again, now below the lower one
		post(ada, ok, "do", "ground", "point", p, "below", "0", "source", "survey")
		read()
	}
	if read(off); strings.Contains(page, "12 steps of") {
		t.Error("a height of a step that cannot be")
	}

	post(ada, ok, "do", "cover", "area", "n-shaft", "above", "-2", "source", "survey")
	read("The cover lies 2 cm below the ground")
	post(ada, ok, append([]string{"name", "<i>Gate</i>", "above", "5", "source", "assumption"}, shaft...)...)
	read("&lt;i&gt;Gate&lt;/i&gt;", "Waste or rain water, at point M1.", "The cover lies 5 cm above the ground", "a guess")
	made2 := regexp.MustCompile(`value="cover"><input type="hidden" name="area" value="(n-[^"]*gate[^"]*)"`).FindStringSubmatch(page)
	if made2 == nil {
		t.Fatal("no form for the cover")
	}
	post(ada, ok, "do", "remove", "area", made2[1])
	if read(); strings.Contains(page, "Gate") {
		t.Error("the shaft is still there")
	}
	post(ada, ok, append([]string{"name", "Coming", "planned", "1"}, shaft...)...)
	read()
	coming := regexp.MustCompile(`value="built"><input type="hidden" name="area" value="(n-[^"]*coming[^"]*)"`).FindStringSubmatch(page)
	if coming == nil {
		t.Fatal("a planned shaft cannot be built")
	}
	if a := eve.post(path, "head", head, "do", "built", "area", coming[1]); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer builds: %d", a.Status)
	}
	post(ada, wrong, "do", "built", "area", "n-shaft")
	post(ada, ok, "do", "built", "area", coming[1])
	if a := ada.get("/buildings/" + house); !strings.Contains(a.Body, "Inspection shaft built") || strings.Contains(a.Body, "New surface built") {
		t.Error("the history does not say what was built")
	}
	if read("Coming"); strings.Contains(page, `value="built"`) {
		t.Error("it is still planned")
	}
	if a := eve.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, `action="`+path) || !strings.Contains(a.Body, "12 steps") {
		t.Errorf("viewer: %d", a.Status)
	}
}

// Steps from files may have any number of corners.
func TestStepsWithMoreThanFourPointsAreShown(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	files := slope(t)
	files["model/plot.yaml"] = strings.Replace(files["model/plot.yaml"], "elements:\n", `elements:
  - {id: "e-five", type: "site:steps", outline: [p-t1, p-t2, p-t3, p-t4, p-b4], name: "Five", props: {site.steps: 15}}
  - {id: "e-six", type: "site:steps", outline: [p-t1, p-b2, p-b3, p-t3, p-t4, p-b4], name: "Six"}
`, 1)
	made := ada.api("POST", "/buildings?name=slope", archive(t, "terraced-house", files), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	path := "/buildings/" + field(t, made, "building") + "/ground"
	for _, id := range []string{"e-five", "e-six", ""} {
		a := ada.get(path)
		m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body)
		if a.Status != http.StatusOK || m == nil || !strings.Contains(a.Body, "Five") || !strings.Contains(a.Body, "Six") {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		if id == "" {
			break
		}
		if a := ada.post(path, "head", m[1], "do", "count", "area", id, "count", "12", "source", "survey"); a.Status != http.StatusSeeOther {
			t.Errorf("%s: %d", id, a.Status)
		}
	}
}

// Threat: steps are said to be built, and the page still tells the depth, or the height, from the ground before.
func TestPlannedStepsAreBuiltInTheBrowser(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	files := slope(t)
	made := ada.api("POST", "/buildings?name=slope", archive(t, "terraced-house", files), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	house := field(t, made, "building")
	path := "/buildings/" + house + "/ground"
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	post := func(status int, values ...string) string {
		t.Helper()
		head := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(ada.get(path).Body)
		a := ada.post(path, append([]string{"head", head[1]}, values...)...)
		if a.Status != status {
			t.Fatalf("%v: %d %s", values, a.Status, words(a.Body))
		}
		return a.Body
	}
	const ok, wrong = http.StatusSeeOther, http.StatusUnprocessableEntity
	stairs := []string{"do", "stairs", "from", "p-t1", "to", "p-t2", "high", "p-t4", "high_to", "p-t3", "name", "New ones", "planned", "1"}
	post(ok, stairs...)
	if body := post(wrong, stairs...); !strings.Contains(body, "is planned already") {
		t.Error("a second replacement")
	}
	post(ok, "do", "shaft", "water", "any", "point", "p-d2", "name", "New shaft", "planned", "1")
	page := ada.get(path).Body
	built := regexp.MustCompile(`(?s)name="do" value="built"><input type="hidden" name="what" value="steps"><input type="hidden" name="area" value="([^"]+)">(.*?)</form>`).FindStringSubmatch(page)
	if built == nil || !strings.Contains(built[2], "is shown as unknown") || !strings.Contains(built[2], "“Steps” then counts as removed") || strings.Index(built[2], "is shown as unknown") > strings.Index(built[2], "<button") {
		t.Fatalf("the page does not say what happens to the depths: %v", built)
	}
	shaft := regexp.MustCompile(`(?s)value="built"><input type="hidden" name="area" value="(n-[^"]+)">(.*?)</form>`).FindStringSubmatch(page)
	if shaft == nil || !strings.Contains(shaft[2], "then counts as removed. Lines that end there stay") {
		t.Fatalf("%v", shaft)
	}
	today := time.Now().UTC().Format(time.DateOnly)
	if a := eve.post(path, "head", regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(page)[1], "do", "built", "what", "steps", "area", built[1], "day", today); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer builds: %d", a.Status)
	}
	post(wrong, "do", "built", "what", "steps", "area", built[1])
	post(wrong, "do", "built", "what", "steps", "area", built[1], "day", "2100-01-01")
	post(ok, "do", "ground", "point", "p-t1", "below", "40", "source", "survey") // on the day of the work
	say := func(more ...string) []string {
		return append([]string{"do", "built", "what", "steps", "area", built[1], "day", today}, more...)
	}
	asked := post(http.StatusOK, say()...)
	if !strings.Contains(asked, "before or after the work") || !strings.Contains(strings.ReplaceAll(asked, "\u00a0", " "), "ground 40 cm lower than the floor (") {
		t.Errorf("the page does not ask: %s", words(asked))
	}
	mark := regexp.MustCompile(`name="mark" value="([^"]+)"`).FindStringSubmatch(asked)[1]
	if body := post(wrong, say("measured", "both")...); !strings.Contains(body, "with the day of today") {
		t.Error("no way out")
	}
	post(ok, "do", "ground", "point", "p-t2", "below", "41", "source", "survey")
	if again := post(http.StatusOK, say("measured", "after", "mark", mark)...); !strings.Contains(again, "ground 41") { // an answer to other values
		t.Errorf("the new value is not asked about: %s", words(again))
	} else {
		mark = regexp.MustCompile(`name="mark" value="([^"]+)"`).FindStringSubmatch(again)[1]
	}
	post(ok, say("measured", "after", "mark", mark)...)
	page = words(ada.get(path).Body)
	if !strings.Contains(page, "New ones") || strings.Contains(page, "15 steps") || !regexp.MustCompile(`Without a height so far: T3, T4`).MatchString(page) {
		t.Errorf("the heights of the corners are from the ground before: %s", page)
	}
	if a := ada.get("/buildings/" + house); !strings.Contains(a.Body, "Steps built") {
		t.Error("the history does not say what was built")
	}
	post(ok, "do", "built", "area", shaft[1])
	if page = ada.get(path).Body; !strings.Contains(page, "Lines that still end at the old shaft at this place: ") || strings.Contains(page, `value="built"`) {
		t.Error("nothing is said about the lines at the old shaft")
	}
}
