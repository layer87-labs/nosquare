package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// vertexHeights returns the height at every boundary point; points on a side without a measurement of their own are
// interpolated. complete is false when a default had to be used.
func (w *work) vertexHeights(room *building.Room, part string) (result []float64, complete bool) {
	known := func(p string) (float64, bool) {
		v := heightVar{part, p}
		return w.heights.values[v], w.heights.determined[v]
	}
	fallback := w.elevation(w.b.Owner(room.ID))
	if part == ceiling {
		fallback += usualClearance
	}
	complete = true
	for _, p := range room.Boundary {
		z, ok := known(p)
		if !ok && w.onLine(p) {
			ends := w.b.Point(p).On
			a, okA := known(ends[0])
			c, okC := known(ends[1])
			if ok = okA && okC; ok {
				z = a + share(w.xy[ends[0]], w.xy[p], w.xy[ends[1]])*(c-a)
			}
		}
		if !ok {
			z, complete = fallback, false
		}
		result = append(result, r1(z))
	}
	return result, complete
}

func (w *work) surface(room *building.Room, part string, cuts []plane.Shape) *Surface {
	spec := surfaceOf(room, part)
	result := &Surface{Kind: spec.Surface, State: spec.State.Or(), Provenance: w.surfaceProvenance(room, part)}
	heights, complete := w.vertexHeights(room, part)
	result.Determined = complete
	pts := make([]Point3, len(heights))
	sum, measured, sigma := 0.0, 0, -1.0
	for i, p := range room.Boundary {
		pts[i] = w.xy[p].At(heights[i])
		if v := (heightVar{part, p}); w.heights.determined[v] {
			sum, measured, sigma = sum+heights[i], measured+1, max(sigma, w.heights.sigmas[v])
		}
	}
	if measured > 0 {
		result.Sigma = pointer(r1(sigma))
	}
	shape := spec.Surface
	if shape == "roof" && !w.floorKnown(room.ID) { // how far the roof is above the floor is not known
		shape, result.Determined = "level", false
	}
	switch shape {
	case "none":
	case "roof":
		var limit *float64
		if measured > 0 {
			limit = pointer(r1(sum / float64(measured)))
		}
		result.Facets = w.roofFacets(w.rings[room.ID], limit, cuts)
		result.Determined = len(result.Facets) > 0
	default:
		chords := make([][2]int, len(spec.Breaklines))
		for i, line := range spec.Breaklines {
			chords[i] = [2]int{slices.Index(room.Boundary, line[0]), slices.Index(room.Boundary, line[1])}
		}
		fit := plane.Fit(pts)
		switch shape {
		case "level":
			mean := 0.0
			for _, z := range heights {
				mean += z / float64(len(heights))
			}
			pts = lift(plane.PlanRing(pts), r1(mean))
		case "plane":
			pts = liftTo(plane.PlanRing(pts), func(p Point2) float64 { return r1(fit.Z(p)) })
		}
		if gradient := fit.Gradient(); shape != "level" && len(chords) == 0 && gradient > 0.0005 {
			result.Slope = &Slope{plane.Round(gradient*1000, 1), direction(fit.A, fit.B)}
		}
		result.Facets = w.Facets(pts, chords, cuts)
	}
	for _, l := range spec.Layers {
		target := room.ID + "/" + part + "/" + l.ID
		result.Layers = append(result.Layers, SurfaceLayer{
			l.ID, l.Function, l.Material, l.State.Or(), orUnknown(w.dims.get(target, "thickness")), w.dims.get(target, "drop"),
		})
	}
	result.Assumptions = w.assumptions(room, part)
	if spec.Surface != "none" {
		result.BuildUp = w.buildUp(room.ID, part)
	}
	if result.Void = void(result.Layers); result.Void != nil && part == ceiling {
		w.voids[room.ID] = result.Void.Start + result.Void.Height.number()
	}
	return result
}

// direction of a slope in degrees, counter-clockwise from the x axis.
func direction(x, y float64) float64 {
	degrees := plane.Round(math.Mod(math.Atan2(y, x)*180/math.Pi+360, 360), 1)
	if degrees == 360 {
		return 0
	}
	return degrees
}

// roofFacets is a ceiling that follows the underside of the roof up to a height.
func (w *work) roofFacets(ring plane.Ring, limit *float64, cuts []plane.Shape) [][]Point3 {
	var facets [][]Point3
	for _, piece := range w.belowRoof(w.Sound(ring), limit) {
		shape := piece.shape
		for _, c := range cuts {
			shape = w.Difference(shape, c)
		}
		for _, q := range w.WithoutHoles(shape) {
			facets = append(facets, liftTo(q.Outline(), func(p Point2) float64 { return r1(piece.z(p)) }))
		}
	}
	return facets
}

func (w *work) assumptions(room *building.Room, part string) []string {
	var ids []string
	for _, p := range room.Boundary {
		for _, o := range w.heights.sources[heightVar{part, p}] {
			if o.Kind == observation.Constraint && o.Provenance() == observation.Assumed && !w.heights.overridden[o.ID] {
				ids = append(ids, o.ID)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (w *work) surfaceProvenance(room *building.Room, part string) Provenance {
	var rows []*observation.Observation
	for _, p := range room.Boundary {
		for _, o := range w.heights.sources[heightVar{part, p}] {
			if !w.heights.overridden[o.ID] {
				rows = append(rows, o)
			}
		}
	}
	return observation.Dominant(rows)
}

// void is the existing layer of air behind a surface; nil when it or a layer in front of it has no thickness.
func void(layers []SurfaceLayer) *Void {
	start := 0.0
	for _, l := range layers {
		if l.State != building.Existing {
			continue
		}
		if !l.Thickness.known() {
			return nil
		}
		if l.Function == "air" {
			return &Void{r1(start), l.Thickness}
		}
		start += l.Thickness.number()
	}
	return nil
}

// rawRoom is the room as the shell builder sees it: without plaster, floor build-up and lining of the ceiling.
func (w *work) rawRoom(s *building.Storey, room *building.Room, low, high *Surface, clear float64) *RawRoom {
	ids := room.Boundary
	sides := make([]float64, len(ids))
	for i, p := range ids {
		q := ids[(i+1)%len(ids)]
		found := false
		for _, wall := range s.Walls {
			for side, face := range wall.Faces {
				if face.Room != room.ID {
					continue
				}
				if points := w.face(face); !slices.Contains(points, p) || !slices.Contains(points, q) {
					continue
				}
				plaster, ok := w.plaster(wall, side)
				if !ok {
					return nil
				}
				if !found {
					sides[i], found = plaster.value, true
				}
			}
		}
	}
	ring := w.rings[room.ID].Offset(sides)
	result := &RawRoom{Polygon: ring, Area: plane.Round(ring.SquareMetres(), 2)}
	if low.BuildUp != nil && high.BuildUp != nil {
		result.ClearHeight = pointer(r1(clear + low.BuildUp.number() + high.BuildUp.number()))
	}
	return result
}

func (w *work) room(s *building.Storey, room *building.Room, low, high *Surface) *Room {
	w.At(room.ID)
	ids, ring := room.Boundary, w.rings[room.ID]
	gradient := make([][2]float64, len(ids))
	for i := range ids {
		before, after := ring[(i+len(ids)-1)%len(ids)], ring[(i+1)%len(ids)]
		gradient[i] = [2]float64{(after[1] - before[1]) / 2e6, (before[0] - after[0]) / 2e6}
	}
	result := &Room{
		ID: room.ID, Named: room.Named, Type: room.Type, Storey: s.ID, LOD: room.LOD, Points: ids, Polygon: ring,
		Floor: low, Ceiling: high, Perimeter: r1(ring.Perimeter()), Props: room.Props, State: room.State.Or(),
		Provenance: w.weakest(w.corners(ids)...), Determined: w.determined(ids...),
	}
	area := plane.Round(ring.SquareMetres(), 2)
	// a door that slides along its wall does not change the area
	result.Area = rounded(area, w.plan.Propagate(ids, gradient), result.Provenance, w.determined(w.bends(ids)...), 2)

	drop := 0.0
	for _, l := range high.Layers {
		if l.Drop != nil && l.State == building.Existing {
			drop = max(drop, l.Drop.number())
		}
	}
	base := w.elevation(s.ID)
	clearance := func(p Point3) float64 {
		z := base
		if floors := w.floors[room.ID]; !floors.Empty() {
			z = floors.Z(p.Plan())
		}
		return p[2] - drop - z
	}
	var clear []float64
	volume := 0.0
	for _, f := range high.Facets {
		for _, p := range f {
			clear = append(clear, clearance(p))
		}
		shape := plane.Polygon(plane.PlanRing(f))
		if centre, ok := shape.Centroid(); ok {
			volume += shape.Area() * clearance(centre.At(plane.Fit(f).Z(centre))) / 1e9
		}
	}
	if len(clear) == 0 { // open to the storey above
		height := usualClearance
		if h := w.storeyHeight(s.ID); h.number() != 0 {
			height = h.number()
		}
		clear, volume = []float64{height}, area*height/1000
	}
	lowest, highest := slices.Min(clear), slices.Max(clear)
	result.Volume = plane.Round(volume, 1)
	result.ClearHeight = ClearHeight{
		Min: r1(lowest), Max: r1(highest), Provenance: high.Provenance,
		Determined: (high.Determined || high.Kind == "none") && w.floorKnown(room.ID),
	}
	if low.Sigma != nil || high.Sigma != nil {
		sum := 0.0
		for _, s := range []*float64{low.Sigma, high.Sigma} {
			if s != nil {
				sum = math.Hypot(sum, *s)
			}
		}
		result.ClearHeight.Sigma = pointer(r1(sum))
	}
	if w.leansAt(s.ID, ring) {
		mean := 0.0
		for _, h := range clear {
			mean += h / float64(len(clear))
		}
		for _, p := range ring {
			result.PolygonTop = append(result.PolygonTop, w.shift(s.ID, p, mean).Round())
		}
	}
	result.Raw = w.rawRoom(s, room, low, high, lowest)
	if !result.Determined {
		result.Measured = w.measured(room, result)
	}
	return result
}

// measured says what was measured on site of a room that is not determined; nil when nothing was.
func (w *work) measured(room *building.Room, result *Room) *Measured {
	taped := map[pair]bool{}
	for _, o := range w.b.Observations {
		if o.Kind == observation.Distance && o.Provenance() == observation.Survey {
			taped[newPair(o.From, o.To)] = true
		}
	}
	corners := w.corners(room.Boundary)
	n, ends := len(corners), func(side []string) [2]string { return [2]string{side[0], side[len(side)-1]} }
	found := &Measured{Height: result.ClearHeight.Determined && result.ClearHeight.Provenance == observation.Survey}
	for _, side := range w.sides(room) {
		inParts := true
		for i := 1; i < len(side); i++ {
			inParts = inParts && taped[newPair(side[i-1], side[i])]
		}
		if e := ends(side); inParts || taped[newPair(e[0], e[1])] {
			found.Sides = append(found.Sides, e)
		}
	}
	diagonal := n < 4
	for i, p := range corners {
		for j := i + 2; j < n; j++ {
			diagonal = diagonal || (i > 0 || j < n-1) && taped[newPair(p, corners[j])]
		}
	}
	if len(found.Sides) == 0 && !found.Height {
		return nil
	}
	// a room with square corners has two sides less to measure than it has
	if len(found.Sides) < max(n-2, 2) {
		found.Missing = append(found.Missing, "sides")
	}
	if !diagonal {
		found.Missing = append(found.Missing, "diagonal")
	}
	if slices.ContainsFunc(room.Boundary, func(p string) bool {
		return !slices.Contains(corners, p) && !w.determined(p)
	}) {
		found.Missing = append(found.Missing, "openings")
	}
	if !found.Height {
		found.Missing = append(found.Missing, "height")
	}
	return found
}
