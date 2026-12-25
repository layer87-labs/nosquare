package plot_test

import (
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/plot"
)

// Threat: a point with estimated coordinates is said to have two places, and one more distance is said to settle it; or an
// estimate counts as a check of what was measured.
func TestAnEstimateIsNoSecondPlace(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/plot.yaml", "elements:\n", `  - {id: "p-far", kind: "site"}
  - {id: "p-after-far", kind: "site"}
  - {id: "p-about", kind: "site"}
  - {id: "p-after-about", kind: "site"}
  - {id: "p-near", kind: "site"}
  - {id: "p-taped", kind: "site"}
  - {id: "p-drawn", kind: "site"}
elements:
`)
	distance := func(from, to string, value float64) houses.Row {
		return houses.Row{"kind": "distance", "from": from, "to": to, "value": value, "sigma": 20}
	}
	h.Add(distance("p-stone-1", "p-far", 12000), distance("p-stone-2", "p-far", 12000),
		houses.Row{"kind": "offset", "at": "p-after-far", "chord": []string{"p-far", "p-stone-1"}, "along": 500, "value": 0, "sigma": 20},
		houses.Row{"kind": "coordinate", "at": "p-about", "value": []float64{20000, 3000}, "sigma": 1000, "source": "assumption"},
		houses.Row{"kind": "offset", "at": "p-after-about", "chord": []string{"p-about", "p-stone-1"}, "along": 500, "value": 0, "sigma": 20},
		houses.Row{"kind": "coordinate", "at": "p-near", "value": []float64{20000, 5000}, "sigma": 50, "source": "assumption"},
		houses.Row{"kind": "offset", "at": "p-taped", "chord": []string{"p-stone-1", "p-stone-2"}, "along": 2000, "value": 500, "sigma": 20},
		houses.Row{"kind": "coordinate", "at": "p-taped", "value": []float64{0, 0}, "sigma": 90000, "source": "assumption"},
		houses.Row{"kind": "coordinate", "at": "p-drawn", "value": []float64{20000, 7000}, "sigma": 1000, "source": "plan"})
	b, r := h.Derive()
	got := map[string]plot.Survey{}
	for _, p := range plot.Points(b, r) {
		got[p.ID] = p
	}
	for id, want := range map[string]struct{ two, estimated, checked bool }{
		"p-far": {two: true}, "p-after-far": {two: true},
		"p-about": {estimated: true}, "p-after-about": {estimated: true}, "p-near": {estimated: true},
		"p-taped": {}, "p-drawn": {},
	} {
		p := got[id]
		if p.At == nil || p.Two != want.two || p.Estimated != want.estimated || p.Checked {
			t.Errorf("%s: %+v", id, p)
		}
	}
	if got["p-drawn"].Determined || !got["p-taped"].Determined {
		t.Errorf("%+v %+v", got["p-drawn"], got["p-taped"])
	}
}

// Threat: somebody guesses where a point is and measures it from two corners. The guess decides on which side of the wall
// it lies, and the program says that there is only one place.
func TestAGuessThatPicksOneOfTwoPlaces(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/plot.yaml", "elements:\n", `  - {id: "p-side", kind: "site"}
  - {id: "p-post", kind: "site"}
  - {id: "p-front", kind: "site"}
  - {id: "p-level", kind: "site"}
  - {id: "p-seen", kind: "site"}
elements:
`)
	_, r := h.Derive()
	at := map[string]geometry.Point2{}
	for _, p := range r.Geometry.Points {
		if p.X != nil && p.Y != nil {
			at[p.ID] = geometry.Point2{*p.X, *p.Y}
		}
	}
	a, b := at["p-ground-x1"], at["p-ground-x2"]
	u := plane.Unit(a, b)
	measure := func(id string, along, side float64, refs ...string) {
		for _, ref := range refs {
			h.Add(houses.Row{"kind": "distance", "from": ref, "to": id, "value": math.Round(plane.Dist(at[ref], a.Add(along, u).Add(side, plane.Left(u)))), "sigma": 20, "source": "survey"})
		}
	}
	guess := func(id string, along, side float64) {
		h.Add(houses.Row{"kind": "offset", "at": id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": along, "value": side, "sigma": 1000, "source": "assumption"})
	}
	measure("p-side", -8000, 1500, "p-ground-x1", "p-ground-x2") // guessed on the wrong side
	guess("p-side", -8500, -1800)
	h.Add(houses.Row{"kind": "offset", "at": "p-post", "chord": []string{"p-side", "p-ground-x1"}, "along": 500, "value": 0, "sigma": 20}) // hangs on it
	measure("p-front", 3000, -4000, "p-ground-x1", "p-ground-x2")                                                                          // the other place is in the house
	guess("p-front", 3000, -3000)
	measure("p-level", -8000, 100, "p-ground-x1", "p-ground-x2") // 20 cm between the two: nobody can measure that
	guess("p-level", -8000, 0)
	measure("p-seen", -8000, 1500, "p-ground-x1", "p-ground-x2") // two distances and no guess
	points := func() map[string]plot.Survey {
		b, r := h.Derive()
		got := map[string]plot.Survey{}
		for _, p := range plot.Points(b, r) {
			got[p.ID] = p
		}
		return got
	}
	got := points()
	for id, two := range map[string]bool{"p-side": true, "p-post": true, "p-seen": true, "p-front": false, "p-level": false} {
		if p := got[id]; p.At == nil || p.Two != two || p.Two && p.Determined || p.Estimated {
			t.Errorf("%s: %+v", id, p)
		}
	}
	right := a.Add(-8000, u).Add(1500, plane.Left(u))
	if p := got["p-side"]; p.Other == nil || plane.Dist(*p.Other, right) > 100 || plane.Dist(*p.At, right) < 2900 {
		t.Errorf("the other place: %+v", p)
	}
	if got["p-seen"].Other != nil || got["p-post"].Other != nil {
		t.Error("no estimate has picked a place here")
	}
	measure("p-side", -8000, 1500, "p-ground-x4")
	if p := points()["p-side"]; p.Two || !p.Determined || plane.Dist(*p.At, right) > 100 {
		t.Errorf("a third distance settles it: %+v", p)
	}
}

// Threat: whether a guess hides a second place depends on the order in which the points are written down.
func TestTheOrderOnThePlotDecidesNothing(t *testing.T) {
	type p2 = geometry.Point2
	corners := map[string]p2{}
	_, r := houses.Example(t, "detached-house").Derive()
	for _, p := range r.Geometry.Points {
		if strings.HasPrefix(p.ID, "p-ground-x") {
			corners[p.ID] = p2{*p.X, *p.Y}
		}
	}
	truth := map[string]p2{
		"p-g1": {-6000, 3500}, "p-g2": {14500, -6500}, "p-g3": {14000, 24000}, // a guessed boundary; g2 measured well, g1 from D and g2
		"p-f1": {-6000, -9000}, "p-f2": {16000, -9000}, // a fence, and a post in it with one distance
		"p-post": {3000, -9000},
		"p-far":  {3000, -14000},                       // from both ends of the fence
		"p-q":    {-8000, 1500}, "p-h": {-6000, 12000}, // two places each, but only one pair of them is as far apart
		"p-front": {3629, -2584},                         // guessed inside the house
		"p-a":     {-9000, -3000}, "p-b": {-12000, 9000}, // two places, and b hangs on a
	}
	var rows []houses.Row
	from := func(id string, refs ...string) {
		for _, ref := range refs {
			at, ok := truth[ref]
			if !ok {
				ref = "p-ground-x" + ref
				at = corners[ref]
			}
			rows = append(rows, houses.Row{"kind": "distance", "from": ref, "to": id, "value": math.Round(plane.Dist(at, truth[id])), "sigma": 20, "source": "survey"})
		}
	}
	guess := func(id string, at p2) {
		rows = append(rows, houses.Row{"kind": "coordinate", "at": id, "value": []float64{at[0], at[1]}, "sigma": 1000, "source": "assumption"})
	}
	offset := func(id string, at p2) {
		rows = append(rows, houses.Row{"kind": "offset", "at": id, "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": at[0], "value": at[1], "sigma": 1000, "source": "assumption"})
	}
	from("p-g2", "1", "2", "3")
	from("p-g1", "1", "p-g2")
	offset("p-g1", p2{-6000, -6000})
	offset("p-g2", p2{14000, -6000})
	offset("p-g3", p2{14000, 24000})
	from("p-f1", "1", "2", "3")
	from("p-f2", "1", "2", "3")
	from("p-post", "1")
	offset("p-post", p2{-2500, -9000})
	from("p-far", "p-f1", "p-f2")
	offset("p-far", p2{3000, -6000})
	from("p-q", "1", "2")
	offset("p-q", p2{-8500, -1800}) // on the wrong side
	from("p-h", "4", "3", "p-q")
	from("p-front", "1", "2")
	guess("p-front", p2{4039, 788})
	from("p-a", "1", "4")
	guess("p-a", p2{-9500, -2500})
	from("p-b", "4", "p-a")
	offset("p-b", p2{-12500, 8500})
	// g3 is all guessed
	want := map[string]struct{ two, determined bool }{
		"p-g1": {two: true}, "p-g2": {determined: true}, "p-g3": {}, "p-f1": {determined: true}, "p-f2": {determined: true}, "p-post": {two: true}, "p-far": {two: true},
		"p-q": {determined: true}, "p-h": {determined: true}, "p-front": {determined: true}, "p-a": {two: true}, "p-b": {two: true},
	}
	ids := slices.Sorted(maps.Keys(truth))
	var first map[string]plot.Survey
	random := rand.New(rand.NewPCG(1, 2))
	for try := range 12 {
		switch try {
		case 0:
		case 1:
			slices.Reverse(ids)
			slices.Reverse(rows)
		default:
			random.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
			random.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
		}
		h := houses.Example(t, "detached-house")
		text := ""
		for _, id := range ids {
			on := ""
			if id == "p-post" {
				on = `, on: ["p-f1", "p-f2"]`
			}
			text += `  - {id: "` + id + `", kind: "site"` + on + "}\n"
		}
		h.Edit("model/plot.yaml", "elements:\n", text+"elements:\n")
		h.Add(rows...)
		b, r := h.Derive()
		got := map[string]plot.Survey{}
		for _, p := range plot.Points(b, r) {
			got[p.ID] = p
		}
		if first == nil {
			first = got
		}
		for _, id := range ids {
			p, w := got[id], want[id]
			if p.At == nil {
				t.Fatalf("%s has no place", id)
			}
			if off := plane.Dist(*p.At, truth[id]); p.Two != w.two || p.Determined != w.determined || w.determined && off > 200 {
				t.Errorf("try %d, %s: two %v, determined %v, %.0f mm off", try, id, p.Two, p.Determined, off)
			}
			if f := first[id]; plane.Dist(*p.At, *f.At) > 1 || p.Estimated != f.Estimated || p.Checked != f.Checked || math.Abs(p.Sigma-f.Sigma) > 1 {
				t.Errorf("try %d, %s: %+v, first %+v", try, id, p, f)
			}
		}
		if t.Failed() {
			return
		}
	}
}
