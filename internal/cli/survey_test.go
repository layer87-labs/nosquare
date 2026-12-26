package cli

// Sheet -> filled file -> observations -> contradictions, on the terraced house without its survey.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

const (
	date = "2026-12-23"
	side = "distance|p-parlour-1|p-parlour-2"
)

type output struct {
	Remarks     []string
	Sheet       string
	Added       []string
	Unchanged   []string
	Held        []survey.Held
	Readings    []survey.Reading
	Rows        []map[string]any
	Findings    []survey.Finding
	Expected    []survey.SheetField
	Room        string
	Assign      []survey.Assignment `json:"assignments"`
	Ambiguous   []survey.Undecided
	Unassigned  []survey.Undecided
	Point       string
	Measure     []string
	Element     string
	Along       float64 `json:"along_mm"`
	Errors      []struct{ Code string }
	Handwriting bool
}

func call(t *testing.T, args ...string) (int, output) {
	t.Helper()
	var out, errs bytes.Buffer
	code := Main(context.Background(), append(args, "--json"), Streams{In: strings.NewReader(""), Out: &out, Err: &errs})
	var o output
	if err := json.Unmarshal(out.Bytes(), &o); err != nil {
		t.Fatalf("%v: %v\n%s%s", args, err, out.String(), errs.String())
	}
	return code, o
}

func house(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	if err := os.CopyFS(root, os.DirFS("../../examples/"+name)); err != nil {
		t.Fatal(err)
	}
	return root
}

// truth is what the surveyor of the example measured, as it would be written on the sheet: cm with a comma.
func truth(t *testing.T) map[string]string {
	t.Helper()
	store, err := storage.OpenDir("../../examples/terraced-house")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	b, err := building.Load(context.Background(), store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	sum, count := map[string]float64{}, map[string]float64{}
	for _, o := range b.Observations {
		if key := survey.KeyOf(b, o); key != "" && o.Source == "survey" && len(o.Value) == 1 {
			sum[key] += o.Value[0]
			count[key]++
		}
	}
	out := map[string]string{}
	for k, v := range sum {
		out[k] = strings.ReplaceAll(strconv.FormatFloat(v/count[k]/10, 'f', 1, 64), ".", ",")
	}
	return out
}

func unmeasured(t *testing.T) string {
	t.Helper()
	root := house(t, "terraced-house")
	for _, gone := range []string{"observations/2026-01-10-a.jsonl", "derived"} {
		if err := os.RemoveAll(filepath.Join(root, gone)); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func makeSheet(t *testing.T, root string, args ...string) (string, []string) {
	t.Helper()
	target := filepath.Join(root, "sheet.pdf")
	code, out := call(t, append([]string{"plan", root, "-o", target, "--date", date}, args...)...)
	if code != 0 {
		t.Fatalf("plan: %d %+v", code, out)
	}
	data, err := os.ReadFile(filepath.Join(root, "sheets", out.Sheet+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var record survey.Sheet
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range record.Fields {
		if !strings.HasPrefix(f.Name, "notes|") && !strings.HasPrefix(f.Name, "found|") { // neither is a measurement
			names = append(names, f.Name)
		}
	}
	return target, names
}

// fill writes values into the fields of a sheet the way a viewer does: as an incremental update.
func fill(t *testing.T, source, target string, values map[string]string) {
	t.Helper()
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	update := bytes.Clone(data)
	for name, value := range values {
		object := regexp.MustCompile(`(?m)^(\d+) 0 obj\n(<</Type /Annot [^\n]*/T \(` + regexp.QuoteMeta(name) + `\)[^\n]*)>>$`)
		found := object.FindAllSubmatch(update, -1)
		if found == nil {
			t.Fatalf("no field %s", name)
		}
		last := found[len(found)-1]
		update = fmt.Appendf(update, "\n%s 0 obj\n%s /V (%s)>>\nendobj\n", last[1], last[2], value)
	}
	if err := os.WriteFile(target, update, 0o644); err != nil {
		t.Fatal(err)
	}
}

func pick(values map[string]string, names []string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		if v, ok := values[n]; ok {
			out[n] = v
		}
	}
	return out
}

func errorsIn(findings []survey.Finding) (out []string) {
	for _, f := range findings {
		if f.Severity == "error" {
			out = append(out, f.Where)
		}
	}
	return out
}

func TestSheetNamesEveryMeasurementOnce(t *testing.T) {
	root := unmeasured(t)
	_, names := makeSheet(t, root, "--priority", "3")
	store, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	c, err := survey.Open(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for k := range c.Items {
		want = append(want, k)
	}
	slices.Sort(want)
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("%d fields, %d items", len(names), len(want))
	}
}

func TestPriorityAndRoomsLimitTheSheet(t *testing.T) {
	_, names := makeSheet(t, unmeasured(t), "--priority", "1", "--rooms", "Washroom")
	var sides, openings []string
	for _, n := range names {
		switch {
		case strings.HasPrefix(n, "distance|p-washroom-") && !strings.Contains(n, "-j"):
			sides = append(sides, strings.ReplaceAll(strings.TrimPrefix(n, "distance|"), "p-washroom-", ""))
		case strings.HasPrefix(n, "opening|"):
			openings = append(openings, strings.TrimPrefix(n, "opening|"))
		case strings.HasPrefix(n, "level|"):
			t.Error("priority 1 asks for", n)
		}
	}
	slices.Sort(openings)
	if want := []string{"3|4", "2|3", "1|2", "1|4", "2|4", "1|3"}; !slices.Equal(sides, want) {
		t.Errorf("sides and diagonals %v", sides)
	}
	want := []string{"op-washroom-door|height", "op-washroom-door|thickness", "op-washroom-door|thickness_b",
		"op-washroom|height", "op-washroom|sill", "op-washroom|thickness"}
	if !slices.Equal(openings, want) {
		t.Errorf("openings %v", openings)
	}
}

func TestRoundTripSupersedeAndIdempotence(t *testing.T) {
	t.Parallel()
	root, known := unmeasured(t), truth(t)
	sheet, names := makeSheet(t, root)
	filled := filepath.Join(root, "filled.pdf")
	values := pick(known, names)
	fill(t, sheet, filled, values)
	code, out := call(t, "obs", "import", filled, root, "--date", date)
	if code != 0 || len(out.Held) != 0 || errorsIn(out.Findings) != nil || len(out.Added) != len(values) || len(values) <= 200 {
		t.Fatalf("code %d, held %v, errors %v, added %d of %d", code, out.Held, errorsIn(out.Findings), len(out.Added), len(values))
	}
	code, again := call(t, "obs", "import", filled, root, "--date", date)
	if code != 0 || len(again.Added) != 0 || len(again.Unchanged) != len(out.Added) {
		t.Errorf("again: %d, added %d, unchanged %d", code, len(again.Added), len(again.Unchanged))
	}
	changed := filepath.Join(root, "changed.pdf")
	fill(t, filled, changed, map[string]string{side: "319,0"})
	_, third := call(t, "obs", "import", changed, root, "--date", date)
	if len(third.Rows) != 1 || third.Rows[0]["value"] != 3190.0 || third.Rows[0]["supersedes"] == nil {
		t.Errorf("third: %v", third.Rows)
	}
}

func TestTransposedDigitsAreReported(t *testing.T) {
	t.Parallel()
	root, known := unmeasured(t), truth(t)
	sheet, names := makeSheet(t, root)
	values := pick(known, names)
	if values[side] != "318,0" {
		t.Fatal(values[side])
	}
	values[side] = "310,8" // 3180 with two digits swapped, close enough to pass the plausibility window
	filled := filepath.Join(root, "filled.pdf")
	fill(t, sheet, filled, values)
	code, out := call(t, "obs", "import", filled, root, "--date", date)
	if where := errorsIn(out.Findings); code != 1 || !slices.Contains(where, "Parlour wall 3–4") {
		t.Fatalf("code %d, findings %+v", code, out.Findings)
	}
	target, again := makeSheet(t, root, "--missing-only")
	i := slices.IndexFunc(again, func(n string) bool { return strings.HasPrefix(n, side+"#") })
	if i < 0 {
		t.Fatalf("the sheet does not ask to measure %s again: %v", side, again)
	}
	second := filepath.Join(root, "again.pdf")
	fill(t, target, second, map[string]string{again[i]: "318,0"})
	code, fixed := call(t, "obs", "import", second, root, "--date", date)
	_, replaced, _ := strings.Cut(again[i], "#")
	if code != 0 || len(fixed.Rows) != 1 || fixed.Rows[0]["supersedes"] != replaced || errorsIn(fixed.Findings) != nil {
		t.Errorf("code %d, rows %v, findings %+v", code, fixed.Rows, fixed.Findings)
	}
}

func valuesFile(t *testing.T, root, json string) string {
	t.Helper()
	path := filepath.Join(root, "values.json")
	if err := os.WriteFile(path, []byte(json), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func importValues(t *testing.T, root, values string, args ...string) (int, output) {
	t.Helper()
	return call(t, append([]string{"obs", "import", "--values", valuesFile(t, root, values), root, "--date", date}, args...)...)
}

func column(rows []map[string]any, key string) (out []any) {
	for _, r := range rows {
		out = append(out, r[key])
	}
	return out
}

// Once a room has measurements the sheet asks only for what is still missing.
func TestASheetForAPartlyMeasuredRoomAsksOnlyWhatIsMissing(t *testing.T) {
	root := unmeasured(t)
	_, all := makeSheet(t, root, "--rooms", "r-washroom")
	_, out := call(t, "obs", "parse", "Washroom: 143, 288, 148, 289", root)
	measured := map[string]string{}
	for _, a := range out.Assign {
		measured[a.Key] = fmt.Sprintf("%g", *a.Value/10)
	}
	values, err := json.Marshal(measured)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := importValues(t, root, string(values)); code != 0 {
		t.Fatal(code, out)
	}
	_, rest := makeSheet(t, root, "--rooms", "r-washroom")
	for key := range measured {
		if !slices.Contains(all, key) || slices.Contains(rest, key) {
			t.Errorf("%s: asked before %t, after %t", key, slices.Contains(all, key), slices.Contains(rest, key))
		}
	}
	if len(measured) != 4 || len(rest) == 0 || len(rest) >= len(all)-4 {
		t.Errorf("%d measured, %d asked before, %d after", len(measured), len(all), len(rest))
	}
}

func TestImplausibleValuesAreHeld(t *testing.T) {
	root := unmeasured(t)
	values := `{"` + side + `": "31,8", "distance|p-parlour-2|p-parlour-3": "404"}`
	code, out := importValues(t, root, values)
	var held []string
	for _, h := range out.Held {
		held = append(held, fmt.Sprintf("%s %g", h.Reason, *h.Read))
	}
	if code != 1 || len(out.Added) != 0 || !slices.Equal(held, []string{"unit 318", "swapped_digits 4040"}) {
		t.Errorf("code %d, added %v, held %v", code, out.Added, held)
	}
	_, out = importValues(t, root, values, "--confirm", side, "--dry-run")
	if got := column(out.Rows, "value"); !slices.Equal(got, []any{318.0}) {
		t.Errorf("confirmed one: %v", got)
	}
	_, out = importValues(t, root, values, "--confirmed")
	if got := column(out.Rows, "value"); !slices.Equal(got, []any{318.0, 4040.0}) {
		t.Errorf("confirmed all: %v", got)
	}
}

func TestMetresOnASheetInCentimetres(t *testing.T) {
	_, out := importValues(t, unmeasured(t), `{"`+side+`": "3,18", "distance|p-parlour-2|p-parlour-3": "4,4",
		"distance|p-parlour-3|p-parlour-4": "3,2", "height|p-parlour-1": "2,45"}`)
	var got []string
	for _, r := range out.Readings {
		got = append(got, fmt.Sprintf("%g %s", *r.Value, r.Note))
	}
	want := []string{"3180 read as metres", "4400 read as metres", "3200 read as metres", "2450 read as metres"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestBlockedApproximateAndMark(t *testing.T) {
	root, known := unmeasured(t), truth(t)
	const d13, d24 = "distance|p-washroom-1|p-washroom-3", "distance|p-washroom-2|p-washroom-4"
	const s12 = "distance|p-washroom-1|p-washroom-2"
	values := `{"` + s12 + `": "~ ` + known[s12] + `", "` + d13 + `": "b", "` + d24 + `": "300 b"}`
	code, out := importValues(t, root, values)
	if code != 0 || !slices.Equal(column(out.Rows, "kind"), []any{"distance", "skip", "note"}) ||
		out.Rows[0]["sigma"] != 30.0 || out.Rows[2]["value"] != 3000.0 {
		t.Fatalf("code %d, rows %v", code, out.Rows)
	}
	_, names := makeSheet(t, root)
	if slices.Contains(names, d13) || slices.Contains(names, d24) {
		t.Error("blocked diagonals are asked for again")
	}
	code, mark := call(t, "point", "add", root, "--room", "washroom", "--wall", "1-2", "--at", "50", "--to", "3",
		"--date", date)
	if code != 0 || mark.Point != "p-washroom-mark-1" ||
		!slices.Equal(mark.Measure, []string{"p-washroom-mark-1", "p-washroom-2"}) {
		t.Fatalf("code %d, %+v", code, mark)
	}
	_, names = makeSheet(t, root, "--missing-only")
	if !slices.Contains(names, "distance|p-washroom-2|p-washroom-mark-1") {
		t.Error("the diagonal from the mark is not asked for")
	}
}

func TestValueTakenBetweenOtherThings(t *testing.T) {
	root := unmeasured(t)
	entry := func(value, to string) string {
		return `{"` + side + `": {"value": "` + value + `", "from": "2", "to": "` + to + `"}}`
	}
	code, out := importValues(t, root, entry("150", "wall:3-4"))
	if code != 1 || len(out.Held) != 1 || out.Held[0].Reason != "implausible" {
		t.Errorf("code %d, held %v", code, out.Held)
	}
	// sheet corners count clockwise from the top left: corner 2 is the third point of the model ring
	_, out = importValues(t, root, entry("440", "wall:3-4"))
	if len(out.Rows) != 1 || out.Rows[0]["kind"] != "offset" || out.Rows[0]["at"] != "p-parlour-3" || out.Rows[0]["value"] != 4400.0 {
		t.Errorf("rows %v", out.Rows)
	}
	_, out = importValues(t, root, entry("440", "3"))
	if len(out.Rows) != 1 || out.Rows[0]["from"] != "p-parlour-3" || out.Rows[0]["to"] != "p-parlour-2" {
		t.Errorf("rows %v", out.Rows)
	}
}

func TestPhotoAndFlattenedSheetAreReadByEye(t *testing.T) {
	root := unmeasured(t)
	_, names := makeSheet(t, root, "--rooms", "washroom")
	for name, content := range map[string]string{
		"photo.jpg": "jpeg",
		"flat.pdf":  "%PDF-1.7\n1 0 obj <</Type /Catalog /Pages 2 0 R>> endobj\n2 0 obj <</Type /Pages /Kids []>> endobj\ntrailer <</Root 1 0 R>>\n",
	} {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		code, out := call(t, "obs", "import", path, root)
		var expected []string
		number := 0
		for _, f := range out.Expected {
			if !strings.HasPrefix(f.Name, "notes|") && !strings.HasPrefix(f.Name, "found|") { // neither is a measurement
				expected = append(expected, f.Name)
			}
			if f.Name == "distance|p-washroom-1|p-washroom-2" {
				number = f.Number
			}
		}
		if code != 3 || !out.Handwriting || !slices.Equal(expected, names) {
			t.Fatalf("%s: code %d, %+v", name, code, out)
		}
		_, done := importValues(t, root, `{"`+strconv.Itoa(number)+`": "148"}`, "--dry-run")
		if len(done.Rows) != 1 || done.Rows[0]["value"] != 1480.0 {
			t.Errorf("by number: %v", done.Rows)
		}
	}
}

func TestSheetOfAnotherBuildingIsRefused(t *testing.T) {
	sheet, _ := makeSheet(t, unmeasured(t))
	code, out := call(t, "obs", "import", sheet, house(t, "detached-house"))
	if code != 2 || len(out.Errors) == 0 || out.Errors[0].Code != "E_SHEET" {
		t.Errorf("code %d, %+v", code, out.Errors)
	}
}

// A building made before ids were unique, or a copy.
func TestUnknownSheetOfTheSameBuildingIsRefused(t *testing.T) {
	sheet, _ := makeSheet(t, unmeasured(t))
	code, out := call(t, "obs", "import", sheet, unmeasured(t))
	if code != 2 || len(out.Errors) == 0 || out.Errors[0].Code != "E_SHEET" {
		t.Errorf("code %d, %+v", code, out.Errors)
	}
}

func TestDictationOfARoom(t *testing.T) {
	root := unmeasured(t)
	_, out := call(t, "obs", "parse", "Washroom: 143, 288, 148, 289, 318, 328, Höhe 245", root)
	var got []string
	for _, a := range out.Assign {
		got = append(got, fmt.Sprintf("%s %g", a.Label, *a.Value))
	}
	want := []string{"Washroom wall 1–2 1430", "Washroom wall 2–3 2880", "Washroom wall 3–4 1480",
		"Washroom wall 4–1 2890", "Washroom diagonal 1–3 3180", "Washroom diagonal 2–4 3280", "Washroom height at 1 2450"}
	if out.Room != "r-washroom" || len(out.Ambiguous)+len(out.Unassigned) != 0 || !slices.Equal(got, want) {
		t.Fatalf("%s %v %v %v", out.Room, got, out.Ambiguous, out.Unassigned)
	}
	proposal, err := json.Marshal(map[string]any{"values": map[string]any{
		out.Assign[0].Key: map[string]string{"value": "143 cm"}}})
	if err != nil {
		t.Fatal(err)
	}
	code, done := importValues(t, root, string(proposal))
	if code != 0 || len(done.Added) != 1 {
		t.Errorf("code %d, added %v", code, done.Added)
	}
}

func TestChimneyBecomesAnElement(t *testing.T) {
	root := unmeasured(t)
	code, out := call(t, "fixture", "add", root, "--room", "parlour", "--wall", "2-3", "--from-corner", "2",
		"--distance", "310", "--edge", "far", "--width", "59", "--depth", "34", "--date", date)
	if code != 0 || out.Element != "e-chimney-1" || out.Along != 2805 {
		t.Errorf("code %d, %+v", code, out)
	}
}

func TestSkillIsInstalledWithItsVersion(t *testing.T) {
	dir := t.TempDir()
	code, _ := call(t, "skill", "install", dir)
	text, err := os.ReadFile(filepath.Join(dir, ".claude/skills/nosquare/SKILL.md"))
	if code != 0 || err != nil || !strings.Contains(string(text), "version: "+nosquare.Version) {
		t.Errorf("code %d, %v", code, err)
	}
}

func say(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := Main(context.Background(), args, Streams{In: strings.NewReader(""), Out: &out, Err: &errs})
	return code, out.String() + errs.String()
}

func TestOneLanguagePerOutput(t *testing.T) {
	root := unmeasured(t)
	code, text := say(t, "obs", "parse", "nichts zu messen", root)
	if code != 3 {
		t.Errorf("nothing usable: %d %s", code, text)
	}
	_, english := say(t, "status", root, "--lang", "en")
	_, german := say(t, "status", root, "--lang", "de")
	if !strings.Contains(english, "rooms, 0 surveyed") || !strings.Contains(german, "Räume, 0 aufgemessen") ||
		strings.Contains(german, "surveyed") || strings.Contains(german, "next:") {
		t.Errorf("status:\n%s\n%s", english, german)
	}
	code, text = say(t, "check", filepath.Join(root, "nowhere", "at", "all"), "--lang", "de")
	if code != 0 && !strings.Contains(text, "Fehler") && !strings.Contains(text, "weiter:") {
		t.Errorf("%d %s", code, text)
	}
	code, text = say(t, "init", root, "--lang", "de")
	if code != 2 || !strings.Contains(text, "ist schon ein Gebäudeverzeichnis") {
		t.Errorf("init twice: %d %s", code, text)
	}
}

// A drawing names each door on one face. The sheet asks through it all the same, and what is measured places it.
func TestDoorWithOneFaceIsAskedThroughAndTheAnswersPlaceIt(t *testing.T) {
	root := filepath.Join(t.TempDir(), "drawn")
	for _, args := range [][]string{{"init", root}, {"draft", "../../draft/testdata/sheet-a.yaml", root}} {
		if code, text := say(t, args...); code != 0 {
			t.Fatal(code, text)
		}
	}
	_, names := makeSheet(t, root)
	cross := []string{"distance|p-hall-door-far-1|p-hall-door-j2", "distance|p-hall-door-far-b-1|p-living-2"}
	for _, want := range cross {
		if !slices.Contains(names, want) {
			t.Fatal("not asked:", want, names)
		}
	}
	// wall 205 and door 985 wide: 100,6 crosswise, both ways
	values := `{"` + cross[0] + `": "100,6", "` + cross[1] + `": "100,6", "opening|op-hall-door|thickness": "20,5",
		"opening|op-hall-door|thickness_b": "20,5"}`
	if code, out := importValues(t, root, values); code != 0 || len(out.Added) != 4 {
		t.Fatal(code, out)
	}
	_, text := say(t, "check", root)
	if strings.Contains(text, "undetermined: r-hall") {
		t.Error(text)
	}
}

// A real irregularity is confirmed with one command, and check stays quiet about it without a new derive.
func TestConfirmAnUnusualValue(t *testing.T) {
	root := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(root, os.DirFS("../../examples/terraced-house")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "findings.yaml"), []byte("findings: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	say(t, "derive", root)
	_, text := say(t, "check", root)
	start := strings.Index(text, "nosquare confirm ")
	if start < 0 {
		t.Fatal("no line to confirm with:", text)
	}
	id := strings.Fields(text[start:])[2]
	if code, out := say(t, "confirm", id, root, "--by", "owner", "--statement", "it has always been so"); code != 0 {
		t.Fatal(code, out)
	}
	_, after := say(t, "check", root)
	if strings.Contains(after, "nosquare confirm "+id+" ") || strings.Contains(after, "stale_geometry") {
		t.Error(after)
	}
}

// A radiator niche: added from one corner, cut out of the wall, asked again on the sheet, reported when it is deeper
// than the wall.
func TestNicheFromAddingToTheWall(t *testing.T) {
	root := filepath.Join(t.TempDir(), "niche")
	for _, args := range [][]string{{"init", root}, {"draft", "../../draft/testdata/sheet-a.yaml", root}} {
		if code, text := say(t, args...); code != 0 {
			t.Fatal(code, text)
		}
	}
	add := func(wall, from, distance, width, height, sill, depth string) {
		t.Helper()
		if code, text := say(t, "fixture", "add", root, "--type", "core:niche", "--room", "r-living", "--wall", wall,
			"--from-corner", from, "--distance", distance, "--edge", "near", "--width", width, "--height", height,
			"--sill", sill, "--depth", depth); code != 0 {
			t.Fatal(code, text)
		}
	}
	say(t, "derive", root)
	before := wallCubicMetres(t, root)
	add("1b-1", "1", "100", "110", "90", "0", "10")
	say(t, "derive", root)
	// 1,10 m wide, 0,90 m high, 10 cm deep
	if taken := before - wallCubicMetres(t, root); math.Abs(taken-0.099) > 0.002 {
		t.Error("taken out of the walls:", taken)
	}
	_, names := makeSheet(t, root, "--missing-only=false") // what is measured is otherwise only printed
	for _, param := range []string{"offset", "width", "height", "depth", "sill_height"} {
		if !slices.Contains(names, "dimension|e-niche-1|"+param) {
			t.Error("not asked:", param, names)
		}
	}
	say(t, "derive", root)
	if _, text := say(t, "check", root); strings.Contains(text, "niche_") || strings.Contains(text, "e-niche-1") {
		t.Error(text)
	}
	// a second one, deeper than any wall of this flat
	add("2-2b", "2", "180", "60", "50", "100", "90")
	say(t, "derive", root)
	if _, text := say(t, "check", root); !strings.Contains(text, "niche_too_deep: e-niche-2") {
		t.Error(text)
	}
}

// wallCubicMetres is the material of all walls: the volume of their prisms.
func wallCubicMetres(t *testing.T, root string) float64 {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "derived/geometry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g geometry.Geometry
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for _, w := range g.Walls {
		for _, s := range w.Solids {
			area, height, n := 0.0, 0.0, len(s.Bottom)
			for i, p := range s.Bottom {
				q := s.Bottom[(i+1)%n]
				area += p[0]*q[1] - q[0]*p[1]
				height += s.Top[i][2] - p[2]
			}
			total += math.Abs(area) / 2 * height / float64(n) / 1e9
		}
	}
	return total
}

// The help is German after --lang de, down to the last flag.
func TestHelpIsTranslated(t *testing.T) {
	seen := []string{"Survey a building as text data.\n\nusage: nosquare <command> [flags] [arguments]", "usage",
		"Every command knows --lang de|en, --json (machine-readable output), --verbose and --help."}
	for _, c := range commands() {
		flags := flag.NewFlagSet(c.name, flag.ContinueOnError)
		c.setup(&app{}, flags)
		seen = append(seen, c.about)
		flags.VisitAll(func(f *flag.Flag) { seen = append(seen, f.Usage) })
	}
	seen = append(seen, "machine-readable output", "log what happens to standard error", "de or en; default: the building's language")
	for _, text := range seen {
		if !i18n.Has(text) {
			t.Errorf("no German text for %q", text)
		}
	}
	_, help := say(t, "plan", "--help", "--lang", "de")
	if strings.Contains(help, "printed on the sheet") {
		t.Error(help)
	}
}

// "the left corner of the top wall" becomes corner numbers once the room is known.
func TestChimneyByTheSidesOfTheRoom(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sides")
	for _, args := range [][]string{{"init", root, "--locale", "de-DE"}, {"draft", "../../draft/testdata/sheet-a.yaml", root}} {
		if code, text := say(t, args...); code != 0 {
			t.Fatal(code, text)
		}
	}
	code, text := say(t, "obs", "parse",
		"Der Kamin ist 59 breit, 34 tief, von der linken Ecke der oberen Wand bis zur nahen Seite 1,20 m.", root, "--room", "r-living")
	for _, want := range []string{`width_mm: 590`, `depth_mm: 340`, `distance_mm: 1200`, `edge: "near"`, `side: "top"`,
		`wall: ["1", "2"]`, `corner: "1"`} {
		if !strings.Contains(text, want) {
			t.Error("missing", want, code, text)
		}
	}
	if strings.Contains(text, "Bitte noch sagen") {
		t.Error(text)
	}
}

// Status never says "not good enough" without saying why and what to measure next.
func TestStatusNamesTheReasonAndTheNextMeasure(t *testing.T) {
	root := filepath.Join(t.TempDir(), "drawn")
	for _, args := range [][]string{{"init", root, "--locale", "de-DE"}, {"draft", "../../draft/testdata/sheet-a.yaml", root}} {
		if code, text := say(t, args...); code != 0 {
			t.Fatal(code, text)
		}
	}
	say(t, "derive", root)
	_, text := say(t, "status", root)
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "nicht für eine Zeichnung") && !strings.Contains(line, ", weil ") {
			t.Error("no reason:", line)
		}
	}
	if !strings.Contains(text, "hilft am meisten: ") || strings.Contains(text, "nosquare status zeigt") {
		t.Error(text)
	}
}

// What was built differs from the drawing: every room of the sheet has a place to say so.
func TestSheetAsksPerRoomWhatIsDifferent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "differs")
	for _, args := range [][]string{{"init", root}, {"draft", "../../draft/testdata/sheet-a.yaml", root}} {
		if code, text := say(t, args...); code != 0 {
			t.Fatal(code, text)
		}
	}
	makeSheet(t, root) // leaves out the free text fields, so the sheet record is read here
	records, err := filepath.Glob(filepath.Join(root, "sheets", "*.json"))
	if err != nil || len(records) != 1 {
		t.Fatal(records, err)
	}
	if data, err := os.ReadFile(records[0]); err != nil || !strings.Contains(string(data), `"notes|r-hall"`) {
		t.Fatal("no field for the hall", err)
	}
	code, out := importValues(t, root, `{"notes|r-hall": "the wall to the stairs is gone"}`)
	if code != 0 || !slices.Contains(out.Remarks, "the wall to the stairs is gone") {
		t.Error(code, out)
	}
}

// A roof window measured from the room: it lies in the roof, and the sheet asks for it again.
func TestRoofWindowFromAddingToTheRoof(t *testing.T) {
	root := filepath.Join(t.TempDir(), "house")
	if err := os.CopyFS(root, os.DirFS("../../examples/detached-house")); err != nil {
		t.Fatal(err)
	}
	add := func(args ...string) (int, string) {
		return say(t, append([]string{"fixture", "add", root, "--type", "core:roof_window", "--room", "r-bedroom", "--wall", "4-5",
			"--from-corner", "5", "--distance", "92.5", "--edge", "near", "--width", "66", "--sill", "140"}, args...)...)
	}
	if code, text := add(); code == 0 {
		t.Error("a window without its length was taken:", text)
	}
	if code, text := add("--height", "118"); code != 0 {
		t.Fatal(code, text)
	}
	if code, text := say(t, "derive", root); code != 0 {
		t.Fatal(code, text)
	}
	data, err := os.ReadFile(filepath.Join(root, "derived/geometry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g geometry.Geometry
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(g.Elements, func(e *geometry.Element) bool { return e.ID == "e-roof-window-1" })
	if i < 0 || g.Elements[i].On == nil || g.Elements[i].On.Plane != "south" {
		t.Fatal("the window is not in the roof")
	}
	// from the corner at 360: 925 to its near side, 660 wide, so that it fits between the rafters at 1240 and 1990
	if x := g.Elements[i].Position[0]; math.Abs(x-(360+925+330)) > 0.2 {
		t.Error("its middle is at", x)
	}
	_, names := makeSheet(t, root, "--missing-only=false")
	for param, asked := range map[string]bool{"offset": true, "width": true, "height": true, "sill_height": true, "depth": false} {
		if slices.Contains(names, "dimension|e-roof-window-1|"+param) != asked {
			t.Error(param, "asked:", !asked)
		}
	}
	if _, text := say(t, "check", root); strings.Contains(text, "e-roof-window-1") {
		t.Error(text)
	}
}
