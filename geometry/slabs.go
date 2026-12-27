package geometry

import (
	"math"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	usualSlab    = 250.0 // on the ground and where nothing is known below
	thinnestSlab = 20.0
)

// foundation is what a storey stands on.
type foundation struct {
	below  *building.Storey
	plan   plane.Shape // of the storey below
	ground *float64    // level underside of floors that lie on the ground; nil when the storey stands on another one
}

// foundation finds out what a storey stands on. A storey over a small cellar lies on the ground beside it. A slab of
// known thickness needs no guess.
func (w *work) foundation(s *building.Storey) foundation {
	var f foundation
	if id := w.storeyBelow(s.ID); id != "" {
		f.below = w.b.Storey(id)
		if !w.part(JunctionsMissing, s.ID, func() { f.plan = union(w, w.outlines[id]) }) {
			return f
		}
	}
	if w.dims.get(s.ID, "slab_thickness") != nil {
		return f
	}
	if f.below != nil {
		above := true
		w.part(JunctionsMissing, s.ID, func() {
			own := union(w, w.outlines[s.ID])
			above = f.plan.Empty() || own.Empty() || w.Intersection(own, f.plan).Area() > 0.5*own.Area()
		})
		if above {
			return f
		}
	}
	lowest := w.elevation(s.ID)
	for _, r := range s.Rooms {
		if floors := w.floors[r.ID]; !floors.Empty() {
			for _, facet := range floors.Facets {
				for _, p := range facet {
					lowest = min(lowest, p[2])
				}
			}
		}
	}
	f.ground = pointer(math.RoundToEven(lowest/10)*10 - usualSlab)
	return f
}

// slabThickness of a room, or of its storey.
func (w *work) slabThickness(storey, room string) *Quantity {
	if q := w.dims.get(room, "slab_thickness"); q != nil {
		return q
	}
	return w.dims.get(storey, "slab_thickness")
}

func (w *work) slabs() {
	for _, s := range w.b.Storeys {
		f := w.foundation(s)
		byRoom := map[string]*Slab{}
		for _, r := range s.Rooms {
			w.At(r.ID)
			if w.Err() != nil {
				return
			}
			if _, ok := w.rings[r.ID]; ok && !w.floors[r.ID].Empty() {
				var slab *Slab
				if w.part(RoomIncomplete, r.ID, func() { slab = w.slab(s, r, f) }) {
					byRoom[r.ID] = slab
					w.out.Slabs = append(w.out.Slabs, slab)
				}
			}
		}
		w.underWalls(s, f, byRoom)
	}
}

// slab is the construction under a room: from the finished floor down to the ceilings below or to the ground.
func (w *work) slab(s *building.Storey, r *building.Room, f foundation) *Slab {
	result := &Slab{
		ID: "slab-" + strings.TrimPrefix(r.ID, "r-"), Storey: s.ID, Room: r.ID, State: r.Floor.State.Or(),
		Provenance: w.surfaceProvenance(r, floor), Determined: w.determined(r.Boundary...),
	}
	thickness := w.slabThickness(s.ID, r.ID)
	for _, facet := range w.floors[r.ID].Facets {
		ring, low := plane.PlanRing(facet), facet[0][2]
		for _, p := range facet {
			low = min(low, p[2])
		}
		if thickness != nil {
			top := low - w.buildUp(r.ID, floor).number()
			if low-top > 1 {
				result.Solids = append(result.Solids, w.prism("build_up", lift(ring, top), facet))
				facet = lift(ring, top)
			}
			result.Solids = append(result.Solids, w.prism("body", lift(ring, top-thickness.number()), facet))
			continue
		}
		over, carried := 0.0, false
		if w.floorKnown(r.ID) {
			over, carried = w.ceilingBelow(f, ring)
		}
		over = min(over, low-thinnestSlab)
		if !carried {
			over = low - usualSlab
		}
		if f.ground != nil || !carried { // a thickness that nobody has measured
			result.Provenance = observation.Assumed
		}
		if f.ground == nil {
			result.Solids = append(result.Solids, w.prism("body", lift(ring, over), facet))
			continue
		}
		if !carried {
			result.Solids = append(result.Solids, w.prism("body", lift(ring, *f.ground), facet))
			continue
		}
		shape, fit := plane.Polygon(ring), plane.Fit(facet)
		for _, half := range []struct {
			shape  plane.Shape
			bottom float64
		}{{w.Intersection(shape, f.plan), over}, {w.Difference(shape, f.plan), *f.ground}} {
			for _, p := range w.WithoutHoles(half.shape) {
				outline := p.Outline()
				result.Solids = append(result.Solids, w.prism("body", lift(outline, half.bottom), liftTo(outline, fit.Z)))
			}
		}
	}
	return result
}

// ceilingBelow is the highest ceiling of known height under a part of a floor, with the void above it.
func (w *work) ceilingBelow(f foundation, ring plane.Ring) (highest float64, found bool) {
	if f.below == nil {
		return 0, false
	}
	highest = math.Inf(-1)
	shape := w.Sound(ring)
	for _, r := range f.below.Rooms {
		other, ok := w.rings[r.ID]
		if !ok || w.ceilings[r.ID].Empty() || !w.ceilingKnown(r.ID) {
			continue
		}
		room := w.Sound(other)
		if !room.Near(shape, 0) || w.Intersection(room, shape).Area() <= 1e4 {
			continue
		}
		for _, facet := range w.ceilings[r.ID].Facets {
			for _, p := range facet {
				highest, found = max(highest, p[2]+w.voids[r.ID]), true
			}
		}
	}
	return highest, found
}

// underWalls continues the slabs of a storey below its walls, except where a wall of the storey below carries them.
func (w *work) underWalls(s *building.Storey, f foundation, byRoom map[string]*Slab) {
	type footprint struct {
		shape plane.Shape
		top   float64
	}
	var below []footprint
	for _, x := range w.out.Walls {
		if f.below == nil || x.Storey != f.below.ID || len(x.Solids) == 0 {
			continue
		}
		_, top := heightRange(x.Solids, 0)
		for _, r := range x.Footprint {
			below = append(below, footprint{plane.Polygon(r), top})
		}
	}
	for _, x := range w.out.Walls {
		if x.Storey != s.ID || len(x.Solids) == 0 {
			continue
		}
		w.At(x.ID)
		var first *Slab
		low, raw, guessed := math.Inf(1), math.Inf(1), false
		for _, face := range x.Faces {
			if face.Room == nil || byRoom[*face.Room] == nil {
				continue
			}
			slab := byRoom[*face.Room]
			guessed = guessed || w.slabThickness(s.ID, slab.Room) == nil
			if first == nil {
				first = slab
			}
			for _, solid := range slab.Solids {
				if solid.Role == "body" {
					bottom, top := heightRange([]Solid{solid}, 0)
					low, raw = min(low, bottom), min(raw, top)
				}
			}
		}
		if first == nil {
			continue
		}
		base, _ := heightRange(x.Solids, 0)
		if guessed || raw > base-1 {
			raw = base // the build-up of the floor is part of the slab
		}
		if guessed && f.ground != nil {
			low = *f.ground
		}
		if low > base-20 {
			continue
		}
		own, under := len(x.Solids), len(first.Solids)
		if !w.addition(JunctionsMissing, s.ID, func() {
			shape := union(w, x.Footprint)
			var carrying []plane.Shape
			for _, b := range below {
				carries := !w.levelKnown(s.ID) || w.levelKnown(f.below.ID) && b.top > base-60
				if carries && b.shape.Near(shape, 2) {
					carrying = append(carrying, b.shape)
				}
			}
			free := w.Difference(shape, w.Offset(w.Union(carrying...), 1))
			for _, hole := range w.slabCuts[s.ID] {
				free = w.Difference(free, hole)
			}
			for _, h := range w.spans[x.ID] { // a window over two storeys goes past the slab
				free = w.Difference(free, w.Band(h.jambs[:], 2000))
			}
			// walls of an old house do not stand exactly above each other: strips below 40 mm are no slab
			free = w.Intersection(w.open(free, 20), shape)
			for _, p := range w.WithoutHoles(free) {
				first.Solids = append(first.Solids, w.flatPrism("under_wall", p.Outline(), low, raw))
			}
			if raw == base {
				return
			}
			// the wall stands on the raw slab; in a doorway the floor goes through
			var doorways []plane.Shape
			for _, o := range w.out.Openings {
				if o.Wall == x.ID && o.QuadInside[0][2] < base+20 {
					doorways = append(doorways, w.Band([]Point2{o.QuadInside[0].Plan(), o.QuadInside[1].Plan()}, 2000))
				}
			}
			through := w.Union(doorways...)
			for _, p := range w.WithoutHoles(w.Intersection(free, through)) {
				first.Solids = append(first.Solids, w.flatPrism("build_up", p.Outline(), raw, base))
			}
			for _, p := range w.WithoutHoles(w.Difference(free, through)) {
				x.Solids = append(x.Solids, w.flatPrism("body", p.Outline(), raw, base))
			}
		}) {
			x.Solids, first.Solids = x.Solids[:own], first.Solids[:under]
		}
	}
}
