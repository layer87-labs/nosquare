// Package quantity counts what a building has: windows and doors by size and make, fittings, frames and surfaces.
// It never adds what is not recorded: a gap stays a gap and is named.
package quantity

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/registry"
)

// Selection limits a list. The zero value takes everything.
type Selection struct {
	Storey, Room string   // ids
	Types        []string // full types, names after the colon, or groups: window, socket, electrical, surfaces
	Where        []property.Setting
}

// Group of lines, in the order of the list.
type Group string

const (
	Windows    Group = "windows"
	Doors      Group = "doors"
	Electrical Group = "electrical"
	Frames     Group = "frames"
	Heating    Group = "heating"
	Plumbing   Group = "plumbing"
	Other      Group = "other"
	Surfaces   Group = "surfaces"
	Roofs      Group = "roofs"
	Outdoors   Group = "outdoors"
)

var groups = []Group{Windows, Doors, Electrical, Frames, Heating, Plumbing, Other, Surfaces, Roofs, Outdoors}

// GroupName is the heading of a group.
func GroupName(g Group, lang string) string {
	switch g {
	case Windows:
		return i18n.T(lang, "Windows")
	case Doors:
		return i18n.T(lang, "Doors")
	case Electrical:
		return i18n.T(lang, "Electrical")
	case Frames:
		return i18n.T(lang, "Frames")
	case Heating:
		return i18n.T(lang, "Heating and air")
	case Plumbing:
		return i18n.T(lang, "Water")
	case Surfaces:
		return i18n.T(lang, "Surfaces")
	case Roofs:
		return i18n.T(lang, "Roof")
	case Outdoors:
		return i18n.T(lang, "Outdoors")
	}
	return i18n.T(lang, "Other")
}

// Basis says how much of a line was measured on site, read off a plan or assumed. The three add up to the count.
type Basis struct {
	Measured float64 `json:"measured"`
	Plan     float64 `json:"from_plan"`
	Assumed  float64 `json:"assumed"`
}

func (b *Basis) add(p observation.Provenance, n float64) {
	switch p {
	case observation.Survey:
		b.Measured += n
	case observation.Plan:
		b.Plan += n
	default:
		b.Assumed += n
	}
}

// Place is how much of a line one room has.
type Place struct {
	Room   string  `json:"room"`
	Name   string  `json:"name"`
	Storey string  `json:"storey"` // its name
	Count  float64 `json:"count"`
}

// StoreyCount is how much of a total one storey has.
type StoreyCount struct {
	Storey string  `json:"storey"` // its name
	Count  float64 `json:"count"`
}

// Total answers "how many": all lines of one type, also by storey.
type Total struct {
	Group   Group         `json:"group"`
	Type    string        `json:"type"`
	Name    string        `json:"name"` // in the plural
	Count   float64       `json:"count"`
	Unit    string        `json:"unit"`
	Storeys []StoreyCount `json:"storeys"`
}

// Size of the openings of a line in mm; nil is not recorded. Openings that differ by no more than the tolerance are
// one line: width, height and sill are the smallest of them, the ...Max values the largest.
type Size struct {
	Width     *float64 `json:"width"`
	Height    *float64 `json:"height"`
	Sill      *float64 `json:"sill,omitempty"`
	WidthMax  *float64 `json:"width_max"`
	HeightMax *float64 `json:"height_max"`
	SillMax   *float64 `json:"sill_max,omitempty"`
	Reference string   `json:"reference,omitempty"`
}

const (
	// tolerance is how far the sizes of one line may lie apart, in mm: what a second measurement may well give.
	tolerance = 10
	// skirtingHeight is below what an opening interrupts the skirting board, in mm.
	skirtingHeight = 60
	// level is how much the clear height of a room may vary for its ceiling to count as level, in mm.
	level = 50
	// cover says with "no" that a socket, switch, outlet or push button has no cover frame.
	cover = "core.cover_frame"
)

// Line is one kind of thing with its count.
type Line struct {
	Number  int      `json:"number"`
	Group   Group    `json:"group"`
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Size    *Size    `json:"size,omitempty"`
	Details []string `json:"details"`
	Count   float64  `json:"count"`
	Unit    string   `json:"unit"` // pcs, m2 or m
	Places  []Place  `json:"places"`
	Basis   Basis    `json:"basis"`
	// Unrecorded says that the kind of a socket, switch or data outlet is not known; such lines come last.
	Unrecorded bool `json:"unrecorded"`
	// Objects are the ids, as in geometry.json, of what the line counts and that has a place there: openings, nodes,
	// and rooms for surfaces. Sorted, without duplicates; what was only counted has none.
	Objects []string `json:"objects"`
}

// Gap is something that an order would need and that is not recorded.
type Gap struct {
	Type    string `json:"type"`
	What    string `json:"what"`
	Missing int    `json:"missing"`
	Total   int    `json:"total"`
	Text    string `json:"text"`
}

// List is a bill of quantities.
type List struct {
	Building string   `json:"building"`
	Lang     string   `json:"lang"`
	Totals   []Total  `json:"totals"`
	Lines    []Line   `json:"lines"`
	Gaps     []Gap    `json:"gaps"`
	Notes    []string `json:"notes"`

	sizes string // the note about sizes, which a printed enquiry shows first
}

// notDrawn is said of a line whose length is only the straight way.
const notDrawn = "straight line only, way not drawn yet"

type counter struct {
	b     *building.Building
	g     *geometry.Result
	sel   Selection
	lang  string
	lines map[string]*Line
	gaps  map[[2]string]*Gap
	rooms map[string]*geometry.Room

	slopes map[string]float64 // m² of the roofs that have layers, by type
	kit    *plane.Kit         // for what lies on the plot
}

// Of counts a derived building.
func Of(b *building.Building, g *geometry.Result, sel Selection, lang string) (*List, error) {
	c := &counter{b: b, g: g, sel: sel, lang: lang, lines: map[string]*Line{}, gaps: map[[2]string]*Gap{}, rooms: map[string]*geometry.Room{}, kit: plane.NewKit(context.Background())}
	for _, r := range g.Geometry.Rooms {
		c.rooms[r.ID] = r
	}
	if sel.Room != "" && c.rooms[sel.Room] == nil {
		return nil, fault.New(fault.Ref, sel.Room, "no such room")
	}
	if sel.Storey != "" && b.Storey(sel.Storey) == nil {
		return nil, fault.New(fault.Ref, sel.Storey, "no such storey")
	}
	for _, t := range sel.Types {
		if !c.isType(t) {
			return nil, fault.New(fault.Usage, t, "not a type or group, e.g. window, door, socket, switch, frame, radiator, floor, wall or skirting")
		}
	}
	c.openings()
	doubled := c.fittings()
	c.solar()
	c.drainage()
	c.surfaces()
	layered := c.roofLayers()
	if c.outdoors(); c.kit.Err() != nil {
		return nil, c.kit.Err()
	}

	list := &List{Building: cmp.Or(deref(g.Geometry.Building.Name), g.Geometry.Building.ID), Lang: lang, Lines: []Line{}, Gaps: []Gap{}}
	for _, l := range c.lines {
		slices.SortFunc(l.Places, func(a, b Place) int {
			return cmp.Or(cmp.Compare(c.storeyOrder(a.Room), c.storeyOrder(b.Room)), cmp.Compare(a.Room, b.Room))
		})
		l.Count = round2(l.Count)
		slices.Sort(l.Objects)
		if l.Objects = slices.Compact(l.Objects); l.Objects == nil {
			l.Objects = []string{}
		}
		list.Lines = append(list.Lines, *l)
	}
	slices.SortFunc(list.Lines, func(a, b Line) int {
		return cmp.Or(cmp.Compare(slices.Index(groups, a.Group), slices.Index(groups, b.Group)),
			cmp.Compare(a.Type, b.Type), compareBool(a.Unrecorded, b.Unrecorded), cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.SizeText(lang), b.SizeText(lang)), cmp.Compare(strings.Join(a.Details, "|"), strings.Join(b.Details, "|")))
	})
	for i := range list.Lines {
		list.Lines[i].Number = i + 1
		if list.Lines[i].Details == nil {
			list.Lines[i].Details = []string{}
		}
	}
	list.Totals = c.totals(list.Lines)
	for i := range list.Totals {
		if t := &list.Totals[i]; t.Group == Roofs { // the layers lie on each other: together they are one roof
			t.Count = round2(c.slopes[t.Type])
		}
	}
	for _, gap := range c.gaps {
		if gap.Missing == 0 {
			continue
		}
		gap.Text = i18n.T(lang, "%s: %s not recorded for %d of %d", c.typeName(gap.Type), gap.What, gap.Missing, gap.Total)
		list.Gaps = append(list.Gaps, *gap)
	}
	slices.SortFunc(list.Gaps, func(a, b Gap) int { return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.What, b.What)) })
	if missing := g.Geometry.Incomplete(lang); missing != "" {
		list.Notes = append(list.Notes, missing)
	}
	list.Notes = slices.Concat(list.Notes, doubled, layered)
	for _, l := range list.Lines {
		if text := i18n.T(lang, notDrawn); slices.Contains(l.Details, text) {
			list.Notes = append(list.Notes, i18n.T(lang, "%s: %s m of the sum are a straight line only. Nobody has drawn the way yet, so more is needed.", c.plural(l.Type), property.Text(c.b.Registry, "", l.Count, lang)))
		}
	}
	if slices.ContainsFunc(list.Lines, func(l Line) bool { return l.Size != nil }) {
		list.sizes = i18n.T(lang, "Sizes to be checked by the supplier on site before ordering.")
		list.Notes = append(list.Notes, list.sizes)
	}
	if list.Notes == nil {
		list.Notes = []string{}
	}
	return list, nil
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// totals adds up the sorted lines by type, with the storeys in the order of the building.
func (c *counter) totals(lines []Line) []Total {
	result := []Total{}
	for _, l := range lines {
		i := len(result) - 1
		if i < 0 || result[i].Group != l.Group || result[i].Type != l.Type {
			result = append(result, Total{Group: l.Group, Type: l.Type, Name: c.plural(l.Type), Unit: l.Unit, Storeys: []StoreyCount{}})
			i++
		}
		t := &result[i]
		t.Count = round2(t.Count + l.Count)
		for _, p := range l.Places {
			j := slices.IndexFunc(t.Storeys, func(s StoreyCount) bool { return s.Storey == p.Storey })
			if j < 0 {
				t.Storeys = append(t.Storeys, StoreyCount{Storey: p.Storey})
				j = len(t.Storeys) - 1
			}
			t.Storeys[j].Count = round2(t.Storeys[j].Count + p.Count)
		}
	}
	// two types may share a name, such as the branch of a heating pipe and of a water pipe
	seen := map[string]int{}
	for _, t := range result {
		seen[t.Name]++
	}
	for i, t := range result {
		if seen[t.Name] > 1 {
			result[i].Name += " (" + GroupName(t.Group, c.lang) + ")"
		}
	}
	var order []string
	for _, s := range c.g.Geometry.Storeys {
		order = append(order, c.storeyName(s.ID))
	}
	for _, t := range result {
		slices.SortStableFunc(t.Storeys, func(a, b StoreyCount) int {
			return cmp.Compare(slices.Index(order, a.Storey), slices.Index(order, b.Storey))
		})
	}
	return result
}

func (c *counter) storeyName(id string) string {
	for _, s := range c.g.Geometry.Storeys {
		if s.ID == id {
			return cmp.Or(s.Names[c.lang], deref(s.Name), id)
		}
	}
	return ""
}

func (c *counter) storeyOrder(room string) int {
	r := c.rooms[room]
	return slices.IndexFunc(c.g.Geometry.Storeys, func(s *geometry.Storey) bool { return r != nil && s.ID == r.Storey })
}

// plural is how a heading calls several of a type.
func (c *counter) plural(kind string) string {
	switch kind {
	case "core:window":
		return i18n.T(c.lang, "Windows")
	case "core:door":
		return i18n.T(c.lang, "Doors")
	case "elec:socket":
		return i18n.T(c.lang, "Sockets")
	case "elec:switch":
		return i18n.T(c.lang, "Switches")
	case "net:outlet":
		return i18n.T(c.lang, "Data outlets")
	case "elec:luminaire":
		return i18n.T(c.lang, "Luminaires")
	case "hvac:radiator":
		return i18n.T(c.lang, "Radiators")
	case "frame":
		return i18n.T(c.lang, "Frames")
	}
	return c.typeName(kind)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func (c *counter) roomName(id string) string {
	if id == outside {
		return i18n.T(c.lang, "Outside")
	}
	r := c.rooms[id]
	if r == nil {
		return id
	}
	return cmp.Or(r.Names[c.lang], deref(r.Name), id)
}

func (c *counter) typeName(kind string) string {
	switch kind {
	case "floor":
		return i18n.T(c.lang, "Floor area")
	case "wall":
		return i18n.T(c.lang, "Wall area without openings")
	case "skirting":
		return i18n.T(c.lang, "Skirting board")
	case "frame":
		return i18n.T(c.lang, "Frame")
	}
	t, _ := c.b.Registry.Type(kind)
	return cmp.Or(t.Names[c.lang], t.Names["en"], kind)
}

var surfaces = []string{"floor", "wall", "skirting"}

func (c *counter) isType(name string) bool {
	if name == "room" || name == "frame" || slices.Contains(surfaces, name) || slices.Contains(groups, Group(name)) {
		return true
	}
	return slices.ContainsFunc(c.b.Registry.Types(), func(t registry.Type) bool {
		_, short, _ := strings.Cut(t.Type, ":")
		return name == t.Type || name == short
	})
}

// wanted says whether the selection takes this type in one of these rooms.
func (c *counter) wanted(group Group, kind string, rooms ...string) bool {
	if len(c.sel.Types) > 0 {
		_, short, _ := strings.Cut(kind, ":")
		if !slices.ContainsFunc(c.sel.Types, func(t string) bool {
			return t == kind || t == cmp.Or(short, kind) || t == string(group) || t == "room" && group == Surfaces
		}) {
			return false
		}
	}
	return slices.ContainsFunc(rooms, func(id string) bool {
		r := c.rooms[id]
		return (c.sel.Room == "" || id == c.sel.Room) && (c.sel.Storey == "" || r != nil && r.Storey == c.sel.Storey)
	})
}

func (c *counter) matches(props map[string]any) bool {
	for _, w := range c.sel.Where {
		if props[w.Key] != w.Value {
			return false
		}
	}
	return true
}

// add puts n of a thing into the line with the same group, type, name, size and details.
func (c *counter) add(l Line, room string, n float64, basis observation.Provenance, objects ...string) {
	l.Unit = cmp.Or(l.Unit, "pcs")
	key := strings.Join(append([]string{string(l.Group), l.Type, l.Name, l.SizeText("en")}, l.Details...), "\x00")
	line := c.lines[key]
	if line == nil {
		line = &l
		line.Places = []Place{}
		c.lines[key] = line
	}
	line.Count += n
	line.Objects = append(line.Objects, objects...)
	line.Basis.add(basis, n)
	i := slices.IndexFunc(line.Places, func(p Place) bool { return p.Room == room })
	if i < 0 {
		storey := ""
		if r := c.rooms[room]; r != nil {
			storey = c.storeyName(r.Storey)
		}
		line.Places = append(line.Places, Place{Room: room, Name: c.roomName(room), Storey: storey})
		i = len(line.Places) - 1
	}
	line.Places[i].Count = round2(line.Places[i].Count + n)
}

// expect counts n objects for which an order would need the thing, missing when it is not recorded.
func (c *counter) expect(kind, what string, n int, missing bool) {
	key := [2]string{kind, what}
	gap := c.gaps[key]
	if gap == nil {
		gap = &Gap{Type: kind, What: what}
		c.gaps[key] = gap
	}
	gap.Total += n
	if missing {
		gap.Missing += n
	}
}

// detail is "Label: value", or empty when the property is not recorded.
func (c *counter) detail(props map[string]any, key string) string {
	value := props[key]
	if value == nil {
		return ""
	}
	text := property.Text(c.b.Registry, key, value, c.lang)
	if key == geometry.ShutterKey && value != "none" && props[geometry.ShutterStateKey] == string(building.Planned) {
		text += " (" + c.state(building.Planned) + ")" // nobody shall count it as being there
	}
	if p, _ := c.b.Registry.Property(key); p.Unit != "" {
		text += " " + p.Unit
	}
	return property.Label(c.b.Registry, key, c.lang) + ": " + text
}

// details of the properties that are recorded.
func (c *counter) details(props map[string]any, keys ...string) []string {
	var result []string
	for _, key := range keys {
		if text := c.detail(props, key); text != "" {
			result = append(result, text)
		}
	}
	return result
}

// known is the value of a quantity in whole mm, or nil when nobody recorded it.
func known(q geometry.Quantity) *float64 {
	if q.Value == nil || q.Provenance == observation.Assumed && !q.Determined {
		return nil
	}
	v := math.Round(*q.Value)
	return &v
}

// sill is the height of the sill above the floor; one that nobody measured is put at the floor and counts as unknown.
func sill(o *geometry.Opening) *float64 {
	if q := o.SillHeight; q.Value != nil && (q.Provenance != observation.Assumed || *q.Value != 0) {
		return known(q)
	}
	return nil
}

// pending is an opening before lines of like size are formed.
type pending struct {
	line  Line
	room  string
	basis observation.Provenance
	id    string
}

// bySize makes one line of openings that are alike and whose sizes lie within the tolerance.
func (c *counter) bySize(all []pending) {
	value := func(v *float64) float64 {
		if v == nil {
			return -1
		}
		return *v
	}
	alike := func(p pending) string {
		s := p.line.Size
		return strings.Join(append([]string{p.line.Type, s.Reference, fmt.Sprint(s.Width == nil, s.Height == nil, s.Sill == nil)}, p.line.Details...), "\x00")
	}
	slices.SortStableFunc(all, func(a, b pending) int {
		return cmp.Or(cmp.Compare(alike(a), alike(b)), cmp.Compare(value(a.line.Size.Width), value(b.line.Size.Width)),
			cmp.Compare(value(a.line.Size.Height), value(b.line.Size.Height)), cmp.Compare(value(a.line.Size.Sill), value(b.line.Size.Sill)))
	})
	widen := func(low, high, v *float64) (*float64, *float64, bool) {
		if v == nil {
			return nil, nil, true
		}
		a, b := math.Min(*low, *v), math.Max(*high, *v)
		return &a, &b, b-a <= tolerance
	}
	var sizes []*Size
	var of []string
	chosen := make([]int, len(all))
	for i, p := range all {
		s := p.line.Size
		s.WidthMax, s.HeightMax, s.SillMax = s.Width, s.Height, s.Sill
		key := alike(p)
		chosen[i] = -1
		for j, have := range sizes {
			if of[j] != key {
				continue
			}
			w, wm, okW := widen(have.Width, have.WidthMax, s.Width)
			h, hm, okH := widen(have.Height, have.HeightMax, s.Height)
			l, lm, okS := widen(have.Sill, have.SillMax, s.Sill)
			if okW && okH && okS {
				have.Width, have.WidthMax, have.Height, have.HeightMax, have.Sill, have.SillMax = w, wm, h, hm, l, lm
				chosen[i] = j
				break
			}
		}
		if chosen[i] < 0 {
			sizes, of, chosen[i] = append(sizes, s), append(of, key), len(sizes)
		}
	}
	for i, p := range all {
		p.line.Size = sizes[chosen[i]]
		c.add(p.line, p.room, 1, p.basis, p.id)
	}
}

func (c *counter) openings() {
	var all []pending
	for _, o := range c.g.Geometry.Openings {
		var group Group
		switch {
		case o.State == building.Removed:
			continue
		case o.Type == "core:door":
			group = Doors
		case o.Type == "core:passage" || o.Type == "core:niche":
			continue
		default:
			group = Windows
		}
		var rooms []string
		for _, r := range o.Rooms {
			if r != nil {
				rooms = append(rooms, *r)
			}
		}
		if !c.wanted(group, o.Type, rooms...) || !c.matches(o.Props) {
			continue
		}
		room := rooms[0]
		if slices.Contains(rooms, c.sel.Room) {
			room = c.sel.Room
		}
		size := &Size{Width: known(o.Width), Height: known(o.Height), Reference: o.Reference}
		classes := []observation.Provenance{observation.Assumed}
		if size.Width != nil && size.Height != nil {
			classes = []observation.Provenance{o.Width.Provenance, o.Height.Provenance}
		}
		c.expect(o.Type, i18n.T(c.lang, "width"), 1, size.Width == nil)
		c.expect(o.Type, i18n.T(c.lang, "height"), 1, size.Height == nil)
		if group == Windows {
			size.Sill = sill(o)
			c.expect(o.Type, i18n.T(c.lang, "sill height"), 1, size.Sill == nil)
		}
		var details []string
		way, side := c.opening(o)
		if group == Windows {
			c.expect(o.Type, i18n.T(c.lang, "way of opening"), 1, way == "")
		}
		if side != nil {
			c.expect(o.Type, i18n.T(c.lang, "side of the hinges"), 1, !*side)
		}
		if way != "" {
			details = append(details, way)
		}
		keys := []string{geometry.DoorGlassKey, "core.glazing", "core.frame", "core.u_value", "core.shutter", "core.shutter_box", "core.shutter_drive", "core.material", "core.fire_rating", "core.lock", "core.color", "core.manufacturer", "core.year"}
		if group == Windows {
			c.expect(o.Type, property.Label(c.b.Registry, "core.glazing", c.lang), 1, o.Props["core.glazing"] == nil)
			c.expect(o.Type, property.Label(c.b.Registry, "core.frame", c.lang), 1, o.Props["core.frame"] == nil)
		}
		if o.Type == "core:door" {
			glazing, _ := o.Props["core.glazing"].(string)
			said := o.Props[geometry.DoorGlassKey]
			if o.Glass != nil || said == nil && glazing != "" && glazing != "none" {
				c.expect(o.Type, i18n.T(c.lang, "size of the glass"), 1, o.Glass == nil || o.Glass.Panes == nil)
			}
		}
		details = append(details, c.details(o.Props, keys...)...)
		if o.State != "" && o.State != building.Existing {
			details = append(details, c.state(o.State))
		}
		all = append(all, pending{Line{Group: group, Type: o.Type, Name: c.typeName(o.Type), Size: size, Details: details}, room, observation.Weakest(classes...), o.ID})
	}
	c.bySize(append(all, c.roofWindows()...))
}

// roofWindows are the windows in the slopes, also those that were entered by their corners.
func (c *counter) roofWindows() []pending {
	var all []pending
	add := func(id, room string, width, height *float64, props map[string]any, state building.State, basis observation.Provenance) {
		if state == building.Removed || !c.wanted(Windows, geometry.RoofWindowType, room) || !c.matches(props) {
			return
		}
		kind := geometry.RoofWindowType
		size := &Size{Width: width, Height: height}
		c.expect(kind, i18n.T(c.lang, "width"), 1, width == nil)
		c.expect(kind, i18n.T(c.lang, "height"), 1, height == nil)
		c.expect(kind, property.Label(c.b.Registry, "core.glazing", c.lang), 1, props["core.glazing"] == nil)
		var details []string
		if value, _ := props["core.opening_kind"].(string); value != "" {
			details = append(details, property.Text(c.b.Registry, "core.opening_kind", value, c.lang))
		}
		details = append(details, c.details(props, "core.glazing", "core.frame", "core.u_value", "core.shutter", "core.shutter_box", "core.shutter_drive", "core.color", "core.manufacturer", "core.year")...)
		if state != "" && state != building.Existing {
			details = append(details, c.state(state))
		}
		all = append(all, pending{Line{Group: Windows, Type: kind, Name: c.typeName(kind), Size: size, Details: details}, room, basis, id})
	}
	for _, e := range c.g.Geometry.Elements {
		if e.Type != geometry.RoofWindowType {
			continue
		}
		var width, height *float64
		if e.SizeProvenance != observation.Assumed {
			width, height = pointer(math.Round(e.Size[0])), pointer(math.Round(e.Size[1]))
		}
		add(e.ID, deref(e.Room), width, height, e.Props, e.State, observation.Weakest(e.Provenance, e.SizeProvenance))
	}
	for _, r := range c.g.Geometry.Roofs {
		if r.Type == geometry.RoofWindowType {
			add(r.ID, "", nil, nil, r.Props, r.State, r.Provenance)
		}
	}
	return all
}

func pointer(v float64) *float64 { return &v }

// solar counts the panels on the roof.
func (c *counter) solar() {
	for _, f := range c.g.Geometry.Solar {
		if len(f.Panels) == 0 || !c.wanted(Electrical, f.Type, "") || !c.matches(f.Props) {
			continue
		}
		details := []string{fmt.Sprintf("%.0f × %.0f mm", min(f.Size[0], f.Size[1]), max(f.Size[0], f.Size[1]))}
		if f.Power != nil {
			details = append(details, fmt.Sprintf("%g W", *f.Power))
		}
		if f.State != "" && f.State != building.Existing {
			details = append(details, c.state(f.State))
		}
		c.add(Line{Group: Electrical, Type: f.Type, Name: c.typeName(f.Type), Details: details}, "", float64(len(f.Panels)), f.Provenance, f.ID)
	}
}

func (c *counter) state(s building.State) string {
	if s == building.Planned {
		return i18n.T(c.lang, "planned")
	}
	return i18n.T(c.lang, "under construction")
}

// opening describes how a window or door opens. side is nil when nothing has hinges, else whether their side is known.
func (c *counter) opening(o *geometry.Opening) (way string, side *bool) {
	kind := func(value string) string {
		if value == "slide" {
			value = "sliding"
		}
		return property.Text(c.b.Registry, "core.opening_kind", value, c.lang)
	}
	complete := true
	hinged := false
	hinge := func(text string, at *int) string {
		hinged = true
		if at == nil {
			complete = false
			return text
		}
		where := i18n.T(c.lang, "hinges right")
		if left(o, *at) {
			where = i18n.T(c.lang, "hinges left")
		}
		return strings.TrimPrefix(text+", "+where, ", ")
	}
	turns := func(value string) bool { return value == "turn" || value == "tilt_turn" }
	var parts []string
	switch value, _ := o.Props["core.opening_kind"].(string); {
	case len(o.Sashes) > 0:
		for _, s := range o.Sashes {
			text := kind(s.Kind)
			if turns(s.Kind) {
				text = hinge(text, s.Hinge)
			}
			parts = append(parts, text)
		}
		if !left(o, 0) {
			slices.Reverse(parts) // from left to right, as somebody sees them
		}
		way = strings.Join(parts, " | ")
		if len(parts) > 1 {
			way = i18n.T(c.lang, "%d sashes: %s", len(parts), way)
		}
	case value != "":
		way = kind(value)
		if turns(value) {
			way = hinge(way, o.Hinge)
		}
	case o.Type == "core:door":
		way = hinge("", o.Hinge)
	}
	if hinged {
		side = &complete
	}
	return way, side
}

// left says whether jamb number at is on the left of somebody who looks at the opening: from inside, and for a door
// from the side it opens to.
func left(o *geometry.Opening, at int) bool {
	in, out := o.QuadInside, o.QuadOutside
	nx, ny := out[0][0]+out[1][0]-in[0][0]-in[1][0], out[0][1]+out[1][1]-in[0][1]-in[1][1]
	if o.Type == "core:door" && o.Swing != nil && *o.Swing == 1 {
		nx, ny = -nx, -ny
	}
	// jamb 1 is to the right of jamb 0 when the way from 0 to 1 points to the viewer's right, (ny, -nx)
	rightwards := (in[1][0]-in[0][0])*ny-(in[1][1]-in[0][1])*nx > 0
	return rightwards == (at == 0)
}

var kindKeys = map[string]string{"elec:switch": "core.switch_kind", "elec:socket": "core.socket_kind", "net:outlet": "core.outlet_kind", "elec:detector": "elec.detects"}

// thing is an insert or device, placed or only counted.
type thing struct {
	kind, room string
	props      map[string]any
	state      building.State
	basis      observation.Provenance
	n          int
	ids        []string // of the placed node
}

func (c *counter) thing(t thing) {
	group := Other
	switch space, _, _ := strings.Cut(t.kind, ":"); space {
	case "elec", "net":
		group = Electrical
	case "hvac":
		group = Heating
	case "plumb":
		group = Plumbing
	}
	if !c.wanted(group, t.kind, t.room) || !c.matches(t.props) {
		return
	}
	var keys []string
	if key := kindKeys[t.kind]; key != "" {
		keys = append(keys, key)
		c.expect(t.kind, property.Label(c.b.Registry, key, c.lang), t.n, t.props[key] == nil)
	}
	details := c.details(t.props, append(keys, "plumb.bowls", "plumb.taps", "core.color", "core.manufacturer", "core.year")...)
	unrecorded := len(keys) > 0 && t.props[keys[0]] == nil
	if unrecorded {
		details = append([]string{i18n.T(c.lang, "kind not recorded")}, details...)
	}
	if t.state != "" && t.state != building.Existing {
		details = append(details, c.state(t.state))
	}
	c.add(Line{Group: group, Type: t.kind, Name: c.typeName(t.kind), Details: details, Unrecorded: unrecorded}, t.room, float64(t.n), t.basis, t.ids...)
}

func (c *counter) frame(room string, gangs, n int, basis observation.Provenance, ids ...string) {
	if !c.wanted(Frames, "frame", room) || len(c.sel.Where) > 0 {
		return
	}
	detail := i18n.T(c.lang, "1 gang")
	if gangs > 1 {
		detail = i18n.T(c.lang, "%d gangs", gangs)
	}
	c.add(Line{Group: Frames, Type: "frame", Name: c.typeName("frame"), Details: []string{detail}}, room, float64(n), basis, ids...)
}

// fittings counts the placed nodes and the counted entries, and returns a note for every room that has both of a type.
func (c *counter) fittings() []string {
	type frame struct {
		room   string
		size   int
		basis  []observation.Provenance
		ids    []string
		wanted bool // something in it has a cover frame
	}
	frames := map[string]*frame{}
	var order []string
	placed := map[[2]string]bool{}
	var nodes []*geometry.Node
	for _, s := range c.g.Geometry.Systems {
		nodes = append(nodes, s.Nodes...)
	}
	for _, n := range nodes {
		if n.State == building.Removed || n.Ground != nil {
			continue
		}
		placed[[2]string{n.Room, n.Type}] = true
		c.thing(thing{n.Type, n.Room, n.Props, n.State, n.Provenance, 1, []string{n.ID}})
		// whatever shares a frame, also a blank cover, takes its place in it
		id, size := n.ID, 1
		if n.Gang != nil {
			id, size = n.Gang.ID, n.Gang.Count
		} else if !building.HasFrame(n.Type) {
			continue
		}
		if frames[id] == nil {
			frames[id] = &frame{room: n.Room, size: size}
			order = append(order, id)
		}
		f := frames[id]
		f.basis, f.ids = append(f.basis, n.Provenance), append(f.ids, n.ID)
		f.wanted = f.wanted || n.Props[cover] != false
	}
	for _, id := range order {
		if f := frames[id]; f.wanted {
			c.frame(f.room, f.size, 1, observation.Weakest(f.basis...), f.ids...)
		}
	}
	var notes []string
	for _, f := range c.b.Fittings {
		basis := (&observation.Observation{Source: f.Source}).Provenance()
		gangs := max(f.Gangs, 1)
		c.thing(thing{f.Type, f.Room, f.Props, "", basis, f.Count * gangs, nil})
		if building.HasFrame(f.Type) && f.Props[cover] != false && c.matches(f.Props) {
			c.frame(f.Room, gangs, f.Count, basis)
		}
		if placed[[2]string{f.Room, f.Type}] && c.wanted(Electrical, f.Type, f.Room) {
			placed[[2]string{f.Room, f.Type}] = false // say it once
			notes = append(notes, i18n.T(c.lang, "%s, %s: some are placed in the plan and some only counted. Check that none is counted twice.", c.roomName(f.Room), c.typeName(f.Type)))
		}
	}
	return notes
}

// onOutline says whether a point of the plan lies on the outline of a room, not on a hole inside it.
func onOutline(x, y float64, outline plane.Ring) bool {
	for i, a := range outline {
		b := outline[(i+1)%len(outline)]
		dx, dy := b[0]-a[0], b[1]-a[1]
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = min(max(((x-a[0])*dx+(y-a[1])*dy)/l, 0), 1)
		}
		if math.Hypot(x-a[0]-t*dx, y-a[1]-t*dy) <= 5 {
			return true
		}
	}
	return false
}

// along walks the edges of a floor or ceiling that lie on the outline of the room, those that only one facet has: it
// returns their length in the plan and the area between them and height zero.
func along(s *geometry.Surface, outline plane.Ring) (length, area float64) {
	if s == nil {
		return 0, 0
	}
	type end [2]float64
	type edge [2]end
	key := func(a, b geometry.Point3) edge {
		p, q := end{a[0], a[1]}, end{b[0], b[1]}
		if p[0] > q[0] || p[0] == q[0] && p[1] > q[1] {
			p, q = q, p
		}
		return edge{p, q}
	}
	count := map[edge]int{}
	var edges [][2]geometry.Point3
	for _, f := range s.Facets {
		for i := range f {
			a, b := f[i], f[(i+1)%len(f)]
			count[key(a, b)]++
			edges = append(edges, [2]geometry.Point3{a, b})
		}
	}
	for _, e := range edges {
		a, b := e[0], e[1]
		if count[key(a, b)] == 1 && onOutline((a[0]+b[0])/2, (a[1]+b[1])/2, outline) {
			l := math.Hypot(b[0]-a[0], b[1]-a[1])
			length, area = length+l, area+l*(a[2]+b[2])/2
		}
	}
	return length, area
}

// wallArea is the area of the walls of a room, openings included, in m²: ceiling minus floor, all the way round. It is
// not ok when the ceiling does not reach all the way round, as then nothing says how high the walls are there. A floor
// may stop short of a wall, at a stair; the floor along the other walls gives its height there.
func wallArea(r *geometry.Room) (float64, bool) {
	// under a level ceiling the clear height says it, also where the ceiling is boxed in at a corner
	if h := r.ClearHeight; h.Max-h.Min <= level {
		return r.Perimeter * (h.Min + h.Max) / 2 / 1e6, true
	}
	below, floor := along(r.Floor, r.Polygon)
	above, ceiling := along(r.Ceiling, r.Polygon)
	if math.Abs(above-r.Perimeter) > r.Perimeter/100 || below < r.Perimeter/2 {
		return 0, false
	}
	return (ceiling/above - floor/below) * r.Perimeter / 1e6, true
}

// aboveFloor is how far the bottom of an opening lies above the floor of one of its rooms, in mm. The sill of the
// model is measured from one side only; the floor on the other side may be higher or lower.
func aboveFloor(o *geometry.Opening, r *geometry.Room) float64 {
	a, b := o.QuadInside[0], o.QuadInside[1]
	x, y := (a[0]+b[0])/2, (a[1]+b[1])/2
	// the height of the floor at the point of its edge that is nearest to the opening
	nearest, floor := math.Inf(1), 0.0
	if r.Floor != nil {
		for _, f := range r.Floor.Facets {
			for i, p := range f {
				q := f[(i+1)%len(f)]
				dx, dy := q[0]-p[0], q[1]-p[1]
				t := 0.0
				if l := dx*dx + dy*dy; l > 0 {
					t = min(max(((x-p[0])*dx+(y-p[1])*dy)/l, 0), 1)
				}
				if d := math.Hypot(x-p[0]-t*dx, y-p[1]-t*dy); d < nearest {
					nearest, floor = d, p[2]+t*(q[2]-p[2])
				}
			}
		}
	}
	if math.IsInf(nearest, 1) {
		return *sill(o) // no floor to measure from
	}
	return (a[2]+b[2])/2 - floor
}

func (c *counter) surfaces() {
	if len(c.sel.Where) > 0 {
		return
	}
	for _, r := range c.g.Geometry.Rooms {
		if r.State == building.Removed {
			continue
		}
		line := func(kind, unit string, value float64, classes ...observation.Provenance) {
			c.add(Line{Group: Surfaces, Type: kind, Name: c.typeName(kind), Unit: unit}, r.ID, round2(value), observation.Weakest(classes...), r.ID)
		}
		// what takes away from wall and skirting
		var holes, gaps float64
		sizes, sills := true, true
		for _, o := range c.g.Geometry.Openings {
			if o.Type == "core:niche" || o.State == building.Removed || !slices.ContainsFunc(o.Rooms[:], func(id *string) bool { return id != nil && *id == r.ID }) {
				continue
			}
			w, h := known(o.Width), known(o.Height)
			if w == nil || h == nil {
				sizes = false
				continue
			}
			// as measured, not rounded as in the lines: half a millimetre shows in the sum
			width, height := *o.Width.Value, *o.Height.Value
			holes += width * height / 1e6
			switch {
			// a door or passage always interrupts, whatever its threshold
			case o.Type == "core:door" || o.Type == "core:passage":
				gaps += width / 1000
			case sill(o) == nil:
				sills = false // a window that may or may not reach the floor
			case aboveFloor(o, r) < skirtingHeight:
				gaps += width / 1000
			}
		}
		if c.wanted(Surfaces, "floor", r.ID) {
			area := r.Area.Value != nil && r.Area.Determined
			c.expect("floor", i18n.T(c.lang, "area"), 1, !area)
			if area {
				line("floor", "m2", *r.Area.Value, r.Area.Provenance)
			}
		}
		if c.wanted(Surfaces, "wall", r.ID) {
			area, round := wallArea(r)
			ok := r.Area.Determined && r.ClearHeight.Determined && sizes && round
			c.expect("wall", i18n.T(c.lang, "area"), 1, !ok)
			if ok {
				line("wall", "m2", max(area-holes, 0), r.Provenance, r.ClearHeight.Provenance)
			}
		}
		if c.wanted(Surfaces, "skirting", r.ID) {
			ok := r.Area.Determined && sizes && sills
			c.expect("skirting", i18n.T(c.lang, "length"), 1, !ok)
			if ok {
				line("skirting", "m", max(r.Perimeter/1000-gaps, 0), r.Provenance)
			}
		}
	}
}

// SizeText is the size of a line as people read it, empty when it has none.
func (l Line) SizeText(lang string) string {
	if l.Size == nil {
		return ""
	}
	// whole centimetres, from the smallest to the largest of the line
	cm := func(low, high *float64) string {
		if low == nil {
			return "?"
		}
		text := canon.FormatNumber(math.Round(*low / 10))
		if high != nil && math.Round(*high/10) != math.Round(*low/10) {
			text += "–" + canon.FormatNumber(math.Round(*high/10))
		}
		return text
	}
	text := fmt.Sprintf("%s × %s cm", cm(l.Size.Width, l.Size.WidthMax), cm(l.Size.Height, l.Size.HeightMax))
	if l.Size.Sill != nil {
		text += ", " + i18n.T(lang, "sill %s cm", cm(l.Size.Sill, l.Size.SillMax))
	}
	if reference := referenceName(l.Size.Reference, lang); reference != "" {
		text += " (" + reference + ")"
	}
	return text
}

func referenceName(reference, lang string) string {
	switch reference {
	case "structural":
		return i18n.T(lang, "structural opening")
	case "finished":
		return i18n.T(lang, "finished opening")
	}
	return reference
}
