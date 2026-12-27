package web_test

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Between the lawn and the lamp stands a wall: the depth of the line behind it counts from up there.
func TestDigPageSaysThatAWallLiesInBetween(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=slope", archive(t, "terraced-house", slope(t)), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("%d %s", made.Status, made.Body)
	}
	base := "/buildings/" + field(t, made, "building") + "/dig?within=9&point="
	const sentence = "the depth counts from the ground above the line, not from here"
	if a := ada.get(base + "p-w2"); a.Status != http.StatusOK || strings.Contains(a.Body, sentence) {
		t.Errorf("on the same level: %d", a.Status)
	}
	if a := ada.get(base + "p-t3"); a.Status != http.StatusOK || !strings.Contains(a.Body, sentence) {
		t.Errorf("above the bank: %d", a.Status)
	}
}

func TestDigPage(t *testing.T) {
	i := start(t)
	i.publish()
	ada, bo := i.person("ada@example.org"), i.person("bo@example.org")
	house, _ := ada.create("detached-house")
	base := "/buildings/" + house + "/dig"
	for query, wants := range map[string][]string{
		"":                             {"Corner A of the house", `view="scope=plot&amp;ground=clear&amp;view=top" place=""`, `name="at" value=""`},
		"?point=p-rain-1":              {"Recorded within 1.00 m", "Around ", "not proof that the ground is free", `view="scope=plot&amp;ground=clear&amp;view=top&amp;mark=`, `,1000" embed`, " deep"},
		"?at=11000,-6200,200&within=1": {"Around the place you tapped", "The place itself is known to ± 0.20 m", `place="11000,-6200,1000"`, " deep"},
		"?at=11000,-6200,250000":       {"The place itself is known to ± 250.00 m"}, // tapped from far away
		"?at=11000,-6200,0":            {"The place itself is known to ± 0.03 m"},   // nobody taps to the millimetre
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
	// a trench that is drawn far away, while a second place fits the measurements of its end
	data, err := os.ReadFile("../../../examples/detached-house/model/plot.yaml")
	if err != nil {
		t.Fatal(err)
	}
	second := ada.api("POST", "/buildings?name=second", archive(t, "detached-house", map[string]string{
		"model/plot.yaml": strings.Replace(string(data), "elements:\n", "  - {id: \"p-new\", kind: \"site\"}\nelements:\n  - {id: \"e-second\", type: \"site:trench\", name: \"Second trench\", line: [\"p-water-out\", \"p-new\"]}\n", 1),
		"observations/new.jsonl": `{"id":"o-new-1","kind":"distance","from":"p-ground-x2","to":"p-new","value":4724,"sigma":10,"source":"survey"}
{"id":"o-new-2","kind":"distance","from":"p-ground-x3","to":"p-new","value":7967,"sigma":10,"source":"survey"}
{"id":"o-new-3","kind":"coordinate","at":"p-new","value":[15000,2000],"sigma":1000,"source":"assumption"}
`}), "Content-Type", "application/zip")
	if page := ada.get("/buildings/" + field(t, second, "building") + "/dig?point=p-rain-1"); !strings.Contains(page.Body, "Second trench, one more distance settles it: p-new") {
		t.Errorf("%d: the trench with two possible places is missing", page.Status)
	}
	// a line that somebody came across in the garden, not measured on its way
	made := ada.api("POST", "/buildings?name=seen", archive(t, "detached-house", map[string]string{"model/found.yaml": "found:\n  - {id: found-1, kind: cable, live: unknown, spots: [{point: p-stone-1}, {point: p-rain-1}]}\n"}), "Content-Type", "application/zip")
	seen := field(t, made, "building")
	if a := ada.get("/buildings/" + seen + "/dig?point=p-rain-1"); !strings.Contains(a.Body, "the way between them is a guess") {
		t.Error("a guessed way is shown like a measured one")
	}
	// where nothing else is recorded, a line that was seen a few metres on is named, and nobody reads "nothing"
	made = ada.api("POST", "/buildings?name=near", archive(t, "detached-house", map[string]string{"model/found.yaml": "found:\n  - {id: found-1, kind: pipe, live: unknown, spots: [{point: p-path-1}]}\n"}), "Content-Type", "application/zip")
	near, empty := field(t, made, "building"), "/dig?from=A&distance=10.3&from=B&distance=6.2&within=1"
	if a := ada.get("/buildings/" + house + empty); !strings.Contains(a.Body, "Nothing is recorded here") {
		t.Fatal("the place is not empty")
	}
	if a := ada.get(base); strings.Contains(a.Body, "roof") {
		t.Error("nobody measures from the ridge")
	}
	if a := ada.get("/buildings/" + near + empty); !strings.Contains(a.Body, "Somebody came across these lines nearby") || !strings.Contains(a.Body, "found line 1 (pipe), seen ") || strings.Contains(a.Body, "Nothing is recorded here") {
		t.Errorf("%.3000s", a.Body[strings.Index(a.Body, "answer"):])
	}
	told := ada.connect(false, near).must("what_lies_here", map[string]any{"building_id": near, "from": []any{map[string]any{"point": "A", "distance_mm": 8500}, map[string]any{"point": "B", "distance_mm": 9000}}})
	if text, _ := told["remark"].(string); !strings.Contains(text, "passing") || at(told, "result.here.passing.0.name") != "found line 1 (pipe)" {
		t.Error(told)
	}
	// an answer is never about another place than the one that was typed
	for _, query := range []string{"point=p-rain-1&from=A&distance=3&from=B&distance=9", "from=A&distance=3", "from=&distance=3&from=B&distance=9", "from=A&distance=&from=B&distance=9", "point=nowhere",
		"at=1,2", "at=1,2,x", "at=NaN,1,1", "at=1e300,1,1", "at=1,2,3&point=p-rain-1", "at=1,2,3&from=A&distance=3&from=B&distance=9"} {
		if a := ada.get(base + "?" + query); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "not clear which place") {
			t.Errorf("%s: %d", query, a.Status)
		}
	}
	if _, problem := ada.connect(false, house).call("what_lies_here", map[string]any{"building_id": house, "at": []any{1, 2}}); problem == "" {
		t.Error("a client can make up a place that nobody has tapped")
	}
	if a := bo.get(base); a.Status != http.StatusNotFound { // Threat: a stranger reads.
		t.Errorf("a stranger: %d", a.Status)
	}
	answer := ada.connect(false, house).must("what_lies_here", map[string]any{"building_id": house, "point": "D1"})
	if text, _ := answer["remark"].(string); !strings.Contains(text, "Never say that it is safe to dig") || at(answer, "result.here.found.0.distance") == nil {
		t.Error(answer)
	}
}

// A plot with so many points that its terrain is left out: nothing in the picture can be tapped, so the lists are open.
func TestDigPageWithoutTerrain(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	files := map[string]string{}
	var points, boundary, rows strings.Builder
	for n := range 600 { // on a circle around the house
		id := "p-rim-" + strconv.Itoa(n)
		angle := 2 * math.Pi * float64(n) / 600
		fmt.Fprintf(&points, "  - {id: %q, kind: \"boundary_stone\"}\n", id)
		fmt.Fprintf(&boundary, "%q, ", id)
		fmt.Fprintf(&rows, `{"id": "o-rim-%d", "kind": "coordinate", "at": %q, "value": [%.0f, %.0f], "sigma": 20, "source": "survey", "instrument": "laser"}`+"\n", n, id, 5000+40000*math.Cos(angle), 5000+40000*math.Sin(angle))
	}
	files["model/plot.yaml"] = "plot: {id: \"plot-garden\", boundary: [" + strings.TrimSuffix(boundary.String(), ", ") + "]}\npoints:\n" + points.String()
	files["observations/rim.jsonl"] = rows.String()
	a := ada.api("POST", "/buildings?name=rim", archive(t, "terraced-house", files), "Content-Type", "application/zip")
	page := ada.get("/buildings/" + field(t, a, "building") + "/dig")
	for _, want := range []string{`<details class="choice" open>`, "nothing can be tapped in the picture", `<button class="btn primary">Look</button>`} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("%d: no %s", page.Status, want)
		}
	}
	if strings.Contains(page.Body, "data-tapped") || strings.Contains(page.Body, `place=""`) {
		t.Error("a tap is asked for that cannot work")
	}
	if page = ada.get("/buildings/" + field(t, a, "building") + "/dig?point=p-rim-3"); page.Status != http.StatusOK || !strings.Contains(page.Body, "Recorded within") {
		t.Errorf("by the lists: %d", page.Status)
	}
}
