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
		"?point=p-rain-1": {"Recorded within 1.00 m", "not proof that the ground is free", `view="scope=plot&amp;ground=clear&amp;mark=`, " deep"},
		"?from=A&distance=14%2C2&from=B&distance=5&from=&distance=": {"Another place fits these measurements as well"},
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
	if a := bo.get(base); a.Status != http.StatusNotFound { // Threat: a stranger reads.
		t.Errorf("a stranger: %d", a.Status)
	}
	answer := ada.connect(false, house).must("what_lies_here", map[string]any{"building_id": house, "point": "D1"})
	if text, _ := answer["remark"].(string); !strings.Contains(text, "Never say that it is safe to dig") || at(answer, "result.here.found.0.distance") == nil {
		t.Error(answer)
	}
}
