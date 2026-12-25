package survey

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/storage"
)

// Writing down what is inside a distribution board. A wrong entry can mislead somebody who works on the box, so
// nothing of it is stored before a person has agreed.

// BoardWriteArgs describe one box. What is left out stays as it is.
type BoardWriteArgs struct {
	Board   string       `json:"board" jsonschema:"the box: id or name of its node"`
	Rows    *int         `json:"rows,omitempty" jsonschema:"rows of the box; default: as many as the devices need"`
	Modules *int         `json:"modules,omitempty" jsonschema:"width of a row in modules of 18 mm; default 12"`
	FedBy   *string      `json:"fed_by,omitempty" jsonschema:"only for a sub-board: id or label of the device in another box that feeds it"`
	Note    *string      `json:"note,omitempty"`
	Devices []DeviceArgs `json:"devices,omitempty" jsonschema:"devices to add or to change"`
	Remove  []string     `json:"remove,omitempty" jsonschema:"ids or labels of devices that are not there any more"`
}

// DeviceArgs are one device. What is left out stays as it is; a new one needs a kind.
type DeviceArgs struct {
	ID             string         `json:"id,omitempty" jsonschema:"of a device that is there; without it the label finds it"`
	Kind           *string        `json:"kind,omitempty" jsonschema:"main_switch, meter, surge_protection, rcd, breaker, rcbo, contactor, relay, transformer, power_supply, actuator, rail_device, patch_panel, terminals, blank (cover) or free (empty place)"`
	Label          *string        `json:"label,omitempty" jsonschema:"what is written next to it, e.g. F7"`
	Text           *string        `json:"text,omitempty" jsonschema:"what it is for, in the words of the person or of the label in the box"`
	Row            *int           `json:"row,omitempty" jsonschema:"from 1, top; default: the row of the device before in this call, else 1; what does not fit goes into the next row"`
	Slot           *float64       `json:"slot,omitempty" jsonschema:"left edge in modules, from 1; default: after the last one in the row"`
	Width          *float64       `json:"width,omitempty" jsonschema:"in modules; default: usual for the kind"`
	Poles          *int           `json:"poles,omitempty" jsonschema:"switched line conductors, without the neutral"`
	Neutral        *bool          `json:"neutral,omitempty" jsonschema:"the neutral is switched too, as in 1+N or 3+N"`
	Rating         *float64       `json:"rating,omitempty" jsonschema:"A"`
	Characteristic *string        `json:"characteristic,omitempty" jsonschema:"B, C, D, K or Z"`
	Residual       *float64       `json:"residual_ma,omitempty" jsonschema:"rated residual current of an rcd or rcbo in mA"`
	ResidualType   *string        `json:"residual_type,omitempty" jsonschema:"AC, A, F or B"`
	Phases         *[]string      `json:"phases,omitempty" jsonschema:"L1, L2, L3; only when known"`
	FedBy          *string        `json:"fed_by,omitempty" jsonschema:"device in front of it in the same box, id or label, also one of this call; one of another box only by its id; empty: what feeds the box"`
	Circuits       *[]string      `json:"circuits,omitempty" jsonschema:"circuits it protects, id or name (sys-…)"`
	Channels       *[]ChannelArgs `json:"channels,omitempty" jsonschema:"outputs of an actuator or ports of a patch panel, all of them"`
	State          *string        `json:"state,omitempty" jsonschema:"known, assumed (default) or unknown; known only for what is certain"`
	Note           *string        `json:"note,omitempty"`
}

// ChannelArgs are one output or port.
type ChannelArgs struct {
	Name     string   `json:"name"`
	Text     string   `json:"text,omitempty"`
	Circuits []string `json:"circuits,omitempty" jsonschema:"ids or names"`
	Nodes    []string `json:"nodes,omitempty" jsonschema:"ids of the lights, sockets or drives it leads to"`
}

func (j *job) board(ctx context.Context, now *state) (*Result, error) {
	var args BoardWriteArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	after, c, err := j.writeBoard(ctx, now, args)
	if err != nil {
		return nil, err
	}
	return j.changedTo(ctx, now, after, c)
}

// writeBoard returns the state with the box as described, and what changed.
func (j *job) writeBoard(ctx context.Context, now *state, args BoardWriteArgs) (*state, Change, error) {
	none := Change{}
	b := now.b
	node, err := namedNode(b, args.Board)
	if err != nil {
		return nil, none, err
	}
	x, rows := building.Board{Node: node, Modules: 12, Rows: 1}, maxRows
	if have := b.Board(node); have != nil {
		x = *have
		x.Devices = slices.Clone(have.Devices)
		rows = x.Rows // the box is known, so it does not grow by itself
	} else if kind := b.Node(node).Type; !slices.Contains(boxTypes, kind) {
		return nil, none, fault.New(fault.Usage, node, "a node of the type %s is no distribution board; it has to be one of %s", kind, strings.Join(boxTypes, ", "))
	}
	assign(&x.Rows, args.Rows)
	assign(&x.Modules, args.Modules)
	assign(&x.Note, args.Note)
	for _, wanted := range args.Remove {
		d, err := deviceIn(x.Devices, wanted)
		if err != nil {
			return nil, none, err
		} else if d == nil {
			return nil, none, fault.New(fault.Ref, wanted, "no such device")
		}
		x.Devices = slices.DeleteFunc(x.Devices, func(o *building.Device) bool { return o == d })
	}
	assign(&rows, args.Rows)
	written := make([]*building.Device, len(args.Devices))
	for i, given := range args.Devices {
		if written[i], err = put(&x, given, written[:i], rows); err != nil {
			return nil, none, err
		}
		if args.Rows == nil {
			x.Rows = max(x.Rows, written[i].Row)
		}
	}
	b.Prepare(&x) // gives new devices their ids, so that others of this call can name them
	var remarks []string
	for i, given := range args.Devices {
		d := written[i]
		before := *d
		if err := connect(b, &x, d, given); err != nil {
			return nil, none, err
		}
		if d.State == "known" && given.State == nil && !sameConnections(&before, d) {
			d.State = "assumed"
			remarks = append(remarks, board.Label(d)+" was known and counts as assumed now, because its connections change; give state known only if the person is certain")
		}
	}
	if args.FedBy != nil {
		x.FedBy = ""
		if *args.FedBy != "" {
			d, err := outside(b, node, *args.FedBy)
			if err != nil {
				return nil, none, err
			}
			x.FedBy = d.ID
		}
	}
	if have := b.Board(node); have == nil || !sameBoard(have, &x) {
		x.Date = j.Input.Tool.day()
	}
	memory := storage.NewMemory(now.files)
	set, err := b.SetBoard(ctx, memory, x)
	if err != nil {
		return nil, none, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, none, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, none, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, none, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed, Remarks: slices.Concat(remarks, crowded(set), []string{board.Notice(j.Input.Tool.Language)})}
	v := board.Of(after.b, after.result, j.Input.Tool.Language)
	name := func(node string) string {
		if i := slices.IndexFunc(v.Boxes, func(x *board.Box) bool { return x.Node == node }); i >= 0 {
			return v.Boxes[i].Name
		}
		return node
	}
	if i := slices.IndexFunc(v.Boxes, func(x *board.Box) bool { return x.Node == node }); i >= 0 {
		box := *v.Boxes[i]
		box.Items = nil // the ones that were written follow
		c.Box = &box
	}
	for _, d := range written {
		c.Devices = append(c.Devices, v.Item(d.ID))
		if front, box := after.b.Device(d.FedBy); front != nil && box.Node != node {
			c.Remarks = append(c.Remarks, fmt.Sprintf("%s is fed by %s in another box: %s", board.Label(d), board.Label(front), name(box.Node)))
		}
	}
	return after, c, nil
}

// maxRows is what the schema allows.
const maxRows = 20

// boxTypes are the nodes that can hold devices. A box is found by its name, so a wrong name must not turn a socket
// into one.
var boxTypes = []string{"elec:board", "net:rack", "hvac:manifold"}

func sameConnections(a, b *building.Device) bool {
	return a.FedBy == b.FedBy && slices.Equal(a.Circuits, b.Circuits) && slices.EqualFunc(a.Channels, b.Channels, func(x, y *building.Channel) bool {
		return x.Name == y.Name && slices.Equal(x.Circuits, y.Circuits) && slices.Equal(x.Nodes, y.Nodes)
	})
}

func assign[T any](to, given *T) {
	if given != nil {
		*to = *given
	}
}

// put writes a device into the box without its connections. The one that is there is copied, never changed.
// written are those of this call before it.
func put(x *building.Board, given DeviceArgs, written []*building.Device, rows int) (*building.Device, error) {
	var have *building.Device
	var err error
	switch {
	case given.ID != "":
		i := slices.IndexFunc(x.Devices, func(d *building.Device) bool { return d.ID == given.ID })
		if i < 0 {
			return nil, fault.New(fault.Ref, given.ID, "no such device")
		}
		have = x.Devices[i]
	case given.Label != nil && *given.Label != "":
		if have, err = deviceIn(x.Devices, *given.Label); err != nil {
			return nil, err
		}
	}
	d := &building.Device{Row: 1}
	if len(written) > 0 {
		d.Row = max(1, written[len(written)-1].Row)
	}
	if have != nil {
		if slices.Contains(written, have) {
			return nil, fault.New(fault.Usage, board.Label(have), "this device is there twice in one call")
		}
		*d = *have
		x.Devices[slices.Index(x.Devices, have)] = d
	} else if given.Kind == nil {
		return nil, fault.New(fault.Usage, "kind", "a new device needs a kind")
	} else {
		x.Devices = append(x.Devices, d)
	}
	assign(&d.Kind, given.Kind)
	assign(&d.Label, given.Label)
	assign(&d.Text, given.Text)
	assign(&d.Row, given.Row)
	assign(&d.Slot, given.Slot)
	assign(&d.Width, given.Width)
	assign(&d.Poles, given.Poles)
	assign(&d.Neutral, given.Neutral)
	assign(&d.Rating, given.Rating)
	assign(&d.Characteristic, given.Characteristic)
	assign(&d.Residual, given.Residual)
	assign(&d.ResidualType, given.ResidualType)
	assign(&d.Phases, given.Phases)
	assign(&d.State, given.State)
	assign(&d.Note, given.Note)
	width := func(d *building.Device) float64 {
		return cmp.Or(d.Width, building.DefaultWidth(d.Kind, d.Poles, d.Neutral))
	}
	for d.Slot == 0 {
		d.Slot = 1
		for _, other := range x.Devices {
			if other != d && other.Row == d.Row {
				d.Slot = max(d.Slot, other.Slot+width(other))
			}
		}
		// who dictates a box does not count modules: what no longer fits begins the next row
		if given.Row == nil && d.Slot > 1 && d.Slot+width(d) > float64(x.Modules+1) && d.Row < rows {
			d.Row, d.Slot = d.Row+1, 0
		}
	}
	return d, nil
}

// connect resolves what a device names.
func connect(b *building.Building, x *building.Board, d *building.Device, given DeviceArgs) error {
	if given.FedBy != nil {
		d.FedBy = ""
		if *given.FedBy != "" {
			front, err := feeder(b, x, *given.FedBy)
			if err != nil {
				return err
			}
			d.FedBy = front.ID
		}
	}
	if given.Circuits != nil {
		circuits, err := circuitsNamed(b, *given.Circuits)
		if err != nil {
			return err
		}
		d.Circuits = circuits
	}
	if given.Channels != nil {
		d.Channels = nil
		for _, c := range *given.Channels {
			circuits, err := circuitsNamed(b, c.Circuits)
			if err != nil {
				return err
			}
			d.Channels = append(d.Channels, &building.Channel{Name: c.Name, Text: c.Text, Circuits: circuits, Nodes: c.Nodes})
		}
	}
	return nil
}

// feeder finds the device in front in the same box. One of another box has to be named by its id: a label that is
// mistyped would else connect to whatever has it elsewhere.
func feeder(b *building.Building, x *building.Board, wanted string) (*building.Device, error) {
	if d, err := deviceIn(x.Devices, wanted); d != nil || err != nil {
		return d, err
	}
	d, err := outside(b, x.Node, wanted)
	if err == nil && d.ID != wanted {
		err = fault.New(fault.Ref, wanted, "not in this box; if the one in another box is meant, give its id: %s", d.ID)
	}
	return d, err
}

// outside finds a device in the other boxes.
func outside(b *building.Building, node, wanted string) (*building.Device, error) {
	var others []*building.Device
	for _, other := range b.Boards {
		if other.Node != node {
			others = append(others, other.Devices...)
		}
	}
	d, err := deviceIn(others, wanted)
	if d == nil && err == nil {
		err = fault.New(fault.Ref, wanted, "no such device")
	}
	return d, err
}

// deviceIn finds a device by its id or else by its label; nil when there is none.
func deviceIn(devices []*building.Device, wanted string) (*building.Device, error) {
	var found []*building.Device
	for _, d := range devices {
		if d.ID == wanted {
			return d, nil
		}
		if strings.EqualFold(d.Label, wanted) {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 0:
		return nil, nil
	case 1:
		return found[0], nil
	}
	var ids []string
	for _, d := range found {
		ids = append(ids, d.ID)
	}
	return nil, fault.New(fault.Usage, wanted, "several have this name; give the id: %s", strings.Join(ids, ", "))
}

func isNamed(n building.Named, wanted string) bool {
	if n.Name != nil && strings.EqualFold(*n.Name, wanted) {
		return true
	}
	for _, name := range n.Names {
		if strings.EqualFold(name, wanted) {
			return true
		}
	}
	return false
}

func namedNode(b *building.Building, wanted string) (string, error) {
	if b.Node(wanted) != nil {
		return wanted, nil
	}
	var found []string
	for _, s := range b.Systems {
		for _, n := range s.Nodes {
			if isNamed(n.Named, wanted) {
				found = append(found, n.ID)
			}
		}
	}
	return only(found, wanted, "no such node; place the box first with edit_model, as a node of type elec:board in a system")
}

func circuitsNamed(b *building.Building, wanted []string) ([]string, error) {
	var circuits []string
	for _, name := range wanted {
		var found []string
		for _, s := range b.Systems {
			if s.ID == name {
				found = []string{s.ID}
				break
			}
			if isNamed(s.Named, name) {
				found = append(found, s.ID)
			}
		}
		id, err := only(found, name, "no such circuit")
		if err != nil {
			return nil, err
		}
		if !slices.Contains(circuits, id) {
			circuits = append(circuits, id)
		}
	}
	return circuits, nil
}

func only(found []string, wanted, none string) (string, error) {
	switch len(found) {
	case 0:
		return "", fault.New(fault.Ref, wanted, none)
	case 1:
		return found[0], nil
	}
	return "", fault.New(fault.Usage, wanted, "several have this name; give the id: %s", strings.Join(found, ", "))
}

func sameBoard(a, b *building.Board) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// crowded names devices that cannot be where they are said to be, as happens when a photo is misread.
func crowded(x *building.Board) (remarks []string) {
	for i, d := range x.Devices { // sorted by row and place
		if d.Row > x.Rows || d.Slot+d.Width-1 > float64(x.Modules) {
			remarks = append(remarks, fmt.Sprintf("%s lies beyond the box of %d rows with %d modules; check row, slot and width", board.Label(d), x.Rows, x.Modules))
		}
		if i > 0 && x.Devices[i-1].Row == d.Row && x.Devices[i-1].Slot+x.Devices[i-1].Width > d.Slot {
			remarks = append(remarks, fmt.Sprintf("%s and %s overlap in row %d; check slot and width", board.Label(x.Devices[i-1]), board.Label(d), d.Row))
		}
	}
	return remarks
}
