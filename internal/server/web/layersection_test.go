package web

import (
	"fmt"
	"html/template"
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey"
)

func layered(function, material string, thick float64, source string) survey.RoofLayer {
	l := survey.RoofLayer{Function: function, Material: material}
	if thick > 0 {
		l.Thickness = &survey.RoofValue{Value: thick, Source: source}
	}
	return l
}

var sectionKinds = []survey.Object{{ID: "boards", Name: "Boards"}, {ID: "membrane", Name: "Membrane"}, {ID: "rafters", Name: "Rafters"}, {ID: "covering", Name: "Covering"}}

// heights are those of the boxes of a class, from top to bottom.
func heights(t *testing.T, d *solarDrawing, class string) (list []float64) {
	t.Helper()
	for _, p := range d.Paths {
		if p.Class != class || !strings.HasSuffix(p.D, "Z") {
			continue
		}
		var x, y, w, h, back float64
		if _, err := fmt.Sscanf(p.D, "M%f %fh%fv%fh%fZ", &x, &y, &w, &h, &back); err != nil {
			t.Fatalf("%s: %v", p.D, err)
		}
		list = append(list, h)
	}
	return list
}

func TestSectionSaysWhatIsKnown(t *testing.T) {
	rafters := layered("rafters", "spruce", 140, "survey")
	rafters.Between = "wood fibre"
	layers := []survey.RoofLayer{layered("boards", "spruce", 12.5, "assumption"), layered("membrane", "foil", 0, ""), rafters, layered("covering", "", 0, "")}
	for language, want := range map[string]string{
		"en": "Section through the roof, from inside to outside: Boards, 12.5\u00a0mm, estimated · spruce; Membrane, thickness not known · foil; Rafters, 140\u00a0mm · spruce, between them wood fibre; Covering, thickness not known.",
		"de": "Schnitt durch das Dach, von innen nach außen: Boards, 12,5\u00a0mm, geschätzt · spruce; Membrane, Dicke nicht bekannt · foil; Rafters, 140\u00a0mm · spruce, dazwischen wood fibre; Covering, Dicke nicht bekannt.",
	} {
		f := drawLayers([]string{""}, [][]survey.RoofLayer{layers}, sectionKinds, language)
		if p := f.Pictures[0]; p.Text != want || !f.Unknown || !f.Ribs {
			t.Errorf("%s: %+v\n%s", language, f, p.Text)
		}
	}
	d := drawLayers([]string{""}, [][]survey.RoofLayer{layers}, sectionKinds, "en").Pictures[0].Drawing
	count := map[string]int{}
	for _, p := range d.Paths {
		count[p.Class]++
	}
	if count["membrane"] != 1 || count["unknown"] != 1 || count["lead"] != 4 {
		t.Errorf("%v", count)
	}
	if got := heights(t, d, "solid"); len(got) != 2 || got[0] != 140 || got[1] != 12.5 { // the outside is on top
		t.Errorf("not to scale: %v", got)
	}
	// Texts lie below each other in the order of the layers, never on one another.
	last := math.Inf(-1)
	for _, l := range d.Labels {
		if l.X < sectionBand {
			continue
		}
		if l.Y < last+sectionLine {
			t.Errorf("%q at %g lies on the text above it", l.Text, l.Y)
		}
		last = l.Y
	}
	if f := drawLayers([]string{""}, [][]survey.RoofLayer{{layered("membrane", "foil", 0, "")}}, sectionKinds, "en"); f.Unknown || f.Ribs {
		t.Errorf("a membrane is a line in any case: %+v", f)
	}
}

// Before and after have one scale, so that a thicker roof looks thicker.
func TestSectionsCompare(t *testing.T) {
	before := []survey.RoofLayer{layered("boards", "", 200, "survey")}
	after := []survey.RoofLayer{layered("boards", "", 200, "survey"), layered("boards", "", 240, "survey")}
	f := drawLayers([]string{"Before", "After"}, [][]survey.RoofLayer{before, after}, sectionKinds, "en")
	a, b := heights(t, f.Pictures[0].Drawing, "solid"), heights(t, f.Pictures[1].Drawing, "solid")
	if len(a) != 1 || len(b) != 2 || a[0] != b[1] || a[0] != 100 || b[0] != 120 {
		t.Errorf("before %v, after %v", a, b)
	}
	if none := drawLayers([]string{"Before", "After"}, [][]survey.RoofLayer{nil, after}, sectionKinds, "en"); none.Pictures[0].Drawing != nil || none.Pictures[1].Drawing == nil {
		t.Error("a roof without layers has no picture")
	}
	long := layered("boards", strings.Repeat("ä", 200), 20, "survey")
	p := drawLayers([]string{""}, [][]survey.RoofLayer{{long}}, sectionKinds, "de").Pictures[0]
	if text := p.Drawing.Labels[len(p.Drawing.Labels)-1].Text; len([]rune(text)) != sectionLetters || !strings.HasSuffix(text, "…") || !strings.Contains(p.Text, long.Material) {
		t.Errorf("%q", text)
	}
}

// What somebody typed cannot leave the drawing or the words for it.
func TestSectionEscapesNames(t *testing.T) {
	bad := `"><script>x</script>`
	f := drawLayers([]string{""}, [][]survey.RoofLayer{{layered("boards", bad, 20, "survey")}}, nil, "en")
	set := template.Must(template.New("").ParseFS(templateFiles, "templates/rooflayers.html"))
	var out strings.Builder
	data := struct {
		View
		Data any
	}{View{Language: "en"}, struct{ Figure *layersFigure }{&f}}
	if err := set.ExecuteTemplate(&out, "sections", data); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "<script") || strings.Count(got, "&lt;script&gt;") != 2 {
		t.Error(got)
	}
}
