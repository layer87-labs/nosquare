package geometry

import (
	"errors"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Rules of what could not be computed. The building opens without it, and check and the 3D view say so.
const (
	NotComputed      = "not_computed"       // an object, which is not there
	RoomIncomplete   = "room_incomplete"    // the floor, the ceiling, the slab or the exact area of a room
	ClosingsMissing  = "roof_closings_lost" // what closes the gaps below a roof
	EavesNotCut      = "eaves_not_cut"      // of a roof: they end square
	JunctionsMissing = "wall_ends_lost"     // of a storey: what fills the places where its walls and slabs meet
	DetailMissing    = "detail_missing"     // the glass of a door, or what is said about steps and the usual measures of an object
	ShapeSimplified  = "shape_simplified"   // of something on a roof: solar panels keep clear of more than it takes up
)

// Broken is something that could not be computed.
type Broken struct {
	ID string `json:"id"`
	building.Named
	Type   string `json:"type,omitempty"`
	Rule   string `json:"rule"`
	Reason string `json:"reason"` // what the program ran into, in English, for a report
}

// part builds something without which the rest still stands. When it cannot be computed, that is reported for the object,
// and the caller drops what is unfinished. Input that is wrong still ends the whole.
func (w *work) part(rule, id string, build func()) bool {
	solids := w.solids
	if err := w.Try(func() {
		if build(); w.options.spoil != nil {
			w.options.spoil(w.Kit, rule, id)
		}
	}); err != nil {
		w.solids = solids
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

func (w *work) lose(rule, id string, err error) {
	if slices.ContainsFunc(w.out.Broken, func(x *Broken) bool { return x.ID == id && x.Rule == rule }) {
		return
	}
	reason := err.Error()
	if known := new(fault.Error); errors.As(err, &known) {
		reason = known.Message
	}
	x := &Broken{ID: id, Rule: rule, Reason: reason}
	x.Named, x.Type = w.called(id)
	w.out.Broken = append(w.out.Broken, x)
	w.skip(id, rule, id)
}

// called is the name and the type of an object.
func (w *work) called(id string) (building.Named, string) {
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
