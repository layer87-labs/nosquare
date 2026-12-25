package geometry

import (
	"cmp"
	"math"
	"slices"

	"gonum.org/v1/gonum/mat"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

const (
	contradict = 2.5    // sigma; further off than this is a contradiction
	muchOff    = 30.0   // mm; from here on also with a rough drawing
	shifted    = 1000.0 // mm; how far two sides of a wall may have moved against each other when nobody measured it
	turned     = 0.3    // rad; the same for the angle between them
	maxTied    = 100    // points that are asked for what they say about one wall
)

// ThicknessConflict is a wall whose thickness was measured at one place, while at another only a drawing or a statement
// says something, and that contradicts the measurement. The wall may really be like that; nobody knows before
// somebody measures there.
type ThicknessConflict struct {
	Wall            string
	Observations    []string // the measurements
	Point           string   // where to measure
	Measured, Other float64  // mm
	Told            bool     // the other value was stated by somebody, not drawn

	provenance Provenance // of the other value
	off        float64    // mm from the measured value to the middle of the wall
}

// taped is a thickness somebody measured across a wall at one place.
type taped struct {
	id           string
	at           string // an end of the first face, or another point of the wall
	value, sigma float64
}

// wallEnds are the two ends of the first face, each with the point across from it.
type wallEnds struct{ near, far [2]string }

func (m *model) wallEnds(wall *building.Wall) wallEnds {
	near, far := m.face(wall.Faces[0]), m.face(wall.Faces[1])
	// the faces run in opposite directions
	return wallEnds{[2]string{near[0], near[len(near)-1]}, [2]string{far[len(far)-1], far[0]}}
}

// place names a point by the end of the first face it belongs to, if any.
func (e wallEnds) place(point string) string {
	if i := slices.Index(e.far[:], point); i >= 0 {
		return e.near[i]
	}
	return point
}

// acrossWall sorts what was said about the thickness of a wall: what was measured, whichever way, and the rest.
func (w *work) acrossWall(wall *building.Wall, ends wallEnds) (measured []taped, others []*observation.Observation) {
	for _, o := range w.b.WallObservations(wall.ID) {
		if o.Kind != observation.Thickness {
			continue
		}
		if o.Provenance() != observation.Survey {
			others = append(others, o)
			continue
		}
		at := o.At
		if opening := w.b.Opening(at); opening != nil {
			at = opening.Jambs.Inside[0]
		}
		if value, sigma, ok := w.plastered(wall, o); ok {
			measured = append(measured, taped{o.ID, ends.place(at), value, sigma})
		}
	}
	for _, o := range w.b.Observations {
		if o.Kind != observation.Distance || o.Provenance() != observation.Survey || o.Reference == "structural" {
			continue
		}
		for i, p := range ends.near {
			if o.From == p && o.To == ends.far[i] || o.To == p && o.From == ends.far[i] {
				measured = append(measured, taped{o.ID, p, o.Value.Number(), o.Sigma})
			}
		}
	}
	return measured, others
}

// plastered is a thickness with the plaster on both sides.
func (m *model) plastered(wall *building.Wall, o *observation.Observation) (value, sigma float64, ok bool) {
	value, sigma = o.Value.Number(), o.Sigma
	if o.Reference == "structural" {
		plaster, ok := m.plaster(wall, bothSides)
		return value + plaster.value, math.Hypot(sigma, plaster.sigma), ok
	}
	return value, sigma, true
}

// thicknessConflict is nil unless a measured thickness is contradicted by a drawing or a statement, and an end of the
// wall is there only by them.
func (w *work) thicknessConflict(shape *wallShape, mean float64) *ThicknessConflict {
	wall := shape.wall
	ends := w.wallEnds(wall)
	if !w.known(slices.Concat(ends.near[:], ends.far[:])...) || ends.far[0] == ends.far[1] {
		return nil
	}
	measured, others := w.acrossWall(wall, ends)
	if len(measured) == 0 {
		return nil
	}
	drawn := map[string]*observation.Observation{}
	for _, o := range w.b.Observations {
		if o.Kind == observation.Coordinate && o.Provenance() != observation.Survey {
			drawn[o.At] = o
		}
	}
	shown := drawnWall(ends, drawn)
	limit := func(t taped, sigma float64) float64 {
		return max(contradict*t.sigma, min(muchOff, contradict*math.Hypot(t.sigma, sigma)))
	}
	drawnOtherwise := func(t taped) bool {
		return shown != nil && math.Abs(shown.at(t.at, t.value)-t.value) > limit(t, shown.sigma)
	}
	// a statement is about the whole wall; it fits a wall that is drawn thinner at one end when it does at its own place
	statedOtherwise := func(t taped, o *observation.Observation) bool {
		value, sigma, ok := w.plastered(wall, o)
		if shown != nil {
			value += shown.at(t.at, value) - shown.at(ends.place(o.At), value)
		}
		return ok && math.Abs(value-t.value) > limit(t, sigma)
	}
	contradicted := false
	var redrawn []taped
	for _, t := range measured {
		if drawnOtherwise(t) {
			redrawn = append(redrawn, t)
		}
		contradicted = contradicted || slices.ContainsFunc(others, func(o *observation.Observation) bool { return statedOtherwise(t, o) })
	}
	if len(redrawn) == 0 && !contradicted {
		return nil
	}

	var result *ThicknessConflict
	worst := 0.0
	for i, p := range ends.near {
		if slices.ContainsFunc(measured, func(t taped) bool { return t.at == p }) {
			continue
		}
		at := min(max(shape.along(w.xy[p]), shape.from), shape.to)
		thickness := shape.thickness(at)
		nearest := slices.MinFunc(measured, func(a, b taped) int {
			return cmp.Compare(math.Abs(a.value-thickness), math.Abs(b.value-thickness))
		})
		off := math.Abs(thickness - nearest.value)
		if carried, ok := w.carriedOn(shape, measured, at); ok {
			off = min(off, math.Abs(thickness-carried))
		}
		sigma := 0.0
		if shown != nil {
			sigma = shown.sigma
		}
		if off <= limit(nearest, sigma) || off <= worst || w.measuredAt(ends, i, off, nearest) {
			continue
		}
		c := &ThicknessConflict{Wall: wall.ID, Point: p, Measured: nearest.value, Other: thickness, provenance: w.weakest(p, ends.far[i])}
		if c.provenance == observation.Survey {
			c.provenance = observation.Plan // the corners were measured, but not against each other
		}
		if shown != nil {
			c.Other = shown.thick[i]
		}
		for _, o := range others {
			if value, _, ok := w.plastered(wall, o); ok && o.Provenance() == observation.Assumed && statedOtherwise(nearest, o) {
				c.Other, c.Told, c.provenance = value, true, observation.Assumed
			}
		}
		c.off = math.Abs(mean - nearest.value)
		worst, result = off, c
	}
	if result == nil {
		return nil
	}
	for _, t := range redrawn {
		at, ok := w.withoutTape(wall, ends, t)
		if ok && math.Abs(at-t.value) < math.Abs(shown.at(t.at, t.value)-t.value)/2 {
			return nil // the rooms were measured as well, and they show this wall rather than the drawn one
		}
	}
	for _, t := range measured {
		result.Observations = append(result.Observations, t.id)
	}
	return result
}

// carriedOn is the thickness at a place along the wall when it goes on changing as it does between the two places
// farthest apart at which it was measured, such as both sides of a door.
func (w *work) carriedOn(shape *wallShape, measured []taped, at float64) (float64, bool) {
	where := func(t taped) float64 { return shape.along(w.xy[t.at]) }
	order := func(a, b taped) int { return cmp.Compare(where(a), where(b)) }
	if slices.ContainsFunc(measured, func(t taped) bool { return !w.known(t.at) }) {
		return 0, false
	}
	first, last := slices.MinFunc(measured, order), slices.MaxFunc(measured, order)
	from, to := where(first), where(last)
	if to-from < 1 {
		return 0, false
	}
	return first.value + (at-from)/(to-from)*(last.value-first.value), true
}

// offLine is how far a point lies from the second face of a wall.
func offLine(xy map[string][2]float64, ends wallEnds, point string) float64 {
	p, a, b := Point2(xy[point]), Point2(xy[ends.far[0]]), Point2(xy[ends.far[1]])
	d, v := b.Sub(a), p.Sub(a)
	return math.Abs(d[0]*v[1]-d[1]*v[0]) / math.Hypot(d[0], d[1])
}

// beyond tells for a point on which side of the middle of a wall it lies: true for that of the second face.
func (w *work) beyond(ends wallEnds) func(point string) bool {
	a, b := Point2(w.plan.XY[ends.far[0]]), Point2(w.plan.XY[ends.far[1]])
	n := plane.Left(plane.Unit(a, b))
	side := func(p string) float64 { return Point2(w.plan.XY[p]).Sub(a).Dot(n) }
	half := (side(ends.near[0]) + side(ends.near[1])) / 4
	return func(p string) bool { return (side(p)-half)*half < 0 }
}

// measuredAt tells whether measurements alone say that an end differs by that much from what was measured elsewhere.
// What lies on one side of the wall is taken as it is drawn, but the two sides may have moved apart and turned against
// each other: just that is what the thickness is about.
func (w *work) measuredAt(ends wallEnds, end int, off float64, elsewhere taped) bool {
	var rows []solve.Equation
	with := map[string][]int{}
	for _, e := range w.problem.Equations {
		if e.Source == solve.Survey && e.Kind != solve.Coordinate || e.Source == solve.Straight {
			for _, p := range e.Points {
				with[p] = append(with[p], len(rows))
			}
			rows = append(rows, e)
		}
	}
	// what is tied to the wall by measurements, the nearest first
	points := slices.Concat(ends.near[:], ends.far[:])
	seen := map[string]bool{}
	for _, p := range points {
		seen[p] = true
	}
	for i := 0; i < len(points); i++ {
		for _, k := range with[points[i]] {
			for _, p := range rows[k].Points {
				if _, placed := w.plan.XY[p]; placed && !seen[p] && len(points) < maxTied {
					seen[p] = true
					points = append(points, p)
				}
			}
		}
	}
	var used []solve.Equation
	var ids []string
	for _, e := range rows {
		if !slices.ContainsFunc(e.Points, func(p string) bool { return !seen[p] }) {
			used, ids = append(used, e), append(ids, e.ID)
		}
	}
	placed := map[string]float64{}
	for _, o := range w.b.Observations {
		if o.Kind == observation.Coordinate {
			placed[o.At] = o.Sigma
		}
	}
	before := solve.NewSolution()
	covariance := mat.NewSymDense(2*len(points), nil)
	beyond, middle := w.beyond(ends), Point2(w.plan.XY[ends.near[0]])
	n := plane.Left(plane.Unit(Point2(w.plan.XY[ends.far[0]]), Point2(w.plan.XY[ends.far[1]])))
	shift, turn := make([]float64, 2*len(points)), make([]float64, 2*len(points))
	for i, p := range points {
		before.XY[p] = w.plan.XY[p]
		sigma, ok := placed[p]
		if !ok {
			sigma = shifted
		}
		covariance.SetSym(2*i, 2*i, sigma*sigma)
		covariance.SetSym(2*i+1, 2*i+1, sigma*sigma)
		if beyond(p) {
			d := Point2(w.plan.XY[p]).Sub(middle)
			shift[2*i], shift[2*i+1] = n[0], n[1]
			turn[2*i], turn[2*i+1] = -d[1], d[0]
		}
	}
	size := 2 * len(points)
	covariance.SymRankOne(covariance, shifted*shifted, mat.NewVecDense(size, shift))
	covariance.SymRankOne(covariance, turned*turned, mat.NewVecDense(size, turn))
	before.AddBlock(points, covariance)
	after := before.With(used, ids)

	sigma := after.Propagate([]string{ends.near[end], ends.far[end]}, [][2]float64{n, {-n[0], -n[1]}})
	return off > contradict*math.Hypot(sigma, elsewhere.sigma)
}

// withoutTape is how thick the wall would be at a place where it was measured, by everything else that is known of the
// rooms beside it, except what was measured across the wall.
func (w *work) withoutTape(wall *building.Wall, ends wallEnds, t taped) (float64, bool) {
	near := map[string]bool{w.problem.Origin: true, w.problem.XAxis: true, t.at: true}
	for _, f := range wall.Faces {
		for _, p := range w.face(f) {
			near[p] = true
		}
	}
	for _, f := range wall.Faces {
		if room := w.b.Room(f.Room); room != nil {
			for _, p := range w.corners(room.Boundary) {
				near[p] = true
			}
		}
	}
	all := func(points []string) bool {
		return !slices.ContainsFunc(points, func(p string) bool { return !near[p] })
	}
	beyond := w.beyond(ends)
	part := &solve.Problem{Origin: w.problem.Origin, XAxis: w.problem.XAxis}
	for _, p := range w.problem.Points {
		if near[p] {
			part.Points = append(part.Points, p)
		}
	}
	sides := [2]bool{}
	for _, e := range w.problem.Equations {
		if !all(e.Points) {
			continue
		}
		if e.Source == solve.Survey && len(e.Points) > 0 {
			first := beyond(e.Points[0])
			if slices.ContainsFunc(e.Points, func(p string) bool { return beyond(p) != first }) {
				continue
			}
			sides[index(first)] = true
		}
		part.Equations = append(part.Equations, e)
	}
	if !sides[0] || !sides[1] {
		return 0, false
	}
	for _, r := range w.problem.Rings {
		if all(r) {
			part.Rings = append(part.Rings, r)
		}
	}
	for _, s := range w.problem.Sides {
		if all(s) {
			part.Sides = append(part.Sides, s)
		}
	}
	for _, d := range w.problem.Doors {
		if all(d[:]) {
			part.Doors = append(part.Doors, d)
		}
	}
	solution, err := w.options.Solver.Solve(w.ctx, part)
	if err != nil {
		return 0, false // this is only about a label; an end of the context stops the work elsewhere
	}
	for _, p := range []string{t.at, ends.far[0], ends.far[1]} {
		if _, ok := solution.XY[p]; !ok {
			return 0, false
		}
	}
	return offLine(solution.XY, ends, t.at), true
}

func index(second bool) int {
	if second {
		return 1
	}
	return 0
}

// wallAsDrawn is what the corners of a wall say about its thickness, before anything is adjusted.
type wallAsDrawn struct {
	ends  [2]string  // of the first face
	thick [2]float64 // there
	along [2]float64 // where the ends lie along the second face
	sigma float64    // of a thickness
	where func(point string) (along float64, known bool)
}

// drawnWall is nil when a corner has no place of its own.
func drawnWall(ends wallEnds, drawn map[string]*observation.Observation) *wallAsDrawn {
	w := &wallAsDrawn{ends: ends.near}
	for _, p := range slices.Concat(ends.far[:], ends.near[:]) {
		if drawn[p] == nil {
			return nil
		}
		w.sigma = max(w.sigma, drawn[p].Sigma*math.Sqrt2)
	}
	place := func(p string) Point2 { return Point2{drawn[p].Value[0], drawn[p].Value[1]} }
	start := place(ends.far[0])
	if plane.Dist(start, place(ends.far[1])) < 1 {
		return nil
	}
	u := plane.Unit(start, place(ends.far[1]))
	w.where = func(p string) (float64, bool) {
		if drawn[p] == nil {
			return 0, false
		}
		return place(p).Sub(start).Dot(u), true
	}
	for i, p := range w.ends {
		w.thick[i] = math.Abs(place(p).Sub(start).Dot(plane.Left(u)))
		w.along[i], _ = w.where(p)
	}
	return w
}

// at is the drawn thickness at a point of the wall. When nobody knows where that is, it is that of the end which fits a
// measured value better.
func (w *wallAsDrawn) at(point string, measured float64) float64 {
	if i := slices.Index(w.ends[:], point); i >= 0 {
		return w.thick[i]
	}
	from, to := w.along[0], w.along[1]
	if along, ok := w.where(point); ok && math.Abs(to-from) > 1 {
		t := min(max((along-from)/(to-from), 0), 1)
		return w.thick[0] + t*(w.thick[1]-w.thick[0])
	}
	if math.Abs(w.thick[1]-measured) < math.Abs(w.thick[0]-measured) {
		return w.thick[1]
	}
	return w.thick[0]
}
