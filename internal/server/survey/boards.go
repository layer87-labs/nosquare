package survey

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/quantity"
)

// What is inside the distribution boards: which breaker a socket hangs on, and what a device feeds. All of it is what
// somebody has recorded and never proof that anything is dead, so every answer carries the notice of the core.

// BoardArgs ask about the boards.
type BoardArgs struct {
	Board  string `json:"board,omitempty" jsonschema:"only this board, id or name"`
	Device string `json:"device,omitempty" jsonschema:"what this device feeds, so what goes off with it: its id, or its label such as F7"`
	Object string `json:"object,omitempty" jsonschema:"which devices lie in front of this: id of a socket, light, cable or circuit, or a room by id or name"`
}

// BoxesArgs are those of ToolBoxes, for a page. With a format the result is a file.
type BoxesArgs struct {
	BoardArgs
	Format    string `json:"format,omitempty"`
	Landscape bool   `json:"landscape,omitempty"`
}

// Object is something with electricity.
type Object struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Protection is a chain of devices, nearest first, and the objects behind it.
type Protection struct {
	// Breaker is the id of the first breaker on the way, empty when none is recorded.
	Breaker string        `json:"breaker,omitempty"`
	Devices []*board.Item `json:"devices"`
	Objects []Object      `json:"objects"`
}

// BoardAnswer is the content of the boards, or the answer to a question about them.
type BoardAnswer struct {
	Notice string        `json:"notice"`
	Boards []*board.Box  `json:"boards,omitempty"`
	Off    *board.Behind `json:"goes_off,omitempty"`
	// Asked and what follows answer the question for an object or a room.
	Asked    *Object      `json:"asked,omitempty"`
	Before   []Protection `json:"devices_in_front,omitempty"`
	Several  []Object     `json:"on_several_breakers,omitempty"` // all of the ways have to be off
	Unknown  []Object     `json:"nothing_recorded_for,omitempty"`
	Room     bool         `json:"asked_for_a_room,omitempty"`
	Remark   string       `json:"remark,omitempty"`
	Loads    []board.Load `json:"loads,omitempty"`
	Shortage string       `json:"shortened,omitempty"`
}

// BoxPlace is a room with the objects one can ask about.
type BoxPlace struct {
	Object
	Storey  string   `json:"storey"`
	Objects []Object `json:"objects"`
}

// BoxesAnswer is what a page shows.
type BoxesAnswer struct {
	BoardAnswer
	Places []BoxPlace `json:"places"`
}

func (j *job) boards(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args BoxesArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	v := board.Of(now.b, now.result, t.Language)
	var box *board.Box
	if args.Board != "" {
		var err error
		if box, err = boxOf(v, args.Board); err != nil {
			return nil, err
		}
	}
	if args.Format != "" {
		return boxFile(v, box, args, j.Input.Tool.Language)
	}
	a := BoxesAnswer{BoardAnswer: BoardAnswer{Notice: board.Notice(t.Language), Loads: v.Loads()}, Places: []BoxPlace{}}
	page := t.Name == ToolBoxes
	names := &objectNames{v: v, now: now, lang: t.Language, room: j.names(now)}
	places := names.places()
	if args.Device != "" {
		device, err := deviceOf(v, box, args.Device)
		if err != nil {
			return nil, err
		}
		a.Off = v.Off(device)
	}
	if args.Object != "" {
		if err := a.inFront(names, places, args.Object); err != nil {
			return nil, err
		}
	}
	if page || a.Off == nil && a.Asked == nil {
		a.Boards = v.Boxes
		if box != nil {
			a.Boards = []*board.Box{box}
		}
	}
	if !page {
		r, err := answered(a.BoardAnswer)
		if fault.CodeOf(err) == fault.Limit && a.Boards != nil {
			a.Shortage = "The devices are too many for one answer, so they are left out. Ask again with board, device or object."
			for i, x := range a.Boards {
				short := *x
				short.Items = []*board.Item{}
				a.Boards[i] = &short
			}
			return answered(a.BoardAnswer)
		}
		return r, err
	}
	storeys, err := j.storeys(ctx, now)
	if err != nil {
		return nil, err
	}
	for i := range places {
		for _, s := range storeys {
			if s.ID == places[i].Storey {
				places[i].Storey = s.Name
			}
		}
	}
	a.Places = places
	data, err := canon.JSON(a)
	if err != nil {
		return nil, err
	}
	data, err = harmlessJSON(data)
	return &Result{Answer: data}, err
}

func boxFile(v *board.View, box *board.Box, args BoxesArgs, language string) (*Result, error) {
	p := board.Print{Landscape: args.Landscape}
	if box != nil {
		p.Boards = []string{box.Node}
	}
	var out bytes.Buffer
	var err error
	switch args.Format {
	case "pdf":
		err = v.WritePDF(&out, p)
	case "strips":
		err = v.WriteStrips(&out, p, 0)
	case "csv":
		err = quantity.TextCSV(&out, language, v.Table(p))
	case "xlsx":
		err = quantity.TextXLSX(&out, []int{24, 8, 5, 8, 26, 34, 40, 16, 6, 9, 10, 14}, v.Table(p))
	default:
		err = fault.New(fault.Usage, "format", "no such format; known: %s", "pdf, strips, csv, xlsx")
	}
	if err != nil {
		return nil, err
	}
	return &Result{Document: out.Bytes(), Answer: json.RawMessage("{}")}, nil
}

func boxOf(v *board.View, wanted string) (*board.Box, error) {
	if x := v.Box(wanted); x != nil {
		return x, nil
	}
	var found *board.Box
	for _, x := range v.Boxes {
		if strings.EqualFold(x.Name, wanted) {
			if found != nil {
				return nil, fault.New(fault.Usage, wanted, "several have this name; give the id: %s", found.Node+", "+x.Node)
			}
			found = x
		}
	}
	if found == nil {
		return nil, fault.New(fault.Ref, wanted, "no such board")
	}
	return found, nil
}

func deviceOf(v *board.View, box *board.Box, wanted string) (string, error) {
	found := v.Find(wanted)
	if box != nil {
		found = slices.DeleteFunc(found, func(x *board.Item) bool { return x.Board != box.Node })
	}
	switch len(found) {
	case 0:
		return "", fault.New(fault.Ref, wanted, "no such device")
	case 1:
		return found[0].Device.ID, nil
	}
	var ids []string
	for _, x := range found {
		ids = append(ids, x.Device.ID)
	}
	return "", fault.New(fault.Usage, wanted, "several have this name; give the id: %s", strings.Join(ids, ", "))
}

// objectNames names what one can ask about.
type objectNames struct {
	v    *board.View
	now  *state
	lang string
	room func(id, name string) string
	all  map[string]Object

	every bool // nodes of all kinds, not only what has to do with electricity
}

func (o *objectNames) of(n building.Named, kind, id string) string {
	if text := n.Names[o.lang]; text != "" {
		return text
	}
	if n.Name != nil && *n.Name != "" {
		return *n.Name
	}
	t, _ := o.now.b.Registry.Type(kind)
	return cmp.Or(t.Names[o.lang], t.Names["en"], id)
}

// places are the rooms with their electrical objects. Those of one name in a room are numbered.
func (o *objectNames) places() []BoxPlace {
	o.all = map[string]Object{}
	places, at := []BoxPlace{}, map[string]int{}
	for _, r := range o.now.result.Geometry.Rooms {
		at[r.ID] = len(places)
		name := ""
		if r.Name != nil {
			name = *r.Name
		}
		places = append(places, BoxPlace{Object: Object{r.ID, o.room(r.ID, name)}, Storey: r.Storey})
	}
	room := map[string]string{}
	for _, s := range o.now.result.Geometry.Systems {
		for _, n := range s.Nodes {
			room[n.ID] = n.Room
		}
	}
	var outside BoxPlace
	for _, s := range o.now.b.Systems { // not the derived ones: those without a measured place have to be named too
		for _, n := range s.Nodes {
			if n.State == building.Removed || !o.every && !strings.HasPrefix(n.Type, "elec:") && len(o.v.For(n.ID)) == 0 {
				continue
			}
			in := room[n.ID]
			if in == "" && n.Placement != nil {
				in = n.Placement.Host.Room
			}
			place := &outside
			if i, ok := at[in]; ok {
				place = &places[i]
			}
			place.Objects = append(place.Objects, Object{n.ID, o.of(n.Named, n.Type, n.ID)})
		}
	}
	if len(outside.Objects) > 0 {
		places = append(places, outside)
	}
	places = slices.DeleteFunc(places, func(p BoxPlace) bool { return len(p.Objects) == 0 })
	for _, p := range places {
		numbered(p.Objects)
		for _, x := range p.Objects {
			o.all[x.ID] = x
		}
	}
	return places
}

// numbered tells objects of the same name apart, and keeps clear of names that end in a number themselves.
func numbered(objects []Object) {
	count, taken := map[string]int{}, map[string]bool{}
	for _, x := range objects {
		count[x.Name]++
		taken[x.Name] = true
	}
	next := map[string]int{}
	for i, x := range objects {
		if count[x.Name] < 2 {
			continue
		}
		name := x.Name
		for taken[name] {
			next[x.Name]++
			name = x.Name + " " + strconv.Itoa(next[x.Name])
		}
		objects[i].Name, taken[name] = name, true
	}
}

// inFront answers "which breaker is this on" for an object, a cable, a circuit or all of a room.
func (a *BoxesAnswer) inFront(o *objectNames, places []BoxPlace, wanted string) error {
	b := o.now.b
	if x, ok := o.all[wanted]; ok {
		a.Asked = &x
		a.protect(o, []Object{x})
		return nil
	}
	if s := circuitOf(b, wanted); s != nil {
		x := Object{wanted, o.of(s.Named, s.Type, s.ID)}
		a.Asked = &x
		// what hangs on the circuit may hang on something else as well
		var behind []Object
		for _, n := range b.Reached(s) {
			if other, ok := o.all[n.ID]; ok {
				behind = append(behind, other)
			}
		}
		a.protect(o, behind)
		for _, box := range b.Boards {
			for _, d := range box.Devices {
				told := slices.ContainsFunc(a.Before, func(p Protection) bool { return slices.Contains(p.Devices, o.v.Item(d.ID)) })
				if !told && (slices.Contains(d.Circuits, s.ID) || slices.ContainsFunc(d.Channels, func(c *building.Channel) bool { return slices.Contains(c.Circuits, s.ID) })) {
					a.Before = append(a.Before, protection(chainOf(b, o.v, d, box), x))
				}
			}
		}
		if a.Before == nil && a.Unknown == nil {
			a.Unknown = []Object{x}
		}
		return nil
	}
	if _, category := b.Kind(wanted); category != "" && !slices.ContainsFunc(o.now.result.Geometry.Rooms, func(r *geometry.Room) bool { return r.ID == wanted }) {
		return fault.New(fault.Usage, wanted, "is nothing with electricity; name a socket, a light, a cable, a circuit or a room")
	}
	_, room, err := placeOf(b, "", wanted)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(places, func(p BoxPlace) bool { return p.ID == room })
	if i < 0 {
		return fault.New(fault.Ref, wanted, "nothing with electricity is recorded in this room")
	}
	a.Asked, a.Room = &places[i].Object, true
	a.Remark = "Only what is recorded in this room. Cables of other circuits may run through its walls; read_model shows the systems."
	a.protect(o, places[i].Objects)
	return nil
}

// protect sorts objects by the devices in front of them.
func (a *BoxesAnswer) protect(o *objectNames, objects []Object) {
	b, at := o.now.b, map[string]int{}
	for _, x := range objects {
		chains := o.v.For(x.ID)
		if box := b.Board(x.ID); box != nil { // a box hangs on the device that feeds it
			if d, on := b.Device(box.FedBy); d != nil {
				chains = append(chains, chainOf(b, o.v, d, on))
			}
		}
		if len(chains) == 0 {
			a.Unknown = append(a.Unknown, x)
			continue
		}
		kept := 0
		for i, chain := range chains {
			// a light on an actuator is on the breaker of the actuator too: the longer way tells both
			told := slices.ContainsFunc(chains, func(other []*board.Item) bool { return slices.Contains(other[1:], chain[0]) })
			if told || slices.ContainsFunc(chains[:i], func(other []*board.Item) bool { return other[0] == chain[0] }) {
				continue
			}
			kept++
			id := chain[0].Device.ID
			n, known := at[id]
			if !known {
				n = len(a.Before)
				at[id] = n
				a.Before = append(a.Before, protection(chain))
			}
			a.Before[n].Objects = append(a.Before[n].Objects, x)
		}
		if kept > 1 {
			a.Several = append(a.Several, x)
		}
	}
}

func protection(chain []*board.Item, objects ...Object) Protection {
	p := Protection{Devices: chain, Objects: objects}
	if i := slices.IndexFunc(chain, func(x *board.Item) bool { return x.Device.Kind == "breaker" || x.Device.Kind == "rcbo" }); i >= 0 {
		p.Breaker = chain[i].Device.ID
	}
	return p
}

// chainOf is a device with what lies in front of it, nearest first.
func chainOf(b *building.Building, v *board.View, d *building.Device, box *building.Board) []*board.Item {
	var chain []*board.Item
	for d != nil && len(chain) <= building.MaxFeeders {
		chain = append(chain, v.Item(d.ID))
		d, box = b.Feeder(d, box)
	}
	return chain
}

// circuitOf is an electrical circuit by its id or by that of one of its cables.
func circuitOf(b *building.Building, id string) *building.System {
	for _, s := range b.Systems {
		if strings.HasPrefix(s.Type, "elec:") && (s.ID == id || slices.ContainsFunc(s.Segments, func(g *building.Segment) bool { return g.ID == id })) {
			return s
		}
	}
	return nil
}
