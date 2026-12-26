package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestPartsPage(t *testing.T) {
	i := start(t)
	ada, bo := i.person("ada@example.org"), i.person("bo@example.org")
	house, _ := ada.create("detached-house")
	home := "/buildings/" + house
	base := home + "/parts"
	at := func(id string) string {
		return words(regexp.MustCompile(`(?s)<li id="` + id + `">.*?</li>`).FindString(ada.get(base).Body))
	}
	send := func(values ...string) {
		t.Helper()
		head := headField.FindStringSubmatch(ada.get(base + "?add=steps").Body)[1]
		if a := ada.post(base, append([]string{"head", head}, values...)...); a.Status != http.StatusSeeOther {
			t.Fatalf("%v: %d %s", values, a.Status, words(a.Body))
		}
	}
	refused := func(values ...string) {
		t.Helper()
		head := headField.FindStringSubmatch(ada.get(base + "?add=steps").Body)[1]
		if a := ada.post(base, append([]string{"head", head}, values...)...); a.Status < 400 || a.Status >= 500 {
			t.Errorf("%v: %d", values, a.Status)
		}
	}
	if !strings.Contains(ada.get(home).Body, `href="`+base+`"`) {
		t.Error("nothing leads to the page")
	}
	if a := bo.get(base); a.Status != http.StatusNotFound {
		t.Errorf("a stranger gets %d", a.Status)
	}

	// steps, of which nobody counted the risers
	form := ada.get(base + "?add=steps").Body
	if !strings.Contains(form, `<option value="r-kitchen 1-2">`) || !strings.Contains(form, "Number of steps") {
		t.Fatal("the form does not ask for the wall and the number of steps")
	}
	send("template", "steps", "wall", "r-kitchen 1-2", "distance", "500", "size_width", "1000", "size_height", "360", "source", "survey")
	if text := at("e-steps-1"); !strings.Contains(text, "Kitchen") || !strings.Contains(text, "Height: 360 mm") || !strings.Contains(text, "drawn: ") || !strings.Contains(text, "Number of steps") {
		t.Errorf("steps: %s", text)
	}
	send("id", "e-steps-1", "size_risers", "2")
	if text := at("e-steps-1"); !strings.Contains(text, "Number of steps: 2") {
		t.Errorf("steps after counting: %s", text)
	}
	send("id", "e-steps-1", "do", "remove")
	if text := at("e-steps-1"); text != "" {
		t.Errorf("still there: %s", text)
	}

	// a terrace roof touches the house from outside, and only where there is an outside
	form = ada.get(base + "?add=terrace-roof").Body
	outside := regexp.MustCompile(`<option value="(r-living [0-9]-[0-9])">[^<]*Window`).FindStringSubmatch(form)
	if outside == nil || strings.Contains(form, `value="r-hall 2-3"`) && strings.Contains(form, `value="r-living 1-2"`) {
		t.Fatalf("walls for a terrace roof: %s", regexp.MustCompile(`<option value="r-[^"]*"`).FindAllString(form, -1))
	}
	send("template", "terrace-roof", "wall", outside[1], "distance", "200", "size_width", "4000", "lower", "150")
	send("id", "e-terrace-roof-1", "size_gutter", "1", "source", "statement")
	send("id", "e-terrace-roof-1", "size_gutter", "1", "size_width", "4200", "source", "survey") // a form sends the gutter each time
	if text := at("e-terrace-roof-1"); !strings.Contains(text, "Width: 4200 mm") || !strings.Contains(text, "Gutter: yes") {
		t.Errorf("terrace roof: %s", text)
	}
	refused("template", "terrace-roof", "wall", "r-living 1-2", "distance", "200")

	// glass
	if text := at("op-study-door"); !strings.Contains(text, "Nobody has said") {
		t.Errorf("door: %s", text)
	}
	send("id", "op-study-door", "core.door_glass", "part")
	if text := at("op-study-door"); !strings.Contains(text, "the size of the pane is missing") {
		t.Errorf("door with a pane of unknown size: %s", text)
	}
	send("id", "op-study-door", "core.door_glass", "part", "size_glass_width", "400", "size_glass_height", "1200", "size_glass_sill", "600", "source", "plan")
	if text := at("op-study-door"); strings.Contains(text, "missing") || strings.Contains(text, "fit") {
		t.Errorf("door with a pane: %s", text)
	}
	send("id", "op-study-door", "size_glass_width", "900")
	if text := at("op-study-door"); !strings.Contains(text, "does not fit") {
		t.Errorf("door with a pane that is too wide: %s", text)
	}

	// bowls and taps, taken back again
	send("id", "n-basin-shower", "plumb.bowls", "2", "plumb.taps", "")
	if text := at("n-basin-shower"); !strings.Contains(text, "Bowls: 2") || strings.Contains(text, "Taps") {
		t.Errorf("washbasin: %s", text)
	}
	send("id", "n-basin-shower", "plumb.bowls", "", "plumb.taps", "")
	if text := at("n-basin-shower"); !strings.Contains(text, "Nothing entered") {
		t.Errorf("washbasin after taking it back: %s", text)
	}

	// a shelf that is built in
	if text := at("e-shelf-1"); !strings.Contains(text, "furniture") {
		t.Errorf("shelf: %s", text)
	}
	send("id", "e-shelf-1", "fixed", "yes")
	if text := at("e-shelf-1"); !strings.Contains(text, "built in") {
		t.Errorf("shelf that is built in: %s", text)
	}
	refused("id", "e-shelf-1", "fixed", "yes")
	refused("id", "op-study-door", "fixed", "yes")

	refused("template", "table", "wall", "r-kitchen 1-2", "distance", "0")
	refused("template", "steps", "wall", "r-nowhere 1-2", "distance", "0")
	refused("template", "steps", "wall", "r-kitchen 1-2")
	refused("template", "steps", "wall", "r-kitchen 1-2", "distance", "0", "size_height", "99999999")
	refused("template", "steps", "wall", "r-kitchen 1-2", "distance", "0", "size_nothing", "1")
	refused("id", "e-shelf-1", "do", "remove") // furniture is none of its business
	refused("id", "op-study-door", "size_glass_width", "-5")
	refused("id", "n-basin-shower", "plumb.bowls", "9")
	refused("id", "op-study-door")
}

func TestPartsForAnAIClient(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, version := ada.create("detached-house")
	ai := ada.connect(true, house)
	templates := fmt.Sprint(ai.must("read_model", map[string]any{"building_id": house, "part": "objects"}))
	for _, name := range []string{"steps", "partition", "shower-screen", "terrace-roof"} {
		if !strings.Contains(templates, name) {
			t.Errorf("the list of templates lacks %s", name)
		}
	}
	guide := fmt.Sprint(ai.must("read_model", map[string]any{"part": "guide", "id": "objects"}))
	for _, name := range []string{"core.door_glass", "glass_sill", "plumb.bowls", "elec:detector", "elec.detects", "shower-screen", "terrace-roof"} {
		if !strings.Contains(guide, name) {
			t.Errorf("the guide does not name %s", name)
		}
	}
	edit := map[string]any{"building_id": house, "base_version": version, "operations": []any{
		map[string]any{"op": "place", "place": map[string]any{"template": "partition", "room": "r-kitchen", "wall": []string{"1", "2"}, "distance": "500", "sizes": map[string]any{"depth": "1200"}}},
		map[string]any{"op": "place", "id": "e-shelf-1", "place": map[string]any{"fixed": true}},
		map[string]any{"op": "set_properties", "id": "n-basin-shower", "values": map[string]any{"plumb.bowls": 2}},
		map[string]any{"op": "set_properties", "id": "op-study-door", "values": map[string]any{"core.door_glass": "part"}},
	}, "observations": []any{
		map[string]any{"kind": "dimension", "target": "op-study-door", "param": "glass_width", "value": 400, "source": "survey", "sigma": 5},
		map[string]any{"kind": "dimension", "target": "op-study-door", "param": "glass_height", "value": 1200, "source": "survey", "sigma": 5},
		map[string]any{"kind": "dimension", "target": "op-study-door", "param": "glass_sill", "value": 600, "source": "survey", "sigma": 5},
	}}
	edit["confirm"] = ai.must("edit_model", edit)["confirm"]
	version, _ = at(ai.must("edit_model", edit), "head_version.id").(string)
	plan := map[string]any{"building_id": house, "base_version": version, "device": map[string]any{"type": "elec:detector", "storey": "s-ground", "x": 9000, "y": 2500, "height": 2470}}
	plan["confirm"] = ai.must("change_plan", plan)["confirm"]
	ai.must("change_plan", plan)
	page := words(ada.get("/buildings/" + house + "/parts").Body)
	for _, want := range []string{"Partition · Kitchen", "Length: 1200 mm", "Bowls: 2", "built in", "Glass in the door: A pane", "Detector"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q on the page", want)
		}
	}
}
