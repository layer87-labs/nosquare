package survey

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"

	"github.com/layer87-labs/nosquare/arrange"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/object"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

// What is built in and is no furniture: steps, partitions, a terrace roof, glass in doors, bowls and taps, detectors.
// This is for the form in the browser. An AI client does the same with edit_model.

// PartTemplates are those of the form, in its order.
var PartTemplates = []string{"steps", "partition", "shower-screen", terraceRoof}

const terraceRoof = "terrace-roof"

// partKeys are the properties the form asks for by the type of a device.
var partKeys = map[string][]string{
	"plumb:basin":        {"plumb.bowls", "plumb.taps"},
	"plumb:kitchen_sink": {"plumb.bowls", "plumb.taps"},
	"elec:detector":      {"elec.detects"},
}

// PartsAnswer is what the page shows.
type PartsAnswer struct {
	Walls     []PartWall          `json:"walls"`
	Placed    []PartObject        `json:"placed"`
	Doors     []PartDoor          `json:"doors"`
	Devices   []PartDevice        `json:"devices"`
	Others    []PartOther         `json:"others,omitempty"`
	Templates []PartTemplate      `json:"templates"`
	Choices   map[string][]Choice `json:"choices"`
}

// PartWall is a straight wall of a room between two of its corners, seen from inside from left to right.
type PartWall struct {
	Room     string   `json:"room"`
	Name     string   `json:"name"` // of the room
	Storey   string   `json:"storey"`
	Wall     string   `json:"wall"` // 1-2
	Length   float64  `json:"length"`
	Openings []string `json:"openings,omitempty"` // types in words
	Outside  bool     `json:"outside,omitempty"`  // with the garden or the street behind it
	thick    float64
	marks    [2]string
	room     *survey.Room
}

// PartObject is one that somebody has placed.
type PartObject struct {
	ID       string               `json:"id"`
	Template string               `json:"template"`
	Name     string               `json:"name"`
	Room     string               `json:"room,omitempty"`
	Sizes    map[string]PartValue `json:"sizes"`
}

// PartValue is a value with where it comes from; without a source nobody entered it and the drawing shows a usual one.
type PartValue struct {
	Value  float64 `json:"value"`
	Source string  `json:"source,omitempty"`
}

// PartDoor is a door with its glass.
type PartDoor struct {
	ID    string               `json:"id"`
	Name  string               `json:"name,omitempty"`
	Rooms []string             `json:"rooms,omitempty"`
	Glass string               `json:"glass,omitempty"` // none, part, full or not known
	Sizes map[string]PartValue `json:"sizes,omitempty"`
	Shown bool                 `json:"shown,omitempty"` // the pane is drawn
}

// PartDevice is a washbasin, a sink or a detector.
type PartDevice struct {
	ID     string            `json:"id"`
	Type   string            `json:"type"`
	Kind   string            `json:"kind"`
	Name   string            `json:"name,omitempty"`
	Room   string            `json:"room,omitempty"`
	Values map[string]string `json:"values"`
}

// PartTemplate says between which limits its measures lie.
type PartTemplate struct {
	Name   string      `json:"name"`
	Type   string      `json:"type"`          // in words
	Own    bool        `json:"own,omitempty"` // the building has a template of its own with this name, which the form does not know
	Params []PartParam `json:"params"`
}

// PartParam is one measure.
type PartParam struct {
	Name  string  `json:"name"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Whole bool    `json:"whole,omitempty"` // a number of things
}

func (j *job) partNames(now *state) (typeName func(kind, category string) string, said func(building.Named) string, room func(string) string) {
	lang, names := j.Input.Tool.Language, j.names(now)
	typeName = func(kind, category string) string {
		words := now.b.Registry.Describe(kind, category).Names
		return cmp.Or(words[i18n.Language(lang)], words["en"], kind)
	}
	said = func(n building.Named) string {
		if text := n.Names[i18n.Language(lang)]; text != "" || n.Name == nil {
			return text
		}
		return *n.Name
	}
	room = func(id string) string {
		if r := now.b.Room(id); r != nil && r.Name != nil {
			return names(id, *r.Name)
		}
		return names(id, id)
	}
	return typeName, said, room
}

func (j *job) partWalls(ctx context.Context, now *state) ([]PartWall, error) {
	c, err := j.catalogue(ctx, now)
	if err != nil {
		return nil, err
	}
	typeName, _, _ := j.partNames(now)
	walls := []PartWall{}
	for _, s := range c.Storeys {
		for _, r := range s.Rooms {
			for i, p := range r.Corners {
				q := r.Corners[(i+1)%len(r.Corners)]
				from, to := r.Positions[p], r.Positions[q]
				length := plane.Dist(from, to)
				if length < 300 {
					continue
				}
				x := PartWall{Room: r.ID, Name: r.Name, Storey: s.Name, Wall: r.Marks[p] + "-" + r.Marks[q], Length: math.Round(length), marks: [2]string{r.Marks[p], r.Marks[q]}, room: r}
				for _, w := range now.result.Geometry.Walls {
					if w.External && w.State != building.Removed && slices.ContainsFunc(w.Faces, func(f geometry.WallFace) bool {
						return f.Room != nil && *f.Room == r.ID && slices.Contains(f.Points, p) && slices.Contains(f.Points, q)
					}) {
						x.Outside, x.thick = true, w.Thickness.Mean
					}
				}
				u := plane.Unit(from, to)
				for _, o := range now.result.Geometry.Openings {
					for side, quad := range [2][4]geometry.Point3{o.QuadInside, o.QuadOutside} {
						if o.Rooms[side] == nil || *o.Rooms[side] != r.ID || o.State == building.Removed {
							continue
						}
						middle := plane.Mid(quad[0].Plan(), quad[1].Plan()).Sub(from)
						if along := middle.Dot(u); math.Abs(middle.Dot(plane.Left(u))) < 50 && along > 0 && along < length {
							x.Openings = append(x.Openings, typeName(o.Type, "opening"))
						}
					}
				}
				walls = append(walls, x)
			}
		}
	}
	return walls, nil
}

func partValue(b *building.Building, target, param string, usual float64) PartValue {
	if all := b.Values(target, param); len(all) > 0 && len(all[len(all)-1].Value) > 0 {
		last := all[len(all)-1]
		return PartValue{last.Value[0], last.Source}
	}
	return PartValue{Value: usual}
}

func (j *job) parts(ctx context.Context, now *state) (*Result, error) {
	typeName, said, room := j.partNames(now)
	walls, err := j.partWalls(ctx, now)
	if err != nil {
		return nil, err
	}
	a := PartsAnswer{Walls: walls, Placed: []PartObject{}, Doors: []PartDoor{}, Devices: []PartDevice{}, Choices: map[string][]Choice{}}
	templateName := func(name string) string {
		t := now.b.Template(name).Object
		return cmp.Or(t.Names[i18n.Language(j.Input.Tool.Language)], t.Name)
	}
	for _, name := range PartTemplates {
		t := object.Library()[name]
		x := PartTemplate{Name: name, Type: cmp.Or(t.Object.Names[i18n.Language(j.Input.Tool.Language)], t.Object.Name), Own: !isPart(now.b, name)}
		for _, p := range t.Params {
			x.Params = append(x.Params, PartParam{p.Name, *p.Min, *p.Max, p.Whole})
		}
		a.Templates = append(a.Templates, x)
	}
	for _, e := range now.b.Elements {
		if e.Object == "" || e.State == building.Removed {
			continue
		}
		if !isPart(now.b, e.Object) {
			if e.Placement != nil && e.Placement.Host.Room != "" {
				a.Others = append(a.Others, PartOther{ID: e.ID, Name: cmp.Or(said(e.Named), templateName(e.Object)), Room: room(e.Placement.Host.Room), Fixed: arrange.BuiltIn(now.b, e)})
			}
			continue
		}
		x := PartObject{ID: e.ID, Template: e.Object, Name: cmp.Or(said(e.Named), templateName(e.Object)), Sizes: map[string]PartValue{}}
		if e.Placement != nil && e.Placement.Host.Room != "" {
			x.Room = room(e.Placement.Host.Room)
		}
		for _, p := range now.b.Template(x.Template).Params {
			x.Sizes[p.Name] = partValue(now.b, e.ID, p.Name, p.Default)
		}
		a.Placed = append(a.Placed, x)
	}
	for _, o := range now.result.Geometry.Openings {
		if o.Type != "core:door" || o.State == building.Removed {
			continue
		}
		x := PartDoor{ID: o.ID, Name: said(o.Named), Sizes: map[string]PartValue{}}
		for _, r := range o.Rooms {
			if r != nil {
				x.Rooms = append(x.Rooms, room(*r))
			}
		}
		x.Glass, _ = o.Props[geometry.DoorGlassKey].(string)
		x.Shown = o.Glass != nil && o.Glass.Panes != nil
		for _, param := range geometry.DoorGlassMeasures {
			if v := partValue(now.b, o.ID, param, 0); v.Source != "" {
				x.Sizes[param] = v
			}
		}
		a.Doors = append(a.Doors, x)
	}
	for _, s := range now.b.Systems {
		for _, n := range s.Nodes {
			if partKeys[n.Type] == nil || n.State == building.Removed {
				continue
			}
			x := PartDevice{ID: n.ID, Type: n.Type, Kind: typeName(n.Type, "node"), Name: said(n.Named), Values: map[string]string{}}
			if n.Placement != nil && n.Placement.Host.Room != "" {
				x.Room = room(n.Placement.Host.Room)
			}
			for _, key := range partKeys[n.Type] {
				switch v := n.Props[key].(type) {
				case string:
					x.Values[key] = v
				case float64:
					x.Values[key] = strconv.FormatFloat(v, 'f', -1, 64)
				}
			}
			a.Devices = append(a.Devices, x)
		}
	}
	for _, key := range []string{geometry.DoorGlassKey, "elec.detects"} {
		p, _ := now.b.Registry.Property(key)
		for _, c := range p.Choices {
			a.Choices[key] = append(a.Choices[key], Choice{Type: c.Value, Name: cmp.Or(c.Names[i18n.Language(j.Input.Tool.Language)], c.Names["en"])})
		}
	}
	return answeredWithin(a, visibleJSON, planBytes)
}

// partGutter is a measure that says yes or no.
const partGutter = "gutter"

// PartOther is another object in a room, which counts as furniture unless somebody says that it is built in.
type PartOther struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Room  string `json:"room"`
	Fixed bool   `json:"fixed"`
}

// PartArgs place, change or remove one of them. What is left out stays as it is, and stays unknown when nobody knew it.
type PartArgs struct {
	Template string             `json:"template,omitempty"` // for a new object
	ID       string             `json:"id,omitempty"`       // of an object, a door or a device that is there
	Remove   bool               `json:"remove,omitempty"`
	Room     string             `json:"room,omitempty"`
	Wall     string             `json:"wall,omitempty"`
	Distance *float64           `json:"distance,omitempty"` // from the left corner of the wall, seen from inside
	Lower    *float64           `json:"lower,omitempty"`    // how much lower than the floor of the room the terrace lies
	Sizes    map[string]float64 `json:"sizes,omitempty"`
	Fixed    *bool              `json:"fixed,omitempty"`  // of another object
	Values   map[string]string  `json:"values,omitempty"` // of properties; an empty one says that it is not known
	Source   string             `json:"source,omitempty"`
}

// isPart reports whether the form knows a template: one of the library that the building has not replaced by its own.
func isPart(b *building.Building, name string) bool {
	return slices.Contains(PartTemplates, name) && !slices.Contains(b.Templates(), name)
}

func (j *job) part(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args PartArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	args.Source = cmp.Or(args.Source, "survey")
	if !slices.Contains(sources, args.Source) {
		return nil, fault.New(fault.Usage, "source", "the source is survey, plan, statement or assumption")
	}
	e := now.b.Element(args.ID)
	if args.Template == "" && e == nil {
		return j.partValues(ctx, now, args)
	}
	if e != nil && e.Object != "" && args.Fixed != nil {
		if arrange.BuiltIn(now.b, e) == *args.Fixed {
			return nil, fault.New(fault.Usage, "", "nothing has changed")
		}
		store := storage.NewMemory(now.files)
		if err := furniture.Set(ctx, store, now.b, e.ID, furniture.Change{Fixed: args.Fixed, Origin: furniture.Origin{Source: args.Source, By: t.By, Date: t.day()}}); err != nil {
			return nil, err
		}
		return j.partDone(ctx, now, store)
	}
	if e == nil && slices.Contains(PartTemplates, args.Template) && !isPart(now.b, args.Template) {
		return nil, fault.New(fault.Usage, "template", "the building has a template of its own with the name %s, so the one of the program cannot be used here", args.Template)
	}
	if e != nil && !isPart(now.b, e.Object) || e == nil && !isPart(now.b, args.Template) {
		return nil, fault.New(fault.Ref, cmp.Or(args.ID, args.Template), "there is no object with this id")
	}
	store := storage.NewMemory(now.files)
	if args.Remove {
		if err := furniture.Remove(ctx, store, now.b, args.ID); err != nil {
			return nil, err
		}
		return j.partDone(ctx, now, store)
	}
	guess := args.Source == "assumption"
	c := furniture.Change{Params: map[string]furniture.Measure{}, Origin: furniture.Origin{Source: args.Source, By: t.By, Date: t.day()}}
	for name, v := range args.Sizes {
		if e != nil && name == partGutter { // the form always sends it, and what nobody changed keeps its source
			if was := partValue(now.b, e.ID, name, 0); was.Source != "" && was.Value == v {
				continue
			}
		}
		c.Params[name] = furniture.Measure{Value: v, Estimated: guess}
	}
	if args.Distance != nil {
		c.Along = &furniture.Measure{Value: *args.Distance, Estimated: guess}
	}
	if args.Lower != nil {
		c.Above = &furniture.Measure{Value: -*args.Lower, Estimated: guess}
	}
	template := args.Template
	if e != nil {
		template = e.Object
	}
	if e == nil || args.Room != "" {
		if err := j.partPlace(ctx, now, args, template == terraceRoof, &c); err != nil {
			return nil, err
		}
	}
	var err error
	if e != nil {
		err = furniture.Set(ctx, store, now.b, args.ID, c)
	} else {
		_, err = furniture.Add(ctx, store, now.b, template, c)
	}
	if err != nil {
		return nil, err
	}
	return j.partDone(ctx, now, store)
}

func (j *job) partPlace(ctx context.Context, now *state, args PartArgs, outside bool, c *furniture.Change) error {
	walls, err := j.partWalls(ctx, now)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(walls, func(w PartWall) bool { return w.Room == args.Room && w.Wall == args.Wall })
	if i < 0 {
		return fault.New(fault.Usage, "wall", "choose the wall")
	}
	if args.Distance == nil {
		return fault.New(fault.Usage, "distance", "an object needs its distance from a corner")
	}
	w := walls[i]
	c.Room = w.Room
	if c.Edge, c.Anchor, err = w.room.Wall(now.b.Room(w.Room).Boundary, w.marks, w.marks[0]); err != nil {
		return err
	}
	if !outside {
		return nil
	}
	if !w.Outside {
		return fault.New(fault.Usage, "wall", "there is a room behind this wall; a terrace roof needs one with the garden behind it")
	}
	// its back lies at the outer face, and its front looks away from the house
	c.Turn = new(180.0)
	c.Out = &furniture.Measure{Value: -math.Round(w.thick), Estimated: true}
	return nil
}

func (j *job) partValues(ctx context.Context, now *state, args PartArgs) (*Result, error) {
	t := j.Input.Tool
	var keys []string
	var measures []string
	for _, s := range now.b.Storeys {
		for _, o := range s.Openings {
			if o.ID == args.ID && o.Type == "core:door" {
				keys, measures = []string{geometry.DoorGlassKey}, geometry.DoorGlassMeasures
			}
		}
	}
	if n := now.b.Node(args.ID); n != nil {
		keys = partKeys[n.Type]
	}
	if keys == nil {
		return nil, fault.New(fault.Ref, args.ID, "there is no object with this id")
	}
	there, _ := now.b.Props(args.ID)
	var settings []property.Setting
	for _, key := range keys {
		text, given := args.Values[key]
		if !given || text == "" && there[key] == nil {
			continue
		}
		value, err := property.Read(now.b.Registry, key, text)
		if err != nil {
			return nil, err
		}
		settings = append(settings, property.Setting{Target: args.ID, Key: key, Value: value})
	}
	rows, err := property.Rows(now.b, settings, property.Origin{Source: args.Source, By: t.By, Date: t.day()})
	if err != nil {
		return nil, err
	}
	for _, param := range measures {
		value, given := args.Sizes[param]
		if !given {
			continue
		}
		if value < 0 || value > 5000 || value == 0 && param != "glass_sill" {
			return nil, fault.New(fault.Usage, i18n.T(t.Language, "size of the glass"), "%g mm cannot be right; it is between %g and %g mm. Give millimetres, not centimetres", value, 1.0, 5000.0)
		}
		row := fields("kind", "dimension", "target", args.ID, "param", param, "value", value, "sigma", shutterSigma[args.Source], "source", args.Source)
		rows = append(rows, building.Replace(row, now.b.Values(args.ID, param), "replaced by a new value")...)
	}
	if len(rows) == 0 {
		return nil, fault.New(fault.Usage, "", "nothing has changed")
	}
	store := storage.NewMemory(now.files)
	if _, err := now.b.Add(ctx, store, t.day()+"-parts", rows, building.AddOptions{By: t.By, Time: t.Time, Confirmed: true}); err != nil {
		return nil, err
	}
	return j.partDone(ctx, now, store)
}

func (j *job) partDone(ctx context.Context, now *state, store *storage.Memory) (*Result, error) {
	files, err := j.readBack(ctx, store)
	if err != nil {
		return nil, err
	}
	return j.changed(ctx, now, files, Change{})
}
