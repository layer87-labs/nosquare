package planning_test

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/planning"
)

// withoutAttic is the terraced house of which nobody has measured how high the attic lies.
func withoutAttic(t *testing.T) map[string][]byte {
	t.Helper()
	files := example(t, "terraced-house")
	const survey = "observations/2026-01-10-a.jsonl"
	lines := bytes.SplitAfter(files[survey], []byte("\n"))
	left := slices.DeleteFunc(slices.Clone(lines), func(l []byte) bool { return bytes.Contains(l, []byte(`"to": "s-attic"`)) })
	if len(left) != len(lines)-1 {
		t.Fatal("the attic is measured another way")
	}
	files[survey] = bytes.Join(left, nil)
	return files
}

func TestPlansOnAStoreyWithoutAHeight(t *testing.T) {
	t.Parallel()
	_, known := derive(t, example(t, "terraced-house"))
	// where a pipe crosses the cable between two sockets of the attic
	across := func(a, c geometry.Point3) planning.Line {
		l := math.Hypot(c[0]-a[0], c[1]-a[1])
		dx, dy := -(c[1]-a[1])/l*150, (c[0]-a[0])/l*150
		at := func(side float64) planning.End {
			return planning.End{Place: planning.Place{Storey: "s-attic", X: ptr((a[0]+c[0])/2 + side*dx), Y: ptr((a[1]+c[1])/2 + side*dy),
				Height: ptr((a[2]+c[2])/2 - *known.Geometry.Storeys[2].Elevation.Value)}}
		}
		return planning.Line{Type: "plumb:pipe", From: at(-1), To: at(1)}
	}
	var cable *geometry.Segment
	for _, s := range known.Geometry.Systems {
		for _, x := range s.Segments {
			if x.ID == "g-circuit-attic-3" {
				cable = x
			}
		}
	}
	long := 0
	for i := range len(cable.Polyline) - 1 {
		if plane.Dist(cable.Polyline[i].Plan(), cable.Polyline[i+1].Plan()) > plane.Dist(cable.Polyline[long].Plan(), cable.Polyline[long+1].Plan()) {
			long = i
		}
	}
	// where a pipe on the upper floor passes close to the flue on its way up
	flue := func() planning.Line {
		var at geometry.Point3
		for _, s := range known.Geometry.Systems {
			for _, x := range s.Segments {
				if x.ID == "g-flue-1" {
					at = x.Polyline[len(x.Polyline)-1]
				}
			}
		}
		end := func(side float64) planning.End {
			return planning.End{Place: planning.Place{Storey: "s-upper", X: ptr(at[0] + side), Y: ptr(at[1]), Height: ptr(1000)}}
		}
		return planning.Line{Type: "plumb:pipe", From: end(-200), To: end(200)}
	}
	// two lines in the attic, one on the ground floor below it, and one that leads up, and one on the upper floor
	request := []planning.Line{
		across(cable.Polyline[long], cable.Polyline[long+1]),
		{Type: "elec:cable", From: planning.End{Node: "n-so-attic-1"}, To: planning.End{Node: "n-so-attic-3"}},
		{Type: "elec:cable", From: planning.End{Node: "n-so-kitchen-1"}, To: planning.End{Node: "n-so-parlour-1"}},
		{Type: "elec:cable", From: planning.End{Node: "n-board"}, To: planning.End{Node: "n-so-attic-2"}},
		flue(),
	}
	plan := func(files map[string][]byte) (created []string, meets map[string][]string, b *building.Building, g *geometry.Geometry) {
		for _, l := range request {
			var done planning.Done
			files, done = apply(t, files, planning.Request{Line: &l})
			created = append(created, done.Created[0])
		}
		b, r := derive(t, files)
		findings, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		meets = map[string][]string{}
		for _, f := range findings {
			if strings.HasPrefix(f.Rule, "planned_") {
				meets[f.Objects[0]] = append(meets[f.Objects[0]], f.Rule+" "+f.Objects[1])
			}
		}
		for _, all := range meets {
			slices.Sort(all)
		}
		return created, meets, b, r.Geometry
	}
	was, want, _, before := plan(example(t, "terraced-house"))
	created, got, b, g := plan(withoutAttic(t))
	if !slices.Equal(was, created) || len(want[created[0]]) == 0 {
		t.Fatal(was, created, want[created[0]])
	}
	floating := g.Floating()
	leads := func(id string) bool { // to the attic or from it
		for _, s := range g.Systems {
			for _, x := range s.Segments {
				if x.ID == id {
					floors := floating.Along(x)
					return slices.Contains(floors, "s-attic") && slices.Contains(floors, "")
				}
			}
		}
		return false
	}
	for _, id := range created[:3] { // what leads to the attic may pass at any height
		sure := func(all []string) []string {
			return slices.DeleteFunc(slices.Clone(all), func(s string) bool { return leads(s[strings.Index(s, " ")+1:]) })
		}
		if !slices.Equal(sure(got[id]), sure(want[id])) {
			t.Errorf("%s meets %q, want %q", id, sure(got[id]), sure(want[id]))
		}
	}
	// without the height of the attic the flue counts as going straight up from its lower end, a little beside where it is
	if !slices.Contains(want[created[4]], "planned_crosses_line g-flue-1") || !slices.Contains(got[created[4]], "planned_near_line g-flue-1") {
		t.Errorf("the pipe through the flue meets %q, want %q", got[created[4]], want[created[4]])
	}
	plans, runs := planning.List(b, g, "en"), map[string]planning.Run{}
	for _, l := range plans.Lines {
		runs[l.ID] = l
	}
	if in, up := runs[created[1]], runs[created[3]]; !in.Known || in.Metres <= 0 || up.Known || up.Metres != 0 {
		t.Errorf("in the attic %+v, up to it %+v", in, up)
	}
	missing := planning.Sum{What: runs[created[3]].Kind + ", length not known", Quantity: 1, Unit: "pcs"}
	if !slices.Contains(plans.Material, missing) {
		t.Errorf("the material %+v does not name %+v", plans.Material, missing)
	}
	if list, _ := json.Marshal(planning.List(b, g, "de")); !strings.Contains(string(list), ", Länge nicht bekannt") {
		t.Errorf("%s", list)
	}
	for _, m := range plans.Material {
		if m.Unit == "m" && strings.HasPrefix(m.What, runs[created[1]].Kind) && m.Quantity > runs[created[1]].Metres+runs[created[2]].Metres+0.01 {
			t.Errorf("%+v counts the line of unknown length", m)
		}
	}
	for _, l := range planning.List(b, before, "en").Lines {
		if !l.Known {
			t.Errorf("%+v is known", l)
		}
	}
}

// What the sun does on the roof does not change when the height of the storey below is not known.
func TestSunOverAStoreyWithoutAHeight(t *testing.T) {
	t.Parallel()
	files := house(t)
	b, r := derive(t, files)
	want, err := planning.Sun(t.Context(), b, r.Geometry, "en")
	if err != nil || len(want.Fields) == 0 {
		t.Fatal(err, want)
	}
	const up = `"to": "s-upper"`
	lines := bytes.SplitAfter(files["observations/plan.jsonl"], []byte("\n"))
	files["observations/plan.jsonl"] = bytes.Join(slices.DeleteFunc(lines, func(l []byte) bool { return bytes.Contains(l, []byte(up)) }), nil)
	got := sunOf(t, files)
	if len(got.Fields) != len(want.Fields) || got.Fields[0].ID != want.Fields[0].ID {
		t.Errorf("%+v, want %+v", got.Fields, want.Fields)
	}
}

// Threat: somebody drills by a list that is silent about the part of a line that nobody could compare with anything.
func TestAWayToAStoreyWithoutAHeightIsNamed(t *testing.T) {
	slanted := planning.Line{Type: "elec:cable", From: planning.End{Node: "n-so-kitchen-1"}, To: planning.End{Node: "n-so-attic-2"}}
	level := planning.Line{Type: "elec:cable", From: planning.End{Node: "n-so-kitchen-1"}, To: planning.End{Node: "n-so-parlour-1"}}
	for name, files := range map[string]map[string][]byte{"known": example(t, "terraced-house"), "unknown": withoutAttic(t)} {
		var ids []string
		for _, l := range []planning.Line{slanted, level} {
			var done planning.Done
			files, done = apply(t, files, planning.Request{Line: &l})
			ids = append(ids, done.Created[0])
		}
		b, r := derive(t, files)
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		var got [][]string
		for _, f := range found {
			if f.Rule == "planned_not_checked" {
				got = append(got, f.Objects)
			}
		}
		if want := [][]string{{ids[0], "s-attic"}}; name == "known" && got != nil || name == "unknown" && !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Threat: panels are planned over a window of the roof, because nobody knows where it is and nothing says so.
func TestAWindowWithoutAPlaceInTheRoofIsNamed(t *testing.T) {
	files := example(t, "detached-house")
	b, r := derive(t, files)
	if got := planning.List(b, r.Geometry, "en"); got.Unplaced != nil || len(got.Panels) == 0 {
		t.Errorf("all are placed: %q, %d fields", got.Unplaced, len(got.Panels))
	}
	lines := bytes.SplitAfter(files["observations/plan.jsonl"], []byte("\n"))
	files["observations/plan.jsonl"] = bytes.Join(slices.DeleteFunc(lines, func(l []byte) bool { return bytes.Contains(l, []byte(`"to": "s-upper"`)) }), nil)
	b, r = derive(t, files)
	if got := planning.List(b, r.Geometry, "de").Unplaced; len(got) != 2 || !slices.Contains(got, "Dachfenster Bad") { // the third was measured on the roof
		t.Errorf("%q", got)
	}
}
