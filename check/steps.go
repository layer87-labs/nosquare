package check

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	beforeDoor = 200.0 // mm in front of an opening that a tread or landing has to cover
	oneStep    = 420.0 // mm that somebody who walks through the 3D view climbs at once, see viewer/src/scene/walk.ts; no rule for building
)

// levelChange is how much higher the way on the far side of an opening is. Steps or a landing in front of it count, on
// either side, where they make the difference smaller.
func (c *checker) levelChange(o *geometry.Opening, inside, outside *geometry.Room) float64 {
	from, to := floorAt(inside, o.QuadInside), floorAt(outside, o.QuadOutside)
	change := to - from
	if math.Abs(change) <= 10 {
		return change
	}
	for _, a := range append(c.treads(inside, o.QuadInside, from), from) {
		for _, b := range append(c.treads(outside, o.QuadOutside, to), to) {
			if math.Abs(b-a) < math.Abs(change) {
				change = b - a
			}
		}
	}
	return change
}

func floorAt(r *geometry.Room, quad [4]geometry.Point3) float64 {
	return plane.NewSurface(r.Floor.Facets).Z(plane.Mid(quad[0].Plan(), quad[1].Plan()))
}

// treads is the height somebody stands at right in front of an opening, on steps or a landing over its whole width, if
// there are some. Only what was entered as steps counts, only when it is there and one can climb it.
func (c *checker) treads(r *geometry.Room, quad [4]geometry.Point3, floor float64) []float64 {
	a, b := quad[0].Plan(), quad[1].Plan()
	if plane.Dist(a, b) <= 2*tight {
		return nil
	}
	u := plane.Unit(a, b)
	n := plane.Left(u)
	if !r.Polygon.Contains(plane.Mid(a, b).Add(50, n)) {
		n = plane.P2{-n[0], -n[1]}
	}
	a, b = a.Add(tight, u).Add(tight, n), b.Add(-tight, u).Add(tight, n)
	free := c.Sound(plane.Ring{a, b, b.Add(beforeDoor, n), a.Add(beforeDoor, n)})
	var flights [][]geometry.Solid
	for _, e := range c.g.Elements {
		if e.Room != nil && *e.Room == r.ID && present(e.State) && c.g.Types[e.Type].Group == "stair" && c.entered(e.ID, "height") {
			flights = append(flights, slices.Concat(e.Solids, c.g.ObjectSolids(e)))
		}
	}
	for _, s := range c.g.Stairs { // without a known rise it has no solids
		if present(s.State) && s.Determined && s.Rise.Determined {
			flights = append(flights, s.Solids)
		}
	}
	best := math.Inf(-1)
	for _, solids := range flights {
		shapes := map[float64][]plane.Shape{}
		var tops []float64
		for _, s := range solids {
			if s.Role == "string" || s.Role == "riser" || len(s.Top) == 0 {
				continue
			}
			top := plane.R1(s.Top[0][2])
			if slices.ContainsFunc(s.Top, func(p geometry.Point3) bool { return plane.R1(p[2]-top) != 0 }) { // nobody stands on a slope
				continue
			}
			if shapes[top] == nil {
				tops = append(tops, top)
			}
			shapes[top] = append(shapes[top], plane.Polygon(plane.PlanRing(s.Top)))
		}
		slices.Sort(tops)
		here := floor
		for _, top := range tops {
			if top <= floor {
				continue
			}
			if top-here > oneStep || top >= quad[3][2] {
				break
			}
			here = top
			if top > best && c.Intersection(free, c.Union(shapes[top]...)).Area() > 0.98*free.Area() {
				best = top
			}
		}
	}
	if math.IsInf(best, -1) {
		return nil
	}
	return []float64{best}
}

// entered reports whether somebody gave a dimension, also as an estimate, and it is not only the usual one.
func (c *checker) entered(id, param string) bool {
	return slices.ContainsFunc(c.b.Observations, func(o *observation.Observation) bool {
		return o.Kind == observation.Dimension && o.Target.ID == id && o.Param == param
	})
}

// withoutSill says what is missing when something stands in front of a door between floors of different heights: without a
// height of its sill the door begins at the floor from which its wall counts.
func (c *checker) withoutSill(o *geometry.Opening, value float64) (text i18n.Text, ok bool) {
	if o.Rooms[0] == nil || o.Rooms[1] == nil || c.entered(o.ID, "sill_height") {
		return text, false
	}
	for i, quad := range [][4]geometry.Point3{o.QuadInside, o.QuadOutside} {
		r := c.rooms[*o.Rooms[i]]
		if r == nil || r.Floor == nil || len(r.Floor.Facets) == 0 {
			return text, false
		}
		if rise := floorAt(r, quad) - quad[0][2]; rise > 10 {
			return i18n.M("stands in the way of %s: %s mm; nobody has recorded how high the sill of this opening is, and the floor of %s lies %s mm higher than it is drawn",
				o.ID, number(value), r.ID, number(math.RoundToEven(rise))), true
		}
	}
	return text, false
}
