package survey

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func editLayersBy(t *testing.T, p *Pool, files map[string][]byte, edit string) (*Result, *Change, error) {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", Via: "ai", By: "Ada", Time: "2026-12-24T12:00:00Z", Confirmed: true,
		Args: []byte(`{"operations":[{"op":"roof_layers","roof_layers":` + edit + `}]}`)}})
	if err != nil {
		return nil, nil, err
	}
	var c Change
	if err := json.Unmarshal(r.Answer, &c); err != nil {
		t.Fatal(err)
	}
	return r, &c, nil
}

func layersNow(t *testing.T, p *Pool, files map[string][]byte, args string) *LayersPage {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolLayersPage, Language: "en", Args: []byte(args)})
	var page LayersPage
	if err := json.Unmarshal(r.Answer, &page); err != nil {
		t.Fatal(err)
	}
	return &page
}

// layeredHut has a roof whose layers are known.
func layeredHut(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	return mustLayers(t, p, mustRoof(t, p, hut(t, p), gableOutside).Files, LayersArgs{Layers: rafterRoof()}).Files
}

// lowHut has a roof that was measured inside, and its slope is the ceiling of the room.
func lowHut(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	return mustLayers(t, p, mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1000, "survey", "pitch", 45, "survey")).Files, LayersArgs{Layers: rafterRoof()}).Files
}

// insulated are the layers of the page with 100 mm below the rafters.
func insulated(page *LayersPage) []RoofLayer {
	return append([]RoofLayer{{Function: "insulation", Material: "Hemp", Thickness: gave(100, "assumption")}}, page.Layers...)
}

var inputHash = regexp.MustCompile(`"input_hash": ?"[^"]*"`)

// Threat: a plan gets into the geometry, the quantities or the heat loss as if it were built.
func TestAPlannedRoofChangesNothingThatIsBuilt(t *testing.T) {
	p := pool(usual())
	files := lowHut(t, p)
	built := layersNow(t, p, files, `{}`)
	planned := mustLayers(t, p, files, LayersArgs{Layers: insulated(built), Stays: RoofOutside, Plan: PlanKeep})
	same := func(name string, a, b []byte) {
		t.Helper()
		if len(a) == 0 || !bytes.Equal(inputHash.ReplaceAll(a, nil), inputHash.ReplaceAll(b, nil)) {
			t.Errorf("%s is another one:\n%.600s\n%.600s", name, a, b)
		}
	}
	_, before := asked(t, p, files, Tool{Name: ToolStatus, Language: "en", Args: []byte(`{}`)})
	_, after := asked(t, p, planned.Files, Tool{Name: ToolStatus, Language: "en", Args: []byte(`{}`)})
	same("the status", before.Answer, after.Answer)
	r, err := p.Derive(t.Context(), "ada", Input{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	same("the geometry", r.Geometry, planned.Geometry)
	for _, tool := range []string{ToolQuantities, ToolHeat} {
		_, a := asked(t, p, files, Tool{Name: tool, Language: "en", Args: []byte(`{}`)})
		_, b := asked(t, p, planned.Files, Tool{Name: tool, Language: "en", Args: []byte(`{}`)})
		answer := b.Answer
		if tool == ToolHeat { // says that the plan is not in it, and nothing else
			const said = `"planned_not_counted":[{"roof":"e-roof","text":"The planned layers of the roof are not counted here."}],`
			if bytes.Contains(a.Answer, []byte("planned_not_counted")) || bytes.Count(answer, []byte("planned_not_counted")) != 1 || bytes.Count(answer, []byte(said)) != 1 {
				t.Errorf("without a plan: %s\nwith one: %s", a.Answer, answer)
			}
			answer = bytes.Replace(answer, []byte(said), nil, 1)
		}
		same(tool, a.Answer, answer)
	}
	for path, data := range files {
		if strings.HasPrefix(path, "observations/") || strings.HasSuffix(path, "building.yaml") {
			same(path, data, planned.Files[path])
		}
	}

	page := layersNow(t, p, planned.Files, `{}`)
	if len(page.Layers) != len(built.Layers) || page.Thick != built.Thick {
		t.Errorf("the layers as built are others: %+v", page.Layers)
	}
	x := page.Plan
	if x == nil || x.Problem != "" || x.Changed || x.Work != "inside" || len(x.Layers) != 3 || x.Layers[0].Material != "Hemp" || x.Effect == nil {
		t.Fatalf("%+v", x)
	}
	if x.Effect.Before.High != 240 || x.Effect.After.High != 340 || *x.Effect.Outside != 0 || *x.Effect.Inside >= 0 || len(x.Effect.Rooms) != 1 || x.Effect.Rooms[0].After[0] >= x.Effect.Rooms[0].Before[0] {
		t.Errorf("%+v", x.Effect)
	}

	// Given up, everything is as it was, to the letter.
	dropped := mustLayers(t, p, planned.Files, LayersArgs{Plan: PlanDrop})
	for path, data := range files {
		if !bytes.Equal(data, dropped.Files[path]) {
			t.Errorf("%s is not as it was", path)
		}
	}
}

// Done, the roof is the same as if somebody had entered the work without a plan.
func TestAPlannedRoofIsBuilt(t *testing.T) {
	p := pool(usual())
	files := lowHut(t, p)
	args := LayersArgs{Layers: insulated(layersNow(t, p, files, `{}`)), Stays: RoofOutside}
	direct := mustLayers(t, p, files, args)
	args.Plan = PlanKeep
	planned := mustLayers(t, p, files, args)
	done, change, err := editLayersBy(t, p, planned.Files, `{"roof":"e-roof","plan":"done"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(change.Remarks, "\n"), "ask what was really built") {
		t.Errorf("%v", change.Remarks)
	}
	for path, data := range direct.Files {
		if strings.HasPrefix(path, "model/") && !bytes.Equal(data, done.Files[path]) {
			t.Errorf("%s:\n%s\n%s", path, data, done.Files[path])
		}
	}
	if page := layersNow(t, p, done.Files, `{}`); page.Plan != nil || len(page.Layers) != 3 || page.Thick.High != 340 {
		t.Errorf("%+v", page)
	}
}

// Work on the present roof leaves the plan, which says that it was made for another roof.
func TestAPlanOfARoofThatHasChanged(t *testing.T) {
	p := pool(usual())
	files := layeredHut(t, p)
	built := layersNow(t, p, files, `{}`)
	files = mustLayers(t, p, files, LayersArgs{Layers: insulated(built), Stays: RoofOutside, Plan: PlanKeep}).Files
	other := []RoofLayer{built.Layers[1]} // the rafters are gone
	r, change, err := editLayersBy(t, p, files, `{"roof":"e-roof","work":"none","layers":[`+asJSON(t, other[0])+`]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(change.Remarks, "\n"), "there is a plan for this roof, and it stays") {
		t.Errorf("%v", change.Remarks)
	}
	x := layersNow(t, p, r.Files, `{}`).Plan
	if x == nil || !x.Changed || x.Problem != "" || len(x.Layers) != 3 || x.Layers[1].ID != "" || x.Layers[2].ID == "" || x.Effect.Before.High != 60 {
		t.Errorf("%+v", x)
	}
	// A plan that nobody can read does no harm and can be given up.
	broken := map[string][]byte{}
	for path, data := range files {
		broken[path] = bytes.Replace(data, []byte(`stays: "outside"`), []byte(`stays: "nothing"`), 1)
	}
	if x := layersNow(t, p, broken, `{}`).Plan; x == nil || !strings.Contains(x.Problem, "cannot be read") {
		t.Errorf("%+v", x)
	}
	if _, err := layersBy(t, p, broken, LayersArgs{Plan: PlanDone}); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Error(err)
	}
	if x := layersNow(t, p, mustLayers(t, p, broken, LayersArgs{Plan: PlanDrop}).Files, `{}`).Plan; x != nil {
		t.Errorf("%+v", x)
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAPlanForOneSide(t *testing.T) {
	p := pool(usual())
	files := layeredHut(t, p)
	built := layersNow(t, p, files, `{}`)
	side := built.Sides[0].ID
	r, err := layersBy(t, p, files, LayersArgs{Side: side, Layers: insulated(built), Stays: RoofOutside, Plan: PlanKeep})
	if err != nil {
		t.Fatal(err)
	}
	page := layersNow(t, p, r.Files, `{}`)
	if page.Plan == nil || page.Plan.Side != side || len(page.Plan.Today) != 2 || page.Plan.Changed || page.Sides[0].Own {
		t.Errorf("%+v", page.Plan)
	}
	_, change, err := editLayersBy(t, p, r.Files, `{"roof":"e-roof","work":"inside","plan":"keep","layers":`+asJSON(t, insulated(built))+`}`)
	if err != nil || !strings.Contains(strings.Join(change.Remarks, "\n"), "is replaced") || change.RoofLayers == nil {
		t.Errorf("%v %+v", err, change)
	}
}

func TestPlansThatAreRefused(t *testing.T) {
	p := pool(usual())
	files := layeredHut(t, p)
	unknown := mustRoof(t, p, hut(t, p), gableOutside).Files
	layers := asJSON(t, rafterRoof())
	for name, x := range map[string]struct {
		files      map[string][]byte
		edit, want string
	}{
		"no work":         {files, `{"roof":"e-roof","work":"none","plan":"keep","layers":` + layers + `}`, "still to be done"},
		"no layers":       {files, `{"roof":"e-roof","work":"inside","plan":"keep","layers":[]}`, "needs the layers"},
		"nothing known":   {unknown, `{"roof":"e-roof","work":"inside","plan":"keep","layers":` + layers + `}`, "made of today"},
		"another word":    {files, `{"roof":"e-roof","work":"inside","plan":"maybe","layers":` + layers + `}`, "keep, drop or done"},
		"nothing to drop": {files, `{"roof":"e-roof","plan":"drop"}`, "no plan"},
		"nothing done":    {files, `{"roof":"e-roof","plan":"done"}`, "no plan"},
		"no such roof":    {files, `{"roof":"e-other","plan":"done"}`, "no roof"},
		"still work":      {files, `{"roof":"e-roof"}`, "ask the person"},
		"no height left":  {files, `{"roof":"e-roof","work":"inside","plan":"keep","layers":[{"function":"insulation","thickness":{"value":1000,"source":"plan"}},{"function":"insulation","thickness":{"value":1000,"source":"plan"}},{"function":"insulation","thickness":{"value":1000,"source":"plan"}},{"function":"insulation","thickness":{"value":1000,"source":"plan"}},{"function":"insulation","thickness":{"value":1000,"source":"plan"}}]}`, "no height"},
	} {
		if _, _, err := editLayersBy(t, p, x.files, x.edit); err == nil || fault.CodeOf(err) != fault.Usage && fault.CodeOf(err) != fault.Ref || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Threat: a plan that is done puts an older measurement in the place of a newer one, and nobody is told.
func TestAPlanAndWhatWasMeasuredSince(t *testing.T) {
	p := pool(usual())
	files := layeredHut(t, p)
	built := layersNow(t, p, files, `{}`)
	rafters, covering := built.Layers[0], built.Layers[1]
	again := func(files map[string][]byte, layers ...RoofLayer) map[string][]byte { // measured again, no work
		t.Helper()
		return mustLayers(t, p, files, LayersArgs{Layers: layers}).Files
	}
	thicker := rafters
	thicker.Thickness, thicker.Between = gave(200, "survey"), "Mineral wool"

	// The plan only adds a layer: the rafters are those of today.
	kept := mustLayers(t, p, files, LayersArgs{Layers: insulated(built), Stays: RoofOutside, Plan: PlanKeep}).Files
	later := again(kept, thicker, covering)
	plan := layersNow(t, p, later, `{}`).Plan
	if plan == nil || !plan.Changed || len(plan.Clashes) != 0 || *plan.Layers[1].Thickness != *gave(200, "survey") || plan.Layers[1].Between != "Mineral wool" || plan.Effect.After.High != 360 {
		t.Fatalf("%+v", plan)
	}
	done, change, err := editLayersBy(t, p, later, `{"roof":"e-roof","plan":"done"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(change.Remarks, "\n"), "replaces it by") {
		t.Errorf("%v", change.Remarks)
	}
	if page := layersNow(t, p, done.Files, `{}`); *page.Layers[1].Thickness != *gave(200, "survey") || page.Thick.High != 360 {
		t.Errorf("%+v", page.Layers)
	}

	// The plan changes the rafters too: both values are named, and that of the plan counts.
	planned := rafters
	planned.Thickness = gave(240, "plan")
	kept = mustLayers(t, p, files, LayersArgs{Layers: []RoofLayer{planned, covering}, Stays: RoofOutside, Plan: PlanKeep}).Files
	later = again(kept, thicker, covering)
	plan = layersNow(t, p, later, `{}`).Plan
	if len(plan.Clashes) != 1 || plan.Clashes[0].What != "thickness" || *plan.Clashes[0].Today != *gave(200, "survey") || *plan.Clashes[0].Planned != *gave(240, "plan") || plan.Layers[0].Between != "Mineral wool" {
		t.Errorf("%+v", plan)
	}
	done, change, err = editLayersBy(t, p, later, `{"roof":"e-roof","plan":"done"}`)
	if err != nil || !strings.Contains(strings.Join(change.Remarks, "\n"), "the thickness of the layer rafters was recorded as 200 mm (survey) after the plan was made: the plan replaces it by 240 mm (plan)") {
		t.Errorf("%v %+v", err, change)
	}
	if page := layersNow(t, p, done.Files, `{}`); *page.Layers[0].Thickness != *gave(240, "plan") {
		t.Errorf("%+v", page.Layers)
	}
	// Kept again with its old value: the new plan begins with the roof of today, so this is the last time to say it.
	again240 := `{"roof":"e-roof","plan":"keep","work":"inside","layers":` + asJSON(t, []RoofLayer{plan.Layers[0], covering}) + `}`
	renewed, change, err := editLayersBy(t, p, later, again240)
	if err != nil || !strings.Contains(strings.Join(change.Remarks, "\n"), "was recorded as 200 mm (survey) after the plan was made: the plan replaces it by 240 mm (plan)") || !strings.Contains(strings.Join(change.Remarks, "\n"), "nothing names them again") {
		t.Errorf("%v %+v", err, change)
	}
	if plan := layersNow(t, p, renewed.Files, `{}`).Plan; plan.Changed || len(plan.Clashes) != 0 || *plan.Layers[0].Thickness != *gave(240, "plan") {
		t.Errorf("%+v", plan)
	}
	if _, change, err = editLayersBy(t, p, renewed.Files, again240); err != nil || strings.Contains(strings.Join(change.Remarks, "\n"), "replaces it by") {
		t.Errorf("nothing was measured since: %v %+v", err, change)
	}
	// The same when somebody sends the layers along, as the form does, and on the card before it is stored.
	rafters.Between = "Mineral wool"
	draft := `{"draft":{"roof":"e-roof","plan":"done","stays":"outside","layers":` + asJSON(t, []RoofLayer{rafters, covering}) + `}}`
	if e := layersNow(t, p, later, draft).Effect; len(e.Clashes) != 1 || e.Clashes[0].Today.Value != 200 || e.Clashes[0].Planned.Value != 180 {
		t.Errorf("%+v", e.Clashes)
	}
	if _, change, err = editLayersBy(t, p, later, `{"roof":"e-roof","plan":"done","work":"inside","layers":`+asJSON(t, []RoofLayer{rafters, covering})+`}`); err != nil || !strings.Contains(strings.Join(change.Remarks, "\n"), "replaces it by 180 mm (survey)") {
		t.Errorf("%v %+v", err, change)
	}
}

func TestAPlanAndLayersThatWereMovedOrRemoved(t *testing.T) {
	p := pool(usual())
	files := layeredHut(t, p)
	built := layersNow(t, p, files, `{}`)
	files = mustLayers(t, p, files, LayersArgs{Layers: append(append([]RoofLayer{}, built.Layers...), RoofLayer{Function: "membrane", Material: "Foil"})}).Files
	built = layersNow(t, p, files, `{}`)
	rafters, covering, foil := built.Layers[0], built.Layers[1], built.Layers[2]
	kept := mustLayers(t, p, files, LayersArgs{Layers: insulated(built), Stays: RoofOutside, Plan: PlanKeep}).Files
	for name, x := range map[string]struct {
		today []RoofLayer
		want  string
	}{
		"moved":   {[]RoofLayer{rafters, foil, covering}, "another order after the plan was made"},
		"removed": {[]RoofLayer{covering, foil}, "the layer rafters, spruce 180 mm (survey), is no longer there, and the plan still has it"},
		"new":     {[]RoofLayer{{Function: "boards", Material: "Oak", Thickness: gave(22, "survey")}, rafters, covering, foil}, "the layer boards, oak 22 mm (survey), was entered after the plan was made, and the plan does not have it"},
	} {
		later := mustLayers(t, p, kept, LayersArgs{Layers: x.today}).Files
		if plan := layersNow(t, p, later, `{}`).Plan; !plan.Changed || len(plan.Clashes) != 1 {
			t.Errorf("%s: %+v", name, plan)
		}
		_, change, err := editLayersBy(t, p, later, `{"roof":"e-roof","plan":"done"}`)
		if err != nil || !strings.Contains(strings.Join(change.Remarks, "\n"), x.want) {
			t.Errorf("%s: %v %+v", name, err, change)
		}
	}
}

// The thickness of the whole, and the layers of one side, are treated like every other value.
func TestAPlanAndATotalMeasuredSince(t *testing.T) {
	p := pool(usual())
	files := layeredHut(t, p)
	built := layersNow(t, p, files, `{}`)
	side := built.Sides[0].ID
	for _, of := range []string{"", side} {
		start := mustLayers(t, p, files, LayersArgs{Side: of, Layers: built.Layers, Total: gave(240, "plan")}).Files
		own := layersNow(t, p, start, `{"side":"`+of+`"}`)
		membrane := append(append([]RoofLayer{}, own.Layers...), RoofLayer{Function: "membrane", Material: "Foil"})
		later := func(total *RoofValue) map[string][]byte {
			kept := mustLayers(t, p, start, LayersArgs{Side: of, Layers: membrane, Total: total, Stays: RoofOutside, Plan: PlanKeep}).Files
			return mustLayers(t, p, kept, LayersArgs{Side: of, Layers: own.Layers, Total: gave(250, "survey")}).Files
		}
		// left as it was in the plan: that of today, which is from before the work then
		if plan := layersNow(t, p, later(gave(240, "plan")), `{}`).Plan; len(plan.Clashes) != 0 || plan.Side != of || *plan.Total != *gave(250, "survey") || plan.Effect == nil || plan.Effect.Withdrawn == nil {
			t.Errorf("%q: %+v", of, plan)
		}
		x := later(gave(260, "plan"))
		if plan := layersNow(t, p, x, `{}`).Plan; len(plan.Clashes) != 1 || plan.Clashes[0].Layer != "" || plan.Clashes[0].Today.Value != 250 || plan.Clashes[0].Planned.Value != 260 {
			t.Errorf("%q: %+v", of, plan)
		}
		_, change, err := editLayersBy(t, p, x, `{"roof":"e-roof","plan":"done"}`)
		if err != nil || !strings.Contains(strings.Join(change.Remarks, "\n"), "the thickness of the whole was recorded as 250 mm (survey) after the plan was made: the plan replaces it by 260 mm (plan)") {
			t.Errorf("%q: %v %+v", of, err, change)
		}
	}
	// Threat: what somebody sends along and does not count is dropped without a word.
	kept := mustLayers(t, p, files, LayersArgs{Layers: insulated(built), Stays: RoofOutside, Plan: PlanKeep}).Files
	for edit, want := range map[string]string{
		`{"roof":"e-roof","plan":"done","total":{"value":300,"source":"survey"}}`:                             "as it was planned",
		`{"roof":"e-roof","plan":"done","work":"inside"}`:                                                     "as it was planned",
		`{"roof":"e-roof","plan":"done","side":"1"}`:                                                          "as it was planned",
		`{"roof":"e-roof","plan":"drop","total":{"value":300,"source":"survey"}}`:                             "give the plan up",
		`{"roof":"e-roof","plan":"done","side":"1","work":"inside","layers":` + asJSON(t, built.Layers) + `}`: "another part of the roof",
	} {
		if _, _, err := editLayersBy(t, p, kept, edit); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", edit, err)
		}
	}
}

// The form shows four digits after the point. What nobody has changed there is not changed by the plan.
func TestAPlanChangesNoValueByRounding(t *testing.T) {
	p := pool(usual())
	files := layeredHut(t, p)
	built := layersNow(t, p, files, `{}`)
	rafters, covering := built.Layers[0], built.Layers[1]
	rafters.Thickness = gave(177.77777, "survey")
	files = mustLayers(t, p, files, LayersArgs{Layers: []RoofLayer{rafters, covering}}).Files
	rafters.Thickness = gave(177.7778, "survey")
	planned := covering
	planned.Thickness = gave(80, "assumption")
	files = mustLayers(t, p, files, LayersArgs{Layers: []RoofLayer{rafters, planned}, Stays: RoofInside, Plan: PlanKeep}).Files
	rafters.Thickness = gave(200, "survey")
	files = mustLayers(t, p, files, LayersArgs{Layers: []RoofLayer{rafters, covering}}).Files
	if plan := layersNow(t, p, files, `{}`).Plan; len(plan.Clashes) != 0 || *plan.Layers[0].Thickness != *gave(200, "survey") || plan.Layers[1].Thickness.Value != 80 {
		t.Errorf("%+v", plan)
	}
}
