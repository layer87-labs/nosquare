package building

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/observation"
)

// references collects every id that points nowhere or to the wrong kind of object.
type references struct {
	b        *Building
	stored   bool // see Limits
	named    int  // how often ids were suggested
	problems fault.List
}

func (r *references) fail(place, format string, args ...any) {
	r.problems = append(r.problems, fault.New(fault.Ref, place, format, args...))
}

// need checks a reference; an empty one is not there and therefore fine.
func (r *references) need(id, place string, categories ...string) bool {
	if id == "" {
		return true
	}
	e, exists := r.b.index[id]
	switch {
	case !exists:
		r.nowhere(id, place, categories)
	case !slices.Contains(categories, e.category):
		r.fail(place, "%s is a %s, expected %s", id, e.category, strings.Join(categories, " or "))
	default:
		return true
	}
	return false
}

// nowhere names what could have been meant. A file with very many wrong ids gets that for the first ones.
func (r *references) nowhere(id, place string, categories []string) {
	if r.named++; r.named <= 10 {
		if there := Nearest(id, r.b.IDs(categories...)); there != "" {
			r.fail(place, "%s does not exist; there are: %s", id, there)
			return
		}
	}
	r.fail(place, "%s does not exist", id)
}

func (r *references) points(ids []string, place string) bool {
	ok := true
	for _, id := range ids {
		ok = r.need(id, place, categoryPoint) && ok
	}
	return ok
}

// edge checks that both ends of a face are on the ring of its room or storey.
func (r *references) edge(f Face, place string) {
	host, category := f.Room, categoryRoom
	if host == "" {
		host, category = f.Outline, categoryStorey
	}
	ok := r.points(f.Edge, place)
	if !r.need(host, place, category) || !ok {
		return
	}
	var rings [][]string
	if f.Room != "" {
		rings = [][]string{r.b.Room(host).Boundary}
	} else {
		rings = r.b.Storey(host).Rings()
	}
	known := map[string]bool{}
	for _, ring := range rings {
		if containsAll(ring, f.Edge) {
			return
		}
		for _, p := range ring {
			known[p] = true
		}
	}
	missing := slices.DeleteFunc(slices.Clone(f.Edge), func(p string) bool { return known[p] })
	if len(missing) == 0 {
		missing = []string{strings.Join(f.Edge, " and ")}
	}
	for _, p := range missing {
		r.fail(place, "%s is not on the ring of %s, which has: %s", p, host, Nearest(p, slices.Concat(rings...)))
	}
}

func (r *references) placement(p *Placement, place string) {
	if p == nil {
		return
	}
	if p.Host.Point != "" { // what may be there is checked by the caller
		return
	}
	ends := p.Host.Edge
	if len(ends) == 0 || p.Host.Room != "" {
		if p.From == "eaves" || p.From == "ground" || p.From == "slope" {
			r.fail(place, "only at the edge of a roof heights count from the %s", p.From)
		}
	}
	if p.Host.Room != "" {
		r.edge(Face{Room: p.Host.Room, Edge: ends}, place)
	} else {
		if !r.need(p.Host.Element, place, categoryElement) {
			return
		}
		element := r.b.Element(p.Host.Element)
		if len(ends) > 0 {
			r.eaves(element, p, place)
			return
		}
		ends = element.Run
		if len(ends) == 0 || element.Room == "" {
			r.fail(place, "%s has no run in a room to mount something on", p.Host.Element)
		}
	}
	if !slices.Contains(ends, p.Anchor) {
		r.fail(place, "anchor %s is not an end of the host edge", p.Anchor)
	}
}

// onPlot checks a place on a point of the plot, and says whether there is such a point.
func (r *references) onPlot(p *Placement, place string) bool {
	if !r.need(p.Host.Point, place, categoryPoint) {
		return false
	}
	if !r.b.Outside(p.Host.Point) {
		r.fail(place, "%s is not a point of the plot", p.Host.Point)
		return false
	}
	return true
}

// onlyDevices refuses a point of the plot as the host of anything but a device.
func (r *references) onlyDevices(p *Placement, format, place string) {
	if p != nil && p.Host.Point != "" && r.onPlot(p, place) && !r.stored {
		r.fail(place, format, p.Host.Point)
	}
}

const (
	elementOutside = "only a device of a system is placed on a point of the plot. An element outside belongs to the plot itself (edit_model: in: plot, in the files: model/plot.yaml) and has at: %s instead of a placement, and towards, the point its front looks to, if that matters"
	pointOutside   = "only a device of a system is placed on a point of the plot. A line that passes there names the point itself: via: %s"
)

// Misplaced are the elements and points placed on a point of the plot, where only devices can be. Buildings from before
// that was refused may have them; they are not drawn.
func (b *Building) Misplaced() (ids []string) {
	for _, p := range b.Points {
		if p.Placement != nil && p.Placement.Host.Point != "" {
			ids = append(ids, p.ID)
		}
	}
	for _, e := range b.Elements {
		if e.Placement != nil && e.Placement.Host.Point != "" {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// Misplacement is why one of Misplaced is refused when it is new.
func (b *Building) Misplacement(id string) *fault.Error {
	r := &references{b: b}
	if e := b.Element(id); e != nil {
		r.onlyDevices(e.Placement, elementOutside, r.place(id))
	} else if p := b.Point(id); p != nil {
		r.onlyDevices(p.Placement, pointOutside, r.place(id))
	}
	if len(r.problems) == 0 {
		return nil
	}
	return r.problems[0]
}

// NewlyMisplaced refuses what stands on a point of the plot since a building was read before, although it is no device. What
// stood there already stays, so that it can be changed one by one.
func (b *Building) NewlyMisplaced(before *Building) error {
	var problems fault.List
	was := before.Misplaced()
	for _, id := range b.Misplaced() {
		if !slices.Contains(was, id) {
			problems = append(problems, b.Misplacement(id))
		}
	}
	return problems.Err()
}

// eaves checks a place at the edge of a roof.
func (r *references) eaves(roof *Element, p *Placement, place string) {
	at := func(x RoofPlane) bool {
		for i, a := range x.Points {
			if c := x.Points[(i+1)%len(x.Points)]; containsAll([]string{a, c}, p.Host.Edge) && len(p.Host.Edge) == 2 && p.Host.Edge[0] != p.Host.Edge[1] {
				return true
			}
		}
		return false
	}
	switch {
	case !slices.ContainsFunc(roof.Planes, at):
		r.fail(place, "%s has no plane with the edge %s", roof.ID, strings.Join(p.Host.Edge, " and "))
	case !slices.Contains(p.Host.Edge, p.Anchor):
		r.fail(place, "anchor %s is not an end of the host edge", p.Anchor)
	case p.From != "" && p.From != "eaves" && p.From != "ground" && p.From != "slope":
		r.fail(place, "at the edge of a roof heights count from the eaves, up the slope or from the ground, not from the %s", p.From)
	}
}

func (l *loader) references(ctx context.Context) error {
	r := &references{b: l.b, stored: l.limits.Stored}
	datum := l.b.Info.Datum
	const place = "model/building.yaml: /building/datum"
	r.need(datum.Point, place, categoryPoint)
	r.need(datum.XAxisTo, place, categoryPoint)
	r.need(datum.Storey, place, categoryStorey)
	for _, check := range []func(){
		r.allPoints, r.allStoreys, r.allRooms, r.allBuildUps, r.allElements, r.allSystems, r.allBindings, r.allFittings, r.allBoards, r.allFound, r.plot,
		func() { l.b.withdrawn = r.observations(l.b.Sessions) },
	} {
		if err := ctx.Err(); err != nil {
			return err
		}
		check()
	}
	return r.problems.Err()
}

func (r *references) place(id string) string { return r.b.index[id].file + " (" + id + ")" }

func (r *references) allPoints() {
	for _, p := range r.b.Points {
		r.points(p.On, r.place(p.ID))
		r.placement(p.Placement, r.place(p.ID))
		r.onlyDevices(p.Placement, pointOutside, r.place(p.ID))
	}
	for _, a := range r.b.Grid {
		r.points(a.Points, r.place(a.ID))
	}
}

func (r *references) allStoreys() {
	for _, s := range r.b.Storeys {
		for _, ring := range s.Rings() {
			r.points(ring, r.place(s.ID)+" outline")
			if len(ring) < 3 {
				r.fail(r.place(s.ID), "an outline needs three points or none")
			}
		}
	}
}

func (r *references) allRooms() {
	for _, s := range r.b.Storeys {
		for _, room := range s.Rooms {
			place := r.place(room.ID)
			r.points(room.Boundary, place)
			for i, surface := range []Surface{room.Floor, room.Ceiling} {
				part := []string{"floor", "ceiling"}[i]
				for _, line := range surface.Breaklines {
					for _, p := range line {
						if !slices.Contains(room.Boundary, p) {
							r.fail(place+" "+part, "break line end %s is not on the boundary", p)
						}
					}
				}
				for _, x := range surface.Openings {
					r.need(x, place+" "+part, categoryElement)
				}
				for _, l := range surface.Layers {
					if l.Between != nil && l.Function != "joists" {
						r.fail(place+" "+part, "of the layers of a floor or ceiling only joists have something between them, %s has not", l.ID)
					}
				}
			}
		}
		for _, w := range s.Walls {
			for _, f := range w.Faces {
				r.edge(f, r.place(w.ID))
			}
			if w.BuildUp != nil && r.need(*w.BuildUp, r.place(w.ID), categoryBuildUp) &&
				slices.ContainsFunc(r.b.BuildUp(w).Layers, func(l Layer) bool { return l.Between != nil }) {
				r.fail(r.place(w.ID), "%s has a layer of two materials; that is only for roofs", *w.BuildUp)
			}
		}
		for _, o := range s.Openings {
			r.opening(o)
		}
	}
}

func (r *references) opening(o *Opening) {
	place := r.place(o.ID)
	r.need(o.Host, place, categoryWall)
	jambs := slices.Concat(o.Jambs.Inside, o.Jambs.Outside)
	r.points(jambs, place)
	if o.Hinge != "" && !slices.Contains(jambs, o.Hinge) {
		r.fail(place, "hinge %s is not a jamb of the opening", o.Hinge)
	}
	r.need(o.Swing, place, categoryRoom)
	for _, sash := range o.Sashes {
		if sash.From >= sash.To {
			r.fail(place, "a sash ends before it starts")
			break
		}
	}
	for _, w := range o.Continues {
		if r.need(w, place, categoryWall) && r.need(o.Host, place, categoryWall) &&
			r.b.StoreyIndex(r.b.Owner(o.Host)) >= r.b.StoreyIndex(r.b.Owner(w)) {
			r.fail(place, "%s is not above %s", w, o.Host)
		}
	}
}

// twoMaterials are the kinds of layers with something between them.
var twoMaterials = []string{"rafters", "battens", "counter_battens"}

func (r *references) allBuildUps() {
	for _, u := range r.b.BuildUps {
		for _, l := range u.Layers {
			if l.Between != nil && !slices.Contains(twoMaterials, l.Function) {
				r.fail(r.place(u.ID), "only rafters, battens and counter battens have something between them, %s has not", l.ID)
			}
		}
	}
}

func (r *references) allElements() {
	for _, e := range r.b.Elements {
		place := r.place(e.ID)
		r.placement(e.Placement, place)
		r.onlyDevices(e.Placement, elementOutside, place)
		for _, s := range append(slices.Clone(e.Passes), e.From, e.To) {
			r.need(s, place, categoryStorey)
		}
		r.need(e.Room, place, categoryRoom)
		r.need(e.Over, place, categoryOpening)
		r.need(e.Around, place, categoryElement)
		r.need(e.Towards, place, categoryPoint)
		for _, s := range e.Slabs {
			r.need(s, place, categoryStorey)
		}
		if len(e.Slabs) > 0 && (len(e.Outline) > 0) == (e.Around != "") {
			r.fail(place, "a slab opening has either an outline or an element it goes around")
		}
		if p := e.Panels; p != nil && r.need(p.Roof, place, categoryElement) {
			if roof := r.b.Element(p.Roof); !slices.ContainsFunc(roof.Planes, func(x RoofPlane) bool { return x.ID == p.Plane }) {
				r.fail(place, "%s has no plane %s", p.Roof, p.Plane)
			}
			if p.Size[0] > p.Size[1] {
				r.fail(place, "the short side of a panel comes first in its size")
			}
			// what is built is a fact: it must not be laid out anew
			if e.State != Planned && e.State != Removed && len(p.Places) == 0 {
				r.fail(place, "solar panels that are there need their places; record planned ones as built in the plan")
			}
		}
		if s := e.Shade; s != nil {
			tree := e.Type == "site:tree"
			if tree && (s.At == nil || !(s.Crown > 0) || len(s.Outline) > 0 || s.Eaves != nil || s.Ridge != "") {
				r.fail(place, "a tree next door is a site:tree with at and crown, and nothing of a building")
			}
			if !tree && (s.At != nil || s.Crown != 0 || len(s.Outline) < 3) {
				r.fail(place, "a building next door has an outline and nothing of a tree; a tree is a site:tree")
			}
			if s.Eaves != nil && (len(s.Outline) != 4 || *s.Eaves >= s.Height || s.Ridge == "") {
				r.fail(place, "a pitched roof next door needs four corners, its ridge and eaves below it")
			}
		}
		if r.template(e, place); e.Object != "" && e.Placement == nil {
			r.fail(place, "an object needs its placement")
		}
		r.points(e.Line, place)
		r.points(e.Outline, place)
		r.points(e.Run, place)
		for _, f := range e.Flights {
			r.points(f.Line, place)
		}
		for _, p := range e.Planes {
			r.points(p.Points, place)
		}
		r.roofBuildUps(e, place)
		switch {
		case len(e.Flights) > 0 && (e.From == "" || e.To == ""):
			r.fail(place, "a stair needs the storeys it leads from and to")
		case len(e.Run) > 0 && e.Room == "":
			r.fail(place, "an element with a run needs its room")
		}
	}
}

// roofEdges have to be edges of one plane: where two planes of the roof meet nothing is cut or clad.
func (r *references) roofEdges(e *Element, place string, edges [][]string, what string) {
	for i, x := range edges {
		count := 0
		for _, p := range e.Planes {
			for k, a := range p.Points {
				if between(x, a, p.Points[(k+1)%len(p.Points)]) {
					count++
				}
			}
		}
		switch {
		case len(e.Planes) == 0:
		case count == 0:
			r.fail(place, "%s and %s do not follow each other around a plane of the roof, so there is no "+what+" between them", x[0], x[1])
		case count > 1:
			r.fail(place, "two planes of the roof meet between %s and %s, so there is no "+what, x[0], x[1])
		case slices.ContainsFunc(edges[:i], func(y []string) bool { return between(y, x[0], x[1]) }):
			r.fail(place, "the "+what+" between %s and %s is there twice", x[0], x[1])
		}
	}
}

// maxRoofLayers is far more than any roof has: every layer is drawn, and listed on the sheet.
const maxRoofLayers = 50

func (r *references) roofBuildUps(e *Element, place string) {
	if len(e.Planes) == 0 && (e.BuildUp != nil || e.Corners != "") {
		r.fail(place, "only a roof with planes has layers and corners")
	}
	if len(e.Planes) == 0 && (e.EavesCut != "" || len(e.Eaves) > 0) {
		r.fail(place, "only a roof with planes has eaves")
	}
	if len(e.Planes) == 0 && (e.CoveringColor != "" || e.Trim != nil || len(e.Trims) > 0) {
		r.fail(place, "only a roof with planes has a covering and trim")
	}
	var eaves, trims [][]string
	for _, x := range e.Eaves {
		eaves = append(eaves, x.Edge)
	}
	for _, x := range e.Trims {
		trims = append(trims, x.Edge)
	}
	r.roofEdges(e, place, eaves, "eaves")
	r.roofEdges(e, place, trims, "edge")
	layersOf := func(id *string) []Layer {
		if id == nil || !r.need(*id, place, categoryBuildUp) {
			return nil
		}
		layers := lookup[BuildUp](r.b, *id).Layers
		if len(layers) > maxRoofLayers {
			r.fail(place, "%s has %d layers, a roof has at most %d", *id, len(layers), maxRoofLayers)
		}
		return layers
	}
	layers := layersOf(e.BuildUp)
	for _, p := range e.Planes {
		layersOf(p.BuildUp)
		// <roof>/<name> is the address of a layer and of a plane
		if slices.ContainsFunc(layers, func(l Layer) bool { return l.ID == p.ID }) {
			r.fail(place, "a layer of %s has the same id as the plane %s", *e.BuildUp, p.ID)
		}
	}
}

func (r *references) template(e *Element, place string) {
	if e.Object == "" {
		return
	}
	t := r.b.Template(e.Object)
	if t == nil {
		r.fail(place, "there is no object template %s", e.Object)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(e.Colors)) {
		if _, ok := t.Colors[name]; !ok {
			r.fail(place, "%s has no colour with the name %s", e.Object, name)
		}
	}
}

func (r *references) allSystems() {
	for _, s := range r.b.Systems {
		for _, optional := range []struct {
			id       *string
			category string
		}{{s.Source, categoryNode}, {s.FedBy, categorySystem}} {
			if optional.id != nil {
				r.need(*optional.id, r.place(s.ID), optional.category)
			}
		}
		for _, n := range s.Nodes {
			r.placement(n.Placement, r.place(n.ID))
			if n.Placement != nil && n.Placement.Host.Point != "" {
				r.onPlot(n.Placement, r.place(n.ID))
			}
			if n.Surface != nil {
				r.need(n.Surface.Host, r.place(n.ID), categoryRoom)
			}
		}
		for _, g := range s.Segments {
			r.end(g.From, r.place(g.ID)+" from")
			r.end(g.To, r.place(g.ID)+" to")
			for _, v := range g.Route {
				r.need(v.Via, r.place(g.ID), categoryPoint)
			}
		}
		for _, c := range s.Controls {
			r.need(c.From, r.place(c.ID), categoryNode)
			r.need(c.To, r.place(c.ID), categoryNode)
		}
	}
}

func (r *references) end(end, place string) {
	id, port, _ := strings.Cut(end, "/")
	if !r.need(id, place, categoryNode) {
		return
	}
	if !slices.ContainsFunc(r.b.Node(id).Ports, func(p Port) bool { return p.ID == port }) {
		r.fail(place, "%s has no port %s", id, port)
	}
}

func (r *references) allFittings() {
	for _, f := range r.b.Fittings {
		r.need(f.Room, r.place(f.ID), categoryRoom)
	}
}

func (r *references) allBindings() {
	for _, x := range r.b.Bindings {
		r.need(x.Target, "model/bindings", categoryNode, categoryRoom, categoryOpening, categoryWall, categoryElement, categorySystem)
	}
}

// observations checks all rows and returns those that were withdrawn with an older revision of a drawing.
func (r *references) observations(sessions []Session) map[string]bool {
	withdrawn := r.b.withdrawnRows(sessions)
	seen, superseded := map[string]bool{}, map[string]bool{}
	for _, s := range sessions {
		for _, o := range s.Rows {
			if seen[o.ID] {
				r.problems = append(r.problems, fault.New(fault.DuplicateID, s.Path, "%s is used twice", o.ID))
			}
			seen[o.ID] = true
			if o.Supersedes != "" && !withdrawn[o.ID] {
				superseded[o.Supersedes] = true
			}
		}
	}
	for _, s := range sessions {
		for _, o := range s.Rows {
			place := fmt.Sprintf("%s (%s)", s.Path, o.ID)
			if o.Supersedes != "" && !seen[o.Supersedes] {
				r.fail(place, "superseded observation %s does not exist", o.Supersedes)
			}
			switch o.Kind {
			case observation.Photo, observation.Note, observation.Skip:
			default:
				if !withdrawn[o.ID] {
					r.observation(o, place)
					if t := o.Target.ID; o.Param == "thickness" && o.Value.Number() < 0 && !superseded[o.ID] && r.ofRoof(t) {
						r.fail(place, "%s cannot be thinner than nothing", t)
					}
				}
			}
		}
	}
	return withdrawn
}

// farthest is how far something may lie above or below something else, mm. Nothing is built or dug a kilometre deep, and
// a surface or a drawing over such a number costs more time than it is worth.
const farthest = 1e6

func (r *references) observation(o *observation.Observation, place string) {
	if o.Kind == observation.LevelTransfer || o.Kind == observation.Dimension && slices.Contains([]string{"ground", "depth", "height_above_ground"}, o.Param) {
		if !(math.Abs(o.Value.Number()) <= farthest) {
			r.problems = append(r.problems, fault.New(fault.Limit, place, "a height or depth is at most 1 km"))
		}
	}
	from, to, at := []string{categoryPoint}, []string{categoryPoint}, []string{categoryPoint}
	switch o.Kind {
	case observation.LevelTransfer:
		from = []string{categoryStorey, categoryRoom, categoryPoint}
		to = from
	case observation.Constraint:
		to = []string{categoryStorey}
	case observation.Chain:
		if n := len(o.Points); n > 0 && n != len(o.Values) && n != len(o.Values)+1 {
			r.fail(place, "a chain has one point more than dimensions")
		}
	case observation.Thickness:
		at = []string{categoryPoint, categoryOpening}
	}
	if o.Kind == observation.Property {
		if r.b.props(o.Target.ID) == nil {
			r.fail(place, "%s cannot have properties", cmpOr(o.Target.ID, "a property without a target"))
		}
		return
	}
	if o.Kind == observation.Signal {
		r.need(o.Target.ID, place, categoryNode)
		r.need(o.Place.Storey, place, categoryStorey)
		return
	}
	r.need(o.From, place, from...)
	r.need(o.To, place, to...)
	r.need(o.At, place, at...)
	r.need(o.Wall, place, categoryWall)
	r.points(o.Chord, place)
	r.points(o.Points, place)
	t := o.Target
	if t.ID != "" {
		r.dimensionTarget(t.ID, place)
		return
	}
	roomExists := r.need(t.Room, place, categoryRoom)
	if !r.need(t.Wall, place, categoryWall) || !roomExists || t.Wall == "" || t.Room == "" {
		return
	}
	if !slices.ContainsFunc(r.b.Wall(t.Wall).Faces, func(f Face) bool { return f.Room == t.Room }) {
		r.fail(place, "%s has no face towards %s", t.Wall, t.Room)
	}
}

// ofRoof says whether a thickness is that of a roof, of one of its planes, or of a layer that a roof has.
func (r *references) ofRoof(target string) bool {
	owner, _, _ := strings.Cut(target, "/")
	if e, ok := r.b.index[owner].object.(*Element); ok {
		return e.BuildUp != nil || e.Corners != "" || strings.Contains(target, "/") ||
			slices.ContainsFunc(e.Planes, func(p RoofPlane) bool { return p.BuildUp != nil })
	}
	return slices.ContainsFunc(r.b.Elements, func(e *Element) bool {
		return e.BuildUp != nil && *e.BuildUp == owner ||
			slices.ContainsFunc(e.Planes, func(p RoofPlane) bool { return p.BuildUp != nil && *p.BuildUp == owner })
	})
}

func (r *references) dimensionTarget(target, place string) {
	owner, rest, layered := strings.Cut(target, "/")
	if layered && r.b.index[owner].category == categorySegment {
		r.need(rest, place, categoryPoint) // the depth of one line at a point that others pass too
		return
	}
	ok := r.need(owner, place, categoryOpening, categoryElement, categoryNode, categoryPoint, categoryWall,
		categoryBuildUp, categoryRoom, categoryBuilding, categorySegment, categoryStorey, categoryPlot)
	if !ok || !layered {
		return
	}
	var layers []Layer
	name := rest
	switch object := r.b.index[owner].object.(type) {
	case *Room:
		var part string
		part, name, _ = strings.Cut(rest, "/")
		switch part {
		case "floor":
			layers = object.Floor.Layers
		case "ceiling":
			layers = object.Ceiling.Layers
		}
	case *BuildUp:
		layers = object.Layers
	case *Wall:
		if buildUp := r.b.BuildUp(object); buildUp != nil {
			layers = buildUp.Layers
		}
	case *Element:
		if slices.ContainsFunc(object.Planes, func(p RoofPlane) bool { return p.ID == name }) {
			return
		}
		if object.BuildUp != nil {
			if buildUp := lookup[BuildUp](r.b, *object.BuildUp); buildUp != nil {
				layers = buildUp.Layers
			}
		}
	}
	if !slices.ContainsFunc(layers, func(l Layer) bool { return l.ID == name }) {
		r.fail(place, "%s has no layer %s", owner, rest)
	}
}
