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
		{"en", survey.Layered{Low: 225, High: 225, Known: true, Layers: true}, false, roofFact{"Roof thickness", "22.5\u00a0cm", "from its layers"},
			"The model takes 22.5\u00a0cm: from its layers.", "Studio: the ceiling was measured at about 2.39\u00a0m"},
		{"de", survey.Layered{Low: 225, High: 410, Known: true, Layers: true}, true, roofFact{"Dachdicke", "22,5–41,0\u00a0cm", "aus seinen Schichten; für das ganze Dach sind 50\u00a0cm angegeben (geschätzt), sie zählen nicht"},
			"Das Modell nimmt 22,5–41,0\u00a0cm: aus seinen Schichten.", "bis 2,70\u00a0m"},
		{"de", survey.Layered{Low: 200, High: 200, Layers: true}, false, roofFact{"Dachdicke", "20,0\u00a0cm", "angenommen, eine Schicht ist unbekannt"},
			"Das Modell nimmt 20,0\u00a0cm: angenommen, eine Schicht ist unbekannt.", "bis 2,70\u00a0m"},
		{"en", survey.Layered{Low: 320, High: 320, Known: true}, false, roofFact{"Roof thickness", "32.0\u00a0cm", "recorded for its sides"},
			"The model takes 32.0\u00a0cm: recorded for its sides.", "up to 2.70\u00a0m"},
		{"en", survey.Layered{Low: 200, High: 320}, false, roofFact{"Roof thickness", "20.0–32.0\u00a0cm", "assumed for one of its sides"},
			"The model takes 20.0–32.0\u00a0cm: assumed for one of its sides.", "up to 2.70\u00a0m"},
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
