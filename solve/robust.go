package solve

import (
	"context"
	"math"
	"slices"
	"sort"

	"gonum.org/v1/gonum/mat"

	"github.com/layer87-labs/nosquare/fault"
)

const (
	datumSigma = 0.01
	givesWay   = 2.5 // plan values and assumptions further off than this many sigma lose weight
	alarm      = 3.0 // standardised residual: please measure again
	// Certain is the standardised residual that chance no longer explains: a contradiction.
	Certain      = 4.5
	equal        = 4.0 // suspects whose remaining square sums differ by less cannot be told apart
	candidates   = 12
	weak         = 10.0
	precise      = 1e-7 // square sum
	rough        = 0.01 // enough for the search for wrong measurements; loose rooms would take for ever
	maxConflicts = 8
	heldTo       = 150.0  // mm; a point is determined when it is known this well without the defaults
	normalMedian = 0.6745 // median of |x| for a standard normal x

	defaultMaxPoints = 1500
)

// Strength of a conflict.
const (
	Contradiction = "contradiction"
	Recheck       = "recheck" // chance could still explain it
)

// Robust is a weighted least squares adjustment that estimates how well its own assumptions hold and names wrong
// measurements.
type Robust struct {
	// MaxPoints limits one connected group: memory grows with the square of it, time a little faster. 0: 1500.
	MaxPoints int

	// drawnAlone takes the errors of plan values as independent, as the reference of the golden tests did.
	drawnAlone bool
}

// Name implements Solver.
func (Robust) Name() string { return "robust-3" }

// Solve implements Solver.
func (s Robust) Solve(ctx context.Context, problem *Problem) (*Solution, error) {
	n, err := newNetwork(problem)
	if err != nil {
		return nil, err
	}
	limit := s.MaxPoints
	if limit <= 0 {
		limit = defaultMaxPoints
	}
	// A plan is drawn in its own frame. If it had to agree with the line between two measured corners, the error of
	// that line would turn the whole plan and look like information. So the plan keeps its frame, and the result is
	// moved to the datum afterwards.
	framed := n.holdsFrame()
	equations := n.equations
	if framed {
		equations = equations[len(n.datum()):]
	}
	start := n.start(equations, nil)
	solution := NewSolution()
	components := n.components(equations, start.has)
	for _, c := range components {
		if len(c.points) > limit {
			return nil, fault.New(fault.Limit, n.names[c.points[0]], "%d connected points, the limit is %d", len(c.points), limit)
		}
		c.drawnAlone = s.drawnAlone
		if err := c.solve(ctx, start, solution); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fault.Wrap(fault.Geometry, n.names[c.points[0]], err)
		}
	}
	fixed := surveyedPlaces(problem)
	if err := n.determine(ctx, components, framed, fixed, solution); err != nil {
		return nil, err
	}
	if framed {
		solution.moveToDatum(problem.Origin, problem.XAxis, fixed)
	}
	order := make(map[string]int, len(problem.Equations))
	for i, e := range problem.Equations {
		order[e.ID] = i
	}
	sort.SliceStable(solution.Residuals, func(i, j int) bool {
		return order[solution.Residuals[i].ID] < order[solution.Residuals[j].ID]
	})
	sort.SliceStable(solution.Conflicts, func(i, j int) bool { return solution.Conflicts[i].Test > solution.Conflicts[j].Test })
	for i, ring := range problem.Rings {
		corners := make([]vector, 0, len(ring))
		for _, p := range ring {
			if xy, placed := solution.XY[p]; placed {
				corners = append(corners, xy)
			}
		}
		if len(corners) == len(ring) && turnedOver(corners) {
			solution.Folded = append(solution.Folded, i)
		}
	}
	return solution, nil
}

// network is the problem with numbers instead of names.
type network struct {
	names        []string
	count        int // the first count names are the points to solve for; others only appear in equations
	equations    []indexed
	rings, sides [][]int
	walls        [][]int // sides of the rooms with all points on them, also those with corners only
	doors        [][4]int
	origin, axis int
}

func (n *network) datum() []Equation {
	return []Equation{
		{Kind: Coordinate, Points: []string{n.names[n.origin]}, Sigma: datumSigma, Source: Assumed},
		{Kind: xAxis, Points: []string{n.names[n.axis]}, Sigma: datumSigma, Source: Assumed},
	}
}

func finite(values ...float64) bool {
	return !slices.ContainsFunc(values, func(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) })
}

func newNetwork(problem *Problem) (*network, error) {
	n := &network{}
	index := make(map[string]int, len(problem.Points))
	number := func(name string) int {
		i, known := index[name]
		if !known {
			i = len(n.names)
			index[name] = i
			n.names = append(n.names, name)
		}
		return i
	}
	all := func(names []string) []int {
		result := make([]int, len(names))
		for i, p := range names {
			result[i] = number(p)
		}
		return result
	}
	for _, p := range problem.Points {
		number(p)
	}
	n.count = len(n.names)
	n.origin, n.axis = number(problem.Origin), number(problem.XAxis)
	for _, list := range [][]Equation{n.datum(), problem.Equations} {
		for i := range list {
			e := indexed{Equation: &list[i], at: all(list[i].Points)}
			if len(e.at) != arity[e.Kind] || len(e.at) == 0 || !finite(e.Value[0], e.Value[1], e.Sigma) || e.Sigma <= 0 {
				return nil, fault.New(fault.Geometry, e.ID, "%s of %v with sigma %v is not an observation", e.Kind, e.Value, e.Sigma)
			}
			n.equations = append(n.equations, e)
		}
	}
	for _, ring := range problem.Rings {
		n.rings = append(n.rings, all(ring))
	}
	for _, s := range problem.Sides {
		if len(s) >= 2 {
			n.sides = append(n.sides, all(s))
		}
	}
	n.walls = slices.Clone(n.sides)
	for _, ring := range n.rings {
		for i, p := range ring {
			q := ring[(i+1)%len(ring)]
			if p != q && !slices.ContainsFunc(n.sides, func(s []int) bool { return s[0] == p && s[len(s)-1] == q }) {
				n.walls = append(n.walls, []int{p, q})
			}
		}
	}
	for _, d := range problem.Doors {
		n.doors = append(n.doors, [4]int(all(d[:])))
	}
	return n, nil
}

// group is a set of points with the equations that tie them together.
type group struct {
	points    []int
	equations []indexed
}

// connected groups points that an equation connects, in the order of the points.
func (n *network) connected(equations []indexed, usable func(...int) bool) []*group {
	parent := make([]int, len(n.names))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	var used []indexed
	for _, e := range equations {
		if slices.Max(e.at) >= n.count || !usable(e.at...) {
			continue
		}
		used = append(used, e)
		for _, p := range e.at[1:] {
			parent[find(p)] = find(e.at[0])
		}
	}
	groups := map[int]*group{}
	for _, e := range used {
		root := find(e.at[0])
		if groups[root] == nil {
			groups[root] = &group{}
		}
		groups[root].equations = append(groups[root].equations, e)
	}
	var order []*group
	for p := range n.count {
		g := groups[find(p)]
		if g == nil || !usable(p) {
			continue
		}
		if len(g.points) == 0 {
			order = append(order, g)
		}
		g.points = append(g.points, p)
	}
	return order
}

func (n *network) components(equations []indexed, usable func(...int) bool) []*component {
	var result []*component
	for _, g := range n.connected(equations, usable) {
		column := make(map[int]int, len(g.points))
		for i, p := range g.points {
			column[p] = i
		}
		for i := range g.equations {
			e := &g.equations[i]
			e.alone, e.slot = nil, [4]int{}
			for k, p := range e.at {
				slot := slices.Index(e.alone, column[p])
				if slot < 0 {
					slot = len(e.alone)
					e.alone = append(e.alone, column[p])
				}
				e.slot[k] = slot
			}
		}
		result = append(result, &component{
			network: n, points: g.points, equations: g.equations, scatter: 1, bend: 1, drawn: 1, hearsay: 1,
			system: newSystem(len(g.points), g.equations, newPattern(len(g.points), links(g.equations))),
		})
	}
	return result
}

// holdsFrame reports whether a plan gives the place of enough points around the datum.
func (n *network) holdsFrame() bool {
	var observed []indexed
	drawn := map[int]bool{}
	for _, e := range n.equations {
		if e.ID == "" {
			continue // the datum itself
		}
		observed = append(observed, e)
		if e.Kind == Coordinate {
			drawn[e.at[0]] = true
		}
	}
	for _, g := range n.connected(observed, func(...int) bool { return true }) {
		if slices.Contains(g.points, n.origin) {
			count := 0
			for _, p := range g.points {
				if drawn[p] {
					count++
				}
			}
			return slices.Contains(g.points, n.axis) && count >= 3
		}
	}
	return false
}

// component is a connected part of the building with the scales that are estimated for it.
type component struct {
	*network
	points    []int
	equations []indexed // hides those of the whole network
	system    *system
	first     places

	scatter float64 // real scatter of the measurements as a multiple of the assumed one
	bend    float64 // the same for the straightness of walls
	drawn   float64 // how much further off plan values are than they claim
	hearsay float64 // plan values and defaults hold the shape together but accuse no measurement

	drawnAlone bool

	result   *fit
	observed *factor // what holds it without the defaults
}

// observes tells which rows are no default.
func (c *component) observes(row int) bool { return c.equations[c.system.owner[row]].Source != Default }

func (c *component) solve(ctx context.Context, start places, solution *Solution) error {
	c.first = start
	f, err := c.fit(ctx, c.system, nil)
	if err != nil {
		return err
	}
	if f, err = c.secondLook(ctx, f); err != nil {
		return err
	}
	c.hearsay = weak
	if f, err = c.fit(ctx, c.system, f.x); err != nil {
		return err
	}
	if f, err = c.estimateScales(ctx, f); err != nil {
		return err
	}
	softened, conflicts, err := c.conflicts(ctx, f)
	if err != nil {
		return err
	}
	c.hearsay = 1
	last, from := c.system, f.x
	if len(softened) > 0 {
		equations := slices.Clone(c.equations)
		for i, sigma := range softened {
			changed := *equations[i].Equation
			changed.Sigma = sigma
			equations[i].Equation = &changed
		}
		last, from = newSystem(len(c.points), equations, c.system.pattern), nil
	}
	if f, err = c.fit(ctx, last, from); err != nil {
		return err
	}
	for range 3 {
		before := c.drawn
		if err := f.check(ctx); err != nil {
			return err
		}
		if c.drawn = c.scale(f, Plan, c.drawn, 8, 10); c.drawn <= before*1.03 {
			break
		}
		if f, err = c.fit(ctx, last, f.x); err != nil {
			return err
		}
	}
	return c.store(ctx, f, conflicts, solution)
}

func (c *component) store(ctx context.Context, f *fit, conflicts []Conflict, solution *Solution) error {
	if err := f.check(ctx); err != nil {
		return err
	}
	var err error
	if c.observed, err = f.only(freeSigma, c.observes); err != nil {
		return err
	}
	// without what is no longer needed: it is kept until all parts are solved
	c.result = &fit{system: f.system, sigma: f.sigma, x: f.x, rows: f.rows}
	names := make([]string, len(c.points))
	for i, p := range c.points {
		names[i] = c.names[p]
		solution.XY[names[i]] = vector{f.x[2*i], f.x[2*i+1]}
	}
	covariance := f.covariance
	if !c.drawnAlone {
		if covariance, err = c.drawnTogether(ctx, f); err != nil {
			return err
		}
	}
	solution.AddBlock(names, covariance)
	solution.Conflicts = append(solution.Conflicts, conflicts...)
	solution.Scatter = max(solution.Scatter, c.scatter)
	straight := 0.0
	for _, e := range c.equations {
		if e.Source == Straight {
			straight = max(straight, e.Sigma)
		}
	}
	if straight > 0 {
		straight *= c.bend
		if solution.Straightness != nil {
			straight = max(straight, *solution.Straightness)
		}
		solution.Straightness = &straight
	}
	c.residuals(f, conflicts, solution)
	return nil
}

// ---- fitting

// fit adjusts; plan values and assumptions that disagree with the rest lose weight instead of bending it.
func (c *component) fit(ctx context.Context, s *system, start []float64) (*fit, error) {
	sigma, yields := make([]float64, len(s.owner)), make([]bool, len(s.owner))
	for k, i := range s.owner {
		factor := 1.0
		source := s.equations[i].Source
		switch source {
		case Survey:
			factor = c.scatter
		case Straight:
			factor = c.bend
		case Plan:
			factor = c.drawn * c.hearsay
		case Default:
			factor = c.hearsay
		}
		sigma[k] = s.sigma[k] * factor
		yields[k] = (source == Plan || source == Assumed || source == Default) && s.sigma[k] > datumSigma
	}
	if start == nil {
		start = c.startValues(s)
	}
	enough := rough
	if c.hearsay == 1 {
		enough = precise
	}
	f, err := s.adjust(ctx, start, sigma, enough)
	if err != nil {
		return nil, err
	}
	for range 8 {
		weaker, changed := make([]float64, len(sigma)), false
		for k := range sigma {
			weaker[k] = sigma[k]
			if yields[k] {
				weaker[k] *= max(math.Abs(f.rows[k].residual)/(givesWay*sigma[k]), 1)
			}
			changed = changed || math.Abs(weaker[k]-f.sigma[k]) > 1e-8+0.02*f.sigma[k]
		}
		if !changed {
			break
		}
		if f, err = s.adjust(ctx, f.x, weaker, enough); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// startValues are fresh ones from the equations of a system. A point that only a measurement left out had placed
// keeps its first start value.
func (c *component) startValues(s *system) []float64 {
	placed := c.first
	if s != c.system {
		k := c.facts(s.equations)
		k.trial = len(s.equations) < len(c.equations)
		placed = k.start(nil)
	}
	return c.vector(placed)
}

func (c *component) vector(placed places) []float64 {
	x := make([]float64, 2*len(c.points))
	for i, p := range c.points {
		xy, ok := placed[p]
		if !ok {
			xy = c.first[p]
		}
		x[2*i], x[2*i+1] = xy[0], xy[1]
	}
	return x
}

// secondLook: an edge of a door that started on the wrong side of the other can stay there and bend everything else.
func (c *component) secondLook(ctx context.Context, f *fit) (*fit, error) {
	for range 3 {
		off := false
		for k, r := range f.rows {
			off = off || math.Abs(r.residual) > givesWay*c.system.sigma[k]
		}
		if !off {
			break
		}
		corners := places{}
		for i, p := range c.points {
			corners[p] = vector{f.x[2*i], f.x[2*i+1]}
		}
		placed := c.start(c.equations, corners)
		for p, xy := range corners {
			if !placed.has(p) {
				placed[p] = xy
			}
		}
		again, err := c.fit(ctx, c.system, c.vector(placed))
		if err != nil {
			return nil, err
		}
		if again.chi2 > f.chi2-1 {
			break
		}
		f = again
	}
	return f, nil
}

// estimateScales finds the real scatter of the measurements and the real straightness of the walls from the median
// of the residuals. Both only ever grow: a survey that happens to fit well is no reason to trust it more.
func (c *component) estimateScales(ctx context.Context, f *fit) (*fit, error) {
	for range 4 {
		if err := f.check(ctx); err != nil {
			return nil, err
		}
		scatter, bend := c.scatter, c.bend
		c.scatter = c.scale(f, Survey, scatter, 8, 3)
		c.bend = c.scale(f, Straight, bend, 4, 10)
		if math.Abs(scatter-c.scatter) <= 1e-8+0.03*c.scatter && math.Abs(bend-c.bend) <= 1e-8+0.03*c.bend {
			break
		}
		var err error
		if f, err = c.fit(ctx, c.system, f.x); err != nil {
			return nil, err
		}
	}
	return f, nil
}

func (c *component) scale(f *fit, source Source, now, enough, most float64) float64 {
	var tests []float64
	sum := 0.0
	for k, i := range f.owner {
		if c.equations[i].Source == source && f.redundancy[k] > 0.05 {
			tests, sum = append(tests, math.Abs(f.test[k])), sum+f.redundancy[k]
		}
	}
	if sum < enough || len(tests) == 0 {
		return now
	}
	return min(max(now*median(tests)/normalMedian, 1), most)
}

// ---- wrong measurements

func blamable(e *Equation) bool { return e.Source == Survey && e.Kind != AtLeast }

func worst(f *fit) float64 {
	result := 0.0
	for k, i := range f.owner {
		if blamable(f.equations[i].Equation) {
			result = max(result, math.Abs(f.test[k]))
		}
	}
	return result
}

type trial struct {
	chi2 float64
	k    int // position in the active equations
	fit  *fit
}

// conflicts explains disagreements one by one. It returns the equations to weaken, with their new sigma.
func (c *component) conflicts(ctx context.Context, f *fit) (map[int]float64, []Conflict, error) {
	active := make([]int, len(c.equations))
	for i := range active {
		active[i] = i
	}
	softened := map[int]float64{}
	var found []Conflict
	for len(found) < maxConflicts {
		if err := f.check(ctx); err != nil {
			return nil, nil, err
		}
		test, largest := make([]float64, len(active)), 0.0
		var order []int
		for k, i := range active {
			if blamable(c.equations[i].Equation) {
				test[k] = math.Abs(f.test[f.first[k]])
			}
			if test[k] > 0 {
				order = append(order, k)
			}
			largest = max(largest, test[k])
		}
		if largest <= alarm {
			break
		}
		sort.SliceStable(order, func(i, j int) bool { return test[order[i]] > test[order[j]] })
		ranked, err := c.leaveOut(ctx, active, order[:min(candidates, len(order))])
		if err != nil {
			return nil, nil, err
		}
		if err := ranked[0].fit.check(ctx); err != nil {
			return nil, nil, err
		}
		if worst(ranked[0].fit) > alarm && len(order) > candidates {
			// a large error bends the whole fit and hides behind its neighbours: try all that stand out
			rest := slices.DeleteFunc(slices.Clone(order[candidates:]), func(k int) bool { return test[k] <= alarm })
			more, err := c.leaveOut(ctx, active, rest)
			if err != nil {
				return nil, nil, err
			}
			ranked = append(ranked, more...)
			sortTrials(ranked)
		}
		conflict := Conflict{Strength: Recheck, Test: largest}
		if largest >= Certain {
			conflict.Strength = Contradiction
		}
		for _, t := range ranked {
			e := c.equations[active[t.k]]
			suspect := Suspect{ID: e.ID, Residual: t.fit.missedBy(&e), Remaining: t.chi2}
			switch {
			case t.chi2 <= ranked[0].chi2+equal:
				conflict.Suspects = append(conflict.Suspects, suspect)
				if conflict.Strength == Contradiction {
					softened[active[t.k]] = math.Hypot(e.Sigma, suspect.Residual)
				}
			case len(conflict.Others) < 3:
				conflict.Others = append(conflict.Others, suspect)
			}
		}
		c.judge(f, active, ranked, conflict.Suspects)
		c.alongWall(active, ranked, &conflict)
		found = append(found, conflict)
		f = ranked[0].fit
		active = slices.Delete(slices.Clone(active), ranked[0].k, ranked[0].k+1)
	}
	return softened, found, nil
}

func (c *component) leaveOut(ctx context.Context, active, tried []int) ([]trial, error) {
	result := make([]trial, 0, len(tried))
	for _, k := range tried {
		equations := make([]indexed, 0, len(active)-1)
		for j, i := range active {
			if j != k {
				equations = append(equations, c.equations[i])
			}
		}
		f, err := c.fit(ctx, newSystem(len(c.points), equations, c.system.pattern), nil)
		if err != nil {
			return nil, err
		}
		result = append(result, trial{math.Round(f.chi2*100) / 100, k, f})
	}
	sortTrials(result)
	return result, nil
}

func sortTrials(trials []trial) {
	sort.SliceStable(trials, func(i, j int) bool {
		a, b := trials[i], trials[j]
		return a.chi2 < b.chi2 || a.chi2 == b.chi2 && a.k < b.k
	})
}

// missedBy is measured minus computed for an equation that is not part of the fit.
func (f *fit) missedBy(e *indexed) float64 {
	var rows [2]row
	e.linearise(f.x, rows[:])
	return rows[0].residual
}

func (c *component) residuals(f *fit, conflicts []Conflict, solution *Solution) {
	type blame struct {
		test float64
		by   Suspect
	}
	blamed := map[string]blame{}
	for _, conflict := range slices.Backward(conflicts) {
		for _, s := range conflict.Suspects {
			blamed[s.ID] = blame{conflict.Test, s}
		}
	}
	for i, e := range c.equations {
		if e.ID == "" { // the datum
			continue
		}
		k := f.first[i]
		if e.rowCount() == 2 && math.Abs(f.rows[k+1].residual) > math.Abs(f.rows[k].residual) {
			k++
		}
		result := Residual{ID: e.ID, Kind: e.Kind, Residual: f.rows[k].residual, Sigma: e.Sigma, Assumed: e.Assumed()}
		if b, ok := blamed[e.ID]; ok {
			standardized := math.Copysign(b.test, b.by.Residual)
			result.Residual, result.Standardized = b.by.Residual, &standardized
		} else if f.redundancy[k] > minRedundancy {
			standardized := result.Residual / e.Sigma / math.Sqrt(f.redundancy[k])
			result.Standardized = &standardized
		}
		solution.Residuals = append(solution.Residuals, result)
	}
}

// ---- what is determined

// determine tells which points are known well enough without the defaults: in the frame they were solved in, or, where a
// plan gives that frame, against the datum. How well the place of a whole plan is known says nothing about the shape of
// what was measured. Only what measurements tie to the origin can be known against it.
func (n *network) determine(ctx context.Context, components []*component, framed bool, fixed []string, solution *Solution) error {
	var datum *frame
	if framed {
		datum = n.datumFrame(components)
	}
	for _, c := range components {
		// where a point was surveyed nothing is moved: that is the frame of the datum already
		there := datum == nil || slices.ContainsFunc(c.points, func(p int) bool { return slices.Contains(fixed, n.names[p]) }) && c != datum.component
		for i, p := range c.points {
			if err := ctx.Err(); err != nil {
				return err
			}
			inPlan := enough(c.observed.variance([2][]share{{{i, vector{1, 0}}}, {{i, vector{0, 1}}}}))
			atDatum := inPlan && there
			if datum != nil && c == datum.component && datum.tied[p] {
				atDatum = enough(datum.factor.variance(datum.against(i)))
			}
			if !inPlan && !atDatum {
				continue
			}
			solution.Determined[n.names[p]] = true
			if inPlan != atDatum {
				solution.oneWay[n.names[p]] = atDatum
			}
		}
	}
	return nil
}

func enough(variance float64) bool { return variance < heldTo*heldTo }

// frame is the component with the datum before the result is moved there.
type frame struct {
	*component
	factor *factor
	tied   map[int]bool // points of the building that measurements join to the origin
	o, a   int          // origin and axis point
	zero   vector
	along  vector // from the origin to the axis point
	length float64
}

// datumFrame is nil when nothing is moved to the datum, or when what is measured cannot be computed without help.
func (n *network) datumFrame(components []*component) *frame {
	for _, c := range components {
		o, a := slices.Index(c.points, n.origin), slices.Index(c.points, n.axis)
		if o < 0 || a < 0 || o == a {
			continue
		}
		observed, err := c.result.only(farSigma, c.observes)
		if err != nil {
			return nil
		}
		x := c.result.x
		r := &frame{component: c, factor: observed, tied: map[int]bool{}, o: o, a: a, zero: vector{x[2*o], x[2*o+1]}}
		r.along = minus(vector{x[2*a], x[2*a+1]}, r.zero)
		r.length = orOne(size(r.along))
		var measured []indexed
		for _, e := range c.equations {
			if e.Source != Default && e.Kind != Coordinate {
				measured = append(measured, e)
			}
		}
		for _, g := range n.connected(measured, func(...int) bool { return true }) {
			if slices.Contains(g.points, n.origin) {
				for _, p := range g.points {
					r.tied[p] = true
				}
			}
		}
		return r
	}
	return nil
}

// against is how the place of a point against the datum follows from its own, the origin and the axis point: for both
// directions the points that count, with their factors. Turning the result onto the x axis would not change its length.
func (r *frame) against(p int) [2][]share {
	away := minus(vector{r.result.x[2*p], r.result.x[2*p+1]}, r.zero)
	across := vector{-r.along[1] / r.length, r.along[0] / r.length}
	var result [2][]share
	for i, lever := range (vector{-away[1] / r.length, away[0] / r.length}) { // the axis point off sideways turns everything
		turn := vector{across[0] * lever, across[1] * lever}
		own, origin := vector{}, turn
		own[i], origin[i] = 1, turn[i]-1
		result[i] = []share{{p, own}, {r.o, origin}, {r.a, vector{-turn[0], -turn[1]}}}
	}
	return result
}

// ---- the coordinate system

// surveyedPlaces are points somebody gave coordinates for on site: those are meant in the datum frame already.
func surveyedPlaces(problem *Problem) []string {
	var result []string
	for _, e := range problem.Equations {
		if e.Kind == Coordinate && e.Source == Survey {
			result = append(result, e.Points[0])
		}
	}
	return result
}

// moveToDatum shifts and turns everything so that origin is (0, 0) and axis lies on the x axis, uncertainty included.
// Parts of the building that are not connected to the datum come along with the plan, except around fixed points.
func (s *Solution) moveToDatum(origin, axis string, fixed []string) {
	o, okO := s.places[origin]
	a, okA := s.places[axis]
	if !okO || !okA || o.block != a.block || origin == axis {
		return
	}
	staying := map[int]bool{}
	for _, p := range fixed {
		if place, ok := s.places[p]; ok && place.block != o.block {
			staying[place.block] = true
		}
	}
	zero := s.XY[origin]
	along := minus(s.XY[axis], zero)
	length := orOne(size(along))
	cos, sin := along[0]/length, along[1]/length
	turn := func(d vector) vector { return vector{cos*d[0] + sin*d[1], -sin*d[0] + cos*d[1]} }
	members := make([][]string, len(s.blocks))
	for p, place := range s.places {
		if staying[place.block] {
			continue
		}
		s.XY[p] = turn(minus(s.XY[p], zero))
		members[place.block] = append(members[place.block], p)
	}
	for block, cov := range s.blocks {
		if staying[block] {
			continue
		}
		n := cov.SymmetricDim()
		data := make([]float64, n*n)
		for i := range n {
			for j := range n {
				data[i*n+j] = cov.At(i, j)
			}
		}
		// the same linear change for the rows and, after transposing, for the columns
		for range 2 {
			changed := make([]float64, n*n)
			for _, p := range members[block] {
				row, xy := s.places[p].row, s.XY[p]
				for j := range n {
					at := func(row int) vector { return vector{data[row*n+j], data[(row+1)*n+j]} }
					d := turn(at(row))
					if block == o.block {
						shift, end := turn(at(o.row)), turn(at(a.row))
						// moving the axis point sideways turns everything the other way
						angle := (end[1] - shift[1]) / length
						d = plus(minus(d, shift), vector{xy[1] * angle, -xy[0] * angle})
					}
					changed[j*n+row], changed[j*n+row+1] = d[0], d[1]
				}
			}
			data = changed
		}
		s.blocks[block] = mat.NewSymDense(n, data)
	}
}
