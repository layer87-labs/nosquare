package check

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/network"
)

func (c *checker) networks() {
	for _, system := range c.b.Systems {
		for _, s := range system.Segments {
			if _, whole := geometry.Sizes(s.Props["core.size"]); !whole && s.State != building.Removed {
				c.add(newFinding("line_size_unreadable", []string{s.ID}))
			}
			for _, end := range []string{nodeOfPort(s.From), nodeOfPort(s.To)} {
				if n := c.b.Node(end); n != nil && n.Type == geometry.ChamberType && n.State == building.Removed && s.State != building.Removed {
					c.add(newFinding("line_at_removed_shaft", []string{s.ID, n.ID}, n.ID))
				}
			}
		}
	}
	c.stepsTwice()
	outside := map[string]bool{}
	for _, s := range c.g.Systems {
		for _, n := range s.Nodes {
			outside[n.ID] = c.b.Registry.Outdoor(n.Type)
		}
	}
	var outlines []plane.Ring
	for _, s := range c.g.Storeys {
		if len(s.Outline) > 0 {
			outlines = append(append(outlines, s.Outline), s.OutlineParts...)
		}
	}
	inBuilding := func(p geometry.Point3) bool {
		return slices.ContainsFunc(outlines, func(r plane.Ring) bool {
			if r.Contains(p.Plan()) {
				return true
			}
			_, distance := r.Nearest(p.Plan())
			return distance < 1
		})
	}
	for _, s := range c.g.Systems {
		if lost := network.Unconnected(s); len(lost) > 0 && !c.torn(s) {
			c.measured("network_disconnected", float64(len(lost)), "", s.ID)
		}
		for _, x := range s.Segments {
			from, _, _ := strings.Cut(x.From, "/")
			to, _, _ := strings.Cut(x.To, "/")
			if outside[from] || outside[to] {
				continue
			}
			if x.Ground == nil && !c.g.Lacks(geometry.OutlinesStep) && slices.ContainsFunc(x.Polyline, func(p geometry.Point3) bool { return !inBuilding(p) }) {
				c.add(newFinding("outside_building", []string{x.ID}))
			}
		}
	}
}

// box is the space something takes up.
type box struct {
	id, room  string
	plan      plane.Ring
	low, high float64
	parts     []plane.Ring // of a free object; plan is their hull
	solids    []geometry.Solid
}

// fixtures have to stay between floor, ceiling and walls of their room.
func (c *checker) fixtures() {
	for _, f := range append(c.devices(), c.furniture()...) {
		r := c.rooms[f.room]
		shape := plane.Polygon(f.plan)
		if r == nil || shape.Empty() {
			continue
		}
		through := func(surface string, value, tolerance float64) {
			if value > tolerance {
				value = math.RoundToEven(value)
				c.add(newFinding("fixture_through_surface", []string{f.id, surface}, number(value), i18n.M(surface)).with(value, ""))
			}
		}
		c.At(f.id)
		over, above := c.throughCeiling(r, f)
		if above { // stands on the roof above
			continue
		}
		through("ceiling", over, tight)
		through("floor", c.throughFloor(r, f), tight)
		outside := shape.Deviation(c.Intersection(shape, plane.Polygon(r.Polygon)))
		if len(f.parts) > 0 && outside > 60 { // the hull may reach around a corner of the room, its parts do not
			outside = 0
			for _, p := range f.parts {
				part := plane.Polygon(p)
				outside = max(outside, part.Deviation(c.Intersection(part, plane.Polygon(r.Polygon))))
			}
		}
		through("walls", outside, 60)
	}
}

func (c *checker) devices() []box {
	var result []box
	for _, s := range c.g.Systems {
		for _, n := range s.Nodes {
			if n.Hidden || n.Mount == "inline" || n.Surface != nil || n.Element != nil || max(n.Size[0], n.Size[1], n.Size[2]) < 300 ||
				c.b.Registry.Outdoor(n.Type) {
				continue
			}
			if x := n.Body(); x != nil {
				result = append(result, box{id: n.ID, room: n.Room, plan: plane.PlanRing(x.Bottom), low: x.Bottom[0][2], high: x.Top[0][2], solids: []geometry.Solid{*x}})
			}
		}
	}
	return result
}

func (c *checker) furniture() []box {
	var result []box
	for _, e := range c.g.Elements {
		t, _ := c.b.Registry.Type(e.Type)
		if t.IFC == "IfcColumn" || t.IFC == "IfcBeam" || t.IFC == "IfcChimney" {
			continue // structure stands in walls and runs through ceilings on purpose
		}
		source := c.b.Element(e.ID)
		if e.On != nil || source != nil && source.Placement != nil && len(source.Placement.Host.Edge) == 2 && source.Placement.Host.Element != "" {
			continue // stands in or on the roof
		}
		solids := slices.Concat(e.Solids, c.g.ObjectSolids(e))
		if source == nil || source.Placement == nil || e.Room == nil || len(solids) == 0 || len(e.Storeys) > 1 ||
			c.b.Registry.Outdoor(e.Type) || e.State == building.Removed {
			continue
		}
		f := box{id: e.ID, room: *e.Room, solids: solids, low: math.Inf(1), high: math.Inf(-1)}
		var corners []plane.P2
		for _, s := range solids {
			for _, p := range slices.Concat(s.Bottom, s.Top) {
				f.low, f.high = min(f.low, p[2]), max(f.high, p[2])
				corners = append(corners, p.Plan())
			}
		}
		if f.plan = plane.PlanRing(solids[0].Bottom); e.Object != "" {
			f.plan = plane.Hull(corners...).Outline()
			for _, s := range solids {
				f.parts = append(f.parts, solidPlan(s))
			}
		}
		result = append(result, f)
	}
	return result
}

// stepsTwice names steps outside at the place of others that they do not replace, because their points are not the same.
func (c *checker) stepsTwice() {
	if c.g.Site == nil {
		return
	}
	var all []*geometry.SiteArea
	for _, a := range c.g.Site.Areas {
		if a.Type == geometry.StepsType && a.State != building.Removed && len(a.Ring) == 4 {
			all = append(all, a)
		}
	}
	middle := func(a *geometry.SiteArea) (at plane.P2) {
		for _, q := range a.Ring {
			at = at.Add(0.25, q.Plan())
		}
		return at
	}
	for i := range all {
		for _, old := range all[:i] {
			a := all[i]
			if a.State != building.Planned && old.State == building.Planned {
				a, old = old, a
			}
			if old.State == building.Planned || !plane.PlanRing(a.Ring).Contains(middle(old)) || !plane.PlanRing(old.Ring).Contains(middle(a)) {
				continue
			}
			if same := slices.Sorted(slices.Values(a.Points)); slices.Equal(same, slices.Sorted(slices.Values(old.Points))) {
				continue
			}
			c.add(newFinding("steps_twice", []string{a.ID, old.ID}, old.ID))
		}
	}
}

// torn reports whether parts of a system could not be computed. Then nobody knows what is connected, and that is no
// contradiction in what was recorded.
func (c *checker) torn(s *geometry.System) bool {
	whole := c.b.System(s.ID)
	if whole == nil || len(c.g.Broken) == 0 {
		return false
	}
	points := c.g.Lacks(geometry.PlotStep)
	gone := func(id string, there bool) bool {
		return !there && (points || slices.ContainsFunc(c.g.Broken, func(x *geometry.Broken) bool { return x.ID == id }))
	}
	return slices.ContainsFunc(whole.Nodes, func(n *building.Node) bool {
		return gone(n.ID, slices.ContainsFunc(s.Nodes, func(o *geometry.Node) bool { return o.ID == n.ID }))
	}) || slices.ContainsFunc(whole.Segments, func(g *building.Segment) bool {
		return gone(g.ID, slices.ContainsFunc(s.Segments, func(o *geometry.Segment) bool { return o.ID == g.ID }))
	})
}
