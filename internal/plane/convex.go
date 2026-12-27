package plane

import (
	"math"
	"slices"
)

// Convex is a body with flat sides and without dents. Everything that asks where a body really is, and not only where the
// box around it is, asks one of these: a solid of the geometry is made of one or more of them, see Kit.Convex.
type Convex struct {
	Corners []P3
	faces   [][]P3
	sides   []side
	edges   []P3 // see directions
}

// side is the plane of a face: everything of the body has n·p <= d. n has the length 1 and points outwards.
type side struct {
	n P3
	d float64
}

const (
	flatEnough = 1.0  // mm by which a corner may leave a flat side; coordinates are rounded to tenths
	noFace     = 1.0  // mm²; the direction of a smaller face says nothing
	noTurn     = 1e-3 // of two directions that count as the same
)

func dot3(p, q P3) float64 { return p[0]*q[0] + p[1]*q[1] + p[2]*q[2] }

func cross3(p, q P3) P3 {
	return P3{p[1]*q[2] - p[2]*q[1], p[2]*q[0] - p[0]*q[2], p[0]*q[1] - p[1]*q[0]}
}

func along3(p P3, factor float64, v P3) P3 {
	return P3{p[0] + factor*v[0], p[1] + factor*v[1], p[2] + factor*v[2]}
}

func sub3(p, q P3) P3 { return along3(p, -1, q) }

func length3(p P3) float64 { return math.Sqrt(dot3(p, p)) }

// across is twice the area of a ring in space as a vector at right angles to it.
func across(ring []P3) (n P3) {
	for i, p := range ring[1:max(len(ring)-1, 1)] {
		n = along3(n, 1, cross3(sub3(p, ring[0]), sub3(ring[i+2], ring[0])))
	}
	return n
}

// Convex takes apart what lies between two rings of as many corners: a solid without dents is one body, every other one
// has a body for each triangle of its ends. When it cannot be taken apart, which exact says, the bodies take up more room
// than the solid.
func (k *Kit) Convex(bottom, top []P3) (bodies []Convex, exact bool) {
	n := len(top)
	if n < 3 || len(bottom) != n {
		return nil, true
	}
	whole, dents := between(bottom, top)
	if !dents {
		return []Convex{whole}, true
	}
	triangles, exact := k.Ends(bottom, top)
	if !exact {
		return []Convex{whole}, false
	}
	var result []Convex
	for _, t := range triangles {
		x, _ := between([]P3{bottom[t[0]], bottom[t[1]], bottom[t[2]]}, []P3{top[t[0]], top[t[1]], top[t[2]]})
		if len(x.sides) > 0 {
			result = append(result, x)
		}
	}
	return result, true
}

// Around is one body around both rings. Of a solid with dents it takes up more room than the solid.
func Around(bottom, top []P3) Convex {
	if len(top) < 3 || len(bottom) != len(top) {
		return Convex{}
	}
	x, _ := between(bottom, top)
	return x
}

// Ends are triangles that cover the two ends of a solid, as indices into both. The rings may lie beside each other and
// stand upright. They are exact unless the outline has too many corners or crosses itself: then triangles around its first
// corner cover it and more.
func (k *Kit) Ends(bottom, top []P3) (triangles [][3]int, exact bool) {
	n := across(top)
	ring := top
	if other := across(bottom); length3(other) > length3(n) {
		n, ring = other, bottom
	}
	drop := 2 // the direction in which most of the ring can be seen
	for i := range 2 {
		if Round(math.Abs(n[i]), 0) > Round(math.Abs(n[drop]), 0) {
			drop = i
		}
	}
	seen := make(Ring, len(ring))
	for i, p := range ring {
		seen[i] = P2{p[(drop+1)%3], p[(drop+2)%3]}.Round()
	}
	if len(ring) <= MaxCorners && seen.Simple() {
		if failed := k.Try(func() { triangles = k.triangulate(seen) }); failed == nil {
			return triangles, true
		}
	}
	triangles = nil
	for i := 1; i+1 < len(ring); i++ {
		triangles = append(triangles, [3]int{0, i, i + 1})
	}
	return triangles, false
}

// between is the body between two rings. It has dents when a corner lies in front of one of its sides.
func between(bottom, top []P3) (x Convex, dents bool) {
	n := len(top)
	faces := [][]P3{bottom, top}
	for i := range n {
		j := (i + 1) % n
		faces = append(faces, []P3{bottom[i], bottom[j], top[j], top[i]})
	}
	x = convexOf(slices.Concat(bottom, top), faces)
	for i, s := range x.sides {
		for _, p := range x.faces[i] {
			dents = dents || Round(s.d-dot3(s.n, p), 3) > flatEnough
		}
	}
	return x, dents
}

func convexOf(corners []P3, faces [][]P3) Convex {
	x := Convex{Corners: corners}
	middle := middle3(corners)
	for _, f := range faces {
		n := across(f)
		size := length3(n)
		if size < 2*noFace {
			continue
		}
		n = along3(P3{}, 1/size, n)
		if dot3(n, sub3(f[0], middle)) < 0 {
			n = along3(P3{}, -1, n)
		}
		s := side{n, math.Inf(-1)}
		for _, p := range corners {
			s.d = max(s.d, dot3(n, p))
		}
		x.faces, x.sides = append(x.faces, f), append(x.sides, s)
	}
	return x
}

// directions are those of the edges. Finding out which ones are the same takes longer than everything else about a body,
// so it waits until somebody asks.
func (x *Convex) directions() []P3 {
	if x.edges != nil {
		return x.edges
	}
	for _, f := range x.faces {
		for i, p := range f {
			d := sub3(f[(i+1)%len(f)], p)
			length := length3(d)
			if length < 0.1 {
				continue
			}
			d = along3(P3{}, 1/length, d)
			if !slices.ContainsFunc(x.edges, func(e P3) bool { return length3(cross3(d, e)) < noTurn }) {
				x.edges = append(x.edges, d)
			}
		}
	}
	return x.edges
}

// Empty reports whether there is nothing.
func (x *Convex) Empty() bool { return len(x.sides) == 0 }

// Bounds are the corners of the box around it.
func (x *Convex) Bounds() (low, high P3) {
	low, high = P3{math.Inf(1), math.Inf(1), math.Inf(1)}, P3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, p := range x.Corners {
		for i := range p {
			low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
		}
	}
	return low, high
}

// Plan is the body seen from above.
func (x *Convex) Plan() Ring {
	points := make([]P2, len(x.Corners))
	for i, p := range x.Corners {
		points[i] = p.Plan()
	}
	return Hull(points...).Outline()
}

// Cut keeps what has n·p <= d.
func (x *Convex) Cut(n P3, d float64) Convex {
	over := func(p P3) float64 { return dot3(n, p) - d }
	in, out := false, false
	for _, p := range x.Corners {
		in, out = in || over(p) < 0, out || over(p) > 0
	}
	switch {
	case !in:
		return Convex{}
	case !out:
		return *x
	}
	var faces [][]P3
	var corners, rim []P3
	for _, f := range x.faces {
		var kept []P3
		for i, p := range f {
			q := f[(i+1)%len(f)]
			u, v := over(p), over(q)
			if u <= 0 {
				kept = append(kept, p)
			}
			if u < 0 && v > 0 || u > 0 && v < 0 {
				at := along3(p, u/(u-v), sub3(q, p))
				kept, rim = append(kept, at), append(rim, at)
			} else if u == 0 {
				rim = append(rim, p)
			}
		}
		if len(kept) > 0 {
			corners = append(corners, kept...)
		}
		if len(kept) >= 3 {
			faces = append(faces, kept)
		}
	}
	if len(rim) >= 3 {
		faces = append(faces, around3(rim, n))
	}
	return convexOf(corners, faces)
}

// around3 puts points of one plane in order around their middle.
func around3(points []P3, n P3) []P3 {
	middle := middle3(points)
	least := 0
	for i := range n {
		if math.Abs(n[i]) < math.Abs(n[least]) {
			least = i
		}
	}
	var axis P3
	axis[least] = 1
	u := cross3(n, axis)
	v := cross3(n, u)
	turn := func(p P3) float64 {
		return math.Atan2(dot3(sub3(p, middle), v)/length3(v), dot3(sub3(p, middle), u)/length3(u))
	}
	ring := slices.Clone(points)
	slices.SortStableFunc(ring, func(a, b P3) int {
		if turn(a) < turn(b) {
			return -1
		} else if turn(a) > turn(b) {
			return 1
		}
		return 0
	})
	return ring
}

// Over is the part that is more than a height above a surface that goes on in all directions.
func (x *Convex) Over(p Plane, height float64) Convex { return x.Cut(P3{p.A, p.B, -1}, -p.C-height) }

// Column is the part whose plan lies in a triangle or another ring without dents that runs counter-clockwise.
func (x *Convex) Column(ring Ring) Convex {
	result := *x
	for i, a := range ring {
		b := ring[(i+1)%len(ring)]
		if a == b || result.Empty() {
			continue
		}
		n := Unit(b, a)
		result = result.Cut(Left(n).At(0), Left(n).Dot(a))
	}
	return result
}

// Section is where a surface that goes on in all directions cuts through the body, seen from above. It has no corners when
// the body only touches it.
func (x *Convex) Section(p Plane) Ring {
	var points []P2
	for _, f := range x.faces {
		for i, a := range f {
			b := f[(i+1)%len(f)]
			u, v := a[2]-p.Z(a.Plan()), b[2]-p.Z(b.Plan())
			if u < 0 && v >= 0 || u >= 0 && v < 0 {
				points = append(points, along3(a, u/(u-v), sub3(b, a)).Plan())
			}
		}
	}
	if len(points) < 3 {
		return nil
	}
	return Hull(points...).Outline()
}

// Enters reports whether a straight line from a to b goes through the inside, and not only along a side.
func (x *Convex) Enters(a, b P3) bool {
	_, _, ok := x.Span(a, b)
	return ok
}

// Span is the part of a straight line from a to b that lies inside, as shares of its length.
func (x *Convex) Span(a, b P3) (from, to float64, ok bool) {
	return x.span(a, b, 0.5) // coordinates are rounded to tenths
}

// span leaves out what is less than skin (mm) below the surface.
func (x *Convex) span(a, b P3, skin float64) (from, to float64, ok bool) {
	from, to = 0, 1
	d := sub3(b, a)
	for _, s := range x.sides {
		here, rise := dot3(s.n, a)-s.d+skin, dot3(s.n, d)
		switch {
		case math.Abs(rise) < 1e-9:
			if here > 0 {
				return 0, 0, false
			}
		case rise > 0:
			to = min(to, -here/rise)
		default:
			from = max(from, -here/rise)
		}
	}
	return from, to, len(x.sides) > 0 && from <= to
}

// Gap is the distance of a straight line from a to b, 0 when it goes through.
func (x *Convex) Gap(a, b P3) float64 {
	if _, _, through := x.span(a, b, 0); through {
		return 0
	}
	least := math.Inf(1)
	for i, f := range x.faces {
		for k, p := range f {
			q, r := Nearest3(a, b, p, f[(k+1)%len(f)])
			least = min(least, Dist3(q, r))
		}
		for _, p := range []P3{a, b} { // in front of the middle of a face
			away := dot3(x.sides[i].n, p) - x.sides[i].d
			if away < 0 || away >= least {
				continue
			}
			foot, before, centre := along3(p, -away, x.sides[i].n), true, middle3(f)
			for k, c := range f {
				out := cross3(sub3(f[(k+1)%len(f)], c), x.sides[i].n)
				if dot3(out, sub3(centre, c)) > 0 {
					out = along3(P3{}, -1, out)
				}
				before = before && dot3(out, sub3(foot, c)) <= 0
			}
			if before {
				least = away
			}
		}
	}
	return Round(least, 3)
}

func middle3(points []P3) (m P3) {
	for _, p := range points {
		m = along3(m, 1/float64(len(points)), p)
	}
	return m
}

// Work says how much Inside has to do for two bodies, in corners that are looked at. It grows with the third power of
// their corners.
func (x *Convex) Work(o *Convex) int {
	return (len(x.sides) + len(o.sides) + len(x.directions())*len(o.directions())) * (len(x.Corners) + len(o.Corners))
}

// Inside is how far one of two bodies has to be moved, in the direction in which that is least, until they only touch. It
// is 0 when they do not meet.
func (x *Convex) Inside(o *Convex) float64 {
	if x.Empty() || o.Empty() {
		return 0
	}
	least := math.Inf(1)
	try := func(n P3) bool {
		low, high, from, to := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, p := range x.Corners {
			d := dot3(n, p)
			low, high = min(low, d), max(high, d)
		}
		for _, p := range o.Corners {
			d := dot3(n, p)
			from, to = min(from, d), max(to, d)
		}
		least = min(least, high-from, to-low)
		return least > 0
	}
	for _, s := range slices.Concat(x.sides, o.sides) {
		if !try(s.n) {
			return 0
		}
	}
	for _, e := range x.directions() {
		for _, f := range o.directions() {
			n := cross3(e, f)
			if length := length3(n); length > 1e-3 && !try(along3(P3{}, 1/length, n)) {
				return 0
			}
		}
	}
	return Round(least, 3)
}

// Nearest3 are the places where two straight pieces come closest to each other.
func Nearest3(a, b, c, d P3) (p, q P3) {
	u, v, w := sub3(b, a), sub3(d, c), sub3(a, c)
	uu, uv, vv, uw, vw := dot3(u, u), dot3(u, v), dot3(v, v), dot3(u, w), dot3(v, w)
	clamp := func(x float64) float64 { return max(0, min(1, x)) }
	s, t := 0.0, 0.0
	if det := uu*vv - uv*uv; det > 1e-9*uu*vv {
		s = clamp((uv*vw - vv*uw) / det)
	}
	if vv > 0 {
		t = (uv*s + vw) / vv
	}
	// an end of the second piece is the nearest: look again for the place on the first
	if clamped := clamp(t); clamped != t || vv == 0 {
		t = clamped
		if uu > 0 {
			s = clamp((t*uv - uw) / uu)
		}
	}
	return along3(a, s, u), along3(c, t, v)
}

// Clip is what two rings without dents have in common, both counter-clockwise. It is much quicker than Intersection.
func Clip(a, b Ring) Ring {
	for i, p := range b {
		if len(a) == 0 {
			return nil
		}
		q := b[(i+1)%len(b)]
		d := q.Sub(p)
		side := func(at P2) float64 { return d[0]*(at[1]-p[1]) - d[1]*(at[0]-p[0]) }
		kept := make(Ring, 0, len(a)+1)
		for k, s := range a {
			t := a[(k+1)%len(a)]
			u, v := side(s), side(t)
			if u >= 0 {
				kept = append(kept, s)
			}
			if u < 0 && v > 0 || u > 0 && v < 0 {
				kept = append(kept, s.Add(u/(u-v), t.Sub(s)))
			}
		}
		a = kept
	}
	if len(a) < 3 {
		return nil
	}
	return a
}
