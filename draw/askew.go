package draw

import (
	"math"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// runs are the edges of a roof or gutter that begin in the cut and run away from it, almost straight to the back. In a
// house that is not square they are seen a little askew, beside the profile, and read as a part that nobody built, such as
// a level soffit. Edges that go on from them in the same way belong to them, and so does the far end between two of them,
// which a square house hides behind the profile. What turns off, begins further behind or belongs to another roof is
// something else and stays.
func (v *section) runs() [][2]p3 { // s, z, depth
	var result [][2]p3
	for _, r := range v.m.roofs {
		var solids []geometry.Solid
		for _, x := range r.Planes {
			solids = append(solids, roofSolid(x))
		}
		result = append(result, v.runsOf(solids, false)...)
	}
	for _, g := range v.m.drainage() {
		if g.Type == geometry.GutterType {
			result = append(result, v.runsOf(g.Body(), true)...)
		}
	}
	return result
}

// ringEdge is one of the edges of a ring, by the number of the corner where it begins.
type ringEdge struct{ solid, ring, corner int }

// runsOf looks at one roof or gutter. gutter: it may fall on the way, straight to the back as well. An edge of a roof that
// rises or falls on the way as the roof does is the side of a slope, however flat, and no run.
func (v *section) runsOf(solids []geometry.Solid, gutter bool) [][2]p3 {
	const (
		askew = 0.2  // to the side, of the way to the back: about 11 degrees
		level = 0.01 // up or down, of the way to the back; a flat roof falls more
		fall  = 0.03 // of a gutter
		joint = 2    // mm
	)
	run := func(a, b p3, gradient float64) bool {
		aside, up, back := math.Abs(b[0]-a[0]), math.Abs(b[1]-a[1]), b[2]-a[2]
		return b[2] > 0 && aside < askew*back && (up < level*back && up <= aside || up < askew*gradient*back || gutter && up < fall*back)
	}
	rings := make([][2][]p3, len(solids))
	rest, runs := map[ringEdge][2]p3{}, map[ringEdge][2]p3{}
	for i, x := range solids {
		gradient := 0.0 // of a slope: a side of it that hardly rises beside that is an eaves or a ridge
		if !gutter {
			gradient = plane.Fit(x.Top).Gradient()
		}
		for k, r := range [][]p3{x.Bottom, x.Top} {
			for _, p := range r {
				rings[i][k] = append(rings[i][k], v.seenFrom(p))
			}
			for j, a := range rings[i][k] {
				b := rings[i][k][(j+1)%len(r)]
				if a[2] > b[2] {
					a, b = b, a
				}
				if run(a, b, gradient) {
					rest[ringEdge{i, k, j}] = [2]p3{a, b}
				}
			}
		}
	}
	for found := true; found; {
		found = false
		for at, x := range rest {
			goesOn := x[0][2] <= 0
			for _, y := range runs {
				goesOn = goesOn || math.Hypot(math.Hypot(x[0][0]-y[1][0], x[0][1]-y[1][1]), x[0][2]-y[1][2]) < joint
			}
			if goesOn {
				runs[at], found = x, true
				delete(rest, at)
			}
		}
	}
	var result [][2]p3
	for i := range solids {
		n := len(rings[i][0])
		ends := func(ring, corner int) bool { // a run ends at this corner
			p := rings[i][ring][corner]
			for _, j := range []int{corner, (corner + n - 1) % n} {
				if x, ok := runs[ringEdge{i, ring, j}]; ok && x[1] == p {
					return true
				}
			}
			return false
		}
		for j := range n {
			next := (j + 1) % n
			for k := range rings[i] {
				if x, ok := runs[ringEdge{i, k, j}]; ok {
					result = append(result, x)
				} else if ends(k, j) && ends(k, next) {
					result = append(result, [2]p3{rings[i][k][j], rings[i][k][next]})
				}
			}
			if ends(0, j) && ends(1, j) {
				result = append(result, [2]p3{rings[i][0][j], rings[i][1][j]})
			}
			_, below := runs[ringEdge{i, 0, j}]
			if _, above := runs[ringEdge{i, 1, j}]; above && below { // the fold of a side that is not quite flat
				result = append(result, [2]p3{rings[i][0][j], rings[i][1][next]})
			}
		}
		for k, ring := range [][]p3{solids[i].Bottom, solids[i].Top} { // and those of the slope itself
			folded := false
			for j := range n {
				_, isRun := runs[ringEdge{i, k, j}]
				folded = folded || !isRun && ends(k, j) && ends(k, (j+1)%n)
			}
			if !folded {
				continue
			}
			for _, t := range triangles(ring) {
				for c := range t {
					from, to := t[c], t[(c+1)%3]
					if from < to && to-from != 1 && to-from != n-1 {
						result = append(result, [2]p3{rings[i][k][from], rings[i][k][to]})
					}
				}
			}
		}
	}
	return result
}

func (v *section) seenFrom(p p3) p3 {
	return p3{v.frame.s(p.Plan()), p[2], v.frame.depth(p.Plan())}
}

// besideRuns leaves out what of a visible edge lies on one of these runs.
func besideRuns(l line, depth plane.Plane, runs [][2]p3) []line {
	const near = 3 // mm
	length, u := plane.Dist(l[0], l[1]), plane.Unit(l[0], l[1])
	var covered []plane.Span
	for _, x := range runs {
		a, b := p2{x[0][0], x[0][1]}, p2{x[1][0], x[1][1]}
		from, to := a.Sub(l[0]).Dot(u), b.Sub(l[0]).Dot(u)
		if math.Abs(a.Sub(l[0]).Cross(u)) > near || math.Abs(b.Sub(l[0]).Cross(u)) > near || math.Abs(to-from) < 1 {
			continue
		}
		// the same place in the picture may lie further behind: then it is another edge
		far := func(at float64) bool {
			t := (at - from) / (to - from)
			return math.Abs(depth.Z(l[0].Add(at, u))-x[0][2]-(x[1][2]-x[0][2])*t) > 100
		}
		low, high := max(0, min(from, to)-near), min(length, max(from, to)+near)
		if low >= high || far((low+high)/2) {
			continue
		}
		covered = append(covered, plane.Span{low / length, high / length})
	}
	if len(covered) == 0 {
		return []line{l}
	}
	var result []line
	for _, x := range plane.Rest(covered) {
		if (x[1]-x[0])*length > 4 {
			result = append(result, line{l[0].Add(x[0]*length, u), l[0].Add(x[1]*length, u)})
		}
	}
	return result
}
