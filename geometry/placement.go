package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// position is where something with a placement ends up.
type position struct {
	position   Point3
	u, n       Point2 // along the edge, into the room
	room       string
	element    *string
	sigma      float64
	provenance Provenance
	determined bool
	on         []string // points that give the place
	ground     *Ground  // outside
}

// place turns a placement and its position observations into coordinates: along the edge, into the room, up. It
// returns nil, and leaves a finding, when a number is missing.
func (w *work) place(id string, p *building.Placement) *position {
	if p.Host.Point != "" {
		return w.placeOutside(id, p)
	}
	if p.Host.Element != "" && len(p.Host.Edge) == 2 {
		return w.placeAtEaves(id, p)
	}
	rows := w.positions[id]
	room, ends, from := p.Host.Room, p.Host.Edge, p.From
	var element *building.Element
	if p.Host.Element != "" {
		element = w.b.Element(p.Host.Element)
		room, ends = element.Room, element.Run
		if from == "" {
			from = "underside"
		}
	}
	if len(rows) == 0 || !w.known(ends...) {
		w.skip(id, "position_missing", id)
		return nil
	}
	if element == nil {
		points := w.facePoints(room, "", ends)
		ends = []string{points[0], points[len(points)-1]}
	}
	result := &position{room: room, determined: w.determined(ends...), on: ends}
	if element != nil {
		result.element = &element.ID
	}
	total, alongEdge, height, depth := 0.0, 0.0, 0.0, 0.0
	for _, o := range rows {
		weight := 1 / (o.Sigma * o.Sigma)
		total += weight
		alongEdge, height, depth = alongEdge+weight*o.Along, height+weight*o.Height, depth+weight*o.Depth
	}
	alongEdge, height, depth = alongEdge/total, height/total, depth/total
	if p.Align == "side" {
		alongEdge += w.width(id) / 2
	}

	a, c := w.xy[ends[0]], w.xy[ends[1]]
	result.u = plane.Unit(a, c)
	result.n = plane.Left(result.u)
	origin := a
	if p.Anchor != ends[0] {
		origin, alongEdge = c, -alongEdge
	}
	at := origin.Add(alongEdge, result.u).Add(depth, result.n)
	base := 0.0
	switch from {
	case "ceiling":
		base = w.elevation(w.b.Owner(room))
		if s := w.ceilings[room]; !s.Empty() {
			base = s.Z(at)
		}
	case "storey":
		base = w.elevation(w.b.Owner(room))
	case "underside":
		base = w.floorZ(room, at)
		if element != nil {
			base += w.dims.number(element.ID, "underside", usualUnderside)
		}
	default:
		base = w.floorZ(room, at)
	}
	result.position = at.At(base + height).Round()
	if p.Turn != 0 {
		sin, cos := math.Sincos(p.Turn * math.Pi / 180)
		result.u = Point2{}.Add(cos, result.u).Add(sin, result.n)
		result.n = plane.Left(result.u)
	}
	result.sigma = r1(math.Hypot(1/math.Sqrt(total), w.sigma(ends...)))
	result.provenance = observation.Weakest(observation.Dominant(rows), w.weakest(ends...))
	return result
}

// vector4 rounds a direction to four digits.
func vector4(u Point2) Point2 { return Point2{plane.Round(u[0], 4), plane.Round(u[1], 4)} }

// sizes returns width, depth and height by dimensions, else by type.
func (w *work) sizes(id, kind string) ([3]float64, Provenance) {
	size := w.b.Registry.Size(kind)
	found := make([]Provenance, 3)
	for i, param := range []string{"width", "depth", "height"} {
		size[i], found[i] = w.dims.value(id, param, size[i])
		size[i] = r1(size[i])
	}
	return size, observation.Weakest(found...)
}

// width of an element or node along its wall.
func (w *work) width(id string) float64 {
	standard := 0.0
	if e := w.b.Element(id); e != nil {
		standard = w.b.Registry.Size(e.Type)[0]
		if t := w.b.Template(e.Object); t != nil {
			standard = t.Param("width").Default
		}
	} else if n := w.b.Node(id); n != nil {
		standard = w.b.Registry.Size(n.Type)[0]
	}
	return w.dims.number(id, "width", standard)
}

// box is the plan of something that stands with the middle of its back at a position.
func (p *position) box(width, depth float64) plane.Ring {
	return plane.Rectangle(p.position.Plan(), p.u, p.n, [2]float64{-width / 2, width / 2}, [2]float64{0, depth})
}

// storeysBetween lists the storeys from the one that contains the lower height to the one with the upper.
func (w *work) storeysBetween(low, high, tolerance float64) []string {
	first := w.storeyAt(low, tolerance)
	return w.storeyRange(first, max(first, w.storeyAt(high, tolerance)))
}

func (w *work) storeyRange(first, last int) []string {
	var ids []string
	for _, s := range w.b.Storeys[first : last+1] {
		ids = append(ids, s.ID)
	}
	return ids
}

// storeyAt is the index of the storey that contains a height. One whose own height nobody knows contains only what is
// clearly above the ceilings of the storey below it, and only when it has rooms in the plan.
func (w *work) storeyAt(z, tolerance float64) int {
	at, found := 0, false
	for i, s := range w.b.Storeys {
		if w.levelKnown(s.ID) && (!found || w.elevation(s.ID)-tolerance <= z) {
			at, found = i, true
		}
	}
	if !found || at+1 == len(w.b.Storeys) || w.levelKnown(w.b.Storeys[at+1].ID) ||
		!slices.ContainsFunc(w.b.Storeys[at+1].Rooms, func(r *building.Room) bool { return len(w.rings[r.ID]) > 0 }) {
		return at
	}
	highest := math.Inf(-1)
	for _, r := range w.b.Storeys[at].Rooms {
		if surfaceOf(r, ceiling).Surface == "none" {
			continue
		}
		if _, complete := w.vertexHeights(r, ceiling); w.ceilings[r.ID].Empty() || !complete {
			return at
		}
		highest = max(highest, w.highest(r.ID))
	}
	if !math.IsInf(highest, -1) && z > highest+usualSlab {
		at++
	}
	return at
}
