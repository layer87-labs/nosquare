package geometry

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	StepsType   = "site:steps"
	ChamberType = "plumb:inspection_chamber"

	before   = "\x00before" // follows the id of a point in the height it had before the surface was changed
	unevenBy = 30.0         // mm a corner may lie off the plane through all before an area has no single fall
	leastRun = 300.0        // mm between two points, less gives no fall
	maxSteps = 100          // as in the registry
)

// paved are the types that somebody lays with a fall.
var paved = []string{"site:driveway", "site:path", "site:terrace", ParkingType}

// graded is an area that gets, or got, a new surface with a wanted fall. Heights and depths that were measured before count
// from the surface that was there then.
type graded struct {
	e       *building.Element
	ring    plane.Ring
	surface plane.Plane
	known   bool // the height of the new surface is
	sigma   float64
	who     Provenance
	fall    Point2 // downhill, a unit vector
}

func (g *graded) built() bool { return g.e.State.Or() == building.Existing }

func (g *graded) covers(at Point2) bool {
	_, away := g.ring.Nearest(at)
	return away < onBoundary || g.ring.Contains(at)
}

// earlier reports whether something was measured before the new surface was there. When nobody knows, it was.
func (g *graded) earlier(o *observation.Observation) bool {
	return g.e.Grade.Since == "" || len(o.Time) < 10 || o.Time[:10] < g.e.Grade.Since
}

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
		} else if found, ok := w.plot.old(g.e.Grade.From); ok {
			z, sigma, who, known = found, w.plot.sigmas[w.plot.oldKey(g.e.Grade.From)], w.plot.levels[w.plot.oldKey(g.e.Grade.From)], true
		}
		slope := -g.e.Grade.Fall / 100
		g.known, g.sigma, g.who = known, sigma, who
		g.surface = plane.Plane{A: slope * g.fall[0], B: slope * g.fall[1], C: z - slope*from.Dot(g.fall)}
	}
}

// oldKey names the height of a point before a new surface: only a point that was measured again has two.
func (p *plot) oldKey(id string) string {
	if _, ok := p.terrain[id+before]; ok {
		return id + before
	}
	return id
}

func (p *plot) old(id string) (float64, bool) {
	z, ok := p.terrain[p.oldKey(id)]
	return z, ok
}

// at is the area whose surface is, or will be, the ground at a place. The last one lies on top.
func (p *plot) gradedAt(at Point2) *graded {
	for _, g := range slices.Backward(p.graded) {
		if g.covers(at) {
			return g
		}
	}
	return nil
}

// changedBefore reports whether a height was measured before the ground at the point was changed.
func (w *work) changedBefore(id string, o *observation.Observation) bool {
	at, ok := w.xy[id]
	if !ok {
		return false
	}
	g := w.plot.gradedAt(at)
	return g != nil && g.built() && g.earlier(o)
}

// newSurface puts the ground of areas that are built to where it is now, and takes the heights from before away.
func (w *work) newSurface(known map[string]Point3) {
	for id := range known {
		if old, _ := strings.CutSuffix(id, before); old != id {
			if _, again := known[old]; !again {
				if g := w.plot.gradedAt(known[id].Plan()); g != nil && g.known {
					known[old] = known[id].Plan().At(r1(g.surface.Z(known[id].Plan())))
				}
			}
			delete(known, id)
		}
	}
	for _, g := range w.plot.graded {
		if !g.built() || !g.known {
			continue
		}
		for _, id := range slices.Concat(g.e.Outline, []string{g.e.Grade.From, g.e.Grade.To}) {
			if _, there := known[id]; !there && g.covers(w.xy[id]) {
				known[id] = w.xy[id].At(r1(g.surface.Z(w.xy[id])))
			}
		}
	}
}

// bury says how deep something lies at a point from what was recorded, and from which surface that counts. A new surface
// changes the depth, never the place. Something planned lies below the planned surface.
func (w *work) bury(g *Ground, rows []*observation.Observation, planned bool) {
	at := w.xy[g.Point]
	area := w.plot.gradedAt(at)
	set := func(q Quantity) {
		g.Depth, g.DepthSigma, g.DepthProvenance = q.Value, q.Sigma, q.Provenance
	}
	now, measured := w.plot.terrain[g.Point]
	counts := func(z float64, q Quantity, from string) { // the place is known, its depth only where the ground was measured
		g.z = &z
		if deep := now - z; measured && deep >= 0 {
			sigma := math.Hypot(q.uncertainty(), math.Hypot(w.plot.sigmas[from], w.plot.sigmas[g.Point]))
			set(quantity(deep, sigma, observation.Weakest(q.Provenance, cmpOr(w.plot.levels[from], q.Provenance), w.plot.levels[g.Point])))
		}
	}
	switch {
	case area == nil:
		if len(rows) > 0 {
			q := combine(rows)
			set(q)
			g.sure = measured && q.known()
		}
	case area.built():
		newer := slices.DeleteFunc(slices.Clone(rows), area.earlier)
		if len(newer) > 0 {
			set(combine(newer))
			g.sure = measured
			return
		}
		if len(rows) == 0 {
			return
		}
		if old, ok := w.plot.terrain[g.Point+before]; ok {
			q := combine(rows)
			counts(r1(old-q.number()), q, g.Point+before)
			g.sure = true
		}
	default:
		g.Planned = &PlannedGround{Area: area.e.ID}
		surface := r1(area.surface.Z(at))
		if area.known {
			g.Planned.Terrain = &surface
		}
		if len(rows) == 0 {
			return
		}
		q := combine(rows)
		if planned {
			g.Planned.Depth, g.Planned.DepthSigma = q.Value, q.Sigma
			if area.known {
				counts(r1(surface-q.number()), q, g.Point)
				g.sure = true
			}
			return
		}
		set(q)
		if g.sure = measured; measured && area.known {
			g.Planned.Depth = pointer(r1(surface - (now - q.number())))
			g.Planned.DepthSigma = pointer(r1(math.Hypot(q.uncertainty(), math.Hypot(w.plot.sigmas[g.Point], area.sigma))))
		}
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

// cover is the height of the cover of a shaft, unknown unless the ground there and how far the cover lies above or below it
// were measured.
func (w *work) cover(n *building.Node, at *position) *Quantity {
	if n.Type != ChamberType || at.ground == nil {
		return nil
	}
	result := unknown()
	if top := at.position[2]; at.ground.sure {
		if above := w.dims.get(n.ID, "height_above_ground"); above != nil && at.ground.Depth == nil {
			result = quantity(top, math.Hypot(above.uncertainty(), w.plot.sigmas[at.ground.Point]), observation.Weakest(above.Provenance, w.plot.levels[at.ground.Point]))
		} else if at.ground.DepthSigma != nil {
			result = quantity(top, math.Hypot(*at.ground.DepthSigma, w.plot.sigmas[at.ground.Point]), observation.Weakest(at.ground.DepthProvenance, w.plot.levels[at.ground.Point]))
		}
	}
	return &result
}
