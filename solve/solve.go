// Package solve is the boundary between the building model and the adjustment. A solver gets named points and
// observation equations and returns coordinates with covariance. It knows nothing about rooms, files or heights.
package solve

import (
	"context"
	"math"

	"gonum.org/v1/gonum/mat"
)

// Kind of an equation on point positions, in mm and degrees.
type Kind string

const (
	Distance   Kind = "distance"   // (p, q) straight distance
	Along      Kind = "along"      // (p, a, b) distance of p from a in the direction of b
	Offset     Kind = "offset"     // (p, a, b) signed distance of p to the left of the line a -> b
	Coordinate Kind = "coordinate" // (p) both parts of the value are used
	Same       Kind = "same"       // (p, q) same plan position, for walls above each other
	Angle      Kind = "angle"      // (c, a, b) counter-clockwise angle at c from a to b
	Parallel   Kind = "parallel"   // (a, b, c, d) angle between a -> b and c -> d, modulo 180
	Equal      Kind = "equal"      // (a, b, c, d) |ab| - |cd|
	AtLeast    Kind = "at_least"   // (p, q) not shorter than the value: measured to the furniture in front
)

// Source decides how a disagreement is treated. Only a survey value can be a wrong measurement; plan and assumed
// values give way.
type Source string

const (
	Survey   Source = "survey"
	Plan     Source = "plan"
	Assumed  Source = "assumed"
	Straight Source = "straight" // a wall is straight between its corners
	Default  Source = "default"  // fills a gap nobody said anything about; what hangs on it is not determined
)

// Equation is one observation.
type Equation struct {
	ID     string
	Kind   Kind
	Points []string
	Value  [2]float64 // the second part only for Coordinate and Same
	Sigma  float64
	Source Source
	// Reading is what was read off, before plaster and direction were taken into account; 0 when nobody read a number.
	Reading float64
	// Repeated: it was measured again later with the same result.
	Repeated bool
}

// Assumed reports whether nobody measured or drew the value.
func (e *Equation) Assumed() bool { return e.Source != Survey && e.Source != Plan }

// Problem is everything a solver may look at. Rings, Sides and Doors only serve start values and the recognition
// of solutions that came out folded; a solver may ignore them.
type Problem struct {
	Points    []string
	Equations []Equation
	Origin    string      // of the coordinate system
	XAxis     string      // point on the x axis
	Rings     [][]string  // corners of every room, counter-clockwise
	Sides     [][]string  // corner, points on the wall in walking order, corner
	Doors     [][4]string // (p, q, r, s): p, q in ring order, r opposite p, s opposite q
}

// Residual is what is left of an observation after the adjustment.
type Residual struct {
	ID           string
	Kind         Kind
	Residual     float64 // measured minus computed
	Sigma        float64
	Standardized *float64 // nil: no redundancy, the value cannot be checked
	Assumed      bool
}

// Suspect is a measurement that would explain a conflict.
type Suspect struct {
	ID        string
	Residual  float64 // measured minus what the others predict
	Remaining float64 // weighted square sum that is left without this measurement
	Chance    float64 // a guess how likely this suspect is the wrong one; those of a conflict add up to 1
	Slip      *Slip   // a usual slip that would explain it, nil when none does
}

// Conflict is a group of measurements that cannot all be right.
type Conflict struct {
	Strength string // Contradiction or Recheck
	Test     float64
	Suspects []Suspect // explain it equally well: the data cannot tell them apart
	Others   []Suspect // explain it less well
	// Wall is the side of a room, corner to corner, whose Parts among the suspects cannot be told apart: all of them are
	// worth repeating together. Both are empty when one suspect is likely enough, or when they lie apart.
	Wall  [2]string
	Parts []int
}

// First is the suspect to measure again first: the more likely it is the wrong one, the more its repetition decides.
func (c *Conflict) First() int {
	first := 0
	for i, s := range c.Suspects {
		if s.Chance > c.Suspects[first].Chance+1e-6 { // equal ones in their order, whatever the last bit says
			first = i
		}
	}
	return first
}

// Solution holds coordinates and their covariance. Points without a start value are missing.
type Solution struct {
	XY           map[string][2]float64
	Determined   map[string]bool // placed by observations without the help of a Default
	Residuals    []Residual
	Conflicts    []Conflict
	Scatter      float64  // real scatter of the measurements as a multiple of the assumed one
	Straightness *float64 // mm, how far points leave the straight wall
	Folded       []int    // indices of Problem.Rings that came out turned over

	// points that are determined in one of two ways: true against the datum, false in the frame of the plan
	oneWay map[string]bool

	blocks []mat.Symmetric
	places map[string]blockPlace
}

type blockPlace struct{ block, row int }

// NewSolution returns an empty solution.
func NewSolution() *Solution {
	return &Solution{XY: map[string][2]float64{}, Determined: map[string]bool{}, Scatter: 1, oneWay: map[string]bool{}, places: map[string]blockPlace{}}
}

// Known tells how a determined point is known: in the frame of the plan it was drawn in, against the datum, or both, which
// is the usual case. What joins several points is only known when all of them are known in the same way: a measured room
// that the plan puts only roughly somewhere, and the outside corners in that plan, are both determined, but not the wall
// between them.
func (s *Solution) Known(p string) (inPlan, atDatum bool) {
	if !s.Determined[p] {
		return false, false
	}
	atDatum, one := s.oneWay[p]
	return !one || !atDatum, !one || atDatum
}

// AddBlock stores the covariance of points that depend on each other: rows 2i and 2i+1 belong to points[i].
func (s *Solution) AddBlock(points []string, covariance mat.Symmetric) {
	for i, p := range points {
		s.places[p] = blockPlace{len(s.blocks), 2 * i}
	}
	s.blocks = append(s.blocks, covariance)
}

// Covariance of coordinate row (0 for x, 1 for y) of one point with that of another; points of different blocks
// are not correlated.
func (s *Solution) Covariance(p string, row int, q string, column int) float64 {
	a, okA := s.places[p]
	b, okB := s.places[q]
	if !okA || !okB || a.block != b.block {
		return 0
	}
	return s.blocks[a.block].At(a.row+row, b.row+column)
}

// Propagate returns the standard deviation of a value from its derivatives with respect to the points.
func (s *Solution) Propagate(points []string, gradient [][2]float64) float64 {
	variance := 0.0
	for i, p := range points {
		for j, q := range points {
			for row, a := range gradient[i] {
				for column, b := range gradient[j] {
					if a != 0 && b != 0 {
						variance += a * b * s.Covariance(p, row, q, column)
					}
				}
			}
		}
	}
	return math.Sqrt(max(variance, 0))
}

// Sigma is the larger standard deviation of the two coordinates of a point.
func (s *Solution) Sigma(p string) float64 {
	return math.Sqrt(max(s.Covariance(p, 0, p, 0), s.Covariance(p, 1, p, 1), 0))
}

// Solver computes coordinates. An implementation has to be deterministic, safe for concurrent use and return soon
// after the context ends.
type Solver interface {
	// Name and version, written to geometry.json.
	Name() string
	Solve(ctx context.Context, problem *Problem) (*Solution, error)
}
