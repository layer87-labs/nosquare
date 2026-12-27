package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	StepsType   = "site:steps"
	ChamberType = "plumb:inspection_chamber"

	unevenBy = 30.0  // mm a corner may lie off the plane through all before an area has no single fall
	leastRun = 300.0 // mm between two points, less gives no fall
	maxSteps = 100   // as in the registry
)

// paved are the types that somebody lays with a fall.
var paved = []string{"site:driveway", "site:path", "site:terrace", ParkingType}

// graded is an area that gets, or got, a new surface with a wanted fall.
type graded struct {
	e       *building.Element
	ring    plane.Ring
	surface plane.Plane
	known   bool // the height of the new surface is
	sigma   float64
	who     Provenance
	fall    Point2 // downhill, a unit vector
	since   string // the day it was built, or anyDay
}

// from says who knows the height of the ground that the surface starts from; nobody has to when its own height was entered.
func (g *graded) from() []Provenance {
	if g.e.Grade.Height != nil || !g.known {
		return nil
	}
	return []Provenance{g.who}
}

func (g *graded) built() bool { return g.e.State.Or() == building.Existing }

// gradedAreas are the areas with a wanted fall that have a place.
func (w *work) gradedAreas() []*graded {
	var found []*graded
	for _, e := range w.b.Plot.Elements {
		state := e.State.Or()
		if e.Grade == nil || state != building.Existing && state != building.Planned || !w.known(slices.Concat(e.Outline, []string{e.Grade.From, e.Grade.To})...) {
			continue
		}
		ring := counterClockwise(w.at(e.Outline))
		from, to := w.xy[e.Grade.From], w.xy[e.Grade.To]
		if ring.Crossing() || plane.Dist(from, to) < onBoundary {
			continue
		}
		found = append(found, &graded{e: e, ring: ring, fall: plane.Unit(from, to)})
	}
	return found
}

// surfaces gives the areas their height: the wanted one, or that of the ground at the upper point as it was measured.
func (w *work) surfaces() {
	for _, g := range w.plot.graded {
		from := w.xy[g.e.Grade.From]
		z, sigma, who, known := 0.0, 0.0, Provenance(observation.Plan), false
		if h := g.e.Grade.Height; h != nil {
			z, known = *h, true
		} else if id := w.plot.upperEnd(g, from); id != "" {
			z, sigma, who, known = w.plot.terrain[id], w.plot.sigmas[id], w.plot.levels[id], true
		}
		slope := -g.e.Grade.Fall / 100
		g.known, g.sigma, g.who = known, sigma, who
		g.surface = plane.Plane{A: slope * g.fall[0], B: slope * g.fall[1], C: z - slope*from.Dot(g.fall)}
	}
}

// bury says how deep something lies at a point from what was recorded, and from which ground that counts. A new surface or
// new steps change the depth, never the place. Something planned lies below the planned surface.
func (w *work) bury(g *Ground, rows []*observation.Observation, planned bool) {
	p, at := w.plot, w.xy[g.Point]
	now, measured := p.terrain[g.Point]
	counts := func(z float64, q Quantity, from string) { // the place is known, its depth only where the ground was measured
		g.z, g.sure = &z, true
		g.lies = pointer(quantity(z, math.Hypot(q.uncertainty(), p.sigmas[from]), observation.Weakest(q.Provenance, cmpOr(p.levels[from], q.Provenance))))
		if deep := now - z; measured && deep >= 0 {
			found := quantity(deep, math.Hypot(q.uncertainty(), math.Hypot(p.sigmas[from], p.sigmas[g.Point])), observation.Weakest(q.Provenance, cmpOr(p.levels[from], q.Provenance), p.levels[g.Point]))
			g.Depth, g.DepthSigma, g.DepthProvenance = found.Value, found.Sigma, found.Provenance
		}
	}
	area := p.plannedAt(at)
	if area != nil {
		g.Planned = &PlannedGround{Area: area.e.ID}
		if area.known {
			g.Planned.Terrain = pointer(r1(area.surface.Z(at)))
		}
		if planned && len(rows) > 0 {
			q := combine(rows)
			g.Planned.Depth, g.Planned.DepthSigma, g.Planned.DepthProvenance = q.Value, q.Sigma, q.Provenance
			if area.known {
				counts(r1(*g.Planned.Terrain-q.number()), q, g.Point)
				g.lies = pointer(quantity(*g.z, math.Hypot(q.uncertainty(), area.sigma), observation.Weakest(append(area.from(), q.Provenance)...)))
			}
			return
		}
	}
	rows, until := p.latest(at, w.dated(g.Point, at, rows))
	if len(rows) == 0 {
		return
	}
	q, from := combine(rows), heightID(g.Point, until)
	if until == "" {
		g.Depth, g.DepthSigma, g.DepthProvenance = q.Value, q.Sigma, q.Provenance
		if g.sure = measured && q.known(); g.sure {
			g.lies = pointer(quantity(r1(now-q.number()), math.Hypot(q.uncertainty(), p.sigmas[from]), observation.Weakest(q.Provenance, cmpOr(p.levels[from], q.Provenance))))
		}
	} else if old, ok := p.terrain[from]; ok {
		counts(r1(old-q.number()), q, from)
	}
	if ground, ok := p.terrain[from]; ok && area != nil && area.known {
		g.Planned.Depth = pointer(r1(*g.Planned.Terrain - (ground - q.number())))
		g.Planned.DepthSigma = pointer(r1(math.Hypot(q.uncertainty(), math.Hypot(p.sigmas[from], area.sigma))))
		g.Planned.DepthProvenance = observation.Weakest(append(area.from(), q.Provenance, cmpOr(p.levels[from], q.Provenance))...)
	}
}

func cmpOr(a, b Provenance) Provenance {
	if a == "" {
		return b
	}
	return a
}

// measuredFall is the fall of a paved area from the heights of its corners, nil with fewer than three or when they do not
// lie in one plane.
func (w *work) measuredFall(e *building.Element) *AreaFall {
	var pts []Point3
	sigma := 0.0
	var from []Provenance
	for _, id := range e.Outline {
		if z, ok := w.plot.terrain[id]; ok {
			pts = append(pts, w.xy[id].At(z))
			sigma, from = max(sigma, w.plot.sigmas[id]), append(from, w.plot.levels[id])
		}
	}
	if len(pts) < 3 || !slices.Contains(paved, e.Type) {
		return nil
	}
	p := plane.Fit(pts)
	if len(pts) == 3 && math.Abs(plane.PlanRing(pts).DoubleArea()) < 1e5 { // on one line
		return nil
	}
	low, high := math.Inf(1), math.Inf(-1)
	down := Point2{1, 0}
	if g := p.Gradient(); g > 1e-6 {
		down = Point2{-p.A / g, -p.B / g}
	}
	for _, q := range pts {
		if math.Abs(p.Z(q.Plan())-q[2]) > max(unevenBy, 3*sigma) {
			return nil
		}
		low, high = min(low, q.Plan().Dot(down)), max(high, q.Plan().Dot(down))
	}
	if high-low < leastRun {
		return nil
	}
	result := &AreaFall{
		Percent: plane.Round(100*p.Gradient(), 1), Sigma: pointer(plane.Round(100*sigma*math.Sqrt2/(high-low), 1)),
		Provenance: observation.Weakest(from...),
	}
	if result.Percent > 0 {
		result.Direction = &Point2{plane.Round(down[0], 4), plane.Round(down[1], 4)}
	}
	return result
}

// grade adds the fall of an area: the wanted one, or what its corners say.
func (w *work) grade(x *SiteArea, e *building.Element) {
	i := slices.IndexFunc(w.plot.graded, func(g *graded) bool { return g.e == e })
	if i < 0 || w.plot.graded[i].built() {
		if x.Fall = w.measuredFall(e); x.Fall != nil || i < 0 {
			return
		}
	}
	g := w.plot.graded[i]
	direction := Point2{plane.Round(g.fall[0], 4), plane.Round(g.fall[1], 4)}
	x.Fall = &AreaFall{Percent: e.Grade.Fall, Direction: &direction, Provenance: observation.Plan, Wanted: true}
	if g.known && !g.built() {
		for _, q := range g.ring {
			x.Planned = append(x.Planned, q.At(g.surface.Z(q)).Round())
		}
		if e.Grade.Height == nil {
			x.PlannedFrom = pointer(quantity(g.surface.Z(w.xy[e.Grade.From]), g.sigma, g.who))
		}
	}
}

// falls adds how much a pipe falls to its next point, where the height of both is known.
func falls(line []Point3, ground []*Ground) {
	for i := 1; i < len(ground); i++ {
		p, q := ground[i-1], ground[i]
		run := plane.Dist(line[i-1].Plan(), line[i].Plan())
		if p == nil || q == nil || !p.sure || !q.sure || run < leastRun {
			continue
		}
		p.FallAfter = pointer(plane.Round(100*(line[i-1][2]-line[i][2])/run, 1))
	}
}

// stairs are the steps of a flight outside. The first side of the outline is its lower edge. How high they are is known
// only when all four corners were measured.
func (w *work) stairs(x *SiteArea, e *building.Element) {
	count := Number(e.Props["site.steps"])
	ring := w.at(e.Outline)
	if len(ring) == 4 && count <= maxSteps {
		x.Marks = w.bays(plane.Ring{ring[1], ring[2], ring[3], ring[0]}, count)
	}
	if x.Marks == nil {
		if e.Props["site.steps"] != nil {
			w.skip(e.ID, "steps_impossible", e.ID)
		}
		return
	}
	var z [4]float64
	for i, id := range e.Outline {
		h, ok := w.plot.terrain[id]
		if !ok {
			return
		}
		z[i] = h
	}
	low, high := (z[0]+z[1])/2, (z[2]+z[3])/2
	if high <= low {
		w.skip(e.ID, "steps_impossible", e.ID)
		return
	}
	each := (high - low) / count
	x.Rise = pointer(r1(each))
	for i := 1; i < len(x.Marks); i++ {
		a, b := x.Marks[i-1], x.Marks[i]
		tread := counterClockwise(plane.Ring{a[0].Plan(), a[1].Plan(), b[1].Plan(), b[0].Plan()})
		top := low + float64(i)*each
		x.Solids = append(x.Solids, w.flatPrism("step", tread, top-2*each, top))
	}
}

// aboveGround is how far something stands above the ground, and until when that ground was there.
func (w *work) aboveGround(id string, at Point2) (*Quantity, string) {
	rows, until := w.plot.latest(at, w.dated(id, at, w.dims[[2]string{id, "height_above_ground"}]))
	if len(rows) == 0 {
		return nil, ""
	}
	return pointer(combine(rows)), until
}

// cover is the height of the cover of a shaft, unknown unless the ground there and how far the cover lies above or below it
// were measured.
func (w *work) cover(n *building.Node, at *position) *Quantity {
	if n.Type != ChamberType || at.ground == nil {
		return nil
	}
	result := unknown()
	if top := at.position[2]; at.ground.sure {
		if above, from := w.aboveGround(n.ID, at.position.Plan()); above != nil && at.ground.Depth == nil {
			from = heightID(at.ground.Point, from)
			result = quantity(top, math.Hypot(above.uncertainty(), w.plot.sigmas[from]), observation.Weakest(above.Provenance, w.plot.levels[from]))
		} else if at.ground.DepthSigma != nil {
			result = quantity(top, math.Hypot(*at.ground.DepthSigma, w.plot.sigmas[at.ground.Point]), observation.Weakest(at.ground.DepthProvenance, w.plot.levels[at.ground.Point]))
		}
	}
	return &result
}
