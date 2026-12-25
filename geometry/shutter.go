package geometry

import (
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// What is recorded about a shutter or a blind outside. The kind is the oldest of these properties: a building that only
// has it stays as it was.
const (
	ShutterKey       = "core.shutter"
	ShutterBoxKey    = "core.shutter_box"
	ShutterAccessKey = "core.shutter_access"
	ShutterDriveKey  = "core.shutter_drive"
	ShutterSideKey   = "core.shutter_side"
	ShutterStateKey  = "core.shutter_state"

	// What somebody knows about the motor and its cable, in their words. Nothing is computed from it or checked.
	ShutterMotorKey     = "core.shutter_motor"
	ShutterCableKey     = "core.shutter_cable"
	ShutterMotorFromKey = "core.shutter_motor_from" // where both come from

	// ShutterMotorType is the motor of a shutter as a device; ShutterMotorOf is its property with the id of the window.
	ShutterMotorType = "elec:shutter_motor"
	ShutterMotorOf   = "elec.shutter"
)

// WayNotDrawn is the property of a line that is straight only because nobody has said yet where it goes.
const WayNotDrawn = "core.way_not_drawn"

// ShutterMeasures are the parameters of dimension observations about a shutter, in the order in which people take them.
// The measures of the opening are taken outside, from wall to wall; those inside never stand in for them.
var ShutterMeasures = []string{
	"outside_width_top", "outside_width_mid", "outside_width_bottom", "outside_height_left", "outside_height_right",
	"reveal_depth_outside", "room_above", "room_left", "room_right", "shutter_box_height", "shutter_box_depth", "shutter_box_width",
}

// BoxMeasures are those of the box. Leaves have none.
var BoxMeasures = ShutterMeasures[9:]

// Shutter is a shutter or a blind outside a window. An empty text was not recorded.
type Shutter struct {
	Kind   string         `json:"kind"`
	Box    string         `json:"box,omitempty"` // where the box sits
	Access string         `json:"access,omitempty"`
	Drive  string         `json:"drive,omitempty"`
	Side   string         `json:"side,omitempty"` // seen from inside
	State  building.State `json:"state"`
	// Measures are those of ShutterMeasures that are known.
	Measures map[string]Quantity `json:"measures"`
	// Rows are the observations they are taken from.
	Rows map[string]*observation.Observation `json:"-"`
	// Curtain covers the opening when it is closed: lower left, lower right, upper right, upper left on the outer face.
	Curtain  []Point3 `json:"curtain,omitempty"`
	BoxSolid *Solid   `json:"box_solid,omitempty"`
	// Assumed says what of the drawing nobody has measured: curtain_place, box_place, box_width.
	Assumed []string `json:"assumed,omitempty"`
}

// HasBox reports whether a kind of shutter rolls or folds up into a box, and so has a drive.
func (s *Shutter) HasBox() bool {
	return slices.Contains([]string{"roller", "blind", "screen"}, s.Kind)
}

// HasLeaves reports whether it is made of leaves that need room beside the window.
func (s *Shutter) HasLeaves() bool { return s.Kind == "hinged" || s.Kind == "sliding" }

// Wanted are the measures somebody needs: of what is there the box, of what is planned the opening outside and the room
// for it. They are measures of a wall and say nothing about a roof window.
func (s *Shutter) Wanted() []string {
	opening := ShutterMeasures[:5]
	box := []string{"shutter_box_height", "shutter_box_depth"}
	switch {
	case s.HasLeaves() && s.State == building.Planned:
		return slices.Concat(opening, []string{"reveal_depth_outside", "room_above", "room_left", "room_right"})
	case !s.HasBox():
		return nil
	case s.State != building.Planned:
		return box
	}
	switch s.Box {
	case "on_wall":
		return slices.Concat(opening, []string{"room_above"})
	case "in_reveal":
		return slices.Concat(opening, []string{"reveal_depth_outside"})
	case "on_frame":
		return opening
	case "in_wall", "in_room":
		return slices.Concat(opening, box)
	}
	return slices.Concat(opening, []string{"reveal_depth_outside", "room_above"})
}

// Shutters are those of all windows and doors by their id. A window without an entry has none, or nobody recorded it:
// its property says which.
func Shutters(b *building.Building) map[string]*Shutter {
	m, result := newModel(b), map[string]*Shutter{}
	for _, s := range b.Storeys {
		for _, o := range s.Openings {
			if x := m.shutter(o.ID, o.Props, o.State.Or()); x != nil {
				result[o.ID] = x
			}
		}
	}
	for _, e := range b.Elements {
		if e.Type == RoofWindowType {
			if x := m.shutter(e.ID, e.Props, e.State.Or()); x != nil {
				result[e.ID] = x
			}
		}
	}
	return result
}

func (m *model) shutter(id string, props map[string]any, state building.State) *Shutter {
	said := func(key string) string { text, _ := props[key].(string); return text }
	s := &Shutter{Kind: said(ShutterKey), Box: said(ShutterBoxKey), Access: said(ShutterAccessKey), Drive: said(ShutterDriveKey),
		Side: said(ShutterSideKey), State: building.Existing, Measures: map[string]Quantity{}, Rows: map[string]*observation.Observation{}}
	if s.Kind == "" || s.Kind == "none" {
		return nil
	}
	if s.Kind == "roller_electric" { // kind and drive in one word, from before there was a drive
		s.Kind = "roller"
		if s.Drive == "" {
			s.Drive = "motor"
		}
	}
	if state != building.Existing {
		s.State = state
	} else if said(ShutterStateKey) == string(building.Planned) {
		s.State = building.Planned
	}
	for _, param := range ShutterMeasures {
		if !s.HasBox() && slices.Contains(BoxMeasures, param) {
			continue // of the shutter that was there before
		}
		// never a mean: somebody orders by the number that was measured
		if o := observation.Counts(m.dims[[2]string{id, param}]); o != nil {
			s.Measures[param], s.Rows[param] = quantity(o.Value.Number(), o.Sigma, o.Provenance()), o
		}
	}
	return s
}

// hang draws the shutter of an opening in an outer wall. Without the size of the opening there is nothing to draw, and
// without the height and depth of the box there is no box.
func (s *Shutter) hang(w *work, o *Opening) {
	inner, outer := o.QuadInside, o.QuadOutside
	switch {
	case !o.Determined || o.Rooms[0] != nil && o.Rooms[1] != nil:
		return
	case o.Rooms[0] == nil:
		inner, outer = outer, inner
	}
	if s.HasBox() || s.HasLeaves() {
		s.Curtain, s.Assumed = outer[:], []string{"curtain_place"}
	}
	height, tall := s.Measures["shutter_box_height"]
	depth, deep := s.Measures["shutter_box_depth"]
	if !s.HasBox() || s.Box == "" || !tall || !deep {
		return
	}
	left, right := outer[3].Plan(), outer[2].Plan()
	u := plane.Unit(left, right)
	out := plane.Left(u)
	through := inner[3].Plan().Sub(left).Dot(out) // from the outer face to the inner one: negative, as out points outside
	if through > 0 {
		out, through = Point2{-out[0], -out[1]}, -through
	}
	s.Assumed = append(s.Assumed, "box_place")
	if width, ok := s.Measures["shutter_box_width"]; ok {
		half := (width.number() - plane.Dist(left, right)) / 2
		left, right = left.Add(-half, u), right.Add(half, u)
	} else {
		s.Assumed = append(s.Assumed, "box_width")
	}
	low := max(outer[2][2], outer[3][2])
	near := 0.0 // how far its outer side stands before the outer face
	switch s.Box {
	case "on_wall":
		near = depth.number()
	case "in_reveal":
		low = min(outer[2][2], outer[3][2]) - height.number()
	case "in_insulation":
	case "in_room":
		near = through
	default: // in the wall or on the frame: in the middle, or at the side it opens to
		switch s.Access {
		case "inside":
			near = through + depth.number()
		case "outside":
		default:
			near = (through + depth.number()) / 2
		}
	}
	ring := []Point2{left.Add(near-depth.number(), out), right.Add(near-depth.number(), out), right.Add(near, out), left.Add(near, out)}
	if plane.Ring(ring).DoubleArea() < 0 {
		slices.Reverse(ring)
	}
	bottom, top := make([]Point3, 4), make([]Point3, 4)
	for i, p := range ring {
		bottom[i], top[i] = p.At(low), p.At(low+height.number())
	}
	solid := w.prism("body", bottom, top)
	s.BoxSolid = &solid
}

// hasShutters reports whether the file has any.
func (g *Geometry) hasShutters() bool {
	return slices.ContainsFunc(g.Openings, func(o *Opening) bool { return o.Shutter != nil }) ||
		slices.ContainsFunc(g.Elements, func(e *Element) bool { return e.Shutter != nil })
}
