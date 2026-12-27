package check

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	doorway   = 300.0     // mm that stay free in front of an opening
	tight     = 20.0      // mm that furniture may share, for measures that are not exact
	maxPairs  = 5_000_000 // solids that are compared; a stranger could otherwise keep a server busy
	maxWork   = 2e8       // corners that are looked at to see how deep leaning bodies are in each other, for all of a building
	underDoor = 30.0      // mm; what is lower does not stop a door
)

// part is a solid with its box, which is quicker to compare.
type part struct {
	plan      plane.Ring
	from, to  plane.P2
	low, high float64
	leans     *plane.Convex // the body itself, when it does not stand upright between two level ends
	around    *plane.Convex // of an upright one, once somebody has asked for it
	dents     bool          // the plan has some
	// pieces are those of an upright one with dents, once somebody has asked for them.
	pieces []plane.Convex
}

type standing struct {
	id, room string
	free     bool
	parts    []part
	from, to plane.P2

	low, high float64
}

// partOf looks at a solid from above. One that leans or has a sloping top is more than its plan and its heights.
func partOf(s geometry.Solid) (p part, ok bool) {
	p = part{plan: solidPlan(s), low: math.Inf(1), high: math.Inf(-1)}
	if len(p.plan) < 3 {
		return p, false
	}
	upright := len(s.Bottom) == len(s.Top)
	for i, q := range s.Bottom {
		p.low, p.high = min(p.low, q[2]), max(p.high, q[2])
		upright = upright && plane.R1(q[2]-s.Bottom[0][2]) == 0 && plane.R1(plane.Dist(q.Plan(), s.Top[i].Plan())) <= 0.1
	}
	for _, q := range s.Top {
		p.low, p.high = min(p.low, q[2]), max(p.high, q[2])
		upright = upright && plane.R1(q[2]-s.Top[0][2]) == 0
	}
	if !upright {
		around := plane.Around(s.Bottom, s.Top)
		p.leans = &around
	} else if ring := plane.PlanRing(s.Top); len(ring) > 4 && ring.Simple() && math.Abs(p.plan.DoubleArea())-math.Abs(ring.DoubleArea()) > 2 { // it goes around a corner
		p.plan, p.dents = ring, true
	}
	p.from, p.to = p.plan.Bounds()
	return p, true
}

// body is what a part takes up.
func (p *part) body() *plane.Convex {
	if p.leans != nil {
		return p.leans
	}
	if p.around != nil {
		return p.around
	}
	hull, bottom, top := plane.Hull(p.plan...).Outline(), []geometry.Point3{}, []geometry.Point3{}
	for _, q := range hull {
		bottom, top = append(bottom, q.At(p.low)), append(top, q.At(p.high))
	}
	x := plane.Around(bottom, top)
	p.around = &x
	return p.around
}

// inside is how deep two bodies are in each other. When the building has asked for too much of it, the answer is that
// they are, as if both were as large as the boxes around them: too many findings are better than none.
func (c *checker) inside(a, b *plane.Convex) float64 {
	if c.work += a.Work(b); c.work > maxWork {
		return math.Inf(1)
	}
	return a.Inside(b)
}

// within is how deep a body is in the pieces of one that goes around a corner, so that what leans in its dent is not in it.
// Each piece alone says too little, and together they say rather too much.
func (c *checker) within(p, around *part) (depth float64) {
	if !around.dents || p.leans == nil {
		return math.Inf(1)
	}
	if around.pieces == nil {
		var bottom, top []geometry.Point3
		for _, q := range around.plan {
			bottom, top = append(bottom, q.At(around.low)), append(top, q.At(around.high))
		}
		around.pieces, _ = c.Convex(bottom, top) // all around it when it cannot be taken apart, so nothing is overlooked
	}
	if len(around.pieces) == 0 {
		return math.Inf(1)
	}
	for i := range around.pieces {
		depth += max(0, c.inside(p.leans, &around.pieces[i]))
	}
	return depth
}

// solidPlan is the plan of a solid; its rings can lie beside each other.
func solidPlan(s geometry.Solid) plane.Ring {
	return plane.Hull(append(plane.PlanRing(s.Bottom), plane.PlanRing(s.Top)...)...).Outline()
}

func apart(a0, a1, b0, b1 plane.P2) bool {
	return a1[0] <= b0[0] || b1[0] <= a0[0] || a1[1] <= b0[1] || b1[1] <= a0[1]
}

// freeObjects looks for free objects that block a door or stand in something else.
func (c *checker) freeObjects() {
	rooms := map[string][]standing{}
	for _, e := range c.g.Elements {
		if e.Room == nil || e.On != nil || e.State == building.Removed || e.Type == "core:ceiling_void" || e.Type == geometry.NicheType {
			continue
		}
		x := standing{id: e.ID, room: *e.Room, free: e.Object != "", from: plane.P2{math.Inf(1), math.Inf(1)}, to: plane.P2{math.Inf(-1), math.Inf(-1)}, low: math.Inf(1), high: math.Inf(-1)}
		for _, s := range slices.Concat(e.Solids, c.g.ObjectSolids(e)) {
			if c.Stopped() {
				return
			}
			p, ok := partOf(s)
			if !ok {
				continue
			}
			x.low, x.high = min(x.low, p.low), max(x.high, p.high)
			for i := range 2 {
				x.from[i], x.to[i] = min(x.from[i], p.from[i]), max(x.to[i], p.to[i])
			}
			x.parts = append(x.parts, p)
		}
		rooms[*e.Room] = append(rooms[*e.Room], x)
	}
	for _, o := range c.g.Openings {
		if o.Type == "core:window" || o.State == building.Removed {
			continue
		}
		for side, room := range o.Rooms {
			if room == nil {
				continue
			}
			for _, x := range rooms[*room] {
				if x.free {
					c.At(x.id)
					c.blocked(o, side, *room, x)
				}
			}
		}
	}
	pairs := 0
	compare := func(a, b *standing) bool {
		if !a.free && !b.free || apart(a.from, a.to, b.from, b.to) || min(a.high, b.high) <= max(a.low, b.low) {
			return true
		}
		if pairs += len(a.parts) * len(b.parts); pairs > maxPairs {
			return false
		}
		if inside := c.overlap(a, b); inside > tight {
			value := math.RoundToEven(inside)
			c.add(newFinding("objects_overlap", []string{a.id, b.id}, number(value), b.id).with(value, "mm"))
		}
		return true
	}
	var all []*standing
	for _, r := range c.g.Rooms {
		list := rooms[r.ID]
		for i := range list {
			all = append(all, &list[i])
			c.At(list[i].id)
			for k := range list[i+1:] {
				if c.Err() != nil || !compare(&list[i], &list[i+1+k]) {
					return
				}
			}
		}
	}
	// what reaches through a ceiling or floor meets things of the rooms there
	reaches := make([]bool, len(all))
	for i, a := range all {
		low, high := heights(c.rooms[a.room])
		reaches[i] = a.free && (a.high > high+tight || a.low < low-tight)
		if !reaches[i] {
			continue
		}
		c.At(a.id)
		for k, b := range all {
			if a.room == b.room || k < i && reaches[k] || c.floats(a.room) != c.floats(b.room) {
				continue
			}
			if c.Err() != nil || !compare(a, b) {
				return
			}
		}
	}
}

// heights are the lowest place of the floor of a room and the highest of its ceiling.
func heights(r *geometry.Room) (low, high float64) {
	low, high = math.Inf(-1), math.Inf(1)
	if r.Floor != nil && len(r.Floor.Facets) > 0 {
		low = boxOf(slices.Concat(r.Floor.Facets...)...).low[2]
	}
	if r.Ceiling != nil && len(r.Ceiling.Facets) > 0 {
		high = boxOf(slices.Concat(r.Ceiling.Facets...)...).high[2]
	}
	return low, high
}

// overlap is how deep two objects are inside each other, 0 when they only touch.
func (c *checker) overlap(a, b *standing) float64 {
	deepest := 0.0
	for i := range a.parts {
		p := &a.parts[i]
		for k := range b.parts {
			q := &b.parts[k]
			// quickest first: how deep they are at most
			depth := min(p.high, q.high) - max(p.low, q.low)
			for n := range 2 {
				depth = min(depth, min(p.to[n], q.to[n])-max(p.from[n], q.from[n]))
			}
			if depth <= max(deepest, 0) {
				continue
			}
			if c.Stopped() {
				return 0
			}
			if depth = min(depth, c.shared(p, q)); depth <= deepest {
				continue
			}
			if p.leans != nil || q.leans != nil { // the box around it says too much
				depth = min(depth, c.inside(p.body(), q.body()), c.within(p, q), c.within(q, p))
			}
			deepest = max(deepest, depth)
		}
	}
	return deepest
}

// shared is how wide the widest piece is that two parts have in common, seen from above.
func (c *checker) shared(p, q *part) (width float64) {
	// of a square this is its side; of a long strip twice its width, so its box counts too
	if !p.dents && !q.dents {
		if ring := plane.Clip(p.plan, q.plan); len(ring) > 0 && ring.Perimeter() > 0 {
			return min(2*math.Abs(ring.DoubleArea())/ring.Perimeter(), narrow(ring))
		}
		return 0
	}
	for _, piece := range c.Parts(c.Intersection(plane.Polygon(p.plan), plane.Polygon(q.plan))) {
		outline := piece.Outline()
		if around := outline.Perimeter(); around > 0 {
			width = max(width, min(4*piece.Area()/around, narrow(outline)))
		}
	}
	return width
}

// narrow is the shorter side of the box around a ring.
func narrow(r plane.Ring) float64 {
	low, high := r.Bounds()
	return min(high[0]-low[0], high[1]-low[1])
}

// blocked reports an object in front of an opening or in the way of its leaf.
func (c *checker) blocked(o *geometry.Opening, side int, room string, x standing) {
	quad := o.QuadInside
	if side == 1 {
		quad = o.QuadOutside
	}
	a, b := quad[0].Plan(), quad[1].Plan()
	width := plane.Dist(a, b)
	if width < 1 || c.rooms[room] == nil {
		return
	}
	u := plane.Unit(a, b)
	n := plane.Left(u)
	if !c.rooms[room].Polygon.Contains(plane.Mid(a, b).Add(50, n)) {
		n = plane.P2{-n[0], -n[1]}
	}
	free := c.Sound(plane.Ring{a, b, b.Add(doorway, n), a.Add(doorway, n)})
	if o.Swing != nil && *o.Swing == side && o.Hinge != nil && len(o.Sashes) == 0 {
		hinge, along := a, u
		if *o.Hinge == 1 {
			hinge, along = b, plane.P2{-u[0], -u[1]}
		}
		leaf := plane.Ring{hinge}
		for k := range 9 {
			sin, cos := math.Sincos(float64(k) * math.Pi / 16)
			leaf = append(leaf, hinge.Add(width*cos, along).Add(width*sin, n))
		}
		free = c.Union(free, c.Sound(leaf))
	}
	blockedFrom, blockedTo := math.Inf(1), math.Inf(-1)
	for _, p := range x.parts {
		if p.high < quad[0][2]+underDoor || p.low > quad[3][2] {
			continue
		}
		for _, piece := range c.Parts(c.Intersection(free, plane.Polygon(p.plan))) {
			if piece.Area() < 1000 {
				continue
			}
			for _, q := range piece.Outline() {
				d := q.Sub(a).Dot(u)
				blockedFrom, blockedTo = min(blockedFrom, d), max(blockedTo, d)
			}
		}
	}
	if value := math.RoundToEven(blockedTo - blockedFrom); value > tight {
		f := newFinding("object_blocks_door", []string{x.id, o.ID}, o.ID, number(value)).with(value, "mm")
		if text, ok := c.withoutSill(o, value); ok {
			f.say(text)
		}
		c.add(f)
	}
}
