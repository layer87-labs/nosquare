package web_test

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

// From a house with a roof to a window that the roof is open at, measured in the room and on the slope.
func TestRoofWindowsByHand(t *testing.T) {
	i := start(t)
	ada, bob := i.person("ada@example.org"), i.person("bob@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	ada.post(home+"/rooms/new", "storey", "s-ground", "name", "Hall", "width", "1000", "depth", "800", "height", "250", "outer", "30")
	path := home + "/roof/window"
	if a := ada.get(path); a.Status != http.StatusOK || !strings.Contains(a.Body, "Enter the roof first") {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if a := ada.post(home+"/roof", "head", hiddenField(t, ada.get(home+"/roof?shape=gable&heights=inside"), "head"), "shape", "gable", "heights", "inside", "over", "s-ground", "side", "A",
		"eaves", "100", "eaves_from", "survey", "ridge", "500", "ridge_from", "survey"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(home + "/roof"); !strings.Contains(page.Body, "No roof window is entered") || !strings.Contains(page.Body, `href="`+path+`"`) {
		t.Fatalf("no way to a window: %s", page.Body)
	}
	first := ada.get(path)
	if strings.Count(first.Body, `type="radio" name="place"`) != 4 || !strings.Contains(first.Body, "Hall, wall of 10.00 m below side 1") {
		t.Fatalf("%s", first.Body)
	}
	const inside = "room r-hall p-hall-2 p-hall-1"
	if !strings.Contains(first.Body, `value="`+inside+`"`) {
		t.Fatalf("no %s in %s", inside, first.Body)
	}
	form := path + "?place=" + url.QueryEscape(inside)
	send := func(address string, more ...string) answer {
		return ada.post(path, append([]string{"head", hiddenField(t, ada.get(address), "head"), "place", inside, "width", "80", "height", "120", "left", "100", "below", "180", "source", "survey"}, more...)...)
	}
	for want, more := range map[string][]string{
		"slope above this wall":  {"below", "20"},
		"2.5 m is 250":           {"width", "0.8"},
		"say where the measures": {"source", ""},
		"all four measures":      {"height", ""},
	} {
		if a := send(form, more...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, want) || !strings.Contains(a.Body, `name="left" value="100"`) {
			t.Errorf("%s: %d %s", want, a.Status, a.Body)
		}
	}
	if a := send(form); a.Status != http.StatusSeeOther || a.Location != home+"/roof?saved=1#windows" {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page := ada.get(home + "/roof")
	for _, want := range []string{"Roof window 1", "80 × 120 cm, measured", "100 cm from the left corner of the wall, 180 cm above the floor", path + "?window=e-roof-window"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("the page does not say %q: %s", want, page.Body)
		}
	}
	change := path + "?window=e-roof-window"
	if a := ada.get(change); !strings.Contains(a.Body, `name="below" value="180"`) || !strings.Contains(a.Body, `<option value="survey" selected>`) || !strings.Contains(a.Body, `value="remove"`) {
		t.Errorf("the form is not filled in: %s", a.Body)
	}
	if a := send(change, "window", "e-roof-window", "left", "150.5"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(home + "/roof"); !strings.Contains(page.Body, "150.5 cm from the left corner") {
		t.Error("the change is not there")
	}
	// on the slope, and with an old version nothing is written
	head := hiddenField(t, ada.get(change), "head")
	if a := send(form, "place", "side e-roof 2", "left", "300", "below", "100", "source", "plan"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(home + "/roof"); !strings.Contains(page.Body, "Middle 300 cm from the left end") || !strings.Contains(page.Body, "80 × 120 cm, from a plan") {
		t.Errorf("%s", page.Body)
	}
	if a := ada.post(path, "head", head, "window", "e-roof-window", "do", "remove"); a.Status != http.StatusPreconditionFailed {
		t.Errorf("%d", a.Status)
	}
	if a := ada.post(path, "head", hiddenField(t, ada.get(change), "head"), "window", "e-roof-window", "do", "remove"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page := ada.get(home + "/roof"); strings.Contains(page.Body, "Roof window 1") || !strings.Contains(page.Body, "Roof window 2") {
		t.Errorf("%s", page.Body)
	}
	for _, a := range []answer{ada.get(change), bob.get(path), bob.post(path, "head", head, "window", "e-roof-window-2", "do", "remove")} {
		if a.Status != http.StatusNotFound {
			t.Errorf("%d", a.Status)
		}
	}
}

// The form has one source for four measures. Where they come from several, it says what choosing one does.
func TestRoofWindowWithMixedSources(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	const rows = "observations/2026-12-12-roof-windows.jsonl"
	content, err := os.ReadFile("../../../examples/detached-house/" + rows)
	if err != nil {
		t.Fatal(err)
	}
	const text = "What you choose here counts for all four"
	for name, x := range map[string]struct {
		change string
		mixed  bool
	}{"one source": {}, "two": {`"param": "sill_height", "value": 1400, "sigma": 5, "instrument": "tape", "source": "survey"`, true}} {
		file := string(content)
		if x.change != "" {
			if !strings.Contains(file, x.change) {
				t.Fatal("the example has changed")
			}
			file = strings.Replace(file, x.change, `"param": "sill_height", "value": 1400, "sigma": 30, "source": "plan"`, 1)
		}
		a := ada.api("POST", "/buildings?name=House", archive(t, "detached-house", map[string]string{rows: file}), "Content-Type", "application/zip")
		if a.Status != http.StatusCreated {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		form := ada.get("/buildings/" + field(t, a, "building") + "/roof/window?window=e-window-bath")
		if form.Status != http.StatusOK || strings.Contains(form.Body, text) != x.mixed || strings.Contains(form.Body, `value="survey" selected`) == x.mixed {
			t.Errorf("%s: %d %s", name, form.Status, form.Body)
		}
	}
}
