package survey

import (
	"bytes"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
)

func layersPageOf(t *testing.T, p *Pool, files map[string][]byte, args LayersPageArgs) *LayersPage {
	t.Helper()
	raw, _ := json.Marshal(args)
	_, r := asked(t, p, files, Tool{Name: ToolLayersPage, Language: "de", Args: raw})
	var page LayersPage
	if err := json.Unmarshal(r.Answer, &page); err != nil {
		t.Fatal(err)
	}
	return &page
}

func layersBy(t *testing.T, p *Pool, files map[string][]byte, args LayersArgs) (*Result, error) {
	t.Helper()
	args.Roof = "e-roof"
	raw, _ := json.Marshal(args)
	return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolLayersForm, Language: "en", Args: raw, Time: "2026-12-24T12:00:00Z", Confirmed: true, Via: "browser"}})
}

func mustLayers(t *testing.T, p *Pool, files map[string][]byte, args LayersArgs) *Result {
	t.Helper()
	r, err := layersBy(t, p, files, args)
	if err != nil {
		t.Fatalf("%+v: %v", args, err)
	}
	return r
}

func gave(value float64, source string) *RoofValue { return &RoofValue{value, source} }

// rafterRoof is 240 mm thick: rafters of 180 and a covering of 60 mm.
func rafterRoof() []RoofLayer {
	return []RoofLayer{
		{Function: "rafters", Material: "Fichte", Thickness: gave(180, "survey"), Width: gave(80, "survey"), Spacing: gave(700, "statement")},
		{Function: "covering", Material: "Tonziegel", Thickness: gave(60, "assumption")},
	}
}

// ridgeOf are the highest places of the inside and of the covering.
func ridgeOf(t *testing.T, r *Result) (inside, outside float64) {
	t.Helper()
	for _, plane := range theRoof(t, r).Planes {
		for i := range plane.Ring {
			inside, outside = max(inside, plane.Underside[i][2]), max(outside, plane.Ring[i][2])
		}
	}
	return inside, outside
}

func TestLayersByHand(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1500, "survey", "ridge", 5500, "survey")).Files
	if page := layersPageOf(t, p, files, LayersPageArgs{}); page.Roof != "e-roof" || len(page.Layers) != 0 || page.Thick.Known || page.Total != nil || page.Effect != nil {
		t.Fatalf("a roof of which nobody knows the layers: %+v", page)
	}
	inside, _ := ridgeOf(t, derivedFrom(t, p, files))
	draft := LayersArgs{Layers: rafterRoof()}
	r := mustLayers(t, p, files, draft)
	if now, _ := ridgeOf(t, r); now != inside {
		t.Errorf("saying what is there has moved the roof from %g to %g", inside, now)
	}
	page := layersPageOf(t, p, r.Files, LayersPageArgs{})
	if page.Thick != (LayersThick{Low: 240, High: 240, Known: true, Basis: "assumed"}) {
		t.Errorf("%+v", page.Thick)
	}
	raw, _ := json.Marshal(page.Layers)
	if want := `[{"id":"rafters","function":"rafters","material":"Fichte","thickness":{"value":180,"source":"survey"},"width":{"value":80,"source":"survey"},"spacing":{"value":700,"source":"statement"}},` +
		`{"id":"covering","function":"covering","material":"Tonziegel","thickness":{"value":60,"source":"assumption"}}]`; string(raw) != want {
		t.Errorf("%s", raw)
	}
	if text := string(r.Files["model/building.yaml"]); !strings.Contains(text, `material: "spruce"`) || !strings.Contains(text, `material: "clay tiles"`) {
		t.Errorf("a registered material is kept under its name: %s", text)
	}

	// Threat: saving what is there makes new measurements out of old ones.
	rows := func(files map[string][]byte) (n int) {
		for path, data := range files {
			if strings.HasPrefix(path, "observations/") {
				n += bytes.Count(data, []byte("\n"))
			}
		}
		return n
	}
	again := mustLayers(t, p, r.Files, LayersArgs{Layers: page.Layers})
	if !maps.EqualFunc(again.Files, r.Files, bytes.Equal) {
		t.Error("saving again without a change has changed the files")
	}

	long := "\"Slate,\u200b  " + strings.Repeat("old ", 50) + `"`
	odd := replaced(t, r.Files, "model/building.yaml", `"clay tiles"`, long) // from the files; nobody has touched it
	if again = mustLayers(t, p, odd, LayersArgs{Layers: draftOf(t, p, odd)}); !bytes.Contains(again.Files["model/building.yaml"], []byte(long)) {
		t.Errorf("a material was changed that nobody has touched: %s", again.Files["model/building.yaml"])
	}

	// One value corrected, one no longer known.
	changed := slices.Clone(page.Layers)
	changed[0].Thickness, changed[0].Spacing = gave(200, "survey"), nil
	next := mustLayers(t, p, r.Files, LayersArgs{Layers: changed})
	if got := rows(next.Files) - rows(r.Files); got != 2 {
		t.Errorf("%d new rows, not 2", got)
	}
	if page = layersPageOf(t, p, next.Files, LayersPageArgs{}); page.Thick.Low != 260 || page.Layers[0].Spacing != nil || page.Layers[0].Width == nil {
		t.Errorf("%+v", page)
	}

	// A thickness that nobody knows stays unknown, and so does the whole.
	changed[1].Thickness = nil
	next = mustLayers(t, p, next.Files, LayersArgs{Layers: changed})
	if page = layersPageOf(t, p, next.Files, LayersPageArgs{}); page.Thick.Known || page.Layers[1].Thickness != nil {
		t.Errorf("%+v", page)
	}

	// Without the rafters nothing speaks of them any more, and without layers the roof has none.
	next = mustLayers(t, p, r.Files, LayersArgs{Layers: draftOf(t, p, r.Files)[1:]})
	if data := next.Files["observations/roof.jsonl"]; bytes.Contains(data, []byte("/rafters")) {
		t.Errorf("%s", data)
	}
	if next = mustLayers(t, p, next.Files, LayersArgs{Layers: []RoofLayer{}}); bytes.Contains(next.Files["model/building.yaml"], []byte("build_up")) || bytes.Contains(next.Files[roofFile], []byte("build_up")) {
		t.Errorf("%s", next.Files["model/building.yaml"])
	}
}

func draftOf(t *testing.T, p *Pool, files map[string][]byte) []RoofLayer {
	t.Helper()
	return layersPageOf(t, p, files, LayersPageArgs{}).Layers
}

// Insulation below the rafters takes height from the room and nothing from the covering, one above them the other way
// round, however the roof was measured. What the page says before is what the model says after.
func TestLayersAddedByWork(t *testing.T) {
	p := pool(usual())
	below := []RoofLayer{{Function: "boards", Material: "Gipskartonplatte", Thickness: gave(12.5, "assumption")}, {Function: "insulation", Material: "Holzfaser", Thickness: gave(60, "assumption")}}
	above := []RoofLayer{{Function: "sarking", Material: "Holzfaserplatte", Thickness: gave(60, "assumption")}}
	for _, heights := range []string{"inside", "outside"} {
		made := mustRoof(t, p, openHut(t, p), roofOf("gable", heights, "A", "eaves", 1500, "survey", "ridge", 4800, "survey", "thickness", 240, "survey"))
		old := mustLayers(t, p, made.Files, LayersArgs{Layers: []RoofLayer{
			{Function: "rafters", Material: "Fichte", Thickness: gave(180, "survey")}, {Function: "covering", Thickness: gave(60, "survey")},
		}, Total: gave(240, "survey")})
		oldIn, oldOut := ridgeOf(t, old)
		room := roomOf(t, old, "r-room").ClearHeight
		run := map[string]float64{"inside": 4000, "outside": 4300}[heights] // from the wall to the ridge
		steep := math.Hypot(1, 3300/run)
		for _, x := range []struct {
			stays   string
			layers  func(l []RoofLayer) []RoofLayer
			in, out float64
		}{
			{RoofOutside, func(l []RoofLayer) []RoofLayer { return slices.Concat(below, l) }, -72.5 * steep, 0},
			{RoofInside, func(l []RoofLayer) []RoofLayer { return slices.Concat(l[:1], above, l[1:]) }, 0, 60 * steep},
		} {
			draft := LayersArgs{Roof: "e-roof", Layers: x.layers(draftOf(t, p, old.Files)), Total: gave(240, "survey"), Stays: x.stays}
			effect := layersPageOf(t, p, old.Files, LayersPageArgs{Draft: &draft}).Effect
			if effect.Withdrawn == nil || *effect.Withdrawn != *gave(240, "survey") {
				t.Errorf("%s %s: the thickness from before the work still counts: %+v", heights, x.stays, effect.Withdrawn)
			}
			if effect.Inside == nil || effect.Outside == nil || !(math.Abs(*effect.Inside-x.in) < 1) || !(math.Abs(*effect.Outside-x.out) < 1) {
				t.Errorf("%s %s: %s", heights, x.stays, must(effect))
				continue
			}
			r := mustLayers(t, p, old.Files, draft)
			in, out := ridgeOf(t, r)
			if !(math.Abs(in-oldIn-x.in) < 1) || !(math.Abs(out-oldOut-x.out) < 1) {
				t.Errorf("%s %s: inside %g → %g, outside %g → %g", heights, x.stays, oldIn, in, oldOut, out)
			}
			after := roomOf(t, r, "r-room").ClearHeight
			if got := after.Max != room.Max || after.Min != room.Min; got != (x.stays == RoofOutside) {
				t.Errorf("%s %s: the room was %g to %g, and is %g to %g", heights, x.stays, room.Min, room.Max, after.Min, after.Max)
			} else if !got && len(effect.Rooms) != 0 || got && (len(effect.Rooms) != 1 || !(math.Abs(effect.Rooms[0].After[1]-after.Max) < 2) || !(math.Abs(effect.Rooms[0].After[0]-after.Min) < 2) || effect.Rooms[0].Before != [2]float64{room.Min, room.Max}) {
				t.Errorf("%s %s: %s, but the model says %g to %g → %g to %g", heights, x.stays, must(effect), room.Min, room.Max, after.Min, after.Max)
			}
			// the form for the roof still fits: its heights have moved along
			if roof := roofPageOf(t, p, r.Files, `{}`).Roof; !roof.Simple || roof.Moved {
				t.Errorf("%s %s: the roof no longer fits its form: %s", heights, x.stays, must(roof))
			}
		}
	}
}

// openHut is the hut with a ceiling that follows the slope.
func openHut(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	return replaced(t, hut(t, p), "model/storeys/ground.yaml", `ceiling: {surface: "level"}`, `ceiling: {surface: "roof"}`)
}

func must(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// What the form cannot do it says, and changes nothing.
func TestLayersThatTheFormRefuses(t *testing.T) {
	p := pool(usual())
	roof := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1500, "survey", "ridge", 5500, "survey")).Files
	full := mustLayers(t, p, roof, LayersArgs{Layers: rafterRoof()}).Files
	layer := func(l RoofLayer) []RoofLayer { return []RoofLayer{l} }
	shared := replaced(t, full, roofFile, "elements:\n", "elements:\n  - {id: \"e-shed\", type: \"core:roof\", build_up: \"b-roof\", planes: [{id: \"1\", points: [\"p-roof-1\", \"p-roof-2\", \"p-roof-3\", \"p-roof-4\"]}]}\n")
	for name, x := range map[string]struct {
		files map[string][]byte
		args  LayersArgs
		says  string
	}{
		"no kind":           {roof, LayersArgs{Layers: layer(RoofLayer{Material: "x"})}, "what it is"},
		"another kind":      {roof, LayersArgs{Layers: layer(RoofLayer{Function: "screed"})}, "what it is"},
		"too thick":         {roof, LayersArgs{Layers: layer(RoofLayer{Function: "air", Thickness: gave(1001, "plan")})}, "mm thick"},
		"no source":         {roof, LayersArgs{Layers: layer(RoofLayer{Function: "air", Thickness: gave(20, "")})}, "say for every measure"},
		"not a layer":       {full, LayersArgs{Layers: layer(RoofLayer{ID: "tiles", Function: "covering"})}, "in the meantime"},
		"twice":             {full, LayersArgs{Layers: []RoofLayer{{ID: "covering", Function: "covering"}, {ID: "covering", Function: "covering"}}}, "twice"},
		"too many":          {roof, LayersArgs{Layers: slices.Repeat(layer(RoofLayer{Function: "air"}), 31)}, "at most 30"},
		"unknown before":    {roof, LayersArgs{Layers: rafterRoof(), Stays: RoofOutside}, "not known before and after"},
		"unknown side":      {roof, LayersArgs{Layers: rafterRoof(), Stays: "top"}, "inside or the outside"},
		"shared with other": {shared, LayersArgs{Layers: rafterRoof()}, "same layers"},
	} {
		if _, err := layersBy(t, p, x.files, x.args); err == nil || !strings.Contains(err.Error(), x.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if page := layersPageOf(t, p, shared, LayersPageArgs{Roof: "e-roof"}); !page.Shared || len(page.Roofs) != 2 {
		t.Error("the page does not say that something else has the same layers")
	}
}

// A ceiling that somebody has measured is the one from before the work. What it will be is computed and said to be so.
func TestLayersBelowAMeasuredCeiling(t *testing.T) {
	p := pool(usual())
	files := cornerHeights(hut(t, p), 5, 1500, 1500, 1500, 1500)
	files = mustRoof(t, p, files, roofOf("gable", "inside", "A", "eaves", 1500, "survey", "ridge", 5500, "survey")).Files
	old := mustLayers(t, p, files, LayersArgs{Layers: rafterRoof()})
	draft := LayersArgs{Roof: "e-roof", Stays: RoofOutside, Layers: slices.Concat([]RoofLayer{{Function: "insulation", Thickness: gave(100, "assumption")}}, draftOf(t, p, old.Files))}
	effect := layersPageOf(t, p, old.Files, LayersPageArgs{Draft: &draft}).Effect
	if len(effect.Rooms) != 1 || !effect.Rooms[0].Measured || effect.Rooms[0].Before != [2]float64{1500, 2500} || effect.Rooms[0].After != [2]float64{1358.6, 2500} {
		t.Errorf("%s", must(effect))
	}
	draft.Stays = ""
	if effect = layersPageOf(t, p, old.Files, LayersPageArgs{Draft: &draft}).Effect; len(effect.Rooms) != 0 {
		t.Errorf("a description has moved a measured ceiling: %s", must(effect))
	}
	draft.Stays = RoofOutside
	// The measurements stay until somebody measures again, and the page of the roof says that both cannot be true.
	r := mustLayers(t, p, old.Files, draft)
	if roof := roofPageOf(t, p, r.Files, `{}`).Roof; !slices.Equal(roof.Against, []string{"Room"}) {
		t.Errorf("%s", must(roof))
	}
	if !bytes.Equal(r.Files["observations/measured.jsonl"], old.Files["observations/measured.jsonl"]) {
		t.Error("measurements are gone")
	}
}
