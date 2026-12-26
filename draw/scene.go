package draw

import (
	"math"
	"slices"

	"github.com/peterstace/simplefeatures/rtree"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// scene is a set of faces with a search tree, to find what of a line can be seen.
type scene struct {
	faces    []face
	outlines []area // a little larger than the faces, so that neighbours overlap
	tree     *rtree.RTree
	mask     []area // hides everything: what the section cuts
	// An edge between two surfaces that continue each other within crease mm of depth is a joint, not an edge.
	crease float64
	order  map[[2]int]int // of two surfaces, see before
}

func box(low, high p2) rtree.Box {
	return rtree.Box{MinX: low[0], MinY: low[1], MaxX: high[0], MaxY: high[1]}
}

func (m *Model) newScene(faces []face, mask shape, crease float64) *scene {
	s := &scene{faces: inSight(faces), mask: mask.Areas(), crease: crease, order: map[[2]int]int{}}
	items := make([]rtree.BulkItem, len(s.faces))
	for i, f := range s.faces {
		grown := m.kit.Offset(f.outline.Shape(), 0.3).Areas()
		if len(grown) == 0 {
			grown = []area{f.outline}
		}
		s.outlines = append(s.outlines, grown[0])
		items[i] = rtree.BulkItem{Box: box(grown[0].Bounds()), RecordID: i}
	}
	s.tree = rtree.BulkLoad(items)
	return s
}

// inSight leaves out the faces that lie entirely behind a single other one, with a margin that is wider than the
// search beside an edge: a hidden face never decides about a visible one.
func inSight(faces []face) []face {
	items := make([]rtree.BulkItem, len(faces))
	for i, f := range faces {
		items[i] = rtree.BulkItem{Box: box(f.outline.Bounds()), RecordID: i}
	}
	tree := rtree.BulkLoad(items)
	return slices.Collect(func(yield func(face) bool) {
		for i, f := range faces {
			hidden := false
			low, high := f.outline.Bounds()
			_ = tree.RangeSearch(box(low, high), func(j int) error {
				o := faces[j]
				from, to := o.outline.Bounds()
				if j == i || from[0] > low[0]-10 || from[1] > low[1]-10 || to[0] < high[0]+10 || to[1] < high[1]+10 {
					return nil
				}
				for _, r := range f.outline {
					for _, p := range r {
						if f.plane.Z(p)-o.plane.Z(p) <= behind {
							return nil
						}
					}
				}
				if deepInside(f.outline, o.outline, 10) {
					hidden = true
					return rtree.Stop
				}
				return nil
			})
			if !hidden && !yield(f) {
				return
			}
		}
	})
}

// deepInside reports whether a polygon lies inside another one with a margin all round.
func deepInside(inner, outer area, margin float64) bool {
	if !outer.Contains(inner[0][0]) {
		return false
	}
	for i, r := range outer {
		if i > 0 && inner.Contains(r[0]) {
			return false
		}
		for j, a := range r {
			b := r[(j+1)%len(r)]
			for k, c := range inner[0] {
				if segmentGap(a, b, c, inner[0][(k+1)%len(inner[0])]) < margin {
					return false
				}
			}
		}
	}
	return true
}

// near lists the faces whose outlines may touch a box, in their order.
func (s *scene) near(low, high p2) []int {
	var result []int
	_ = s.tree.RangeSearch(box(low, high), func(i int) error {
		result = append(result, i)
		return nil
	})
	slices.Sort(result)
	return result
}

func (s *scene) along(p, q p2) []int {
	return s.near(p2{min(p[0], q[0]), min(p[1], q[1])}, p2{max(p[0], q[0]), max(p[1], q[1])})
}

// seen is a visible line with the number of the face it belongs to.
type seen struct {
	line line
	face int
}

// edges are the visible parts of all outlines, without the joints between surfaces that continue each other.
func (s *scene) edges() []seen {
	var result []seen
	for i, f := range s.faces {
		for k, r := range f.outline {
			for j, p := range r {
				q := r[(j+1)%len(r)]
				if k == 0 { // the surface always lies on the right
					p, q = q, p
				}
				for _, part := range s.visible(p, q, f.plane, i) {
					for _, l := range s.withoutJoints(part, i) {
						result = append(result, seen{l, i})
					}
				}
			}
		}
	}
	return result
}

// visible returns the parts of a straight line at a depth that nothing hides; self is the number of the face it lies
// on, or -1.
func (s *scene) visible(p, q p2, depth plane.Plane, self int) []line {
	length := plane.Dist(p, q)
	if length < 2 {
		return nil
	}
	var hidden []plane.Span
	for _, i := range s.along(p, q) {
		if i == self {
			continue
		}
		if self >= 0 {
			if order := s.before(self, i); order > 0 {
				continue
			} else if order < 0 {
				hidden = append(hidden, s.outlines[i].Covered(p, q)...)
				continue
			}
		}
		// how far the line lies behind the other surface at both ends; linear in between
		a := depth.Z(p) - s.faces[i].plane.Z(p) - behind
		b := depth.Z(q) - s.faces[i].plane.Z(q) - behind
		if a <= 0 && b <= 0 {
			continue
		}
		for _, x := range s.outlines[i].Covered(p, q) {
			if zero := a / (a - b); a <= 0 {
				x[0] = max(x[0], zero)
			} else if b <= 0 {
				x[1] = min(x[1], zero)
			}
			if x[1] > x[0] {
				hidden = append(hidden, x)
			}
		}
	}
	for _, a := range s.mask {
		hidden = append(hidden, a.Covered(p, q)...)
	}
	var result []line
	for _, x := range plane.Rest(hidden) {
		if (x[1]-x[0])*length > 4 {
			result = append(result, line{p.Add(x[0], q.Sub(p)), p.Add(x[1], q.Sub(p))})
		}
	}
	return result
}

// crossings are the lines in which the surfaces of elements pass through a roof, e.g. where a chimney leaves it.
func (s *scene) crossings(element func(tag string) bool, other string) []line {
	const reach = 1e6
	var result []line
	for i, f := range s.faces {
		if !element(f.tag) {
			continue
		}
		low, high := s.outlines[i].Bounds()
		for _, j := range s.near(low, high) {
			o := s.faces[j].plane
			d := p2{f.plane.A - o.A, f.plane.B - o.B}
			size := math.Hypot(d[0], d[1])
			if s.faces[j].tag != other || size < 0.05 {
				continue
			}
			at := p2{}.Add(-(f.plane.C-o.C)/(size*size), d)
			u := p2{d[1] / size, -d[0] / size}
			whole := line{at.Add(reach, u), at.Add(-reach, u)}
			first, _ := whole.Split(s.outlines[i : i+1])
			for _, l := range first {
				both, _ := l.Split(s.outlines[j : j+1])
				for _, part := range both {
					result = append(result, s.visible(part[0], part[1], f.plane, i)...)
				}
			}
		}
	}
	return result
}

// nearest is the surface in front at a place, or -1. Of several in one plane it is the given one.
func (s *scene) nearest(p p2, self int) int {
	const samePlane = 1e-3
	best, depth := -1, math.Inf(1)
	for _, i := range s.near(p, p) {
		d := s.faces[i].plane.Z(p)
		closer := d < depth-samePlane || i == self && d < depth+samePlane
		if best >= 0 {
			if order := s.before(i, best); order != 0 {
				closer = order > 0
			}
		}
		if closer && s.outlines[i].Contains(p) {
			best, depth = i, d
		}
	}
	return best
}

func (s *scene) withoutJoints(part line, self int) []line {
	var result []line
	gap := 1.0
	if isTimber(s.faces[self].tag) { // stretches leaves out pieces of a mm, and many timbers lie side by side
		gap = 4
	}
	for _, x := range s.stretches(part[0], part[1]) {
		if s.isJoint(x, self) {
			continue
		}
		if n := len(result); n > 0 && plane.Round(plane.Dist(result[n-1][1], x[0]), 6) < gap {
			result[n-1][1] = x[1]
		} else {
			result = append(result, x)
		}
	}
	return result
}

// stretches cuts an edge where the surfaces beside it change, so that each piece is an edge or a joint as a whole.
func (s *scene) stretches(p, q p2) []line {
	length, u := plane.Dist(p, q), plane.Unit(p, q)
	cuts := []float64{0, length}
	for _, side := range []float64{8, -8} {
		a, b := p.Add(side, plane.Left(u)), q.Add(side, plane.Left(u))
		for _, i := range s.along(a, b) {
			for _, x := range s.outlines[i].Covered(a, b) {
				for _, t := range x {
					if t *= length; t > 1 && t < length-1 {
						cuts = append(cuts, even(plane.Round(t, 3)))
					}
				}
			}
		}
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	var result []line
	for i := 1; i < len(cuts); i++ {
		if cuts[i]-cuts[i-1] > 1 {
			result = append(result, line{p.Add(cuts[i-1], u), p.Add(cuts[i], u)})
		}
	}
	return result
}

func (s *scene) isJoint(part line, self int) bool {
	middle, n := plane.Mid(part[0], part[1]), plane.Left(plane.Unit(part[0], part[1]))
	i, j := s.nearest(middle.Add(8, n), self), s.nearest(middle.Add(-8, n), self)
	if i < 0 || j < 0 || s.faces[i].tag != s.faces[j].tag {
		return false
	}
	if i == j { // the edge lies just behind a surface that goes on
		return i != self
	}
	a, b := s.faces[i], s.faces[j]
	bend := 0.05
	if a.id == b.id {
		bend = 0.3
	}
	return math.Abs(a.plane.Z(middle)-b.plane.Z(middle)) < s.crease &&
		math.Hypot(a.plane.A-b.plane.A, a.plane.B-b.plane.B) < bend
}

// dedupe draws an edge once that belongs to two faces, and joins its pieces.
func dedupe(lines []line) []line {
	rounded := make([]line, len(lines))
	for i, l := range lines {
		for _, p := range l {
			rounded[i] = append(rounded[i], p2{math.Floor(settled(p[0]*2+0.5)) / 2, math.Floor(settled(p[1]*2+0.5)) / 2})
		}
	}
	var result []line
	for _, l := range plane.Merge(rounded) {
		if l.Length() > 4 {
			result = append(result, l.Simplify(1.5))
		}
	}
	return result
}

// thinOut leaves out lines that run mostly closer than a gap beside a longer one: on paper they would become a black
// bar.
func (m *Model) thinOut(lines []line, gap float64) []line {
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b line) int {
		return compare(even(b.Length()), even(a.Length()))
	})
	heading := func(l line) p2 {
		if l.Closed() {
			return p2{1, 0} // around an area: it takes the place of level lines only
		}
		return plane.Unit(l[0], l[len(l)-1])
	}
	var kept []line
	for _, l := range lines {
		var near []area
		for _, k := range kept {
			if math.Abs(heading(k).Cross(heading(l))) < 0.1 && closer(k, l, gap) {
				near = append(near, m.kit.Around(k, gap, true).Areas()...)
			}
		}
		free := 0.0
		if len(near) > 0 {
			_, outside := l.Split(near)
			for _, x := range outside {
				free += x.Length()
			}
		}
		if len(near) == 0 || free > 0.3*l.Length() {
			kept = append(kept, l)
		}
	}
	return kept
}

func closer(a, b line, gap float64) bool {
	low, high := ring(a).Bounds()
	from, to := ring(b).Bounds()
	if from[0] > high[0]+gap || to[0] < low[0]-gap || from[1] > high[1]+gap || to[1] < low[1]-gap {
		return false
	}
	for i := 1; i < len(a); i++ {
		for j := 1; j < len(b); j++ {
			if segmentGap(a[i-1], a[i], b[j-1], b[j]) < gap {
				return true
			}
		}
	}
	return false
}
