package plane

import (
	"cmp"
	"math"
	"slices"
)

// P2 is a point in the plan, P3 one with a height, both in mm.
type (
	P2 [2]float64
	P3 [3]float64
)

// Plan drops the height.
func (p P3) Plan() P2 { return P2{p[0], p[1]} }

// Round rounds every coordinate to 0.1 mm.
func (p P3) Round() P3 { return P3{R1(p[0]), R1(p[1]), R1(p[2])} }

// Round rounds both coordinates to 0.1 mm.
func (p P2) Round() P2 { return P2{R1(p[0]), R1(p[1])} }

// settled is the point on a grid of a millionth of a millimetre. Points are compared and put in order there: the last
// bits of a computed coordinate differ between processors and must not decide anything.
func (p P2) settled() P2 { return P2{Round(p[0], 6), Round(p[1], 6)} }

// At gives the point a height.
func (p P2) At(z float64) P3 { return P3{p[0], p[1], z} }

// Add moves a point by a multiple of a vector.
func (p P2) Add(factor float64, v P2) P2 { return P2{p[0] + factor*v[0], p[1] + factor*v[1]} }

// Sub returns the vector from q to p.
func (p P2) Sub(q P2) P2 { return P2{p[0] - q[0], p[1] - q[1]} }

// Dot is the scalar product.
func (p P2) Dot(q P2) float64 { return p[0]*q[0] + p[1]*q[1] }

// Cross is the z part of the vector product: positive when q lies to the left of p.
func (p P2) Cross(q P2) float64 { return p[0]*q[1] - p[1]*q[0] }

// Compare orders points by x, then y.
func (p P2) Compare(q P2) int { return cmp.Or(cmp.Compare(p[0], q[0]), cmp.Compare(p[1], q[1])) }

// Dist is the distance of two points.
func Dist(p, q P2) float64 { return math.Hypot(p[0]-q[0], p[1]-q[1]) }

// Dist3 is the distance of two points in space.
func Dist3(p, q P3) float64 { return math.Hypot(math.Hypot(p[0]-q[0], p[1]-q[1]), p[2]-q[2]) }

// Mid is the point halfway.
func Mid(p, q P2) P2 { return P2{(p[0] + q[0]) / 2, (p[1] + q[1]) / 2} }

// Unit is the direction from a to b; of two equal points it is zero.
func Unit(a, b P2) P2 {
	length := Dist(a, b)
	if length == 0 {
		length = 1
	}
	return P2{(b[0] - a[0]) / length, (b[1] - a[1]) / length}
}

// Left turns a vector by 90 degrees counter-clockwise.
func Left(u P2) P2 { return P2{-u[1], u[0]} }

// Ring is a closed line without the repeated end point.
type Ring []P2

// DoubleArea is twice the signed area, positive when the ring runs counter-clockwise. It is exact for coordinates
// in tenths of a millimetre.
func (r Ring) DoubleArea() float64 {
	sum := 0.0
	for i, p := range r {
		q := r[(i+1)%len(r)]
		sum += math.Round(p[0]*10)*math.Round(q[1]*10) - math.Round(q[0]*10)*math.Round(p[1]*10)
	}
	return sum / 100
}

// SquareMetres is the area without sign.
func (r Ring) SquareMetres() float64 { return math.Abs(r.DoubleArea()) / 2e6 }

// Perimeter in mm.
func (r Ring) Perimeter() float64 {
	sum := 0.0
	for i, p := range r {
		sum += Dist(r[(i+len(r)-1)%len(r)], p)
	}
	return sum
}

// Compare orders rings by their points.
func (r Ring) Compare(other Ring) int { return slices.CompareFunc(r, other, P2.Compare) }

// Weights express a point inside a ring by its corners: they add up to one, and the corners times their weights add up to
// the point (mean value coordinates). On a side only its two ends count. With the corners of another ring they give the
// point that lies there in the same place.
func (r Ring) Weights(p P2) []float64 {
	weights := make([]float64, len(r))
	total := 0.0
	for i, a := range r {
		j := (i + 1) % len(r)
		u, v := a.Sub(p), r[j].Sub(p)
		du, dv := math.Hypot(u[0], u[1]), math.Hypot(v[0], v[1])
		length := Dist(a, r[j])
		if length == 0 {
			continue
		}
		cross, dot := u.Cross(v), u.Dot(v)
		if dot <= 0 && math.Abs(cross) <= 1e-3*length { // a thousandth of a mm off this side
			clear(weights)
			weights[i], weights[j] = dv/(du+dv), du/(du+dv)
			return weights
		}
		if cross != 0 {
			half := (du*dv - dot) / cross // the tangent of half the angle between both
			weights[i] += half / du
			weights[j] += half / dv
			total += half/du + half/dv
		}
	}
	for i := range weights {
		weights[i] /= total
	}
	return weights
}

// Bounds returns the lower left and the upper right corner.
func (r Ring) Bounds() (low, high P2) {
	low, high = P2{math.Inf(1), math.Inf(1)}, P2{math.Inf(-1), math.Inf(-1)}
	for _, p := range r {
		for i := range p {
			low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
		}
	}
	return low, high
}

// Contains reports whether a point is inside or on the ring.
func (r Ring) Contains(p P2) bool {
	inside := false
	for i, a := range r {
		b := r[(i+1)%len(r)]
		side := b.Sub(a).Cross(p.Sub(a))
		if side == 0 && min(a[0], b[0]) <= p[0] && p[0] <= max(a[0], b[0]) &&
			min(a[1], b[1]) <= p[1] && p[1] <= max(a[1], b[1]) {
			return true
		}
		if (a[1] > p[1]) != (b[1] > p[1]) && (side > 0) == (b[1] > a[1]) {
			inside = !inside
		}
	}
	return inside
}

// Nearest returns the point of the line around the ring that is closest to p, and its distance.
func (r Ring) Nearest(p P2) (P2, float64) {
	best, distance := P2{}, math.Inf(1)
	for i, a := range r {
		on := nearestOnSegment(p, a, r[(i+1)%len(r)])
		if d := Dist(on, p); d < distance {
			best, distance = on, d
		}
	}
	return best, distance
}

func nearestOnSegment(p, a, b P2) P2 {
	d := b.Sub(a)
	size := d.Dot(d)
	if size == 0 {
		return a
	}
	return a.Add(min(max(p.Sub(a).Dot(d)/size, 0), 1), d)
}

// SegmentDistance is the distance of a point from the line between a and b.
func SegmentDistance(p, a, b P2) float64 { return Dist(p, nearestOnSegment(p, a, b)) }

// Clean rounds a ring, removes repeated points and spikes, and starts it at its lowest vertex, so that the result
// does not depend on where an algorithm began. It has to run counter-clockwise already.
func (r Ring) Clean() Ring {
	var pts Ring
	for _, p := range r {
		if p = p.Round(); len(pts) == 0 || p != pts[len(pts)-1] {
			pts = append(pts, p)
		}
	}
	for len(pts) > 1 && pts[0] == pts[len(pts)-1] {
		pts = pts[:len(pts)-1]
	}
	for k := pts.spike(); k >= 0; k = pts.spike() {
		pts = slices.Delete(pts, k, k+1)
		if n := len(pts); pts[(k+n-1)%n] == pts[k%n] { // the way there and back ended where it began
			pts = slices.Delete(pts, k%n, k%n+1)
		}
	}
	if len(pts) == 0 {
		return nil
	}
	first := 0
	for i, p := range pts {
		if p.Compare(pts[first]) < 0 {
			first = i
		}
	}
	return slices.Concat(pts[first:], pts[:first])
}

// spike finds a corner where the outline runs back on itself within 1 mm: left over from a cut, it encloses nothing.
func (r Ring) spike() int {
	if len(r) < 4 {
		return -1
	}
	for k, p := range r {
		u, v := r[(k+len(r)-1)%len(r)].Sub(p), r[(k+1)%len(r)].Sub(p)
		reach := max(math.Hypot(u[0], u[1]), math.Hypot(v[0], v[1]))
		if u.Dot(v) > 0 && math.Abs(u.Cross(v)) < reach {
			return k
		}
	}
	return -1
}

// Rectangle spans from along[0] to along[1] in direction u and from depth[0] to depth[1] in direction n.
func Rectangle(origin, u, n P2, along, depth [2]float64) Ring {
	corner := func(s, d float64) P2 { return origin.Add(s, u).Add(d, n).Round() }
	r := Ring{
		corner(along[0], depth[0]), corner(along[1], depth[0]), corner(along[1], depth[1]), corner(along[0], depth[1]),
	}
	if r.DoubleArea() <= 0 {
		slices.Reverse(r)
	}
	return r
}

// Offset moves every side r[i] -> r[i+1] of a counter-clockwise ring outwards by its own distance.
func (r Ring) Offset(out []float64) Ring {
	n := len(r)
	var result Ring
	for i, p := range r {
		u, v := Unit(r[(i+n-1)%n], p), Unit(p, r[(i+1)%n])
		a, b := out[(i+n-1)%n], out[i]
		turn := u.Cross(v)
		first := p.Add(-a, Left(u))
		if math.Abs(turn) < 0.02 { // straight on: a step where the distances differ
			result = append(result, first.Round())
			if math.Abs(a-b) >= 0.05 {
				result = append(result, p.Add(-b, Left(v)).Round())
			}
			continue
		}
		result = append(result, first.Add((b-a*u.Dot(v))/turn, u).Round())
	}
	return result
}

// Crossing reports whether two sides of the ring cross.
func (r Ring) Crossing() bool {
	side := func(o, a, b P2) float64 { return (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0]) }
	n := len(r)
	for i := range n {
		for j := i + 2; j < n; j++ {
			p, q, a, b := r[i], r[(i+1)%n], r[j], r[(j+1)%n]
			if j-i < n-1 && side(p, q, a)*side(p, q, b) < 0 && side(a, b, p)*side(a, b, q) < 0 {
				return true
			}
		}
	}
	return false
}

// Facing says whether two sides face each other: the gap between them, the overlap as shares of side a and the strip
// in between. direction is -1 for two rooms, +1 for a room and the outline around it.
func Facing(p, q, a, b P2, direction float64) (gap float64, span [2]float64, strip Ring, ok bool) {
	length := Dist(p, q)
	u := Unit(p, q)
	if b.Sub(a).Dot(u)/Dist(a, b)*direction < 0.999 {
		return 0, span, nil, false
	}
	t0, t1 := a.Sub(p).Dot(u), b.Sub(p).Dot(u)
	t0, t1 = max(min(t0, t1), 0), min(max(t0, t1), length)
	gap = (a[0]-p[0])*u[1] - (a[1]-p[1])*u[0]
	if t1-t0 < 50 || gap < 1 {
		return 0, span, nil, false
	}
	n := P2{u[1], -u[0]}
	near0, near1 := p.Add(t0, u), p.Add(t1, u)
	strip = Ring{near0, near1, near1.Add(gap, n), near0.Add(gap, n)}
	return gap, [2]float64{t0 / length, t1 / length}, strip, true
}

// Meets says whether the rectangles around two rings overlap: a cheap question before an expensive one.
func (r Ring) Meets(other Ring) bool {
	low, high := r.Bounds()
	from, to := other.Bounds()
	return low[0] < to[0] && from[0] < high[0] && low[1] < to[1] && from[1] < high[1]
}
