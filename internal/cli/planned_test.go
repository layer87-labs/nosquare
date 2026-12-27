package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/storage"
)

// A place one level too deep was left out without a word, and the line ended up in the corner of the plot.
func TestPlanWithAFieldNobodyKnowsIsRefused(t *testing.T) {
	house := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(house, os.DirFS("../../examples/detached-house")); err != nil {
		t.Fatal(err)
	}
	const line = `{line: {type: "elec:cable", from: {type: "elec:socket", %s}, to: {type: "elec:socket", storey: s-ground, x: 2000, y: 1000, height: 300}}}`
	plan := func(from string) string { return strings.Replace(line, "%s", from, 1) }
	if code, _, stderr := runMain(t, plan("place: {storey: s-ground, x: 1000, y: 1000, height: 300}"), "planned", "apply", "-", house); code == 0 || !strings.Contains(stderr, "place") {
		t.Errorf("%d %s", code, stderr)
	}
	if code, _, stderr := runMain(t, plan("storey: s-ground, x: 1000, y: 1000, height: 300"), "planned", "apply", "-", house); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	if code, stdout, stderr := runMain(t, "", "planned", "list", house); code != 0 || !strings.Contains(stdout, "1.00 m") {
		t.Errorf("%d %s %s", code, stdout, stderr)
	}
}

// A program reads the JSON, so what a change costs stands there too.
func TestPlanSaysInJSONWhichFieldLosesPanels(t *testing.T) {
	house := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(house, os.DirFS("../../examples/detached-house")); err != nil {
		t.Fatal(err)
	}
	var stdout string
	for _, change := range []string{
		`{panels: {id: e-solar-1, take_away: [[1, 9], [2, 9], [3, 9]]}}`,
		`{panels: {roof: e-roof, plane: south, width: 500, length: 500}}`,
		`{panels: {id: e-solar-1, put_back: [[1, 9], [2, 9], [3, 9]]}}`,
	} {
		if strings.Contains(stdout, "losses") {
			t.Errorf("nothing was lost: %s", stdout)
		}
		code, out, stderr := runMain(t, change, "planned", "apply", "-json", "-", house)
		if code != 0 {
			t.Fatalf("%d %s", code, stderr)
		}
		stdout = out
	}
	var answer struct {
		Created []string
		Losses  []struct {
			ID            string
			Before, After int
		}
	}
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatal(err)
	}
	if len(answer.Created) != 1 || len(answer.Losses) != 1 || answer.Losses[0].ID == "e-solar-1" || answer.Losses[0].Before == 0 || answer.Losses[0].After >= answer.Losses[0].Before {
		t.Errorf("%s", stdout)
	}
}

// What somebody named a thing must neither move the cursor nor look like a line of the program.
func TestControlCharactersInNamesAreNotPrinted(t *testing.T) {
	house := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(house, os.DirFS("../../examples/detached-house")); err != nil {
		t.Fatal(err)
	}
	const odd = `\e[2J\u202Eevil\u009b1m\nstored\u2028x`
	for file, name := range map[string]string{"solar.yaml": `name: "Solar panels south"`, "roof.yaml": `name: "Window south"`} {
		path := filepath.Join(house, "model", "elements", file)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), name) {
			t.Fatalf("no %s in %s", name, file)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), name, `name: "`+odd+`"`, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	clean := func(what, text string) {
		t.Helper()
		if strings.ContainsAny(text, "\x1b\u202e\u009b\u2028") || strings.Contains(text, "\nstored x") {
			t.Errorf("%s: %q", what, text)
		}
	}
	code, stdout, stderr := runMain(t, "", "planned", "list", "-lang", "en", house)
	if code != 0 || !strings.Contains(stdout, "[2Jevil1m stored x") {
		t.Errorf("%d %q %s", code, stdout, stderr)
	}
	clean("list", stdout)
	// a refusal names the window
	code, _, stderr = runMain(t, `{panels: {id: e-solar-1, move: {panels: [[1, 6]], right: 400}}}`, "planned", "apply", "-lang", "en", "-", house)
	if code == 0 || !strings.Contains(stderr, "evil1m stored x") {
		t.Errorf("%d %q", code, stderr)
	}
	clean("refusal", stderr)
}

// A text of several lines keeps them.
func TestIndentedKeepsLines(t *testing.T) {
	if got := printable(indented("one\ntwo\tx\x07")); got != "     one\n     two\tx" {
		t.Errorf("%q", got)
	}
}

// Names in Persian and emoji of several parts need characters that nobody sees.
func TestNamesKeepWhatTheirWritingNeeds(t *testing.T) {
	const name = "می\u200cخواهم 👩\u200d🚒"
	if got := printable([]string{name + "\u202e", "\u200d"}); got != name+"\n" {
		t.Errorf("%q", got)
	}
}

// Threat: a line of unknown length is bought or drilled as one of 0.00 m, and nobody hears of the windows that the panels
// do not go around.
func TestPlanSaysWhatNobodyKnowsWithoutTheHeightOfAStorey(t *testing.T) {
	house := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(house, os.DirFS("../../examples/detached-house")); err != nil {
		t.Fatal(err)
	}
	survey := filepath.Join(house, "observations", "plan.jsonl")
	data, err := os.ReadFile(survey)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, l := range strings.SplitAfter(string(data), "\n") {
		if !strings.Contains(l, `"to": "s-upper"`) {
			kept = append(kept, l)
		}
	}
	if err := os.WriteFile(survey, []byte(strings.Join(kept, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	const line = `{line: {type: "elec:cable", from: {type: "elec:socket", storey: s-ground, x: 2000, y: 2000, height: 300}, to: {type: "elec:socket", storey: s-upper, x: 5000, y: 3000, height: 300}}}`
	if code, _, stderr := runMain(t, line, "planned", "apply", "-", house); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	code, stdout, stderr := runMain(t, "", "planned", "list", house)
	if code != 0 || strings.Contains(stdout, " 0.00 m") {
		t.Errorf("%d %s %s", code, stdout, stderr)
	}
	for _, want := range []string{"length not known", "1.00 pcs Cable, length not known", "panels may lie on it: Window bath", "was compared with nothing"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("does not say %q: %s", want, stdout)
		}
	}
}

// What somebody read off the cable of a shutter motor stands in the list; a text that nobody can read counts as none.
func TestTheListRepeatsWhatIsKnownOfACable(t *testing.T) {
	t.Parallel()
	root := house(t, "detached-house")
	run := func(stdin string, args ...string) string {
		t.Helper()
		code, stdout, stderr := runMain(t, stdin, args...)
		if code != 0 {
			t.Fatalf("%q: %d %s", args, code, stderr)
		}
		return stdout
	}
	run("", "prop", "set", "op-kitchen-south", "core.shutter=roller", "core.shutter_cable=black 4 x 1.5", "core.shutter_motor=10 Nm", root)
	run(`{line: {type: "elec:cable", from: {type: "elec:socket", storey: s-ground, x: 1000, y: 1000, height: 300}, to: {type: "elec:shutter_motor", opening: op-kitchen-south}}}`, "planned", "apply", "-", root)
	if out := run("", "planned", "list", root); !strings.Contains(out, " black 4 x 1.5  ") || !regexp.MustCompile(`(?m)^n-\S+  Shutter motor .*  10 Nm$`).MatchString(out) {
		t.Error(out)
	}
	files, err := filepath.Glob(filepath.Join(root, "observations", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if err := os.WriteFile(file, []byte(strings.ReplaceAll(mustRead(t, file), "black 4 x 1.5", "\u200b\u2060")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out := run("", "prop", "list", "op-kitchen-south", "--lang", "en", root); !strings.Contains(out, "Cable of the shutter motor as given: not recorded\n") {
		t.Error(out)
	}
}

// Threat: a line that is there is lost in the one row for all that a planned line meets.
func TestWhatAPlannedLineMeetsIsOneRowThatNamesAll(t *testing.T) {
	root := house(t, "terraced-house")
	code, stdout, stderr := runMain(t, "", "planned", "list", root)
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	store, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	b, err := building.Load(t.Context(), store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	houses.Sound(t, r)
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	rows, meets := map[string]string{}, 0
	for l := range strings.Lines(stdout) {
		if text, ids, ok := strings.Cut(strings.TrimSuffix(l, ")\n"), " ("); ok && strings.HasPrefix(l, "the planned line ") {
			line, others, _ := strings.Cut(ids, ", ")
			kind := strings.Fields(text)[3]
			if rows[kind+" "+line] != "" {
				t.Errorf("two rows for %s %s", kind, line)
			}
			rows[kind+" "+line] = ", " + others + ","
		}
	}
	for _, f := range found {
		kind := map[string]string{"planned_crosses_line": "touches", "planned_near_line": "comes"}[f.Rule]
		if kind == "" {
			continue
		}
		meets++
		row := rows[kind+" "+f.Objects[0]]
		if !strings.Contains(row, ", "+f.Objects[1]+",") && !strings.Contains(row, ", "+f.Objects[1]+" ") {
			t.Errorf("%v is missing: %q", f.Objects, row)
		}
	}
	if meets < 20 {
		t.Errorf("only %d hints: the example shows nothing", meets)
	}
}
