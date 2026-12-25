package web_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// Insulation below the rafters is kept as a measure of the heat loss and planned as layers. When it is built, the page says
// that both count, and the measure can be removed right there. Nothing is removed by itself.
func TestAMeasureThatIsBuilt(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	house, path := warm(t, i, ada)
	layers := "/buildings/" + house + "/roof/layers"
	part := regexp.MustCompile(`\?part=(e-roof[^"]*)"`).FindStringSubmatch(ada.get(path + "?step=result").Body)
	if part == nil {
		t.Fatal("no roof on the page")
	}
	slope, _ := url.QueryUnescape(html.UnescapeString(part[1]))
	saved(t, ada, path, url.Values{"do": {"keep"}, "part": {slope}, "way": {"roof"}, "thickness": {"6"}, "conductivity": {"0,04"}})
	rows := [][9]string{{"tiles", "covering", "Clay tiles", "40", "statement"}, {"rafters", "rafters", "Spruce", "140", "survey", "Mineral wool", "90", "720", "survey"}, {"", "insulation", "Wood fibre", "60", "plan"}}
	store := func(do string, more ...string) answer {
		t.Helper()
		a := ada.postForm(layers, layersForm(hiddenField(t, ada.get(layers), "head"), do, rows, append(more, "stays", "outside")...))
		if a.Status != http.StatusSeeOther {
			t.Fatalf("%s: %d %s", do, a.Status, a.Body)
		}
		return ada.get(a.Location)
	}
	const (
		remark = "The heat loss still has a measure whose insulation counts in addition to what is built now."
		line   = "Insulate the roof, 6 cm: this insulation counts in addition to what is built. Wood fibre, 6 cm, is built there already. That is right when more is added to it. If it is the same work, remove the measure."
		plan   = "The planned layers of the roof are not counted here."
	)
	if a := store("keep"); strings.Contains(a.Body, remark) {
		t.Error("a plan is not built")
	}
	if a := ada.get(path); !strings.Contains(a.Body, plan+` <a href="`+layers+`?roof=e-roof">`) || strings.Contains(a.Body, "is built there already") {
		t.Errorf("with a plan: %s", a.Body)
	}
	if a := store("save", "plan", "1"); !strings.Contains(a.Body, remark) || !strings.Contains(a.Body, `href="`+path+`?step=result#kept"`) {
		t.Errorf("after it was built: %s", a.Body)
	}
	if a := ada.get(layers); strings.Contains(a.Body, remark) {
		t.Error("said without a reason")
	}
	page := ada.get(path)
	if strings.Contains(page.Body, plan) || strings.Count(page.Body, line) != 1 || strings.Count(page.Body, `value="drop"`) != 1 || !strings.Contains(page.Body, `<details class="choice" open><summary>Insulate the roof`) {
		t.Errorf("the measure: %s", page.Body)
	}
	vic := i.join(ada, house, "viewer@example.org", "viewer")
	if a := vic.get(path); !strings.Contains(a.Body, line) || strings.Contains(a.Body, `value="drop"`) {
		t.Error("a viewer can remove it, or does not see it")
	}
	saved(t, ada, path, url.Values{"do": {"drop"}, "id": {"measure-1"}})
	if a := ada.get(path); strings.Contains(a.Body, "Insulate the roof") {
		t.Error("still there")
	}

	floors := "/buildings/" + house + "/floors"
	room := regexp.MustCompile(`\?room=([^&]+)&amp;part=floor`).FindStringSubmatch(ada.get(floors).Body)[1]
	saved(t, ada, path, url.Values{"do": {"keep"}, "part": {"floor/ground"}, "way": {"floor_on_top"}, "thickness": {"4"}, "conductivity": {"0.04"}})
	form := layersForm(hiddenField(t, ada.get(layers), "head"), "save", [][9]string{{"", "finish", "Cork", "5", "survey"}, {"", "insulation", "Wood fibre", "40", "survey"}}, "room", room, "part", "floor")
	form.Del("roof")
	a := ada.postForm(floors, form)
	if a.Status != http.StatusSeeOther || !strings.Contains(ada.get(a.Location).Body, remark) {
		t.Errorf("the floor of %s: %d %s", room, a.Status, a.Location)
	}
}
