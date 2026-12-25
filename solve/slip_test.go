package solve_test

import (
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/solve"
)

// A room of 4.31 m by 3.60 m whose first wall was written down wrongly.
func TestUsualSlipsAreNamed(t *testing.T) {
	const w, d = 4310.0, 3604.0
	for reading, want := range map[float64]solve.Slip{
		4130: {Kind: solve.Digits, Value: w}, 5310: {Kind: solve.Metre, Value: w}, 310: {Kind: solve.Metre, Value: w},
		4410: {Kind: solve.Decimal, Value: w}, 43.1: {Kind: solve.Unit, Value: w}, 4470: {},
	} {
		sides := []solve.Equation{distance("a", "b", reading), distance("b", "c", d), distance("c", "d", w), distance("d", "a", d),
			distance("a", "c", math.Round(math.Hypot(w, d))), distance("b", "d", math.Round(math.Hypot(w, d)))}
		s := solved(t, "abcd", sides...)
		if len(s.Conflicts) == 0 {
			t.Errorf("%v: no conflict", reading)
			continue
		}
		c := s.Conflicts[0]
		first := c.Suspects[c.First()]
		if first.ID != "a-b" {
			t.Errorf("%v: repeat %s first, %+v", reading, first.ID, c.Suspects)
		}
		if got := first.Slip; want.Kind == "" && got != nil || want.Kind != "" && (got == nil || *got != want) {
			t.Errorf("%v: %+v, want %+v", reading, got, want)
		}
	}
}

// The wall was measured again and is what it was: another one is wrong.
func TestARepeatedValueIsNotAskedForAgain(t *testing.T) {
	equations := room(map[string]float64{"b-c": 3060})
	first := func() string { c := solved(t, "abcd", equations...).Conflicts[0]; return c.Suspects[c.First()].ID }
	if got := first(); got != "b-c" {
		t.Errorf("%s first, want b-c", got)
	}
	for i := range equations {
		if equations[i].ID == "b-c" {
			equations[i].Repeated = true
		}
	}
	if got := first(); got == "b-c" {
		t.Error("asked for the same again")
	}
}

// wall is a room of 4 m by 3 m with a door from 900 to 1800 mm on its first wall, and braces from its edges.
func wall(t *testing.T, change map[string]float64, braces ...string) *solve.Conflict {
	t.Helper()
	at := map[string][2]float64{"a": {0, 0}, "b": {4000, 0}, "c": {4000, 3000}, "d": {0, 3000}, "p": {900, 0}, "q": {1800, 0}}
	var equations []solve.Equation
	for _, id := range append([]string{"a-b", "b-c", "c-d", "a-d", "a-c", "b-d", "a-p", "p-q", "q-b"}, braces...) {
		p, q := id[:1], id[2:]
		value := math.Round(math.Hypot(at[p][0]-at[q][0], at[p][1]-at[q][1]))
		if x, ok := change[id]; ok {
			value = x
		}
		equations = append(equations, distance(p, q, value))
	}
	s, err := solve.Robust{}.Solve(t.Context(), &solve.Problem{
		Points: []string{"a", "b", "c", "d", "p", "q"}, Origin: "a", XAxis: "b", Rings: [][]string{{"a", "b", "c", "d"}},
		Sides:     [][]string{{"a", "p", "q", "b"}},
		Equations: append(equations, onWall("p", "a", "b"), onWall("q", "a", "b")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Conflicts) != 1 {
		t.Fatalf("%+v", s.Conflicts)
	}
	return &s.Conflicts[0]
}

func parts(c *solve.Conflict) (names []string) {
	for _, i := range c.Parts {
		names = append(names, c.Suspects[i].ID)
	}
	slices.Sort(names)
	return names
}

// One part of a chain is 45 mm off, which no usual slip explains: whichever is named first, it is a guess.
func TestPartsOfAWallThatCannotBeToldApartAreNamedTogether(t *testing.T) {
	c := wall(t, map[string]float64{"p-q": 945})
	if got := parts(c); c.Wall != [2]string{"a", "b"} || !slices.Equal(got, []string{"a-p", "p-q", "q-b"}) {
		t.Errorf("%v %v of %+v", c.Wall, got, c.Suspects)
	}
	if chance := c.Suspects[c.First()].Chance; chance >= solve.Likely {
		t.Errorf("%.2f claimed for one of three", chance)
	}
	// the braces tell which one it is, and nobody has to measure the wall
	if c = wall(t, map[string]float64{"p-q": 945}, "p-c", "q-c", "p-d", "q-d"); len(c.Suspects) != 1 || len(c.Parts) > 0 || c.Suspects[0].ID != "p-q" {
		t.Errorf("%+v", c)
	}
}

// The width of the door was measured from the corner. When the distance to its near edge goes to the far one, the rest of
// the wall explains that just as well: then it is the wall that has to be measured again.
func TestAValueToTheNeighbouringPointIsNamed(t *testing.T) {
	c := wall(t, map[string]float64{"p-q": 1800})
	first := c.Suspects[c.First()]
	if first.ID != "p-q" || first.Slip == nil || first.Slip.Kind != solve.Point || first.Slip.Value != 0 || first.Chance < solve.Likely {
		t.Errorf("%+v", c.Suspects)
	}
	if c = wall(t, map[string]float64{"a-p": 1800}); len(c.Parts) != 3 {
		t.Errorf("%+v", c)
	}
}
