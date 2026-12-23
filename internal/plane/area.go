package plane

import (
	"cmp"
	"math"
	"slices"

	"github.com/peterstace/simplefeatures/geom"
)

// Area is one polygon: the outer ring, then the holes. Unlike a Shape it answers questions about lines and points
// without any preparation, which counts when there are many thousands of them.
type Area []Ring

// Areas lists the polygons of a shape.
func (s Shape) Areas() []Area {
	var result []Area
	for _, p := range s.polygons() {
		area := Area{outer(p)}
		for i := range p.NumInteriorRings() {
			area = append(area, ringOf(p.InteriorRingN(i)))
		}
		result = append(result, area)
	}
	return result
}

// Shape turns the polygon back into something that can be combined with others.
func (a Area) Shape() Shape {
	if len(a) == 0 || len(a[0]) < 3 {
		return Shape{}
	}
	rings := make([]geom.LineString, len(a))
	for i, r := range a {
		rings[i] = lineString(r, true)
	}
	return Shape{geom.NewPolygon(rings).AsGeometry(), true}
}

// Collect makes one shape of polygons that do not overlap.
func Collect(areas []Area) Shape {
	var polygons []geom.Polygon
	for _, a := range areas {
		if s := a.Shape(); !s.Empty() {
			polygons = append(polygons, s.g.MustAsPolygon())
		}
	}
	return Shape{geom.NewMultiPolygon(polygons).AsGeometry(), true}
}

// Size is the area in mm².
func (a Area) Size() float64 {
	sum := 0.0
	for i, r := range a {
		if s := math.Abs(r.signed()); i == 0 {
			sum += s
		} else {
			sum -= s
		}
	}
	return sum
}

// signed is the area, positive when the ring runs counter-clockwise, without rounding.
func (r Ring) signed() float64 {
	sum := 0.0
	for i := 1; i+1 < len(r); i++ {
		sum += r[i].Sub(r[0]).Cross(r[i+1].Sub(r[0]))
	}
	return sum / 2
}

// Bounds returns the lower left and the upper right corner.
func (a Area) Bounds() (low, high P2) { return a[0].Bounds() }

// Contains reports whether a point is inside; on the outline the answer is either.
func (a Area) Contains(p P2) bool {
	inside := false
	for _, r := range a {
		for i, b := range r {
			c := r[(i+1)%len(r)]
			if (b[1] > p[1]) != (c[1] > p[1]) && p[0] < b[0]+(p[1]-b[1])/(c[1]-b[1])*(c[0]-b[0]) {
				inside = !inside
			}
		}
	}
	return inside
}

// onOutline reports whether a point lies on the outline within a thousandth of a millimetre.
func (a Area) onOutline(p P2) bool {
	const near = 1e-3
	for _, r := range a {
		for i, b := range r {
			c := r[(i+1)%len(r)]
			if min(b[0], c[0]) <= p[0]+near && p[0]-near <= max(b[0], c[0]) &&
				min(b[1], c[1]) <= p[1]+near && p[1]-near <= max(b[1], c[1]) && SegmentDistance(p, b, c) < near {
				return true
			}
		}
	}
	return false
}

// Span is a part of a line from p to q: 0 is p, 1 is q.
type Span [2]float64

// Covered returns the parts of the line from p to q that lie inside or on the outline, in order.
func (a Area) Covered(p, q P2) []Span {
	d := q.Sub(p)
	size := d.Dot(d)
	if size == 0 {
		return nil
	}
	cuts := []float64{0, 1}
	low, high := P2{min(p[0], q[0]) - 1e-6, min(p[1], q[1]) - 1e-6}, P2{max(p[0], q[0]) + 1e-6, max(p[1], q[1]) + 1e-6}
	for _, r := range a {
		for i, b := range r {
			c := r[(i+1)%len(r)]
			if max(b[0], c[0]) < low[0] || min(b[0], c[0]) > high[0] || max(b[1], c[1]) < low[1] || min(b[1], c[1]) > high[1] {
				continue
			}
			sb, sc := d.Cross(b.Sub(p)), d.Cross(c.Sub(p))
			if near := 1e-9 * size; math.Abs(sb) <= near && math.Abs(sc) <= near { // the line runs along this side
				cuts = append(cuts, b.Sub(p).Dot(d)/size, c.Sub(p).Dot(d)/size)
				continue
			}
			if (sb > 0) != (sc > 0) || sb == 0 || sc == 0 {
				f := sb / (sb - sc)
				cuts = append(cuts, b.Add(f, c.Sub(b)).Sub(p).Dot(d)/size)
			}
		}
	}
	slices.Sort(cuts)
	var result []Span
	last := 0.0
	least := 1e-6 / math.Sqrt(size)
	for _, t := range cuts {
		if t >= 1-least { // a computed cut at the end is the end, whatever the last bits say
			t = 1
		}
		if t-last <= least {
			continue
		}
		middle := p.Add((last+t)/2, d)
		if a.Contains(middle) || a.onOutline(middle) {
			if n := len(result); n > 0 && last-result[n-1][1] <= least {
				result[n-1][1] = t
			} else {
				result = append(result, Span{last, t})
			}
		}
		last = t
	}
	return result
}

// Rest is what the spans leave of the whole line; they may overlap and stand in any order. Gaps that come from
// rounding are none.
func Rest(spans []Span) []Span {
	slices.SortFunc(spans, func(a, b Span) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	var result []Span
	const least = 1e-9
	at := 0.0
	for _, s := range spans {
		if s[0] > at+least {
			result = append(result, Span{at, s[0]})
		}
		at = max(at, s[1])
	}
	if at < 1-least {
		result = append(result, Span{at, 1})
	}
	return result
}

// Line is an open or, when its ends are equal, a closed line.
type Line []P2

// Length in mm.
func (l Line) Length() float64 {
	sum := 0.0
	for i := 1; i < len(l); i++ {
		sum += Dist(l[i-1], l[i])
	}
	return sum
}

// Closed reports whether the line ends where it starts.
func (l Line) Closed() bool { return len(l) > 3 && l[0] == l[len(l)-1] }

// Distance of a point from the line.
func (l Line) Distance(p P2) float64 {
	best := math.Inf(1)
	for i := 1; i < len(l); i++ {
		best = min(best, SegmentDistance(p, l[i-1], l[i]))
	}
	return best
}

// Outlines returns the closed lines around the polygons.
func Outlines(areas []Area) []Line {
	var result []Line
	for _, a := range areas {
		for _, r := range a {
			result = append(result, append(slices.Clone(Line(r)), r[0]))
		}
	}
	return result
}

// Split cuts a line into what lies inside or on the outline of the polygons and what does not.
func (l Line) Split(areas []Area) (inside, outside []Line) {
	appendTo := func(all []Line, open bool, p, q P2) []Line {
		if n := len(all); open && n > 0 && Dist(all[n-1][len(all[n-1])-1], p) < 1e-6 {
			all[n-1] = append(all[n-1], q)
			return all
		}
		return append(all, Line{p, q})
	}
	var inOpen, outOpen bool
	for i := 1; i < len(l); i++ {
		p, q := l[i-1], l[i]
		if p == q {
			continue
		}
		d := q.Sub(p)
		point := func(t float64) P2 {
			switch t {
			case 0:
				return p
			case 1:
				return q
			}
			return p.Add(t, d)
		}
		var covered []Span
		for _, a := range areas {
			low, high := a.Bounds()
			low, high = low.Add(-1e-6, P2{1, 1}), high.Add(1e-6, P2{1, 1}) // a line on the outline is inside
			if low[0] <= max(p[0], q[0]) && min(p[0], q[0]) <= high[0] && low[1] <= max(p[1], q[1]) && min(p[1], q[1]) <= high[1] {
				covered = append(covered, a.Covered(p, q)...)
			}
		}
		free := Rest(covered)
		for _, s := range free {
			outside = appendTo(outside, outOpen && s[0] == 0, point(s[0]), point(s[1]))
		}
		used := Rest(slices.Clone(free))
		for _, s := range used {
			inside = appendTo(inside, inOpen && s[0] == 0, point(s[0]), point(s[1]))
		}
		outOpen = len(free) > 0 && free[len(free)-1][1] == 1
		inOpen = len(used) > 0 && used[len(used)-1][1] == 1
	}
	return inside, outside
}

// Simplify leaves out vertices that are closer than a tolerance to the line without them.
func (l Line) Simplify(tolerance float64) Line {
	if len(l) < 3 {
		return l
	}
	keep := thinned(l, tolerance)
	var result Line
	for i, p := range l {
		if keep[i] {
			result = append(result, p)
		}
	}
	return result
}

// Merge joins lines that meet end to end, keeps what lies on top of each other once, and cuts them where three or
// more meet or where two cross.
func Merge(lines []Line) []Line {
	n := network{number: map[[2]int64]int{}, unused: map[[2]int]bool{}}
	n.build(lines)
	var result []Line
	walk := func(from, to int) {
		chain := Line{n.nodes[from], n.nodes[to]}
		n.use(from, to)
		for at, before := to, from; len(n.links[at]) == 2; {
			next := n.links[at][0]
			if next == before {
				next = n.links[at][1]
			}
			if !n.unused[edge(at, next)] {
				break
			}
			n.use(at, next)
			chain = append(chain, n.nodes[next])
			before, at = at, next
		}
		result = append(result, chain)
	}
	for pass := range 2 { // first from the ends and forks, then what is left: rings
		for from, links := range n.links {
			if pass == 0 && len(links) == 2 {
				continue
			}
			for _, to := range links {
				if n.unused[edge(from, to)] {
					walk(from, to)
				}
			}
		}
	}
	return result
}

// network is a set of points and the straight lines between them.
type network struct {
	nodes  []P2
	links  [][]int
	number map[[2]int64]int
	unused map[[2]int]bool
}

func edge(a, b int) [2]int { return [2]int{min(a, b), max(a, b)} }

func (n *network) use(a, b int) { delete(n.unused, edge(a, b)) }

func (n *network) node(p P2) int {
	p = p.settled()
	key := [2]int64{int64(math.Round(p[0] * 1e3)), int64(math.Round(p[1] * 1e3))}
	i, known := n.number[key]
	if !known {
		i = len(n.nodes)
		n.number[key] = i
		n.nodes, n.links = append(n.nodes, p), append(n.links, nil)
	}
	return i
}

func (n *network) link(a, b int) {
	if a != b && !n.unused[edge(a, b)] {
		n.unused[edge(a, b)] = true
		n.links[a], n.links[b] = append(n.links[a], b), append(n.links[b], a)
	}
}

type segment struct {
	p, q P2
	cuts []float64
}

// touch cuts a segment at a point that lies on it.
func (s *segment) touch(p P2) {
	d := s.q.Sub(s.p)
	if t := p.Sub(s.p).Dot(d) / d.Dot(d); t > 0 && t < 1 && Dist(s.p.Add(t, d), p) < 1e-3 {
		s.cuts = append(s.cuts, t)
	}
}

func (s *segment) cross(o *segment) {
	s.touch(o.p)
	s.touch(o.q)
	o.touch(s.p)
	o.touch(s.q)
	u, v := s.q.Sub(s.p), o.q.Sub(o.p)
	if cross := u.Cross(v); cross != 0 {
		w := o.p.Sub(s.p)
		if t, f := w.Cross(v)/cross, w.Cross(u)/cross; t > 0 && t < 1 && f > 0 && f < 1 {
			s.cuts, o.cuts = append(s.cuts, t), append(o.cuts, f)
		}
	}
}

func (n *network) build(lines []Line) {
	var segments []*segment
	for _, l := range lines {
		for i := 1; i < len(l); i++ {
			if p, q := l[i-1].settled(), l[i].settled(); p.Compare(q) < 0 {
				segments = append(segments, &segment{p: p, q: q})
			} else if p != q {
				segments = append(segments, &segment{p: q, q: p})
			}
		}
	}
	slices.SortFunc(segments, func(a, b *segment) int { return cmp.Or(a.p.Compare(b.p), a.q.Compare(b.q)) })
	segments = slices.CompactFunc(segments, func(a, b *segment) bool { return a.p == b.p && a.q == b.q })
	const near = 1e-3
	for i, s := range segments {
		for _, o := range segments[i+1:] {
			if o.p[0] > s.q[0]+near {
				break
			}
			if max(o.p[1], o.q[1]) >= min(s.p[1], s.q[1])-near && min(o.p[1], o.q[1]) <= max(s.p[1], s.q[1])+near {
				s.cross(o)
			}
		}
	}
	for _, s := range segments {
		slices.Sort(s.cuts)
		last := n.node(s.p)
		for _, t := range s.cuts {
			next := n.node(s.p.Add(t, s.q.Sub(s.p)))
			n.link(last, next)
			last = next
		}
		n.link(last, n.node(s.q))
	}
}

// Polygonize returns the faces that lines enclose. The lines have to meet at their ends.
func Polygonize(lines []Line) []Ring {
	n := network{number: map[[2]int64]int{}, unused: map[[2]int]bool{}}
	for _, l := range lines {
		for i := 1; i < len(l); i++ {
			n.link(n.node(l[i-1]), n.node(l[i]))
		}
	}
	for changed := true; changed; { // a line with a loose end encloses nothing
		changed = false
		for a := range n.links {
			if len(n.links[a]) == 1 {
				b := n.links[a][0]
				n.links[a] = nil
				n.links[b] = slices.DeleteFunc(n.links[b], func(i int) bool { return i == a })
				changed = true
			}
		}
	}
	angle := func(from, to int) float64 {
		d := n.nodes[to].Sub(n.nodes[from])
		return math.Atan2(d[1], d[0])
	}
	for a, links := range n.links {
		slices.SortFunc(links, func(b, c int) int { return cmp.Compare(angle(a, b), angle(a, c)) })
	}
	seen := map[[2]int]bool{}
	var result []Ring
	for a, links := range n.links {
		for _, b := range links {
			var r Ring
			for from, to := a, b; !seen[[2]int{from, to}]; {
				seen[[2]int{from, to}] = true
				r = append(r, n.nodes[from])
				around := n.links[to]
				back := slices.Index(around, from)
				from, to = to, around[(back+len(around)-1)%len(around)]
			}
			if len(r) > 2 && r.signed() > 0 {
				result = append(result, r)
			}
		}
	}
	return result
}

// RectangleAround returns the smallest rectangle at any angle around points.
func RectangleAround(pts []P2) Ring {
	hull := convexHull(pts)
	if len(hull) < 3 {
		return hull
	}
	var best Ring
	size := math.Inf(1)
	for i, p := range hull {
		u := Unit(p, hull[(i+1)%len(hull)])
		v := Left(u)
		low, high := P2{math.Inf(1), math.Inf(1)}, P2{math.Inf(-1), math.Inf(-1)}
		for _, q := range hull {
			for k, along := range [2]float64{q.Dot(u), q.Dot(v)} {
				low[k], high[k] = min(low[k], along), max(high[k], along)
			}
		}
		if s := (high[0] - low[0]) * (high[1] - low[1]); s < size*(1-1e-9) {
			size = s
			corner := func(a, b float64) P2 { return P2{}.Add(a, u).Add(b, v) }
			best = Ring{corner(low[0], low[1]), corner(high[0], low[1]), corner(high[0], high[1]), corner(low[0], high[1])}
		}
	}
	return best
}

// convexHull runs counter-clockwise without points on its sides.
func convexHull(pts []P2) Ring {
	pts = slices.Compact(slices.SortedFunc(slices.Values(pts), P2.Compare))
	if len(pts) < 3 {
		return pts
	}
	half := func(pts []P2) Ring {
		var r Ring
		for _, p := range pts {
			for len(r) > 1 && r[len(r)-1].Sub(r[len(r)-2]).Cross(p.Sub(r[len(r)-1])) <= 0 {
				r = r[:len(r)-1]
			}
			r = append(r, p)
		}
		return r[:len(r)-1]
	}
	lower := half(pts)
	slices.Reverse(pts)
	return append(lower, half(pts)...)
}

// ClipConvex returns the part of a ring inside a counter-clockwise convex ring. Where it consists of several pieces
// they hang together by lines without width; its area is right all the same.
func (r Ring) ClipConvex(window Ring) Ring {
	for i, a := range window {
		if len(r) == 0 {
			return nil
		}
		d := window[(i+1)%len(window)].Sub(a)
		var next Ring
		last := r[len(r)-1]
		before := d.Cross(last.Sub(a))
		for _, p := range r {
			side := d.Cross(p.Sub(a))
			if (side >= 0) != (before >= 0) {
				next = append(next, last.Add(before/(before-side), p.Sub(last)))
			}
			if side >= 0 {
				next = append(next, p)
			}
			last, before = p, side
		}
		r = next
	}
	return r
}

// Shared is the area that a polygon has in common with a counter-clockwise convex ring.
func (a Area) Shared(window Ring) float64 {
	sum := 0.0
	for i, r := range a {
		if s := math.Abs(r.ClipConvex(window).signed()); i == 0 {
			sum += s
		} else {
			sum -= s
		}
	}
	return max(sum, 0)
}

// Moved shifts the polygon.
func (a Area) Moved(by P2) Area {
	result := make(Area, len(a))
	for i, r := range a {
		result[i] = make(Ring, len(r))
		for j, p := range r {
			result[i][j] = p.Add(1, by)
		}
	}
	return result
}

// Around is everything closer to a line than a distance. With flat ends it does not reach beyond them.
func (k *Kit) Around(l Line, distance float64, flat bool) Shape {
	if len(l) < 2 || l.Length() == 0 {
		return Shape{}
	}
	options := []geom.BufferOption{geom.BufferQuadSegments(16)}
	if flat {
		options = append(options, geom.BufferEndCapFlat())
	}
	return k.run(func([]geom.Geometry) (geom.Geometry, error) {
		return geom.Buffer(lineString(l, false).AsGeometry(), distance, options...)
	}, Box(l[0], l[len(l)-1]))
}

// Grow moves the outline outwards, or inwards for a negative distance, and rounds outer corners.
func (k *Kit) Grow(s Shape, distance float64) Shape {
	if s = k.repair(s); s.Empty() {
		return Shape{}
	}
	return k.run(func(in []geom.Geometry) (geom.Geometry, error) {
		return geom.Buffer(in[0], distance, geom.BufferQuadSegments(16))
	}, s)
}

// Inner is the area inside a ring, also of one that crosses itself.
func (k *Kit) Inner(r Ring) Shape {
	s := Polygon(r)
	if s.Empty() || r.Simple() {
		return s
	}
	return k.Valid(r)
}

// Simple reports whether a ring encloses an area without crossing or touching itself.
func (r Ring) Simple() bool { return len(r) > 2 && Polygon(r).g.Validate() == nil }

// RowThrough returns the parts of the horizontal line at y that lie inside a polygon, from left to right.
func RowThrough(y float64, a Area) [][2]float64 { return crossings(y, a...) }
