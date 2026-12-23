package draw

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	behind = 10    // mm; an edge is hidden when it lies further than this behind a surface
	off    = 0.013 // mm; cut planes are moved by this so that they never lie in a face
)

// triangles covers a flat ring, seen from above, with triangles of its vertex numbers. A ring that crosses itself or
// stands upright becomes a fan.
func triangles(r []p3) [][3]int {
	fan := make([][3]int, 0, len(r))
	for i := 1; i+1 < len(r); i++ {
		fan = append(fan, [3]int{0, i, i + 1})
	}
	if len(r) < 4 {
		return fan
	}
	flat := plane.PlanRing(r)
	if convex(flat) || !flat.Simple() {
		return fan
	}
	k := plane.NewKit(context.Background()) // one that may fail: then the fan is good enough
	if found := k.Triangles(flat); k.Err() == nil {
		return found
	}
	return fan
}

func convex(r ring) bool {
	turned := 0.0
	for i, p := range r {
		q := r[(i+1)%len(r)]
		turn := q.Sub(p).Cross(r[(i+2)%len(r)].Sub(q))
		if turn*turned < 0 {
			return false
		}
		if turn != 0 {
			turned = turn
		}
	}
	return turned != 0
}

// mesh is the surface of a solid as triangles.
func mesh(s geometry.Solid) [][3]p3 {
	var result [][3]p3
	for _, r := range [][]p3{s.Bottom, s.Top} {
		for _, t := range triangles(r) {
			result = append(result, [3]p3{r[t[0]], r[t[1]], r[t[2]]})
		}
	}
	for i, p := range s.Bottom {
		j := (i + 1) % len(s.Bottom)
		result = append(result, [3]p3{p, s.Bottom[j], s.Top[j]}, [3]p3{p, s.Top[j], s.Top[i]})
	}
	return result
}

// frame is a vertical plane seen from the front: s to the right, z up, depth away from the viewer.
type frame struct{ origin, look p2 }

func (f frame) right() p2 { return p2{f.look[1], -f.look[0]} }

func (f frame) s(p p2) float64     { return p.Sub(f.origin).Dot(f.right()) }
func (f frame) depth(p p2) float64 { return p.Sub(f.origin).Dot(f.look) }

// crossing is where a line between two points in space passes through a plane, given their distances from it.
func crossing(p, q p3, a, b float64) p3 {
	t := a / (a - b)
	for i := range p {
		p[i] += (q[i] - p[i]) * t
	}
	return p
}

func slice(s geometry.Solid, distance func(p3) float64, flat func(p3) p2) []shape {
	var segments []line
	for _, face := range mesh(s) {
		var cut line
		for i, p := range face {
			q := face[(i+1)%3]
			if a, b := distance(p), distance(q); (a < 0) != (b < 0) {
				at := flat(crossing(p, q, a, b))
				cut = append(cut, p2{plane.Round(at[0], 2), plane.Round(at[1], 2)})
			}
		}
		if len(cut) == 2 && cut[0] != cut[1] {
			segments = append(segments, cut)
		}
	}
	var result []shape
	for _, r := range plane.Polygonize(segments) {
		if part := plane.Polygon(r).Simplify(0.05); part.Area() > 1 {
			result = append(result, part)
		}
	}
	return result
}

func heights(s geometry.Solid) (low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)
	for _, p := range s.Bottom {
		low = min(low, p[2])
	}
	for _, p := range s.Top {
		high = max(high, p[2])
	}
	return low, high
}

// heightsOf several solids together.
func heightsOf(solids []geometry.Solid) (low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)
	for _, s := range solids {
		a, b := heights(s)
		low, high = min(low, a), max(high, b)
	}
	return low, high
}

// cutLevel is the plan of a solid at a height.
func cutLevel(s geometry.Solid, z float64) []shape {
	if low, high := heights(s); z < low || z >= high {
		return nil
	}
	return slice(s, func(p p3) float64 { return p[2] - z - off }, p3.Plan)
}

// cutVertical is the section of a solid in the coordinates (s, z) of a frame.
func cutVertical(s geometry.Solid, f frame) []shape {
	low, high := math.Inf(1), math.Inf(-1)
	for _, r := range [][]p3{s.Bottom, s.Top} {
		for _, p := range r {
			d := f.depth(p.Plan())
			low, high = min(low, d), max(high, d)
		}
	}
	if low > 0 || high < 0 {
		return nil
	}
	return slice(s, func(p p3) float64 { return f.depth(p.Plan()) - off },
		func(p p3) p2 { return p2{f.s(p.Plan()), p[2]} })
}

// Hidden lines

// face is a flat visible surface: outline in (s, z) and its depth over that plane.
type face struct {
	outline area
	plane   plane.Plane
	tag, id string
}

// piece is a part of a face as it comes from one solid. Pieces with the same key lie in one plane.
type piece struct {
	key     [3]float64
	outline shape
	plane   plane.Plane
	tag, id string
}

// facesOf returns everything of a solid that is not seen edge-on; near is how far away it has to be at least.
func (m *Model) facesOf(s geometry.Solid, f frame, near float64, tag, id string) []piece {
	rings := [][]p3{s.Bottom, s.Top}
	for i, p := range s.Bottom {
		j := (i + 1) % len(s.Bottom)
		rings = append(rings, []p3{p, s.Bottom[j], s.Top[j], s.Top[i]})
	}
	var result []piece
	for _, r := range rings {
		result = append(result, m.flatFaces(r, f, near, tag, id)...)
	}
	return result
}

func (m *Model) flatFaces(r []p3, f frame, near float64, tag, id string) []piece {
	pts := make([]p3, len(r)) // s, z, depth
	var centre p3
	nearest, farthest := math.Inf(1), math.Inf(-1)
	for i, p := range r {
		pts[i] = p3{f.s(p.Plan()), p[2], f.depth(p.Plan())}
		nearest, farthest = min(nearest, pts[i][2]), max(farthest, pts[i][2])
		for k := range centre {
			centre[k] += pts[i][k] / float64(len(r))
		}
	}
	if farthest < near {
		return nil
	}
	n, ok := normal(pts)
	if !ok {
		return nil
	}
	if len(r) > 3 && slices.ContainsFunc(pts, func(p p3) bool {
		return math.Abs((p[0]-centre[0])*n[0]+(p[1]-centre[1])*n[1]+(p[2]-centre[2])*n[2]) > 1
	}) {
		var result []piece
		for _, t := range triangles(r) {
			result = append(result, m.flatFaces([]p3{r[t[0]], r[t[1]], r[t[2]]}, f, near, tag, id)...)
		}
		return result
	}
	if math.Abs(n[2]) < 0.02 { // seen edge-on; the neighbouring faces draw its edges
		return nil
	}
	c := n[0]*centre[0] + n[1]*centre[1] + n[2]*centre[2]
	depth := plane.Plane{A: -n[0] / n[2], B: -n[1] / n[2], C: c / n[2]}
	outline := m.kit.Inner(plane.PlanRing(pts))
	if nearest < near {
		low, high := outline.Bounds()
		outline = m.kit.Difference(outline, depth.Below(near, low, high))
	}
	if outline.Area() < 1 {
		return nil
	}
	key := [3]float64{plane.Round(n[0], 2), plane.Round(n[1], 2), even(plane.Round(c/3, 4))}
	return []piece{{key, outline, depth, tag, id}}
}

// normal is that of a ring, turned towards the viewer.
func normal(pts []p3) (p3, bool) {
	var n p3
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		n[0] += p[1]*q[2] - p[2]*q[1]
		n[1] += p[2]*q[0] - p[0]*q[2]
		n[2] += p[0]*q[1] - p[1]*q[0]
	}
	size := math.Hypot(math.Hypot(n[0], n[1]), n[2])
	if size < 1 {
		return n, false
	}
	if n[2] < 0 {
		size = -size
	}
	return p3{n[0] / size, n[1] / size, n[2] / size}, true
}

// merge joins coplanar neighbours of the same kind, so that no seam between solids shows as an edge.
func (m *Model) merge(pieces []piece) []face {
	k := m.kit
	pieces = slices.Clone(pieces)
	same := func(a, b piece) int {
		return cmp.Or(cmp.Compare(a.tag, b.tag), slices.Compare(a.key[:], b.key[:]))
	}
	slices.SortStableFunc(pieces, same)
	var result []face
	for from, to := 0, 0; from < len(pieces); from = to {
		for to = from; to < len(pieces) && same(pieces[from], pieces[to]) == 0; to++ {
		}
		members := pieces[from:to]
		whole := members[0].outline
		if len(members) > 1 {
			grown := make([]shape, len(members))
			for i, x := range members {
				grown[i] = k.Offset(x.outline, 0.6)
			}
			whole = k.Offset(k.Union(grown...), -0.6)
		}
		for _, a := range whole.Areas() {
			if a.Size() <= 25 {
				continue
			}
			part := a.Shape().Simplify(0.3)
			if part.Empty() {
				continue
			}
			from, inside := members[0], part.Inside()
			for _, x := range members {
				if x.outline.Distance(inside) < 1 {
					from = x
					break
				}
			}
			result = append(result, face{part.Areas()[0], from.plane, from.tag, from.id})
		}
	}
	return result
}
