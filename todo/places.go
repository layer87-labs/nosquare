package todo

import (
	"cmp"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// index says where every object of a building is.
type index struct {
	room, storey map[string]string
	at           map[string]plane.P2 // a point of the object in the plan of its storey
	names        map[string]building.Named
	rooms        map[string]*geometry.Room
}

func middle(points []plane.P2) plane.P2 {
	var m plane.P2
	for _, p := range points {
		m[0] += p[0] / float64(len(points))
		m[1] += p[1] / float64(len(points))
	}
	return m
}

func places(g *geometry.Result) *index {
	x := &index{room: map[string]string{}, storey: map[string]string{}, at: map[string]plane.P2{},
		names: map[string]building.Named{}, rooms: map[string]*geometry.Room{}}
	set := func(id, room, storey string, named building.Named, at ...plane.P2) {
		x.room[id], x.storey[id], x.names[id] = room, storey, named
		if len(at) > 0 {
			x.at[id] = middle(at)
		}
	}
	for _, s := range g.Geometry.Storeys {
		set(s.ID, "", s.ID, s.Named)
	}
	for _, r := range g.Geometry.Rooms {
		x.rooms[r.ID] = r
		set(r.ID, r.ID, r.Storey, r.Named, r.Polygon...)
	}
	for _, o := range g.Geometry.Openings {
		room := ""
		for _, r := range o.Rooms {
			if r != nil && room == "" {
				room = *r
			}
		}
		set(o.ID, room, o.Storey, o.Named, plane.P2{o.QuadInside[0][0], o.QuadInside[0][1]}, plane.P2{o.QuadInside[1][0], o.QuadInside[1][1]})
	}
	for _, w := range g.Geometry.Walls {
		room, points := "", []plane.P2{}
		for _, f := range w.Faces {
			if f.Room != nil && room == "" {
				room = *f.Room
			}
			for _, p := range f.Line {
				points = append(points, plane.P2(p))
			}
		}
		set(w.ID, room, w.Storey, building.Named{}, points...)
	}
	for _, s := range g.Geometry.Systems {
		for _, n := range s.Nodes {
			set(n.ID, n.Room, n.Storey, n.Named, plane.P2{n.Position[0], n.Position[1]})
		}
	}
	for _, e := range g.Geometry.Elements {
		room := ""
		if e.Room != nil {
			room = *e.Room
		}
		set(e.ID, room, e.Storey, e.Named, plane.P2{e.Position[0], e.Position[1]})
	}
	if site := g.Geometry.Site; site != nil {
		plan := func(points []geometry.Point3) (out []plane.P2) {
			for _, p := range points {
				out = append(out, p.Plan())
			}
			return out
		}
		for _, a := range site.Areas {
			set(a.ID, "", "", a.Named, plan(a.Ring)...)
		}
		for _, b := range site.Barriers {
			set(b.ID, "", "", b.Named, plan(b.Line)...)
		}
		for _, b := range site.Banks {
			set(b.ID, "", "", b.Named, plan(b.Top)...)
		}
		for _, o := range site.Objects {
			set(o.ID, "", "", o.Named, o.Position.Plan())
		}
		for _, t := range site.Trenches {
			set(t.ID, "", "", t.Named, plan(t.Line)...)
		}
	}
	return x
}

func (x *index) roomName(id, lang string) string {
	r := x.rooms[id]
	if r == nil {
		return id
	}
	return nameOf(r.Named, lang, id)
}

func nameOf(n building.Named, lang, otherwise string) string {
	if name := n.Names[lang]; name != "" {
		return name
	}
	if n.Name != nil {
		return cmp.Or(*n.Name, otherwise)
	}
	return otherwise
}

// name is the place as people read it: the room, and the object when it is not the room itself.
func (x *index) name(b *building.Building, id, lang string) string {
	if id == "" {
		return i18n.T(lang, "the building")
	}
	room := x.room[id]
	if room == id {
		return x.roomName(id, lang)
	}
	kind, _ := b.Kind(id)
	t, _ := b.Registry.Type(kind)
	name := nameOf(x.names[id], lang, cmp.Or(t.Names[lang], t.Names["en"], id))
	if room == "" {
		return name
	}
	return x.roomName(room, lang) + ", " + name
}
