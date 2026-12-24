package check

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/network"
	"github.com/layer87-labs/nosquare/observation"
)

// How much of a lawn may stay dry without a hint, in m² and as a share.
const (
	dryArea  = 1.0
	dryShare = 0.05

	leastRise = 20.0 // mm a pipe has to rise before that is said
)

// ground gives hints about lines in the garden. The limits are those somebody wrote into the model of the plot; there
// are none of our own, and nothing here says that a line lies as it has to.
func (c *checker) ground() {
	if c.g.Site == nil {
		return
	}
	var limits building.Hints
	if c.b.Plot != nil && c.b.Plot.Hints != nil {
		limits = *c.b.Plot.Hints
	}
	for _, system := range c.g.Systems {
		for _, s := range system.Segments {
			if s.State != building.Removed {
				c.shallow(system, s, limits)
				c.bared(s)
				c.uphill(s)
				c.around(s, limits.FromTree)
			}
		}
		c.zones(system)
	}
	c.dryLawns()
}

func (c *checker) shallow(system *geometry.System, s *geometry.Segment, limits building.Hints) {
	limit := 0.0
	discipline, _, _ := strings.Cut(system.Type, ":")
	for _, kind := range []string{s.Type, system.Type, discipline} { // the most exact one counts
		if limit = limits.Depth[kind]; limit > 0 {
			break
		}
	}
	least, about := math.Inf(1), ""
	for _, p := range s.Ground {
		if p != nil && p.Depth != nil && *p.Depth < least {
			if least, about = *p.Depth, ""; p.DepthProvenance != observation.Survey {
				about = "~ " // nobody measured it on site
			}
		}
	}
	if least < limit {
		c.add(newFinding("line_shallow", []string{s.ID}, about+number(plane.R1(least)), number(limit)).with(plane.R1(least), "mm"))
	}
}

// bared looks for a line that a planned surface would lay open.
func (c *checker) bared(s *geometry.Segment) {
	worst, area := 0.0, ""
	for _, p := range s.Ground {
		if p != nil && p.Planned != nil && p.Planned.Depth != nil && *p.Planned.Depth < worst {
			worst, area = *p.Planned.Depth, p.Planned.Area
		}
	}
	if area != "" {
		c.add(newFinding("line_bared", []string{s.ID, area}, number(plane.R1(-worst))).with(plane.R1(-worst), "mm"))
	}
}

// uphill looks for waste and rain water pipes that rise on their way by more than the uncertainty of the heights. Other
// lines have no FallAfter.
func (c *checker) uphill(s *geometry.Segment) {
	if len(s.Ground) != len(s.Polyline) {
		return
	}
	worst, from, to := 0.0, "", ""
	for i, p := range s.Ground {
		if p == nil || p.FallAfter == nil || i+1 >= len(s.Ground) || s.Ground[i+1] == nil {
			continue
		}
		q := s.Ground[i+1]
		sigma := 0.0
		for _, end := range []*geometry.Ground{p, q} {
			if end.DepthSigma != nil {
				sigma = math.Hypot(sigma, *end.DepthSigma)
			}
		}
		if rise := s.Polyline[i+1][2] - s.Polyline[i][2]; rise > max(2*sigma, leastRise) && rise > worst {
			worst, from, to = rise, c.label(p.Point), c.label(q.Point)
		}
	}
	if worst > 0 {
		c.add(newFinding("line_uphill", []string{s.ID}, number(plane.R1(worst)), from, to).with(plane.R1(worst), "mm"))
	}
}

// label is what a point is called in the field, its id without one.
func (c *checker) label(id string) string {
	for _, p := range c.g.Points {
		if p.ID == id && p.Label != nil && *p.Label != "" {
			return *p.Label
		}
	}
	return id
}

// outside are the parts of a line in the garden, and how well their place is known.
func outside(s *geometry.Segment) (parts [][2]plane.P2, sigma float64) {
	if len(s.Ground) != len(s.Polyline) {
		return nil, 0
	}
	for i := 0; i+1 < len(s.Ground); i++ {
		if s.Ground[i] == nil && s.Ground[i+1] == nil {
			continue
		}
		parts = append(parts, [2]plane.P2{s.Polyline[i].Plan(), s.Polyline[i+1].Plan()})
		for _, p := range s.Ground[i : i+2] {
			if p != nil {
				sigma = max(sigma, p.Sigma)
			}
		}
	}
	return parts, sigma
}

// around looks for trees beside a line, and for things that are planned above it.
func (c *checker) around(s *geometry.Segment, fromTree float64) {
	parts, sigma := outside(s)
	if len(parts) == 0 {
		return
	}
	planned := func(item *geometry.SiteItem, gap float64) {
		if item.State == building.Planned && gap <= 2*math.Hypot(sigma, item.Sigma) {
			c.add(newFinding("line_under_planned", []string{s.ID, item.ID}))
		}
	}
	for _, o := range c.g.Site.Objects {
		if o.State == building.Removed {
			continue
		}
		if len(o.Ring) > 2 {
			planned(&o.SiteItem, gapTo(parts, plane.PlanRing(o.Ring), true))
			continue
		}
		gap := math.Inf(1)
		for _, p := range parts {
			gap = min(gap, plane.SegmentDistance(o.Position.Plan(), p[0], p[1]))
		}
		if o.Type == "site:tree" && gap < fromTree {
			c.add(newFinding("line_near_tree", []string{s.ID, o.ID}, number(plane.R1(gap)), number(fromTree)).with(plane.R1(gap), "mm"))
			continue
		}
		planned(&o.SiteItem, gap)
	}
	for _, a := range c.g.Site.Areas {
		planned(&a.SiteItem, gapTo(parts, plane.PlanRing(a.Ring), true))
	}
	for _, b := range c.g.Site.Barriers {
		planned(&b.SiteItem, gapTo(parts, plane.PlanRing(b.Line), b.Closed))
	}
	for _, b := range c.g.Site.Banks {
		planned(&b.SiteItem, gapTo(parts, plane.PlanRing(b.Top), false))
	}
	for _, t := range c.g.Site.Trenches {
		if !slices.Contains(t.Segments, s.ID) {
			planned(&t.SiteItem, gapTo(parts, plane.PlanRing(t.Line), false))
		}
	}
}

// gapTo is the distance in plan between a line and an area or another line, 0 where they meet.
func gapTo(parts [][2]plane.P2, other plane.Ring, area bool) float64 {
	if area && slices.ContainsFunc(parts, func(p [2]plane.P2) bool { return other.Contains(p[0]) }) {
		return 0
	}
	sides := len(other) - 1
	if area {
		sides++
	}
	gap := math.Inf(1)
	for _, p := range parts {
		for i := range sides {
			a, b := other[i], other[(i+1)%len(other)]
			if cross(p[0], p[1], a, b) {
				return 0
			}
			gap = min(gap, plane.SegmentDistance(p[0], a, b), plane.SegmentDistance(p[1], a, b),
				plane.SegmentDistance(a, p[0], p[1]), plane.SegmentDistance(b, p[0], p[1]))
		}
	}
	return gap
}

func cross(p, q, a, b plane.P2) bool {
	side := func(from, to, x plane.P2) float64 { return to.Sub(from).Cross(x.Sub(from)) }
	return side(p, q, a)*side(p, q, b) < 0 && side(a, b, p)*side(a, b, q) < 0
}

// zones compares what the devices behind a valve use at once with what arrives, where both are written down.
func (c *checker) zones(s *geometry.System) {
	flow := func(props map[string]any) float64 { v, _ := props["plumb.flow"].(float64); return v }
	var supply float64
	demand := map[string]float64{}
	uses := func(props map[string]any, at string) {
		if used := flow(props); used > 0 {
			for _, id := range network.Trace(s, at) {
				demand[id] += used
			}
		}
	}
	for _, n := range s.Nodes {
		switch {
		case n.State == building.Removed:
		case s.Source != nil && n.ID == *s.Source:
			supply = flow(n.Props)
		default:
			uses(n.Props, n.ID)
		}
	}
	for _, x := range s.Segments {
		if x.State != building.Removed {
			to, _, _ := strings.Cut(x.To, "/")
			uses(x.Props, to)
		}
	}
	for _, n := range s.Nodes {
		if n.Type == "plumb:zone_valve" && supply > 0 && demand[n.ID] > supply {
			c.add(newFinding("zone_flow", []string{n.ID}, number(demand[n.ID]), number(supply)).with(demand[n.ID], "l/min"))
		}
	}
}

// dryLawns looks at lawns that have sprinklers. One without any is watered by hand or by rain.
func (c *checker) dryLawns() {
	var watered []plane.Shape
	for _, s := range c.g.Systems {
		for _, n := range s.Nodes {
			if len(n.Coverage) > 2 && n.State != building.Removed {
				watered = append(watered, plane.Polygon(n.Coverage))
			}
		}
	}
	if len(watered) == 0 {
		return
	}
	reached := c.Union(watered...)
	for _, a := range c.g.Site.Areas {
		if a.Type != "site:lawn" || a.State == building.Removed {
			continue
		}
		var facets []plane.Shape
		for _, f := range a.Facets {
			facets = append(facets, plane.Polygon(plane.PlanRing(f)))
		}
		lawn := c.Union(facets...)
		all, wet := lawn.Area()/1e6, c.Intersection(lawn, reached).Area()/1e6
		if dry := all - wet; wet > 0 && dry > max(dryArea, dryShare*all) {
			c.add(newFinding("lawn_dry", []string{a.ID}, number(plane.Round(dry, 1)), number(plane.Round(all, 1))).with(plane.Round(dry, 1), "m2"))
		}
	}
}
