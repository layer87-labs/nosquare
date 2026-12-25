package survey

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

// The shutters and blinds outside of all windows, with what somebody measured for them. Nothing is taken off or added:
// what to order is for the one who takes the measures for it.

// ShuttersArgs choose the window to change.
type ShuttersArgs struct {
	Opening string `json:"opening,omitempty"`
}

// ShuttersAnswer lists the windows and doors to the outside.
type ShuttersAnswer struct {
	Count   int             `json:"count"`
	Windows []ShutterWindow `json:"windows"`
	Next    int             `json:"next_offset,omitempty"`
	Notice  string          `json:"notice"`
	// Edit and Places are for the page: the window to change, and where the cable of a motor can come from.
	Edit   *ShutterWindow `json:"edit,omitempty"`
	Places []BoxPlace     `json:"places,omitempty"`
	// Choices are the values by property, Names the measures in words.
	Choices map[string][]Choice `json:"choices,omitempty"`
	Names   map[string]string   `json:"names,omitempty"`
}

// ShutterWindow is a window or a door to the outside with its shutter.
type ShutterWindow struct {
	ID     string `json:"id"`
	Number int    `json:"number,omitempty"` // as on a measuring sheet; a roof window has none
	Name   string `json:"name,omitempty"`
	Type   string `json:"type"`
	Kind   string `json:"kind"` // the type in words
	Storey string `json:"storey"`
	Room   string `json:"room,omitempty"`
	// Recorded is false as long as nobody has said whether there is a shutter. Without one Shutter is missing.
	Recorded bool                `json:"recorded"`
	Shutter  *geometry.Shutter   `json:"shutter,omitempty"`
	Missing  []string            `json:"missing,omitempty"` // measures nobody has taken yet
	Sources  map[string]string   `json:"sources,omitempty"` // of the measures: survey, plan, statement, assumption ...
	Extremes map[string]*Extreme `json:"extremes,omitempty"`
	Motor    string              `json:"motor,omitempty"` // device id
	Planned  bool                `json:"motor_planned,omitempty"`
	// What somebody knows about the motor and its cable, as it was entered, and from where.
	MotorData string `json:"motor_data,omitempty"`
	CableData string `json:"cable_data,omitempty"`
	DataFrom  string `json:"motor_data_from,omitempty"`
}

// Extreme is the smallest and the largest of the widths or heights outside, in mm, and where each comes from.
type Extreme struct {
	Smallest       float64 `json:"smallest"`
	Largest        float64 `json:"largest"`
	SmallestSource string  `json:"smallest_source"`
	LargestSource  string  `json:"largest_source"`
}

// ShutterNotice stands wherever the measures are shown.
const ShutterNotice = "Measured sizes, no order sizes. Before ordering, have somebody measure again or follow the instructions of the manufacturer."

func (j *job) windows(now *state) []ShutterWindow {
	lang := j.Input.Tool.Language
	names, shutters, numbers := j.names(now), geometry.Shutters(now.b), survey.OpeningNumbers(now.b)
	kind := func(name, category string) string {
		words := now.b.Registry.Describe(name, category).Names
		return cmp.Or(words[i18n.Language(lang)], words["en"], name)
	}
	said := func(n building.Named) string {
		if text := n.Names[i18n.Language(lang)]; text != "" || n.Name == nil {
			return text
		}
		return *n.Name
	}
	room := func(id string) string {
		if r := now.b.Room(id); r != nil && r.Name != nil {
			return names(id, *r.Name)
		}
		return names(id, id)
	}
	storeys, motors := map[string]string{}, map[string]*building.Node{}
	for _, s := range now.b.Systems {
		for _, n := range s.Nodes {
			if of, _ := n.Props[geometry.ShutterMotorOf].(string); n.Type == geometry.ShutterMotorType && n.State != building.Removed {
				motors[of] = n
			}
		}
	}
	all := []ShutterWindow{}
	add := func(w ShutterWindow, props map[string]any) {
		w.Recorded = props[geometry.ShutterKey] != nil
		w.MotorData = property.Said(props[geometry.ShutterMotorKey])
		w.CableData = property.Said(props[geometry.ShutterCableKey])
		w.DataFrom, _ = props[geometry.ShutterMotorFromKey].(string)
		if w.Shutter = shutters[w.ID]; w.Shutter != nil {
			w.Sources = map[string]string{}
			for param, o := range w.Shutter.Rows {
				w.Sources[param] = o.Source
			}
			if w.Type != geometry.RoofWindowType {
				for _, param := range w.Shutter.Wanted() {
					if _, ok := w.Shutter.Measures[param]; !ok {
						w.Missing = append(w.Missing, param)
					}
				}
			}
			for _, param := range geometry.ShutterMeasures[:5] {
				q, ok := w.Shutter.Measures[param]
				if !ok || q.Value == nil {
					continue
				}
				side := strings.Split(param, "_")[1]
				value, source := *q.Value, w.Sources[param]
				if x := w.Extremes[side]; x != nil {
					if value < x.Smallest || value == x.Smallest && source == "survey" {
						x.Smallest, x.SmallestSource = value, source
					}
					if value > x.Largest || value == x.Largest && source == "survey" {
						x.Largest, x.LargestSource = value, source
					}
				} else {
					if w.Extremes == nil {
						w.Extremes = map[string]*Extreme{}
					}
					w.Extremes[side] = &Extreme{value, value, source, source}
				}
			}
		}
		if m := motors[w.ID]; m != nil {
			w.Motor, w.Planned = m.ID, m.State == building.Planned
		}
		all = append(all, w)
	}
	for _, s := range now.b.Storeys {
		storeys[s.ID] = cmp.Or(said(s.Named), s.ID)
		first := len(all)
		for _, o := range s.Openings {
			rooms := j.inside(now, o)
			outside := (strings.Contains(o.Type, "window") || strings.Contains(o.Type, "door")) && len(rooms) < 2
			if o.State == building.Removed || !outside && o.Props[geometry.ShutterKey] == nil {
				continue
			}
			w := ShutterWindow{ID: o.ID, Number: numbers[o.ID], Name: said(o.Named), Type: o.Type, Kind: kind(o.Type, "opening"), Storey: storeys[s.ID]}
			if len(rooms) > 0 {
				w.Room = room(rooms[0])
			}
			add(w, o.Props)
		}
		slices.SortStableFunc(all[first:], func(a, b ShutterWindow) int { return cmp.Compare(a.Number, b.Number) })
	}
	for _, e := range now.b.Elements {
		if e.Type != geometry.RoofWindowType || e.State == building.Removed {
			continue
		}
		w := ShutterWindow{ID: e.ID, Name: said(e.Named), Type: e.Type, Kind: kind(e.Type, "element")}
		if at := slices.IndexFunc(now.result.Geometry.Elements, func(x *geometry.Element) bool { return x.ID == e.ID }); at >= 0 {
			x := now.result.Geometry.Elements[at]
			w.Storey = storeys[x.Storey]
			if x.Room != nil {
				w.Room = room(*x.Room)
			}
		}
		add(w, e.Props)
	}
	return all
}

// inside are the rooms an opening leads to.
func (j *job) inside(now *state, o *building.Opening) []string {
	var rooms []string
	if w := now.b.Wall(o.Host); w != nil {
		for _, f := range w.Faces {
			if f.Room != "" {
				rooms = append(rooms, f.Room)
			}
		}
	}
	return rooms
}

func (j *job) shutters(now *state) (*Result, error) {
	var args ShuttersArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	all := j.windows(now)
	a := ShuttersAnswer{Count: len(all), Windows: all, Notice: i18n.T(j.Input.Tool.Language, ShutterNotice)}
	a.Choices, a.Names = map[string][]Choice{}, map[string]string{}
	for _, key := range []string{geometry.ShutterKey, geometry.ShutterBoxKey, geometry.ShutterAccessKey, geometry.ShutterDriveKey, geometry.ShutterSideKey, geometry.ShutterStateKey, geometry.ShutterMotorFromKey} {
		if p, ok := now.b.Registry.Property(key); ok {
			for _, c := range p.Choices {
				a.Choices[key] = append(a.Choices[key], Choice{Type: c.Value, Name: cmp.Or(c.Names[i18n.Language(j.Input.Tool.Language)], c.Names["en"])})
			}
		}
	}
	texts := survey.TextsFor(j.Input.Tool.Language)
	for _, param := range geometry.ShutterMeasures {
		a.Names[param] = texts.Get(param)
	}
	if args.Opening != "" {
		i := slices.IndexFunc(all, func(w ShutterWindow) bool { return w.ID == args.Opening })
		if i < 0 {
			return nil, fault.New(fault.Ref, args.Opening, "there is no such window")
		}
		a.Edit = &all[i]
		_, places := j.everything(now)
		for _, p := range places {
			p.Objects = slices.DeleteFunc(slices.Clone(p.Objects), func(o Object) bool {
				n := now.b.Node(o.ID)
				return n == nil || !strings.HasPrefix(n.Type, "elec:") ||
					!slices.ContainsFunc([]string{"board", "switch", "button", "junction_box", "actuator"}, func(part string) bool { return strings.Contains(n.Type, part) })
			})
			if len(p.Objects) > 0 {
				a.Places = append(a.Places, p)
			}
		}
	}
	return answeredWithin(a, visibleJSON, planBytes)
}

func (j *job) shutterPage(now *state, offset int) (*Result, error) {
	all := j.windows(now)
	shown, next := page(all, offset, 200, pageBytes)
	return answered(ShuttersAnswer{Count: len(all), Windows: shown, Next: next, Notice: i18n.T(j.Input.Tool.Language, ShutterNotice)})
}

// ShutterArgs write the shutter of a window. The texts are the whole truth: an empty one says that it is not known. A
// measure that is left out stays as it is.
type ShutterArgs struct {
	Opening  string             `json:"opening"`
	Also     []string           `json:"also,omitempty"` // windows that get what was answered; what is empty stays there as it is, and side, motor, cable and measures are not copied
	Kind     string             `json:"kind"`
	State    string             `json:"state,omitempty"`
	Box      string             `json:"box,omitempty"`
	Access   string             `json:"access,omitempty"`
	Drive    string             `json:"drive,omitempty"`
	Side     string             `json:"side,omitempty"`
	Motor    string             `json:"motor,omitempty"`    // what is known of the motor, as it stands on it
	Cable    string             `json:"cable,omitempty"`    // the same of its cable
	From     string             `json:"from,omitempty"`     // where both come from
	Measures map[string]float64 `json:"measures,omitempty"` // mm
	Source   string             `json:"source,omitempty"`   // of the measures
	Forget   []string           `json:"forget,omitempty"`   // measures that were wrong: nobody knows them any more
	All      bool               `json:"all,omitempty"`      // the form showed all measures, not only those this shutter needs
}

const (
	mostWindows = 200
	mostLetters = 200 // of what is known of a motor or a cable
)

// how sure a measure is by where it comes from, in mm
var shutterSigma = map[string]float64{"survey": 3, "plan": 10, "statement": statedSigma, "assumption": 50}

func (j *job) shutter(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args ShutterArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	if len(args.Also) > mostWindows {
		return nil, fault.New(fault.Limit, "also", "at most %d windows at once", mostWindows)
	}
	if args.Kind == "none" {
		args = ShutterArgs{Opening: args.Opening, Also: args.Also, Kind: args.Kind}
	} else if (&geometry.Shutter{Kind: args.Kind}).HasLeaves() {
		args.Box, args.Access = "", ""
	}
	there, _ := now.b.Props(args.Opening)
	for _, x := range []struct {
		key  string
		text *string
	}{{geometry.ShutterMotorKey, &args.Motor}, {geometry.ShutterCableKey, &args.Cable}} {
		*x.text = oneLine(property.Said(*x.text))
		if before := property.Said(there[x.key]); *x.text == oneLine(before) {
			*x.text = before // entered another way, where a text may be longer
		} else if n := utf8.RuneCountInString(*x.text); n > mostLetters {
			return nil, fault.New(fault.Limit, x.key, "%s: the text has %d letters, at most %d fit", property.Label(now.b.Registry, x.key, i18n.Language(t.Language)), n, mostLetters)
		}
	}
	if args.Motor == "" && args.Cable == "" {
		args.From = ""
	}
	known := map[string]bool{}
	for _, w := range j.windows(now) {
		known[w.ID] = true
		if w.ID == args.Opening && w.Type == geometry.RoofWindowType && len(args.Measures) > 0 {
			return nil, fault.New(fault.Usage, "measures", "these measures are those of a wall; what fits a roof window goes by the window itself")
		}
	}
	// what this kind does not have is gone, everything else that is empty was not answered
	gone := map[string]bool{geometry.ShutterBoxKey: true, geometry.ShutterAccessKey: true}
	switch {
	case args.Kind == "none":
		for _, key := range []string{geometry.ShutterStateKey, geometry.ShutterDriveKey, geometry.ShutterMotorKey, geometry.ShutterCableKey, geometry.ShutterMotorFromKey} {
			gone[key] = true
		}
	case !(&geometry.Shutter{Kind: args.Kind}).HasLeaves():
		clear(gone)
	}
	var settings []property.Setting
	for i, id := range append([]string{args.Opening}, args.Also...) {
		if !known[id] {
			return nil, fault.New(fault.Ref, id, "there is no such window")
		}
		props, _ := now.b.Props(id)
		values := []struct{ key, text string }{{geometry.ShutterKey, args.Kind}, {geometry.ShutterStateKey, args.State}, {geometry.ShutterBoxKey, args.Box},
			{geometry.ShutterAccessKey, args.Access}, {geometry.ShutterDriveKey, args.Drive}}
		own := []struct{ key, text string }{{geometry.ShutterMotorKey, args.Motor}, {geometry.ShutterCableKey, args.Cable}, {geometry.ShutterMotorFromKey, args.From}}
		if i == 0 {
			values = append(append(values, own...), struct{ key, text string }{geometry.ShutterSideKey, args.Side})
		} else if args.Kind == "none" { // there is nothing left that has a motor
			values = append(values, own...)
		}
		for _, v := range values {
			if v.text == "" && (props[v.key] == nil || i > 0 && !gone[v.key]) {
				if v.key != geometry.ShutterDriveKey || i == 0 || args.Kind != "roller" || props[geometry.ShutterKey] != "roller_electric" {
					continue // nobody knew it, nobody knows it, or another window knows better
				}
				v.text = "motor" // the old kind said so in one word with the roller
			}
			value, err := property.Read(now.b.Registry, v.key, v.text)
			if err != nil {
				return nil, err
			}
			settings = append(settings, property.Setting{Target: id, Key: v.key, Value: value})
		}
	}
	rows, err := property.Rows(now.b, settings, property.Origin{Source: "statement", By: t.By, Date: t.day()})
	if err != nil {
		return nil, err
	}
	if err := args.shown(now.b, survey.TextsFor(t.Language)); err != nil {
		return nil, err
	}
	measured, err := shutterRows(now.b, args)
	if err != nil {
		return nil, err
	}
	if gone[geometry.ShutterBoxKey] { // the box is gone, and its measures with it
		for _, id := range append([]string{args.Opening}, args.Also...) {
			for _, param := range geometry.BoxMeasures {
				if id == args.Opening && slices.Contains(args.Forget, param) {
					continue
				}
				measured = append(measured, building.Replace(nil, now.b.Values(id, param), "taken back: this shutter has no box")...)
			}
		}
	}
	if rows = append(rows, measured...); len(rows) == 0 {
		return nil, fault.New(fault.Usage, "", "nothing has changed")
	}
	store := storage.NewMemory(now.files)
	if _, err := now.b.Add(ctx, store, t.day()+"-shutters", rows, building.AddOptions{By: t.By, Time: t.Time, Confirmed: true}); err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, store)
	if err != nil {
		return nil, err
	}
	return j.changed(ctx, now, files, Change{})
}

// shown refuses a measure that the form does not ask for with these choices: somebody typed it, and then the field went.
func (args *ShutterArgs) shown(b *building.Building, names survey.Texts) error {
	s := &geometry.Shutter{Kind: args.Kind, Box: args.Box, State: building.State(args.State)}
	wanted := s.Wanted()
	for _, param := range geometry.ShutterMeasures {
		if _, given := args.Measures[param]; !given || slices.Contains(wanted, param) {
			continue
		}
		if box := slices.Contains(geometry.BoxMeasures, param); box && !s.HasBox() || !args.All && len(b.Values(args.Opening, param)) == 0 {
			return fault.New(fault.Usage, param, "%s: a value was typed, but this measure does not belong to what is chosen. Show all measures and check it, or empty the field", names.Get(param))
		}
	}
	return nil
}

func shutterRows(b *building.Building, args ShutterArgs) ([]*canon.Node, error) {
	source := cmp.Or(args.Source, "survey")
	sigma, ok := shutterSigma[source]
	if !ok {
		return nil, fault.New(fault.Usage, "source", "the source is survey, plan, statement or assumption")
	}
	var rows []*canon.Node
	given := 0
	for _, param := range geometry.ShutterMeasures {
		old := b.Values(args.Opening, param)
		if slices.Contains(args.Forget, param) {
			given++
			if _, both := args.Measures[param]; both {
				return nil, fault.New(fault.Usage, param, "give a new value or say that it is not known, not both")
			}
			rows = append(rows, building.Replace(nil, old, "taken back: not known")...)
			continue
		}
		value, ok := args.Measures[param]
		if !ok {
			continue
		}
		if low, high := survey.ShutterBounds(param); value < low || value > high {
			return nil, fault.New(fault.Usage, param, "%g mm cannot be right; it is between %g and %g mm. Give millimetres, not centimetres", value, low, high)
		}
		given++
		row := fields("kind", "dimension", "target", args.Opening, "param", param, "value", value, "sigma", sigma, "source", source)
		rows = append(rows, building.Replace(row, old, "replaced by a new value")...)
	}
	if given != len(args.Measures)+len(args.Forget) {
		return nil, fault.New(fault.Usage, "measures", "there is no such measure of a shutter")
	}
	return rows, nil
}
