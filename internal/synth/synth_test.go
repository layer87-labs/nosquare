package synth

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

func run(t *testing.T, profile, condition string, seed uint64, mistakes int) *Result {
	t.Helper()
	r, err := Run(t.Context(), profile, condition, seed, mistakes)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Without noise the solver has to find the house itself: this checks the generator, the survey and the solver.
func TestExactMeasurementsGiveTheTrueHouse(t *testing.T) {
	for seed := range uint64(5) {
		h := NewHouse(seed, 0, false)
		b, err := h.Building(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		problem, _ := geometry.PlanProblem(observed(b, h.take(Profiles["full"])))
		// the usual thickness of a wall without an opening is a guess and wrong here
		problem.Equations = slices.DeleteFunc(problem.Equations, func(e solve.Equation) bool { return e.Source == solve.Default })
		s, err := solve.Robust{}.Solve(t.Context(), problem)
		if err != nil {
			t.Fatal(err)
		}
		if worst := slices.Max(quality(s, h, h.corners(), solve.DrawingStorey).Errors); worst > 0.5 {
			t.Errorf("seed %d: a corner is %.2f mm off", seed, worst)
		}
	}
}

func TestEveryHouseHasAnLShapedRoomAWedgeAndCrookedAngles(t *testing.T) {
	for seed := range uint64(20) {
		h := NewHouse(seed, usualBulge, false)
		corners := 0
		for _, r := range h.rooms {
			corners += len(r.ring)
		}
		if len(h.rooms) != 6 || corners != 26 || len(h.openings) < 9 {
			t.Errorf("seed %d: %d rooms, %d corners, %d openings", seed, len(h.rooms), corners, len(h.openings))
		}
		wedges, crooked := 0, 0.0
		for _, w := range h.walls {
			if len(w.sides) == 2 {
				a, b := w.sides[0], w.sides[1]
				if math.Abs(h.offset(a.start, b.start, b.end))-math.Abs(h.offset(a.end, b.start, b.end)) > 60 ||
					math.Abs(h.offset(a.end, b.start, b.end))-math.Abs(h.offset(a.start, b.start, b.end)) > 60 {
					wedges++
				}
			}
		}
		for _, r := range h.rooms {
			a, b, c := h.truth[r.ring[0]], h.truth[r.ring[1]], h.truth[r.ring[2]]
			u, v := a.Sub(b), c.Sub(b)
			crooked = max(crooked, math.Abs(90-math.Atan2(math.Abs(u.Cross(v)), u.Dot(v))*180/math.Pi))
		}
		if wedges == 0 || crooked < 0.5 {
			t.Errorf("seed %d: %d wedges, angles up to %.1f degrees off", seed, wedges, crooked)
		}
	}
}

func TestRealScatterIsEstimated(t *testing.T) {
	for _, c := range []struct{ scatter, low, high float64 }{{1, 1, 1.15}, {2, 1.4, 2.3}} {
		h := NewHouse(1, usualBulge, false)
		b, err := h.Building(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := solved(t.Context(), observed(b, noisy(h.take(Profiles["full"]), newSource(1, 2), c.scatter)))
		if err != nil {
			t.Fatal(err)
		}
		if s.Scatter < c.low || s.Scatter > c.high {
			t.Errorf("scatter %.2f was found as %.2f", c.scatter, s.Scatter)
		}
	}
}

func TestProfilesKeepTheirPromise(t *testing.T) {
	for seed := range uint64(3) {
		if s := run(t, "minimal+placed", "lived-in", seed, 0).Storey; s.Grade != solve.View || s.Worst > 300 {
			t.Errorf("seed %d, minimal+placed: %s, %.0f mm", seed, s.Grade, s.Worst)
		}
		for _, room := range run(t, "normal", "empty", seed, 0).Rooms {
			if room.Grade != solve.Drawing || room.Worst > 24 {
				t.Errorf("seed %d, normal: %s, %.0f mm", seed, room.Grade, room.Worst)
			}
		}
	}
}

func TestWrongValuesAreNamedAndRightOnesAreNot(t *testing.T) {
	named, count := 0, 0
	for seed := range uint64(4) {
		r := run(t, "full", "empty", seed, 5)
		if slices.Contains(r.Alarms, solve.Contradiction) {
			t.Errorf("seed %d: a contradiction without a wrong value", seed)
		}
		for _, m := range r.Mistakes {
			count++
			if m.Named {
				named++
			}
		}
	}
	if count != 20 || named < 18 {
		t.Errorf("%d of %d wrong values were named, want at least 18 of 20", named, count)
	}
}

func TestOutsideWallWithoutAWindowGetsAUsualThickness(t *testing.T) {
	h := NewHouse(1, usualBulge, false)
	b, err := h.Building(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	values := slices.DeleteFunc(h.take(Profiles["normal"]), func(v value) bool {
		return v.Kind == observation.Thickness && strings.Contains(v.At, "win")
	})
	s, err := solved(t.Context(), observed(b, values))
	if err != nil {
		t.Fatal(err)
	}
	found := &House{truth: map[string]point{}}
	for p, xy := range s.XY {
		found.truth[p] = xy
	}
	for _, p := range []string{"p-a1", "p-b1", "p-b2", "p-c2"} {
		if d := found.offset(p, "p-x1", "p-x2"); math.Abs(d-300) > 40 {
			t.Errorf("%s is %.0f mm inside the outside wall, want about 300", p, d)
		}
	}
}

// First what gives the rooms and the house their shape, then the doors: every value of a door alone says little.
func TestValuesOfADoorAreNamedAsAPackageAfterTheDiagonals(t *testing.T) {
	h := NewHouse(10001, usualBulge, false)
	b, err := h.Building(t.Context(), NewHouse(10001, 0, true))
	if err != nil {
		t.Fatal(err)
	}
	var done []value
	var left []*observation.Observation
	group := map[string]string{}
	for _, v := range h.take(Profiles["full"]) {
		if v.group == "side" {
			done = append(done, v)
		} else {
			left, group[v.ID] = append(left, &v.Observation), v.group
		}
	}
	now := observed(b, done)
	s, err := solved(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for i, a := range s.RankNext(geometry.Planned(now, left), 40, geometry.OpeningOf(b)) {
		if i == 10 {
			if count["diagonal"] != 6 || count["outside"] != 4 {
				t.Errorf("the first ten are %v, want one diagonal per room and the four outside walls", count)
			}
			clear(count)
		}
		count[group[a.ID]]++
	}
	if n := count["thickness"] + count["chain"] + count["crosswise"]; n < 20 || count["thickness"] == 0 || count["chain"] == 0 {
		t.Errorf("then %v, want mostly the place and the thickness at doors", count)
	}
}

func TestAWrongPointIsTheNeighbourOnTheSameWall(t *testing.T) {
	h := &House{
		rooms: []*room{{id: "a", ring: []string{"a1", "a2", "a3", "a4"}, onSide: map[string][]string{"a1": {"d"}}}},
		truth: map[string]point{"a1": {0, 0}, "d": {900, 0}, "a2": {4000, 0}, "a3": {4000, 3000}, "a4": {0, 3000}},
	}
	v := value{observation.Observation{
		Kind: observation.Distance, From: "p-a1", To: "p-a3", Value: observation.Value{5002},
	}, "diagonal"}
	// a1 held at a4 or d, a3 at a2 or a4; the reading was 2 mm too long
	if got := h.wrongPoints(v); !slices.Equal(got, []float64{4002, 4316, 4002, 3002}) {
		t.Errorf("%v", got)
	}
}

func TestSummaryCountsLiteralHouses(t *testing.T) {
	good := Quality{Errors: []float64{3, 4}, Sigma: 5, Worst: 9, Grade: solve.Drawing}
	bad := Quality{Errors: []float64{0, 5}, Sigma: 10, Worst: 25, Grade: solve.Drawing}
	s := Summarise([]*Result{{
		Measurements: 200, Rooms: []Quality{good, bad}, Storey: good, Alarms: []string{solve.Recheck},
		Mistakes: []Mistake{{Noticed: true, Named: true, Among: 3, Top3: true}, {Noticed: true}},
	}})
	if s.Room.RMS != 3.5 || s.Room.Drawing != 100 || s.FalseRechecks != 0.5 || s.FalseAlarms != 0 {
		t.Errorf("%+v", s)
	}
	if *s.Within2Sigma != 66.7 || *s.DrawingWasTrue != 66.7 || s.ViewWasTrue != nil {
		t.Errorf("within 2 sigma %v, drawing %v, view %v", *s.Within2Sigma, *s.DrawingWasTrue, s.ViewWasTrue)
	}
	if m := s.Mistakes; m.Count != 2 || *m.Named != 50 || *m.Noticed != 100 || m.Among != 3 {
		t.Errorf("%+v", *m)
	}
}

// The datum is an outside corner, of which only the plan tells the place. Measuring the outer walls as well must not make
// rooms unknown that are known without that.
func TestOuterWallsMeasuredAsWellLeaveTheRoomsKnown(t *testing.T) {
	known, all := 0, 0
	for seed := uint64(1); seed <= 12; seed++ {
		h := NewHouse(seed, 0, false)
		b, err := h.Building(t.Context(), NewHouse(seed, 0, true))
		if err != nil {
			t.Fatal(err)
		}
		b.Info.Datum.Point, b.Info.Datum.XAxisTo = "p-"+h.outline[0], "p-"+h.outline[1]
		for _, o := range b.Observations {
			if o.Kind == observation.Coordinate {
				o.Sigma = 200
			}
		}
		rooms := func(p Profile) map[string]bool {
			r, err := geometry.Derive(t.Context(), observed(b, h.take(p)), geometry.Options{})
			if err != nil {
				t.Fatal(err)
			}
			houses.Sound(t, r)
			result := map[string]bool{}
			for _, x := range r.Geometry.Rooms {
				result[x.ID] = x.Area.Determined
			}
			return result
		}
		inside, more := rooms(Profile{Placed: "all", Diagonals: "all"}), rooms(Profile{Placed: "all", Diagonals: "all", Outside: true})
		for id, before := range inside {
			all++
			if more[id] {
				known++
			} else if before {
				t.Errorf("house %d: %s is known only as long as the outer walls are not measured", seed, id)
			}
		}
	}
	if known < 61 { // as many as 0.14 knew
		t.Errorf("%d of %d rooms known", known, all)
	}
}
