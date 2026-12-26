package survey

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func eavesBy(t *testing.T, p *Pool, files map[string][]byte, args EavesArgs) (*Result, error) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRoofEaves, Language: "en", Via: "browser", By: "Ada", Time: "2026-12-26T04:00:00Z", Confirmed: true, Args: raw}})
}

func gableHut(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	return mustRoof(t, p, hut(t, p), roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 38, "plan", "overhang", 500, "survey", "thickness", 300, "survey")).Files
}

// The cut can be said for the whole roof and for one eaves, is shown as assumed until then, and can be taken back.
func TestCutOfTheEavesByHand(t *testing.T) {
	p := pool(usual())
	files := gableHut(t, p)
	cuts := func(files map[string][]byte) RoofCuts {
		t.Helper()
		page := roofPageOf(t, p, files, "{}")
		if len(page.Cuts) != 1 || len(page.Cuts[0].Eaves) != 2 {
			t.Fatalf("%+v", page.Cuts)
		}
		return page.Cuts[0]
	}
	first := cuts(files)
	for _, e := range first.Eaves {
		if e.Cut != "square" || !e.Assumed || e.Own || e.Side == 0 || e.Length < 10600 {
			t.Errorf("%+v", e)
		}
	}
	if first.Cut != "" {
		t.Errorf("%q is recorded, and nobody has said it", first.Cut)
	}

	r, err := eavesBy(t, p, files, EavesArgs{Roof: first.Roof, Cut: "plumb", Eaves: []EavesSaid{{first.Eaves[0].Edge, "level"}, {first.Eaves[1].Edge, ""}}})
	if err != nil {
		t.Fatal(err)
	}
	now := cuts(r.Files)
	if now.Cut != "plumb" || now.Eaves[0].Cut != "level" || !now.Eaves[0].Own || now.Eaves[1].Cut != "plumb" || now.Eaves[1].Own || now.Eaves[0].Assumed || now.Eaves[1].Assumed {
		t.Errorf("%+v", now)
	}

	// other measures leave it alone
	again := mustRoof(t, p, r.Files, roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 40, "plan", "overhang", 600, "survey", "thickness", 300, "survey"))
	if x := cuts(again.Files); x.Cut != "plumb" || x.Eaves[0].Cut != "level" || !x.Eaves[0].Own {
		t.Errorf("new measures have changed the cut: %+v", x)
	}

	back, err := eavesBy(t, p, r.Files, EavesArgs{Roof: first.Roof})
	if err != nil {
		t.Fatal(err)
	}
	if x := cuts(back.Files); x.Cut != "" || !slices.Equal(x.Eaves, first.Eaves) {
		t.Errorf("not as before: %+v", x)
	}
	for path, data := range back.Files {
		if strings.HasPrefix(path, "model/") && (strings.Contains(string(data), "eaves_cut") || strings.Contains(string(data), "eaves:")) {
			t.Errorf("%s still speaks of the eaves", path)
		}
	}
}

func TestCutOfTheEavesRefuses(t *testing.T) {
	p := pool(usual())
	files := gableHut(t, p)
	roof := roofPageOf(t, p, files, "{}").Cuts[0]
	for name, args := range map[string]EavesArgs{
		"another word": {Roof: roof.Roof, Cut: "crooked"},
		"no eaves":     {Roof: roof.Roof, Eaves: []EavesSaid{{[2]string{roof.Eaves[0].Edge[0], roof.Eaves[1].Edge[0]}, "plumb"}}},
		"another one":  {Roof: roof.Roof, Eaves: []EavesSaid{{roof.Eaves[0].Edge, "curved"}}},
		"no roof":      {Roof: "e-shed", Cut: "plumb"},
	} {
		if _, err := eavesBy(t, p, files, args); err == nil || fault.All(err)[0].Code == fault.Internal {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An eaves that somebody has named is not lost without a word when the roof gets another shape.
func TestAnotherShapeWithANamedEaves(t *testing.T) {
	p := pool(usual())
	files := gableHut(t, p)
	roof := roofPageOf(t, p, files, "{}").Cuts[0]
	r, err := eavesBy(t, p, files, EavesArgs{Roof: roof.Roof, Eaves: []EavesSaid{{roof.Eaves[0].Edge, "plumb"}}})
	if err != nil {
		t.Fatal(err)
	}
	for shape, side := range map[string]string{"hip": "", "shed": "A"} {
		if _, err := roofBy(t, p, r.Files, roofOf(shape, "outside", side, "eaves", 3000, "plan", "pitch", 38, "plan", "overhang", 500, "survey")); err == nil || !strings.Contains(err.Error(), "somebody has recorded something at a corner or on one side of this roof") {
			t.Errorf("%s: %v", shape, err)
		}
	}
}

// The same over the operation that every other field of the model takes.
func TestCutOfTheEavesOverEditModel(t *testing.T) {
	p := pool(usual())
	files := gableHut(t, p)
	roof := roofPageOf(t, p, files, "{}").Cuts[0]
	edit := func(files map[string][]byte, values string) (*Result, error) {
		return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolEdit, Language: "en", Via: "ai", By: "Ada", Time: "2026-12-26T04:00:00Z", Confirmed: true,
			Args: []byte(`{"operations":[{"op":"set","kind":"element","id":"` + roof.Roof + `","values":` + values + `}]}`)}})
	}
	raw, _ := json.Marshal([]EavesSaid{{roof.Eaves[0].Edge, "plumb"}})
	r, err := edit(files, `{"eaves_cut":"level","eaves":`+string(raw)+`}`)
	if err != nil {
		t.Fatal(err)
	}
	if x := roofPageOf(t, p, r.Files, "{}").Cuts[0]; x.Cut != "level" || x.Eaves[0].Cut != "plumb" || x.Eaves[1].Cut != "level" {
		t.Errorf("%+v", x)
	}
	if _, err := edit(files, `{"eaves_cut":"crooked"}`); err == nil {
		t.Error("another word is taken")
	}
	r, err = edit(r.Files, `{"eaves_cut":null,"eaves":null}`)
	if err != nil {
		t.Fatal(err)
	}
	if x := roofPageOf(t, p, r.Files, "{}").Cuts[0]; !slices.Equal(x.Eaves, roof.Eaves) {
		t.Errorf("%+v", x)
	}
}
