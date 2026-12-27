package survey

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
)

// hillside is the terraced house with an invented plot: a path that falls by 2 %, a bank of 2 m on 4 m, a bank without a
// foot, one without heights, a garden wall, steps, and a point that somebody has only guessed.
func hillside(t testing.TB) map[string][]byte {
	t.Helper()
	files := maps.Clone(example(t, "terraced-house"))
	var points, rows strings.Builder
	row := func(format string, args ...any) {
		fmt.Fprintf(&rows, `{"id":"o-hill-%d",`+format+`,"time":"2026-12-20T10:00:00+00:00"}`+"\n", append([]any{strings.Count(rows.String(), "\n") + 1}, args...)...)
	}
	for _, p := range []struct {
		id     string
		x, y   int
		ground int
	}{
		{"p-s1", -20000, -30000, 0}, {"p-s2", 40000, -30000, 0}, {"p-s3", 40000, 40000, 0}, {"p-s4", -20000, 40000, 0},
		{"p-w1", -10000, -5000, -100}, {"p-w2", -8000, -5000, -100}, {"p-w3", -8000, -10000, -200}, {"p-w4", -10000, -10000, -200},
		{"p-b1", -6000, -12000, -300}, {"p-b2", 6000, -12000, -300}, {"p-b3", -6000, -16000, -2300}, {"p-b4", 6000, -16000, -2300},
		{"p-c1", 20000, 10000, 0}, {"p-c2", 25000, 10000, 0}, {"p-c3", 20000, 7000, 0}, {"p-c4", 25000, 7000, 0},
		{"p-g1", 10000, -12000, -300}, {"p-g2", 14000, -12000, -300}, {"p-g3", 10000, -12300, -1300}, {"p-g4", 14000, -12300, -1300},
		{"p-t1", 20000, -8000, -900}, {"p-t2", 21500, -8000, -900}, {"p-t3", 21500, -6500, -150}, {"p-t4", 20000, -6500, -150},
	} {
		fmt.Fprintf(&points, "  - {id: %q, kind: \"site\"}\n", p.id)
		row(`"kind":"coordinate","at":%q,"value":[%d,%d],"sigma":10,"source":"survey"`, p.id, p.x, p.y)
		if p.ground != 0 {
			row(`"kind":"level_transfer","from":"s-ground","to":%q,"value":%d,"sigma":10,"source":"survey"`, p.id, p.ground)
		}
	}
	row(`"kind":"coordinate","at":"p-hill-rough","value":[30000,20000],"sigma":1000,"source":"assumption"`)
	files["observations/hill.jsonl"] = []byte(rows.String())
	files["model/plot.yaml"] = []byte(`plot: {id: "plot-hill", name: "Hill", boundary: ["p-s1", "p-s2", "p-s3", "p-s4"]}
points:
` + points.String() + `  - {id: "p-hill-rough", kind: "site", label: "R"}
  - {id: "p-lost", kind: "site"}
elements:
  - {id: "e-meadow", type: "site:meadow", name: "Meadow", outline: ["p-s1", "p-s2", "p-s3", "p-s4"]}
  - {id: "e-walk", type: "site:path", name: "Path", outline: ["p-w1", "p-w2", "p-w3", "p-w4"]}
  - {id: "e-hill-bank", type: "site:bank", name: "Bank", line: ["p-b1", "p-b2"], foot: ["p-b3", "p-b4"]}
  - {id: "e-open", type: "site:bank", line: ["p-c1", "p-c2"]}
  - {id: "e-flat", type: "site:bank", line: ["p-c1", "p-c2"], foot: ["p-c3", "p-c4"]}
  - {id: "e-hill-hold", type: "site:garden_wall", line: ["p-g1", "p-g2"], foot: ["p-g3", "p-g4"]}
  - {id: "e-low", type: "site:garden_wall", line: ["p-c3", "p-c4"]}
  - {id: "e-climb", type: "site:steps", outline: ["p-t1", "p-t2", "p-t3", "p-t4"], props: {site.steps: 5}}
  - {id: "e-gone", type: "site:lawn", outline: ["p-c1", "p-c2", "p-lost"]}
`)
	return files
}

func read(t *testing.T, p *Pool, files map[string][]byte, args string) map[string]any {
	t.Helper()
	answer, _ := asked(t, p, files, Tool{Name: ToolRead, Language: "en", Args: []byte(args)})
	return answer
}

func thing(id string) string { return fmt.Sprintf(`{"part":"object","id":%q}`, id) }

func TestReadWhatLiesOnThePlot(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	says := func(answer map[string]any, path, want string) {
		t.Helper()
		if got := fmt.Sprint(pick(answer, path)); !strings.Contains(got, want) {
			t.Errorf("%s is %q, want %q", path, got, want)
		}
	}

	meadow := read(t, p, files, thing("e-meadow"))
	whole, left := pick(meadow, "plot.outline_m2").(float64), pick(meadow, "plot.area_m2.value").(float64)
	if whole != 4200 || left >= whole-40 || left < whole-120 {
		t.Errorf("%v of %v m²: the house and what lies on top come off", left, whole)
	}
	says(meadow, "plot.area_is", "without the house")
	says(meadow, "plot.unknown.slope", "known at 0 of 4")
	says(meadow, "plot.unknown.ground_mm", "p-s1, p-s2")

	expect(t, read(t, p, files, thing("e-walk")), "plot.area_m2.value", 10, "plot.outline_m2", 10, "plot.slope.percent", 2, "plot.slope.degrees", 1.1,
		"plot.slope.source", "survey", "plot.slope.downhill", "[0 -1]", "plot.unknown", nil, "plot.points.0.ground_mm", -100, "plot.points.0.edge", "outline",
		"plot.points.2.at_mm", "[-8000 -10000]", "plot.points.2.ground_source", "survey")

	expect(t, read(t, p, files, thing("e-hill-bank")), "plot.area_m2.value", 48, "plot.length_mm", 12000, "plot.height_mm.value", 2000,
		"plot.slope.percent", 50, "plot.slope.degrees", 26.6, "plot.points.0.edge", "top", "plot.points.2.edge", "foot", "plot.unknown", nil)
	open := read(t, p, files, thing("e-open"))
	expect(t, open, "plot.height_mm", nil, "plot.slope", nil, "plot.length_mm", 5000)
	expect(t, read(t, p, files, thing("e-hill-bank")), "plot.ends.0.height_mm", 2000, "plot.ends.1.height_mm", 2000)
	says(open, "plot.unknown.height_mm", "nobody has recorded its foot")
	flat := read(t, p, files, thing("e-flat"))
	expect(t, flat, "plot.height_mm", nil, "plot.slope", nil, "plot.area_m2.value", 15)
	says(flat, "plot.unknown.slope", "missing at p-c1, p-c2, p-c3, p-c4")

	hold := read(t, p, files, thing("e-hill-hold"))
	expect(t, hold, "plot.ground_step_mm.value", 1000, "plot.ground_step_mm.provenance", "survey", "plot.height_mm", nil, "plot.length_mm", 4000)
	says(hold, "plot.unknown.height_mm", "nobody has measured it; it is drawn with 1000 mm")
	says(read(t, p, files, thing("e-low")), "plot.unknown.ground_step_mm", "nobody has recorded a foot")

	expect(t, read(t, p, files, thing("e-climb")), "plot.steps", 5, "plot.step_rise_mm", 150, "plot.area_m2.value", 2.25, "plot.unknown", nil)
	gone := read(t, p, files, thing("e-gone"))
	expect(t, gone, "plot.area_m2", nil, "plot.points.2.no_place_yet", true)
	says(gone, "plot.unknown.form", "p-lost")
}

// A single estimate comes back as uncertain as it went in, although the solver holds every point a little.
func TestAnEstimateStaysAsUncertainAsItIs(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	answer := read(t, p, files, thing("p-hill-rough"))
	if sigma := pick(answer, "geometry.sigma_xy").(float64); sigma != 1000 {
		t.Errorf("sigma 1000 comes back as %v", sigma)
	}
	expect(t, answer, "plot.points.0.place_source", "assumed", "plot.points.0.ground_mm", nil,
		"plot.unknown.ground_mm", "nobody has measured the height of the ground here")
	if !strings.Contains(fmt.Sprint(pick(answer, "plot.remark")), "standard deviation") {
		t.Error("nothing explains the number")
	}
}

func TestTheOverviewTellsWhereThePlotLies(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	for _, args := range []string{`{"part":"overview"}`, `{"part":"overview","id":"plot"}`, `{"part":"overview","id":"plot-hill"}`} {
		answer := read(t, p, files, args)
		expect(t, answer, "plot.area_m2.value", 4200, "plot.boundary.0", "p-s1", "plot.perimeter_mm", 260000)
		objects := map[string]map[string]any{}
		rooms := false
		for _, o := range answer["objects"].([]any) {
			o := o.(map[string]any)
			objects[o["id"].(string)] = o
			rooms = rooms || o["kind"] == "room"
		}
		if rooms != (args == `{"part":"overview"}`) {
			t.Errorf("%s: rooms %v", args, rooms)
		}
		expect(t, objects["p-w3"], "at_mm", "[-8000 -10000]", "place_source", "survey", "ground_mm", -200, "ground_source", "survey")
		expect(t, objects["p-hill-rough"], "at_mm", "[30000 20000]", "place_source", "assumed", "ground_mm", nil, "name", "R")
		expect(t, objects["p-lost"], "no_place_yet", true, "at_mm", nil, "place_sigma_mm", nil)
		expect(t, objects["e-walk"], "kind", "element", "area_m2", 10)
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRead, Args: []byte(`{"part":"overview","id":"r-parlour"}`)}}); err == nil {
		t.Error("the overview of a room")
	}
}

// Many points take several calls, each small enough, and none is told twice or left out.
func TestAPlotWithManyPoints(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	var points, rows strings.Builder
	for i := range 900 {
		fmt.Fprintf(&points, "  - {id: \"p-many-%d\", kind: \"site\"}\n", i)
		fmt.Fprintf(&rows, `{"id":"o-many-%d","kind":"coordinate","at":"p-many-%d","value":[%d,%d],"sigma":30,"source":"plan"}`+"\n", i, i, 12000+500*(i%50), 100+500*(i/50))
	}
	files["model/plot.yaml"] = bytes.Replace(files["model/plot.yaml"], []byte("points:\n"), []byte("points:\n"+points.String()), 1)
	files["observations/many.jsonl"] = []byte(rows.String())
	seen, calls := map[string]int{}, 0
	for offset := 0; calls < 20; calls++ {
		answer, r := asked(t, p, files, Tool{Name: ToolRead, Language: "en", Args: fmt.Appendf(nil, `{"part":"overview","id":"plot","offset":%d}`, offset)})
		if len(r.Answer) > pageBytes+20000 {
			t.Errorf("an answer of %d bytes", len(r.Answer))
		}
		for _, o := range answer["objects"].([]any) {
			seen[o.(map[string]any)["id"].(string)]++
		}
		next, more := answer["next_offset"].(float64)
		if !more {
			break
		}
		offset = int(next)
	}
	for i := range 900 {
		if id := fmt.Sprintf("p-many-%d", i); seen[id] != 1 {
			t.Fatalf("%s is told %d times", id, seen[id])
		}
	}
}

func TestThePreviewNamesWhatMoves(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	id := map[string]string{} // rows by point and kind
	for line := range bytes.Lines(files["observations/hill.jsonl"]) {
		var row struct{ ID, Kind, At, To string }
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		id[row.Kind+row.At+row.To] = row.ID
	}
	preview := func(rows string) map[string]any {
		answer, _ := asked(t, p, files, Tool{Name: ToolEdit, Language: "en", Args: []byte(`{"operations":[],"observations":[` + rows + `]}`)})
		return answer
	}
	moved := preview(fmt.Sprintf(`{"kind":"coordinate","at":"p-w3","value":[-5000,-14000],"sigma":10,"source":"survey","supersedes":%q},
		{"kind":"level_transfer","from":"s-ground","to":"p-w4","value":-250,"sigma":10,"source":"survey","supersedes":%q}`, id["coordinatep-w3"], id["level_transferp-w4"]))
	changed := map[string]map[string]any{}
	for _, c := range moved["difference"].(map[string]any)["changed"].([]any) {
		changed[c.(map[string]any)["id"].(string)] = c.(map[string]any)
	}
	expect(t, changed["p-w3"], "kind", "point", "moved.from_mm", "[-8000 -10000]", "moved.to_mm", "[-5000 -14000]", "moved.by_mm", 5000)
	expect(t, changed["p-w4"], "moved.ground_mm.before", -200, "moved.ground_mm.after", -250, "moved.by_mm", nil)
	expect(t, changed["e-walk"], "kind", "element", "moved.by_mm", 5000, "moved.area_m2.before", 10)
	if changed["p-w1"] != nil || changed["r-parlour"] != nil || changed["p-s1"] != nil {
		t.Errorf("what stays is told: %v", changed)
	}

	// the same place again moves nothing
	expect(t, preview(fmt.Sprintf(`{"kind":"coordinate","at":"p-w3","value":[-8000,-10000],"sigma":10,"source":"survey","supersedes":%q}`, id["coordinatep-w3"])),
		"difference.changed", "[]", "difference.observations.added", 1)

	// a place that somebody finds
	found := preview(`{"kind":"coordinate","at":"p-lost","value":[22000,15000],"sigma":10,"source":"survey"}`)
	if !strings.Contains(fmt.Sprint(pick(found, "difference.changed")), "place:new") {
		t.Errorf("%v", pick(found, "difference.changed"))
	}
}

// Rooms and walls move with a measurement as well, and what add_observations stores tells the same.
func TestAMeasurementInTheHouseNamesWhatMoves(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	var old struct {
		ID    string
		Value [2]float64
	}
	for line := range bytes.Lines(files["observations/plan.jsonl"]) {
		if bytes.Contains(line, []byte(`"at": "p-living-1"`)) && bytes.Contains(line, []byte(`"coordinate"`)) {
			if err := json.Unmarshal(line, &old); err != nil {
				t.Fatal(err)
			}
		}
	}
	args := fmt.Sprintf(`{"observations":[{"kind":"coordinate","at":"p-living-1","value":[%v,%v],"sigma":30,"source":"plan","supersedes":%q}]}`, old.Value[0]-60, old.Value[1], old.ID)
	answer, _ := asked(t, p, files, Tool{Name: ToolAdd, Language: "en", Args: []byte(args), Confirmed: true})
	kinds := map[string]bool{}
	for _, c := range pick(answer, "difference.changed").([]any) {
		by, _ := pick(c, "moved.by_mm").(float64)
		kinds[pick(c, "kind").(string)+" "+pick(c, "id").(string)] = by >= 1 && by < 200
	}
	if !kinds["point p-living-1"] || !kinds["room r-living"] || !strings.Contains(fmt.Sprint(kinds), "wall w-") {
		t.Errorf("%v in %.2000s", kinds, fmt.Sprint(pick(answer, "difference")))
	}
}

func TestReplacedRowsAreMarked(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	files["observations/later.jsonl"] = []byte(`{"id":"o-later-1","kind":"coordinate","at":"p-hill-rough","value":[29000,20000],"sigma":100,"source":"survey","supersedes":"` + "o-hill-ROUGH" + `"}
{"id":"o-sheet-1","kind":"coordinate","at":"p-lost","value":[22000,15000],"sigma":50,"source":"plan","drawing":"A1","issued":"2026-01-01"}
{"id":"o-sheet-2","kind":"coordinate","at":"p-lost","value":[22500,15000],"sigma":50,"source":"plan","drawing":"A1","issued":"2026-02-01"}
`)
	var last struct{ ID string }
	lines := bytes.Split(bytes.TrimSpace(files["observations/hill.jsonl"]), []byte("\n"))
	if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil {
		t.Fatal(err)
	}
	files["observations/later.jsonl"] = bytes.ReplaceAll(files["observations/later.jsonl"], []byte("o-hill-ROUGH"), []byte(last.ID))
	for _, args := range []string{thing("p-hill-rough"), `{"part":"observations","id":"p-hill-rough"}`, `{"part":"observations"}`, thing("p-lost")} {
		marks := map[string]string{}
		for _, o := range read(t, p, files, args)["observations"].([]any) {
			marks[pick(o, "id").(string)] = fmt.Sprintf("%v %v", pick(o, "superseded_by"), pick(o, "outdated_by"))
		}
		want := map[string]string{last.ID: "o-later-1 <nil>", "o-later-1": "<nil> <nil>"}
		if args == thing("p-lost") {
			want = map[string]string{"o-sheet-1": "<nil> o-sheet-2", "o-sheet-2": "<nil> <nil>"}
		}
		for id, mark := range want {
			if marks[id] != mark {
				t.Errorf("%s: %s is marked %q, want %q", args, id, marks[id], mark)
			}
		}
	}
}

func TestASurfaceWithTooManyPointsKeepsItsArea(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	var points, rows, outline strings.Builder
	const n = 900
	for i := range n { // around a circle
		at := 2 * math.Pi * float64(i) / n
		fmt.Fprintf(&points, "  - {id: \"p-round-%d\", kind: \"site\"}\n", i)
		fmt.Fprintf(&outline, "\"p-round-%d\", ", i)
		fmt.Fprintf(&rows, `{"id":"o-round-%d","kind":"coordinate","at":"p-round-%d","value":[%.1f,%.1f],"sigma":10,"source":"plan"}`+"\n", i, i, 25000+8000*math.Cos(at), 25000+8000*math.Sin(at))
	}
	model := bytes.Replace(files["model/plot.yaml"], []byte("points:\n"), []byte("points:\n"+points.String()), 1)
	files["model/plot.yaml"] = fmt.Appendf(model, "  - {id: \"e-round\", type: \"site:lawn\", outline: [%s]}\n", strings.TrimSuffix(outline.String(), ", "))
	files["observations/round.jsonl"] = []byte(rows.String())
	answer := read(t, p, files, thing("e-round"))
	if area, _ := pick(answer, "plot.outline_m2").(float64); area < 200 || area > 202 {
		t.Errorf("outline of %v m²", area)
	}
	expect(t, answer, "plot.points", "[]")
	if why := fmt.Sprint(answer["remark"], pick(answer, "plot.unknown.ground_mm")); !strings.Contains(why, "too many points") || !strings.Contains(why, "and 880 more") {
		t.Error(why)
	}
}

// A boundary that is set through edit_model takes the place of the outline around everything, and is read back everywhere.
func TestABoundaryIsSetSeenAndRead(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	files["model/plot.yaml"] = bytes.Replace(files["model/plot.yaml"], []byte(`name: "Hill", boundary: ["p-s1", "p-s2", "p-s3", "p-s4"]`), []byte(`name: "Hill"`), 1)
	site := func(files map[string][]byte) *geometry.Site {
		j := &job{Limits: usual(), Input: Input{Tool: &Tool{}}}
		now, err := j.open(t.Context(), files)
		if err != nil {
			t.Fatal(err)
		}
		return now.result.Geometry.Site
	}
	if s := site(files); s.Terrain.Outline == nil || s.Boundary != nil {
		t.Fatal("without a boundary there is an outline around everything")
	}
	expect(t, read(t, p, files, thing("plot-hill")), "kind", "plot", "plot.area_m2", nil, "plot.points", "[]",
		"plot.unknown.area_m2", "nobody has recorded the boundary, so the area of the plot is not known")

	loose := edits(`{"op":"set","kind":"plot","values":{"boundary":["p-s1","p-s2","p-lost"]}}`)
	loose.Confirmed = true
	answer, l := asked(t, p, files, loose)
	if got := fmt.Sprint(pick(answer, "remarks")); !strings.Contains(got, "have no place: p-lost") {
		t.Error("nothing says why there is no area: " + got)
	}
	expect(t, read(t, p, l.Files, `{"part":"overview","id":"plot"}`), "plot.area_m2", nil,
		"plot.unknown", "no place yet: p-lost, so the area of the plot is not known. Measure each from two or more known points")
	cross := edits(`{"op":"set","kind":"plot","values":{"boundary":["p-s1","p-s3","p-s2","p-s4"]}}`)
	crossing := Input{Files: files, Tool: &cross}
	if _, err := p.Derive(t.Context(), "ada", crossing); err == nil || !strings.Contains(err.Error(), "crosses itself") {
		t.Errorf("a boundary that crosses itself: %v", err)
	}

	stranger := edits(`{"op":"set","kind":"plot","values":{"boundary":["p-s1","G9","p-s3"]}}`)
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &stranger}); err == nil || !strings.Contains(err.Error(), "there is no point G9. Take the letter") {
		t.Errorf("a letter that nobody has given: %v", err)
	}
	fresh := edits(`{"op":"add","kind":"point","in":"plot","values":{"id":"p-new","kind":"site","label":"G9"}},{"op":"set","kind":"plot","values":{"boundary":["p-s1","G9","S3"]}}`)
	if answer, _ := asked(t, p, files, fresh); !strings.Contains(fmt.Sprint(answer["remarks"]), "along p-s1, p-new, p-s3 and back") {
		t.Errorf("the letter of a point of the same call: %v", answer["remarks"])
	}

	set := edits(`{"op":"set","kind":"plot","values":{"name":"Slope","boundary":["p-s1","S2","s3","p-s4"]}}`)
	set.Confirmed = true
	preview, r := asked(t, p, files, set)
	expect(t, preview, "difference.changed.0.kind", "plot", "difference.changed.0.fields.name.after", "Slope",
		"difference.changed.0.moved.area_m2.before", nil, "difference.changed.0.moved.area_m2.after", 4200, "difference.changed.1", nil)
	if s := site(r.Files); s.Terrain.Outline != nil || s.Boundary == nil {
		t.Error("the outline stays beside the boundary")
	}
	expect(t, read(t, p, r.Files, thing("plot-hill")), "values.name", "Slope", "plot.area_m2.value", 4200, "plot.points.3.id", "p-s4", "plot.points.3.edge", "boundary")
	expect(t, read(t, p, r.Files, `{"part":"overview","id":"plot"}`), "plot.name", "Slope", "plot.boundary", "[p-s1 p-s2 p-s3 p-s4]", "plot.area_m2.value", 4200, "systems", nil)
}

// The corners of a guessed boundary come back as uncertain as the guess says.
func TestAGuessedBoundaryStaysAGuess(t *testing.T) {
	p, files := pool(usual()), example(t, "terraced-house")
	guess := edits(`{"op":"rough_plot","rough_plot":{"area_m2":400,"width":"12m","to_street":"5m","wall":["p-ground-x1","p-ground-x2"]}}`)
	guess.Confirmed = true
	stored, r := asked(t, p, files, guess)
	area := any(nil)
	for _, x := range pick(stored, "difference.added").([]any) {
		if pick(x, "kind") == "plot" {
			area = pick(x, "area_m2")
		}
	}
	if area != 400.0 {
		t.Errorf("a new plot is told with an area of %v", area)
	}
	answer := read(t, p, r.Files, `{"part":"overview","id":"plot"}`)
	expect(t, answer, "plot.area_m2.value", 400, "plot.area_m2.provenance", "assumed")
	given := map[string]float64{}
	for name, data := range r.Files {
		if strings.HasPrefix(name, "observations/") && !bytes.Equal(files[name], data) {
			for line := range bytes.Lines(data) {
				var row struct {
					Kind, At string
					Sigma    float64
				}
				if err := json.Unmarshal(line, &row); err != nil {
					t.Fatal(err)
				}
				if row.Kind == "offset" {
					given[row.At] = row.Sigma
				}
			}
		}
	}
	corners := 0
	for _, o := range answer["objects"].([]any) {
		if pick(o, "kind") == "plot_point" {
			corners++
			if id := pick(o, "id").(string); pick(o, "place_sigma_mm") != given[id] || pick(o, "place_source") != "assumed" {
				t.Errorf("%v, given %v", o, given[id])
			}
		}
	}
	if corners != 4 {
		t.Errorf("%d corners", corners)
	}
}

// A bank that is higher on one side has no single height, and a wall no single step.
func TestBothEndsOfABankAreTold(t *testing.T) {
	p, files := pool(usual()), hillside(t)
	model := string(files["model/plot.yaml"])
	model = strings.Replace(model, "elements:\n", `  - {id: "p-k1", kind: "site"}
  - {id: "p-k2", kind: "site"}
  - {id: "p-k3", kind: "site"}
  - {id: "p-k4", kind: "site"}
elements:
`, 1)
	files["model/plot.yaml"] = []byte(model + `  - {id: "e-aslant", type: "site:bank", line: ["p-k1", "p-k2"], foot: ["p-k3", "p-k4"]}
  - {id: "e-over", type: "site:terrace", state: planned, outline: ["p-k1", "p-k2", "p-k4", "p-k3"]}
  - {id: "e-old", type: "site:terrace", state: removed, outline: ["p-k1", "p-k2", "p-k4", "p-k3"]}
`)
	var rows strings.Builder
	for i, at := range [][3]int{{-6000, 20000, 1000}, {6000, 20000, 300}, {-6000, 15000, -1000}, {6000, 15000, -1000}} {
		fmt.Fprintf(&rows, `{"id":"o-k-%d","kind":"coordinate","at":"p-k%d","value":[%d,%d],"sigma":10,"source":"survey"}
{"id":"o-kh-%d","kind":"level_transfer","from":"s-ground","to":"p-k%d","value":%d,"sigma":10,"source":"survey"}
`, i+1, i+1, at[0], at[1], i+1, i+1, at[2])
	}
	files["observations/aslant.jsonl"] = []byte(rows.String())
	answer := read(t, p, files, thing("e-aslant"))
	expect(t, answer, "plot.height_mm.value", 1650, "plot.height_and_slope_are", halfway,
		"plot.ends.0.at", "p-k1", "plot.ends.0.height_mm", 2000, "plot.ends.0.percent", 40, "plot.ends.0.degrees", 21.8,
		"plot.ends.1.at", "p-k2", "plot.ends.1.height_mm", 1300, "plot.ends.1.percent", 26)
	expect(t, read(t, p, files, thing("e-over")), "plot.area_m2.value", 60, "plot.outline_m2", 60, "plot.area_is", areaPlanned) // e-old is gone and takes nothing off a plan
	covered := maps.Clone(files)
	covered["model/plot.yaml"] = append(slices.Clone(files["model/plot.yaml"]), `  - {id: "e-shed", type: "site:outbuilding", state: planned, outline: ["p-k1", "p-k2", "p-k4", "p-k3"]}`+"\n"...)
	expect(t, read(t, p, covered, thing("e-over")), "plot.area_m2.value", 0, "plot.outline_m2", 60, "plot.area_is", areaCovered)

	wall := maps.Clone(files)
	wall["model/plot.yaml"] = bytes.Replace(files["model/plot.yaml"], []byte(`"e-aslant", type: "site:bank"`), []byte(`"e-aslant", type: "site:garden_wall"`), 1)
	expect(t, read(t, p, wall, thing("e-aslant")), "plot.ground_step_mm.value", 1650, "plot.ground_step_is", halfway, "plot.height_and_slope_are", nil, "plot.ends.0.height_mm", 2000, "plot.ends.1.height_mm", 1300, "plot.ends.1.percent", nil)

	move := edits(`{"op":"set","kind":"element","id":"e-aslant","values":{"name":"Slope"}}`)
	move.Args = []byte(`{"operations":[],"observations":[{"kind":"coordinate","at":"p-k1","value":[-7000,20000],"sigma":10,"source":"survey","supersedes":"o-k-1"}]}`)
	preview, _ := asked(t, p, files, move)
	if got := fmt.Sprint(pick(preview, "difference.changed")); !strings.Contains(got, "id:e-aslant") {
		t.Error("the bank that moves is not named: " + got)
	}
	move.Args = []byte(`{"operations":[],"observations":[{"kind":"level_transfer","from":"s-ground","to":"p-k1","value":1500,"sigma":10,"source":"survey","supersedes":"o-kh-1"}]}`)
	for files, want := range map[*map[string][]byte][]any{&files: {"moved.ground_by_mm", 500, "moved.height_mm.after", 1900}, &wall: {"moved.ground_by_mm", 500, "moved.height_mm", nil}} {
		preview, _ = asked(t, p, *files, move)
		found := false
		for _, c := range pick(preview, "difference.changed").([]any) {
			if pick(c, "id") == "e-aslant" {
				found = true
				expect(t, c.(map[string]any), want...)
			}
		}
		if !found {
			t.Error("a new height at one end is not told")
		}
	}
}

// A post in line with the front, taped from both ends: across the line the tapes only touch, and nothing is wrong with them.
// What hangs on it, or on a point with two places, is not certain either.
func TestAPointInLineWithTheFrontAccusesNobody(t *testing.T) {
	p, files := pool(usual()), example(t, "terraced-house")
	files["model/plot.yaml"] = []byte(`plot: {id: "plot-front"}
points:
  - {id: "p-post", kind: "site"}
  - {id: "p-next", kind: "site"}
  - {id: "p-two", kind: "site"}
  - {id: "p-hangs", kind: "site"}
  - {id: "p-picked", kind: "site"}
`)
	files["observations/front.jsonl"] = []byte(`{"id":"o-f-1","kind":"distance","from":"p-ground-x1","to":"p-post","value":12770,"sigma":50,"source":"survey"}
{"id":"o-f-2","kind":"distance","from":"p-ground-x2","to":"p-post","value":7531,"sigma":50,"source":"survey"}
{"id":"o-f-3","kind":"distance","from":"p-post","to":"p-next","value":7777,"sigma":20,"source":"survey"}
{"id":"o-f-4","kind":"distance","from":"p-ground-x3","to":"p-next","value":15770,"sigma":20,"source":"survey"}
{"id":"o-f-5","kind":"distance","from":"p-ground-x1","to":"p-two","value":8000,"sigma":20,"source":"survey"}
{"id":"o-f-6","kind":"distance","from":"p-ground-x4","to":"p-two","value":9000,"sigma":20,"source":"survey"}
{"id":"o-f-7","kind":"distance","from":"p-two","to":"p-hangs","value":3000,"sigma":20,"source":"survey"}
{"id":"o-f-8","kind":"distance","from":"p-ground-x1","to":"p-hangs","value":9000,"sigma":20,"source":"survey"}
{"id":"o-f-9","kind":"distance","from":"p-ground-x1","to":"p-picked","value":8000,"sigma":20,"source":"survey"}
{"id":"o-f-10","kind":"distance","from":"p-ground-x4","to":"p-picked","value":9000,"sigma":20,"source":"survey"}
{"id":"o-f-11","kind":"offset","at":"p-picked","chord":["p-ground-x1","p-ground-x4"],"along":3000,"value":6000,"sigma":1000,"source":"assumption"}
`)
	answer := read(t, p, files, `{"part":"overview","id":"plot"}`)
	for _, o := range answer["objects"].([]any) {
		if id := pick(o, "id"); id == "p-post" || id == "p-next" {
			if sigma, _ := pick(o, "place_sigma_mm").(float64); sigma > 1500 {
				t.Errorf("%v", o)
			}
		} else if id == "p-hangs" && pick(o, "place_not_determined") != true {
			t.Errorf("it hangs on a point with two places: %v", o)
		}
	}
	// so does one where the second place went unnoticed, as in a fence whose points come later in the file
	hidden := maps.Clone(files)
	hidden["model/plot.yaml"] = []byte("plot: {id: \"plot-front\"}\npoints:\n  - {id: \"p-q\", kind: \"site\", on: [\"p-w1\", \"p-w2\"]}\n  - {id: \"p-w1\", kind: \"site\"}\n  - {id: \"p-w2\", kind: \"site\"}\n")
	hidden["observations/front.jsonl"] = []byte(`{"id":"o-w-1","kind":"coordinate","at":"p-w1","value":[-6000,-9000],"sigma":20,"source":"survey"}
{"id":"o-w-2","kind":"coordinate","at":"p-w2","value":[16000,-9000],"sigma":20,"source":"survey"}
{"id":"o-w-3","kind":"distance","from":"p-ground-x1","to":"p-q","value":9487,"sigma":20,"source":"survey"}
{"id":"o-w-4","kind":"offset","at":"p-q","chord":["p-ground-x1","p-ground-x2"],"along":-2500,"value":-9000,"sigma":1000,"source":"assumption"}
`)
	expect(t, read(t, p, hidden, `{"part":"object","id":"p-q"}`), "plot.points.0.id", "p-q", "plot.points.0.place_not_determined", true)
	hidden["observations/front.jsonl"] = append(hidden["observations/front.jsonl"], `{"id":"o-w-5","kind":"distance","from":"p-ground-x2","to":"p-q","value":9274,"sigma":20,"source":"survey"}`+"\n"...)
	expect(t, read(t, p, hidden, `{"part":"object","id":"p-q"}`), "plot.points.0.place_not_determined", nil)
	// an estimate that picks one of two places settles nothing, and both ways of reading say so
	picked := slices.IndexFunc(answer["objects"].([]any), func(o any) bool { return pick(o, "id") == "p-picked" })
	expect(t, answer["objects"].([]any)[picked].(map[string]any), "two_places_possible", true, "place_not_determined", true)
	expect(t, read(t, p, files, `{"part":"object","id":"p-picked"}`), "plot.points.0.two_places_possible", true, "plot.points.0.place_not_determined", true)
	j := &job{Limits: usual(), Input: Input{Tool: &Tool{}}}
	now, err := j.open(t.Context(), files)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range now.result.Report.Conflicts {
		t.Errorf("good tapes are accused: %+v", c)
	}
}
