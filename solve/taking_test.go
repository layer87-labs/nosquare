package solve_test

import (
	"math"
	"testing"

	"gonum.org/v1/gonum/mat"

	"github.com/layer87-labs/nosquare/solve"
)

// Two points 1000 mm apart, the second known to ± 30 mm: a tape of ± 40 mm that says 1050 moves it by 18 mm, the share
// 900 / 2500, and leaves ± 24 mm.
func TestTakingMovesByWeight(t *testing.T) {
	before := solve.NewSolution()
	before.XY["a"], before.XY["b"] = [2]float64{}, [2]float64{1000, 0}
	before.AddBlock([]string{"a", "b"}, mat.NewSymDense(4, []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 900, 0, 0, 0, 0, 900}))
	after := before.Taking([]solve.Equation{
		{ID: "tape", Kind: solve.Distance, Points: []string{"a", "b"}, Value: [2]float64{1050}, Sigma: 40, Source: solve.Survey},
		{ID: "elsewhere", Kind: solve.Distance, Points: []string{"a", "c"}, Value: [2]float64{1}, Sigma: 1, Source: solve.Survey},
	})
	if x := after.XY["b"][0]; math.Abs(x-1018) > 1e-9 {
		t.Errorf("moved to %v", x)
	}
	if v := after.Covariance("b", 0, "b", 0); math.Abs(v-576) > 1e-9 {
		t.Errorf("variance %v", v)
	}
	if before.XY["b"][0] != 1000 || before.Covariance("b", 0, "b", 0) != 900 {
		t.Error("the solution before has changed")
	}
}
