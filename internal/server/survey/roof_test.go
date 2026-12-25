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

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/planning"
)

func roofBy(t *testing.T, p *Pool, files map[string][]byte, args string) (*Result, error) {
	t.Helper()
	return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRoofForm, Language: "en", Via: "browser", By: "Ada", Time: "2026-12-24T04:00:00Z", Confirmed: true, Args: []byte(args)}})
}

func mustRoof(t *testing.T, p *Pool, files map[string][]byte, args string) *Result {
	t.Helper()
	r, err := roofBy(t, p, files, args)
	if err != nil {
		t.Fatalf("%s: %v", args, err)
	}
	return r
}

func roofPageOf(t *testing.T, p *Pool, files map[string][]byte, args string) *RoofPage {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolRoofPage, Language: "en", Args: []byte(args)})
	var page RoofPage
	if err := json.Unmarshal(r.Answer, &page); err != nil {
		t.Fatal(err)
	}
	return &page
}

// theHut is the hut once it was built; every test starts from the same bytes.
var theHut map[string][]byte

// hut is 10.6 m by 8.6 m from outside, with walls of 30 cm.
func hut(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	if theHut == nil {
		files, _ := created(t, p, `{"name": "House"}`)
		_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Room","width":10000,"depth":8000,"height":2500,"outer":300}`)
		if err != nil {
			t.Fatal(err)
		}
		theHut = r.Files
	}
	return maps.Clone(theHut)
}

// roofOf is a roof as the form sends it. values are name, value and source in turn.
func roofOf(shape, heights, eaves string, values ...any) string {
	m := map[string]RoofValue{}
	for i := 0; i < len(values); i += 3 {
		m[values[i].(string)] = RoofValue{float64(values[i+1].(int)), values[i+2].(string)}
	}
	raw, _ := json.Marshal(RoofArgs{Shape: shape, Heights: heights, Eaves: eaves, Values: m})
	return string(raw)
}

func theRoof(t *testing.T, r *Result) *geometry.Roof {
	t.Helper()
	g := derived(t, r)
	if len(g.Roofs) != 1 {
		t.Fatalf("%d roofs", len(g.Roofs))
	}
	return g.Roofs[0]
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.2 }

// Worked out by hand: where the corners of the roof are, from heights taken outside and inside.
func TestRoofByHand(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	plan, survey := "plan", "survey"
	for name, x := range map[string]struct {
		args   string
		planes int
		eaves  [3]float64 // left end of the eaves
		ridge  [3]float64 // right end of the ridge or of the high side
		pitch  float64
	}{
		"gable from a plan": {roofOf("gable", "outside", "A", "eaves", 3000, plan, "ridge", 6000, plan), 2,
			[3]float64{-300, -300, 3000}, [3]float64{10300, 4000, 6000}, 34.9},
		// 1 m rise per m: the underside is 1 m high at the inner face, 300 mm in from the edge; 200*sqrt 2 above it the top
		"gable measured inside": {roofOf("gable", "inside", "A", "eaves", 1500, survey, "ridge", 5500, survey), 2,
			[3]float64{-300, -300, 1500 - 300 + 282.8}, [3]float64{10300, 4000, 5782.8}, 45},
		"gable with a pitch and overhangs": {roofOf("gable", "outside", "A", "eaves", 3000, plan, "pitch", 45, plan, "overhang", 500, survey, "sides", 400, survey), 2,
			[3]float64{-700, -800, 2500}, [3]float64{10700, 4000, 7300}, 45},
		"gable across": {roofOf("gable", "outside", "B", "eaves", 3000, plan, "pitch", 45, plan), 2,
			[3]float64{10300, -300, 3000}, [3]float64{5000, 8300, 8300}, 45},
		"shed": {roofOf("shed", "outside", "A", "eaves", 3000, plan, "ridge", 5150, plan), 1,
			[3]float64{-300, -300, 3000}, [3]float64{10300, 8300, 5150}, 14},
		"shed measured inside, thick": {roofOf("shed", "inside", "C", "eaves", 2600, survey, "ridge", 4600, survey, "thickness", 400, survey), 1,
			[3]float64{10300, 8300, 2600 - 75 + 412.3}, [3]float64{-300, -300, 4600 + 75 + 412.3}, 14},
	} {
		roof := theRoof(t, mustRoof(t, p, files, x.args))
		if len(roof.Planes) != x.planes {
			t.Fatalf("%s: %d planes", name, len(roof.Planes))
		}
		ring := roof.Planes[0].Ring
		for _, corner := range [][3]float64{x.eaves, x.ridge} {
			if !slices.ContainsFunc(ring, func(q plane.P3) bool { return near(q[0], corner[0]) && near(q[1], corner[1]) && near(q[2], corner[2]) }) {
				t.Errorf("%s: no %v in %v", name, corner, ring)
			}
		}
		if !near(roof.Planes[0].Pitch, x.pitch) {
			t.Errorf("%s: pitch %g", name, roof.Planes[0].Pitch)
		}
	}
}

// What somebody gave keeps its source, and what nobody gave is not in the files.
func TestRoofInventsNothing(t *testing.T) {
	p := pool(usual())
	r := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1000, "survey", "pitch", 35, "assumption"))
	rows := string(r.Files["observations/roof.jsonl"])
	for _, want := range []string{`"param": "eaves_height_inside", "sigma": 10, "source": "survey", "target": "e-roof", "value": 1000`, `"param": "pitch", "sigma": 5, "source": "assumption", "target": "e-roof", "value": 35`} {
		if !strings.Contains(rows, want) {
			t.Errorf("no %s in\n%s", want, rows)
		}
	}
	for _, name := range []string{"ridge", "overhang", "thickness"} {
		if strings.Contains(rows, name) {
			t.Errorf("%s was not given", name)
		}
	}
	roof := theRoof(t, r)
	if roof.Provenance != "assumed" || roof.Planes[0].Thickness.Provenance != "assumed" {
		t.Errorf("a roof on a guess is %s, its thickness %s", roof.Provenance, roof.Planes[0].Thickness.Provenance)
	}
	page := roofPageOf(t, p, r.Files, `{}`)
	if page.Roof == nil || !page.Roof.Simple || page.Roof.Moved || page.Roof.Args.Eaves != "A" || len(page.Roof.Args.Values) != 2 || page.Roof.Args.Values["pitch"] != (RoofValue{35, "assumption"}) {
		t.Errorf("%+v", page.Roof)
	}
	if !slices.Equal(page.Roof.Sloping, []string{"Room"}) {
		t.Errorf("rooms with a slope: %v", page.Roof.Sloping)
	}
}

func TestRoofChanges(t *testing.T) {
	p := pool(usual())
	first := mustRoof(t, p, hut(t, p), roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 6000, "plan", "overhang", 500, "assumption"))
	was := theRoof(t, first)

	// nothing new: no version
	same := mustRoof(t, p, first.Files, roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 6000, "plan", "overhang", 500, "assumption"))
	if !bytes.Equal(same.Files["observations/roof.jsonl"], first.Files["observations/roof.jsonl"]) {
		t.Error("the same values were written again")
	}

	// measured by now, the pitch in place of the ridge, and the overhang was a mistake
	next := mustRoof(t, p, first.Files, roofOf("gable", "outside", "A", "eaves", 3100, "survey", "pitch", 45, "survey"))
	if got := theRoof(t, next); got.ID != was.ID || !near(got.Planes[0].Ring[0][2], 3100) || !near(got.Planes[0].Ring[2][2], 7400) || !near(got.Planes[0].Ring[0][1], -300) {
		t.Errorf("%+v", got.Planes[0])
	}
	if !bytes.HasPrefix(next.Files["observations/roof.jsonl"], first.Files["observations/roof.jsonl"]) {
		t.Error("old values were not kept")
	}
	page := roofPageOf(t, p, next.Files, `{}`)
	if want := (map[string]RoofValue{"eaves": {3100, "survey"}, "pitch": {45, "survey"}}); page.Roof == nil || !page.Roof.Simple || fmt.Sprint(page.Roof.Args.Values) != fmt.Sprint(want) {
		t.Fatalf("%+v", page.Roof)
	}
	third := mustRoof(t, p, next.Files, roofOf("gable", "inside", "C", "eaves", 1500, "survey", "ridge", 5500, "survey"))
	if page := roofPageOf(t, p, third.Files, `{}`); !page.Roof.Simple || page.Roof.Args.Heights != "inside" || len(page.Roof.Args.Values) != 2 {
		t.Errorf("%+v", page.Roof.Args)
	}

	// another shape: nothing of the old one stays
	shed := mustRoof(t, p, third.Files, roofOf("shed", "outside", "A", "eaves", 3000, "plan", "ridge", 5000, "plan"))
	if got := theRoof(t, shed); len(got.Planes) != 1 {
		t.Errorf("%d planes", len(got.Planes))
	}
	if n := bytes.Count(shed.Files[roofFile], []byte("core:roof")); n != 1 {
		t.Errorf("%d roofs in the file", n)
	}
	if page := roofPageOf(t, p, shed.Files, `{}`); !page.Roof.Simple || page.Roof.Args.Shape != "shed" {
		t.Errorf("%+v", page.Roof)
	}

	// panels keep their roof through other heights, and hold its shape
	laid := askedPanels(t, p, first.Files)
	raised := mustRoof(t, p, laid.Files, roofOf("gable", "outside", "A", "eaves", 3200, "plan", "ridge", 6000, "plan"))
	if list := planOf(t, p, raised.Files); len(list) != 1 || !list[0].Known {
		t.Error("the panels are gone")
	}
	for _, args := range []string{roofOf("shed", "outside", "A", "eaves", 3000, "plan", "ridge", 5000, "plan"), roofOf("gable", "outside", "B", "eaves", 3000, "plan", "ridge", 6000, "plan")} {
		if _, err := roofBy(t, p, laid.Files, args); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "are on this roof") {
			t.Errorf("%v", err)
		}
	}
}

func askedPanels(t *testing.T, p *Pool, files map[string][]byte) *Result {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolPlanning, Language: "en", Confirmed: true, Args: []byte(`{"panels":{"roof":"e-roof","plane":"1","width":1000,"length":1650}}`)})
	return r
}

func planOf(t *testing.T, p *Pool, files map[string][]byte) []planning.Field {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolRoof, Language: "en", Args: []byte(`{}`)})
	var a RoofAnswer
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	return a.Panels
}

// A roof that did not come from the form, or that somebody has changed since, is never touched.
func TestRoofLeavesOthersAlone(t *testing.T) {
	p := pool(usual())
	args := roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 6000, "plan")
	mine := mustRoof(t, p, hut(t, p), args).Files
	moved := map[string][]byte{}
	for path, data := range mine {
		moved[path] = data
	}
	moved["observations/later.jsonl"] = []byte(`{"id": "o-later-1", "kind": "coordinate", "at": "p-roof-3", "value": [10300, 4000, 6200], "sigma": 10, "source": "survey", "supersedes": "o-roof-005"}` + "\n")
	hipped := map[string][]byte{}
	for path, data := range mine {
		hipped[path] = data
	}
	hipped[roofFile] = bytes.Replace(mine[roofFile], []byte(`"p-roof-5", "p-roof-6"]`), []byte(`"p-roof-5"]`), 1)
	for name, files := range map[string]map[string][]byte{"from files": example(t, "detached-house"), "a corner measured since": moved, "another plane": hipped} {
		page := roofPageOf(t, p, files, `{}`)
		if page.Roof == nil || page.Roof.Simple || page.Roof.Args != nil {
			t.Errorf("%s: %+v", name, page.Roof)
		}
		if _, err := roofBy(t, p, files, args); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "does not change it") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The walls were measured after the roof: the page says so, and saving again fits the roof to them.
func TestRoofFollowsTheWalls(t *testing.T) {
	p := pool(usual())
	args := roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 6000, "plan")
	r := mustRoof(t, p, hut(t, p), args)
	_, r, err := roomBy(t, p, r.Files, `{"storey":"s-ground","beside":"r-room","wall":"2-3","name":"Hall","width":8000,"depth":3000,"height":2500,"outer":300,"between":120}`)
	if err != nil {
		t.Fatal(err)
	}
	if page := roofPageOf(t, p, r.Files, `{}`); !page.Roof.Simple || !page.Roof.Moved {
		t.Fatalf("%+v", page.Roof)
	}
	again := mustRoof(t, p, r.Files, args)
	if page := roofPageOf(t, p, again.Files, `{}`); !page.Roof.Simple || page.Roof.Moved {
		t.Errorf("%+v", page.Roof)
	}
}

func TestRoofRefuses(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	good := []any{"eaves", 3000, "plan", "ridge", 6000, "plan"}
	for name, args := range map[string]string{
		"shape":            roofOf("mansard", "outside", "A", good...),
		"heights":          roofOf("gable", "", "A", good...),
		"no side":          roofOf("gable", "outside", "", good...),
		"a fifth side":     roofOf("gable", "outside", "E", good...),
		"no ridge":         roofOf("gable", "outside", "A", "eaves", 3000, "plan"),
		"no eaves":         roofOf("gable", "outside", "A", "ridge", 6000, "plan"),
		"ridge and pitch":  roofOf("gable", "outside", "A", append(good, "pitch", 30, "plan")...),
		"no source":        roofOf("gable", "outside", "A", "eaves", 3000, "", "ridge", 6000, "plan"),
		"made-up source":   roofOf("gable", "outside", "A", "eaves", 3000, "statement", "ridge", 6000, "plan"),
		"made-up value":    roofOf("gable", "outside", "A", append(good, "colour", 1, "plan")...),
		"below the eaves":  roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 2900, "plan"),
		"below the room":   roofOf("gable", "outside", "A", "eaves", 0, "plan", "ridge", 1500, "plan"),
		"steep":            roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 39000, "plan"),
		"flat":             roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 3100, "plan"),
		"pitch":            roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 90, "plan"),
		"overhang":         roofOf("gable", "outside", "A", append(good, "overhang", 3001, "plan")...),
		"negative":         roofOf("gable", "outside", "A", append(good, "sides", -1, "plan")...),
		"paper":            roofOf("gable", "outside", "A", append(good, "thickness", 1, "plan")...),
		"high":             roofOf("gable", "outside", "A", "eaves", 30001, "plan", "pitch", 30, "plan"),
		"another storey":   `{"shape":"gable","heights":"outside","from":"s-attic","eaves":"A","values":{"eaves":{"value":3000,"source":"plan"},"pitch":{"value":30,"source":"plan"}}}`,
		"something hidden": `{"shape":"gable","heights":"outside","eaves":"A","id":"x","values":{}}`,
	} {
		if _, err := roofBy(t, p, files, args); fault.CodeOf(err) != fault.Usage {
			t.Errorf("%s: %v", name, err)
		}
	}
	empty, _ := created(t, p, `{"name": "House"}`)
	if page := roofPageOf(t, p, empty, `{}`); page.Obstacle != "rooms" {
		t.Errorf("%q", page.Obstacle)
	}
	if _, err := roofBy(t, p, empty, roofOf("gable", "outside", "A", good...)); fault.CodeOf(err) != fault.Usage {
		t.Errorf("a roof on nothing: %v", err)
	}
	// an L is no house for one simple roof
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","beside":"r-room","wall":"2-3","name":"Wing","width":4000,"depth":5000,"height":2500,"outer":300,"between":120}`)
	if err != nil {
		t.Fatal(err)
	}
	if page := roofPageOf(t, p, r.Files, `{}`); page.Obstacle != "wings" {
		t.Errorf("%q", page.Obstacle)
	}
}

// The storey under the roof is the top one with rooms, and heights count from the floor somebody chose.
func TestRoofOverTwoStoreys(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House", "storeys": 2}`)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Room","width":10000,"depth":8000,"height":2500,"outer":300}`)
	if err != nil {
		t.Fatal(err)
	}
	page := roofPageOf(t, p, r.Files, `{}`)
	if len(page.Storeys) != 1 || page.Storeys[0].ID != "s-ground" || len(page.Empty) != 1 {
		t.Errorf("%+v %+v", page.Storeys, page.Empty)
	}

	// the upper floor is smaller: somebody has to say which of the two the roof covers
	_, r, err = roomBy(t, p, r.Files, `{"storey":"s-upper","beside":"r-room","name":"Loft","width":6000,"depth":8000,"height":2300,"outer":300}`)
	if err != nil {
		t.Fatal(err)
	}
	if page = roofPageOf(t, p, r.Files, `{}`); len(page.Storeys) != 2 || page.Storeys[0].ID != "s-upper" || len(page.Covers) != 2 || page.Over != "" || len(page.Sides) != 0 {
		t.Fatalf("%+v", page)
	}
	args := `{"shape":"gable","heights":"outside","over":"s-upper","from":"%s","eaves":"B","values":{"eaves":{"value":%d,"source":"plan"},"pitch":{"value":45,"source":"plan"}}}`
	if _, err := roofBy(t, p, r.Files, strings.Replace(fmt.Sprintf(args, "s-ground", 6000), "s-upper", "", 1)); fault.CodeOf(err) != fault.Usage {
		t.Errorf("nobody has said how far the roof goes: %v", err)
	}
	upper := derived(t, r).Storeys
	floor := *upper[slices.IndexFunc(upper, func(s *geometry.Storey) bool { return s.ID == "s-upper" })].Elevation.Value
	for from, want := range map[string]float64{"s-ground": 6000, "s-upper": 6000 + floor} {
		roof := theRoof(t, mustRoof(t, p, r.Files, fmt.Sprintf(args, from, 6000)))
		lowest := math.Inf(1)
		for _, q := range roof.Planes[0].Ring {
			lowest = min(lowest, q[2])
		}
		if !near(lowest, want) {
			t.Errorf("from %s: the eaves lie at %g, not %g", from, lowest, want)
		}
	}
}

// with adds rows of somebody else in a file of their own.
func with(files map[string][]byte, path string, rows ...string) map[string][]byte {
	files = maps.Clone(files)
	files[path] = append(slices.Clone(files[path]), strings.Join(rows, "\n")+"\n"...)
	return files
}

func replaced(t *testing.T, files map[string][]byte, path, old, by string) map[string][]byte {
	t.Helper()
	if !bytes.Contains(files[path], []byte(old)) {
		t.Fatalf("no %s in %s", old, files[path])
	}
	files = maps.Clone(files)
	files[path] = bytes.Replace(files[path], []byte(old), []byte(by), 1)
	return files
}

func roomOf(t *testing.T, r *Result, id string) *geometry.Room {
	t.Helper()
	for _, x := range derived(t, r).Rooms {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("no room %s", id)
	return nil
}

// tops are the lowest and the highest top of the outer walls of a storey.
func tops(t *testing.T, r *Result, storey string) (low, high float64) {
	t.Helper()
	low, high = math.Inf(1), math.Inf(-1)
	for _, w := range derived(t, r).Walls {
		if w.Storey != storey || !w.External {
			continue
		}
		for _, s := range w.Solids {
			for _, p := range s.Top {
				low, high = min(low, p[2]), max(high, p[2])
			}
		}
	}
	return low, high
}

const gableOutside = `{"shape":"gable","heights":"outside","eaves":"A","values":{"eaves":{"value":3000,"source":"plan"},"ridge":{"value":6000,"source":"plan"}}}`

// Another shape or other eaves keep everything that others have recorded on the roof.
func TestRoofKeepsWhatOthersRecorded(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), gableOutside).Files
	theirs := []string{
		`{"id": "o-x-1", "kind": "note", "target": "e-roof", "note": "Leaks beside the chimney", "source": "statement"}`,
		`{"id": "o-x-2", "kind": "dimension", "target": "e-roof", "param": "thickness", "value": 245, "sigma": 3, "source": "survey"}`,
		`{"id": "o-x-3", "kind": "dimension", "target": "e-roof", "param": "rafter_spacing", "value": 700, "sigma": 5, "source": "survey"}`,
	}
	files = with(files, "observations/theirs.jsonl", theirs...)
	files = replaced(t, files, roofFile, `type: "core:roof"`, `type: "core:roof"`+"\n    state: \"planned\"")
	files = replaced(t, files, roofFile, `name: "Gable roof"`, `name: "Old roof"`)
	files = replaced(t, files, roofFile, "props:\n", "props:\n      \"x.covering\": \"clay\"\n")
	shed := `{"shape":"shed","heights":"outside","eaves":"A","values":{"eaves":{"value":3000,"source":"plan"},"ridge":{"value":5000,"source":"plan"},"thickness":{"value":245,"source":"survey"}}}`
	across := `{"shape":"gable","heights":"outside","eaves":"B","values":{"eaves":{"value":3000,"source":"plan"},"ridge":{"value":6000,"source":"plan"},"thickness":{"value":245,"source":"survey"}}}`
	for _, args := range []string{shed, across} {
		r := mustRoof(t, p, files, args)
		for _, row := range theirs {
			if !bytes.Contains(r.Files["observations/theirs.jsonl"], []byte(row)) {
				t.Errorf("lost: %s", row)
			}
		}
		roof := theRoof(t, r)
		if roof.ID != "e-roof" || roof.State != "planned" || *roof.Name != "Old roof" || roof.Props["x.covering"] != "clay" || roof.Planes[0].Thickness.Provenance != "survey" {
			t.Errorf("%+v", roof)
		}
		if page := roofPageOf(t, p, r.Files, `{}`); !page.Roof.Simple || page.Roof.Moved {
			t.Errorf("%+v", page.Roof)
		}
		// and back again
		back := mustRoof(t, p, r.Files, strings.Replace(across, `"B"`, `"A"`, 1))
		if page := roofPageOf(t, p, back.Files, `{}`); !page.Roof.Simple || page.Roof.Moved || len(theRoof(t, back).Planes) != 2 {
			t.Errorf("%+v", page.Roof)
		}
	}
	// what hangs on a corner or on one side would lose its place
	for name, x := range map[string]map[string][]byte{
		"remark at a corner":       with(files, "observations/theirs.jsonl", `{"id": "o-x-9", "kind": "note", "at": "p-roof-5", "note": "Rotten", "source": "statement"}`),
		"remark at a corner, kept": with(files, "observations/theirs.jsonl", `{"id": "o-x-9", "kind": "note", "at": "p-roof-1", "note": "Rotten", "source": "statement"}`),
		"material of a side":       replaced(t, files, roofFile, `{id: "2", `, `{id: "2", material: "clay", `),
		"word on a corner":         replaced(t, files, roofFile, `{id: "p-roof-6", kind: "roof"}`, `{id: "p-roof-6", kind: "roof", on: ["p-roof-1", "p-roof-2"]}`),
	} {
		if _, err := roofBy(t, p, x, shed); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "at a corner or on one side") {
			t.Errorf("%s: %v", name, err)
		}
		if r, err := roofBy(t, p, x, strings.Replace(across, `"B"`, `"A"`, 1)); err != nil || theRoof(t, r) == nil { // the same corners
			t.Errorf("%s: %v", name, err)
		}
	}
}

// measuredCeiling measures the height of the hut in all corners.
func measuredCeiling(files map[string][]byte, source string) map[string][]byte {
	var rows []string
	for i := range 4 {
		rows = append(rows, fmt.Sprintf(`{"id": "o-h-%d", "kind": "clear_height", "at": "p-room-%d", "value": 2500, "sigma": 5, "source": "%s"}`, i+1, i+1, source))
	}
	return with(files, "observations/heights.jsonl", rows...)
}

// A roof does not overrule a ceiling that somebody has measured.
func TestRoofLeavesAMeasuredCeiling(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	low := func(source string) string {
		return roofOf("gable", "outside", "A", "eaves", 2300, source, "ridge", 5000, source)
	}
	for _, x := range []struct {
		ceiling, roof string
		refused       bool
	}{
		{"survey", "assumption", true}, {"survey", "plan", true}, {"survey", "survey", true},
		{"plan", "assumption", true}, {"plan", "plan", true}, {"plan", "survey", false}, {"statement", "assumption", false},
	} {
		r, err := roofBy(t, p, measuredCeiling(files, x.ceiling), low(x.roof))
		if x.refused && (fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "Room")) || !x.refused && err != nil {
			t.Errorf("ceiling %s, roof %s: %v", x.ceiling, x.roof, err)
		}
		if !x.refused && err == nil && roomOf(t, r, "r-room").ClearHeight.Min > 2490 {
			t.Errorf("ceiling %s, roof %s: the ceiling does not follow the slope", x.ceiling, x.roof)
		}
	}
	// one corner is enough
	one := with(files, "observations/heights.jsonl", `{"id": "o-h-1", "kind": "clear_height", "at": "p-room-1", "value": 2500, "sigma": 5, "source": "survey"}`)
	if _, err := roofBy(t, p, one, low("assumption")); fault.CodeOf(err) != fault.Usage {
		t.Errorf("one measured corner: %v", err)
	}
	// high enough, nothing is in the way
	r := mustRoof(t, p, measuredCeiling(files, "survey"), roofOf("gable", "outside", "A", "eaves", 3200, "assumption", "ridge", 6000, "assumption"))
	if x := roomOf(t, r, "r-room"); x.Ceiling.Kind != "level" || x.ClearHeight.Min != 2500 {
		t.Errorf("%+v", x.ClearHeight)
	}
	// measured only after the roof was entered: the page says so
	later := measuredCeiling(mustRoof(t, p, files, low("assumption")).Files, "survey")
	if page := roofPageOf(t, p, later, `{}`); !slices.Equal(page.Roof.Against, []string{"Room"}) {
		t.Errorf("%+v", page.Roof)
	}
}

// What the corners rest on decides how well they are known.
func TestRoofIsAsGoodAsItsWeakestValue(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	const s = "survey"
	files = measuredOutline(t, p, files)
	if page := roofPageOf(t, p, files, `{}`); page.Basis != "survey" {
		t.Fatalf("the house is %s", page.Basis)
	}
	all := []any{"eaves", 2700, s, "ridge", 6000, s, "overhang", 500, s, "sides", 300, s, "thickness", 240, s}
	for name, x := range map[string]struct {
		args string
		want string
	}{
		"all measured inside":            {roofOf("gable", "inside", "A", all...), "survey"},
		"inside without a thickness":     {roofOf("gable", "inside", "A", all[:12]...), "assumed"},
		"outside without a thickness":    {roofOf("gable", "outside", "A", append([]any{"eaves", 3200, s}, all[3:12]...)...), "survey"},
		"without the overhang":           {roofOf("gable", "outside", "A", "eaves", 3200, s, "ridge", 6000, s, "sides", 300, s), "assumed"},
		"without the other overhangs":    {roofOf("gable", "outside", "A", "eaves", 3200, s, "ridge", 6000, s, "overhang", 300, s), "assumed"},
		"one value from a plan":          {roofOf("gable", "outside", "A", "eaves", 3200, s, "ridge", 6000, "plan", "overhang", 300, s, "sides", 300, s), "plan"},
		"one value estimated, no better": {roofOf("gable", "outside", "A", "eaves", 3200, s, "ridge", 6000, s, "overhang", 300, "assumption", "sides", 300, s), "assumed"},
	} {
		if roof := theRoof(t, mustRoof(t, p, files, x.args)); string(roof.Provenance) != x.want {
			t.Errorf("%s: %s, not %s", name, roof.Provenance, x.want)
		}
	}
}

// measuredOutline is a building whose length and width were measured.
func measuredOutline(t *testing.T, p *Pool, files map[string][]byte) map[string][]byte {
	t.Helper()
	var rows []string
	for _, q := range derivedPoints(t, p, files) {
		if strings.HasPrefix(q.ID, "p-ground-x") {
			rows = append(rows, fmt.Sprintf(`{"id": "o-c-%d", "kind": "coordinate", "at": "%s", "value": [%g, %g], "sigma": 1, "source": "survey"}`, len(rows), q.ID, *q.X, *q.Y))
		}
	}
	return with(files, "observations/corners.jsonl", rows...)
}

func derivedPoints(t *testing.T, p *Pool, files map[string][]byte) []*geometry.Point {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return derived(t, r).Points
}

// A value that somebody else has recorded counts, whatever its file is called, and saving does not replace it unseen.
func TestRoofShowsWhatOthersMeasured(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), gableOutside).Files
	row := `{"id": "o-x-1", "kind": "dimension", "target": "e-roof", "param": "eaves_height", "value": 3155, "sigma": 5, "source": "survey"}`
	for _, path := range []string{"observations/a.jsonl", "observations/z.jsonl"} {
		x := with(files, path, row)
		page := roofPageOf(t, p, x, `{}`)
		if !page.Roof.Simple || page.Roof.Args.Values["eaves"] != (RoofValue{3155, "survey"}) || !page.Roof.Moved {
			t.Fatalf("%s: %+v", path, page.Roof)
		}
		raw, _ := json.Marshal(page.Roof.Args)
		r := mustRoof(t, p, x, string(raw))
		if !bytes.Equal(r.Files[path], x[path]) || strings.Contains(string(r.Files["observations/roof.jsonl"]), `"supersedes": "o-x-1"`) {
			t.Errorf("%s: the measured value was replaced", path)
		}
		if page := roofPageOf(t, p, r.Files, `{}`); page.Roof.Moved || page.Roof.Args.Values["eaves"].Value != 3155 {
			t.Errorf("%s: %+v", path, page.Roof)
		}
	}
	for name, rows := range map[string][]string{
		"two that differ":     {row, strings.NewReplacer("o-x-1", "o-x-2", "3155", "3300").Replace(row)},
		"measured inside":     {strings.Replace(row, "eaves_height", "eaves_height_inside", 1)},
		"a pitch and ridge":   {strings.NewReplacer("eaves_height", "pitch", "3155", "40").Replace(row)},
		"out of the ordinary": {strings.Replace(row, "3155", "90000", 1)},
	} {
		x := with(files, "observations/a.jsonl", rows...)
		if page := roofPageOf(t, p, x, `{}`); page.Roof.Simple {
			t.Errorf("%s: %+v", name, page.Roof.Args)
		}
		if _, err := roofBy(t, p, x, gableOutside); fault.CodeOf(err) != fault.Usage {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What saving does to the storey: outer walls go up to the roof, inner ones and described ones stay, and a level
// ceiling that the slope cuts follows it.
func TestRoofReachesWallsAndCeilings(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","beside":"r-room","wall":"2-3","name":"Hall","width":8000,"depth":3000,"height":2500,"outer":300,"between":120}`)
	if err != nil {
		t.Fatal(err)
	}
	high := mustRoof(t, p, r.Files, gableOutside)
	storey := string(high.Files["model/storeys/ground.yaml"])
	outer, external := strings.Count(storey, `outline: "s-ground"`), 0
	for _, w := range derived(t, high).Walls {
		if w.External {
			external++
		}
	}
	if n := strings.Count(storey, `top: "roof"`); n != external || external == 0 || outer < external {
		t.Errorf("%d of %d outer walls go up to the roof", n, external)
	}
	if low, up := tops(t, high, "s-ground"); low < 2700 || up < 5700 {
		t.Errorf("the walls end at %g to %g", low, up)
	}
	if strings.Contains(storey, `ceiling: {surface: "roof"}`) || roomOf(t, high, "r-room").ClearHeight.Min != 2500 {
		t.Error("a ceiling below the roof was changed")
	}
	low := mustRoof(t, p, files, roofOf("gable", "inside", "A", "eaves", 1000, "survey", "ridge", 3500, "survey"))
	if x := roomOf(t, low, "r-room"); x.Ceiling.Kind != "roof" || !near(x.ClearHeight.Min, 1000) || !near(x.ClearHeight.Max, 2500) {
		t.Errorf("%s %+v", x.Ceiling.Kind, x.ClearHeight)
	}
	described := replaced(t, files, "model/storeys/ground.yaml", `{outline: "s-ground", edge: ["p-ground-x3", "p-ground-x4"]}`, `{outline: "s-ground", edge: ["p-ground-x3", "p-ground-x4"]}`+"\n    top: \"ceiling\"")
	if n := bytes.Count(mustRoof(t, p, described, gableOutside).Files["model/storeys/ground.yaml"], []byte(`top: "roof"`)); n != 3 {
		t.Errorf("%d walls go up to the roof, one was described otherwise", n)
	}
}

// An attic with set-in knee walls: the roof lies over the storey below, and its outer walls go up to it.
func TestRoofOverAnAtticThatIsSetIn(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House", "storeys": 2}`)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Room","width":10000,"depth":8000,"height":2500,"outer":300}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, r, err = roomBy(t, p, r.Files, `{"storey":"s-upper","beside":"r-room","name":"Attic","width":10000,"depth":5000,"height":2300,"outer":100}`); err != nil {
		t.Fatal(err)
	}
	args := `{"shape":"gable","heights":"outside","over":"s-ground","from":"s-ground","eaves":"A","values":{"eaves":{"value":3400,"source":"plan"},"pitch":{"value":45,"source":"plan"}}}`
	x := mustRoof(t, p, r.Files, args)
	want, eaves := 3400-200*math.Sqrt2, 0
	for _, w := range derived(t, x).Walls {
		for _, solid := range w.Solids {
			for _, q := range solid.Top {
				if w.Storey == "s-ground" && w.External && (near(q[1], -300) || near(q[1], 8300)) {
					if eaves++; !near(q[2], want) {
						t.Errorf("%s ends at %g, the roof begins at %g", w.ID, q[2], want)
					}
				}
			}
		}
	}
	if eaves == 0 {
		t.Error("no walls at the eaves")
	}
	if page := roofPageOf(t, p, x.Files, `{}`); len(page.Roof.Lower) > 0 || !page.Roof.Simple || page.Roof.Moved || page.Over != "s-ground" {
		t.Errorf("%+v", page.Roof)
	}
	// over the attic alone the walls below have nothing to reach any more
	alone := mustRoof(t, p, x.Files, strings.NewReplacer(`"over":"s-ground"`, `"over":"s-upper"`, "3400", "6500").Replace(args))
	if bytes.Contains(alone.Files["model/storeys/ground.yaml"], []byte(`top: "roof"`)) {
		t.Error("the walls below still look for the roof")
	}
	if _, high := tops(t, alone, "s-ground"); high < 2500 {
		t.Errorf("the walls below end at %g", high)
	}
}

func TestRoofSaysTheSameEveryTime(t *testing.T) {
	a := RoofArgs{Shape: RoofGable, Heights: RoofOutside, Values: map[string]RoofValue{RoofEaves: {-1, "plan"}, RoofPitch: {90, "plan"}, RoofOverhang: {9000, "plan"}, RoofThickness: {1, "plan"}}}
	for range 50 {
		if err := a.check(); !strings.Contains(err.Error(), "a height lies between") {
			t.Fatal(err)
		}
	}
}

// cornerHeights are clear heights that somebody has measured in the first corners of the hut.
func cornerHeights(files map[string][]byte, sigma float64, heights ...float64) map[string][]byte {
	var rows []string
	for i, h := range heights {
		rows = append(rows, fmt.Sprintf(`{"id": "o-m-%d", "kind": "clear_height", "at": "p-room-%d", "value": %g, "sigma": %g, "source": "survey"}`, i+1, i+1, h, sigma))
	}
	return with(files, "observations/measured.jsonl", rows...)
}

// A measured ceiling is compared with the slope corner by corner: at a knee wall it is low, and that is right.
func TestRoofAgreesWithAMeasuredSlope(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	knee := roofOf("gable", "inside", "A", "eaves", 1000, "survey", "ridge", 4000, "survey")
	guess := roofOf("gable", "inside", "A", "eaves", 1000, "assumption", "ridge", 4000, "assumption")
	shed := roofOf("shed", "inside", "A", "eaves", 2000, "survey", "ridge", 3500, "survey")
	untyped := func(files map[string][]byte) map[string][]byte { // without the height from the form for rooms
		files = maps.Clone(files)
		var rows [][]byte
		for _, row := range bytes.SplitAfter(files["observations/rooms.jsonl"], []byte("\n")) {
			if !bytes.Contains(row, []byte(`"clear_height"`)) && !bytes.Contains(row, []byte(`"surface": "ceiling"`)) {
				rows = append(rows, row)
			}
		}
		files["observations/rooms.jsonl"] = bytes.Join(rows, nil)
		return files
	}
	for _, x := range []struct {
		name      string
		files     map[string][]byte
		roof      string
		low, high float64
	}{
		// the room is typed as 2500 high, and that is its middle
		{"knee wall", cornerHeights(files, 5, 1000, 1000, 1000, 1000), knee, 1000, 2500},
		{"crooked knee wall", cornerHeights(files, 3, 1000, 1015, 1020, 1000), knee, 1000, 2500},
		{"one corner, the others typed", cornerHeights(files, 5, 1000), knee, 1000, 2500},
		{"one corner lower", cornerHeights(files, 5, 1000, 1000, 1000, 930), knee, 1000, 2500},
		{"two corners lower", cornerHeights(files, 5, 1000, 1000, 930, 930), knee, 1000, 2500},
		{"rough measurements", cornerHeights(files, 60, 1150, 1150, 1150, 1150), knee, 1000, 2500},
		{"shed", untyped(cornerHeights(files, 5, 2000, 2000, 3500, 3500)), shed, 2000, 3500},
		{"shed, typed", cornerHeights(files, 5, 2000, 2000, 3500, 3500), shed, 2000, 3500},
	} {
		for _, surface := range []string{"level", "roof", "points"} {
			f := x.files
			main := x.name == "knee wall" || x.name == "shed"
			if surface != "level" && !main {
				continue
			}
			if surface != "level" {
				f = replaced(t, f, "model/storeys/ground.yaml", `ceiling: {surface: "level"}`, `ceiling: {surface: "`+surface+`"}`)
			}
			r, err := roofBy(t, p, f, x.roof)
			if err != nil {
				t.Errorf("%s, %s: %v", x.name, surface, err)
				continue
			}
			c := roomOf(t, r, "r-room").ClearHeight
			if (surface == "level" || surface == "roof") && (math.Abs(c.Min-x.low) > 1 || math.Abs(c.Max-x.high) > 1) {
				t.Errorf("%s, %s: %g to %g", x.name, surface, c.Min, c.Max)
			}
			if !main || surface == "roof" {
				continue // the page compares in the same way
			}
			if page := roofPageOf(t, p, r.Files, `{}`); len(page.Roof.Against) > 0 {
				t.Errorf("%s, %s: %v", x.name, surface, page.Roof.Against)
			}
		}
	}
	// the knee wall is measured only after the roof was entered: no contradiction, and the roof can be saved again
	later := cornerHeights(mustRoof(t, p, files, knee).Files, 5, 1000, 1000, 1000, 1000)
	if page := roofPageOf(t, p, later, `{}`); len(page.Roof.Against) > 0 {
		t.Errorf("%v", page.Roof.Against)
	}
	if c := roomOf(t, mustRoof(t, p, later, knee), "r-room").ClearHeight; c.Min != 1000 || c.Max != 2500 {
		t.Errorf("%+v", c)
	}
	// where the ceiling follows an estimated roof, it is estimated, however well a corner is known
	high := untyped(cornerHeights(files, 5, 2000, 2000, 3500, 3500))
	if c := roomOf(t, mustRoof(t, p, high, roofOf("shed", "inside", "A", "eaves", 2000, "assumption", "ridge", 3500, "assumption")), "r-room").ClearHeight; c.Provenance != "assumed" {
		t.Errorf("%+v", c)
	}

	// what is wrong stays wrong, and the message names what was measured
	refused := func(name string, files map[string][]byte, roof string, words ...string) {
		t.Helper()
		_, err := roofBy(t, p, files, roof)
		if fault.CodeOf(err) != fault.Usage {
			t.Errorf("%s: %v", name, err)
			return
		}
		for _, w := range words {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q is not in %v", name, w, err)
			}
		}
	}
	refused("level ceiling", cornerHeights(files, 5, 2500, 2500, 2500, 2500), roofOf("gable", "outside", "A", "eaves", 2300, "assumption", "ridge", 5000, "assumption"), "Room", "2.50 m", "2.25 m")
	refused("one corner, the others typed", cornerHeights(files, 5, 1400), guess, "1.40 m", "1.00 m")
	refused("one corner of a knee wall", cornerHeights(files, 5, 1000, 1000, 1000, 1200), guess, "1.20 m", "1.00 m")
	line := []string{}
	for i := range 4 {
		line = append(line, fmt.Sprintf(`{"id": "o-b-%d", "kind": "height_below_line", "at": "p-room-%d", "value": 900, "sigma": 2, "source": "survey"}`, i, i+1),
			fmt.Sprintf(`{"id": "o-a-%d", "kind": "height_above_line", "at": "p-room-%d", "value": 700, "sigma": 2, "source": "survey"}`, i, i+1))
	}
	refused("measured from a line", with(untyped(files), "observations/line.jsonl", line...), knee, "1.60 m", "1.00 m")
}

// A knee wall that was measured lower than the roof: the model takes it for a level ceiling, so the page has to say it.
func TestRoofSaysWhatWasMeasuredLower(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", 1000, "assumption", "ridge", 4000, "assumption")).Files
	for _, x := range []struct {
		name    string
		sigma   float64
		heights []float64
		by      float64
	}{
		{"all corners", 5, []float64{920, 920, 920, 920}, 80},
		{"one corner", 5, []float64{1000, 1000, 1000, 930}, 70},
		{"only one measured", 5, []float64{900}, 100},
		{"close enough", 5, []float64{960, 960, 960, 960}, 0},
		{"rough measurements", 60, []float64{850, 850, 850, 850}, 0},
		{"as it is", 5, []float64{1000, 1000, 1000, 1000}, 0},
		{"higher", 5, []float64{1200}, 0}, // the other notice
	} {
		page := roofPageOf(t, p, cornerHeights(files, x.sigma, x.heights...), `{}`)
		if x.by == 0 && len(page.Roof.Lower) > 0 || x.by > 0 && (len(page.Roof.Lower) != 1 || page.Roof.Lower[0].Name != "Room" || !near(page.Roof.Lower[0].By, x.by)) {
			t.Errorf("%s: %+v", x.name, page.Roof.Lower)
		}
	}
	// below a slope that the room does not reach, a level ceiling is no contradiction
	high := mustRoof(t, p, cornerHeights(hut(t, p), 5, 2400, 2400, 2400, 2400), roofOf("gable", "inside", "A", "eaves", 2600, "survey", "ridge", 5000, "survey")).Files
	high = replaced(t, high, "model/storeys/ground.yaml", `ceiling: {surface: "level"}`, `ceiling: {surface: "roof"}`)
	if page := roofPageOf(t, p, high, `{}`); len(page.Roof.Lower) > 0 {
		t.Errorf("%+v", page.Roof.Lower)
	}
}

// Heights that are the same where the slope is not belong to a level ceiling, and that one is level in the corners too
// that nobody has measured.
func TestRoofKnowsALevelCeiling(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House"}`)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Room","width":10000,"depth":8000,"height":2500,"outer":300,"openings":[{"wall":"b","kind":"window","width":1000,"height":1200,"sill":900}]}`)
	if err != nil {
		t.Fatal(err)
	}
	var jamb string
	for _, x := range derived(t, r).Points {
		if x.Kind == "opening_edge" && x.Room != nil && jamb == "" {
			jamb = x.ID
		}
	}
	row := func(id, at string, value float64) string {
		return fmt.Sprintf(`{"id": "%s", "kind": "clear_height", "at": "%s", "value": %g, "sigma": 5, "source": "survey"}`, id, at, value)
	}
	shed := roofOf("shed", "inside", "A", "eaves", 2000, "assumption", "ridge", 3500, "assumption")
	level := with(r.Files, "observations/m.jsonl", row("o-m-1", jamb, 2500), row("o-m-2", "p-room-3", 2500), row("o-m-3", "p-room-4", 2500))
	if _, err := roofBy(t, p, level, shed); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "2.00 m") {
		t.Errorf("%v", err)
	}
	slope := with(r.Files, "observations/m.jsonl", row("o-m-2", "p-room-3", 3500), row("o-m-3", "p-room-4", 3500))
	if _, err := roofBy(t, p, slope, shed); err != nil {
		t.Errorf("only the high side was measured: %v", err)
	}
}

// The attic of the example was measured with its knee walls: the roof that is there can be entered again.
func TestRoofOverTheMeasuredStudio(t *testing.T) {
	p := pool(usual())
	raw := []byte(`{"operations": [{"op": "remove", "kind": "element", "id": "e-roof"}]}`)
	_, r := asked(t, p, example(t, "terraced-house"), Tool{Name: ToolEdit, Language: "en", Via: "ai", Confirmed: true, Args: raw})
	roof := func(eaves int) string {
		return fmt.Sprintf(`{"shape":"gable","heights":"inside","over":"s-attic","eaves":"A","values":{"eaves":{"value":%d,"source":"survey"},"pitch":{"value":44.4,"source":"survey"}}}`, eaves)
	}
	for _, eaves := range []int{550, 600} {
		if x := roomOf(t, mustRoof(t, p, r.Files, roof(eaves)), "r-studio"); x.Ceiling.Kind != "points" {
			t.Errorf("%+v", x.Ceiling)
		}
	}
	if _, err := roofBy(t, p, r.Files, roof(300)); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "Studio") {
		t.Errorf("%v", err)
	}
}

// The mark of the form is not for others.
func TestRoofMarkIsNotForOthers(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), gableOutside).Files
	const row = `{"kind": "dimension", "target": "e-roof", "param": "eaves_height", "value": 3333, "sigma": 3, "instrument": "form", "source": "survey"`
	for _, tool := range []Tool{
		{Name: ToolAdd, Args: []byte(`{"observations": [` + row + `}]}`)},
		{Name: ToolEdit, Args: []byte(`{"observations": [` + row + `}]}`)},
	} {
		tool.By, tool.Time, tool.Confirmed = "Ada", "2026-12-23T10:00:00+00:00", true
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &tool}); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "instrument") {
			t.Errorf("%s: %v", tool.Name, err)
		}
	}
	// in a file: two values for one measure, so the roof is only shown
	if page := roofPageOf(t, p, with(files, "observations/theirs.jsonl", row+`, "id": "o-x-1"}`), `{}`); page.Roof.Simple {
		t.Errorf("%+v", page.Roof)
	}
	remark := with(files, "observations/theirs.jsonl", `{"id": "o-x-1", "kind": "note", "at": "p-roof-6", "note": "Rotten", "instrument": "form", "source": "statement"}`)
	if _, err := roofBy(t, p, remark, roofOf("shed", "outside", "A", "eaves", 3000, "plan", "ridge", 5000, "plan")); fault.CodeOf(err) != fault.Usage {
		t.Errorf("a remark is lost: %v", err)
	}
}

// A wall that somebody else lets go up to the roof keeps that when the roof moves to another storey.
func TestRoofLeavesWallsOfOthers(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House", "storeys": 2}`)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Room","width":10000,"depth":8000,"height":2500,"outer":300}`)
	if err == nil {
		_, r, err = roomBy(t, p, r.Files, `{"storey":"s-upper","beside":"r-room","name":"Attic","width":10000,"depth":5000,"height":2300,"outer":100}`)
	}
	if err != nil {
		t.Fatal(err)
	}
	const ground = "model/storeys/ground.yaml"
	raised := func(files map[string][]byte) int { return bytes.Count(files[ground], []byte(`top: "roof"`)) }
	theirs := replaced(t, r.Files, ground, "  - id: \"w-room-out\"\n", "  - id: \"w-room-out\"\n    top: \"roof\"\n")
	args := func(over string, eaves int) string {
		return fmt.Sprintf(`{"shape":"gable","heights":"outside","over":"%s","from":"s-ground","eaves":"A","values":{"eaves":{"value":%d,"source":"plan"},"pitch":{"value":45,"source":"plan"}}}`, over, eaves)
	}
	low := mustRoof(t, p, theirs, args("s-ground", 3400)).Files
	low = mustRoof(t, p, low, args("s-ground", 3500)).Files // the form remembers its walls when it is saved again
	if raised(low) != 4 {
		t.Fatalf("%s", low[ground])
	}
	high := mustRoof(t, p, low, args("s-upper", 6500)).Files
	if raised(high) != 1 || !bytes.Contains(high[ground], []byte("  - id: \"w-room-out\"\n    top: \"roof\"")) {
		t.Errorf("%s", high[ground])
	}
}

// lifted puts storeys at other heights: rows take the place of all that is known about them.
func lifted(files map[string][]byte, up map[string]float64) map[string][]byte {
	files = maps.Clone(files)
	for path, data := range files {
		if strings.HasPrefix(path, "observations/") {
			var rows [][]byte
			for _, row := range bytes.SplitAfter(data, []byte("\n")) {
				if !bytes.Contains(row, []byte(`"level_transfer"`)) {
					rows = append(rows, row)
				}
			}
			files[path] = bytes.Join(rows, nil)
		}
	}
	var rows []string
	for i, storey := range slices.Sorted(maps.Keys(up)) {
		rows = append(rows, fmt.Sprintf(`{"id": "o-up-%d", "kind": "level_transfer", "from": "s-ground", "to": "%s", "value": %g, "sigma": 5, "source": "survey"}`, i, storey, up[storey]))
	}
	return with(files, "observations/up.jsonl", rows...)
}

// Where nobody knows how high a storey lies, its ceiling was measured from its own floor and says nothing about the roof.
func TestRoofOverAStoreyWithoutAHeight(t *testing.T) {
	p := pool(usual())
	files, _ := created(t, p, `{"name": "House", "storeys": 3}`)
	r := &Result{Files: files}
	for _, room := range []string{
		`{"storey":"s-ground","name":"Room","width":10000,"depth":8000,"height":2500,"outer":300}`,
		`{"storey":"s-upper","beside":"r-room","name":"Hall","width":10000,"depth":8000,"height":2300,"outer":300}`,
		`{"storey":"s-upper-2","beside":"r-hall","name":"Attic","width":10000,"depth":4000,"height":2000,"outer":100}`,
	} {
		var err error
		if _, r, err = roomBy(t, p, r.Files, room); err != nil {
			t.Fatal(err)
		}
	}
	measured := func(files map[string][]byte, point string, height float64) map[string][]byte {
		var rows []string
		for i := range 4 {
			rows = append(rows, fmt.Sprintf(`{"id": "o-%s-%d", "kind": "clear_height", "at": "p-%s-%d", "value": %g, "sigma": 5, "source": "survey"}`, point, i, point, i+1, height))
		}
		return with(files, "observations/"+point+".jsonl", rows...)
	}
	all, half := map[string]float64{"s-upper": 2800, "s-upper-2": 5400}, map[string]float64{"s-upper-2": 5400}
	roof := `{"shape":"gable","heights":"outside","over":"s-upper","from":"s-ground","eaves":"A","values":{"eaves":{"value":3700,"source":"assumption"},"pitch":{"value":50,"source":"assumption"}}}`

	// the storey between: its ceiling lies at 5.10 m, or nobody knows where
	hall := measured(r.Files, "hall", 2300)
	if _, err := roofBy(t, p, lifted(hall, all), roof); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "Hall") {
		t.Errorf("%v", err)
	}
	x := mustRoof(t, p, lifted(hall, half), roof)
	if page := roofPageOf(t, p, x.Files, `{}`); len(page.Roof.Lower) > 0 || !page.Roof.Simple || page.Roof.Moved || slices.Contains(append(page.Roof.Against, page.Roof.Sloping...), "Hall") {
		t.Errorf("%+v", page.Roof)
	}
	if c := roomOf(t, x, "r-hall").ClearHeight; c.Determined || c.Min != c.Max {
		t.Errorf("%+v", c)
	}
	if page := roofPageOf(t, p, lifted(x.Files, all), `{}`); !slices.Contains(page.Roof.Against, "Hall") { // the way up was measured later
		t.Errorf("%+v", page.Roof)
	}

	// its ceiling follows the roof, and then the height of the storey turns out to be unknown
	typed := mustRoof(t, p, lifted(r.Files, all), roof)
	if x := roomOf(t, typed, "r-hall"); x.Ceiling.Kind != "roof" || x.ClearHeight.Min > 2000 {
		t.Fatalf("%+v", x.ClearHeight)
	}
	lost := lifted(measured(typed.Files, "hall", 2300), half)
	if page := roofPageOf(t, p, lost, `{}`); slices.Contains(append(page.Roof.Against, page.Roof.Sloping...), "Hall") {
		t.Errorf("%+v", page.Roof)
	}
	derived, err := p.Derive(t.Context(), "ada", Input{Files: lost})
	if err != nil {
		t.Fatal(err)
	}
	if c := roomOf(t, derived, "r-hall").ClearHeight; c.Determined || c.Min != c.Max {
		t.Errorf("the ceiling follows a roof that is nobody knows how high above its floor: %+v", c)
	}

	// without the height of the highest storey there is nothing to put a roof on
	if page := roofPageOf(t, p, lifted(r.Files, map[string]float64{"s-upper": 2800}), `{}`); page.Obstacle != "height" {
		t.Errorf("%+v", page)
	}
}

// A height that somebody has only stated for a sheet does not hold up a roof, one that was read off the plan does. The
// sheet can be entered again below the roof.
func TestRoofOverAPlan(t *testing.T) {
	p := pool(usual())
	empty, _ := created(t, p, `{"name": "House"}`)
	enter := func(files map[string][]byte, stated string, replace bool) *Result {
		t.Helper()
		args, _ := json.Marshal(PlanArgs{Replace: replace, Plan: "draft: 1\ndrawing: {number: g, issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [W, A, B, E], values: [300, 10000, 300]}\n  - {axis: y, marks: [S, K, N, O], values: [300, 8000, 300]}\n" +
			"walls:\n  - {id: outer, thickness: 300}\nstoreys:\n  - {id: ground, elevation: 0, clear_height: 2500" + stated + ", outline: {box: [W, S, E, O]}, rooms: [{id: hall, name: Hall, box: [A, K, B, N]}]}\n"})
		_, r := asked(t, p, files, Tool{Name: ToolPlan, Language: "en", Confirmed: true, Args: args})
		return r
	}
	read, told := enter(empty, "", false).Files, enter(empty, ", stated: [clear_height]", false).Files
	low := roofOf(RoofGable, RoofInside, roofPageOf(t, p, told, `{}`).Sides[0].Letter, RoofEaves, 1500, "plan", RoofPitch, 35, "plan")
	if _, err := roofBy(t, p, read, low); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "2.5 m high") && !strings.Contains(err.Error(), "2.50 m high") {
		t.Errorf("a height from the plan: %v", err)
	}
	r := mustRoof(t, p, told, low)
	want := theRoof(t, r)
	again := enter(r.Files, ", stated: [clear_height]", true)
	if got := theRoof(t, again); len(got.Planes) != len(want.Planes) {
		t.Errorf("the roof has changed: %+v", got)
	}
	if page := roofPageOf(t, p, again.Files, `{}`); page.Roof == nil || !page.Roof.Simple || page.Roof.Moved {
		t.Errorf("the form no longer knows the roof: %+v", page.Roof)
	}
}

// layeredRoof gives the roof of the form two layers, each measured.
func layeredRoof(t *testing.T, files map[string][]byte, rafters, covering float64) map[string][]byte {
	t.Helper()
	files = maps.Clone(files)
	files["model/building.yaml"] = append(bytes.Clone(files["model/building.yaml"]), []byte(`build_ups:
  - id: "b-roof"
    name: "Roof"
    layers:
      - {id: "rafters", function: "rafters", material: "spruce"}
      - {id: "covering", function: "covering", material: "clay tiles"}
`)...)
	files = replaced(t, files, roofFile, `type: "core:roof"`, "type: \"core:roof\"\n    build_up: \"b-roof\"")
	return with(files, "observations/layers.jsonl",
		fmt.Sprintf(`{"id": "o-l-1", "kind": "dimension", "target": "b-roof/rafters", "param": "thickness", "value": %g, "sigma": 3, "source": "survey"}`, rafters),
		fmt.Sprintf(`{"id": "o-l-2", "kind": "dimension", "target": "b-roof/covering", "param": "thickness", "value": %g, "sigma": 3, "source": "survey"}`, covering))
}

func derivedFrom(t *testing.T, p *Pool, files map[string][]byte) *Result {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// What was measured below the slope is what is recorded, however thick the roof turns out to be.
func TestRoofMeasuredInsideKeepsItsInside(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	inside := []any{"eaves", 1500, "survey", "ridge", 5500, "survey"}
	ridge := func(r *Result) (under, top float64) {
		x := theRoof(t, r)
		if x.Corners != "inside" {
			t.Errorf("the corners lie %q", x.Corners)
		}
		for _, plane := range x.Planes {
			for i := range plane.Ring {
				under, top = max(under, plane.Underside[i][2]), max(top, plane.Ring[i][2])
			}
		}
		return under, top
	}
	made := mustRoof(t, p, files, roofOf("gable", "inside", "A", inside...))
	const rows = "observations/roof.jsonl"
	for _, r := range []*Result{made, mustRoof(t, p, files, roofOf("gable", "inside", "A", append(slices.Clone(inside), "thickness", 400, "assumption")...))} {
		if !strings.Contains(string(r.Files[rows]), "4000, 5500]") {
			t.Errorf("a thickness got into the corners: %s", r.Files[rows])
		}
	}
	if under, top := ridge(made); under != 5500 || !near(top, 5782.8) {
		t.Errorf("%g to %g", under, top)
	}

	layers := layeredRoof(t, made.Files, 260, 40)
	if under, top := ridge(derivedFrom(t, p, layers)); under != 5500 || !near(top, 5500+300*math.Sqrt2) {
		t.Errorf("with layers %g to %g", under, top)
	}
	page := roofPageOf(t, p, layers, `{}`)
	if page.Roof.Moved || page.Roof.Layered == nil || *page.Roof.Layered != (Layered{Low: 300, High: 300, Known: true, Layers: true, Basis: "survey"}) {
		t.Errorf("%+v %+v", page.Roof, page.Roof.Layered)
	}
	again := mustRoof(t, p, layers, roofOf("gable", "inside", "A", inside...))
	if !bytes.Equal(again.Files[rows], layers[rows]) || !strings.Contains(string(again.Files[roofFile]), `build_up: "b-roof"`) {
		t.Errorf("saving it as it is changes something: %s", again.Files[rows])
	}
	outside := theRoof(t, mustRoof(t, p, layers, roofOf("gable", "outside", "A", "eaves", 3000, "plan", "ridge", 6000, "plan")))
	low := math.Inf(1)
	for _, q := range outside.Planes[0].Ring {
		low = min(low, q[2])
	}
	if outside.Corners != "" || !near(low, 3000) {
		t.Errorf("measured outside: %q %g", outside.Corners, low)
	}
}

// A roof from before that has its corners on the covering stays as it is until somebody saves it again.
func TestRoofFromBeforeStaysUntilItIsSaved(t *testing.T) {
	p := pool(usual())
	args := roofOf("gable", "inside", "A", "eaves", 1500, "survey", "ridge", 5500, "survey")
	files := replaced(t, mustRoof(t, p, hut(t, p), args).Files, roofFile, "    corners: \"inside\"\n", "")
	up := 200 * math.Sqrt2
	rows := string(files["observations/roof.jsonl"])
	for _, z := range []float64{1200, 5500} {
		rows = strings.ReplaceAll(rows, fmt.Sprintf(", %g]", z), fmt.Sprintf(", %.1f]", z+up))
	}
	files["observations/roof.jsonl"] = []byte(rows)
	before := theRoof(t, derivedFrom(t, p, files))
	if page := roofPageOf(t, p, files, `{}`); !page.Roof.Simple || page.Roof.Moved || before.Corners != "" {
		t.Fatalf("%+v", page.Roof)
	}
	if page := roofPageOf(t, p, layeredRoof(t, files, 360, 40), `{}`); !page.Roof.Moved { // its inside is not where it was measured now
		t.Errorf("%+v", page.Roof)
	}
	after := theRoof(t, mustRoof(t, p, files, args))
	if after.Corners != "inside" {
		t.Errorf("%q", after.Corners)
	}
	for i := range before.Planes {
		for k, q := range before.Planes[i].Underside {
			if math.Abs(q[2]-after.Planes[i].Underside[k][2]) > 0.2 || math.Abs(before.Planes[i].Ring[k][2]-after.Planes[i].Ring[k][2]) > 0.2 {
				t.Errorf("it moved from %v to %v", q, after.Planes[i].Underside[k])
			}
		}
	}
}

// From outside the slope in the room depends on the thickness, and with layers on theirs.
func TestRoofIsAsThickAsItsLayers(t *testing.T) {
	p := pool(usual())
	args := func(more ...any) string {
		return roofOf("gable", "outside", "A", append([]any{"eaves", 2900, "plan", "ridge", 6000, "plan"}, more...)...)
	}
	files := cornerHeights(mustRoof(t, p, hut(t, p), args()).Files, 5, 2500, 2500, 2500, 2500)
	thick := layeredRoof(t, files, 560, 40)
	if page := roofPageOf(t, p, thick, `{}`); len(page.Roof.Against) != 1 {
		t.Errorf("the page takes another thickness: %+v", page.Roof)
	}
	for name, x := range map[string]struct {
		files map[string][]byte
		args  string
		ok    bool
	}{
		"nothing known":                 {files, args(), true},
		"layers":                        {thick, args(), false},
		"layers and a guess":            {thick, args("thickness", 200, "assumption"), false},
		"only a guess":                  {files, args("thickness", 600, "assumption"), false},
		"thin layers and a thick guess": {layeredRoof(t, files, 160, 40), args("thickness", 600, "assumption"), true},
	} {
		if _, err := roofBy(t, p, x.files, x.args); (err == nil) != x.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The ceiling lies on the slope that was measured; that nobody knows how thick the roof is does not matter for it.
func TestCeilingBelowARoofOfUnknownThickness(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	var rows []string
	for _, q := range derivedPoints(t, p, files) {
		if strings.HasPrefix(q.ID, "p-ground-x") || strings.HasPrefix(q.ID, "p-room-") {
			rows = append(rows, fmt.Sprintf(`{"id": "o-c-%d", "kind": "coordinate", "at": "%s", "value": [%g, %g], "sigma": 1, "source": "survey"}`, len(rows), q.ID, *q.X, *q.Y))
		}
	}
	files = with(files, "observations/corners.jsonl", rows...)
	var typed [][]byte
	for _, row := range bytes.SplitAfter(files["observations/rooms.jsonl"], []byte("\n")) {
		if !bytes.Contains(row, []byte(`"clear_height"`)) && !bytes.Contains(row, []byte(`"surface": "ceiling"`)) {
			typed = append(typed, row)
		}
	}
	files["observations/rooms.jsonl"] = bytes.Join(typed, nil)
	files = cornerHeights(files, 5, 2000, 2000, 3500, 3500)
	for source, want := range map[string]string{"survey": "survey", "assumption": "assumed"} {
		r := mustRoof(t, p, files, roofOf("shed", "inside", "A", "eaves", 2000, source, "ridge", 3500, source, "overhang", 300, "survey", "sides", 300, "survey"))
		if roof := theRoof(t, r); roof.Provenance != "assumed" || roof.Determined {
			t.Errorf("nobody knows where its covering lies: %s %t", roof.Provenance, roof.Determined)
		}
		if x := roomOf(t, r, "r-room"); x.Ceiling.Kind != "roof" || string(x.ClearHeight.Provenance) != want || !x.ClearHeight.Determined || !near(x.ClearHeight.Max, 3500) {
			t.Errorf("%s: %s %+v", source, x.Ceiling.Kind, x.ClearHeight)
		}
	}
}

// Nobody but the person can tell a level ceiling from a slope that is as high in the corners.
func TestRoofSaysWhatCouldBeLevel(t *testing.T) {
	p := pool(usual())
	made := func(eaves int) map[string][]byte {
		return mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", "eaves", eaves, "survey", "ridge", 5000, "survey")).Files
	}
	high := made(2100)
	for name, x := range map[string]struct {
		files   map[string][]byte
		heights []float64
		want    []Level
	}{
		"just where the slope is": {high, []float64{2090, 2075, 2100, 2060}, []Level{{"Room", 2081, 2500}}},
		"one corner":              {high, []float64{2090}, []Level{{"Room", 2090, 2500}}},
		"nothing measured":        {high, nil, nil},
		"a level part measured":   {high, []float64{2100, 2100, 2500, 2500}, nil},
		"a knee wall":             {made(1000), []float64{1000, 1000, 1000, 1000}, nil},
	} {
		if page := roofPageOf(t, p, cornerHeights(x.files, 5, x.heights...), `{}`); !slices.Equal(page.Roof.Level, x.want) {
			t.Errorf("%s: %+v", name, page.Roof.Level)
		}
	}
}

// The page says which thickness the model takes, and whether anybody knows it.
func TestRoofPageNamesTheThicknessThatCounts(t *testing.T) {
	p := pool(usual())
	made := func(more ...any) map[string][]byte {
		return mustRoof(t, p, hut(t, p), roofOf("gable", "inside", "A", append([]any{"eaves", 2700, "survey", "ridge", 5000, "survey"}, more...)...)).Files
	}
	side := func(files map[string][]byte, planes ...string) map[string][]byte {
		var rows []string
		for _, x := range planes {
			rows = append(rows, fmt.Sprintf(`{"id": "o-s-%s", "kind": "dimension", "target": "e-roof/%s", "param": "thickness", "value": 320, "sigma": 3, "source": "survey"}`, x, x))
		}
		return with(files, "observations/sides.jsonl", rows...)
	}
	unknown := layeredRoof(t, made(), 100, 40)
	unknown["observations/layers.jsonl"] = bytes.SplitAfter(unknown["observations/layers.jsonl"], []byte("\n"))[0]
	guessed := layeredRoof(t, made(), 180, 60)
	guessed = replaced(t, guessed, "observations/layers.jsonl", `"value": 60, "sigma": 3, "source": "survey"`, `"value": 60, "sigma": 20, "source": "assumption"`)
	roughly := side(made("thickness", 240, "survey"), "1", "2") // a side counts, however little is known about it
	roughly["observations/sides.jsonl"] = bytes.ReplaceAll(roughly["observations/sides.jsonl"], []byte(`"source": "survey"`), []byte(`"source": "assumption"`))
	apart := replaced(t, layeredRoof(t, made(), 180, 60), roofFile, "    build_up: \"b-roof\"\n", "") // only one side has layers
	apart = replaced(t, apart, roofFile, `id: "1"`, `id: "1", build_up: "b-roof"`)
	for name, x := range map[string]struct {
		files map[string][]byte
		want  *Layered
	}{
		"nothing known":             {made(), nil},
		"typed":                     {made("thickness", 240, "survey"), nil},
		"a layer unknown":           {unknown, &Layered{Low: 200, High: 200, Layers: true, Missing: true, Basis: "assumed"}},
		"layers beat a guess":       {layeredRoof(t, made("thickness", 500, "assumption"), 180, 60), &Layered{Low: 240, High: 240, Known: true, Layers: true, Basis: "survey"}},
		"a layer estimated":         {guessed, &Layered{Low: 240, High: 240, Known: true, Layers: true, Basis: "assumed"}},
		"a guess for a side beats":  {roughly, &Layered{Low: 320, High: 320, Known: true, Basis: "assumed"}},
		"layers, no other side":     {apart, &Layered{Low: 200, High: 240, Layers: true, Basis: "survey"}},
		"both sides measured":       {side(made(), "1", "2"), &Layered{Low: 320, High: 320, Known: true, Basis: "survey"}},
		"one side, nothing else":    {side(made(), "1"), &Layered{Low: 200, High: 320, Basis: "survey"}},
		"one side, the whole typed": {side(made("thickness", 240, "survey"), "1"), &Layered{Low: 240, High: 320, Known: true, Whole: true, Basis: "survey"}},
	} {
		got := roofPageOf(t, p, x.files, `{}`).Roof.Layered
		if (got == nil) != (x.want == nil) || got != nil && *got != *x.want {
			t.Errorf("%s: %+v, not %+v", name, got, x.want)
		}
	}
}
