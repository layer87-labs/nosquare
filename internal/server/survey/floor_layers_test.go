package survey

import (
	"encoding/json"
	"strings"
	"testing"
)

func floorLayersOf(t *testing.T, p *Pool, files map[string][]byte, room, part string) *FloorLayersPage {
	t.Helper()
	raw, _ := json.Marshal(FloorLayersArgs{Room: room, Part: part})
	_, r := asked(t, p, files, Tool{Name: ToolFloorLayersPage, Language: "de", Args: raw})
	var page FloorLayersPage
	if err := json.Unmarshal(r.Answer, &page); err != nil {
		t.Fatal(err)
	}
	return &page
}

func floorLayersBy(t *testing.T, p *Pool, files map[string][]byte, args FloorLayersArgs) (*Result, error) {
	t.Helper()
	raw, _ := json.Marshal(args)
	return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolFloorLayersForm, Language: "en", Args: raw, Time: "2026-12-24T12:00:00Z", Confirmed: true, Via: "browser"}})
}

// The floor of the living room has a finish, a screed and insulation. Below them comes a floor of beams.
func TestLayersOfAFloor(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	page := floorLayersOf(t, p, files, "r-living", "floor")
	if len(page.Layers) != 3 || page.Layers[0].Function != "finish" || page.Layers[0].Thickness == nil || page.Layers[0].Material != "Eiche" || page.Later || page.Roof {
		t.Fatalf("%+v", page)
	}
	if again, err := floorLayersBy(t, p, files, FloorLayersArgs{Room: "r-living", Part: "floor", Layers: page.Layers}); err != nil || strings.Contains(string(again.Answer), `"observations":[`) || string(again.Files["model/storeys/ground.yaml"]) != string(files["model/storeys/ground.yaml"]) {
		t.Error("saving it untouched changes something:", err)
	}
	screed := page.Layers[1]
	screed.Thickness = gave(70, "plan")
	beams := RoofLayer{Function: "joists", Material: "Fichte", Between: "Mineralwolle", Thickness: gave(200, "survey"), Width: gave(80, "survey"), Spacing: gave(700, "survey")}
	r, err := floorLayersBy(t, p, files, FloorLayersArgs{Room: "r-living", Part: "floor", Layers: []RoofLayer{page.Layers[0], screed, beams}, Also: []string{"r-kitchen"}})
	if err != nil {
		t.Fatal(err)
	}
	after := floorLayersOf(t, p, r.Files, "r-living", "floor")
	if len(after.Layers) != 3 || *after.Layers[1].Thickness != *gave(70, "plan") || after.Layers[0].ID != "finish" || *after.Layers[0].Thickness != *page.Layers[0].Thickness {
		t.Errorf("%+v", after.Layers)
	}
	if l := after.Layers[2]; l.ID != "joists" || l.Between != "Mineralwolle" || *l.Thickness != *gave(200, "survey") || l.Spacing.Value != 700 {
		t.Errorf("%+v", l)
	}
	if text := string(r.Files["model/storeys/ground.yaml"]); !strings.Contains(text, `between: "mineral wool"`) {
		t.Error("the material is not the known one")
	}
	for path, text := range r.Files { // nothing is left of the insulation that is gone
		if strings.HasPrefix(path, "observations/") && strings.Contains(string(text), `"r-living/floor/insulation"`) {
			t.Error(path)
		}
	}
	// Threat: what somebody measured in one room counts as measured in another one.
	if l := floorLayersOf(t, p, r.Files, "r-kitchen", "floor").Layers; len(l) != 3 || l[2].Thickness.Source != "statement" || l[2].Thickness.Value != 200 {
		t.Errorf("%+v", l)
	}
	if l := floorLayersOf(t, p, r.Files, "r-study", "floor").Layers; len(l) != 3 || l[2].Function != "insulation" {
		t.Errorf("nobody spoke about this room: %+v", l)
	}
	empty, err := floorLayersBy(t, p, r.Files, FloorLayersArgs{Room: "r-living", Part: "floor", Layers: []RoofLayer{}})
	if err != nil || len(floorLayersOf(t, p, empty.Files, "r-living", "floor").Layers) != 0 {
		t.Error(err)
	}
}

// A ceiling that is only planned is not there, and entering what is there does not take it away.
func TestPlannedLayersStay(t *testing.T) {
	p := pool(usual())
	files := example(t, "terraced-house")
	var room string
	for _, s := range floorLayersOf(t, p, files, "", "").Storeys {
		for _, r := range s.Rooms {
			if room == "" && r.Ceiling > 0 && floorLayersOf(t, p, files, r.ID, "ceiling").Later {
				room = r.ID
			}
		}
	}
	page := floorLayersOf(t, p, files, room, "ceiling")
	r, err := floorLayersBy(t, p, files, FloorLayersArgs{Room: room, Part: "ceiling", Layers: append(page.Layers, RoofLayer{Function: "joists"})})
	if err != nil {
		t.Fatal(err)
	}
	after := floorLayersOf(t, p, r.Files, room, "ceiling")
	if last := after.Layers[len(after.Layers)-1]; !after.Later || len(after.Layers) != len(page.Layers)+1 || last.Material != "" || last.Thickness != nil || last.Between != "" {
		t.Errorf("%+v", after)
	}
}

func TestLayersOfAFloorAreRefused(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	good := []RoofLayer{{Function: "structure", Material: "concrete", Thickness: gave(180, "plan")}}
	for want, args := range map[string]FloorLayersArgs{
		"there is no floor or ceiling":  {Room: "r-living", Part: "wall", Layers: good},
		"there is no room":              {Room: "r-living", Part: "floor", Layers: good, Also: []string{"r-landing"}}, // on another storey
		"a room is there twice":         {Room: "r-living", Part: "floor", Layers: good, Also: []string{"r-living"}},
		"give all its layers":           {Room: "r-living", Part: "floor"},
		"say of every layer what it is": {Room: "r-living", Part: "floor", Layers: []RoofLayer{{Function: "rafters"}}},
		"changed in the meantime":       {Room: "r-living", Part: "floor", Layers: []RoofLayer{{ID: "cellar", Function: "structure"}}},
		"a layer is there twice":        {Room: "r-living", Part: "floor", Layers: []RoofLayer{{ID: "finish", Function: "finish"}, {ID: "finish", Function: "finish"}}},
		"cannot be wider":               {Room: "r-living", Part: "floor", Layers: []RoofLayer{{Function: "joists", Width: gave(700, "survey"), Spacing: gave(100, "survey")}}},
		"something between them":        {Room: "r-living", Part: "floor", Layers: []RoofLayer{{Function: "boards", Between: "air"}}},
		"say for every measure whether": {Room: "r-living", Part: "floor", Layers: []RoofLayer{{Function: "boards", Thickness: gave(20, "")}}},
	} {
		if _, err := floorLayersBy(t, p, files, args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
}

// An AI client reads what is there, sees the change before anything is stored, and hears what is not looked at.
func TestLayersOfAFloorByAnAI(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	answer, _ := asked(t, p, files, Tool{Name: ToolRead, Language: "en", Args: []byte(`{"part":"floor_layers","id":"r-living/floor"}`)})
	expect(t, answer, "room", "r-living", "layers.0.function", "finish", "slab_thickness.value", 250, "slab_thickness.source", "plan", "remark", floorLayersRemark)
	if answer["storeys"] != nil {
		t.Error("the list of all rooms is not asked for")
	}
	answer, _ = asked(t, p, files, Tool{Name: ToolRead, Language: "en", Args: []byte(`{"part":"floor_layers"}`)})
	expect(t, answer, "storeys.0.rooms.0.floor", 3)
	edit := []byte(`{"operations":[{"op":"floor_layers","floor_layers":{"room":"r-living","part":"floor","layers":[{"id":"finish","function":"finish","material":"oak"}]}}]}`)
	answer, _ = asked(t, p, files, Tool{Name: ToolEdit, Language: "en", Args: edit, Time: "2026-12-24T12:00:00Z"})
	expect(t, answer, "needs_confirmation", true, "remarks.0", "the layer screed of r-living/floor is removed")
}

// Layers that somebody enters give the U-value of the floor, and insulation on it can be tried without storing anything.
func TestAFloorWithLayersLosesHeat(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	write := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		data, _ := json.Marshal(args)
		answer, r := asked(t, p, files, Tool{Name: tool, Language: "en", Args: data, Confirmed: true})
		if len(r.Files) > 0 {
			files = r.Files
		}
		return answer
	}
	floor := func(args map[string]any) (map[string]any, map[string]any) {
		t.Helper()
		answer := write(ToolHeat, args)
		groups, _ := answer["groups"].([]any)
		for _, g := range groups {
			for _, id := range g.(map[string]any)["objects"].([]any) {
				if id == "r-living/floor" {
					return g.(map[string]any), answer
				}
			}
		}
		t.Fatalf("no floor in %v", groups)
		return nil, nil
	}
	try := map[string]any{"try": []any{map[string]any{"kind": "floor_on_top", "objects": []string{"r-living/floor"}, "thickness": 40, "conductivity": 0.04}}}
	if text := heatText(pick(write(ToolHeat, try), "plan.not_computed")); !strings.Contains(text, "no room of which somebody has said that it is heated") {
		t.Errorf("nobody has said which rooms are heated: %s", text)
	}
	write(ToolWriteHeat, map[string]any{"rooms": []any{map[string]any{"rooms": []string{"r-living"}, "heated": true}}, "temperatures": map[string]any{"inside": 20, "outside": -10, "ground": 10}})
	g, _ := floor(map[string]any{})
	if text := heatText(g); !strings.Contains(text, "carries") {
		t.Errorf("the slab is missing: %s", text)
	}
	page := floorLayersOf(t, p, files, "r-living", "floor")
	r, err := floorLayersBy(t, p, files, FloorLayersArgs{Room: "r-living", Part: "floor", Layers: append(page.Layers, RoofLayer{Function: "structure", Material: "Beton", Thickness: gave(250, "survey")})})
	if err != nil {
		t.Fatal(err)
	}
	files = r.Files
	g, _ = floor(map[string]any{})
	expect(t, g, "conductivity_missing", "[oak cement screed EPS Beton]")
	var materials []any
	for _, m := range []string{"oak", "cement screed", "EPS", "Beton"} {
		materials = append(materials, map[string]any{"material": m, "conductivity": 1})
	}
	write(ToolWriteHeat, map[string]any{"materials": materials})
	g, _ = floor(map[string]any{})
	expect(t, g, "u.source", "layers", "u.estimated", true)
	_, tried := floor(try)
	if text := heatText(tried["plan"]); !strings.Contains(text, "ound") || pick(tried, "plan.measures.0") == nil {
		t.Errorf("%s", text)
	}
}

// What cannot be computed is said when a measure is written down, and a question about a floor belongs to its room.
func TestWhatAPlanCannotSayIsSaidAtOnce(t *testing.T) {
	p := pool(usual())
	files := example(t, "terraced-house")
	args := func(v any) []byte { data, _ := json.Marshal(v); return data }
	_, r := asked(t, p, files, Tool{Name: ToolWriteHeat, Language: "en", Confirmed: true, Args: args(map[string]any{"rooms": []any{map[string]any{"rooms": roomsOf(t, p, files), "heated": true}}})})
	answer, _ := asked(t, p, r.Files, Tool{Name: ToolWriteHeat, Language: "en", Args: args(map[string]any{"measures": []any{map[string]any{"kind": "roof", "objects": []string{"e-roof/street"}, "thickness": 100, "conductivity": 0.04, "rafter_share": 0.1, "rafter_conductivity": 0.13}}})})
	if text := heatText(answer["remarks"]); !strings.Contains(text, "Something lies between the rafters already") {
		t.Error(text)
	}
	room := roomsOf(t, p, files)[0]
	for place, want := range map[string]string{room + "/floor": room, room + "/ceiling": room, room: room} {
		answer, _ = asked(t, p, files, Tool{Name: ToolEntry, Language: "en", Time: "2026-12-24T12:00:00Z", Args: args(map[string]any{"text": "Is it dry?", "place": place})})
		expect(t, answer, "entry.place", want)
	}
}

func roomsOf(t *testing.T, p *Pool, files map[string][]byte) (ids []string) {
	t.Helper()
	for _, s := range floorLayersOf(t, p, files, "", "").Storeys {
		for _, r := range s.Rooms {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

func heatText(v any) string { data, _ := json.Marshal(v); return string(data) }
