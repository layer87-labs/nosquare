package check

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Distances at which a planned line is worth a second look. They are not taken from any standard and say nothing about
// what is allowed; they only decide what is pointed out. They count between the surfaces of two lines, or from the middle
// of one whose size nobody has recorded.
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
	size  [2]float64 // how wide and how high the line itself is, 0 where nobody has said so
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

const far = 1e5 // mm: farther than any house is high

// sideways is how far a stretch goes as seen from above.
func (s stretch) sideways() float64 { return plane.Dist(s.a.Plan(), s.b.Plan()) }

// between is a stretch whose ends count from two floors, "" where the height is known. Of a line that goes straight up or
// down to a storey of unknown height is known on which side of its ends it runs; of any other one not even that, and it
// is no stretch at all. below and above are the levels of its two ends.
func (c *checker) between(s stretch, from, to string, below, above int) []stretch {
	switch {
	case from == to:
		s.floor = from
		return []stretch{s}
	case s.out: // looked at in plan only
		s.floor = unsaid
		return []stretch{s}
	case from != "" && to != "" || s.sideways() > steep:
		return nil
	case from != "":
		s.a, s.b, to, below, above = s.b, s.a, from, above, below
	}
	at := above
	low, high := math.Inf(-1), math.Inf(1) // the known storeys below and above
	for i, x := range c.g.Storeys {
		if v := x.Elevation.Value; v != nil && i < at {
			low = max(low, *v)
		} else if v != nil && i > at {
			high = min(high, *v)
		}
	}
	end, begin := s.b, s.a // as far as the next known storey, and from beyond the floor of the unknown one
	if below < at {
		end[2], begin[2] = max(s.a[2], min(high, s.a[2]+far)), s.b[2]-far
	} else {
		end[2], begin[2] = min(s.a[2], max(low, s.a[2]-far)), s.b[2]+far
	}
	near, beyond := straight(s.a, end, false, s.sigma), straight(begin, s.b, false, s.sigma)
	beyond.floor = to
	return []stretch{near, beyond}
}

// levels are the storeys, counted from the bottom, that something belongs to: also what hangs on the roof above one.
func levels(g *geometry.Geometry) map[string]int {
	at := map[string]int{}
	for i, s := range g.Storeys {
		at[s.ID] = i
	}
	result := map[string]int{}
	add := func(id, storey string) {
		if i, ok := at[storey]; ok {
			result[id] = i
		}
	}
	for _, p := range g.Points {
		if p.Storey != nil {
			add(p.ID, *p.Storey)
		}
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			add(n.ID, n.Storey)
		}
	}
	return result
}

// level is the storey of one point of a line, counted from the bottom. Outside a height is all there is to go by.
func (c *checker) level(id, floor string, z float64) int {
	if i, ok := c.levels[id]; ok {
		return i
	}
	result := -1
	for i, s := range c.g.Storeys {
		if s.ID == floor {
			return i
		}
		if v := s.Elevation.Value; v != nil && (*v <= z || result < 0) {
			result = i
		}
	}
	return max(result, 0)
}

// passed are the storeys without a height that a stretch goes past between two levels, apart from those that its ends
// count from. A line that ends on the roof has passed the storey below it.
func (c *checker) passed(low, high int, from, to string) (result []string) {
	for i, s := range c.g.Storeys {
		if i >= min(low, high) && i <= max(low, high) && s.Elevation.Value == nil && s.ID != from && s.ID != to {
			result = append(result, s.ID)
		}
	}
	return result
}

// somewhere is where a stretch that does not go straight up can pass on its way to a storey without a height: known in
// plan, but only roughly in height. The box says how far up and down. from and to are as for between.
func (c *checker) somewhere(s stretch, from, to string, low, high int) (result []stretch) {
	if from != "" && to != "" {
		if low > high {
			s.a, s.b, from, to, low, high = s.b, s.a, to, from, high, low
		}
		result = append(result, s.within(from, s.a[2], math.Inf(1)), s.within(to, math.Inf(-1), s.b[2]))
		for _, x := range c.g.Storeys[low+1 : max(high, low+1)] { // from the lowest known one on its way
			if x.Elevation.Value != nil {
				return append(result, s.within("", *x.Elevation.Value, math.Inf(1)))
			}
		}
		return result
	}
	// the same limits in height as for one that goes straight up
	up := s
	up.b[0], up.b[1] = s.a[0], s.a[1]
	for _, x := range c.between(up, from, to, low, high) {
		result = append(result, s.within(x.floor, x.box.low[2], x.box.high[2]))
	}
	return result
}

// within is a stretch known in plan, of which only is known between which heights it lies.
func (s stretch) within(floor string, low, high float64) stretch {
	s.floor, s.box.low[2], s.box.high[2] = floor, low, high
	return s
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

// stretches are the pieces of a line that can be compared with others. Rough is where it passes at a height that nobody
// knows. Unchecked are the storeys on the way of a planned line on which nobody can compare it with anything; there
// rough says nothing more.
func (c *checker) stretches(s *geometry.Segment, floating geometry.Floating) (result, rough []stretch, unchecked []string) {
	floors := floating.Along(s)
	ground := len(s.Ground) == len(s.Polyline)
	level := func(i int) int {
		id := ""
		switch {
		case i == 0:
			id = nodeOfPort(s.From)
		case i == len(s.Polyline)-1:
			id = nodeOfPort(s.To)
		case i < len(s.Points) && s.Points[i] != nil:
			id = *s.Points[i]
		}
		return c.level(id, floors[i], s.Polyline[i][2])
	}
	unsaidOn := func(storeys ...string) {
		for _, storey := range storeys {
			if storey != "" && !slices.Contains(unchecked, storey) {
				unchecked = append(unchecked, storey)
			}
		}
	}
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
		whole.size = thick(s, whole)
		from, to, low, high := floors[i], floors[i+1], level(i), level(i+1)
		pieces := c.between(whole, from, to, low, high)
		result = append(result, pieces...)
		if out {
			continue
		}
		planned := s.State == building.Planned
		switch {
		case len(pieces) == 0 && planned:
			unsaidOn(from, to)
		case len(pieces) == 0 || from != to && whole.sideways() > close:
			rough = append(rough, c.somewhere(whole, from, to, low, high)...)
		}
		for _, storey := range c.passed(low, high, from, to) {
			if whole.sideways() <= close { // straight up through all of it
				through := whole
				for k := range 2 {
					through.a[k] = (whole.a[k] + whole.b[k]) / 2
					through.b[k] = through.a[k]
				}
				through.a[2], through.b[2] = -far, far
				x := straight(through.a, through.b, false, sigma)
				x.size, x.floor = whole.size, storey
				result = append(result, x)
			} else if planned {
				unsaidOn(storey)
			} else {
				rough = append(rough, whole.within(storey, math.Inf(-1), math.Inf(1)))
			}
		}
	}
	return result, rough, unchecked
}

// thick is how wide and how high a stretch of a line is: its diameter, or width and height. Of one with a width and a
// height that goes up nobody knows which way it is turned.
func thick(s *geometry.Segment, x stretch) (size [2]float64) {
	sizes, _ := s.Size.([]any)
	for i := range min(len(sizes), 2) {
		if v, ok := sizes[i].(float64); ok && v > 0 {
			size[i] = v
		}
	}
	if size[1] == 0 {
		size[1] = size[0]
	} else if x.sideways() < math.Abs(x.b[2]-x.a[2]) {
		size[0] = max(size[0], size[1])
		size[1] = size[0]
	}
	return size
}

// recorded are the lines that are there: those of the systems and those that somebody came across.
func (c *checker) recorded(floating geometry.Floating) []there {
	var result []there
	for _, system := range c.g.Systems {
		for _, s := range system.Segments {
			if s.State != building.Planned && s.State != building.Removed {
				list, rough, _ := c.stretches(s, floating)
				result = append(result, there{s.ID, []string{nodeOfPort(s.From), nodeOfPort(s.To)}, list, rough})
			}
		}
	}
	// found lines are not part of the derived geometry; they are placed for this look only
	shape, placed := *c.g, *c.r
	placed.Geometry = &shape
	board.Attach(c.b, &placed)
	for _, f := range shape.Found {
		var list []stretch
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
				piece.floor = floating.Of(p.Room) // both places lie in the same room
				list = append(list, piece)
			}
		}
		result = append(result, there{id: f.ID, stretches: list})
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

// placeOf is the place in the middle between two others, on the way of a planned line.
func (c *checker) placeOf(p, q geometry.Point3, floor string, high bool) *Place {
	at := &Place{Storey: floor, High: high}
	for i := range at.At {
		at.At[i] = (p[i] + q[i]) / 2
	}
	if floor == unsaid {
		at.Storey = ""
	} else if floor == "" && high && len(c.g.Storeys) > 0 {
		at.Storey = c.g.Storeys[c.level("", unsaid, at.At[2])].ID
	}
	return at
}

// gapTo3 is how far a planned line stays from another, and how much of that nobody can be sure of. A found line in the
// garden is also one in a room, so the nearest of all counts.
func (c *checker) gapTo3(planned []stretch, o there) (gap, spare float64, at *Place) {
	gap = math.Inf(1)
	for _, p := range planned {
		if c.Err() != nil {
			return gap, spare, at
		}
		for _, x := range o.stretches {
			flat, slack := p.out || x.out, 0.0
			if flat {
				slack = min(unsure, max(p.sigma, x.sigma))
			} else if p.floor != x.floor {
				continue
			}
			wide, high := (p.size[0]+x.size[0])/2, (p.size[1]+x.size[1])/2
			if !p.box.near(x.box, close+slack+max(wide, high), flat) {
				continue
			}
			a, b, d, e := p.a, p.b, x.a, x.b
			if flat {
				a[2], b[2], d[2], e[2] = 0, 0, 0, 0
			}
			if g := free(a, b, d, e, wide, high); g-slack < gap-spare {
				gap, spare = g, slack
				floor := p.floor
				if flat {
					floor = unsaid
				}
				one, other := nearest(a, b, d, e)
				at = c.placeOf(one, other, floor, !flat)
			}
		}
	}
	return gap, spare, at
}

// mayMeet tells where two lines pass each other, seen from above, where nobody knows how high at least one of them is.
// It is nil when they do not.
func (c *checker) mayMeet(planned, there []stretch) *Place {
	for _, p := range planned {
		for _, x := range there {
			flat, reach := p.out || x.out, close+(max(p.size[0], p.size[1])+max(x.size[0], x.size[1]))/2
			if flat {
				reach += min(unsure, max(p.sigma, x.sigma))
			}
			if (flat || p.floor == x.floor) && p.box.near(x.box, reach, flat) {
				a, b, d, e := p.a, p.b, x.a, x.b
				a[2], b[2], d[2], e[2] = 0, 0, 0, 0
				if shortest(a, b, d, e) < reach {
					floor := p.floor
					if flat || floor == "" {
						floor = unsaid
					}
					one, other := nearest(a, b, d, e)
					return c.placeOf(one, other, floor, false)
				}
			}
		}
	}
	return nil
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
	c.levels = levels(c.g)
	others := c.recorded(floating)
	for _, s := range planned {
		ends := []string{nodeOfPort(s.From), nodeOfPort(s.To)}
		list, rough, unchecked := c.stretches(s, floating)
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
			gap, spare, at := c.gapTo3(list, o)
			rule := ""
			switch {
			case gap-spare <= touching:
				rule = "planned_crosses_line"
			case gap-spare < close:
				rule = "planned_near_line"
			default:
				if at = cmp.Or(c.mayMeet(list, o.rough), c.mayMeet(rough, o.stretches), c.mayMeet(rough, o.rough)); at == nil {
					continue
				}
				rule = "planned_may_meet"
			}
			found[o.id] = true
			f := newFinding(rule, []string{s.ID, o.id})
			if rule == "planned_near_line" {
				value := plane.R1(gap)
				f = newFinding(rule, []string{s.ID, o.id}, number(value)).with(value, "mm")
			}
			if at != nil && !slices.Contains(s.Storeys, at.Storey) { // the plan of that storey does not show the planned line
				at.Storey = ""
			}
			f.Place = at
			c.add(f)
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

// free is what is left between the surfaces of two straight lines that are together so wide and so high from the middle, 0
// where one runs into the other.
func free(a, b, c, d geometry.Point3, wide, high float64) float64 {
	p, q := nearest(a, b, c, d)
	if wide == high {
		return max(0, plane.Dist3(p, q)-wide)
	}
	return math.Hypot(max(0, plane.Dist(p.Plan(), q.Plan())-wide), max(0, math.Abs(p[2]-q[2])-high))
}

// shortest is the shortest distance between two straight pieces.
func shortest(a, b, c, d geometry.Point3) float64 { return plane.Dist3(nearest(a, b, c, d)) }

// nearest are the places where two straight pieces come closest to each other.
func nearest(a, b, c, d geometry.Point3) (p, q geometry.Point3) {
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
	for i := range p {
		p[i], q[i] = a[i]+s*u[i], c[i]+t*v[i]
	}
	return p, q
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
