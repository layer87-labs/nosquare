package web_test

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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
	page, head := read("Corner A of the house", "cm lower than the floor", "falls by", "cm from top to foot", "Ask a professional")
	if strings.Contains(page, "<b>W2</b>") {
		t.Error("the name of a point is not escaped")
	}
	if a := eve.get(path); a.Status != http.StatusOK || strings.Contains(a.Body, `action="`+path) || !strings.Contains(a.Body, "falls by") {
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
	for what, values := range map[string][]string{
		"no number":        {"do", "ground", "point", "p-e1", "below", "deep"},
		"no value":         {"do", "ground", "point", "p-e1", "below", ""},
		"infinite":         {"do", "ground", "point", "p-e1", "below", "Inf"},
		"too far":          {"do", "ground", "point", "p-e1", "below", "99999"},
		"inside the house": {"do", "ground", "point", "r-corridor", "below", "10"},
		"source":           {"do", "ground", "point", "p-e1", "below", "10", "source", "photo:x"},
		"not planned":      {"do", "remove", "area", "e-drive"},
		"a wall inside":    {"do", "remove", "area", "w-living-hall"},
		"day":              {"do", "built", "area", "e-drive", "day", "soon"},
		"steep":            {"do", "fall", "area", "e-drive", "from", "p-e4", "to", "p-e1", "percent", "1e9"},
		"one point":        {"do", "fall", "area", "e-drive", "from", "p-e4", "to", "p-e4", "percent", "2"},
		"no lower":         {"do", "step", "kind", "wall", "from", "p-e1", "to", "p-e2", "down", "0", "away", "24", "side", "away"},
		"into the house":   {"do", "step", "kind", "wall", "from", "p-e1", "to", "p-e3", "down", "30", "away", "900", "side", "house"},
		"kind":             {"do", "step", "kind", "tower", "from", "p-e1", "to", "p-e2", "down", "50", "away", "24", "side", "away"},
	} {
		if a := ada.post(path, append([]string{"head", head}, values...)...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	if a := ada.post(path, "head", head, "do", "everything"); a.Status != http.StatusBadRequest {
		t.Errorf("unknown: %d", a.Status)
	}
	if a := ada.post(path, "head", head, "do", "fall", "area", "e-drive", "from", "p-e4", "to", "p-e1", "percent", "2,5", "below", ""); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	_, head = read("is to fall by 2.5 % from E4 to E1", `value="e-drive-planned"`)
	if a := ada.post(path, "head", head, "do", "built", "area", "e-drive-planned", "day", "2027-05-01"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, head = read("is to fall by 2.5 %"); strings.Contains(page, `name="area" value="e-drive-planned"`) {
		t.Error("what is built can still be thrown away")
	}
	// a wall in the free part of the garden, away from the house
	if a := ada.post(path, "head", head, "do", "step", "kind", "wall", "name", "<i>Low</i> wall", "from", "p-r1", "to", "p-r2", "down", "30", "away", "24", "side", "house", "planned", "1"); a.Status != http.StatusSeeOther {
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
	if page, head = read(); strings.Contains(page, "Low") {
		t.Error("still there")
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
	if page, _ = read("is to fall by 1.5 %"); strings.Contains(page, "Garden wall") {
		t.Error("the wall still has a foot")
	}
	if text, _ := at(ai.must("read_model", map[string]any{"building_id": house, "part": "guide", "id": "plot"}), "result.text").(string); !strings.Contains(text, "On a slope") {
		t.Error("the guide says nothing about slopes")
	}
}
