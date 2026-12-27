package survey

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/storage"

	"github.com/layer87-labs/nosquare/internal/plane"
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

// Nobody may confirm a figure of half a house without knowing it. The ground floor cannot be computed here.
func TestWriteHeatNamesAStoreyThatIsMissing(t *testing.T) {
	files, _, err := Unpack(zipped(t, "", example(t, "detached-house")), ArchiveLimits{Bytes: usual().Bytes, Files: usual().Files})
	if err != nil {
		t.Fatal(err)
	}
	raw := func(v any) []byte { data, _ := json.Marshal(v); return data }
	j := &job{Limits: usual(), Input: Input{Tool: &Tool{Name: ToolWriteHeat, Language: "en", By: "Ada", Time: "2026-12-23T10:00:00+00:00"}}}
	now, err := j.open(t.Context(), files)
	if err != nil {
		t.Fatal(err)
	}
	var rooms []string
	for _, r := range now.result.Geometry.Rooms {
		rooms = append(rooms, r.ID)
	}
	write := func(object string, chosen int) (*Result, error) {
		j.Input.Tool.Args = raw(map[string]any{"rooms": []any{map[string]any{"rooms": rooms, "heated": true}}, "temperatures": map[string]any{"inside": 20, "outside": -10},
			"values": []any{map[string]any{"objects": []string{object}, "u": 1}}})
		n := 0
		return j.writeHeat(plane.Probed(t.Context(), func() {
			if n++; n == chosen+1 {
				panic("a defect")
			}
		}), now)
	}
	for chosen := 0; chosen < 5000; chosen++ {
		r, err := write("w-bath-out-1", chosen)
		if err != nil {
			continue // that wall is what is missing
		}
		var c Change
		if err := json.Unmarshal(r.Answer, &c); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(c.Heat.Lacking, "Ground floor") {
			continue
		}
		if len(c.Heat.Gaps) == 0 || len(c.Remarks) == 0 || c.Remarks[0] != c.Heat.Lacking || !strings.Contains(c.Heat.After.Text, ", without Ground floor") {
			t.Errorf("%+v, %v", c.Heat, c.Remarks)
		}
		if _, err = write("w-living-out-1", chosen); err == nil || !strings.Contains(err.Error(), "this is in the model, but it could not be computed") {
			t.Errorf("a wall that is missing: %v", err)
		}
		if _, err = write("w-none", chosen); err == nil || !strings.Contains(err.Error(), "no such part of the house") {
			t.Errorf("a wall that nobody has: %v", err)
		}
		return
	}
	t.Error("the ground floor was never missing")
}
