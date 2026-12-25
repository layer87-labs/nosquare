package survey

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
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
	args.Roof = cmp.Or(args.Roof, "e-roof")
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
	if want := `[{"id":"rafters","function":"rafters","material":"Fichte","thickness":{"value":180,"source":"survey"},"width":{"value":80,"source":"survey"},"spacing":{"value":700,"source":"statement"},"recorded_material":"spruce"},` +
		`{"id":"covering","function":"covering","material":"Tonziegel","thickness":{"value":60,"source":"assumption"},"recorded_material":"clay tiles"}]`; string(raw) != want {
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
		// Only described better: from inside the slope stays, from outside it lies lower than the model had it.
		draft := LayersArgs{Roof: "e-roof", Layers: draftOf(t, p, old.Files)}
		draft.Layers[0].Thickness = gave(220, "survey")
		rooms, now := layersPageOf(t, p, old.Files, LayersPageArgs{Draft: &draft}).Effect.Rooms, roomOf(t, mustLayers(t, p, old.Files, draft), "r-room").ClearHeight
		if heights == "inside" && len(rooms) != 0 || heights == "outside" && (len(rooms) != 1 || rooms[0].Fixed || rooms[0].After != [2]float64{now.Min, now.Max} || !(now.Min < room.Min-40)) {
			t.Errorf("%s: %s, but the model says %g to %g", heights, must(rooms), now.Min, now.Max)
		}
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
	if len(effect.Rooms) != 1 || !effect.Rooms[0].Fixed || effect.Rooms[0].Before != [2]float64{1500, 2500} || effect.Rooms[0].After != [2]float64{1358.6, 2500} {
		t.Errorf("%s", must(effect))
	}
	// The measurements stay until somebody measures again, and the page of the roof says that both cannot be true.
	r := mustLayers(t, p, old.Files, draft)
	if roof := roofPageOf(t, p, r.Files, `{}`).Roof; !slices.Equal(roof.Against, []string{"Room"}) {
		t.Errorf("%s", must(roof))
	}
	if !bytes.Equal(r.Files["observations/measured.jsonl"], old.Files["observations/measured.jsonl"]) {
		t.Error("measurements are gone")
	}
}

// The page names a room when its ceiling moves, and says of which the model will not follow.
func TestLayersMoveTheCeilingsOfTheExamples(t *testing.T) {
	p := pool(usual())
	inside := RoofLayer{Function: "insulation", Thickness: gave(60, "assumption")}
	heights := func(r *Result) map[string][2]float64 {
		m := map[string][2]float64{}
		for _, x := range derived(t, r).Rooms {
			m[roomCalled(x, "de")] = [2]float64{x.ClearHeight.Min, x.ClearHeight.Max}
		}
		return m
	}
	for name, first := range map[string]*LayersArgs{
		"terraced-house": nil,
		"detached-house": {Layers: []RoofLayer{{Function: "rafters", Thickness: gave(200, "survey")}, {Function: "covering", Thickness: gave(100, "plan")}}, Total: gave(300, "plan")},
	} {
		files := example(t, name)
		if first != nil {
			files = mustLayers(t, p, files, *first).Files
		}
		before := heights(derivedFrom(t, p, files))
		page := layersPageOf(t, p, files, LayersPageArgs{})
		draft := LayersArgs{Roof: page.Roof, Layers: slices.Concat([]RoofLayer{inside}, page.Layers), Total: page.Total, Stays: RoofInside}
		if effect := layersPageOf(t, p, files, LayersPageArgs{Draft: &draft}).Effect; len(effect.Rooms) != 0 || effect.Inside == nil || math.Abs(*effect.Inside) >= 0.5 {
			t.Errorf("%s: work outside moves a ceiling: %s", name, must(effect))
		}
		draft.Stays = RoofOutside
		effect := layersPageOf(t, p, files, LayersPageArgs{Draft: &draft}).Effect
		after := heights(mustLayers(t, p, files, draft))
		if len(effect.Rooms) == 0 || effect.Inside == nil {
			t.Fatalf("%s: %s", name, must(effect))
		}
		apart := func(a, b [2]float64) float64 { return max(math.Abs(a[0]-b[0]), math.Abs(a[1]-b[1])) }
		for _, x := range effect.Rooms {
			if apart(x.Before, before[x.Name]) > 1 {
				t.Errorf("%s: %s, but the room is %g high", name, must(x), before[x.Name])
			}
			if x.After[0] > x.Before[0]+1 || x.After[1] > x.Before[1]+1 || x.After[0] < x.Before[0]+*effect.Inside-1 || x.After[1] < x.Before[1]+*effect.Inside-1 {
				t.Errorf("%s: %s, but the slope comes down by %g", name, must(x), *effect.Inside)
			}
			if x.Fixed != (apart(x.After, after[x.Name]) > 5) {
				t.Errorf("%s: %s, but the model says %g", name, must(x), after[x.Name])
			}
		}
		if name == "detached-house" && slices.ContainsFunc(effect.Rooms, func(x LayersRoom) bool { return !x.Fixed }) {
			t.Errorf("heights from a plan stay as well: %s", must(effect))
		}
		draft.Layers = slices.Concat(slices.Repeat([]RoofLayer{{Function: "insulation", Thickness: gave(1000, "assumption")}}, 5), page.Layers)
		if _, err := layersBy(t, p, files, draft); err == nil || !strings.Contains(err.Error(), "no height") {
			t.Errorf("%s: 5 m of insulation: %v", name, err)
		}
	}
}

// A draft may name air in either language, whatever the language of the page.
func TestLayersKnowAirByAllItsNames(t *testing.T) {
	p := pool(usual())
	for _, language := range []string{"de", "en"} {
		_, r := asked(t, p, example(t, "detached-house"), Tool{Name: ToolLayersPage, Language: language, Args: []byte("{}")})
		var page LayersPage
		if err := json.Unmarshal(r.Answer, &page); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"air", "Air", "Luft"} {
			if !slices.Contains(page.Airs, name) {
				t.Errorf("%s: %q is missing in %q", language, name, page.Airs)
			}
		}
	}
}

// An AI client enters layers in the way of the form, and has to say what the form asks.
func TestLayersByAnAI(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1500, "survey", "ridge", 5500, "survey")).Files
	edit := func(files map[string][]byte, layers any, more ...any) (*Result, error) {
		op := map[string]any{"roof": "e-roof", "work": "none", "layers": layers}
		for i := 0; i < len(more); i += 2 {
			if op[more[i].(string)] = more[i+1]; more[i+1] == nil {
				delete(op, more[i].(string))
			}
		}
		raw, _ := json.Marshal(map[string]any{"operations": []any{map[string]any{"op": "roof_layers", "roof_layers": op}}})
		return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", Args: raw, Time: "2026-12-24T12:00:00Z", Confirmed: true, Via: "ai"}})
	}
	read := func(files map[string][]byte) map[string]any {
		answer, _ := asked(t, p, files, Tool{Name: ToolRead, Language: "en", Args: []byte(`{"part":"roof_layers","id":"e-roof"}`)})
		return answer
	}
	r, err := edit(files, rafterRoof())
	if err != nil {
		t.Fatal(err)
	}
	if same := mustLayers(t, p, files, LayersArgs{Layers: rafterRoof()}); !maps.EqualFunc(same.Files, r.Files, bytes.Equal) {
		t.Error("the form writes something else")
	}
	answer := read(r.Files)
	expect(t, answer, "roof", "e-roof", "layers.0.id", "rafters", "layers.0.material", "Spruce", "layers.1.thickness.source", "assumption", "thick.low", 240, "order", "from inside to outside")
	if text := must(answer); strings.Contains(text, `"airs"`) || strings.Contains(text, `"between"`) || !strings.Contains(text, "professional") {
		t.Errorf("%s", text)
	}

	// Insulation below the rafters: the same as "Work inside" in the form.
	draft := draftOf(t, p, r.Files)
	inside := append([]RoofLayer{{Function: "insulation", Thickness: gave(60, "assumption")}}, draft...)
	work, err := edit(r.Files, inside, "work", "inside")
	if err != nil {
		t.Fatal(err)
	}
	if same := mustLayers(t, p, r.Files, LayersArgs{Layers: inside, Stays: RoofOutside}); !maps.EqualFunc(same.Files, work.Files, bytes.Equal) {
		t.Error("the form writes something else for the work")
	}
	var said map[string]any
	if err := json.Unmarshal(work.Answer, &said); err != nil {
		t.Fatal(err)
	}
	expect(t, said, "roof_layers.before.low", 240, "roof_layers.after.low", 300, "roof_layers.outside", 0)

	// Threat: something is lost by mistake and nobody notices.
	less := slices.Clone(draft[:1])
	less[0].Width = nil
	if r, err := edit(r.Files, less); err != nil || !strings.Contains(string(r.Answer), "the layer covering is removed") || !strings.Contains(string(r.Answer), "the width of rafters, 80 mm, is no longer given") {
		t.Errorf("%v %s", err, r.Answer)
	}
	unknown := slices.Clone(draft)
	unknown[1].Thickness = nil
	if r, err := edit(r.Files, unknown); err != nil || !strings.Contains(string(r.Answer), "a layer without a thickness is not known") {
		t.Errorf("%v %s", err, r.Answer)
	}

	// Threat: something is assumed without a word.
	for what, x := range map[string]struct {
		layers any
		more   []any
		want   string
	}{
		"no work":     {draft, []any{"work", nil}, "ask the person"},
		"other work":  {draft, []any{"work", "both"}, "ask the person"},
		"no layers":   {nil, []any{"layers", nil}, "give all layers"},
		"no source":   {[]RoofLayer{{Function: "covering", Thickness: &RoofValue{Value: 60}}}, nil, "measured, told, read off"},
		"no kind":     {[]RoofLayer{{Material: "Slate"}}, nil, "what it is"},
		"no roof":     {draft, []any{"roof", "e-other"}, "there is no roof"},
		"other layer": {[]RoofLayer{{ID: "x", Function: "covering"}}, nil, "changed in the meantime"},
	} {
		if _, err := edit(r.Files, x.layers, x.more...); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, raw := range []string{`{"operations":[{"op":"roof_layers"}]}`,
		`{"operations":[{"op":"remove","kind":"element","id":"e-roof"},{"op":"roof_layers","roof_layers":{"roof":"e-roof","work":"none","layers":[]}}]}`} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: r.Files, Tool: &Tool{Name: ToolEdit, Language: "en", Args: []byte(raw)}}); err == nil {
			t.Errorf("taken: %s", raw)
		}
	}
}

// One side of a roof is built differently, for example a dormer. The rest of the roof stays as it was.
func TestLayersOfOneSide(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1500, "survey", "ridge", 5500, "survey")).Files
	files = mustLayers(t, p, files, LayersArgs{Layers: rafterRoof()}).Files
	whole := layersPageOf(t, p, files, LayersPageArgs{})
	if len(whole.Sides) != 2 || whole.Side != "" || whole.Others || whole.Sides[0].Own || whole.Sides[1].Own {
		t.Fatalf("%+v", whole)
	}
	side := whole.Sides[1].ID
	page := layersPageOf(t, p, files, LayersPageArgs{Side: side})
	if !page.Like || page.Side != side || must(page.Layers) != must(whole.Layers) {
		t.Fatalf("a side starts with the layers of the roof: %+v", page)
	}

	draft := append([]RoofLayer{{Function: "insulation", Material: "Hanf", Thickness: gave(40, "assumption")}}, page.Layers...)
	if tried := layersPageOf(t, p, files, LayersPageArgs{Draft: &LayersArgs{Roof: "e-roof", Side: side, Layers: draft}}); tried.Effect.Before.Low != 240 || tried.Effect.After.Low != 280 {
		t.Errorf("%+v", tried.Effect)
	}
	own := mustLayers(t, p, files, LayersArgs{Side: side, Layers: draft})
	for _, x := range theRoof(t, own).Planes {
		if want := map[bool]float64{true: 280, false: 240}[x.ID == side]; x.Thickness.Value == nil || *x.Thickness.Value != want {
			t.Errorf("%s is %v thick, not %g", x.ID, x.Thickness.Value, want)
		}
	}
	page = layersPageOf(t, p, own.Files, LayersPageArgs{Side: side})
	if page.Like || len(page.Layers) != 3 || page.Layers[1].Material != "Fichte" || *page.Layers[1].Thickness != *gave(180, "survey") || *page.Layers[1].Spacing != *gave(700, "statement") || must(page.Base) != must(whole.Layers) {
		t.Errorf("the side has not kept what was known: %s", must(page))
	}
	if rest := layersPageOf(t, p, own.Files, LayersPageArgs{}); must(rest.Layers) != must(whole.Layers) || !rest.Others || rest.Thick.High != 240 {
		t.Errorf("the rest of the roof has changed: %s", must(rest))
	}

	// Threat: a change of the side touches the roof, or one of the roof the side.
	again := mustLayers(t, p, own.Files, LayersArgs{Side: side, Layers: page.Layers})
	if !maps.EqualFunc(again.Files, own.Files, bytes.Equal) {
		t.Error("saving again without a change has changed the files")
	}
	roof := slices.Clone(whole.Layers)
	roof[0].Thickness = gave(200, "survey")
	if next := layersPageOf(t, p, mustLayers(t, p, own.Files, LayersArgs{Layers: roof}).Files, LayersPageArgs{Side: side}); must(next.Layers) != must(page.Layers) {
		t.Errorf("%s", must(next.Layers))
	}

	// Without layers it is like the roof again, and nothing speaks of its own any more.
	back := mustLayers(t, p, own.Files, LayersArgs{Side: side, Layers: []RoofLayer{}})
	if got := layersPageOf(t, p, back.Files, LayersPageArgs{Side: side}); !got.Like || must(got.Layers) != must(whole.Layers) || got.Thick.High != 240 {
		t.Errorf("%s", must(got))
	}
	if !bytes.Equal(back.Files["model/building.yaml"], files["model/building.yaml"]) || bytes.Contains(back.Files["observations/roof.jsonl"], []byte("b-roof-")) {
		t.Errorf("something of the side is left: %s", back.Files["model/building.yaml"])
	}

	// The heights inside are those of the whole roof: work outside keeps them, work inside on one side would move them.
	if r := mustLayers(t, p, files, LayersArgs{Side: side, Layers: append(slices.Clone(whole.Layers), RoofLayer{Function: "sarking", Thickness: gave(60, "plan")}), Stays: RoofInside}); r == nil {
		t.Error("work outside")
	}
	for what, x := range map[string]struct {
		args LayersArgs
		want string
	}{
		"work inside":  {LayersArgs{Side: side, Layers: draft, Stays: RoofOutside}, "for the whole roof"},
		"no such side": {LayersArgs{Side: "elsewhere", Layers: draft}, "no side"},
		"nothing own":  {LayersArgs{Side: side, Layers: []RoofLayer{}}, "no layers of its own"},
	} {
		if _, err := layersBy(t, p, files, x.args); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// Threat: work on one side moves a corner at the ridge a little, and the other side tilts without a word.
func TestWorkOnOneSideLeavesTheOthersAlone(t *testing.T) {
	p := pool(usual())
	for _, x := range []struct{ example, roof, side string }{{"terraced-house", "e-roof", "yard"}, {"detached-house", "e-roof", "south"}, {"hip", "e-roof", "west"}} {
		var files map[string][]byte
		if x.example == "hip" {
			files = hipRoof(t, p)
		} else {
			files = example(t, x.example)
		}
		start := []RoofLayer{{Function: "rafters", Thickness: gave(180, "survey")}, {Function: "covering", Thickness: gave(60, "survey")}}
		if x.example != "terraced-house" { // the only one whose roof has layers already
			if page := layersPageOf(t, p, files, LayersPageArgs{Roof: x.roof, Side: x.side}); page.Layered {
				t.Errorf("%s: the roof has no layers", x.example)
			}
			files = mustLayers(t, p, files, LayersArgs{Roof: x.roof, Layers: start}).Files
		}
		if page := layersPageOf(t, p, files, LayersPageArgs{Roof: x.roof, Side: x.side}); !page.Layered {
			t.Errorf("%s: the roof has layers", x.example)
		}
		r := mustLayers(t, p, files, LayersArgs{Roof: x.roof, Side: x.side, Layers: start}) // what it is made of moves nothing
		page := layersPageOf(t, p, r.Files, LayersPageArgs{Roof: x.roof, Side: x.side})
		more := append(slices.Clone(page.Layers), RoofLayer{Function: "sarking", Thickness: gave(3, "survey")}) // as little as a few mm
		if _, err := layersBy(t, p, r.Files, LayersArgs{Roof: x.roof, Side: x.side, Layers: more, Stays: RoofInside}); err == nil || !strings.Contains(err.Error(), "enter the work for the whole roof") {
			t.Errorf("%s: %v", x.example, err)
		}
		before := theRoof(t, r)
		done := theRoof(t, mustLayers(t, p, r.Files, LayersArgs{Roof: x.roof, Side: x.side, Layers: more, Stays: RoofOutside})) // the covering was measured and stays
		for i := range before.Planes {
			if must(before.Planes[i].Ring) != must(done.Planes[i].Ring) || before.Planes[i].ID != x.side && must(before.Planes[i].Underside) != must(done.Planes[i].Underside) {
				t.Errorf("%s: %s has moved", x.example, before.Planes[i].ID)
			}
		}
	}
	// A dormer has corners of its own and may move.
	files := mustLayers(t, p, hipRoof(t, p), LayersArgs{Layers: rafterRoof()}).Files
	files = mustLayers(t, p, files, LayersArgs{Side: "dormer", Layers: []RoofLayer{{Function: "boards", Thickness: gave(200, "survey")}}}).Files
	page := layersPageOf(t, p, files, LayersPageArgs{Side: "dormer"})
	args := LayersArgs{Roof: "e-roof", Side: "dormer", Stays: RoofInside, Layers: append(page.Layers, RoofLayer{Function: "covering", Thickness: gave(20, "survey")})}
	if tried := layersPageOf(t, p, files, LayersPageArgs{Draft: &args}); tried.Effect.Outside == nil || *tried.Effect.Outside != 20 || tried.Effect.Inside == nil || *tried.Effect.Inside != 0 {
		t.Errorf("%s", must(tried.Effect))
	}
	before, after := theRoof(t, derivedFrom(t, p, files)), theRoof(t, mustLayers(t, p, files, args))
	for i := range before.Planes {
		if same := must(before.Planes[i].Ring) == must(after.Planes[i].Ring); same == (before.Planes[i].ID == "dormer") {
			t.Errorf("%s: moved is %t", before.Planes[i].ID, !same)
		}
	}
}

// hipRoof is a hut with four sides that meet at the ridge, and a flat dormer that touches none of their corners. The
// heights are those of the covering.
func hipRoof(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	files := hut(t, p)
	corners := [][3]int{{0, 0, 3000}, {10000, 0, 3000}, {10000, 8000, 3000}, {0, 8000, 3000}, {4000, 4000, 7000}, {6000, 4000, 7000},
		{4000, 1000, 6000}, {6000, 1000, 6000}, {6000, 2900, 6000}, {4000, 2900, 6000}}
	var points, rows strings.Builder
	for i, c := range corners {
		fmt.Fprintf(&points, "  - {id: \"p-hip-%d\", kind: \"roof\"}\n", i+1)
		fmt.Fprintf(&rows, `{"id":"o-hip-%03d","time":"2026-12-24T10:00:00Z","by":"test","kind":"coordinate","at":"p-hip-%d","value":[%d,%d,%d],"sigma":5,"source":"survey"}`+"\n", i+1, i+1, c[0], c[1], c[2])
	}
	files["model/elements/hip.yaml"] = []byte("points:\n" + points.String() + `elements:
  - id: "e-roof"
    name: "Hip roof"
    type: "core:roof"
    planes:
      - {id: "south", points: ["p-hip-1", "p-hip-2", "p-hip-6", "p-hip-5"]}
      - {id: "east", points: ["p-hip-2", "p-hip-3", "p-hip-6"]}
      - {id: "north", points: ["p-hip-3", "p-hip-4", "p-hip-5", "p-hip-6"]}
      - {id: "west", points: ["p-hip-4", "p-hip-1", "p-hip-5"]}
      - {id: "dormer", points: ["p-hip-7", "p-hip-8", "p-hip-9", "p-hip-10"]}
`)
	files["observations/hip.jsonl"] = []byte(rows.String())
	return files
}

// Threat: layers make a building so large that nobody can open it any more.
func TestLayersStayWithinTheLimits(t *testing.T) {
	limits := usual()
	files := example(t, "detached-house")
	limits.Weight = weight(files)
	if r, err := layersBy(t, pool(limits), files, LayersArgs{Layers: rafterRoof()}); err == nil || !strings.Contains(err.Error(), "E_LIMIT") {
		t.Errorf("%v %v", err, r != nil)
	}
}

// A side that is like the roof again keeps no thickness of its own, and the answer says what goes.
func TestASideGivesUpItsThickness(t *testing.T) {
	p := pool(usual())
	files := mustLayers(t, p, example(t, "terraced-house"), LayersArgs{Side: "yard", Layers: []RoofLayer{{Function: "covering", Thickness: gave(50, "survey")}}, Total: gave(50, "plan")}).Files
	edit := func(op map[string]any) (*Result, error) {
		op["roof"], op["side"], op["work"] = "e-roof", "yard", "none"
		raw, _ := json.Marshal(map[string]any{"operations": []any{map[string]any{"op": "roof_layers", "roof_layers": op}}})
		return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", Args: raw, Time: "2026-12-24T12:00:00Z", Confirmed: true, Via: "ai"}})
	}
	if _, err := edit(map[string]any{"layers": []any{}, "total": gave(50, "plan")}); err == nil || !strings.Contains(err.Error(), "no thickness of its own") {
		t.Errorf("%v", err)
	}
	r, err := edit(map[string]any{"layers": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"the side yard has the layers of the roof again", "the thickness of the whole side, 50 mm, is no longer given"} {
		if !strings.Contains(string(r.Answer), want) {
			t.Errorf("does not say %q: %s", want, r.Answer)
		}
	}
	if page := layersPageOf(t, p, r.Files, LayersPageArgs{Side: "yard"}); !page.Like || page.Total != nil || page.Thick.High != 250 {
		t.Errorf("%s", must(page))
	}

	// Threat: something is dropped without a word, or a name has no end.
	long := strings.Repeat("ä", 101)
	for want, l := range map[string]map[string]any{
		"only rafters, beams and battens":  {"function": "covering", "width": gave(80, "survey")},
		"only rafters, beams and battens ": {"function": "insulation", "between": "air"},
		"at most 100 characters":           {"function": "covering", "material": long},
		"at most 100 characters ":          {"function": "rafters", "between": long},
	} {
		if _, err := edit(map[string]any{"layers": []any{l}}); err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%v: %v", l, err)
		}
	}
}
