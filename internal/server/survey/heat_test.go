package survey

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/storage"
)

// The largest example, with the limits of an instance on which nothing was changed. Saying which rooms are heated and how cold it
// is must not wait for the areas.
func TestHeatOfALargeHouse(t *testing.T) {
	files, _, err := Unpack(zipped(t, "", example(t, "office")), ArchiveLimits{Bytes: usual().Bytes, Files: usual().Files})
	if err != nil {
		t.Fatal(err)
	}
	limits := usual()
	limits.Timeout = 2 * time.Minute // it takes some seconds, but more on a machine that is busy; what counts here is the memory
	p := pool(limits)
	raw := func(v any) []byte { data, _ := json.Marshal(v); return data }
	_, r := asked(t, p, files, Tool{Name: ToolHeatPage, Args: raw(map[string]any{"step": "rooms"})})
	var page HeatAnswer
	if err := json.Unmarshal(r.Answer, &page); err != nil || len(page.Rooms) < 20 || len(page.Groups) != 0 {
		t.Fatalf("%v, %d rooms and %d groups", err, len(page.Rooms), len(page.Groups))
	}
	var ids []string
	for _, x := range page.Rooms {
		ids = append(ids, x.ID)
	}
	answer, r := asked(t, p, files, Tool{Name: ToolWriteHeat, Args: raw(map[string]any{"rooms": []any{map[string]any{"rooms": ids, "heated": true}}, "temperatures": map[string]any{"inside": 20}})})
	expect(t, answer, "heat.before", nil, "difference.added.0.kind", "heat")
	if len(r.Geometry) == 0 || len(r.Files["model/heat.yaml"]) == 0 || len(r.Files) != len(files)+1 {
		t.Errorf("the new version is not complete: %d files", len(r.Files))
	}
	// here the areas are needed, and they fit as well
	_, r = asked(t, p, r.Files, Tool{Name: ToolWriteHeat, Args: raw(map[string]any{"values": []any{map[string]any{"objects": []string{"wall/A/outside"}, "u": 1}}})})
	if r == nil || len(r.Files["model/heat.yaml"]) == 0 {
		t.Error("no U-value stored")
	}
}

func TestConductivityOfAMaterialThatIsNotThere(t *testing.T) {
	files := example(t, "detached-house")
	p := pool(usual())
	for material, want := range map[string]string{"brikc": "no layer has this material; recorded are ", strings.Repeat("brick", 100): "the name is too long; 200 characters are possible"} {
		args, _ := json.Marshal(map[string]any{"materials": []any{map[string]any{"material": material, "conductivity": 0.5}}})
		_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolWriteHeat, Args: args, By: "Ada", Time: "2026-12-23T10:00:00+00:00", Language: "en"}})
		if err == nil || !strings.Contains(err.Error(), want) || len(err.Error()) > 400 {
			t.Errorf("%.20s: %v", material, err)
		}
	}
}

// An AI client reads a material in the language of the person and says it that way. The recorded name is meant.
func TestMaterialByWhatPeopleCallIt(t *testing.T) {
	files := example(t, "detached-house")
	p := pool(usual())
	_, r := asked(t, p, files, Tool{Name: ToolWriteHeat, Language: "de", Args: []byte(`{"materials":[{"material":"eiche","conductivity":0.18},{"material":"EPS-Dämmung","conductivity":0.04},{"material":"cement screed","conductivity":1.4}]}`)})
	text := string(r.Files["model/heat.yaml"])
	for _, want := range []string{`"oak"`, `"EPS"`, `"cement screed"`} {
		if !strings.Contains(text, want) {
			t.Errorf("%s is not in\n%s", want, text)
		}
	}
	if strings.Contains(text, "iche") {
		t.Error(text)
	}
	layer := floorLayersOf(t, p, files, "r-living", "floor").Layers[0]
	if layer.Material != "Eiche" || layer.Recorded != "oak" {
		t.Errorf("%+v", layer)
	}
	roof := layersPageOf(t, p, example(t, "terraced-house"), LayersPageArgs{}).Layers[2]
	if roof.Recorded != "spruce" || roof.RecordedBetween != "wood fibre" || roof.Between == roof.RecordedBetween {
		t.Errorf("%+v", roof)
	}
	b, err := building.Load(t.Context(), storage.NewMemory(files), usual().building())
	if err != nil {
		t.Fatal(err)
	}
	s := &state{b: b}
	for name, want := range map[string]string{"Oak": "oak", "oak": "oak", "Eiche": "Eiche", "EICHE": "", "brikc": "brikc"} { // both are recorded: only the exact name is clear
		if got, err := s.recordedAs(name, []string{"Eiche", "oak"}); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
