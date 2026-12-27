package web_test

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
)

// Planning a driveway from the first point to going back takes nothing but the tools of an AI client. The house and its
// sloping plot are invented.
func TestAnAIPlansADriveway(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=House+on+a+slope", archive(t, "terraced-house", slope(t)), "Content-Type", "application/zip")
	house := field(t, made, "building")
	ai := ada.connect(true, house)
	head := at(ai.must("building_status", map[string]any{"building_id": house}), "head_version.id")
	first := head
	store := func(tool string, args map[string]any) (preview map[string]any) {
		t.Helper()
		args["building_id"], args["base_version"] = house, head
		preview = ai.must(tool, args)
		done := preview
		if preview["confirm"] != nil {
			args["confirm"] = preview["confirm"]
			done = ai.must(tool, args)
		}
		head = at(done, "head_version.id")
		return preview
	}
	object := func(id string) map[string]any {
		t.Helper()
		found, _ := at(ai.must("read_model", map[string]any{"building_id": house, "part": "object", "id": id}), "result.plot").(map[string]any)
		if found == nil {
			t.Fatalf("nothing about %s", id)
		}
		return found
	}
	near := func(what string, got any, want, by float64) {
		t.Helper()
		if n, ok := got.(float64); !ok || math.Abs(n-want) > by {
			t.Errorf("%s: %v, not %v", what, got, want)
		}
	}

	var steps, rows []any
	for id, p := range map[string][2]float64{"n1": {5200, -7000}, "n2": {9200, -7000}, "n5": {5700, -1500}, "n6": {2700, -1500}, "n7": {2700, -5000}, "n8": {5100, -5000}} {
		steps = append(steps, map[string]any{"op": "add", "kind": "point", "in": "plot", "values": map[string]any{"id": "p-" + id, "kind": "site", "label": strings.ToUpper(id)}})
		rows = append(rows, map[string]any{"kind": "coordinate", "at": "p-" + id, "value": []float64{p[0], p[1]}, "sigma": 20, "source": "statement"})
	}
	steps = append(steps, map[string]any{"op": "add", "kind": "element", "in": "plot", "values": map[string]any{
		"id": "e-new", "type": "site:driveway", "name": "New driveway", "state": "planned", "props": map[string]any{"site.surface": "grass pavers"},
		"outline": []string{"p-n1", "p-n2", "p-e3", "p-e4", "p-n5", "p-n6", "p-n7", "p-n8"},
		"grade":   map[string]any{"from": "p-e4", "to": "p-e1", "fall": 3.5, "height": -150},
	}})
	preview := store("edit_model", map[string]any{"operations": steps, "observations": rows})
	surfaces, _ := at(preview, "result.new_surfaces").([]any)
	if len(surfaces) != 1 || at(surfaces[0], "new_surface.to_the_surface.fill_m3") == nil {
		t.Errorf("the preview has no heights and amounts: %v", surfaces)
	}

	if moved := written(at(preview, "result.difference.changed")); strings.Contains(moved, `"e-drive"`) {
		t.Errorf("a plan changes nothing about the old driveway: %s", moved)
	}

	planned := object("e-new")
	near("new area", at(planned, "area_m2.value"), 46.775, 0.02)
	near("old area", at(object("e-drive"), "area_m2.value"), 33.6, 0.1)
	corners, _ := at(planned, "new_surface.corners").([]any)
	for _, c := range corners {
		if at(c, "at") == "p-e4" { // -150 above ground that was measured at -180
			near("step at the garage", at(c, "above_ground_mm"), 30, 2)
		}
	}
	if at(planned, "unknown.layers_m3") == nil || at(planned, "new_surface.layers_m3") != nil {
		t.Error("nobody has said how thick the layers are")
	}
	way := map[string]bool{}
	list, _ := planned["in_the_way"].([]any)
	for _, x := range list {
		way[at(x, "id").(string)] = true
	}
	for _, id := range []string{"e-drive", "e-trench", "g-drain", "g-cable", "n-shaft"} {
		if !way[id] {
			t.Errorf("%s is in the way: %v", id, way)
		}
	}

	store("add_observations", map[string]any{"observations": []any{
		map[string]any{"kind": "dimension", "target": "e-new", "param": "thickness", "value": 450, "sigma": 20, "source": "statement"},
		map[string]any{"kind": "level_transfer", "from": "p-d2", "to": "s-ground", "value": 410, "sigma": 10, "source": "survey"},
	}})
	planned = object("e-new")
	near("layers", at(planned, "new_surface.layers_m3"), 21, 0.1)
	dig, _ := at(planned, "new_surface.to_the_bottom.dig_m3").(float64)
	if dig < 10 || dig > 20 {
		t.Errorf("%v m³ to dig", dig)
	}
	if raw, _ := json.Marshal(planned["in_the_way"]); !strings.Contains(string(raw), "below_new_surface_mm") {
		t.Errorf("the ground above the pipe is known now: %s", raw)
	}
	if text := written(planned["before_digging"]); !strings.Contains(text, "plans") {
		t.Errorf("nothing says what the list is worth: %s", text)
	}
	for _, x := range planned["in_the_way"].([]any)[:4] {
		if kind := at(x, "kind"); kind != "line" && kind != "device" && kind != "trench" {
			t.Errorf("lines come first, not %v", x)
		} else if at(x, "within_the_layers") == nil {
			t.Errorf("nothing about the layers: %v", x)
		}
	}

	before := head
	store("edit_model", map[string]any{"operations": []any{map[string]any{"op": "set", "kind": "element", "id": "e-new", "values": map[string]any{"grade": map[string]any{"height": -250}}}}})
	lower, _ := at(object("e-new"), "new_surface.to_the_bottom.dig_m3").(float64)
	near("10 cm deeper", lower-dig, 4.68, 0.2)
	store("restore_version", map[string]any{"version": before})
	near("as before", at(object("e-new"), "new_surface.to_the_bottom.dig_m3"), dig, 0)
	if first == head {
		t.Error("nothing was stored")
	}
	if seen := ai.must("show_building", map[string]any{"building_id": house, "from": "above"}); !strings.Contains(written(at(seen, "result.planned")), "e-new") {
		t.Error("the picture does not have it")
	}
}

// The same without working out a single corner: from the road to the garage with a bend, by its middle line and width.
func TestAnAIPlansADrivewayByItsMiddleLine(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=House+on+a+slope", archive(t, "terraced-house", slope(t)), "Content-Type", "application/zip")
	house := field(t, made, "building")
	ai := ada.connect(true, house)
	head := at(ai.must("building_status", map[string]any{"building_id": house}), "head_version.id")
	edit := func(course map[string]any) map[string]any {
		t.Helper()
		args := map[string]any{"building_id": house, "base_version": head, "operations": []any{map[string]any{"op": "course", "id": "e-new",
			"values": map[string]any{"name": "New driveway", "props": map[string]any{"site.surface": "grass pavers"}}, "course": course}}}
		preview := ai.must("edit_model", args)
		args["confirm"] = preview["confirm"]
		head = at(ai.must("edit_model", args), "head_version.id")
		laid, _ := at(preview, "result.courses").([]any)
		if len(laid) != 1 {
			t.Fatalf("the preview does not say what became of it: %v", preview)
		}
		return laid[0].(map[string]any)
	}
	course := map[string]any{"width": "3m", "radius": "4m", "fall_percent": 2, "height_mm": -650,
		"along": []any{map[string]any{"at": "7300,-7000"}, map[string]any{"at": "7300,-2500"}, map[string]any{"at": "1000,-2500", "width": "4m"}}}
	laid := edit(course)
	if at(laid, "smallest_inner_radius_mm") == nil || at(laid, "smallest_width_mm") != 3000.0 || !strings.Contains(written(laid["is"]), "None of this says that a car") {
		t.Errorf("%v", laid)
	}
	if ends := written(laid["ends"]); strings.Contains(ends, `["",""]`) || !strings.Contains(ends, `"what":"boundary"`) || !strings.Contains(ends, `"meets":true`) {
		t.Errorf("it begins on the boundary: %s", ends)
	}
	course["width"], course["radius"] = "3.5m", "4.5m"
	if wider := edit(course); at(wider, "smallest_width_mm") != 3500.0 {
		t.Errorf("%v", wider)
	}
	plan := ai.must("read_plan", map[string]any{"building_id": house})
	outside, _ := at(plan, "result.on_the_plot").([]any)
	if len(outside) != 1 || at(outside[0], "name") != "New driveway" || at(outside[0], "surface") != "grass pavers" || at(outside[0], "area_m2") == nil {
		t.Errorf("the plan names it: %v", outside)
	}

	args := map[string]any{"building_id": house, "base_version": head, "observations": []any{
		map[string]any{"kind": "dimension", "target": "e-new", "param": "thickness", "value": 450, "sigma": 20, "source": "statement"}}}
	added := ai.must("add_observations", args)
	if added["confirm"] != nil {
		args["confirm"] = added["confirm"]
		added = ai.must("add_observations", args)
	}
	head = at(added, "head_version.id")

	// Threat: the page about the ground lists every computed corner, and nobody finds the points to measure.
	ada.post("/account", "name", "Ada", "company", "", "language", "de")
	ground := "/buildings/" + house + "/ground"
	page := ada.get(ground).Body
	for _, want := range []string{"New driveway, geplant: ", "Ecken, berechnet aus dem Verlauf", "soll um 2 % fallen. Oberes Ende: Grenze S1–S2. Unteres Ende: ", "Verwerfen"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	if strings.Contains(page, "new-1") || strings.Contains(page, "new-from") || !strings.Contains(page, ">E1<") {
		t.Error("the page lists computed corners, or not the others")
	}
	// Threat: once somebody has said how thick it is, the button to discard it refuses.
	if a := ada.post(ground, "head", written(head)[1:len(written(head))-1], "do", "remove", "area", "e-new"); a.Status != http.StatusSeeOther {
		t.Fatalf("it cannot be discarded: %d %s", a.Status, a.Body)
	}
	if page = ada.get(ground).Body; strings.Contains(page, "New driveway") || strings.Contains(page, "new-1") {
		t.Error("something of it is left")
	}
}

func written(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
