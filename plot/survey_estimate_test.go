package plot_test

import (
	"math"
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

// Threat: a point that a guess has put on one of two sides is said to have only one place, because what it was measured from
// comes later in the file.
func TestAGuessedPointWithTwoMeasurementsMayLieElsewhere(t *testing.T) {
	type p2 = geometry.Point2
	at := map[string]p2{"p-f1": {-6000, -9000}, "p-f2": {16000, -9000}, "p-s2": {14500, -6500}}
	_, r := houses.Example(t, "detached-house").Derive()
	for _, p := range r.Geometry.Points {
		if strings.HasPrefix(p.ID, "p-ground-x") {
			at[strings.TrimPrefix(p.ID, "p-ground-x")] = p2{*p.X, *p.Y}
		}
	}
	for name, x := range map[string]struct {
		truth, guess p2
		from         []string
		third, on    string
	}{
		"a guessed corner of the plot": {p2{-6000, 3500}, p2{-6000, -6000}, []string{"1", "p-s2"}, "4", ""},
		"a post in a fence":            {p2{3000, -9000}, p2{-2500, -9000}, []string{"1"}, "2", `, on: ["p-f1", "p-f2"]`},
		"from two points on the plot":  {p2{3000, -14000}, p2{3000, -6000}, []string{"p-f1", "p-f2"}, "1", ""},
	} {
		for _, last := range []bool{false, true} {
			for _, settled := range []bool{false, true} {
				h := houses.Example(t, "detached-house")
				ours, others := `  - {id: "p-q", kind: "site"`+x.on+"}\n", ""
				distance := func(from, to string, truth p2) {
					id := from
					if len(id) == 1 {
						id = "p-ground-x" + id
					}
					h.Add(houses.Row{"kind": "distance", "from": id, "to": to, "value": math.Round(plane.Dist(at[from], truth)), "sigma": 20, "source": "survey"})
				}
				for _, id := range []string{"p-f1", "p-f2", "p-s2"} {
					others += `  - {id: "` + id + "\", kind: \"site\"}\n"
					for _, corner := range []string{"1", "2", "3"} {
						distance(corner, id, at[id])
					}
				}
				if last {
					h.Edit("model/plot.yaml", "elements:\n", others+ours+"elements:\n")
				} else {
					h.Edit("model/plot.yaml", "elements:\n", ours+others+"elements:\n")
				}
				for _, from := range x.from {
					distance(from, "p-q", x.truth)
				}
				distance(x.from[0], "p-q", x.truth) // the same once more settles nothing
				if settled {
					distance(x.third, "p-q", x.truth)
				}
				h.Add(houses.Row{"kind": "offset", "at": "p-q", "chord": []string{"p-ground-x1", "p-ground-x2"}, "along": x.guess[0], "value": x.guess[1], "sigma": 1000, "source": "assumption"})
				b, r := h.Derive()
				for _, p := range plot.Points(b, r) {
					if p.ID == "p-q" && (p.At == nil || (p.Two || p.Perhaps) == settled || p.Two && p.Perhaps) {
						t.Errorf("%s, listed last %v, third distance %v: %+v", name, last, settled, p)
					}
					if p.ID != "p-q" && p.Perhaps {
						t.Errorf("nobody has estimated %s", p.ID)
					}
				}
			}
		}
	}
}
