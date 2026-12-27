package survey

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/server/obs"
	"github.com/layer87-labs/nosquare/storage"
)

func refusal(t *testing.T, p *Pool, files map[string][]byte, tool Tool) string {
	t.Helper()
	tool.By, tool.Time = "Ada", "2026-12-23T10:00:00+00:00"
	_, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &tool})
	if err == nil {
		t.Fatalf("%s %s is not refused", tool.Name, tool.Args)
	}
	if fault.CodeOf(err) == fault.Internal {
		t.Fatalf("%s %s: %v", tool.Name, tool.Args, err)
	}
	return err.Error()
}

// patient is a pool that gives a busy machine time.
func patient() *Pool {
	limits := usual()
	limits.Timeout = 2 * time.Minute
	return pool(limits)
}

func holds(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in %q", want, text)
		}
	}
}

const (
	misplacedTable = `{"id":"e-lost","type":"core:table","object":"table","placement":{"host":{"point":"p-apple"}}}`
	table          = `{"id":"e-table","type":"core:table","object":"table","placement":{"host":{"element":"e-roof","edge":["p-roof-1","p-roof-2"]},"anchor":"p-roof-1"}}`
)

// A building that got an element on a point of the plot before that was refused stays open, other things in it can be
// changed, and the element can be taken out or put right.
func TestElementOnAPointOfThePlot(t *testing.T) {
	p := patient()
	good := example(t, "detached-house")
	position := `{"id":"o-lost-001","kind":"position","target":"e-lost","along":0,"height":0,"depth":0,"sigma":10,"source":"plan","by":"Ada","time":"2026-12-01"}` + "\n"
	stored := with(with(good, "model/elements/lost.yaml", `{"elements":[`+misplacedTable+`]}`), "observations/lost.jsonl", position)

	why := refusal(t, p, good, edits(`{"op":"add","kind":"element","values":`+misplacedTable+`}`))
	holds(t, why, "in: plot", "at: p-apple")
	if _, err := building.Load(t.Context(), storage.NewMemory(stored), building.Limits{}); err == nil {
		t.Error("the files are taken as new")
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Archive: zipped(t, "", stored)}); err == nil || fault.CodeOf(err) != fault.Ref {
		t.Errorf("an upload: %v", err)
	}

	answer, _ := asked(t, p, stored, Tool{Name: ToolCheck, Args: []byte(`{}`)})
	holds(t, fmt.Sprint(answer), "only_devices_on_points")
	// a sheet, a free object, a plan and an observation in the same call find the building open as well
	asked(t, p, stored, Tool{Name: ToolImport, Args: []byte(`{"date":"2026-12-23","entries":[{"field":"distance|p-living-1|p-living-2","value":"641"}]}`)})
	asked(t, p, stored, edits(`{"op":"place","place":{"template":"bed","room":"r-study","wall":["1","2"],"distance":"0"}}`))
	asked(t, p, stored, Tool{Name: ToolAdd, Args: []byte(`{"observations":[{"kind":"distance","from":"p-living-1","to":"p-living-2","value":6402,"sigma":3,"source":"survey"}]}`)})
	now, err := p.Derive(t.Context(), "ada", Input{Files: stored})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: stored, Add: &Addition{Session: "s", Geometry: gzipped(now.Geometry), Rows: []byte(`[{"kind":"distance","from":"p-living-1","to":"p-living-2","value":6402,"sigma":3,"source":"survey"}]`), By: "Ada", Time: "2026-12-23T10:00:00Z", Confirmed: true}}); err != nil {
		t.Errorf("measurements: %v", err)
	}
	_, r := asked(t, p, stored, edits(`{"op":"set","kind":"room","id":"r-living","values":{"name":"Parlour"}}`))
	if r.Files == nil {
		t.Error("nothing else can be changed")
	}
	holds(t, refusal(t, p, stored, edits(`{"op":"add","kind":"element","values":`+strings.Replace(misplacedTable, "e-lost", "e-second", 1)+`}`)), "e-second")
	_, r = asked(t, p, stored, edits(`{"op":"remove","kind":"element","id":"e-lost"}`))
	if _, err := building.Load(t.Context(), storage.NewMemory(r.Files), building.Limits{}); err != nil {
		t.Errorf("after it was removed: %v", err)
	}
	asked(t, p, stored, edits(`{"op":"set","kind":"element","id":"e-lost","values":{"placement":{"host":{"point":null,"room":"r-living","edge":["p-living-1","p-living-2"]},"anchor":"p-living-1"}}}`))
}

// A table at the edge of a roof had an empty room, and solar panels beside it ended the program.
func TestPanelsBesideAnObjectAtTheEaves(t *testing.T) {
	p := patient()
	files := with(example(t, "detached-house"), "model/elements/eaves.yaml", `{"elements":[`+table+`]}`)
	files["observations/eaves.jsonl"] = []byte(`{"id":"o-eaves-001","kind":"position","target":"e-table","along":500,"height":300,"depth":100,"sigma":10,"source":"plan","by":"Ada","time":"2026-12-01"}` + "\n")
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files}); err != nil {
		t.Fatal(err)
	}
	answer, _ := asked(t, p, files, Tool{Name: ToolPlanning, Language: "en", Via: "ai", Args: []byte(`{"panels":{"roof":"e-roof","plane":"north","width":1134,"length":1762}}`)})
	if n, _ := pick(answer, "panels.fields.0.count").(float64); n == 0 {
		t.Errorf("no panels: %v", pick(answer, "panels"))
	}
}

// The stack of a panic crosses the process as part of its answer and gets into the log, its value does not.
func TestStackOfAPanicIsLogged(t *testing.T) {
	var log bytes.Buffer
	p := NewPool(usual(), slog.New(slog.NewTextHandler(&log, nil)), obs.Meter{})
	var a answer
	func() {
		var err error
		func() {
			defer fault.Recover(&err)
			panic("name of a room")
		}()
		a = (&job{}).answer(nil, err)
	}()
	if len(a.Problems) == 0 || !strings.Contains(a.Stack, "answers_test.go") {
		t.Fatalf("%+v", a)
	}
	if _, err := p.outcome(context.Background(), a, nil, true); fault.CodeOf(err) != fault.Internal {
		t.Errorf("the answer: %v", err)
	}
	holds(t, log.String(), "level=ERROR", "answers_test.go")
	if strings.Contains(log.String(), "name of a room") {
		t.Error("what a panic was about can be content of a building")
	}
	if strings.Contains(a.Problems[0].Message, "name of a room") {
		t.Errorf("somebody reads %q", a.Problems[0].Message)
	}
	// one that cost only a part of the building is no refusal, but it is in the log too
	log.Reset()
	whole := (&job{stack: "a part was lost here"}).answer(&Result{}, nil)
	if _, err := p.outcome(context.Background(), whole, nil, false); err != nil {
		t.Error(err)
	}
	holds(t, log.String(), "level=ERROR", "a part was lost here")
}

func TestMessagesNameWhatIsAllowed(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	for _, c := range []struct {
		tool  Tool
		wants []string
	}{
		{edits(`{"op":"add","kind":"element","values":{"id":"e-bench","type":"core:bench","object":"bench","at":"p-apple"}}`), []string{"stands outside", "in: plot"}},
		{edits(`{"op":"add","kind":"element","in":"garden","values":{"id":"e-bench","type":"core:bench","object":"bench","at":"p-apple"}}`), []string{"in: plot"}},
		{edits(`{"op":"add","kind":"element","in":"garden","values":{"id":"e-box","type":"core:heater"}}`), []string{`"garden" is no place`, "in: plot"}},
		{edits(`{"op":"add","kind":"point","in":"structure","values":{"id":"p-x","kind":"beam"}}`), []string{"in: plot", "s-ground", "sys-"}},
		{edits(`{"op":"add","kind":"point","values":{"id":"p-x","kind":"beam"}}`), []string{"in: plot", "s-ground"}},
		{edits(`{"op":"add","kind":"room","in":"s-first","values":{"id":"r-x"}}`), []string{"s-ground", "s-upper"}},
		{edits(`{"op":"set","kind":"room","id":"r-lving","values":{"name":"x"}}`), []string{"r-living"}},
		{edits(`{"op":"set","kind":"room","id":"r-living","values":{"boundary":["p-living-1","p-living-2","p-livng-3"]}}`), []string{"p-livng-3 does not exist; there are: p-living-"}},
		{Tool{Name: ToolRead, Args: []byte(`{"part":"object","id":"n-boilr"}`)}, []string{"there is no object", "n-"}},
	} {
		c.tool.Language = "en"
		holds(t, refusal(t, p, files, c.tool), c.wants...)
	}
	// an element in a storey was always taken, the storey only says nothing
	asked(t, p, files, edits(`{"op":"add","kind":"element","in":"s-ground","values":{"id":"e-box","type":"core:heater","placement":{"host":{"room":"r-living","edge":["p-living-1","p-living-2"]},"anchor":"p-living-1"}}}`))
}

func TestReadADevice(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	answer, _ := asked(t, p, files, Tool{Name: ToolRead, Args: []byte(`{"part":"object","id":"n-kitchen-sink"}`)})
	if pick(answer, "geometry.position.0") == nil || pick(answer, "geometry.mounting_height") == nil || pick(answer, "geometry.room") != "r-kitchen" {
		t.Errorf("%v", pick(answer, "geometry"))
	}
}

func TestWhatCountsBesideANewValue(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	add := func(files map[string][]byte, confirmed bool, rows string) (map[string]any, map[string][]byte) {
		t.Helper()
		answer, r := asked(t, p, files, Tool{Name: ToolAdd, Language: "en", Confirmed: confirmed, Args: []byte(`{"observations":[` + rows + `]}`)})
		return answer, r.Files
	}
	const box = `{"op":"add","kind":"element","values":{"id":"e-box","type":"core:heater","placement":{"host":{"room":"r-living","edge":["p-living-1","p-living-2"]},"anchor":"p-living-1"}}}`
	files = edited(t, p, files, box)
	size := func(param string, value, sigma float64, source, more string) string {
		return fmt.Sprintf(`{"kind":"dimension","target":"e-box","param":%q,"value":%g,"sigma":%g,"source":%q%s}`, param, value, sigma, source, more)
	}
	answer, files := add(files, false, strings.Join([]string{size("width", 1000, 10, "survey", ""), size("depth", 300, 5, "survey", ""), size("height", 600, 5, "survey", ""),
		`{"kind":"position","target":"e-box","along":500,"height":100,"depth":0,"sigma":5}`}, ","))
	expect(t, answer, "values", nil)

	answer, files = add(files, false, size("width", 1200, 10, "survey", ""))
	expect(t, answer, "needs_confirmation", false, "values.0.id", "o-2026-12-23-ai-005", "values.0.counts_beside.0.id", "o-2026-12-23-ai-001",
		"values.0.counts_beside.0.value", 1000, "values.0.counts_beside.0.by", nil, "values.0.result.value", 1100)
	found := false
	for _, c := range pick(answer, "difference.changed").([]any) {
		if pick(c, "id") == "e-box" {
			found = true
			expect(t, c, "moved.size_mm.width.before", 1000, "moved.size_mm.width.after", 1100, "moved.size_mm.depth", nil)
		}
	}
	if !found {
		t.Error("the new size is not in the difference")
	}

	// one row takes the place of both
	answer, measured := add(files, false, size("width", 1300, 10, "survey", `,"replaces":"current"`))
	expect(t, answer, "needs_confirmation", false, "values.0.no_longer_counts.0.value", 1000, "values.0.no_longer_counts.1.value", 1200,
		"values.0.counts_beside", nil, "values.0.result.value", 1300, "observations.0.supersedes", "o-2026-12-23-ai-005", "observations.0.replaces", nil,
		"observations.1.kind", "note", "observations.1.supersedes", "o-2026-12-23-ai-001")
	if b, err := building.Load(t.Context(), storage.NewMemory(measured), building.Limits{}); err != nil || len(b.Values("e-box", "width")) != 1 {
		t.Errorf("%v", err)
	}

	// an estimate in the place of something measured is asked about, one beside it or in the place of another estimate is not
	guess := size("width", 1500, 50, "assumption", `,"replaces":"current"`)
	answer, _ = add(files, false, guess)
	expect(t, answer, "needs_confirmation", true)
	holds(t, fmt.Sprint(pick(answer, "doubtful")), "takes the place of a measured value", "1000", "1200")
	answer, guessed := add(files, true, guess)
	expect(t, answer, "needs_confirmation", false, "values.0.result.value", 1500)
	answer, _ = add(guessed, false, size("width", 1600, 50, "statement", `,"replaces":"current"`))
	expect(t, answer, "needs_confirmation", false, "values.0.result.value", 1600)
	answer, _ = add(files, false, size("width", 1500, 50, "assumption", ""))
	expect(t, answer, "needs_confirmation", false)
	answer, _ = add(files, false, size("width", 1500, 50, "assumption", `,"supersedes":"o-2026-12-23-ai-001"`))
	expect(t, answer, "needs_confirmation", true)

	// measured from the other end it is the same distance
	_, twice := add(files, false, `{"kind":"distance","from":"p-living-1","to":"p-living-2","value":6402,"instrument":"laser"}`)
	answer, _ = add(twice, false, `{"kind":"distance","from":"p-living-2","to":"p-living-1","value":6402,"instrument":"laser","replaces":"current"}`)
	if pick(answer, "values.0.no_longer_counts.0.id") == nil || pick(answer, "values.0.counts_beside") != nil {
		t.Errorf("%v", pick(answer, "values"))
	}

	// nothing is there: the row is only added. In edit_model it is the same.
	edit := edits(`{"op":"set","kind":"element","id":"e-box","values":{"name":"Box"}}`)
	edit.Args = []byte(strings.TrimSuffix(string(edit.Args), "}") + `,"observations":[` + size("width", 1300, 10, "survey", `,"replaces":"current"`) + `]}`)
	answer, _ = asked(t, p, files, edit)
	expect(t, answer, "values.0.result.value", 1300)

	for rows, want := range map[string]string{
		size("width", 1, 1, "survey", `,"replaces":"all"`):                                        `"current"`,
		size("width", 1, 1, "survey", `,"replaces":"current","supersedes":"o-2026-12-23-ai-001"`): "not both",
		`{"kind":"note","note":"x","replaces":"current"}`:                                         "takes the place of nothing",
	} {
		holds(t, refusal(t, p, files, Tool{Name: ToolAdd, Args: []byte(`{"observations":[` + rows + `]}`)}), want)
	}
}

func TestPreviewOfPanels(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	plan := func(args string) Tool {
		return Tool{Name: ToolPlanning, Language: "en", Via: "ai", Args: []byte(args)}
	}
	answer, _ := asked(t, p, files, plan(`{"panels":{"roof":"e-roof","plane":"north","width":1134,"length":1762}}`))
	expect(t, answer, "needs_confirmation", true, "panels.fields.0.plane", "north")
	for _, path := range []string{"panels.fields.0.count", "panels.fields.0.rows.0", "panels.fields.0.kept_free.0", "panels.fields.0.basis", "panels.note"} {
		if pick(answer, path) == nil {
			t.Errorf("%s is missing: %v", path, pick(answer, "panels"))
		}
	}
	if pick(answer, "panels.sun.0.id") == nil && pick(answer, "panels.sun_missing.0") == nil {
		t.Error("nothing about shade")
	}
	if x := pick(answer, "panels.sun_without"); x != nil {
		t.Errorf("everything has a shape and a size: %v", x)
	}
	// what casts no shade in these numbers is said beside them
	files["model/elements/around.yaml"] = []byte(`elements:
  - {id: "e-knot", name: "Barn", type: "core:neighbour", shade: {outline: [[-5000, 0], [-9000, 4000], [-5000, 4000], [-9000, 0]], height: 9000}}
`)
	answer, _ = asked(t, p, files, plan(`{"panels":{"roof":"e-roof","plane":"north","width":1134,"length":1762}}`))
	if x, _ := pick(answer, "panels.sun_without.0").(string); !strings.Contains(x, "No shade is counted from Barn") {
		t.Errorf("the shade that is missing is not named: %v", pick(answer, "panels"))
	}
	var knots strings.Builder // with all names said, the reason at the end would be cut off
	for n := range 14 {
		fmt.Fprintf(&knots, "  - {id: \"e-knot-%d\", name: \"Barn %d %s\", type: \"core:neighbour\", shade: {outline: [[-5000, 0], [-9000, 4000], [-5000, 4000], [-9000, 0]], height: 9000}}\n", n, n, strings.Repeat("behind the lane ", 12))
	}
	files["model/elements/around.yaml"] = []byte("elements:\n" + knots.String())
	answer, _ = asked(t, p, files, plan(`{"panels":{"roof":"e-roof","plane":"north","width":1134,"length":1762}}`))
	if x, _ := pick(answer, "panels.sun_without.0").(string); !strings.Contains(x, "Barn 9") || strings.Contains(x, "Barn 10") || !strings.HasSuffix(x, "… and 4 more: the outline crosses itself") {
		t.Errorf("of very many the first ten are named, and why: %q", x)
	}
	none := plan(`{"panels":{"roof":"e-roof","plane":"north","width":4900,"length":5000}}`)
	holds(t, refusal(t, p, files, none), "no panel fits", "4900 mm along", "5000 mm up", "300 mm away")
	var fields strings.Builder
	for n := range 14 {
		fmt.Fprintf(&fields, "  - {id: \"e-field-%d\", name: \"Field %d\", type: \"core:solar_panels\", state: \"planned\", panels: {roof: \"e-roof\", plane: \"north\", size: [300, 300], upright: true, gap: 20, edge: 100, clearance: 0, places: [[%d, 200]]}}\n", n, n, 500+n*400)
	}
	full := maps.Clone(files)
	full["model/elements/fields.yaml"] = []byte("elements:\n" + fields.String())
	if said := fmt.Sprint(refusal(t, p, full, none)); !strings.Contains(said, "and goes around") || !strings.Contains(said, "more") || strings.Contains(said, "Field 13") {
		t.Errorf("of very many the first ten are named: %s", said)
	}
	none.Via = "browser" // its page says so beside the field and offers to change it
	none.Confirmed = true
	asked(t, p, files, none)
	holds(t, refusal(t, p, files, plan(`{"panels":{"roof":"e-roof","plane":"north","width":1134,"length":1762,"take_away":[[1,1]]}}`)), "once the field is there")
	holds(t, refusal(t, p, files, plan(`{"sky":{"latitude":50},"remove":["e-x"]}`)), "not several at once")
}

// A band is given as a whole, so what is left out of it goes; the answer says so. What stands next door keeps it.
func TestWhatAChangeOfThePlanLeavesOut(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	change := func(args string) (map[string]any, *Result) {
		t.Helper()
		return asked(t, p, files, Tool{Name: ToolPlanning, Language: "en", Via: "ai", Args: []byte(args)})
	}
	answer, r := change(`{"device":{"type":"net:access_point","storey":"s-ground","x":3000,"y":3000,"height":2300,"power_is":"conducted","radio_source":"data sheet",
		"bands":[{"band":"wlan_5","power":20,"gain":4}]}}`)
	id := strings.TrimPrefix(pick(answer, "remarks.0").(string), "planned: ")
	files = r.Files
	answer, _ = change(`{"radio":{"device":"` + id + `","radio_source":"data sheet","bands":[{"band":"wlan_5","power":21}]}}`)
	holds(t, fmt.Sprint(pick(answer, "remarks")), "net.wlan_5_gain (was 4)", "net.radio_power_is (was conducted)")
	answer, _ = change(`{"radio":{"device":"` + id + `","radio_source":"data sheet","power_is":"conducted","bands":[{"band":"wlan_5","power":21,"gain":4}]}}`)
	expect(t, answer, "remarks", nil)

	files = example(t, "detached-house")
	_, r = change(`{"shade":{"id":"e-next-door","height":9000}}`)
	answer, _ = asked(t, p, r.Files, Tool{Name: ToolPlanned, Language: "en"})
	expect(t, answer, "around.0.name", "Flats next door", "around.0.height", 9000)
}

// A new U-value may have the insulation in it that was named before, so that goes; the answer says so.
func TestWhatANewUValueLeavesOut(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	write := func(args string) (map[string]any, *Result) {
		t.Helper()
		return asked(t, p, files, Tool{Name: ToolWriteHeat, Language: "en", Via: "ai", Args: []byte(args)})
	}
	_, r := write(`{"values":[{"objects":["w-living-out-1"],"u":1.2,"added_thickness":120,"added_conductivity":0.035}]}`)
	files = r.Files
	answer, _ := write(`{"values":[{"objects":["w-living-out-1"],"u":0.3}]}`)
	holds(t, fmt.Sprint(pick(answer, "remarks")), "insulation of 120 mm that was put on later (w-living-out-1)")
	answer, _ = write(`{"values":[{"objects":["w-living-out-1"],"remove":true}]}`)
	if text := fmt.Sprint(pick(answer, "remarks")); strings.Contains(text, "left out") {
		t.Error(text)
	}
}

// An assumption keeps the floor of a room as high as its storey, so a height measured at one corner was almost without
// effect, and nothing said so.
func TestHeightOfAFloorThatAnAssumptionHolds(t *testing.T) {
	p := patient()
	files := example(t, "detached-house")
	lower := func(more string) string {
		return `{"kind":"level_transfer","from":"s-ground","to":"p-utility-1","value":-420,"sigma":30,"source":"statement"` + more + `}`
	}
	add := func(row string, confirmed bool) (map[string]any, *Result) {
		t.Helper()
		return asked(t, p, files, Tool{Name: ToolAdd, Language: "en", Confirmed: confirmed, Args: []byte(`{"observations":[` + row + `]}`)})
	}
	utility := func(answer map[string]any) any {
		for _, c := range pick(answer, "difference.changed").([]any) {
			if pick(c, "id") == "r-utility" {
				return pick(c, "moved.floor_mm.after")
			}
		}
		return nil
	}
	answer, _ := add(lower(""), false)
	expect(t, answer, "needs_confirmation", true, "values.0.held_by.0", "o-assumed-0009")
	if got, _ := pick(answer, "values.0.result.value").(float64); got > 0 || got < -100 {
		t.Errorf("the model takes %g", got)
	}
	holds(t, fmt.Sprint(pick(answer, "doubtful")), "-420 mm was entered", "o-assumed-0009", "replaces: current")
	answer, _ = add(lower(""), true)
	expect(t, answer, "needs_confirmation", false)

	answer, r := add(lower(`,"replaces":"current"`), false)
	expect(t, answer, "needs_confirmation", false, "values.0.result.value", -420, "values.0.held_by", nil, "values.0.no_longer_counts.0.id", "o-assumed-0009",
		"observations.1.supersedes", "o-assumed-0009", "observations.1.to", nil, "observations.1.source", "assumption")
	if got := utility(answer); got != -420.0 {
		t.Errorf("the floor lies at %v", got)
	}
	// from the other end, a second time, and at another corner of the same room
	files = r.Files
	answer, _ = add(`{"kind":"level_transfer","from":"s-ground","to":"p-utility-1","value":-400,"sigma":10,"source":"survey","replaces":"current"}`, false)
	expect(t, answer, "values.0.no_longer_counts.0.value", -420, "values.0.result.value", -400)
	// every corner of a level floor is the same thing: another one takes the place of the first, or counts beside it
	at := func(corner string, value int, more string) string {
		return fmt.Sprintf(`{"kind":"level_transfer","from":"s-ground","to":"p-utility-%s","value":%d,"sigma":10,"source":"survey"%s}`, corner, value, more)
	}
	answer, _ = add(at("3", -300, `,"replaces":"current"`), false)
	expect(t, answer, "values.0.no_longer_counts.0.value", -420, "values.0.counts_beside", nil, "values.0.result.value", -300)
	answer, _ = add(at("3", -300, ""), false)
	expect(t, answer, "values.0.no_longer_counts", nil, "values.0.counts_beside.0.value", -420)
	// both corners are given in one call: neither replaces the other
	answer, _ = add(at("3", -300, `,"replaces":"current"`)+","+at("2", -310, `,"replaces":"current"`), false)
	expect(t, answer, "values.0.no_longer_counts.0.value", -420, "values.0.counts_beside.0.value", -310, "values.1.counts_beside.0.value", -300)
	// the corners of a floor with a slope are something else each
	level := files["model/storeys/ground.yaml"]
	if level == nil {
		t.Fatal("where are the rooms?")
	}
	sloped := edits(`{"op":"set","kind":"room","id":"r-utility","values":{"floor":{"surface":"plane"}}}`)
	_, r = asked(t, p, files, sloped)
	files = r.Files
	answer, _ = add(at("3", -300, `,"replaces":"current"`), true)
	expect(t, answer, "values.0.no_longer_counts", nil)
	files = example(t, "detached-house")
	// from floor to floor, of a room that hangs at the hall now, and never both at once
	hall := func(value string) string {
		return `{"kind":"level_transfer","from":"p-hall-1","to":"p-utility-1","value":` + value + `,"sigma":5,"source":"survey","replaces":"current"}`
	}
	files = example(t, "detached-house")
	answer, r = add(hall("-300"), false)
	expect(t, answer, "needs_confirmation", false, "values.0.result.value", -300, "observations.1.target.room", "r-utility", "observations.2", nil)
	files = r.Files
	answer, r = add(`{"kind":"level_transfer","from":"p-utility-1","to":"p-hall-1","value":280,"sigma":5,"source":"survey","replaces":"current"}`, false)
	expect(t, answer, "values.0.no_longer_counts.0.value", 300, "values.0.result.value", 280, "observations.1", nil)
	files = r.Files
	answer, _ = asked(t, p, files, Tool{Name: ToolRead, Args: []byte(`{"part":"object","id":"r-hall"}`)})
	expect(t, answer, "geometry.floor.determined", true)
	// at other corners of both rooms, from the other end
	answer, _ = add(`{"kind":"level_transfer","from":"p-utility-2","to":"p-hall-2","value":310,"sigma":5,"source":"survey","replaces":"current"}`, false)
	expect(t, answer, "values.0.no_longer_counts.0.value", 280, "values.0.counts_beside", nil, "values.0.result.value", 310)
	if moved := fmt.Sprint(pick(answer, "difference.changed")); strings.Contains(moved, "r-hall") || !strings.Contains(moved, "r-utility") {
		t.Errorf("only the utility room moves: %s", moved)
	}
	// a step at a door between two rooms that both hang at their storey, from a sheet
	files = example(t, "terraced-house")
	answer, _ = asked(t, p, files, Tool{Name: ToolImport, Args: []byte(`{"date":"2026-12-23","entries":[{"field":"transfer|p-washroom-door-j1|p-washroom-door-j3","value":"15 cm"}]}`)})
	expect(t, answer, "needs_confirmation", true)
	if got, _ := pick(answer, "values.0.result.value").(float64); got < 30 || got > 80 {
		t.Errorf("the step is %g", got)
	}
	answer, _ = add(`{"kind":"level_transfer","from":"p-washroom-door-j1","to":"p-washroom-door-j3","value":150,"sigma":2,"source":"survey","replaces":"current"}`, false)
	if got, _ := pick(answer, "values.0.result.value").(float64); math.Abs(got-150) > 2 {
		t.Errorf("the step is %g: %v", got, answer["values"])
	}
	// a rough height is lost as well, and that is asked about
	files = example(t, "detached-house")
	for _, c := range [][2]int{{-100, 50}, {-60, 30}, {-100, 60}} {
		answer, _ = add(fmt.Sprintf(`{"kind":"level_transfer","from":"s-ground","to":"p-utility-1","value":%d,"sigma":%d,"source":"statement"}`, c[0], c[1]), false)
		expect(t, answer, "needs_confirmation", true, "values.0.held_by.0", "o-assumed-0009")
	}
	// so little needs no question, but the answer says it
	answer, _ = add(`{"kind":"level_transfer","from":"s-ground","to":"p-utility-1","value":-8,"sigma":10,"source":"survey"}`, false)
	expect(t, answer, "needs_confirmation", false, "values.0.held_by.0", "o-assumed-0009")
	if pick(answer, "values.0.result.value") == nil {
		t.Error("the answer does not say what comes out")
	}
}

// An estimate that takes the place of a measured value is asked about, whichever of the rows comes first.
func TestAnEstimateAfterANote(t *testing.T) {
	p, files := patient(), example(t, "detached-house")
	_, r := asked(t, p, files, Tool{Name: ToolAdd, Confirmed: true, Args: []byte(`{"observations":[{"kind":"dimension","target":"e-chair-1","param":"width","value":1000,"sigma":5,"source":"survey"}]}`)})
	var id string
	for name, data := range r.Files {
		if string(files[name]) != string(data) && strings.HasPrefix(name, "observations/") {
			id = regexp.MustCompile(`"id":\s*"([^"]+)"`).FindAllStringSubmatch(string(data), -1)[0][1]
		}
	}
	note := `{"kind":"note","note":"was wrong","supersedes":"` + id + `"}`
	estimate := `{"kind":"dimension","target":"e-chair-1","param":"width","value":900,"sigma":50,"source":"assumption"}`
	for _, rows := range []string{note + "," + estimate, estimate + "," + note} {
		answer, _ := asked(t, p, r.Files, Tool{Name: ToolAdd, Language: "en", Args: []byte(`{"observations":[` + rows + `]}`)})
		expect(t, answer, "needs_confirmation", true)
		holds(t, fmt.Sprint(pick(answer, "doubtful")), "takes the place of a measured value: "+id)
	}
	// a note alone is no estimate
	answer, _ := asked(t, p, r.Files, Tool{Name: ToolAdd, Language: "en", Args: []byte(`{"observations":[` + note + `]}`)})
	expect(t, answer, "needs_confirmation", false)
}

// Many values in one call: the answer stays within its size, and the time does not grow with the square.
func TestManyValuesThatReplaceOthers(t *testing.T) {
	p, files := patient(), example(t, "detached-house")
	var rows []string
	for i := range 300 {
		rows = append(rows, fmt.Sprintf(`{"kind":"level_transfer","from":"s-ground","to":"p-utility-%d","value":%d,"sigma":10,"source":"survey"}`, i%3+1, -400-i%7))
	}
	answer, _ := asked(t, p, files, Tool{Name: ToolAdd, Language: "en", Args: []byte(`{"observations":[` + strings.Join(rows, ",") + `]}`)})
	expect(t, answer, "needs_confirmation", true)
	kept, _ := answer["values"].([]any)
	more, _ := answer["values_not_shown"].(float64)
	if len(kept) == 0 || len(kept)+int(more) != 300 {
		t.Errorf("%d values and %g more", len(kept), more)
	}
	if doubts := answer["doubtful"].([]any); len(doubts) > 2*shownDoubts+2 {
		t.Errorf("%d doubts", len(doubts))
	}
}

// The width of an opening follows from its jambs. A width that is given nevertheless is stored, and the answer says that it
// changes nothing and what would.
func TestAWidthThatTheJambsDecide(t *testing.T) {
	p, files := patient(), example(t, "detached-house")
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var o *building.Opening
	for _, s := range b.Storeys {
		for _, x := range s.Openings {
			o = cmp.Or(o, x)
		}
	}
	row := func(value int) Tool {
		return Tool{Name: ToolAdd, Language: "en", Args: fmt.Appendf(nil, `{"observations":[{"kind":"dimension","target":%q,"param":"width","value":%d,"sigma":5,"source":"survey"}]}`, o.ID, value)}
	}
	answer, _ := asked(t, p, files, row(4321))
	holds(t, fmt.Sprint(pick(answer, "values.0.not_used")), o.Jambs.Inside[0], o.Jambs.Inside[1])
	width, _ := pick(answer, "values.0.result.value").(float64)
	if width < 300 || width > 4000 {
		t.Errorf("the opening is %g mm wide", width)
	}
	answer, _ = asked(t, p, files, row(int(math.Round(width))))
	expect(t, answer, "values", nil)
}

// Other heights hold a floor as well as assumptions do, and the answer names the one that does.
func TestHeightThatOtherHeightsHold(t *testing.T) {
	p, files := patient(), example(t, "detached-house")
	height := func(from, to string, value int, more string) string {
		return fmt.Sprintf(`{"kind":"level_transfer","from":%q,"to":%q,"value":%d,"sigma":30,"source":"survey"%s}`, from, to, value, more)
	}
	add := func(row string) (map[string]any, *Result) {
		t.Helper()
		return asked(t, p, files, Tool{Name: ToolAdd, Language: "en", Args: []byte(`{"observations":[` + row + `]}`)})
	}
	const current = `,"replaces":"current"`
	answer, r := add(strings.Replace(height("s-ground", "p-utility-1", -420, current), "survey", "statement", 1))
	expect(t, answer, "needs_confirmation", false, "values.0.result.value", -420)
	old := pick(answer, "observations.0.id").(string)
	files = r.Files

	// the same floor from the storey above, and from another room
	for _, row := range []string{height("s-upper", "p-utility-3", -3100, current), height("p-hall-1", "p-utility-3", -300, current)} {
		answer, _ = add(row)
		expect(t, answer, "needs_confirmation", true, "values.0.held_by.0", old, "values.0.held_by.1", nil)
		holds(t, fmt.Sprint(pick(answer, "doubtful")), "because "+old+" gives -420 mm from s-ground to p-utility-1", "supersedes")
		if pick(answer, "values.0.result.value") == nil {
			t.Error("the answer does not say what comes out")
		}
	}
	// said and not measured: it can go
	answer, _ = add(height("s-ground", "p-utility-3", -410, current))
	expect(t, answer, "needs_confirmation", false, "values.0.no_longer_counts.0.id", old)
	files = example(t, "detached-house")
	answer, r = add(height("s-ground", "p-utility-1", -420, current))
	old, files = pick(answer, "observations.0.id").(string), r.Files
	// a measured height at another corner goes only when the person says so
	answer, _ = add(height("s-ground", "p-utility-3", -410, current))
	expect(t, answer, "needs_confirmation", true, "values.0.no_longer_counts.0.id", old, "values.0.result.value", -410)
	holds(t, fmt.Sprint(pick(answer, "doubtful")), "measured at another corner", old)
	answer, _ = add(height("s-ground", "p-utility-1", -410, current)) // the same corner once more
	expect(t, answer, "needs_confirmation", false, "values.0.no_longer_counts.0.id", old)
	answer, _ = add(height("s-ground", "p-utility-3", -410, "")) // both count
	expect(t, answer, "needs_confirmation", false, "values.0.counts_beside.0.id", old)
}

// At a corner that two rooms share nobody knows which floor is meant.
func TestHeightAtACornerOfTwoRooms(t *testing.T) {
	p, files := patient(), example(t, "detached-house")
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	ring, _ := json.Marshal(append(slices.Clone(b.Room("r-hall").Boundary), "p-utility-1"))
	_, r := asked(t, p, files, Tool{Name: ToolEdit, Language: "en", Confirmed: true, Args: fmt.Appendf(nil, `{"operations":[{"op":"set","kind":"room","id":"r-hall","values":{"boundary":%s}}]}`, ring)})
	row := `{"observations":[{"kind":"level_transfer","from":"s-ground","to":"p-utility-1","value":-420,"sigma":30,"source":"statement","replaces":"current"}]}`
	answer, _ := asked(t, p, r.Files, Tool{Name: ToolAdd, Language: "en", Args: []byte(row)})
	expect(t, answer, "needs_confirmation", true)
	holds(t, fmt.Sprint(pick(answer, "doubtful")), "The corner belongs to", "r-hall", "r-utility")
}
