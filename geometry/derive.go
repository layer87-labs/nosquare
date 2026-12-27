// Package geometry derives solid geometry from observations and topology: geometry.json, the contract with every
// view, and report.json, which says how well the measurements fit. The same input gives the same bytes.
package geometry

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
	"github.com/layer87-labs/nosquare/solve"
)

// Options of Derive. The zero value is meant for a building of one's own; a server lowers the limits and sets a
// deadline on the context.
type Options struct {
	Solver     solve.Solver // default: solve.Robust
	MaxHeights int          // unknown heights; memory grows with the square, time with the cube. Default 6000
	MaxSolids  int          // default 200 000

	spoil func(k *plane.Kit, rule, id string) // of the tests: lets parts fail, see broken.go
	probe func(k *plane.Kit)                  // of the tests: lets operations fail
}

func (o Options) withDefaults() Options {
	if o.Solver == nil {
		o.Solver = solve.Robust{}
	}
	if o.MaxHeights <= 0 {
		o.MaxHeights = 6000
	}
	if o.MaxSolids <= 0 {
		o.MaxSolids = 200_000
	}
	return o
}

// Result is what Derive computes.
type Result struct {
	Geometry *Geometry
	Report   *Report
	Plan     *solve.Solution // for advice on the next measurement
	// Thickness lists the walls that were measured at one place and are only drawn or stated otherwise at another.
	Thickness []ThicknessConflict
	// Defects are panics that cost only a part of the building, for a log.
	Defects []*fault.Panic
}

// Paths of the derived files in a building.
const (
	GeometryPath = "derived/geometry.json"
	ReportPath   = "derived/report.json"
)

// work is what the builders share. Coordinates in xy are rounded; all geometry starts from them.
type work struct {
	*model
	*plane.Kit
	ctx     context.Context
	options Options
	solids  int

	problem         *solve.Problem
	plan            *solve.Solution
	thickness       []ThicknessConflict
	heights         *heights
	xy              map[string]Point2
	freeZ           map[string]float64 // heights given with coordinates
	freeSigma       map[string]float64 // their uncertainty
	positions       map[string][]*observation.Observation
	pointProvenance map[string]Provenance
	skipped         []Skipped
	partly          map[string]partly // of lines and trenches in the garden without a place

	rings      map[string]plane.Ring // of rooms
	floors     map[string]*plane.Surface
	ceilings   map[string]*plane.Surface
	outlines   map[string][]plane.Ring // of storeys, main ring first
	voids      map[string]float64      // room -> ceiling to the far side of its void
	leaning    map[string][]leaningFace
	undersides []underside // of roofs
	roofPlans  map[string]plane.Shape
	nextBelow  map[roofOver]float64 // floor of the storey above one below the same roof
	reachesIn  map[roofOver]bool    // roofs that end in the walls of a storey
	through    map[through]bool
	placed     map[string]*position
	on         map[string][]string // points that give a node its place
	spans      map[string][]hole   // wall -> openings of a storey below that reach into it
	recesses   map[string]*niche   // niches that were placed in a wall
	slabCuts   map[string][]plane.Shape
	sunk       map[string][]underside // by storey, see sunkFloors

	plot *plot // nil without one
	// plotLost: nobody knows where the points of the plot are, because that step failed. Waiting are the devices and lines
	// that have no place for that reason alone: nobody has to measure them.
	plotLost bool
	waiting  map[string]bool

	objects  map[string]string // what an object looks like -> key of its shape
	variants map[string]int    // of one template, beyond the first

	out *Geometry
}

// Derive computes the geometry of a building.
func Derive(ctx context.Context, b *building.Building, options Options) (result *Result, err error) {
	defer fault.Recover(&err)
	options = options.withDefaults()
	m := newModel(b)
	problem, skipped := m.planProblem()
	plan, err := options.Solver.Solve(ctx, problem)
	if err != nil {
		return nil, err
	}
	h, err := m.solveHeights(ctx, plan.XY, options.MaxHeights)
	if err != nil {
		return nil, err
	}
	w := &work{
		partly: map[string]partly{},
		model:  m, Kit: plane.NewKit(ctx), ctx: ctx, options: options, problem: problem, plan: plan, heights: h,
		skipped: append(skipped, h.skipped...),
		xy:      make(map[string]Point2, len(plan.XY)), freeZ: map[string]float64{}, freeSigma: map[string]float64{},
		positions: map[string][]*observation.Observation{}, pointProvenance: map[string]Provenance{},
		rings: map[string]plane.Ring{}, floors: map[string]*plane.Surface{}, ceilings: map[string]*plane.Surface{},
		outlines: map[string][]plane.Ring{}, voids: map[string]float64{}, leaning: map[string][]leaningFace{},
		placed: map[string]*position{}, on: map[string][]string{}, spans: map[string][]hole{}, recesses: map[string]*niche{}, slabCuts: map[string][]plane.Shape{}, sunk: map[string][]underside{},
		waiting: map[string]bool{},
		objects: map[string]string{}, variants: map[string]int{},
		out: &Geometry{},
	}
	if options.probe != nil {
		w.Probe = func() { options.probe(w.Kit) }
	}
	for p, xy := range plan.XY {
		w.xy[p] = Point2(xy).Round()
	}
	for _, p := range putInOrder(problem.Sides, w.xy) {
		delete(plan.Determined, p)
	}
	w.sortObservations()
	if err := w.assemble(); err != nil {
		return nil, err
	}
	return &Result{w.out, w.report(), plan, w.thickness, w.Defects}, nil
}

// Write stores a result in the building it was derived from.
func (r *Result) Write(ctx context.Context, store building.Store) error {
	for _, file := range []struct {
		path    string
		content any
	}{{ReportPath, r.Report}, {GeometryPath, r.Geometry}} {
		data, err := canon.JSON(file.content)
		if err != nil {
			return err
		}
		if err := store.Write(ctx, file.path, data); err != nil {
			return fault.Wrap(fault.IO, file.path, err)
		}
	}
	return nil
}

// StoredHash returns the input hash of the geometry that is stored in a building, or "" when there is none.
func StoredHash(ctx context.Context, source building.Reader) (string, error) {
	data, err := building.ReadFile(ctx, source, GeometryPath, maxStored)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	var stored struct {
		InputHash string `json:"input_hash"`
	}
	if json.Unmarshal(data, &stored) != nil {
		return "", nil // whatever it is, it does not belong to the input
	}
	return stored.InputHash, nil
}

const maxStored = 1 << 30

func (w *work) skip(id, rule string, objects ...string) {
	w.skipped = append(w.skipped, Skipped{id, rule, objects})
}

// known reports whether all points have a place.
func (w *work) known(points ...string) bool {
	return !slices.ContainsFunc(points, func(p string) bool { _, ok := w.xy[p]; return !ok })
}

// determined reports whether the places of all these points are known, and where they lie towards each other.
func (w *work) determined(points ...string) bool {
	return !slices.ContainsFunc(points, func(p string) bool { return !w.solution(p).Determined[p] }) && w.together(points...)
}

// together reports whether nothing speaks against joining these points. Some of the house may be known only in the frame
// of its plan and others only against the datum: each has a place, but nobody knows how far one is from the other.
func (w *work) together(points ...string) bool {
	inPlan, atDatum, outside := true, true, false
	add := func(p string) {
		if plan, datum := w.plan.Known(p); plan || datum {
			inPlan, atDatum = inPlan && plan, atDatum && datum
		}
	}
	for _, p := range points {
		if w.solution(p) == w.plan {
			add(p)
		} else {
			outside = true
		}
	}
	if outside && !inPlan { // the plot is only as near to these as what it was measured from
		for _, p := range w.plot.from {
			add(p)
		}
	}
	return inPlan || atDatum
}

// inPlan reports whether all these points of the house are known in the frame of its plan.
func (w *work) inPlan(points ...string) bool {
	return !slices.ContainsFunc(points, func(p string) bool { plan, _ := w.plan.Known(p); return !plan })
}

func (w *work) at(points []string) plane.Ring {
	ring := make(plane.Ring, len(points))
	for i, p := range points {
		ring[i] = w.xy[p]
	}
	return ring
}

// sigma is the largest uncertainty of several points.
func (w *work) sigma(points ...string) float64 {
	worst := 0.0
	for _, p := range points {
		s := w.solution(p)
		if s == w.plan {
			worst = max(worst, s.Sigma(p))
		} else {
			worst = max(worst, math.Hypot(s.Sigma(p), w.plot.base), w.plot.rough[p])
		}
	}
	return worst
}

// solution is the adjustment that has placed a point: that of the house or that of the plot.
func (w *work) solution(point string) *solve.Solution {
	if w.plot != nil && w.b.Outside(point) {
		return w.plot.plan
	}
	return w.plan
}

// elevation is the level of the floor of a storey. When nobody knows it, it is only where the solver has left the storey,
// any number at all. Heights that count from such a floor fit each other and nothing else: ask levelKnown, floorKnown or
// ceilingKnown before one is compared with a height of another storey, of the roof or of the ground.
func (w *work) elevation(storey string) float64 {
	return r1(w.heights.values[heightVar{level, storey}])
}

func (w *work) levelKnown(storey string) bool { return w.heights.determined[heightVar{level, storey}] }

// floorKnown reports whether the height of the floor of a room is known, by itself or with that of its storey.
func (w *work) floorKnown(room string) bool {
	if w.levelKnown(w.b.Owner(room)) {
		return true
	}
	_, complete := w.vertexHeights(w.b.Room(room), floor)
	return complete
}

func (w *work) ceilingKnown(room string) bool {
	if w.levelKnown(w.b.Owner(room)) {
		return true
	}
	_, complete := w.vertexHeights(w.b.Room(room), ceiling)
	return complete
}

func (w *work) nextStorey(storey string) string {
	if i := w.b.StoreyIndex(storey) + 1; i < len(w.b.Storeys) {
		return w.b.Storeys[i].ID
	}
	return ""
}

func (w *work) storeyBelow(storey string) string {
	if i := w.b.StoreyIndex(storey); i > 0 {
		return w.b.Storeys[i-1].ID
	}
	return ""
}

// storeyHeight is the way up to the next storey; nil for the highest one.
func (w *work) storeyHeight(storey string) *Quantity {
	upper := w.nextStorey(storey)
	if upper == "" {
		return nil
	}
	low, high := w.heights.quantity(heightVar{level, storey}), w.heights.quantity(heightVar{level, upper})
	if !low.Determined || !high.Determined {
		return pointer(unknown())
	}
	sigma := math.Hypot(low.uncertainty(), high.uncertainty())
	return pointer(quantity(high.number()-low.number(), sigma, high.Provenance))
}

func (w *work) floorZ(room string, at Point2) float64 {
	if s := w.floors[room]; !s.Empty() {
		return r1(s.Z(at))
	}
	return w.elevation(w.b.Owner(room))
}

// prism makes a solid and counts it against the limit.
func (w *work) prism(role string, bottom, top []Point3) Solid {
	if w.solids++; w.solids > w.options.MaxSolids {
		w.tooManySolids(role)
	}
	s := Solid{role, make([]Point3, len(bottom)), make([]Point3, len(top))}
	for i := range bottom {
		s.Bottom[i], s.Top[i] = bottom[i].Round(), top[i].Round()
		for k := range s.Bottom[i] {
			if sum := s.Bottom[i][k] + s.Top[i][k]; math.IsNaN(sum) || math.IsInf(sum, 0) { // the file could not be written
				w.Broken(fault.New(fault.Geometry, "", "a corner of a solid lies nowhere"))
			}
		}
	}
	return s
}

func (w *work) tooManySolids(place string) {
	err := fault.New(fault.Limit, place, "the building has more than %d solids", w.options.MaxSolids)
	if w.Extra {
		w.Broken(err)
		return
	}
	w.Fail(err)
}

func (w *work) flatPrism(role string, r plane.Ring, low, high float64) Solid {
	return w.prism(role, lift(r, low), lift(r, high))
}

func lift(r plane.Ring, z float64) []Point3 {
	return liftTo(r, func(Point2) float64 { return z })
}

func liftTo(r plane.Ring, z func(Point2) float64) []Point3 {
	result := make([]Point3, len(r))
	for i, p := range r {
		result[i] = p.At(z(p))
	}
	return result
}

func union(w *work, rings []plane.Ring) plane.Shape {
	shapes := make([]plane.Shape, len(rings))
	for i, r := range rings {
		shapes[i] = w.Sound(r)
	}
	return w.Union(shapes...)
}

// sortObservations files positions and heights under their object and finds out where every point came from.
func (w *work) sortObservations() {
	free := map[string][]*observation.Observation{}
	touching := map[string][]*observation.Observation{}
	for _, o := range w.b.Observations {
		if o.Kind == observation.Position {
			w.positions[o.Target.ID] = append(w.positions[o.Target.ID], o)
		}
		if o.Kind == observation.Coordinate && len(o.Value) == 3 {
			z := o.Value[2]
			if o.Datum == "raw" {
				layers := w.storeyBuildUp(w.b.Info.Datum.Storey)
				if layers == nil {
					w.skip(o.ID, "raw_height_not_convertible", o.At)
					continue
				}
				z -= layers.number()
			}
			free[o.At] = append(free[o.At], revalued(o, z, o.Sigma))
		}
		for _, p := range w.touched(o) {
			touching[p] = append(touching[p], o)
		}
	}
	if w.b.Plot != nil {
		for _, o := range w.b.Plot.Observations {
			if o.Kind == observation.LevelTransfer || o.Kind == observation.Note {
				continue
			}
			for _, p := range o.Mentioned() {
				if w.b.Outside(p) {
					touching[p] = append(touching[p], o)
				}
			}
		}
	}
	for p, rows := range free {
		q := combine(rows)
		w.freeZ[p], w.freeSigma[p] = q.number(), q.uncertainty()
	}
	for p, rows := range touching {
		w.pointProvenance[p] = observation.Dominant(rows)
	}
	for _, p := range w.b.Points {
		if _, known := w.pointProvenance[p.ID]; !known && len(p.On) == 2 {
			w.pointProvenance[p.ID] = w.weakest(p.On...)
		}
	}
}

// assemble builds the parts in the order in which they need each other.
func (w *work) assemble() error {
	w.step(OutlinesStep, w.storeyOutlines)
	if err := w.Err(); err != nil {
		return err
	}
	if err := w.plotPoints(); err != nil {
		return err
	}
	for _, x := range []struct {
		name string
		do   func()
	}{
		{RoofsStep, w.roofsAndStairs}, {"openings in slabs", w.slabOpenings}, {"", w.storeys}, {"slabs", w.slabs},
		{"what closes the gaps below roofs", w.closeRoofs}, {AroundStep, w.around}, {"cuts of the eaves", w.eavesCuts},
		{looksStep, w.trims},
		{"objects and timbers", w.elements}, {"plot", w.site}, {linesStep, w.systems}, {"solar panels", w.solar},
	} {
		if x.name == "" { // each room, wall and window guards itself; without all of them there is no house, and all else points to them
			x.do()
		} else if !w.step(x.name, x.do) && x.name == looksStep {
			w.plain()
		}
		if err := w.Err(); err != nil {
			return err
		}
	}
	for _, step := range []func(){w.afterwards, w.summary} {
		step()
		if err := w.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (w *work) storeyOutlines() {
	for _, s := range w.b.Storeys {
		rings := s.Rings()
		if len(rings) == 0 || !w.known(slices.Concat(rings...)...) {
			continue
		}
		var found []plane.Ring
		for _, r := range rings {
			found = append(found, w.at(w.wallLine(s, "", r)))
		}
		if slices.ContainsFunc(found, plane.Ring.Crossing) {
			w.skip(s.ID, "outline_impossible", s.ID)
			continue
		}
		w.outlines[s.ID] = found
	}
}

// afterwards adds what follows from the parts together.
func (w *work) afterwards() {
	id := w.b.Info.ID
	if w.b.Plot != nil {
		id = w.b.Plot.ID
	}
	for _, step := range []func(){w.crossings, w.unplaced, w.foundLines, w.roofsThrough, w.withoutWrongLevels, w.goneToo, w.siteBox} {
		w.guarded(id, step)
	}
}

func (w *work) roofsAndStairs() {
	for _, e := range w.b.Elements {
		w.At(e.ID)
		switch {
		case len(e.Planes) > 0:
			var r *Roof
			if w.part(NotComputed, e.ID, func() { r = w.roof(e) }) && r != nil {
				w.out.Roofs = append(w.out.Roofs, r)
			}
		case len(e.Flights) > 0:
			var s *Stair
			if w.part(NotComputed, e.ID, func() { s = w.stair(e) }) && s != nil {
				w.out.Stairs = append(w.out.Stairs, s)
			}
		}
	}
}

func (w *work) storeys() {
	stairs := map[string]plane.Shape{}
	for _, s := range w.out.Stairs {
		stairs[s.ID] = plane.Polygon(s.Footprint)
	}
	surfaces := map[string][2]*Surface{}
	for _, s := range w.b.Storeys { // all floors first: a wall ends below that of the storey above
		for _, room := range s.Rooms {
			w.At(room.ID)
			if !w.known(room.Boundary...) {
				w.skip(room.ID, "undetermined", room.ID)
				continue
			}
			if w.at(w.corners(room.Boundary)).Crossing() {
				w.skip(room.ID, "room_impossible", room.ID)
				continue
			}
			w.rings[room.ID] = w.at(room.Boundary)
			var found [2]*Surface
			for i, part := range []string{floor, ceiling} {
				var cuts []plane.Shape
				for _, id := range surfaceOf(room, part).Openings {
					if shape, ok := stairs[id]; ok {
						cuts = append(cuts, shape)
					}
				}
				slab := s.ID
				if part == ceiling {
					slab = w.nextStorey(s.ID)
				}
				cuts = append(cuts, w.slabCuts[slab]...)
				if !w.part(RoomIncomplete, room.ID, func() { found[i] = w.surface(room, part, cuts) }) {
					found[i] = &Surface{Kind: surfaceOf(room, part).Surface, State: surfaceOf(room, part).State.Or(), Provenance: observation.Assumed}
				}
				shape := plane.NewSurface(found[i].Facets)
				if part == floor {
					w.floors[room.ID] = shape
				} else {
					w.ceilings[room.ID] = shape
				}
			}
			surfaces[room.ID] = found
			if w.Err() != nil {
				return
			}
		}
	}
	for _, s := range w.b.Storeys {
		w.walls(s)
		var rooms []*Room
		for _, room := range s.Rooms {
			if found, ok := surfaces[room.ID]; ok {
				rooms = append(rooms, w.room(s, room, found[0], found[1]))
			}
		}
		w.out.Rooms = append(w.out.Rooms, rooms...)
		w.out.Storeys = append(w.out.Storeys, w.storey(s, rooms))
	}
}

func (w *work) storey(s *building.Storey, rooms []*Room) *Storey {
	result := &Storey{
		ID: s.ID, Named: s.Named, Order: w.b.StoreyIndex(s.ID), Elevation: w.heights.quantity(heightVar{level, s.ID}),
		Height: w.storeyHeight(s.ID), FloorBuildUp: w.storeyBuildUp(s.ID), SlabThickness: w.dims.get(s.ID, "slab_thickness"),
	}
	if outlines := w.outlines[s.ID]; len(outlines) > 0 {
		result.Outline, result.OutlineParts = outlines[0], outlines[1:]
		length, area := 0.0, 0.0
		for _, r := range outlines {
			length, area = length+r.Perimeter(), area+r.SquareMetres()
		}
		points := slices.Concat(s.Rings()...)
		result.GrossArea = pointer(rounded(area, w.sigma(points...)*length/2e6, w.weakest(points...), w.determined(points...), 2))
	}
	net := 0.0
	for _, r := range rooms {
		result.Rooms = append(result.Rooms, r.ID)
		if r.Floor.Kind != "none" && !w.b.Registry.Outdoor(r.Type) {
			net += r.Area.number()
			if cuts := w.slabCuts[s.ID]; len(cuts) > 0 {
				w.part(RoomIncomplete, r.ID, func() { net -= w.Intersection(w.Sound(w.rings[r.ID]), w.Union(cuts...)).Area() / 1e6 })
			}
		}
	}
	result.NetArea = plane.Round(net, 2)
	if layers := result.FloorBuildUp; layers != nil && result.Elevation.Determined {
		sigma := math.Hypot(result.Elevation.uncertainty(), layers.uncertainty())
		result.RawElevation = pointer(quantity(result.Elevation.number()-layers.number(), sigma, layers.Provenance))
	}
	return result
}

// joists reports whether the file needs the format 1.9: joists of a floor or ceiling with what lies between them.
func (g *Geometry) joists() bool {
	return slices.ContainsFunc(g.Rooms, func(r *Room) bool {
		return slices.ContainsFunc([]*Surface{r.Floor, r.Ceiling}, func(s *Surface) bool {
			return s != nil && slices.ContainsFunc(s.Layers, func(l SurfaceLayer) bool { return l.Between != nil || l.Width != nil || l.Spacing != nil })
		})
	})
}

// eaves reports whether the file needs the format 1.10: a roof that says how its eaves are cut.
func (g *Geometry) eaves() bool {
	return slices.ContainsFunc(g.Roofs, func(r *Roof) bool {
		return slices.ContainsFunc(r.Planes, func(p RoofPlane) bool { return len(p.Eaves) > 0 })
	})
}

// news reports whether the file holds something that the format has only had since 1.8. Every such thing has a line of its
// own.
func (g *Geometry) news() bool {
	return g.hasShutters() ||
		g.roofLayers() ||
		slices.ContainsFunc(g.Roofs, func(r *Roof) bool { return r.FallUnknown }) ||
		g.sloped()
}

func (w *work) summary() {
	b, g := w.b, w.out
	g.Format, g.Version = nosquare.GeometryFormat, nosquare.GeometryVersion
	g.Generator = Generator{"nosquare", nosquare.Version, w.options.Solver.Name()}
	g.InputHash, g.Locale = b.InputHash(), b.Config.Locale
	g.Units = Units{"mm", "deg", "m2", "m3"}
	g.Building = Building{
		ID: b.Info.ID, Named: b.Info.Named, Datum: b.Info.Datum, Ground: w.dims.get(b.Info.ID, "ground"),
	}
	if north := w.dims.get(b.Info.ID, "north"); north != nil {
		g.Building.North, g.Building.NorthProvenance = north.Value, north.Provenance
	}
	g.Building.Latitude = w.dims.get(b.Info.ID, "latitude")
	w.guarded(b.Info.ID, func() { g.Building.Box = g.bounds() })
	w.guarded(b.Info.ID, func() {
		for _, a := range b.Grid {
			if w.known(a.Points...) {
				g.Grid = append(g.Grid, Axis{a.ID, a.Name, [2]Point2{w.xy[a.Points[0]], w.xy[a.Points[1]]}})
			}
		}
		for _, p := range b.Points {
			g.Points = append(g.Points, w.point(p))
		}
		if b.Plot != nil {
			for _, p := range b.Plot.Points {
				g.Points = append(g.Points, w.point(p))
			}
		}
	})
	g.Types, g.Materials = map[string]registry.Description{}, map[string]registry.MaterialDescription{}
	w.guarded(b.Info.ID, w.describe)
	switch { // without anything new in it the file stays as it was
	case g.looks():
	case g.eaves(), g.hasBuiltIn(), g.hasDoorGlass(), len(g.Broken) > 0, slices.ContainsFunc(g.Roofs, func(r *Roof) bool { return r.CheeksPlanned != nil }):
		g.Version = "1.10"
	case g.joists(), g.Site != nil && g.Site.Terrain.Outline != nil:
		g.Version = "1.9"
	case g.news():
		g.Version = "1.8"
	default:
		g.Version = "1.7"
	}
}

// box grows around points.
type box struct{ low, high Point3 }

func newBox() *box {
	return &box{Point3{math.Inf(1), math.Inf(1), math.Inf(1)}, Point3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}}
}

func (b *box) add(points []Point3) {
	for _, p := range points {
		for i := range p {
			b.low[i], b.high[i] = min(b.low[i], p[i]), max(b.high[i], p[i])
		}
	}
}

func (b *box) addSolids(solids []Solid) {
	for _, s := range solids {
		b.add(s.Bottom)
		b.add(s.Top)
	}
}

func (b *box) box() [2]Point3 {
	if b.low[0] > b.high[0] {
		return [2]Point3{}
	}
	return [2]Point3{b.low, b.high}
}

func (g *Geometry) bounds() [2]Point3 {
	b := newBox()
	add, addSolids := b.add, b.addSolids
	for _, x := range g.Walls {
		addSolids(x.Solids)
	}
	for _, x := range g.Openings {
		if x.Shutter != nil && x.Shutter.BoxSolid != nil {
			addSolids([]Solid{*x.Shutter.BoxSolid})
		}
	}
	for _, x := range g.Slabs {
		addSolids(x.Solids)
	}
	for _, x := range g.Stairs {
		addSolids(x.Solids)
	}
	for _, x := range g.Elements {
		addSolids(x.Solids)
		addSolids(g.ObjectSolids(x))
	}
	for _, x := range g.Roofs {
		for _, p := range x.Planes {
			add(p.Ring)
		}
	}
	return b.box()
}

func (w *work) point(p *building.Point) *Point {
	result := &Point{ID: p.ID, Label: p.Label, Kind: p.Kind, Determined: w.determined(p.ID)}
	low, high := w.heights.quantity(heightVar{floor, p.ID}), w.heights.quantity(heightVar{ceiling, p.ID})
	result.ZFloor, result.SigmaFloor, result.ZCeiling, result.SigmaCeiling = low.Value, low.Sigma, high.Value, high.Sigma
	result.Provenance = w.weakest(p.ID)
	room := w.roomOf[p.ID]
	if at := w.placed[p.ID]; at != nil {
		room = at.room
		result.X, result.Y, result.Z = &at.position[0], &at.position[1], &at.position[2]
		result.SigmaXY, result.Provenance, result.Determined = &at.sigma, at.provenance, at.determined
	} else {
		if xy, ok := w.xy[p.ID]; ok {
			result.X, result.Y, result.SigmaXY = &xy[0], &xy[1], pointer(r1(w.sigma(p.ID)))
		}
		if z, ok := w.freeZ[p.ID]; ok {
			result.Z = &z
		}
		if w.plot != nil && result.X != nil && w.b.Outside(p.ID) {
			result.Z = pointer(w.terrainZ(w.xy[p.ID]))
		}
	}
	if w.plot != nil {
		if z, ok := w.plot.terrain[p.ID]; ok {
			result.Ground = pointer(quantity(z, w.plot.sigmas[p.ID], w.plot.levels[p.ID]))
		}
	}
	if room != "" {
		result.Room, result.Storey = &room, pointer(w.b.Owner(room))
	} else if owner := w.b.Owner(p.ID); w.b.Storey(owner) != nil {
		result.Storey = &owner
	}
	return result
}

// describe collects the types and materials that are used.
func (w *work) describe() {
	g := w.out
	use := func(name, category string) { g.Types[name] = w.b.Registry.Describe(name, category) }
	material := func(name string) { g.Materials[name] = w.b.Registry.DescribeMaterial(name) }
	known := func(p map[string]any) {
		for key, value := range p {
			d, ok := w.b.Registry.Property(key)
			if !ok {
				continue
			}
			if g.Properties == nil {
				g.Properties = map[string]registry.PropertyDescription{}
			}
			described, there := g.Properties[key]
			if !there {
				described = d.Describe()
			}
			if text, ok := value.(string); ok {
				described.Use(d, text)
			}
			g.Properties[key] = described
		}
	}
	props := func(p map[string]any) {
		known(p)
		for _, key := range []string{"core.material", "material"} {
			if name, ok := p[key].(string); ok {
				material(name)
			}
		}
	}
	// a type that is used in two categories is described by the later one in alphabetical order
	for _, x := range g.Elements {
		use(x.Type, "element")
		props(x.Props)
	}
	for _, x := range g.Around {
		use(x.Type, "element")
	}
	if s := g.Site; s != nil {
		for _, x := range s.items() {
			use(x.Type, "element")
			props(x.Props)
		}
	}
	for _, x := range g.Roofs {
		use(x.Type, "element")
		props(x.Props)
		for _, p := range x.Planes {
			if p.Material != nil {
				material(*p.Material)
			}
			for _, l := range p.Layers {
				material(l.Material)
				if l.Between != nil {
					material(*l.Between)
				}
			}
		}
	}
	for _, x := range g.Solar {
		use(x.Type, "element")
		props(x.Props)
	}
	for _, x := range g.Stairs {
		use(x.Type, "element")
		props(x.Props)
	}
	for _, x := range g.SlabOpenings {
		use(x.Type, "element")
		props(x.Props)
	}
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			use(n.Type, "node")
			props(n.Props)
		}
	}
	for _, x := range g.Openings {
		use(x.Type, "opening")
		props(x.Props)
	}
	for _, x := range g.Broken {
		if _, there := g.Types[x.Type]; !there && x.Type != "" {
			use(x.Type, "element")
		}
	}
	if len(w.b.PropertySources) > 0 {
		g.PropertySources = w.b.PropertySources
	}
	for _, x := range g.Rooms {
		use(x.Type, "room")
		props(x.Props)
		for _, l := range slices.Concat(x.Floor.Layers, x.Ceiling.Layers) {
			material(l.Material)
			if l.Between != nil {
				material(*l.Between)
			}
		}
	}
	for _, s := range g.Systems {
		for _, n := range s.Segments {
			use(n.Type, "segment")
			props(n.Props)
		}
	}
	for _, s := range g.Systems {
		use(s.Type, "system")
	}
	for _, x := range g.Walls {
		use(x.Type, "wall")
		props(x.Props)
		for _, l := range x.Layers {
			material(l.Material)
		}
	}
	delete(g.Materials, "")
}

func (w *work) report() *Report {
	r := &Report{
		InputHash: w.out.InputHash, Skipped: w.skipped, Quality: w.quality(), Scatter: plane.Round(w.plan.Scatter, 2),
	}
	if s := w.plan.Straightness; s != nil {
		r.Straightness = pointer(r1(*s))
	}
	var ids []string
	each(w.b, rooms, func(room *building.Room) { ids = append(ids, room.ID) })
	for _, i := range w.plan.Folded {
		r.FoldedRooms = append(r.FoldedRooms, ids[i])
	}
	var rows []solve.Residual
	explained := map[string]bool{} // survey values in the plan: the solver has found the wrong ones among them
	residuals, conflicts := w.plan.Residuals, w.plan.Conflicts
	if w.plot != nil {
		residuals, conflicts = slices.Concat(residuals, w.plot.plan.Residuals), slices.Concat(conflicts, w.plot.plan.Conflicts)
	}
	for _, x := range residuals {
		switch {
		case strings.HasPrefix(x.ID, anchorPrefix), strings.HasPrefix(x.ID, defaultPrefix) && w.b.Outside(x.ID[len(defaultPrefix):]):
		case strings.HasPrefix(x.ID, defaultPrefix):
			r.Defaults = append(r.Defaults, x.ID)
		case !strings.HasPrefix(x.ID, onLinePrefix):
			rows, explained[x.ID] = append(rows, x), true
		}
	}
	slices.Sort(r.Defaults)
	rows = append(rows, w.heights.residuals...)
	if w.plot != nil {
		rows = append(rows, w.plot.residuals...)
	}
	for _, o := range w.b.Rows() {
		if o.Provenance() != observation.Survey {
			delete(explained, o.ID)
		}
	}
	describe := func(x solve.Residual) Residual {
		result := Residual{ID: x.ID, Residual: r1(x.Residual), Sigma: r1(x.Sigma)}
		if x.Standardized != nil {
			result.Standardized = pointer(r1(*x.Standardized))
		}
		return result
	}
	byID := map[string]solve.Residual{}
	for _, x := range rows {
		byID[x.ID] = x
	}
	blamed := map[string]bool{}
	for _, c := range conflicts {
		conflict := Conflict{Strength: c.Strength, TestValue: r1(c.Test)}
		for _, s := range c.Suspects {
			suspect := Suspect{ID: s.ID, OffBy: r1(s.Residual)}
			if s.Slip != nil {
				if suspect.Slip = s.Slip.Kind; s.Slip.Kind != solve.Point {
					suspect.WouldFit = pointer(r1(s.Slip.Value))
				}
			}
			conflict.Suspects = append(conflict.Suspects, suspect)
			if !blamed[s.ID] {
				blamed[s.ID] = true
				r.Suspects = append(r.Suspects, describe(byID[s.ID]))
			}
		}
		for _, s := range c.Others {
			conflict.LessLikely = append(conflict.LessLikely, s.ID)
		}
		if len(c.Suspects) > 1 {
			first := c.Suspects[c.First()]
			conflict.RepeatFirst, conflict.Likely = first.ID, first.Chance >= solve.Likely
			for _, i := range c.Parts {
				conflict.RepeatWall, conflict.RepeatParts = c.Wall[:], append(conflict.RepeatParts, c.Suspects[i].ID)
			}
		}
		r.Conflicts = append(r.Conflicts, conflict)
	}
	var suspects []solve.Residual // heights and plan values: one by one, they are not explained together
	for _, x := range rows {
		if x.Assumed {
			continue
		}
		r.Redundancy.Measurements++
		if x.Standardized != nil {
			r.Redundancy.Checkable++
			if math.Abs(*x.Standardized) > 3 && !blamed[x.ID] && !explained[x.ID] {
				suspects = append(suspects, x)
			}
		}
	}
	// rounded, so that the order of equal ones does not depend on the last bit
	slices.SortStableFunc(suspects, func(a, b solve.Residual) int {
		return byFirst(plane.Round(math.Abs(*b.Standardized), 6)-plane.Round(math.Abs(*a.Standardized), 6), a.ID, b.ID)
	})
	for _, x := range suspects {
		r.Suspects = append(r.Suspects, describe(x))
	}
	weight := func(x solve.Residual) float64 { return plane.Round(math.Abs(x.Residual/x.Sigma), 3) }
	slices.SortStableFunc(rows, func(a, b solve.Residual) int { return byFirst(weight(b)-weight(a), a.ID, b.ID) })
	for _, x := range rows[:min(20, len(rows))] {
		r.LargestResiduals = append(r.LargestResiduals, describe(x))
	}
	r.OverriddenAssumptions = slices.Sorted(maps.Keys(w.heights.overridden))
	for _, p := range w.out.Points {
		if !p.Determined {
			r.UndeterminedPoints = append(r.UndeterminedPoints, p.ID)
		}
	}
	slices.Sort(r.UndeterminedPoints)
	return r
}

func byFirst(difference float64, a, b string) int {
	switch {
	case difference < 0:
		return -1
	case difference > 0:
		return 1
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
