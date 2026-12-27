package plot

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// What it takes to lay a planned surface: how high it comes to lie, what has to be dug off and filled up, and what is
// there today. Nothing is guessed: what nobody has measured or entered stays unknown.

const (
	leastPiece  = 0.05 // m² that two areas have to share, less comes from rounding
	leastLength = 20.0 // mm of a line inside an area
)

// Works are the heights and amounts of a planned surface. Lengths are mm.
type Works struct {
	Corners []WorksCorner `json:"corners"`
	Sides   []WorksSide   `json:"sides"`
	Over    float64       `json:"computed_over_m2"`
	Heights int           `json:"ground_heights_inside"` // points with a measured height in it or on its edge
	Surface *Earth        `json:"to_the_surface,omitempty"`

	Thickness *geometry.Quantity `json:"thickness_mm,omitempty"` // of everything that is laid
	Bottom    *Earth             `json:"to_the_bottom,omitempty"`
	Layers    *float64           `json:"layers_m3,omitempty"` // area times thickness
}

// Earth is what goes and what comes between the ground as it is and a level to come, in m³ as it lies.
type Earth struct {
	Dig  float64 `json:"dig_m3"`
	Fill float64 `json:"fill_m3"`
}

// WorksCorner is a corner of the surface.
type WorksCorner struct {
	At       string   `json:"at"`
	Height   float64  `json:"height_mm"`
	Ground   *float64 `json:"ground_mm,omitempty"`
	Measured bool     `json:"ground_measured"` // otherwise it lies between heights that were measured elsewhere
	Above    *float64 `json:"above_ground_mm,omitempty"`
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
	known := g.Site.Terrain.Determined
	paved := pavements(g, a, points)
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
		c := WorksCorner{At: id, Height: math.Round(level.Z(here)), Measured: p.Ground != nil}
		if known {
			c.Ground = new(math.Round(ground(here)))
			if c.Measured {
				c.Ground = new(math.Round(*p.Ground.Value))
			}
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
	ring := plane.PlanRing(a.Ring)
	for _, p := range g.Points {
		if p.Ground != nil && p.X != nil && p.Y != nil {
			if onRing(ring, plane.P2{*p.X, *p.Y}) {
				w.Heights++
			}
		}
	}
	w.Thickness = geometry.Taken(b, a.ID, "thickness")
	if a.Area.Value != nil {
		w.Over = *a.Area.Value
	}
	k := plane.NewKit(ctx)
	k.At(a.ID)
	pieces := groundBelow(k, a, paved)
	if known {
		w.Surface = earth(pieces, level)
	}
	if w.Thickness != nil && w.Thickness.Value != nil {
		w.Layers = new(plane.Round(w.Over**w.Thickness.Value/1000, 1))
		if known {
			level.C -= *w.Thickness.Value
			w.Bottom = earth(pieces, level)
		}
	}
	return w, k.Err()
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

// groundBelow is the ground under a planned surface. The terrain runs straight between all measured heights, also those
// beside a surface that is there: a corner of the house would dent a driveway in front of it. Where one with a measured
// fall lies, its own plane counts.
func groundBelow(k *plane.Kit, a *geometry.SiteArea, paved []pavement) [][]geometry.Point3 {
	var found [][]geometry.Point3
	lay := func(on plane.Plane, part plane.Shape) {
		for _, x := range k.WithoutHoles(part) {
			var piece []geometry.Point3
			for _, p := range x.Outline() {
				piece = append(piece, p.At(on.Z(p)))
			}
			found = append(found, piece)
		}
	}
	whole := pieces(k, a.Facets)
	var done []plane.Shape
	for _, x := range slices.Backward(paved) { // the last one lies on top
		if part := k.Intersection(k.Difference(whole, k.Union(done...)), k.Sound(plane.PlanRing(x.area.Ring))); !part.Empty() {
			lay(x.lies, part)
			done = append(done, part)
		}
	}
	if len(done) == 0 {
		return a.Facets
	}
	rest := k.Union(done...)
	for _, f := range a.Facets {
		lay(plane.Fit(f), k.Difference(k.Sound(plane.PlanRing(f)), rest))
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
	Kind   string         `json:"kind"` // surface, object, wall, bank, trench, device or line
	ID     string         `json:"id"`
	Name   string         `json:"name,omitempty"`
	Type   string         `json:"type"`
	State  building.State `json:"state"`
	Area   *float64       `json:"area_m2,omitempty"`   // of it that lies in the outline
	Whole  bool           `json:"all_of_it,omitempty"` // nothing of the surface is left outside
	Length *float64       `json:"length_mm,omitempty"` // of it that lies in the outline
	Points []Buried       `json:"points,omitempty"`    // of a line, trench or device
}

// Buried is how deep something lies at a point, up to its upper edge.
type Buried struct {
	At      string   `json:"at"`
	Depth   *float64 `json:"depth_mm,omitempty"`                // below the ground as it is
	Below   *float64 `json:"below_new_surface_mm,omitempty"`    // negative: it would stick out
	Sigma   *float64 `json:"below_new_surface_sigma,omitempty"` // of Below
	Reached bool     `json:"within_the_layers,omitempty"`       // the layers that are entered reach down to it
	Unknown string   `json:"unknown,omitempty"`
}

// WhatIsInTheWay lists what is recorded where something with an outline is planned: what is there today, and lines and
// devices that are planned too. The second answer is how many m² of the outline lie outside the boundary.
func WhatIsInTheWay(ctx context.Context, b *building.Building, g *geometry.Geometry, id string, outline []geometry.Point3) ([]InTheWay, float64, error) {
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
	inside := func(p plane.P2) bool { return onRing(ring, p) }
	shared := func(other []geometry.Point3) float64 {
		if len(other) < 3 {
			return 0
		}
		return k.Intersection(whole, k.Sound(plane.PlanRing(other))).Area() / 1e6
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
	thickness := geometry.Taken(b, id, "thickness")
	buried := func(ground *geometry.Ground) Buried {
		x := Buried{At: ground.Point, Depth: ground.Depth}
		p := ground.Planned
		switch {
		case p != nil && p.Area == id && p.Depth != nil:
			x.Below, x.Sigma = new(math.Round(*p.Depth)), p.DepthSigma
			x.Reached = thickness != nil && thickness.Value != nil && *x.Below <= *thickness.Value
		case ground.Depth == nil:
			x.Unknown = "nobody has measured how deep it lies here"
		case p == nil || p.Area != id:
			// a planned building or a surface without a wanted fall: its height is not known
		case p.Terrain == nil:
			x.Unknown = "the height of the new surface is not known"
		default:
			x.Unknown = "the depth below the new surface needs the height of the ground at this point, and nobody has measured that"
		}
		return x
	}
	points := func(ground []*geometry.Ground, line []geometry.Point3) (all []Buried) {
		for i, x := range ground {
			if x != nil && i < len(line) && inside(line[i].Plan()) {
				all = append(all, buried(x))
			}
		}
		return all
	}

	s := g.Site
	for _, x := range s.Areas {
		if !there(x.SiteItem) || x.Area.Value == nil {
			continue
		}
		today := k.Union(g.BelowPlan(k, x), pieces(k, x.Facets))
		if in := k.Intersection(whole, today).Area() / 1e6; in >= leastPiece {
			add("surface", x.SiteItem, InTheWay{Area: new(plane.Round(in, 2)), Whole: today.Area()/1e6-in < leastPiece})
		}
	}
	for _, x := range s.Objects {
		if !there(x.SiteItem) || geometry.Overhead(x.Type) || x.Type == geometry.VehicleType {
			continue
		}
		if in := shared(x.Ring); in >= leastPiece {
			add("object", x.SiteItem, InTheWay{Area: new(plane.Round(in, 2))})
		} else if len(x.Ring) == 0 && inside(x.Position.Plan()) {
			add("object", x.SiteItem, InTheWay{})
		}
	}
	for _, x := range s.Banks {
		if there(x.SiteItem) {
			if length := along(x.Top); length != nil {
				add("bank", x.SiteItem, InTheWay{Length: length})
			}
		}
	}
	for _, x := range s.Barriers {
		if there(x.SiteItem) {
			if length := along(x.Line); length != nil {
				add("wall", x.SiteItem, InTheWay{Length: length})
			}
		}
	}
	for _, x := range s.Trenches {
		if there(x.SiteItem) {
			if length := along(x.Line); length != nil {
				depths := slices.DeleteFunc(points(x.Ground, x.Line), func(p Buried) bool { return p.Depth == nil }) // its lines say what is unknown
				add("trench", x.SiteItem, InTheWay{Length: length, Points: depths})
			}
		}
	}
	for _, y := range g.Systems {
		for _, x := range y.Nodes {
			if x.Ground != nil && x.State != building.Removed && inside(x.Position.Plan()) {
				device := InTheWay{Kind: "device", ID: x.ID, Name: nameOf(x.Named), Type: x.Type, State: x.State.Or()}
				if at := buried(x.Ground); at.Depth != nil || at.Below != nil {
					device.Points = []Buried{at}
				}
				found = append(found, device)
			}
		}
		for _, x := range y.Segments {
			if x.State == building.Removed || !slices.ContainsFunc(x.Ground, func(p *geometry.Ground) bool { return p != nil }) ||
				x.Type == geometry.GutterType || x.Type == geometry.RainPipeType {
				continue
			}
			if length := along(x.Polyline); length != nil {
				found = append(found, InTheWay{Kind: "line", ID: x.ID, Name: nameOf(x.Named), Type: x.Type, State: x.State.Or(), Length: length, Points: points(x.Ground, x.Polyline)})
			}
		}
	}
	beyond := 0.0
	if s.Boundary != nil {
		if beyond = k.Difference(whole, k.Sound(plane.PlanRing(s.Boundary.Ring))).Area() / 1e6; beyond < leastPiece {
			beyond = 0
		}
	}
	return found, plane.Round(beyond, 2), k.Err()
}

func pieces(k *plane.Kit, facets [][]geometry.Point3) plane.Shape {
	var all []plane.Shape
	for _, f := range facets {
		all = append(all, k.Sound(plane.PlanRing(f)))
	}
	return k.Union(all...)
}

func nameOf(n building.Named) string { return *cmp.Or(n.Name, new(string)) }
