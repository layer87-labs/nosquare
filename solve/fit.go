package solve

import (
	"context"
	"math"

	"gonum.org/v1/gonum/mat"
)

const (
	freeSigma     = 1000.0 // mm; a direction nothing holds stays at its start value with this uncertainty
	farSigma      = 1e5    // mm; the same where many points together must not look held by it
	leastDamping  = 1e-9   // only keeps the equations solvable; weak but real information must not be slowed down
	mostDamping   = 1e6
	minRedundancy = 0.01 // below this nothing checks a measurement
	maxSteps      = 60
	stepTolerance = 1e-3 // mm
)

// fit is an adjustment of a system with its quality, which is computed on demand.
type fit struct {
	*system
	sigma      []float64 // per row, after reweighting
	x          []float64
	rows       []row
	chi2       float64 // weighted square sum
	covariance *mat.SymDense
	redundancy []float64
	test       []float64
}

func squareSum(rows []row, sigma []float64) float64 {
	sum := 0.0
	for k := range rows {
		v := rows[k].residual / sigma[k]
		sum += v * v
	}
	return sum
}

// adjust is Gauss-Newton with step control. It stops when the weighted square sum cannot drop by more than enough.
func (s *system) adjust(ctx context.Context, start, sigma []float64, enough float64) (*fit, error) {
	damping := leastDamping
	x := start
	rows := s.linearise(x)
	chi2 := squareSum(rows, sigma)
	for range maxSteps {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		normal := s.normal(rows, sigma, nil)
		right := make([]float64, len(x))
		for k, r := range rows {
			for i, p := range s.equations[s.owner[k]].alone {
				w := r.residual / (sigma[k] * sigma[k])
				right[2*p] += r.gradient[i][0] * w
				right[2*p+1] += r.gradient[i][1] * w
			}
		}
		s.pattern.diagonal(normal, damping)
		f, ok := s.pattern.decompose(normal)
		for !ok { // rounding has made a free direction slightly negative
			if damping *= 10; damping > mostDamping {
				return nil, errNotFinite
			}
			s.pattern.diagonal(normal, damping)
			f, ok = s.pattern.decompose(normal)
		}
		step := f.step(right)
		left, largest := 0.0, 0.0
		for k := range rows {
			v := (rows[k].residual - s.change(k, &rows[k], step)) / sigma[k]
			left += v * v
		}
		trial := make([]float64, len(x))
		for i, d := range step {
			trial[i] = x[i] + d
			largest = max(largest, math.Abs(d))
		}
		promised := chi2 - left
		trialRows := s.linearise(trial)
		trialChi2 := squareSum(trialRows, sigma)
		if math.IsNaN(trialChi2) || math.IsInf(trialChi2, 0) {
			return nil, errNotFinite
		}
		gained := chi2 - trialChi2
		// a direction nothing holds may wander for ever without changing the fit
		small := largest < stepTolerance || promised <= enough
		if gained >= 0 {
			x, rows, chi2 = trial, trialRows, trialChi2
		}
		if gained > 0.75*promised {
			damping = max(damping/10, leastDamping)
		} else if gained < 0.25*promised {
			damping *= 10
		}
		if small {
			break
		}
	}
	return &fit{system: s, sigma: sigma, x: x, rows: rows, chi2: chi2}, nil
}

// check computes covariance, redundancy (0: nothing checks this value, 1: fully checked by the others) and
// standardised residuals, which are zero where nothing checks the value.
func (f *fit) check(ctx context.Context) error {
	if f.covariance != nil {
		return nil
	}
	normal := f.normal(f.rows, f.sigma, nil)
	f.pattern.diagonal(normal, 1/(freeSigma*freeSigma))
	decomposed, ok := f.pattern.decompose(normal)
	if !ok {
		return errNotFinite
	}
	covariance, err := decomposed.inverse(ctx)
	if err != nil {
		return err
	}
	f.covariance = covariance
	f.redundancy, f.test = make([]float64, len(f.rows)), make([]float64, len(f.rows))
	for k, r := range f.rows {
		points, variance := f.equations[f.owner[k]].alone, 0.0
		for i, p := range points {
			for j, q := range points {
				for a := range 2 {
					for b := range 2 {
						variance += r.gradient[i][a] * r.gradient[j][b] * f.covariance.At(2*p+a, 2*q+b)
					}
				}
			}
		}
		f.redundancy[k] = 1 - variance/(f.sigma[k]*f.sigma[k])
		if f.redundancy[k] > minRedundancy {
			f.test[k] = r.residual / f.sigma[k] / math.Sqrt(f.redundancy[k])
		}
	}
	return nil
}

// only is the decomposed normal matrix when only some rows count. loose is the uncertainty of a direction nothing holds.
func (f *fit) only(loose float64, use func(row int) bool) (*factor, error) {
	normal := f.normal(f.rows, f.sigma, use)
	f.pattern.diagonal(normal, 1/(loose*loose))
	decomposed, ok := f.pattern.decompose(normal)
	if !ok {
		return nil, errNotFinite
	}
	return decomposed, nil
}
