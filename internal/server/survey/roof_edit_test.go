package survey

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func editRoofBy(t *testing.T, p *Pool, files map[string][]byte, roof string, confirmed bool) (*Result, *Change, error) {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", Via: "ai", By: "Ada", Time: "2026-12-24T04:00:00Z", Confirmed: confirmed,
		Args: []byte(`{"operations":[{"op":"roof","roof":` + roof + `}]}`)}})
	if err != nil {
		return nil, nil, err
	}
	var c Change
	if err := json.Unmarshal(r.Answer, &c); err != nil {
		t.Fatal(err)
	}
	return r, &c, nil
}

// The operation gives the same files as the form, and says what the form shows on its page.
func TestRoofInOneStep(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	for _, args := range []string{gableOutside, roofOf("hip", "inside", "", "eaves", 1000, "survey", "pitch", 45, "survey"), roofOf("flat", "outside", "", "eaves", 3000, "plan")} {
		_, shown, err := editRoofBy(t, p, files, args, false)
		if err != nil {
			t.Fatal(err)
		}
		if !shown.NeedsConfirm || shown.Roof == nil || !shown.Roof.Simple || shown.Roof.Moved || len(shown.Added) == 0 {
			t.Errorf("%+v", shown)
		}
		r, _, err := editRoofBy(t, p, files, args, true)
		if err != nil {
			t.Fatal(err)
		}
		form := mustRoof(t, p, files, args)
		for path, data := range form.Files {
			if strings.HasPrefix(path, "model/") && string(r.Files[path]) != string(data) {
				t.Errorf("%s is another file", path)
			}
		}
	}
	_, shown, err := editRoofBy(t, p, files, roofOf("hip", "inside", "", "eaves", 1000, "survey", "pitch", 45, "survey"), false)
	if err != nil {
		t.Fatal(err)
	}
	remarks := strings.Join(shown.Remarks, "\n")
	for _, want := range []string{"overhang is not known", "thickness is not known", "hip_pitch is not known", "cuts into these rooms, and their ceilings follow it: Room", "a professional has to check"} {
		if !strings.Contains(remarks, want) {
			t.Errorf("no %q in %s", want, remarks)
		}
	}
	if strings.Contains(remarks, "sides is") || strings.Contains(remarks, "fall") {
		t.Errorf("a measure that a hipped roof does not have: %s", remarks)
	}
}

func TestRoofInOneStepNamesWhatIsLost(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 38, "plan", "overhang", 500, "survey")).Files
	files = with(files, "observations/theirs.jsonl", `{"id": "o-x-1", "kind": "dimension", "target": "e-roof", "param": "pitch", "value": 38.4, "sigma": 1, "source": "survey"}`)
	_, shown, err := editRoofBy(t, p, files, roofOf("flat", "outside", "", "eaves", 3000, "plan"), false)
	if err != nil {
		t.Fatal(err)
	}
	remarks := strings.Join(shown.Remarks, "\n")
	for _, want := range []string{"the gable roof becomes a flat roof", "pitch, 38.4 (survey), no longer counts; somebody has recorded it apart from the form", "overhang, 500 (survey), no longer counts"} {
		if !strings.Contains(remarks, want) {
			t.Errorf("no %q in %s", want, remarks)
		}
	}
	if strings.Contains(remarks, "eaves, 3000") {
		t.Errorf("%s", remarks)
	}
}

func TestRoofInOneStepRefuses(t *testing.T) {
	p := pool(usual())
	empty, _ := created(t, p, `{"name": "House"}`)
	for name, x := range map[string]struct {
		files      map[string][]byte
		roof, want string
	}{
		"nothing to lie on": {empty, gableOutside, "do not carry"},
		"nothing said":      {hut(t, p), "null", "which shape"},
		"no source":         {hut(t, p), `{"shape":"flat","heights":"outside","values":{"eaves":{"value":3000}}}`, "for every measure"},
		"told by nobody":    {hut(t, p), `{"shape":"flat","heights":"outside","values":{"eaves":{"value":3000,"source":"statement"}}}`, "for every measure"},
		"another roof":      {example(t, "detached-house"), gableOutside, "cannot show the roof"},
		"a measured room":   {measuredCeiling(hut(t, p), "survey"), roofOf("gable", "outside", "A", "eaves", 1500, "plan", "pitch", 45, "plan"), "is known to be"},
	} {
		if _, _, err := editRoofBy(t, p, x.files, x.roof, true); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := p.Derive(t.Context(), "ada", Input{Files: hut(t, p), Tool: &Tool{Name: ToolEdit, Language: "en", Via: "ai", By: "Ada", Time: "2026-12-24T04:00:00Z", Confirmed: true,
		Args: []byte(`{"operations":[{"op":"remove","kind":"room","id":"r-room"},{"op":"roof","roof":` + gableOutside + `}]}`)}})
	if fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "roof stands alone") {
		t.Error(err)
	}
}

func TestWhatARoofNeeds(t *testing.T) {
	p := pool(usual())
	empty, _ := created(t, p, `{"name": "House"}`)
	read := func(files map[string][]byte) (part struct {
		Obstacle string
		Remark   string
		Sides    []RoofEdge
		Roof     *PresentRoof
		Windows  any
	}) {
		_, r := asked(t, p, files, Tool{Name: ToolRead, Language: "en", Args: []byte(`{"part":"roof"}`)})
		if err := json.Unmarshal(r.Answer, &part); err != nil {
			t.Fatal(err)
		}
		return part
	}
	if x := read(empty); x.Obstacle != "rooms" || !strings.Contains(x.Remark, "enter the rooms") {
		t.Errorf("%+v", x)
	}
	files := hut(t, p)
	if x := read(files); x.Obstacle != "" || len(x.Sides) != 4 || x.Roof != nil || x.Windows != nil || !slices.ContainsFunc(x.Sides, func(e RoofEdge) bool { return e.Letter == "A" && e.Length == 10_600 }) {
		t.Errorf("%+v", x)
	}
	if x := read(mustRoof(t, p, files, gableOutside).Files); x.Roof == nil || !x.Roof.Simple || x.Roof.Args.Shape != "gable" {
		t.Errorf("%+v", x)
	}
	if x := read(example(t, "detached-house")); x.Roof == nil || x.Roof.Simple || !strings.Contains(x.Remark, "only be changed as points") {
		t.Errorf("%+v", x)
	}
}
