package plot

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// What it takes to lay a planned surface: how high it comes to lie, what has to be dug off and filled up, and what is
// there today. Nothing is guessed: what nobody has measured or entered stays unknown.

const (
	leastPiece  = 0.05 // m² that two areas have to share, less comes from rounding
	leastLength = 20.0 // mm of a line inside an area
	nearHeight  = 5000 // mm around a surface in which a height still says something about the ground in it
	leastWidth  = 300  // mm that a height has to lie off the line through two others
)

// Why something about earth is not known. They have a translation.
const (
	NoEarth  = "How much earth goes and comes needs the height of the ground at three places or more, in the surface or within 5 m of it and not all in one line."
	noGround = "The ground is only known up to the boundary of the plot, and beyond it where its height is recorded at every corner. The m³ of earth leave out the rest."
	noPlot   = "Nobody has recorded the boundary of the plot, so the ground is only known between the places where its height is recorded. The m³ of earth leave out the rest."
)

// Works are the heights and amounts of a planned surface. Lengths are mm.
type Works struct {
	Corners []WorksCorner `json:"corners"`
	Sides   []WorksSide   `json:"sides"`
	Area    float64       `json:"area_m2"`                    // without the house and what stands there
	Over    float64       `json:"computed_over_m2,omitempty"` // of it whose ground is known: the m³ of earth hold for that
	Left    float64       `json:"left_out_m2,omitempty"`      // of it that they leave out
	WhyLeft string        `json:"left_out_because,omitempty"`
	Also    []AlsoPlanned `json:"also_planned_here,omitempty"`

	// The heights of the ground in the surface or on its edge: how many were measured on site, and how many were read off a
	// plan, told or assumed.
	Heights int                 `json:"ground_heights_inside"`
	Unsure  int                 `json:"ground_heights_inside_not_measured,omitempty"`
	Source  geometry.Provenance `json:"ground_source,omitempty"`         // the weakest height in it or near it
	Outside float64             `json:"beyond_the_heights_m2,omitempty"` // of Over that does not lie between known heights: up to the boundary the ground is taken further
	Surface *Earth              `json:"to_the_surface,omitempty"`
	NoEarth string              `json:"earth_unknown,omitempty"`

	Thickness *geometry.Quantity `json:"thickness_mm,omitempty"` // of everything that is laid
	Bottom    *Earth             `json:"to_the_bottom,omitempty"`
	Layers    *float64           `json:"layers_m3,omitempty"` // the whole area times the thickness, also where the ground is not known
}

// AlsoPlanned is another planned surface on the same ground, such as a second variant. Each is computed as if it were alone.
type AlsoPlanned struct {
	ID   string  `json:"id"`
	Name string  `json:"name,omitempty"`
	Area float64 `json:"area_m2"` // that both have
}

// Earth is what goes and what comes between the ground as it is and a level to come, in m³ as it lies.
type Earth struct {
	Dig  float64 `json:"dig_m3"`
	Fill float64 `json:"fill_m3"`
}

// WorksCorner is a corner of the surface.
type WorksCorner struct {
	At     string   `json:"at"`
	Height float64  `json:"height_mm"`
	Ground *float64 `json:"ground_mm,omitempty"`
	Sigma  *float64 `json:"ground_sigma_mm,omitempty"`
	// Source is who knows the ground at this point. Without it the ground is computed from heights beside it.
	Source   geometry.Provenance `json:"ground_source,omitempty"`
	Measured bool                `json:"ground_measured"` // on site and at this point
	Above    *float64            `json:"above_ground_mm,omitempty"`
}

// WorksSide is a side of the surface.
type WorksSide struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Length float64 `json:"length_mm"`
	Fall   float64 `json:"fall_percent"` // from the first to the second, negative when it rises
}

// WorksOf computes a planned surface with a height, nil without one.
func WorksOf(ctx context.Context, b *building.Building, g *geometry.Geometry, a *geometry.SiteArea) (*Works, error) {
	if len(a.Planned) < 3 || g.Site == nil {
		return nil, nil
	}
	level := plane.Fit(a.Planned)
	points := map[string]*geometry.Point{}
	for _, p := range g.Points {
		points[p.ID] = p
	}
	w := &Works{}
	ring := plane.PlanRing(a.Ring)
	known := w.heights(g, ring) && g.Site.Terrain.Determined
	paved := pavements(g, a, points)
	edge := knownGround(g)
	told := func(p plane.P2) bool { // whether the ground at a place without a height of its own can be told
		return known && (len(edge) > 2 && onRing(edge, p) || slices.ContainsFunc(paved, func(x pavement) bool { return onRing(plane.PlanRing(x.area.Ring), p) }))
	}
	ground := func(p plane.P2) float64 { // of the ring, which lies on the ground
		for _, x := range slices.Backward(paved) {
			if ring := plane.PlanRing(x.area.Ring); onRing(ring, p) {
				return x.lies.Z(p)
			}
		}
		i := 0
		for k, q := range a.Ring {
			if plane.Dist(q.Plan(), p) < plane.Dist(a.Ring[i].Plan(), p) {
				i = k
			}
		}
		return a.Ring[i][2]
	}
	var at plane.Ring
	for _, id := range a.Points {
		p := points[id]
		if p == nil || p.X == nil || p.Y == nil {
			return nil, nil
		}
		here := plane.P2{*p.X, *p.Y}
		at = append(at, here)
		c := WorksCorner{At: id, Height: math.Round(level.Z(here))}
		if h := p.Ground; h != nil {
			c.Ground, c.Sigma, c.Source, c.Measured = new(math.Round(*h.Value)), h.Sigma, h.Provenance, h.Provenance == observation.Survey
		} else if told(here) {
			c.Ground = new(math.Round(ground(here)))
		}
		if c.Ground != nil {
			c.Above = new(c.Height - *c.Ground)
		}
		w.Corners = append(w.Corners, c)
	}
	for i, p := range at {
		k := (i + 1) % len(at)
		side := WorksSide{From: a.Points[i], To: a.Points[k], Length: math.Round(plane.Dist(p, at[k]))}
		if side.Length > 0 {
			side.Fall = plane.Round(100*(level.Z(p)-level.Z(at[k]))/plane.Dist(p, at[k]), 1)
		}
		w.Sides = append(w.Sides, side)
	}
	w.Thickness = geometry.Taken(b, a.ID, "thickness")
	k := plane.NewKit(ctx)
	k.At(a.ID)
	today := g.Today(k)
	whole := today.Extent(a)
	w.Also = alsoPlanned(k, g, a, whole)
	w.Area = plane.Round(whole.Area()/1e6, 2)
	if known {
		pieces := groundBelow(k, today, g, whole, paved)
		var covered []plane.Shape
		for _, f := range pieces {
			covered = append(covered, k.Sound(plane.PlanRing(f)))
		}
		on := k.Union(covered...)
		w.Surface, w.Over = earth(pieces, level), plane.Round(on.Area()/1e6, 2)
		w.beyond(k, g, on)
		if left := (whole.Area() - on.Area()) / 1e6; left >= leastPiece {
			w.Left, w.WhyLeft = plane.Round(left, 2), noGround
			if g.Site.Boundary == nil {
				w.WhyLeft = noPlot
			}
		}
		if w.Thickness != nil && w.Thickness.Value != nil {
			level.C -= *w.Thickness.Value
			w.Bottom = earth(pieces, level)
		}
		if w.Left > 0 && len(pieces) == 0 {
			w.Surface, w.Bottom, w.NoEarth = nil, nil, w.WhyLeft
		}
	} else {
		w.NoEarth = NoEarth
	}
	if w.Thickness != nil && w.Thickness.Value != nil {
		w.Layers = new(plane.Round(whole.Area()/1e6**w.Thickness.Value/1000, 1))
	}
	return w, k.Err()
}

// heights counts what is known about the ground in a surface, and reports whether that and what is known near it is enough
// to say how the ground runs there.
func (w *Works) heights(g *geometry.Geometry, ring plane.Ring) bool {
	var near []plane.P2
	var from []geometry.Provenance
	for _, p := range g.Points {
		if p.Ground == nil || p.X == nil || p.Y == nil {
			continue
		}
		at := plane.P2{*p.X, *p.Y}
		if _, away := ring.Nearest(at); away > nearHeight && !ring.Contains(at) {
			continue
		}
		near, from = append(near, at), append(from, p.Ground.Provenance)
		switch {
		case !onRing(ring, at):
		case p.Ground.Provenance == observation.Survey:
			w.Heights++
		default:
			w.Unsure++
		}
	}
	if len(from) > 0 {
		w.Source = observation.Weakest(from...)
	}
	var p, q plane.P2 // the two that lie furthest from each other, seen from the first one
	for i, at := range near {
		if i == 0 {
			p, q = at, at
		} else if plane.Dist(near[0], at) > plane.Dist(near[0], q) {
			q = at
		}
	}
	for _, at := range near {
		if plane.Dist(q, at) > plane.Dist(q, p) {
			p = at
		}
	}
	along := plane.Unit(p, q)
	return plane.Dist(p, q) >= leastWidth && slices.ContainsFunc(near, func(at plane.P2) bool { return math.Abs(along.Cross(at.Sub(p))) >= leastWidth })
}

// beyond says for how much of the known ground no height lies on the other side.
func (w *Works) beyond(k *plane.Kit, g *geometry.Geometry, whole plane.Shape) {
	if out := k.Difference(whole, plane.Hull(recorded(g)...)).Area() / 1e6; out >= leastPiece {
		w.Outside = plane.Round(out, 2)
	}
}

// recorded are the places where somebody has recorded the height of the ground.
func recorded(g *geometry.Geometry) (at []plane.P2) {
	for _, p := range g.Points {
		if p.Ground != nil && p.X != nil && p.Y != nil {
			at = append(at, plane.P2{*p.X, *p.Y})
		}
	}
	return at
}

// knownGround is how far the ground is known: to the boundary, or without one between the recorded heights. The corners of
// what is planned tell nothing about it.
func knownGround(g *geometry.Geometry) plane.Ring {
	if g.Site.Boundary != nil {
		return plane.PlanRing(g.Site.Boundary.Ring)
	}
	return plane.Hull(recorded(g)...).Outline()
}

// alsoPlanned are the other planned surfaces on the ground of one.
func alsoPlanned(k *plane.Kit, g *geometry.Geometry, a *geometry.SiteArea, whole plane.Shape) (found []AlsoPlanned) {
	for _, x := range g.Site.Areas {
		if x == a || x.State != building.Planned || !boxesMeet(a.Ring, x.Ring) {
			continue
		}
		if both := k.Intersection(whole, k.Sound(plane.PlanRing(x.Ring))).Area() / 1e6; both >= leastPiece {
			found = append(found, AlsoPlanned{x.ID, nameOf(x.Named), plane.Round(both, 2)})
		}
	}
	return found
}

func boxesMeet(a, b []geometry.Point3) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	low, high := plane.PlanRing(a).Bounds()
	from, to := plane.PlanRing(b).Bounds()
	return from[0] <= high[0] && to[0] >= low[0] && from[1] <= high[1] && to[1] >= low[1]
}

func onRing(ring plane.Ring, p plane.P2) bool {
	_, away := ring.Nearest(p)
	return away < 1 || ring.Contains(p)
}

// pavement is a surface with a measured fall, and the plane it lies in. One that is marked as going counts as well: its
// heights are those of the ground until somebody measures anew.
type pavement struct {
	area *geometry.SiteArea
	lies plane.Plane
}

func pavements(g *geometry.Geometry, planned *geometry.SiteArea, points map[string]*geometry.Point) (found []pavement) {
	for _, x := range g.Site.Areas {
		if x == planned || x.State == building.Planned || x.Fall == nil || x.Fall.Wanted {
			continue
		}
		var corners []plane.P3
		for _, id := range x.Points {
			if p := points[id]; p != nil && p.Ground != nil && p.X != nil && p.Y != nil {
				corners = append(corners, plane.P3{*p.X, *p.Y, *p.Ground.Value})
			}
		}
		if len(corners) > 2 {
			found = append(found, pavement{x, plane.Fit(corners)})
		}
	}
	return found
}

// groundBelow is the ground under a planned surface, as far as it is known. The terrain runs straight between all measured
// heights, also those beside a surface that is there: a corner of the house would dent a driveway in front of it. Where one
// with a measured fall lies, its own plane counts, also beyond the boundary.
func groundBelow(k *plane.Kit, today *geometry.Today, g *geometry.Geometry, whole plane.Shape, paved []pavement) [][]geometry.Point3 {
	var found [][]geometry.Point3
	rest := whole
	for _, x := range slices.Backward(paved) { // the last one lies on top
		shape := k.Sound(plane.PlanRing(x.area.Ring))
		for _, part := range k.WithoutHoles(k.Intersection(rest, shape)) {
			var piece []geometry.Point3
			for _, p := range part.Outline() {
				piece = append(piece, p.At(x.lies.Z(p)))
			}
			found = append(found, piece)
		}
		rest = k.Difference(rest, shape)
	}
	edge := knownGround(g)
	if len(edge) < 3 {
		return found
	}
	found = append(found, today.OnTerrain(k.Intersection(rest, k.Sound(edge)))...)
	terrain := plane.NewSurface(g.Site.Terrain.Facets)
	height := func(p plane.P2) (float64, bool) {
		for _, x := range g.Points {
			if x.Ground != nil && x.X != nil && x.Y != nil && plane.Dist(plane.P2{*x.X, *x.Y}, p) < 1 {
				return *x.Ground.Value, true
			}
		}
		for _, x := range slices.Backward(paved) {
			if ring := plane.PlanRing(x.area.Ring); onRing(ring, p) {
				return x.lies.Z(p), true
			}
		}
		_, away := edge.Nearest(p)
		return terrain.Z(p), away < 1
	}
	for _, part := range k.WithoutHoles(k.Difference(rest, k.Sound(edge))) { // straight between heights that were measured there
		var corners []geometry.Point3
		for _, p := range part.Outline() {
			if z, known := height(p); known {
				corners = append(corners, p.At(z))
			}
		}
		if len(corners) < len(part.Outline()) {
			continue
		}
		for _, t := range k.Triangles(plane.PlanRing(corners)) {
			found = append(found, []geometry.Point3{corners[t[0]], corners[t[1]], corners[t[2]]})
		}
	}
	return found
}

// earth compares pieces of the ground with a level.
func earth(ground [][]geometry.Point3, level plane.Plane) *Earth {
	var dig, fill float64
	for _, f := range ground {
		over := make([]plane.P3, len(f)) // how far the ground lies above the level
		for i, p := range f {
			over[i] = p.Plan().At(p[2] - level.Z(p.Plan()))
		}
		dig += above(over)
		for i := range over {
			over[i][2] = -over[i][2]
		}
		fill += above(over)
	}
	return &Earth{plane.Round(dig/1e9, 1), plane.Round(fill/1e9, 1)}
}

// above is the volume between a planar piece and level zero, where the piece lies above it.
func above(piece []plane.P3) float64 {
	var cut []plane.P3
	for i, p := range piece {
		q := piece[(i+1)%len(piece)]
		if p[2] >= 0 {
			cut = append(cut, p)
		}
		if (p[2] > 0) != (q[2] > 0) && p[2] != 0 && q[2] != 0 {
			t := p[2] / (p[2] - q[2])
			cut = append(cut, plane.P3{p[0] + t*(q[0]-p[0]), p[1] + t*(q[1]-p[1]), 0})
		}
	}
	sum := 0.0
	for i := 2; i < len(cut); i++ {
		a, b, c := cut[0], cut[i-1], cut[i]
		sum += b.Plan().Sub(a.Plan()).Cross(c.Plan().Sub(a.Plan())) / 2 * (a[2] + b[2] + c[2]) / 3
	}
	return math.Abs(sum)
}

// InTheWay is something recorded where something else is planned.
type InTheWay struct {
	Kind  string         `json:"kind"` // line, device, trench or found, which lie in the ground; surface, object, wall or bank
	ID    string         `json:"id"`
	Name  string         `json:"name,omitempty"`
	Type  string         `json:"type"`
	State building.State `json:"state"`
	Area  *float64       `json:"area_m2,omitempty"`   // of it that lies in the outline
	Whole bool           `json:"all_of_it,omitempty"` // nothing of the surface is left outside
	dig.Course
}

// InGround reports whether it is a line or something else that somebody could hit when digging.
func (x InTheWay) InGround() bool {
	return x.Kind == dig.Line || x.Kind == dig.Device || x.Kind == dig.Trench || x.Kind == dig.Found
}

// WhatIsInTheWay lists what is recorded where something with an outline is planned: first everything in the ground, planned
// or not, by the rules of dig, then what is there today. The second answer is how many m² of the outline lie outside the
// boundary, nil when that is not known.
func WhatIsInTheWay(ctx context.Context, b *building.Building, r *geometry.Result, id string, outline []geometry.Point3) ([]InTheWay, *float64, error) {
	g := r.Geometry
	k := plane.NewKit(ctx)
	k.At(id)
	ring := plane.PlanRing(outline)
	whole := k.Sound(ring)
	found := []InTheWay{}
	add := func(kind string, x geometry.SiteItem, more InTheWay) {
		more.Kind, more.ID, more.Name, more.Type, more.State = kind, x.ID, nameOf(x.Named), x.Type, x.State.Or()
		found = append(found, more)
	}
	there := func(x geometry.SiteItem) bool {
		return x.ID != id && (x.State.Or() == building.Existing || x.State.Or() == building.UnderConstruction)
	}
	along := func(line []geometry.Point3) *float64 {
		parts, _ := plane.Line(plane.PlanRing(line)).Split(whole.Areas())
		sum := 0.0
		for _, l := range parts {
			sum += l.Length()
		}
		if sum < leastLength {
			return nil
		}
		return new(math.Round(sum))
	}

	s := g.Site
	on := dig.Surface{ID: id, Two: TwoPlaces(b, r), Thickness: geometry.Taken(b, id, "thickness")}
	for _, a := range s.Areas {
		if a.ID == id && len(a.Planned) > 2 {
			on.Level, on.From = new(plane.Fit(a.Planned)), a.PlannedFrom
		}
	}
	for _, x := range dig.Under(g, outline, on) {
		found = append(found, InTheWay{Kind: x.Kind, ID: x.ID, Name: nameOf(x.Named), Type: x.Type, State: x.State, Course: x.Course})
	}
	today := g.Today(k)
	for _, x := range s.Areas {
		if !there(x.SiteItem) || x.Area.Value == nil || !boxesMeet(outline, x.Ring) {
			continue
		}
		shape := today.Extent(x)
		if in := k.Intersection(whole, shape).Area() / 1e6; in >= leastPiece {
			add("surface", x.SiteItem, InTheWay{Area: new(plane.Round(in, 2)), Whole: shape.Area()/1e6-in < leastPiece})
		}
	}
	for _, x := range s.Barriers {
		if there(x.SiteItem) {
			if length := along(x.Line); length != nil {
				add("wall", x.SiteItem, InTheWay{Course: dig.Course{Length: length}})
			}
		}
	}
	for _, x := range s.Banks {
		if there(x.SiteItem) {
			if length := along(x.Top); length != nil {
				add("bank", x.SiteItem, InTheWay{Course: dig.Course{Length: length}})
			}
		}
	}
	for _, x := range s.Objects {
		if !there(x.SiteItem) || geometry.Overhead(x.Type) || x.Type == geometry.VehicleType {
			continue
		}
		if len(x.Ring) == 0 {
			if onRing(ring, x.Position.Plan()) {
				add("object", x.SiteItem, InTheWay{})
			}
		} else if boxesMeet(outline, x.Ring) {
			if in := k.Intersection(whole, k.Sound(plane.PlanRing(x.Ring))).Area() / 1e6; in >= leastPiece {
				add("object", x.SiteItem, InTheWay{Area: new(plane.Round(in, 2))})
			}
		}
	}
	if s.Boundary == nil {
		return found, nil, k.Err()
	}
	beyond := k.Difference(whole, k.Sound(plane.PlanRing(s.Boundary.Ring))).Area() / 1e6
	if beyond < leastPiece {
		beyond = 0
	}
	return found, new(plane.Round(beyond, 2)), k.Err()
}

func nameOf(n building.Named) string { return *cmp.Or(n.Name, new(string)) }
