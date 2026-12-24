package survey_test

import (
	"io"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/survey"
)

func TestFoundBlockOfTheSheet(t *testing.T) {
	store := garden(t)
	c := open(t, store)
	room := c.Rooms()[0]
	all, err := c.Select(survey.Options{Priority: 3})
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := c.WriteSheet(io.Discard, all, "de", "2026-12-23")
	if err != nil {
		t.Fatal(err)
	}
	if len(sheet.Clashes) > 0 {
		t.Errorf("texts on top of each other: %v", sheet.Clashes)
	}
	// the numbers printed beside the fields of the first room
	number := map[string]string{}
	for _, f := range sheet.Fields {
		number[f.Name] = f.Key
	}
	name := func(what string) string { return "found|" + room.ID + "|" + what }
	for _, what := range []string{"kind", "wall", "height", "distance", "look", "note"} {
		if number[name(what)] == "" {
			t.Fatalf("no field %s", name(what))
		}
	}
	take := func(height string, confirm map[string]bool) *survey.ImportResult {
		values := survey.Fields(map[string]string{name("kind"): "Leitung", name("wall"): "1-2", name("height"): height, name("distance"): "40", name("look"): "NYM grau"}, sheet)
		r, err := open(t, store).Import(t.Context(), store, values, survey.ImportOptions{Date: "2026-12-23", By: "Kim", Record: sheet, Confirm: confirm})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// metres where centimetres are asked for, and higher than the room: nothing is written
	for height, reason := range map[string]string{"1,10": "unit", "3,20": "unit", "900": "implausible"} {
		r := take(height, nil)
		if len(r.Held) != 1 || r.Held[0].Reason != reason || len(r.Found) != 0 {
			t.Fatalf("%s: %+v %v", height, r.Held, r.Found)
		}
	}
	r := take("110", nil)
	if !slices.Equal(r.Found, []string{"found-1"}) || len(r.Held) != 0 {
		t.Fatalf("%+v %v", r.Held, r.Found)
	}
	b, err := building.Load(t.Context(), store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	f := b.Line("found-1")
	if f.Kind != "cable" || f.Live != "unknown" || f.By != "Kim" || *f.Spots[0].Height != 1100 || *f.Spots[0].Along != 400 || !slices.ContainsFunc(b.Entries, func(e building.Entry) bool { return e.Finding == building.OpenEndRule(f.ID) }) {
		t.Errorf("%+v %+v", f, b.Entries)
	}
	// the same sheet read again adds nothing
	if r := take("110", nil); len(r.Found) != 0 || len(r.Unchanged) != 1 {
		t.Errorf("%+v %v", r.Held, r.Found)
	}
}
