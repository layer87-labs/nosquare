package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	onBoundary   = 10.0  // mm: a point this close to the edge of the plot lies on it
	reachesUntil = 300.0 // a wall or bank that ends this close to the edge of the plot goes on up to it
	leastStep    = 10.0  // in plan between the top and the foot, less has no slope
)

// step is where the ground changes its height at once: a garden wall or a bank with its top and its foot.
type step struct {
	id        string
	top, foot []Point3 // both in the same direction, without heights when high is false
	high      bool     // the heights are known
	upright   bool     // a wall: between its top and its foot the ground does not go down evenly
}

// steps are the walls and banks that are there. One that is only planned does not change the ground.
func (w *work) steps() []step {
	var found []step
	for _, e := range w.b.Plot.Elements {
		if len(e.Foot) == 0 || e.State.Or() != building.Existing || !w.known(slices.Concat(e.Line, e.Foot)...) {
			continue
		}
		s := step{id: e.ID, upright: e.Type == WallType}
		s.top, s.foot, s.high = w.edges(e)
		if !s.high {
			w.skip(e.ID, "step_height_missing", e.ID)
		} else if !apart(s.top, s.foot) {
			w.skip(e.ID, "step_impossible", e.ID)
			s.high = false
		}
		found = append(found, s)
	}
	return found
}

// plannedEdges are the points that only walls and banks stand on that are not there yet, and the feet of those that are
// not there any more. Their heights are not those of the ground.
func (w *work) plannedEdges() []string {
	var planned, there []string
	for _, e := range w.b.Plot.Elements {
		points := slices.Concat(e.Line, e.Foot, e.Outline, []string{e.At})
		if len(e.Foot) > 0 && e.State.Or() == building.Planned {
			planned = append(planned, points...)
		} else if e.State.Or() == building.Removed {
			planned = append(planned, e.Foot...)
		} else if e.State.Or() == building.Existing {
			there = append(there, points...)
		}
	}
	there = append(there, w.b.Plot.Boundary...)
	return slices.DeleteFunc(planned, func(id string) bool { return !w.b.Outside(id) || slices.Contains(there, id) })
}

// edges are the top and the foot of a wall or bank with their heights, if both ends of each were measured. In between
// the height goes evenly from one measured point to the next.
func (w *work) edges(e *building.Element) (top, foot []Point3, high bool) {
	high = true
	line := func(ids []string) []Point3 {
		result := make([]Point3, len(ids))
		last := -1
		for i, id := range ids {
			z, measured := w.plot.terrain[id]
			if result[i] = w.xy[id].At(z); !measured {
				high = high && i > 0 && i < len(ids)-1
				continue
			}
			for j := last + 1; last >= 0 && j < i; j++ {
				whole, part := 0.0, 0.0
				for k := last + 1; k <= i; k++ {
					length := plane.Dist(result[k-1].Plan(), result[k].Plan())
					if whole += length; k <= j {
						part += length
					}
				}
				result[j][2] = r1(result[last][2] + (z-result[last][2])*part/max(whole, 1))
			}
			last = i
		}
		return result
	}
	top, foot = line(e.Line), line(e.Foot)
	a, b := top[0].Plan(), top[len(top)-1].Plan()
	c, d := foot[0].Plan(), foot[len(foot)-1].Plan()
	if plane.Dist(a, d)+plane.Dist(b, c) < plane.Dist(a, c)+plane.Dist(b, d) {
		slices.Reverse(foot)
	}
	return top, foot, high
}

// apart reports whether the foot lies beside the top and below it everywhere.
func apart(top, foot []Point3) bool {
	for _, high := range top {
		if low := alongLine(foot, high.Plan()); low[2] >= high[2] || plane.Dist(low.Plan(), high.Plan()) < leastStep {
			return false
		}
	}
	for _, low := range foot {
		if high := alongLine(top, low.Plan()); low[2] >= high[2] || plane.Dist(low.Plan(), high.Plan()) < leastStep {
			return false
		}
	}
	return !meet(top, foot)
}

func meet(a, b []Point3) bool {
	for i := 1; i < len(a); i++ {
		if crossed(a[i-1].Plan(), a[i].Plan(), b) {
			return true
		}
	}
	return false
}

// crossed reports whether the way from p to q passes a line. One that only begins or ends on it does not.
func crossed(p, q Point2, line []Point3) bool {
	low, high := Point2{min(p[0], q[0]) - 1, min(p[1], q[1]) - 1}, Point2{max(p[0], q[0]) + 1, max(p[1], q[1]) + 1}
	for i := 1; i < len(line); i++ {
		a, b := line[i-1].Plan(), line[i].Plan()
		if max(a[0], b[0]) < low[0] || min(a[0], b[0]) > high[0] || max(a[1], b[1]) < low[1] || min(a[1], b[1]) > high[1] {
			continue
		}
		side := func(a, b, c Point2) float64 {
			if v := b.Sub(a).Cross(c.Sub(a)); math.Abs(v) > plane.Dist(a, b)*0.5 { // half a mm
				return v
			}
			return 0
		}
		if side(a, b, p)*side(a, b, q) < 0 && side(p, q, a)*side(p, q, b) <= 0 && plane.Dist(p, q) > 0 {
			return true
		}
	}
	return false
}

// alongLine is the place of a line closest to a point, with its height there.
func alongLine(line []Point3, at Point2) Point3 {
	best, distance := line[0], plane.Dist(line[0].Plan(), at)
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		d := b.Plan().Sub(a.Plan())
		length := d.Dot(d)
		if length == 0 {
			continue
		}
		t := min(max(at.Sub(a.Plan()).Dot(d)/length, 0), 1)
		on := a.Plan().Add(t, d)
		if away := plane.Dist(on, at); away < distance {
			best, distance = on.At(a[2]+t*(b[2]-a[2])), away
		}
	}
	return best
}

func alongRing(ring []Point3, at Point2) float64 {
	return alongLine(append(slices.Clone(ring), ring[0]), at)[2]
}

// rim is the edge of the plot with the places on its sides where the height is known.
type rim []Point3

// put adds a place on the edge and returns it as it lies there.
func (r *rim) put(p Point3) Point3 {
	best, distance, on := 0, math.Inf(1), Point2{}
	for i, a := range *r {
		b := (*r)[(i+1)%len(*r)]
		at, away := plane.Ring{a.Plan(), b.Plan()}.Nearest(p.Plan())
		if away < distance {
			best, distance, on = i, away, at
		}
	}
	next := (best + 1) % len(*r)
	for _, i := range []int{best, next} {
		if plane.Dist((*r)[i].Plan(), on) < onBoundary {
			return (*r)[i]
		}
	}
	q := on.At(p[2]).Round()
	*r = slices.Insert(*r, best+1, q)
	return q
}

// within cuts a line to the plot. Ends close to the edge reach it, and every place on the edge becomes a part of it.
func (r *rim) within(line []Point3) [][]Point3 {
	ring := plane.PlanRing(*r)
	line = slices.Clone(line)
	for _, end := range []int{0, len(line) - 1} {
		if on, away := ring.Nearest(line[end].Plan()); away >= onBoundary && away < reachesUntil && ring.Contains(line[end].Plan()) {
			if q := on.At(line[end][2]); end == 0 {
				line = slices.Insert(line, 0, q)
			} else {
				line = append(line, q)
			}
		}
	}
	var pieces [][]Point3
	open := false
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		d := b.Plan().Sub(a.Plan())
		cuts := []float64{0, 1}
		for k, p := range ring {
			side := ring[(k+1)%len(ring)].Sub(p)
			turn := d.Cross(side)
			if math.Abs(turn) < 1e-9 {
				continue
			}
			t, f := p.Sub(a.Plan()).Cross(side)/turn, p.Sub(a.Plan()).Cross(d)/turn
			if t > 0 && t < 1 && f >= 0 && f <= 1 {
				cuts = append(cuts, t)
			}
		}
		slices.Sort(cuts)
		at := func(t float64) Point3 { return a.Plan().Add(t, d).At(a[2] + t*(b[2]-a[2])).Round() }
		for k := 1; k < len(cuts); k++ {
			from, to := at(cuts[k-1]), at(cuts[k])
			if cuts[k]-cuts[k-1] < 1e-9 || from.Plan() == to.Plan() {
				continue
			}
			on, away := ring.Nearest(at((cuts[k-1] + cuts[k]) / 2).Plan())
			if away >= onBoundary && !ring.Contains(on.Add(1, at((cuts[k-1]+cuts[k])/2).Plan().Sub(on))) {
				open = false
				continue
			}
			for _, p := range []*Point3{&from, &to} {
				if _, away := ring.Nearest(p.Plan()); away < onBoundary {
					*p = r.put(*p)
				}
			}
			if away < onBoundary { // it is the edge itself
				open = false
				continue
			}
			if n := len(pieces); open && pieces[n-1][len(pieces[n-1])-1].Plan() == from.Plan() {
				pieces[n-1] = append(pieces[n-1], to)
			} else {
				pieces = append(pieces, []Point3{from, to})
			}
			open = true
		}
	}
	return pieces
}

// overStep reports whether the way between two places passes the top or the foot of a wall or bank, so that the depth
// at both says nothing about the depth in between.
func (p *plot) overStep(a, b Point2) bool {
	return slices.ContainsFunc(p.steps, func(s step) bool { return crossed(a, b, s.top) || crossed(a, b, s.foot) })
}

// broken reports whether the surface is another one, or steps, somewhere between two places.
func (p *plot) broken(a, b Point2) bool {
	return p.overStep(a, b) || slices.ContainsFunc(p.graded, func(g *graded) bool {
		return g.built() && (g.covers(a) != g.covers(b) || !g.covers(a) && crossed(a, b, lift(append(slices.Clone(g.ring), g.ring[0]), 0)))
	})
}

func (w *work) bank(e *building.Element, item SiteItem) *Bank {
	b := &Bank{SiteItem: item, Top: w.onTerrain(w.at(e.Line)), Foot: []Point3{}, Facets: [][]Point3{}}
	b.Length = r1(lengthOf(b.Top))
	if len(e.Foot) == 0 {
		return b
	}
	top, foot, high := w.edges(e)
	b.Foot = w.onTerrain(plane.PlanRing(foot))
	if ring := between(top, foot); ring != nil {
		b.Facets = w.draped(w.Difference(w.Sound(ring), union(w, w.plot.house)))
	}
	if !high || !apart(top, foot) {
		return b
	}
	b.Top, b.Foot = top, foot
	for i := range b.Top {
		b.Top[i] = b.Top[i].Round()
	}
	for i := range b.Foot {
		b.Foot[i] = b.Foot[i].Round()
	}
	middle := func(line []Point3) Point3 {
		half, before := lengthOf(line)/2, 0.0
		for i := 1; i < len(line); i++ {
			leg := plane.Dist(line[i-1].Plan(), line[i].Plan())
			if before+leg >= half && leg > 0 {
				return between3(line[i-1], line[i], (half-before)/leg)
			}
			before += leg
		}
		return line[len(line)-1]
	}
	p := middle(top)
	q := alongLine(foot, p.Plan())
	sigma, from := 0.0, []Provenance{}
	for _, id := range slices.Concat(e.Line, e.Foot) {
		if s, ok := w.plot.sigmas[id]; ok {
			sigma, from = max(sigma, s), append(from, w.plot.levels[id])
		}
	}
	sigma *= math.Sqrt2
	who := observation.Weakest(from...)
	run := plane.Dist(p.Plan(), q.Plan())
	b.Height = pointer(quantity(p[2]-q[2], sigma, who))
	b.Pitch = pointer(r1(math.Atan2(p[2]-q[2], run) * 180 / math.Pi))
	return b
}

// between is the ground from the top down to the foot, nil when the two cross.
func between(top, foot []Point3) plane.Ring {
	ring := plane.PlanRing(top)
	for _, p := range slices.Backward(foot) {
		ring = append(ring, p.Plan())
	}
	if ring = counterClockwise(ring); ring.Crossing() {
		return nil
	}
	return ring
}

func between3(a, b Point3, t float64) Point3 {
	return Point3{a[0] + t*(b[0]-a[0]), a[1] + t*(b[1]-a[1]), a[2] + t*(b[2]-a[2])}
}

func lengthOf(line []Point3) float64 {
	sum := 0.0
	for i := 1; i < len(line); i++ {
		sum += plane.Dist(line[i-1].Plan(), line[i].Plan())
	}
	return sum
}

// retaining is a garden wall between two levels: it stands on the lower one, and its height counts from there. Without a
// measured height it is as high as the ground behind it.
func (w *work) retaining(e *building.Element, item SiteItem) *Barrier {
	top, foot, high := w.edges(e)
	if !high || !apart(top, foot) {
		return nil
	}
	drop := 0.0
	for _, p := range top {
		drop = max(drop, p[2]-alongLine(foot, p.Plan())[2])
	}
	result := &Barrier{
		SiteItem: item, Line: roundedAll(top), Foot: roundedAll(foot), Length: r1(lengthOf(top)),
		Height: w.siteSize(e.ID, "height", drop), Width: w.siteSize(e.ID, "width", w.b.Registry.Size(e.Type)[1]), Solids: []Solid{},
	}
	ring := slices.Clone(top)
	for _, p := range slices.Backward(foot) {
		ring = append(ring, p)
	}
	if plane.PlanRing(ring).Crossing() {
		return result
	}
	if plane.PlanRing(ring).DoubleArea() < 0 {
		slices.Reverse(ring)
	}
	bottom := make([]Point3, len(ring))
	upper := make([]Point3, len(ring))
	for i, p := range ring {
		low := alongLine(foot, p.Plan())[2]
		bottom[i] = p.Plan().At(low).Round()
		if e := result.Height; e.Provenance == observation.Assumed && !e.Determined {
			upper[i] = p.Plan().At(alongLine(top, p.Plan())[2]).Round()
		} else {
			upper[i] = p.Plan().At(low + e.number()).Round()
		}
	}
	result.Solids = append(result.Solids, w.prism("body", bottom, upper))
	return result
}

func roundedAll(line []Point3) []Point3 {
	result := make([]Point3, len(line))
	for i, p := range line {
		result[i] = p.Round()
	}
	return result
}
