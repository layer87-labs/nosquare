package draw

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// flush is how far the surfaces of two timbers of one frame may lie apart, mm. Old timbers are never planed to one
// plane, and each one was measured by itself: which of them is a few mm in front says nothing, and changes along
// their length.
const flush = 20

// skin is how deep a member of concrete or steel may lie in the wall of a room and still be seen, mm. What lies deeper,
// such as a ring beam, is under plaster. A timber may be deeper by flush, as old walls lean.
const skin = 5.0

// Ends of the tag of what carries.
const (
	timber  = " timber"
	bracing = " bracing"
	unnamed = " unnamed" // before one of these: nobody recorded that it is of wood
)

// coverOver is how deep a member may lie in the wall and still be seen, mm. One that is only taken for wood is not shown
// through the plaster of a house where nobody said that its frame is to be seen.
func coverOver(tag string, wood float64) float64 {
	if !isTimber(tag) || strings.HasSuffix(tag, unnamed+timber) || strings.HasSuffix(tag, unnamed+bracing) {
		return skin
	}
	return wood
}

func isTimber(tag string) bool {
	return strings.HasSuffix(tag, timber) || strings.HasSuffix(tag, bracing)
}

// tagOf names the surfaces of an element. What is of concrete or steel lies in or before its wall as it was measured.
func (m *Model) tagOf(e *geometry.Element) string {
	tag := "element " + e.ID
	if !m.carries(e) || !m.wooden(e) {
		return tag
	}
	if _, recorded := e.Props["core.material"].(string); !recorded {
		tag += unnamed
	}
	if e.Type == "core:brace" {
		return tag + bracing
	}
	return tag + timber
}

// wooden reports whether something that carries is of wood. Where nobody recorded a material, it is taken for wood as in
// the 3D view, except for what is hardly ever built of it.
func (m *Model) wooden(e *geometry.Element) bool {
	if material, ok := e.Props["core.material"].(string); ok {
		return m.g.Materials[material].Category == "wood"
	}
	return !slices.ContainsFunc([]string{"ring", "lintel", "upstand"}, func(x string) bool { return strings.Contains(e.Type, x) })
}

func (m *Model) carries(e *geometry.Element) bool { return m.g.Types[e.Type].Group == "structure" }

// bar is a surface of a timber as the drawing sees it.
type bar struct {
	ends   [2]p2
	length float64
	rank   int // an upright one passes a level one, and that one a slanted one
}

func barOf(a area) bar {
	var u p2
	longest := 0.0
	for i, p := range a[0] {
		q := a[0][(i+1)%len(a[0])]
		if d := even(plane.Dist(p, q)); d > longest+1 {
			longest, u = d, plane.Unit(p, q)
		}
	}
	v := plane.Left(u)
	low, high := p2{math.Inf(1), math.Inf(1)}, p2{math.Inf(-1), math.Inf(-1)}
	for _, p := range a[0] {
		s, t := p.Dot(u), p.Dot(v)
		low, high = p2{min(low[0], s), min(low[1], t)}, p2{max(high[0], s), max(high[1], t)}
	}
	middle := (low[1] + high[1]) / 2
	// Taken 1.3 mm before the end and 0.7 mm beside the middle: a timber that only touches another one with its end or
	// has its middle on the edge of it does not depend on the last bit.
	at := func(s float64) p2 { return p2{}.Add(s, u).Add(middle+0.7, v) }
	x := bar{ends: [2]p2{at(low[0] + 1.3), at(high[0] - 1.3)}, length: even(high[0] - low[0])}
	switch slope := math.Abs(u[1]); {
	case slope > 0.98:
		x.rank = 2
	case slope < 0.17:
		x.rank = 1
	}
	return x
}

// before tells which of two surfaces is seen where they overlap: 1 for the first, -1 for the second, 0 when their
// depth at each place decides. Timbers of one frame, and a timber and the wall that it stands in, are ordered as a
// whole, so that no edge breaks off where a few mm change sides.
func (s *scene) before(i, j int) int {
	first, second := isTimber(s.faces[i].tag), isTimber(s.faces[j].tag)
	if i == j || !first && !second {
		return 0
	}
	if i > j {
		return -s.before(j, i)
	}
	if known, ok := s.order[[2]int{i, j}]; ok {
		return known
	}
	result := orderOf(&s.faces[i], &s.faces[j], first, second)
	s.order[[2]int{i, j}] = result
	return result
}

func orderOf(a, b *face, first, second bool) int {
	const slanted = 0.1 // surfaces that lean more than this are no wall
	if a.plane.Gradient() > slanted || b.plane.Gradient() > slanted {
		return 0
	}
	low, high := a.outline.Bounds()
	from, to := b.outline.Bounds()
	middle := plane.Mid(p2{max(low[0], from[0]), max(low[1], from[1])}, p2{min(high[0], to[0]), min(high[1], to[1])})
	deeper := plane.Round(a.plane.Z(middle)-b.plane.Z(middle), 3)
	switch {
	case !second:
		if deeper <= coverOver(a.tag, behind) {
			return 1
		}
		return 0
	case !first:
		if -deeper <= coverOver(b.tag, behind) {
			return -1
		}
		return 0
	case math.Abs(deeper) > flush:
		return 0
	}
	if p, q := strings.HasSuffix(a.tag, bracing), strings.HasSuffix(b.tag, bracing); p != q { // let into all others
		if p {
			return -1
		}
		return 1
	}
	x, y := barOf(a.outline), barOf(b.outline)
	ends := func(x bar, in area) bool { return in.Contains(x.ends[0]) || in.Contains(x.ends[1]) }
	if p, q := ends(x, b.outline), ends(y, a.outline); p != q { // the one that ends in the other is let into it
		if p {
			return -1
		}
		return 1
	}
	return cmp.Or(cmp.Compare(x.rank, y.rank), cmp.Compare(x.length, y.length), cmp.Compare(b.id, a.id), 1)
}

// drawMembers shows the timbers in and on the wall of a room: those that run along it with their edges, as far as no
// other one hides them, and those that run up to it cut in front of it.
func (w *roomWall) drawMembers(c *Canvas, body shape) {
	const reach = 20 // mm; a frame does not end exactly in the plane of the plaster
	k, m := w.m.kit, w.m
	room, inside := k.Grow(k.Inner(w.room.Polygon), reach), body.Areas()
	within := k.Offset(body, -1).Areas()
	var pieces []piece
	style := ink("A-ELEMENT", "visible")
	for _, e := range m.elements {
		if !m.carries(e) || !slices.Contains(e.Storeys, w.room.Storey) {
			continue
		}
		k.At(e.ID)
		for _, x := range e.Solids {
			foot := m.footOf([]geometry.Solid{x})
			if gapTo(foot, w.side) >= reach || foot.Gap(room) > 0 {
				continue
			}
			if !w.across(e, x) {
				tag := m.tagOf(e)
				deepest := coverOver(tag, flush)
				for _, p := range m.facesOf(x, w.frame, math.Inf(-1), tag, e.ID) {
					if low, high := p.outline.Bounds(); p.plane.Z(plane.Mid(low, high)) <= deepest {
						pieces = append(pieces, p)
					}
				}
				continue
			}
			deepest := math.Inf(-1)
			for _, p := range slices.Concat(x.Bottom, x.Top) {
				deepest = max(deepest, w.frame.depth(p.Plan()))
			}
			at := w.frame
			at.origin = at.origin.Add(min(0, deepest)-5, at.look)
			for _, s := range cutVertical(x, at) {
				if s = k.Intersection(moved(s, p2{0, -w.zero}), body); s.Area() > 100 {
					c.outline(s, style.of(e.ID))
					c.take(s, 0.5, 0)
				}
			}
		}
	}
	s := m.newScene(m.merge(pieces), shape{}, 0)
	lines := map[string][]line{}
	var ids []string
	for _, x := range s.edges() {
		id := s.faces[x.face].id
		if lines[id] == nil {
			ids = append(ids, id)
		}
		lines[id] = append(lines[id], line{{x.line[0][0], x.line[0][1] - w.zero}, {x.line[1][0], x.line[1][1] - w.zero}})
	}
	for _, id := range ids {
		for _, l := range dedupe(lines[id]) {
			shown, _ := l.Split(inside)
			shown = slices.DeleteFunc(shown, func(x line) bool { // on the outline of the wall: of a beam above the ceiling
				seen, _ := x.Split(within)
				return len(seen) == 0
			})
			for _, x := range shown { // which of two edges in one place came first does not show
				if a, b := x[0], x[len(x)-1]; cmp.Or(compare(even(a[0]), even(b[0])), compare(even(a[1]), even(b[1]))) > 0 {
					slices.Reverse(x)
				}
			}
			c.lines(shown, style.of(id))
			c.takeLines(c.mm(0.3), 0.2, shown...)
		}
	}
}

// across reports whether a member runs at the wall instead of along it.
func (w *roomWall) across(e *geometry.Element, x geometry.Solid) bool {
	const lies = 500 // mm in plan; less is a post
	var a, b p2
	if e.Axis != nil {
		a, b = e.Axis[0].Plan(), e.Axis[1].Plan()
	} else { // a row of joists has none: along the longest side
		for i, p := range x.Bottom {
			q := x.Bottom[(i+1)%len(x.Bottom)]
			if plane.Dist(p.Plan(), q.Plan()) > plane.Dist(a, b)+1 {
				a, b = p.Plan(), q.Plan()
			}
		}
	}
	return plane.Dist(a, b) > lies && math.Abs(plane.Unit(a, b).Dot(w.frame.look)) > 0.7
}
