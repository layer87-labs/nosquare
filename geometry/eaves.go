package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	GutterType   = "plumb:gutter"
	RainPipeType = "plumb:rain_pipe"

	usualGutter   = 150.0 // mm, width of a gutter without a size
	usualRainPipe = 100.0 // mm, diameter of a downpipe without a size
	belowOutlet   = 150.0 // mm that a downpipe at least falls straight below the gutter before it turns to the wall
)

// Catchment is the part of a roof that drains into a gutter.
type Catchment struct {
	Roof  string  `json:"roof"`
	Plane string  `json:"plane"`
	Area  float64 `json:"area"` // seen from above, m²; one litre per millimetre of rain and square metre at most
	// of the corners of the plane
	Determined bool       `json:"determined"`
	Provenance Provenance `json:"provenance"`
}

// Fall is how much lower the end of a gutter lies than its beginning, mm.
type Fall struct {
	Value float64 `json:"value"`
	Sigma float64 `json:"sigma"`
}

// placeAtEaves puts something at the edge of a roof: along the edge, up from it (or from the ground) and from the edge
// towards the house, so what hangs in front of the roof has a negative depth.
func (w *work) placeAtEaves(id string, p *building.Placement) *position {
	roof, ends, rows := w.b.Element(p.Host.Element), p.Host.Edge, w.positions[id]
	from, okFrom := w.freeZ[ends[0]]
	to, okTo := w.freeZ[ends[1]]
	side := w.roofSide(roof, ends)
	if len(rows) == 0 || !w.known(ends...) || !okFrom || !okTo || side == 0 {
		w.skip(id, "position_missing", id)
		return nil
	}
	total, along, height, depth := 0.0, 0.0, 0.0, 0.0
	for _, o := range rows {
		weight := 1 / (o.Sigma * o.Sigma)
		total += weight
		along, height, depth = along+weight*o.Along, height+weight*o.Height, depth+weight*o.Depth
	}
	along, height, depth = along/total, height/total, depth/total
	a, c := w.xy[ends[0]], w.xy[ends[1]]
	length := plane.Dist(a, c)
	if p.Anchor != ends[0] {
		along = length - along
	}
	result := &position{u: plane.Unit(a, c), element: &roof.ID, determined: w.determined(ends...), on: ends}
	result.n = plane.Left(result.u)
	lift, thickness := w.lift(roof, planeAt(roof, ends))
	from, to = from+lift, to+lift
	inwards := Point2{side * result.n[0], side * result.n[1]}
	at := a.Add(along, result.u).Add(depth, inwards)
	base := from + (to-from)*along/length
	if x := planeAt(roof, ends); p.From == "slope" { // height counts up the slope
		if slices.ContainsFunc(x.Points, func(id string) bool { _, ok := w.freeZ[id]; return !ok }) {
			w.skip(id, "position_missing", id)
			return nil
		}
		var corners []Point3
		for _, id := range x.Points {
			corners = append(corners, w.xy[id].At(w.freeZ[id]+lift))
		}
		fit := plane.Fit(corners)
		rise := max(0, fit.A*inwards[0]+fit.B*inwards[1])
		at = at.Add(height/math.Hypot(1, rise), inwards)
		base, height = fit.Z(at), 0
		if side < 0 {
			result.u = Point2{-result.u[0], -result.u[1]}
			result.n = plane.Left(result.u)
		}
	}
	if p.From == "ground" {
		base = 0
		if w.plot != nil {
			base = w.terrainZ(at)
		} else if q := w.dims.get(w.b.Info.ID, "ground"); q != nil {
			base = q.number()
		} else {
			result.determined = false
		}
	}
	result.position = at.At(base + height).Round()
	result.sigma = r1(math.Hypot(1/math.Sqrt(total), w.sigma(ends...)))
	result.provenance = observation.Weakest(observation.Dominant(rows), w.weakest(ends...))
	if thickness != nil && p.From != "ground" { // its height counts from the covering, which lies above the points
		result.determined = result.determined && thickness.Determined
		result.provenance = observation.Weakest(result.provenance, thickness.Provenance)
	}
	return result
}

// roofSide says on which side of an edge the roof lies: 1 to the left, -1 to the right, 0 when no plane has the edge.
func (w *work) roofSide(roof *building.Element, ends []string) float64 {
	x := planeAt(roof, ends)
	if x == nil || !w.known(x.Points...) {
		return 0
	}
	a, c := w.xy[ends[0]], w.xy[ends[1]]
	if a == c {
		return 0
	}
	sum := 0.0
	for _, p := range x.Points {
		sum += w.xy[p].Sub(a).Dot(plane.Left(plane.Unit(a, c)))
	}
	switch {
	case sum > 1:
		return 1
	case sum < -1:
		return -1
	}
	return 0
}

// planesAt counts the planes of a roof that have an edge.
func planesAt(roof *building.Element, ends []string) int {
	count := 0
	for i := range roof.Planes {
		if planeAt(&building.Element{Planes: roof.Planes[i : i+1]}, ends) != nil {
			count++
		}
	}
	return count
}

// planeAt is the plane of a roof that has an edge.
func planeAt(roof *building.Element, ends []string) *building.RoofPlane {
	for i, x := range roof.Planes {
		for k, a := range x.Points {
			if c := x.Points[(k+1)%len(x.Points)]; slices.Contains(ends, a) && slices.Contains(ends, c) {
				return &roof.Planes[i]
			}
		}
	}
	return nil
}

// eavesOf is the edge of a roof that a node hangs at, nil for other nodes.
func (w *work) eavesOf(port string) (*building.Element, *building.Placement) {
	id, _ := cutPort(port)
	n := w.b.Node(id)
	if n == nil || n.Placement == nil || len(n.Placement.Host.Edge) != 2 || n.Placement.Host.Element == "" {
		return nil, nil
	}
	return w.b.Element(n.Placement.Host.Element), n.Placement
}

// catchment is what drains into a gutter: the strip of the plane above the part of the eaves that the gutter runs along,
// at right angles to it. A gutter between two edges, or at an edge that two planes share, has none: nobody can say
// which part drains into it.
func (w *work) catchment(g *building.Segment, from, to Point3) *Catchment {
	roof, start := w.eavesOf(g.From)
	other, end := w.eavesOf(g.To)
	if roof == nil || roof != other || !slices.Contains(end.Host.Edge, start.Host.Edge[0]) || !slices.Contains(end.Host.Edge, start.Host.Edge[1]) {
		return nil
	}
	ends := start.Host.Edge
	x, side := planeAt(roof, ends), w.roofSide(roof, ends)
	if x == nil || side == 0 || planesAt(roof, ends) != 1 || !w.known(x.Points...) {
		return nil
	}
	a, c := w.xy[ends[0]], w.xy[ends[1]]
	u, length := plane.Unit(a, c), plane.Dist(a, c)
	s, t := from.Plan().Sub(a).Dot(u), to.Plan().Sub(a).Dot(u)
	low, high := max(min(s, t), 0), min(max(s, t), length)
	if high <= low {
		return nil
	}
	const far = 1e6 // mm, beyond every roof
	n := plane.Left(u)
	inwards := Point2{side * n[0], side * n[1]}
	p, q := a.Add(low, u), a.Add(high, u)
	strip := plane.Ring{p, q, q.Add(far, inwards), p.Add(far, inwards)}
	if strip.DoubleArea() < 0 {
		slices.Reverse(strip)
	}
	return &Catchment{
		Roof: roof.ID, Plane: x.ID, Area: plane.Round(math.Abs(w.at(x.Points).ClipConvex(strip).DoubleArea())/2e6, 1),
		Determined: w.determined(x.Points...), Provenance: w.weakest(x.Points...),
	}
}

// fall is how much lower a gutter ends than it begins. Both heights count from the same eaves, so only what was measured
// there makes it uncertain; ends at different edges tell nothing about it.
func (w *work) fall(g *building.Segment, from, to Point3) *Fall {
	roof, start := w.eavesOf(g.From)
	other, end := w.eavesOf(g.To)
	if roof == nil || roof != other || !slices.Contains(end.Host.Edge, start.Host.Edge[0]) || !slices.Contains(end.Host.Edge, start.Host.Edge[1]) {
		return nil
	}
	if start.From == "ground" || end.From == "ground" {
		return nil // the terrain below is not as exact as what was measured at the eaves
	}
	variance := 0.0
	for _, port := range []string{g.From, g.To} {
		id, _ := cutPort(port)
		total := 0.0
		for _, o := range w.positions[id] {
			total += 1 / (o.Sigma * o.Sigma)
		}
		if total == 0 {
			return nil
		}
		variance += 1 / total
	}
	return &Fall{Value: r1(from[2] - to[2]), Sigma: r1(math.Sqrt(variance))}
}

// downpipe is the way of a rain pipe from the gutter: straight down past the edge of the roof, over to the wall at half a
// right angle below the overhang, down.
func (w *work) downpipe(outlet string, width float64, from, to Point3) []Point3 {
	over := plane.Dist(from.Plan(), to.Plan())
	fits := func(drop float64) bool { return over >= 20 && from[2]-to[2] >= drop+over+100 }
	drop := belowOutlet
	if low, ok := w.lowestAbove(outlet, from.Plan(), to.Plan()); ok {
		if past := from[2] - low + width/2; fits(past) { // else there is no room below the roof
			drop = max(drop, past)
		}
	}
	if !fits(drop) {
		return nil
	}
	high := from[2] - drop
	return []Point3{from.Plan().At(high).Round(), to.Plan().At(high - over).Round()}
}

// lowestAbove is the lowest place of the underside of a roof above a line in the plan, where something hangs at an edge of
// that roof. False when the line does not run below the roof.
func (w *work) lowestAbove(port string, from, to Point2) (low float64, ok bool) {
	roof, at := w.eavesOf(port)
	if roof == nil {
		return 0, false
	}
	x := planeAt(roof, at.Host.Edge)
	for _, r := range w.out.Roofs {
		for _, p := range r.Planes {
			if r.ID != roof.ID || x == nil || p.ID != x.ID {
				continue
			}
			under := p.Soffit()
			low = math.Inf(1)
			for k, ring := range []plane.Ring{plane.PlanRing(p.Underside), plane.PlanRing(p.Ring)} {
				inside, _ := plane.Line{from, to}.Split([]plane.Area{{ring}})
				for _, l := range inside {
					for _, q := range l {
						z := under.Z(q)
						if k > 0 {
							z = p.cutAt(q, z)
						}
						low, ok = min(low, z), true
					}
				}
			}
		}
	}
	return low, ok
}

// Bends counts the corners of a line.
func (s *Segment) Bends() int {
	count := 0
	var last *Point3
	for i := 1; i < len(s.Polyline); i++ {
		p, q := s.Polyline[i-1], s.Polyline[i]
		length := plane.Dist3(p, q)
		if length < 1 {
			continue
		}
		d := Point3{(q[0] - p[0]) / length, (q[1] - p[1]) / length, (q[2] - p[2]) / length}
		if last != nil && last[0]*d[0]+last[1]*d[1]+last[2]*d[2] < 0.99 {
			count++
		}
		last = &d
	}
	return count
}

// Width is the diameter of a gutter or downpipe, a usual one where none is recorded.
func (s *Segment) Width() float64 {
	if sizes, _ := s.Size.([]any); len(sizes) > 0 {
		if v := numeric(sizes[0], 0); v > 0 {
			return v
		}
	}
	if s.Type == GutterType {
		return usualGutter
	}
	return usualRainPipe
}

// Body is what a gutter or downpipe looks like from a distance, nothing for other lines.
func (s *Segment) Body() []Solid {
	var result []Solid
	width := s.Width()
	switch s.Type {
	case GutterType:
		for i := 1; i < len(s.Polyline); i++ {
			p, q := s.Polyline[i-1], s.Polyline[i]
			if plane.Dist(p.Plan(), q.Plan()) < 1 {
				continue
			}
			u := plane.Unit(p.Plan(), q.Plan())
			v := plane.Left(u)
			ring := func(half, down float64) []Point3 {
				return []Point3{
					p.Plan().Add(-half, v).At(p[2] - down), q.Plan().Add(-half, v).At(q[2] - down),
					q.Plan().Add(half, v).At(q[2] - down), p.Plan().Add(half, v).At(p[2] - down),
				}
			}
			result = append(result, Solid{"body", ring(width*0.3, width/2), ring(width/2, 0)})
		}
	case RainPipeType:
		half := width / 2
		square := func(p Point3) []Point3 {
			return []Point3{{p[0] - half, p[1] - half, p[2]}, {p[0] + half, p[1] - half, p[2]}, {p[0] + half, p[1] + half, p[2]}, {p[0] - half, p[1] + half, p[2]}}
		}
		for i := 1; i < len(s.Polyline); i++ {
			high, low := s.Polyline[i-1], s.Polyline[i]
			if high[2] < low[2] {
				high, low = low, high
			}
			if high[2]-low[2] >= 1 {
				result = append(result, Solid{"body", square(low), square(high)})
			}
		}
	}
	return result
}
