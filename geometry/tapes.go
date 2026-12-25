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
	sameEnd    = 100.0  // mm along the wall; nearer to its end counts as there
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
	explained  bool       // a drawing or a statement gives the other value
	off        float64    // mm from the measured value to the middle of the wall
}

// taped is a thickness somebody measured across a wall at one place.
type taped struct {
	id           string
	at           string // a point of the wall
	value, sigma float64
}

// wallSides are the ends of both faces. A face can be longer than the wall, where another wall joins.
type wallSides struct{ near, far [2]string }

func (m *model) wallSides(wall *building.Wall) wallSides {
	near, far := m.face(wall.Faces[0]), m.face(wall.Faces[1])
	// the faces run in opposite directions
	return wallSides{[2]string{near[0], near[len(near)-1]}, [2]string{far[len(far)-1], far[0]}}
}

func (s wallSides) all() []string { return slices.Concat(s.near[:], s.far[:]) }

// weights are how much each of the four ends says about the thickness at a place, and the direction across the wall.
func (s wallSides) weights(xy func(string) Point2, place Point2) (n Point2, weights [4]float64) {
	start, end := xy(s.far[0]), xy(s.far[1])
	u := plane.Unit(start, end)
	share := func(p, q string) float64 {
		a, b := xy(p).Sub(start).Dot(u), xy(q).Sub(start).Dot(u)
		if math.Abs(b-a) < 1 {
			return 0
		}
		return (place.Sub(start).Dot(u) - a) / (b - a)
	}
	i, j := share(s.near[0], s.near[1]), share(s.far[0], s.far[1])
	return plane.Left(u), [4]float64{1 - i, i, j - 1, -j}
}

// apart is the thickness at a place along the wall.
func (s wallSides) apart(xy func(string) Point2, place Point2) float64 {
	n, weights := s.weights(xy, place)
	sum := 0.0
	for i, p := range s.all() {
		sum += weights[i] * xy(p).Sub(xy(s.far[0])).Dot(n)
	}
	return math.Abs(sum)
}

// acrossWall sorts what was said about the thickness of a wall: what was measured, whichever way, and the rest.
func (w *work) acrossWall(wall *building.Wall, sides wallSides) (measured, others []taped, told map[string]bool) {
	told = map[string]bool{}
	for _, o := range w.b.WallObservations(wall.ID) {
		if o.Kind != observation.Thickness {
			continue
		}
		at := o.At
		if opening := w.b.Opening(at); opening != nil {
			at = opening.Jambs.Inside[0]
		}
		value, sigma, ok := w.plastered(wall, o)
		if !ok || !w.known(at) {
			continue
		}
		t := taped{o.ID, at, value, sigma}
		if o.Provenance() == observation.Survey {
			measured = append(measured, t)
			continue
		}
		others, told[o.ID] = append(others, t), o.Provenance() == observation.Assumed
	}
	for _, o := range w.b.Observations {
		if o.Kind != observation.Distance || o.Provenance() != observation.Survey || o.Reference == "structural" {
			continue
		}
		for i, p := range sides.near {
			if o.From == p && o.To == sides.far[i] || o.To == p && o.From == sides.far[i] {
				measured = append(measured, taped{o.ID, p, o.Value.Number(), o.Sigma})
			}
		}
	}
	return measured, others, told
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
	sides := w.wallSides(shape.wall)
	if !w.known(sides.all()...) || sides.far[0] == sides.far[1] {
		return nil
	}
	measured, others, told := w.acrossWall(shape.wall, sides)
	if len(measured) == 0 {
		return nil
	}
	drawn := map[string]*observation.Observation{}
	for _, o := range w.b.Observations {
		if o.Kind == observation.Coordinate && o.Provenance() != observation.Survey {
			drawn[o.At] = o
		}
	}
	shown := drawnWall(sides, drawn)
	limit := func(t taped, sigma float64) float64 {
		return max(contradict*t.sigma, min(muchOff, contradict*math.Hypot(t.sigma, sigma)))
	}
	drawnOtherwise := func(t taped) bool {
		return shown != nil && math.Abs(shown.at(t.at, t.value)-t.value) > limit(t, shown.sigma)
	}
	// a statement is about the whole wall; it fits a wall that is drawn thinner at one end when it does at its own place
	statedOtherwise := func(t, o taped) bool {
		value := o.value
		if shown != nil {
			value += shown.at(t.at, value) - shown.at(o.at, value)
		}
		return math.Abs(value-t.value) > limit(t, o.sigma)
	}
	contradicted := false
	var redrawn []taped
	for _, t := range measured {
		if drawnOtherwise(t) {
			redrawn = append(redrawn, t)
		}
		contradicted = contradicted || slices.ContainsFunc(others, func(o taped) bool { return statedOtherwise(t, o) })
	}
	if len(redrawn) == 0 && !contradicted {
		return nil
	}

	var result *ThicknessConflict
	worst := 0.0
	along := func(p string) float64 { return min(max(shape.along(w.xy[p]), shape.from), shape.to) }
	for _, at := range []float64{shape.from, shape.to} {
		here := func(t taped) bool { return math.Abs(along(t.at)-at) < sameEnd }
		if slices.ContainsFunc(measured, here) {
			continue
		}
		// the corner at this end; where another wall joins, that is one of the shorter face
		end := slices.MinFunc(sides.all(), func(p, q string) int {
			return cmp.Compare(math.Abs(shape.along(w.xy[p])-at), math.Abs(shape.along(w.xy[q])-at))
		})
		thickness := shape.thickness(at)
		nearest := slices.MinFunc(measured, func(a, b taped) int {
			return cmp.Compare(math.Abs(a.value-thickness), math.Abs(b.value-thickness))
		})
		carried, carries := w.carriedOn(shape, measured, at)
		away := func(value float64) float64 {
			off := math.Abs(value - nearest.value)
			if carries {
				off = min(off, math.Abs(value-carried))
			}
			return off
		}
		off := away(thickness)
		sigma := 0.0
		if shown != nil {
			sigma = shown.sigma
		}
		// A statement that agrees with the drawing can pull this end towards the measured value. What both say counts
		// then, unless measurements speak against it. One that is nearer to the measured value supports that instead.
		agrees := shown != nil && slices.ContainsFunc(others, func(o taped) bool {
			fromDrawing := math.Abs(o.value - shown.at(o.at, o.value))
			return told[o.id] && fromDrawing <= limit(o, shown.sigma) && fromDrawing < math.Abs(o.value-nearest.value)
		})
		if off <= limit(nearest, sigma) && !agrees {
			continue
		}
		says, unsure := w.measuredAt(shape.wall, sides, end)
		atLeast := 0.0
		if agrees {
			if value := shown.at(end, thickness); math.Abs(says-value) <= contradict*unsure && away(value) > off {
				off = away(value)
				atLeast = off / 2 // the middle of the wall lies between the two
			}
		}
		measuredSo := math.Abs(says-nearest.value) > contradict*math.Hypot(unsure, nearest.sigma) &&
			math.Abs(says-thickness) < math.Abs(says-nearest.value) && math.Abs(says-thickness) <= max(muchOff, contradict*unsure)
		if off <= limit(nearest, sigma) || off <= worst || measuredSo {
			continue
		}
		c := &ThicknessConflict{Wall: shape.wall.ID, Point: end, Measured: nearest.value, provenance: w.weakest(sides.all()...)}
		if c.provenance == observation.Survey {
			c.provenance = observation.Plan // the corners were measured, but not against each other
		}
		// what gives this end its thickness: of the values given for it the one that comes nearest.
		// A statement counts only at the end it was made for.
		give := func(value, sigma float64, stated bool) {
			if math.Abs(value-nearest.value) > limit(nearest, sigma) && (!c.explained || math.Abs(value-thickness) < math.Abs(c.Other-thickness)) {
				c.Other, c.Told, c.explained = value, stated, true
			}
		}
		for _, o := range others {
			if shown == nil || here(o) {
				give(o.value, o.sigma, told[o.id])
			}
		}
		if shown != nil {
			value := shown.at(end, thickness)
			give(value, shown.sigma, drawn[end].Provenance() == observation.Assumed &&
				slices.ContainsFunc(others, func(o taped) bool { return told[o.id] && math.Abs(o.value-value) < 1 }))
		}
		if c.Told {
			c.provenance = observation.Assumed
		}
		c.off = max(math.Abs(mean-nearest.value), atLeast)
		worst, result = off, c
	}
	if result == nil {
		return nil
	}
	for _, t := range redrawn {
		at, ok := w.withoutTape(shape.wall, sides, t)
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

// beyond tells for a point on which side of a wall it lies: true for that of the second face. What belongs to one of
// the two faces or their rooms lies on its side, however crooked the wall is; for the rest its place decides, the drawn
// one where there is one: a measurement may have moved the end of a wall that joins here through this one.
func (w *work) beyond(wall *building.Wall, sides wallSides) func(point string) bool {
	belongs := [2]map[string]bool{}
	for i, f := range wall.Faces {
		belongs[i] = map[string]bool{}
		for _, p := range w.face(f) {
			belongs[i][p] = true
		}
		if room := w.b.Room(f.Room); room != nil {
			for _, p := range w.corners(room.Boundary) {
				belongs[i][p] = true
			}
		}
	}
	drawn := map[string]Point2{}
	for _, o := range w.b.Observations {
		if o.Kind == observation.Coordinate {
			drawn[o.At] = Point2{o.Value[0], o.Value[1]}
		}
	}
	at := func(p string) Point2 { return w.plan.XY[p] }
	a, b := plane.Mid(at(sides.near[0]), at(sides.far[0])), plane.Mid(at(sides.near[1]), at(sides.far[1]))
	n := plane.Left(plane.Unit(a, b))
	middle := plane.Mid(at(sides.far[0]), at(sides.far[1]))
	return func(p string) bool {
		if belongs[0][p] != belongs[1][p] {
			return belongs[1][p]
		}
		place, known := drawn[p]
		if !known {
			place = at(p)
		}
		return place.Sub(a).Dot(n)*middle.Sub(a).Dot(n) > 0
	}
}

// measuredAt is how thick an end is by measurements alone, and how sure that is.
// What lies on one side of the wall is taken as it is drawn, but the two sides may have moved apart and turned against
// each other: just that is what the thickness is about.
func (w *work) measuredAt(wall *building.Wall, sides wallSides, end string) (thickness, sigma float64) {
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
	points := sides.all()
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
	for _, e := range rows {
		if !slices.ContainsFunc(e.Points, func(p string) bool { return !seen[p] }) {
			used = append(used, e)
		}
	}
	placed := map[string]*observation.Observation{}
	for _, o := range w.b.Observations {
		if o.Kind == observation.Coordinate {
			placed[o.At] = o
		}
	}
	before := solve.NewSolution()
	covariance := mat.NewSymDense(2*len(points), nil)
	beyond := w.beyond(wall, sides)
	n, _ := sides.weights(func(p string) Point2 { return w.plan.XY[p] }, w.plan.XY[end])
	shift, turn := make([]float64, 2*len(points)), make([]float64, 2*len(points))
	for i, p := range points {
		before.XY[p] = w.plan.XY[p]
		sigma := shifted
		if o := placed[p]; o != nil {
			before.XY[p], sigma = [2]float64{o.Value[0], o.Value[1]}, o.Sigma
		}
		covariance.SetSym(2*i, 2*i, sigma*sigma)
		covariance.SetSym(2*i+1, 2*i+1, sigma*sigma)
		if beyond(p) {
			d := Point2(before.XY[p]).Sub(before.XY[sides.near[0]])
			shift[2*i], shift[2*i+1] = n[0], n[1]
			turn[2*i], turn[2*i+1] = -d[1], d[0]
		}
	}
	size := 2 * len(points)
	covariance.SymRankOne(covariance, shifted*shifted, mat.NewVecDense(size, shift))
	covariance.SymRankOne(covariance, turned*turned, mat.NewVecDense(size, turn))
	before.AddBlock(points, covariance)
	after := before.Taking(used)

	at := func(p string) Point2 { return after.XY[p] }
	n, weights := sides.weights(at, at(end))
	var gradient [][2]float64
	for _, k := range weights {
		gradient = append(gradient, [2]float64{k * n[0], k * n[1]})
	}
	return sides.apart(at, at(end)), after.Propagate(sides.all(), gradient)
}

// withoutTape is how thick the wall would be at a place where it was measured, by everything else that is known of the
// rooms beside it, except what was measured across the wall.
func (w *work) withoutTape(wall *building.Wall, sides wallSides, t taped) (float64, bool) {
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
	beyond := w.beyond(wall, sides)
	part := &solve.Problem{Origin: w.problem.Origin, XAxis: w.problem.XAxis}
	for _, p := range w.problem.Points {
		if near[p] {
			part.Points = append(part.Points, p)
		}
	}
	known := [2]bool{}
	for _, e := range w.problem.Equations {
		if !all(e.Points) {
			continue
		}
		if e.Source == solve.Survey && len(e.Points) > 0 {
			first := beyond(e.Points[0])
			if slices.ContainsFunc(e.Points, func(p string) bool { return beyond(p) != first }) {
				continue
			}
			known[index(first)] = true
		}
		part.Equations = append(part.Equations, e)
	}
	if !known[0] || !known[1] {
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
	for _, p := range slices.Concat([]string{t.at}, sides.near[:], sides.far[:]) {
		if _, ok := solution.XY[p]; !ok {
			return 0, false
		}
	}
	at := func(p string) Point2 { return solution.XY[p] }
	return sides.apart(at, at(t.at)), true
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
func drawnWall(sides wallSides, drawn map[string]*observation.Observation) *wallAsDrawn {
	w := &wallAsDrawn{ends: sides.near}
	for _, p := range sides.all() {
		if drawn[p] == nil {
			return nil
		}
		w.sigma = max(w.sigma, drawn[p].Sigma*math.Sqrt2)
	}
	place := func(p string) Point2 { return Point2{drawn[p].Value[0], drawn[p].Value[1]} }
	start := place(sides.far[0])
	if plane.Dist(start, place(sides.far[1])) < 1 {
		return nil
	}
	u := plane.Unit(start, place(sides.far[1]))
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
