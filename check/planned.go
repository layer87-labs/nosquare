package check

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Distances at which a planned line is worth a second look. They are not taken from any standard and say nothing about
// what is allowed; they only decide what is pointed out.
const (
	touching = 20.0  // mm between two lines that count as crossing
	close    = 100.0 // mm to another line
	unsure   = 500.0 // mm: the most that an uncertain place widens these
	sampled  = 50.0  // mm between the places of a planned line that are looked at in an opening or a member
)

type box3 struct{ low, high geometry.Point3 }

func boxOf(points ...geometry.Point3) box3 {
	b := box3{geometry.Point3{math.Inf(1), math.Inf(1), math.Inf(1)}, geometry.Point3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
	for _, p := range points {
		for i := range p {
			b.low[i], b.high[i] = min(b.low[i], p[i]), max(b.high[i], p[i])
		}
	}
	return b
}

// near tells whether two boxes come within margin of each other; flat leaves the height aside.
func (b box3) near(o box3, margin float64, flat bool) bool {
	for i := range b.low {
		if flat && i == 2 {
			continue
		}
		if b.low[i]-margin > o.high[i] || o.low[i]-margin > b.high[i] {
			return false
		}
	}
	return true
}

// stretch is one straight piece of a line.
type stretch struct {
	a, b  geometry.Point3
	out   bool // in the ground, where only the plan counts: somebody has to dig down past whatever lies above
	sigma float64
	box   box3
	// floor is the storey from whose floor the heights count when nobody knows how high that lies: they fit each other
	// and nothing else.
	floor string
}

func straight(a, b geometry.Point3, out bool, sigma float64) stretch {
	return stretch{a: a, b: b, out: out, sigma: sigma, box: boxOf(a, b)}
}

// steep is how far a line may go sideways on its way to another storey and still count as going straight up, in mm.
const steep = 500

// between is a stretch whose ends count from two floors, "" where the height is known. Of a line that goes straight up or
// down to a storey of unknown height is known on which side of its ends it runs; of any other one not even that, and it
// is no stretch at all.
func (c *checker) between(s stretch, from, to string) []stretch {
	switch {
	case from == to:
		s.floor = from
		return []stretch{s}
	case s.out: // looked at in plan only
		s.floor = unsaid
		return []stretch{s}
	case from != "" && to != "" || plane.Dist(s.a.Plan(), s.b.Plan()) > steep:
		return nil
	case from != "":
		s.a, s.b, from, to = s.b, s.a, to, from
	}
	at := slices.IndexFunc(c.g.Storeys, func(x *geometry.Storey) bool { return x.ID == to })
	low, high := math.Inf(-1), math.Inf(1) // the known storeys below and above
	for i, x := range c.g.Storeys {
		if v := x.Elevation.Value; v != nil && i < at {
			low = max(low, *v)
		} else if v != nil && i > at {
			high = min(high, *v)
		}
	}
	const far = 1e5
	end, begin := s.b, s.a // as far as the next known storey, and from beyond the floor of the unknown one
	if s.a[2] < high {
		end[2], begin[2] = max(s.a[2], min(high, s.a[2]+far)), s.b[2]-far
	} else {
		end[2], begin[2] = min(s.a[2], max(low, s.a[2]-far)), s.b[2]+far
	}
	near, beyond := straight(s.a, end, false, s.sigma), straight(begin, s.b, false, s.sigma)
	beyond.floor = to
	return []stretch{near, beyond}
}

// somewhere is where a stretch can pass that between makes nothing of: known in plan, but only roughly in height. The box
// says how far up and down, and it is worth a look only in plan.
func (c *checker) somewhere(s stretch, from, to string) (result []stretch) {
	at := func(id string) int {
		return slices.IndexFunc(c.g.Storeys, func(x *geometry.Storey) bool { return x.ID == id })
	}
	add := func(floor string, low, high float64) {
		x := s
		x.floor, x.box.low[2], x.box.high[2] = floor, low, high
		result = append(result, x)
	}
	if from != "" && to != "" {
		if at(from) > at(to) {
			s.a, s.b, from, to = s.b, s.a, to, from
		}
		add(from, s.a[2], math.Inf(1))
		add(to, math.Inf(-1), s.b[2])
		for _, x := range c.g.Storeys[at(from)+1 : at(to)] { // known ones that it passes on its way
			if x.Elevation.Value != nil {
				add("", *x.Elevation.Value, math.Inf(1))
				break
			}
		}
		return result
	}
	// the same limits in height as for one that goes straight up
	up := s
	up.b[0], up.b[1] = s.a[0], s.a[1]
	for _, x := range c.between(up, from, to) {
		add(x.floor, x.box.low[2], x.box.high[2])
	}
	return result
}

// unsaid is the floor of a stretch whose height cannot be compared with anything.
const unsaid = "?"

// there is something that is already in the building or the ground, and that a planned line can meet.
type there struct {
	id        string
	ends      []string // the devices it ends at
	stretches []stretch
	rough     []stretch // see somewhere
}

// stretches are the pieces of a line that can be compared with others. unchecked are the storeys to which it goes on a
// way that nobody can compare with anything, and rough is where that way passes.
func (c *checker) stretches(s *geometry.Segment, floating geometry.Floating) (result []stretch, unchecked []string, rough []stretch) {
	floors := floating.Along(s)
	ground := len(s.Ground) == len(s.Polyline)
	for i := 0; i+1 < len(s.Polyline); i++ {
		out, sigma := false, s.Sigma
		if ground {
			for _, p := range s.Ground[i : i+2] {
				if p != nil {
					out, sigma = true, max(sigma, p.Sigma)
				}
			}
		}
		whole := straight(s.Polyline[i], s.Polyline[i+1], out, sigma)
		pieces := c.between(whole, floors[i], floors[i+1])
		if len(pieces) == 0 {
			rough = append(rough, c.somewhere(whole, floors[i], floors[i+1])...)
			for _, storey := range floors[i : i+2] {
				if storey != "" && !slices.Contains(unchecked, storey) {
					unchecked = append(unchecked, storey)
				}
			}
		}
		result = append(result, pieces...)
	}
	return result, unchecked, rough
}

// recorded are the lines that are there: those of the systems and those that somebody came across.
func (c *checker) recorded(floating geometry.Floating) []there {
	var result []there
	for _, system := range c.g.Systems {
		for _, s := range system.Segments {
			if s.State != building.Planned && s.State != building.Removed {
				list, _, rough := c.stretches(s, floating)
				result = append(result, there{s.ID, []string{nodeOfPort(s.From), nodeOfPort(s.To)}, list, rough})
			}
		}
	}
	// found lines are not part of the derived geometry; they are placed for this look only
	shape, placed := *c.g, *c.r
	placed.Geometry = &shape
	board.Attach(c.b, &placed)
	for _, f := range shape.Found {
		var list, rough []stretch
		for i, p := range f.Points {
			// a stretch between two places on one wall; a place alone counts as itself
			next := p
			if p.Joined && i+1 < len(f.Points) {
				next = f.Points[i+1]
			} else if i > 0 && f.Points[i-1].Joined {
				continue
			}
			heights := [][2]float64{{p.P[2], next.P[2]}}
			if !p.HeightKnown || !next.HeightKnown { // somewhere on the vertical: look at all of it
				heights = nil
				for z := min(p.Floor, next.Floor); z <= max(p.Top, next.Top); z += close {
					heights = append(heights, [2]float64{z, z})
				}
			}
			for _, h := range heights {
				piece := straight(geometry.Point3{p.P[0], p.P[1], h[0]}, geometry.Point3{next.P[0], next.P[1], h[1]}, false, 50)
				from, to := floating.Of(p.Room), floating.Of(next.Room)
				pieces := c.between(piece, from, to)
				if list = append(list, pieces...); len(pieces) == 0 {
					rough = append(rough, c.somewhere(piece, from, to)...)
				}
			}
		}
		result = append(result, there{id: f.ID, stretches: list, rough: rough})
	}
	if c.g.Site != nil {
		for _, f := range c.g.Site.Found {
			var list []stretch
			for i := range f.Spots {
				list = append(list, straight(f.Spots[i], f.Spots[min(i+1, len(f.Spots)-1)], true, 100))
			}
			result = append(result, there{id: f.ID, stretches: list})
		}
	}
	return result
}

// gapTo3 is how far a planned line stays from another, and how much of that nobody can be sure of. A found line in the
// garden is also one in a room, so the nearest of all counts.
func (c *checker) gapTo3(planned []stretch, o there) (gap, spare float64) {
	gap = math.Inf(1)
	for _, p := range planned {
		if c.Err() != nil {
			return gap, spare
		}
		for _, x := range o.stretches {
			flat, slack := p.out || x.out, 0.0
			if flat {
				slack = min(unsure, max(p.sigma, x.sigma))
			} else if p.floor != x.floor {
				continue
			}
			if !p.box.near(x.box, close+slack, flat) {
				continue
			}
			a, b, d, e := p.a, p.b, x.a, x.b
			if flat {
				a[2], b[2], d[2], e[2] = 0, 0, 0, 0
			}
			if g := shortest(a, b, d, e); g-slack < gap-spare {
				gap, spare = g, slack
			}
		}
	}
	return gap, spare
}

// mayMeet tells whether a planned line passes, seen from above, where another one goes up or down and nobody knows how high.
func mayMeet(planned []stretch, o there) bool {
	for _, p := range planned {
		for _, x := range o.rough {
			if (p.out || p.floor == x.floor) && p.box.near(x.box, close, p.out) {
				a, b, d, e := p.a, p.b, x.a, x.b
				a[2], b[2], d[2], e[2] = 0, 0, 0, 0
				if shortest(a, b, d, e) < close {
					return true
				}
			}
		}
	}
	return false
}

// planned looks at what planned lines would run into: recorded and found lines, openings, structural members and trees.
func (c *checker) planned() {
	var planned []*geometry.Segment
	for _, system := range c.g.Systems {
		for _, s := range system.Segments {
			if s.State == building.Planned {
				planned = append(planned, s)
			}
		}
	}
	if len(planned) == 0 {
		return
	}
	floating := c.g.Floating()
	others := c.recorded(floating)
	for _, s := range planned {
		ends := []string{nodeOfPort(s.From), nodeOfPort(s.To)}
		list, unchecked, _ := c.stretches(s, floating)
		for _, storey := range unchecked {
			c.add(newFinding("planned_not_checked", []string{s.ID, storey}))
		}
		found := map[string]bool{}
		for _, o := range others {
			if c.Err() != nil {
				return
			}
			// lines that meet at a device or a box are meant to
			if found[o.id] || slices.ContainsFunc(o.ends, func(end string) bool { return slices.Contains(ends, end) }) {
				continue
			}
			gap, spare := c.gapTo3(list, o)
			rule := ""
			switch {
			case gap-spare <= touching:
				rule = "planned_crosses_line"
			case gap-spare < close:
				rule = "planned_near_line"
			case mayMeet(list, o):
				rule = "planned_may_meet"
			default:
				continue
			}
			found[o.id] = true
			if rule != "planned_near_line" {
				c.add(newFinding(rule, []string{s.ID, o.id}))
			} else {
				value := plane.R1(gap)
				c.add(newFinding(rule, []string{s.ID, o.id}, number(value)).with(value, "mm"))
			}
		}
		for _, o := range c.g.Openings {
			if o.State != building.Removed {
				box := boxOf(append(o.QuadInside[:], o.QuadOutside[:]...)...)
				if c.runsInto(list, floating.Of(o.ID), box, func(at geometry.Point3) bool { return inOpening(at, o) }) {
					c.add(newFinding("planned_at_opening", []string{s.ID, o.ID}))
				}
			}
		}
		for _, e := range c.g.Elements {
			if e.State == building.Removed || e.State == building.Planned || !structural(e.Type) || len(e.Solids) == 0 {
				continue
			}
			var corners []geometry.Point3
			for _, x := range e.Solids {
				corners = append(append(corners, x.Bottom...), x.Top...)
			}
			if c.runsInto(list, floating.Of(e.ID), boxOf(corners...), func(at geometry.Point3) bool { return inSolid(at, e.Solids) }) {
				c.add(newFinding("planned_at_member", []string{s.ID, e.ID}))
			}
		}
		c.underTree(s)
	}
}

// runsInto looks at the places of a line that lie in the box around something, and only at those. Floor is from where the
// heights of the box count, as for a stretch.
func (c *checker) runsInto(list []stretch, floor string, box box3, inside func(geometry.Point3) bool) bool {
	for _, p := range list {
		if c.Err() != nil || p.floor != floor || !p.box.near(box, 0, false) {
			continue
		}
		from, to := 0.0, 1.0
		for i := range p.a {
			if d := p.b[i] - p.a[i]; d != 0 {
				u, v := (box.low[i]-p.a[i])/d, (box.high[i]-p.a[i])/d
				from, to = max(from, min(u, v)), min(to, max(u, v))
			}
		}
		if from > to {
			continue
		}
		n := max(1, int(min(400, math.Ceil((to-from)*plane.Dist3(p.a, p.b)/sampled))))
		for j := range n + 1 {
			t := from + (to-from)*float64(j)/float64(n)
			if inside(geometry.Point3{p.a[0] + t*(p.b[0]-p.a[0]), p.a[1] + t*(p.b[1]-p.a[1]), p.a[2] + t*(p.b[2]-p.a[2])}) {
				return true
			}
		}
	}
	return false
}

// shortest is the shortest distance between two straight pieces.
func shortest(a, b, c, d geometry.Point3) float64 {
	var u, v, w [3]float64
	for i := range u {
		u[i], v[i], w[i] = b[i]-a[i], d[i]-c[i], a[i]-c[i]
	}
	dot := func(x, y [3]float64) float64 { return x[0]*y[0] + x[1]*y[1] + x[2]*y[2] }
	uu, uv, vv, uw, vw := dot(u, u), dot(u, v), dot(v, v), dot(u, w), dot(v, w)
	clamp := func(x float64) float64 { return max(0, min(1, x)) }
	s, t := 0.0, 0.0
	if det := uu*vv - uv*uv; det > 1e-9*uu*vv {
		s = clamp((uv*vw - vv*uw) / det)
	}
	if vv > 0 {
		t = (uv*s + vw) / vv
	}
	// an end of the second piece is the nearest: look again for the place on the first
	if clamped := clamp(t); clamped != t || vv == 0 {
		t = clamped
		if uu > 0 {
			s = clamp((t*uv - uw) / uu)
		}
	}
	var p, q geometry.Point3
	for i := range p {
		p[i], q[i] = a[i]+s*u[i], c[i]+t*v[i]
	}
	return plane.Dist3(p, q)
}

func (c *checker) underTree(s *geometry.Segment) {
	if c.g.Site == nil {
		return
	}
	parts, _ := outside(s)
	for _, o := range c.g.Site.Objects {
		if o.Type != "site:tree" || o.State == building.Removed {
			continue
		}
		gap := math.Inf(1)
		for _, p := range parts {
			gap = min(gap, plane.SegmentDistance(o.Position.Plan(), p[0], p[1]))
		}
		if gap < o.Size[0]/2 {
			value := plane.R1(gap)
			c.add(newFinding("planned_under_tree", []string{s.ID, o.ID}, number(value)).with(value, "mm"))
		}
	}
}

func nodeOfPort(end string) string {
	node, _, _ := strings.Cut(end, "/")
	return node
}

// inOpening tells whether a place lies in the hole of a window or door, between its two faces.
func inOpening(at geometry.Point3, o *geometry.Opening) bool {
	low, high := math.Inf(1), math.Inf(-1)
	ring := plane.Ring{}
	corners := func(quad [4]geometry.Point3) (a, b plane.P2) {
		a = quad[0].Plan()
		for _, p := range quad {
			low, high = min(low, p[2]), max(high, p[2])
			if plane.Dist(a, p.Plan()) > plane.Dist(a, b) || b == (plane.P2{}) {
				b = p.Plan()
			}
		}
		return a, b
	}
	a, b := corners(o.QuadInside)
	c, d := corners(o.QuadOutside)
	if plane.Dist(a, c) > plane.Dist(a, d) {
		c, d = d, c
	}
	ring = append(ring, a, b, d, c)
	return at[2] > low && at[2] < high && ring.Contains(at.Plan())
}

func structural(kind string) bool {
	switch kind {
	case "core:beam", "core:boxed_beam", "core:joists", "core:rafter", "core:purlin", "core:collar_tie", "core:wall_plate",
		"core:trimmer", "core:ring_beam", "core:lintel", "core:upstand_beam", "core:post", "core:brace":
		return true
	}
	return false
}

func inSolid(at geometry.Point3, solids []geometry.Solid) bool {
	for _, s := range solids {
		low, high := math.Inf(1), math.Inf(-1)
		var ring plane.Ring
		for _, p := range s.Bottom {
			ring = append(ring, p.Plan())
			low = min(low, p[2])
		}
		for _, p := range s.Top {
			high = max(high, p[2])
		}
		if at[2] > low && at[2] < high && ring.Contains(at.Plan()) {
			return true
		}
	}
	return false
}
