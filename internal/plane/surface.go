package plane

import (
	"math"
	"slices"
)

// Plane is z = A x + B y + C.
type Plane struct{ A, B, C float64 }

// Fit lays a plane through a ring with Newell's method: exact for a planar ring, a best fit for a slightly bent one.
func Fit(pts []P3) Plane {
	var normal, centre P3
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		normal[0] += (p[1] - q[1]) * (p[2] + q[2])
		normal[1] += (p[2] - q[2]) * (p[0] + q[0])
		normal[2] += (p[0] - q[0]) * (p[1] + q[1])
		for k := range centre {
			centre[k] += p[k] / float64(len(pts))
		}
	}
	if normal[2] == 0 { // upright or without area: there is no height over the plan, take the mean
		return Plane{C: centre[2]}
	}
	p := Plane{A: -normal[0] / normal[2], B: -normal[1] / normal[2]}
	p.C = centre[2] - p.A*centre[0] - p.B*centre[1]
	return p
}

// Z is the height at a place.
func (p Plane) Z(at P2) float64 { return p.A*at[0] + p.B*at[1] + p.C }

// Gradient is the steepest slope, as rise per length.
func (p Plane) Gradient() float64 { return math.Hypot(p.A, p.B) }

// Below is the part of the surroundings of a box in which the plane lies below a height.
func (p Plane) Below(height float64, low, high P2) Shape {
	gradient := p.Gradient()
	if gradient < 1e-6 {
		if p.C <= height {
			return Box(P2{low[0] - 1, low[1] - 1}, P2{high[0] + 1, high[1] + 1})
		}
		return Shape{}
	}
	size := 4 * (high[0] - low[0] + high[1] - low[1] + 1)
	mid := Mid(low, high)
	uphill := P2{p.A / gradient, p.B / gradient}
	reach := (height - p.Z(mid)) / gradient
	if reach <= -size {
		return Shape{}
	}
	corner := func(t, w float64) P2 { return mid.Add(t, uphill).Add(w, Left(uphill)) }
	reach = min(reach, size) // past the whole box; a flat plane would otherwise lead kilometres away
	return Polygon(Ring{corner(-size, -size), corner(reach, -size), corner(reach, size), corner(-size, size)})
}

// Surface is a set of planar facets. Outside of them the height of the nearest edge counts.
type Surface struct {
	Facets [][]P3
	planes []Plane
	rings  []Ring
}

// NewSurface prepares facets for questions about heights.
func NewSurface(facets [][]P3) *Surface {
	s := &Surface{Facets: facets}
	for _, f := range facets {
		s.planes = append(s.planes, Fit(f))
		s.rings = append(s.rings, PlanRing(f))
	}
	return s
}

// PlanRing drops the heights of a ring.
func PlanRing(pts []P3) Ring {
	r := make(Ring, len(pts))
	for i, p := range pts {
		r[i] = p.Plan()
	}
	return r
}

// Empty reports whether there is no facet, for example in an open hall.
func (s *Surface) Empty() bool { return s == nil || len(s.Facets) == 0 }

// Nearest returns how far a place is from the surface and the height there. The surface must not be empty.
func (s *Surface) Nearest(at P2) (distance, height float64) {
	best, on := -1, at
	distance = math.Inf(1)
	for i, r := range s.rings {
		if r.Contains(at) {
			best, on, distance = i, at, 0
			break
		}
		if p, d := r.Nearest(at); Round(d, 3) < Round(distance, 3) {
			best, on, distance = i, p, d
		}
	}
	return distance, s.planes[best].Z(on)
}

// Z is the height at a place.
func (s *Surface) Z(at P2) float64 {
	_, z := s.Nearest(at)
	return z
}

// Facets covers a ring with planar pieces: split at the chords (pairs of vertex indices), triangulated where it is
// not planar, with the cuts taken out.
func (k *Kit) Facets(pts []P3, chords [][2]int, cuts []Shape) [][]P3 {
	all := make([]int, len(pts))
	for i := range all {
		all[i] = i
	}
	var result [][]P3
	for _, part := range splitRing(all, chords) {
		piece := make([]P3, len(part))
		for i, index := range part {
			piece[i] = pts[index]
		}
		if PlanRing(piece).SquareMetres() < 1e-4 {
			continue
		}
		plane := Fit(piece)
		pieces := [][]P3{piece}
		if slices.ContainsFunc(piece, func(p P3) bool { return math.Abs(plane.Z(p.Plan())-p[2]) > 0.15 }) {
			pieces = k.triangles(piece)
		}
		for _, f := range pieces {
			result = append(result, k.cut(f, cuts)...)
		}
	}
	return result
}

func (k *Kit) triangles(piece []P3) [][]P3 {
	var result [][]P3
	for _, t := range k.triangulate(PlanRing(piece)) {
		facet := make([]P3, 3)
		for i, index := range t {
			facet[i] = piece[index]
		}
		result = append(result, startLow(facet))
	}
	slices.SortFunc(result, func(a, b []P3) int { return slices.CompareFunc(a, b, comparePoint3) })
	return result
}

func comparePoint3(a, b P3) int { return slices.Compare(a[:], b[:]) }

func startLow(pts []P3) []P3 {
	first := 0
	for i, p := range pts {
		if p.Plan().Compare(pts[first].Plan()) < 0 {
			first = i
		}
	}
	return slices.Concat(pts[first:], pts[:first])
}

func (k *Kit) cut(facet []P3, cuts []Shape) [][]P3 {
	whole := Polygon(PlanRing(facet))
	rest, hit := whole, false
	for _, c := range cuts {
		if k.Intersection(c, whole).Area() > 100 {
			rest, hit = k.Difference(rest, c), true
		}
	}
	if !hit {
		return [][]P3{facet}
	}
	plane := Fit(facet)
	var result [][]P3
	for _, shape := range k.WithoutHoles(rest) {
		piece := shape.Outline()
		lifted := make([]P3, len(piece))
		for i, p := range piece {
			lifted[i] = p.At(R1(plane.Z(p)))
		}
		result = append(result, lifted)
	}
	return result
}

// splitRing splits a ring of vertex indices along chords between its vertices.
func splitRing(indices []int, chords [][2]int) [][]int {
	for n, chord := range chords {
		i, j := slices.Index(indices, chord[0]), slices.Index(indices, chord[1])
		if i < 0 || j < 0 {
			continue
		}
		i, j = min(i, j), max(i, j)
		if j-i > 1 && (i != 0 || j != len(indices)-1) {
			rest := chords[n+1:]
			return append(splitRing(indices[i:j+1], rest), splitRing(slices.Concat(indices[j:], indices[:i+1]), rest)...)
		}
	}
	return [][]int{indices}
}
