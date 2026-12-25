package advice_test

import (
	"bytes"
	"maps"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/advice"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/survey"
)

// People drill by the sheet of the room behind as well: it names the lines, whether its walls can be drawn yet or not.
func TestTheSheetNamesTheLinesInTheWallsOfARoom(t *testing.T) {
	print := func(h *houses.House, locale string) (*advice.MeasuringSheet, map[string]survey.FoundInRoom) {
		t.Helper()
		made, err := advice.Sheet(t.Context(), h, advice.SheetRequest{Priority: 3, MissingOnly: new(bool), Date: "2026-12-25", Locale: locale})
		if err != nil {
			t.Fatal(err)
		}
		if len(made.Record.Clashes) > 0 {
			t.Errorf("texts on top of each other: %v", made.Record.Clashes)
		}
		found := maps.Clone(made.Catalogue.FoundIn)
		maps.DeleteFunc(found, func(_ string, f survey.FoundInRoom) bool { return len(f.Numbers) == 0 })
		return made, found
	}
	same := func(a, b survey.FoundInRoom) bool { return a.Drawn == b.Drawn && slices.Equal(a.Numbers, b.Numbers) }

	h := houses.Example(t, "detached-house")
	with, found := print(h, "de")
	// the cable was found from the kitchen, the pipe from the utility room, towards the hall
	want := map[string]survey.FoundInRoom{"r-kitchen": {Numbers: []int{1}, Drawn: true}, "r-utility": {Numbers: []int{1, 2}, Drawn: true}, "r-hall": {Numbers: []int{2}, Drawn: true}}
	if !maps.EqualFunc(found, want, same) {
		t.Errorf("%v, want %v", found, want)
	}
	// nobody has measured the kitchen to its end: the line has no place, and both sides still hear of it
	h.DropLines("observations/plan.jsonl", `"at": "p-kitchen-2"`)
	if _, found = print(h, "en"); !slices.Contains(found["r-kitchen"].Numbers, 1) || found["r-kitchen"].Drawn || !same(found["r-utility"], want["r-utility"]) {
		t.Errorf("kitchen half measured: %v", found)
	}

	// The line is on the sheet, and the fields keep their numbers.
	c := with.Catalogue
	selection, err := c.Select(survey.Options{Priority: 3})
	if err != nil {
		t.Fatal(err)
	}
	c.FoundIn = nil
	var without bytes.Buffer
	record, err := c.WriteSheet(&without, selection, "de", "2026-12-25")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(without.Bytes(), with.PDF) {
		t.Error("the sheet does not mention the lines")
	}
	if !slices.EqualFunc(record.Fields, with.Record.Fields, func(a, b survey.SheetField) bool { return a.Name == b.Name && a.Key == b.Key }) {
		t.Error("the note changes the fields")
	}
	// a long list is cut, and still fits
	many := survey.FoundInRoom{Drawn: true}
	for n := 101; n < 160; n++ {
		many.Numbers, many.Over = append(many.Numbers, n), append(many.Over, n+100)
	}
	c.FoundIn = map[string]survey.FoundInRoom{}
	for _, r := range c.Rooms() {
		c.FoundIn[r.ID] = many
	}
	if record, err = c.WriteSheet(&without, selection, "de", "2026-12-25"); err != nil || len(record.Clashes) > 0 {
		t.Errorf("%v %v", err, record.Clashes)
	}
}

// The sheet of the room above says so when nobody can tell whether a line above the ceiling runs there.
func TestTheSheetNamesALineOfAnotherStoreyWhenAHeightIsMissing(t *testing.T) {
	for _, missing := range []bool{false, true} {
		h := houses.Example(t, "office")
		if missing {
			h = houses.WithoutHeight(t, "office", "s-level-1")
		}
		if err := h.Write(t.Context(), "model/found.yaml", []byte(`found:
  - {id: "found-1", kind: "cable", live: "unknown", spots: [{room: "r-corridor-s-0", edge: ["p-corridor-s-0-4", "p-corridor-s-0-3"], anchor: "p-corridor-s-0-4", along: 4000, height: 4100}]}
`)); err != nil {
			t.Fatal(err)
		}
		made, err := advice.Sheet(t.Context(), h, advice.SheetRequest{Priority: 3, MissingOnly: new(bool), Date: "2026-12-25", Locale: "de"})
		if err != nil {
			t.Fatal(err)
		}
		if got := made.Catalogue.FoundIn["r-lift-w-1"]; slices.Equal(got.Over, []int{1}) != missing || slices.Equal(got.Numbers, []int{1}) == missing {
			t.Errorf("height missing %v: %+v", missing, got)
		}
		if len(made.Record.Clashes) > 0 {
			t.Errorf("texts on top of each other: %v", made.Record.Clashes)
		}
	}
}
