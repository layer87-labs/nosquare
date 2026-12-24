package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// NicheType is a recess in one face of a wall: below a window, for a radiator, for a shelf.
const NicheType = "core:niche"

// backOfNiche is the least material behind a niche that is drawn; a deeper niche is reported, not cut through.
const backOfNiche = 20.0

// niche is a recess that could be placed in a wall.
type niche struct {
	e             *building.Element
	room          string
	from, to      float64 // along the wall
	bottom, top   float64
	cut           float64 // the depth that is taken out of the wall
	centre        Point2  // on the face
	u, into       Point2  // along the face and into the wall
	size          [3]float64
	sizes         Provenance
	sigma         float64
	provenance    Provenance
	determined    bool
	width, height float64
}

// rect is the recess in plan, from depth a to depth b behind the face, wider by spare on both sides.
func (n *niche) rect(a, b, spare float64) plane.Ring {
	return plane.Rectangle(n.centre, n.u, n.into, [2]float64{-n.width/2 - spare, n.width/2 + spare}, [2]float64{a, b})
}

// placedBy is the weakest source of a place on a wall: of the distance along it and of the height above the floor. A
// dimension goes before a position observation; without either, the value is assumed.
func placedBy(rows []*observation.Observation, offset, height *Quantity) Provenance {
	position := observation.Dominant(rows)
	along, up := position, position
	if offset != nil {
		along = offset.Provenance
	}
	if height != nil {
		up = height.Provenance
	}
	return observation.Weakest(along, up)
}

// niches are the recesses in the faces of one wall. Its width, height, depth, the height of its lower edge
// (sill_height) and the distance from the anchor to its near side (offset) are dimensions; a position observation
// stands in for the last two.
func (w *work) niches(shape *wallShape) []*niche {
	var out []*niche
	for _, e := range w.b.Elements {
		if e.Type != NicheType || e.Placement == nil || e.Placement.Host.Room == "" {
			continue
		}
		p := e.Placement
		side := slices.IndexFunc(shape.wall.Faces, func(f building.Face) bool {
			points := w.face(f)
			return f.Room == p.Host.Room && !slices.ContainsFunc(p.Host.Edge, func(id string) bool { return !slices.Contains(points, id) })
		})
		if side < 0 || side > 1 {
			continue
		}
		w.At(e.ID)
		points := w.facePoints(p.Host.Room, "", p.Host.Edge)
		ends := [2]string{points[0], points[len(points)-1]}
		if p.Anchor != ends[0] {
			ends = [2]string{ends[1], ends[0]}
		}
		if !w.known(ends[:]...) {
			w.skip(e.ID, "position_missing", e.ID)
			continue
		}
		rows := w.positions[e.ID]
		total, along, sill := 0.0, 0.0, 0.0
		for _, o := range rows {
			weight := 1 / (o.Sigma * o.Sigma)
			total, along, sill = total+weight, along+weight*o.Along, sill+weight*o.Height
		}
		if total > 0 {
			along, sill = along/total, sill/total
		}
		size, provenance := w.sizes(e.ID, e.Type)
		offset := w.dims.get(e.ID, "offset")
		if offset != nil {
			along = *offset.Value + size[0]/2
		} else if total == 0 {
			w.skip(e.ID, "position_missing", e.ID)
			continue
		}
		height := w.dims.get(e.ID, "sill_height")
		if height != nil {
			sill = height.number()
		}

		a, b := w.xy[ends[0]], w.xy[ends[1]]
		n := &niche{e: e, room: p.Host.Room, size: size, sizes: provenance, width: size[0], height: size[2],
			u: plane.Unit(a, b), determined: w.determined(ends[:]...), sigma: r1(w.sigma(ends[:]...)),
			provenance: observation.Weakest(placedBy(rows, offset, height), w.weakest(ends[:]...))}
		n.centre = a.Add(along, n.u)
		t := shape.along(n.centre)
		across := shape.at(1-side, t).Sub(shape.at(side, t))
		thickness := math.Hypot(across[0], across[1])
		if thickness < 1 {
			continue
		}
		n.into = plane.Left(n.u)
		if n.into[0]*across[0]+n.into[1]*across[1] < 0 {
			n.into = Point2{-n.into[0], -n.into[1]}
		}
		n.cut = size[1]
		if size[1] >= thickness-1 {
			w.skip(e.ID, "niche_too_deep", e.ID, shape.wall.ID)
			n.cut = max(thickness-backOfNiche, 0)
		}
		ta, tb := shape.along(n.centre.Add(-n.width/2, n.u)), shape.along(n.centre.Add(n.width/2, n.u))
		n.from, n.to = min(ta, tb), max(ta, tb)
		if n.from < shape.from-1 || n.to > shape.to+1 {
			w.skip(e.ID, "opening_outside_wall", e.ID, shape.wall.ID)
		}
		n.from, n.to = max(n.from, shape.from), min(n.to, shape.to)
		n.to = max(n.to, n.from)
		n.bottom = w.floorZ(n.room, n.centre) + sill
		n.top = n.bottom + n.height
		out = append(out, n)
	}
	return out
}

// overlaps reports recesses that share wall with an opening or with each other.
func (w *work) overlaps(niches []*niche, holes []hole) {
	const tolerance = 10.0
	shared := func(a0, a1, b0, b1 float64) bool { return min(a1, b1)-max(a0, b0) > tolerance }
	for i, n := range niches {
		for _, h := range holes {
			if shared(n.from, n.to, h.from, h.to) && shared(n.bottom, n.top, h.low(n.centre), h.high(n.centre)) {
				w.skip(n.e.ID, "niche_overlaps", n.e.ID, h.opening)
			}
		}
		for _, o := range niches[i+1:] {
			if o.room == n.room && shared(n.from, n.to, o.from, o.to) && shared(n.bottom, n.top, o.bottom, o.top) {
				w.skip(n.e.ID, "niche_overlaps", n.e.ID, o.e.ID)
			}
		}
	}
}

// recessed is extent.solids for a piece of wall from which the recesses are taken out.
func (w *work) recessed(e *extent, role string, shape plane.Shape, low, high func(Point2) float64, niches []*niche) []Solid {
	if len(niches) == 0 {
		return e.solids(role, shape, low, high)
	}
	n, rest := niches[0], niches[1:]
	ceiling := func(z float64) func(Point2) float64 {
		switch {
		case high != nil:
			return func(p Point2) float64 { return min(high(p), z) }
		case e.top == "roof":
			return constant(z)
		}
		return func(p Point2) float64 { return min(e.end(p), z) }
	}
	floor := func(z float64) func(Point2) float64 {
		if low == nil {
			return constant(max(e.bottom, z))
		}
		return func(p Point2) float64 { return max(low(p), z) }
	}
	result := w.recessed(e, role, shape, low, ceiling(n.bottom), rest)
	for _, part := range w.Parts(w.Difference(shape, w.Sound(n.rect(-1, n.cut, 50)))) {
		result = append(result, w.recessed(e, role, part, floor(n.bottom), ceiling(n.top), rest)...)
	}
	return append(result, w.recessed(e, role, shape, floor(n.top), high, rest)...)
}

// recess is the element of a placed niche: a thin plate that is its back.
func (w *work) recess(e *building.Element) *Element {
	n := w.recesses[e.ID]
	if n == nil {
		return nil
	}
	return &Element{
		Room: &n.room, Position: n.centre.At(n.bottom).Round(), Direction: vector4(n.u), Size: n.size, SizeProvenance: n.sizes,
		Solids: []Solid{w.flatPrism("body", n.rect(max(n.cut-5, 0), n.cut, 0), n.bottom, n.top)},
		Sigma:  &n.sigma, Provenance: n.provenance, Determined: n.determined,
	}
}
