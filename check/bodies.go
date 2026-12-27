package check

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// body is a piece of a solid as it is, with its box, which is quicker to compare.
type body struct {
	plane.Convex
	box box3
}

func (c *checker) bodies(solids ...geometry.Solid) (result []body) {
	for _, s := range solids {
		if c.Stopped() {
			return nil
		}
		pieces, _ := c.Convex(s.Bottom, s.Top) // more than the solid when it cannot be taken apart, so nothing is overlooked
		for _, x := range pieces {
			low, high := x.Bounds()
			result = append(result, body{x, box3{low, high}})
		}
	}
	return result
}

const slopes = 0.05 // the rise from which on a ceiling is a slope, and not one that is only out of level

// lid is the ceiling of a room, or a floor turned upside down. Things have to stay below it, except in its holes.
type lid struct {
	facets []facet
	holes  plane.Shape // that are there; one that is only planned opens nothing yet
	lowest float64
	shape  *plane.Surface
}

type facet struct {
	ring  plane.Ring
	shape plane.Shape
	fit   plane.Plane
}

type lidKey struct {
	room, part string
	upsideDown bool
}

// lidOf is the ceiling or the floor of a room, nil when it has none.
func (c *checker) lidOf(r *geometry.Room, part string, upsideDown bool) *lid {
	key := lidKey{r.ID, part, upsideDown}
	if x, ok := c.lids[key]; ok {
		return x
	}
	if c.lids == nil {
		c.lids = map[lidKey]*lid{}
	}
	surface, source, storey := r.Floor, c.b.Room(r.ID), r.Storey
	if part == "ceiling" {
		surface, storey = r.Ceiling, ""
		if i := slices.IndexFunc(c.g.Storeys, func(s *geometry.Storey) bool { return s.ID == r.Storey }); i >= 0 && i+1 < len(c.g.Storeys) {
			storey = c.g.Storeys[i+1].ID
		}
	}
	if surface == nil || len(surface.Facets) == 0 {
		c.lids[key] = nil
		return nil
	}
	x := &lid{lowest: math.Inf(1)}
	var points [][]geometry.Point3
	var covered []plane.Shape
	for _, f := range surface.Facets {
		if upsideDown {
			f = turned(f)
		}
		points = append(points, f)
		ring := plane.PlanRing(f)
		x.facets = append(x.facets, facet{ring, plane.Polygon(ring), plane.Fit(f)})
		covered = append(covered, plane.Polygon(ring))
		for _, p := range f {
			x.lowest = min(x.lowest, p[2])
		}
	}
	x.shape = plane.NewSurface(points)
	var holes []plane.Shape
	for _, o := range c.g.SlabOpenings {
		if present(o.State) && slices.Contains(o.Storeys, storey) {
			holes = append(holes, plane.Polygon(o.Outline))
		}
	}
	if source != nil {
		openings := source.Floor.Openings
		if part == "ceiling" {
			openings = source.Ceiling.Openings
		}
		for _, s := range c.g.Stairs {
			if present(s.State) && slices.Contains(openings, s.ID) {
				holes = append(holes, plane.Polygon(s.Footprint))
			}
		}
	}
	x.holes = c.Union(holes...)
	// what is left out for something that is not there yet is still closed
	rest := c.Difference(plane.Polygon(r.Polygon), c.Union(append(covered, x.holes)...))
	for _, part := range c.WithoutHoles(rest) {
		ring := part.Outline()
		if wide(ring) <= tight {
			continue
		}
		middle := part.Inside()
		nearest, least := 0, math.Inf(1)
		for i, f := range x.facets {
			if d := plane.R1(f.shape.Distance(middle)); d < least {
				nearest, least = i, d
			}
		}
		x.facets = append(x.facets, facet{ring, part, x.facets[nearest].fit})
	}
	c.lids[key] = x
	return x
}

// present is what can be seen today.
func present(s building.State) bool {
	return s.Or() == building.Existing || s == building.UnderConstruction
}

// turned is a ring upside down.
func turned(ring []geometry.Point3) []geometry.Point3 {
	result := slices.Clone(ring)
	for i := range result {
		result[i][2] = -result[i][2]
	}
	return result
}

// wide is how wide the shape inside a ring is: the side of a square, twice the width of a long strip, or the shorter side
// of its box when that is less.
func wide(ring plane.Ring) float64 {
	around := ring.Perimeter()
	if around == 0 {
		return 0
	}
	return plane.Round(min(4*plane.Polygon(ring).Area()/around, narrow(ring)), 3)
}

// at is the plane of a facet for something with this plan. One that is only out of level counts as high as it is in the
// middle: things stand level on crooked floors.
func (c *checker) at(f *facet, plan plane.Shape) plane.Plane {
	if f.fit.Gradient() >= slopes {
		return f.fit
	}
	if middle, ok := c.Intersection(plan, f.shape).Centroid(); ok {
		return plane.Plane{C: f.fit.Z(middle)}
	}
	return f.fit
}

// beyond is how far something reaches through a lid, 0 when it stays below or goes through a hole. above says that all of
// it is on the other side.
func (c *checker) beyond(bodies []body, x *lid) (deepest float64, above bool) {
	if x == nil || !slices.ContainsFunc(bodies, func(b body) bool { return b.box.high[2] > x.lowest+tight }) {
		return 0, false
	}
	above = !slices.ContainsFunc(bodies, func(b body) bool {
		return slices.ContainsFunc(b.Corners, func(p geometry.Point3) bool { return plane.R1(p[2]-x.shape.Z(p.Plan())) <= -tight })
	})
	crosses, beside := false, false // some of it goes through, somewhere; some lies on the other side
	reach := func(b *body, plan plane.Shape) {
		for i := range x.facets {
			f := &x.facets[i]
			if !f.shape.Near(plan, 0) {
				continue
			}
			fit := c.at(f, plan)
			for _, t := range c.triangles(f.ring) {
				for _, p := range corners(b.Column(t)) {
					deepest = max(deepest, plane.R1(p[2]-fit.Z(p.Plan())))
				}
			}
		}
	}
	for i := range bodies {
		b := &bodies[i]
		if c.Stopped() {
			return 0, false
		}
		if b.box.high[2] <= x.lowest+tight {
			continue
		}
		plan := plane.Polygon(b.Plan())
		var cuts []plane.Shape
		widest := 0.0
		for k := range x.facets {
			f := &x.facets[k]
			if !f.shape.Near(plan, 0) {
				continue
			}
			fit := c.at(f, plan)
			fit.C += tight
			cut := b.Section(fit)
			if len(cut) < 3 {
				continue
			}
			crosses = true
			widest = max(widest, wide(cut))
			cuts = append(cuts, c.Intersection(plane.Polygon(cut), f.shape))
		}
		hit := false
		// a pole may stand on the line between two facets, so the pieces count together
		for _, piece := range c.Parts(c.Union(cuts...)) {
			outline := piece.Outline()
			if w := wide(outline); w <= tight && w < 0.9*widest { // it only touches; a thin board goes through as a whole
				continue
			}
			hit = hit || x.holes.Empty() || slices.ContainsFunc(outline, func(p plane.P2) bool { return plane.R1(x.holes.Distance(p)) > tight })
		}
		if hit {
			reach(b, plan)
		}
		if middle, ok := plan.Centroid(); ok {
			z := x.shape.Z(middle) + tight
			crosses = crosses || b.box.low[2] < z && b.box.high[2] > z
			beside = beside || b.box.low[2] >= z
		}
	}
	if deepest == 0 && beside && !crosses {
		deepest = x.over(bodies)
	}
	return deepest, above
}

// over is how far the farthest corner lies beyond a lid, wherever that is.
func (x *lid) over(bodies []body) (deepest float64) {
	for _, b := range bodies {
		for _, p := range b.Corners {
			deepest = max(deepest, plane.R1(p[2]-x.shape.Z(p.Plan())))
		}
	}
	return deepest
}

func corners(x plane.Convex) []geometry.Point3 {
	if x.Empty() {
		return nil
	}
	return x.Corners
}

// triangles cover a ring, each counter-clockwise.
func (c *checker) triangles(ring plane.Ring) (result []plane.Ring) {
	flat := make([]geometry.Point3, len(ring))
	for i, p := range ring {
		flat[i] = p.At(0)
	}
	triangles, _ := c.Ends(flat, flat)
	for _, t := range triangles {
		r := plane.Ring{ring[t[0]], ring[t[1]], ring[t[2]]}
		if r.DoubleArea() < 0 {
			r[1], r[2] = r[2], r[1]
		}
		result = append(result, r)
	}
	return result
}

// throughCeiling is how far a thing reaches beyond the ceiling of its room, where that has no hole for it. What goes
// through a hole also has to fit through the floor above.
func (c *checker) throughCeiling(r *geometry.Room, f box) (deepest float64, above bool) {
	if r.Ceiling == nil || len(r.Ceiling.Facets) == 0 || f.high <= boxOf(slices.Concat(r.Ceiling.Facets...)...).low[2]+tight {
		return 0, false
	}
	x := c.lidOf(r, "ceiling", false)
	bodies := c.bodies(f.solids...)
	if deepest, above = c.beyond(bodies, x); above {
		return 0, true
	} else if deepest > 0 {
		return deepest, false
	}
	for _, up := range c.g.Rooms {
		if up.Storey == r.Storey || c.floats(up.ID) != c.floats(r.ID) {
			continue
		}
		low, _ := heights(up)
		if f.high <= low+tight || low < x.lowest || !plane.Polygon(up.Polygon).Near(plane.Polygon(f.plan), 0) {
			continue
		}
		if over, _ := c.beyond(bodies, c.lidOf(up, "floor", false)); over > 0 {
			return x.over(bodies), false
		}
	}
	return 0, false
}

// throughFloor is how far a thing reaches below the floor of its room.
func (c *checker) throughFloor(r *geometry.Room, f box) float64 {
	if r.Floor == nil || len(r.Floor.Facets) == 0 || f.low >= boxOf(slices.Concat(r.Floor.Facets...)...).high[2]-tight {
		return 0
	}
	x := c.lidOf(r, "floor", true)
	var solids []geometry.Solid
	for _, s := range f.solids {
		solids = append(solids, geometry.Solid{Role: s.Role, Bottom: turned(s.Top), Top: turned(s.Bottom)})
	}
	deepest, _ := c.beyond(c.bodies(solids...), x)
	return deepest
}

func (c *checker) floats(id string) string {
	if c.floating == nil {
		f := c.g.Floating()
		c.floating = &f
	}
	return c.floating.Of(id)
}
