package solve

import (
	"cmp"
	"math"
	"slices"
)

// Approximate coordinates to start the adjustment from, without assuming anything silently.
//
// Order: coordinates from a plan or scan; rooms from triangles, joined at the doors; the outside ring from the wall
// thickness; everything else from chains along a wall and triangles.
//
// Distances cannot tell a corner from the same corner folded over a diagonal. Rings run counter-clockwise and every
// measured chord lies inside its room (line of sight), so a triangle whose corners follow the ring is
// counter-clockwise as well. That excludes the folded solutions.

const (
	usualSide      = 3500.0
	usualThickness = 150.0
	usualWidth     = 850.0 // of a door
	maxCorners     = 10    // rooms with more corners get their shape from diagonals or a plan only
)

// places holds coordinates of some points.
type places map[int]vector

func (p places) has(points ...int) bool {
	return !slices.ContainsFunc(points, func(q int) bool { _, ok := p[q]; return !ok })
}

type line = [2]int

func pair(p, q int) line { return line{min(p, q), max(p, q)} }

type neighbour struct {
	to       int
	distance float64
}

type reach struct {
	point int
	value float64
}

// facts are the measurements, looked up by point.
type facts struct {
	*network
	// trial: a measurement was left out. Without the one from the origin to the axis only the origin has a place, and the
	// first room is laid there.
	trial       bool
	lengths     map[line]float64
	neighbours  map[int][]neighbour
	on          map[int]line // points on a wall
	walls       []line       // the keys of stops
	stops       map[line][]int
	faces       []line // the keys of offsets
	offsets     map[line][]reach
	same        []line
	coordinates places
	widths      map[line]float64 // of a door, taken from the other side of the wall
}

func (n *network) facts(equations []indexed) *facts {
	k := &facts{
		network: n, lengths: map[line]float64{}, neighbours: map[int][]neighbour{}, on: map[int]line{},
		stops: map[line][]int{}, offsets: map[line][]reach{}, coordinates: places{}, widths: map[line]float64{},
	}
	found, order := map[line][]float64{}, []line(nil)
	best := map[int]float64{}
	for _, e := range equations {
		switch {
		case e.Kind == Distance && e.Source != Default:
			key := pair(e.at[0], e.at[1])
			if _, known := found[key]; !known {
				order = append(order, key)
			}
			found[key] = append(found[key], e.Value[0])
		case e.Kind == Offset && e.Source == Straight:
			k.on[e.at[0]] = line{e.at[1], e.at[2]}
		case e.Kind == Offset:
			key := line{e.at[1], e.at[2]}
			if _, known := k.offsets[key]; !known {
				k.faces = append(k.faces, key)
			}
			k.offsets[key] = append(k.offsets[key], reach{e.at[0], e.Value[0]})
		case e.Kind == Same:
			k.same = append(k.same, line{e.at[0], e.at[1]})
		case e.Kind == Coordinate:
			if sigma, known := best[e.at[0]]; !known || e.Sigma < sigma {
				best[e.at[0]], k.coordinates[e.at[0]] = e.Sigma, e.Value
			}
		}
	}
	for _, side := range n.sides {
		for _, p := range side[1 : len(side)-1] {
			if _, known := k.on[p]; !known {
				k.on[p] = line{side[0], side[len(side)-1]}
			}
		}
	}
	for _, key := range order {
		d := median(found[key])
		k.lengths[key] = d
		if key[0] != key[1] {
			k.neighbours[key[0]] = append(k.neighbours[key[0]], neighbour{key[1], d})
			k.neighbours[key[1]] = append(k.neighbours[key[1]], neighbour{key[0], d})
		}
	}
	for _, door := range n.doors {
		near, far := pair(door[0], door[1]), pair(door[2], door[3])
		d, knownNear := k.lengths[near]
		e, knownFar := k.lengths[far]
		if knownNear && !knownFar {
			k.widths[far] = d
		} else if knownFar && !knownNear {
			k.widths[near] = e
		}
	}
	k.findStops()
	return k
}

// findStops lists the points on each wall line, from its first end to its second.
func (k *facts) findStops() {
	rank := map[int]int{}
	for _, side := range k.sides {
		for i, p := range side[1 : len(side)-1] {
			rank[p] = i
			if k.on[p] != (line{side[0], side[len(side)-1]}) {
				rank[p] = -i
			}
		}
	}
	for p := range k.count {
		if ends, ok := k.on[p]; ok {
			if k.stops[ends] == nil {
				k.walls = append(k.walls, ends)
			}
			k.stops[ends] = append(k.stops[ends], p)
		}
	}
	for _, members := range k.stops {
		slices.SortStableFunc(members, func(a, b int) int { return cmp.Compare(rank[a], rank[b]) })
	}
}

func (k *facts) length(p, q int) (float64, bool) {
	d, ok := k.lengths[pair(p, q)]
	return d, ok
}

// step is a length along a wall; the width of a door may come from its other side.
func (k *facts) step(p, q int) (float64, bool) {
	if d := k.lengths[pair(p, q)]; d != 0 {
		return d, true
	}
	d, ok := k.widths[pair(p, q)]
	return d, ok
}

// start returns approximate places. corners: places from an earlier adjustment, of which only the points on walls
// are placed anew.
func (n *network) start(equations []indexed, corners places) places {
	return n.facts(equations).start(corners)
}

func (k *facts) start(corners places) places {
	n := k.network
	start := places{}
	if corners == nil {
		for p, xy := range k.coordinates {
			start[p] = xy
		}
	}
	for p, xy := range corners {
		if _, onWall := k.on[p]; !onWall {
			start[p] = xy
		}
	}
	for before := -1; len(start) > before; {
		before = len(start)
		for _, s := range k.same {
			if start.has(s[0]) && !start.has(s[1]) {
				start[s[1]] = start[s[0]]
			} else if start.has(s[1]) && !start.has(s[0]) {
				start[s[0]] = start[s[1]]
			}
		}
		for _, ring := range n.rings {
			k.placeRing(ring, start)
		}
		for _, ends := range k.faces {
			k.placeOutsideCorners(ends, start)
		}
		if d, known := k.length(n.origin, n.axis); known && d != 0 && start.has(n.origin) && !start.has(n.axis) {
			start[n.axis] = plus(start[n.origin], vector{d, 0})
		}
		k.placeSingle(start)
	}
	// A brace that meets the wall almost squarely says little about the place along it when the corners are not exact
	// yet. So an edge that was measured along the wall places its door alone.
	measured := k.held(start, false)
	held := k.held(start, true)
	for _, door := range n.doors {
		if slices.ContainsFunc(door[:], func(p int) bool { return measured[p] }) {
			k.faceEachOther(door, measured, start)
		} else {
			k.faceEachOther(door, held, start)
		}
	}
	return start
}

// ---- doors

// faceEachOther moves the edges of a door nobody has placed opposite the far edge, else one door width from the near
// one. A door without any placed edge goes to the middle of the part of the wall that both rooms share.
func (k *facts) faceEachOther(door [4]int, held map[int]bool, start places) {
	p, q, r, s := door[0], door[1], door[2], door[3]
	all := true
	for _, x := range door {
		ends, onWall := k.on[x]
		if !onWall || !start.has(x, ends[0], ends[1]) {
			return
		}
		all = all && held[x]
	}
	if all {
		return
	}
	a, b := start[k.on[p][0]], start[k.on[p][1]]
	full := orOne(apart(a, b))
	u := scale(1/full, minus(b, a))
	along := func(x int) float64 { return dot(minus(start[x], a), u) }
	width, _ := k.step(p, q)
	if width == 0 {
		width = usualWidth
	}
	ahead := 1.0
	for _, side := range k.sides {
		i, j := slices.Index(side, p), slices.Index(side, q)
		first, last := side[0], side[len(side)-1]
		if i >= 0 && j >= 0 && start.has(first, last) && (i < j) != (along(first) < along(last)) {
			ahead = -1
		}
	}
	place := func(pair ...int) (float64, bool) {
		for _, x := range pair {
			if held[x] {
				return along(x), true
			}
		}
		return 0, false
	}
	first, knownFirst := place(p, r)
	second, knownSecond := place(q, s)
	if !knownFirst && !knownSecond {
		low, high := along(k.on[r][0]), along(k.on[r][1])
		low, high = max(min(low, high), 0), min(max(low, high), full)
		if high <= low {
			return
		}
		width = min(width, high-low)
		first, knownFirst = (low+high-ahead*width)/2, true
	}
	if !knownFirst {
		first = second - ahead*width
	}
	if !knownSecond {
		second = first + ahead*width
	}
	for _, half := range [2]struct {
		ends  line
		edges [2]int
	}{{k.on[p], [2]int{p, q}}, {k.on[r], [2]int{r, s}}} {
		c, d := start[half.ends[0]], start[half.ends[1]]
		run := orOne(dot(minus(d, c), u))
		for i, x := range half.edges {
			if !held[x] {
				t := [2]float64{first, second}[i]
				start[x] = plus(c, scale((t-dot(minus(c, a), u))/run, minus(d, c)))
			}
		}
	}
}

// held are the points on walls with a measured place: along the wall from a corner or, with braces, by a distance from
// across the room.
func (k *facts) held(start places, braces bool) map[int]bool {
	held := map[int]bool{}
	var waiting []int
	for p := range k.count {
		if _, onWall := k.on[p]; !onWall {
			continue
		}
		if k.coordinates.has(p) {
			held[p] = true
		} else if start.has(p) {
			waiting = append(waiting, p)
		}
	}
	for {
		var more []int
		for _, p := range waiting {
			ends := k.on[p]
			if slices.ContainsFunc(k.neighbours[p], func(n neighbour) bool {
				other, onWall := k.on[n.to]
				return n.to == ends[0] || n.to == ends[1] || held[n.to] && onWall && other == ends
			}) {
				more = append(more, p)
			}
		}
		if len(more) == 0 && braces {
			for _, p := range waiting {
				if xy, ok := k.braced(p, start); ok {
					start[p] = xy
					more = append(more, p)
					break
				}
			}
		}
		if len(more) == 0 {
			return held
		}
		for _, p := range more {
			held[p] = true
		}
		waiting = slices.DeleteFunc(waiting, func(p int) bool { return held[p] })
	}
}

// braced is where a distance from a corner across the room meets the wall.
func (k *facts) braced(p int, start places) (vector, bool) {
	ends := k.on[p]
	if !start.has(ends[0], ends[1]) {
		return vector{}, false
	}
	a, b := start[ends[0]], start[ends[1]]
	full := max(apart(a, b), 1)
	u := scale(1/full, minus(b, a))
	now := dot(minus(start[p], a), u)
	for _, n := range k.neighbours[p] {
		if _, onWall := k.on[n.to]; onWall || !start.has(n.to) {
			continue
		}
		d := minus(start[n.to], a)
		foot := dot(d, u)
		height := size(minus(d, scale(foot, u)))
		half := math.Sqrt(max(n.distance*n.distance-height*height, 0))
		best, found := 0.0, false
		for _, t := range [2]float64{foot - half, foot + half} {
			if t > -50 && t < full+50 && (!found || math.Abs(t-now) < math.Abs(best-now)) {
				best, found = t, true
			}
		}
		if found {
			return plus(a, scale(best, u)), true
		}
	}
	return vector{}, false
}

// ---- rooms

func (k *facts) placeRing(ring []int, start places) {
	if start.has(ring...) {
		return
	}
	local := k.shape(ring)
	if local == nil {
		return
	}
	for _, ends := range k.walls {
		if local.has(ends[0], ends[1]) {
			k.placeOnLine(ends, local)
		}
	}
	members := make([]int, 0, len(local)) // the corners, then the points on the walls
	members = append(members, ring...)
	for p := range k.count {
		if local.has(p) && !slices.Contains(ring, p) {
			members = append(members, p)
		}
	}
	move := onto(members, local, start)
	if move == nil {
		move = k.throughDoor(local, start)
	}
	if move == nil {
		if !slices.Contains(ring, k.origin) || slices.ContainsFunc(members, func(p int) bool { return start.has(p) && !(k.trial && p == k.origin) }) {
			return
		}
		ahead := k.axis
		if !local.has(ahead) {
			ahead = ring[0]
			if ahead == k.origin {
				ahead = ring[1]
			}
		}
		length := orOne(apart(local[k.origin], local[ahead]))
		move = rigid([]vector{local[k.origin], local[ahead]}, []vector{start[k.origin], plus(start[k.origin], vector{length, 0})}) // in the origin unless it has a place
	}
	for _, p := range members {
		if !start.has(p) {
			start[p] = move(local[p])
		}
	}
}

// shape is the room on its own: first corner in the origin, first side along x.
func (k *facts) shape(ring []int) places {
	n := len(ring)
	if n < 3 {
		return nil
	}
	lengths := map[line]float64{}
	for i := range n {
		for j := i + 1; j < n; j++ {
			if d, ok := k.length(ring[i], ring[j]); ok {
				lengths[line{i, j}] = d
			}
		}
	}
	for i, a := range ring {
		key, b := pair(i, (i+1)%n), ring[(i+1)%n]
		if _, known := lengths[key]; known {
			continue
		}
		stops := k.stops[line{a, b}]
		if len(stops) == 0 {
			stops = slices.Clone(k.stops[line{b, a}])
			slices.Reverse(stops)
		}
		total, here, complete := 0.0, a, true
		for _, p := range append(slices.Clone(stops), b) {
			d, ok := k.length(here, p)
			total, here, complete = total+d, p, complete && ok
		}
		if complete {
			lengths[key] = total
		}
	}
	if len(lengths) == 0 {
		return nil
	}
	if n > 4 && len(lengths) < 2*n-3 {
		return rectilinear(ring, lengths)
	}
	first := usualSide
	if d, ok := lengths[line{0, 1}]; ok {
		first = d
	}
	xy := places{0: {0, 0}, 1: {first, 0}}
	if _, ok := lengths[line{0, 1}]; !ok { // rather from a side whose length is known, when that leads all around
		for i := 1; i < n && len(xy) < n; i++ {
			if d, ok := lengths[pair(i, (i+1)%n)]; ok {
				if around := triangles(places{i: {0, 0}, (i + 1) % n: {d, 0}}, lengths, n); len(around) == n {
					xy = around
				}
			}
		}
	}
	for len(xy) < n {
		if i, at, ok := bestTriangle(xy, lengths, n); ok {
			xy[i] = at
		} else if n > 4 {
			return rectilinear(ring, lengths)
		} else {
			squareCorner(xy, lengths)
		}
	}
	result := places{}
	for i, p := range ring {
		result[p] = xy[i]
	}
	return result
}

// triangles places as many corners as triangles over placed ones reach.
func triangles(xy places, lengths map[line]float64, n int) places {
	for len(xy) < n {
		i, at, ok := bestTriangle(xy, lengths, n)
		if !ok {
			break
		}
		xy[i] = at
	}
	return xy
}

// bestTriangle is the unplaced corner with the best-shaped triangle over two placed corners.
func bestTriangle(xy places, lengths map[line]float64, n int) (corner int, at vector, found bool) {
	best := 0.0
	for k := range n {
		if xy.has(k) {
			continue
		}
		for i := range n {
			for j := i + 1; j < n; j++ {
				if !xy.has(i, j) {
					continue
				}
				di, knownI := lengths[pair(i, k)]
				dj, knownJ := lengths[pair(j, k)]
				c := apart(xy[i], xy[j])
				if !knownI || !knownJ || c < 1 {
					continue
				}
				along := (di*di - dj*dj + c*c) / (2 * c)
				height := math.Sqrt(max(di*di-along*along, 0))
				if shape := height / max(di, dj, c); !found || shape > best+1e-9 {
					u := scale(1/c, minus(xy[j], xy[i]))
					left := 1.0
					if i < k && k < j {
						left = -1
					}
					best, corner, found = shape, k, true
					at = plus(xy[i], plus(scale(along, u), scale(left*height, turnLeft(u))))
				}
			}
		}
	}
	return corner, at, found
}

func squareCorner(xy places, lengths map[line]float64) {
	k := 2
	if xy.has(2) {
		k = 3
	}
	u := minus(xy[k-1], xy[k-2])
	u = scale(1/max(size(u), 1), u)
	length := lengths[line{k - 1, k}]
	if length == 0 && k == 3 {
		length = lengths[line{0, 1}]
	}
	if length == 0 {
		length = lengths[line{0, 3}]
	}
	if length == 0 {
		length = usualSide
	}
	xy[k] = plus(xy[k-1], scale(length, turnLeft(u)))
}

// rectilinear takes all corners as square, because there are no diagonals, and finds which ones point inwards from
// the way the sides close.
func rectilinear(ring []int, lengths map[line]float64) places {
	n := len(ring)
	if n%2 == 1 || n > maxCorners {
		return nil
	}
	steps, unknown, total := make([]float64, n), -1, 0.0
	for i := range steps {
		d, ok := lengths[pair(i, (i+1)%n)]
		if !ok {
			if unknown >= 0 {
				return nil
			}
			unknown = i
		}
		steps[i], total = d, total+d
	}
	var best []vector
	least := 0.0
	combinations(n, (n-4)/2, func(inward []int) {
		heading, h := make([]vector, n), 0
		way, gap := make([]vector, n), vector{}
		for i := range n {
			if i > 0 && slices.Contains(inward, i) {
				h--
			} else if i > 0 {
				h++
			}
			angle := float64(h) * math.Pi / 2
			heading[i] = vector{math.Cos(angle), math.Sin(angle)}
			way[i] = scale(steps[i], heading[i])
			gap = plus(gap, way[i])
		}
		if unknown >= 0 { // one unknown side closes the ring along its own direction
			missing := -dot(gap, heading[unknown])
			if missing < 100 {
				return
			}
			way[unknown] = scale(missing, heading[unknown])
			gap = plus(gap, way[unknown])
		}
		corners, here := make([]vector, n), vector{}
		for i := range n {
			corners[i] = here
			here = plus(here, way[i])
		}
		if !crossing(corners) && (best == nil || size(gap) < least-1e-6) {
			least, best = size(gap), corners
		}
	})
	if best == nil || least > 0.1*total {
		return nil
	}
	result := places{}
	for i, p := range ring {
		result[p] = best[i]
	}
	return result
}

// combinations calls yield with every choice of k numbers below n in lexical order.
func combinations(n, k int, yield func([]int)) {
	chosen := make([]int, 0, k)
	var next func(from int)
	next = func(from int) {
		if len(chosen) == k {
			yield(chosen)
			return
		}
		for i := from; i < n; i++ {
			chosen = append(chosen, i)
			next(i + 1)
			chosen = chosen[:len(chosen)-1]
		}
	}
	next(0)
}

// ---- joining

// rigid is the best shift and rotation, never a mirror image.
func rigid(source, target []vector) func(vector) vector {
	var a, b vector
	for i := range source {
		a, b = plus(a, source[i]), plus(b, target[i])
	}
	a, b = scale(1/float64(len(source)), a), scale(1/float64(len(source)), b)
	sin, cos := 0.0, 0.0
	for i := range source {
		s, t := minus(source[i], a), minus(target[i], b)
		sin += s[0]*t[1] - s[1]*t[0]
		cos += dot(s, t)
	}
	sin, cos = math.Sincos(math.Atan2(sin, cos))
	return func(p vector) vector {
		d := minus(p, a)
		return vector{b[0] + cos*d[0] - sin*d[1], b[1] + sin*d[0] + cos*d[1]}
	}
}

func onto(members []int, local, start places) func(vector) vector {
	var source, target []vector
	for _, p := range members {
		if start.has(p) {
			source, target = append(source, local[p]), append(target, start[p])
		}
	}
	if len(source) < 2 {
		return nil
	}
	return rigid(source, target)
}

// throughDoor lays the room against the far edges of a door in a placed room.
func (k *facts) throughDoor(local, start places) func(vector) vector {
	for _, door := range k.doors {
		for _, d := range [2][4]int{door, {door[3], door[2], door[1], door[0]}} {
			p, q, r, s := d[0], d[1], d[2], d[3]
			if !start.has(p, q) || !local.has(r, s) {
				continue
			}
			a, b := start[p], start[q]
			width := max(apart(a, b), 1)
			u := scale(1/width, minus(b, a))
			outward := scale(-1, turnLeft(u))
			sum, count := 0.0, 0
			for _, straight := range [2]line{{p, r}, {q, s}} {
				if t, _ := k.length(straight[0], straight[1]); t != 0 {
					sum, count = sum+t, count+1
				}
			}
			for _, face := range [4]line{{r, s}, {s, r}, {p, q}, {q, p}} {
				for _, o := range k.offsets[face] {
					sum, count = sum+math.Abs(o.value), count+1
				}
			}
			usual := usualThickness
			if count > 0 {
				usual = sum / float64(count)
			}
			across := func(hinge vector, sign float64, straight, diagonal line) vector {
				t, _ := k.length(straight[0], straight[1])
				if t == 0 {
					t = usual
				}
				along := 0.0
				if d, ok := k.length(diagonal[0], diagonal[1]); ok {
					along = min(max((t*t+width*width-d*d)/(2*width), -t/2), t/2)
				}
				return plus(hinge, plus(scale(sign*along, u), scale(math.Sqrt(t*t-along*along), outward)))
			}
			return rigid([]vector{local[r], local[s]},
				[]vector{across(a, 1, line{p, r}, line{q, r}), across(b, -1, line{q, s}, line{p, s})})
		}
	}
	return nil
}

// ---- outside ring and single points

// placeOutsideCorners: a corner of the outside ring is where two outside faces meet, each a known distance off the
// rooms.
func (k *facts) placeOutsideCorners(ends line, start places) {
	type direction struct{ at, along vector }
	for _, corner := range ends {
		if start.has(corner) {
			continue
		}
		var lines []direction
		for _, face := range k.faces {
			if face[0] == corner || face[1] == corner {
				if at, along, ok := outsideLine(k.offsets[face], start); ok {
					lines = append(lines, direction{at, along})
				}
			}
		}
		if len(lines) < 2 {
			continue
		}
		p, q := lines[0], lines[1]
		turn := side(vector{}, p.along, q.along)
		if math.Abs(turn) > 0.1 {
			t := side(vector{}, minus(q.at, p.at), q.along) / turn
			start[corner] = plus(p.at, scale(t, p.along))
		}
	}
}

func outsideLine(rows []reach, start places) (at, along vector, ok bool) {
	var points []vector
	sum := 0.0
	low, high := vector{math.Inf(1), math.Inf(1)}, vector{math.Inf(-1), math.Inf(-1)}
	for _, r := range rows {
		if !start.has(r.point) {
			continue
		}
		p := start[r.point]
		points, sum = append(points, p), sum+math.Abs(r.value)
		at = plus(at, p)
		for i := range 2 {
			low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
		}
	}
	if len(points) < 2 || apart(low, high) < 300 {
		return at, along, false
	}
	n := float64(len(points))
	at = scale(1/n, at)
	xx, xy, yy := 0.0, 0.0, 0.0
	for _, p := range points {
		d := minus(p, at)
		xx, xy, yy = xx+d[0]*d[0], xy+d[0]*d[1], yy+d[1]*d[1]
	}
	sin, cos := math.Sincos(math.Atan2(2*xy, xx-yy) / 2)
	along = vector{cos, sin}
	var middle vector
	for _, p := range slices.Sorted(keys(start)) {
		middle = plus(middle, start[p])
	}
	middle = scale(1/float64(len(start)), middle)
	outward := turnLeft(along)
	if dot(minus(middle, at), outward) > 0 {
		outward = scale(-1, outward)
	}
	return plus(at, scale(sum/n, outward)), along, true
}

func keys(p places) func(func(int) bool) {
	return func(yield func(int) bool) {
		for k := range p {
			if !yield(k) {
				return
			}
		}
	}
}

func (k *facts) placeSingle(start places) {
	for progress := true; progress; {
		progress = false
		for p := range k.count {
			if start.has(p) {
				continue
			}
			if ends, onWall := k.on[p]; onWall && start.has(ends[0], ends[1]) {
				k.placeOnLine(ends, start)
				progress = true
				continue
			}
			var near []neighbour
			for _, n := range k.neighbours[p] {
				if start.has(n.to) && len(near) < 2 {
					near = append(near, n)
				}
			}
			if len(near) < 2 {
				continue
			}
			a, b := near[0], near[1]
			if a.to > b.to {
				a, b = b, a
			}
			if a.to < p && p < b.to {
				a, b = b, a
			}
			start[p] = triangle(start[a.to], start[b.to], a.distance, b.distance)
			progress = true
		}
	}
}

// placeOnLine adds up the dimension chain from one end, then from the other. Points without a chain to an end are
// spread evenly; those with a known distance stay side by side.
func (k *facts) placeOnLine(ends line, start places) {
	members := k.stops[ends]
	a, b := start[ends[0]], start[ends[1]]
	full := orOne(apart(a, b))
	along := map[int]float64{}
	type stop struct {
		point int
		at    float64
	}
	for i, end := range ends {
		todo := []stop{{end, float64(i) * full}}
		for len(todo) > 0 {
			here := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			before := slices.Index(members, here.point) // -1 for an end
			for m, p := range members {
				if _, done := along[p]; done {
					continue
				}
				d, known := k.step(here.point, p)
				if !known {
					continue
				}
				if here.point != ends[0] && (before < 0 || m <= before) {
					d = -d
				}
				along[p] = here.at + d
				todo = append(todo, stop{p, along[p]})
			}
		}
		if i == 1 {
			break
		}
		// a complete chain that does not fit the plan is stretched, never folded back
		closing := 0.0
		for p, s := range along {
			if d, known := k.length(p, ends[1]); known {
				closing = max(closing, s+d)
			}
		}
		if closing > 0 {
			for p := range along {
				along[p] *= full / closing
			}
		}
	}
	var unknown []int
	for _, p := range members {
		if _, ok := along[p]; !ok {
			unknown = append(unknown, p)
		}
	}
	gaps, sum := make([]float64, len(unknown)), 0.0
	for i := range len(unknown) - 1 {
		gaps[i], _ = k.step(unknown[i], unknown[i+1])
		if gaps[i] == 0 {
			gaps[i] = full / float64(len(unknown)+1)
		}
		sum += gaps[i]
	}
	here := (full - sum) / 2
	for i, p := range unknown {
		along[p] = here
		here += gaps[i]
	}
	for _, p := range members {
		if !start.has(p) {
			start[p] = plus(a, scale(along[p]/full, minus(b, a)))
		}
	}
}

// triangle is the point left of a -> b with the given distances.
func triangle(a, b vector, da, db float64) vector {
	d := minus(b, a)
	c := orOne(size(d))
	along := (da*da - db*db + c*c) / (2 * c)
	height := math.Sqrt(max(da*da-along*along, 0))
	return plus(a, scale(1/c, plus(scale(along, d), scale(height, turnLeft(d)))))
}

func median(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}
