package solve

import (
	"math"
)

// xAxis holds the direction of the coordinate system: only the y of the point.
const xAxis Kind = "x_axis"

const degree = 180 / math.Pi

// arity is the number of points of every kind.
var arity = map[Kind]int{
	Distance: 2, Along: 3, Offset: 3, Coordinate: 1, Same: 2, Angle: 3, Parallel: 4, Equal: 4, AtLeast: 2, xAxis: 1,
}

// indexed is an equation with numbers instead of names.
type indexed struct {
	*Equation
	at    []int  // points of the problem
	alone []int  // the same without repetitions, numbered within the component
	slot  [4]int // for every point of `at` its place in `alone`
}

func (e *indexed) rowCount() int {
	if e.Kind == Coordinate || e.Kind == Same {
		return 2
	}
	return 1
}

// system is a set of equations on the points of one component.
type system struct {
	points    int
	equations []indexed
	first     []int // first row of every equation
	owner     []int // equation of every row
	sigma     []float64
	pattern   *pattern
}

func newSystem(points int, equations []indexed, s *pattern) *system {
	result := &system{points: points, equations: equations, pattern: s}
	for i := range equations {
		result.first = append(result.first, len(result.owner))
		for range equations[i].rowCount() {
			result.owner = append(result.owner, i)
			result.sigma = append(result.sigma, equations[i].Sigma)
		}
	}
	return result
}

// links are the pairs of points that share an equation.
func links(equations []indexed) [][2]int {
	var result [][2]int
	for _, e := range equations {
		for i, p := range e.alone {
			for _, q := range e.alone[:i] {
				result = append(result, [2]int{p, q})
			}
		}
	}
	return result
}

// row is one linearised observation: derivatives by the points of its equation, and measured minus computed.
type row struct {
	gradient [4]vector // in the order of indexed.alone
	residual float64
}

func (s *system) linearise(x []float64) []row {
	rows := make([]row, len(s.owner))
	for i := range s.equations {
		s.equations[i].linearise(x, rows[s.first[i]:])
	}
	return rows
}

func (e *indexed) linearise(x []float64, rows []row) {
	at := func(k int) vector { p := e.alone[e.slot[k]]; return vector{x[2*p], x[2*p+1]} }
	add := func(r *row, k int, g vector) { r.gradient[e.slot[k]] = plus(r.gradient[e.slot[k]], g) }
	// points on the same spot have no direction; closer than 1 mm counts as 1 mm
	direction := func(p, q int) (float64, vector) {
		d := minus(at(q), at(p))
		length := max(size(d), 1)
		return length, scale(1/length, d)
	}
	r := &rows[0]
	length := func(p, q int, sign float64) float64 {
		d, u := direction(p, q)
		add(r, p, scale(-sign, u))
		add(r, q, scale(sign, u))
		return sign * d
	}
	bearing := func(p, q int, sign float64) float64 {
		d, u := direction(p, q)
		turn := scale(sign*degree/d, turnLeft(u))
		add(r, q, turn)
		add(r, p, scale(-1, turn))
		return sign * math.Atan2(u[1], u[0]) * degree
	}
	switch e.Kind {
	case xAxis:
		add(r, 0, vector{0, 1})
		r.residual = -at(0)[1]
	case Coordinate, Same:
		value := e.Value
		if e.Kind == Same {
			value = vector{}
		}
		for axis := range 2 {
			r = &rows[axis]
			unit := vector{}
			unit[axis] = 1
			add(r, 0, unit)
			r.residual = value[axis] - at(0)[axis]
			if e.Kind == Same {
				add(r, 1, scale(-1, unit))
				r.residual += at(1)[axis]
			}
		}
	case Distance:
		r.residual = e.Value[0] - length(0, 1, 1)
	case AtLeast:
		if d, _ := direction(0, 1); d < e.Value[0] {
			r.residual = e.Value[0] - length(0, 1, 1)
		}
	case Equal:
		r.residual = e.Value[0] - length(0, 1, 1) - length(2, 3, -1)
	case Offset:
		d, u := direction(1, 2)
		normal, reach := turnLeft(u), minus(at(0), at(1))
		along := dot(reach, u) / d
		add(r, 0, normal)
		add(r, 1, scale(along-1, normal))
		add(r, 2, scale(-along, normal))
		r.residual = e.Value[0] - dot(reach, normal)
	case Along:
		d, u := direction(1, 2)
		reach := minus(at(0), at(1))
		normal := turnLeft(u)
		turn := scale(dot(reach, normal)/d, normal)
		add(r, 0, u)
		add(r, 1, minus(scale(-1, u), turn))
		add(r, 2, turn)
		r.residual = e.Value[0] - dot(reach, u)
	case Angle:
		r.residual = wrap(e.Value[0]-bearing(0, 1, -1)-bearing(0, 2, 1), 360)
	case Parallel:
		r.residual = wrap(e.Value[0]-bearing(0, 1, -1)-bearing(2, 3, 1), 180)
	}
}

// wrap brings a value into the period around zero.
func wrap(value, period float64) float64 {
	rest := math.Mod(value+period/2, period)
	if rest < 0 {
		rest += period
	}
	return rest - period/2
}

// normal is the matrix of the weighted equations; rows for which use returns false are left out.
func (s *system) normal(rows []row, sigma []float64, use func(row int) bool) []float64 {
	values := make([]float64, len(s.pattern.rows))
	for k, r := range rows {
		if use != nil && !use(k) {
			continue
		}
		points := s.equations[s.owner[k]].alone
		weight := 1 / (sigma[k] * sigma[k])
		for i, p := range points {
			a := scale(weight, r.gradient[i])
			for j, q := range points[:i+1] {
				s.pattern.add(values, p, q, a, r.gradient[j])
			}
		}
	}
	return values
}

// change is what a small step does to the value of a row.
func (s *system) change(k int, r *row, step []float64) float64 {
	sum := 0.0
	for i, p := range s.equations[s.owner[k]].alone {
		sum += r.gradient[i][0]*step[2*p] + r.gradient[i][1]*step[2*p+1]
	}
	return sum
}
