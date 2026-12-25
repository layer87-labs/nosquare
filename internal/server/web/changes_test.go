package web

import (
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey"
)

func TestChangesInWords(t *testing.T) {
	type tallies = map[string]survey.Tally
	for name, test := range map[string]struct {
		info   survey.Summary
		before *survey.Summary
		en, de string
	}{
		"three kinds": {info: survey.Summary{Changes: tallies{"room": {Added: 2}, "opening": {Added: 3}, "wall": {Added: 1}, "point": {Added: 9}}},
			en: "New: 2 rooms, 3 openings, 1 wall", de: "Neu: 2 Räume, 3 Öffnungen, 1 Wand"},
		"more than three": {info: survey.Summary{Changes: tallies{"room": {Added: 2}, "opening": {Added: 3}, "element": {Added: 1}, "wall": {Added: 4}, "storey": {Added: 1}, "system": {Removed: 1}}},
			en: "New: 2 rooms, 3 openings, 1 object, 5 other objects · Removed: 1 circuit or network", de: "Neu: 2 Räume, 3 Öffnungen, 1 Objekt, 5 andere · Entfernt: 1 Stromkreis oder Netz"},
		"measurements are no other objects": {info: survey.Summary{Changes: tallies{"room": {Added: 2}, "opening": {Added: 2}, "wall": {Added: 7}, "storey": {Changed: 1}, "observation": {Added: 48}}},
			en: "New: 2 rooms, 2 openings, 7 walls, 48 measurements · Changed: 1 storey", de: "Neu: 2 Räume, 2 Öffnungen, 7 Wände, 48 Messungen · Geändert: 1 Geschoss"},
		"only the building": {info: survey.Summary{Changes: tallies{"building": {Changed: 1}}}, en: "Changed: the building", de: "Geändert: das Gebäude"},
		"only a point":      {info: survey.Summary{Changes: tallies{"point": {Changed: 1}}}, en: "Changed: 1 point", de: "Geändert: 1 Punkt"},
		"an axis and more":  {info: survey.Summary{Changes: tallies{"axis": {Added: 2}, "build_up": {Removed: 1}}}, en: "New: 2 axes · Removed: 1 set of layers", de: "Neu: 2 Achsen · Entfernt: 1 Schichtaufbau"},
		"an older server": {info: survey.Summary{Rooms: 4, Storeys: 1, Observations: 10}, before: &survey.Summary{Rooms: 3, Storeys: 2, Observations: 10},
			en: "1 room more than before · 1 storey fewer than before", de: "1 Raum mehr als vorher · 1 Geschoss weniger als vorher"},
		"nothing": {info: survey.Summary{Changes: tallies{}}},
	} {
		for language, want := range map[string]string{"en": test.en, "de": test.de} {
			if got := (View{Language: language}).Changes(versionView{Info: test.info, before: test.before}); got != want {
				t.Errorf("%s: %q, want %q", name, got, want)
			}
		}
	}
	for _, kind := range survey.Kinds() { // nothing that can be edited changes without a word
		if got := (View{Language: "en"}).Changes(versionView{Info: survey.Summary{Changes: tallies{kind: {Changed: 2}}}}); got == "" || strings.Contains(got, "versions.") {
			t.Errorf("%s: %q", kind, got)
		}
	}
}
