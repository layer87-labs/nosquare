package solve

import (
	"maps"
	"math"
	"slices"

	"gonum.org/v1/gonum/floats"
	"gonum.org/v1/gonum/mat"
)

// Limits for the 1 sigma of the least certain distance between two corners, in mm. A line at 1:100 is 25 mm wide in
// reality.
const (
	DrawingRoom   = 12.0 // furniture and kitchens are planned inside a room
	DrawingStorey = 25.0
	ViewLimit     = 150.0 // rooms look right and fit together in a 3D view

	minor     = 0.001 // weight of the edge of an opening against the corner of a room
	leastDrop = 0.01  // mm² of variance per value: less is not worth a walk
	news      = 4.0   // a value is worth taking along when it is predicted twice as badly as it can be measured
)

// Grade of a room or storey.
const (
	Drawing = "drawing" // true enough for a scaled plan
	View    = "view"    // enough for a 3D view
	Sketch  = "sketch"  // neither
)

// Spread is the standard deviation of the least certain distance between two of the points; false when one of them is
// not placed.
func (s *Solution) Spread(points []string) (float64, bool) {
	for _, p := range points {
		if _, placed := s.places[p]; !placed {
			return 0, false
		}
	}
	largest := 0.0
	for i, p := range points {
		for _, q := range points[i+1:] {
			d := minus(s.XY[p], s.XY[q])
			u := scale(1/max(size(d), 1e-6), d)
			largest = max(largest, s.Propagate([]string{p, q}, [][2]float64{u, scale(-1, u)}))
		}
	}
	return largest, true
}

// Grade judges a Spread. drawing is the limit for a scaled plan.
func Grade(sigma float64, placed bool, drawing float64) string {
	switch {
	case !placed || sigma > ViewLimit || math.IsNaN(sigma):
		return Sketch
	case sigma <= drawing:
		return Drawing
	default:
		return View
	}
}

// Advice is a measurement worth taking with the drop in mean position uncertainty (mm) it brings.
type Advice struct {
	ID   string
	Gain float64
}

// influence is how strongly one value moves every point, per block of the covariance.
type influence map[int][]float64

type taken struct {
	moves influence
	total float64 // variance of the prediction and of the measurement
}

type term struct {
	block, row int
	gradient   vector
}

type candidate struct {
	id       string
	variance float64 // of the measurement
	terms    []term
	columns  influence // of the present covariance, kept up to date with every value chosen
}

// RankNext returns up to count measurements in the order they help most.
//
// openings maps the edge points of doors and windows to their opening. A single value at a door ties nothing
// together; the distance along the wall on both sides, the thickness and the crosswise distances do. So they are
// weighed as one package, by what it brings per value. The edges themselves hardly count, room corners do. The gain
// counts after the ones named before it: two diagonals of one room do not both come first.
func (s *Solution) RankNext(candidates []Equation, count int, openings map[string]string) []Advice {
	r, corners := s.ranking(candidates, openings)
	var chosen []Advice
	for len(chosen) < count {
		best := r.best()
		if len(best.order) == 0 {
			break
		}
		values := float64(len(best.order))
		before := 0.0
		for i, w := range r.weights {
			before += floats.Dot(w, r.diagonal[i])
		}
		after := max(before-best.drop*values, 0)
		gain := (math.Sqrt(before/corners) - math.Sqrt(after/corners)) / values
		for _, c := range best.order {
			chosen = append(chosen, Advice{c.id, gain})
		}
		r.take(best)
	}
	return chosen[:min(count, len(chosen))]
}

// Until chooses like RankNext, with the edges of openings counting like corners, until enough is satisfied with the
// solution as it would be once the given values and the chosen ones are measured, or nothing is left. It returns the
// ids chosen and that solution.
func (s *Solution) Until(candidates []Equation, given []string, openings map[string]string,
	enough func(*Solution) bool) ([]string, *Solution) {
	r, _ := s.ranking(candidates, openings)
	for _, w := range r.weights { // where a door sits matters as much as where a corner is
		for k := range w {
			w[k] = 1
		}
	}
	then := s.clone()
	for _, id := range given {
		if c := r.find(id); c != nil {
			r.measure(c, then)
		}
	}
	// Weighing every package again for every value is too slow for a large building: a package is weighed again only
	// when it comes out on top, as what a value tells rarely grows when others are taken.
	drops := make([]float64, len(r.packages))
	for i, members := range r.packages {
		drops[i] = r.weigh(members).drop
	}
	var chosen []string
search:
	for !enough(then) && len(drops) > 0 {
		var best found
		for {
			top := 0
			for i, d := range drops {
				if d > drops[top] {
					top = i
				}
			}
			if drops[top] < leastDrop {
				break search
			}
			best = r.weigh(r.packages[top])
			fresh := best.drop >= drops[top]*(1-1e-9)
			drops[top] = best.drop
			if fresh || best.drop >= slices.Max(drops) {
				break
			}
		}
		for _, c := range best.order {
			chosen = append(chosen, c.id)
			r.measure(c, then)
		}
	}
	return chosen, then
}

// With is the solution as it would be once the candidates with these ids are measured; only its covariance changes.
func (s *Solution) With(candidates []Equation, ids []string) *Solution {
	r, _ := s.ranking(candidates, nil)
	then := s.clone()
	for _, id := range ids {
		if c := r.find(id); c != nil {
			r.measure(c, then)
		}
	}
	return then
}

// Taking is the solution moved by one value after the other, each with the weight it has against what is known before.
// Unlike With it moves the points as well. It does not look for mistakes, and leaves out what it cannot place.
func (s *Solution) Taking(equations []Equation) *Solution {
	then := s.clone()
	then.XY = maps.Clone(s.XY)
	for i := range equations {
		e := &equations[i]
		names, terms, residual := then.linear(e)
		if names == nil || !(e.Sigma > 0) || e.Kind == Coordinate || e.Kind == Same {
			continue // the last two have two rows
		}
		columns := then.moves(terms)
		total := e.Sigma * e.Sigma
		for _, t := range terms {
			total += t.gradient[0]*columns[t.block][t.row] + t.gradient[1]*columns[t.block][t.row+1]
		}
		for p, at := range then.places {
			if column := columns[at.block]; column != nil {
				xy := then.XY[p]
				then.XY[p] = [2]float64{xy[0] + column[at.row]*residual/total, xy[1] + column[at.row+1]*residual/total}
			}
		}
		for b, column := range columns {
			own := then.blocks[b].(*mat.SymDense)
			own.SymRankOne(own, -1/total, mat.NewVecDense(len(column), column))
		}
	}
	return then
}

// moves is how strongly a value with these terms moves every point.
func (s *Solution) moves(terms []term) influence {
	columns := influence{}
	for _, t := range terms {
		b := s.blocks[t.block]
		column := columns[t.block]
		if column == nil {
			column = make([]float64, b.SymmetricDim())
			columns[t.block] = column
		}
		for k := range column {
			column[k] += b.At(k, t.row)*t.gradient[0] + b.At(k, t.row+1)*t.gradient[1]
		}
	}
	return columns
}

func (s *Solution) clone() *Solution {
	then := *s
	then.blocks = make([]mat.Symmetric, len(s.blocks))
	for i, b := range s.blocks {
		own := mat.NewSymDense(b.SymmetricDim(), nil)
		own.CopySym(b)
		then.blocks[i] = own
	}
	return &then
}

func (r *ranking) find(id string) *candidate {
	if i := slices.IndexFunc(r.left, func(c *candidate) bool { return c.id == id }); i >= 0 {
		return r.left[i]
	}
	return nil
}

// measure takes one value into account, in the ranking and in the covariance of then.
func (r *ranking) measure(c *candidate, then *Solution) {
	t := taken{c.columns, c.variance + max(c.against(c.columns), 0)}
	for b, moved := range t.moves {
		own := then.blocks[b].(*mat.SymDense)
		own.SymRankOne(own, -1/t.total, mat.NewVecDense(len(moved), slices.Clone(moved)))
	}
	r.take(found{order: []*candidate{c}, taken: []taken{{copied(t.moves), t.total}}})
}

// copied copies an influence, which taking a value changes.
func copied(m influence) influence {
	out := make(influence, len(m))
	for b, v := range m {
		out[b] = slices.Clone(v)
	}
	return out
}

func (r *ranking) best() found {
	best := found{}
	for i, members := range r.packages {
		if f := r.weigh(members); i == 0 || round(f.drop, 3) > round(best.drop, 3) {
			best = f
		}
	}
	return best
}

// ranking starts from the present covariance; the second result is the number of corners that count.
func (s *Solution) ranking(candidates []Equation, openings map[string]string) (*ranking, float64) {
	r := &ranking{weights: make([][]float64, len(s.blocks)), diagonal: make([][]float64, len(s.blocks))}
	corners := 0.0
	for i, b := range s.blocks {
		n := b.SymmetricDim()
		r.weights[i], r.diagonal[i] = make([]float64, n), make([]float64, n)
		for k := range n {
			r.weights[i][k], r.diagonal[i][k] = 1, b.At(k, k)
		}
	}
	for p, place := range s.places {
		if _, edge := openings[p]; edge {
			r.weights[place.block][place.row], r.weights[place.block][place.row+1] = minor, minor
		}
	}
	for _, w := range r.weights {
		corners += floats.Sum(w) / 2
	}
	corners = orOne(corners)
	r.collect(s, candidates, openings)
	return r, corners
}

type ranking struct {
	weights, diagonal [][]float64
	left              []*candidate
	packages          [][]*candidate
}

func (r *ranking) collect(s *Solution, candidates []Equation, openings map[string]string) {
	number := map[string]int{}
	add := func(key string, c *candidate) {
		i, known := number[key]
		if !known {
			i = len(r.packages)
			number[key] = i
			r.packages = append(r.packages, nil)
		}
		r.packages[i] = append(r.packages[i], c)
	}
	seen := map[string]bool{}
	for i := range candidates {
		e := &candidates[i]
		names, terms := s.gradient(e)
		if names == nil || seen[e.ID] || !(e.Sigma > 0) {
			continue
		}
		seen[e.ID] = true
		c := &candidate{e.ID, e.Sigma * e.Sigma, terms, s.moves(terms)}
		r.left = append(r.left, c)
		add("value "+e.ID, c)
		at := map[string]bool{}
		for _, p := range names {
			if o, edge := openings[p]; edge && !at[o] {
				at[o] = true
				add("opening "+o, c)
			}
		}
	}
}

// gradient is the first row of an equation at the solution; nil when a point is not placed.
func (s *Solution) gradient(e *Equation) ([]string, []term) {
	names, terms, _ := s.linear(e)
	return names, terms
}

// linear is that row with measured minus computed.
func (s *Solution) linear(e *Equation) ([]string, []term, float64) {
	if len(e.Points) != arity[e.Kind] || len(e.Points) == 0 {
		return nil, nil, 0
	}
	var names []string
	var x []float64
	number := indexed{Equation: e}
	for k, p := range e.Points {
		if _, placed := s.places[p]; !placed {
			return nil, nil, 0
		}
		slot := 0
		for slot < len(names) && names[slot] != p {
			slot++
		}
		if slot == len(names) {
			names = append(names, p)
			x = append(x, s.XY[p][0], s.XY[p][1])
			number.alone = append(number.alone, slot)
		}
		number.slot[k] = slot
	}
	var rows [2]row
	number.linearise(x, rows[:])
	terms := make([]term, len(names))
	for i, p := range names {
		terms[i] = term{s.places[p].block, s.places[p].row, rows[0].gradient[i]}
	}
	return names, terms, rows[0].residual
}

// against is the covariance between a value and the points moved by another.
func (c *candidate) against(moves influence) float64 {
	sum := 0.0
	for _, t := range c.terms {
		if m := moves[t.block]; m != nil {
			sum += m[t.row]*t.gradient[0] + m[t.row+1]*t.gradient[1]
		}
	}
	return sum
}

// after is the influence of a value once others are taken.
func (c *candidate) after(before []taken) influence {
	if len(before) == 0 {
		return c.columns
	}
	result := make(influence, len(c.columns))
	for b, column := range c.columns {
		result[b] = append([]float64(nil), column...)
	}
	for _, t := range before {
		result.subtract(t, c.against(t.moves))
	}
	return result
}

func (m influence) subtract(t taken, shared float64) {
	if shared == 0 {
		return
	}
	for b, moved := range t.moves {
		if m[b] == nil {
			m[b] = make([]float64, len(moved))
		}
		floats.AddScaled(m[b], -shared/t.total, moved)
	}
}

type found struct {
	drop  float64 // in variance per value
	order []*candidate
	taken []taken
}

// weigh finds the values of a package, the most informative first, without those the others already tell.
func (r *ranking) weigh(members []*candidate) found {
	rest := append([]*candidate(nil), members...)
	var result found
	for len(rest) > 0 {
		best, most := 0, math.Inf(-1)
		var moves influence
		var variance float64
		for i, c := range rest {
			m := c.after(result.taken)
			v := max(c.against(m), 0)
			if told := v / c.variance; round(told, 6) > round(most, 6) {
				best, most, moves, variance = i, told, m, v
			}
		}
		if len(result.order) > 0 && most < news {
			break
		}
		c := rest[best]
		total := c.variance + variance
		for b, g := range moves {
			for k, v := range g {
				result.drop += r.weights[b][k] * v * v / total
			}
		}
		result.taken = append(result.taken, taken{moves, total})
		result.order = append(result.order, c)
		rest = append(rest[:best], rest[best+1:]...)
	}
	if n := len(result.order); n > 0 {
		result.drop /= float64(n)
	}
	return result
}

// take updates the present covariance as if the values had been measured.
func (r *ranking) take(best found) {
	done := map[*candidate]bool{}
	for _, c := range best.order {
		done[c] = true
	}
	without := func(list []*candidate) []*candidate {
		var rest []*candidate
		for _, c := range list {
			if !done[c] {
				rest = append(rest, c)
			}
		}
		return rest
	}
	r.left = without(r.left)
	for i := range r.packages {
		r.packages[i] = without(r.packages[i])
	}
	for _, t := range best.taken {
		for b, g := range t.moves {
			for k, v := range g {
				r.diagonal[b][k] -= v * v / t.total
			}
		}
		for _, c := range r.left {
			c.columns.subtract(t, c.against(t.moves))
		}
	}
}

func round(value float64, digits int) float64 {
	if math.IsInf(value, 0) {
		return value
	}
	factor := math.Pow10(digits)
	return math.RoundToEven(value*factor) / factor
}
