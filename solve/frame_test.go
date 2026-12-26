package solve_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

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
			"a point nothing ties to the room":       {"abcde", append(base(nil), e), "abcd"},
			"tied by what is usual only":             {"abcde", append(base(nil), e, usual), "abcd"},
			"one distance leaves it free to turn":    {"abcde", append(base(nil), e, distance("c", "e", 2000)), "abcd"},
			"two distances hold it":                  {"abcde", append(base(nil), e, distance("c", "e", 2000), distance("d", "e", math.Hypot(4000, 2000))), "abcde"},
			"a length elsewhere has no place":        {"abcdef", append(base(nil), e, f, distance("e", "f", 3000)), "abcd"},
			"no diagonal":                            {"abcd", base(map[string]float64{"a-c": 0, "b-d": 0}), "ab"},
			"the room does not hang on the x axis":   {"abcd", base(map[string]float64{"a-b": 0, "b-c": 0, "b-d": 0}), "a"},
			"nothing measured: only the origin is 0": {"abcd", append(corners(300, 0, source), usualSides()...), "a"},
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

// Nothing measured ties e to the room. It lies where the plan has it, and the plan does not say well where the room is.
func TestAPartBesideTheRoomIsAsUncertainAsThePlanAroundIt(t *testing.T) {
	for _, test := range []struct {
		name        string
		room, point float64
		source      solve.Source
		want        string
	}{
		{"both read well", 50, 50, solve.Plan, "abcde"},
		{"both told well", 50, 50, solve.Assumed, "abcde"},
		{"the room is only roughly there", 300, 50, solve.Plan, "abcd"},
		{"the same, told", 300, 50, solve.Assumed, "abcd"},
		{"the point is only roughly there", 50, 300, solve.Plan, "abcd"},
		{"measured on site, so in the frame of the datum", 300, 10, solve.Survey, "abcde"},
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

// Two well-measured parts that a single point joins can turn against each other. Many rough coordinates place both in the
// plan, but not one against the other: with the room at the datum determined, the other part must not look known as well.
func TestAPartThatCanTurnIsNotDeterminedByManyRoughCoordinates(t *testing.T) {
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
		if s.Determined[p] && s.Sigma(p) > 150 {
			t.Errorf("%s is determined and known to %.0f mm", p, s.Sigma(p))
		}
	}
}
