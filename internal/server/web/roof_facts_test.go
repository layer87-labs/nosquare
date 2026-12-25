package web

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// What the page and the form say about the thickness that the model takes, and about a ceiling that could be level.
func TestRoofPageOnLayersAndLevelCeilings(t *testing.T) {
	for _, x := range []struct {
		language string
		layers   survey.Layered
		typed    bool
		fact     roofFact
		hint     string
		notice   string
	}{
		{"en", survey.Layered{Low: 225, High: 225, Known: true, Layers: true, Basis: "survey"}, false, roofFact{"Roof thickness", "22.5\u00a0cm", "from its layers"},
			"The model takes 22.5\u00a0cm: from its layers.", "Studio: the ceiling was measured at about 2.39\u00a0m"},
		{"de", survey.Layered{Low: 225, High: 410, Known: true, Layers: true, Basis: "plan"}, true, roofFact{"Dachdicke", "22,5–41,0\u00a0cm", "aus seinen Schichten; für das ganze Dach sind 50\u00a0cm angegeben (geschätzt), sie zählen nicht"},
			"Das Modell nimmt 22,5–41,0\u00a0cm: aus seinen Schichten.", "bis 2,70\u00a0m"},
		{"de", survey.Layered{Low: 200, High: 200, Layers: true, Missing: true, Basis: "assumed"}, false, roofFact{"Dachdicke", "20,0\u00a0cm", "angenommen, eine Schicht ist unbekannt"},
			"Das Modell nimmt 20,0\u00a0cm: angenommen, eine Schicht ist unbekannt.", "bis 2,70\u00a0m"},
		{"en", survey.Layered{Low: 320, High: 320, Known: true, Basis: "survey"}, false, roofFact{"Roof thickness", "32.0\u00a0cm", "recorded for its sides"},
			"The model takes 32.0\u00a0cm: recorded for its sides.", "up to 2.70\u00a0m"},
		{"en", survey.Layered{Low: 200, High: 320}, false, roofFact{"Roof thickness", "20.0–32.0\u00a0cm", "assumed for one of its sides"},
			"The model takes 20.0–32.0\u00a0cm: assumed for one of its sides.", "up to 2.70\u00a0m"},
		// one side has layers, all known, and nothing is recorded for the other
		{"de", survey.Layered{Low: 200, High: 240, Layers: true, Basis: "survey"}, false, roofFact{"Dachdicke", "20,0–24,0\u00a0cm", "für eine seiner Seiten angenommen"},
			"Das Modell nimmt 20,0–24,0\u00a0cm: für eine seiner Seiten angenommen.", "bis 2,70\u00a0m"},
		// an estimate is called one, and it counts for a side all the same
		{"de", survey.Layered{Low: 240, High: 240, Known: true, Layers: true, Basis: "assumed"}, false, roofFact{"Dachdicke", "24,0\u00a0cm", "aus seinen Schichten, mindestens eine davon geschätzt"},
			"mindestens eine davon geschätzt. Eine Dicke für das ganze Dach zählt nur für Seiten ohne eigene Dicke, und nicht, wo die Schichten besser bekannt sind.", "bis 2,70\u00a0m"},
		{"en", survey.Layered{Low: 320, High: 320, Known: true, Basis: "assumed"}, false, roofFact{"Roof thickness", "32.0\u00a0cm", "recorded for its sides, at least one of them estimated"},
			"at least one of them estimated. A thickness for the whole roof counts only on sides without a thickness of their own, and not where the layers are known better.", "up to 2.70\u00a0m"},
	} {
		args := survey.RoofArgs{Shape: survey.RoofGable, Heights: survey.RoofInside, Values: map[string]survey.RoofValue{}}
		if x.typed {
			args.Values[survey.RoofThickness] = survey.RoofValue{Value: 500, Source: "assumption"}
		}
		page := survey.RoofPage{Roof: &survey.PresentRoof{Simple: true, Args: &args, Layered: &x.layers, Level: []survey.Level{{Name: "Studio", Measured: 2391, Top: 2700}}}}
		var shown, form roofData
		if shown.present(&page, x.language); !slices.Contains(shown.Facts, x.fact) {
			t.Errorf("%s: no %+v in %+v", x.language, x.fact, shown.Facts)
		}
		if len(shown.Notices) != 1 || !strings.Contains(shown.Notices[0], x.notice) {
			t.Errorf("%s: %v", x.language, shown.Notices)
		}
		form.Input = roofInputOf(&args, x.language)
		if form.measures(&page, x.language); !strings.Contains(form.More[1].Hint, x.hint) {
			t.Errorf("%s: %s", x.language, form.More[1].Hint)
		}
	}
}

// What the page of the layers says about a change, before anything is stored.
func TestLayersPageSaysWhatChanges(t *testing.T) {
	down, sum, whole := -94.0, 312.5, 240.0
	effect := survey.LayersEffect{
		Before: survey.LayersThick{Low: 240, High: 240, Known: true, Basis: "survey"}, After: survey.LayersThick{Low: 240, High: 300, Sum: &sum, Whole: &whole, OfRoof: true},
		Inside: &down, Withdrawn: &survey.RoofValue{Value: 240.5, Source: "survey"},
		Rooms: []survey.LayersRoom{{Name: "Studio", Before: [2]float64{1500, 2500}, After: [2]float64{1406, 2500}, Fixed: true}, {Name: "Bath", Before: [2]float64{2300, 2300}, After: [2]float64{2206, 2206}}},
	}
	for language, want := range map[string][]string{
		"en": {"24.0\u00a0cm → not known", "not known", "9.4 cm lower", "1.50–2.50\u00a0m → 1.41–2.50\u00a0m", "2.30\u00a0m → 2.21\u00a0m", "on its own here: Studio.", "The 240.5 mm", "312.5 mm, but 240 mm", "without a thickness"},
		"de": {"24,0\u00a0cm → nicht bekannt", "nicht bekannt", "9,4 cm tiefer", "1,50–2,50\u00a0m → 1,41–2,50\u00a0m", "2,30\u00a0m → 2,21\u00a0m", "eigens eingetragen: Studio.", "Die 240,5 mm", "312,5 mm, für das ganze Dach sind aber 240 mm", "ohne Dicke"},
	} {
		d := layersData{Page: &survey.LayersPage{Effect: &effect}, Input: layersInput{Total: "240"}}
		d.present(language)
		var got []string
		for _, x := range d.Effect {
			got = append(got, x.Value)
		}
		got = append(got, d.Remarks...)
		if len(got) != len(want) {
			t.Fatalf("%s: %q", language, got)
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				t.Errorf("%s: %q does not say %q", language, got[i], want[i])
			}
		}
	}
}

// One field asks where width and spacing come from; what nobody has touched keeps its own source.
func TestLayersKeepTheirSources(t *testing.T) {
	page := survey.LayersPage{Roof: "e-roof", Layers: []survey.RoofLayer{{ID: "rafters", Function: "rafters", Width: &survey.RoofValue{Value: 80, Source: "survey"}, Spacing: &survey.RoofValue{Value: 712.5, Source: "statement"}}}}
	for _, language := range []string{"de", "en"} {
		in := layersInputOf(&page, language)
		same, err := in.args(&page, language)
		if err != nil || *same.Layers[0].Width != *page.Layers[0].Width || *same.Layers[0].Spacing != *page.Layers[0].Spacing {
			t.Errorf("%s: %+v %v", language, same.Layers[0], err)
		}
		in.Layers[0].Spacing = "700"
		if a, err := in.args(&page, language); err != nil || *a.Layers[0].Spacing != (survey.RoofValue{Value: 700, Source: "survey"}) {
			t.Errorf("%s: %+v %v", language, a.Layers[0], err)
		}
	}
}
