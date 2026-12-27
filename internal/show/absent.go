package show

import (
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
)

// spot is where something is recorded to be. Both empty: nobody knows.
type spot struct {
	storey, room string
	outside      bool // on the plot, on the roof or next door
}

// absent names what is recorded and has no place in the geometry, because something it needs is unknown or does not fit.
// Without that a picture would look complete.
func (s *scene) absent() {
	b := s.what.Model
	if b == nil {
		return
	}
	present := s.present()
	lost := func(id string, n building.Named, state building.State, at ...spot) {
		if present[id] || !slices.ContainsFunc(at, func(x spot) bool { return s.belongs(x, state) }) {
			return
		}
		if slices.ContainsFunc(s.g.Broken, func(x *geometry.Broken) bool { return x.ID == id }) {
			s.missing(id, n, state, "the program could not compute it, or what it belongs to; check says more")
			return
		}
		for _, x := range s.what.Skipped {
			if x.ID == id && !slices.Contains([]string{"undetermined", "position_missing"}, x.Rule) {
				s.missing(id, n, state, "what is recorded about it does not fit together or is incomplete; check says more")
				return
			}
		}
		s.missing(id, n, state, "a place it needs has not been measured")
	}
	for _, x := range b.Storeys {
		for _, r := range x.Rooms {
			lost(r.ID, r.Named, r.State, spot{storey: x.ID, room: r.ID}, spot{outside: true}) // the house names its rooms too
		}
		for _, w := range x.Walls {
			at := []spot{{storey: x.ID, outside: true}}
			for _, f := range w.Faces {
				at = append(at, spot{storey: x.ID, room: f.Room})
			}
			lost(w.ID, w.Named, w.State, at...)
		}
		for _, o := range x.Openings {
			at := []spot{{storey: x.ID, outside: true}}
			if w := b.Wall(o.Host); w != nil {
				for _, f := range w.Faces {
					at = append(at, spot{storey: x.ID, room: f.Room})
				}
			}
			lost(o.ID, o.Named, o.State, at...)
		}
	}
	for _, e := range b.Elements {
		lost(e.ID, e.Named, e.State, s.spotOf(e))
	}
	for _, y := range b.Systems {
		for _, n := range y.Nodes {
			lost(n.ID, n.Named, n.State, s.spotOfNode(n))
		}
		for _, x := range y.Segments {
			var at []spot
			for _, end := range []string{x.From, x.To} {
				if id, _, _ := strings.Cut(end, "/"); b.Node(id) != nil {
					at = append(at, s.spotOfNode(b.Node(id)))
				}
			}
			lost(x.ID, x.Named, x.State, at...)
		}
	}
}

// belongs says whether something at a place would be in this picture.
func (s *scene) belongs(x spot, state building.State) bool {
	nowhere := x == spot{}
	switch s.what.Of {
	case "house":
		if x.room != "" && !x.outside {
			if r := s.what.Model.Room(x.room); r != nil {
				if d := s.g.Types[r.Type]; d.Outdoor != nil && *d.Outdoor {
					return true
				}
			}
			return state == building.Planned
		}
		return true
	case "storey":
		return nowhere || x.storey == s.storey.ID
	}
	return nowhere || x.room == s.room.ID
}

func (s *scene) inRoom(id string) spot { return spot{storey: s.what.Model.Owner(id), room: id} }

func (s *scene) spotOf(e *building.Element) spot {
	b := s.what.Model
	switch {
	case e.Room != "":
		return s.inRoom(e.Room)
	case e.At != "" || e.Panels != nil || e.Shade != nil || len(e.Planes) > 0 || b.Outside(e.ID):
		return spot{outside: true}
	case e.Placement != nil:
		return s.spotOfPlacement(e.Placement)
	case e.From != "" && b.Storey(e.From) != nil: // a stair
		return spot{storey: e.From}
	}
	for _, id := range slices.Concat(e.Run, e.Line, e.Outline, e.Foot) {
		if b.Outside(id) {
			return spot{outside: true}
		}
		if storey := b.Owner(id); b.Storey(storey) != nil {
			return spot{storey: storey}
		}
	}
	return spot{}
}

func (s *scene) spotOfPlacement(p *building.Placement) spot {
	b := s.what.Model
	switch {
	case p.Host.Room != "":
		return s.inRoom(p.Host.Room)
	case p.Host.Point != "":
		return spot{outside: true}
	case b.Element(p.Host.Element) != nil:
		if on := b.Element(p.Host.Element); on.Placement == nil || on.Placement.Host.Element == "" { // no longer chain is possible
			return s.spotOf(on)
		}
	}
	return spot{}
}

func (s *scene) spotOfNode(n *building.Node) spot {
	switch {
	case n.Surface != nil:
		return s.inRoom(n.Surface.Host)
	case n.Placement != nil:
		return s.spotOfPlacement(n.Placement)
	}
	return spot{}
}

// present is everything that has a place in the geometry.
func (s *scene) present() map[string]bool {
	g, result := s.g, map[string]bool{}
	for _, x := range g.Rooms {
		result[x.ID] = true
	}
	for _, x := range g.Walls {
		result[x.ID] = true
	}
	for _, x := range g.Openings {
		result[x.ID] = true
	}
	for _, x := range g.Roofs {
		result[x.ID] = true
	}
	for _, x := range g.Solar {
		result[x.ID] = true
	}
	for _, x := range g.Stairs {
		result[x.ID] = true
	}
	for _, x := range g.Elements {
		result[x.ID] = true
	}
	for _, x := range g.SlabOpenings {
		result[x.ID] = true
	}
	for _, x := range g.Around {
		result[x.ID] = true
	}
	for _, y := range g.Systems {
		for _, x := range y.Nodes {
			result[x.ID] = true
		}
		for _, x := range y.Segments {
			result[x.ID] = true
		}
	}
	if g.Site != nil {
		for _, list := range [][]*geometry.SiteItem{items(g.Site.Areas, func(x *geometry.SiteArea) *geometry.SiteItem { return &x.SiteItem }),
			items(g.Site.Barriers, func(x *geometry.Barrier) *geometry.SiteItem { return &x.SiteItem }),
			items(g.Site.Objects, func(x *geometry.SiteObject) *geometry.SiteItem { return &x.SiteItem }),
			items(g.Site.Trenches, func(x *geometry.Trench) *geometry.SiteItem { return &x.SiteItem }),
			items(g.Site.Banks, func(x *geometry.Bank) *geometry.SiteItem { return &x.SiteItem })} {
			for _, x := range list {
				result[x.ID] = true
			}
		}
	}
	return result
}

func items[T any](list []T, item func(T) *geometry.SiteItem) []*geometry.SiteItem {
	result := make([]*geometry.SiteItem, len(list))
	for i, x := range list {
		result[i] = item(x)
	}
	return result
}
