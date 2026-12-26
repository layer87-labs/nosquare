package check

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	underSlab = 100.0    // mm below a ceiling within which a beam still belongs to it, so that it lies across a hole there
	throughUp = 10_000.0 // mm by which a chimney goes on above the last ceiling, as for solar panels
)

// gap is a place that beams, joists and rafters go around.
type gap struct {
	id, floor string
	bodies    []body
	beside    []string                   // things whose own gap is the same one
	deeper    func(depth float64) []body // of a window in the roof: with what lies that far below the roof as well
}

// spanning reports whether something lies from support to support and is cut where a hole is.
func spanning(kind string) bool {
	switch kind {
	case "core:beam", "core:boxed_beam", "core:joists", "core:rafter", "core:purlin", "core:collar_tie", "core:upstand_beam":
		return true
	}
	return false
}

// members finds those that run through a roof window, a chimney, a stair or an opening in a slab.
func (c *checker) members() {
	var members []*geometry.Element
	for _, e := range c.g.Elements {
		if spanning(e.Type) && e.State != building.Removed && len(e.Solids) > 0 {
			members = append(members, e)
		}
	}
	if len(members) == 0 {
		return
	}
	gaps := c.gaps()
	for _, e := range members {
		if c.Err() != nil {
			return
		}
		pieces := make([][]body, len(e.Solids))
		for i, s := range e.Solids {
			pieces[i] = c.bodies(s)
		}
		var met []string
		for _, x := range gaps {
			if x.floor != c.floats(e.ID) || slices.ContainsFunc(x.beside, func(id string) bool { return slices.Contains(met, id) }) {
				continue
			}
			bodies := x.bodies
			if x.deeper != nil && e.Type == "core:rafter" { // lies in the roof or right below it
				bodies = x.deeper(e.Size[2])
			}
			var hit []int
			for i, piece := range pieces {
				if c.Stopped() {
					return
				}
				if slices.ContainsFunc(piece, func(p body) bool {
					return slices.ContainsFunc(bodies, func(b body) bool { return p.box.near(b.box, 0, false) && c.inside(&p.Convex, &b.Convex) > tight })
				}) {
					hit = append(hit, i)
				}
			}
			if len(hit) > 0 {
				met = append(met, x.id)
				text, count := c.where(e, x.id, bodies, hit)
				f := newFinding("member_in_opening", []string{e.ID, x.id}, x.id).with(float64(count), "")
				f.say(text)
				c.add(f)
			}
		}
	}
}

// where says which members of a row, or which part of a single one, run through an opening, and how many they are.
func (c *checker) where(e *geometry.Element, id string, bodies []body, hit []int) (text i18n.Text, count int) {
	each := 1 // solids of one member
	if e.Count > 0 && len(e.Solids)%e.Count == 0 {
		each = len(e.Solids) / e.Count
	}
	var places []int
	for _, i := range hit {
		if k := i / each; !slices.Contains(places, k) {
			places = append(places, k)
		}
	}
	source := c.b.Element(e.ID)
	switch {
	case e.Count > 0 && source != nil && source.Towards != "":
		var numbers []string
		number := 0
		for k := range e.Count {
			for number++; slices.Contains(source.Omit, number); number++ { // counted like those that are left out
			}
			if slices.Contains(places, k) {
				numbers = append(numbers, strconv.Itoa(number))
			}
		}
		return i18n.M("runs through %s: no. %s of the row", id, strings.Join(numbers, ", ")), len(places)
	case len(e.Solids) > each:
		return i18n.M("runs through %s with %d of %d pieces", id, len(places), len(e.Solids)/each), len(places)
	case e.Axis != nil:
		a, b := e.Axis[0], e.Axis[1]
		if a[2] == b[2] { // the axis lies at the underside
			a[2], b[2] = a[2]+e.Size[2]/2, b[2]+e.Size[2]/2
		}
		from, to := 1.0, 0.0
		for i := range bodies {
			if s, t, ok := bodies[i].Span(a, b); ok {
				from, to = min(from, s), max(to, t)
			}
		}
		if length := plane.Dist3(a, b); from < to {
			return i18n.M("runs through %s, %s to %s mm from its first point", id, number(math.RoundToEven(from*length)), number(math.RoundToEven(to*length))), 1
		}
	}
	return i18n.M("runs through %s", id), 1
}

func (c *checker) gaps() (result []gap) {
	add := func(x gap) {
		if len(x.bodies) > 0 {
			result = append(result, x)
		}
	}
	planes := map[geometry.OnRoof]*geometry.RoofPlane{}
	for _, r := range c.g.Roofs {
		for i := range r.Planes {
			planes[geometry.OnRoof{Roof: r.ID, Plane: r.Planes[i].ID}] = &r.Planes[i]
		}
		if r.Type != geometry.RoofWindowType || r.State == building.Removed {
			continue
		}
		var solids []geometry.Solid // a window with corners of its own
		for _, p := range r.Planes {
			solids = append(solids, geometry.Solid{Bottom: p.Underside, Top: p.Ring})
		}
		add(gap{id: r.ID, bodies: c.bodies(solids...)})
	}
	highest := ""
	if n := len(c.g.Storeys); n > 0 {
		highest = c.g.Storeys[n-1].ID
	}
	for _, e := range c.g.Elements {
		if e.State == building.Removed || len(e.Solids) == 0 {
			continue
		}
		t, _ := c.b.Registry.Type(e.Type)
		switch {
		case e.Type == geometry.RoofWindowType && e.On != nil && planes[*e.On] != nil:
			thickness := 0.0
			if v := planes[*e.On].Thickness.Value; v != nil {
				thickness = *v
			}
			shaft := func(depth float64) []body { return c.bodies(shaftBelow(e.Solids[0].Top, thickness+depth)) }
			add(gap{id: e.ID, bodies: shaft(0), deeper: shaft})
		case t.IFC == "IfcChimney":
			solids := slices.Clone(e.Solids)
			if slices.Contains(e.Storeys, highest) {
				for i := range solids {
					solids[i].Top = lifted(solids[i].Top, throughUp)
				}
			}
			add(gap{id: e.ID, floor: c.floats(e.ID), bodies: c.bodies(solids...)})
		}
	}
	level := map[string]*float64{}
	below := map[string]string{} // the storey under each
	for i, s := range c.g.Storeys {
		if level[s.ID] = s.Elevation.Value; i > 0 {
			below[s.ID] = c.g.Storeys[i-1].ID
		}
	}
	open := map[string]bool{} // stairs that go through a floor or a ceiling
	for _, x := range c.g.Rooms {
		if r := c.b.Room(x.ID); r != nil {
			for _, id := range slices.Concat(r.Floor.Openings, r.Ceiling.Openings) {
				open[id] = true
			}
		}
	}
	for _, s := range c.g.Stairs {
		top := level[s.To]
		if s.State == building.Removed || !open[s.ID] || top == nil || level[s.From] == nil {
			continue
		}
		var solids []geometry.Solid // what is free above its steps
		for _, x := range s.Solids {
			if up := lifted(x.Top, 0); x.Role != "string" && x.Role != "riser" && up[0][2] < *top {
				for i := range up {
					up[i][2] = *top
				}
				solids = append(solids, geometry.Solid{Bottom: x.Top, Top: up})
			}
		}
		add(gap{id: s.ID, bodies: c.bodies(solids...)})
	}
	for _, o := range c.g.SlabOpenings {
		if o.State == building.Removed {
			continue
		}
		var solids []geometry.Solid
		for _, storey := range o.Storeys {
			top := level[storey]
			if top == nil {
				continue
			}
			low := *top
			for _, s := range c.g.Slabs {
				if s.Storey == storey && s.State != building.Removed {
					for _, x := range s.Solids {
						low = min(low, x.Bottom[0][2])
					}
				}
			}
			for _, r := range c.g.Rooms { // a ceiling below may hang under the slab
				if r.Storey == below[storey] && r.Ceiling != nil && len(r.Ceiling.Facets) > 0 && level[r.Storey] != nil && plane.Polygon(r.Polygon).Near(plane.Polygon(o.Outline), 0) {
					if z := plane.NewSurface(r.Ceiling.Facets).Z(plane.Polygon(o.Outline).Inside()); z < *top {
						low = min(low, z)
					}
				}
			}
			solids = append(solids, geometry.Solid{Bottom: flat(o.Outline, low-underSlab), Top: flat(o.Outline, *top)})
		}
		x := gap{id: o.ID, bodies: c.bodies(solids...)}
		if o.Around != "" {
			x.beside = []string{o.Around}
		}
		add(x)
	}
	return result
}

func flat(ring plane.Ring, z float64) []geometry.Point3 {
	result := make([]geometry.Point3, len(ring))
	for i, p := range ring {
		result[i] = p.At(z)
	}
	return result
}

func lifted(ring []geometry.Point3, by float64) []geometry.Point3 {
	result := slices.Clone(ring)
	for i := range result {
		result[i][2] += by
	}
	return result
}

// shaftBelow is what lies below a window in a slope, at right angles to it.
func shaftBelow(top []geometry.Point3, depth float64) geometry.Solid {
	fit := plane.Fit(top)
	down := depth / math.Hypot(1, fit.Gradient())
	bottom := slices.Clone(top)
	for i := range bottom {
		bottom[i][0], bottom[i][1], bottom[i][2] = bottom[i][0]+fit.A*down, bottom[i][1]+fit.B*down, bottom[i][2]-down
	}
	return geometry.Solid{Bottom: bottom, Top: top}
}
