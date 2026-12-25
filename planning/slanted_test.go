package planning_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/planning"
)

// Threat: somebody drills into a line that is there, because it leads up at a slant to a storey whose height nobody knows
// and was compared with nothing.
func TestALineThereOnItsWayToAStoreyWithoutAHeightIsNamed(t *testing.T) {
	neither := withoutAttic(t)
	for name, data := range neither {
		if strings.HasPrefix(name, "observations/") {
			neither[name] = bytes.Join(slices.DeleteFunc(bytes.SplitAfter(data, []byte("\n")), func(l []byte) bool { return bytes.Contains(l, []byte(`"to": "s-upper"`)) }), nil)
		}
	}
	for _, c := range []struct {
		name, from string // the device on the lower floor
		files      map[string][]byte
		want       []string
	}{
		{"all known", "n-so-kitchen-1", example(t, "terraced-house"), nil},
		{"attic unknown", "n-so-kitchen-1", withoutAttic(t), []string{"s-attic 200", "s-ground 2100", "s-upper 1000"}},
		{"attic unknown, from the upper floor", "n-so-upper-4", withoutAttic(t), []string{"s-attic 200", "s-upper 1000"}},
		{"both unknown, from the upper floor", "n-so-upper-4", neither, []string{"s-attic 200", "s-upper 1000"}},
	} {
		up := planning.Line{Type: "elec:cable", From: planning.End{Node: c.from}, To: planning.End{Node: "n-so-attic-2"}}
		files, done := apply(t, c.files, planning.Request{Line: &up})
		there := done.Created[0]
		files, _ = apply(t, files, planning.Request{Built: done.Created})
		_, r := derive(t, files)
		var from, to geometry.Point3
		for _, s := range r.Geometry.Systems {
			for _, x := range s.Segments {
				if x.ID == there {
					from, to = x.Polyline[0], x.Polyline[len(x.Polyline)-1]
				}
			}
		}
		length, along := plane.Dist(from.Plan(), to.Plan()), plane.Unit(from.Plan(), to.Plan())
		if length < 3000 {
			t.Fatalf("%s: not at a slant: %v %v", c.name, from, to)
		}
		// short pipes across the way of that line as seen from above, and one of each beside it
		names := map[string]string{}
		for _, x := range []struct {
			storey string
			height float64
		}{{"s-ground", 300}, {"s-ground", 2100}, {"s-upper", 1000}, {"s-attic", 200}} {
			for _, beside := range []float64{0, 400} {
				at := func(side float64) planning.End {
					p := from.Plan().Add(length/2, along).Add(side+beside, plane.Left(along))
					return planning.End{Place: planning.Place{Storey: x.storey, X: ptr(p[0]), Y: ptr(p[1]), Height: ptr(x.height)}}
				}
				files, done = apply(t, files, planning.Request{Line: &planning.Line{Type: "plumb:pipe", From: at(-150), To: at(150)}})
				names[done.Created[0]] = fmt.Sprintf("%s %.0f", x.storey, x.height)
				if beside > 0 {
					names[done.Created[0]] += " beside"
				}
			}
		}
		b, r := derive(t, files)
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range found {
			if f.Rule == "planned_may_meet" && f.Objects[1] == there && names[f.Objects[0]] != "" { // the example has planned pipes of its own
				got = append(got, names[f.Objects[0]])
			}
		}
		if slices.Sort(got); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
