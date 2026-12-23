package web_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestQuantitiesPage(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=Terrace", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	base := "/buildings/" + field(t, a, "building") + "/quantities"

	page := ada.get(base + "?place=r-corridor&kind=electrical")
	for _, want := range []string{
		`<option value="r-corridor" selected>`, `<option value="electrical" selected>`,
		`href="` + base + `/file?format=xlsx&amp;kind=electrical&amp;place=r-corridor"`,
		`data-mark="n-light-corridor" aria-pressed="false"><span><strong>Luminaire`, `<h2 id="type-1">Luminaires: 1</h2>`, "Distribution board",
	} {
		if page.Status != http.StatusOK || !strings.Contains(page.Body, want) {
			t.Errorf("%d: no %s", page.Status, want)
		}
	}
	if strings.Contains(page.Body, "Kitchen: ") || strings.Contains(page.Body, `class="line"><span><strong>Window`) {
		t.Error("the filter lets other rooms or kinds through")
	}
	if all := ada.get(base); !strings.Contains(all.Body, "Window") || !strings.Contains(all.Body, "Wall area") {
		t.Errorf("%d: not everything is there", all.Status)
	}

	for format, want := range map[string][2]string{"pdf": {"application/pdf", "%PDF-"}, "csv": {"text/csv; charset=utf-8", "No.,"},
		"xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "PK"}} {
		f := ada.get(base + "/file?kind=windows&format=" + format)
		if f.Status != http.StatusOK || f.Header.Get("Content-Type") != want[0] || !strings.HasPrefix(f.Body, want[1]) ||
			f.Header.Get("Content-Disposition") != "attachment; filename*=UTF-8''Bill%20of%20quantities-Terrace."+format {
			t.Errorf("%s: %d %v", format, f.Status, f.Header)
		}
	}
	for path, status := range map[string]int{"/file?format=exe": 404, "/file": 404, "?place=r-none": 422, "?kind=none": 422} {
		if got := ada.get(base + path); got.Status != status {
			t.Errorf("%s: %d, want %d", path, got.Status, status)
		}
	}
	// Threat: rights. Strangers get nothing.
	bob := i.person("bob@example.org")
	for _, path := range []string{"", "/file?format=csv"} {
		if got := bob.get(base + path); got.Status != http.StatusNotFound {
			t.Errorf("a stranger gets %s: %d", path, got.Status)
		}
	}
}

// "How many windows are on the ground floor, and how do they open?"
func TestQuantitiesByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	other, _ := ada.create("Other")
	ai := ada.connect(false, house)
	answer := ai.must("quantities", map[string]any{"building_id": house, "storey": "Ground floor", "kinds": []string{"windows"}})
	total := 0
	for _, line := range at(answer, "result.lines").([]any) {
		total += len(line.(map[string]any)["objects"].([]any))
	}
	if total != 9 || !strings.Contains(at(answer, "remark").(string), i.URL+"/buildings/"+house+"/quantities") {
		t.Errorf("%v windows, %v", total, at(answer, "remark"))
	}
	if _, problem := ai.call("quantities", map[string]any{"building_id": house, "kinds": []string{"windoes"}}); !strings.Contains(problem, "not a type or group") {
		t.Errorf("a spelling mistake: %q", problem)
	}
	if _, problem := ai.call("quantities", map[string]any{"building_id": other}); !strings.HasPrefix(problem, "E_NOT_FOUND") {
		t.Errorf("a building that is not ticked: %q", problem)
	}
}
