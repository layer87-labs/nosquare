package geometry

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

const (
	relax          = 10.0 // an assumption is this much weaker once the same surface was measured
	looseHeight    = 1e-8
	datumSigma     = 0.01
	minRedundancy  = 0.01
	usualClearance = 2500.0 // clear height where none is known
)

// heightVar is an unknown height: the level of a storey, the reference line of a room, or the floor or ceiling at a
// point.
type heightVar struct{ kind, id string }

const (
	level   = "level"
	line    = "line"
	floor   = "floor"
	ceiling = "ceiling"
)

type heightTerm struct {
	v      heightVar
	factor float64
}

type heightRow struct {
	id      string // empty for rows that are no observation
	terms   []heightTerm
	value   float64
	sigma   float64
	assumed bool
}

type heights struct {
	values     map[heightVar]float64
	sigmas     map[heightVar]float64
	determined map[heightVar]bool
	residuals  []solve.Residual
	sources    map[heightVar][]*observation.Observation
	overridden map[string]bool // assumptions that a measurement made weaker
	skipped    []Skipped
}

func (h *heights) quantity(v heightVar) Quantity {
	if !h.determined[v] {
		return unknown()
	}
	return quantity(h.values[v], h.sigmas[v], observation.Dominant(h.sources[v]))
}

type heightEquations struct {
	*model
	xy   map[string][2]float64
	h    *heights
	rows []heightRow
	// surfaces that were measured on site: assumptions about them count less
	measured map[[2]string]bool
}

// solveHeights computes all heights at once; the problem is linear.
func (m *model) solveHeights(ctx context.Context, xy map[string][2]float64, limit int) (*heights, error) {
	e := &heightEquations{model: m, xy: xy, h: &heights{
		sources: map[heightVar][]*observation.Observation{}, overridden: map[string]bool{},
	}, measured: map[[2]string]bool{}}
	for _, o := range m.b.Observations {
		if o.Provenance() != observation.Survey {
			continue
		}
		room := m.roomOf[o.At]
		switch {
		case (o.Kind == observation.LevelReading || o.Kind == observation.Slope) && o.Target.Surface != "":
			e.measured[[2]string{o.Target.Room, o.Target.Surface}] = true
		case o.Kind == observation.HeightBelowLine && room != "":
			e.measured[[2]string{room, floor}] = true
		case o.Kind == observation.HeightAboveLine && room != "":
			e.measured[[2]string{room, ceiling}] = true
		}
	}
	datum := heightVar{level, m.b.Info.Datum.Storey}
	e.rows = append(e.rows, heightRow{terms: []heightTerm{{datum, 1}}, sigma: datumSigma, assumed: true})
	touched := map[string]bool{}
	for _, o := range m.b.Observations {
		if e.observation(o) {
			for _, p := range []string{o.At, o.From, o.To} {
				touched[p] = touched[p] || m.roomOf[p] != ""
			}
		}
	}
	e.interpolate(touched)
	return e.h, e.solve(ctx, limit)
}

func (e *heightEquations) add(o *observation.Observation, up, down heightVar, value, sigma float64) {
	e.rows = append(e.rows, heightRow{o.ID, []heightTerm{{up, 1}, {down, -1}}, value, sigma, o.Provenance() == observation.Assumed})
	source := o
	if sigma != o.Sigma {
		source = revalued(o, value, sigma)
	}
	e.h.sources[up] = append(e.h.sources[up], source)
	e.h.sources[down] = append(e.h.sources[down], source)
}

func (e *heightEquations) skip(o *observation.Observation, objects ...string) {
	e.h.skipped = append(e.h.skipped, Skipped{o.ID, "raw_height_not_convertible", objects})
}

// observation adds the equation of an observation of heights; it returns false for every other kind.
func (e *heightEquations) observation(o *observation.Observation) bool {
	room, value, sigma := e.roomOf[o.At], o.Value.Number(), o.Sigma
	switch o.Kind {
	case observation.HeightBelowLine:
		if room != "" {
			e.add(o, heightVar{line, room}, heightVar{floor, o.At}, value, sigma)
		}
	case observation.HeightAboveLine:
		if room != "" {
			e.add(o, heightVar{ceiling, o.At}, heightVar{line, room}, value, sigma)
		}
	case observation.ClearHeight:
		if room == "" {
			break
		}
		if o.Datum == "raw" {
			below, above := e.buildUp(room, floor), e.buildUp(room, ceiling)
			if below == nil || above == nil {
				e.skip(o, room)
				break
			}
			value -= below.number() + above.number()
			sigma = math.Hypot(sigma, math.Hypot(below.uncertainty(), above.uncertainty()))
		}
		e.add(o, heightVar{ceiling, o.At}, heightVar{floor, o.At}, value, sigma)
	case observation.LevelTransfer:
		if o.Datum == "raw" {
			from, to := e.floorOf(o.From), e.floorOf(o.To)
			if from == nil || to == nil {
				e.skip(o, o.From, o.To)
				break
			}
			value += to.number() - from.number()
			sigma = math.Hypot(sigma, math.Hypot(from.uncertainty(), to.uncertainty()))
		}
		e.add(o, e.transferred(o.To), e.transferred(o.From), value, sigma)
	case observation.LevelReading, observation.Slope:
		e.slope(o)
	case observation.Constraint:
		e.levelSurface(o)
		return false
	default:
		return false
	}
	return true
}

func (e *heightEquations) transferred(id string) heightVar {
	switch {
	case e.b.Storey(id) != nil:
		return heightVar{level, id}
	case e.b.Room(id) != nil:
		return heightVar{line, id}
	default:
		return heightVar{floor, id}
	}
}

func (e *heightEquations) floorOf(id string) *Quantity {
	if e.b.Storey(id) != nil {
		return e.storeyBuildUp(id)
	}
	room := id
	if e.b.Room(id) == nil {
		room = e.roomOf[id]
	}
	if room == "" {
		return nil
	}
	return e.buildUp(room, floor)
}

func (e *heightEquations) slope(o *observation.Observation) {
	p, okFrom := e.xy[o.From]
	q, okTo := e.xy[o.To]
	if o.Target.Surface == "" || !okFrom || !okTo {
		return
	}
	run := math.Hypot(p[0]-q[0], p[1]-q[1])
	value, sigma := o.Value.Number(), o.Sigma
	scale := 0.0
	switch {
	case o.Unit == "degree":
		value, sigma, scale = math.Tan(value*math.Pi/180), sigma*math.Pi/180, run
	case o.Kind == observation.LevelReading:
		scale = run / o.Length
	case o.Unit == "percent":
		scale = run / 100
	default:
		scale = run / 1000
	}
	e.add(o, heightVar{o.Target.Surface, o.To}, heightVar{o.Target.Surface, o.From}, value*scale, sigma*scale)
}

func (e *heightEquations) levelSurface(o *observation.Observation) {
	room, surface := o.Target.Room, o.Target.Surface
	if o.Relation != "level" || surface == "" {
		return
	}
	sigma := o.Sigma
	if o.Provenance() == observation.Assumed && e.measured[[2]string{room, surface}] {
		sigma *= relax
		e.h.overridden[o.ID] = true
	}
	ring := e.corners(e.b.Room(room).Boundary)
	if len(ring) == 0 {
		return
	}
	base := heightVar{level, o.To}
	if o.To == "" {
		base, ring = heightVar{surface, ring[0]}, ring[1:]
	}
	for _, p := range ring {
		e.add(o, heightVar{surface, p}, base, 0, sigma)
	}
}

// interpolate ties a measured point on a side to the heights at the ends of that side.
func (e *heightEquations) interpolate(touched map[string]bool) {
	var points []string
	for p, inRoom := range touched {
		if _, placed := e.xy[p]; inRoom && placed && e.onLine(p) {
			points = append(points, p)
		}
	}
	slices.Sort(points)
	for _, p := range points {
		ends := e.b.Point(p).On
		a, okA := e.xy[ends[0]]
		c, okC := e.xy[ends[1]]
		if !okA || !okC {
			continue
		}
		k := share(a, e.xy[p], c)
		for _, surface := range []string{floor, ceiling} {
			e.rows = append(e.rows, heightRow{
				terms: []heightTerm{{heightVar{surface, p}, 1}, {heightVar{surface, ends[0]}, k - 1}, {heightVar{surface, ends[1]}, -k}},
				sigma: onLineSigma, assumed: true,
			})
		}
	}
}

// share says how far p is on the way from a to c, by distances.
func share(a, p, c [2]float64) float64 {
	full := math.Hypot(a[0]-c[0], a[1]-c[1])
	if full == 0 {
		full = 1
	}
	return math.Hypot(a[0]-p[0], a[1]-p[1]) / full
}

func (e *heightEquations) solve(ctx context.Context, limit int) error {
	index := map[heightVar]int{}
	var names []heightVar
	for _, r := range e.rows {
		for _, t := range r.terms {
			if _, known := index[t.v]; !known {
				index[t.v] = 0
				names = append(names, t.v)
			}
		}
	}
	if len(names) > limit {
		return tooManyHeights(len(names), limit)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	slices.SortFunc(names, func(a, b heightVar) int { return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.id, b.id)) })
	for i, v := range names {
		index[v] = i
	}
	normal := solve.NewNormal(len(names))
	equations := make([][]solve.Term, len(e.rows))
	for i, r := range e.rows {
		for _, t := range r.terms {
			equations[i] = append(equations[i], solve.Term{Index: index[t.v], Factor: t.factor / r.sigma})
		}
		normal.Add(equations[i], r.value/r.sigma)
	}
	covariance, loose, err := normal.Covariance(looseHeight)
	if err != nil {
		return fault.New(fault.Geometry, "heights", "%s", err)
	}
	x := make([]float64, len(names))
	left := make([]float64, len(e.rows))
	for i, r := range e.rows {
		left[i] = r.value / r.sigma
	}
	for range 2 { // the second pass removes the rounding error of the first
		right := make([]float64, len(names))
		for i, terms := range equations {
			for _, t := range terms {
				right[t.Index] += t.Factor * left[i]
			}
		}
		for i := range x {
			for j, r := range right {
				x[i] += covariance.At(i, j) * r
			}
		}
		for i, r := range e.rows {
			left[i] = r.value / r.sigma
			for _, t := range equations[i] {
				left[i] -= t.Factor * x[t.Index]
			}
		}
	}
	h := e.h
	h.values, h.sigmas, h.determined = map[heightVar]float64{}, map[heightVar]float64{}, map[heightVar]bool{}
	for i, v := range names {
		h.values[v], h.sigmas[v] = x[i], math.Sqrt(max(covariance.At(i, i), 0))
		h.determined[v] = loose[i] < 1e-9
	}
	for i, r := range e.rows {
		if r.id == "" {
			continue
		}
		residual := solve.Residual{ID: r.id, Residual: left[i] * r.sigma, Sigma: r.sigma, Assumed: r.assumed}
		if redundancy := solve.Redundancy(equations[i], covariance); redundancy > minRedundancy {
			residual.Standardized = pointer(left[i] / math.Sqrt(redundancy))
		}
		h.residuals = append(h.residuals, residual)
	}
	return nil
}

// lean is how much a face leans in mm per m, positive away from the room, with the assumptions behind it.
func (w *work) lean(wall *building.Wall, face building.Face) (Quantity, []string) {
	var rows, assumed []*observation.Observation
	for _, o := range w.b.WallObservations(wall.ID) {
		aimed := o.Target.Wall == wall.ID && (o.Target.Room == "" || o.Target.Room == face.Room)
		switch {
		case o.Kind == observation.Plumb && o.Wall == wall.ID && slices.Contains(w.face(face), o.At):
			rows = append(rows, revalued(o, o.Value.Number()*1000/o.Over, o.Sigma*1000/o.Over))
		case o.Kind == observation.LevelReading && aimed:
			rows = append(rows, revalued(o, o.Value.Number()*1000/o.Length, o.Sigma*1000/o.Length))
		case o.Kind == observation.Constraint && o.Relation == "plumb" && aimed:
			assumed = append(assumed, revalued(o, 0, o.Sigma))
		}
	}
	if len(rows) > 0 {
		for _, o := range assumed {
			w.heights.overridden[o.ID] = true
		}
		return combine(rows), nil
	}
	if len(assumed) == 0 {
		return unknown(), nil
	}
	var ids []string
	for _, o := range assumed {
		ids = append(ids, o.ID)
	}
	return combine(assumed), ids
}

func tooManyHeights(count, limit int) error {
	return fault.New(fault.Limit, "heights", "%d unknown heights, the limit is %d", count, limit)
}

// StoreyHeights are the heights of the storeys that some rows determine, above the one from which heights count. They may
// be other rows than those of the building.
func StoreyHeights(ctx context.Context, b *building.Building, rows []*observation.Observation) (map[string]float64, error) {
	m := newModel(b)
	room := func(id string) string { // of a corner, or the room itself
		if b.Room(id) != nil {
			return id
		}
		return m.roomOf[id]
	}
	between := map[string]bool{} // rooms over which a height may lead from one storey to another
	for _, o := range rows {
		if o.Kind == observation.LevelTransfer {
			between[room(o.From)], between[room(o.To)] = true, true
		}
		if to := b.Storey(o.To); o.Kind == observation.Constraint && to != nil && o.Target.Room != "" && b.Owner(o.Target.Room) != to.ID {
			between[o.Target.Room] = true
		}
	}
	delete(between, "")
	// the others say nothing about storeys, and a large house has many of them
	rows = slices.DeleteFunc(slices.Clone(rows), func(o *observation.Observation) bool {
		switch o.Kind {
		case observation.LevelTransfer, observation.Dimension:
			return false
		}
		return !between[cmp.Or(o.Target.Room, room(o.At))]
	})
	h, err := newModel(withRows(b, rows)).solveHeights(ctx, nil, Options{}.withDefaults().MaxHeights)
	if err != nil {
		return nil, err
	}
	result := map[string]float64{}
	for _, s := range b.Storeys {
		if v := (heightVar{level, s.ID}); h.determined[v] {
			result[s.ID] = h.values[v]
		}
	}
	return result, nil
}

// StoreyBuildUp is the floor build-up of a storey by some rows, if it is known.
func StoreyBuildUp(b *building.Building, rows []*observation.Observation, storey string) (float64, bool) {
	q := newModel(withRows(b, rows)).storeyBuildUp(storey)
	if q == nil {
		return 0, false
	}
	return q.number(), true
}

func withRows(b *building.Building, rows []*observation.Observation) *building.Building {
	other := *b
	other.Observations = rows
	return &other
}
