package solve

import (
	"context"
	"slices"

	"gonum.org/v1/gonum/mat"
)

// pattern is where a normal matrix of point positions has entries, and the order in which elimination stays cheap.
// A building is almost flat as a graph: a room touches its neighbours only. So the factor stays thin, and one
// pattern serves all fits of a connected part, whichever equations are left out.
type pattern struct {
	points int
	at     []int          // point -> place in the elimination order
	start  []int          // of every scalar column in rows
	rows   []int          // upper triangle by columns
	block  map[[2]int]int // places (i < j) -> number of the block within column j
	below  []int          // number of blocks above the diagonal per place
	parent []int          // elimination tree
	column []int          // start of every column of the factor
}

// newPattern plans the elimination. links are pairs of points that share an equation.
func newPattern(points int, links [][2]int) *pattern {
	neighbours := make([]map[int]bool, points)
	for i := range neighbours {
		neighbours[i] = map[int]bool{}
	}
	for _, l := range links {
		if l[0] != l[1] {
			neighbours[l[0]][l[1]], neighbours[l[1]][l[0]] = true, true
		}
	}
	blocks := make([][]int, points)
	for i, near := range neighbours {
		for j := range near {
			blocks[i] = append(blocks[i], j)
		}
	}
	s := &pattern{points: points, at: minimumDegree(neighbours), block: map[[2]int]int{}, below: make([]int, points)}
	order := make([]int, points)
	for p, place := range s.at {
		order[place] = p
	}
	s.start = append(s.start, 0)
	for j, p := range order {
		var above []int
		for _, q := range blocks[p] {
			if i := s.at[q]; i < j {
				above = append(above, i)
			}
		}
		slices.Sort(above)
		s.below[j] = len(above)
		for c := range 2 {
			for b, i := range above {
				s.block[[2]int{i, j}] = b
				s.rows = append(s.rows, 2*i, 2*i+1)
			}
			s.rows = append(s.rows, 2*j)
			if c == 1 {
				s.rows = append(s.rows, 2*j+1)
			}
			s.start = append(s.start, len(s.rows))
		}
	}
	s.plan()
	return s
}

// minimumDegree eliminates the point with the fewest neighbours first. It uses up its argument.
func minimumDegree(neighbours []map[int]bool) []int {
	place := make([]int, len(neighbours))
	done := make([]bool, len(neighbours))
	for step := range neighbours {
		best := -1
		for p, near := range neighbours {
			if !done[p] && (best < 0 || len(near) < len(neighbours[best])) {
				best = p
			}
		}
		done[best], place[best] = true, step
		var near []int
		for p := range neighbours[best] {
			near = append(near, p)
		}
		for i, p := range near {
			delete(neighbours[p], best)
			for _, q := range near[:i] {
				neighbours[p][q], neighbours[q][p] = true, true
			}
		}
	}
	return place
}

// plan finds the elimination tree and the size of the factor.
func (s *pattern) plan() {
	n := 2 * s.points
	s.parent = make([]int, n)
	count, flag := make([]int, n), make([]int, n)
	for k := range n {
		s.parent[k], flag[k] = -1, k
		for _, i := range s.rows[s.start[k]:s.start[k+1]] {
			for ; flag[i] != k; i = s.parent[i] {
				if s.parent[i] < 0 {
					s.parent[i] = k
				}
				count[i]++
				flag[i] = k
			}
		}
	}
	s.column = make([]int, n+1)
	for k, c := range count {
		s.column[k+1] = s.column[k] + c
	}
}

// add puts the 2 x 2 product of the derivatives by two points, given by their number, into the values of a matrix.
// It has to be called for (p, q) and not for (q, p) as well.
func (s *pattern) add(values []float64, p, q int, a, b vector) {
	i, j := s.at[p], s.at[q]
	if i > j {
		i, j, a, b = j, i, b, a
	}
	first, second := s.start[2*j], s.start[2*j+1]
	at := 2 * s.below[j]
	if i == j { // p and q are the same point: its own part of the diagonal
		values[first+at] += a[0] * b[0]
		values[second+at] += a[0] * b[1]
		values[second+at+1] += a[1] * b[1]
		return
	}
	at = 2 * s.block[[2]int{i, j}]
	values[first+at] += a[0] * b[0]
	values[first+at+1] += a[1] * b[0]
	values[second+at] += a[0] * b[1]
	values[second+at+1] += a[1] * b[1]
}

// diagonal adds the same value to every unknown.
func (s *pattern) diagonal(values []float64, value float64) {
	for k := range 2 * s.points {
		values[s.start[k+1]-1] += value
	}
}

// factor is the decomposition L D L' of a matrix.
type factor struct {
	*pattern
	rowsL  []int
	values []float64
	d      []float64
}

// decompose returns false when the matrix is not positive definite.
func (s *pattern) decompose(matrix []float64) (*factor, bool) {
	n := 2 * s.points
	f := &factor{s, make([]int, s.column[n]), make([]float64, s.column[n]), make([]float64, n)}
	y, stack, flag, filled := make([]float64, n), make([]int, n), make([]int, n), make([]int, n)
	for k := range n {
		top := n
		flag[k] = k
		for p := s.start[k]; p < s.start[k+1]; p++ {
			i := s.rows[p]
			y[i] += matrix[p]
			length := 0
			for ; flag[i] != k; i = s.parent[i] {
				stack[length] = i
				length++
				flag[i] = k
			}
			for length > 0 {
				top--
				length--
				stack[top] = stack[length]
			}
		}
		f.d[k], y[k] = y[k], 0
		for ; top < n; top++ {
			i := stack[top]
			yi := y[i]
			y[i] = 0
			end := s.column[i] + filled[i]
			for p := s.column[i]; p < end; p++ {
				y[f.rowsL[p]] -= f.values[p] * yi
			}
			l := yi / f.d[i]
			f.d[k] -= l * yi
			f.rowsL[end], f.values[end] = k, l
			filled[i]++
		}
		if !(f.d[k] > 0) { // also false for NaN
			return nil, false
		}
	}
	return f, true
}

// solve replaces b, in the order of elimination, by the solution. Entries before first are zero.
func (f *factor) solve(b []float64, first int) {
	for j := first; j < len(b); j++ {
		if x := b[j]; x != 0 {
			for p := f.column[j]; p < f.column[j+1]; p++ {
				b[f.rowsL[p]] -= f.values[p] * x
			}
		}
	}
	for j := len(b) - 1; j >= 0; j-- {
		x := b[j] / f.d[j]
		for p := f.column[j]; p < f.column[j+1]; p++ {
			x -= f.values[p] * b[f.rowsL[p]]
		}
		b[j] = x
	}
}

// step solves for a right side in the order of the points.
func (f *factor) step(right []float64) []float64 {
	b, x := make([]float64, len(right)), make([]float64, len(right))
	for p, place := range f.at {
		b[2*place], b[2*place+1] = right[2*p], right[2*p+1]
	}
	f.solve(b, 0)
	for p, place := range f.at {
		x[2*p], x[2*p+1] = b[2*place], b[2*place+1]
	}
	return x
}

// inverse is the whole inverse in the order of the points.
func (f *factor) inverse(ctx context.Context) (*mat.SymDense, error) {
	n := 2 * f.points
	data, b := make([]float64, n*n), make([]float64, n)
	for p, place := range f.at {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for c := range 2 {
			clear(b)
			b[2*place+c] = 1
			f.solve(b, 2*place+c)
			row := data[(2*p+c)*n : (2*p+c+1)*n]
			for q, other := range f.at {
				row[2*q], row[2*q+1] = b[2*other], b[2*other+1]
			}
		}
	}
	return mat.NewSymDense(n, data), nil
}

// share is what a point contributes to a value: the derivatives by its x and y.
type share struct {
	point int
	by    vector
}

// variance is the sum of the variances of two values, such as both directions of a place.
func (f *factor) variance(of [2][]share) float64 {
	sum, b := 0.0, make([]float64, 2*f.points)
	for _, value := range of {
		clear(b)
		first := len(b)
		for _, s := range value {
			place := 2 * f.at[s.point]
			b[place] += s.by[0]
			b[place+1] += s.by[1]
			first = min(first, place)
		}
		f.solve(b, first)
		for _, s := range value {
			place := 2 * f.at[s.point]
			sum += s.by[0]*b[place] + s.by[1]*b[place+1]
		}
	}
	return sum
}
