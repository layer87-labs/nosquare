package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// guess is a rough boundary as somebody types it in.
func guess(head string, more ...string) []string {
	return append([]string{"head", head, "do", "rough", "area_m2", "600 m²", "width", "20", "street", "5,5", "wall", "A,B"}, more...)
}

func TestAPlotInTheBrowser(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := noPlot(t, ada)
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
	versions := func() int { return i.count(`select count(*) from versions`) }

	_, head := read("The boundary is not known yet.", `value="A,B"`)
	// Threat: a viewer writes, or sees how much a stranger's plot measures.
	if a := eve.post(path, guess(head)...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer: %d", a.Status)
	}
	if a := i.person("bob@example.org").post(path, guess(head)...); a.Status != http.StatusNotFound {
		t.Errorf("stranger: %d", a.Status)
	}

	// first it is only shown, with how it came about
	shown := ada.post(path, guess(head)...)
	shown.Body = strings.ReplaceAll(shown.Body, "\u00a0", " ")
	for _, want := range []string{"600 m² ÷ 20.00 m = 30.00 m", "says nothing about the legal boundary", "Nobody has measured this", "It was put in the middle", "S1, S2, S3, S4", `name="sure" value="1"`, `name="street" value="5,5"`} {
		if shown.Status != http.StatusOK || !strings.Contains(shown.Body, want) {
			t.Errorf("%d, the guess does not say %q", shown.Status, want)
		}
	}
	if n := versions(); n != 1 {
		t.Fatalf("%d versions after a look", n)
	}
	german := guess(head, "left", "19")
	ada.post("/language", "language", "de")
	if a := ada.post(path, german...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(strings.ReplaceAll(a.Body, "\u00a0", " "), "das Haus passt nicht: 19,00 m links") {
		t.Errorf("a refusal in German: %d %s", a.Status, words(a.Body))
	}
	ada.post("/language", "language", "en")
	for want, values := range map[string][]string{
		"the house does not fit":         {"area_m2", "100"},
		"the width of a plot is between": {"width", "20 cm"},
		"this is no wall of the house":   {"wall", "A,C"},
		"the area of a plot is between":  {"area_m2", "0"},
		"to the left and":                {"left", "19"},
	} {
		form := guess(head)
		for n := 0; n < len(form); n += 2 {
			if form[n] == values[0] {
				form = append(form[:n], form[n+2:]...)
				break
			}
		}
		if a := ada.post(path, append(form, values...)...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, want) {
			t.Errorf("%v: %d, not refused with %q", values, a.Status, want)
		}
	}
	if a := ada.post(path, guess(head, "sure", "1")...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	_, head = read("600 m² inside the boundary", "(a guess)", "S1, S2, S3, S4")

	// Threat: the next guess takes the place of a boundary without a word.
	if again := ada.post(path, guess(head)...); !strings.Contains(again.Body, "The guess replaces the boundary S1, S2, S3, S4") {
		t.Errorf("%d, does not name what goes", again.Status)
	}
	if a := ada.post(path, guess(head, "sure", "1")...); a.Status != http.StatusUnprocessableEntity {
		t.Errorf("replaced without asking: %d", a.Status)
	}
	if a := ada.post(path, guess(head, "sure", "1", "replace", "1", "left", "3")...); a.Status != http.StatusSeeOther {
		t.Errorf("%d", a.Status)
	}
	_, head = read("S1, S2, S3, S4")

	// name and boundary by hand
	for want, points := range map[string]string{"crosses itself": "S1, S3, S2, S4", "at least three points": "", "each point once": "S1,S2,S3,S1", "no such point": "S1,S2,S9"} {
		if a := ada.post(path, "head", head, "do", "plot", "name", "Garden", "points", points); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, want) {
			t.Errorf("%q: %d, not refused with %q", points, a.Status, want)
		}
	}
	if a := ada.post(path, "head", head, "do", "plot", "name", "<i>Garden</i>", "points", "S1; S2, A"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page, _ := read("S1, S2, A", "or a part of it, lies outside this boundary", "&lt;i&gt;Garden&lt;/i&gt;")
	if strings.Contains(page, "<i>Garden") {
		t.Error("the name is not escaped")
	}
}

func TestAPlotThroughAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, head := noPlot(t, ada)
	ai := ada.connect(true, house)
	edit := func(operations ...any) (args map[string]any) {
		return map[string]any{"building_id": house, "base_version": head, "operations": operations}
	}
	store := func(args map[string]any) (preview map[string]any) {
		t.Helper()
		preview = ai.must("edit_model", args)
		if at(preview, "result.applied") != false || preview["confirm"] == nil {
			t.Fatalf("stored without asking: %.500v", preview)
		}
		args["confirm"] = preview["confirm"]
		head, _ = at(ai.must("edit_model", args), "head_version.id").(string)
		return preview
	}
	rough := func(more map[string]any) map[string]any {
		values := map[string]any{"area_m2": 600, "width": "20m", "to_street": "5.5m", "wall": []string{"A", "B"}}
		for k, v := range more {
			values[k] = v
		}
		return map[string]any{"op": "rough_plot", "rough_plot": values}
	}
	if _, problem := ai.call("edit_model", edit(rough(map[string]any{"wall": []string{"front", "street"}}))); !strings.Contains(problem, "A-B (") {
		t.Errorf("the walls are not named: %s", problem)
	}
	if _, problem := ai.call("edit_model", edit(rough(map[string]any{"area_m2": 100}))); !strings.Contains(problem, "does not fit") {
		t.Error(problem)
	}
	remarks := strings.Join(texts(at(store(edit(rough(nil))), "result.remarks")), "\n")
	for _, want := range []string{"is a guess, not measured", "600 m² / 20 m = 30 m", "put in the middle", "S1, S2, S3, S4", "nothing about the legal boundary"} {
		if !strings.Contains(remarks, want) {
			t.Errorf("%q is missing in %s", want, remarks)
		}
	}
	// Threat: an AI puts a guess in the place of a boundary.
	if _, problem := ai.call("edit_model", edit(rough(nil))); !strings.Contains(problem, "has a boundary already") {
		t.Error(problem)
	}
	set := func(values map[string]any) map[string]any {
		return map[string]any{"op": "set", "kind": "plot", "values": values}
	}
	preview := store(edit(set(map[string]any{"name": "Garden", "boundary": []string{"p-s1", "p-s2", "p-s3"}})))
	if at(preview, "result.difference.changed.0.fields.name.after") != "Garden" || at(preview, "result.difference.changed.0.fields.boundary.before.3") != "p-s4" ||
		!strings.Contains(strings.Join(texts(at(preview, "result.remarks")), " "), "p-s1, p-s2, p-s3") || !strings.Contains(strings.Join(texts(at(preview, "result.remarks")), " "), "lies outside this boundary") || !strings.Contains(strings.Join(texts(at(preview, "result.remarks")), " "), "It replaces the boundary p-s1, p-s2, p-s3, p-s4") {
		t.Errorf("preview: %.900v", at(preview, "result.difference"))
	}
	if got := at(ai.must("read_model", map[string]any{"building_id": house, "part": "object", "id": "plot-1"}), "result.values.name"); got != "Garden" {
		t.Errorf("name: %v", got)
	}
	for what, values := range map[string]map[string]any{"two points": {"boundary": []string{"p-s1", "p-s2"}}, "nowhere": {"boundary": []string{"p-s1", "p-s2", "p-s9"}},
		"crossing": {"boundary": []string{"p-s1", "p-s3", "p-s2", "p-s4"}}, "another id": {"id": "plot-2"}, "a long name": {"name": strings.Repeat("x", 81)}, "a field": {"owner": "x"}} {
		if _, problem := ai.call("edit_model", edit(set(values))); problem == "" {
			t.Errorf("%s: not refused", what)
		}
	}
	for _, op := range []string{"add", "remove"} {
		if _, problem := ai.call("edit_model", edit(set(map[string]any{"name": map[string]string{"add": "  ", "remove": "a\nb"}[op]}))); !strings.Contains(problem, "one line and not blank") {
			t.Errorf("a name nobody can read: %s", problem)
		}
		if _, problem := ai.call("edit_model", edit(map[string]any{"op": op, "kind": "plot", "id": "plot-1", "values": map[string]any{"id": "plot-1"}})); problem == "" {
			t.Errorf("%s: not refused", op)
		}
	}
	// a plot begins with its first corners, in one step
	other, first := noPlot(t, ada)
	ai = ada.connect(true, other)
	house, head = other, first
	var operations []any
	var rows []any
	for n, at := range [][2]float64{{-3000, -5000}, {9000, -5000}, {9000, 20000}, {-3000, 20000}} {
		id := "p-k" + string(rune('1'+n))
		operations = append(operations, map[string]any{"op": "add", "kind": "point", "in": "plot", "values": map[string]any{"id": id, "kind": "site"}})
		rows = append(rows, map[string]any{"kind": "coordinate", "at": id, "value": at, "sigma": 500, "source": "assumption"})
	}
	args := edit(append(operations, set(map[string]any{"boundary": []string{"p-k1", "p-k2", "p-k3", "p-k4"}}))...)
	args["observations"] = rows
	if preview := store(args); !strings.Contains(strings.Join(texts(at(preview, "result.remarks")), " "), "p-k1, p-k2, p-k3, p-k4") {
		t.Errorf("remarks: %v", at(preview, "result.remarks"))
	}
	if page := ada.get("/buildings/" + house + "/ground").Body; !strings.Contains(page, "300 m² inside the boundary") {
		t.Error("the page does not know the area")
	}
}

func texts(list any) (result []string) {
	all, _ := list.([]any)
	for _, x := range all {
		text, _ := x.(string)
		result = append(result, text)
	}
	return result
}

// noPlot is an invented house of which nobody knows the plot.
func noPlot(t *testing.T, b *browser) (building, version string) {
	t.Helper()
	a := b.api("POST", "/buildings?name=row", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated {
		t.Fatalf("%d %.500s", a.Status, a.Body)
	}
	return field(t, a, "building"), field(t, a, "id")
}

// unevenGarden is a plot without a boundary behind which the ground rises by 2 m on the left and by 1.3 m on the right.
func unevenGarden() map[string]string {
	var points, rows strings.Builder
	for i, p := range [][3]int{{-3000, -5000, -150}, {9000, -5000, -150}, {9000, 18000, -200}, {-3000, 18000, -200}, {9000, 23000, 1100}, {-3000, 23000, 1800}} {
		n := i + 1
		fmt.Fprintf(&points, "  - {id: \"p-q%d\", kind: \"site\", label: \"P%d\"}\n", n, n)
		fmt.Fprintf(&rows, `{"id":"o-uneven-%d","kind":"coordinate","at":"p-q%d","value":[%d,%d],"sigma":30,"source":"survey"}`+"\n", n, n, p[0], p[1])
		fmt.Fprintf(&rows, `{"id":"o-uneven-h-%d","kind":"level_transfer","from":"s-ground","to":"p-q%d","value":%d,"sigma":20,"source":"survey"}`+"\n", n, n, p[2])
	}
	return map[string]string{"observations/uneven.jsonl": rows.String(), "model/plot.yaml": `plot: {id: "plot-1"}
points:
` + points.String() + `elements:
  - {id: "e-lawn", type: "site:lawn", name: "Lawn", outline: ["p-q1", "p-q2", "p-q3", "p-q4"]}
  - {id: "e-slope", type: "site:bank", name: "Slope", line: ["p-q6", "p-q5"], foot: ["p-q4", "p-q3"]}
`}
}

func TestAnUnevenBankBeforeTheBoundary(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=uneven", archive(t, "terraced-house", unevenGarden()), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	path := "/buildings/" + field(t, a, "building") + "/ground"
	page := ada.get(path).Body
	if !strings.Contains(page, "130 cm at one end and 200 cm at the other") {
		t.Error("one height is given for a bank that has two")
	}
	head := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(page)[1]
	shown := ada.post(path, guess(head)...).Body
	for _, want := range []string{">P1<", ">P6<", ">S1<", ">S4<"} {
		if !strings.Contains(shown, want) {
			t.Errorf("the picture of the guess does not show %s", want)
		}
	}
}
