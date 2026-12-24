package survey

import (
	"bytes"
	"encoding/json"
	"fmt"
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

// hut is 10.6 m by 8.6 m from outside, with walls of 30 cm.
func hut(t *testing.T, p *Pool) map[string][]byte {
	t.Helper()
	files, _ := created(t, p, `{"name": "House"}`)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Room","width":10000,"depth":8000,"height":2500,"outer":300}`)
	if err != nil {
		t.Fatal(err)
	}
	return r.Files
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
		"shape":            roofOf("hip", "outside", "A", good...),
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
