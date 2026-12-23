package solve_test

import (
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/solve"
)

// A place along and across the line of a wall, with a wall that is not where it was thought to be.
func TestAlongAndAcross(t *testing.T) {
	s := solved(t, "abp",
		solve.Equation{ID: "guess", Kind: solve.Coordinate, Points: []string{"p"}, Value: [2]float64{3000, -1000}, Sigma: 5000, Source: solve.Default},
		solve.Equation{ID: "wall", Kind: solve.Distance, Points: []string{"a", "b"}, Value: [2]float64{5000}, Sigma: 1, Source: solve.Survey},
		solve.Equation{ID: "along", Kind: solve.Along, Points: []string{"p", "b", "a"}, Value: [2]float64{1500}, Sigma: 5, Source: solve.Survey},
		solve.Equation{ID: "across", Kind: solve.Offset, Points: []string{"p", "a", "b"}, Value: [2]float64{-2000}, Sigma: 5, Source: solve.Survey})
	if p := s.XY["p"]; math.Hypot(p[0]-3500, p[1]+2000) > 0.1 || !s.Determined["p"] {
		t.Errorf("p at %v", p)
	}
}
