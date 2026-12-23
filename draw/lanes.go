package draw

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// Lines that run on top of each other are drawn side by side, as on any services plan.

// parallel is the largest angle in degrees between lines that belong together: walls of old houses are not parallel,
// lines along them still are for the reader.
const parallel = 3.5

// laneKey names a pipe or cable. Runs with the same key share a lane: they are one line to the reader.
type laneKey struct {
	number int
	back   bool
}

func (k laneKey) compare(o laneKey) int {
	switch {
	case k.back == o.back || k.number != o.number:
		return cmp.Compare(k.number, o.number)
	case o.back:
		return -1
	}
	return 1
}

type run struct {
	key    laneKey
	points line
}

// runPiece is one straight piece of a run, turned so that its angle is below 180 degrees.
type runPiece struct {
	run, index int
	key        laneKey
	side
}

// seenFrom gives both ends as distances along and across another piece, from left to right.
func (p runPiece) seenFrom(o runPiece) [2]p2 {
	u := plane.Unit(o.p, o.q)
	a, b := p.p.Sub(o.p), p.q.Sub(o.p)
	result := [2]p2{{a.Dot(u), u.Cross(a)}, {b.Dot(u), u.Cross(b)}}
	if result[0][0] > result[1][0] {
		result[0], result[1] = result[1], result[0]
	}
	return result
}

// spread moves parallel neighbours closer than a gap apart to that distance; both ends of a run stay where they are.
func spread(runs []run, gap float64) []line {
	var pieces []runPiece
	for i, r := range runs {
		for k := 1; k < len(r.points); k++ {
			p, q := r.points[k-1], r.points[k]
			if plane.Dist(p, q) < 1 {
				continue
			}
			if !forward(p, q) {
				p, q = q, p
			}
			pieces = append(pieces, runPiece{i, k - 1, r.key, side{p, q}})
		}
	}
	shifts := map[[2]int]float64{}
	for _, bundle := range bundles(pieces, gap) {
		lanes(bundle, gap, shifts)
	}
	result := make([]line, len(runs))
	for i, r := range runs {
		here := make([]float64, len(r.points))
		for k := range here {
			here[k] = shifts[[2]int{i, k}]
		}
		result[i] = shifted(r.points, here)
	}
	return result
}

// forward is to the right; a line close to vertical always runs upwards, whichever way it leans.
func forward(p, q p2) bool {
	d := q.Sub(p)
	if math.Abs(d[1]) > 3*math.Abs(d[0]) {
		return d[1] > 0
	}
	return d[0] > 0
}

func beside(p, o runPiece, gap float64) bool {
	turn := math.Abs(remainder(angleOf(p.q.Sub(p.p))-angleOf(o.q.Sub(o.p))+90, 180) - 90)
	if turn > parallel {
		return false
	}
	e := o.seenFrom(p)
	low, high := max(e[0][0], 0), min(e[1][0], p.length())
	if high-low <= gap {
		return false
	}
	middle := e[0][1] + (e[1][1]-e[0][1])*((low+high)/2-e[0][0])/(e[1][0]-e[0][0])
	return math.Abs(middle) < 0.9*gap
}

// bundles are parallel pieces of several runs that lie beside each other within the gap, directly or through others.
func bundles(pieces []runPiece, gap float64) [][]runPiece {
	left := slices.Clone(pieces)
	slices.SortStableFunc(left, func(a, b runPiece) int {
		return cmp.Or(compare(even(b.length()), even(a.length())),
			cmp.Compare(a.run, b.run), cmp.Compare(a.index, b.index))
	})
	var result [][]runPiece
	for len(left) > 0 {
		var bundle []runPiece
		queue := []runPiece{left[0]}
		left = left[1:]
		for len(queue) > 0 {
			p := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			bundle = append(bundle, p)
			var rest []runPiece
			for _, o := range left {
				if beside(p, o, gap) {
					queue = append(queue, o)
				} else {
					rest = append(rest, o)
				}
			}
			left = rest
		}
		if slices.ContainsFunc(bundle, func(p runPiece) bool { return p.key != bundle[0].key }) {
			result = append(result, bundle)
		}
	}
	return result
}

// lane is what one key has in a bundle.
type lane struct {
	key    laneKey
	pieces []runPiece
	mean   float64
}

func lanes(bundle []runPiece, gap float64, shifts map[[2]int]float64) {
	first := bundle[0]
	for _, p := range bundle {
		if a, b := even(p.length()), even(first.length()); a > b || a == b && p.run < first.run {
			first = p
		}
	}
	offset := func(p runPiece) float64 {
		e := p.seenFrom(first)
		return (e[0][1] + e[1][1]) / 2
	}
	var keys []*lane
	for _, p := range bundle {
		i := slices.IndexFunc(keys, func(l *lane) bool { return l.key == p.key })
		if i < 0 {
			i = len(keys)
			keys = append(keys, &lane{key: p.key})
		}
		keys[i].pieces = append(keys[i].pieces, p)
	}
	centre := 0.0
	for _, l := range keys {
		for _, p := range l.pieces {
			l.mean += offset(p) / float64(len(l.pieces))
		}
		centre += l.mean / float64(len(keys))
	}
	slices.SortFunc(keys, func(a, b *lane) int {
		place := func(l *lane) float64 { return even(plane.Round(l.mean/gap, 4)) }
		return cmp.Or(compare(place(a), place(b)), a.key.compare(b.key))
	})
	var filled [][]runPiece
	number := make([]int, len(keys))
	for i, l := range keys {
		n := slices.IndexFunc(filled, func(others []runPiece) bool {
			for _, p := range l.pieces {
				for _, o := range others {
					a, b := p.seenFrom(first), o.seenFrom(first)
					if min(a[1][0], b[1][0])-max(a[0][0], b[0][0]) > gap {
						return false
					}
				}
			}
			return true
		})
		if n < 0 {
			n = len(filled)
			filled = append(filled, nil)
		}
		filled[n], number[i] = append(filled[n], l.pieces...), n
	}
	reach := float64(len(filled)) * gap
	for i, l := range keys {
		for _, p := range l.pieces {
			move := centre + (float64(number[i])-float64(len(filled)-1)/2)*gap - offset(p)
			shifts[[2]int{p.run, p.index}] = min(max(move, -reach), reach)
		}
	}
}

func shifted(points line, shifts []float64) line {
	if !slices.ContainsFunc(shifts, func(s float64) bool { return math.Abs(s) > 0.5 }) {
		return points
	}
	var moved []side
	for i := 1; i < len(points); i++ {
		p, q := points[i-1], points[i]
		if plane.Dist(p, q) < 1 {
			continue
		}
		shift := shifts[i-1]
		if !forward(p, q) {
			shift = -shift
		}
		n := plane.Left(plane.Unit(p, q))
		moved = append(moved, side{p.Add(shift, n), q.Add(shift, n)})
	}
	found := line{points[0], moved[0].p}
	for i := 1; i < len(moved); i++ {
		a, b := moved[i-1], moved[i]
		u, v := a.q.Sub(a.p), b.q.Sub(b.p)
		if cross := u.Cross(v); math.Abs(cross) > 0.2*a.length()*b.length() {
			found = append(found, a.at(b.p.Sub(a.p).Cross(v)/cross))
		} else {
			found = append(found, a.q, b.p)
		}
	}
	found = append(found, moved[len(moved)-1].q, points[len(points)-1])
	result := found[:1:1]
	for i := 1; i < len(found); i++ {
		if plane.Dist(found[i], found[i-1]) > 0.5 {
			result = append(result, found[i])
		}
	}
	return result
}
