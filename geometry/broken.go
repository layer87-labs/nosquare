package geometry

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Rules of what could not be computed. The building opens without it, and check and the 3D view say so.
const (
	NotComputed      = "not_computed"       // an object, which is not there
	RoomIncomplete   = "room_incomplete"    // the floor, the ceiling, the slab or the exact area of a room
	ClosingsMissing  = "roof_closings_lost" // what closes the gaps below a roof
	EavesNotCut      = "eaves_not_cut"      // of a roof: they end square
	LookMissing      = "roof_look_lost"     // the level box below an eaves of a roof; it is a look only, see OnlyLook
	JunctionsMissing = "wall_ends_lost"     // of a storey: what fills the places where its walls and slabs meet
	DetailMissing    = "detail_missing"     // the glass of a door, or what is said about steps and the usual measures of an object
	WholeIncomplete  = "whole_incomplete"   // of the building or its plot: what follows from everything together, as its extent
	ShapeSimplified  = "shape_simplified"   // of something on a roof: solar panels keep clear of more than it takes up
)

// StepLost is the rule of a whole step of the computation, such as all solar panels. It takes a defect of the program
// between the parts to get there.
const StepLost = "step_lost"

const (
	linesStep = "lines and devices"
	looksStep = "look of the roofs"
)

// Steps that others have to know, see Broken.Step.
const (
	OutlinesStep = "outlines of the storeys"
	RoofsStep    = "roofs and stairs"
	AroundStep   = "houses and trees around"
	PlotStep     = "points of the plot" // without them nothing on the plot has a place
)

// GoneWith is the rule of what could be computed but belongs to something that could not be, as a window to its wall.
const GoneWith = "gone_with"

// Broken is something that could not be computed.
type Broken struct {
	ID string `json:"id"`
	building.Named
	Type   string `json:"type,omitempty"`
	Rule   string `json:"rule"`
	Reason string `json:"reason"`         // what the program ran into, in English, for a report
	With   string `json:"with,omitempty"` // of something that is only missing because this could not be computed
	Step   string `json:"step,omitempty"` // of the building: which of its steps is missing

	said i18n.Text
}

// Said is the Reason for a sentence around it, which gives it a language. One that was read from a file is in English.
func (x *Broken) Said() i18n.Text {
	if x.said.Format != "" {
		return x.said
	}
	return i18n.M("%s", x.Reason)
}

// OnlyLook reports whether it is something that is only looked at in 3D: no quantity, drawing, IFC file or estimate needs it.
func (x *Broken) OnlyLook() bool { return x.Rule == LookMissing || x.Step == looksStep }

// Incomplete says that parts are missing because they could not be computed, for everything that counts, draws or
// estimates with this geometry. It is empty when nothing is, or only something of its look.
func (g *Geometry) Incomplete(lang string) string {
	const most = 4
	var names []string
	for _, x := range g.Broken {
		if x.OnlyLook() {
			continue
		}
		name := x.ID
		if own, ok := x.Names[i18n.Language(lang)]; ok {
			name = own
		} else if x.Name != nil {
			name = *x.Name
		}
		if x.Step != "" {
			name = i18n.T(lang, x.Step)
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	switch n := len(names); {
	case n == 0:
		return ""
	case n > most:
		names = append(names[:most-1], i18n.T(lang, "%d more", n-most+1))
	}
	return i18n.T(lang, "Not everything could be computed. What is shown and counted here lacks all or a part of: %s. The check says why.", strings.Join(names, ", "))
}

// Lacks reports whether a whole step could not be computed.
func (g *Geometry) Lacks(step string) bool {
	return slices.ContainsFunc(g.Broken, func(x *Broken) bool { return x.Step == step })
}

// mark is how far a building was when a part of it began.
type mark struct {
	out                Geometry
	site               Site
	solids, undersides int
	spans              map[string][]hole
	leaning            map[string][]leaningFace
	recesses           map[string]*niche
	slabCuts           map[string][]plane.Shape
	sunk               map[string][]underside
}

func (w *work) mark() mark {
	m := mark{
		out: *w.out, solids: w.solids, undersides: len(w.undersides),
		spans: maps.Clone(w.spans), leaning: maps.Clone(w.leaning), recesses: maps.Clone(w.recesses), slabCuts: maps.Clone(w.slabCuts), sunk: maps.Clone(w.sunk),
	}
	if w.out.Site != nil {
		m.site = *w.out.Site
	}
	return m
}

// back takes everything away again that was added since, wherever it was put, except what is said to be missing.
func (w *work) back(m mark) {
	if m.out.Broken = w.out.Broken; m.out.Site != nil {
		*m.out.Site = m.site
	}
	m.out.Objects = w.out.Objects // their names are given once; those that nothing has are left out at the end
	*w.out = m.out
	w.solids, w.undersides = m.solids, w.undersides[:m.undersides]
	w.spans, w.leaning, w.recesses, w.slabCuts, w.sunk = m.spans, m.leaning, m.recesses, m.slabCuts, m.sunk
}

// part builds something without which the rest still stands. When it cannot be computed, that is reported for the object,
// and all that it has added to the building is taken back. Input that is wrong still ends the whole.
func (w *work) part(rule, id string, build func()) bool {
	before := w.mark()
	if err := w.Try(func() {
		if build(); w.options.spoil != nil {
			w.options.spoil(w.Kit, rule, id)
		}
	}); err != nil {
		w.back(before)
		w.lose(rule, id, err)
		return false
	}
	return w.Err() == nil
}

// addition is a part that no house needs. It ends nothing either when it needs too many solids or lies too far away.
func (w *work) addition(rule, id string, build func()) bool {
	defer func(before bool) { w.Extra = before }(w.Extra)
	w.Extra = true
	return w.part(rule, id, build)
}

// step does one of the steps in which the parts are built. Parts guard themselves; what happens between them costs the whole
// step, so that nothing half done is left.
func (w *work) step(name string, do func()) bool {
	before := w.mark()
	outlines, rings, floors, ceilings, voids := maps.Clone(w.outlines), maps.Clone(w.rings), maps.Clone(w.floors), maps.Clone(w.ceilings), maps.Clone(w.voids)
	if err := w.Try(func() {
		if do(); w.options.spoil != nil {
			w.options.spoil(w.Kit, StepLost, name)
		}
	}); err != nil {
		w.back(before)
		w.outlines, w.rings, w.floors, w.ceilings, w.voids = outlines, rings, floors, ceilings, voids
		w.lose(StepLost, w.b.Info.ID, err)
		w.out.Broken[len(w.out.Broken)-1].Step = name
		return false
	}
	return true
}

// guarded is a step that looks at everything together after the parts were built. The house stands without what it adds.
func (w *work) guarded(id string, step func()) {
	w.At(id)
	w.addition(WholeIncomplete, id, step)
}

func (w *work) lose(rule, id string, err error) {
	if slices.ContainsFunc(w.out.Broken, func(x *Broken) bool { return x.ID == id && x.Rule == rule && rule != StepLost }) {
		return
	}
	said := i18n.M("%s", err.Error())
	if known := new(fault.Error); errors.As(err, &known) {
		said = known.Text()
	}
	x := &Broken{ID: id, Rule: rule, Reason: said.In("en"), said: said}
	x.Named, x.Type = w.called(id)
	w.out.Broken = append(w.out.Broken, x)
	w.skip(id, rule, id)
}

// called is the name and the type of an object.
func (w *work) called(id string) (building.Named, string) {
	if id == w.b.Info.ID {
		return w.b.Info.Named, ""
	}
	if w.b.Plot != nil && id == w.b.Plot.ID {
		return w.b.Plot.Named, ""
	}
	if e := w.b.Element(id); e != nil {
		return e.Named, e.Type
	}
	if r := w.b.Room(id); r != nil {
		return r.Named, r.Type
	}
	if n := w.b.Node(id); n != nil {
		return n.Named, n.Type
	}
	if s := w.b.Segment(id); s != nil {
		return s.Named, s.Type
	}
	for _, s := range w.b.Storeys {
		if s.ID == id {
			return s.Named, ""
		}
		for _, x := range s.Walls {
			if x.ID == id {
				return x.Named, x.Type
			}
		}
		for _, o := range s.Openings {
			if o.ID == id {
				return o.Named, o.Type
			}
		}
	}
	if w.b.Plot != nil {
		for _, e := range w.b.Plot.Elements {
			if e.ID == id {
				return e.Named, e.Type
			}
		}
	}
	return building.Named{}, ""
}

// convex takes a solid apart, see plane.Kit. One that cannot be is taken as a whole, and that is reported for its object.
func (w *work) convex(id string, s Solid) []plane.Convex {
	bodies, exact := w.Convex(s.Bottom, s.Top)
	if !exact {
		w.lose(ShapeSimplified, id, fault.New(fault.Geometry, id, "the outline of a solid cannot be cut into triangles"))
	}
	return bodies
}

// present are the ids of everything that has a place in the building.
func (g *Geometry) present() map[string]bool {
	there := map[string]bool{}
	for _, x := range g.Walls {
		there[x.ID] = true
	}
	for _, x := range g.Openings {
		there[x.ID] = true
	}
	for _, x := range g.Roofs {
		there[x.ID] = true
	}
	for _, x := range g.Stairs {
		there[x.ID] = true
	}
	for _, x := range g.Elements {
		there[x.ID] = true
	}
	for _, x := range g.SlabOpenings {
		there[x.ID] = true
	}
	for _, x := range g.Solar {
		there[x.ID] = true
	}
	for _, s := range g.Systems {
		for _, x := range s.Nodes {
			there[x.ID] = true
		}
		for _, x := range s.Segments {
			there[x.ID] = true
		}
	}
	return there
}

// goneToo names what is missing only because something it belongs to could not be computed: the windows of a wall, the
// panels on a roof, the lines to a device. It also leaves out shapes of objects that nothing has any more.
func (w *work) goneToo() {
	if len(w.out.Broken) == 0 {
		return
	}
	there := w.out.present()
	lost := func(id string) bool {
		return id != "" && !there[id] && slices.ContainsFunc(w.out.Broken, func(x *Broken) bool { return x.ID == id && (x.Rule == NotComputed || x.Rule == GoneWith) })
	}
	more := true
	gone := func(id string, state building.State, with ...string) {
		if i := slices.IndexFunc(with, lost); i >= 0 && !there[id] && !lost(id) && state != building.Removed {
			x := &Broken{ID: id, Rule: GoneWith, With: with[i], Reason: "belongs to " + with[i]}
			x.Named, x.Type = w.called(id)
			w.out.Broken = append(w.out.Broken, x)
			// what was said about its place only followed from that
			w.skipped = slices.DeleteFunc(w.skipped, func(s Skipped) bool { return s.ID == id })
			w.skip(id, GoneWith, id)
			more = true
		}
	}
	var roofs []string
	for _, e := range w.b.Elements {
		if len(e.Planes) > 0 {
			roofs = append(roofs, e.ID)
		}
	}
	for more {
		more = false
		for _, s := range w.b.Storeys {
			for _, o := range s.Openings {
				gone(o.ID, o.State, o.Host)
			}
		}
		for _, e := range w.b.Elements {
			with := []string{e.Over, e.Around}
			if e.Panels != nil {
				with = append(with, e.Panels.Roof)
			}
			if p := e.Placement; p != nil {
				with = append(with, p.Host.Element)
				if e.Type == NicheType {
					with = append(with, w.wallsAt(p.Host.Edge)...)
				}
			}
			if e.Type == RoofWindowType || len(e.Line) > 0 || len(e.Run) > 0 { // which roof it lies in follows from its place
				with = append(with, roofs...)
			}
			gone(e.ID, e.State, with...)
		}
		for _, s := range w.b.Systems {
			for _, n := range s.Nodes {
				if n.Placement != nil {
					gone(n.ID, n.State, n.Placement.Host.Element)
				}
			}
			for _, g := range s.Segments {
				from, _, _ := strings.Cut(g.From, "/")
				to, _, _ := strings.Cut(g.To, "/")
				gone(g.ID, g.State, from, to)
			}
		}
	}
	for _, s := range w.out.Systems { // a lamp keeps its place without the beam it hangs on
		for _, n := range s.Nodes {
			if n.Element != nil && !there[*n.Element] {
				n.Element = nil
			}
		}
	}
	for _, s := range w.out.Systems { // and a gutter its place without the roof above it
		for _, g := range s.Segments {
			if g.Catchment != nil && !there[g.Catchment.Roof] {
				g.Catchment = nil
			}
		}
	}
	used := map[string]bool{}
	for _, e := range w.out.Elements {
		used[e.Object] = true
	}
	if w.out.Site != nil {
		for _, o := range w.out.Site.Objects {
			used[o.Object] = true
		}
	}
	maps.DeleteFunc(w.out.Objects, func(key string, _ *ObjectShape) bool { return !used[key] })
}

// wallsAt are the walls of which one face runs between two corners of a room.
func (w *work) wallsAt(edge []string) (ids []string) {
	for _, s := range w.b.Storeys {
		for _, x := range s.Walls {
			if slices.ContainsFunc(x.Faces, func(f building.Face) bool {
				return len(edge) == 2 && slices.Contains(f.Edge[:], edge[0]) && slices.Contains(f.Edge[:], edge[1])
			}) {
				ids = append(ids, x.ID)
			}
		}
	}
	return ids
}
