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
	belowOutlet   = 150.0 // mm that a downpipe falls straight below the gutter before it turns to the wall
)

// Catchment is the part of a roof that drains into a gutter.
type Catchment struct {
	Roof  string  `json:"roof"`
	Plane string  `json:"plane"`
	Area  float64 `json:"area"` // seen from above, m²; one litre per millimetre of rain and square metre at most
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
	result := &position{u: plane.Unit(a, c), element: &roof.ID, determined: w.determined(ends...)}
	result.n = plane.Left(result.u)
	inwards := Point2{side * result.n[0], side * result.n[1]}
	at := a.Add(along, result.u).Add(depth, inwards)
	base := from + (to-from)*along/length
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

// catchment is what drains into a gutter: the plane above its eaves, by the share of the eaves that the gutter runs along.
func (w *work) catchment(g *building.Segment, from, to Point3) *Catchment {
	id, _ := cutPort(g.From)
	n := w.b.Node(id)
	if n == nil || n.Placement == nil || len(n.Placement.Host.Edge) != 2 || n.Placement.Host.Element == "" {
		return nil
	}
	roof, ends := w.b.Element(n.Placement.Host.Element), n.Placement.Host.Edge
	x := planeAt(roof, ends)
	if x == nil || !w.known(x.Points...) {
		return nil
	}
	a, c := w.xy[ends[0]], w.xy[ends[1]]
	u, length := plane.Unit(a, c), plane.Dist(a, c)
	s, t := from.Plan().Sub(a).Dot(u), to.Plan().Sub(a).Dot(u)
	covered := min(max(s, t), length) - max(min(s, t), 0)
	if covered <= 0 {
		return nil
	}
	return &Catchment{Roof: roof.ID, Plane: x.ID, Area: plane.Round(math.Abs(w.at(x.Points).DoubleArea())/2e6*covered/length, 1)}
}

// downpipe is the way of a rain pipe from the gutter: straight down, over to the wall at half a right angle, down.
func downpipe(from, to Point3) []Point3 {
	over := plane.Dist(from.Plan(), to.Plan())
	if over < 20 || from[2]-to[2] < belowOutlet+over+100 {
		return nil
	}
	high := from[2] - belowOutlet
	return []Point3{from.Plan().At(high).Round(), to.Plan().At(high - over).Round()}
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
