package survey

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
)

// heightAt is the height of the corner of a roof nearest to a place.
func heightAt(roof *geometry.Roof, x, y float64) float64 {
	best := slices.MinFunc(roof.Planes[0].Ring, func(a, b geometry.Point3) int {
		return int(math.Hypot(a[0]-x, a[1]-y) - math.Hypot(b[0]-x, b[1]-y))
	})
	return best[2]
}

// The hut is 10.6 m by 8.6 m from outside, from -300, -300 to 10300, 8300; side A is the lower one on the plan, then
// counterclockwise. Worked out by hand.
func TestFlatRoofByHand(t *testing.T) {
	p := pool(usual())
	files := measuredOutline(t, p, hut(t, p))
	for name, x := range map[string]struct {
		args                 string
		southWest, northEast float64
		size                 float64 // m²
		provenance           string
		falls                string
	}{
		"only a height":        {args: roofOf("flat", "outside", "", "eaves", 3000, "plan"), southWest: 3000, northEast: 3000, size: 91.16, provenance: "assumed"},
		"level, and that said": {args: roofOf("flat", "outside", "", "eaves", 3000, "plan", "fall", 0, "plan", "overhang", 0, "plan"), southWest: 3000, northEast: 3000, size: 91.16, provenance: "plan"},
		"falls to A":           {args: roofOf("flat", "outside", "A", "eaves", 3000, "plan", "fall", 2, "plan", "overhang", 0, "plan"), southWest: 3000, northEast: 3172, size: 91.18, provenance: "plan", falls: "A"},
		"falls to C":           {args: roofOf("flat", "outside", "C", "eaves", 3000, "plan", "fall", 2, "plan", "overhang", 0, "plan"), southWest: 3172, northEast: 3000, size: 91.18, provenance: "plan", falls: "C"},
		"falls to B":           {args: roofOf("flat", "outside", "B", "eaves", 3000, "plan", "fall", 2, "plan", "overhang", 0, "plan"), southWest: 3212, northEast: 3000, size: 91.18, provenance: "plan", falls: "B"},
		"where to, not how much": {args: roofOf("flat", "outside", "B", "eaves", 3000, "plan", "overhang", 500, "plan"), southWest: 3000, northEast: 3000, size: 111.36,
			provenance: "assumed", falls: "B"},
		// inside the height is that of the ceiling at the inner face, 300 mm in from the edge
		"inside": {args: roofOf("flat", "inside", "A", "eaves", 2600, "survey", "fall", 10, "survey", "thickness", 300, "plan"), southWest: 2600 - 30 + 301.5, northEast: 2600 + 830 + 301.5, size: 91.62, provenance: "assumed", falls: "A"},
	} {
		r := mustRoof(t, p, files, x.args)
		roof := theRoof(t, r)
		if len(roof.Planes) != 1 {
			t.Fatalf("%s: %d planes", name, len(roof.Planes))
		}
		if a, b := heightAt(roof, -300, -300), heightAt(roof, 10300, 8300); !near(a, x.southWest) || !near(b, x.northEast) {
			t.Errorf("%s: %g and %g, want %g and %g", name, a, b, x.southWest, x.northEast)
		}
		if math.Abs(roof.Planes[0].Area-x.size) > 0.02 || string(roof.Provenance) != x.provenance {
			t.Errorf("%s: %g m², %s", name, roof.Planes[0].Area, roof.Provenance)
		}
		page := roofPageOf(t, p, r.Files, `{}`)
		if page.Roof == nil || !page.Roof.Simple || page.Roof.Moved || page.Roof.Args.Shape != "flat" || page.Roof.Args.Eaves != x.falls || page.Roof.Name != "Flat roof" {
			t.Errorf("%s: %+v", name, page.Roof)
		}
		if rows := string(r.Files["observations/roof.jsonl"]); strings.Contains(x.args, `"fall"`) != strings.Contains(rows, `"param": "fall"`) {
			t.Errorf("%s: a fall that nobody gave, or none that somebody gave:\n%s", name, rows)
		}
		again := mustRoof(t, p, r.Files, x.args)
		if !bytes.Equal(again.Files["observations/roof.jsonl"], r.Files["observations/roof.jsonl"]) || !bytes.Equal(again.Files[roofFile], r.Files[roofFile]) {
			t.Errorf("%s: the same values were written again", name)
		}
	}
}

func TestFlatRoofRefuses(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	for args, want := range map[string]string{
		roofOf("flat", "outside", "A"):                                               "give the height of the roof",
		roofOf("flat", "outside", "", "eaves", 3000, "plan", "fall", 2, "plan"):      "that the roof falls to",
		roofOf("flat", "outside", "X", "eaves", 3000, "plan", "fall", 2, "plan"):     "choose the side",
		roofOf("flat", "outside", "A", "eaves", 3000, "plan", "fall", 11, "plan"):    "a shed roof",
		roofOf("flat", "outside", "A", "eaves", 3000, "plan", "fall", -1, "plan"):    "a shed roof",
		roofOf("flat", "outside", "A", "eaves", 3000, "plan", "ridge", 3100, "plan"): "no such measure",
		roofOf("flat", "outside", "A", "eaves", 3000, "plan", "sides", 100, "plan"):  "no such measure",
		roofOf("shed", "outside", "A", "eaves", 3000, "plan", "fall", 2, "plan"):     "no such measure",
		roofOf("flat", "inside", "", "eaves", 1500, "survey"):                        "end below the ceiling",
		roofOf("flat", "outside", "A", "eaves", 3000, "plan", "fall", 2, ""):         "say for every measure",
	} {
		if _, err := roofBy(t, p, files, args); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", args, err)
		}
	}
}

// The corners stay where they are when the fall becomes known, and another shape keeps the element.
func TestFlatRoofChanges(t *testing.T) {
	p := pool(usual())
	level := mustRoof(t, p, hut(t, p), roofOf("flat", "outside", "", "eaves", 3000, "plan"))
	corners := func(r *Result) (ids []string) {
		for _, x := range derived(t, r).Roofs[0].Planes[0].Ring {
			ids = append(ids, fmt.Sprintf("%.0f %.0f", x[0], x[1]))
		}
		return ids
	}
	for _, side := range []string{"A", "B", "C", "D"} {
		falling := mustRoof(t, p, level.Files, roofOf("flat", "outside", side, "eaves", 3000, "plan", "fall", 2, "survey"))
		if !slices.Equal(corners(falling), corners(level)) {
			t.Errorf("%s: %v, was %v", side, corners(falling), corners(level))
		}
	}
	// a name of its own, or that of the shape
	shed := mustRoof(t, p, level.Files, roofOf("shed", "outside", "B", "eaves", 3000, "plan", "pitch", 10, "plan"))
	if got := theRoof(t, shed); got.ID != theRoof(t, level).ID || got.Name == nil || *got.Name != "Shed roof" {
		t.Errorf("%+v", got)
	}
	gable := mustRoof(t, p, shed.Files, roofOf("gable", "outside", "B", "eaves", 3000, "plan", "pitch", 30, "plan"))
	flat := mustRoof(t, p, gable.Files, roofOf("flat", "inside", "D", "eaves", 2700, "survey", "fall", 3, "survey"))
	if got := theRoof(t, flat); len(got.Planes) != 1 || *got.Name != "Flat roof" {
		t.Errorf("%+v", got)
	}
	if page := roofPageOf(t, p, flat.Files, `{}`); !page.Roof.Simple || page.Roof.Args.Eaves != "D" || len(page.Roof.Args.Values) != 2 || page.Roof.Moved {
		t.Errorf("%+v", page.Roof.Args)
	}
	// panels lie along the longest side of a level roof, and across the fall of another one
	laid := askedPanels(t, p, level.Files)
	for side, turns := range map[string]bool{"A": false, "B": true, "C": true, "D": true} {
		r, err := roofBy(t, p, laid.Files, roofOf("flat", "outside", side, "eaves", 3000, "plan", "fall", 2, "plan"))
		if turns != (err != nil) || turns && !strings.Contains(err.Error(), "the other way round") {
			t.Errorf("%s: %v", side, err)
		}
		if err == nil {
			if list := planOf(t, p, r.Files); len(list) != 1 || !list[0].Known {
				t.Error("the panels are gone")
			}
		}
	}
	if list := planOf(t, p, mustRoof(t, p, laid.Files, roofOf("flat", "outside", "", "eaves", 3200, "survey")).Files); len(list) != 1 || !list[0].Known {
		t.Error("the panels are gone from a higher roof")
	}
}

// A height that was measured is not lowered to a roof, and one that was only typed in is, and named.
func TestFlatRoofAndCeilings(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	low := roofOf("flat", "inside", "A", "eaves", 2400, "survey", "fall", 2, "survey")
	if page := roofPageOf(t, p, mustRoof(t, p, files, low).Files, `{}`); len(page.Roof.Sloping) != 1 || len(page.Roof.Against) != 0 {
		t.Errorf("%+v", page.Roof)
	}
	if _, err := roofBy(t, p, measuredCeiling(files, "survey"), low); err == nil || !strings.Contains(err.Error(), "the fall and the floor") {
		t.Errorf("%v", err)
	}
	for _, args := range []string{roofOf("flat", "inside", "", "eaves", 2500, "survey"), roofOf("flat", "outside", "A", "eaves", 2900, "plan", "fall", 2, "plan")} {
		if page := roofPageOf(t, p, mustRoof(t, p, measuredCeiling(files, "survey"), args).Files, `{}`); len(page.Roof.Sloping)+len(page.Roof.Against)+len(page.Roof.Lower)+len(page.Roof.Level) != 0 {
			t.Errorf("%s: %+v", args, page.Roof)
		}
	}
}

// What nobody knows is not a slope of 0°: neither in the geometry nor in the plan that an AI client reads.
func TestUnknownFallIsNoLevelRoof(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	for args, want := range map[string]bool{
		roofOf("flat", "outside", "", "eaves", 3000, "plan"):                       true,
		roofOf("flat", "outside", "B", "eaves", 3000, "plan"):                      true,
		roofOf("flat", "outside", "", "eaves", 3000, "plan", "fall", 0, "survey"):  false,
		roofOf("flat", "outside", "B", "eaves", 3000, "plan", "fall", 2, "survey"): false,
		roofOf("shed", "outside", "B", "eaves", 3000, "plan", "pitch", 5, "plan"):  false,
	} {
		r := mustRoof(t, p, files, args)
		if roof := theRoof(t, r); roof.FallUnknown != want {
			t.Errorf("%s: %v", args, roof.FallUnknown)
		}
		if version := derived(t, r).Version; want && version != nosquare.GeometryVersion {
			t.Errorf("%s: format %s", args, version)
		}
		_, plan := asked(t, p, r.Files, Tool{Name: ToolPlanned, Language: "en"})
		if strings.Contains(string(plan.Answer), `"fall_unknown":true`) != want {
			t.Errorf("%s: %s", args, plan.Answer)
		}
	}
}

// A fall that no corner can show would come back from another side than the chosen one.
func TestFlatRoofFallsByAsMuchAsCornersCanShow(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	falls := func(side, fall string) string {
		return `{"shape":"flat","heights":"outside","eaves":"` + side + `","values":{"eaves":{"value":3000,"source":"plan"},"fall":{"value":` + fall + `,"source":"plan"}}}`
	}
	for _, side := range []string{"A", "B", "C", "D"} {
		r := mustRoof(t, p, files, falls(side, "0.01"))
		if a := roofPageOf(t, p, r.Files, `{}`).Roof.Args; a.Eaves != side || a.Values[RoofFall].Value != 0.01 {
			t.Errorf("%s: %+v", side, a)
		}
		if _, err := roofBy(t, p, files, falls(side, "0.0001")); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "as good as level") {
			t.Errorf("%s: %v", side, err)
		}
	}
}

// What somebody else has recorded is named, so that the page can say what another shape would drop.
func TestRoofNamesWhatOthersRecorded(t *testing.T) {
	p := pool(usual())
	files := mustRoof(t, p, hut(t, p), roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 38, "plan", "overhang", 500, "plan")).Files
	if others := roofPageOf(t, p, files, `{}`).Roof.Others; len(others) != 0 {
		t.Errorf("%v", others)
	}
	files = with(files, "observations/theirs.jsonl", `{"id": "o-x-1", "kind": "dimension", "target": "e-roof", "param": "pitch", "value": 38.4, "sigma": 1, "source": "survey"}`)
	if others := roofPageOf(t, p, files, `{}`).Roof.Others; !slices.Equal(others, []string{RoofPitch}) {
		t.Errorf("%v", others)
	}
}
