package solve_test

import (
	"math"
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
