package geometry

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
)

// Furniture is the group of what can be carried away. Everything else is part of the house.
const furnitureGroup = "furniture"

// FixedGroup is the group of what is built into a room without dividing it, such as a partition.
const FixedGroup = "fixed"

// builtInGroups are those of objects from a template that say which of their measures nobody entered.
var builtInGroups = []string{"stair", FixedGroup, "outdoor"}

// Steps are a few steps within a storey, with a landing as the last one.
type Steps struct {
	Risers int     `json:"risers"`
	Rise   float64 `json:"rise"`
	// Going is that of the treads below the landing, absent when they differ or there are none.
	Going   *float64 `json:"going,omitempty"`
	Landing float64  `json:"landing"` // depth
	// ClearHeight is from the landing up to the ceiling, absent when nobody knows how high that is.
	ClearHeight *float64 `json:"clear_height,omitempty"`
}

// Movable reports whether an element is furniture and no part of the house: drawings show it only when asked to.
func (g *Geometry) Movable(e *Element) bool { return g.Group(e) == furnitureGroup }

// Group is what an element is switched and drawn with: that of its type, unless somebody said that it is built in or
// that it can be carried away.
func (g *Geometry) Group(e *Element) string { return groupOf(g.Types[e.Type].Group, e.Fixed) }

func groupOf(group string, fixed *bool) string {
	switch {
	case fixed == nil:
	case *fixed && group == furnitureGroup:
		return FixedGroup
	case !*fixed && slices.Contains(builtInGroups, group):
		return furnitureGroup
	}
	return group
}

// Overhead reports whether a type stands on posts above everything else, so that what lies below it stays to be seen.
func Overhead(kind string) bool { return kind == ShadeType || kind == TerraceRoofType }

// Guessed reports whether nobody entered one of these measures.
func (e *Element) Guessed(measures ...string) bool {
	return slices.ContainsFunc(measures, func(m string) bool { return slices.Contains(e.Assumed, m) })
}

// builtIn says about an object made from a template which measures of the drawing are the usual ones of the template,
// and describes it when it is steps.
func (w *work) builtIn(e *building.Element, key string) (assumed []string, steps *Steps) {
	t, ok := w.b.Registry.Type(e.Type)
	group := groupOf(t.Group, e.Fixed)
	if !ok || key == "" || !slices.Contains(builtInGroups, group) {
		return nil, nil
	}
	for _, p := range w.b.Template(e.Object).Params {
		if w.dims.get(e.ID, p.Name) == nil {
			assumed = append(assumed, p.Name)
		}
	}
	if group == "stair" {
		steps = w.out.Objects[key].steps()
	}
	return assumed, steps
}

// headroom is what is left between the landing and the ceiling above its middle.
func (w *work) headroom(s *Steps, e *Element) {
	if s == nil || e.Room == nil {
		return
	}
	i := slices.IndexFunc(w.out.Rooms, func(r *Room) bool { return r.ID == *e.Room })
	if i < 0 || !w.out.Rooms[i].ClearHeight.Determined || w.ceilings[*e.Room].Empty() {
		return
	}
	u := Point2(e.Direction)
	middle := e.Position.Plan().Add(s.Landing/2, Point2{-u[1], u[0]})
	if free := w.ceilings[*e.Room].Z(middle) - e.Position[2] - e.Size[2]; free > 0 {
		s.ClearHeight = pointer(r1(free))
	}
}

// steps reads risers and treads off a shape whose bodies have level tops, the lowest in front; nil when it is one block.
func (o *ObjectShape) steps() *Steps {
	type tread struct{ top, back, front float64 }
	var treads []tread
	for _, part := range o.Parts {
		for _, s := range part.Solids {
			top, back, front := s.Top[0][2], math.Inf(1), math.Inf(-1)
			for _, p := range s.Top {
				back, front = min(back, p[1]), max(front, p[1])
			}
			if i := slices.IndexFunc(treads, func(t tread) bool { return math.Abs(t.top-top) < 1 }); i >= 0 {
				treads[i].back, treads[i].front = min(treads[i].back, back), max(treads[i].front, front)
			} else {
				treads = append(treads, tread{top, back, front})
			}
		}
	}
	if len(treads) < 2 {
		return nil
	}
	slices.SortFunc(treads, func(a, b tread) int { return cmp.Compare(a.top, b.top) })
	last := treads[len(treads)-1]
	result := &Steps{Risers: len(treads), Rise: r1(last.top / float64(len(treads))), Landing: r1(last.front - last.back)}
	going, even := treads[0].front-treads[1].front, true
	for i := 1; i < len(treads); i++ {
		even = even && math.Abs(treads[i-1].front-treads[i].front-going) < 1
	}
	if even && going > 0 {
		result.Going = pointer(r1(going))
	}
	return result
}

// hasBuiltIn reports whether the file says more about an object than its shape.
func (g *Geometry) hasBuiltIn() bool {
	return slices.ContainsFunc(g.Elements, func(e *Element) bool { return e.Assumed != nil || e.Steps != nil || e.Fixed != nil }) ||
		g.Site != nil && slices.ContainsFunc(g.Site.Objects, func(o *SiteObject) bool { return o.Assumed != nil || o.Steps != nil || o.Fixed != nil })
}
