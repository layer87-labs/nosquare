package geometry

import (
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// hairline is the width in mm of a line whose size nobody has recorded: it counts from its middle.
const hairline = 2.0

// Body is the box of a device as it is drawn, nil for one that is hidden or is a whole surface.
func (n *Node) Body() *Solid {
	width, depth, height := n.Size[0], n.Size[1], n.Size[2]
	if n.Hidden || n.Surface != nil || min(width, depth, height) <= 0 {
		return nil
	}
	back := -depth / 2
	if n.Mount == "wall" {
		back = 0
	}
	ring := plane.Rectangle(n.Position.Plan(), n.Direction, plane.Left(n.Direction), [2]float64{-width / 2, width / 2}, [2]float64{back, back + depth})
	return &Solid{"body", lift(ring, n.Position[2]-height/2), lift(ring, n.Position[2]+height/2)}
}

// Bar is a straight piece of a line with a width and a height.
func Bar(a, b Point3, width, height float64) Solid {
	v, up := Point3{0, 1, 0}, Point3{-1, 0, 0} // of an upright one, nobody knows how it is turned
	if run := plane.Dist(a.Plan(), b.Plan()); run >= 0.1 {
		length := plane.Dist3(a, b)
		u := plane.Unit(a.Plan(), b.Plan())
		v = plane.Left(u).At(0)
		up = Point2{}.Add(-(b[2]-a[2])/length, u).At(run / length)
	}
	corner := func(p Point3, side, high float64) Point3 {
		for i := range p {
			p[i] += side*width/2*v[i] + high*height/2*up[i]
		}
		return p
	}
	ring := func(high float64) []Point3 {
		return []Point3{corner(a, -1, high), corner(b, -1, high), corner(b, 1, high), corner(a, 1, high)}
	}
	return Solid{"body", ring(-1), ring(1)}
}

// bars are the straight pieces of a line whose height is known. floors is from Floating.Along.
func (s *Segment) bars(floors []string) []Solid {
	if body := s.Body(); body != nil {
		if slices.ContainsFunc(floors, func(f string) bool { return f != "" }) {
			return nil
		}
		return body
	}
	width, height := hairline, hairline
	if sizes, _ := s.Size.([]any); len(sizes) > 0 {
		width = max(numeric(sizes[0], 0), hairline)
		if height = width; len(sizes) > 1 {
			height = max(numeric(sizes[1], 0), hairline)
		}
	}
	var result []Solid
	for i := 1; i < len(s.Polyline); i++ {
		if a, b := s.Polyline[i-1], s.Polyline[i]; floors[i-1] == "" && floors[i] == "" && plane.Dist3(a, b) >= 1 {
			result = append(result, Bar(a, b, width, height))
		}
	}
	return result
}

// cable reports whether a line is electrical. On a roof it lies below or beside the panels and is in nobody's way.
func cable(kind string) bool {
	return strings.HasPrefix(kind, "elec:") || strings.HasPrefix(kind, "net:")
}

// overRoof is how far a device has to stand out of a roof to be in the way of panels: an electrical one may be their own
// and have its place below them.
func overRoof(kind string) float64 {
	if cable(kind) {
		return panelHigh
	}
	return standsOut
}

// Standing is a thing with the solids of it that count.
type Standing struct {
	ID     string
	Solids []Solid
}

// InTheOpen are the solids of what stands out of the roofs or beside them and is not among the solids of walls, roofs and
// elements: devices, pipes and free objects from templates. What is inside the house throws no shadow outside.
func (g *Geometry) InTheOpen() []Standing {
	type cover struct {
		ring  plane.Ring
		plane plane.Plane
	}
	var covers []cover
	for _, r := range g.Roofs {
		for _, x := range r.Planes {
			if r.State != building.Removed {
				covers = append(covers, cover{plane.PlanRing(x.Ring), plane.Fit(x.Ring)})
			}
		}
	}
	open := func(s Solid) bool {
		return slices.ContainsFunc(slices.Concat(s.Bottom, s.Top), func(p Point3) bool {
			return !slices.ContainsFunc(covers, func(c cover) bool { return c.ring.Contains(p.Plan()) && p[2] <= c.plane.Z(p.Plan())+standsOut })
		})
	}
	floating := g.Floating()
	var result []Standing
	add := func(id string, solids ...Solid) {
		if solids = slices.DeleteFunc(slices.Clone(solids), func(s Solid) bool { return !open(s) }); len(solids) > 0 {
			result = append(result, Standing{id, solids})
		}
	}
	for _, e := range g.Elements {
		if e.Object != "" && e.State != building.Removed && floating.Of(e.ID) == "" {
			add(e.ID, g.ObjectSolids(e)...)
		}
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			if body := n.Body(); body != nil && n.State != building.Removed && floating.Of(n.ID) == "" {
				add(n.ID, *body)
			}
		}
		for _, x := range s.Segments {
			if x.Size != nil && x.State != building.Removed && !cable(x.Type) {
				add(x.ID, x.bars(floating.Along(x))...)
			}
		}
	}
	return result
}
