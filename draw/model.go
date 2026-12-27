package draw

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// rough is the standard deviation in mm above which a measured value is no better than one from a plan.
const rough = 10

func shown(s building.State) bool {
	return s == building.Existing || s == building.UnderConstruction
}

// shows tells whether a line or device is drawn: what is planned only when the plan is asked for.
func (m *Model) shows(s building.State) bool { return shown(s) || m.planned && s == building.Planned }

// plannedDash is how a planned line looks, so that it is told apart without its colour.
const plannedDash = "section"

// solar are the fields of solar panels that are drawn.
func (m *Model) solar() []*geometry.SolarField {
	return slices.DeleteFunc(slices.Clone(m.g.Solar), func(f *geometry.SolarField) bool { return !m.shows(f.State) })
}

func (m *Model) hasPlanned() bool {
	return slices.ContainsFunc(m.systems, func(s *geometry.System) bool {
		return slices.ContainsFunc(s.Segments, func(g *geometry.Segment) bool { return g.State == building.Planned }) ||
			slices.ContainsFunc(s.Nodes, func(n *geometry.Node) bool { return n.State == building.Planned })
	})
}

// patternByFunction is what layers of a build-up usually are, for materials nobody registered.
var patternByFunction = map[string]string{
	"structure": "unknown", "infill": "unknown", "insulation": "insulation", "plaster": "plaster", "screed": "screed",
	"joists": "wood", "boards": "wood", "suspended": "board", "cladding": "board", "finish": "wood",
	"sarking": "wood", "covering": "board",
}

// band is one layer of a wall as an area in plan, longer than the wall at both ends.
type band struct {
	layer      *geometry.WallLayer
	area       shape
	start, end float64 // part of the wall thickness, from face 0
}

// Model is what the drawings read: the geometry with an index, names in one language and the layers of walls as
// areas. It is read-only after New.
type Model struct {
	left []building.Named // storeys and stairs that no drawing shows, see withoutUnknownHeights
	gone []string         // the storeys among them
	// storeyOf is the storey of every room, also of those on such a storey.
	storeyOf map[string]string
	lines    []lostLine // that end or pass there

	g        *geometry.Geometry
	language string
	t        *texts
	numbers  Numbers
	kit      *plane.Kit
	today    *geometry.Today

	furniture bool // plans show free objects
	around    bool // the plot is drawn around the house
	planned   bool // planned lines and devices are drawn as well, dash-dotted

	rooms    []*geometry.Room
	walls    []*geometry.Wall
	openings []*geometry.Opening
	slabs    []*geometry.Slab
	elements []*geometry.Element
	stairs   []*geometry.Stair
	roofs    []*geometry.Roof
	systems  []*geometry.System

	storey map[string]*geometry.Storey
	room   map[string]*geometry.Room
	wall   map[string]*geometry.Wall
	loose  map[string]bool // points of rooms and walls whose place nobody knows; the edges of openings do not count
	layers map[string][]band
	rough  []string // names of what is not drawn, or not exactly, because it could not be computed
}

// Defects are the panics that cost a part of something that is on several sheets, for the log.
func (m *Model) Defects() []*fault.Panic { return m.kit.Defects }

// try does something for the drawings that they can do without. Names say what is then missing.
func (m *Model) try(name string, do func()) bool {
	if err := m.kit.Try(do); err != nil {
		if !slices.Contains(m.rough, name) {
			m.rough = append(m.rough, name)
		}
		return false
	}
	return true
}

// Parse reads a geometry.json.
func Parse(data []byte) (*geometry.Geometry, error) {
	var g geometry.Geometry
	if err := json.Unmarshal(data, &g); err != nil {
		return nil, fault.Wrap(fault.Parse, "geometry.json", err)
	}
	if empty(g.Storeys) || empty(g.Points) || empty(g.Rooms) || empty(g.Walls) || empty(g.Openings) || empty(g.Slabs) ||
		empty(g.Roofs) || empty(g.Stairs) || empty(g.Elements) || empty(g.SlabOpenings) || empty(g.Systems) || empty(g.Solar) {
		return nil, fault.New(fault.Parse, "geometry.json", "a list contains null")
	}
	return &g, nil
}

func empty[T any](all []*T) bool { return slices.Contains(all, nil) }

// New prepares a geometry for drawings. Precision is a rounding step in mm for every dimension; 0 rounds each one to
// what is known.
func New(ctx context.Context, g *geometry.Geometry, wanted string, precision float64) (*Model, error) {
	if major, _, _ := strings.Cut(g.Version, "."); !nosquare.IsGeometry(g.Format) || major != "1" {
		return nil, fault.New(fault.Geometry, "geometry.json", "expected %s version 1.x, got %q", nosquare.GeometryFormat, g.Version)
	}
	storeyOf := map[string]string{}
	for _, r := range g.Rooms {
		storeyOf[r.ID] = r.Storey
	}
	g, left, gone, lines := withoutUnknownHeights(g, language(wanted))
	m := &Model{
		g: g, language: language(wanted), kit: plane.NewKit(ctx), systems: g.Systems,
		storey: map[string]*geometry.Storey{}, room: map[string]*geometry.Room{}, wall: map[string]*geometry.Wall{},
		left: left, gone: gone, storeyOf: storeyOf, lines: lines, loose: map[string]bool{}, layers: map[string][]band{},
	}
	for _, p := range g.Points {
		if !p.Determined && p.Kind != "opening_edge" {
			m.loose[p.ID] = true
		}
	}
	m.t = allTexts()[m.language]
	m.numbers = Numbers{m.t.word["decimal"], precision}
	m.rooms = existing(g.Rooms, func(x *geometry.Room) building.State { return x.State })
	m.walls = existing(g.Walls, func(x *geometry.Wall) building.State { return x.State })
	m.openings = existing(g.Openings, func(x *geometry.Opening) building.State { return x.State })
	m.slabs = existing(g.Slabs, func(x *geometry.Slab) building.State { return x.State })
	m.elements = builtIn(g, existing(g.Elements, func(x *geometry.Element) building.State { return x.State }))
	m.stairs = existing(g.Stairs, func(x *geometry.Stair) building.State { return x.State })

	m.roofs = existing(g.Roofs, func(x *geometry.Roof) building.State { return x.State })
	for _, s := range g.Storeys {
		m.storey[s.ID] = s
	}
	for _, r := range g.Rooms {
		m.room[r.ID] = r
	}
	for _, w := range g.Walls {
		m.wall[w.ID] = w
	}
	if err := m.check(); err != nil {
		return nil, err
	}
	m.keepOutside()
	m.openWells()
	for _, w := range m.walls {
		m.kit.At(w.ID)
		m.try(cmp.Or(m.name(w.Named), w.ID), func() { m.layers[w.ID] = m.wallLayers(w) })
	}
	return m, m.kit.Err()
}

// withoutUnknownHeights leaves out the storeys whose height nobody knows, with everything whose height counts from their
// floor: rooms, walls, what stands there and the lines that end there. What has a height of its own stays, such as a
// rafter that belongs to such a storey; its sheet is then that of the storey below. Left names the storeys and the stairs
// that lead to them.
func withoutUnknownHeights(g *geometry.Geometry, language string) (rest *geometry.Geometry, left []building.Named, gone []string, lines []lostLine) {
	out := *g
	out.Storeys = nil
	instead := map[string]string{} // for what has a height of its own
	for _, s := range g.Storeys {
		if s.Elevation.Value != nil {
			out.Storeys = append(out.Storeys, s)
			continue
		}
		gone, left = append(gone, s.ID), append(left, s.Named)
		if n := len(out.Storeys); n > 0 {
			instead[s.ID] = out.Storeys[n-1].ID
		}
	}
	if len(gone) == 0 || len(out.Storeys) == 0 {
		return g, nil, nil, nil
	}
	lost := func(storey string) bool { return slices.Contains(gone, storey) }
	out.Rooms = without(g.Rooms, func(r *geometry.Room) bool { return lost(r.Storey) })
	out.Walls = without(g.Walls, func(w *geometry.Wall) bool { return lost(w.Storey) })
	out.Openings = without(g.Openings, func(o *geometry.Opening) bool { return lost(o.Storey) })
	out.Slabs = without(g.Slabs, func(s *geometry.Slab) bool { return lost(s.Storey) })
	floating := g.Floating()
	out.Elements = nil
	for _, e := range g.Elements {
		if lost(e.Storey) {
			if floating.Of(e.ID) != "" {
				continue
			}
			moved := *e
			if e.Room != nil && floating.Of(*e.Room) != "" {
				moved.Room = nil
			}
			if e.On == nil { // what lies in the roof is on no plan of a storey, only in the views
				moved.Storey = cmp.Or(instead[e.Storey], out.Storeys[0].ID)
			}
			e = &moved
		}
		out.Elements = append(out.Elements, e)
	}
	out.Stairs = nil
	for _, s := range g.Stairs {
		if lost(s.From) || lost(s.To) {
			left = append(left, s.Named)
		} else {
			out.Stairs = append(out.Stairs, s)
		}
	}
	in := map[string]string{} // the rooms of devices and of points that a line passes
	for _, y := range g.Systems {
		for _, n := range y.Nodes {
			in[n.ID] = n.Room
		}
	}
	for _, p := range g.Points {
		if p.Room != nil {
			in[p.ID] = *p.Room
		}
	}
	out.Systems = nil
	for _, y := range g.Systems {
		system := *y
		system.Nodes = nil
		for _, n := range y.Nodes {
			if floating.Of(n.ID) != "" {
				continue
			}
			if n.Ground == nil && lost(n.Storey) { // it hangs on the roof
				moved := *n
				moved.Storey = cmp.Or(instead[n.Storey], out.Storeys[0].ID)
				n = &moved
			}
			system.Nodes = append(system.Nodes, n)
		}
		system.Segments = nil
		for _, s := range y.Segments {
			if floors := floating.Along(s); slices.ContainsFunc(floors, func(storey string) bool { return storey != "" }) {
				line := lostLine{segment: s, system: y}
				for _, end := range []string{s.From, s.To} {
					id, _, _ := strings.Cut(end, "/")
					line.rooms = append(line.rooms, in[id])
				}
				for _, p := range s.Points {
					if p != nil {
						line.rooms = append(line.rooms, in[*p])
					}
				}
				lines = append(lines, line)
				system.Length -= s.Length // where it is known
			} else {
				system.Segments = append(system.Segments, s)
			}
		}
		if len(system.Segments) < len(y.Segments) {
			system.Length = plane.R1(system.Length)
		}
		out.Systems = append(out.Systems, &system)
	}
	out.Found, out.FoundUnplaced = nil, slices.Clone(g.FoundUnplaced)
	for _, f := range g.Found {
		line := *f
		line.Points = nil
		for i, p := range f.Points {
			if !lost(p.Storey) {
				point := *p
				point.Joined = p.Joined && i+1 < len(f.Points) && !lost(f.Points[i+1].Storey)
				line.Points = append(line.Points, &point)
				continue
			}
			unplaced := geometry.FoundUnplaced{ID: f.ID, Number: f.Number, Storey: p.Storey, Room: p.Room, RoomName: p.Room}
			for _, r := range g.Rooms {
				if r.ID == p.Room {
					if r.Name != nil {
						unplaced.RoomName = *r.Name
					}
					unplaced.RoomName = cmp.Or(r.Names[language], unplaced.RoomName)
				}
			}
			if !slices.Contains(out.FoundUnplaced, unplaced) {
				out.FoundUnplaced = append(out.FoundUnplaced, unplaced)
			}
		}
		if len(line.Points) > 0 {
			out.Found = append(out.Found, &line)
		}
	}
	return &out, left, gone, lines
}

// lostLine is a line of which at least one place has no known height, so that no drawing shows it inside the house.
type lostLine struct {
	segment *geometry.Segment
	system  *geometry.System // whole
	rooms   []string         // that it starts, passes or ends in
}

// keepOutside puts back what lost lines have outside the house: there the height counts from the ground, and somebody
// who digs has to know.
func (m *Model) keepOutside() {
	if len(m.lines) == 0 {
		return
	}
	house := m.house().Areas()
	for _, x := range m.lines {
		if len(x.segment.Ground) != len(x.segment.Polyline) {
			continue
		}
		part := *x.segment
		part.Points, part.Polyline, part.Ground = nil, nil, nil
		part.Length = part.LengthOutside
		add := func(point *string, at p3, ground *geometry.Ground) {
			part.Points, part.Polyline, part.Ground = append(part.Points, point), append(part.Polyline, at), append(part.Ground, ground)
		}
		// as far as the wall, on the way from a place outside to the next one
		wall := func(from, to int) {
			a, b := x.segment.Polyline[from], x.segment.Polyline[to]
			_, free := line{a.Plan(), b.Plan()}.Split(house)
			if len(free) > 0 && plane.Dist(free[0][0], a.Plan()) < 1 {
				add(nil, free[0][len(free[0])-1].At(a[2]), nil)
			}
		}
		for i, ground := range x.segment.Ground {
			if ground == nil {
				continue
			}
			if i > 0 && x.segment.Ground[i-1] == nil {
				wall(i, i-1)
			}
			add(x.segment.Points[i], x.segment.Polyline[i], ground)
			if i+1 < len(x.segment.Ground) && x.segment.Ground[i+1] == nil {
				wall(i, i+1)
			}
		}
		if len(part.Polyline) < 2 {
			continue
		}
		for _, s := range m.systems {
			if s.ID == x.system.ID {
				s.Segments, s.Length = append(s.Segments, &part), plane.R1(s.Length+part.Length)
			}
		}
	}
}

// linesLeftOut is the note about the lines of a discipline, or in a room, that a drawing cannot show.
func (m *Model) linesLeftOut(concerns func(lostLine) bool) []string {
	var names []string
	for i, x := range m.lines {
		if !concerns(x) || slices.ContainsFunc(m.lines[:i], func(o lostLine) bool { return o.system == x.system && concerns(o) }) {
			continue
		}
		missing, all := 0, 0
		for _, o := range m.lines {
			if o.system == x.system && concerns(o) && m.shows(o.segment.State) {
				missing++
			}
		}
		for _, s := range x.system.Segments {
			if m.shows(s.State) {
				all++
			}
		}
		if missing > 0 {
			names = append(names, m.t.fill("left_out_part", "name", cmp.Or(m.name(x.system.Named), m.typeName(x.system.Type)),
				"count", strconv.Itoa(missing), "total", strconv.Itoa(all)))
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []string{m.t.fill("left_out_lines", "names", strings.Join(names, ", "))}
}

func without[T any](all []T, out func(T) bool) []T { return slices.DeleteFunc(slices.Clone(all), out) }

// leftOut are the notes about what a drawing cannot show because nobody knows how high it is, or where.
func (m *Model) leftOut() []string {
	var flat []building.Named
	for _, s := range m.g.Storeys {
		if m.withoutOutline(s) {
			flat = append(flat, s.Named)
		}
	}
	return append(m.named("left_out", m.left), m.named("left_out_outline", flat)...)
}

func (m *Model) named(note string, left []building.Named) []string {
	var names []string
	for _, n := range left {
		if name := m.name(n); name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []string{m.t.fill(note, "names", strings.Join(names, ", "))}
}

// withoutOutline reports whether somebody began to measure rooms of a storey and none of them has a place yet.
func (m *Model) withoutOutline(s *geometry.Storey) bool {
	return len(s.Outline)+len(s.OutlineParts) == 0 &&
		!slices.ContainsFunc(m.g.Rooms, func(r *geometry.Room) bool { return r.Storey == s.ID }) &&
		!slices.ContainsFunc(m.g.Walls, func(w *geometry.Wall) bool { return w.Storey == s.ID }) &&
		slices.ContainsFunc(m.g.Points, func(p *geometry.Point) bool { return p.Room != nil && p.Storey != nil && *p.Storey == s.ID })
}

// withoutSheet are the found lines on storeys that have no sheet of their own, because nobody knows how high they are.
func (m *Model) withoutSheet() []string {
	var notes []string
	for _, id := range m.gone {
		notes = append(notes, m.lostLines(id, "")...)
	}
	return notes
}

// notShown are the notes of a drawing of the whole building: found lines on storeys that it leaves out, and leftOut.
func (m *Model) notShown() []string {
	notes := m.withoutSheet()
	for _, s := range m.g.Storeys {
		if m.withoutOutline(s) {
			notes = append(notes, m.lostLines(s.ID, "")...)
		}
	}
	return append(notes, m.leftOut()...)
}

// knowledge is how much of a room is known.
type knowledge int

const (
	unmeasured knowledge = iota // nothing was measured, the shape is assumed
	partial                     // something was measured, the rest is taken from a plan or assumed
	certain                     // the corners are determined
)

// knows tells what a room is good for. A door whose place on the wall is missing does not make its room unknown.
func (m *Model) knows(r *geometry.Room) knowledge {
	switch {
	case r.Determined:
		return certain
	case r.Measured != nil:
		return partial
	case m.placed(r.Points) && m.looseEdge(r.Points) && r.Provenance == observation.Plan:
		return certain
	}
	return unmeasured
}

func (m *Model) placed(points []string) bool {
	return !slices.ContainsFunc(points, func(id string) bool { return m.loose[id] })
}

// looseEdge reports whether the place of an opening among these points is missing. When it is not that, something that is
// not determined although all its points are joins parts of the building that nobody has measured towards each other.
func (m *Model) looseEdge(points []string) bool {
	return slices.ContainsFunc(points, func(id string) bool { p := m.point(id); return p == nil || !p.Determined })
}

// stands reports whether the place of a wall is known.
func (m *Model) stands(w *geometry.Wall) bool {
	return w.Determined || m.placed(w.Faces[0].Points) && m.placed(w.Faces[1].Points) && m.looseEnd(w) &&
		len(w.Faces[0].Points)+len(w.Faces[1].Points) > 0 && w.Provenance != observation.Assumed
}

// looseEnd is looseEdge for the ends of the two faces: they decide whether a wall is determined.
func (m *Model) looseEnd(w *geometry.Wall) bool {
	return slices.ContainsFunc(w.Faces[:], func(f geometry.WallFace) bool {
		return len(f.Points) > 0 && m.looseEdge([]string{f.Points[0], f.Points[len(f.Points)-1]})
	})
}

// tapedSides are the sides of a room that were measured.
func (m *Model) tapedSides(r *geometry.Room, all []side) []side {
	if r.Measured == nil || len(r.Points) != len(r.Polygon) {
		return all
	}
	at := func(id string) p2 { return r.Polygon[max(0, slices.Index(r.Points, id))] }
	return slices.DeleteFunc(slices.Clone(all), func(s side) bool {
		return !slices.ContainsFunc(r.Measured.Sides, func(ends [2]string) bool {
			a, b := at(ends[0]), at(ends[1])
			return plane.Dist(a, s.p) < 10 && plane.Dist(b, s.q) < 10 || plane.Dist(a, s.q) < 10 && plane.Dist(b, s.p) < 10
		})
	})
}

func existing[T any](all []T, state func(T) building.State) []T {
	return slices.DeleteFunc(slices.Clone(all), func(x T) bool { return !shown(state(x)) })
}

// check refuses a file whose parts do not fit together: a geometry.json may come from anywhere.
func (m *Model) check() error {
	var problems []error
	missing := func(id string, what i18n.Text) {
		problems = append(problems, fault.New(fault.Geometry, id, "%s", what))
	}
	if len(m.g.Storeys) == 0 {
		missing("geometry.json", i18n.M("has no storeys"))
	}
	for _, s := range m.g.Storeys {
		if s.Elevation.Value == nil {
			missing(s.ID, i18n.M("has no elevation"))
		}
	}
	known := func(id, storey string) {
		if m.storey[storey] == nil {
			missing(id, i18n.M("stands on an unknown storey"))
		}
	}
	for _, r := range m.g.Rooms {
		if known(r.ID, r.Storey); r.Floor == nil || r.Ceiling == nil || r.Area.Value == nil {
			missing(r.ID, i18n.M("has no floor, ceiling or area"))
		}
	}
	for _, w := range m.g.Walls {
		if known(w.ID, w.Storey); len(w.Faces) != 2 || len(w.Faces[0].Line) < 2 || len(w.Faces[1].Line) < 2 {
			missing(w.ID, i18n.M("has no two faces"))
		}
	}
	for _, o := range m.g.Openings {
		if m.wall[o.Wall] == nil || o.Width.Value == nil || o.Height.Value == nil {
			missing(o.ID, i18n.M("has no wall or no size"))
		}
	}
	for _, s := range m.g.Slabs {
		if m.room[s.Room] == nil {
			missing(s.ID, i18n.M("has no room"))
		}
	}
	for _, s := range m.g.Stairs {
		if known(s.ID, s.From); m.storey[s.To] == nil || s.Rise.Value == nil || s.Going.Value == nil || s.Width.Value == nil ||
			len(s.WalkingLine) < 2 {
			missing(s.ID, i18n.M("has no storeys or no size"))
		}
	}
	for _, s := range m.g.Systems {
		for _, n := range s.Nodes {
			if n.Ground == nil { // outside there are no storeys
				known(n.ID, n.Storey)
			}
		}
	}
	return errors.Join(problems...)
}

// fork returns the same model with a Kit of its own, so that several drawings can be made at once.
func (m *Model) fork(ctx context.Context) *Model {
	other := *m
	other.kit, other.today = plane.NewKit(ctx), nil
	return &other
}

// inner is the area inside a ring in space, seen from above.
func (m *Model) inner(r []p3) shape { return m.kit.Inner(plane.PlanRing(r)) }

// closed fills notches narrower than 300 mm.
func (m *Model) closed(s shape) shape { return m.kit.Offset(m.kit.Offset(s, 150), -150) }

// openWells takes the narrow strips between the flights of a stair out of the floor above and the ceiling below.
func (m *Model) openWells() {
	above, below := map[string]shape{}, map[string]shape{}
	for _, s := range m.stairs {
		m.try(cmp.Or(m.name(s.Named), s.ID), func() {
			foot := m.closed(m.kit.Inner(s.Footprint))
			up, down := m.kit.Union(above[s.To], foot), m.kit.Union(below[s.From], foot)
			if m.kit.Err() == nil {
				above[s.To], below[s.From] = up, down
			}
		})
	}
	cut := func(s *geometry.Surface, well shape) *geometry.Surface {
		if well.Empty() {
			return s
		}
		result := *s
		result.Facets = nil
		for _, f := range s.Facets {
			result.Facets = append(result.Facets, m.without(f, well)...)
		}
		return &result
	}
	for i, r := range m.rooms {
		m.try(cmp.Or(m.name(r.Named), r.ID), func() {
			room := *r
			room.Floor, room.Ceiling = cut(r.Floor, above[r.Storey]), cut(r.Ceiling, below[r.Storey])
			if m.kit.Err() == nil {
				m.rooms[i], m.room[r.ID] = &room, &room
			}
		})
	}
	for i, s := range m.slabs {
		if well := above[s.Storey]; !well.Empty() {
			name := s.ID
			if room := m.room[s.Room]; room != nil {
				name = cmp.Or(m.name(room.Named), room.ID)
			}
			m.try(name, func() {
				slab := *s
				slab.Solids = nil
				for _, x := range s.Solids {
					slab.Solids = append(slab.Solids, m.slabWithout(x, well)...)
				}
				if m.kit.Err() == nil {
					m.slabs[i] = &slab
				}
			})
		}
	}
}

func levelRing(r []p3) bool {
	return !slices.ContainsFunc(r, func(p p3) bool { return even(p[2]) != even(r[0][2]) })
}

// without cuts a hole out of a level ring; sloping ones stay as they are.
func (m *Model) without(r []p3, hole shape) [][]p3 {
	k, s := m.kit, m.inner(r)
	if !levelRing(r) || k.Intersection(s, hole).Area() < 100 {
		return [][]p3{r}
	}
	rest := k.Offset(k.Offset(k.Difference(s, hole), -5), 5)
	var result [][]p3
	for _, part := range k.WithoutHoles(rest) {
		if part.Area() > 100 {
			piece := make([]p3, 0, 8)
			for _, p := range part.Outline() {
				piece = append(piece, p.At(r[0][2]))
			}
			result = append(result, piece)
		}
	}
	return result
}

func (m *Model) slabWithout(s geometry.Solid, hole shape) []geometry.Solid {
	for i, p := range s.Bottom {
		if plane.Dist(p.Plan(), s.Top[i].Plan()) > 1 {
			return []geometry.Solid{s}
		}
	}
	if !levelRing(s.Bottom) || !levelRing(s.Top) || m.kit.Intersection(m.inner(s.Bottom), hole).Area() < 100 {
		return []geometry.Solid{s}
	}
	var result []geometry.Solid
	for _, top := range m.without(s.Top, hole) {
		piece := geometry.Solid{Role: s.Role, Top: top}
		for _, p := range top {
			piece.Bottom = append(piece.Bottom, p.Plan().At(s.Bottom[0][2]))
		}
		result = append(result, piece)
	}
	return result
}

// names

func (m *Model) name(n building.Named) string {
	if name := n.Names[m.language]; name != "" {
		return name
	}
	if n.Name != nil {
		return *n.Name
	}
	return ""
}

func (m *Model) typeName(kind string) string {
	names := m.g.Types[kind].Names
	return cmp.Or(names[m.language], names["en"], strings.ReplaceAll(shortType(kind), "_", " "))
}

// shortType is the type without the name of its registry.
func shortType(kind string) string { return kind[strings.LastIndexByte(kind, ':')+1:] }

func (m *Model) materialName(material string) string {
	return cmp.Or(m.g.Materials[material].Names[m.language], material)
}

// symbol is the type that decides how something is drawn.
func (m *Model) symbol(kind string) string { return cmp.Or(m.g.Types[kind].Symbol, kind) }

func (m *Model) glass(kind string) bool { return m.g.Types[kind].Appearance == "glass" }

func (m *Model) pattern(material, function string) string {
	if material == "unknown" {
		return "unknown"
	}
	category := m.g.Materials[material].Category
	if function == "screed" || category == "screed" {
		return "screed"
	}
	return cmp.Or(patternByCategory[category], patternByFunction[function], "unknown")
}

// material is the recorded material of an element, wall or stair.
func material(props map[string]any) string {
	value, _ := props["core.material"].(string)
	return value
}

func value(q geometry.Quantity) float64 { return known(q.Value) }

func known(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// parts of a storey

func on[T any](all []T, storey string, of func(T) string) []T {
	var result []T
	for _, x := range all {
		if of(x) == storey {
			result = append(result, x)
		}
	}
	return result
}

func (m *Model) roomsOn(storey string) []*geometry.Room {
	return on(m.rooms, storey, func(r *geometry.Room) string { return r.Storey })
}

func (m *Model) wallsOn(storey string) []*geometry.Wall {
	return on(m.walls, storey, func(w *geometry.Wall) string { return w.Storey })
}

func (m *Model) openingsOn(storey string) []*geometry.Opening {
	return on(m.openings, storey, func(o *geometry.Opening) string { return o.Storey })
}

func (m *Model) elevation(storey string) float64 { return value(m.storey[storey].Elevation) }

func (m *Model) outlines(s *geometry.Storey) []shape {
	var result []shape
	if len(s.Outline) > 0 {
		result = append(result, m.kit.Inner(s.Outline))
	}
	for _, r := range s.OutlineParts {
		result = append(result, m.kit.Inner(r))
	}
	return result
}

func (m *Model) storeyIDs() []string {
	ids := make([]string, len(m.g.Storeys))
	for i, s := range m.g.Storeys {
		ids[i] = s.ID
	}
	return ids
}

// mainDirection is that of the longest straight outside wall, turned so that it points to the right.
func (m *Model) mainDirection() p2 {
	best, u := 0.0, p2{1, 0}
	for _, s := range m.g.Storeys {
		for _, o := range m.outlines(s) {
			for _, e := range sides(o) {
				if length := even(plane.Dist(e.p, e.q)); length > best {
					best, u = length, plane.Unit(e.p, e.q)
				}
			}
		}
	}
	for range 4 {
		if u[0] > 0.7071 {
			break
		}
		u = plane.Left(u)
	}
	return u
}

// side is one side of an outline.
type side struct{ p, q p2 }

func (s side) length() float64 { return plane.Dist(s.p, s.q) }

func (s side) at(f float64) p2 { return s.p.Add(f, s.q.Sub(s.p)) }

// sides of the first polygon of a shape, counter-clockwise, corners that are none removed.
func sides(s shape) []side {
	const tolerance = 5
	areas := s.Areas()
	if len(areas) == 0 {
		return nil
	}
	r := areas[0][0]
	if simple := (area{r}).Shape().Simplify(tolerance).Areas(); len(simple) > 0 {
		r = simple[0][0]
	}
	result := make([]side, len(r))
	for i, p := range r {
		result[i] = side{p, r[(i+1)%len(r)]}
	}
	return result
}

// walls

// wallLayers are the layers as strips between the two faces; a wall without layers is one strip.
func (m *Model) wallLayers(w *geometry.Wall) []band {
	faces := [2]line{w.Faces[0].Line, w.Faces[1].Line}
	first, last := faces[0][0], faces[0][len(faces[0])-1]
	u, middle := plane.Unit(first, last), plane.Mid(first, last)
	n, reach := plane.Left(u), 1500+plane.Dist(first, last)
	along := func(p p2) float64 { return p.Sub(middle).Dot(u) }
	// how far a face lies from the middle line at a place along the wall; a face may have bends
	crossing := func(face line, t float64) float64 {
		face = slices.Clone(face)
		slices.SortStableFunc(face, func(a, b p2) int { return compare(along(a), along(b)) })
		i := 1
		for i < len(face)-1 && along(face[i]) < t {
			i++
		}
		p, q := face[i-1], face[i]
		if along(q) == along(p) {
			return p.Sub(middle).Dot(n)
		}
		return p.Add((t-along(p))/(along(q)-along(p)), q.Sub(p)).Sub(middle).Dot(n)
	}
	places := []float64{-reach, reach}
	for _, face := range faces {
		for _, p := range face[1 : len(face)-1] {
			places = append(places, plane.R1(along(p)))
		}
	}
	slices.Sort(places)
	places = slices.Compact(places)
	strip := func(from, to float64) shape {
		var r ring
		for k, f := range []float64{from, to} {
			for i := range places {
				if k == 1 {
					i = len(places) - 1 - i
				}
				t := places[i]
				d0, d1 := crossing(faces[0], t), crossing(faces[1], t)
				r = append(r, middle.Add(t, u).Add(d0+(d1-d0)*f, n))
			}
		}
		return m.kit.Inner(r)
	}
	layers := w.Layers
	if len(layers) == 0 {
		layers = []geometry.WallLayer{*wholeWall(w)}
	}
	sum, open := 0.0, 0.0
	for _, x := range layers {
		if sum += value(x.Thickness); x.Thickness.Value == nil {
			open++
		}
	}
	total := sum
	if open > 0 {
		total = max(cmp.Or(w.Thickness.Mean, sum), sum+open)
	}
	var result []band
	at := 0.0
	for i := range layers {
		x := &layers[i]
		size := value(x.Thickness)
		if x.Thickness.Value == nil {
			size = (total - sum) / open
		}
		end := at + size/cmp.Or(total, 1)
		from, to := at, end
		// the outer strips reach a little beyond the faces, so that rounding leaves no gap
		if i == 0 {
			from -= 0.02
		}
		if i == len(layers)-1 {
			to += 0.02
		}
		result = append(result, band{x, strip(from, to), at, end})
		at = end
	}
	return result
}

// wholeWall is the only layer of a wall of which no layers are known.
func wholeWall(w *geometry.Wall) *geometry.WallLayer {
	return &geometry.WallLayer{ID: "whole", Function: "structure", Material: material(w.Props)}
}

// mainLayer stands for the wall when single layers are too thin to draw, or could not be computed.
func (m *Model) mainLayer(w *geometry.Wall) *geometry.WallLayer {
	rank := func(b band) int {
		if i := slices.Index([]string{"structure", "infill", "insulation"}, b.layer.Function); i >= 0 {
			return i
		}
		return 3
	}
	if len(m.layers[w.ID]) == 0 {
		return wholeWall(w)
	}
	return slices.MinFunc(m.layers[w.ID], func(a, b band) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), compare(plane.Round(a.start-a.end, 6), plane.Round(b.start-b.end, 6)))
	}).layer
}

type layerPart struct {
	layer *geometry.WallLayer
	area  shape
}

// split returns the layers of a cut piece of a wall. In an outside corner the layers of both walls run round the
// corner.
func (m *Model) split(w *geometry.Wall, piece shape, junction bool) []layerPart {
	k, bands := m.kit, m.layers[w.ID]
	var partner *geometry.Wall
	if junction {
		partner = m.cornerPartner(w, piece)
	}
	result := make([]layerPart, len(bands))
	if partner == nil {
		for i, b := range bands {
			result[i] = layerPart{b.layer, k.Intersection(piece, b.area)}
		}
		return result
	}
	others := m.layers[partner.ID]
	var before, here, there shape
	for i, b := range bands {
		reach := piece
		here = k.Union(here, b.area)
		if i < len(others) {
			there = k.Union(there, others[i].area)
		}
		if i < len(bands)-1 {
			reach = k.Intersection(piece, k.Intersection(here, there))
		}
		result[i] = layerPart{b.layer, k.Difference(reach, before)}
		before = k.Union(before, reach)
	}
	return result
}

func along(w *geometry.Wall) p2 {
	l := w.Faces[0].Line
	return plane.Unit(l[0], l[len(l)-1])
}

func sameText(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

func (m *Model) cornerPartner(w *geometry.Wall, piece shape) *geometry.Wall {
	if !w.External {
		return nil
	}
	u := along(w)
	for _, other := range m.wallsOn(w.Storey) {
		if other == w || !other.External || !sameText(other.BuildUp, w.BuildUp) || math.Abs(u.Dot(along(other))) > 0.5 {
			continue
		}
		for _, s := range other.Solids {
			if s.Role != "junction" && m.inner(s.Bottom).Gap(piece) < 2 {
				return other
			}
		}
	}
	return nil
}

// rooms

// floorLevel is the mean height of the finished floor.
func (m *Model) floorLevel(r *geometry.Room) (float64, bool) {
	sum, n := 0.0, 0
	for _, f := range r.Floor.Facets {
		for _, p := range f {
			sum += p[2]
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// rawLevel is the top of the raw slab, when the layers on it are known and the same in all rooms.
func (m *Model) rawLevel(s *geometry.Storey) (float64, bool) {
	if s.RawElevation != nil {
		return known(s.RawElevation.Value), s.RawElevation.Value != nil
	}
	depth := -1.0
	for _, r := range m.roomsOn(s.ID) {
		if r.Floor.Kind == "none" {
			continue
		}
		sum, layers := 0.0, 0
		for _, x := range r.Floor.Layers {
			if !shown(x.State) || x.Drop != nil {
				continue
			}
			layers++
			if x.Function == "structure" || x.Function == "joists" { // how thick it is does not matter here
				continue
			}
			if x.Thickness.Value == nil {
				return 0, false
			}
			sum += value(x.Thickness)
		}
		if layers == 0 || depth >= 0 && depth != sum {
			return 0, false
		}
		depth = sum
	}
	if depth <= 0 {
		return 0, false
	}
	return value(s.Elevation) - depth, true
}

func (m *Model) finish(r *geometry.Room) string {
	for _, x := range r.Floor.Layers {
		if x.Function == "finish" && shown(x.State) {
			return m.materialName(x.Material)
		}
	}
	return ""
}

// drop is how far an existing suspended ceiling hangs below the measured ceiling.
func drop(r *geometry.Room) float64 {
	result := 0.0
	for _, x := range r.Ceiling.Layers {
		if x.Drop != nil && shown(x.State) {
			result = max(result, value(*x.Drop))
		}
	}
	return result
}

// quality

// quality is what the rounding of a dimension depends on.
type quality struct {
	provenance observation.Provenance
	sigma      float64
}

func of(q geometry.Quantity) quality { return quality{q.Provenance, known(q.Sigma)} }

func ofClear(h geometry.ClearHeight) quality { return quality{h.Provenance, known(h.Sigma)} }

func ofElement(e *geometry.Element) quality { return quality{e.Provenance, known(e.Sigma)} }

// step is the rounding in mm of a dimension that depends on these parts: 5 for measured ones, 10 for the rest.
func step(parts ...quality) float64 {
	for _, x := range parts {
		if x.provenance != observation.Survey || x.sigma > rough {
			return 10
		}
	}
	return 5
}

// accuracy is the position of the corners, 95 %: two standard deviations of the least certain point, rounded up to
// 5 mm.
func (m *Model) accuracy(storeys []string) (float64, bool) {
	worst, found := 0.0, false
	for _, p := range m.g.Points {
		if p.Storey != nil && slices.Contains(storeys, *p.Storey) && p.Room != nil && *p.Room != "" && p.Determined &&
			p.SigmaXY != nil {
			worst, found = max(worst, *p.SigmaXY), true
		}
	}
	return math.Ceil(settled(2*worst/5)) * 5, found
}

// roomAccuracy is the length of a side of a room, 95 %, least certain room, rounded up to 5 mm. The area tells it: an
// error of s in both sides a and b of a room changes the area by s times the root of a² + b².
func (m *Model) roomAccuracy(storeys []string) (float64, bool) {
	worst, found := 0.0, false
	for _, r := range m.rooms {
		s, sigma := m.kit.Inner(r.Polygon), known(r.Area.Sigma)
		if !slices.Contains(storeys, r.Storey) || m.knows(r) != certain || sigma == 0 || s.Area() == 0 {
			continue
		}
		perimeter := 0.0
		for _, o := range s.Rings() {
			perimeter += o.Perimeter()
		}
		diagonal := math.Sqrt(max(perimeter*perimeter/4-2*s.Area(), s.Area()))
		worst, found = max(worst, sigma*1e6/diagonal), true
	}
	return math.Ceil(settled(2*worst/5)) * 5, found
}
