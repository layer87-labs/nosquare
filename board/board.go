// Package board answers questions about what is inside the distribution boards of a building: what a device feeds,
// which devices lie in front of a socket, what is connected to which phase. The answers are only as good as what
// somebody recorded. They are never proof that anything is dead.
package board

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// Item is a device with what follows from the building around it.
type Item struct {
	Device *building.Device `json:"device"`
	Board  string           `json:"board"` // node of the box
	Kind   string           `json:"kind"`  // name of the kind
	// What it is for: the text of the user, else the names of the circuits, else the kind.
	What     string   `json:"what"`
	Rooms    []string `json:"rooms"`    // names
	Circuits []string `json:"circuits"` // names
	Feeder   string   `json:"feeder,omitempty"`
	// Residual is the residual current device that the item is or lies behind.
	Residual   string    `json:"residual,omitempty"`
	ResidualID string    `json:"residual_id,omitempty"`
	Phases     []string  `json:"phases,omitempty"`
	Channels   []Channel `json:"channels,omitempty"`
	// AlsoFedBy are other devices that serve something this one serves directly.
	AlsoFedBy []string `json:"also_fed_by,omitempty"`
}

// Channel is an output of an actuator or a port of a patch panel.
type Channel struct {
	Name  string   `json:"name"`
	What  string   `json:"what"`
	Rooms []string `json:"rooms"`
}

// Box is one board.
type Box struct {
	Node    string  `json:"node"`
	Name    string  `json:"name"`
	Where   string  `json:"where"` // storey and room
	Rows    int     `json:"rows"`
	Modules int     `json:"modules"`
	FedBy   string  `json:"fed_by,omitempty"` // label of the device that feeds it, and its box
	Date    string  `json:"date,omitempty"`
	Note    string  `json:"note,omitempty"`
	Items   []*Item `json:"items"`
	// Version changes with anything that a print of the box shows.
	Version string `json:"version"`
}

// View is a building seen from its boards.
type View struct {
	g     *geometry.Result
	Boxes []*Box

	b     *building.Building
	lang  string
	room  map[string]string // of a node
	rooms map[string]building.Named
	items map[string]*Item // by device id
	// built once, see index
	order            []*building.Device
	circuit, serves  map[string][]string
	front, behind    map[string][]*building.Device
	serving, listing map[string][]*building.Device
}

// Label is what people call the device.
func Label(d *building.Device) string { return cmp.Or(d.Label, strings.TrimPrefix(d.ID, "dev-")) }

// KindName is the name of a kind of device in a language.
func KindName(kind, lang string) string {
	switch kind {
	case "main_switch":
		return i18n.T(lang, "Main switch")
	case "meter":
		return i18n.T(lang, "Meter")
	case "surge_protection":
		return i18n.T(lang, "Surge protection")
	case "rcd":
		return i18n.T(lang, "Residual current device")
	case "breaker":
		return i18n.T(lang, "Circuit breaker")
	case "rcbo":
		return i18n.T(lang, "Breaker with residual current protection")
	case "contactor":
		return i18n.T(lang, "Contactor")
	case "relay":
		return i18n.T(lang, "Relay")
	case "transformer":
		return i18n.T(lang, "Transformer")
	case "power_supply":
		return i18n.T(lang, "Power supply")
	case "actuator":
		return i18n.T(lang, "Actuator")
	case "rail_device":
		return i18n.T(lang, "Rail device")
	case "patch_panel":
		return i18n.T(lang, "Patch panel")
	case "terminals":
		return i18n.T(lang, "Terminal blocks")
	case "blank":
		return i18n.T(lang, "Blank cover")
	}
	return i18n.T(lang, "Free place")
}

func name(n building.Named, lang, otherwise string) string {
	if text := n.Names[lang]; text != "" {
		return text
	}
	if n.Name != nil && *n.Name != "" {
		return *n.Name
	}
	return otherwise
}

// Of builds the view. Rooms come from where the nodes are placed.
func Of(b *building.Building, g *geometry.Result, lang string) *View {
	v := &View{b: b, g: g, lang: lang, room: map[string]string{}, rooms: map[string]building.Named{}, items: map[string]*Item{},
		circuit: map[string][]string{}, front: map[string][]*building.Device{}, behind: map[string][]*building.Device{},
		serves: map[string][]string{}, serving: map[string][]*building.Device{}, listing: map[string][]*building.Device{}}
	storeys, nodes := map[string]building.Named{}, map[string]*geometry.Node{}
	for _, s := range g.Geometry.Storeys {
		storeys[s.ID] = s.Named
	}
	for _, r := range g.Geometry.Rooms {
		v.rooms[r.ID] = r.Named
	}
	for _, s := range g.Geometry.Systems {
		for _, n := range s.Nodes {
			v.room[n.ID], nodes[n.ID] = n.Room, n
		}
	}
	for _, x := range b.Boards {
		box := &Box{Node: x.Node, Name: x.Node, Rows: x.Rows, Modules: x.Modules, Date: x.Date, Note: x.Note, Items: []*Item{}}
		// a box whose place is not measured yet is not in the geometry, but it has its name
		if n := b.Node(x.Node); n != nil && nodes[x.Node] == nil {
			t, _ := b.Registry.Type(n.Type)
			box.Name = name(n.Named, lang, cmp.Or(t.Names[lang], t.Names["en"], x.Node))
		}
		if n := nodes[x.Node]; n != nil {
			t, _ := b.Registry.Type(n.Type)
			box.Name = name(n.Named, lang, cmp.Or(t.Names[lang], t.Names["en"], x.Node))
			var where []string
			if s, ok := storeys[n.Storey]; ok {
				where = append(where, name(s, lang, n.Storey))
			}
			if r, ok := v.rooms[n.Room]; ok {
				where = append(where, name(r, lang, n.Room))
			}
			box.Where = strings.Join(where, " · ")
		}
		for _, d := range x.Devices {
			item := v.item(d, x)
			box.Items = append(box.Items, item)
			v.items[d.ID] = item
		}
		v.Boxes = append(v.Boxes, box)
	}
	v.index()
	for i, x := range b.Boards {
		if d, on := b.Device(x.FedBy); d != nil {
			v.Boxes[i].FedBy = Label(d) + " · " + v.Box(on.Node).Name
			// the device that feeds a box serves the rooms of everything in it
			v.items[d.ID].Rooms = v.Off(d.ID).Rooms
		}
	}
	for _, box := range v.Boxes {
		for _, x := range box.Items {
			x.AlsoFedBy = v.alsoFedBy(x)
		}
	}
	for _, box := range v.Boxes {
		box.Version = v.version(box)
	}
	return v
}

// alsoFedBy names the devices besides x that serve what x serves directly, leaving out those in front of or behind it.
func (v *View) alsoFedBy(x *Item) []string {
	d := x.Device
	if d.Kind == "blank" || d.Kind == "free" {
		return nil
	}
	found := map[string]bool{}
	for _, n := range v.serves[d.ID] {
		for _, other := range v.serving[n] {
			found[other.ID] = true
		}
	}
	for _, c := range circuitsOf(d) {
		for _, other := range v.listing[c] {
			found[other.ID] = true
		}
	}
	var result []string
	for _, other := range v.order {
		if !found[other.ID] || other == d || slices.Contains(v.front[d.ID], other) || slices.Contains(v.front[other.ID], d) {
			continue
		}
		name := Label(other)
		if item := v.items[other.ID]; item.Board != x.Board {
			name += " (" + v.Box(item.Board).Name + ")"
		}
		result = append(result, name)
	}
	return result
}

// version is a short hash of the record of a box and of the names a print takes from elsewhere, in all languages.
func (v *View) version(box *Box) string {
	printed := []any{v.b.Board(box.Node)}
	named := func(id string) {
		if n := v.b.Node(id); n != nil {
			printed = append(printed, n.Named)
		}
		if r, ok := v.rooms[v.room[id]]; ok {
			printed = append(printed, r)
		}
	}
	named(box.Node)
	for _, x := range box.Items {
		for _, c := range circuitsOf(x.Device) {
			if s := v.b.System(c); s != nil {
				printed = append(printed, s.Named)
			}
		}
		// and what lies behind it, also in other boxes: its rooms are printed with this device
		for _, other := range v.behind[x.Device.ID] {
			for _, n := range v.serves[other.ID] {
				named(n)
			}
		}
		printed = append(printed, x.AlsoFedBy, x.Residual, x.Feeder, x.Phases)
	}
	data, _ := json.Marshal(printed) // a loaded board holds nothing that JSON cannot
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:3])
}

// Box returns a board of the view by its node, or nil.
func (v *View) Box(node string) *Box {
	for _, x := range v.Boxes {
		if x.Node == node {
			return x
		}
	}
	return nil
}

// Item returns a device of the view by its id, or nil.
func (v *View) Item(id string) *Item { return v.items[id] }

// Find returns the devices with the id or else the label; a label may be used in several boxes.
func (v *View) Find(name string) []*Item {
	if x := v.items[name]; x != nil {
		return []*Item{x}
	}
	var found []*Item
	for _, box := range v.Boxes {
		for _, x := range box.Items {
			if strings.EqualFold(Label(x.Device), name) {
				found = append(found, x)
			}
		}
	}
	return found
}

// chain is the device and what lies in front of it, nearest first. Loading a building refuses circles.
func (v *View) chain(d *building.Device, board *building.Board) []*building.Device {
	var chain []*building.Device
	for d != nil && len(chain) <= building.MaxFeeders {
		chain = append(chain, d)
		d, board = v.b.Feeder(d, board)
	}
	return chain
}

// nodes of a circuit, without the box itself.
func (v *View) nodes(circuit string) []string {
	if nodes, ok := v.circuit[circuit]; ok {
		return nodes
	}
	var result []string
	if s := v.b.System(circuit); s != nil {
		for _, n := range v.b.Reached(s) {
			result = append(result, n.ID)
		}
	}
	v.circuit[circuit] = result
	return result
}

// index works out once what every device serves and lies behind, so that the questions do not compare every device
// with every node again.
func (v *View) index() {
	for _, x := range v.b.Boards {
		for _, d := range x.Devices {
			v.order = append(v.order, d)
			v.front[d.ID] = v.chain(d, x)
			for _, f := range v.front[d.ID] {
				v.behind[f.ID] = append(v.behind[f.ID], d)
			}
			nodes := v.served(d)
			slices.Sort(nodes)
			v.serves[d.ID] = slices.Compact(nodes)
			for _, n := range v.serves[d.ID] {
				v.serving[n] = append(v.serving[n], d)
			}
			for _, c := range slices.Compact(slices.Sorted(slices.Values(circuitsOf(d)))) {
				v.listing[c] = append(v.listing[c], d)
			}
		}
	}
}

func (v *View) roomNames(nodes []string) []string {
	result := []string{}
	for _, n := range nodes {
		id := v.room[n]
		if r, ok := v.rooms[id]; ok {
			if text := name(r, v.lang, id); !slices.Contains(result, text) {
				result = append(result, text)
			}
		}
	}
	return result
}

func (v *View) circuitNames(circuits []string) []string {
	result := []string{}
	for _, c := range circuits {
		if s := v.b.System(c); s != nil {
			result = append(result, name(s.Named, v.lang, c))
		}
	}
	return result
}

// served are the nodes a device feeds or switches by itself.
func (v *View) served(d *building.Device) []string {
	var nodes []string
	for _, c := range d.Circuits {
		nodes = append(nodes, v.nodes(c)...)
	}
	for _, c := range d.Channels {
		for _, s := range c.Circuits {
			nodes = append(nodes, v.nodes(s)...)
		}
		nodes = append(nodes, c.Nodes...)
	}
	return nodes
}

func (v *View) item(d *building.Device, board *building.Board) *Item {
	kind := KindName(d.Kind, v.lang)
	x := &Item{Device: d, Board: board.Node, Kind: kind, Circuits: v.circuitNames(d.Circuits), Rooms: v.roomNames(v.served(d))}
	x.What = cmp.Or(d.Text, strings.Join(x.Circuits, ", "), kind)
	chain := v.chain(d, board)
	if len(chain) > 1 {
		x.Feeder = Label(chain[1])
	}
	for _, c := range chain {
		if c.Kind == "rcd" || c.Kind == "rcbo" {
			x.Residual, x.ResidualID = Label(c), c.ID
			break
		}
	}
	// a device without a phase of its own is on that of a single-phase device in front of it
	for _, c := range chain {
		if len(c.Phases) > 0 {
			if c == d || len(c.Phases) == 1 {
				x.Phases = c.Phases
			}
			break
		}
	}
	for _, c := range d.Channels {
		nodes := slices.Clone(c.Nodes)
		for _, s := range c.Circuits {
			nodes = append(nodes, v.nodes(s)...)
		}
		var names []string
		for _, n := range c.Nodes {
			if node := v.b.Node(n); node != nil {
				t, _ := v.b.Registry.Type(node.Type)
				names = append(names, name(node.Named, v.lang, cmp.Or(t.Names[v.lang], t.Names["en"])))
			}
		}
		names = slices.DeleteFunc(append(v.circuitNames(c.Circuits), names...), func(s string) bool { return s == "" })
		x.Channels = append(x.Channels, Channel{Name: c.Name, What: cmp.Or(c.Text, strings.Join(names, ", ")), Rooms: v.roomNames(nodes)})
	}
	return x
}

// Behind is what a device feeds: the devices after it, also in other boxes, and what they and it serve.
type Behind struct {
	Item    *Item   `json:"device"`
	Devices []*Item `json:"devices"`
	// AlsoFedBy are devices that do not lie behind this one and still serve something it serves: switching this one
	// off may leave that live.
	AlsoFedBy []*Item  `json:"also_fed_by"`
	Circuits  []string `json:"circuits"`
	Nodes     []string `json:"nodes"`
	Rooms     []string `json:"rooms"`
}

// circuitsOf are the circuits a device protects itself or through its channels.
func circuitsOf(d *building.Device) []string {
	circuits := slices.Clone(d.Circuits)
	for _, c := range d.Channels {
		circuits = append(circuits, c.Circuits...)
	}
	return circuits
}

// Off says what a device feeds according to the record. It returns nil for an unknown device.
func (v *View) Off(id string) *Behind {
	d, _ := v.b.Device(id)
	if d == nil {
		return nil
	}
	result := &Behind{Item: v.items[id], Devices: []*Item{}, AlsoFedBy: []*Item{}, Circuits: []string{}, Nodes: []string{}}
	var circuits, nodes []string
	behind := map[string]bool{}
	for _, other := range v.behind[d.ID] {
		behind[other.ID] = true
		if other != d && other.Kind != "blank" && other.Kind != "free" {
			result.Devices = append(result.Devices, v.items[other.ID])
		}
		circuits = append(circuits, circuitsOf(other)...)
		nodes = append(nodes, v.serves[other.ID]...)
	}
	slices.Sort(circuits)
	circuits = slices.Compact(circuits)
	slices.Sort(nodes)
	nodes = slices.Compact(nodes)
	also := map[string]bool{}
	for _, n := range nodes {
		for _, other := range v.serving[n] {
			also[other.ID] = true
		}
	}
	// a circuit counts also while none of its nodes are recorded yet
	for _, c := range circuits {
		for _, other := range v.listing[c] {
			also[other.ID] = true
		}
	}
	for _, other := range v.order {
		if also[other.ID] && !behind[other.ID] {
			result.AlsoFedBy = append(result.AlsoFedBy, v.items[other.ID])
		}
	}
	result.Circuits = append(result.Circuits, v.circuitNames(circuits)...)
	result.Nodes = append(result.Nodes, nodes...)
	result.Rooms = v.roomNames(result.Nodes)
	return result
}

// For is the devices that serve a node, each with what lies in front of it, nearest first.
func (v *View) For(node string) [][]*Item {
	result := [][]*Item{}
	for _, d := range v.serving[node] {
		var chain []*Item
		for _, c := range v.front[d.ID] {
			chain = append(chain, v.items[c.ID])
		}
		result = append(result, chain)
	}
	return result
}

// Load is what is connected to one phase, as far as powers are recorded.
type Load struct {
	Phase string  `json:"phase"`
	Watt  float64 `json:"watt"`
	Known int     `json:"known"` // consumers whose power is recorded
	Total int     `json:"total"`
}

// Loads adds up the recorded powers per phase. A device on several phases shares its load among them evenly.
func (v *View) Loads() []Load {
	loads := []Load{{Phase: "L1"}, {Phase: "L2"}, {Phase: "L3"}}
	counted := map[string]bool{}
	for _, box := range v.Boxes {
		for _, x := range box.Items {
			if len(x.Phases) == 0 {
				continue
			}
			for _, n := range v.served(x.Device) {
				node := v.b.Node(n)
				if counted[n] || node == nil || !consumes(node.Type) {
					continue
				}
				counted[n] = true
				watt, known := node.Props["elec.power"].(float64)
				for i := range loads {
					if !slices.Contains(x.Phases, loads[i].Phase) {
						continue
					}
					loads[i].Total++
					if known {
						loads[i].Known++
						loads[i].Watt += watt / float64(len(x.Phases))
					}
				}
			}
		}
	}
	return loads
}

func consumes(kind string) bool {
	return kind == "elec:socket" || kind == "elec:connection" || kind == "elec:luminaire" || kind == "elec:spotlight"
}
