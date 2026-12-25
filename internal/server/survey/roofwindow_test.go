package survey

import (
	"encoding/json"
	"fmt"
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
