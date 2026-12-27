package plane

import (
	"cmp"
	"math"
	"slices"

	"github.com/peterstace/simplefeatures/geom"

	"github.com/layer87-labs/nosquare/fault"
)

const (
	grid          = 1e-6 // of a mm; the library goes wrong when corners differ in the last bits only, so all lie on this grid
	mostSides     = 4000 // of outlines that are untangled: the time grows with the square
	mostCrossings = 2000
)

// repair makes a shape fit for the library, which returns wrong areas without an error for outlines that cross, touch
// or retrace themselves.
func (k *Kit) repair(s Shape) Shape {
	if s.raw && !s.Empty() && k.near(s) && s.g.Validate() != nil {
		return Shape{g: k.untangle(s)}
	}
	s.raw = false
	return s
}

// untangle builds the area that the rings of a shape enclose an odd number of times. It cuts all sides where they
// meet; a piece that is walked an even number of times has the same on both sides and vanishes. The rest falls into
// loops that do not cross.
func (k *Kit) untangle(s Shape) geom.Geometry {
	var sides [][2]P2
	for _, r := range s.Rings() {
		for i, p := range r {
			if q := onGrid(r[(i+1)%len(r)]); onGrid(p) != q {
				sides = append(sides, [2]P2{onGrid(p), q})
			}
		}
	}
	corners, ok := meetings(sides)
	if !ok {
		k.Broken(fault.New(fault.Limit, k.place, "an outline crosses itself more than %d times", mostCrossings))
		return geom.Geometry{}
	}
	odd := map[P2][]P2{} // corner -> corners at the other end of a piece that counts
	toggle := func(p, q P2) {
		if i := slices.Index(odd[p], q); i >= 0 {
			odd[p] = slices.Delete(odd[p], i, i+1)
		} else {
			odd[p] = append(odd[p], q)
		}
	}
	for _, side := range sides {
		if k.stopped() {
			return geom.Geometry{}
		}
		a, b := side[0], side[1]
		along := func(c P2) float64 { return c.Sub(a).Dot(b.Sub(a)) }
		// A side ends at its ends, also where another corner lies right behind one. Otherwise an odd number of pieces
		// would end there, and the walk through them would lose the whole area.
		on := slices.DeleteFunc(slices.Clone(corners), func(c P2) bool {
			return c == a || c == b || along(c) <= 0 || along(c) >= along(b) || SegmentDistance(c, a, b) > reach
		})
		slices.SortFunc(on, func(p, q P2) int { return cmp.Compare(along(p), along(q)) })
		on = slices.Concat([]P2{a}, on, []P2{b})
		for i := 1; i < len(on); i++ {
			toggle(on[i-1], on[i])
			toggle(on[i], on[i-1])
		}
	}
	return k.oddly(loops(corners, odd))
}

// onGrid divides because that gives the number nearest to the decimal, like reading it from a file. Adding 0 turns
// minus zero into zero: the library takes them for two corners at one point, and its result is then a matter of luck.
func onGrid(p P2) P2 { return P2{math.Round(p[0]*1e6)/1e6 + 0, math.Round(p[1]*1e6)/1e6 + 0} }

// snap puts all corners on the grid.
func snap(g geom.Geometry) geom.Geometry {
	return g.TransformXY(func(p geom.XY) geom.XY {
		q := onGrid(P2{p.X, p.Y})
		return geom.XY{X: q[0], Y: q[1]}
	})
}

// meetings lists the ends of all sides and the points where two sides cross, in order.
func meetings(sides [][2]P2) (corners []P2, ok bool) {
	if len(sides) > mostSides {
		return nil, false
	}
	crossings := 0
	for i, s := range sides {
		corners = append(corners, s[0], s[1])
		d := s[1].Sub(s[0])
		for _, t := range sides[:i] {
			e, between := t[1].Sub(t[0]), t[0].Sub(s[0])
			turn := d.Cross(e)
			if turn == 0 {
				continue
			}
			u, v := between.Cross(e)/turn, between.Cross(d)/turn
			if u <= 0 || u >= 1 || v <= 0 || v >= 1 {
				continue
			}
			if crossings++; crossings > mostCrossings {
				return nil, false
			}
			corners = append(corners, onGrid(s[0].Add(u, d)))
		}
	}
	slices.SortFunc(corners, P2.Compare)
	return slices.Compact(corners), true
}

// loops walks along the pieces and closes a loop at every corner it meets again. An even number of pieces ends in
// every corner, so that no walk gets stuck.
func loops(corners []P2, pieces map[P2][]P2) []geom.Geometry {
	var result []geom.Geometry
	for _, start := range corners {
		for len(pieces[start]) > 0 {
			path := Ring{start}
			for here := start; len(pieces[here]) > 0; {
				next := pieces[here][0]
				pieces[here] = pieces[here][1:]
				pieces[next] = slices.Delete(pieces[next], slices.Index(pieces[next], here), slices.Index(pieces[next], here)+1)
				if i := slices.Index(path, next); i >= 0 {
					// not DoubleArea: it rounds to a tenth of a millimetre and loses long strips that are thinner
					if loop := Polygon(path[i:]); loop.Area() > grid {
						result = append(result, loop.g)
					}
					path = path[:i+1]
				} else {
					path = append(path, next)
				}
				here = next
			}
		}
	}
	return result
}

// oddly is the area that an odd number of shapes cover.
func (k *Kit) oddly(shapes []geom.Geometry) geom.Geometry {
	switch len(shapes) {
	case 0:
		return geom.Geometry{}
	case 1:
		return shapes[0]
	}
	a, b := k.oddly(shapes[:len(shapes)/2]), k.oddly(shapes[len(shapes)/2:])
	if k.stopped() {
		return geom.Geometry{}
	}
	g, err := geom.SymmetricDifference(a, b)
	if err != nil {
		k.Broken(fault.New(fault.Geometry, k.place, "an outline crosses itself: %.200s", err))
	}
	return snap(g)
}
