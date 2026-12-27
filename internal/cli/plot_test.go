package cli

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

type plotOutput struct {
	ID       string
	Point    *plot.Survey
	Corners  []plot.Corner
	Points   []plot.Survey
	Elements []struct {
		ID, Type string
		Area     float64 `json:"area_m2"`
		Length   float64 `json:"length_mm"`
	}
	Held   []survey.Held
	Errors []struct{ Code string }
}

// plotText is what a person reads.
func plotText(t *testing.T, args ...string) string {
	t.Helper()
	var out, errs strings.Builder
	if code := Main(t.Context(), args, Streams{In: strings.NewReader(""), Out: &out, Err: &errs}); code != 0 {
		t.Fatalf("%v: %d %s", args, code, errs.String())
	}
	return out.String() + errs.String()
}

func plotCall(t *testing.T, want int, args ...string) plotOutput {
	t.Helper()
	var out, errs strings.Builder
	code := Main(t.Context(), append(args, "--json"), Streams{In: strings.NewReader(""), Out: &out, Err: &errs})
	var o plotOutput
	if err := json.Unmarshal([]byte(out.String()), &o); err != nil || code != want {
		t.Fatalf("%v: %d %v\n%s%s", args, code, err, out.String(), errs.String())
	}
	return o
}

func TestSurveyAPlotFromNothing(t *testing.T) {
	t.Parallel()
	root := house(t, "terraced-house")
	corners := plotCall(t, 0, "plot", "list", root).Corners
	if len(corners) != 4 || corners[0].Mark != "A" || corners[3].Point != "p-ground-x1" || corners[3].At != [2]float64{0, 0} {
		t.Fatalf("corners: %+v", corners)
	}
	c, d := corners[2].At, corners[3].At
	from := func(x, y float64) []string {
		way := func(p [2]float64) string { return strings.ReplaceAll(metres(math.Hypot(x-p[0], y-p[1])), " ", "") }
		return []string{"--from", "D=" + way(d), "--from", "C=" + way(c)}
	}
	// two distances: a place in front of the house, not in it, that nothing checks yet
	one := plotCall(t, 0, append([]string{"plot", "point", "Birke Süd", root}, from(1000, -4000)...)...).Point
	if one == nil || one.ID != "p-birke-sued" || !one.Determined || one.Checked || math.Hypot(one.At[0]-1000, one.At[1]+4000) > 20 {
		t.Fatalf("two distances: %+v", one)
	}
	// along the wall D-C and away from it is the same place, and checks it
	two := plotCall(t, 0, "plot", "point", "birke süd", root, "--line", "D,C", "--along", "1m", "--out", "4m", "--below-floor", "20cm", "--depth", "60cm").Point
	if !two.Checked || !two.Level || math.Hypot(two.At[0]-1000, two.At[1]+4000) > 20 {
		t.Errorf("along a wall: %+v", two)
	}
	for name, x := range map[string]float64{"S1": 0, "S2": 5000} {
		plotCall(t, 0, append([]string{"plot", "point", name, root, "--kind", "boundary_stone"}, from(x, -9000)...)...)
	}
	plotCall(t, 0, "plot", "boundary", "D,C,S2,S1", root, "--name", "Front garden")
	fence := plotCall(t, 0, "plot", "add", "fence", root, "--name", "Street fence", "--points", "S1,S2", "--height", "1.1m").ID
	tree := plotCall(t, 0, "plot", "add", "tree", root, "--points", "Birke Süd", "--crown", "~3m").ID
	if fence != "e-street-fence" || tree != "e-tree" {
		t.Errorf("ids: %s %s", fence, tree)
	}
	after := plotCall(t, 0, "plot", "list", root)
	if len(after.Points) != 3 || len(after.Elements) != 2 || math.Abs(after.Elements[0].Length-5000) > 30 {
		t.Errorf("list: %+v", after)
	}

	for _, wrong := range [][]string{
		{"plot", "point", "X", root, "--from", "Z=3m"},
		{"plot", "point", "X", root, "--line", "S1,S2", "--out", "3m"},
		{"plot", "point", "X", root, "--along", "3m"},
		{"plot", "point", "A", root, "--from", "D=3m"}, // a corner of the house
		{"plot", "add", "castle", root, "--points", "S1"},
		{"plot", "add", "lawn", root, "--points", "S1,S2"},
		{"plot", "add", "tree", root},
	} {
		before, _ := os.ReadFile(filepath.Join(root, plot.File))
		if o := plotCall(t, 2, wrong...); len(o.Errors) == 0 {
			t.Errorf("%v: no error", wrong)
		}
		if now, _ := os.ReadFile(filepath.Join(root, plot.File)); string(now) != string(before) {
			t.Errorf("%v has changed the model", wrong)
		}
	}
}

// Threat: a corner that was only estimated is said to fit two places.
func TestAnEstimatedPointIsNotAmbiguous(t *testing.T) {
	root := house(t, "terraced-house")
	said := plotText(t, "plot", "point", "S1", root, "--line", "D,C", "--along", "~4m", "--right", "~9m", "--source", "assumption")
	if !strings.Contains(said, "S1: the place is estimated, about ±") || strings.Contains(said, "two places") {
		t.Error(said)
	}
}

func TestAPlotOnASlope(t *testing.T) {
	t.Parallel()
	root := house(t, "terraced-house")
	if id := plotCall(t, 0, "plot", "point", "D", root, "--below-floor", "45cm").ID; id != "p-ground-x1" {
		t.Error(id)
	}
	for name, at := range map[string][3]string{"E1": {"6m", "6m", "90cm"}, "E2": {"9m", "6m", "90cm"}, "E3": {"9m", "1m", "40cm"}, "E4": {"6m", "1m", "40cm"},
		"W1": {"0m", "8m", "0cm"}, "W2": {"5m", "8m", "0cm"}, "F1": {"0m", "8.3m", "80cm"}, "F2": {"5m", "8.3m", "80cm"}} {
		plotCall(t, 0, "plot", "point", name, root, "--line", "D,C", "--along", at[0], "--right", at[1], "--below-floor", at[2])
	}
	plotCall(t, 0, "plot", "add", "garden-wall", root, "--points", "W1,W2", "--foot", "F1,F2")
	stairs := plotCall(t, 0, "plot", "add", "steps", root, "--points", "F1,F2,W2,W1", "--steps", "4").ID
	for since, code := range map[string]int{today(): 2, "2999-01-01": 2} { // the corners were measured today
		plotCall(t, code, "prop", "set", stairs, "site.since="+since, root)
	}
	drive := plotCall(t, 0, "plot", "add", "driveway", root, "--points", "E1,E2,E3,E4").ID
	planned := plotCall(t, 0, "plot", "fall", drive, root, "--from", "E4", "--to", "E1", "--percent", "2.5").ID
	if planned == drive || planned == "" {
		t.Fatal("the driveway that is there was changed:", planned)
	}
	read := func() string {
		data, _ := os.ReadFile(filepath.Join(root, plot.File))
		return string(data)
	}
	if text := read(); !strings.Contains(text, "foot:") || !strings.Contains(text, "site.steps: 4") || !strings.Contains(text, "fall: 2.5") {
		t.Error(text)
	}
	plotCall(t, 0, "plot", "built", planned, root, "--since", "2026-06-01")
	if text := read(); strings.Count(text, "removed") != 1 || !strings.Contains(text, "since: \"2026-06-01\"") {
		t.Error(text)
	}
	shafts := filepath.Join(root, "model", "systems", "shafts.yaml")
	if err := errors.Join(os.MkdirAll(filepath.Dir(shafts), 0o755), os.WriteFile(shafts, []byte(`system: {id: "sys-shafts", type: "plumb:drainage", name: "Shafts"}
nodes:
  - {id: "n-shaft", type: "plumb:inspection_chamber", placement: {host: {point: "p-e1"}}, ports: [{id: "in", role: "in"}], state: "planned"}
segments: []
`), 0o600)); err != nil {
		t.Fatal(err)
	}
	if said := plotText(t, "plot", "built", "n-shaft", root); !strings.Contains(said, "its cover") || strings.Contains(said, "new ground") {
		t.Errorf("%q", said)
	}
	second := plotCall(t, 0, "plot", "fall", planned, root, "--from", "E4", "--to", "E1", "--percent", "3").ID
	for _, wrong := range [][]string{
		{"plot", "point", "D", root, "--below-floor", "45cm", "--depth", "60cm"},
		{"plot", "add", "lawn", root, "--points", "E1,E2,E3", "--steps", "3"},
		{"plot", "add", "lawn", root, "--points", "E1,E2,E3", "--foot", "F1,F2"},
		{"plot", "add", "steps", root, "--points", "W1,W2,F2,F1", "--steps", "4"}, // there are steps on these points
		{"plot", "fall", drive, root, "--from", "E1", "--to", "E1", "--percent", "2"},
		{"plot", "fall", "e-nothing", root, "--from", "E1", "--to", "E4", "--percent", "2"},
		{"plot", "built", drive, root},
		{"plot", "built", second, root, "--since", "2999-01-01"},
		{"plot", "built", second, root}, // measured today: before or after the work?
		{"plot", "built", second, root, "--measured", "before"},
	} {
		before := read()
		if o := plotCall(t, 2, wrong...); len(o.Errors) == 0 || read() != before {
			t.Errorf("%v: %v", wrong, o.Errors)
		}
	}
}

// Somebody digs by the depth: 0.8 could be metres or centimetres.
func TestLengthOutdoorsNeedsItsUnit(t *testing.T) {
	root := house(t, "terraced-house")
	var out, errs strings.Builder
	code := Main(t.Context(), []string{"plot", "point", "S1", root, "--depth", "0.8"}, Streams{In: strings.NewReader(""), Out: &out, Err: &errs})
	if code != 2 || !strings.Contains(errs.String(), "needs its unit") {
		t.Errorf("%d %s", code, errs.String())
	}
}

func TestSheetForOutdoors(t *testing.T) {
	t.Parallel()
	root := house(t, "terraced-house")
	pdf := filepath.Join(root, "outdoors.pdf")
	code, sheet := call(t, "plan", root, "--plot", "-o", pdf, "--date", date, "--lang", "de")
	if code != 0 {
		t.Fatalf("plan: %d", code)
	}
	values := filepath.Join(root, "values.json")
	fill := func(text string) {
		if err := os.WriteFile(values, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// metres with a comma, a point measured from a new one, an unknown corner, and a depth in cm
	fill(`{"plot|new-1|name": "S1", "plot|new-1|1|from": "d", "plot|new-1|1": "9,06", "plot|new-1|2|from": "C", "plot|new-1|2": "9,93",
		"plot|new-1|level": "18",
		"plot|new-2|name": "W1", "plot|new-2|1|from": "S1", "plot|new-2|1": "4", "plot|new-2|2|from": "D", "plot|new-2|2": "6,4", "plot|new-2|depth": "60",
		"plot|new-2|3|from": "Q", "plot|new-2|3": "5",
		"plot|new-3|1|from": "A", "plot|new-3|1": "7", "notes|plot": "W1 is the hose tap"}`)
	args := []string{"obs", "import", root, "--values", values, "--sheet", sheet.Sheet, "--date", date}
	_, dry := call(t, append(args, "--dry-run")...)
	if _, err := os.Stat(filepath.Join(root, plot.File)); err == nil || len(dry.Rows) != 7 {
		t.Errorf("a dry run writes: %v, %d rows", err, len(dry.Rows))
	}
	_, in := call(t, args...)
	reasons := map[string]string{}
	for _, h := range in.Held {
		reasons[h.Key] = h.Reason
	}
	if len(in.Added) != 7 || len(reasons) != 2 || reasons["plot|new-2|3"] != "unknown_point" || reasons["plot|new-3|1"] != "point_without_name" {
		t.Errorf("added %d, held %v", len(in.Added), reasons)
	}
	found := 0
	for _, r := range in.Rows {
		if r["kind"] == "distance" && r["from"] == "p-ground-x1" && r["to"] == "p-s1" && r["value"] == 9060.0 ||
			r["kind"] == "dimension" && r["value"] == 600.0 && r["target"] == "p-w1" ||
			r["kind"] == "level_transfer" && r["value"] == 180.0 && r["from"] == "p-s1" {
			found++
		}
	}
	if found != 3 {
		t.Errorf("rows: %v", in.Rows)
	}
	// measured again from the command line, the level replaces the one of the sheet instead of standing beside it
	plotCall(t, 0, "plot", "point", "S1", root, "--below-floor", "50cm")
	store, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	b, err := building.Load(t.Context(), store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var levels []float64
	for _, o := range b.Plot.Observations {
		if o.Kind == observation.LevelTransfer {
			levels = append(levels, o.Value[0])
		}
	}
	if len(levels) != 1 || levels[0] != 500 {
		t.Errorf("levels at S1: %v", levels)
	}
	list := plotCall(t, 0, "plot", "list", root)
	if len(list.Points) != 2 || list.Points[0].At == nil || list.Points[0].At[1] > -8000 {
		t.Fatalf("points: %+v", list.Points)
	}
	if _, again := call(t, args...); len(again.Added) != 0 {
		t.Errorf("the same file again: %v", again.Added)
	}
	// the next sheet names the corners to measure from; a value far from the expected one is held
	code, next := call(t, "plan", root, "--plot", "-o", pdf, "--date", date)
	if code != 0 || next.Sheet == sheet.Sheet {
		t.Fatalf("second sheet: %d %s", code, next.Sheet)
	}
	record, err := os.ReadFile(filepath.Join(root, "sheets", next.Sheet+".json"))
	if err != nil || !strings.Contains(string(record), `"name": "plot|p-s1|1"`) {
		t.Fatalf("the point is not asked for: %v", err)
	}
	fill(`{"plot|p-s1|1": "19,00"}`)
	if _, off := call(t, "obs", "import", root, "--values", values, "--sheet", next.Sheet, "--date", date); len(off.Held) != 1 || off.Held[0].Expected == nil {
		t.Errorf("a mistake: %+v", off.Held)
	}
}

func TestAPlannedDrivewayLeavesTheOldOneItsArea(t *testing.T) {
	t.Parallel()
	root := house(t, "terraced-house")
	for name, at := range map[string]string{"E1": "1", "E2": "4"} {
		plotCall(t, 0, "plot", "point", name, root, "--line", "D,C", "--along", at+"m", "--out", "1m")
		plotCall(t, 0, "plot", "point", name+"b", root, "--line", "D,C", "--along", at+"m", "--out", "6m")
	}
	old := plotCall(t, 0, "plot", "add", "driveway", root, "--points", "E1,E2,E2b,E1b").ID
	plotCall(t, 0, "plot", "add", "path", root, "--points", "E1,E2,E2b,E1b", "--planned")
	for _, e := range plotCall(t, 0, "plot", "list", root).Elements {
		if e.ID == old && math.Abs(e.Area-15) > 0.05 {
			t.Errorf("%v m² are left of the old one", e.Area)
		}
	}
}
