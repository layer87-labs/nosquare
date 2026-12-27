package survey

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// What moves because of new measurements, although nobody has edited it.

const leastMove = 1.0 // mm; what changes by less is only counted

// Moved says how a computed form changes. Lengths are mm. A value that is missing was, or is, not known.
type Moved struct {
	By          *float64         `json:"by_mm,omitempty"` // in plan; of a room, wall or area its point that moves most
	From        *geometry.Point2 `json:"from_mm,omitempty"`
	To          *geometry.Point2 `json:"to_mm,omitempty"`
	Place       string           `json:"place,omitempty"` // new or lost, when there is only one of both
	Ground      *Values          `json:"ground_mm,omitempty"`
	GroundBy    *float64         `json:"ground_by_mm,omitempty"` // of a bank or a wall outside: the point whose height changes most
	Height      *Values          `json:"height_mm,omitempty"`    // of a bank, halfway along
	Area        *Values          `json:"area_m2,omitempty"`
	Floor       *Values          `json:"floor_mm,omitempty"` // height of the floor of a room
	Thickness   *Values          `json:"thickness_mm,omitempty"`
	ClearHeight *Values          `json:"clear_height_mm,omitempty"`
	Size        *SizeChange      `json:"size_mm,omitempty"`
	Sill        *Values          `json:"sill_mm,omitempty"`
}

// SizeChange has the sizes of a thing that change.
type SizeChange struct {
	Width  *Values `json:"width,omitempty"`
	Depth  *Values `json:"depth,omitempty"`
	Height *Values `json:"height,omitempty"`
}

// Values are a number before and after.
type Values struct {
	Before *float64 `json:"before,omitempty"`
	After  *float64 `json:"after,omitempty"`
}

// form is what a comparison needs of the geometry of an object, so that the geometry itself can be let go.
type form struct {
	Named
	at                              *geometry.Point2 // of a point
	points                          []string
	ground, area, thickness, height *float64
	step                            bool        // a bank or a wall outside, whose heights count
	fall                            *float64    // of a bank
	size                            [3]*float64 // width, depth and height, without what follows from points
	sill, floor                     *float64
	laid                            [][]geometry.Point3 // of a planned surface: the ground below it and its own height
}

func formsOf(ctx context.Context, g *geometry.Geometry) map[string]form {
	name := func(n building.Named) string {
		if n.Name != nil {
			return *n.Name
		}
		return ""
	}
	forms := make(map[string]form, len(g.Points)+len(g.Rooms)+len(g.Walls))
	for _, p := range g.Points {
		f := form{Named: Named{Kind: "point", ID: p.ID}}
		if p.Label != nil {
			f.Name = *p.Label
		}
		if p.X != nil && p.Y != nil {
			f.at = &geometry.Point2{*p.X, *p.Y}
		}
		if p.Ground != nil {
			f.ground = p.Ground.Value
		}
		forms[p.ID] = f
	}
	for _, r := range g.Rooms {
		f := form{Named: Named{"room", r.ID, name(r.Named)}, points: r.Points, area: r.Area.Value}
		if r.ClearHeight.Determined {
			f.height = new(r.ClearHeight.Max)
		}
		f.floor = middleOf(r.Floor)
		forms[r.ID] = f
	}
	for _, w := range g.Walls {
		f := form{Named: Named{"wall", w.ID, name(w.Named)}}
		if w.Thickness.Determined {
			f.thickness = new(w.Thickness.Mean) // a copy, or the whole wall would stay
		}
		for _, face := range w.Faces {
			f.points = append(f.points, face.Points...)
		}
		forms[w.ID] = f
	}
	for _, o := range g.Openings {
		forms[o.ID] = form{Named: Named{"opening", o.ID, name(o.Named)}, size: [3]*float64{copied(o.Width.Value), nil, copied(o.Height.Value)},
			sill: copied(o.SillHeight.Value)}
	}
	for _, x := range g.Elements {
		f := form{Named: Named{"element", x.ID, name(x.Named)}, size: sizeOf(x.Size)}
		if x.Axis != nil { // its length is that between two points
			f.size[0] = nil
		}
		forms[x.ID] = f
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			forms[n.ID] = form{Named: Named{"node", n.ID, name(n.Named)}, size: sizeOf(n.Size)}
		}
	}
	if s := g.Site; s != nil {
		for _, x := range s.Objects {
			forms[x.ID] = form{Named: Named{"element", x.ID, name(x.Named)}, size: sizeOf(x.Size)}
		}
		f := form{Named: Named{"plot", s.ID, name(s.Named)}} // also without a boundary, so that a first one is told
		if s.Boundary != nil {
			f.points, f.area = s.Boundary.Points, s.Boundary.Area.Value
		}
		forms[s.ID] = f
		today := g.Today(plane.NewKit(ctx))
		for _, a := range s.Areas {
			f := form{Named: Named{"element", a.ID, name(a.Named)}, points: a.Points, area: today.Area(a)}
			if a.State == building.Planned {
				f.laid = append(today.OnTerrain(today.Extent(a)), a.Planned)
			}
			forms[a.ID] = f
		}
		for _, x := range s.Banks {
			forms[x.ID] = form{Named: Named{"element", x.ID, name(x.Named)}, points: x.Points, step: true, fall: heightOf(x)}
		}
		for _, x := range s.Barriers {
			forms[x.ID] = form{Named: Named{"element", x.ID, name(x.Named)}, points: x.Points, step: true}
		}
	}
	return forms
}

// copied keeps a number without the object that it is part of.
func copied(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return new(*v)
}

func sizeOf(size [3]float64) (all [3]*float64) {
	for i, v := range size {
		all[i] = new(v)
	}
	return all
}

// middleOf is the mean height of a surface.
func middleOf(s *geometry.Surface) *float64 {
	if s == nil || !s.Determined {
		return nil
	}
	sum, n := 0.0, 0.0
	for _, facet := range s.Facets {
		for _, p := range facet {
			sum, n = sum+p[2], n+1
		}
	}
	if n == 0 {
		return nil
	}
	return new(math.Round(10*sum/n) / 10)
}

func heightOf(x *geometry.Bank) *float64 {
	if x.Height == nil || x.Height.Value == nil {
		return nil
	}
	return new(*x.Height.Value)
}

// move compares two forms of one object. more is false when it changes by less than leastMove, any when it does not change.
func move(before, after map[string]form, id string) (m Moved, more, changes bool) {
	was, is := before[id], after[id]
	values := func(a, b *float64, least float64) *Values {
		switch {
		case a == nil && b == nil || a != nil && b != nil && *a == *b:
			return nil
		case a == nil || b == nil || math.Abs(*a-*b) >= least:
			more = true
		}
		changes = true
		return &Values{a, b}
	}
	m.Ground, m.Area = values(was.ground, is.ground, leastMove), values(was.area, is.area, 0.01)
	m.Thickness, m.ClearHeight = values(was.thickness, is.thickness, leastMove), values(was.height, is.height, leastMove)
	m.Floor = values(was.floor, is.floor, leastMove)
	m.Sill = values(was.sill, is.sill, leastMove)
	if s := (SizeChange{values(was.size[0], is.size[0], leastMove), values(was.size[1], is.size[1], leastMove),
		values(was.size[2], is.size[2], leastMove)}); s != (SizeChange{}) {
		m.Size = &s
	}
	switch {
	case was.at != nil && is.at != nil && *was.at != *is.at:
		by := math.Round(10*math.Hypot(was.at[0]-is.at[0], was.at[1]-is.at[1])) / 10
		m.From, m.To, m.By, changes, more = was.at, is.at, &by, true, more || by >= leastMove
	case was.at == nil && is.at != nil:
		m.To, m.Place, changes, more = is.at, "new", true, true
	case was.at != nil && is.at == nil:
		m.From, m.Place, changes, more = was.at, "lost", true, true
	}
	m.Height = values(was.fall, is.fall, leastMove)
	most, higher := 0.0, 0.0
	for _, p := range is.points {
		if a, b := before[p].ground, after[p].ground; is.step && a != nil && b != nil {
			higher = max(higher, math.Abs(*a-*b))
		}
		if a, b := before[p].at, after[p].at; a != nil && b != nil {
			most = max(most, math.Hypot(a[0]-b[0], a[1]-b[1]))
		}
	}
	if most = math.Round(10*most) / 10; most > 0 {
		m.By, changes, more = &most, true, more || most >= leastMove
	}
	if higher = math.Round(10*higher) / 10; higher > 0 {
		m.GroundBy, changes, more = &higher, true, more || higher >= leastMove
	}
	return m, more, changes
}

// tellMoves adds what the new geometry moves to what was edited: first what goes furthest. The tally stays that of what is
// written in the model.
func (d *Difference) tellMoves(before, after map[string]form) {
	edited := map[string]int{}
	for i, c := range d.Changed {
		edited[c.ID] = i
	}
	for i, x := range d.Added {
		if x.Kind == "plot" {
			d.Added[i].Area = after[x.ID].area
		}
	}
	var moved []ChangedObject
	for id, is := range after {
		if _, there := before[id]; !there {
			continue // it is new, and listed as such
		}
		m, more, changes := move(before, after, id)
		if i, listed := edited[id]; listed && changes {
			d.Changed[i].Moved = &m
		} else if more {
			moved = append(moved, ChangedObject{Named: is.Named, Fields: map[string]FieldChange{}, Moved: &m})
		} else if changes && is.Kind == "point" {
			d.MovedLess++
		}
	}
	far := func(c ChangedObject) float64 {
		if c.Moved.By == nil {
			return 0
		}
		return *c.Moved.By
	}
	slices.SortFunc(moved, func(a, b ChangedObject) int { return cmp.Or(cmp.Compare(far(b), far(a)), cmp.Compare(a.ID, b.ID)) })
	room := max(shownObjects-len(d.Added)-len(d.Changed)-len(d.Removed), 0)
	if len(moved) > room {
		d.More += len(moved) - room
		moved = moved[:room]
	}
	d.Changed = append(d.Changed, moved...)
}
