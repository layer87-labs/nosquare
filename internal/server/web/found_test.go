package web_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/internal/server/web"
)

func TestFoundLinePage(t *testing.T) {
	i := start(t)
	ada, bo := i.person("ada@example.org"), i.person("bo@example.org")
	house, _ := ada.create("detached-house")
	home := "/buildings/" + house
	base := home + "/found"
	has := func(page answer, wanted ...string) {
		t.Helper()
		for _, want := range wanted {
			if page.Status != http.StatusOK || !strings.Contains(page.Body, want) {
				t.Errorf("%d: no %s", page.Status, want)
			}
		}
	}
	has(ada.get(home), `href="`+base+`"`)
	page := ada.get(base)
	has(page, `/view#mark=found-1&amp;mode=xray" data-tab>Show in 3D`, "Found so far: 2", `<option value="r-kitchen"`, "no proof that a line is dead")
	if strings.Contains(page.Body, `name="wall"`) {
		t.Error("walls before a room is chosen")
	}
	page = ada.get(base + "?room=r-kitchen")
	has(page, `value="1-2" required`, "3.40 m · towards Utility room", "3.79 m · outer wall", `<polygon points="`)
	if n := strings.Count(page.Body, `name="wall"`); n != 4 {
		t.Errorf("%d walls", n)
	}

	form := []string{"room", "r-kitchen", "wall", "1-2", "along", "120", "height", "", "kind", "cable", "live", "live", "color", "<b>grey</b>", "size", "3x1,5"}
	if a := ada.post(base, form...); a.Status != http.StatusSeeOther || a.Location != base+"#lines" {
		t.Fatalf("%d %s %s", a.Status, a.Location, a.Body)
	}
	page = ada.get(base)
	has(page, "Found so far: 3", "Kitchen, wall 1-2, 120 cm from corner 1<", "&lt;b&gt;grey&lt;/b&gt;", "live, says ada@example.org", "ends not known: 2")
	has(ada.get(home+"/todo"), "Where does the line found here lead?")

	// Threat: a length in metres that is taken for centimetres, or the other way round.
	for _, along := range []string{"1,2", "1.2", "-5", "1200", "x"} {
		form[5] = along
		if a := ada.post(base, form...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s cm: %d", along, a.Status)
		}
	}

	edit := ada.get(base + "?edit=3")
	has(edit, `name="number" value="3"`, `value="3x1,5"`, `<option value="sys-circuit-kitchen"`)
	has(ada.get(base+"?edit=2"), `<option value="n-board" selected>`)
	head := headField.FindStringSubmatch(edit.Body)[1]
	change := []string{"number", "3", "head", head, "was_live", "live", "live", "live", "kind", "cable", "color", "grey", "size", "3x1,5", "circuit", "sys-circuit-kitchen", "to", "n-so-kitchen-2", "from", ""}
	if a := ada.post(base, change...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	has(ada.get(base), "ends not known: 1", "live, says ada@example.org", "belongs to Sockets kitchen")
	// Threat: lost update.
	if a := ada.post(base, change...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("a change of an old state: %d", a.Status)
	}
	// Threat: a stranger reads or writes.
	if a := bo.get(base); a.Status != http.StatusNotFound {
		t.Errorf("a stranger reads: %d", a.Status)
	}
	form[5] = "120"
	if a := bo.post(base, form...); a.Status != http.StatusNotFound {
		t.Errorf("a stranger writes: %d", a.Status)
	}
	head = headField.FindStringSubmatch(ada.get(base + "?edit=3").Body)[1]
	if a := ada.post(base, "number", "3", "head", head, "action", "remove"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	has(ada.get(base), "Found so far: 2")
}

func TestAnAIRecordsAFoundLine(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, version := ada.create("detached-house")
	ai := ada.connect(true, house)
	a := ai.must("write_found_line", map[string]any{"building_id": house, "base_version": version, "look": "brass", "kind": "pipe",
		"spots": []any{map[string]any{"room": "Kitchen", "wall": "2-1", "along_mm": 400}}})
	if at(a, "result.applied") != true || at(a, "result.found_line.open_ends") != 2.0 {
		t.Fatal(a)
	}
	version, _ = at(a, "head_version.id").(string)
	a = ai.must("found_lines", map[string]any{"building_id": house, "room": "Kitchen"})
	if text := fmt.Sprint(a); !strings.Contains(text, "brass") || !strings.Contains(text, "never a proof") {
		t.Error(text)
	}
	// a change is only shown at first
	remove := map[string]any{"building_id": house, "base_version": version, "number": 3, "remove": true}
	a = ai.must("write_found_line", remove)
	remove["confirm"] = a["confirm"]
	if a["confirm"] == nil || at(a, "result.applied") != false {
		t.Error(a)
	}
	if a = ai.must("found_lines", map[string]any{"building_id": house}); !strings.Contains(fmt.Sprint(a), "brass") {
		t.Error("removed without a confirmation")
	}
	a = ai.must("write_found_line", remove)
	if at(a, "result.applied") != true || strings.Contains(fmt.Sprint(ai.must("found_lines", map[string]any{"building_id": house})), "brass") {
		t.Error(a)
	}
}

func TestFoundLineSaysWhenAHeightIsMissing(t *testing.T) {
	for language, words := range map[string]string{"en": "the height of a storey is missing", "de": "die Höhe eines Geschosses fehlt"} {
		for _, unknown := range []bool{false, true} {
			line := survey.FoundLine{Found: &building.Found{Kind: "cable", Live: "unknown"}}
			for i := 1; unknown && i <= 14; i++ {
				line.Perhaps = append(line.Perhaps, survey.Object{ID: fmt.Sprintf("r-%d", i), Name: fmt.Sprintf("Box %d", i)})
			}
			text := web.View{Language: language}.FoundLine(line)
			if strings.Contains(text.Details, words) != unknown || strings.Contains(text.Details, ": Box 1, Box 2,") != unknown || strings.Contains(text.Details, "Box 13") ||
				strings.Contains(text.Details, ", 2 ") != unknown {
				t.Errorf("%s, %v: %q", language, unknown, text.Details)
			}
		}
	}
}
