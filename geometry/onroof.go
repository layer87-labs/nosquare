package geometry

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	// RoofWindowType is a window that lies in a slope of the roof.
	RoofWindowType = "core:roof_window"

	paneAbove = 30.0 // mm by which the frame of a roof window stands out of the roof
	leastRise = 0.05 // of a ceiling that counts as a slope
)

// slope is the upper side of a roof plane with a grid of its own: a runs level, b straight up the slope, both in true
// lengths.
type slope struct {
	roof  *Roof
	plane *RoofPlane
	ring  plane.Ring
	top   plane.Plane
	u, up Point2  // directions in plan
	slant float64 // true length up the slope per length in plan
}

func newSlope(roof *Roof, x *RoofPlane) slope {
	s := slope{roof: roof, plane: x, ring: plane.PlanRing(x.Ring), top: plane.Fit(x.Ring)}
	gradient := s.top.Gradient()
	s.slant = math.Hypot(1, gradient)
	if gradient < 1e-3 { // flat: along its longest edge
		longest := 0.0
		for i, p := range s.ring {
			if q := s.ring[(i+1)%len(s.ring)]; plane.R1(plane.Dist(p, q)) > longest {
				longest, s.u = plane.R1(plane.Dist(p, q)), plane.Unit(p, q)
			}
		}
		s.up = plane.Left(s.u)
		return s
	}
	s.up = Point2{s.top.A / gradient, s.top.B / gradient}
	s.u = Point2{s.up[1], -s.up[0]}
	return s
}

// of is the place of a point of the plan in the grid of the slope.
func (s *slope) of(p Point2) Point2 {
	return Point2{plane.R1(p.Dot(s.u)), plane.R1(p.Dot(s.up) * s.slant)}
}

// at is a place of the grid, a vertical distance above the slope.
func (s *slope) at(p Point2, above float64) Point3 {
	xy := Point2{}.Add(p[0], s.u).Add(p[1]/s.slant, s.up)
	return xy.At(s.top.Z(xy) + above)
}

// Flat lays a plane of a roof on a drawing: to the right along the roof, up the slope, in true lengths.
func (x *RoofPlane) Flat() func(Point3) Point2 {
	s := newSlope(nil, x)
	return func(p Point3) Point2 { return s.of(p.Plan()) }
}

// Place is where a panel lies on its plane: its lower left corner, in mm along the roof and up the slope from the lower
// left corner around the plane.
func (x *RoofPlane) Place(p Panel) [2]float64 {
	flat := x.Flat()
	ring := make(plane.Ring, len(x.Ring))
	for i, q := range x.Ring {
		ring[i] = flat(q)
	}
	low, _ := ring.Bounds()
	at := flat(p.Solid.Bottom[0])
	return [2]float64{plane.R1(at[0] - low[0]), plane.R1(at[1] - low[1])}
}

// slopes are the planes of the roofs. Roof windows with corners of their own are not among them.
func (w *work) slopes() []slope {
	var result []slope
	for _, r := range w.out.Roofs {
		if r.State == building.Removed || r.Type == RoofWindowType {
			continue
		}
		for i := range r.Planes {
			result = append(result, newSlope(r, &r.Planes[i]))
		}
	}
	return result
}

// roofWindow lays a window into a slope and cuts the roof there. Its place was measured on the roof (from "slope"), or
// in the room below: along the wall, and the height of its lower edge above the floor.
func (w *work) roofWindow(e *building.Element) *Element {
	size := w.b.Registry.Size(e.Type)
	width, byWidth := w.dims.value(e.ID, "width", size[0])
	length, byLength := w.dims.value(e.ID, "height", size[1])
	result := &Element{Size: [3]float64{r1(width), r1(length), size[2]}, SizeProvenance: observation.Weakest(byWidth, byLength)}
	var s *slope
	var foot Point2 // the middle of its lower edge, in the grid of the slope
	if e.Placement.Host.Room != "" {
		s, foot = w.windowFromRoom(e, width, result)
	} else if at := w.place(e.ID, e.Placement); at != nil {
		roof := w.b.Element(e.Placement.Host.Element)
		x := planeAt(roof, e.Placement.Host.Edge)
		all := w.slopes()
		if i := slices.IndexFunc(all, func(s slope) bool { return s.roof.ID == roof.ID && s.plane.ID == x.ID }); i >= 0 {
			s, foot = &all[i], all[i].of(at.position.Plan())
		}
		result.Sigma, result.Provenance, result.Determined = &at.sigma, at.provenance, at.determined
	} else {
		return nil
	}
	if room := e.Placement.Host.Room; s == nil && room != "" && !w.floorKnown(room) {
		w.skip(e.ID, "undetermined", e.ID)
		return nil
	}
	if s == nil && w.out.Lacks(RoofsStep) {
		return nil
	}
	if s == nil {
		w.skip(e.ID, "not_in_roof", e.ID)
		return nil
	}
	corners := []Point2{{foot[0] - width/2, foot[1]}, {foot[0] + width/2, foot[1]}, {foot[0] + width/2, foot[1] + length}, {foot[0] - width/2, foot[1] + length}}
	hole, bottom, top := make([]Point3, 4), make([]Point3, 4), make([]Point3, 4)
	inside := true
	for i, c := range corners {
		hole[i] = s.at(c, 0).Round()
		top[i], bottom[i] = s.at(c, paneAbove*s.slant), s.at(c, (paneAbove-size[2])*s.slant)
		inside = inside && (s.ring.Contains(hole[i].Plan()) || within(s.ring, hole[i].Plan(), 1))
	}
	if !inside {
		w.skip(e.ID, "not_in_roof", e.ID)
		return nil
	}
	if e.State.Or() == building.Existing || e.State == building.UnderConstruction {
		// two windows in one place: only the first one is cut out, and check says so
		ring := plane.PlanRing(hole)
		if !slices.ContainsFunc(s.plane.Holes, func(h []Point3) bool {
			return ring.Meets(plane.PlanRing(h)) && w.Intersection(w.Sound(ring), w.Sound(plane.PlanRing(h))).Area() > 0
		}) {
			s.plane.Holes = append(s.plane.Holes, hole)
		}
	}
	result.Solids = []Solid{w.prism("body", bottom, top)}
	result.Position, result.Direction = s.at(foot, 0).Round(), vector4(s.u)
	result.On = &OnRoof{s.roof.ID, s.plane.ID}
	if result.Room == nil {
		result.Room = w.roomBelow(s.at(Point2{foot[0], foot[1] + length/2}, 0))
	}
	return result
}

func within(r plane.Ring, p Point2, distance float64) bool {
	_, d := r.Nearest(p)
	return d <= distance
}

// roomBelow is the highest room below a place on the roof. A room whose height nobody knows is above those of the storeys
// below it, so the place is over that room when it is clearly above their ceilings.
func (w *work) roomBelow(at Point3) *string {
	var above *string
	for _, s := range slices.Backward(w.b.Storeys) {
		for _, r := range s.Rooms {
			ring, ok := w.rings[r.ID]
			if !ok || w.b.Registry.Outdoor(r.Type) || !ring.Contains(at.Plan()) {
				continue
			}
			if !w.floorKnown(r.ID) {
				above = cmp.Or(above, &r.ID)
			} else if w.floorZ(r.ID, at.Plan()) < at[2] {
				if above != nil && at[2] > w.highest(r.ID)+usualSlab {
					return above
				}
				return &r.ID
			}
		}
	}
	return above
}

// highest is the highest place of the ceiling of a room, below everything when it has none.
func (w *work) highest(room string) float64 {
	z := math.Inf(-1)
	if s := w.ceilings[room]; !s.Empty() {
		for _, f := range s.Facets {
			for _, p := range f {
				z = max(z, p[2])
			}
		}
	}
	return z
}

// windowFromRoom goes from the wall into the room until the slope above has the height of the lower edge, and from there
// at right angles through the roof.
func (w *work) windowFromRoom(e *building.Element, width float64, result *Element) (*slope, Point2) {
	p := e.Placement
	room := p.Host.Room
	points := w.facePoints(room, "", p.Host.Edge)
	ends := [2]string{points[0], points[len(points)-1]}
	if p.Anchor != ends[0] {
		ends = [2]string{ends[1], ends[0]}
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
	if p.Align == "side" {
		along += width / 2
	}
	offset, height := w.dims.get(e.ID, "offset"), w.dims.get(e.ID, "sill_height")
	if offset != nil {
		along = offset.number() + width/2
	}
	if height != nil {
		sill = height.number()
	}
	if !w.known(ends[:]...) || !w.floorKnown(room) || total == 0 && (offset == nil || height == nil) {
		return nil, Point2{}
	}
	a, c := w.xy[ends[0]], w.xy[ends[1]]
	start := a.Add(along, plane.Unit(a, c))
	n := plane.Left(plane.Unit(a, c))
	if p.Anchor != points[0] {
		n = Point2{-n[0], -n[1]}
	}
	sigma := w.sigma(ends[:]...)
	if total > 0 {
		sigma = math.Hypot(sigma, 1/math.Sqrt(total))
	}
	result.Room, result.Sigma = &room, pointer(r1(sigma))
	result.Provenance = observation.Weakest(placedBy(rows, offset, height), w.weakest(ends[:]...))
	result.Determined = w.determined(ends[:]...)
	z := w.floorZ(room, start) + sill
	all := w.slopes()
	var facets [][]Point3
	if s := w.ceilings[room]; !s.Empty() {
		facets = s.Facets
	}
	for _, s := range all {
		facets = append(facets, s.plane.Inside())
	}
	for _, f := range facets {
		fit := plane.Fit(f)
		rise := fit.A*n[0] + fit.B*n[1]
		if rise < leastRise {
			continue
		}
		at := start.Add((z-fit.Z(start))/rise, n)
		ring := plane.PlanRing(f)
		if at.Sub(start).Dot(n) < -1 || !ring.Contains(at) && !within(ring, at, 1) {
			continue
		}
		best, gap := -1, math.Inf(1)
		for i, s := range all {
			above := (s.top.Z(at) - z) / s.slant // straight through the roof
			out := at.Add(above/s.slant*s.top.Gradient(), Point2{-s.up[0], -s.up[1]})
			if above > -1 && s.top.Gradient() >= leastRise && plane.R1(above) < gap && s.ring.Contains(out) {
				best, gap = i, plane.R1(above)
			}
		}
		if best >= 0 {
			s := all[best]
			return &s, s.of(at.Add(gap/s.slant*s.top.Gradient(), Point2{-s.up[0], -s.up[1]}))
		}
	}
	return nil, Point2{}
}

// Solar panels ---------------------------------------------------------------------------------------------------------

const (
	// SolarType is a field of solar panels on one plane of a roof.
	SolarType = "core:solar_panels"

	panelLow, panelHigh = 80.0, 120.0 // mm above the roof between which panels are drawn
	standsOut           = 20.0        // mm above the roof from which something is in the way

	maxFields = 60         // of panels in a building
	maxPanels = 3000       // in all fields of a building together
	maxCells  = 3000       // looked at for one field
	maxChecks = 600_000    // of a place against an edge of something, for one field
	maxTests  = 30_000_000 // the same for all fields together
)

// OnRoof is the plane of a roof on which something lies.
type OnRoof struct {
	Roof  string `json:"roof"`
	Plane string `json:"plane"`
}

// SolarField is a row of rows of equal panels on one plane of a roof. Nothing in it is a matter of statics.
type SolarField struct {
	ID string `json:"id"`
	building.Named
	Type string `json:"type"`
	OnRoof
	Size      [2]float64 `json:"size"`            // of a panel as it lies: along the roof and up the slope
	Power     *float64   `json:"power,omitempty"` // W of one panel, if somebody has said it
	Yield     *float64   `json:"yield,omitempty"` // kWh a year per kWp, as somebody has entered it
	Gap       float64    `json:"gap"`
	Edge      float64    `json:"edge"`
	Clearance float64    `json:"clearance"`
	Pitch     float64    `json:"pitch_deg"`
	Azimuth   *float64   `json:"azimuth_deg"` // downhill, counter-clockwise from +x
	Panels    []Panel    `json:"panels"`
	Without   []Panel    `json:"without"` // would fit, but somebody has taken them away
	// Unmet counts places somebody wanted empty where there would be no panel anyway.
	Unmet int `json:"unmet,omitempty"`
	// Collides names what lies where panels are that keep their places, because they are there or were moved by hand:
	// something on the roof, or the roof itself when they reach beyond it. They stay where they are. For planned ones the
	// distances they were given count too.
	Collides []string `json:"collides,omitempty"`
	// KeptFree is what the panels go around.
	KeptFree   []KeptFree     `json:"kept_free"`
	Props      map[string]any `json:"props"`
	State      building.State `json:"state"`
	Provenance Provenance     `json:"provenance"` // of the roof
	Determined bool           `json:"determined"`
}

// Panel is one panel. Rows count up the slope, columns to the right for somebody who stands before the house.
type Panel struct {
	Row    int       `json:"row"`
	Column int       `json:"column"`
	Solid  Solid     `json:"solid"`
	corner [2]Point2 // in the grid of the slope
}

// KeptFree is something on the roof with its outline on the slope.
type KeptFree struct {
	ID   string   `json:"id"`
	Ring []Point3 `json:"ring"`
}

// solar puts panels on planes of the roof: those that are there where they are, then planned ones that somebody has moved,
// and the others where they fit then.
func (w *work) solar() {
	var there, moved, planned []*building.Element
	for _, e := range w.b.Elements {
		switch {
		case e.Panels == nil || e.State == building.Removed:
		case e.State != building.Planned:
			there = append(there, e)
		case e.Panels.Places != nil:
			moved = append(moved, e)
		default:
			planned = append(planned, e)
		}
	}
	there = append(there, moved...)
	if len(there)+len(planned) == 0 {
		return
	}
	all := w.slopes()
	things := map[int][]blocked{} // what stands out of a slope
	budget := &effort{panels: maxPanels, tests: maxTests}
	for n, e := range slices.Concat(there, planned) {
		w.At(e.ID)
		if w.Err() != nil {
			return
		}
		laid := len(w.out.Solar)
		if !w.addition(NotComputed, e.ID, func() {
			p := e.Panels
			i := slices.IndexFunc(all, func(s slope) bool { return s.roof.ID == p.Roof && s.plane.ID == p.Plane })
			if i < 0 {
				if !w.out.Lacks(RoofsStep) { // that says why there is no roof
					w.skip(e.ID, "undetermined", e.ID, p.Roof)
				}
				return
			}
			if n >= maxFields {
				w.skip(e.ID, "solar_too_many", e.ID)
				return
			}
			s := all[i]
			if _, known := things[i]; !known {
				found := w.onSlope(&s)
				if w.Err() != nil {
					return // the next field on this side has to look again, or it would lie on what is missing here
				}
				things[i] = found
			}
			f := &SolarField{
				ID: e.ID, Named: e.Named, Type: e.Type, OnRoof: OnRoof{p.Roof, p.Plane}, Size: [2]float64{p.Size[0], p.Size[1]}, Power: p.Power, Yield: p.Yield,
				Gap: p.Gap, Edge: p.Edge, Clearance: p.Clearance, Pitch: s.plane.Pitch, Azimuth: s.plane.Azimuth, Panels: []Panel{}, Without: []Panel{},
				KeptFree: []KeptFree{}, Props: e.Props, State: e.State.Or(), Provenance: s.roof.Provenance, Determined: s.roof.Determined,
			}
			if !p.Upright {
				f.Size[0], f.Size[1] = f.Size[1], f.Size[0]
			}
			var around []blocked
			for _, o := range things[i] {
				var ring []Point3
				for _, c := range o.ring {
					ring = append(ring, s.at(c, 0).Round())
				}
				f.KeptFree = append(f.KeptFree, KeptFree{o.id, ring})
				o.clear = p.Clearance
				around = append(around, o)
			}
			ring := gridRing(&s)
			origin, _ := ring.Bounds()
			var cells []Panel
			var beside []blocked // what panels that keep their places are compared with
			var limit float64
			if p.Places != nil || e.State != building.Planned {
				cells = placed(p.Places, origin, f.Size, p.Gap)
				budget.panels -= len(cells)
				budget.tests -= len(cells) * edges(ring, around)
				if min(budget.panels, budget.tests) < 0 {
					w.skip(e.ID, "solar_too_many", e.ID)
					return
				}
				edge := p.Edge
				if e.State != building.Planned { // a fact: only what lies in the same place contradicts it
					edge = 0
					for i := range around {
						around[i].clear = 0
					}
				} else {
					for _, o := range w.laid(f) { // each of two fields was laid with its own gap, so the smaller one holds
						other := slices.IndexFunc(w.out.Solar, func(x *SolarField) bool { return x.ID == o.id })
						o.clear = min(o.clear, w.out.Solar[other].Gap)
						around = append(around, o)
					}
				}
				beside, limit = around, edge
			} else {
				around = append(around, w.laid(f)...)
				var ok bool
				if cells, ok = fill(ring, f.Size, p.Gap, p.Edge, around, budget); !ok {
					w.skip(e.ID, "solar_too_many", e.ID)
					return
				}
			}
			empty := make([]bool, len(cells))
			for _, at := range p.Without {
				met := false
				for k, c := range cells {
					if covers(c.corner, origin.Add(1, at)) {
						empty[k], met = true, true
					}
				}
				if !met {
					f.Unmet++
				}
			}
			for k, c := range cells {
				low, high := c.corner[0], c.corner[1]
				corners := []Point2{low, {high[0], low[1]}, high, {low[0], high[1]}}
				bottom, top := make([]Point3, 4), make([]Point3, 4)
				for i, at := range corners {
					bottom[i], top[i] = s.at(at, panelLow*s.slant), s.at(at, panelHigh*s.slant)
				}
				c.Solid = w.prism("body", bottom, top)
				if empty[k] {
					f.Without = append(f.Without, c)
				} else {
					f.Panels = append(f.Panels, c)
				}
			}
			if len(p.Places) > 0 { // a place left empty is in nobody's way
				f.Collides = collisions(f.Panels, ring, limit, beside, s.roof.ID)
			}
			w.out.Solar = append(w.out.Solar, f)
		}) {
			w.out.Solar = w.out.Solar[:laid]
		}
	}
}

// laid are the panels of other fields that lie on the same plane already.
func (w *work) laid(f *SolarField) []blocked {
	var result []blocked
	for _, other := range w.out.Solar {
		if other.OnRoof == f.OnRoof {
			for _, x := range other.Panels {
				result = append(result, rectangleOf(other.ID, x.corner, f.Gap))
			}
		}
	}
	return result
}

func covers(c [2]Point2, p Point2) bool {
	return p[0] >= c[0][0] && p[0] <= c[1][0] && p[1] >= c[0][1] && p[1] <= c[1][1]
}

// placed are panels that keep their places. They are numbered as if they lay in one grid.
func placed(places [][2]float64, origin Point2, size [2]float64, gap float64) []Panel {
	low := Point2{math.Inf(1), math.Inf(1)}
	for _, p := range places {
		low = Point2{min(low[0], p[0]), min(low[1], p[1])}
	}
	number := func(p [2]float64, k int) int { return int(math.Round((p[k]-low[k])/(size[k]+gap))) + 1 }
	var result []Panel
	for _, p := range places {
		at := origin.Add(1, p)
		at = Point2{plane.R1(at[0]), plane.R1(at[1])}
		result = append(result, Panel{Row: number(p, 1), Column: number(p, 0), corner: [2]Point2{at, {plane.R1(at[0] + size[0]), plane.R1(at[1] + size[1])}}})
	}
	slices.SortStableFunc(result, func(a, b Panel) int { return cmp.Or(cmp.Compare(a.Row, b.Row), cmp.Compare(a.Column, b.Column)) })
	return result
}

// collisions names what lies where panels are, or nearer to them than it may.
func collisions(panels []Panel, ring plane.Ring, edge float64, around []blocked, roof string) []string {
	const little = 2.0 // mm
	var result []string
	add := func(id string) {
		if !slices.Contains(result, id) {
			result = append(result, id)
		}
	}
	for _, p := range panels {
		c := [2]Point2{p.corner[0].Add(little, Point2{1, 1}), p.corner[1].Add(-little, Point2{1, 1})}
		if !fits(c, ring, edge, nil) {
			add(roof)
		}
		for _, o := range around {
			if o.reaches(c) {
				add(o.id)
			}
		}
	}
	slices.Sort(result)
	return result
}

// effort is what may still be spent on all fields of a building together.
type effort struct{ panels, tests int }

func gridRing(s *slope) plane.Ring {
	ring := make(plane.Ring, len(s.ring))
	for i, p := range s.ring {
		ring[i] = s.of(p)
	}
	return ring
}

// blocked is something in the grid of a slope that a panel stays away from.
type blocked struct {
	id        string
	ring      plane.Ring
	low, high Point2
	clear     float64
}

func rectangleOf(id string, c [2]Point2, clear float64) blocked {
	return blocked{id: id, ring: plane.Ring{c[0], {c[1][0], c[0][1]}, c[1], {c[0][0], c[1][1]}}, low: c[0], high: c[1], clear: clear}
}

// crossings counts the pairs of rings whose boxes meet.
func crossings(rings []plane.Ring) (pairs int) {
	for i, a := range rings {
		low, high := a.Bounds()
		for _, b := range rings[:i] {
			if from, to := b.Bounds(); from[0] <= high[0] && from[1] <= high[1] && to[0] >= low[0] && to[1] >= low[1] {
				pairs++
			}
		}
	}
	return pairs
}

// notBelow is the part of an outline where one plane is not below another one.
func notBelow(ring plane.Ring, fit, other plane.Plane) (result plane.Ring) {
	for i, p := range ring {
		q := ring[(i+1)%len(ring)]
		a, b := fit.Z(p)-other.Z(p), fit.Z(q)-other.Z(q)
		if a >= 0 {
			result = append(result, p)
		}
		if (a >= 0) != (b >= 0) {
			result = append(result, p.Add(a/(a-b), q.Sub(p)))
		}
	}
	return result
}

// onSlope is what stands out of a slope: windows, chimneys, dormers, walls, devices, pipes, whatever else is recorded. Of
// each only the part counts that is above the roof, and only where the roof is.
func (w *work) onSlope(s *slope) []blocked {
	const (
		many = 64   // pieces of one thing that are not joined any more, which would take too long: each one counts by itself
		most = 1000 // the same for pairs of pieces that touch, for all things on the slope together: gratings take longest
	)
	var order []string
	found := map[string][]plane.Ring{}
	own := plane.Polygon(s.ring)
	low, high := s.ring.Bounds()
	add := func(id string, ring plane.Ring, least float64) {
		if len(ring) < 3 || !own.Near(plane.Polygon(ring), 0) {
			return
		}
		var shared float64
		if !w.addition(ShapeSimplified, id, func() { shared = w.Intersection(own, w.Sound(ring)).Area() }) {
			shared, ring = least, plane.Hull(ring...).Outline()
		}
		if shared < least {
			return
		}
		if found[id] == nil {
			order = append(order, id)
		}
		found[id] = append(found[id], ring)
	}
	const speck = 100.0 // mm² that things share only because numbers are rounded
	above := func(id string, solid Solid, over, least float64) {
		if w.Stopped() {
			return
		}
		from, to, higher := Point2{math.Inf(1), math.Inf(1)}, Point2{math.Inf(-1), math.Inf(-1)}, false
		for _, ring := range [][]Point3{solid.Bottom, solid.Top} {
			for _, p := range ring {
				from, to = Point2{min(from[0], p[0]), min(from[1], p[1])}, Point2{max(to[0], p[0]), max(to[1], p[1])}
				higher = higher || p[2] > s.top.Z(p.Plan())+over
			}
		}
		if !higher || from[0] > high[0] || from[1] > high[1] || to[0] < low[0] || to[1] < low[1] {
			return
		}
		for _, x := range w.convex(id, solid) {
			if out := x.Over(s.top, over); !out.Empty() {
				add(id, out.Plan(), least)
			}
		}
	}
	highest := ""
	if len(w.b.Storeys) > 0 {
		highest = w.b.Storeys[len(w.b.Storeys)-1].ID
	}
	for _, e := range w.out.Elements {
		if e.State == building.Removed || e.Type == "core:ceiling_void" {
			continue
		}
		t, _ := w.b.Registry.Type(e.Type)
		// a chimney goes on through the roof, also when it was recorded only as far as the ceiling
		goesOn := t.IFC == "IfcChimney" && slices.Contains(e.Storeys, highest)
		floats := e.Room != nil && e.Section == "" && e.On == nil && !w.floorKnown(*e.Room)
		for _, solid := range slices.Concat(e.Solids, w.out.ObjectSolids(e)) {
			if goesOn {
				add(e.ID, plane.PlanRing(solid.Top), speck)
			} else if !floats {
				above(e.ID, solid, standsOut, speck)
			}
		}
	}
	for _, x := range w.out.Walls {
		for _, solid := range x.Solids {
			if x.State != building.Removed && w.levelKnown(x.Storey) {
				above(x.ID, solid, standsOut, speck)
			}
		}
	}
	floating := w.out.Floating()
	for _, system := range w.out.Systems {
		for _, n := range system.Nodes {
			if body := n.Body(); body != nil && n.State != building.Removed && floating.Of(n.ID) == "" {
				above(n.ID, *body, overRoof(n.Type), speck)
			}
		}
		for _, g := range system.Segments {
			if g.State == building.Removed || cable(g.Type) {
				continue
			}
			for _, solid := range g.bars(floating.Along(g)) {
				above(g.ID, solid, standsOut, 0)
			}
		}
	}
	under := plane.Fit(s.plane.Underside)
	for _, r := range w.out.Roofs {
		for i := range r.Planes {
			x := &r.Planes[i]
			if r.State == building.Removed || x == s.plane {
				continue
			}
			ring, fit := plane.PlanRing(x.Ring), plane.Fit(x.Ring)
			if !own.Near(plane.Polygon(ring), 0) {
				continue
			}
			glass := r.ID != s.roof.ID && r.Type != RoofWindowType && w.b.Registry.Describe(r.Type, "element").Appearance == "glass"
			for _, part := range w.Parts(w.Intersection(own, w.Sound(ring))) {
				higher := slices.ContainsFunc(part.Outline(), func(p Point2) bool { return fit.Z(p) > s.top.Z(p)+standsOut })
				if glass { // where it stands out, is level with the roof or lies a little deeper in it
					add(r.ID, notBelow(part.Outline(), fit, under), speck)
				} else if part.Area() > speck && (higher || r.Type == RoofWindowType) {
					add(r.ID, part.Outline(), speck)
				}
			}
		}
	}
	var result []blocked
	pairs := 0
	for _, id := range order {
		rings := found[id]
		if len(rings) <= many && pairs+crossings(rings) <= most {
			pairs += crossings(rings)
			joined := w.addition(ShapeSimplified, id, func() {
				var parts []plane.Shape
				for _, ring := range found[id] {
					parts = append(parts, w.Intersection(own, w.Sound(ring)))
				}
				rings = nil
				for _, part := range w.WithoutHoles(w.Union(parts...)) {
					rings = append(rings, part.Outline())
				}
			})
			if !joined { // each piece counts by itself
				rings = found[id]
			}
		}
		for _, ring := range rings {
			x := blocked{id: id}
			for _, p := range ring {
				x.ring = append(x.ring, s.of(p))
			}
			x.low, x.high = x.ring.Bounds()
			result = append(result, x)
		}
	}
	return result
}

// fill lays equal panels into a ring: in straight rows and columns, moved so that as many as possible have their place.
// It is not ok when there would be too many to look at.
func fill(ring plane.Ring, size [2]float64, gap, edge float64, around []blocked, left *effort) (best []Panel, ok bool) {
	low, high := ring.Bounds()
	step := [2]float64{size[0] + gap, size[1] + gap}
	var starts [2][]float64
	counts := [2]int{}
	for k := range 2 {
		room := high[k] - low[k] - 2*edge
		n := math.Floor((room + gap + 0.05) / step[k])
		if !(n >= 1) {
			return nil, true
		}
		if n > maxCells {
			return nil, false
		}
		counts[k] = int(n) + 2
		first := low[k] + edge
		wanted := []float64{first + (room-(n*step[k]-gap))/2, first, high[k] - edge - size[k]}
		for _, o := range around {
			if len(wanted) > 200 {
				break
			}
			wanted = append(wanted, o.high[k]+o.clear, o.low[k]-o.clear-size[k])
		}
		for _, x := range wanted {
			start := plane.R1(first + math.Mod(math.Mod(plane.R1(x-first), step[k])+step[k], step[k]))
			if !slices.Contains(starts[k], start) && len(starts[k]) < 14 {
				starts[k] = append(starts[k], start)
			}
		}
	}
	cells := counts[0] * counts[1]
	each := cells * edges(ring, around) // of one way to lay them
	if cells > maxCells || each > left.tests {
		return nil, false
	}
	// few ways to lay many panels, many ways to lay few
	for k := 0; len(starts[0])*len(starts[1])*each > max(min(maxChecks, left.tests), each); k++ {
		if longer := &starts[k%2]; len(*longer) > 1 {
			*longer = (*longer)[:len(*longer)-1]
		}
	}
	left.tests -= len(starts[0]) * len(starts[1]) * each
	for _, b := range starts[1] {
		for _, a := range starts[0] {
			var found []Panel
			for row := range counts[1] {
				for column := -1; column < counts[0]; column++ {
					at := Point2{plane.R1(a + float64(column)*step[0]), plane.R1(b + float64(row-1)*step[1])}
					corner := [2]Point2{at, {plane.R1(at[0] + size[0]), plane.R1(at[1] + size[1])}}
					if fits(corner, ring, edge, around) {
						found = append(found, Panel{Row: row, Column: column, corner: corner})
					}
				}
			}
			if len(found) > len(best) {
				best = found
			}
		}
	}
	if left.panels -= len(best); left.panels < 0 {
		return nil, false
	}
	if len(best) > 0 { // counted from the first ones that have their place
		row, column := best[0].Row, slices.MinFunc(best, func(a, b Panel) int { return cmp.Compare(a.Column, b.Column) }).Column
		for i := range best {
			best[i].Row, best[i].Column = best[i].Row-row+1, best[i].Column-column+1
		}
	}
	return best, true
}

// spare is less than the grid of the coordinates.
const spare = 0.05

// fits says whether a panel lies in the ring, away from its edges and from everything around.
func fits(c [2]Point2, ring plane.Ring, edge float64, around []blocked) bool {
	if !ring.Contains(plane.Mid(c[0], c[1])) || gapToRing(c, ring) < edge-spare {
		return false
	}
	return !slices.ContainsFunc(around, func(o blocked) bool { return o.reaches(c) })
}

// reaches says whether a panel is too near.
func (o *blocked) reaches(c [2]Point2) bool {
	if o.low[0]-c[1][0] >= o.clear || c[0][0]-o.high[0] >= o.clear || o.low[1]-c[1][1] >= o.clear || c[0][1]-o.high[1] >= o.clear {
		return false
	}
	return o.ring.Contains(plane.Mid(c[0], c[1])) || gapToRing(c, o.ring) < o.clear-spare
}

// edges are what one place has to be compared with.
func edges(ring plane.Ring, around []blocked) int {
	n := len(ring)
	for _, o := range around {
		n += len(o.ring)
	}
	return n
}

// gapToRing is the distance of a rectangle from the edges of a ring, less than any distance when an edge goes through it.
func gapToRing(c [2]Point2, ring plane.Ring) float64 {
	corners := plane.Ring{c[0], {c[1][0], c[0][1]}, c[1], {c[0][0], c[1][1]}}
	inner := [2]Point2{{c[0][0] + spare, c[0][1] + spare}, {c[1][0] - spare, c[1][1] - spare}}
	least := math.Inf(1)
	for i, p := range ring {
		q := ring[(i+1)%len(ring)]
		if p == q {
			continue
		}
		if enters(inner, p, q) {
			return math.Inf(-1)
		}
		beside := Point2{max(c[0][0], min(p[0], c[1][0])), max(c[0][1], min(p[1], c[1][1]))}
		least = min(least, plane.Dist(p, beside))
		for _, k := range corners {
			least = min(least, plane.SegmentDistance(k, p, q))
		}
	}
	return least
}

// enters says whether a segment goes through the inside of a rectangle.
func enters(c [2]Point2, p, q Point2) bool {
	from, to := 0.0, 1.0
	for k := range 2 {
		d := q[k] - p[k]
		if math.Abs(d) < 1e-9 {
			if p[k] <= c[0][k] || p[k] >= c[1][k] {
				return false
			}
			continue
		}
		a, b := (c[0][k]-p[k])/d, (c[1][k]-p[k])/d
		from, to = max(from, min(a, b)), min(to, max(a, b))
	}
	return to-from > 1e-9
}

// Obstacle is why a panel cannot lie in a place. All its fields are empty at the edge of the roof.
type Obstacle struct {
	ID    string // of something on the roof, or of another field of panels
	Panel *Panel // of the same field
}

// Obstructed says what keeps a panel of a field from lying with its lower left corner in a place, counted as Place does.
// The panels of the field that are given lie there already. It is nil when the panel has its place.
func (g *Geometry) Obstructed(f *SolarField, at [2]float64, beside []Panel) *Obstacle {
	const little = 1.0 // mm: outlines and places are rounded
	var x *RoofPlane
	for _, r := range g.Roofs {
		for i := range r.Planes {
			if r.ID == f.Roof && r.Planes[i].ID == f.Plane {
				x = &r.Planes[i]
			}
		}
	}
	if x == nil {
		return &Obstacle{}
	}
	s := newSlope(nil, x)
	ring := gridRing(&s)
	low, _ := ring.Bounds()
	corner := func(at [2]float64) [2]Point2 {
		a := low.Add(1, at)
		return [2]Point2{a, {a[0] + f.Size[0], a[1] + f.Size[1]}}
	}
	place := func(p Panel) [2]float64 {
		a := s.of(p.Solid.Bottom[0].Plan())
		return [2]float64{a[0] - low[0], a[1] - low[1]}
	}
	c := corner(at)
	inner := [2]Point2{c[0].Add(little, Point2{1, 1}), c[1].Add(-little, Point2{1, 1})}
	if !fits(inner, ring, f.Edge, nil) {
		return &Obstacle{}
	}
	for _, k := range f.KeptFree {
		o := blocked{clear: f.Clearance}
		for _, p := range k.Ring {
			o.ring = append(o.ring, s.of(p.Plan()))
		}
		o.low, o.high = o.ring.Bounds()
		if o.reaches(inner) {
			return &Obstacle{ID: k.ID}
		}
	}
	// Panels keep the gap along the roof or up the slope, so that no two of them get the same row and column.
	near := func(o [2]Point2) bool {
		apart := func(k int) bool { return o[0][k]-c[1][k] >= f.Gap-little || c[0][k]-o[1][k] >= f.Gap-little }
		return !apart(0) && !apart(1)
	}
	for i, p := range beside {
		if near(corner(place(p))) {
			return &Obstacle{Panel: &beside[i]}
		}
	}
	for _, other := range g.Solar {
		if other.ID == f.ID || other.OnRoof != f.OnRoof {
			continue
		}
		for _, p := range other.Panels {
			if a := low.Add(1, place(p)); near([2]Point2{a, {a[0] + other.Size[0], a[1] + other.Size[1]}}) {
				return &Obstacle{ID: other.ID}
			}
		}
	}
	return nil
}
