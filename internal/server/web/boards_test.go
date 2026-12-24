package web_test

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

const listXLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func TestBoardsPage(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=House", archive(t, "detached-house", nil), "Content-Type", "application/zip")
	base := "/buildings/" + field(t, a, "building") + "/boards"

	for query, wants := range map[string][]string{
		"": {`href="` + base + `?device=dev-f2#off"`, "Sub-board upper floor", "no proof that anything is dead", `<option value="n-so-kitchen-2">Socket 2</option>`,
			`href="` + base + `/file?board=n-board&amp;landscape=yes"`},
		"?object=n-so-kitchen-2":      {`<option value="n-so-kitchen-2" selected>`, `view="mark=n-so-kitchen-2"`, "In front of it: Q2, Q1"},
		"?object=g-circuit-kitchen-3": {`<option value="g-circuit-kitchen-3" selected>Sockets kitchen</option>`},
		"?object=n-light-kitchen":     {"Switched by: A1", "In front of it: Q3, Q1"},
		"?device=dev-f2":              {"What goes off with F2?", `class="device chosen"`, `aria-current="true"`, "n-so-kitchen-1,n-so-kitchen-2"},
	} {
		page := ada.get(base + query)
		for _, want := range wants {
			if page.Status != http.StatusOK || !strings.Contains(page.Body, want) {
				t.Errorf("%s: %d: no %s", query, page.Status, want)
			}
		}
	}
	f := ada.get(base + "/file?board=n-board")
	if f.Status != http.StatusOK || f.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(f.Body, "%PDF-") {
		t.Errorf("the sheet: %d %v", f.Status, f.Header)
	}
	for format, want := range map[string][2]string{"strips": {"application/pdf", "%PDF-"}, "xlsx": {listXLSX, "PK"}, "csv": {"text/csv; charset=utf-8", "Box,No.,"}} {
		if f := ada.get(base + "/file?board=n-board&format=" + format); f.Status != http.StatusOK || f.Header.Get("Content-Type") != want[0] || !strings.HasPrefix(f.Body, want[1]) {
			t.Errorf("%s: %d %v %.40q", format, f.Status, f.Header, f.Body)
		}
	}
	for path, status := range map[string]int{"/file?board=n-board&format=exe": 404, "?device=dev-none": 422, "?object=r-none": 422, "/file?board=n-none": 422} {
		if got := ada.get(base + path); got.Status != status {
			t.Errorf("%s: %d, want %d", path, got.Status, status)
		}
	}
	// a building without boards
	b := ada.api("POST", "/buildings?name=Terrace", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	if got := ada.get("/buildings/" + field(t, b, "building") + "/boards"); got.Status != http.StatusOK || !strings.Contains(got.Body, "No distribution board") {
		t.Errorf("without boards: %d", got.Status)
	}
	// Threat: rights. Strangers get nothing.
	bob := i.person("bob@example.org")
	for _, path := range []string{"", "/file"} {
		if got := bob.get(base + path); got.Status != http.StatusNotFound {
			t.Errorf("a stranger gets %s: %d", path, got.Status)
		}
	}
}

func TestBoardsByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=House", archive(t, "detached-house", nil), "Content-Type", "application/zip")
	house := field(t, a, "building")
	other, _ := ada.create("Other")
	ai := ada.connect(false, house)
	answer := ai.must("boards", map[string]any{"building_id": house, "object": "n-so-kitchen-2"})
	if at(answer, "result.devices_in_front.0.breaker") != "dev-f2" || !strings.Contains(at(answer, "result.notice").(string), "no proof") ||
		!strings.Contains(at(answer, "remark").(string), "/buildings/"+house+"/boards?object=n-so-kitchen-2") {
		t.Errorf("%.600v", answer)
	}
	if _, problem := ai.call("boards", map[string]any{"building_id": other}); !strings.HasPrefix(problem, "E_NOT_FOUND") {
		t.Errorf("a building that is not ticked: %q", problem)
	}
}

// Threat: a wrong label. "F1.12" cut to "F1.1" is the name of another breaker, and the ? says that nobody is sure.
func TestLabelsAreNeverCut(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	const name = "model/boards.yaml"
	content, err := os.ReadFile("../../../examples/detached-house/" + name)
	if err != nil {
		t.Fatal(err)
	}
	boards := strings.NewReplacer(`label: "F2"`, `label: "F1.12"`, `label: "F3"`, `label: "F1.1.1.1.1"`, `label: "F11"`, `label: "F12"`).Replace(string(content))
	a := ada.api("POST", "/buildings?name=House", archive(t, "detached-house", map[string]string{name: boards}), "Content-Type", "application/zip")
	page := ada.get("/buildings/" + field(t, a, "building") + "/boards").Body
	for _, want := range []string{`lengthAdjust="spacingAndGlyphs">F1.12</text>`, `lengthAdjust="spacingAndGlyphs">F12 ?</text>`, `dy="22">…</text>`} {
		if !strings.Contains(page, want) {
			t.Errorf("no %s", want)
		}
	}
}

// A second way to the same socket is named beside the breaker, because switching off one of them is not enough.
func TestSecondFeedOnThePage(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	const name = "model/boards.yaml"
	content, err := os.ReadFile("../../../examples/detached-house/" + name)
	if err != nil {
		t.Fatal(err)
	}
	boards := strings.Replace(string(content), `circuits: ["sys-circuit-utility"]`, `circuits: ["sys-circuit-utility", "sys-circuit-kitchen"]`, 1)
	if boards == string(content) {
		t.Fatal("the example is written differently now")
	}
	a := ada.api("POST", "/buildings?name=House", archive(t, "detached-house", map[string]string{name: boards}), "Content-Type", "application/zip")
	if page := ada.get("/buildings/" + field(t, a, "building") + "/boards").Body; !strings.Contains(page, "part of it is also fed by F3") || !strings.Contains(page, "part of it is also fed by F2") {
		t.Error("the second feed is not named")
	}
}

func TestAnAIRecordsABoard(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=House", archive(t, "detached-house", nil), "Content-Type", "application/zip")
	house := field(t, a, "building")
	ai := ada.connect(true, house)
	head := at(ai.must("building_status", map[string]any{"building_id": house}), "head_version.id")
	write := map[string]any{"building_id": house, "base_version": head, "board": "n-board-upper",
		"devices": []map[string]any{{"label": "F11", "text": "Reserve"}}}
	preview := ai.must("write_board", write)
	if preview["confirm"] == nil || at(preview, "result.devices.0.device.text") != "Reserve" {
		t.Errorf("preview: %.600v", preview)
	}
	if page := ada.get("/buildings/" + house + "/boards"); strings.Contains(page.Body, "Reserve") {
		t.Error("stored before the person agreed")
	}
	wrong := map[string]any{"building_id": house, "base_version": head, "board": "n-board-upper",
		"devices": []map[string]any{{"label": "F11", "circuit": "Sockets kitchen"}}}
	if _, problem := ai.call("write_board", wrong); problem == "" {
		t.Error("an unknown field is taken without a word")
	}
	write["confirm"] = preview["confirm"]
	if done := ai.must("write_board", write); at(done, "result.applied") != true {
		t.Errorf("%.600v", done)
	}
	if page := ada.get("/buildings/" + house + "/boards"); !strings.Contains(page.Body, "Reserve") {
		t.Error("not stored")
	}
}
