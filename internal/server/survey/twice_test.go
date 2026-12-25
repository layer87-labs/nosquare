package survey

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/i18n"
)

// heated says that all rooms are heated, how warm it is and how well materials insulate.
func heated(t *testing.T, p *Pool, files map[string][]byte, materials map[string]float64) map[string][]byte {
	t.Helper()
	var list []any
	for name, x := range materials {
		list = append(list, map[string]any{"material": name, "conductivity": x})
	}
	_, r := asked(t, p, files, Tool{Name: ToolHeatPage, Args: []byte(`{"step":"rooms"}`)})
	var page HeatAnswer
	if err := json.Unmarshal(r.Answer, &page); err != nil {
		t.Fatal(err)
	}
	var rooms []string
	for _, x := range page.Rooms {
		rooms = append(rooms, x.ID)
	}
	return heatWritten(t, p, files, map[string]any{"rooms": []any{map[string]any{"rooms": rooms, "heated": true}},
		"temperatures": map[string]any{"inside": 20, "outside": -10, "ground": 10}, "materials": list})
}

func heatWritten(t *testing.T, p *Pool, files map[string][]byte, args map[string]any) map[string][]byte {
	t.Helper()
	data, _ := json.Marshal(args)
	_, r := asked(t, p, files, Tool{Name: ToolWriteHeat, Language: "en", Args: data, Confirmed: true})
	return r.Files
}

func measureOf(kind string, thickness float64, objects ...string) map[string]any {
	return map[string]any{"measures": []any{map[string]any{"kind": kind, "objects": objects, "thickness": thickness, "conductivity": 0.04}}}
}

func heatNow(t *testing.T, p *Pool, files map[string][]byte, lang string) map[string]any {
	t.Helper()
	answer, _ := asked(t, p, files, Tool{Name: ToolHeat, Language: lang, Args: []byte(`{}`)})
	return answer
}

func remarksOf(answer map[string]any) string { return heatText(answer["remarks"]) }

// Threat: a hipped roof gets 100 mm of wood fibre, planned as layers and kept as a measure. Built, both are in the figure with
// the measures, and nobody notices.
func TestAPlannedRoofThatIsAMeasureToo(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, openHut(t, p), roofOf("hip", "inside", "", "eaves", 1000, "survey", "pitch", 45, "survey", "hip_pitch", 45, "survey", "overhang", 0, "survey")).Files
	rafters := RoofLayer{Function: "rafters", Material: "Fichte", Between: "Mineralwolle", Thickness: gave(180, "survey"), Width: gave(80, "survey"), Spacing: gave(700, "statement")}
	covering := RoofLayer{Function: "covering", Material: "Tonziegel", Thickness: gave(60, "assumption")}
	files = mustLayers(t, p, files, LayersArgs{Layers: []RoofLayer{rafters, covering}}).Files
	files = heated(t, p, files, map[string]float64{"Fichte": 0.13, "Mineralwolle": 0.04})
	var slopes []string
	for _, g := range heatNow(t, p, files, "en")["groups"].([]any) {
		if x := g.(map[string]any); x["kind"] == "roof" {
			slopes = append(slopes, x["id"].(string))
		}
	}
	if len(slopes) != 4 {
		t.Fatalf("slopes: %v %s", slopes, heatText(heatNow(t, p, files, "en")["groups"]))
	}
	files = heatWritten(t, p, files, measureOf("roof", 100, slopes...))
	if answer := heatNow(t, p, files, "en"); pick(answer, "plan.measures.0.counts_twice") != nil || answer["planned_not_counted"] != nil {
		t.Errorf("wool between the rafters is another work, and nothing is planned: %s", heatText(answer))
	}
	built := layersNow(t, p, files, `{}`).Layers
	fibre := RoofLayer{Function: "insulation", Material: "Holzfaser", Thickness: gave(100, "plan")}
	planned := []RoofLayer{built[0], fibre, built[1]}
	kept := mustLayers(t, p, files, LayersArgs{Layers: planned, Stays: RoofInside, Plan: PlanKeep}).Files
	for lang, want := range map[string]string{"en": "The planned layers of the roof are not counted here.", "de": "Der geplante Dachaufbau ist hier nicht eingerechnet."} {
		answer := heatNow(t, p, kept, lang)
		expect(t, answer, "planned_not_counted.0.text", want, "planned_not_counted.0.roof", "e-roof")
		if pick(answer, "plan.measures.0.counts_twice") != nil {
			t.Error("a plan is not built")
		}
	}
	for what, x := range map[string]struct {
		files map[string][]byte
		edit  string
	}{
		"the plan is done": {kept, `{"roof":"e-roof","plan":"done"}`},
		"without a plan":   {files, `{"roof":"e-roof","work":"outside","layers":` + asJSON(t, planned) + `}`},
	} {
		for lang, want := range map[string]string{
			"en": "Insulate the roof, 10 cm: this insulation counts in addition to what is built. Wood fibre, 10 cm, is built there already. That is right when more is added to it. If it is the same work, remove the measure. (write_heat, drop: measure-1)",
			"de": "Dach dämmen, 10 cm: Diese Dämmung zählt zusätzlich zu dem, was eingebaut ist. Dort ist schon eingebaut: Holzfaser, 10 cm. Kommt noch etwas dazu, stimmt das so. Ist es dieselbe Arbeit, nimm die Maßnahme weg. (write_heat, drop: measure-1)",
		} {
			answer, r := asked(t, p, x.files, Tool{Name: ToolEdit, Language: lang, Args: []byte(`{"operations":[{"op":"roof_layers","roof_layers":` + x.edit + `}]}`), Confirmed: true})
			if text := remarksOf(answer); strings.Count(text, want) != 1 {
				t.Errorf("%s, %s: %s", what, lang, text)
			}
			now := heatNow(t, p, r.Files, lang)
			if text, _ := pick(now, "plan.measures.0.counts_twice.0.text").(string); text+" (write_heat, drop: measure-1)" != want {
				t.Errorf("%s, %s: %s", what, lang, text)
			}
			if now["planned_not_counted"] != nil && what == "the plan is done" {
				t.Error("still planned")
			}
			if n, _ := pick(now, "plan.measures.0.counts_twice").([]any); len(n) != 1 {
				t.Errorf("four slopes with the same layer are one line: %v", n)
			}
			// what has been said once is not said with every other change, and nothing is removed
			same := asJSON(t, layersNow(t, p, r.Files, `{}`).Layers)
			again, _ := asked(t, p, r.Files, Tool{Name: ToolEdit, Language: lang, Args: []byte(`{"operations":[{"op":"roof_layers","roof_layers":{"roof":"e-roof","work":"none","layers":` + same + `}}]}`)})
			if again["counts_twice"] != nil {
				t.Errorf("%s: %v", what, again["counts_twice"])
			}
			if gone := heatNow(t, p, heatWritten(t, p, r.Files, map[string]any{"drop": []string{"measure-1"}}), lang); gone["plan"] != nil {
				t.Error("the measure is still there")
			}
		}
	}
}

// Walls and floors are asked about like roofs.
func TestBuiltWallsAndFloorsThatAreMeasuresToo(t *testing.T) {
	p := pool(usual())
	files := heated(t, p, example(t, "detached-house"), nil)
	outside := heatWritten(t, p, files, measureOf("outside_wall", 160, "wall/A/outside"))
	edit := `{"operations":[{"op":"set","kind":"build_up","id":"b-outer","values":{"layers":[{"id":"plaster_in","function":"plaster","material":"gypsum plaster"},{"id":"masonry","function":"structure","material":"sand-lime brick"},` +
		`{"id":"insulation","function":"insulation","material":"mineral wool"},{"id":"more","function":"insulation","material":"wood fibre"},{"id":"render","function":"plaster","material":"mineral render"}]}}],` +
		`"observations":[{"kind":"dimension","target":"b-outer/more","param":"thickness","value":160,"sigma":2,"source":"survey"}]}`
	answer, _ := asked(t, p, outside, Tool{Name: ToolEdit, Language: "en", Args: []byte(edit)})
	if text := remarksOf(answer); !strings.Contains(text, "Wood fibre, 16 cm, is built there already") || strings.Contains(text, "Mineral wool") {
		t.Errorf("wall: %s", text)
	}
	// 12 cm were built instead of the 10 that were kept: said once, right after it, and not for ever
	thicker := heatWritten(t, p, files, measureOf("outside_wall", 100, "wall/A/outside"))
	answer, r := asked(t, p, thicker, Tool{Name: ToolEdit, Language: "en", Args: []byte(strings.Replace(edit, `"value":160`, `"value":120`, 1)), Confirmed: true})
	if text := remarksOf(answer); !strings.Contains(text, "Wood fibre, 12 cm, is built there already") || strings.Contains(text, "Mineral wool") {
		t.Errorf("thicker: %s", text)
	}
	if text := heatText(heatNow(t, p, r.Files, "en")); strings.Contains(text, "counts_twice") || !strings.Contains(text, `"measure-1"`) {
		t.Errorf("a line for ever: %s", text)
	}
	floor := heatWritten(t, p, files, measureOf("floor_on_top", 60, "r-living/floor"))
	layers := floorLayersOf(t, p, floor, "r-living", "floor").Layers
	layers = append([]RoofLayer{{Function: "finish", Material: "cork"}, {Function: "insulation", Material: "Cellulose", Thickness: gave(60, "survey")}}, layers...)
	args, _ := json.Marshal(FloorLayersArgs{Room: "r-living", Part: "floor", Layers: layers})
	answer, _ = asked(t, p, floor, Tool{Name: ToolEdit, Language: "de", Args: []byte(`{"operations":[{"op":"floor_layers","floor_layers":` + string(args) + `}]}`)})
	if text := remarksOf(answer); !strings.Contains(text, "Dort ist schon eingebaut: Zellulose, 6 cm.") || strings.Contains(text, "EPS") {
		t.Errorf("floor: %s", text)
	}
}

// Threat: false alarms. The houses that come with the program have insulated walls, floors and roofs. Trying or keeping a
// measure for them, or changing something else afterwards, asks nothing.
func TestInsulationThatWasThereBefore(t *testing.T) {
	limits := usual()
	limits.Timeout = 2 * time.Minute // the office takes some seconds, and more on a machine that is busy
	p := pool(limits)
	for _, name := range []string{"detached-house", "terraced-house", "office"} {
		files, _, err := Unpack(zipped(t, "", example(t, name)), ArchiveLimits{Bytes: usual().Bytes, Files: usual().Files})
		if err != nil {
			t.Fatal(err)
		}
		files = heated(t, p, files, nil)
		var walls []string
		for _, g := range heatNow(t, p, files, "en")["groups"].([]any) {
			if x := g.(map[string]any); x["kind"] == "wall" || x["kind"] == "roof" {
				walls = append(walls, x["id"].(string))
			}
		}
		var measures []any
		for _, kind := range []string{"outside_wall", "inside_wall", "roof"} {
			measures = append(measures, measureOf(kind, 100, walls...)["measures"].([]any)[0])
		}
		data, _ := json.Marshal(map[string]any{"try": measures})
		tried, _ := asked(t, p, files, Tool{Name: ToolHeat, Language: "en", Args: data})
		data, _ = json.Marshal(map[string]any{"measures": measures})
		wrote, r := asked(t, p, files, Tool{Name: ToolWriteHeat, Language: "en", Args: data, Confirmed: true})
		changed, _ := asked(t, p, r.Files, Tool{Name: ToolEdit, Language: "en", Args: []byte(`{"operations":[{"op":"set","kind":"building","values":{"name":"Another name"}}]}`)})
		for what, answer := range map[string]map[string]any{"looked at": heatNow(t, p, r.Files, "en"), "tried": tried, "kept": wrote, "another change": changed} {
			if text := heatText(answer); strings.Contains(text, "counts_twice") || strings.Contains(text, "in addition to what is built") {
				t.Errorf("%s, %s: a false alarm", name, what)
			}
		}
	}
	if i18n.T("de", "Planned layers of floors and ceilings are not counted here.") == "Planned layers of floors and ceilings are not counted here." {
		t.Error("no German")
	}
	answer := heatNow(t, p, heated(t, p, example(t, "terraced-house"), nil), "en")
	expect(t, answer, "planned_not_counted.0.text", "Planned layers of floors and ceilings are not counted here.", "planned_not_counted.0.part", "ceiling")
}
