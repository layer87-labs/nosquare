package solve_test

import (
	"math"
	"runtime"
	"testing"

	"github.com/layer87-labs/nosquare/solve"
)

// The matrices are the largest things in memory while a building is computed, and every one needs a free piece of its
// own size.
func TestCovarianceTakesFewMatrices(t *testing.T) {
	const size = 400
	for _, test := range []struct {
		name  string
		loose int // unknowns at the end that nothing determines
		most  float64
	}{
		{"all determined", 0, 2.5}, // the factor and the result
		{"one loose", 1, 3.5},      // the factor that fails, the eigenvectors and the result
	} {
		n := solve.NewNormal(size)
		for i := range size - test.loose {
			n.Add([]solve.Term{{Index: i, Factor: 2}}, 1)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		covariance, loose, err := n.Covariance(1e-9)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		if taken := float64(after.TotalAlloc-before.TotalAlloc) / (8 * size * size); taken > test.most {
			t.Errorf("%s: takes %.1f matrices, want at most %.1f", test.name, taken, test.most)
		}
		if v := covariance.At(0, 0); math.Abs(v-0.25) > 1e-12 {
			t.Errorf("%s: variance %v", test.name, v)
		}
		if last := loose[size-1]; math.Abs(last-float64(test.loose)) > 1e-12 {
			t.Errorf("%s: the last unknown is loose by %v", test.name, last)
		}
		// the system is still the one that was given
		if again, _, err := n.Covariance(1e-9); err != nil || again.At(0, 0) != covariance.At(0, 0) {
			t.Errorf("%s: a second time it is another result, %v", test.name, err)
		}
	}
}
