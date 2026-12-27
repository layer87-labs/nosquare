package geometry

import (
	"math"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const usualUnderside = 2300.0 // of a beam above the floor

func (w *work) elements() {
	openings := map[string]*Opening{}
	for _, o := range w.out.Openings {
		openings[o.ID] = o
	}
	for _, e := range w.b.Elements {
		w.At(e.ID)
		if w.Err() != nil {
			return
		}
		if len(e.Planes) > 0 || len(e.Flights) > 0 || len(e.Slabs) > 0 || e.Panels != nil || e.Shade != nil {
			continue
		}
		var result *Element
		if !w.part(NotComputed, e.ID, func() { result = w.element(e, openings) }) || result == nil {
			continue
		}
		if result.Object != "" {
			result.Fixed = e.Fixed
			if !w.addition(DetailMissing, e.ID, func() {
				result.Assumed, result.Steps = w.builtIn(e, result.Object)
				w.headroom(result.Steps, result)
			}) {
				result.Assumed, result.Steps = nil, nil
			}
		}
		w.out.Elements = append(w.out.Elements, result)
	}
	for _, r := range w.out.Rooms {
		w.addition(RoomIncomplete, r.ID, func() {
			if v := w.ceilingVoid(r); v != nil {
				w.out.Elements = append(w.out.Elements, v)
			}
		})
	}
}

// element is one that is no roof, stair, hole in a slab or field of panels; nil when it has no place.
func (w *work) element(e *building.Element, openings map[string]*Opening) *Element {
	var result *Element
	switch {
	case len(e.Line) > 0 || e.Over != "":
		result = w.member(e, openings)
	case e.Type == NicheType:
		result = w.recess(e)
	case e.Type == RoofWindowType && e.Placement != nil && (e.Placement.Host.Room != "" || len(e.Placement.Host.Edge) == 2):
		result = w.roofWindow(e)
	case len(e.Run) > 0:
		result = w.beam(e)
	case e.Object != "":
		result = w.object(e)
	case e.Placement != nil:
		result = w.boxed(e)
	}
	if result == nil {
		return nil
	}
	result.ID, result.Named, result.Type, result.Props, result.State = e.ID, e.Named, e.Type, building.ShownProps(e.Props), e.State.Or()
	if result.Storeys == nil {
		result.Storey, result.Storeys = w.elementStoreys(e, result)
	}
	if result.LoadBearing = e.LoadBearing; result.LoadBearing == nil {
		if t, ok := w.b.Registry.Type(e.Type); ok {
			result.LoadBearing = t.LoadBearing
		}
	}
	if e.Type == RoofWindowType {
		result.Shutter = w.shutter(e.ID, e.Props, result.State)
	}
	return result
}

func (w *work) elementStoreys(e *building.Element, result *Element) (string, []string) {
	storey := ""
	if result.Room != nil {
		storey = w.b.Owner(*result.Room)
	}
	if result.Room == nil && len(e.Passes) == 0 && len(w.b.Storeys) > 0 {
		storey = w.b.Storeys[len(w.b.Storeys)-1].ID // on the roof
	}
	if len(e.Passes) == 0 {
		return storey, []string{storey}
	}
	if storey == "" {
		storey = e.Passes[0]
	}
	return storey, e.Passes
}

func (w *work) boxed(e *building.Element) *Element {
	at := w.place(e.ID, e.Placement)
	if at == nil {
		return nil
	}
	size, provenance := w.sizes(e.ID, e.Type)
	z := at.position[2]
	return &Element{
		Room: w.roomOrBelow(at), Position: at.position, Direction: vector4(at.u), Size: size, SizeProvenance: provenance,
		Solids: []Solid{w.flatPrism("body", at.box(size[0], size[1]), z, z+size[2])},
		Sigma:  &at.sigma, Provenance: at.provenance, Determined: at.determined,
	}
}

// roomOrBelow is the room something is in, on the roof the one below it if there is one.
func (w *work) roomOrBelow(at *position) *string {
	if at.room != "" {
		return &at.room
	}
	if room := w.roomBelow(at.position); room != nil && w.floorKnown(*room) {
		return room
	}
	return nil // its height does not count from the floor of a room
}

// beam is a beam along its axis, or joists parallel to it across the whole room.
func (w *work) beam(e *building.Element) *Element {
	ring, ok := w.rings[e.Room]
	if !ok || !w.known(e.Run...) {
		w.skip(e.ID, "undetermined", e.ID)
		return nil
	}
	a, c := w.xy[e.Run[0]], w.xy[e.Run[1]]
	u := plane.Unit(a, c)
	v := plane.Left(u)
	width, byWidth := w.dims.value(e.ID, "width", 120)
	height, byHeight := w.dims.value(e.ID, "height", 200)
	under := w.dims.number(e.ID, "underside", usualUnderside)
	middle, length := plane.Mid(a, c), plane.Dist(a, c)
	low := w.floorZ(e.Room, middle) + under
	result := &Element{
		Room: &e.Room, Position: middle.At(low).Round(), Direction: vector4(u),
		Size: [3]float64{r1(length), r1(width), r1(height)}, SizeProvenance: observation.Weakest(byWidth, byHeight),
		Sigma: pointer(r1(w.sigma(e.Run...))), Provenance: w.weakest(e.Run...), Determined: w.determined(e.Run...),
	}
	shape, half := w.Sound(ring), [2]float64{-width / 2, width / 2}
	if e.Type != "core:joists" {
		strip := plane.Polygon(plane.Rectangle(a, u, v, [2]float64{-200, length + 200}, half))
		for _, p := range w.WithoutHoles(w.Intersection(strip, shape)) {
			result.Solids = append(result.Solids, w.flatPrism("body", p.Outline(), low, low+height))
		}
		result.Axis = &[2]Point3{a.At(low).Round(), c.At(low).Round()}
		return result
	}
	spacing := w.dims.number(e.ID, "spacing", 700)
	result.Spacing = pointer(r1(spacing))
	from, to := math.Inf(1), math.Inf(-1) // across the joists
	reach := 0.0
	for _, p := range ring {
		d := p.Sub(middle)
		from, to, reach = min(from, d.Dot(v)), max(to, d.Dot(v)), max(reach, math.Abs(d.Dot(u)))
	}
	if !w.countable(e.ID, spacing, to-from) {
		return nil
	}
	for k := math.Floor((from - width) / spacing); k <= math.Ceil((to+width)/spacing) && w.Err() == nil; k++ {
		across := [2]float64{k*spacing + half[0], k*spacing + half[1]}
		strip := bar(middle, u, v, [2]float64{-reach - 1, reach + 1}, across)
		for _, p := range w.Parts(w.Intersection(strip, shape)) {
			if p.Area() > width*200 {
				result.Solids = append(result.Solids, w.flatPrism("body", p.Outline(), low, low+height))
			}
		}
	}
	return result
}

// bar is a rectangle whose corners are not rounded.
func bar(at, u, v Point2, along, across [2]float64) plane.Shape {
	corner := func(s, t float64) Point2 { return at.Add(s, u).Add(t, v) }
	return plane.Polygon(plane.Ring{
		corner(along[0], across[0]), corner(along[1], across[0]), corner(along[1], across[1]), corner(along[0], across[1]),
	})
}

// countable refuses a spacing with which a repeated part would never come to an end.
func (w *work) countable(id string, spacing, length float64) bool {
	if spacing > 0 && length/spacing <= float64(w.options.MaxSolids) {
		return true
	}
	w.Fail(fault.New(fault.Geometry, id, "a spacing of %g mm is not possible", spacing))
	return false
}

// ceilingVoid is the empty space above a finished room, as a body that can be selected and seen in a section.
func (w *work) ceilingVoid(r *Room) *Element {
	v := r.Ceiling.Void
	if v == nil || len(r.Ceiling.Facets) == 0 {
		return nil
	}
	height := v.Height.number()
	result := &Element{
		ID: "void-" + strings.TrimPrefix(r.ID, "r-"), Type: "core:ceiling_void", Storey: r.Storey, Storeys: []string{r.Storey},
		Room: &r.ID, Direction: Point2{1, 0}, SizeProvenance: v.Height.Provenance, Sigma: v.Height.Sigma,
		Provenance: observation.Weakest(r.Ceiling.Provenance, v.Height.Provenance), State: building.Existing,
		Determined: r.Ceiling.Determined && v.Height.Determined,
	}
	lowest := math.Inf(1)
	var rings []plane.Ring
	for _, f := range r.Ceiling.Facets {
		bottom, top := make([]Point3, len(f)), make([]Point3, len(f))
		for i, p := range f {
			bottom[i], top[i] = p.Plan().At(p[2]+v.Start), p.Plan().At(p[2]+v.Start+height)
			lowest = min(lowest, r1(bottom[i][2]))
		}
		result.Solids = append(result.Solids, w.prism("body", bottom, top))
		rings = append(rings, plane.PlanRing(f))
	}
	footprint := union(w, rings)
	low, high := footprint.Bounds()
	result.Size = [3]float64{r1(high[0] - low[0]), r1(high[1] - low[1]), height}
	result.Position = footprint.Inside().At(lowest).Round()
	return result
}
