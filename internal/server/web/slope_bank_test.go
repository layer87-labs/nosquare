package web_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// Threat: a computed height is stored before anybody has seen it, or shown as measured.
func TestABankFromItsPitch(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=slope", archive(t, "terraced-house", slope(t)), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	house := field(t, made, "building")
	path := "/buildings/" + house + "/ground"
	post := func(values ...string) (int, string) {
		t.Helper()
		head := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(ada.get(path).Body)[1]
		a := ada.post(path, append([]string{"head", head, "do", "step", "kind", "bank", "from", "p-s1", "to", "p-s2", "side", "house", "edge", "lower", "source", "survey"}, values...)...)
		return a.Status, strings.ReplaceAll(a.Body, "\u00a0", " ")
	}
	versions := func() int { return i.count(`select count(*) from versions`) }
	before := versions()
	status, page := post("pitch", "50 %", "away", "4m")
	for _, want := range []string{"50 % = 26.6°", "400 cm", "200 cm, computed, ± ", "Nothing is saved yet", `name="pitch" value="50 %"`, `name="sure" value="1"`} {
		if status != http.StatusOK || !strings.Contains(page, want) {
			t.Errorf("%d, the page does not say %q", status, want)
		}
	}
	for want, values := range map[string][]string{
		"a pitch needs its unit":         {"pitch", "50", "away", "4m"},
		"is between 0.5° and 80°":        {"pitch", "-20 %", "away", "4m"},
		"give either the level distance": {"pitch", "50 %"},
		"or the height, the other one":   {"pitch", "50 %", "away", "4m", "down", "2m"},
		"is as high at both ends":        {"pitch", "50 %", "away", "4m", "down_to", "2m"},
	} {
		if status, page := post(values...); status != http.StatusUnprocessableEntity || !strings.Contains(page, want) {
			t.Errorf("%v: %d, not refused with %q", values, status, want)
		}
	}
	if n := versions(); n != before {
		t.Fatalf("%d versions after a look, %d before", n, before)
	}
	if status, page := post("pitch", "50 %", "away", "4m", "sure", "1"); status != http.StatusSeeOther {
		t.Fatalf("%d %s", status, words(page))
	}
	if page := words(ada.get(path).Body); !strings.Contains(page, "200 cm from top to foot") {
		t.Error(page)
	}

	// through an AI client
	ai := ada.connect(true, house)
	state := ai.must("building_status", map[string]any{"building_id": house})
	args := map[string]any{"building_id": house, "base_version": at(state, "head_version.id"), "operations": []any{map[string]any{"op": "bank",
		"bank": map[string]any{"edge": []string{"S2", "S1"}, "is": "upper", "pitch": "45°", "height": "1m", "lower_side": "away"}}}}
	preview := ai.must("edit_model", args)
	remarks := strings.Join(texts(at(preview, "result.remarks")), "\n")
	for _, want := range []string{"pitch 100.0 % = 45.0°, level distance 1 m, height 1 m", "The distance was computed", "not measured"} {
		if !strings.Contains(remarks, want) {
			t.Errorf("%q is missing in %s", want, remarks)
		}
	}
	if at(preview, "result.applied") != false || preview["confirm"] == nil {
		t.Error("stored without asking")
	}
	args["operations"].([]any)[0].(map[string]any)["bank"].(map[string]any)["is"] = "left"
	if _, problem := ai.call("edit_model", args); !strings.Contains(problem, "upper or the lower edge") {
		t.Error(problem)
	}
}
