package web_test

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/heat"
)

// Typical values are offered, and nothing is chosen. Without the file that holds them the page just does not offer any.
func TestTypicalValuesAreOffered(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, path := warm(t, i, ada)
	part := path + "?part=" + url.QueryEscape("wall/A/outside")
	page := ada.get(part).Body
	_, list, offered := strings.Cut(page, `name="typical"`)
	if len(heat.TypicalValues().Tables) == 0 {
		if offered {
			t.Error("a choice of nothing")
		}
		return
	}
	if !offered || strings.Contains(strings.Split(list, "</select>")[0], "selected") || !strings.Contains(page, "General figures") {
		t.Error("nothing to choose from, or something is chosen already")
	}
	known := regexp.MustCompile(`<option value="(2/\d+/1958)">1958 to 1968 · ([0-9.]+)<`).FindStringSubmatch(page)
	unsure := regexp.MustCompile(`<option value="(2/wall/1958)">1958 to 1968 · ([0-9.]+) to ([0-9.]+)<`).FindStringSubmatch(page)
	if known == nil || unsure == nil {
		t.Fatalf("no typical values: %v %v", known, unsure)
	}
	form := func(value string) url.Values {
		return url.Values{"do": {"value"}, "part": {"wall/A/outside"}, "typical": {value}}
	}
	head := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(page)[1]
	for value, want := range map[string]string{"2/roof/1958": "another kind of part", "2/1/1958": "another kind of part", "nonsense": "no such typical value", "2/x": "no such typical value"} {
		wrong := form(value)
		wrong.Set("head", head)
		if a := ada.postForm(path, wrong); a.Status != 422 || !strings.Contains(a.Body, want) {
			t.Errorf("%s for an outer wall: %d", value, a.Status)
		}
	}
	saved(t, ada, path, form(known[1]))
	if page = ada.get(part).Body; !strings.Contains(page, "U-value "+known[2]) || !strings.Contains(page, "W, estimated</p>") {
		t.Error("the value is not there, or the figure does not say that it is estimated")
	}
	if !strings.Contains(page, "typical value, not measured here: ") || !strings.Contains(page, "from BAnz AT 20.11.2026 B1") {
		t.Error("a chosen value does not say that it is a typical one, or where it is from")
	}
	if all := ada.get(path + "?step=result").Body; !strings.Contains(all, "U 1.4 (typical value)") {
		t.Error("the list does not say that the value is a typical one")
	}
	saved(t, ada, path, form(unsure[1]))
	if page = ada.get(part).Body; !strings.Contains(page, "U-value "+unsure[2]+" to "+unsure[3]) || !strings.Contains(page, "all constructions, 1958 to 1968") {
		t.Error("not the range of all constructions")
	}
	// the conductivities of the layers are known: that counts, and no typical value is offered any more
	layers := url.Values{"do": {"value"}, "part": {"wall/A/outside"}}
	for _, m := range regexp.MustCompile(`name="material" value="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		layers["material"], layers["lambda"] = append(layers["material"], m[1]), append(layers["lambda"], "0.5")
	}
	if len(layers["material"]) == 0 {
		t.Fatal("the conductivities can no longer be entered")
	}
	saved(t, ada, path, layers)
	if page = ada.get(part).Body; !strings.Contains(page, "computed from the layers") || strings.Contains(page, `name="typical"`) {
		t.Error("a typical value hides what the layers give")
	}
	page = ada.get(path + "?part=" + url.QueryEscape("window/A")).Body
	both := form(known[1])
	both.Set("u", "1")
	both.Set("head", regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(page)[1])
	if a := ada.postForm(path, both); a.Status != 422 {
		t.Errorf("two values: %d", a.Status)
	}
	raw, _ := json.Marshal(ada.connect(true, house).must("heat_loss", map[string]any{"building_id": house, "typical": "wall"}))
	for _, want := range []string{`"class":"1958"`, `"kind":"wall"`, `"link":"https://`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("heat_loss does not have %s", want)
		}
	}
}
