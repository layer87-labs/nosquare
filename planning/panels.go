package planning

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
)

// A size of panel that many makers have, as a suggestion for somebody who has not chosen one. Nothing takes it by itself.
const (
	UsualWidth  = 1134.0 // mm
	UsualLength = 1762.0
	UsualPower  = 440.0 // W
)

// What is kept free when nobody says otherwise, in mm.
const (
	UsualGap       = 20.0
	UsualEdge      = 300.0
	UsualClearance = 200.0
)

// PanelsNote is shown wherever planned solar panels are.
const PanelsNote = "The panels only show what fits on the roof. The structure, the fixing, wind and snow loads and the electrical design have not been looked at: have a professional check them."

// Panels is one field of solar panels on one plane of a roof. The panels find their places themselves.
type Panels struct {
	ID        string   `json:"id,omitempty" jsonschema:"a planned field to change; what is left out stays. Empty: a new one"`
	Name      string   `json:"name,omitempty"`
	Roof      string   `json:"roof,omitempty" jsonschema:"id of the roof, as read_plan lists it under roofs; needed for a new field"`
	Plane     string   `json:"plane,omitempty" jsonschema:"id of the plane of this roof; needed for a new field"`
	Width     *float64 `json:"width,omitempty" jsonschema:"mm, the short side of a panel; needed for a new field; many panels have 1134, the data sheet has the size"`
	Length    *float64 `json:"length,omitempty" jsonschema:"mm, the long side of a panel; needed for a new field; many panels have 1762, the data sheet has the size"`
	Power     *float64 `json:"power,omitempty" jsonschema:"W of one panel, when the person knows it"`
	Yield     *float64 `json:"yield,omitempty" jsonschema:"kWh a year that 1 kWp gives on this side of the roof, when the person has a number for their area; empty: no yield is computed"`
	Upright   *bool    `json:"upright,omitempty" jsonschema:"true, the default: the long side goes up the roof; false: along it"`
	Gap       *float64 `json:"gap,omitempty" jsonschema:"mm between two panels, default 20"`
	Edge      *float64 `json:"edge,omitempty" jsonschema:"mm to the edges of the roof, default 300"`
	Clearance *float64 `json:"clearance,omitempty" jsonschema:"mm around roof windows, chimneys and dormers, default 200"`
	TakeAway  [][2]int `json:"take_away,omitempty" jsonschema:"panels to leave out, each as row up the roof and column to the right, as read_plan has them"`
	PutBack   [][2]int `json:"put_back,omitempty" jsonschema:"places left out before that get their panel again"`
	Move      *Move    `json:"move,omitempty" jsonschema:"moves single panels. From then on all planned panels on this side of the roof keep their places, those of other fields too, also when something else on the roof changes"`
	Straight  bool     `json:"straight,omitempty" jsonschema:"lay all planned panels on this side of the roof in straight rows again after some were moved, those of other fields too. Changing the side, the size or a distance does the same for this field alone"`
	Clear     []string `json:"clear,omitempty" jsonschema:"name, power or yield to empty"`
}

// Move is how far single panels are moved on their side of the roof.
type Move struct {
	Panels [][2]int `json:"panels" jsonschema:"the panels to move together, each as row and column, as read_plan has them"`
	Right  float64  `json:"right,omitempty" jsonschema:"mm to the right for somebody who looks at this side; negative: to the left"`
	Up     float64  `json:"up,omitempty" jsonschema:"mm up the roof; negative: down"`
}

const maxMoved = 300 // panels at a time

func (e *editor) findField(id string) (string, *canon.Node, error) {
	for _, name := range e.names("model/", ".yaml") {
		root, err := e.root(name)
		if err != nil {
			return "", nil, err
		}
		for _, x := range items(root, "elements") {
			if text(x, "id") == id {
				return name, x, nil
			}
		}
	}
	return "", nil, fault.New(fault.Ref, id, "there are no planned solar panels of this id")
}

const plannedPanels = "model/elements/planned-panels.yaml"

func (e *editor) panels(p *Panels, done *Done) error {
	if err := e.checkName(p.Name); err != nil {
		return err
	}
	now := building.Panels{Upright: true, Gap: UsualGap, Edge: UsualEdge, Clearance: UsualClearance}
	var object *canon.Node
	var file string
	if p.ID != "" {
		old := e.b.Element(p.ID)
		if old == nil || old.Panels == nil || old.State != building.Planned {
			return fault.New(fault.Ref, p.ID, "there are no planned solar panels of this id")
		}
		var err error
		if file, object, err = e.findField(p.ID); err != nil {
			return err
		}
		now = *old.Panels
	} else if p.Roof == "" || p.Plane == "" || p.Width == nil || p.Length == nil {
		return fault.New(fault.Usage, "panels", "new panels need the roof and its plane, and the width and length of a panel")
	}
	before := now
	now.Roof, now.Plane = cmp.Or(p.Roof, now.Roof), cmp.Or(p.Plane, now.Plane)
	if p.Width != nil {
		now.Size[0] = *p.Width
	}
	if p.Length != nil {
		now.Size[1] = *p.Length
	}
	if now.Size[0] > now.Size[1] { // width is the short side
		now.Size[0], now.Size[1] = now.Size[1], now.Size[0]
	}
	if p.Power != nil {
		now.Power = p.Power
	}
	if p.Yield != nil {
		now.Yield = p.Yield
	}
	if p.Upright != nil {
		now.Upright = *p.Upright
	}
	for _, v := range []struct {
		from *float64
		to   *float64
	}{{p.Gap, &now.Gap}, {p.Edge, &now.Edge}, {p.Clearance, &now.Clearance}} {
		if v.from != nil {
			*v.to = *v.from
		}
	}
	for _, v := range []struct {
		value, low, high float64
		place            string
	}{
		{now.Size[0], 200, 5000, "width"}, {now.Size[1], 200, 5000, "length"}, {now.Gap, 0, 1000, "gap"}, {now.Edge, 0, 5000, "edge"},
		{now.Clearance, 0, 5000, "clearance"},
	} {
		if !(v.value >= v.low && v.value <= v.high) {
			return fault.New(fault.Usage, v.place, "this has to lie between %g and %g mm", v.low, v.high)
		}
	}
	if now.Power != nil && !(*now.Power > 0 && *now.Power <= 2000) {
		return fault.New(fault.Usage, "power", "the power of a panel lies between 1 and 2000 W")
	}
	if now.Yield != nil && !(*now.Yield > 0 && *now.Yield <= 3000) {
		return fault.New(fault.Usage, "yield", "1 kWp gives between 1 and 3000 kWh a year")
	}
	if !slices.ContainsFunc(Slopes(e.b, e.g, ""), func(s Slope) bool { return s.Roof == now.Roof && s.Plane == now.Plane }) {
		return fault.New(fault.Ref, now.Roof, "this roof or its plane is not there, or its corners are not known yet")
	}
	if now.Roof != before.Roof || now.Plane != before.Plane {
		now.Without = nil // places of another side
	}
	other := now.Roof != before.Roof || now.Plane != before.Plane || now.Size != before.Size || now.Upright != before.Upright ||
		now.Gap != before.Gap || now.Edge != before.Edge || now.Clearance != before.Clearance
	if other || p.Straight {
		now.Places = nil
	}
	if p.Straight { // the fields of a side were laid around each other, so they go back together
		if err := e.beside(p.ID, before.Roof, before.Plane, func(x *building.Panels, _ *geometry.SolarField) { x.Places = nil }); err != nil {
			return err
		}
	}
	if len(p.TakeAway)+len(p.PutBack) > 0 || p.Move != nil {
		asked := "take_away"
		switch {
		case p.Move != nil:
			asked = "move"
		case len(p.TakeAway) == 0:
			asked = "put_back"
		}
		if p.ID == "" {
			return fault.New(fault.Usage, asked, "single panels can be left out once the field is there")
		}
		// rows and columns are those the person sees, so the layout has to be the one that is there
		if other || p.Straight || p.Move != nil && len(p.TakeAway)+len(p.PutBack) > 0 {
			return fault.New(fault.Usage, asked, "change the layout first; the panels get new rows and columns with it")
		}
		x, f := e.laid(p.ID)
		if x == nil {
			return fault.New(fault.Usage, asked, "single panels can be left out once the field is there")
		}
		if p.Move != nil {
			if err := e.move(p.Move, x, f, &now); err != nil {
				return err
			}
		}
		has := func(list []geometry.Panel, at [2]int) int {
			return slices.IndexFunc(list, func(x geometry.Panel) bool { return x.Row == at[0] && x.Column == at[1] })
		}
		now.Without = slices.Clone(now.Without)
		for _, at := range p.TakeAway {
			k := has(f.Panels, at)
			if k < 0 {
				return fault.New(fault.Ref, "take_away", "there is no panel in row %d, column %d", at[0], at[1])
			}
			corner := x.Place(f.Panels[k])
			middle := [2]float64{math.Round(corner[0] + f.Size[0]/2), math.Round(corner[1] + f.Size[1]/2)}
			if !slices.Contains(now.Without, middle) {
				now.Without = append(now.Without, middle)
			}
		}
		for _, at := range p.PutBack {
			k := has(f.Without, at)
			if k < 0 {
				return fault.New(fault.Ref, "put_back", "no panel was left out in row %d, column %d", at[0], at[1])
			}
			corner := x.Place(f.Without[k])
			if now.Places != nil { // nothing makes room for it any more
				if err := e.obstructed(f, f.Without[k], corner, f.Panels, "put_back"); err != nil {
					return err
				}
			}
			now.Without = slices.DeleteFunc(now.Without, func(p [2]float64) bool {
				return p[0] >= corner[0] && p[0] <= corner[0]+f.Size[0] && p[1] >= corner[1] && p[1] <= corner[1]+f.Size[1]
			})
		}
		slices.SortFunc(now.Without, byPlace)
	}
	name := p.Name
	for _, field := range p.Clear {
		switch field {
		case "name":
			name = ""
			if object != nil {
				object.Delete("name")
				object.Delete("names")
			}
		case "power":
			now.Power = nil
		case "yield":
			now.Yield = nil
		default:
			return fault.New(fault.Usage, "clear", "only name, power and yield can be emptied")
		}
	}
	value := panelsValue(now)
	if object != nil {
		node, err := canon.FromValue(value)
		if err != nil {
			return err
		}
		object.Set("panels", node)
		if name != "" {
			object.Delete("names")
			object.Set("name", canon.NewString(name))
		}
		done.Created = []string{p.ID}
		if now.Roof == before.Roof && now.Plane == before.Plane {
			return nil
		}
		last, err := e.lastOn(now.Roof, now.Plane, file) // it is new on that side
		if err != nil {
			return err
		}
		e.drop(file, "elements", p.ID)
		return e.pushNode(last, "elements", object)
	}
	file, err := e.lastOn(now.Roof, now.Plane, plannedPanels)
	if err != nil {
		return err
	}
	if err := e.begin(file); err != nil {
		return err
	}
	id := e.next("e-plan-")
	field := map[string]any{"id": id, "type": geometry.SolarType, "state": "planned", "panels": value}
	if name != "" {
		field["name"] = name
	}
	done.Created = []string{id}
	return e.push(file, "elements", field)
}

// lastOn is the file at whose end a field comes after all planned ones on a side of the roof. Fields are laid in the order
// of the files, so the new one fills what the others leave free. It is the usual file, if none of them stands in a later one.
func (e *editor) lastOn(roof, side, usual string) (string, error) {
	for _, x := range e.b.Elements {
		if x.Panels != nil && x.State == building.Planned && x.Panels.Roof == roof && x.Panels.Plane == side {
			file, _, err := e.findField(x.ID)
			if err != nil {
				return "", err
			}
			usual = max(usual, file)
		}
	}
	return usual, nil
}

func panelsValue(p building.Panels) map[string]any {
	value := map[string]any{"roof": p.Roof, "plane": p.Plane, "size": p.Size, "upright": p.Upright, "gap": p.Gap,
		"edge": p.Edge, "clearance": p.Clearance}
	if p.Power != nil {
		value["power"] = *p.Power
	}
	if p.Yield != nil {
		value["yield"] = *p.Yield
	}
	if len(p.Without) > 0 {
		value["without"] = p.Without
	}
	if p.Places != nil {
		value["places"] = p.Places
	}
	return value
}

// beside changes the other planned fields on a side of the roof.
func (e *editor) beside(id, roof, side string, change func(*building.Panels, *geometry.SolarField)) error {
	for _, x := range e.b.Elements {
		if x.ID == id || x.Panels == nil || x.State != building.Planned || x.Panels.Roof != roof || x.Panels.Plane != side {
			continue
		}
		_, f := e.laid(x.ID)
		if f == nil {
			continue
		}
		panels := *x.Panels
		change(&panels, f)
		_, object, err := e.findField(x.ID)
		if err != nil {
			return err
		}
		node, err := canon.FromValue(panelsValue(panels))
		if err != nil {
			return err
		}
		object.Set("panels", node)
	}
	return nil
}

func byPlace(a, b [2]float64) int { return cmp.Or(cmp.Compare(a[1], b[1]), cmp.Compare(a[0], b[0])) }

// obstructed says in words why a panel of a field has no room in a place.
func (e *editor) obstructed(f *geometry.SolarField, p geometry.Panel, at [2]float64, stay []geometry.Panel, asked string) error {
	switch o := e.g.Obstructed(f, at, stay); {
	case o == nil:
		return nil
	case o.Panel != nil:
		return fault.New(fault.Usage, asked, "the panel in row %d, column %d has no room there: it would lie on the one in row %d, column %d, or nearer to it than %g mm",
			p.Row, p.Column, o.Panel.Row, o.Panel.Column, f.Gap)
	case o.ID == "":
		return fault.New(fault.Usage, asked, "the panel in row %d, column %d has no room there: it would lie beyond the edge of the roof, or nearer to it than %g mm", p.Row, p.Column, f.Edge)
	case isField(e.b.Element(o.ID)):
		return fault.New(fault.Usage, asked, "the panel in row %d, column %d has no room there: other solar panels lie there (%s)", p.Row, p.Column, called(e.b, o.ID))
	default:
		return fault.New(fault.Usage, asked, "the panel in row %d, column %d has no room there: it would lie on something else on the roof (%s), or nearer to it than %g mm",
			p.Row, p.Column, called(e.b, o.ID), f.Clearance)
	}
}

// move writes down where all panels of a field are, the moved ones in their new places.
func (e *editor) move(m *Move, x *geometry.RoofPlane, f *geometry.SolarField, now *building.Panels) error {
	const farthest = 200_000.0 // mm
	right, up := math.Round(m.Right), math.Round(m.Up)
	if !(math.Abs(right) <= farthest && math.Abs(up) <= farthest) || right == 0 && up == 0 {
		return fault.New(fault.Usage, "move", "say how far the panels move: between 1 mm and 200 m")
	}
	if len(m.Panels) == 0 || len(m.Panels) > maxMoved {
		return fault.New(fault.Usage, "move", "between 1 and %d panels can be moved at a time", maxMoved)
	}
	var moving, stay []geometry.Panel
	for _, at := range m.Panels {
		if !slices.ContainsFunc(f.Panels, func(p geometry.Panel) bool { return p.Row == at[0] && p.Column == at[1] }) {
			return fault.New(fault.Ref, "move", "there is no panel in row %d, column %d", at[0], at[1])
		}
	}
	for _, p := range f.Panels {
		if slices.Contains(m.Panels, [2]int{p.Row, p.Column}) {
			moving = append(moving, p)
		} else {
			stay = append(stay, p)
		}
	}
	now.Places = nil
	for _, p := range stay {
		now.Places = append(now.Places, x.Place(p))
	}
	for _, p := range moving { // together, so they need not be compared with each other
		at := x.Place(p)
		at = [2]float64{math.Round((at[0]+right)*10) / 10, math.Round((at[1]+up)*10) / 10}
		if err := e.obstructed(f, p, at, stay, "move"); err != nil {
			return err
		}
		now.Places = append(now.Places, at)
	}
	// a place left out stays empty, unless a panel was moved onto it
	moved := slices.Clone(now.Places[len(stay):])
	inside := func(p, corner [2]float64) bool {
		return p[0] >= corner[0] && p[0] <= corner[0]+f.Size[0] && p[1] >= corner[1] && p[1] <= corner[1]+f.Size[1]
	}
	now.Without = slices.Clone(now.Without)
	for _, p := range f.Without {
		at := x.Place(p)
		if !slices.ContainsFunc(moved, func(q [2]float64) bool {
			return math.Abs(q[0]-at[0]) < f.Size[0]+f.Gap-1 && math.Abs(q[1]-at[1]) < f.Size[1]+f.Gap-1
		}) {
			now.Places = append(now.Places, at)
			continue
		}
		now.Without = slices.DeleteFunc(now.Without, func(p [2]float64) bool { return inside(p, at) })
	}
	now.Without = slices.DeleteFunc(now.Without, func(p [2]float64) bool {
		return slices.ContainsFunc(moved, func(q [2]float64) bool { return inside(p, q) })
	})
	slices.SortFunc(now.Places, byPlace)
	// other fields were laid around this one and would find new places
	return e.beside(f.ID, f.Roof, f.Plane, func(other *building.Panels, laid *geometry.SolarField) {
		if other.Places != nil {
			return
		}
		other.Places = [][2]float64{} // one without room stays empty
		for _, p := range slices.Concat(laid.Panels, laid.Without) {
			other.Places = append(other.Places, x.Place(p))
		}
		slices.SortFunc(other.Places, byPlace)
	})
}

// called is nameOf in every language.
func called(b *building.Building, id string) i18n.Names {
	return i18n.Names{"en": nameOf(b, id, "en"), "de": nameOf(b, id, "de")}
}

// nameOf is what somebody has called an element, or its type in words.
func nameOf(b *building.Building, id, lang string) string {
	named, kind, category := building.Named{}, "", ""
	if x := b.Element(id); x != nil {
		named, kind, category = x.Named, x.Type, "element"
	} else if n := b.Node(id); n != nil {
		named, kind, category = n.Named, n.Type, "node"
	} else if s := b.Segment(id); s != nil {
		named, kind, category = s.Named, s.Type, "segment"
	} else {
		return id
	}
	words := b.Registry.Describe(kind, category).Names
	return cmp.Or(named.Names[i18n.Language(lang)], value(named.Name), words[i18n.Language(lang)], words["en"], id)
}

// laid is a field with the plane it lies on.
func (e *editor) laid(id string) (*geometry.RoofPlane, *geometry.SolarField) {
	i := slices.IndexFunc(e.g.Solar, func(f *geometry.SolarField) bool { return f.ID == id && id != "" })
	if i < 0 {
		return nil, nil
	}
	return planeOf(e.g, e.g.Solar[i]), e.g.Solar[i]
}

func planeOf(g *geometry.Geometry, f *geometry.SolarField) *geometry.RoofPlane {
	for _, r := range g.Roofs {
		for k := range r.Planes {
			if r.ID == f.Roof && r.Planes[k].ID == f.Plane {
				return &r.Planes[k]
			}
		}
	}
	return nil
}

// buildField writes down where the panels are: from now on they stay there, whatever else becomes known about the roof.
func (e *editor) buildField(id string) error {
	_, object, err := e.findField(id)
	if err != nil {
		return err
	}
	x, f := e.laid(id)
	if x == nil || len(f.Panels) == 0 {
		return fault.New(fault.Usage, id, "there is no panel on the roof that could have been built")
	}
	places := make([][2]float64, len(f.Panels))
	for i, p := range f.Panels {
		places[i] = x.Place(p)
	}
	node, err := canon.FromValue(places)
	if err != nil {
		return err
	}
	panels := object.Get("panels")
	panels.Set("places", node)
	panels.Delete("without")
	object.Delete("state")
	return nil
}

// begin makes sure that there is a file for elements.
func (e *editor) begin(name string) error {
	if _, ok := e.files[name]; ok || e.roots[name] != nil {
		return nil
	}
	root, err := canon.FromValue(map[string]any{"elements": []any{}})
	e.roots[name] = root
	return err
}

func isField(x *building.Element) bool { return x != nil && x.Panels != nil }

func (e *editor) dropField(id string, done *Done) error {
	name, _, err := e.findField(id)
	if err != nil {
		return err
	}
	e.drop(name, "elements", id)
	done.Removed = append(done.Removed, id)
	return e.forget(map[string]bool{id: true})
}

// Loss is a field of solar panels that has fewer panels after a change.
type Loss struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Before  int    `json:"before"`
	After   int    `json:"after"`
	TooMany bool   `json:"too_many,omitempty"` // it is not laid any more, because the building has more panels than the program lays
}

func (l Loss) String(lang string) string {
	if l.TooMany {
		return i18n.T(lang, "%s (%s): no panels any more, %d before, because the building would have more than the program can lay", l.Name, l.ID, l.Before)
	}
	return i18n.T(lang, "%s (%s): %d panels instead of %d, because this change takes their room", l.Name, l.ID, l.After, l.Before)
}

// Losses says which fields lose panels by a change. Fields that the change is about are named only when the limit of the
// program takes all their panels: whatever else happens to them was asked for.
func Losses(b *building.Building, before, after *geometry.Result, changed []string, lang string) []Loss {
	var losses []Loss
	for _, was := range before.Geometry.Solar {
		loss := Loss{ID: was.ID, Name: nameOf(b, was.ID, lang), Before: len(was.Panels)}
		if i := slices.IndexFunc(after.Geometry.Solar, func(f *geometry.SolarField) bool { return f.ID == was.ID }); i >= 0 {
			loss.After = len(after.Geometry.Solar[i].Panels)
		} else {
			loss.TooMany = slices.ContainsFunc(after.Report.Skipped, func(s geometry.Skipped) bool { return s.ID == was.ID && s.Rule == "solar_too_many" })
			if !loss.TooMany {
				continue // dropped
			}
		}
		if loss.After < loss.Before && (loss.TooMany || !slices.Contains(changed, was.ID)) {
			losses = append(losses, loss)
		}
	}
	return losses
}

// Field is one planned field of solar panels.
type Field struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Roof      string   `json:"roof"`
	Plane     string   `json:"plane"`
	Where     string   `json:"where"` // the plane in words
	Count     int      `json:"count"`
	Width     float64  `json:"width"` // mm, the short side
	Length    float64  `json:"length"`
	Upright   bool     `json:"upright"`
	Power     *float64 `json:"power,omitempty"`     // W of one panel
	Kilowatts *float64 `json:"kilowatts,omitempty"` // of all together
	Yield     *float64 `json:"yield,omitempty"`     // kWh a year per kWp, as somebody entered it for the area
	Yearly    *float64 `json:"yearly,omitempty"`    // kWh a year with that: an estimate, shade is not taken off
	Gap       float64  `json:"gap"`
	Edge      float64  `json:"edge"`
	Clearance float64  `json:"clearance"`
	Rows      []Row    `json:"rows,omitempty"`
	Without   [][2]int `json:"without,omitempty"`   // row and column of the places left out
	KeptFree  []string `json:"kept_free,omitempty"` // what the panels go around
	Unmet     int      `json:"unmet,omitempty"`     // places left out where there would be no panel anyway
	Known     bool     `json:"known"`               // false: the roof has no place yet, or see TooMany
	// TooMany is true when the field is not laid because the building has more panels than the program lays.
	TooMany bool `json:"too_many,omitempty"`
	// Pieces is how many planes make up this side of the roof, when it is more than one: no panel crosses a seam.
	Pieces int `json:"pieces_of_side,omitempty"`
	// Closer is a slightly smaller distance to the edges with which more panels fit. Whether it is enough nobody says here.
	Closer *geometry.CloserEdge `json:"more_with_edge,omitempty"`
	// Number tells fields of the same side and name apart, in the order of the files. 0: there is only one.
	Number int `json:"number,omitempty"`
	// Fixed is true when single panels were moved: all of them keep their places then.
	Fixed bool `json:"fixed,omitempty"`
	// Beyond is true when moved panels no longer keep away from the edge of the roof, On names what else they come too near to.
	Beyond bool     `json:"beyond,omitempty"`
	On     []string `json:"on,omitempty"`
	// Basis says where the measures of the roof come from: survey, plan or assumed. Say it with every number.
	Basis geometry.Provenance `json:"basis"`
	// Rafters are those recorded below the panels.
	Rafters *Rafters `json:"rafters,omitempty"`
	// Battens are the counter battens and battens among the layers of the roof below the panels.
	Battens *Battens `json:"battens,omitempty"`
}

// Rafters are those recorded below a field of panels, in mm on the side of the roof: along it from its left end as seen
// from before the house, up the slope from its lower end, in true size.
type Rafters struct {
	*geometry.Rafters
	// Under are the single ones. Under and Rows are left out where there are very many, see Plan.Shorten.
	Under []geometry.Rafter `json:"under,omitempty"`
	// Rows are those that lie beside each other. Their steps lead from the edge of the panels from middle to middle to the
	// other edge, each with its weakest source.
	Rows []geometry.RafterRow `json:"rows,omitempty"`
	Text string               `json:"text"` // the same in short, or how to measure them
	Note string               `json:"note"`
}

const (
	// RaftersNote stands wherever rafters below panels are named.
	RaftersNote = "Only recorded rafters are named. Hooks, rails, screws, snow and wind loads are not worked out here: they depend on tiles, rafters and place. The maker of the mounting system and a professional do that."
	// RaftersMissing says how to measure them.
	RaftersMissing = "Rafters: not entered. To measure them: in the attic, from the gable wall to the middle of the first rafter, then from middle to middle, and the width and height of one. Add how far the roof reaches beyond the wall."
	raftersBeside  = "Rafters are recorded on this side of the roof, but none lies below the panels."
	raftersAskew   = "Rafters lie below the panels, but all of them run at an angle to this side of the roof, such as at a hip or a valley. They have no distance here."

	raftersMoreAskew = "More of them below the panels run at an angle, such as at a hip or a valley, and have no distance here"
)

func raftersOf(g *geometry.Geometry, id, lang string) *Rafters {
	r := geometry.RaftersUnder(g, id)
	if r == nil {
		return nil
	}
	result := &Rafters{Rafters: r, Under: r.Under, Rows: r.Rows(), Note: i18n.T(lang, RaftersNote)}
	lines := r.Lines()
	add := func(text string) { result.Text += text }
	switch {
	case !r.Recorded:
		result.Text = i18n.T(lang, RaftersMissing)
	case len(lines) == 0 && len(r.Askew) > 0:
		result.Text = i18n.T(lang, raftersAskew)
	case len(lines) == 0:
		result.Text = i18n.T(lang, raftersBeside)
	default:
		if len(lines) == 1 {
			add(i18n.T(lang, "one rafter below the panels"))
		} else {
			add(i18n.T(lang, "%d rafters below the panels", len(lines)))
		}
		if n := r.Planned(); n > 0 {
			add(", " + i18n.T(lang, "%d of them only planned", n))
		}
		inner, wide := r.Spacing()
		if len(inner) > 0 {
			least, most, weakest := inner[0].Length, inner[0].Length, inner[0].Basis
			for _, s := range inner {
				least, most, weakest = min(least, s.Length), max(most, s.Length), observation.Weakest(weakest, s.Basis)
			}
			apart := fmt.Sprintf("%.0f", least)
			if math.Round(most) > math.Round(least) {
				apart += fmt.Sprintf("–%.0f", most)
			}
			add(", " + i18n.T(lang, "%s mm from middle to middle (%s)", apart, i18n.T(lang, sourceText[weakest])))
			for _, s := range wide {
				add(", " + i18n.T(lang, "once %.0f mm (no rafter recorded between, %s)", s.Length, i18n.T(lang, sourceText[s.Basis])))
			}
		}
		place := "first one %.0f mm from the left edge of the roof (%s)"
		if r.Along == 1 {
			place = "first one %.0f mm from the lower edge of the roof (%s)"
		}
		add(", " + i18n.T(lang, place, lines[0].At, i18n.T(lang, sourceText[observation.Weakest(r.Basis, lines[0].Basis)])))
		if len(result.Rows) > 1 {
			add(". " + i18n.T(lang, "They lie in %d rows one above the other, each with places of its own", len(result.Rows)))
		}
		if off := r.Crooked(); off > 0 {
			add(". " + i18n.T(lang, "Not all run quite straight: from one end to the other up to %.0f mm. The distances hold halfway between their ends", off))
		}
		if len(r.Askew) > 0 {
			add(". " + i18n.T(lang, raftersMoreAskew))
		}
	}
	return result
}

// raftersLeftOut stands for the single rafters where there are too many for one answer.
const raftersLeftOut = "This building has very many rafters below panels. Only the text of each field is given here, not the places of single rafters: they are in the panel plan of each field."

// Shorten leaves out the single rafters of all fields when they take more than so many bytes, and says so. An answer has a
// limit, and what the text of a field says matters more.
func (p *Plan) Shorten(limit int, lang string) error {
	size := 0
	for _, f := range p.Panels {
		if f.Rafters == nil {
			continue
		}
		data, err := json.Marshal([]any{f.Rafters.Under, f.Rafters.Rows})
		if err != nil {
			return err
		}
		size += len(data)
	}
	if size <= limit {
		return nil
	}
	p.RaftersLeftOut = i18n.T(lang, raftersLeftOut)
	for i := range p.Panels {
		if r := p.Panels[i].Rafters; r != nil {
			short := *r
			short.Under, short.Rows = nil, nil
			p.Panels[i].Rafters = &short
		}
	}
	return nil
}

var sourceText = map[geometry.Provenance]string{observation.Survey: "measured", observation.Plan: "read off a plan", observation.Assumed: "assumed"}

// Row says which columns of a row have a panel.
type Row struct {
	Row     int   `json:"row"`
	Columns []int `json:"columns"`
}

// Slope is a plane of a roof on which panels could lie.
type Slope struct {
	Roof   string  `json:"roof"`
	Plane  string  `json:"plane"`
	Number int     `json:"number"` // from 1 on, over all roofs
	Name   string  `json:"name"`   // which way it faces, if north is recorded
	Pitch  float64 `json:"pitch_deg"`
	// FallUnknown says that Pitch is no knowledge: nobody knows the fall of this flat roof, and the model shows it level.
	FallUnknown bool    `json:"fall_unknown,omitempty"`
	Area        float64 `json:"area"` // m²
}

// Slopes are the planes of the roofs in words.
func Slopes(b *building.Building, g *geometry.Geometry, lang string) []Slope {
	result := []Slope{}
	names := map[string]int{}
	for _, r := range g.Roofs {
		if r.Type == geometry.RoofWindowType || r.State == building.Removed || b.Registry.Describe(r.Type, "element").Appearance == "glass" {
			continue
		}
		for _, x := range r.Planes {
			name := i18n.T(lang, "sloping side")
			switch {
			case x.Azimuth == nil || x.Pitch < 1:
				name = i18n.T(lang, "flat roof")
			case g.Faces(&x) >= 0:
				name = i18n.T(lang, "faces "+geometry.Compass[g.Faces(&x)])
			}
			names[name]++
			result = append(result, Slope{r.ID, x.ID, len(result) + 1, name, x.Pitch, r.FallUnknown, x.Area})
		}
	}
	for i := range result { // those with the same name are told apart by their number
		if names[result[i].Name] > 1 {
			result[i].Name += fmt.Sprintf(" (%d)", result[i].Number)
		}
	}
	return result
}

// Picture is a side of a roof seen at right angles, to the right along it and up the slope, in mm from its lower left.
type Picture struct {
	Size     [2]float64     `json:"size"`
	Outline  [][2]float64   `json:"outline"`
	KeptFree [][][2]float64 `json:"kept_free"`
	Panels   []PanelPlace   `json:"panels"`
	Without  []PanelPlace   `json:"without"`
}

// PanelPlace is a panel in a picture, with its lower left corner.
type PanelPlace struct {
	Row    int        `json:"row"`
	Column int        `json:"column"`
	At     [2]float64 `json:"at"`
	Size   [2]float64 `json:"size"`
	Lost   *float64   `json:"lost,omitempty"` // share of the direct sun that shade takes, when it is known
}

// Shade writes into every panel what it loses.
func (p *Picture) Shade(f FieldSun) {
	for i := range p.Panels {
		if i < len(f.Panels) {
			p.Panels[i].Lost = &f.Panels[i].Lost
		}
	}
}

// PictureOf draws a field of panels on its side of the roof, or nil when nobody knows where that is.
func PictureOf(g *geometry.Geometry, id string) *Picture {
	i := slices.IndexFunc(g.Solar, func(f *geometry.SolarField) bool { return f.ID == id })
	if i < 0 {
		return nil
	}
	f := g.Solar[i]
	x := planeOf(g, f)
	if x == nil {
		return nil
	}
	flat := x.Flat()
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, p := range x.Ring {
		at := flat(p)
		for n := range 2 {
			low[n], high[n] = min(low[n], at[n]), max(high[n], at[n])
		}
	}
	ring := func(points []geometry.Point3) [][2]float64 {
		result := make([][2]float64, len(points))
		for n, p := range points {
			at := flat(p)
			result[n] = [2]float64{math.Round(at[0] - low[0]), math.Round(at[1] - low[1])}
		}
		return result
	}
	places := func(panels []geometry.Panel) []PanelPlace {
		result := make([]PanelPlace, len(panels))
		for n, p := range panels {
			result[n] = PanelPlace{Row: p.Row, Column: p.Column, At: ring(p.Solid.Bottom[:1])[0], Size: f.Size}
		}
		return result
	}
	picture := &Picture{Size: [2]float64{math.Round(high[0] - low[0]), math.Round(high[1] - low[1])}, Outline: ring(x.Ring),
		Panels: places(f.Panels), Without: places(f.Without)}
	for _, k := range f.KeptFree {
		picture.KeptFree = append(picture.KeptFree, ring(k.Ring))
	}
	return picture
}

func basisOf(f *geometry.SolarField) geometry.Provenance {
	if !f.Determined {
		return observation.Assumed
	}
	return f.Provenance
}

// BasisText says where the measures of a roof come from.
func BasisText(basis geometry.Provenance) string {
	switch basis {
	case observation.Survey:
		return "roof measured"
	case observation.Plan:
		return "roof read off a plan"
	}
	return "roof estimated"
}

// Title is what a page calls a field.
func (f Field) Title(lang string) string {
	title := f.Where
	if f.Name != "" {
		title = f.Name + " · " + f.Where
	}
	if f.Number > 0 {
		title += ", " + i18n.T(lang, "field %d", f.Number)
	}
	return title
}

// fields are the planned fields of panels.
func fields(b *building.Building, g *geometry.Geometry, lang string, slopes []Slope) []Field {
	result, inRows := []Field{}, []string{}
	for _, x := range b.Elements {
		if !isField(x) || x.State != building.Planned {
			continue
		}
		p := x.Panels
		f := Field{ID: x.ID, Name: cmp.Or(x.Names[i18n.Language(lang)], value(x.Name)), Roof: p.Roof, Plane: p.Plane, Where: p.Plane,
			Width: min(p.Size[0], p.Size[1]), Length: max(p.Size[0], p.Size[1]), Upright: p.Upright, Power: p.Power, Yield: p.Yield, Gap: p.Gap, Edge: p.Edge,
			Clearance: p.Clearance}
		there := false
		for _, s := range slopes {
			if s.Roof == p.Roof && s.Plane == p.Plane {
				f.Where, there = s.Name, true
			}
		}
		if i := slices.IndexFunc(g.Solar, func(s *geometry.SolarField) bool { return s.ID == x.ID }); i >= 0 {
			derived := g.Solar[i]
			f.Known, f.Count, f.Unmet, f.Basis = true, len(derived.Panels), derived.Unmet, basisOf(derived)
			for _, panel := range derived.Panels {
				if len(f.Rows) == 0 || f.Rows[len(f.Rows)-1].Row != panel.Row {
					f.Rows = append(f.Rows, Row{Row: panel.Row})
				}
				last := &f.Rows[len(f.Rows)-1]
				last.Columns = append(last.Columns, panel.Column)
			}
			for _, panel := range derived.Without {
				f.Without = append(f.Without, [2]int{panel.Row, panel.Column})
			}
			if p.Places == nil {
				inRows = append(inRows, x.ID)
			}
			for _, k := range derived.KeptFree {
				if name := nameOf(b, k.ID, lang); !slices.Contains(f.KeptFree, name) {
					f.KeptFree = append(f.KeptFree, name)
				}
			}
			f.Fixed, f.Rafters, f.Battens = p.Places != nil, raftersOf(g, x.ID, lang), nil
			f.Battens = battensOf(g, f.Rafters, lang)
			for _, id := range derived.Collides {
				if id == p.Roof {
					f.Beyond = true
				} else {
					f.On = append(f.On, nameOf(b, id, lang))
				}
			}
			if p.Power != nil {
				all := kilowatts(*p.Power, f.Count)
				f.Kilowatts = &all
				if p.Yield != nil {
					sum := yearly(all, *p.Yield)
					f.Yearly = &sum
				}
			}
		}
		f.TooMany = there && !f.Known // where a side is known, only the limit keeps panels away
		result = append(result, f)
	}
	var sides []geometry.OnRoof
	for _, f := range result {
		if f.Known {
			sides = append(sides, geometry.OnRoof{Roof: f.Roof, Plane: f.Plane})
		}
	}
	pieces := g.Pieces(sides)
	for i := range result {
		if n := pieces[geometry.OnRoof{Roof: result[i].Roof, Plane: result[i].Plane}]; n > 1 && result[i].Known {
			result[i].Pieces = n
		}
	}
	for id, closer := range g.CloserEdges(inRows) {
		i := slices.IndexFunc(result, func(f Field) bool { return f.ID == id })
		result[i].Closer = &closer
	}
	type same struct{ name, roof, plane string }
	all, count := map[same]int{}, map[same]int{}
	for _, f := range result {
		all[same{f.Name, f.Roof, f.Plane}]++
	}
	for i := range result {
		if key := (same{result[i].Name, result[i].Roof, result[i].Plane}); all[key] > 1 {
			count[key]++
			result[i].Number = count[key]
		}
	}
	return result
}
