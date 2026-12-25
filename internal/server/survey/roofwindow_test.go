package survey

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
)

func windowsOf(t *testing.T, p *Pool, files map[string][]byte) *RoofWindows {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolRoofWindows, Language: "en"})
	var page RoofWindows
	if err := json.Unmarshal(r.Answer, &page); err != nil {
		t.Fatal(err)
	}
	return &page
}

func windowBy(t *testing.T, p *Pool, files map[string][]byte, args string) (*Result, error) {
	t.Helper()
	return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRoofWindow, Language: "en", Via: "browser", By: "Ada", Time: "2026-12-25T04:00:00Z", Confirmed: true, Args: []byte(args)}})
}

func mustWindow(t *testing.T, p *Pool, files map[string][]byte, args string) *Result {
	t.Helper()
	r, err := windowBy(t, p, files, args)
	if err != nil {
		t.Fatalf("%s: %v", args, err)
	}
	return r
}

func windowArgs(window, place, source string, width, height, left, below float64) string {
	return fmt.Sprintf(`{"window":%q,"place":%q,"source":%q,"values":{"width":%g,"height":%g,"left":%g,"below":%g}}`, window, place, source, width, height, left, below)
}

func windowIn(t *testing.T, r *Result, id string) *geometry.Element {
	t.Helper()
	g := derived(t, r)
	i := slices.IndexFunc(g.Elements, func(e *geometry.Element) bool { return e.ID == id })
	if i < 0 {
		t.Fatalf("no %s", id)
	}
	return g.Elements[i]
}

func windowPlaceOf(t *testing.T, w *RoofWindows, inside bool, side int) WindowPlace {
	t.Helper()
	i := slices.IndexFunc(w.Places, func(x WindowPlace) bool { return x.Inside == inside && x.Side == side })
	if i < 0 {
		t.Fatalf("no place at side %d in %+v", side, w.Places)
	}
	return w.Places[i]
}

// The room is 10 m by 8 m, its slope goes up at 45° from 1 m above the floor at the inner side of wall A, which is y = 0,
// and the eaves are at y = -300. Worked out by hand.
func TestRoofWindowByHand(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1000, "survey", "ridge", 5000, "survey", "thickness", 200, "plan")).Files
	page := windowsOf(t, p, files)
	if !page.Roof || len(page.Sides) != 2 || len(page.Places) != 4 || len(page.Windows) != 0 {
		t.Fatalf("%+v", page)
	}
	inside, outside := windowPlaceOf(t, page, true, 1), windowPlaceOf(t, page, false, 1)
	// who looks at wall A from inside has the east to the left, who stands before the house the west
	if !near(inside.From[0], 10_000) || !near(inside.From[1], 0) || !near(outside.From[0], -300) || !near(outside.From[1], -300) || inside.Room != "Room" {
		t.Fatalf("%+v %+v", inside, outside)
	}

	one := mustWindow(t, p, files, windowArgs("", inside.ID, "survey", 800, 1200, 1000, 1800))
	w := windowIn(t, one, "e-roof-window")
	// 800 mm into the room the slope is 1.8 m high, and from there straight through 200 mm of roof
	if !near(w.Position[0], 8600) || !near(w.Position[1], 800-141.4) || !near(w.Position[2], 1800+141.4) || string(w.SizeProvenance) != "survey" {
		t.Errorf("%v %s", w.Position, w.SizeProvenance)
	}
	if roof := theRoof(t, one); len(roof.Planes[0].Holes) != 1 || len(roof.Planes[1].Holes) != 0 {
		t.Error("the roof is not open there")
	}
	two := mustWindow(t, p, one.Files, windowArgs("", outside.ID, "plan", 1000, 1400, 2000, 3000))
	w = windowIn(t, two, "e-roof-window-2")
	if !near(w.Position[0], 1700) || !near(w.Position[1], -300+2121.3) || string(w.SizeProvenance) != "plan" || w.Room == nil {
		t.Errorf("%v %s", w.Position, w.SizeProvenance)
	}
	// what was measured is in the files as it was measured
	rows := string(two.Files["observations/"+windowSession+".jsonl"])
	for _, want := range []string{`"param": "offset", "sigma": 10, "source": "survey", "target": "e-roof-window", "value": 1000`, `"param": "sill_height", "sigma": 10, "source": "survey", "target": "e-roof-window", "value": 1800`,
		`"along": 2000, "depth": 0, "height": 3000`} {
		if !strings.Contains(rows, want) {
			t.Errorf("no %s in\n%s", want, rows)
		}
	}
	page = windowsOf(t, p, two.Files)
	if len(page.Windows) != 2 || page.Windows[0].Place != inside.ID || page.Windows[1].Place != outside.ID || page.Windows[1].Name != "Roof window 2" || !page.Windows[0].Lies ||
		page.Windows[0].Values[WindowBelow] != (RoofValue{1800, "survey"}) || page.Windows[1].Values[WindowLeft] != (RoofValue{2000, "plan"}) {
		t.Fatalf("%+v", page.Windows)
	}

	// a change writes only what is new, and the same again nothing
	moved := mustWindow(t, p, two.Files, windowArgs("e-roof-window", inside.ID, "survey", 800, 1200, 1500, 1800))
	if w := windowIn(t, moved, "e-roof-window"); !near(w.Position[0], 8100) {
		t.Errorf("%v", w.Position)
	}
	if a, b := strings.Count(rows, "\n"), strings.Count(string(moved.Files["observations/"+windowSession+".jsonl"]), "\n"); b != a+1 {
		t.Errorf("%d rows, then %d", a, b)
	}
	moved = mustWindow(t, p, moved.Files, windowArgs("e-roof-window-2", outside.ID, "plan", 1000, 1400, 2500, 3000))
	if w := windowIn(t, moved, "e-roof-window-2"); !near(w.Position[0], 2200) {
		t.Errorf("%v", w.Position)
	}
	if _, err := windowBy(t, p, moved.Files, windowArgs("e-roof-window-2", outside.ID, "plan", 1000, 1400, 2500, 3000)); err == nil || !strings.Contains(err.Error(), "nothing has changed") {
		t.Error(err)
	}
	// and removing leaves nothing of it
	gone := mustWindow(t, p, moved.Files, `{"window":"e-roof-window","remove":true}`)
	if page := windowsOf(t, p, gone.Files); len(page.Windows) != 1 || page.Windows[0].ID != "e-roof-window-2" || strings.Contains(string(gone.Files["observations/"+windowSession+".jsonl"]), `"e-roof-window"`) {
		t.Errorf("%+v", page.Windows)
	}
	if len(theRoof(t, gone).Planes[0].Holes) != 1 {
		t.Error("the hole of the window is still there")
	}
}

// From every side, and on a flat roof, a window lies the right way round and where it was measured.
func TestRoofWindowOnEverySide(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	for name, x := range map[string]struct {
		roof string
		side int
		at   [2]float64 // of the middle of the lower edge, 3 m from the left and 1 m up a slope of 45°
	}{
		"gable A/C, side 2": {roofOf("gable", "outside", "A", "eaves", 1000, "plan", "pitch", 45, "plan"), 2, [2]float64{10300 - 3000, 8300 - 707.1}},
		"gable B/D, side 1": {roofOf("gable", "outside", "B", "eaves", 1000, "plan", "pitch", 45, "plan"), 1, [2]float64{10300 - 707.1, -300 + 3000}},
		"level":             {roofOf("flat", "outside", "", "eaves", 3000, "plan"), 1, [2]float64{-300 + 3000, -300 + 1000}},
		"falls to B":        {roofOf("flat", "outside", "B", "eaves", 3000, "plan", "fall", 2, "plan"), 1, [2]float64{10300 - 999.8, -300 + 3000}},
	} {
		files := mustRoof(t, p, files, x.roof).Files
		page := windowsOf(t, p, files)
		r := mustWindow(t, p, files, windowArgs("", windowPlaceOf(t, page, false, x.side).ID, "survey", 800, 1200, 3000, 1000))
		w := windowIn(t, r, "e-roof-window")
		if !near(w.Position[0], x.at[0]) || !near(w.Position[1], x.at[1]) || len(w.Solids) != 1 {
			t.Errorf("%s: %v, want %v", name, w.Position, x.at)
		}
		if strings.HasPrefix(x.roof, `{"shape":"flat"`) && slices.ContainsFunc(page.Places, func(x WindowPlace) bool { return x.Inside }) {
			t.Errorf("%s: a level ceiling has no slope to measure at", name)
		}
	}
	if page := windowsOf(t, p, files); page.Roof || len(page.Places) != 0 {
		t.Errorf("%+v", page)
	}
}

// Measured from the real edge, a window comes to its place when the overhang becomes known.
func TestRoofWindowAndTheOverhang(t *testing.T) {
	p := pool(usual())
	roof := []any{"eaves", 1000, "plan", "pitch", 45, "plan"}
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "outside", "A", roof...)).Files
	page := windowsOf(t, p, files)
	if !page.Short {
		t.Error("nothing says that the overhang is not known")
	}
	files = mustWindow(t, p, files, windowArgs("", windowPlaceOf(t, page, false, 1).ID, "plan", 800, 1200, 3000, 2000)).Files
	r := mustRoof(t, p, files, roofOf("gable", "outside", "A", append(roof, "overhang", 500, "plan", "sides", 400, "plan")...))
	if w := windowIn(t, r, "e-roof-window"); !near(w.Position[0], -700+3000) || !near(w.Position[1], -800+1414.2) {
		t.Errorf("%v", w.Position)
	}
	if windowsOf(t, p, r.Files).Short {
		t.Error("the overhang is known")
	}
}

func TestRoofWindowRefuses(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1000, "survey", "ridge", 5000, "survey")).Files
	page := windowsOf(t, p, files)
	in, out := windowPlaceOf(t, page, true, 1).ID, windowPlaceOf(t, page, false, 1).ID
	files = mustWindow(t, p, files, windowArgs("", in, "survey", 800, 1200, 1000, 1800)).Files
	for args, want := range map[string]string{
		windowArgs("", in, "", 800, 1200, 1000, 1800):                                 "say where the measures come from",
		windowArgs("", "side x 1", "plan", 800, 1200, 1000, 1800):                     "choose the side",
		windowArgs("", out, "plan", 80, 1200, 1000, 1800):                             "cannot be right",
		windowArgs("", in, "plan", 800, 1200, 1000, 0):                                "cannot be right",
		`{"place":"` + in + `","source":"plan","values":{"width":800,"height":1200}}`: "all four measures",
		`{"place":"` + in + `","source":"plan","values":{"depth":800}}`:               "no such measure",
		windowArgs("", in, "plan", 800, 1200, 5000, 500):                              "slope above this wall",
		windowArgs("", in, "plan", 800, 1200, 5000, 4800):                             "slope above this wall",
		windowArgs("", out, "plan", 800, 1200, 100, 1000):                             "reaches beyond",
		windowArgs("", out, "plan", 800, 1200, 3000, 6000):                            "reaches beyond",
		windowArgs("", in, "plan", 800, 1200, 1200, 1900):                             "in this place already",
		windowArgs("e-nothing", in, "plan", 800, 1200, 1200, 1900):                    "no such roof window",
		windowArgs("e-roof-window", out, "plan", 800, 1200, 1200, 1900):               "choose the side",
		`{"remove":true}`:                   "no such roof window",
		`{"window":"e-roof","remove":true}`: "no such roof window",
	} {
		if _, err := windowBy(t, p, files, args); err == nil || fault.CodeOf(err) != fault.Usage && fault.CodeOf(err) != fault.Ref || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
}

// Windows that came with the files are listed. The form changes those whose measures it can show.
func TestRoofWindowsFromFiles(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	page := windowsOf(t, p, files)
	if len(page.Windows) != 3 {
		t.Fatalf("%+v", page.Windows)
	}
	for _, w := range page.Windows {
		if !w.Lies || w.Side == "" || w.Room == "" || w.Values[WindowWidth].Value == 0 {
			t.Errorf("%+v", w)
		}
		if w.Place != "" { // it comes back as it was
			v := w.Values
			_, err := windowBy(t, p, files, windowArgs(w.ID, w.Place, "survey", v[WindowWidth].Value, v[WindowHeight].Value, v[WindowLeft].Value, v[WindowBelow].Value))
			if err == nil || !strings.Contains(err.Error(), "nothing has changed") {
				t.Errorf("%+v: %v", w, err)
			}
		} else if _, err := windowBy(t, p, files, windowArgs(w.ID, page.Places[0].ID, "survey", 800, 1200, 1000, 1000)); err == nil || !strings.Contains(err.Error(), "cannot show") {
			t.Errorf("%s: %v", w.ID, err)
		}
		if left := windowsOf(t, p, mustWindow(t, p, files, `{"window":"`+w.ID+`","remove":true}`).Files); len(left.Windows) != 2 {
			t.Errorf("%s is still there", w.ID)
		}
	}
	t.Logf("%+v", page.Windows)
}

func withLines(t *testing.T, files map[string][]byte, path string, pairs ...string) map[string][]byte {
	t.Helper()
	files = maps.Clone(files)
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(string(files[path]), pairs[i]) {
			t.Fatalf("no %s in %s", pairs[i], path)
		}
		files[path] = []byte(strings.ReplaceAll(string(files[path]), pairs[i], pairs[i+1]))
	}
	return files
}

// gutterPoint puts a further point on the eaves of the south side, as a gutter that ends there does.
func gutterPoint(t *testing.T, files map[string][]byte, y int) map[string][]byte {
	t.Helper()
	files = withLines(t, files, "model/elements/roof.yaml", `  - {id: "p-roof-1", kind: "roof"}`, `  - {id: "p-roof-1", kind: "roof"}`+"\n"+`  - {id: "p-roof-x", kind: "roof"}`,
		`points: ["p-roof-1", "p-roof-2",`, `points: ["p-roof-1", "p-roof-x", "p-roof-2",`)
	files = withLines(t, files, "model/systems/rain-water.yaml", `edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1"`, `edge: ["p-roof-1", "p-roof-x"]}, anchor: "p-roof-1"`,
		`edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-2"`, `edge: ["p-roof-x", "p-roof-2"]}, anchor: "p-roof-2"`)
	files["observations/plan.jsonl"] = append(slices.Clone(files["observations/plan.jsonl"]),
		fmt.Sprintf(`{"id": "o-plan-9001", "kind": "coordinate", "at": "p-roof-x", "value": [5000, %d, 3696.2], "sigma": 30, "instrument": "plan", "source": "plan"}`+"\n", y)...)
	return files
}

// The eaves run from x = -300 to 11020. A further point on them moves neither end.
func TestRoofWindowAboveEavesWithAFurtherPoint(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	// the planned panels go out of the way of a planned window, and are not what this is about
	delete(files, "model/elements/solar.yaml")
	whole := windowPlaceOf(t, windowsOf(t, p, files), false, 1)
	parted := gutterPoint(t, files, -500)
	page := windowsOf(t, p, parted)
	place := windowPlaceOf(t, page, false, 1)
	if place.ID != whole.ID || !near(place.From[0], -300) || !near(place.Length, 11_320) || !near(place.Length, whole.Length) {
		t.Fatalf("%+v, without the point %+v", place, whole)
	}
	for _, left := range []float64{1500, 5300, 9800} { // on the first piece, over the point, on the second
		args := windowArgs("", place.ID, "survey", 800, 1200, left, 300)
		a, b := mustWindow(t, p, files, args), mustWindow(t, p, parted, args)
		x, y := windowIn(t, a, "e-roof-window"), windowIn(t, b, "e-roof-window")
		if !near(y.Position[0], left-300) || !near(x.Position[0], y.Position[0]) || !near(x.Position[1], y.Position[1]) || !near(x.Position[2], y.Position[2]) {
			t.Errorf("%g: %v, without the point %v", left, y.Position, x.Position)
		}
		page := windowsOf(t, p, b.Files)
		i := slices.IndexFunc(page.Windows, func(w RoofWindow) bool { return w.ID == "e-roof-window" })
		if w := page.Windows[i]; w.Place != place.ID || w.Values[WindowLeft].Value != left {
			t.Errorf("%g: it comes back as %+v", left, w)
		}
		moved := mustWindow(t, p, b.Files, windowArgs("e-roof-window", place.ID, "survey", 800, 1200, left+10, 300))
		if w := windowIn(t, moved, "e-roof-window"); !near(w.Position[0], left-290) {
			t.Errorf("%g: moved to %v", left, w.Position)
		}
	}
	// where the eaves have a kink nobody knows what is left of what
	for _, w := range windowsOf(t, p, gutterPoint(t, files, -900)).Places {
		if !w.Inside && w.Side == 1 {
			t.Errorf("%+v", w)
		}
	}
}

// A distance down the slope that the form has no field for is not lost: the form leaves such a window alone.
func TestRoofWindowWithADepth(t *testing.T) {
	p := pool(usual())
	files := withLines(t, example(t, "detached-house"), "model/elements/roof.yaml", `anchor: "p-roof-6", from: "slope"`, `anchor: "p-roof-5", from: "slope"`)
	landing := func(files map[string][]byte) (RoofWindow, *RoofWindows) {
		page := windowsOf(t, p, files)
		return page.Windows[slices.IndexFunc(page.Windows, func(w RoofWindow) bool { return w.ID == "e-window-landing" })], page
	}
	w, page := landing(files)
	north := windowPlaceOf(t, page, false, 2)
	if w.Place != north.ID {
		t.Fatalf("%+v", w)
	}
	const path = "observations/2026-12-12-roof-windows.jsonl"
	deep := withLines(t, files, path, `"height": 1900, "depth": 0`, `"height": 1000, "depth": 700`)
	if w, _ = landing(deep); w.Place != "" || !w.Lies {
		t.Errorf("%+v", w)
	}
	if _, err := windowBy(t, p, deep, windowArgs(w.ID, north.ID, "survey", 550, 780, 5675, 1000)); err == nil || !strings.Contains(err.Error(), "cannot show") {
		t.Error(err)
	}
}

// Where the middle of a window in a room is known, so is its near side.
func TestRoofWindowPlacedInTheRoom(t *testing.T) {
	p := pool(usual())
	files := example(t, "detached-house")
	bath := func(files map[string][]byte) RoofWindow {
		page := windowsOf(t, p, files)
		return page.Windows[slices.IndexFunc(page.Windows, func(w RoofWindow) bool { return w.ID == "e-window-bath" })]
	}
	const path = "observations/2026-12-12-roof-windows.jsonl"
	before := bath(files)
	at := func(files map[string][]byte) geometry.Point3 { // seen after something else has changed
		return windowIn(t, mustWindow(t, p, files, `{"window":"e-window-landing","remove":true}`), "e-window-bath").Position
	}
	was := at(files)
	var lines []string
	for _, line := range strings.Split(string(files[path]), "\n") {
		switch {
		case strings.Contains(line, `"o-roof-window-05"`): // 1820 to its near side, 660 wide
			line = `{"id": "o-roof-window-05", "kind": "position", "target": "e-window-bath", "along": 2150, "height": 1400, "depth": 0, "sigma": 5, "instrument": "tape", "source": "survey", "time": "2026-12-12"}`
		case strings.Contains(line, `"o-roof-window-06"`):
			continue
		}
		lines = append(lines, line)
	}
	placed := maps.Clone(files)
	placed[path] = []byte(strings.Join(lines, "\n"))
	w := bath(placed)
	if before.Place == "" || w.Place != before.Place || !maps.Equal(w.Values, before.Values) {
		t.Fatalf("%+v, by its near side %+v", w, before)
	}
	if is := at(placed); !near(is[0], was[0]) || !near(is[1], was[1]) || !near(is[2], was[2]) {
		t.Fatalf("%v, by its near side %v", is, was)
	}
	// a new width leaves the near side where the form shows it
	wide := windowArgs(w.ID, w.Place, "survey", 760, 1180, 1820, 1400)
	a, b := windowIn(t, mustWindow(t, p, files, wide), w.ID), windowIn(t, mustWindow(t, p, placed, wide), w.ID)
	if !near(a.Position[0], b.Position[0]) || !near(a.Position[1], b.Position[1]) || !near(a.Position[2], b.Position[2]) {
		t.Errorf("%v, by its near side %v", b.Position, a.Position)
	}
}

func TestRoofWindowWithAMotorStays(t *testing.T) {
	p := pool(usual())
	files := withLines(t, example(t, "detached-house"), "model/systems/circuit-bedrooms.yaml", "nodes:\n",
		"nodes:\n"+`  - {id: "n-window-motor", type: "elec:shutter_motor", state: "planned", placement: {host: {room: "r-bath", edge: ["p-bath-4", "p-bath-5"]}, anchor: "p-bath-5"}, props: {"elec.shutter": "e-window-bath"}, ports: [{id: "in", role: "in"}]}`+"\n")
	const path = "observations/2026-12-12-roof-windows.jsonl"
	files[path] = append(slices.Clone(files[path]), `{"id": "o-roof-window-9001", "kind": "position", "target": "n-window-motor", "along": 2150, "height": 1900, "depth": 0, "sigma": 50, "source": "assumption"}`+"\n"...)
	if _, err := windowBy(t, p, files, `{"window":"e-window-bath","remove":true}`); err == nil || !strings.Contains(err.Error(), "a motor for the shutter") {
		t.Error(err)
	}
	mustWindow(t, p, files, `{"window":"e-window-landing","remove":true}`)
}

func TestRoofWindowBeyondAnUnknownOverhang(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "outside", "A", "eaves", 1000, "plan", "pitch", 45, "plan")).Files
	place := windowPlaceOf(t, windowsOf(t, p, files), false, 1)
	for _, left := range []float64{100, place.Length - 100, place.Length + 100} {
		if _, err := windowBy(t, p, files, windowArgs("", place.ID, "plan", 800, 1200, left, 2000)); err == nil || !strings.Contains(err.Error(), "Its overhang is not known") {
			t.Errorf("%g: %v", left, err)
		}
	}
}

// Panels that are there do not move out of the way of a window; the list says so.
func TestRoofWindowUnderPanels(t *testing.T) {
	p := pool(usual())
	files := withLines(t, example(t, "detached-house"), "model/elements/solar.yaml", "clearance: 200", "clearance: 200\n      places: [[3000, 1000]]")
	place := windowPlaceOf(t, windowsOf(t, p, files), false, 1)
	for left, want := range map[float64]int{3500: 1, 9000: 0} {
		page := windowsOf(t, p, mustWindow(t, p, files, windowArgs("", place.ID, "survey", 800, 1200, left, 1500)).Files)
		w := page.Windows[slices.IndexFunc(page.Windows, func(w RoofWindow) bool { return w.ID == "e-roof-window" })]
		if len(w.Panels) != want || want > 0 && w.Panels[0] != "Solar panels south" {
			t.Errorf("%g: %+v", left, w)
		}
	}
}

// Threat: a house that is square but for a few millimetres turns its hipped roof round when it is measured again, and the
// window on it forbids that.
func TestAWindowOnAHippedRoofOverASquareHouse(t *testing.T) {
	p := pool(usual())
	args := roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan")
	files := mustRoof(t, p, oneRoom(t, p, "8000", "8000"), args).Files
	place := windowPlaceOf(t, windowsOf(t, p, files), false, 1)
	files = mustWindow(t, p, files, windowArgs("", place.ID, "plan", 800, 1000, 3500, 1500)).Files
	first := theRoof(t, mustRoof(t, p, files, args)).Planes[0].Azimuth
	for _, axis := range []string{`"value": [%s, `, `, %s]`} { // narrower one way, then the other
		again := maps.Clone(files)
		text := string(files["observations/rooms.jsonl"])
		for _, x := range [][2]string{{"8000", "7970"}, {"8300", "8270"}} {
			text = strings.ReplaceAll(text, fmt.Sprintf(axis, x[0]), fmt.Sprintf(axis, x[1]))
		}
		again["observations/rooms.jsonl"] = []byte(text)
		if page := roofPageOf(t, p, again, `{}`); !page.Roof.Simple {
			t.Fatalf("%+v", page.Roof)
		}
		r, err := roofBy(t, p, again, args)
		if err != nil {
			t.Errorf("%s: %v", axis, err)
			continue
		}
		if roof := theRoof(t, r); len(roof.Planes) != 4 || *roof.Planes[0].Azimuth != *first {
			t.Errorf("%s: %+v", axis, roof.Planes[0])
		}
		if page := roofPageOf(t, p, r.Files, `{}`); page.Roof.Moved {
			t.Errorf("%s: %+v", axis, page.Roof)
		}
	}
}
