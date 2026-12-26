package solve_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

// about is a rough place of a point: 1 sigma in both directions.
func about(p string, x, y, sigma float64, source solve.Source) solve.Equation {
	return solve.Equation{
		ID: "about:" + p, Kind: solve.Coordinate, Points: []string{p}, Value: [2]float64{x, y}, Sigma: sigma, Source: source,
	}
}

// corners are rough places for the corners of room(), in a frame that is turned by some degrees and lies elsewhere.
func corners(sigma, degrees float64, source solve.Source) []solve.Equation {
	sin, cos := math.Sincos(degrees * math.Pi / 180)
	var result []solve.Equation
	for _, c := range []struct {
		p    string
		x, y float64
	}{{"a", 0, 0}, {"b", 4000, 0}, {"c", 4000, 3000}, {"d", 0, 3000}} {
		result = append(result, about(c.p, 20000+cos*c.x-sin*c.y, -9000+sin*c.x+cos*c.y, sigma, source))
	}
	return result
}

func determined(s *solve.Solution, points string) string {
	known := ""
	for _, p := range strings.Split(points, "") {
		if s.Determined[p] {
			known += p
		}
	}
	return known
}

func TestRoughCoordinatesDoNotMakeAMeasuredRoomUnknown(t *testing.T) {
	for _, source := range []solve.Source{solve.Assumed, solve.Plan} {
		for _, sigma := range []float64{0, 100, 200, 300, 2000} {
			for _, degrees := range []float64{0, 37, 90, 200} {
				t.Run(fmt.Sprint(source, sigma, "turned", degrees), func(t *testing.T) {
					equations := room(nil)
					if sigma > 0 {
						equations = append(equations, corners(sigma, degrees, source)...)
					}
					s := solved(t, "abcd", equations...)
					if got := determined(s, "abcd"); got != "abcd" {
						t.Errorf("determined: %q", got)
					}
					near(t, "x of c", s.XY["c"][0], 4000, 1)
					near(t, "y of c", s.XY["c"][1], 3000, 1)
					if sigma := s.Sigma("c"); sigma > 5 {
						t.Errorf("c is known to %.1f mm", sigma)
					}
				})
			}
		}
	}
}

// What nobody measured stays unknown beside a room that is measured well.
func TestARoughCoordinateAloneDeterminesNothing(t *testing.T) {
	for _, source := range []solve.Source{solve.Assumed, solve.Plan} {
		base := func(change map[string]float64) []solve.Equation {
			return append(room(change), corners(300, 0, source)...)
		}
		e, f := about("e", 24000, -4000, 300, source), about("f", 27000, -4000, 300, source)
		usual := distance("c", "e", 2000)
		usual.Source = solve.Default
		for name, test := range map[string]struct {
			points    string
			equations []solve.Equation
			want      string
		}{
			"a point nothing ties to the room":     {"abcde", append(base(nil), e), "abcd"},
			"tied by what is usual only":           {"abcde", append(base(nil), e, usual), "abcd"},
			"one distance leaves it free to turn":  {"abcde", append(base(nil), e, distance("c", "e", 2000)), "abcd"},
			"two distances hold it":                {"abcde", append(base(nil), e, distance("c", "e", 2000), distance("d", "e", math.Hypot(4000, 2000))), "abcde"},
			"a length elsewhere has no place":      {"abcdef", append(base(nil), e, f, distance("e", "f", 3000)), "abcd"},
			"no diagonal":                          {"abcd", base(map[string]float64{"a-c": 0, "b-d": 0}), "ab"},
			"the room does not hang on the x axis": {"abcd", base(map[string]float64{"a-b": 0, "b-c": 0, "b-d": 0}), "a"},
			"nothing measured, only what is usual": {"abcd", append(corners(300, 0, source), usualSides()...), ""},
		} {
			t.Run(string(source)+" "+name, func(t *testing.T) {
				s := solved(t, test.points, test.equations...)
				if got := determined(s, test.points); got != test.want {
					t.Errorf("determined %q, want %q", got, test.want)
				}
			})
		}
	}
}

// Nothing measured ties e to the room. What the plan says about its place counts as it always did, but when the plan puts
// the room only roughly somewhere, nobody knows how far e is from it.
func TestAPartBesideTheRoomIsNotKnownTogetherWithIt(t *testing.T) {
	for _, test := range []struct {
		name        string
		room, point float64
		source      solve.Source
		want        string
		together    bool
	}{
		{"both read well", 50, 50, solve.Plan, "abcde", true},
		{"both told well", 50, 50, solve.Assumed, "abcde", true},
		{"the room is only roughly there", 300, 50, solve.Plan, "abcde", false},
		{"the same, told", 300, 50, solve.Assumed, "abcde", false},
		{"the point is only roughly there", 50, 300, solve.Plan, "abcd", false},
		{"measured on site, so in the frame of the datum", 300, 10, solve.Survey, "abcde", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := test.source
			if source == solve.Survey {
				source = solve.Plan
			}
			equations := append(room(nil), corners(test.room, 0, source)...)
			s := solved(t, "abcde", append(equations, about("e", 24360, -5640, test.point, test.source))...)
			if got := determined(s, "abcde"); got != test.want {
				t.Errorf("determined %q, want %q", got, test.want)
			}
			inPlan, atDatum := s.Known("c")
			ePlan, eDatum := s.Known("e")
			if got := inPlan && ePlan || atDatum && eDatum; got != test.together {
				t.Errorf("c and e known together: %v, want %v", got, test.together)
			}
		})
	}
}

func usualSides() []solve.Equation {
	result := room(nil)
	for i := range result {
		result[i].Source = solve.Default
	}
	return result
}

// ladder is a row of measured squares of 1 m, the last one at a distance of n metres from the datum.
func ladder(n int, sigma float64, source solve.Source) *solve.Problem {
	p := &solve.Problem{Origin: "l0", XAxis: "r0"}
	for i := range n + 1 {
		l, r := fmt.Sprint("l", i), fmt.Sprint("r", i)
		p.Points = append(p.Points, l, r)
		p.Equations = append(p.Equations, distance(l, r, 1000))
		if i > 0 {
			under, beside := fmt.Sprint("l", i-1), fmt.Sprint("r", i-1)
			p.Equations = append(p.Equations, distance(under, l, 1000), distance(beside, r, 1000),
				distance(under, r, 1000*math.Sqrt2), distance(beside, l, 1000*math.Sqrt2))
		}
		p.Equations = append(p.Equations, about(l, 0, float64(i)*1000, sigma, source), about(r, 1000, float64(i)*1000, sigma, source))
	}
	return p
}

// Far from the datum errors add up: a long chain is determined as far as the measurements hold it against the datum.
func TestAChainFarFromTheDatum(t *testing.T) {
	for _, source := range []solve.Source{solve.Assumed, solve.Plan} {
		for _, sigma := range []float64{100, 300, 2000} {
			problem := ladder(40, sigma, source)
			s, err := solve.Robust{}.Solve(t.Context(), problem)
			if err != nil {
				t.Fatal(err)
			}
			for i := range 41 {
				for _, p := range []string{fmt.Sprint("l", i), fmt.Sprint("r", i)} {
					if i <= 12 && !s.Determined[p] {
						t.Errorf("%s ±%.0f: %s is not determined, known to %.0f mm", source, sigma, p, s.Sigma(p))
					}
					if sigma == 2000 && s.Determined[p] && s.Sigma(p) > 150 {
						t.Errorf("%s ±%.0f: %s is determined and known to %.0f mm", source, sigma, p, s.Sigma(p))
					}
				}
			}
			if sigma == 2000 && s.Determined["l40"] {
				t.Errorf("%s: the far end is determined", source)
			}
		}
	}
}

// Two well-measured parts that a single point joins can turn against each other. Many rough coordinates place the large one
// in the plan, but not against the room at the datum: both are determined, but not together.
func TestAPartThatCanTurnIsNotKnownAgainstTheDatum(t *testing.T) {
	const side = 8
	equations := append(room(nil), about("a", 0, 0, 1000, solve.Assumed), about("b", 4000, 0, 1000, solve.Assumed),
		about("c", 4000, 3000, 1000, solve.Assumed), about("d", 0, 3000, 1000, solve.Assumed))
	points := []string{"a", "b", "c", "d"}
	name := func(i, j int) string {
		if i == 0 && j == 0 {
			return "c"
		}
		return fmt.Sprintf("g%d-%d", i, j)
	}
	for i := range side {
		for j := range side {
			if i+j > 0 {
				points = append(points, name(i, j))
				equations = append(equations, about(name(i, j), 4000+float64(i)*1000, 3000+float64(j)*1000, 1000, solve.Assumed))
			}
			for _, d := range [][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}} {
				if k, l := i+d[0], j+d[1]; k < side && l >= 0 && l < side {
					equations = append(equations, distance(name(i, j), name(k, l), 1000*math.Hypot(float64(d[0]), float64(d[1]))))
				}
			}
		}
	}
	s, err := solve.Robust{}.Solve(t.Context(), &solve.Problem{Points: points, Equations: equations, Origin: "a", XAxis: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if got := determined(s, "abcd"); got != "abcd" {
		t.Errorf("determined at the datum: %q", got)
	}
	for _, p := range points {
		if _, atDatum := s.Known(p); atDatum && s.Sigma(p) > 150 {
			t.Errorf("%s is known against the datum to %.0f mm", p, s.Sigma(p))
		}
	}
	if inPlan, _ := s.Known("c"); inPlan {
		t.Error("the plan does not know the room that well")
	}
}

// scattered is a random storey: rooms of 4 x 3 m in a grid, their corners drawn or told more or less roughly, some of
// their sides and diagonals and of the walls between them measured, usual wall thicknesses, four outside corners, and the
// datum inside or outside. All values are true, so nothing but the uncertainties decides. It returns the true places, too.
func scattered(seed uint64) (*solve.Problem, map[string][2]float64) {
	r := rand.New(rand.NewPCG(seed, 215))
	p := &solve.Problem{}
	at := map[string][2]float64{}
	rough := []float64{40, 80, 110, 150, 200, 300, 600}
	inside, outside := rough[r.IntN(len(rough))], rough[r.IntN(len(rough))]
	often := 0.3 + 0.7*r.Float64()
	source := []solve.Source{solve.Plan, solve.Assumed}[r.IntN(2)]
	sin, cos := math.Sincos(6 * r.Float64())
	add := func(name string, x, y, sigma float64) {
		p.Points, at[name] = append(p.Points, name), [2]float64{x, y}
		if r.Float64() < 0.95 {
			p.Equations = append(p.Equations, about(name, cos*x-sin*y, sin*x+cos*y, sigma, source))
		}
	}
	tie := func(a, b string, chance float64) {
		if r.Float64() < chance {
			p.Equations = append(p.Equations, distance(a, b, math.Hypot(at[a][0]-at[b][0], at[a][1]-at[b][1])))
		}
	}
	columns, rows := 1+r.IntN(3), 1+r.IntN(3)
	width, height := float64(columns)*4100+500, float64(rows)*3100+500
	corner := func(i, j, k int) string { return fmt.Sprintf("r%d-%d-%d", i, j, k) }
	for i := range columns {
		for j := range rows {
			x, y := float64(i)*4100, float64(j)*3100
			for k, c := range [][2]float64{{0, 0}, {4000, 0}, {4000, 3000}, {0, 3000}} {
				add(corner(i, j, k), x+c[0], y+c[1], inside)
			}
			for _, e := range [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 0}, {0, 2}, {1, 3}} {
				tie(corner(i, j, e[0]), corner(i, j, e[1]), often)
			}
			for _, e := range [][2]int{{1, 0}, {2, 3}, {1, 3}} {
				if i > 0 {
					tie(corner(i-1, j, e[0]), corner(i, j, e[1]), often)
				}
			}
			for _, e := range [][2]int{{3, 0}, {2, 1}, {3, 1}} {
				if j > 0 {
					tie(corner(i, j-1, e[0]), corner(i, j, e[1]), often)
				}
			}
		}
	}
	add("o0", -300, -300, outside)
	add("o1", width-300, -300, outside)
	add("o2", width-300, height-300, outside)
	add("o3", -300, height-300, outside)
	walls := [][3]string{{corner(0, 0, 0), "o0", "o1"}, {corner(columns-1, 0, 1), "o1", "o2"},
		{corner(columns-1, rows-1, 2), "o2", "o3"}, {corner(0, rows-1, 3), "o3", "o0"}}
	for i, w := range walls {
		p.Equations = append(p.Equations, solve.Equation{
			ID: fmt.Sprint("wall", i), Kind: solve.Offset, Points: w[:], Value: [2]float64{300}, Sigma: 50, Source: solve.Default,
		})
		if r.IntN(2) == 0 {
			tie(w[1], w[2], often)
		}
	}
	if p.Origin, p.XAxis = "o0", "o1"; r.IntN(2) == 0 {
		p.Origin, p.XAxis = corner(0, 0, 0), corner(0, 0, 1)
	}
	return p, at
}

// The place against the datum only adds: what the plan itself holds stays determined, wherever the datum is.
func TestNeverLessDeterminedThanInThePlan(t *testing.T) {
	more := 0
	for seed := range uint64(300) {
		p, _ := scattered(seed)
		s, err := solve.Robust{}.Solve(t.Context(), p)
		if err != nil {
			t.Fatal(seed, err)
		}
		before, err := solve.HeldInPlan(t.Context(), p)
		if err != nil {
			t.Fatal(seed, err)
		}
		for _, q := range p.Points {
			if before[q] && !s.Determined[q] {
				t.Errorf("seed %d: %s is held in the plan and not determined", seed, q)
			}
			if s.Determined[q] && !before[q] {
				more++
				if _, atDatum := s.Known(q); !atDatum || s.Sigma(q) > 150 {
					t.Errorf("seed %d: %s is determined against the datum and known to %.0f mm", seed, q, s.Sigma(q))
				}
			}
		}
	}
	if more == 0 {
		t.Error("nothing is determined against the datum alone: the test says nothing")
	}
}

func TestAnotherMeasurementNeverTakesAwayWhatIsDetermined(t *testing.T) {
	compared := 0
	for seed := range uint64(300) {
		p, at := scattered(seed)
		r := rand.New(rand.NewPCG(seed, 1))
		solve := func() (*solve.Solution, bool) {
			s, err := solve.Robust{}.Solve(t.Context(), p)
			if err != nil {
				t.Fatal(seed, err)
			}
			for q := range at { // with few values another shape may fit as well: that is another building
				for _, o := range []string{p.Origin, p.XAxis} {
					if math.Abs(apart(s, q, o)-math.Hypot(at[q][0]-at[o][0], at[q][1]-at[o][1])) > 1 {
						return s, false
					}
				}
			}
			return s, true
		}
		s, found := solve()
		for step := range 6 {
			a, b := p.Points[r.IntN(len(p.Points))], p.Points[r.IntN(len(p.Points))]
			if a == b {
				continue
			}
			more := distance(a, b, math.Hypot(at[a][0]-at[b][0], at[a][1]-at[b][1]))
			more.ID = fmt.Sprint("more", step)
			p.Equations = append(p.Equations, more)
			next, still := solve()
			for _, q := range p.Points {
				if found && still && s.Determined[q] {
					compared++
					if !next.Determined[q] {
						t.Errorf("seed %d: %s is no longer determined after %s to %s", seed, q, a, b)
					}
				}
			}
			s, found = next, still
		}
	}
	if compared < 10000 {
		t.Errorf("only %d points compared", compared)
	}
}

// The datum is an outside corner that only the plan knows; the rooms are measured. Outside corners count as they did.
func TestDatumOnAnOutsideCorner(t *testing.T) {
	for _, sigma := range []float64{80, 107, 120} {
		p := &solve.Problem{Origin: "o0", XAxis: "o1", Points: []string{"o0", "o1", "o2", "o3"}}
		for i, c := range [][2]float64{{-300, -300}, {12500, -300}, {12500, 9500}, {-300, 9500}} {
			p.Equations = append(p.Equations, about(fmt.Sprint("o", i), c[0], c[1], sigma, solve.Plan))
		}
		name := func(i, j, k int) string { return fmt.Sprintf("r%d-%d-%d", i, j, k) }
		tie := func(a, b string, x, y float64) { p.Equations = append(p.Equations, distance(a, b, math.Hypot(x, y))) }
		for i := range 3 {
			for j := range 3 {
				for k, c := range [][2]float64{{0, 0}, {4000, 0}, {4000, 3000}, {0, 3000}} {
					p.Points = append(p.Points, name(i, j, k))
					p.Equations = append(p.Equations, about(name(i, j, k), float64(i)*4100+c[0], float64(j)*3100+c[1], sigma, solve.Plan))
				}
				tie(name(i, j, 0), name(i, j, 1), 4000, 0)
				tie(name(i, j, 1), name(i, j, 2), 0, 3000)
				tie(name(i, j, 2), name(i, j, 3), 4000, 0)
				tie(name(i, j, 3), name(i, j, 0), 0, 3000)
				tie(name(i, j, 0), name(i, j, 2), 4000, 3000)
				tie(name(i, j, 1), name(i, j, 3), 4000, 3000)
				if i > 0 {
					tie(name(i-1, j, 1), name(i, j, 0), 100, 0)
					tie(name(i-1, j, 2), name(i, j, 3), 100, 0)
					tie(name(i-1, j, 1), name(i, j, 3), 100, 3000)
				}
				if j > 0 {
					tie(name(i, j-1, 3), name(i, j, 0), 0, 100)
					tie(name(i, j-1, 2), name(i, j, 1), 0, 100)
					tie(name(i, j-1, 3), name(i, j, 1), 4000, 100)
				}
			}
		}
		for i, w := range [][3]string{{name(0, 0, 0), "o0", "o1"}, {name(2, 0, 1), "o1", "o2"}, {name(2, 2, 2), "o2", "o3"}, {name(0, 2, 3), "o3", "o0"}} {
			p.Equations = append(p.Equations, solve.Equation{
				ID: fmt.Sprint("wall", i), Kind: solve.Offset, Points: w[:], Value: [2]float64{300}, Sigma: 50, Source: solve.Default,
			})
		}
		s, err := solve.Robust{}.Solve(t.Context(), p)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range p.Points {
			if q[0] == 'r' && !s.Determined[q] {
				t.Errorf("±%.0f: %s of a measured room is not determined", sigma, q)
			}
		}
	}
}

// The same as in TestNeverLessDeterminedThanInThePlan for the examples, their plans read less and less well.
func TestExamplesAreNeverLessDeterminedThanInThePlan(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house"} {
		b, _ := houses.Example(t, name).Derive()
		for _, sigma := range []float64{0, 80, 120, 200, 300, 355, 360, 600} {
			changed := *b
			changed.Observations = nil
			for _, o := range b.Observations {
				if o.Kind == observation.Coordinate && sigma > 0 {
					rough := *o
					rough.Sigma = sigma
					o = &rough
				}
				changed.Observations = append(changed.Observations, o)
			}
			p, _ := geometry.PlanProblem(&changed)
			s, err := solve.Robust{}.Solve(t.Context(), p)
			if err != nil {
				t.Fatal(err)
			}
			before, err := solve.HeldInPlan(t.Context(), p)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range p.Points {
				if before[q] && !s.Determined[q] {
					t.Errorf("%s ±%.0f: %s is held in the plan and not determined", name, sigma, q)
				}
			}
		}
	}
}
