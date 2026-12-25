package survey

// The form that records a distribution board in the browser, in front of the open box: what it has to show, and the one
// version it stores at the end.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/todo"
)

// EditorAnswer is what the form starts with.
type EditorAnswer struct {
	Boxes    []EditorBox  `json:"boxes"`
	Rooms    []EditorRoom `json:"rooms"`
	Circuits []Object     `json:"circuits"`
}

// EditorBox is a node that holds devices, or can.
type EditorBox struct {
	Node    string             `json:"node"`
	Name    string             `json:"name"`
	Rows    int                `json:"rows"` // 0: nothing recorded yet
	Modules int                `json:"modules"`
	Devices []*building.Device `json:"devices"`
}

// EditorRoom is a room a new box can be in.
type EditorRoom struct {
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Walls []EditorWall `json:"walls"`
}

// EditorWall is named by the corner numbers of the measuring sheet.
type EditorWall struct {
	Edge  [2]string `json:"edge"`
	Label string    `json:"label"`
}

func (j *job) boardEdit(now *state) (*Result, error) {
	b, lang := now.b, j.Input.Tool.Language
	a := EditorAnswer{Boxes: []EditorBox{}, Rooms: []EditorRoom{}, Circuits: []Object{}}
	name := j.names(now)
	called := func(n building.Named, id string) string {
		if text, ok := n.Names[lang]; ok && text != "" {
			return text
		}
		if n.Name != nil && *n.Name != "" {
			return *n.Name
		}
		return id
	}
	// the boxes of the electricity first: they are what somebody stands in front of
	systems := slices.Clone(b.Systems)
	slices.SortStableFunc(systems, func(x, y *building.System) int {
		return rank(x.Type) - rank(y.Type)
	})
	for _, s := range systems {
		if s.Type == "elec:circuit" {
			a.Circuits = append(a.Circuits, Object{s.ID, called(s.Named, s.ID)})
		}
		for _, n := range s.Nodes {
			have := b.Board(n.ID)
			if have == nil && n.Type != "elec:board" {
				continue
			}
			box := EditorBox{Node: n.ID, Name: called(n.Named, n.ID), Modules: 12, Devices: []*building.Device{}}
			if have != nil {
				box.Rows, box.Modules, box.Devices = have.Rows, have.Modules, have.Devices
			}
			a.Boxes = append(a.Boxes, box)
		}
	}
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			room := EditorRoom{ID: r.ID, Name: name(r.ID, called(r.Named, r.ID)), Walls: []EditorWall{}}
			// corners are numbered as on the sheet, in the order of the boundary
			for i, p := range r.Boundary {
				next := r.Boundary[(i+1)%len(r.Boundary)]
				room.Walls = append(room.Walls, EditorWall{[2]string{p, next}, strconv.Itoa(i+1) + "–" + strconv.Itoa((i+1)%len(r.Boundary)+1)})
			}
			a.Rooms = append(a.Rooms, room)
		}
	}
	data, err := canon.JSON(a)
	if err != nil {
		return nil, err
	}
	data, err = harmlessJSON(data)
	return &Result{Answer: data}, err
}

// BoardFormArgs are what the form sends: only the devices that are new or changed.
type BoardFormArgs struct {
	BoardWriteArgs
	// New places a box that the building does not have yet; Board is then its name.
	New *NewBox `json:"new,omitempty"`
}

// NewBox says where a new box is.
type NewBox struct {
	Room string    `json:"room"`
	Edge [2]string `json:"edge"`
}

func (j *job) boardForm(ctx context.Context, now *state) (*Result, error) {
	var args BoardFormArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	at := now
	if args.New != nil {
		var err error
		if args.Board, at, err = j.placeBox(ctx, now, args.Board, *args.New); err != nil {
			return nil, err
		}
	}
	if err := onlyNewLabels(at.b, args.BoardWriteArgs); err != nil {
		return nil, err
	}
	after, c, err := j.writeBoard(ctx, at, args.BoardWriteArgs)
	if err != nil {
		return nil, err
	}
	if after, err = j.askPurpose(ctx, after, c); err != nil {
		return nil, err
	}
	return j.changedTo(ctx, now, after, c)
}

// onlyNewLabels refuses a new device of the form whose number is in the box already. writeBoard would take the label
// for that device and change it, which is right for somebody who dictates and wrong for a draft made before that
// device was written down.
func onlyNewLabels(b *building.Building, args BoardWriteArgs) error {
	node, err := namedNode(b, args.Board)
	if err != nil {
		return err
	}
	have := b.Board(node)
	if have == nil {
		return nil
	}
	for _, given := range args.Devices {
		if given.ID != "" || given.Label == nil || *given.Label == "" {
			continue
		}
		for _, d := range have.Devices {
			// one that is taken out or gets another number in the same call gives its number free
			freed := slices.Contains(args.Remove, d.ID) || slices.ContainsFunc(args.Devices, func(o DeviceArgs) bool {
				return o.ID == d.ID && o.Label != nil && !strings.EqualFold(*o.Label, d.Label)
			})
			if strings.EqualFold(d.Label, *given.Label) && !freed || d.ID == *given.Label { // writeBoard finds a device by its id as well
				return fault.New(fault.Usage, d.Label, "this number is in the box already: %s", d.Label)
			}
		}
	}
	return nil
}

// placeBox adds the node of a box to the electrical supply, on a wall of a room.
func (j *job) placeBox(ctx context.Context, now *state, name string, where NewBox) (string, *state, error) {
	if name = strings.TrimSpace(name); name == "" {
		return "", nil, fault.New(fault.Usage, "name", "a new box needs a name")
	} else if utf8.RuneCountInString(name) > maxBoxName {
		return "", nil, fault.New(fault.Limit, "name", "the name of the box is too long")
	}
	room := now.b.Room(where.Room)
	if room == nil || !isWall(room.Boundary, where.Edge) {
		return "", nil, fault.New(fault.Ref, where.Room, "no such wall")
	}
	e := newEditor(now.files)
	add := func(kind, in string, value map[string]any) error {
		node, err := canon.FromValue(value)
		if err != nil {
			return err
		}
		return e.add(kind, in, node)
	}
	system := ""
	for _, s := range now.b.Systems {
		if s.Type == "elec:supply" || system == "" && strings.HasPrefix(s.Type, "elec:") {
			system = s.ID
		}
	}
	if system == "" {
		system = "sys-electric"
		if err := add("system", "", map[string]any{"id": system, "type": "elec:supply", "name": "Electrical supply"}); err != nil {
			return "", nil, err
		}
	}
	id := "n-box-1"
	for i := 2; now.b.Node(id) != nil; i++ {
		id = "n-box-" + strconv.Itoa(i)
	}
	if err := add("node", system, map[string]any{"id": id, "type": "elec:board", "name": name,
		"placement": map[string]any{"host": map[string]any{"room": where.Room, "edge": []any{where.Edge[0], where.Edge[1]}}, "anchor": where.Edge[0]},
		"ports":     []any{map[string]any{"id": "in", "role": "in"}}}); err != nil {
		return "", nil, err
	}
	after, err := j.replace(ctx, now, e.write())
	return id, after, err
}

// askPurpose puts a question on the to-do list for each breaker that was written down without what it is for. The
// check closes it as soon as that is known.
func (j *job) askPurpose(ctx context.Context, now *state, c Change) (*state, error) {
	b, err := building.Load(ctx, storage.NewMemory(now.files), j.Limits.building())
	if err != nil {
		return nil, err
	}
	var entries []building.Entry
	for _, d := range c.Devices {
		if d == nil {
			continue
		}
		e, err := todo.Take(b, now.found, "f-breaker-without-circuit-"+d.Device.ID, j.Input.Tool.Language)
		if err != nil { // the check does not ask, or the question is on the list already
			continue
		}
		e.State, e.Date, e.Changed, e.ChangedVia = "open", j.Input.Tool.day(), j.Input.Tool.day(), "browser"
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return now, nil
	}
	memory := storage.NewMemory(now.files)
	if _, err := b.SetEntries(ctx, memory, entries); err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	return j.replace(ctx, now, files)
}

const maxBoxName = 80

// isWall reports whether the two corners follow each other in the boundary.
func isWall(boundary []string, edge [2]string) bool {
	i, j := slices.Index(boundary, edge[0]), slices.Index(boundary, edge[1])
	return i >= 0 && j >= 0 && ((i+1)%len(boundary) == j || (j+1)%len(boundary) == i)
}

func rank(system string) int {
	if strings.HasPrefix(system, "elec:") {
		return 0
	}
	return 1
}
