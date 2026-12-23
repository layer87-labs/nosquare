package plane

import (
	"math"
	"math/big"
	"slices"

	"github.com/layer87-labs/nosquare/fault"
)

// maxTriangulated limits the corners of an uneven floor: the time grows with the cube of their number.
const maxTriangulated = 500

// triangulate covers a ring with triangles of its vertex indices, each counter-clockwise. The ring is cut ear by ear;
// then edges are flipped until every triangle is as compact as possible (constrained Delaunay), which makes the
// result independent of the order of cutting. The coordinates have to be rounded to tenths.
func (k *Kit) triangulate(r Ring) [][3]int {
	if len(r) > maxTriangulated {
		k.Fail(fault.New(fault.Limit, k.place, "an uneven surface may have %d corners, this one has %d", maxTriangulated, len(r)))
		return nil
	}
	t := triangulation{pts: make([][2]int64, len(r))}
	for i, p := range r {
		t.pts[i] = [2]int64{int64(math.Round(p[0] * 10)), int64(math.Round(p[1] * 10))}
	}
	if !t.clip(k, r.DoubleArea() > 0) {
		k.Fail(fault.New(fault.Geometry, k.place, "the boundary crosses itself"))
		return nil
	}
	t.improve()
	return t.triangles
}

// Terrain covers a ring with triangles that also use the points inside it. Points on the ring or outside are left out.
func (k *Kit) Terrain(ring, inside []P3) [][]P3 {
	if len(ring)+len(inside) > maxTriangulated {
		k.Fail(fault.New(fault.Limit, k.place, "an uneven surface may have %d corners, this one has %d", maxTriangulated, len(ring)+len(inside)))
		return nil
	}
	all := slices.Concat(ring, inside)
	t := triangulation{pts: make([][2]int64, len(all))}
	for i, p := range all {
		t.pts[i] = [2]int64{int64(math.Round(p[0] * 10)), int64(math.Round(p[1] * 10))}
	}
	corners := t.pts
	t.pts = corners[:len(ring)]
	if !t.clip(k, PlanRing(ring).DoubleArea() > 0) {
		k.Fail(fault.New(fault.Geometry, k.place, "the boundary crosses itself"))
		return nil
	}
	t.pts = corners
	for v := len(ring); v < len(all); v++ {
		t.insert(v)
	}
	t.improve()
	result := make([][]P3, len(t.triangles))
	for i, f := range t.triangles {
		result[i] = startLow([]P3{all[f[0]], all[f[1]], all[f[2]]})
	}
	slices.SortFunc(result, func(a, b []P3) int { return slices.CompareFunc(a, b, comparePoint3) })
	return result
}

// insert splits the triangle around a point, or the two on both sides of the edge it lies on.
func (t *triangulation) insert(v int) {
	var result [][3]int
	for _, f := range t.triangles {
		a, b, c := f[0], f[1], f[2]
		around := [3]int64{t.turn(a, b, v), t.turn(b, c, v), t.turn(c, a, v)}
		zero := 0
		for _, s := range around {
			if s == 0 {
				zero++
			}
		}
		if min(around[0], around[1], around[2]) < 0 || zero > 1 { // not here, or a corner that is there already
			result = append(result, f)
			continue
		}
		for i, s := range around {
			if s > 0 {
				result = append(result, [3]int{f[i], f[(i+1)%3], v})
			}
		}
	}
	t.triangles = result
}

type triangulation struct {
	pts       [][2]int64
	triangles [][3]int
}

// turn is positive when a, b, c run counter-clockwise.
func (t *triangulation) turn(a, b, c int) int64 {
	p, q, s := t.pts[a], t.pts[b], t.pts[c]
	return (q[0]-p[0])*(s[1]-p[1]) - (q[1]-p[1])*(s[0]-p[0])
}

func (t *triangulation) clip(k *Kit, counterClockwise bool) bool {
	n := len(t.pts)
	rest := make([]int, n)
	for i := range rest {
		if rest[i] = i; !counterClockwise {
			rest[i] = (n - i) % n
		}
	}
	// the last corner first and backwards: for four corners on a circle, where both diagonals are equally good, this
	// decides for the one that starts at the first corner
	for at, idle := len(rest)-1, 0; len(rest) >= 3; {
		if k.stopped() {
			return true
		}
		size := len(rest)
		at = (at + size) % size
		a, b, c := rest[(at+size-1)%size], rest[at], rest[(at+1)%size]
		if t.turn(a, b, c) > 0 && !t.anyInside(rest, a, b, c) {
			t.triangles = append(t.triangles, [3]int{a, b, c})
			rest = append(rest[:at], rest[at+1:]...)
			at, idle = at-2, 0
			continue
		}
		at--
		if idle++; idle > size {
			return false
		}
	}
	return true
}

func (t *triangulation) anyInside(rest []int, a, b, c int) bool {
	for _, v := range rest {
		p := t.pts[v]
		if p == t.pts[a] || p == t.pts[b] || p == t.pts[c] {
			continue
		}
		if t.turn(a, b, v) >= 0 && t.turn(b, c, v) >= 0 && t.turn(c, a, v) >= 0 {
			return true
		}
	}
	return false
}

func (t *triangulation) improve() {
	type side struct{ triangle, corner int } // corner opposite the edge
	for range 200 {
		edges := make(map[[2]int]side, 3*len(t.triangles))
		for i, triangle := range t.triangles {
			for k := range triangle {
				edges[[2]int{triangle[(k+1)%3], triangle[(k+2)%3]}] = side{i, k}
			}
		}
		flipped := false
		touched := make([]bool, len(t.triangles))
		for i := range t.triangles {
			for k := range 3 {
				triangle := t.triangles[i]
				a, b, apex := triangle[(k+1)%3], triangle[(k+2)%3], triangle[k]
				other, shared := edges[[2]int{b, a}]
				if !shared || touched[i] || touched[other.triangle] {
					continue
				}
				opposite := t.triangles[other.triangle][other.corner]
				if t.turn(apex, a, opposite) <= 0 || t.turn(opposite, b, apex) <= 0 || !t.inCircle(apex, a, b, opposite) {
					continue
				}
				t.triangles[i] = [3]int{apex, a, opposite}
				t.triangles[other.triangle] = [3]int{opposite, b, apex}
				touched[i], touched[other.triangle], flipped = true, true, true
			}
		}
		if !flipped {
			return
		}
	}
}

// inCircle reports whether d lies inside the circle through the counter-clockwise triangle a, b, c. The numbers do
// not fit into 64 bits, and a rounding error would flip edges for ever.
func (t *triangulation) inCircle(a, b, c, d int) bool {
	var rows [3][3]*big.Int
	for i, v := range []int{a, b, c} {
		x, y := t.pts[v][0]-t.pts[d][0], t.pts[v][1]-t.pts[d][1]
		bx, by := big.NewInt(x), big.NewInt(y)
		square := new(big.Int).Add(new(big.Int).Mul(bx, bx), new(big.Int).Mul(by, by))
		rows[i] = [3]*big.Int{bx, by, square}
	}
	sum := new(big.Int)
	for i := range 3 {
		p, q := rows[(i+1)%3], rows[(i+2)%3]
		minor := new(big.Int).Sub(new(big.Int).Mul(p[0], q[1]), new(big.Int).Mul(q[0], p[1]))
		sum.Add(sum, minor.Mul(minor, rows[i][2]))
	}
	return sum.Sign() > 0
}
