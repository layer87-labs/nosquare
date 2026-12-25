package survey

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
)

// Roof windows for the page of the roof. A window is measured in the room below, from the left end of a wall and up from
// the floor, or on the slope, from the left end of its lower edge and up the slope. Each of the two is stored as it was
// measured; the model works out where the window lies.

const (
	// ToolRoofWindows answers with the roof windows and the places where one can be measured.
	ToolRoofWindows = "roof_windows"
	// ToolRoofWindow writes or removes one.
	ToolRoofWindow = "roof_window"

	mostRoofWindows = 200
	windowSession   = "roof-windows"
)

// The measures of a roof window, in the order in which a form asks for them.
const (
	WindowWidth  = "width"
	WindowHeight = "height"
	WindowLeft   = "left"  // inside to its near side, on the slope to the middle of its lower edge
	WindowBelow  = "below" // inside straight up from the floor, on the slope up from the lower edge
)

// WindowMeasures are all of them.
var WindowMeasures = []string{WindowWidth, WindowHeight, WindowLeft, WindowBelow}

// WindowPlace is where a roof window can be measured from.
type WindowPlace struct {
	ID     string  `json:"id"`
	Inside bool    `json:"inside,omitempty"`
	Room   string  `json:"room,omitempty"` // its name
	Side   int     `json:"side"`           // number of the side of the roof, as in Sides
	Name   string  `json:"name,omitempty"` // which way that side faces, if north is known
	Length float64 `json:"length"`         // of the wall or edge, mm
	From   P2      `json:"from"`           // its left end for somebody who looks at it from there
	To     P2      `json:"to"`

	room, roof string
	edge       [2]string // the left end first; on a roof the first piece of the lower edge
}

// RoofWindow is one that is there.
type RoofWindow struct {
	ID      string               `json:"id"`
	Name    string               `json:"name"`
	Room    string               `json:"room,omitempty"`
	Side    string               `json:"side,omitempty"` // name of the side of the roof
	Planned bool                 `json:"planned,omitempty"`
	Lies    bool                 `json:"lies"`            // in the roof, with these measures
	Place   string               `json:"place,omitempty"` // that the form can show; empty: it came another way
	Inside  bool                 `json:"inside,omitempty"`
	Values  map[string]RoofValue `json:"values"`
	Panels  []string             `json:"panels,omitempty"` // names of solar panels that are there or fixed, and lie where it is

	fromMiddle bool // Left follows from the place of its middle and the width
}

// RoofWindows is what ToolRoofWindows answers.
type RoofWindows struct {
	Roof    bool          `json:"roof"` // there is one
	Sides   []RoofSide    `json:"sides"`
	Places  []WindowPlace `json:"places"`
	Windows []RoofWindow  `json:"windows"`
	// Short says that an overhang of the simple roof is not known: it ends at the wall, and so does what is measured from it.
	Short bool `json:"short,omitempty"`
}

// WindowArgs are what ToolRoofWindow takes. Without a window it makes one.
type WindowArgs struct {
	Window string             `json:"window,omitempty"`
	Remove bool               `json:"remove,omitempty"`
	Place  string             `json:"place,omitempty"`
	Values map[string]float64 `json:"values,omitempty"` // mm
	Source string             `json:"source,omitempty"` // of all of them: survey, plan or assumption
}

// windowPlaces are the walls below a sloping ceiling, and the lower edges of the sides of the roof.
func (j *job) windowPlaces(now *state) (places []WindowPlace, sides []RoofSide) {
	g, lang := now.result.Geometry, j.Input.Tool.Language
	places, sides = []WindowPlace{}, []RoofSide{}
	at := map[string]plane.P2{}
	for _, p := range g.Points {
		if p.X != nil && p.Y != nil {
			at[p.ID] = plane.P2{*p.X, *p.Y}
		}
	}
	type side struct {
		planning.Slope
		ring plane.Ring
		fit  plane.Plane
	}
	var all []side
	for _, s := range planning.Slopes(now.b, g, lang) {
		if s.Name = strings.TrimSuffix(s.Name, " ("+strconv.Itoa(s.Number)+")"); s.Name == i18n.T(lang, "sloping side") || s.Name == i18n.T(lang, "flat roof") {
			s.Name = "" // the number says more
		}
		for _, r := range g.Roofs {
			if r.ID != s.Roof {
				continue
			}
			for i := range r.Planes {
				x := &r.Planes[i]
				if x.ID != s.Plane {
					continue
				}
				all = append(all, side{s, plane.PlanRing(x.Ring), plane.Fit(x.Ring)})
				sides = append(sides, RoofSide{s.Number, xy(x.Ring)})
				if edge, ends, ok := lowerEdge(now.b.Element(r.ID), x, at); ok {
					a, b := ends[0], ends[1]
					places = append(places, WindowPlace{ID: "side " + r.ID + " " + x.ID, Side: s.Number, Name: s.Name, Length: plane.R1(plane.Dist(a, b)), From: P2(a), To: P2(b), roof: r.ID, edge: edge})
				}
			}
		}
	}
	for _, r := range g.Rooms {
		if r.State == building.Removed || r.Ceiling == nil || r.Floor == nil || len(r.Points) != len(r.Polygon) || len(r.Polygon) < 3 {
			continue
		}
		var real []int // corners where the wall turns, not every jamb
		n := len(r.Polygon)
		for i, p := range r.Polygon {
			if math.Abs(plane.Unit(r.Polygon[(i+n-1)%n], p).Cross(plane.Unit(p, r.Polygon[(i+1)%n]))) > 0.02 {
				real = append(real, i)
			}
		}
		for i, k := range real {
			a, b := r.Polygon[k], r.Polygon[real[(i+1)%len(real)]]
			u := plane.Unit(a, b)
			into := plane.Left(u) // the corners of a room run counter-clockwise
			if !slices.ContainsFunc(r.Ceiling.Facets, func(f []geometry.Point3) bool { return risesFrom(f, a, u, into) }) {
				continue
			}
			before := plane.P2{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2}.Add(1, into)
			for _, s := range all {
				if up := (plane.P2{s.fit.A, s.fit.B}); up.Dot(into) > 0.9*s.fit.Gradient() && s.fit.Gradient() > 0.05 && s.ring.Contains(before) {
					// who looks at the wall from inside has its end to the left
					places = append(places, WindowPlace{ID: "room " + r.ID + " " + r.Points[k] + " " + r.Points[real[(i+1)%len(real)]], Inside: true, Room: roomCalled(r, i18n.Language(lang)),
						Side: s.Number, Name: s.Name, Length: plane.R1(plane.Dist(a, b)), From: P2(b), To: P2(a), room: r.ID, edge: [2]string{r.Points[real[(i+1)%len(real)]], r.Points[k]}})
					break
				}
			}
		}
	}
	slices.SortStableFunc(places, func(a, b WindowPlace) int { return cmp.Compare(a.Side, b.Side) })
	return places, sides
}

// risesFrom reports whether a part of a ceiling begins at a wall and goes up from there.
func risesFrom(facet []geometry.Point3, a, u, into plane.P2) bool {
	if len(facet) < 3 {
		return false
	}
	fit := plane.Fit(facet)
	up := plane.P2{fit.A, fit.B}
	if up.Dot(into) < 0.05 || math.Abs(up.Dot(u)) > 0.1*up.Dot(into) {
		return false
	}
	return slices.ContainsFunc(facet, func(p geometry.Point3) bool { return math.Abs(p.Plan().Sub(a).Dot(into)) < 50 })
}

// lowerEdge is the level edge below a side of a roof: the points of its first piece, the left end first for somebody who
// stands before it, and both ends of the whole. There can be more points on it, such as the end of a gutter; a distance
// from the left end counts along the first piece and beyond it, so the pieces have to lie in one line. A side whose
// lower edge has a kink or a gap has no left end that everybody would measure from. A flat roof has a lower edge too:
// along its grid, so that a window lies on it the right way round.
func lowerEdge(roof *building.Element, x *geometry.RoofPlane, at map[string]plane.P2) (edge [2]string, ends [2]plane.P2, ok bool) {
	const level = 20 // mm, up the slope
	i := slices.IndexFunc(roof.Planes, func(p building.RoofPlane) bool { return p.ID == x.ID })
	if i < 0 {
		return edge, ends, false
	}
	flat, ids := x.Flat(), roof.Planes[i].Points
	places := make([]plane.P2, len(ids))
	low := math.Inf(1)
	for i, id := range ids {
		p, known := at[id]
		if !known {
			return edge, ends, false
		}
		places[i] = flat(geometry.Point3{p[0], p[1]})
		low = min(low, places[i][1])
	}
	var run []int // the points on the lower edge, from the left
	pieces := 0
	for i, p := range places {
		if p[1]-low <= level {
			run = append(run, i)
			if places[(i+1)%len(places)][1]-low <= level {
				pieces++
			}
		}
	}
	if len(run) < 2 || pieces != len(run)-1 {
		return edge, ends, false
	}
	slices.SortFunc(run, func(a, b int) int { return cmp.Compare(places[a][0], places[b][0]) })
	for k, i := range run[1:] { // neighbours along the edge are neighbours on the ring
		if gap := (i - run[k] + len(ids)) % len(ids); gap != 1 && gap != len(ids)-1 {
			return edge, ends, false
		}
	}
	left, next, right := at[ids[run[0]]], at[ids[run[1]]], at[ids[run[len(run)-1]]]
	u := plane.Unit(left, next)
	if plane.Dist(left, right) < 100 || slices.ContainsFunc(run, func(i int) bool { return math.Abs(at[ids[i]].Sub(left).Cross(u)) > level }) {
		return edge, ends, false
	}
	return [2]string{ids[run[0]], ids[run[1]]}, [2]plane.P2{left, right}, true
}

// windowRows are the rows that say where a window is and how large, by measure. On the slope one row has two of them.
func windowRows(b *building.Building, id string, inside bool) map[string][]*observation.Observation {
	rows := map[string][]*observation.Observation{WindowWidth: b.Values(id, "width"), WindowHeight: b.Values(id, "height")}
	if inside {
		rows[WindowLeft], rows[WindowBelow] = b.Values(id, "offset"), b.Values(id, "sill_height")
		return rows
	}
	rows[WindowLeft] = positions(b, id)
	rows[WindowBelow] = rows[WindowLeft]
	return rows
}

// positions are the rows about the place of something that nothing has replaced.
func positions(b *building.Building, id string) (rows []*observation.Observation) {
	var all []*observation.Observation
	for _, s := range b.Sessions {
		all = append(all, s.Rows...)
	}
	for _, o := range observation.NotSuperseded(all) {
		if o.Kind == observation.Position && o.Target.ID == id {
			rows = append(rows, o)
		}
	}
	return rows
}

func (j *job) roofWindows(now *state, places []WindowPlace) []RoofWindow {
	lang := i18n.Language(j.Input.Tool.Language)
	g := now.result.Geometry
	windows := []RoofWindow{}
	sides := map[geometry.OnRoof]string{}
	for _, s := range planning.Slopes(now.b, g, j.Input.Tool.Language) {
		sides[geometry.OnRoof{Roof: s.Roof, Plane: s.Plane}] = s.Name
	}
	for _, e := range now.b.Elements {
		if e.Type != geometry.RoofWindowType || e.State == building.Removed {
			continue
		}
		w := RoofWindow{ID: e.ID, Name: cmp.Or(e.Names[lang], colorOf(e.Name), now.b.Registry.Describe(e.Type, "element").Names[lang], e.ID), Planned: e.State == building.Planned, Values: map[string]RoofValue{}}
		if i := slices.IndexFunc(g.Elements, func(x *geometry.Element) bool { return x.ID == e.ID }); i >= 0 {
			x := g.Elements[i]
			w.Lies = x.On != nil && len(x.Solids) > 0
			if x.On != nil {
				w.Side = sides[*x.On]
			}
			if x.Room != nil {
				if k := slices.IndexFunc(g.Rooms, func(r *geometry.Room) bool { return r.ID == *x.Room }); k >= 0 {
					w.Room = roomCalled(g.Rooms[k], lang)
				}
			}
		}
		if p := e.Placement; p != nil && len(p.Host.Edge) == 2 {
			w.Inside = p.Host.Room != ""
			if i := slices.IndexFunc(places, func(x WindowPlace) bool {
				return x.room == p.Host.Room && (w.Inside || x.roof == p.Host.Element && p.From == "slope") && x.edge[0] == p.Anchor && slices.Contains(p.Host.Edge, x.edge[1])
			}); i >= 0 {
				w.Place = places[i].ID
			}
			for name, rows := range windowRows(now.b, e.ID, w.Inside) {
				if len(rows) > 1 {
					w.Place = "" // several say something about it, and the form has one field
				}
				if len(rows) != 1 {
					continue
				}
				v := RoofValue{Source: sourceOf(rows[0])}
				switch {
				case rows[0].Kind == observation.Dimension:
					v.Value = rows[0].Value.Number()
				case name == WindowLeft:
					v.Value = rows[0].Along
				default:
					v.Value = rows[0].Height
				}
				w.Values[name] = v
				if rows[0].Kind == observation.Position && rows[0].Depth != 0 {
					w.Place = "" // the form has no field for it, and would lose it
				}
			}
			if w.Inside {
				w.placed(positions(now.b, e.ID), p.Align == "side")
			}
		}
		for _, f := range g.Solar {
			if slices.Contains(f.Collides, e.ID) {
				w.Panels = append(w.Panels, cmp.Or(f.Names[lang], colorOf(f.Name), f.ID))
			}
		}
		windows = append(windows, w)
	}
	return windows
}

// placed takes from the one row about the place of a window in a room what no measure of its own says.
func (w *RoofWindow) placed(rows []*observation.Observation, side bool) {
	_, left := w.Values[WindowLeft]
	_, below := w.Values[WindowBelow]
	if left && below {
		return
	}
	if len(rows) > 1 {
		w.Place = ""
	}
	if len(rows) != 1 {
		return
	}
	if !below {
		w.Values[WindowBelow] = RoofValue{rows[0].Height, sourceOf(rows[0])}
	}
	if left {
		return
	}
	width, known := w.Values[WindowWidth]
	switch {
	case side:
		w.Values[WindowLeft] = RoofValue{rows[0].Along, sourceOf(rows[0])}
	case known:
		w.Values[WindowLeft], w.fromMiddle = RoofValue{plane.R1(rows[0].Along - width.Value/2), sourceOf(rows[0])}, true
	}
}

func sourceOf(o *observation.Observation) string {
	return cmp.Or(map[observation.Provenance]string{observation.Survey: "survey", observation.Plan: "plan"}[o.Provenance()], "assumption")
}

func (j *job) windowsNow(now *state) RoofWindows {
	places, sides := j.windowPlaces(now)
	return RoofWindows{len(sides) > 0, sides, places, j.roofWindows(now, places), j.short(now)}
}

func (j *job) short(now *state) bool {
	if _, roof, _ := j.presentRoof(now.b); roof != nil && roof.Simple {
		_, eaves := roof.Args.Values[RoofOverhang]
		_, others := roof.Args.Values[RoofSides]
		return !eaves || !others && slices.Contains(roofShapes[roof.Args.Shape], RoofSides)
	}
	return false
}

func (j *job) windowWrite(ctx context.Context, now *state) (*Result, error) {
	var args WindowArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	places, _ := j.windowPlaces(now)
	windows := j.roofWindows(now, places)
	var old *RoofWindow
	if args.Window != "" {
		i := slices.IndexFunc(windows, func(w RoofWindow) bool { return w.ID == args.Window })
		if i < 0 {
			return nil, fault.New(fault.Ref, args.Window, "there is no such roof window")
		}
		old = &windows[i]
	}
	b := &roomBuilder{editor: newEditor(now.files), now: now, taken: map[string]bool{}}
	if args.Remove {
		if old == nil {
			return nil, fault.New(fault.Usage, "window", "there is no such roof window")
		}
		for _, s := range now.b.Systems {
			if slices.ContainsFunc(s.Nodes, func(n *building.Node) bool {
				return n.State != building.Removed && n.Props[geometry.ShutterMotorOf] == old.ID
			}) {
				return nil, fault.New(fault.Usage, old.ID, "a motor for the shutter of this window is recorded. Remove it before the window")
			}
		}
		if err := b.step(step{Op: "remove", Kind: "element", ID: old.ID}); err != nil {
			return nil, err
		}
		b.files = b.write()
		if _, err := b.forget(now.b, []string{old.ID}); err != nil {
			return nil, err
		}
		return j.changed(ctx, now, b.files, Change{})
	}
	if old != nil && old.Place == "" {
		return nil, fault.New(fault.Usage, old.ID, "this form cannot show how this window was measured, so it does not change it")
	}
	if old == nil && len(windows) >= mostRoofWindows {
		return nil, fault.New(fault.Limit, "windows", "at most %d roof windows in a building", mostRoofWindows)
	}
	i := slices.IndexFunc(places, func(p WindowPlace) bool { return p.ID == args.Place })
	if i < 0 || old != nil && old.Place != args.Place {
		return nil, fault.New(fault.Usage, "place", "choose the side of the roof or the wall that the window is measured from")
	}
	place := places[i]
	short := !place.Inside && j.short(now)
	if err := args.check(&place, short); err != nil {
		return nil, err
	}
	id := args.Window
	if old == nil {
		var err error
		if id, err = b.newWindow(&place); err != nil {
			return nil, err
		}
	}
	args.rows(b, id, &place, old, windowRows(now.b, id, place.Inside))
	if len(b.rows) == 0 {
		return nil, fault.New(fault.Usage, "", "nothing has changed")
	}
	model, err := building.Load(ctx, storage.NewMemory(b.write()), j.Limits.building())
	if err != nil {
		return nil, err
	}
	raw, err := canon.JSON(nodes(b.rows...))
	if err != nil {
		return nil, err
	}
	files, added, _, err := j.observe(ctx, &state{files: b.write(), b: model, result: now.result}, windowSession, raw)
	if err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	if err := fits(after, id, &place, short); err != nil {
		return nil, err
	}
	return j.changedTo(ctx, now, after, Change{Added: added})
}

// fits refuses a window that would lie nowhere, or where another one is.
func fits(after *state, id string, place *WindowPlace, short bool) error {
	at := slices.IndexFunc(after.result.Geometry.Elements, func(x *geometry.Element) bool { return x.ID == id })
	if at < 0 || after.result.Geometry.Elements[at].On == nil || len(after.result.Geometry.Elements[at].Solids) == 0 {
		if place.Inside {
			return fault.New(fault.Usage, id, "with these measures the window does not lie in the slope above this wall. Check the height above the floor and the distance from the left corner")
		}
		if short {
			return fault.New(fault.Usage, id, beyondShort)
		}
		return fault.New(fault.Usage, id, "with these measures the window reaches beyond this side of the roof. Check the distances and the size")
	}
	for _, f := range after.found {
		if f.Rule == "roof_windows_overlap" && slices.Contains(f.Objects, id) {
			return fault.New(fault.Usage, id, "there is a roof window in this place already. Check the distances and the size")
		}
	}
	return nil
}

// beyondShort is said when the roof may reach further than the model knows.
const beyondShort = "with these measures the window reaches beyond this side of the roof. Its overhang is not known, so it ends at the wall in the model. Enter the overhang first, or check the distances and the size"

func (a *WindowArgs) check(place *WindowPlace, short bool) error {
	if roofClass[a.Source] == "" {
		return fault.New(fault.Usage, "source", "say where the measures come from: measured, from a plan or estimated")
	}
	for name := range a.Values {
		if !slices.Contains(WindowMeasures, name) {
			return fault.New(fault.Usage, "values", "there is no such measure of a roof window")
		}
	}
	for _, name := range WindowMeasures {
		v, ok := a.Values[name]
		if !ok {
			return fault.New(fault.Usage, name, "a roof window needs all four measures")
		}
		low, high := 100.0, 6000.0
		switch {
		case name == WindowLeft:
			low, high = 0, place.Length
		case name == WindowBelow && place.Inside:
			low, high = 1, 10_000
		case name == WindowBelow:
			low, high = 0, 40_000
		}
		if short && name == WindowLeft && v > high {
			return fault.New(fault.Usage, name, beyondShort)
		}
		if !(v >= low && v <= high) {
			return fault.New(fault.Usage, name, "%g cm cannot be right for this measure of a roof window; it is between %g and %g cm", v/10, math.Ceil(low/10), math.Floor(high/10))
		}
	}
	return nil
}

// newWindow writes the element; its measures are rows.
func (b *roomBuilder) newWindow(place *WindowPlace) (string, error) {
	path := roofFile
	root := &canon.Node{Kind: canon.Map}
	if b.files[path] != nil {
		var err error
		if root, err = b.editor.root(path); err != nil {
			return "", err
		}
	}
	b.roots[path], b.dirty[path] = root, true
	list := root.Get("elements")
	if list == nil || list.Kind != canon.List {
		list = nodes()
		root.Set("elements", list)
	}
	id := b.free("e-roof-window")
	number := cmp.Or(strings.TrimPrefix(strings.TrimPrefix(id, "e-roof-window"), "-"), "1")
	host := fields("room", place.room)
	from := "floor"
	if !place.Inside {
		host, from = fields("element", place.roof), "slope"
	}
	host.Set("edge", fields("edge", []string{place.edge[0], place.edge[1]}).Get("edge"))
	list.Items = append(list.Items, fields("id", id, "name", "Roof window "+number, "names", fields("de", "Dachfenster "+number), "type", geometry.RoofWindowType,
		"placement", fields("host", host, "anchor", place.edge[0], "from", from)))
	return id, nil
}

// rows says what is new; what is the same as before stays the row of who has written it.
func (a *WindowArgs) rows(b *roomBuilder, id string, place *WindowPlace, old *RoofWindow, before map[string][]*observation.Observation) {
	same := func(names ...string) bool {
		return old != nil && !slices.ContainsFunc(names, func(name string) bool {
			v, ok := old.Values[name]
			return !ok || v.Source != a.Source || math.Abs(v.Value-a.Values[name]) > 1e-6
		})
	}
	const why = "replaced by a new value"
	put := func(row *canon.Node, names ...string) {
		if !same(names...) {
			b.rows = append(b.rows, building.Replace(row, before[names[0]], why)...)
		}
	}
	dimension := func(name, param string) {
		put(fields("kind", "dimension", "target", id, "param", param, "value", a.Values[name], "sigma", doubtOf(a.Source), "source", a.Source), name)
	}
	dimension(WindowWidth, "width")
	dimension(WindowHeight, "height")
	if place.Inside {
		if old != nil && old.fromMiddle && !same(WindowWidth) { // its near side stays where it is, not its middle
			old.Values = maps.Clone(old.Values)
			delete(old.Values, WindowLeft)
		}
		dimension(WindowLeft, "offset")
		dimension(WindowBelow, "sill_height")
		return
	}
	put(fields("kind", "position", "target", id, "along", a.Values[WindowLeft], "height", a.Values[WindowBelow], "depth", 0.0, "sigma", doubtOf(a.Source), "source", a.Source), WindowLeft, WindowBelow)
}
