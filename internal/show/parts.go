package show

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

var everything = math.Inf(1)

const (
	onGround = 25.0   // mm that an area lies above the ground, or both would flicker
	garden   = 8000.0 // how far around the house the picture reaches at least for what is planned outside
)

// inner is for what the walls hide in a picture of the house. One remark speaks of all of it; what is planned is named.
func (s *scene) inner(id string, n building.Named, state building.State) {
	if state == building.Planned {
		s.missing(id, n, state, "it is inside the house; the picture of its storey has it")
	} else if s.wanted(state) {
		s.left[id] = true
	}
}

func (s *scene) house() {
	outside := map[string]bool{"": true}
	lost := 0
	for _, r := range s.g.Rooms {
		if s.floating.Of(r.ID) != "" {
			lost++
			s.left[r.ID] = true
			continue
		}
		if d := s.g.Types[r.Type]; d.Outdoor != nil && *d.Outdoor {
			outside[r.ID] = true
			s.floor(r)
		} else if len(r.Polygon) == 0 {
			s.missing(r.ID, r.Named, r.State, "its corners have no place yet")
		} else {
			s.inner(r.ID, r.Named, r.State)
		}
	}
	if lost > 0 {
		s.remark("%d rooms are not in the picture, because nobody knows how high their storey lies.", lost)
	}
	for _, w := range s.g.Walls {
		if s.floating.Storey(w.Storey) {
			s.missing(w.ID, w.Named, w.State, "nobody knows how high its storey lies")
			continue
		}
		s.wall(w, everything)
	}
	for _, x := range s.g.Slabs {
		if !s.floating.Storey(x.Storey) && len(x.Solids) > 0 && s.thing(floors, x.ID, building.Named{}, x.State, x.Determined, x.Provenance) {
			s.put("concrete", x.State.Or(), x.Determined, false, true, bodies(x.Solids, everything)...)
		}
	}
	for _, o := range s.g.Openings {
		if s.floating.Storey(o.Storey) {
			s.missing(o.ID, o.Named, o.State, "nobody knows how high its storey lies")
			continue
		}
		s.opening(o, everything)
	}
	for _, r := range s.g.Roofs {
		s.roof(r)
	}
	for _, f := range s.g.Solar {
		if len(f.Panels) == 0 {
			s.missing(f.ID, f.Named, f.State, "none of its panels has a place")
		} else if s.thing(others, f.ID, f.Named, f.State, f.Determined, f.Provenance) {
			for _, p := range f.Panels {
				s.panel(p.Solid, f.Determined)
			}
		}
	}
	for _, e := range s.g.Elements {
		room := ""
		if e.Room != nil {
			room = *e.Room
		}
		switch {
		case !outside[room] && e.On == nil:
			s.inner(e.ID, e.Named, e.State)
		case s.floating.Of(e.ID) != "":
			s.missing(e.ID, e.Named, e.State, "nobody knows how high its storey lies")
		default:
			s.element(e)
		}
	}
	for _, x := range s.g.Stairs {
		s.inner(x.ID, x.Named, x.State)
	}
	unlit := false
	for _, y := range s.g.Systems {
		for _, n := range y.Nodes {
			switch {
			case n.Ground == nil && !outside[n.Room]:
				s.inner(n.ID, n.Named, n.State)
			case s.floating.Of(n.ID) != "":
				s.missing(n.ID, n.Named, n.State, "nobody knows how high its storey lies")
			default:
				s.device(n, y)
			}
		}
		for _, x := range y.Segments {
			if rainwater(x) {
				if s.thing(lines, x.ID, x.Named, x.State, x.Determined, x.Provenance) {
					s.put(ofMaterial(s.g, x.Props["core.material"], usualMetal), x.State.Or(), x.Determined, false, true, tube(ring(x.Polyline), 100)...)
				}
				continue
			}
			if x.State != building.Planned {
				unlit = true
				s.left[x.ID] = true
				continue
			}
			s.line(x, y, ring(x.Polyline), 55)
		}
	}
	s.remark("The rooms and what is in them are not seen from outside. Pictures of the storeys have them.")
	if unlit {
		s.remark("Recorded pipes and cables are left out here. A picture of a storey or a room has them.")
	}
	s.site()
	for _, a := range s.g.Around {
		if len(a.Solids) == 0 {
			s.missing(a.ID, a.Named, a.State, "a place it needs has not been measured")
		} else if s.thing(others, a.ID, a.Named, a.State, true, observation.Assumed) { // entered roughly, only for its shadow
			p := look("next_door", a.State.Or(), true, false)
			p.Clear = max(p.Clear, seeAround)
			s.into(p, "around "+string(a.State.Or()), false, bodies(a.Solids, everything)...)
		}
	}
}

// panel is dark glass in a frame, solid also when it is planned.
func (s *scene) panel(x geometry.Solid, known bool) {
	const frame, clear = 32.0, 3.0 // mm; the glass lies a little higher, so that both do not flicker
	s.put("solar_frame", building.Existing, known, false, true, bodies([]geometry.Solid{x}, everything)...)
	if len(x.Top) != 4 || len(x.Bottom) != 4 {
		return
	}
	a, b, d := plane.P3(x.Top[0]), plane.P3(x.Top[1]), plane.P3(x.Top[3])
	wide, high := min(frame/max(distance(a, b), 1), 0.2), min(frame/max(distance(a, d), 1), 0.2)
	thick := max(distance(a, plane.P3(x.Bottom[0])), 1)
	at := func(u, v float64) (p plane.P3) {
		for k := range p {
			p[k] = a[k] + (b[k]-a[k])*u + (d[k]-a[k])*v + (a[k]-x.Bottom[0][k])/thick*clear
		}
		return p
	}
	s.put("solar", building.Existing, true, false, true, []plane.P3{at(wide, high), at(1-wide, high), at(1-wide, 1-high), at(wide, 1-high)})
}

func (s *scene) wall(w *geometry.Wall, end float64) {
	if len(w.Solids) == 0 {
		s.missing(w.ID, w.Named, w.State, "its corners have no place yet")
		return
	}
	if !s.thing(walls, w.ID, w.Named, w.State, w.Determined, w.Provenance) {
		return
	}
	token := "wall"
	switch look := s.g.Types[w.Type].Appearance; {
	case look == "glass" || strings.Contains(w.Type, "glass") || strings.Contains(w.Type, "curtain"):
		token = "glass"
	case look == "bars" || strings.Contains(w.Type, "railing"):
		token = "metal"
	case w.External:
		token = "facade"
	}
	s.put(token, w.State.Or(), w.Determined, false, true, bodies(w.Solids, end)...)
}

// opening is a window or door as a pane in the middle of the wall, with a frame.
func (s *scene) opening(o *geometry.Opening, end float64) {
	if !s.thing(openings, o.ID, o.Named, o.State, o.Determined, o.Provenance) {
		return
	}
	var pane [4]plane.P3
	for i := range pane {
		a, b := plane.P3(o.QuadInside[i]), plane.P3(o.QuadOutside[i])
		pane[i] = plane.P3{a[0]*0.4 + b[0]*0.6, a[1]*0.4 + b[1]*0.6, min(a[2], end)}
	}
	bottom, top := pane[0][2], pane[3][2]
	s.shutter(o.ID, o.Named, o.State, o.Shutter, end)
	s.current = o.ID
	sill := []plane.P3{plane.P3(o.QuadInside[0]), plane.P3(o.QuadInside[1]), plane.P3(o.QuadOutside[1]), plane.P3(o.QuadOutside[0])}
	for i := range sill {
		sill[i][2] = pane[0][2] + 2
	}
	s.put("threshold", o.State.Or(), true, false, true, sill)
	if top-bottom < 20 || plane.Dist(pane[0].Plan(), pane[1].Plan()) < 60 {
		return
	}
	door, window := strings.Contains(o.Type, "door"), strings.Contains(o.Type, "window")
	if !door && !window && s.g.Types[o.Type].Appearance != "glass" {
		return // a passage is only a hole
	}
	between := func(low, high, left, right float64) []plane.P3 {
		at := func(k, z float64) plane.P3 {
			p := pane[0].Plan().Add(k, pane[1].Plan().Sub(pane[0].Plan()))
			return p.At(z)
		}
		return []plane.P3{at(left, low), at(right, low), at(right, high), at(left, high)}
	}
	if door {
		if o.Glass != nil {
			s.glazed = append(s.glazed, o.ID)
		}
		s.put("leaf", o.State.Or(), o.Determined, false, true, pane[:])
		return
	}
	rim := 60 / plane.Dist(pane[0].Plan(), pane[1].Plan())
	if rim > 0.2 || top-bottom < 300 {
		s.glass(o.State.Or(), o.Determined, pane[:])
		return
	}
	s.put("frame", o.State.Or(), o.Determined, false, true, between(bottom, bottom+60, 0, 1), between(top-60, top, 0, 1),
		between(bottom+60, top-60, 0, rim), between(bottom+60, top-60, 1-rim, 1))
	s.glass(o.State.Or(), o.Determined, between(bottom+60, top-60, rim, 1-rim))
}

// glass hides the rooms in a picture of the house, where they are left out.
func (s *scene) glass(state building.State, known bool, faces ...[]plane.P3) {
	if s.what.Of != "house" || state == building.Planned {
		s.put("glass", state, known, false, true, faces...)
		return
	}
	p := look("glass", state, known, false)
	p.Clear = 0
	name := "panes"
	if p.Dashed {
		name += " dashed"
	}
	s.into(p, name+" "+string(state), true, faces...)
}

func (s *scene) floor(r *geometry.Room) {
	if r.Floor == nil || len(r.Floor.Facets) == 0 {
		if len(r.Polygon) == 0 {
			s.missing(r.ID, r.Named, r.State, "its corners have no place yet")
		} else {
			s.missing(r.ID, r.Named, r.State, "it has no floor here")
		}
		return
	}
	if !s.thing(rooms, r.ID, r.Named, r.State, r.Determined, r.Provenance) {
		return
	}
	p := look(ofFinish(s.g, r.Floor), r.State.Or(), r.Determined, false)
	p.Smooth = true
	var faces [][]plane.P3
	for _, f := range r.Floor.Facets {
		faces = append(faces, ring(f))
	}
	s.into(p, "", true, faces...)
}

func (s *scene) roof(r *geometry.Roof) {
	if len(r.Planes) == 0 {
		s.missing(r.ID, r.Named, r.State, "a place it needs has not been measured")
		return
	}
	if !s.thing(others, r.ID, r.Named, r.State, r.Determined, r.Provenance) {
		return
	}
	flat := !slices.ContainsFunc(r.Planes, func(p geometry.RoofPlane) bool { return p.Pitch >= 8 })
	usual := usualRoof
	if flat {
		usual = usualMetal
	}
	for _, p := range r.Planes {
		token := usual
		if p.Material != nil {
			token = ofMaterial(s.g, *p.Material, usual)
		}
		token = ofRoof(r.CoveringColor, token)
		// the underside, the covering, and the sides one after the other
		if faces := bodies([]geometry.Solid{{Bottom: p.Underside, Top: p.Ring}}, everything); len(faces) == len(p.Ring)+2 {
			fronts, below := roofEdges(r, &p, flat, token)
			for k, token := range slices.Concat([]string{below, token}, fronts) {
				s.put(token, r.State.Or(), r.Determined, false, true, faces[k])
			}
		} else {
			s.put(token, r.State.Or(), r.Determined, false, true, ring(p.Ring))
		}
	}
	if slices.ContainsFunc(r.Planes, func(p geometry.RoofPlane) bool {
		return slices.ContainsFunc(p.Eaves, func(x geometry.Eaves) bool { return x.Assumed })
	}) {
		s.guessed(others, r.ID, r.Named, "how its eaves are cut is only assumed")
	}
	s.put("facade", r.State.Or(), r.Determined, false, true, bodies(r.Cheeks, everything)...)
	s.roofs = s.roofs || s.g.Types[r.Type].Appearance != "glass"
}

// roofEdges are the tokens in front of every edge of a side of a roof, and below the side. Where nobody has said how they are
// clad they are like the covering, and so are the edges between two sides.
func roofEdges(r *geometry.Roof, p *geometry.RoofPlane, flat bool, covering string) (fronts []string, below string) {
	shared := func(a, b geometry.Point3) bool {
		return slices.ContainsFunc(r.Planes, func(o geometry.RoofPlane) bool {
			return o.ID != p.ID && slices.Contains(o.Ring, a) && slices.Contains(o.Ring, b)
		})
	}
	below = covering
	longest := 0.0
	for k, a := range p.Ring {
		b := p.Ring[(k+1)%len(p.Ring)]
		said := r.Trim
		if own := slices.IndexFunc(p.Trims, func(t geometry.SideTrim) bool { return t.Side == k }); own >= 0 {
			said = &p.Trims[own].Trim
		}
		if said == nil || shared(a, b) {
			fronts = append(fronts, covering)
			continue
		}
		front, under := ofTrim(*said, flat)
		fronts = append(fronts, front)
		long := plane.Dist(a.Plan(), b.Plan())
		if slices.ContainsFunc(p.Eaves, func(e geometry.Eaves) bool { return e.Side == k }) {
			long *= 10 // the underside looks like that of its eaves
		}
		if long > longest {
			longest, below = long, under
		}
	}
	return fronts, below
}

// isHollow is for the empty space above a ceiling or in a shaft.
func (s *scene) isHollow(e *geometry.Element) bool {
	if !strings.Contains(e.Type, "void") {
		return false
	}
	if s.wanted(e.State) && !s.left[e.ID] {
		s.hollow++
		s.left[e.ID] = true
	}
	return true
}

// shutter is drawn open: only its box, if that is known.
func (s *scene) shutter(id string, n building.Named, of building.State, x *geometry.Shutter, end float64) {
	if x == nil || !s.wanted(x.State) {
		return
	}
	if x.State == building.Planned && of != building.Planned {
		s.list(&s.seen.Planned, Thing{ID: id, Name: s.name(n), Why: s.t("only its shutter is planned")})
	}
	var box [][]plane.P3
	if x.BoxSolid != nil {
		box = bodies([]geometry.Solid{*x.BoxSolid}, end)
	}
	if len(box) == 0 {
		s.unshut = append(s.unshut, id)
		return
	}
	s.boxes = true
	s.put("shutter", x.State.Or(), true, false, true, box...)
	if slices.Contains(x.Assumed, "box_place") || slices.Contains(x.Assumed, "box_width") {
		s.guessed(openings, id, n, "where the box of its shutter sits or how wide it is, is only assumed")
	}
}

func (s *scene) stair(x *geometry.Stair) {
	if len(x.Solids) == 0 {
		s.missing(x.ID, x.Named, x.State, "a place it needs has not been measured")
	} else if s.thing(others, x.ID, x.Named, x.State, x.Determined, x.Provenance) {
		s.put("stair", x.State.Or(), x.Determined, false, true, bodies(x.Solids, everything)...)
	}
}

func (s *scene) furniture(e *geometry.Element) bool { return s.g.Group(e) == "furniture" }

// ofElement is thing for an element. Its size can be assumed although its place is measured. A piece of furniture whose wall
// has no place yet stands where the plan puts it, as in the 3D view.
func (s *scene) ofElement(e *geometry.Element) bool {
	sources := []geometry.Provenance{e.Provenance, e.SizeProvenance}
	if len(e.Assumed) > 0 {
		sources = append(sources, observation.Assumed)
	}
	return s.thing(others, e.ID, e.Named, e.State, e.Determined || s.furniture(e), sources...)
}

func (s *scene) element(e *geometry.Element) {
	furniture := s.furniture(e)
	if s.isHollow(e) || !s.ofElement(e) {
		return
	}
	s.shutter(e.ID, e.Named, e.State, e.Shutter, everything)
	s.current = e.ID
	if shape := s.g.Objects[e.Object]; shape != nil {
		s.object(shape, e.Position, e.Direction, e.State.Or(), e.Determined, furniture, true)
		return
	}
	faces := bodies(e.Solids, everything)
	if len(e.Solids) == 0 {
		faces = box(plane.P3(e.Position), plane.P2(e.Direction), e.Size)
	}
	token := ofElement(s.g, e)
	if e.On != nil && token == "glass" {
		for i := range faces { // the roof has no hole here, so the window lies on it
			for k := range faces[i] {
				faces[i][k][2] += 25
			}
		}
		s.glass(e.State.Or(), e.Determined, faces...)
		return
	}
	s.put(token, e.State.Or(), e.Determined, furniture, true, faces...)
}

// object draws what was made from a template, in its own colours.
func (s *scene) object(shape *geometry.ObjectShape, at geometry.Point3, direction geometry.Point2, state building.State, known, furniture, frame bool) {
	u := plane.Unit(plane.P2{}, plane.P2(direction))
	v := plane.Left(u)
	place := func(points []geometry.Point3) []geometry.Point3 {
		result := make([]geometry.Point3, len(points))
		for i, p := range points {
			q := plane.P2{at[0], at[1]}.Add(p[0], u).Add(p[1], v)
			result[i] = geometry.Point3{q[0], q[1], at[2] + p[2]}
		}
		return result
	}
	for _, part := range shape.Parts {
		if s.full() {
			return
		}
		for _, x := range part.Solids {
			s.put(part.Color, state, known, furniture, frame, bodies([]geometry.Solid{{Bottom: place(x.Bottom), Top: place(x.Top)}}, everything)...)
		}
	}
}

func (s *scene) device(n *geometry.Node, y *geometry.System) {
	if n.Surface != nil {
		s.missing(n.ID, n.Named, n.State, "it is an area in the floor or the ceiling, and the picture has no areas of devices")
		return
	}
	if n.Hidden && n.State != building.Planned {
		if n.State != building.Removed {
			s.hidden++
			s.left[n.ID] = true
		}
		return
	}
	if !s.thing(devices, n.ID, n.Named, n.State, n.Determined, n.Provenance) {
		return
	}
	_, kind, _ := strings.Cut(n.Type, ":")
	token := ofDevice(kind)
	if token == "device" && n.State == building.Planned {
		token = s.ofSystem(y)
	}
	at := plane.P3(n.Position)
	at[2] -= n.Size[2] / 2
	if n.Mount != "" && n.Mount != "wall" {
		u := plane.Unit(plane.P2{}, plane.P2(n.Direction))
		at = at.Plan().Add(-n.Size[1]/2, plane.Left(u)).At(at[2])
	}
	s.put(token, n.State.Or(), n.Determined, false, s.what.Of != "house" || n.Ground == nil || n.State == building.Planned, box(at, plane.P2(n.Direction), n.Size)...)
}

func (s *scene) ofSystem(y *geometry.System) string {
	if c := s.g.Types[y.Type].Color; c != nil {
		return *c
	}
	return "system"
}

// line draws a pipe or cable in the colour of its system. It shines through walls and floors, or nobody would see it.
func (s *scene) line(x *geometry.Segment, y *geometry.System, line []plane.P3, least float64) {
	if len(line) < 2 || !s.thing(lines, x.ID, x.Named, x.State, x.Determined, x.Provenance) {
		return
	}
	thick := least
	if sizes, ok := x.Size.([]any); ok && len(sizes) > 0 {
		if v, ok := sizes[0].(float64); ok {
			thick = max(thick, v)
		}
	}
	color := s.ofSystem(y)
	p := look(color, building.Existing, x.Determined, false)
	p.Shines, p.Smooth = true, true
	if x.State == building.Planned { // told by its dashes: see-through as well it would be lost
		p.Dashed = false
		for _, piece := range dashes(line, 260) {
			s.into(p, "", true, tube(piece, thick)...)
		}
		return
	}
	s.into(p, "", true, tube(line, thick)...)
}

// dashes cuts a line into pieces with gaps.
func dashes(line []plane.P3, long float64) (pieces [][]plane.P3) {
	total := 0.0
	for i := 0; i+1 < len(line); i++ {
		total += distance(line[i], line[i+1])
	}
	long = max(long, total/200)
	done := 0.0
	for i := 0; i+1 < len(line); i++ {
		a, b := line[i], line[i+1]
		length := distance(a, b)
		for at := 0.0; at < length; {
			k := math.Floor((done+at)/long + 1e-9)
			end := min(length, (k+1)*long-done)
			if end <= at {
				break
			}
			if int(k)%2 == 0 {
				pieces = append(pieces, []plane.P3{between(a, b, at/length), between(a, b, end/length)})
			}
			at = end
		}
		done += length
	}
	return pieces
}

func distance(a, b plane.P3) float64 {
	return math.Hypot(plane.Dist(a.Plan(), b.Plan()), a[2]-b[2])
}

func between(a, b plane.P3, k float64) plane.P3 {
	return plane.P3{a[0] + (b[0]-a[0])*k, a[1] + (b[1]-a[1])*k, a[2] + (b[2]-a[2])*k}
}

// site is the plot. It is the ground the house stands on and does not make the picture wider, except for what is planned.
func (s *scene) site() {
	site := s.g.Site
	if site == nil {
		return
	}
	low, high := s.corners[0], s.corners[1]
	middle := plane.P2{(low[0] + high[0]) / 2, (low[1] + high[1]) / 2}
	near := func(p geometry.Point3) bool {
		return p[0] > low[0]-garden && p[0] < high[0]+garden && p[1] > low[1]-garden && p[1] < high[1]+garden
	}
	cut := false
	token := func(kind string) string {
		if c := s.g.Types[kind].Color; c != nil {
			return *c
		}
		return usualObject
	}
	flat := func(facets [][]geometry.Point3, up float64) (faces [][]plane.P3) {
		for _, f := range facets {
			faces = append(faces, lifted(f, up))
		}
		return faces
	}
	s.current = ""
	if ground := look("terrain", building.Existing, true, false); len(site.Terrain.Facets) > 0 {
		ground.Smooth = true
		s.into(ground, "", false, flat(site.Terrain.Facets, -onGround)...)
	}
	if !site.Terrain.Determined && len(site.Terrain.Facets) > 0 {
		s.remark("The ground is drawn level, because nobody has measured its heights.")
	}
	lay := func(x *geometry.SiteItem, facets [][]geometry.Point3, up float64, covered bool) {
		if len(facets) == 0 {
			why := "a place it needs has not been measured"
			if covered {
				why = "something else lies on top of all of it, the house or what is planned there"
			}
			s.missing(x.ID, x.Named, x.State, why)
			return
		}
		if !s.thing(others, x.ID, x.Named, x.State, x.Determined, x.Provenance) {
			return
		}
		p := look(token(x.Type), x.State.Or(), x.Determined, false)
		p.Smooth = true // no lines between the triangles it was cut into
		s.into(p, "", false, flat(facets, up)...)
	}
	for _, x := range site.Banks {
		lay(&x.SiteItem, x.Facets, 0, false)
	}
	today := s.g.Today(plane.NewKit(context.Background()))
	for _, x := range site.Areas {
		facets := x.Facets
		if s.what.Without || x.State == building.Planned {
			facets = today.Facets(x)
		}
		if today.Err() != nil {
			s.missing(x.ID, x.Named, x.State, "its area could not be computed")
			continue
		}
		lay(&x.SiteItem, facets, onGround, len(x.Ring) > 2)
		if x.State == building.Planned && s.what.From == above && s.wanted(x.State) { // the plan of the plot is what somebody wants to see
			for _, p := range x.Ring {
				if near(p) {
					s.frame(plane.P3(p))
				}
			}
		}
		if s.wanted(x.State) {
			s.put(token(x.Type), x.State.Or(), x.Determined, false, x.State == building.Planned && len(x.Ring) > 0 && near(x.Ring[0]), bodies(x.Solids, everything)...)
		}
	}
	// what stands before the house must not hide it
	front := func(p geometry.Point3, high float64) bool {
		return s.what.From != above && high > 1000 && plane.P2{p[0], p[1]}.Sub(middle).Dot(s.toEye) > math.Hypot(s.corners[1][0]-s.corners[0][0], s.corners[1][1]-s.corners[0][1])/4
	}
	stand := func(x *geometry.SiteItem, color string, see, frame bool, faces [][]plane.P3) {
		p := look(color, x.State.Or(), x.Determined, false)
		name := color + " " + string(x.State.Or())
		if p.Dashed {
			name += " dashed"
		}
		if see {
			p.Clear, name, cut = max(p.Clear, seeInFront), name+" in front", true
		}
		s.into(p, name, frame, faces...)
	}
	for _, x := range site.Barriers {
		if len(x.Solids) == 0 {
			s.missing(x.ID, x.Named, x.State, "its height or a place it needs has not been measured")
			continue
		}
		if !s.thing(others, x.ID, x.Named, x.State, x.Determined, x.Provenance) {
			continue
		}
		height := 0.0
		if x.Height.Value != nil {
			height = *x.Height.Value
		}
		for _, solid := range x.Solids {
			if len(solid.Bottom) > 0 {
				stand(&x.SiteItem, token(x.Type), front(solid.Bottom[0], height), false, bodies([]geometry.Solid{solid}, everything))
			}
		}
	}
	for _, x := range site.Objects {
		shape := s.g.Objects[x.Object]
		if x.Type != geometry.TreeType && len(x.Solids) == 0 && (shape == nil || x.Direction == nil) {
			s.missing(x.ID, x.Named, x.State, "a size or a place it needs has not been measured")
			continue
		}
		if !s.thing(others, x.ID, x.Named, x.State, x.Determined, x.Provenance) {
			continue
		}
		see := front(x.Position, x.Size[2])
		frame := x.State == building.Planned && near(x.Position)
		if shape != nil && x.Direction != nil {
			s.object(shape, x.Position, *x.Direction, x.State.Or(), x.Determined, false, frame)
			continue
		}
		if x.Type == geometry.TreeType {
			trunk, crown := tree(x)
			stand(&x.SiteItem, "dark_wood", see, frame, trunk)
			p := look(token(x.Type), x.State.Or(), x.Determined, false)
			p.Smooth = true
			if see {
				p.Clear, cut = max(p.Clear, seeInFront), true
			}
			s.into(p, "", frame, crown...)
			continue
		}
		stand(&x.SiteItem, ofMaterial(s.g, x.Props["core.material"], token(x.Type)), see, frame, bodies(x.Solids, everything))
	}
	if cut {
		s.remark("Trees, hedges and fences between you and the house are see-through.")
	}
	trenches := 0
	for _, x := range site.Trenches {
		if s.wanted(x.State) {
			trenches++
			s.left[x.ID] = true
		}
	}
	if trenches > 0 {
		s.remark("Trenches are not drawn (%d).", trenches)
	}
	for _, x := range site.Unplaced {
		s.missing(x.ID, x.Named, x.State, "a place it needs has not been measured")
	}
}

// tree is a trunk with a round crown.
func tree(x *geometry.SiteObject) (trunk, crown [][]plane.P3) {
	at := plane.P3(x.Position)
	trunk = box(plane.P3{at[0], at[1] - x.Size[1]/2, at[2]}, plane.P2{1, 0}, [3]float64{x.Size[1], x.Size[1], x.Size[2] / 2})
	middle, half := geometry.Crown(x.Position, x.Size)
	const rows, columns = 7, 14
	spot := func(i, k int) plane.P3 {
		sv, cv := math.Sincos(float64(i) / rows * math.Pi)
		sh, ch := math.Sincos(float64(k) / columns * 2 * math.Pi)
		return plane.P3{middle[0] + sv*ch*half[0], middle[1] + sv*sh*half[1], middle[2] + cv*half[2]}
	}
	for i := range rows {
		for k := range columns {
			face := []plane.P3{spot(i, k), spot(i+1, k), spot(i+1, k+1), spot(i, k+1)}
			if i == 0 {
				face = face[:3]
			} else if i == rows-1 {
				face = []plane.P3{face[0], face[1], face[3]}
			}
			crown = append(crown, face)
		}
	}
	return trunk, crown
}

// above counts what a picture from above leaves out because it would hide the rooms. What is planned is named.
func (s *scene) above(e *geometry.Element) int {
	switch {
	case !s.wanted(e.State):
		return 0
	case e.State == building.Planned:
		s.missing(e.ID, e.Named, e.State, "it hangs under the ceiling or lies above it, where it would hide the rooms")
		return 0
	}
	s.left[e.ID] = true
	return 1
}

// level is a storey from above, with its walls cut off so that they do not hide the rooms.
func (s *scene) level() {
	id := s.storey.ID
	base := everything
	if v := s.storey.Elevation.Value; v != nil {
		base = *v
	}
	for _, r := range s.g.Rooms {
		if r.Storey != id {
			continue
		}
		s.floor(r)
		if r.Floor != nil {
			for _, f := range r.Floor.Facets {
				for _, p := range f {
					if s.storey.Elevation.Value == nil {
						base = min(base, p[2])
					}
				}
			}
		}
	}
	if math.IsInf(base, 0) {
		base = 0
	}
	end := base + cutAt
	for _, w := range s.g.Walls {
		if w.Storey == id {
			s.wall(w, end)
		}
	}
	for _, o := range s.g.Openings {
		if o.Storey == id || slices.Contains(o.Storeys, id) {
			s.opening(o, end)
		}
	}
	for _, x := range s.g.Stairs {
		if x.From == id {
			s.stair(x)
		}
	}
	hung, beyond, garden := 0, 0, false
	for _, e := range s.g.Elements {
		switch {
		case e.Storey != id && !slices.Contains(e.Storeys, id) || e.On != nil:
		case s.lowest(e) > base+overhead || s.sloping(e, base+overhead):
			hung += s.above(e)
		case s.furniture(e) || e.Object != "":
			s.element(e)
		default: // a chimney goes on above
			if !s.isHollow(e) && s.ofElement(e) {
				faces := bodies(e.Solids, max(end, base+overhead))
				if len(e.Solids) == 0 {
					faces = box(plane.P3(e.Position), plane.P2(e.Direction), e.Size)
				}
				s.put(ofElement(s.g, e), e.State.Or(), e.Determined, false, true, faces...)
			}
		}
	}
	top := base + 2600
	for _, x := range s.g.Storeys {
		if v := x.Elevation.Value; v != nil && *v > base+500 {
			top = min(top, *v)
		}
	}
	for _, y := range s.g.Systems {
		for _, n := range y.Nodes {
			if n.Storey != id {
				continue
			}
			if n.Ground != nil {
				garden = true
				s.left[n.ID] = true
				continue
			}
			s.device(n, y)
		}
		for _, x := range y.Segments {
			if slices.Contains(x.Storeys, id) && !rainwater(x) {
				pieces := within(x, base-400, top, nil)
				for _, piece := range pieces {
					s.line(x, y, piece, 40)
				}
				switch {
				case len(pieces) > 0 || !s.wanted(x.State):
				case x.State == building.Planned:
					s.missing(x.ID, x.Named, x.State, "it runs only above the ceiling, below the floor or in the garden")
				default:
					beyond++
					s.left[x.ID] = true
				}
			}
		}
	}
	s.remark("The walls are cut off %d cm above the floor, so that they do not hide the rooms. The roof and the storeys above are left out.", int(cutAt/10))
	if hung > 0 {
		s.remark("What hangs under the ceiling or lies above it, such as beams, is left out (%d).", hung)
	}
	if beyond > 0 {
		s.remark("Pipes and cables that run only above the ceiling, below the floor or in the garden are left out (%d).", beyond)
	}
	if garden {
		s.remark("Devices in the garden are in the picture of the house.")
	}
}

// sloping tells a rafter, which begins low and would lie over the rooms, from a column.
func (s *scene) sloping(e *geometry.Element, high float64) bool {
	return e.Pitch != nil && *e.Pitch > 5 && *e.Pitch < 85 || e.Axis != nil && plane.Dist(e.Axis[0].Plan(), e.Axis[1].Plan()) > 100 && max(e.Axis[0][2], e.Axis[1][2]) > high
}

func (s *scene) lowest(e *geometry.Element) float64 {
	low := everything
	for _, x := range e.Solids {
		for _, p := range x.Bottom {
			low = min(low, p[2])
		}
	}
	return min(low, e.Position[2])
}

// within are the parts of a line between two heights, and near a room if there is one.
func within(x *geometry.Segment, low, high float64, room plane.Ring) (pieces [][]plane.P3) {
	line := ring(x.Polyline)
	last := -1
	for i := 0; i+1 < len(line); i++ {
		a, b := line[i], line[i+1]
		if x.Ground != nil && i+1 < len(x.Ground) && (x.Ground[i] != nil || x.Ground[i+1] != nil) {
			continue // in the garden
		}
		from, to := 0.0, 1.0
		if d := b[2] - a[2]; d != 0 {
			from, to = max(from, min((low-a[2])/d, (high-a[2])/d)), min(to, max((low-a[2])/d, (high-a[2])/d))
		} else if a[2] < low || a[2] > high {
			continue
		}
		if to-from < 1e-6 {
			continue
		}
		p, q := between(a, b, from), between(a, b, to)
		if len(room) > 0 {
			pieces = append(pieces, near(p, q, room)...)
			continue
		}
		if last == i-1 && last >= 0 && from == 0 {
			pieces[len(pieces)-1] = append(pieces[len(pieces)-1], q)
		} else {
			pieces = append(pieces, []plane.P3{p, q})
		}
		if last = i; to < 1 {
			last = -2
		}
	}
	return pieces
}

// steps says how many places near looks at.
func steps(a, b plane.P3) int { return min(int(distance(a, b)/50)+1, 2000) }

// near are the parts of a straight piece in a room and in the walls around it.
func near(a, b plane.P3, room plane.Ring) (pieces [][]plane.P3) {
	const wall = 350.0 // mm
	low, high := room.Bounds()
	for k := range 2 {
		if max(a[k], b[k]) < low[k]-wall || min(a[k], b[k]) > high[k]+wall {
			return nil
		}
	}
	belongs := func(p plane.P3) bool {
		if room.Contains(p.Plan()) {
			return true
		}
		_, away := room.Nearest(p.Plan())
		return away <= wall
	}
	n := steps(a, b)
	start := -1
	for i := 0; i <= n+1; i++ {
		if i <= n && belongs(between(a, b, float64(i)/float64(n))) {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			if i-1 > start {
				pieces = append(pieces, []plane.P3{between(a, b, float64(start)/float64(n)), between(a, b, float64(i-1)/float64(n))})
			}
			start = -1
		}
	}
	return pieces
}

// inside is a room without the walls that stand between it and the eye, as in the 3D view.
func (s *scene) inside() {
	r := s.room
	s.floor(r)
	if len(r.Polygon) < 3 {
		return
	}
	front, hung := map[string]bool{}, 0
	from := s.toEye
	if s.what.From == above {
		from = plane.P2{}
	}
	end := everything
	if s.what.From == above && r.Floor != nil {
		if lowest, _ := span(r.Floor.Facets); !math.IsInf(lowest, 0) {
			end = lowest + cutAt
		}
	}
	for _, w := range s.g.Walls {
		i := slices.IndexFunc(w.Faces, func(f geometry.WallFace) bool { return f.Room != nil && *f.Room == r.ID })
		if i < 0 {
			continue
		}
		line := w.Faces[i].Line
		if len(line) > 1 {
			a, b := plane.P2(line[0]), plane.P2(line[len(line)-1])
			u := plane.Unit(a, b)
			n := plane.P2{u[1], -u[0]}
			if r.Polygon.Contains(plane.Mid(a, b).Add(60, n)) {
				n = plane.P2{-n[0], -n[1]}
			}
			if n.Dot(from) > 0.16 {
				front[w.ID], s.left[w.ID] = true, true
				continue
			}
		}
		s.wall(w, end)
	}
	for _, o := range s.g.Openings {
		mine := slices.ContainsFunc(o.Rooms[:], func(x *string) bool { return x != nil && *x == r.ID })
		switch {
		case mine && front[o.Wall]:
			s.left[o.ID] = true
		case mine:
			s.opening(o, end)
		}
	}
	for _, x := range s.g.Stairs {
		if x.From == r.Storey && len(x.Footprint) > 2 && r.Polygon.Contains(centre(x.Footprint)) {
			s.stair(x)
		}
	}
	for _, e := range s.g.Elements {
		if e.Room == nil || *e.Room != r.ID {
			continue
		}
		if s.what.From == above && s.lowest(e) > end-cutAt+overhead {
			hung += s.above(e)
			continue
		}
		s.element(e)
	}
	low, high := -everything, everything
	if r.Floor != nil {
		low, _ = span(r.Floor.Facets)
		low -= 400
	}
	if r.Ceiling != nil && len(r.Ceiling.Facets) > 0 {
		_, high = span(r.Ceiling.Facets)
		high += 300
	}
	around := r.Polygon
	for _, y := range s.g.Systems {
		for _, n := range y.Nodes {
			if n.Room == r.ID && n.Ground == nil {
				s.device(n, y)
			}
		}
		for _, x := range y.Segments {
			if slices.Contains(x.Storeys, r.Storey) {
				for i := 0; i+1 < len(x.Polyline); i++ {
					s.work += steps(plane.P3(x.Polyline[i]), plane.P3(x.Polyline[i+1])) * len(around)
				}
				if s.full() {
					return
				}
				for _, piece := range within(x, low, high, around) {
					s.line(x, y, piece, 30)
				}
			}
		}
	}
	if hung > 0 {
		s.remark("What hangs under the ceiling or lies above it, such as beams, is left out (%d).", hung)
	}
	if len(front) > 0 {
		s.remark("The walls between you and the room are left out, with their windows and doors.")
	}
	s.remark("The ceiling is left out.")
}

func span(facets [][]geometry.Point3) (low, high float64) {
	low, high = everything, -everything
	for _, f := range facets {
		for _, p := range f {
			low, high = min(low, p[2]), max(high, p[2])
		}
	}
	return low, high
}

func centre(r plane.Ring) plane.P2 {
	low, high := r.Bounds()
	return plane.Mid(low, high)
}

// rainwater runs outside at the house and belongs to no storey.
func rainwater(x *geometry.Segment) bool {
	return x.Type == "plumb:gutter" || x.Type == "plumb:rain_pipe"
}
