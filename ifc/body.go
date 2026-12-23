package ifc

import (
	"context"
	"math"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

type (
	p2 = plane.P2
	p3 = plane.P3
)

const (
	weld = 0.01 // mm; points closer than this are one
	flat = 0.01 // mm; a face whose points lie further than this from its plane is split into triangles
)

// hull is a closed surface of flat faces; they turn counter-clockwise seen from outside.
type hull struct {
	points []p3
	faces  [][]int
}

// hullOf closes the space between the two rings of a solid. It is empty for a solid without volume.
func hullOf(ctx context.Context, s geometry.Solid) hull {
	n := len(s.Bottom)
	if n < 3 || len(s.Top) != n {
		return hull{}
	}
	var h hull
	number := map[[3]int64]int{}
	index := func(p p3) int {
		var key [3]int64
		for i, x := range p {
			key[i] = int64(math.Round(x / weld))
		}
		i, known := number[key]
		if !known {
			i = len(h.points)
			number[key], h.points = i, append(h.points, p)
		}
		return i
	}
	low, high := make([]int, n), make([]int, n)
	for i := range n {
		low[i], high[i] = index(s.Bottom[i]), index(s.Top[i])
	}
	for i := range n {
		j := (i + 1) % n
		h.side(low[i], low[j], high[j], high[i])
	}
	h.faces = append(h.faces, h.lid(ctx, high)...)
	for _, t := range h.lid(ctx, low) {
		h.faces = append(h.faces, reversed(t))
	}
	switch volume := h.volume(); {
	case math.Abs(volume) < 1000: // mm³
		return hull{}
	case volume < 0:
		for i, f := range h.faces {
			h.faces[i] = reversed(f)
		}
	}
	return h
}

// distinct are the corners of a ring without those that follow themselves.
func distinct(corners []int) []int {
	var result []int
	for i, c := range corners {
		if c != corners[(i+1)%len(corners)] {
			result = append(result, c)
		}
	}
	return result
}

// side adds an upright face with four corners. One that is not flat becomes two triangles.
func (h *hull) side(corners ...int) {
	f := distinct(corners)
	switch {
	case len(f) < 3:
	case len(f) == 3 || h.flat(f):
		h.faces = append(h.faces, f)
	default:
		h.faces = append(h.faces, []int{f[0], f[1], f[2]}, []int{f[0], f[2], f[3]})
	}
}

// lid is a ring as one face if it is flat, otherwise as triangles.
func (h *hull) lid(ctx context.Context, corners []int) [][]int {
	corners = distinct(corners)
	if len(corners) < 3 {
		return nil
	}
	if len(corners) == 3 || h.flat(corners) {
		return [][]int{corners}
	}
	pts := make([]p3, len(corners))
	for i, c := range corners {
		pts[i] = h.points[c]
	}
	outline := plane.PlanRing(pts)
	k := plane.NewKit(ctx) // one that may fail, on a ring too narrow for it: then a fan closes the body as well
	triangles := k.Triangles(outline)
	if k.Err() != nil {
		triangles = nil
		for i := 1; i+1 < len(corners); i++ {
			triangles = append(triangles, [3]int{0, i, i + 1})
		}
	}
	result := make([][]int, len(triangles))
	for i, t := range triangles {
		result[i] = []int{corners[t[0]], corners[t[1]], corners[t[2]]}
		if k.Err() == nil && outline.DoubleArea() < 0 { // the triangles always turn counter-clockwise
			result[i] = reversed(result[i])
		}
	}
	return result
}

func (h *hull) flat(corners []int) bool {
	pts := make([]p3, len(corners))
	for i, c := range corners {
		pts[i] = h.points[c]
	}
	middle, normal := planeOf(pts)
	for _, p := range pts {
		if math.Abs(dot(minus(p, middle), normal)) > flat {
			return false
		}
	}
	return true
}

// volume is positive when the faces look outwards.
func (h *hull) volume() float64 {
	total := 0.0
	for _, f := range h.faces {
		a := h.points[f[0]]
		for i := 1; i+1 < len(f); i++ {
			total += dot(minus(a, h.points[0]), cross(minus(h.points[f[i]], h.points[0]), minus(h.points[f[i+1]], h.points[0])))
		}
	}
	return total / 6
}

// planeOf is the middle of a ring and the unit vector upright on it.
func planeOf(pts []p3) (middle, normal p3) {
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		n := cross(minus(p, pts[0]), minus(q, pts[0]))
		for k := range middle {
			middle[k] += p[k] / float64(len(pts))
			normal[k] += n[k]
		}
	}
	if length := math.Sqrt(dot(normal, normal)); length > 0 {
		for k := range normal {
			normal[k] /= length
		}
	}
	return middle, normal
}

// heightAt is the height of the plane through a ring at a place in the plan.
func heightAt(pts []p3, at p2) float64 {
	middle, normal := planeOf(pts)
	if math.Abs(normal[2]) < 1e-6 {
		return middle[2]
	}
	return middle[2] - (normal[0]*(at[0]-middle[0])+normal[1]*(at[1]-middle[1]))/normal[2]
}

// spaceOf is the air of a room: upright pieces between every facet of the floor and every facet of the ceiling. Where the
// floor is open, above a stair, it goes down to the level of the floor beside it. A room without a floor or ceiling of
// its own, such as an atrium, reaches from its storey to its clear height. A suspended ceiling ends the room.
func spaceOf(kit *plane.Kit, r *geometry.Room, level float64) []geometry.Solid {
	if r.Floor == nil || r.Ceiling == nil {
		return nil
	}
	flat := func(z float64) [][]p3 {
		pts := make([]p3, len(r.Polygon))
		for i, p := range r.Polygon {
			pts[i] = p.At(z)
		}
		return [][]p3{pts}
	}
	bottoms, tops, drop := r.Floor.Facets, r.Ceiling.Facets, 0.0
	if len(bottoms) == 0 {
		bottoms = flat(level)
	}
	if len(tops) == 0 {
		tops = flat(level + r.ClearHeight.Max)
	}
	for _, l := range r.Ceiling.Layers {
		if l.Drop != nil && l.Drop.Value != nil && l.State == building.Existing {
			drop = max(drop, *l.Drop.Value)
		}
	}
	var result []geometry.Solid
	between := func(s plane.Shape, floor, ceiling []p3) {
		for _, part := range kit.WithoutHoles(s) {
			for _, area := range part.Areas() {
				if area.Size() < 100 { // mm²
					continue
				}
				var piece geometry.Solid
				for _, p := range area[0] {
					low, high := heightAt(floor, p), heightAt(ceiling, p)-drop
					piece.Bottom = append(piece.Bottom, p3{p[0], p[1], low})
					piece.Top = append(piece.Top, p3{p[0], p[1], max(low, high)})
				}
				result = append(result, piece)
			}
		}
	}
	floors, widest := make([]plane.Shape, len(bottoms)), 0
	for i, f := range bottoms {
		floors[i] = kit.Sound(plane.PlanRing(f))
		if floors[i].Area() > floors[widest].Area() {
			widest = i
		}
	}
	covered := kit.Union(floors...)
	for _, ceiling := range tops {
		above := kit.Sound(plane.PlanRing(ceiling))
		for i, floor := range bottoms {
			between(kit.Intersection(floors[i], above), floor, ceiling)
		}
		between(kit.Difference(above, covered), bottoms[widest], ceiling)
	}
	return result
}

const (
	frameWidth = 60 // mm
	frameDepth = 70
	paneDepth  = 24
	leafDepth  = 40
)

// between is the piece of an opening from one depth to another, zero being the inside and one the outside of the wall.
func between(o *geometry.Opening, from, to float64) geometry.Solid {
	var s geometry.Solid
	for i, p := range o.QuadInside {
		way := minus(o.QuadOutside[i], p)
		s.Bottom = append(s.Bottom, plus(p, way, from))
		s.Top = append(s.Top, plus(p, way, to))
	}
	return s
}

// filling is a plain window or door in the middle of the wall: a frame and one pane or leaf.
func filling(o *geometry.Opening, door bool) []geometry.Solid {
	across := minus(o.QuadOutside[0], o.QuadInside[0])
	depth := math.Sqrt(dot(across, across))
	along := minus(o.QuadInside[1], o.QuadInside[0])
	width, height := math.Sqrt(dot(along, along)), o.QuadInside[3][2]-o.QuadInside[0][2]
	if depth < 1 || width < 3*frameWidth || height < 3*frameWidth {
		return []geometry.Solid{between(o, 0, 1)}
	}
	layer := func(thick float64) geometry.Solid {
		half := min(thick/depth, 1) / 2
		return between(o, 0.5-half, 0.5+half)
	}
	sill, inner := float64(frameWidth), float64(paneDepth)
	if door {
		sill, inner = 0, leafDepth
	}
	u, v, w := frameWidth/width, sill/height, 1-frameWidth/height
	frame := layer(frameDepth)
	parts := []geometry.Solid{
		part(layer(inner), u, v, 1-u, w), part(frame, 0, 0, u, 1), part(frame, 1-u, 0, 1, 1), part(frame, u, w, 1-u, 1),
	}
	if !door {
		parts = append(parts, part(frame, u, 0, 1-u, v))
	}
	return parts
}

// part cuts a rectangle out of a slab that stands upright, in fractions of its width and height.
func part(s geometry.Solid, left, low, right, high float64) geometry.Solid {
	cut := func(q []p3) []p3 {
		at := func(u, v float64) p3 {
			down, up := plus(q[0], minus(q[1], q[0]), u), plus(q[3], minus(q[2], q[3]), u)
			return plus(down, minus(up, down), v)
		}
		return []p3{at(left, low), at(right, low), at(right, high), at(left, high)}
	}
	return geometry.Solid{Bottom: cut(s.Bottom), Top: cut(s.Top)}
}

func reversed(f []int) []int {
	result := make([]int, len(f))
	for i, x := range f {
		result[len(f)-1-i] = x
	}
	return result
}

func minus(a, b p3) p3 { return p3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func plus(a, way p3, t float64) p3 { return p3{a[0] + way[0]*t, a[1] + way[1]*t, a[2] + way[2]*t} }

func dot(a, b p3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross(a, b p3) p3 {
	return p3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
