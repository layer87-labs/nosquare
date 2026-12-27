package plane

import (
	"cmp"
	"math"
	"math/big"
	"slices"

	"github.com/layer87-labs/nosquare/fault"
)

// MaxCorners limits the corners of an uneven floor: the time grows with the cube of their number.
const MaxCorners = 500

// triangulate covers a ring with triangles of its vertex indices, each counter-clockwise. The ring is cut ear by ear;
// then edges are flipped until every triangle is as compact as possible (constrained Delaunay), which makes the
// result independent of the order of cutting. The coordinates have to be rounded to tenths.
func (k *Kit) triangulate(r Ring) [][3]int {
	if k.probe(); k.stopped() {
		return nil
	}
	if len(r) > MaxCorners {
		k.Broken(fault.New(fault.Limit, k.place, "an uneven surface may have %d corners, this one has %d", MaxCorners, len(r)))
		return nil
	}
	t := triangulation{pts: make([][2]int64, len(r))}
	for i, p := range r {
		t.pts[i] = [2]int64{int64(math.Round(p[0] * 10)), int64(math.Round(p[1] * 10))}
	}
	if !t.clip(k, r.DoubleArea() > 0) {
		k.Broken(fault.New(fault.Geometry, k.place, "the boundary crosses itself"))
		return nil
	}
	t.improve()
	return t.triangles
}

// Terrain covers a ring with triangles that also use the points inside it. Points on the ring or outside are left out.
func (k *Kit) Terrain(ring, inside []P3) [][]P3 {
	facets, _ := k.Stepped(ring, inside, nil)
	return facets
}

// Stepped is a terrain in which no triangle reaches across the given lines, such as the foot of a bank. The points of a
// line lie inside the ring or are corners of it. It also tells which lines, by their place in the list, could not be kept
// because they cross an earlier one or the ring.
func (k *Kit) Stepped(ring, inside []P3, lines [][]P3) (facets [][]P3, lost []int) {
	all := slices.Concat(ring, inside)
	at := func(p P3) [2]int64 { return [2]int64{int64(math.Round(p[0] * 10)), int64(math.Round(p[1] * 10))} }
	corners := make([][2]int64, 0, len(all))
	place := map[[2]int64]int{}
	for i, p := range all {
		corners = append(corners, at(p))
		if _, there := place[at(p)]; !there {
			place[at(p)] = i
		}
	}
	runs := make([][]int, len(lines))
	for i, line := range lines {
		for _, p := range line {
			v, there := place[at(p)]
			if !there {
				v = len(all)
				place[at(p)], all, corners = v, append(all, p), append(corners, at(p))
			}
			runs[i] = append(runs[i], v)
		}
	}
	if len(all) > MaxCorners {
		k.Broken(fault.New(fault.Limit, k.place, "an uneven surface may have %d corners, this one has %d", MaxCorners, len(all)))
		return nil, nil
	}
	t := triangulation{pts: corners[:len(ring)]}
	if !t.clip(k, PlanRing(ring).DoubleArea() > 0) {
		k.Broken(fault.New(fault.Geometry, k.place, "the boundary crosses itself"))
		return nil, nil
	}
	t.pts = corners
	for v := len(ring); v < len(all); v++ {
		t.insert(v)
	}
	if len(lines) > 0 {
		t.fixed = map[[2]int]bool{}
	}
	for i, run := range runs {
		kept := true
		for j := 1; j < len(run); j++ {
			if k.stopped() {
				return nil, nil
			}
			kept = t.keep(run[j-1], run[j]) && kept
		}
		if !kept {
			lost = append(lost, i)
		}
	}
	t.improve()
	result := make([][]P3, len(t.triangles))
	for i, f := range t.triangles {
		result[i] = startLow([]P3{all[f[0]], all[f[1]], all[f[2]]})
	}
	slices.SortFunc(result, func(a, b []P3) int { return slices.CompareFunc(a, b, comparePoint3) })
	return result, lost
}

// keep makes the way between two corners an edge that stays: it flips the edges across it (Sloan 1993). False when the
// way leaves the ring or crosses one that has to stay.
func (t *triangulation) keep(a, b int) bool {
	if a == b {
		return true
	}
	// a corner exactly on the way cuts it into two
	d := [2]int64{t.pts[b][0] - t.pts[a][0], t.pts[b][1] - t.pts[a][1]}
	along := func(v int) int64 { return (t.pts[v][0]-t.pts[a][0])*d[0] + (t.pts[v][1]-t.pts[a][1])*d[1] }
	middle, nearest := -1, along(b)
	for v := range t.pts {
		if s := along(v); s > 0 && s < nearest && t.turn(a, b, v) == 0 && t.used(v) {
			middle, nearest = v, s
		}
	}
	if middle >= 0 {
		return t.keep(a, middle) && t.keep(middle, b)
	}
	crosses := func(e [2]int) bool {
		p, q := e[0], e[1]
		if p == a || p == b || q == a || q == b {
			return false
		}
		return cmp.Compare(t.turn(a, b, p), 0)*cmp.Compare(t.turn(a, b, q), 0) < 0 &&
			cmp.Compare(t.turn(p, q, a), 0)*cmp.Compare(t.turn(p, q, b), 0) < 0
	}
	var across [][2]int
	there := false
	for _, f := range t.triangles {
		for i := range f {
			e := edge(f[i], f[(i+1)%3])
			if there = there || e == edge(a, b); !slices.Contains(across, e) && crosses(e) {
				across = append(across, e)
			}
		}
	}
	for range len(t.triangles) * len(t.triangles) {
		if len(across) == 0 {
			break
		}
		e := across[0]
		across = across[1:]
		x, y := t.beside(e[0], e[1]), t.beside(e[1], e[0])
		if x < 0 || y < 0 || t.fixed[e] {
			return false
		}
		p, q := t.opposite(x, e), t.opposite(y, e) // x has e[0], e[1], p in turn
		if t.turn(p, e[0], q) <= 0 || t.turn(q, e[1], p) <= 0 {
			across = append(across, e)
			continue
		}
		t.triangles[x], t.triangles[y] = [3]int{p, e[0], q}, [3]int{q, e[1], p}
		if there = there || edge(p, q) == edge(a, b); crosses(edge(p, q)) {
			across = append(across, edge(p, q))
		}
	}
	if len(across) > 0 || !there {
		return false
	}
	t.fixed[edge(a, b)] = true
	return true
}

func (t *triangulation) used(v int) bool {
	return slices.ContainsFunc(t.triangles, func(f [3]int) bool { return f[0] == v || f[1] == v || f[2] == v })
}

// beside is the triangle that has the edge from a to b in its turn, -1 without one.
func (t *triangulation) beside(a, b int) int {
	return slices.IndexFunc(t.triangles, func(f [3]int) bool {
		return f[0] == a && f[1] == b || f[1] == a && f[2] == b || f[2] == a && f[0] == b
	})
}

func (t *triangulation) opposite(triangle int, e [2]int) int {
	for _, v := range t.triangles[triangle] {
		if v != e[0] && v != e[1] {
			return v
		}
	}
	return -1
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
	fixed     map[[2]int]bool // edges that have to stay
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
	// a corner that is there twice, one right after the other, makes no triangle: it would only be in the way at the end
	rest = slices.CompactFunc(rest, func(a, b int) bool { return t.pts[a] == t.pts[b] })
	for len(rest) > 1 && t.pts[rest[0]] == t.pts[rest[len(rest)-1]] {
		rest = rest[:len(rest)-1]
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
				if !shared || touched[i] || touched[other.triangle] || t.fixed[edge(a, b)] {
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
