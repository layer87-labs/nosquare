package check

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Distances at which a planned line is worth a second look. They are not taken from any standard and say nothing about
// what is allowed; they only decide what is pointed out.
const (
	touching = 20.0  // mm between two lines that count as crossing
	close    = 100.0 // mm to another line
	sampled  = 50.0  // mm between the places of a planned line that are looked at
)

// planned looks at what planned lines would run into: recorded lines, openings, structural members and trees.
func (c *checker) planned() {
	type run struct {
		system *geometry.System
		s      *geometry.Segment
	}
	var planned, there []run
	for _, system := range c.g.Systems {
		for _, s := range system.Segments {
			switch s.State {
			case building.Planned:
				planned = append(planned, run{system, s})
			case building.Removed:
			default:
				there = append(there, run{system, s})
			}
		}
	}
	for _, p := range planned {
		if c.Err() != nil {
			return
		}
		ends := []string{nodeOfPort(p.s.From), nodeOfPort(p.s.To)}
		points := along(p.s.Polyline)
		for _, o := range there {
			// lines that meet at a device or a box are meant to
			if slices.Contains(ends, nodeOfPort(o.s.From)) || slices.Contains(ends, nodeOfPort(o.s.To)) {
				continue
			}
			gap := math.Inf(1)
			for _, at := range points {
				for i := 0; i+1 < len(o.s.Polyline); i++ {
					gap = min(gap, toSegment3(at, o.s.Polyline[i], o.s.Polyline[i+1]))
				}
			}
			switch {
			case gap <= touching:
				c.add(newFinding("planned_crosses_line", []string{p.s.ID, o.s.ID}))
			case gap < close:
				value := plane.R1(gap)
				c.add(newFinding("planned_near_line", []string{p.s.ID, o.s.ID}, number(value)).with(value, "mm"))
			}
		}
		for _, o := range c.g.Openings {
			if o.State != building.Removed && slices.ContainsFunc(points, func(at geometry.Point3) bool { return inOpening(at, o) }) {
				c.add(newFinding("planned_at_opening", []string{p.s.ID, o.ID}))
			}
		}
		for _, e := range c.g.Elements {
			if e.State == building.Removed || e.State == building.Planned || !structural(e.Type) {
				continue
			}
			if slices.ContainsFunc(points, func(at geometry.Point3) bool { return inSolid(at, e.Solids) }) {
				c.add(newFinding("planned_at_member", []string{p.s.ID, e.ID}))
			}
		}
		c.underTree(p.s)
	}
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

// along are places on a line, close enough together that nothing of a hand's width lies between two.
func along(line []geometry.Point3) []geometry.Point3 {
	var result []geometry.Point3
	for i := 0; i+1 < len(line); i++ {
		a, b := line[i], line[i+1]
		n := int(min(2000, math.Ceil(plane.Dist3(a, b)/sampled)))
		for j := range max(1, n) {
			t := float64(j) / float64(max(1, n))
			result = append(result, geometry.Point3{a[0] + t*(b[0]-a[0]), a[1] + t*(b[1]-a[1]), a[2] + t*(b[2]-a[2])})
		}
	}
	if len(line) > 0 {
		result = append(result, line[len(line)-1])
	}
	return result
}

func toSegment3(p, a, b geometry.Point3) float64 {
	d := [3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
	length := d[0]*d[0] + d[1]*d[1] + d[2]*d[2]
	t := 0.0
	if length > 0 {
		t = max(0, min(1, ((p[0]-a[0])*d[0]+(p[1]-a[1])*d[1]+(p[2]-a[2])*d[2])/length))
	}
	return plane.Dist3(p, geometry.Point3{a[0] + t*d[0], a[1] + t*d[1], a[2] + t*d[2]})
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
