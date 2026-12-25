package survey

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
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
