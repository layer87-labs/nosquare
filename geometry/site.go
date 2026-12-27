package geometry

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Types of the plot that are more than an area, a barrier or an object.
const (
	TrenchType      = "site:trench"
	GateType        = "site:gate"
	OutbuildingType = "site:outbuilding"
	TreeType        = "site:tree"
	ParkingType     = "site:parking"
	ShadeType       = "site:shade"
	TerraceRoofType = "core:terrace_roof"
	VehicleType     = "site:vehicle"
	BankType        = "site:bank"
	WallType        = "site:garden_wall"
)

// site builds everything around the house on its finished points.
func (w *work) site() {
	p := w.plot
	if p == nil {
		return
	}
	out := &Site{ID: p.ID, Named: p.Named, Areas: []*SiteArea{}, Barriers: []*Barrier{}, Objects: []*SiteObject{}, Trenches: []*Trench{}, Crossings: []Crossing{}}
	w.out.Site = out
	w.At(p.ID)
	var house plane.Shape
	w.part(WholeIncomplete, p.ID, func() { house = w.houseOnGround() })
	p.house = house.Rings()
	if !w.part(NotComputed, p.ID, func() { w.siteTerrain(out, house) }) {
		out.Terrain = Terrain{Facets: [][]Point3{}}
	}
	if w.Err() != nil {
		return
	}
	w.vagueSteps()
	var above plane.Shape // what lies on top of the areas that are still to come
	recorded := map[string]int{}
	for at, e := range slices.Backward(p.Elements) {
		recorded[e.ID] = at
		w.At(e.ID)
		if w.Err() != nil {
			return
		}
		if neverThere(e) {
			continue
		}
		w.part(NotComputed, e.ID, func() {
			points := slices.Concat(e.Outline, e.Line, e.Foot)
			if e.At != "" {
				points = []string{e.At}
			}
			if e.Towards != "" && e.Object != "" {
				points = append(points, e.Towards)
			}
			if !w.known(points...) {
				w.skip(e.ID, "undetermined", e.ID)
				return
			}
			item := SiteItem{
				ID: e.ID, Named: e.Named, Type: e.Type, Points: points, Sigma: r1(w.sigma(points...)), Props: e.Props,
				State: e.State.Or(), Provenance: w.weakest(points...), Determined: w.determined(points...),
			}
			switch {
			case e.Type == TrenchType && len(e.Line) > 1:
				out.Trenches = append(out.Trenches, w.trench(e, item))
			case e.Type == BankType && len(e.Line) > 1:
				out.Banks = append(out.Banks, w.bank(e, item))
			case len(e.Line) > 0:
				out.Barriers = append(out.Barriers, w.barrier(e, item))
			case e.At != "":
				if o := w.standing(e, item); o != nil {
					out.Objects = append(out.Objects, o)
				}
			default:
				ring := counterClockwise(w.at(e.Outline))
				if ring.Crossing() {
					w.skip(e.ID, "area_impossible", e.ID)
					return
				}
				shape := w.Sound(ring)
				if t, _ := w.b.Registry.Type(e.Type); e.Type == OutbuildingType || t.Size != nil { // it has a height

					out.Objects = append(out.Objects, w.outbuilding(e, item, ring))
				} else {
					x := w.area(item, ring, w.Difference(w.Difference(shape, house), above))
					w.grade(x, e)
					if e.Type == StepsType {
						w.stairs(x, e)
					}
					if e.Type == ParkingType {
						x.Marks = w.bays(w.at(e.Outline), Number(e.Props["site.bays"]))
						if e.Props["site.bays"] != nil && x.Marks == nil {
							w.skip(e.ID, "spaces_impossible", e.ID)
						}
					}
					out.Areas = append(out.Areas, x)
				}
				if covered := w.Union(above, shape); w.Err() == nil { // else this area is taken back and covers nothing
					above = covered
				}
			}
		})
	}
	slices.Reverse(out.Areas)
	slices.Reverse(out.Barriers)
	slices.Reverse(out.Objects)
	slices.Reverse(out.Trenches)
	slices.Reverse(out.Banks)
	other := slices.ContainsFunc(out.Areas, func(a *SiteArea) bool { return !thereToday(a.State) }) ||
		slices.ContainsFunc(out.Objects, func(x *SiteObject) bool { return x.outlined() && !thereToday(x.State) })
	for _, x := range out.Objects {
		below := slices.IndexFunc(out.Areas, func(a *SiteArea) bool { return recorded[a.ID] > recorded[x.ID] })
		if !x.outlined() || below < 0 {
			continue
		}
		if x.below = &below; other {
			x.AreasBelow = &below
		}
	}
}

func counterClockwise(r plane.Ring) plane.Ring {
	if r.DoubleArea() < 0 {
		r = slices.Clone(r)
		slices.Reverse(r)
	}
	return r
}

// houseOnGround is the plan of the house where it stands in the terrain. A cellar that reaches further has the garden
// on top.
func (w *work) houseOnGround() plane.Shape {
	ground := w.dims.number(w.b.Info.ID, "ground", 0)
	var parts []plane.Ring
	for _, s := range w.out.Storeys {
		if !s.Elevation.known() {
			continue
		}
		low := s.Elevation.number()
		high := low + 2500
		if s.Height.known() {
			high = low + s.Height.number()
		}
		if low < ground+1000 && high > ground+1000 {
			parts = append(parts, w.outlines[s.ID]...)
		}
	}
	return union(w, parts)
}

func (w *work) siteTerrain(out *Site, house plane.Shape) {
	p := w.plot
	ground, given := 0.0, false
	if q := w.dims.get(w.b.Info.ID, "ground"); q.known() {
		ground, given = q.number(), true
	}
	known := map[string]Point3{}
	for id, z := range p.terrain {
		if xy, ok := w.xy[pointOf(id)]; ok {
			known[id] = xy.At(z)
		}
	}
	w.newSurface(known)
	told := true // the height at every corner of the house is
	for _, s := range w.b.Storeys {
		if s.ID != w.b.Info.Datum.Storey {
			continue
		}
		for _, id := range slices.Concat(s.Rings()...) {
			_, measured := known[id]
			if xy, ok := w.xy[id]; ok && !measured && given { // the height for the house counts where none was measured
				known[id] = xy.At(ground)
			} else if ok && !measured {
				told = false
			}
		}
	}
	atHouse := slices.ContainsFunc(slices.Collect(maps.Keys(known)), func(id string) bool {
		_, measured := p.terrain[id]
		return measured && !w.b.Outside(id)
	})
	for _, id := range w.plannedEdges() {
		delete(known, id)
	}
	for _, id := range slices.Sorted(maps.Keys(known)) {
		p.shown = append(p.shown, known[id])
	}
	p.steps = w.steps()
	stepped := slices.ContainsFunc(p.steps, func(s step) bool { return s.high })
	z := func(at Point2) float64 {
		if err := w.ctx.Err(); err != nil {
			w.Fail(err)
			return ground
		}
		return p.terrainAt(at, known, ground)
	}
	var all []Point2
	heights := map[Point2]bool{} // a corner that is needed for the shape of the terrain
	for _, x := range p.Points {
		if xy, ok := w.xy[x.ID]; ok {
			_, measured := known[x.ID]
			all, heights[xy] = append(all, xy), heights[xy] || measured
		}
	}
	for _, r := range house.Rings() {
		all = append(all, r...)
	}
	if stepped { // the ground at a corner of the house, where it was measured
		for _, q := range known {
			heights[q.Plan()] = true
		}
	}
	var ring plane.Ring
	if len(p.Boundary) > 2 && w.known(p.Boundary...) {
		ring = counterClockwise(w.at(p.Boundary))
		if ring.Crossing() {
			w.skip(p.ID, "boundary_impossible", p.ID)
			ring = nil
		} else {
			out.Boundary = w.boundary(ring)
			for _, q := range ring {
				out.Boundary.Ring = append(out.Boundary.Ring, q.At(ground).Round())
			}
		}
	} else if len(p.Boundary) > 0 {
		w.skip(p.ID, "undetermined", p.ID)
	}
	unbounded := ring == nil
	if unbounded { // everything that is there; around it comes a strip that belongs to nothing
		ring = apartBy(counterClockwise(plane.Hull(all...).Outline()), onBoundary, func(q Point2) bool { return heights[q] })
	}
	if len(ring) < 3 { // a place or a line only
		unbounded, ring = false, w.Offset(plane.Hull(all...), beyond).Outline()
	}
	if len(ring) < 3 {
		return
	}
	if unbounded && w.Sound(ring).Empty() { // too far away, which is said by now
		return
	}
	var places []Point2 // of the corners inside
	seen := map[Point2]bool{}
	for _, q := range all {
		if _, distance := ring.Nearest(q); distance < onBoundary || !ring.Contains(q) || seen[q] {
			continue
		}
		if seen[q] = true; stepped && !heights[q] { // a guess would only bend the ground
			continue
		}
		places = append(places, q)
	}
	slices.SortFunc(places, Point2.Compare)
	if len(ring)+len(places) > plane.MaxCorners { // the points without a height say nothing about the shape
		places = slices.DeleteFunc(places, func(q Point2) bool { return !heights[q] })
	}
	tooMany := func(corners int) bool {
		if corners <= plane.MaxCorners {
			return false
		}
		w.skip(p.ID, "terrain_too_detailed", p.ID)
		return true
	}
	if tooMany(len(ring) + len(places)) { // before any height is computed
		return
	}
	var edge rim
	var inner []Point3
	for _, q := range ring {
		edge = append(edge, q.At(z(q)))
	}
	for _, q := range places {
		inner = append(inner, q.At(z(q)))
	}
	var lines [][]Point3
	var owner []string
	for _, id := range slices.Sorted(maps.Keys(known)) { // a height on a side that its corners do not tell already
		q := known[id]
		sigma, measured := p.sigmas[id]
		if on, away := ring.Nearest(q.Plan()); (measured || unbounded) && away < onBoundary && (stepped || math.Abs(alongRing(edge, on)-q[2]) > sigma) {
			edge.put(q)
		}
	}
	type end struct {
		wall string
		foot bool
		at   Point2
	}
	ends := map[end]bool{} // of the tops and feet of garden walls, at the edge
	if stepped {
		for _, s := range p.steps {
			for k, line := range [][]Point3{s.top, s.foot} {
				pieces := edge.within(line)
				for _, piece := range append(slices.Clone(pieces), line) { // one along the edge has no pieces
					for _, q := range []Point3{piece[0], piece[len(piece)-1]} {
						if on, away := ring.Nearest(q.Plan()); s.high && s.upright && away < onBoundary {
							ends[end{s.id, k == 1, edge.put(on.At(q[2])).Plan().Round()}] = true
						}
					}
				}
				for _, piece := range pieces {
					if s.high {
						lines, owner = append(lines, piece), append(owner, s.id)
					}
				}
			}
		}
	}
	corners := map[Point2]bool{} // each once: the ends of a wall are points of the plot too
	for _, line := range append([][]Point3{edge, inner}, lines...) {
		for _, q := range line {
			corners[q.Plan().Round()] = true
		}
	}
	if tooMany(len(corners)) {
		return
	}
	facets, lost := w.Stepped(edge, inner, lines)
	for _, i := range lost {
		if !slices.ContainsFunc(w.skipped, func(s Skipped) bool { return s.Rule == "step_impossible" && s.ID == owner[i] }) {
			w.skip(owner[i], "step_impossible", owner[i])
		}
		for k := range p.steps {
			p.steps[k].high = p.steps[k].high && p.steps[k].id != owner[i]
		}
	}
	p.surface = plane.NewSurface(facets)
	for i := range edge {
		edge[i] = edge[i].Round()
	}
	if out.Boundary != nil {
		if out.Boundary.Ring = edge; len(edge) > len(ring) {
			out.Boundary.Edge, out.Boundary.Ring = edge, slices.DeleteFunc(slices.Clone(edge), func(q Point3) bool {
				return !slices.Contains(ring, q.Plan())
			})
		}
	}
	out.Terrain = Terrain{Facets: w.draped(w.Difference(w.Sound(ring), house)), Determined: p.measured, AtHouse: atHouse && told}
	if unbounded {
		out.Terrain.Outline, out.Terrain.Facets = edge, append(out.Terrain.Facets, edge.strip(beyond, func(a, b Point2) bool {
			return slices.ContainsFunc(p.steps, func(s step) bool {
				return s.high && (ends[end{s.id, false, a}] && ends[end{s.id, true, b}] || ends[end{s.id, true, a}] && ends[end{s.id, false, b}])
			})
		})...)
	}
	if atHouse && !told {
		w.skip(w.b.Info.ID, "ground_missing", w.b.Info.ID)
	}
}

func (w *work) boundary(ring plane.Ring) *Boundary {
	ids := w.plot.Boundary
	sigma := w.sigma(ids...)
	result := &Boundary{
		Points: ids, Perimeter: r1(ring.Perimeter()), Sigma: r1(sigma), Provenance: w.weakest(ids...), Determined: w.determined(ids...),
	}
	if w.at(ids).DoubleArea() < 0 {
		result.Points = slices.Clone(ids)
		slices.Reverse(result.Points)
	}
	result.Area = rounded(ring.SquareMetres(), areaSigma(ring, sigma), result.Provenance, result.Determined, 2)
	return result
}

// areaSigma is the uncertainty of an area in m² when every corner is off by sigma independently.
func areaSigma(r plane.Ring, sigma float64) float64 {
	sum := 0.0
	for i := range r {
		sum += math.Pow(plane.Dist(r[(i+len(r)-1)%len(r)], r[(i+1)%len(r)])/2, 2)
	}
	return math.Sqrt(sum) * sigma / 1e6
}

func (w *work) terrainZ(at Point2) float64 {
	if s := w.plot.surface; !s.Empty() {
		return r1(s.Z(at))
	}
	return w.dims.number(w.b.Info.ID, "ground", 0)
}

func (w *work) onTerrain(r []Point2) []Point3 {
	result := make([]Point3, len(r))
	for i, q := range r {
		result[i] = q.At(w.terrainZ(q)).Round()
	}
	return result
}

// draped covers a shape with pieces of the terrain.
func (w *work) draped(shape plane.Shape) [][]Point3 {
	result := [][]Point3{}
	if shape.Empty() || w.plot.surface.Empty() {
		return result
	}
	low, high := shape.Bounds()
	for _, f := range w.plot.surface.Facets {
		ring := plane.PlanRing(f)
		a, b := ring.Bounds()
		if a[0] > high[0] || a[1] > high[1] || b[0] < low[0] || b[1] < low[1] {
			continue
		}
		slope := plane.Fit(f)
		for _, part := range w.WithoutHoles(w.Intersection(plane.Polygon(ring), shape)) {
			outline := part.Outline()
			facet := make([]Point3, len(outline))
			for i, q := range outline {
				facet[i] = q.At(slope.Z(q)).Round()
			}
			result = append(result, facet)
		}
	}
	return result
}

func (w *work) area(item SiteItem, ring plane.Ring, free plane.Shape) *SiteArea {
	return &SiteArea{
		SiteItem: item, Ring: w.onTerrain(ring), Facets: w.draped(free),
		Area: rounded(free.Area()/1e6, areaSigma(ring, item.Sigma), item.Provenance, item.Determined, 2),
	}
}

// siteSize is a dimension, or the usual value of the type, which nobody measured.
func (w *work) siteSize(id, param string, usual float64) Quantity {
	if q := w.dims.get(id, param); q != nil {
		return *q
	}
	return assume(usual)
}

func (w *work) barrier(e *building.Element, item SiteItem) *Barrier {
	if len(e.Foot) > 0 {
		if found := w.retaining(e, item); found != nil {
			return found
		}
	}
	usual := w.b.Registry.Size(e.Type)
	line := w.at(e.Line)
	if e.Closed {
		line = append(slices.Clone(line), line[0])
	}
	result := &Barrier{
		SiteItem: item, Line: w.onTerrain(w.at(e.Line)), Closed: e.Closed, Length: r1(plane.Line(line).Length()),
		Height: w.siteSize(e.ID, "height", usual[2]), Width: w.siteSize(e.ID, "width", usual[1]), Solids: []Solid{},
	}
	if len(e.Line) < 2 {
		return result
	}
	for _, part := range w.WithoutHoles(w.Band(line, max(result.Width.number(), 1))) {
		bottom := w.onTerrain(part.Outline())
		top := slices.Clone(bottom)
		for i := range top {
			top[i][2] += result.Height.number()
		}
		result.Solids = append(result.Solids, w.prism("body", bottom, top))
	}
	return result
}

// maxBays is how many spaces a row can have, as in the registry.
const maxBays = 200

// Bays is the number of parking spaces of an area, 0 when nobody can tell.
func (a *SiteArea) Bays() int {
	if a.Type == StepsType {
		return 0
	}
	return max(len(a.Marks)-1, 0)
}

// bays are the lines between the spaces of a row. The first side of the outline runs along the row.
func (w *work) bays(ring plane.Ring, count float64) [][2]Point3 {
	if len(ring) != 4 || count < 1 || count > maxBays || count != math.Floor(count) {
		return nil
	}
	var marks [][2]Point3
	for i := range int(count) + 1 {
		share := float64(i) / count
		between := func(a, b Point2) Point2 { return a.Add(share, b.Sub(a)) }
		ends := w.onTerrain(plane.Ring{between(ring[0], ring[1]), between(ring[3], ring[2])})
		marks = append(marks, [2]Point3(ends))
	}
	return marks
}

// fromTemplate stands with its middle on its point. Its front looks towards the other point, without one to the side
// from which the building is drawn at the bottom of a plan.
func (w *work) fromTemplate(e *building.Element, item SiteItem) *SiteObject {
	size, sizes, key := w.templated(e)
	if key == "" {
		return nil
	}
	at, front := w.xy[e.At], Point2{0, -1}
	if e.Towards != "" && plane.Dist(at, w.xy[e.Towards]) >= 1 {
		front = plane.Unit(at, w.xy[e.Towards])
	}
	u := vector4(Point2{front[1], -front[0]})
	half := Point2{size[0] / 2, size[1] / 2}
	ring := counterClockwise(plane.Rectangle(at, u, front, [2]float64{-half[0], half[0]}, [2]float64{-half[1], half[1]}))
	z := w.terrainZ(at)
	result := &SiteObject{
		SiteItem: item, Position: at.Add(-half[1], front).At(z).Round(), Size: size, SizeProvenance: sizes, Solids: []Solid{},
		Object: key, Direction: &u,
	}
	if !w.addition(DetailMissing, e.ID, func() { result.Assumed, result.Steps = w.builtIn(e, key) }) {
		result.Assumed, result.Steps = nil, nil
	}
	result.Fixed = e.Fixed
	for _, p := range ring {
		result.Ring = append(result.Ring, p.At(z).Round())
	}
	return result
}

func (w *work) standing(e *building.Element, item SiteItem) *SiteObject {
	if e.Object != "" {
		return w.fromTemplate(e, item)
	}
	at := w.xy[e.At]
	usual := w.b.Registry.Size(e.Type)
	params := [3]string{"width", "depth", "height"}
	if e.Type == TreeType {
		params = [3]string{"crown", "trunk", "height"}
	}
	result := &SiteObject{SiteItem: item, Position: w.onTerrain([]Point2{at})[0], Solids: []Solid{}}
	var from []Provenance
	for i, param := range params {
		q := w.siteSize(e.ID, param, usual[i])
		result.Size[i] = q.number()
		from = append(from, q.Provenance)
	}
	result.SizeProvenance = observation.Weakest(from...)
	if e.Type != TreeType {
		half := Point2{result.Size[0] / 2, result.Size[1] / 2}
		ring := plane.Ring{{at[0] - half[0], at[1] - half[1]}, {at[0] + half[0], at[1] - half[1]}, {at[0] + half[0], at[1] + half[1]}, {at[0] - half[0], at[1] + half[1]}}
		result.Solids = append(result.Solids, w.flatPrism("body", ring, result.Position[2], result.Position[2]+result.Size[2]))
	}
	return result
}

func (w *work) outbuilding(e *building.Element, item SiteItem, ring plane.Ring) *SiteObject {
	base := w.onTerrain(ring)
	low, high := math.Inf(1), math.Inf(-1)
	for _, q := range base {
		low, high = min(low, q[2]), max(high, q[2])
	}
	height := w.siteSize(e.ID, "height", w.b.Registry.Size(e.Type)[2])
	centre, _ := plane.Polygon(ring).Centroid()
	a, b := ring.Bounds()
	return &SiteObject{
		SiteItem: item, Position: centre.At(low).Round(), Ring: base,
		SizeProvenance: observation.Weakest(item.Provenance, height.Provenance), // width and depth come from the corners
		Size:           [3]float64{r1(b[0] - a[0]), r1(b[1] - a[1]), height.number()},
		Solids:         []Solid{w.flatPrism("body", ring, low, high+height.number())},
	}
}

func (w *work) trench(e *building.Element, item SiteItem) *Trench {
	result := &Trench{
		SiteItem: item, Line: w.onTerrain(w.at(e.Line)), Width: orUnknown(w.dims.get(e.ID, "width")),
		Length: r1(plane.Line(w.at(e.Line)).Length()), Segments: []string{},
	}
	for _, q := range e.Line {
		result.Ground = append(result.Ground, w.groundAt(q, e.State, e.ID))
	}
	w.breaks(result.Line, result.Ground)
	for _, s := range w.b.Systems {
		for _, g := range s.Segments {
			route := w.routeOutside(g)
			for i := 1; i < len(route); i++ {
				if neighbours(e, route[i-1], route[i]) {
					result.Segments = append(result.Segments, g.ID)
					break
				}
			}
		}
	}
	return result
}

// neighbours reports whether two points follow each other in a trench: a line over both lies in it there.
func neighbours(trench *building.Element, p, q string) bool {
	a, b := slices.Index(trench.Line, p), slices.Index(trench.Line, q)
	return a >= 0 && b >= 0 && (a-b == 1 || b-a == 1)
}

// routeOutside lists the points of a route, "" for those inside the house. A device on a point of the plot is an end
// at that point.
func (w *work) routeOutside(g *building.Segment) []string {
	end := func(port string) string {
		id, _, _ := strings.Cut(port, "/")
		if n := w.b.Node(id); n != nil && n.Placement != nil {
			return n.Placement.Host.Point
		}
		return ""
	}
	route := []string{end(g.From)}
	for _, v := range g.Route {
		id := v.Via
		if !w.b.Outside(id) {
			id = ""
		}
		route = append(route, id)
	}
	return append(route, end(g.To))
}

// groundAt says how deep something lies at a point, by the first of the targets that has a depth.
func (w *work) groundAt(point string, state building.State, targets ...string) *Ground {
	at := w.xy[point]
	result := &Ground{Point: point, Terrain: w.terrainZ(at), Sigma: r1(w.sigma(point))}
	var rows []*observation.Observation
	for _, id := range targets {
		if rows = w.dims[[2]string{id, "depth"}]; len(rows) > 0 {
			break
		}
	}
	w.bury(result, rows, state.Or() == building.Planned)
	return result
}

// lineGround is the depth of a line at a point of its route. A trench tells it only where the line runs along it, and
// only when it was dug: a planned one holds planned lines at most. Trenches that disagree tell nothing.
func (w *work) lineGround(g *building.Segment, route []string, at int) *Ground {
	point := route[at]
	own := []string{g.ID + "/" + point, point, g.ID}
	result := w.groundAt(point, g.State, own...)
	if slices.ContainsFunc(own, func(id string) bool { return len(w.dims[[2]string{id, "depth"}]) > 0 }) {
		return result
	}
	var depth *Quantity
	from := ""
	for _, e := range w.b.Plot.Elements {
		state := e.State.Or()
		if e.Type != TrenchType || state == building.Removed || state == building.Planned && g.State.Or() != building.Planned ||
			!(at > 0 && neighbours(e, route[at-1], point) || at+1 < len(route) && neighbours(e, point, route[at+1])) {
			continue
		}
		found := w.dims.get(e.ID, "depth")
		if found == nil || depth != nil && depth.number() != found.number() {
			return result
		}
		depth, from = found, e.ID
	}
	if depth != nil {
		return w.groundAt(point, g.State, from)
	}
	return result
}

// buried reports whether it is known where something lies at a point.
func (g *Ground) buried() bool { return g.Depth != nil || g.z != nil }

func (g *Ground) at(xy Point2) Point3 {
	z := g.Terrain
	if g.z != nil {
		z = *g.z
	} else if g.Depth != nil {
		z -= *g.Depth
	}
	return xy.At(z).Round()
}

// placeOutside puts a device on a point of the plot.
func (w *work) placeOutside(id string, p *building.Placement) *position {
	point, device := p.Host.Point, w.b.Node(id)
	if device == nil { // from before that was refused
		w.skip(id, "only_devices_on_points", id)
		return nil
	}
	if w.plotLost {
		w.waiting[id] = true
		return nil
	}
	if w.plot == nil || !w.known(point) {
		w.skip(id, "position_missing", id)
		return nil
	}
	sin, cos := math.Sincos(p.Turn * math.Pi / 180)
	result := &position{
		u: Point2{cos, sin}, sigma: r1(w.sigma(point)), provenance: w.weakest(point), determined: w.determined(point), on: []string{point},
		ground: w.groundAt(point, device.State, id),
	}
	result.n = plane.Left(result.u)
	result.position = result.ground.at(w.xy[point])
	if above, until := w.aboveGround(id, w.xy[point]); above != nil && !result.ground.buried() {
		ground, sure := w.plot.terrain[heightID(point, until)]
		if !sure {
			ground = result.ground.Terrain
		}
		result.position[2], result.ground.sure = r1(ground+above.number()), sure
	}
	return result
}

// coverage is the ring that a sprinkler waters: its radius around, or a sector in the direction of the device.
func (w *work) coverage(n *building.Node, at *position) plane.Ring {
	radius := numeric(n.Props["plumb.radius"], 0) * 1000
	if radius <= 0 || radius > 100_000 {
		return nil
	}
	sweep := min(numeric(n.Props["plumb.arc"], 360), 360)
	if sweep <= 0 {
		return nil
	}
	const step = 10.0
	count := int(math.Ceil(sweep / step))
	middle := math.Atan2(at.u[1], at.u[0])
	centre := at.position.Plan()
	var ring plane.Ring
	last := count
	if sweep >= 360 {
		last--
	} else {
		ring = append(ring, centre)
	}
	for i := range last + 1 {
		sin, cos := math.Sincos(middle + (float64(i)/float64(count)-0.5)*sweep*math.Pi/180)
		ring = append(ring, centre.Add(radius, Point2{cos, sin}).Round())
	}
	return ring
}

// crossings finds the places where two lines cross in plan.
func (w *work) crossings() {
	if w.plot == nil || w.out.Site == nil {
		return
	}
	type leg struct {
		segment string
		a, b    Point3
		p, q    *Ground
		low     float64 // the line leaves the house here, as a share of the leg
		high    float64
	}
	var legs []leg
	for _, s := range w.out.Systems {
		for _, g := range s.Segments {
			for i := 1; i < len(g.Ground); i++ {
				p, q := g.Ground[i-1], g.Ground[i]
				if p == nil && q == nil {
					continue
				}
				x := leg{segment: g.ID, a: g.Polyline[i-1], b: g.Polyline[i], p: p, q: q, high: 1}
				if p == nil {
					x.low, x.p = w.plot.leaves(x.a.Plan(), x.b.Plan()), &Ground{}
				} else if q == nil {
					x.high, x.q = 1-w.plot.leaves(x.b.Plan(), x.a.Plan()), &Ground{}
				}
				legs = append(legs, x)
			}
		}
	}
	slices.SortStableFunc(legs, func(a, b leg) int { return cmpFloat(min(a.a[0], a.b[0]), min(b.a[0], b.b[0])) })
	compared := 0
	for i, x := range legs {
		for _, y := range legs[i+1:] {
			if min(y.a[0], y.b[0]) > max(x.a[0], x.b[0]) {
				break
			}
			if compared++; compared > maxCompared {
				w.Fail(fault.New(fault.Limit, w.plot.ID, "too many lines outside to compare"))
				return
			}
			if x.segment == y.segment {
				continue
			}
			d, e := x.b.Plan().Sub(x.a.Plan()), y.b.Plan().Sub(y.a.Plan())
			turn, between := d.Cross(e), y.a.Plan().Sub(x.a.Plan())
			if math.Abs(turn) < 1 {
				continue
			}
			t, f := between.Cross(e)/turn, between.Cross(d)/turn
			const end = 1e-6 // lines that share a point meet there, they do not cross
			if t <= x.low+end || t >= x.high-end || f <= y.low+end || f >= y.high-end {
				continue
			}
			c := Crossing{Segments: [2]string{x.segment, y.segment}, At: x.a.Plan().Add(t, d).Round()}
			c.Depths = [2]*float64{x.p.DepthTo(x.q, t), y.p.DepthTo(y.q, f)}
			if c.Depths[0] != nil && c.Depths[1] != nil {
				c.Clearance = pointer(r1(math.Abs(x.a[2] + t*(x.b[2]-x.a[2]) - y.a[2] - f*(y.b[2]-y.a[2]))))
			}
			if c.Segments[0] > c.Segments[1] {
				c.Segments[0], c.Segments[1] = c.Segments[1], c.Segments[0]
				c.Depths[0], c.Depths[1] = c.Depths[1], c.Depths[0]
			}
			w.out.Site.Crossings = append(w.out.Site.Crossings, c)
		}
	}
	slices.SortFunc(w.out.Site.Crossings, func(a, b Crossing) int {
		if c := slices.Compare(a.Segments[:], b.Segments[:]); c != 0 {
			return c
		}
		return a.At.Compare(b.At)
	})
}

const maxCompared = 5_000_000

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// DepthTo is the depth of a line on the way to its next point, t of the way along. Nobody knows it unless both ends have
// one and no wall or bank lies in between.
func (g *Ground) DepthTo(next *Ground, t float64) *float64 {
	if g == nil || next == nil || g.Depth == nil || next.Depth == nil || g.StepAfter {
		return nil
	}
	return pointer(r1(*g.Depth + t*(*next.Depth-*g.Depth)))
}

// siteBox is the box around everything on the plot.
func (w *work) siteBox() {
	s := w.out.Site
	if s == nil {
		return
	}
	b := newBox()
	for _, f := range s.Terrain.Facets {
		b.add(f)
	}
	for _, x := range s.Areas {
		b.add(x.Ring)
	}
	for _, x := range s.Barriers {
		b.add(x.Line)
		b.addSolids(x.Solids)
	}
	for _, x := range s.Objects {
		b.addSolids(w.out.SolidsOf(x))
		if x.Type == TreeType {
			p, half := x.Position, x.Size[0]/2
			b.add([]Point3{{p[0] - half, p[1] - half, p[2]}, {p[0] + half, p[1] + half, p[2] + x.Size[2]}})
		}
	}
	for _, x := range w.out.Systems {
		for _, g := range x.Segments {
			for i, at := range g.Ground {
				if at != nil {
					b.add(g.Polyline[i : i+1])
				}
			}
		}
	}
	s.Box = b.box()
}

// lengthOutside is how much of a line lies outside the house, from the wall on, mm.
func (w *work) lengthOutside(s *Segment, legs []float64) float64 {
	length := 0.0
	for i := 1; i < len(s.Ground); i++ {
		a, b := s.Polyline[i-1], s.Polyline[i]
		share := 1.0
		switch p, q := s.Ground[i-1], s.Ground[i]; {
		case p == nil && q == nil:
			continue
		case p == nil:
			share -= w.plot.leaves(a.Plan(), b.Plan())
		case q == nil:
			share -= w.plot.leaves(b.Plan(), a.Plan())
		}
		length += share * legs[i]
	}
	return r1(length)
}

// leaves tells where a line from the house to the garden passes the last wall, as a share of its length.
func (p *plot) leaves(inside, outside Point2) float64 {
	last, d := 0.0, outside.Sub(inside)
	for _, ring := range p.house {
		for i, a := range ring {
			side := ring[(i+1)%len(ring)].Sub(a)
			turn := d.Cross(side)
			if math.Abs(turn) < 1e-9 {
				continue
			}
			t, f := a.Sub(inside).Cross(side)/turn, a.Sub(inside).Cross(d)/turn
			if f >= 0 && f <= 1 && t <= 1 {
				last = max(last, t)
			}
		}
	}
	return last
}

// unplaced lists what is recorded in the ground but missing in the result, because one of its points has no place.
func (w *work) unplaced() {
	if w.out.Site == nil {
		return
	}
	there := map[string]bool{}
	for _, t := range w.out.Site.Trenches {
		there[t.ID] = true
	}
	for _, s := range w.out.Systems {
		for _, n := range s.Nodes {
			there[n.ID] = true
		}
		for _, x := range s.Segments {
			there[x.ID] = true
		}
	}
	add := func(id string, named building.Named, kind, of, system string, state building.State) {
		if !there[id] && state != building.Removed {
			part := w.partly[id]
			for _, run := range part.runs {
				w.breaks(run.Line, run.Ground)
			}
			w.out.Site.Unplaced = append(w.out.Site.Unplaced, Unplaced{id, named, kind, of, system, state.Or(), part.runs, part.missing})
		}
	}
	for _, e := range w.b.Plot.Elements {
		if e.Type == "site:trench" {
			var part partly
			for _, q := range e.Line {
				part.point(w, q, w.known(q), func() *Ground { return w.groundAt(q, e.State, e.ID) })
			}
			w.partly[e.ID] = part.done()
			add(e.ID, e.Named, "trench", e.Type, "", e.State)
		}
	}
	systems := w.b.Systems
	if w.out.Lacks(linesStep) {
		systems = nil // they are missing for another reason than their place
	}
	for _, s := range systems {
		garden := map[string]bool{}
		for _, n := range s.Nodes {
			if n.Placement != nil && n.Placement.Host.Point != "" {
				garden[n.ID] = true
				if point := n.Placement.Host.Point; !w.known(point) {
					w.partly[n.ID] = partly{missing: []MissingPlace{w.missing(point)}}
				}
				add(n.ID, n.Named, "device", n.Type, s.ID, n.State)
			}
		}
		for _, x := range s.Segments {
			from, _, _ := strings.Cut(x.From, "/")
			to, _, _ := strings.Cut(x.To, "/")
			if garden[from] || garden[to] || slices.ContainsFunc(x.Route, func(v building.Via) bool { return w.b.Outside(v.Via) }) {
				add(x.ID, x.Named, "line", x.Type, s.ID, x.State)
			}
		}
	}
}

// partly is what is known of a line that cannot be drawn as a whole.
type partly struct {
	runs    []KnownRun
	missing []MissingPlace
	run     KnownRun
	outside bool // the run has a point in the garden
}

// missing names a point or device without a place.
func (w *work) missing(id string) MissingPlace {
	m, placement := MissingPlace{ID: id, Kind: "point"}, (*building.Placement)(nil)
	if n := w.b.Node(id); n != nil {
		m.Named, m.Kind, placement = n.Named, "device", n.Placement
	} else if p := w.b.Point(id); p != nil {
		m.Name, placement = p.Label, p.Placement
	}
	if placement != nil {
		m.Room = placement.Host.Room
	}
	return m
}

// point goes on with a point of the plot, or ends the run there.
func (p *partly) point(w *work, id string, known bool, ground func() *Ground) {
	if !known {
		p.gap(w.missing(id))
		return
	}
	g := ground()
	p.outside = true
	p.run.Line, p.run.Ground = append(p.run.Line, g.at(w.xy[id])), append(p.run.Ground, g)
}

// inside goes on with a point in the house or at a device.
func (p *partly) inside(at Point3) {
	p.run.Line, p.run.Ground = append(p.run.Line, at), append(p.run.Ground, nil)
}

func (p *partly) gap(m MissingPlace) {
	p.end()
	if !slices.ContainsFunc(p.missing, func(x MissingPlace) bool { return x.ID == m.ID }) {
		p.missing = append(p.missing, m)
	}
}

func (p *partly) end() {
	if p.outside {
		p.runs = append(p.runs, p.run)
	}
	p.run, p.outside = KnownRun{}, false
}

func (p *partly) done() partly {
	p.end()
	return *p
}

// knownPart keeps what is known of a line of which a point or an end has no place.
func (w *work) knownPart(g *building.Segment, ports map[string]Point3) {
	route := w.routeOutside(g)
	var part partly
	outside := func(i int) {
		part.point(w, route[i], w.known(route[i]), func() *Ground { return w.lineGround(g, route, i) })
	}
	end := func(port, point string) {
		at, ok := ports[port]
		id, _, _ := strings.Cut(port, "/")
		switch {
		case ok:
			part.inside(at)
		case point == "" || w.known(point): // else its point is named
			part.gap(w.missing(id))
		}
	}
	last := len(route) - 1
	if end(g.From, route[0]); route[0] != "" {
		outside(0)
	}
	for i, v := range g.Route {
		switch at := w.placed[v.Via]; {
		case route[i+1] != "":
			outside(i + 1)
		case at != nil:
			part.inside(at.position)
		default:
			part.gap(w.missing(v.Via))
		}
	}
	if route[last] != "" {
		outside(last)
	}
	end(g.To, route[last])
	w.partly[g.ID] = part.done()
}

// foundLines puts lines that somebody came across on the plot, as far as their spots have a place.
func (w *work) foundLines() {
	site := w.out.Site
	if site == nil {
		return
	}
	for _, f := range w.b.Found {
		run, lost := FoundLine{ID: f.ID, Kind: f.Kind}, []MissingPlace(nil)
		finish := func() {
			if len(run.Spots) > 0 {
				w.breaks(run.Spots, run.Ground)
				site.Found = append(site.Found, run)
			}
			run.Spots, run.Ground = nil, nil
		}
		for _, spot := range f.Spots {
			switch {
			case !w.b.Outside(spot.Point):
				finish()
			case !w.known(spot.Point):
				finish()
				lost = append(lost, w.missing(spot.Point))
			default:
				g := w.groundAt(spot.Point, building.Existing, spot.Point)
				run.Spots, run.Ground = append(run.Spots, g.at(w.xy[spot.Point])), append(run.Ground, g)
			}
		}
		if finish(); lost != nil {
			site.Unplaced = append(site.Unplaced, Unplaced{ID: f.ID, Kind: "found", Type: f.Kind, State: building.Existing, Missing: lost})
		}
	}
}
