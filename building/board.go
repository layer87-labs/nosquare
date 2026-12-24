package building

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
)

// Board says what is inside a distribution board, a control cabinet or a patch panel. The box itself is a node of a
// system, with its place in the building; this is its content. It documents what somebody found or was told, and is
// not proof that anything is dead.
type Board struct {
	Node    string    `json:"node"`
	Rows    int       `json:"rows"`
	Modules int       `json:"modules"`          // width of a row in modules of 18 mm
	FedBy   string    `json:"fed_by,omitempty"` // device of another board that feeds this one
	Date    string    `json:"date,omitempty"`   // when its content was last written
	Note    string    `json:"note,omitempty"`
	Devices []*Device `json:"devices"`
}

// Device is one thing on a rail, or a free place.
type Device struct {
	ID    string  `json:"id"` // dev-…
	Kind  string  `json:"kind"`
	Label string  `json:"label,omitempty"` // what is written next to it, e.g. F7
	Text  string  `json:"text,omitempty"`  // what it is for, in the words of the user
	Row   int     `json:"row"`             // from 1, top
	Slot  float64 `json:"slot"`            // position of the left edge in modules, from 1
	Width float64 `json:"width"`           // in modules
	Poles int     `json:"poles,omitempty"`
	// Neutral says that the neutral is switched too, as in "3+N".
	Neutral        bool       `json:"neutral,omitempty"`
	Rating         float64    `json:"rating,omitempty"` // A
	Characteristic string     `json:"characteristic,omitempty"`
	Residual       float64    `json:"residual_ma,omitempty"`   // rated residual current of an rcd or rcbo
	ResidualType   string     `json:"residual_type,omitempty"` // AC, A, F, B
	Phases         []string   `json:"phases,omitempty"`
	FedBy          string     `json:"fed_by,omitempty"` // device in front of it
	Circuits       []string   `json:"circuits,omitempty"`
	Channels       []*Channel `json:"channels,omitempty"`
	State          string     `json:"state"` // known, assumed, unknown
	Note           string     `json:"note,omitempty"`
}

// Channel is one output of an actuator or one port of a patch panel.
type Channel struct {
	Name     string   `json:"name"`
	Text     string   `json:"text,omitempty"`
	Circuits []string `json:"circuits,omitempty"`
	Nodes    []string `json:"nodes,omitempty"` // what it switches or leads to
}

// Kinds of devices and how sure somebody is about one.
var (
	DeviceKinds = []string{"main_switch", "meter", "surge_protection", "rcd", "breaker", "rcbo", "contactor", "relay",
		"transformer", "power_supply", "actuator", "rail_device", "patch_panel", "terminals", "blank", "free"}
	DeviceStates    = []string{"known", "assumed", "unknown"}
	Phases          = []string{"L1", "L2", "L3"}
	Characteristics = []string{"B", "C", "D", "K", "Z"}
	ResidualTypes   = []string{"AC", "A", "F", "B"}
)

// Limits of boards.
const (
	MaxBoards     = 50
	MaxDevices    = 500 // per board
	MaxRows       = 20
	MaxModules    = 72
	MaxChannels   = 64
	MaxDeviceText = 200
	MaxBoardNote  = 1000
	// MaxFeeders is how many devices may lie one behind the other. Real installations have a handful; the limit
	// keeps every walk up to the supply short.
	MaxFeeders = 32
)

const boardsPath = "model/boards.yaml"

var deviceID = regexp.MustCompile(`^dev-[a-z0-9]+(-[a-z0-9]+)*$`)

// DefaultWidth is the width in modules that a device of the kind usually takes; a measured or seen width goes first.
func DefaultWidth(kind string, poles int, neutral bool) float64 {
	n := max(poles, 1)
	if neutral {
		n++
	}
	switch kind {
	case "main_switch", "breaker":
		return float64(n)
	case "rcd", "rcbo":
		return float64(max(n, 2))
	case "meter":
		return 6
	case "surge_protection", "power_supply", "actuator", "patch_panel":
		return 4
	case "transformer":
		return 2
	}
	return 1
}

// Board returns the content of the box that is the node, or nil.
func (b *Building) Board(node string) *Board {
	for _, x := range b.Boards {
		if x.Node == node {
			return x
		}
	}
	return nil
}

// Device returns a device and its board, or nils.
func (b *Building) Device(id string) (*Device, *Board) {
	at := b.devices[id]
	return at.device, at.board
}

type deviceAt struct {
	device *Device
	board  *Board
}

func (b *Building) indexDevices() {
	b.devices = map[string]deviceAt{}
	for _, x := range b.Boards {
		for _, d := range x.Devices {
			if _, there := b.devices[d.ID]; !there {
				b.devices[d.ID] = deviceAt{d, x}
			}
		}
	}
}

// Feeder is the device in front of d: its own, else the one that feeds its board; nil at the top.
func (b *Building) Feeder(d *Device, board *Board) (*Device, *Board) {
	id := d.FedBy
	if id == "" {
		id = board.FedBy
	}
	if id == "" {
		return nil, nil
	}
	return b.Device(id)
}

// allBoards checks what a schema cannot: names, references and that no device feeds itself.
func (r *references) allBoards() {
	nodes, ids := map[string]bool{}, map[string]bool{}
	if len(r.b.Boards) > MaxBoards {
		r.fail(boardsPath, "more than %d boards", MaxBoards)
		return
	}
	for _, board := range r.b.Boards {
		if nodes[board.Node] {
			r.fail(boardsPath, "%s has two boards", board.Node)
		}
		nodes[board.Node] = true
		r.need(board.Node, boardsPath, categoryNode)
		labels := map[string]bool{}
		for _, d := range board.Devices {
			place := boardsPath + " (" + d.ID + ")"
			if ids[d.ID] {
				r.fail(place, "%s is used twice", d.ID)
			}
			ids[d.ID] = true
			if d.Label != "" && labels[d.Label] {
				r.fail(place, "the label %s is used twice on %s", d.Label, board.Node)
			}
			labels[d.Label] = true
			circuits := slices.Clone(d.Circuits)
			for _, c := range d.Channels {
				circuits = append(circuits, c.Circuits...)
			}
			for _, c := range circuits {
				if r.need(c, place, categorySystem) && !strings.HasPrefix(r.b.System(c).Type, "elec:") {
					r.fail(place, "%s is no electrical circuit", c)
				}
			}
			for _, c := range d.Channels {
				for _, n := range c.Nodes {
					r.need(n, place, categoryNode)
				}
			}
		}
	}
	for _, board := range r.b.Boards {
		if board.FedBy != "" && !ids[board.FedBy] {
			r.fail(boardsPath, "%s is fed by %s, which is no device", board.Node, board.FedBy)
		}
		for _, d := range board.Devices {
			if d.FedBy != "" && !ids[d.FedBy] {
				r.fail(boardsPath+" ("+d.ID+")", "fed by %s, which is no device", d.FedBy)
				continue
			}
			x, on := d, board
			for n := 0; x != nil; n++ {
				if n > MaxFeeders {
					r.fail(boardsPath+" ("+d.ID+")", "%s feeds itself, or more than %d devices lie in front of it", d.ID, MaxFeeders)
					break
				}
				x, on = r.b.Feeder(x, on)
			}
		}
	}
}

func (b *Building) checkBoard(x *Board) error {
	long := func(limit int, texts ...string) bool {
		return slices.ContainsFunc(texts, func(s string) bool { return utf8.RuneCountInString(s) > limit })
	}
	switch {
	case x.Rows < 1 || x.Rows > MaxRows:
		return fault.New(fault.Usage, "rows", "has to be between 1 and %d", MaxRows)
	case x.Modules < 1 || x.Modules > MaxModules:
		return fault.New(fault.Usage, "modules", "has to be between 1 and %d", MaxModules)
	case len(x.Devices) > MaxDevices:
		return fault.New(fault.Limit, "devices", "more than %d devices", MaxDevices)
	case long(MaxBoardNote, x.Note):
		return fault.New(fault.Limit, "note", "has more than %d characters", MaxBoardNote)
	}
	if _, category := b.Kind(x.Node); category != categoryNode {
		return fault.New(fault.Ref, x.Node, "no such node")
	}
	if _, err := time.Parse("2006-01-02", x.Date); x.Date != "" && err != nil {
		return fault.New(fault.Usage, x.Date, "has to be a date as YYYY-MM-DD")
	}
	for _, d := range x.Devices {
		switch {
		case !deviceID.MatchString(d.ID) || len(d.ID) > MaxDeviceText:
			return fault.New(fault.Usage, d.ID, "an id of a device is dev- and lower case letters, digits and dashes")
		case !slices.Contains(DeviceKinds, d.Kind):
			return fault.New(fault.Usage, d.Kind, "not a kind of device: %s", strings.Join(DeviceKinds, ", "))
		case !slices.Contains(DeviceStates, d.State):
			return fault.New(fault.Usage, "state", "has to be known, assumed or unknown")
		case d.Row < 1 || d.Row > MaxRows || d.Slot < 1 || d.Slot > MaxModules+1 || d.Width <= 0 || d.Width > MaxModules:
			return fault.New(fault.Usage, d.ID, "row, slot and width have to lie on a board")
		case d.Poles < 0 || d.Poles > 4 || d.Rating < 0 || d.Rating > 10_000 || d.Residual < 0 || d.Residual > 10_000:
			return fault.New(fault.Usage, d.ID, "poles, rating or residual current is out of range")
		case d.Characteristic != "" && !slices.Contains(Characteristics, d.Characteristic):
			return fault.New(fault.Usage, d.Characteristic, "has to be B, C, D, K or Z")
		case d.ResidualType != "" && !slices.Contains(ResidualTypes, d.ResidualType):
			return fault.New(fault.Usage, d.ResidualType, "has to be AC, A, F or B")
		case slices.ContainsFunc(d.Phases, func(p string) bool { return !slices.Contains(Phases, p) }) || len(d.Phases) > 3:
			return fault.New(fault.Usage, "phases", "are L1, L2 and L3")
		case len(d.Channels) > MaxChannels || len(d.Circuits) > MaxChannels:
			return fault.New(fault.Limit, d.ID, "more than %d channels or circuits", MaxChannels)
		case long(MaxDeviceText, d.Label, d.Text) || long(MaxBoardNote, d.Note):
			return fault.New(fault.Limit, d.ID, "a text is too long")
		}
		for _, c := range d.Channels {
			if c.Name == "" || long(MaxDeviceText, c.Name, c.Text) || len(c.Nodes) > MaxChannels || len(c.Circuits) > MaxChannels {
				return fault.New(fault.Usage, d.ID, "a channel needs a short name")
			}
		}
	}
	return nil
}

// Prepare fills in what was left out of a device: id, width, state and the phases of a three-pole device.
func (b *Building) Prepare(x *Board) {
	used := map[string]bool{}
	for _, other := range b.Boards {
		if other.Node != x.Node {
			for _, d := range other.Devices {
				used[d.ID] = true
			}
		}
	}
	for _, d := range x.Devices {
		used[d.ID] = true
	}
	for _, d := range x.Devices {
		if d.ID == "" {
			base := "dev-" + slug(d.Label)
			if base == "dev-" {
				base = "dev-" + slug(d.Kind)
			}
			id := base
			for n := 2; used[id]; n++ {
				id = fmt.Sprintf("%s-%d", base, n)
			}
			d.ID, used[id] = id, true
		}
		if d.State == "" {
			d.State = "assumed"
		}
		if d.Width == 0 {
			d.Width = DefaultWidth(d.Kind, d.Poles, d.Neutral)
		}
		if d.Poles == 3 && len(d.Phases) == 0 {
			d.Phases = slices.Clone(Phases)
		}
	}
	slices.SortStableFunc(x.Devices, func(p, q *Device) int {
		if p.Row != q.Row {
			return p.Row - q.Row
		}
		switch {
		case p.Slot < q.Slot:
			return -1
		case p.Slot > q.Slot:
			return 1
		}
		return 0
	})
}

func slug(s string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			out.WriteRune(r)
		case out.Len() > 0 && !strings.HasSuffix(out.String(), "-"):
			out.WriteByte('-')
		}
	}
	return strings.Trim(out.String(), "-")
}

// SetBoard records the content of one box, replacing what was there; a board without rows is removed. It returns
// the board as written. b is not changed: load again.
func (b *Building) SetBoard(ctx context.Context, store Store, x Board) (*Board, error) {
	all := slices.Clone(b.Boards)
	i := slices.IndexFunc(all, func(o *Board) bool { return o.Node == x.Node })
	if x.Rows == 0 && len(x.Devices) == 0 {
		if i < 0 {
			return nil, fault.New(fault.Ref, x.Node, "no such board")
		}
		return &x, writeBoards(ctx, store, slices.Delete(all, i, i+1))
	}
	devices := make([]*Device, len(x.Devices))
	for n, d := range x.Devices {
		if d == nil {
			return nil, fault.New(fault.Usage, "devices", "a device is empty")
		}
		copied := *d
		devices[n] = &copied
	}
	x.Devices = devices
	b.Prepare(&x)
	if err := b.checkBoard(&x); err != nil {
		return nil, err
	}
	if i < 0 {
		all = append(all, &x)
	} else {
		all[i] = &x
	}
	if len(all) > MaxBoards {
		return nil, fault.New(fault.Limit, boardsPath, "more than %d boards", MaxBoards)
	}
	return &x, writeBoards(ctx, store, all)
}

func writeBoards(ctx context.Context, store Store, all []*Board) error {
	before, err := ReadFile(ctx, store, boardsPath, DefaultLimits.FileBytes)
	existed := err == nil
	if !existed && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	root := &canon.Node{Kind: canon.Map}
	if existed {
		if root, err = canon.ParseYAML(before, boardsPath); err != nil {
			return err
		}
	}
	list := &canon.Node{Kind: canon.List}
	for _, x := range all {
		copied := *x
		if copied.Devices == nil {
			copied.Devices = []*Device{}
		}
		node, err := canon.FromValue(&copied)
		if err != nil {
			return fault.Wrap(fault.Usage, x.Node, err)
		}
		list.Items = append(list.Items, node)
	}
	root.Set("boards", list)
	content := root.YAML()
	if int64(len(content)) > DefaultLimits.FileBytes {
		return fault.New(fault.Limit, boardsPath, "file is larger than %d bytes", DefaultLimits.FileBytes)
	}
	if err := store.Write(ctx, boardsPath, content); err != nil {
		return fault.Wrap(fault.IO, boardsPath, err)
	}
	// what is written has to load again, else it is taken back
	if _, err := Load(ctx, store, Limits{}); err != nil {
		if !existed {
			before = []byte("boards: []\n")
		}
		return errors.Join(err, store.Write(ctx, boardsPath, before))
	}
	return nil
}

// AllCircuits are the circuits a device protects itself or through its channels.
func (d *Device) AllCircuits() []string {
	circuits := slices.Clone(d.Circuits)
	for _, c := range d.Channels {
		circuits = append(circuits, c.Circuits...)
	}
	return circuits
}

// Reached are the nodes that a circuit supplies according to the record, boxes left out: its own nodes and the nodes
// at which one of its cables begins or ends, which may belong to the file of another circuit.
func (b *Building) Reached(s *System) []*Node {
	seen := map[string]bool{}
	var result []*Node
	add := func(n *Node) {
		if n != nil && n.State != Removed && !seen[n.ID] && b.Board(n.ID) == nil {
			seen[n.ID] = true
			result = append(result, n)
		}
	}
	for _, n := range s.Nodes {
		add(n)
	}
	for _, segment := range s.Segments {
		if segment.State != Removed {
			for _, end := range []string{segment.From, segment.To} {
				id, _, _ := strings.Cut(end, "/")
				add(b.Node(id))
			}
		}
	}
	return result
}
