package draw

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// claim is a place where text should not go: areas, or everything within a distance of a line. The weight counts by
// shared area, touch once for any contact.
type claim struct {
	areas         []area
	lines         []line
	reach         float64
	weight, touch float64
	low, high     p2
}

func (c *Canvas) claim(x claim) {
	x.low, x.high = p2{math.Inf(1), math.Inf(1)}, p2{math.Inf(-1), math.Inf(-1)}
	var rings []ring
	for _, l := range x.lines {
		rings = append(rings, ring(l))
	}
	for _, a := range x.areas {
		rings = append(rings, a[0])
	}
	for _, r := range rings {
		low, high := r.Bounds()
		for i := range low {
			x.low[i], x.high[i] = min(x.low[i], low[i]-x.reach), max(x.high[i], high[i]+x.reach)
		}
	}
	c.claims = append(c.claims, x)
}

func (c *Canvas) takeRing(r ring, weight, touch float64) {
	c.claim(claim{areas: []area{{r}}, weight: weight, touch: touch})
}

// takeLines marks the surroundings of lines as one place. They count by contact only.
func (c *Canvas) takeLines(reach, touch float64, lines ...line) {
	if len(lines) > 0 {
		c.claim(claim{lines: lines, reach: reach, touch: touch})
	}
}

func (c *Canvas) take(s shape, weight, touch float64) {
	areas := s.Areas()
	if len(areas) == 0 {
		return
	}
	corners := 0
	for _, a := range areas {
		for _, r := range a {
			corners += len(r) + 1
		}
	}
	low, high := s.Bounds()
	if touch > 0 || corners < 60 || !fits(low, high, c.Scale) {
		c.claim(claim{areas: areas, weight: weight, touch: touch})
		return
	}
	// large shapes such as all walls of a storey in tiles: looking up a place stays cheap
	size := max((high[0]-low[0])/20, (high[1]-low[1])/20, 1)
	for x := low[0]; x < high[0]; x += size {
		column := clipAll(areas, rectangle(x, low[1], x+size, high[1]))
		for y := low[1]; y < high[1] && len(column) > 0; y += size {
			if tile := clipAll(column, rectangle(x, y, x+size, y+size)); len(tile) > 0 {
				c.claim(claim{areas: tile, weight: weight})
			}
		}
	}
}

func clipAll(areas []area, window ring) []area {
	var result []area
	for _, a := range areas {
		var clipped area
		for i, r := range a {
			if part := r.ClipConvex(window); len(part) > 2 {
				clipped = append(clipped, part)
			} else if i == 0 {
				break
			}
		}
		if len(clipped) > 0 && clipped.Size() > 0 {
			result = append(result, clipped)
		}
	}
	return result
}

// rectangle runs counter-clockwise from its lower left corner.
func rectangle(x0, y0, x1, y1 float64) ring { return ring{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}} }

// cost says how much a place is already used: 0 is free. The place has to be convex and counter-clockwise.
func (c *Canvas) cost(place ring) float64 {
	low, high := place.Bounds()
	low, high = low.Add(-1e-6, p2{1, 1}), high.Add(1e-6, p2{1, 1}) // what touches may not be left out
	size := area{place}.Size()
	touches, shared := 0.0, 0.0
	for i := range c.claims {
		x := &c.claims[i]
		if x.low[0] > high[0] || x.high[0] < low[0] || x.low[1] > high[1] || x.high[1] < low[1] {
			continue
		}
		if x.lines != nil {
			if slices.ContainsFunc(x.lines, func(l line) bool { return within(l, place, x.reach) }) {
				touches += x.touch
			}
			continue
		}
		common := 0.0
		for _, a := range x.areas {
			common += a.Shared(place)
		}
		shared += x.weight * common
		if x.touch > 0 && (common > 1e-9*size || slices.ContainsFunc(x.areas, func(a area) bool { return meets(place, a) })) {
			touches += x.touch
		}
	}
	if size == 0 {
		return touches
	}
	return plane.Round(touches+shared/size, 5)
}

// meets reports whether a ring has a point in common with the outline of a polygon.
func meets(place ring, a area) bool {
	return slices.ContainsFunc(a, func(r ring) bool { return within(append(slices.Clone(line(r)), r[0]), place, 0) })
}

// within reports whether a line comes closer to a convex ring than a distance.
func within(l line, place ring, distance float64) bool {
	distance = settled(distance)
	for i := 1; i < len(l); i++ {
		if convexContains(place, l[i-1]) {
			return true
		}
		for j, a := range place {
			if segmentGap(l[i-1], l[i], a, place[(j+1)%len(place)]) <= distance {
				return true
			}
		}
	}
	return false
}

// turn is positive when the second vector lies to the left of the first, and zero in the same direction. Of places in a
// building it is an area in mm², so a thousandth is nothing.
func turn(u, v p2) float64 { return plane.Round(u.Cross(v), 3) }

func convexContains(r ring, p p2) bool {
	for i, a := range r {
		if turn(r[(i+1)%len(r)].Sub(a), p.Sub(a)) < 0 {
			return false
		}
	}
	return true
}

func segmentGap(a, b, c, d p2) float64 {
	u, v := b.Sub(a), d.Sub(c)
	if (u.Cross(c.Sub(a)) > 0) != (u.Cross(d.Sub(a)) > 0) && (v.Cross(a.Sub(c)) > 0) != (v.Cross(b.Sub(c)) > 0) {
		return 0
	}
	return settled(min(plane.SegmentDistance(a, c, d), plane.SegmentDistance(b, c, d),
		plane.SegmentDistance(c, a, b), plane.SegmentDistance(d, a, b)))
}

// overlap reports whether two convex rings have a point in common.
func overlap(a, b ring) bool {
	for range 2 {
		for i, p := range a {
			side := a[(i+1)%len(a)].Sub(p)
			if !slices.ContainsFunc(b, func(q p2) bool { return turn(side, q.Sub(p)) >= 0 }) {
				return false
			}
		}
		a, b = b, a
	}
	return true
}

// spot is a possible place of a text.
type spot struct {
	at    p2
	value string
	angle float64
}

// lettering is how the text of a spot is written.
type lettering struct {
	style  Style
	height float64 // mm on paper, 0 is the standard height
	bold   bool
	mask   bool // clear the lines behind it
	apart  bool // not in one line with another text, where both would read as one
}

// place writes a text at the best of several places; the first one is preferred.
func (c *Canvas) place(spots []spot, as lettering) (Text, bool) {
	best, _ := c.best(spots, as)
	if len(spots) == 0 {
		return best, false
	}
	c.put(best, as)
	return best, true
}

func (c *Canvas) put(t Text, as lettering) {
	if as.mask {
		c.add(t.halo())
	}
	c.text(t)
}

// best is the text at the best of several places and how much that place is used.
func (c *Canvas) best(spots []spot, as lettering) (best Text, used float64) {
	least := math.Inf(1)
	for n, s := range spots {
		t := c.letter(s.at, s.value, as.height, as.style)
		t.Angle, t.Bold = s.angle, as.bold
		here := c.cost(t.box(c.mm(0.4)))
		if as.apart && slices.ContainsFunc(c.texts, func(b ring) bool { return overlap(t.wide(c.mm(3)), b) }) {
			here += 0.6
		}
		if cost := here + 0.02*float64(n); cost < least-1e-9 {
			least, best, used = cost, t, here
		}
		if here == 0 {
			break
		}
	}
	return best, used
}

// strip is the place along a line up to a distance on both sides, counter-clockwise.
func strip(p, q p2, distance float64) ring {
	n := plane.Left(plane.Unit(p, q))
	return ring{p.Add(-distance, n), q.Add(-distance, n), q.Add(distance, n), p.Add(distance, n)}
}

// interrupt leaves out dashed lines and the lines of stairs behind texts: a dash beside a letter reads as a stroke
// of it.
func (c *Canvas) interrupt() {
	var boxes []area
	for _, x := range c.Flat() {
		if t, ok := x.(Text); ok {
			boxes = append(boxes, area{t.box(c.mm(0.5))})
		}
	}
	var result []Item
	for _, x := range c.Items {
		p, ok := x.(Path)
		if !ok || p.Style.Dash == "" && p.Style.Layer != "A-STAIR" || p.Fill != "" || !p.Stroke {
			result = append(result, x)
			continue
		}
		whole := line(p.Points)
		if p.Closed {
			whole = append(slices.Clone(whole), whole[0])
		}
		behind, rest := whole.Split(boxes)
		if len(behind) == 0 {
			result = append(result, x)
			continue
		}
		for _, l := range rest {
			if l.Length() > c.mm(0.5) {
				p.Points, p.Closed = l, false
				result = append(result, p)
			}
		}
	}
	c.Items = result
}
