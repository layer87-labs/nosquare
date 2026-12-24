package solve_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/solve"
)

// room is 4 x 3 m with both diagonals.
func room(change map[string]float64) []solve.Equation {
	var result []solve.Equation
	for _, side := range []struct {
		p, q  string
		value float64
	}{{"a", "b", 4000}, {"b", "c", 3000}, {"c", "d", 4000}, {"a", "d", 3000}, {"a", "c", 5000}, {"b", "d", 5000}} {
		id := side.p + "-" + side.q
		if value, changed := change[id]; changed {
			side.value = value
		}
		if side.value > 0 {
			result = append(result, distance(side.p, side.q, side.value))
		}
	}
	return result
}

func distance(p, q string, value float64) solve.Equation {
	return solve.Equation{
		ID: p + "-" + q, Kind: solve.Distance, Points: []string{p, q}, Value: [2]float64{value}, Sigma: 3, Source: solve.Survey,
	}
}

func onWall(p, a, b string) solve.Equation {
	return solve.Equation{ID: "on:" + p, Kind: solve.Offset, Points: []string{p, a, b}, Sigma: 3, Source: solve.Straight}
}

func drawn(p string, x, y float64) solve.Equation {
	return solve.Equation{
		ID: "plan:" + p, Kind: solve.Coordinate, Points: []string{p}, Value: [2]float64{x, y}, Sigma: 50, Source: solve.Plan,
	}
}

func solved(t *testing.T, points string, equations ...solve.Equation) *solve.Solution {
	t.Helper()
	s, err := solve.Robust{}.Solve(t.Context(), &solve.Problem{
		Points: strings.Split(points, ""), Equations: equations, Origin: "a", XAxis: "b",
		Rings: [][]string{{"a", "b", "c", "d"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func near(t *testing.T, what string, got, want, tolerance float64) {
	t.Helper()
	if !(math.Abs(got-want) <= tolerance) {
		t.Errorf("%s is %.3f, want %.3f", what, got, want)
	}
}

func apart(s *solve.Solution, p, q string) float64 {
	return math.Hypot(s.XY[p][0]-s.XY[q][0], s.XY[p][1]-s.XY[q][1])
}

func TestOneWrongValueInARoomAccusesAllSixEqually(t *testing.T) {
	s := solved(t, "abcd", room(map[string]float64{"b-c": 3060})...)
	if len(s.Conflicts) != 1 || s.Conflicts[0].Strength != solve.Contradiction || len(s.Conflicts[0].Suspects) != 6 {
		t.Fatalf("conflicts %+v", s.Conflicts)
	}
	for _, suspect := range s.Conflicts[0].Suspects {
		if suspect.ID == "b-c" {
			near(t, "b-c", suspect.Residual, 60, 1)
		}
	}
}

// Six values with one check share it: a side that is x off stands out by about x / (3 * 3 mm).
func TestStrengthFollowsTheSizeOfTheDisagreement(t *testing.T) {
	for off, want := range map[float64]string{5: "", 32: solve.Recheck, 60: solve.Contradiction} {
		got := ""
		for _, c := range solved(t, "abcd", room(map[string]float64{"b-c": 3000 + off})...).Conflicts {
			got += c.Strength
		}
		if got != want {
			t.Errorf("%v mm off: %q, want %q", off, got, want)
		}
	}
}

func TestASecondCheckNamesTheWrongValue(t *testing.T) {
	equations := append(room(nil), distance("a", "m", 1500), distance("m", "b", 2500), distance("m", "c", 3950),
		distance("m", "d", 3354.1), onWall("m", "a", "b"))
	s := solved(t, "abcdm", equations...)
	if len(s.Conflicts) != 1 || ids(s.Conflicts[0].Suspects) != "m-c" {
		t.Fatalf("conflicts %+v", s.Conflicts)
	}
	near(t, "x of m", s.XY["m"][0], 1500, 2) // the wrong value no longer bends the room
	near(t, "y of m", s.XY["m"][1], 0, 2)
}

func TestPlanValuesGiveWayAndAccuseNobody(t *testing.T) {
	s := solved(t, "abcd", append(room(nil), drawn("a", 0, 0), drawn("b", 4300, 0), drawn("c", 4300, 3000), drawn("d", 0, 3000))...)
	if len(s.Conflicts) != 0 {
		t.Errorf("conflicts %+v", s.Conflicts)
	}
	near(t, "x of c", s.XY["c"][0], 4000, 1)
	near(t, "y of c", s.XY["c"][1], 3000, 1)
}

// Two corners of the same crossing do not confirm each other: the drawing has both in the same wrong place.
func TestADrawnCrossingIsAsUncertainAsOneDrawnPoint(t *testing.T) {
	s := solved(t, "abc", drawn("a", 0, 0), drawn("b", 5000, 0), drawn("c", 5100, 0), distance("b", "c", 100),
		solve.Equation{ID: "loose", Kind: solve.Distance, Points: []string{"a", "b"}, Value: [2]float64{5000}, Sigma: 1e5, Source: solve.Survey})
	// a: 50, the crossing: 50 * sqrt((1 + exp(-0.01)) / 2) instead of 50 / sqrt(2)
	if sigma, _ := s.Spread([]string{"a", "b"}); math.Abs(sigma-70.6) > 0.2 {
		t.Errorf("a to b is known to %.1f mm, want 70.6", sigma)
	}
}

func TestALengthMeasuredToTheFurnitureIsTheLeastAWallHas(t *testing.T) {
	for bound, want := range map[float64]float64{3800: 3800, 3000: 3500} {
		equations := append(room(map[string]float64{"c-d": 0, "a-c": 0, "b-d": 0}),
			solve.Equation{ID: "bound", Kind: solve.AtLeast, Points: []string{"c", "d"}, Value: [2]float64{bound}, Sigma: 1, Source: solve.Survey},
			solve.Equation{ID: "plan", Kind: solve.Distance, Points: []string{"c", "d"}, Value: [2]float64{3500}, Sigma: 50, Source: solve.Plan})
		s := solved(t, "abcd", equations...)
		near(t, fmt.Sprintf("c-d with at least %v", bound), apart(s, "c", "d"), want, 1)
		if len(s.Conflicts) != 0 {
			t.Errorf("conflicts %+v", s.Conflicts)
		}
	}
}

func TestNextMeasurementIsTheMissingDiagonalNotARepeatedSide(t *testing.T) {
	equations := room(map[string]float64{"a-c": 0, "b-d": 0})
	for _, corner := range []string{"adb", "bac", "cbd", "dca"} {
		p, q, r := corner[:1], corner[1:2], corner[2:]
		equations = append(equations, solve.Equation{
			ID: "default:" + p, Kind: solve.Parallel, Points: []string{p, q, p, r}, Value: [2]float64{90}, Sigma: 2, Source: solve.Default,
		})
	}
	s := solved(t, "abcd", equations...)
	if !s.Determined["a"] || !s.Determined["b"] || s.Determined["c"] || s.Determined["d"] {
		t.Errorf("determined %v", s.Determined)
	}
	sigma, placed := s.Spread([]string{"a", "b", "c", "d"})
	near(t, "spread", sigma, 42, 2) // 2 degrees at four corners of a 4 x 3 m room
	if grade := solve.Grade(sigma, placed, solve.DrawingRoom); grade != solve.View {
		t.Errorf("grade %s", grade)
	}
	next := s.RankNext(room(nil), 2, nil)
	if len(next) != 2 || next[0].ID != "a-c" && next[0].ID != "b-d" {
		t.Fatalf("next %v", next)
	}
	if next[0].Gain < 5*next[1].Gain { // the second diagonal checks, it no longer shapes
		t.Errorf("next %v", next)
	}
}

// Rooms A and B side by side, the plan 300 mm off, one edge of the door known on each side of the wall.
func TestHalfMeasuredDoorStartsOppositeItsOtherEdge(t *testing.T) {
	p := &solve.Problem{
		Points: strings.Fields("a1 a2 a3 a4 b1 b2 b3 b4 p q r s"), Origin: "a1", XAxis: "a2",
		Rings: [][]string{{"a1", "a2", "a3", "a4"}, {"b1", "b2", "b3", "b4"}},
		Sides: [][]string{{"a2", "p", "q", "a3"}, {"b4", "s", "r", "b1"}},
		Doors: [][4]string{{"p", "q", "r", "s"}},
		Equations: []solve.Equation{
			drawn("a1", 300, 0), drawn("a2", 4300, 0), drawn("a3", 4300, 3000), drawn("a4", 300, 3000),
			drawn("b1", 4450, 0), drawn("b2", 8450, 0), drawn("b3", 8450, 3000), drawn("b4", 4450, 3000),
			onWall("p", "a2", "a3"), onWall("q", "a2", "a3"), onWall("r", "b4", "b1"), onWall("s", "b4", "b1"),
			distance("a2", "p", 500), distance("b1", "r", 500), distance("p", "s", 863.1), distance("q", "r", 863.1),
			distance("p", "r", 150),
		},
	}
	s, err := solve.Robust{}.Solve(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "width", apart(s, "p", "q"), 850, 5)
	near(t, "thickness", apart(s, "q", "s"), 150, 5)
	if len(s.Conflicts) != 0 {
		t.Errorf("conflicts %+v", s.Conflicts)
	}
}

func TestTwoPartsWithoutAConnectionLearnFromTheValueThatJoinsThem(t *testing.T) {
	// c-d and a-b are two loose rods; after b-c the next value at the same place brings little
	s, err := solve.Robust{}.Solve(t.Context(), &solve.Problem{
		Points: []string{"a", "b", "c", "d"}, Origin: "a", XAxis: "b",
		Equations: []solve.Equation{distance("a", "b", 4000), distance("c", "d", 4000), survey("c", 4000, 3000), survey("d", 0, 3000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	first := distance("b", "c", 0)
	again := first
	again.ID = "again"
	next := s.RankNext([]solve.Equation{first, again}, 2, nil)
	if len(next) != 2 || next[1].Gain > 0.6*next[0].Gain {
		t.Errorf("next %v", next)
	}
}

func survey(p string, x, y float64) solve.Equation {
	e := drawn(p, x, y)
	e.ID, e.Source = "survey:"+p, solve.Survey
	return e
}

func TestDegenerateProblemsNeverPanic(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	with := func(change func(*solve.Problem)) *solve.Problem {
		p := &solve.Problem{
			Points: []string{"a", "b", "c", "d"}, Equations: room(nil), Origin: "a", XAxis: "b", Rings: [][]string{{"a", "b", "c", "d"}},
		}
		change(p)
		return p
	}
	only := func(equations ...solve.Equation) *solve.Problem {
		return with(func(p *solve.Problem) { p.Equations = equations })
	}
	for name, test := range map[string]struct {
		problem *solve.Problem
		fails   bool
		placed  int
	}{
		"empty":                  {&solve.Problem{}, false, 0},
		"no equations":           {only(), false, 1},
		"one distance":           {only(distance("a", "b", 4000)), false, 2},
		"one distance elsewhere": {only(distance("c", "d", 4000)), false, 1},
		"zero lengths":           {only(room(map[string]float64{"a-b": 0.001, "b-c": 0.001, "c-d": 0.001, "a-d": 0.001})...), false, 4},
		"negative length":        {only(distance("a", "b", -5), distance("b", "c", 10)), false, 3},
		"contradictory":          {only(distance("a", "b", 1), distance("a", "b", 9000), distance("a", "b", 4000)), false, 2},
		"impossible triangle":    {only(distance("a", "b", 1000), distance("b", "c", 1000), distance("a", "c", 9000)), false, 3},
		"point to itself":        {only(append(room(nil), distance("a", "a", 500))...), false, 4},
		"unknown point":          {only(append(room(nil), distance("a", "zz", 500))...), false, 4},
		"NaN":                    {only(append(room(nil), distance("a", "c", nan))...), true, 0},
		"infinite":               {only(append(room(nil), distance("a", "c", inf))...), true, 0},
		"huge":                   {only(append(room(nil), distance("a", "c", 1e300))...), true, 0},
		"sigma zero":             {with(func(p *solve.Problem) { p.Equations[0].Sigma = 0 }), true, 0},
		"sigma NaN":              {with(func(p *solve.Problem) { p.Equations[0].Sigma = nan }), true, 0},
		"too few points":         {with(func(p *solve.Problem) { p.Equations[0].Points = []string{"a"} }), true, 0},
		"unknown kind":           {with(func(p *solve.Problem) { p.Equations[0].Kind = "guess" }), true, 0},
		"origin is the axis":     {with(func(p *solve.Problem) { p.XAxis = "a" }), false, 1},
		"datum not in the model": {with(func(p *solve.Problem) { p.Origin, p.XAxis = "x", "y" }), false, 0},
		"ring of two":            {with(func(p *solve.Problem) { p.Rings = [][]string{{"a", "b"}, {}, {"a"}} }), false, 4},
		"sides without a line":   {with(func(p *solve.Problem) { p.Sides = [][]string{{}, {"a"}, {"a", "a"}, {"a", "c", "a"}} }), false, 4},
		"door on nothing":        {with(func(p *solve.Problem) { p.Doors = [][4]string{{"a", "a", "a", "a"}, {"a", "b", "x", "y"}} }), false, 4},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := solve.Robust{}.Solve(t.Context(), test.problem)
			if test.fails {
				if err == nil {
					t.Errorf("no error, %v", s.XY)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(s.XY) != test.placed {
				t.Errorf("%d points placed, want %d: %v", len(s.XY), test.placed, s.XY)
			}
			for p, xy := range s.XY {
				if math.IsNaN(xy[0]+xy[1]+s.Sigma(p)) || math.IsInf(xy[0]+xy[1], 0) {
					t.Errorf("%s at %v, sigma %v", p, xy, s.Sigma(p))
				}
			}
			s.RankNext(append(room(nil), distance("a", "a", 1), distance("a", "zz", 1), solve.Equation{}), 9, map[string]string{"a": "o"})
		})
	}
}

func TestSameResultEveryTime(t *testing.T) {
	first := solved(t, "abcd", room(map[string]float64{"b-c": 3060})...)
	for range 5 {
		again := solved(t, "abcd", room(map[string]float64{"b-c": 3060})...)
		if ids(again.Conflicts[0].Suspects) != ids(first.Conflicts[0].Suspects) || again.XY["c"] != first.XY["c"] {
			t.Fatalf("%v, then %v", first, again)
		}
	}
}

func TestSolveStopsWithTheContextAndAtTheLimit(t *testing.T) {
	problem := &solve.Problem{Points: []string{"a", "b", "c", "d"}, Equations: room(nil), Origin: "a", XAxis: "b"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (solve.Robust{}).Solve(ctx, problem); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if _, err := (solve.Robust{MaxPoints: 3}).Solve(t.Context(), problem); !errors.Is(err, &fault.Error{Code: fault.Limit}) {
		t.Errorf("got %v", err)
	}
}

// A public server relies on this: whatever part of the calculation runs, it ends soon after the deadline.
func TestALargePlanStopsWithTheContext(t *testing.T) {
	problem := &solve.Problem{Origin: "p-0-0", XAxis: "p-1-0"}
	const side = 24
	for i := range side {
		for j := range side {
			p := fmt.Sprintf("p-%d-%d", i, j)
			problem.Points = append(problem.Points, p)
			problem.Equations = append(problem.Equations, drawn(p, float64(i)*1000, float64(j)*1000))
			if i > 0 {
				problem.Equations = append(problem.Equations, distance(fmt.Sprintf("p-%d-%d", i-1, j), p, 1000))
			}
			if j > 0 {
				problem.Equations = append(problem.Equations, distance(fmt.Sprintf("p-%d-%d", i, j-1), p, 1000))
			}
		}
	}
	for limit := 25 * time.Millisecond; ; limit *= 3 {
		ctx, cancel := context.WithTimeout(t.Context(), limit)
		start := time.Now()
		_, err := (solve.Robust{}).Solve(ctx, problem)
		spent := time.Since(start)
		cancel()
		if err == nil {
			return
		}
		t.Logf("limit %v, stopped after %v", limit, spent)
		if !errors.Is(err, context.DeadlineExceeded) || spent > limit+2*time.Second {
			t.Fatalf("limit %v: %v after %v", limit, err, spent)
		}
	}
}

// FuzzSolve builds problems from bytes: whatever they say, there is a finite solution or an error.
func FuzzSolve(f *testing.F) {
	f.Add([]byte{0, 0, 1, 2, 3, 40, 3, 0, 1, 2, 3, 30, 3, 1, 0, 2, 1, 50, 3})
	kinds := []solve.Kind{solve.Distance, solve.Offset, solve.Along, solve.Coordinate, solve.Same, solve.Angle, solve.Parallel, solve.Equal, solve.AtLeast}
	sources := []solve.Source{solve.Survey, solve.Plan, solve.Assumed, solve.Straight, solve.Default}
	count := []int{2, 3, 3, 1, 2, 3, 4, 4, 2}
	f.Fuzz(func(t *testing.T, data []byte) {
		p := &solve.Problem{
			Points: strings.Split("abcdefgh", ""), Origin: "a", XAxis: "b", Rings: [][]string{{"a", "b", "c", "d"}},
			Sides: [][]string{{"b", "e", "f", "c"}}, Doors: [][4]string{{"e", "f", "g", "h"}},
		}
		for i := 0; len(data) >= 8 && i < 40; i++ {
			e := solve.Equation{ID: fmt.Sprint(i), Kind: kinds[data[0]%9], Source: sources[data[1]%5], Sigma: 0.5 + float64(data[7])}
			for _, point := range data[2 : 2+count[data[0]%9]] {
				e.Points = append(e.Points, p.Points[point%8])
			}
			e.Value = [2]float64{float64(data[6]) * 40, float64(data[5]) * 40}
			p.Equations = append(p.Equations, e)
			data = data[8:]
		}
		s, err := solve.Robust{}.Solve(t.Context(), p)
		if err != nil {
			return
		}
		for point, xy := range s.XY {
			if math.IsNaN(xy[0] + xy[1] + s.Sigma(point)) {
				t.Errorf("%s at %v, sigma %v", point, xy, s.Sigma(point))
			}
		}
		s.RankNext(p.Equations, 5, map[string]string{"e": "o", "f": "o"})
	})
}

func TestSidesAndOneDiagonal(t *testing.T) {
	s := solved(t, "abcd", room(map[string]float64{"b-d": 0})...)
	for p, want := range map[string][2]float64{"a": {0, 0}, "b": {4000, 0}, "c": {4000, 3000}, "d": {0, 3000}} {
		if got := s.XY[p]; math.Hypot(got[0]-want[0], got[1]-want[1]) > 0.01 || !s.Determined[p] {
			t.Errorf("%s: %v %v, want %v", p, got, s.Determined[p], want)
		}
	}
	for _, r := range s.Residuals {
		if r.Standardized != nil {
			t.Errorf("%s has nothing to be checked against: %v", r.ID, *r.Standardized)
		}
	}
}

func TestWithoutADiagonalNothingHoldsTheAngles(t *testing.T) {
	s := solved(t, "abcd", room(map[string]float64{"a-c": 0, "b-d": 0})...)
	if s.Determined["c"] || s.Determined["d"] {
		t.Errorf("%v", s.Determined)
	}
}
