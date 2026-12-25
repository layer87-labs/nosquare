package survey

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// The hut is 10.6 m by 8.6 m from outside. Worked out by hand: the ridge is 4.3 m from the long sides, and as far from
// the short ones when they are as steep.
func TestHippedRoofByHand(t *testing.T) {
	p := pool(usual())
	files := measuredOutline(t, p, hut(t, p))
	for name, x := range map[string]struct {
		args        string
		eaves, high plane.P3
		short       float64 // pitch of the short sides
		provenance  string
	}{
		"as steep all around": {roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan", "hip_pitch", 45, "plan", "overhang", 500, "plan"),
			plane.P3{-800, -800, 2500}, plane.P3{6000, 4000, 7300}, 45, "plan"},
		"short sides not known": {roofOf("hip", "outside", "", "eaves", 3000, "plan", "ridge", 7300, "plan", "overhang", 500, "plan"),
			plane.P3{-800, -800, 2500}, plane.P3{6000, 4000, 7300}, 45, "assumed"},
		// 4300 / tan 60° from the short wall, and the level eaves reach out 500 / tan 60°
		"short sides steeper": {roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan", "hip_pitch", 60, "plan", "overhang", 500, "plan"),
			plane.P3{-588.7, -800, 2500}, plane.P3{10300 - 2482.6, 4000, 7300}, 60, "plan"},
		// the underside is 1.5 m high 300 mm in from the edge, and the roof lies 200 * sqrt 2 on it
		"measured inside": {roofOf("hip", "inside", "", "eaves", 1500, "survey", "pitch", 45, "survey", "hip_pitch", 45, "survey", "overhang", 0, "survey"),
			plane.P3{-300, -300, 1200 + 282.8}, plane.P3{6000, 4000, 5500 + 282.8}, 45, "assumed"},
	} {
		r := mustRoof(t, p, files, x.args)
		roof := theRoof(t, r)
		if len(roof.Planes) != 4 {
			t.Fatalf("%s: %d planes", name, len(roof.Planes))
		}
		for _, want := range []plane.P3{x.eaves, x.high} {
			if !slices.ContainsFunc(roof.Planes[0].Ring, func(q plane.P3) bool { return near(q[0], want[0]) && near(q[1], want[1]) && near(q[2], want[2]) }) {
				t.Errorf("%s: no %v in %v", name, want, roof.Planes[0].Ring)
			}
		}
		for i, side := range roof.Planes {
			if want := []float64{45, 45, x.short, x.short}[i]; math.Abs(side.Pitch-want) > 0.1 {
				t.Errorf("%s: side %d has %g°", name, i+1, side.Pitch)
			}
		}
		if string(roof.Provenance) != x.provenance {
			t.Errorf("%s: %s", name, roof.Provenance)
		}
		page := roofPageOf(t, p, r.Files, `{}`)
		if page.Roof == nil || !page.Roof.Simple || page.Roof.Moved || page.Roof.Args.Shape != "hip" || page.Roof.Name != "Hipped roof" || len(page.Roof.Against) > 0 {
			t.Errorf("%s: %+v", name, page.Roof)
		}
		if _, given := page.Roof.Args.Values[RoofHipPitch]; given != strings.Contains(x.args, "hip_pitch") {
			t.Errorf("%s: %+v", name, page.Roof.Args)
		}
		if again := mustRoof(t, p, r.Files, x.args); !maps.EqualFunc(again.Files, r.Files, bytes.Equal) {
			t.Errorf("%s: the same again changes something", name)
		}
	}
}

// oneRoom is a house of one room of this size with walls of 30 cm.
func oneRoom(t *testing.T, p *Pool, width, depth string) map[string][]byte {
	t.Helper()
	files, _ := created(t, p, `{"name": "House"}`)
	_, r, err := roomBy(t, p, files, `{"storey":"s-ground","name":"Room","width":`+width+`,"depth":`+depth+`,"height":2500,"outer":300}`)
	if err != nil {
		t.Fatal(err)
	}
	return r.Files
}

func TestHippedRoofRunsAlongTheLongerSide(t *testing.T) {
	p := pool(usual())
	args := roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan")
	// 8.6 m by 10.6 m: the ridge is 2 m long and runs from south to north
	roof := theRoof(t, mustRoof(t, p, oneRoom(t, p, "8000", "10000"), args))
	var ridge []plane.P3
	for _, q := range roof.Planes[0].Ring {
		if q[2] > 7000 {
			ridge = append(ridge, q)
		}
	}
	if len(ridge) != 2 || !near(ridge[0][0], 4000) || !near(ridge[1][0], 4000) || !near(math.Abs(ridge[0][1]-ridge[1][1]), 2000) {
		t.Errorf("%v", ridge)
	}
	// on a square house all four sides meet
	square := mustRoof(t, p, oneRoom(t, p, "8000", "8000"), args)
	roof = theRoof(t, square)
	for _, side := range roof.Planes {
		if len(side.Ring) != 3 || !slices.ContainsFunc(side.Ring, func(q plane.P3) bool { return near(q[0], 4000) && near(q[1], 4000) && near(q[2], 7300) }) || math.Abs(side.Pitch-45) > 0.1 {
			t.Errorf("%+v", side.Ring)
		}
	}
	if page := roofPageOf(t, p, square.Files, `{}`); !page.Roof.Simple || page.Roof.Moved {
		t.Errorf("%+v", page.Roof)
	}
	// from four sides in one place to a ridge and back
	back := mustRoof(t, p, mustRoof(t, p, square.Files, roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 45, "plan")).Files, args)
	if roof := theRoof(t, back); len(roof.Planes) != 4 || len(roof.Planes[3].Ring) != 3 {
		t.Errorf("%+v", roof.Planes)
	}
}

func TestHippedRoofAndTheOtherShapes(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	hip := roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 40, "plan", "hip_pitch", 50, "plan")
	for name, x := range map[string]struct {
		args   string
		planes int
	}{"gable": {roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 45, "plan"), 2}, "across": {roofOf("gable", "outside", "B", "eaves", 3000, "plan", "pitch", 45, "plan"), 2},
		"shed": {roofOf("shed", "outside", "C", "eaves", 3000, "plan", "pitch", 15, "plan"), 1}, "flat": {roofOf("flat", "outside", "", "eaves", 3000, "plan"), 1}} {
		there := mustRoof(t, p, mustRoof(t, p, files, x.args).Files, hip)
		if roof := theRoof(t, there); len(roof.Planes) != 4 || *roof.Name != "Hipped roof" {
			t.Errorf("%s: %+v", name, roof)
		}
		if page := roofPageOf(t, p, there.Files, `{}`); !page.Roof.Simple || page.Roof.Moved || len(page.Roof.Args.Values) != 3 {
			t.Errorf("%s: %+v", name, page.Roof)
		}
		back := mustRoof(t, p, there.Files, x.args)
		if roof := theRoof(t, back); len(roof.Planes) != x.planes {
			t.Errorf("%s: %d planes", name, len(roof.Planes))
		}
		if page := roofPageOf(t, p, back.Files, `{}`); !page.Roof.Simple || page.Roof.Moved {
			t.Errorf("%s: %+v", name, page.Roof)
		}
	}
}

func TestHippedRoofRefuses(t *testing.T) {
	p := pool(usual())
	files := hut(t, p)
	for want, args := range map[string]string{
		"has no such measure":         roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan", "sides", 300, "plan"),
		"a roof has no such":          roofOf("gable", "outside", "A", "eaves", 3000, "plan", "pitch", 45, "plan", "hip_pitch", 45, "plan"),
		"meet before the ridge":       roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan", "hip_pitch", 30, "plan"),
		"the pitch lies between":      roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan", "hip_pitch", 90, "plan"),
		"the height of the ridge or":  roofOf("hip", "outside", "", "eaves", 3000, "plan", "hip_pitch", 45, "plan"),
		"roof would end below the ce": roofOf("hip", "outside", "", "eaves", 0, "plan", "pitch", 20, "plan"),
	} {
		_, err := roofBy(t, p, files, args)
		if fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// a ceiling that was measured is 2.5 m high in every corner, and the short sides are low there too
	measured := measuredCeiling(files, "survey")
	if _, err := roofBy(t, p, measured, roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan", "hip_pitch", 45, "plan")); err != nil {
		t.Error(err)
	}
	if _, err := roofBy(t, p, measured, roofOf("hip", "outside", "", "eaves", 2000, "plan", "pitch", 45, "plan", "hip_pitch", 45, "plan")); fault.CodeOf(err) != fault.Usage {
		t.Error(err)
	}
}

// Walls that were moved make the ridge longer; the roof says that it has not followed, and saving puts it right.
func TestHippedRoofFollowsTheWalls(t *testing.T) {
	p := pool(usual())
	args := roofOf("hip", "outside", "", "eaves", 3000, "plan", "pitch", 45, "plan")
	files := mustRoof(t, p, oneRoom(t, p, "8000", "8000"), args).Files
	_, more, err := roomBy(t, p, files, `{"storey":"s-ground","beside":"r-room","wall":"2-3","name":"Hall","width":8000,"depth":3000,"height":2500,"outer":300,"between":120}`)
	if err != nil {
		t.Fatal(err)
	}
	wider := more.Files
	page := roofPageOf(t, p, wider, `{}`)
	if page.Roof == nil || !page.Roof.Simple || !page.Roof.Moved {
		t.Fatalf("%+v", page.Roof)
	}
	r := mustRoof(t, p, wider, args)
	if page := roofPageOf(t, p, r.Files, `{}`); page.Roof.Moved || len(theRoof(t, r).Planes[0].Ring) != 4 {
		t.Errorf("%+v", page.Roof)
	}
}
