package web_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestDigPage(t *testing.T) {
	i := start(t)
	i.publish()
	ada, bo := i.person("ada@example.org"), i.person("bo@example.org")
	house, _ := ada.create("detached-house")
	base := "/buildings/" + house + "/dig"
	for query, wants := range map[string][]string{
		"":                {"Corner A of the house", `view="scope=plot&amp;ground=clear"`},
		"?point=p-rain-1": {"Recorded within 1.00 m", "Around ", "not proof that the ground is free", `view="scope=plot&amp;ground=clear&amp;mark=`, " deep"},
		"?from=A&distance=14%2C2&from=B&distance=5&from=&distance=": {"they fit another place as well", "14.20 m from A, 5.00 m from B"},
	} {
		page := ada.get(base + query)
		for _, want := range wants {
			if page.Status != http.StatusOK || !strings.Contains(page.Body, want) {
				t.Errorf("%s: %d: no %s", query, page.Status, want)
			}
		}
	}
	// Threat: centimetres that are taken for metres.
	for _, distance := range []string{"850", "x", "-2", "0"} {
		if a := ada.get(base + "?from=A&distance=" + distance + "&from=B&distance=9"); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s m: %d", distance, a.Status)
		}
	}
	// a line that somebody came across in the garden, not measured on its way
	made := ada.api("POST", "/buildings?name=seen", archive(t, "detached-house", map[string]string{"model/found.yaml": "found:\n  - {id: found-1, kind: cable, live: unknown, spots: [{point: p-stone-1}, {point: p-rain-1}]}\n"}), "Content-Type", "application/zip")
	seen := field(t, made, "building")
	if a := ada.get("/buildings/" + seen + "/dig?point=p-rain-1"); !strings.Contains(a.Body, "the way between them is a guess") {
		t.Error("a guessed way is shown like a measured one")
	}
	// an answer is never about another place than the one that was typed
	for _, query := range []string{"point=p-rain-1&from=A&distance=3&from=B&distance=9", "from=A&distance=3", "from=&distance=3&from=B&distance=9", "from=A&distance=&from=B&distance=9", "point=nowhere"} {
		if a := ada.get(base + "?" + query); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "not clear which place") {
			t.Errorf("%s: %d", query, a.Status)
		}
	}
	if a := bo.get(base); a.Status != http.StatusNotFound { // Threat: a stranger reads.
		t.Errorf("a stranger: %d", a.Status)
	}
	answer := ada.connect(false, house).must("what_lies_here", map[string]any{"building_id": house, "point": "D1"})
	if text, _ := answer["remark"].(string); !strings.Contains(text, "Never say that it is safe to dig") || at(answer, "result.here.found.0.distance") == nil {
		t.Error(answer)
	}
}
