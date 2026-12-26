package draw

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
)

func TestRaftersBelowPanels(t *testing.T) {
	request := Request{Types: []string{"panels"}, Planned: true}
	g := load(t, "detached-house")
	all := sheets(t, modelOf(t, g, "en", 0), request)
	if len(all) != 1 || all[0].Name != "panels-solar-1" {
		t.Fatalf("%d sheets", len(all))
	}
	s := all[0]
	if n := strings.Count(strings.Join(values(dimensions(s, "")), " "), "75"); n < 13 {
		t.Errorf("%d distances of 75 cm between 14 rafters", n)
	}
	sheet := onPaper(s)
	for _, text := range []string{"from plan", "Hooks", "14"} {
		if !strings.Contains(sheet, text) {
			t.Errorf("no %q on the sheet: %s", text, sheet)
		}
	}
	if _, err := modelOf(t, g, "en", 0).Count(Request{Types: []string{"panels"}}); fault.CodeOf(err) != fault.Empty {
		t.Errorf("planned panels on a drawing of what is there: %v", err)
	}

	bare := *g
	bare.Elements = slices.DeleteFunc(slices.Clone(g.Elements), func(e *geometry.Element) bool { return e.Type == "core:rafter" })
	for language, words := range map[string][]string{"en": {"not entered", "attic"}, "de": {"nicht eingegeben", "Dachraum"}} {
		text := onPaper(sheets(t, modelOf(t, &bare, language, 0), request)[0])
		for _, w := range words {
			if !strings.Contains(text, w) {
				t.Errorf("%s: no %q without rafters: %s", language, w, text)
			}
		}
	}
}
