package survey_test

import (
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

func TestOutdoorSheetHasNoTextOnText(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house"} {
		store, err := storage.OpenDir("../examples/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = store.Close() }()
		c, err := survey.Open(t.Context(), store)
		if err != nil {
			t.Fatal(err)
		}
		for _, locale := range []string{"de", "en"} {
			sheet, err := c.PlotSheet(io.Discard, locale, "2026-12-24", true)
			if err != nil || len(sheet.Clashes) > 0 {
				t.Errorf("%s %s: %v %q", name, locale, err, sheet.Clashes)
			}
		}
	}
}

// garden is the terraced house in memory, which has no plot yet.
func garden(t *testing.T) *storage.Memory {
	t.Helper()
	files := map[string][]byte{}
	root := "../examples/terraced-house"
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, _ := filepath.Rel(root, path)
		files[filepath.ToSlash(name)], err = os.ReadFile(path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return storage.NewMemory(files)
}

func open(t *testing.T, store *storage.Memory) *survey.Catalogue {
	t.Helper()
	c, err := survey.Open(t.Context(), store)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func printed(t *testing.T, store *storage.Memory) *survey.Sheet {
	t.Helper()
	sheet, err := open(t, store).PlotSheet(io.Discard, "de", "2026-12-23", true)
	if err != nil {
		t.Fatal(err)
	}
	return sheet
}

// typed imports what was written on the sheet, given as field, value, field, value.
func typed(t *testing.T, store *storage.Memory, sheet *survey.Sheet, o survey.ImportOptions, cells ...string) *survey.ImportResult {
	t.Helper()
	var values []survey.Named
	for i := 0; i < len(cells); i += 2 {
		values = append(values, survey.Named{Name: "plot|" + cells[i], Entry: survey.Entry{Value: cells[i+1]}})
	}
	o.Date, o.Record = "2026-12-23", sheet
	result, err := open(t, store).Import(t.Context(), store, values, o)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func reasons(r *survey.ImportResult) map[string]string {
	out := map[string]string{}
	for _, h := range r.Held {
		out[h.Key] = h.Reason
	}
	return out
}

func point(t *testing.T, store *storage.Memory, id string) plot.Survey {
	t.Helper()
	c := open(t, store)
	for _, p := range plot.Points(c.Building, c.Derived) {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no point %s", id)
	return plot.Survey{}
}

// The letters of a sheet mean the corners they stood at when it was printed. C and D are the front corners of the house.
func TestLettersStayWithTheirCorners(t *testing.T) {
	store := garden(t)
	sheet := printed(t, store)
	if sheet.Places["c"] != "p-ground-x2" || sheet.Places["d"] != "p-ground-x1" {
		t.Fatalf("names on the sheet: %v", sheet.Places)
	}
	moved := *sheet
	moved.Places = map[string]string{"a": "p-ground-x3", "b": "p-ground-x4", "c": "p-ground-x1", "d": "p-ground-x2"}
	for name, c := range map[string]struct {
		sheet *survey.Sheet
		from  string
	}{"as today": {sheet, "p-ground-x1"}, "letters have moved since": {&moved, "p-ground-x2"}} {
		store := garden(t)
		in := typed(t, store, c.sheet, survey.ImportOptions{}, "new-1|name", "S1", "new-1|1|from", "D", "new-1|1", "9,06")
		if rows := open(t, store).Building.Plot.Observations; len(rows) != 1 || !slices.Contains(rows[0].Mentioned(), c.from) {
			t.Errorf("%s: %v %v", name, rows, in.Held)
		}
	}
	// without the record nobody knows which corner a letter meant
	in := typed(t, store, nil, survey.ImportOptions{}, "new-1|name", "S1", "new-1|1|from", "D", "new-1|1", "9,06")
	if got := reasons(in); len(in.Added) != 0 || got["plot|new-1|1"] != "unknown_point" {
		t.Errorf("without a record: added %v, held %v", in.Added, got)
	}
}

func TestDepthWrittenInMetresIsAskedBack(t *testing.T) {
	cells := func(level, depth string) []string {
		return []string{"new-1|name", "S1", "new-1|1|from", "D", "new-1|1", "9,06", "new-1|2|from", "C", "new-1|2", "9,93", "new-1|level", level, "new-1|depth", depth}
	}
	for _, c := range []struct {
		level, depth string
		held         int
	}{{"25", "60", 0}, {"0", "0,8 m", 0}, {"0,25", "0,8", 2}, {"1,0", "1,2", 2}, {"2", "2", 1}} {
		store := garden(t)
		sheet := printed(t, store)
		in := typed(t, store, sheet, survey.ImportOptions{}, cells(c.level, c.depth)...)
		units := 0
		for _, reason := range reasons(in) {
			if reason == "unit" {
				units++
			}
		}
		if units != c.held || len(in.Held) != c.held {
			t.Errorf("level %s, depth %s: held %v", c.level, c.depth, in.Held)
		}
	}
	// a drip line really lies 2 cm deep: confirmed, it is taken
	store := garden(t)
	in := typed(t, store, printed(t, store), survey.ImportOptions{Confirmed: true}, cells("2", "2")...)
	if len(in.Held) != 0 || len(in.Added) != 4 {
		t.Errorf("confirmed: %v %v", in.Added, in.Held)
	}
}

func TestNamesThatAreTaken(t *testing.T) {
	store := garden(t)
	sheet := printed(t, store)
	in := typed(t, store, sheet, survey.ImportOptions{},
		"new-1|name", "A", "new-1|1|from", "D", "new-1|1", "10,50", "new-1|depth", "60",
		"new-2|name", "Tree", "new-2|1|from", "D", "new-2|1", "5", "new-2|2|from", "C", "new-2|2", "6", "new-2|3|from", "D", "new-2|3", "7",
		"new-3|name", "tree", "new-3|1|from", "D", "new-3|1", "9")
	want := map[string]string{
		"plot|new-1|name": "name_of_the_house", "plot|new-1|1": "name_of_the_house", "plot|new-1|depth": "name_of_the_house",
		"plot|new-2|3": "measured_twice", "plot|new-3|name": "name_twice", "plot|new-3|1": "name_twice",
	}
	if got := reasons(in); !maps.Equal(got, want) || len(in.Added) != 2 {
		t.Errorf("added %d, held %v", len(in.Added), got)
	}
	// the letter of a corner is no name for a point either when the sheet does not know the corner
	unknown := *sheet
	unknown.Places = nil
	in = typed(t, garden(t), &unknown, survey.ImportOptions{}, "new-1|name", "A", "new-1|depth", "60")
	if got := reasons(in); got["plot|new-1|depth"] != "name_of_the_house" {
		t.Errorf("an older sheet: %v", got)
	}
}

func TestTheSameLengthAgainChecksNothing(t *testing.T) {
	store := garden(t)
	sheet := printed(t, store)
	typed(t, store, sheet, survey.ImportOptions{Evidence: "first"}, "new-1|name", "S1", "new-1|1|from", "D", "new-1|1", "9,06", "new-1|2|from", "C", "new-1|2", "9,93")
	repeat := func(id, from, to, value string) {
		row := `{"id": "` + id + `", "kind": "distance", "from": "` + from + `", "to": "` + to + `", "value": ` + value + `, "sigma": 10, "source": "survey"}` + "\n"
		if err := store.Append(t.Context(), "observations/2026-12-23-again.jsonl", []byte(row)); err != nil {
			t.Fatal(err)
		}
	}
	repeat("o-again-1", "p-s1", "p-ground-x1", "9070")
	p := point(t, store, "p-s1")
	if !p.Determined || p.Checked {
		t.Fatalf("D twice and C once: %+v", p)
	}
	for _, corner := range open(t, store).Derived.Geometry.Points {
		if corner.ID == "p-ground-x3" {
			repeat("o-again-2", "p-s1", corner.ID, strconv.FormatFloat(math.Hypot(*corner.X-p.At[0], *corner.Y-p.At[1]), 'f', 0, 64))
		}
	}
	if p := point(t, store, "p-s1"); !p.Checked {
		t.Errorf("from a third corner: %+v", p)
	}
}

// A house on a slope: the letter of a corner and nothing but the height beside it.
func TestTheGroundAtACornerOfTheHouse(t *testing.T) {
	store := garden(t)
	in := typed(t, store, printed(t, store), survey.ImportOptions{}, "new-1|name", "d", "new-1|level", "45", "new-2|name", "S1", "new-2|level", "60")
	if len(in.Held) != 0 || len(in.Added) != 2 {
		t.Fatalf("added %d, held %v", len(in.Added), in.Held)
	}
	b := open(t, store).Building
	if o := plot.GroundAt(b, "p-ground-x1"); o == nil || o.Value.Number() != 450 || b.Outside("p-ground-x1") {
		t.Errorf("%+v", o)
	}
	// written down on a day when D was another corner
	sheet := *printed(t, store)
	sheet.Places = map[string]string{"d": "p-ground-x2"}
	in = typed(t, garden(t), &sheet, survey.ImportOptions{}, "new-1|name", "D", "new-1|level", "45")
	if got := reasons(in); got["plot|new-1|level"] != "name_of_the_house" {
		t.Errorf("%v", got)
	}
}
