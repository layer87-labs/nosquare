package web

import (
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// What the page says about a roof with layers, and about a ceiling that could be level.
func TestRoofPageOnLayersAndLevelCeilings(t *testing.T) {
	for _, x := range []struct {
		language  string
		layers    survey.Layered
		thickness roofFact
		notice    string
	}{
		{"en", survey.Layered{Low: 225, High: 225, Known: true}, roofFact{"Roof thickness", "22.5 cm", "from its layers"}, "Studio: the ceiling was measured at about 2.39\u00a0m"},
		{"de", survey.Layered{Low: 225, High: 410, Known: true}, roofFact{"Dachdicke", "22,5–41,0 cm", "aus seinen Schichten"}, "bis 2,70\u00a0m"},
		{"en", survey.Layered{Low: 260, High: 260}, roofFact{"Roof thickness", "26.0 cm", "assumed, one of its layers is not known"}, "up to 2.70\u00a0m, a height that nobody has measured"},
	} {
		args := survey.RoofArgs{Shape: survey.RoofGable, Heights: survey.RoofInside, Values: map[string]survey.RoofValue{survey.RoofThickness: {Value: 200, Source: "assumption"}}}
		page := survey.RoofPage{Roof: &survey.PresentRoof{Simple: true, Args: &args, Layered: &x.layers, Level: []survey.Level{{Name: "Studio", Measured: 2391, Top: 2700}}}}
		var d roofData
		d.present(&page, x.language)
		found := roofFact{}
		for _, f := range d.Facts {
			if f.Name == x.thickness.Name {
				found = f
			}
		}
		if found != x.thickness {
			t.Errorf("%s: %+v", x.language, found)
		}
		var form roofData
		form.Input = roofInputOf(&args, x.language)
		form.measures(&page, x.language)
		if hint := form.More[1].Hint; !strings.Contains(hint, x.thickness.Value) || strings.Contains(hint, "20 cm") {
			t.Errorf("%s: %s", x.language, hint)
		}
		if len(d.Notices) != 1 || !strings.Contains(d.Notices[0], x.notice) {
			t.Errorf("%s: %v", x.language, d.Notices)
		}
	}
}
