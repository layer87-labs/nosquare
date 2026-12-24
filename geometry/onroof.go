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
		s.plane.Holes = append(s.plane.Holes, hole)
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

// roomBelow is the highest room below a place on the roof.
func (w *work) roomBelow(at Point3) *string {
	for _, s := range slices.Backward(w.b.Storeys) {
		for _, r := range s.Rooms {
			if ring, ok := w.rings[r.ID]; ok && !w.b.Registry.Outdoor(r.Type) && ring.Contains(at.Plan()) && w.floorZ(r.ID, at.Plan()) < at[2] {
				return &r.ID
			}
		}
	}
	return nil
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
	if !w.known(ends[:]...) || total == 0 && (offset == nil || height == nil) {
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
	result.Provenance, result.Determined = w.weakest(ends[:]...), w.determined(ends[:]...)
	if len(rows) > 0 {
		result.Provenance = observation.Weakest(observation.Dominant(rows), result.Provenance)
	}
	z := w.floorZ(room, start) + sill
	all := w.slopes()
	var facets [][]Point3
	if s := w.ceilings[room]; !s.Empty() {
		facets = s.Facets
	}
	for _, s := range all {
		facets = append(facets, s.plane.Underside)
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

	maxFields = 60     // of panels in a building
	maxCells  = 3000   // of one field
	maxChecks = 20_000 // of a panel against everything around it, for one field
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
	Gap       float64    `json:"gap"`
	Edge      float64    `json:"edge"`
	Clearance float64    `json:"clearance"`
	Pitch     float64    `json:"pitch_deg"`
	Azimuth   *float64   `json:"azimuth_deg"` // downhill, counter-clockwise from +x
	Panels    []Panel    `json:"panels"`
	Without   []Panel    `json:"without"` // would fit, but somebody has taken them away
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

// solar fills planes of the roof with panels.
func (w *work) solar() {
	all := w.slopes()
	fields := 0
	for _, e := range w.b.Elements {
		if e.Panels == nil || e.State == building.Removed {
			continue
		}
		w.At(e.ID)
		p := e.Panels
		i := slices.IndexFunc(all, func(s slope) bool { return s.roof.ID == p.Roof && s.plane.ID == p.Plane })
		if i < 0 {
			w.skip(e.ID, "undetermined", e.ID, p.Roof)
			continue
		}
		if fields++; fields > maxFields {
			w.skip(e.ID, "solar_too_many", e.ID)
			continue
		}
		s := all[i]
		f := &SolarField{
			ID: e.ID, Named: e.Named, Type: e.Type, OnRoof: OnRoof{p.Roof, p.Plane}, Size: [2]float64{p.Size[0], p.Size[1]}, Power: p.Power,
			Gap: p.Gap, Edge: p.Edge, Clearance: p.Clearance, Pitch: s.plane.Pitch, Azimuth: s.plane.Azimuth, Panels: []Panel{}, Without: []Panel{},
			KeptFree: []KeptFree{}, Props: e.Props, State: e.State.Or(), Provenance: s.roof.Provenance, Determined: s.roof.Determined,
		}
		if !p.Upright {
			f.Size[0], f.Size[1] = f.Size[1], f.Size[0]
		}
		var blocked []blocked
		for _, o := range w.onSlope(&s) {
			var ring []Point3
			for _, c := range o.ring {
				ring = append(ring, s.at(c, 0).Round())
			}
			f.KeptFree = append(f.KeptFree, KeptFree{o.id, ring})
			o.clear = p.Clearance
			blocked = append(blocked, o)
		}
		for _, other := range w.out.Solar { // what lies there already
			if other.OnRoof == f.OnRoof {
				for _, x := range other.Panels {
					blocked = append(blocked, rectangleOf(x.corner, p.Gap))
				}
			}
		}
		cells, ok := fill(gridRing(&s), f.Size, p.Gap, p.Edge, blocked)
		if !ok {
			w.skip(e.ID, "solar_too_many", e.ID)
			continue
		}
		for _, c := range cells {
			low, high := c.corner[0], c.corner[1]
			corners := []Point2{low, {high[0], low[1]}, high, {low[0], high[1]}}
			bottom, top := make([]Point3, 4), make([]Point3, 4)
			for i, at := range corners {
				bottom[i], top[i] = s.at(at, panelLow*s.slant), s.at(at, panelHigh*s.slant)
			}
			c.Solid = w.prism("body", bottom, top)
			if slices.Contains(p.Without, [2]int{c.Row, c.Column}) {
				f.Without = append(f.Without, c)
			} else {
				f.Panels = append(f.Panels, c)
			}
		}
		w.out.Solar = append(w.out.Solar, f)
	}
}

func gridRing(s *slope) plane.Ring {
	ring := make(plane.Ring, len(s.ring))
	for i, p := range s.ring {
		ring[i] = s.of(p)
	}
	return ring
}

// blocked is something in the grid of a slope that a panel stays away from.
type blocked struct {
	id    string
	ring  plane.Ring
	clear float64
}

func rectangleOf(c [2]Point2, clear float64) blocked {
	return blocked{ring: plane.Ring{c[0], {c[1][0], c[0][1]}, c[1], {c[0][0], c[1][1]}}, clear: clear}
}

// onSlope is what stands out of a slope: windows, chimneys, dormers, walls, whatever else is recorded.
func (w *work) onSlope(s *slope) []blocked {
	var result []blocked
	own := plane.Polygon(s.ring)
	add := func(id string, ring plane.Ring) {
		if len(ring) < 3 || !own.Near(plane.Polygon(ring), 0) || w.Intersection(own, w.Sound(ring)).Area() < 100 {
			return
		}
		x := blocked{id: id}
		for _, p := range ring {
			x.ring = append(x.ring, s.of(p))
		}
		result = append(result, x)
	}
	out := func(solid Solid) bool {
		return slices.ContainsFunc(solid.Top, func(p Point3) bool { return p[2] > s.top.Z(p.Plan())+standsOut })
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
		for _, solid := range slices.Concat(e.Solids, w.out.ObjectSolids(e)) {
			if goesOn || out(solid) {
				add(e.ID, plane.PlanRing(solid.Top))
			}
		}
	}
	for _, x := range w.out.Walls {
		for _, solid := range x.Solids {
			if x.State != building.Removed && out(solid) {
				add(x.ID, plane.PlanRing(solid.Top))
			}
		}
	}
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
			for _, part := range w.Parts(w.Intersection(own, w.Sound(ring))) {
				above := slices.ContainsFunc(part.Outline(), func(p Point2) bool { return fit.Z(p) > s.top.Z(p)+standsOut })
				if part.Area() > 100 && (above || r.Type == RoofWindowType) {
					add(r.ID, part.Outline())
				}
			}
		}
	}
	return result
}

// fill lays equal panels into a ring: in straight rows and columns, moved so that as many as possible have their place.
// It is not ok when there would be too many to look at.
func fill(ring plane.Ring, size [2]float64, gap, edge float64, around []blocked) (best []Panel, ok bool) {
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
			from, to := o.ring.Bounds()
			wanted = append(wanted, to[k]+o.clear, from[k]-o.clear-size[k])
		}
		for _, x := range wanted {
			start := plane.R1(first + math.Mod(math.Mod(plane.R1(x-first), step[k])+step[k], step[k]))
			if !slices.Contains(starts[k], start) && len(starts[k]) < 14 {
				starts[k] = append(starts[k], start)
			}
		}
	}
	cells := counts[0] * counts[1]
	if cells > maxCells {
		return nil, false
	}
	// few ways to lay many panels, many ways to lay few
	for k := 0; len(starts[0])*len(starts[1])*cells > max(maxChecks, cells); k++ {
		if longer := &starts[k%2]; len(*longer) > 1 {
			*longer = (*longer)[:len(*longer)-1]
		}
	}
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
	for _, o := range around {
		low, high := o.ring.Bounds()
		if low[0]-c[1][0] >= o.clear || c[0][0]-high[0] >= o.clear || low[1]-c[1][1] >= o.clear || c[0][1]-high[1] >= o.clear {
			continue
		}
		if o.ring.Contains(plane.Mid(c[0], c[1])) || gapToRing(c, o.ring) < o.clear-spare {
			return false
		}
	}
	return true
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
