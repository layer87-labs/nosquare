package geometry

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

const (
	anchorPrefix = "anchor:" // equations that hold the points of the house
	anchorSigma  = 0.5
	guessSigma   = 5000.0 // of a start value: far too weak to move anything that was measured
	fenceLine    = 20.0   // a point declared on a line outside may leave it by about this much
	tieSigma     = 1e6    // of a height that nothing ties to the house
	samePlace    = 300.0  // two possible places closer than this are one
	unlikely     = 100.0  // squared misfit in sigma from which on a place is excluded by the other measurements
	startFrom    = 12     // the best measurements of a point give its start; all of them decide on the result
	inHouse      = 100.0  // mm inside the outline: not a place in the garden
)

// plot is what is known about the places around the house.
type plot struct {
	*building.Plot
	plan     *solve.Solution
	from     []string           // points of the house it was measured from
	base     float64            // uncertainty of the points of the house that were used
	terrain  map[string]float64 // measured heights of the surface, also at points of the house
	sigmas   map[string]float64
	rough    map[string]float64    // uncertainty of points of which only estimates are known, as it was given
	levels   map[string]Provenance // who tells the height
	steps    []step
	vague    []vague
	shown    []Point3 // the heights that shape the terrain
	graded   []*graded
	changes  []*change
	surface  *plane.Surface
	house    []plane.Ring // its plan where it stands in the terrain
	measured bool         // at least one height was

	residuals []solve.Residual // of the heights
}

// locus is where a point can be because of one measurement: a circle, a line, or a place.
type locus struct {
	kind   solve.Kind
	centre Point2
	u      Point2  // of a line through centre
	radius float64 // of a circle
	sigma  float64
}

func (l locus) misfit(p Point2) float64 {
	d := 0.0
	switch l.kind {
	case solve.Distance:
		d = plane.Dist(p, l.centre) - l.radius
	case solve.Offset:
		d = l.u.Cross(p.Sub(l.centre))
	default:
		d = plane.Dist(p, l.centre)
	}
	return d * d / (l.sigma * l.sigma)
}

// meet returns the places that two measurements allow. Circles that miss each other by an error meet in between.
func (l locus) meet(o locus) []Point2 {
	switch {
	case l.kind == solve.Coordinate:
		return []Point2{l.centre}
	case o.kind == solve.Coordinate:
		return []Point2{o.centre}
	case l.kind == solve.Offset && o.kind == solve.Offset:
		turn := l.u.Cross(o.u)
		if math.Abs(turn) < 0.02 {
			return nil
		}
		return []Point2{l.centre.Add(o.centre.Sub(l.centre).Cross(o.u)/turn, l.u)}
	case l.kind == solve.Distance && o.kind == solve.Offset:
		return o.meet(l)
	case l.kind == solve.Offset:
		foot := l.centre.Add(o.centre.Sub(l.centre).Dot(l.u), l.u)
		half := math.Sqrt(max(o.radius*o.radius-math.Pow(plane.Dist(foot, o.centre), 2), 0))
		return []Point2{foot.Add(half, l.u), foot.Add(-half, l.u)}
	}
	d := plane.Dist(l.centre, o.centre)
	if d < 1 {
		return nil
	}
	u := plane.Unit(l.centre, o.centre)
	along := (l.radius*l.radius - o.radius*o.radius + d*d) / (2 * d)
	high := math.Sqrt(max(l.radius*l.radius-along*along, 0))
	foot := l.centre.Add(along, u)
	return []Point2{foot.Add(high, plane.Left(u)), foot.Add(-high, plane.Left(u))}
}

// loci are the measurements of a point whose other points have a place.
func loci(id string, on []string, rows []*observation.Observation, placed map[string]Point2) []locus {
	var found []locus
	has := func(points ...string) bool {
		return !slices.ContainsFunc(points, func(p string) bool { _, ok := placed[p]; return !ok })
	}
	for _, o := range rows {
		sigma := math.Hypot(o.Sigma, 10) // the places it counts from are only rough yet
		switch o.Kind {
		case observation.Distance:
			for _, ends := range [][2]string{{o.From, o.To}, {o.To, o.From}} {
				if ends[0] == id && ends[1] != id && has(ends[1]) {
					found = append(found, locus{kind: solve.Distance, centre: placed[ends[1]], radius: o.Value.Number(), sigma: sigma})
				}
			}
		case observation.Coordinate:
			if o.At == id && len(o.Value) >= 2 {
				found = append(found, locus{kind: solve.Coordinate, centre: Point2{o.Value[0], o.Value[1]}, sigma: sigma})
			}
		case observation.Offset:
			if o.At != id || len(o.Chord) != 2 || !has(o.Chord...) {
				continue
			}
			a := placed[o.Chord[0]]
			u := plane.Unit(a, placed[o.Chord[1]])
			beside := a.Add(o.Value.Number(), plane.Left(u))
			if o.AlongKnown {
				found = append(found, locus{kind: solve.Coordinate, centre: beside.Add(o.Along, u), sigma: sigma})
			} else {
				found = append(found, locus{kind: solve.Offset, centre: beside, u: u, sigma: sigma})
			}
		}
	}
	if len(on) == 2 && has(on...) {
		found = append(found, locus{kind: solve.Offset, centre: placed[on[0]], u: plane.Unit(placed[on[0]], placed[on[1]]), sigma: fenceLine})
	}
	return found
}

// guess finds the most likely place of a point and tells whether another one is as good.
func (w *work) guess(on []string, loci []locus, placed map[string]Point2) (at Point2, ambiguous, ok bool) {
	type candidate struct {
		at     Point2
		misfit float64
		house  bool
	}
	var all []candidate
	add := func(p Point2) {
		c := candidate{at: p}
		for _, l := range loci {
			c.misfit += l.misfit(p)
		}
		if len(on) == 2 && placed != nil { // between the two, not beyond them
			a, b := placed[on[0]], placed[on[1]]
			if along := p.Sub(a).Dot(plane.Unit(a, b)); along < -samePlace || along > plane.Dist(a, b)+samePlace {
				c.misfit += unlikely
			}
		}
		c.house = w.insideHouse(p)
		all = append(all, c)
	}
	best := slices.SortedStableFunc(slices.Values(loci), func(a, b locus) int { return cmp.Compare(a.sigma, b.sigma) })
	best = best[:min(len(best), startFrom)]
	for i, l := range best {
		if l.kind == solve.Coordinate {
			add(l.centre)
		}
		for _, o := range best[:i] {
			for _, p := range o.meet(l) {
				add(p)
			}
		}
	}
	if len(all) == 0 {
		return Point2{}, false, false
	}
	slices.SortStableFunc(all, func(a, b candidate) int {
		if fits := cmp.Compare(btoi(a.misfit >= unlikely), btoi(b.misfit >= unlikely)); fits != 0 {
			return fits
		}
		if a.misfit < unlikely { // both possible: the one in the garden
			if place := cmp.Compare(btoi(a.house), btoi(b.house)); place != 0 {
				return place
			}
		}
		return cmp.Or(cmp.Compare(r1(a.misfit), r1(b.misfit)), a.at.Round().Compare(b.at.Round()))
	})
	first := all[0]
	for _, c := range all[1:] {
		if plane.Dist(c.at, first.at) > samePlace && c.misfit < unlikely && !c.house && c.misfit < first.misfit+9 {
			return first.at, true, true
		}
	}
	return first.at, false, true
}

// onlyGuessTells reports whether two places fit what was measured of a point, and nothing but an estimate picks one of them.
// Two places that a measurement cannot tell apart are one.
func (w *work) onlyGuessTells(x *building.Point, rows []*observation.Observation, placed map[string]Point2) bool {
	measured := slices.DeleteFunc(slices.Clone(rows), func(o *observation.Observation) bool { return o.Source == "assumption" })
	if len(measured) == len(rows) {
		return false
	}
	found := loci(x.ID, x.On, measured, placed)
	one, ambiguous, _ := w.guess(x.On, found, placed)
	if !ambiguous {
		return false
	}
	var other Point2
	for i, l := range found {
		for _, o := range found[:i] {
			for _, p := range o.meet(l) {
				if plane.Dist(p, one) > plane.Dist(other, one) || other == (Point2{}) {
					other = p
				}
			}
		}
	}
	between, here := one.Add(plane.Dist(one, other)/2, plane.Unit(one, other)), 0.0
	for _, l := range found {
		here += l.misfit(between) - l.misfit(one)
	}
	return here > 1
}

func btoi(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (w *work) insideHouse(p Point2) bool {
	for _, s := range w.b.Storeys {
		for _, ring := range w.outlines[s.ID] {
			if _, distance := ring.Nearest(p); distance > inHouse && ring.Contains(p) {
				return true
			}
		}
	}
	return false
}

// plotPoints is sitePoints as a step: a defect there costs the plot and everything on it, and the house stands.
func (w *work) plotPoints() (wrong error) {
	xy, provenance := maps.Clone(w.xy), maps.Clone(w.pointProvenance)
	if !w.step(PlotStep, func() { wrong = w.sitePoints() }) {
		w.plot, w.xy, w.pointProvenance, w.plotLost = nil, xy, provenance, true
	}
	return cmp.Or(wrong, w.Err())
}

// sitePoints places the points of the plot. The house is finished by then and does not move.
func (w *work) sitePoints() error {
	if w.b.Plot == nil {
		return nil
	}
	p := &plot{Plot: w.b.Plot, plan: solve.NewSolution(), terrain: map[string]float64{}, sigmas: map[string]float64{}, levels: map[string]Provenance{}}
	placed := maps.Clone(w.xy)
	todo := slices.Clone(p.Points)
	guessed := map[string]Point2{}
	about := map[string][]*observation.Observation{}
	for _, o := range p.Observations {
		for _, id := range slices.Compact(slices.Sorted(slices.Values(o.Mentioned()))) {
			about[id] = append(about[id], o)
		}
	}
	var uncertain []string // one of two places, or measured from such a point
	for _, allowTwo := range []bool{false, true} {
		for progress := true; progress; {
			progress = false
			todo = slices.DeleteFunc(todo, func(x *building.Point) bool {
				if w.ctx.Err() != nil {
					return false
				}
				at, ambiguous, ok := w.guess(x.On, loci(x.ID, x.On, about[x.ID], placed), placed)
				if ok && !ambiguous {
					ambiguous = w.onlyGuessTells(x, about[x.ID], placed)
				}
				if !ok || ambiguous && !allowTwo {
					return false
				}
				if ambiguous {
					w.skip(x.ID, "plot_point_ambiguous", x.ID)
				}
				if allowTwo { // from what is certain it had no place
					uncertain = append(uncertain, x.ID)
				}
				placed[x.ID], guessed[x.ID], progress = at, at, true
				return true
			})
		}
	}
	if err := w.ctx.Err(); err != nil {
		return err
	}
	for _, x := range todo {
		w.skip(x.ID, "plot_point_unplaced", x.ID)
	}
	problem := &solve.Problem{Origin: w.b.Info.Datum.Point, XAxis: w.b.Info.Datum.XAxisTo}
	anchors := map[string]bool{}
	use := func(points ...string) bool {
		for _, q := range points {
			if _, ok := placed[q]; !ok {
				return false
			}
		}
		for _, q := range points {
			if _, outside := guessed[q]; !outside {
				anchors[q] = true
			}
		}
		return true
	}
	var equations []solve.Equation
	for _, x := range p.Points {
		if _, ok := guessed[x.ID]; !ok {
			continue
		}
		problem.Points = append(problem.Points, x.ID)
		if len(x.On) == 2 && use(x.On...) {
			equations = append(equations, solve.Equation{
				ID: onLinePrefix + x.ID, Kind: solve.Offset, Points: []string{x.ID, x.On[0], x.On[1]}, Sigma: fenceLine, Source: solve.Straight,
			})
		}
		equations = append(equations, solve.Equation{
			ID: defaultPrefix + x.ID, Kind: solve.Coordinate, Points: []string{x.ID}, Value: guessed[x.ID], Sigma: guessSigma, Source: solve.Default,
		})
	}
	for _, o := range p.Observations {
		e, problemFound := w.planEquation(o, nil)
		if problemFound != nil {
			w.skipped = append(w.skipped, *problemFound)
		}
		if e == nil || !use(e.Points...) {
			continue
		}
		equations = append(equations, *e)
		if o.Kind == observation.Offset && o.AlongKnown {
			along := *e
			along.Kind, along.Value = solve.Along, [2]float64{o.Along}
			equations = append(equations, along)
		}
	}
	if len(problem.Points) > 0 {
		p.from = slices.Sorted(maps.Keys(anchors))
		for _, q := range []string{problem.Origin, problem.XAxis} {
			use(q)
		}
		for _, q := range slices.Sorted(maps.Keys(anchors)) {
			problem.Points = append(problem.Points, q)
			problem.Equations = append(problem.Equations, solve.Equation{
				ID: anchorPrefix + q, Kind: solve.Coordinate, Points: []string{q}, Value: w.xy[q], Sigma: anchorSigma, Source: solve.Assumed,
			})
		}
		p.base = w.sigma(slices.Sorted(maps.Keys(anchors))...)
		problem.Equations = append(problem.Equations, equations...)
		found, err := w.options.Solver.Solve(w.ctx, problem)
		if err != nil {
			return err
		}
		p.plan = found
		for _, id := range uncertain {
			found.Determined[id] = false
		}
		for q := range guessed {
			if xy, ok := found.XY[q]; ok {
				w.xy[q] = Point2(xy).Round()
			}
		}
	}
	w.plot = p
	p.rough = estimated(p.plan, equations, w.b.Outside)
	return w.siteHeights()
}

// estimated is the uncertainty of points of which only rough places are known, from the origin or from a wall of the house.
// The solver holds every point a little so that its equations stay solvable, which would make such an estimate look more
// certain than it is.
func estimated(plan *solve.Solution, equations []solve.Equation, outside func(point string) bool) map[string]float64 {
	along := map[string]bool{} // rows that give a place beside a wall, not only a distance from it
	for _, e := range equations {
		along[e.ID] = along[e.ID] || e.Kind == solve.Along && !outside(e.Points[1]) && !outside(e.Points[2])
	}
	weights, tied := map[string]float64{}, map[string]bool{}
	for _, e := range equations {
		switch {
		case e.Source == solve.Default:
		case e.Kind == solve.Coordinate, e.Kind == solve.Offset && along[e.ID]:
			weights[e.Points[0]] += 1 / (e.Sigma * e.Sigma)
		case e.Kind == solve.Along && along[e.ID]: // the other half of the offset
		default:
			for _, q := range e.Points {
				tied[q] = true
			}
		}
	}
	rough := map[string]float64{}
	for id, weight := range weights {
		if !tied[id] && !plan.Determined[id] {
			rough[id] = 1 / math.Sqrt(weight)
		}
	}
	return rough
}

// siteHeights computes the height of the terrain at the points where it was measured.
func (w *work) siteHeights() error {
	p := w.plot
	p.graded = w.gradedAreas()
	p.changes = w.changedGround()
	defer w.surfaces()
	index := map[string]int{}
	var names []string
	variable := func(id string) int {
		if _, known := index[id]; !known {
			index[id] = len(names)
			names = append(names, id)
		}
		return index[id]
	}
	type row struct {
		id    string
		terms []solve.Term
		value float64
		sigma float64
		who   Provenance
	}
	var rows []row
	for _, o := range p.Observations {
		if o.Kind != observation.LevelTransfer {
			continue
		}
		unclear := false
		for _, id := range []string{o.To, o.From} {
			if xy, ok := w.xy[id]; ok && !w.heights.quantity(w.heightOf(id)).Determined {
				unclear = len(w.dated(id, xy, []*observation.Observation{o})) == 0 || unclear
			}
		}
		if unclear {
			continue
		}
		r := row{id: o.ID, value: o.Value.Number(), sigma: o.Sigma, who: o.Provenance()}
		for i, id := range []string{o.To, o.From} {
			sign := float64(1 - 2*i)
			v := w.heights.quantity(w.heightOf(id))
			if xy, ok := w.xy[id]; ok && !v.Determined {
				id = heightID(id, p.until(xy, o))
			}
			if v.Determined { // the house
				r.value -= sign * v.number()
				r.sigma = math.Hypot(r.sigma, v.uncertainty())
			} else {
				r.terms = append(r.terms, solve.Term{Index: variable(id), Factor: sign})
			}
		}
		slices.SortFunc(r.terms, func(a, b solve.Term) int { return cmp.Compare(a.Index, b.Index) })
		rows = append(rows, r)
	}
	if len(names) == 0 {
		return nil
	}
	if len(names) > w.options.MaxHeights {
		return tooManyHeights(len(names), w.options.MaxHeights)
	}
	ground := w.dims.number(w.b.Info.ID, "ground", 0)
	normal := solve.NewNormal(len(names))
	for i := range names {
		normal.Add([]solve.Term{{Index: i, Factor: 1 / tieSigma}}, ground/tieSigma)
	}
	scaled := make([][]solve.Term, len(rows))
	right := make([]float64, len(names))
	for i := range right {
		right[i] = ground / (tieSigma * tieSigma)
	}
	for i, r := range rows {
		for _, t := range r.terms {
			scaled[i] = append(scaled[i], solve.Term{Index: t.Index, Factor: t.Factor / r.sigma})
			right[t.Index] += t.Factor * r.value / (r.sigma * r.sigma)
		}
		normal.Add(scaled[i], r.value/r.sigma)
	}
	covariance, _, err := normal.Covariance(0)
	if err != nil {
		return err
	}
	x := make([]float64, len(names))
	for i := range x {
		for j, v := range right {
			x[i] += covariance.At(i, j) * v
		}
	}
	for i, id := range names {
		sigma := math.Sqrt(max(covariance.At(i, i), 0))
		if sigma > tieSigma/10 {
			id = pointOf(id)
			w.skip(id, "plot_height_loose", id)
			continue
		}
		p.terrain[id], p.sigmas[id], p.measured = r1(x[i]), r1(sigma), true
		for _, r := range rows {
			if slices.ContainsFunc(r.terms, func(t solve.Term) bool { return t.Index == i }) {
				p.levels[id] = observation.Weakest(cmp.Or(p.levels[id], r.who), r.who)
			}
		}
	}
	for i, r := range rows {
		left := r.value
		for _, t := range r.terms {
			left -= t.Factor * x[t.Index]
		}
		residual := solve.Residual{ID: r.id, Residual: left, Sigma: r.sigma, Assumed: r.who == observation.Assumed}
		if redundancy := solve.Redundancy(scaled[i], covariance); redundancy > minRedundancy {
			residual.Standardized = pointer(left / r.sigma / math.Sqrt(redundancy))
		}
		p.residuals = append(p.residuals, residual)
	}
	return nil
}

// heightOf is the height that a level transfer from or to an object counts from.
func (w *work) heightOf(id string) heightVar {
	switch {
	case w.b.Storey(id) != nil:
		return heightVar{level, id}
	case w.b.Room(id) != nil:
		return heightVar{line, id}
	}
	return heightVar{floor, id}
}

// terrainAt is the height of the surface at a point. Where it was not measured it follows from the measured points
// around, the closer the more.
// A height on the other side of a wall or bank says nothing.
func (p *plot) terrainAt(at Point2, known map[string]Point3, otherwise float64) float64 {
	if slices.ContainsFunc(p.steps, func(s step) bool { return s.high }) {
		near := map[string]Point3{}
		for id, q := range known {
			if !p.overStep(at, q.Plan()) {
				near[id] = q
			}
		}
		if len(near) > 0 {
			known = near
		}
	}
	sum, total := 0.0, 0.0
	for _, id := range slices.Sorted(maps.Keys(known)) {
		q := known[id]
		d := max(plane.Dist(at, q.Plan()), 1)
		weight := 1 / (d * d)
		sum, total = sum+weight*q[2], total+weight
	}
	if total == 0 {
		return otherwise
	}
	return r1(sum / total)
}
