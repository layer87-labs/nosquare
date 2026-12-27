// Package planning writes and lists what somebody wants to build: lines and devices with the state "planned". It adds
// no format of its own; a plan is systems, nodes, segments and points like the rest of the building.
package planning

import (
	"bytes"
	"cmp"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/radio"
)

// Place is where something is wanted: by plan coordinates on a storey, or by a wall of a room and the way along it.
// Without a storey and a room the place is on the plot.
type Place struct {
	Storey string   `json:"storey,omitempty" jsonschema:"storey id; empty: on the plot, outside"`
	X      *float64 `json:"x,omitempty" jsonschema:"mm, in the plan coordinates of the building, as the points of read_model have them"`
	Y      *float64 `json:"y,omitempty" jsonschema:"mm"`
	Room   string   `json:"room,omitempty" jsonschema:"instead of x and y: a room, a wall of it (two corners next to each other) and along"`
	Wall   []string `json:"wall,omitempty" jsonschema:"two corner points of the room that follow each other"`
	Along  *float64 `json:"along,omitempty" jsonschema:"mm from the first of the two corners"`
	// Opening is a window or door instead of all that: its upper edge on the wall inside, on the side of the drive, or
	// in the middle as long as nobody has said the side.
	Opening string   `json:"opening,omitempty" jsonschema:"for a shutter motor, instead of all of the above: the window or door whose shutter it drives; the place at its upper edge is assumed"`
	Height  *float64 `json:"height,omitempty" jsonschema:"inside: mm above the finished floor; only a device on the ceiling can go without. Outside, of a device: mm above the ground"`
	Depth   *float64 `json:"depth,omitempty" jsonschema:"outside: mm below the terrain to the top of the line; left out when not decided"`
}

// End is where a line starts or ends: a node that is there, or a new planned device.
type End struct {
	Node string `json:"node,omitempty" jsonschema:"id of a node that is there; else a new device of the given type at the given place"`
	Type string `json:"type,omitempty" jsonschema:"type of the new device, e.g. elec:socket; a neutral end when left out"`
	Place
}

// Line is one planned run.
type Line struct {
	ID      string   `json:"id,omitempty" jsonschema:"a planned line to draw again; empty: a new one"`
	Type    string   `json:"type" jsonschema:"type of segment: elec:cable, elec:conduit, net:cable, plumb:pipe, hvac:pipe, hvac:duct ..."`
	System  string   `json:"system,omitempty" jsonschema:"type of system a run belongs to, e.g. plumb:hot_water; default by the type of line"`
	Name    string   `json:"name,omitempty"`
	Size    *float64 `json:"size,omitempty" jsonschema:"outer diameter in mm, also of a cable: not its cross-section in mm². Empty when nobody knows it"`
	Conduit string   `json:"conduit,omitempty" jsonschema:"the empty conduit it goes into"`
	Clear   []string `json:"clear,omitempty" jsonschema:"when drawing again: name, size or conduit to empty; fields left out are kept"`
	From    End      `json:"from"`
	Via     []Place  `json:"via,omitempty" jsonschema:"the points on the way, in order"`
	To      End      `json:"to"`
}

// Device is one device without a line: planned, or one that sends and is there already.
type Device struct {
	Type   string `json:"type" jsonschema:"type of node, e.g. elec:socket, elec:luminaire, elec:wallbox"`
	Name   string `json:"name,omitempty"`
	Exists bool   `json:"exists,omitempty" jsonschema:"true: it is there already, only for net:access_point, net:border_router and net:radio_node, so that its signals can be measured"`
	Place
	RadioData
}

// Measure is what was found when a planned point was built.
type Measure struct {
	Point  string   `json:"point" jsonschema:"id of a point or node of what is built"`
	Height *float64 `json:"height,omitempty" jsonschema:"inside: mm above the floor"`
	Depth  *float64 `json:"depth,omitempty" jsonschema:"outside: mm below the terrain"`
}

// Request is one change of the plan. Exactly one of line, device, panels, shade, sky, radio, remove, built and discard is given.
type Request struct {
	Line     *Line     `json:"line,omitempty" jsonschema:"draw a planned line, or draw one again"`
	Device   *Device   `json:"device,omitempty" jsonschema:"place a planned device"`
	Panels   *Panels   `json:"panels,omitempty" jsonschema:"solar panels on a plane of a roof, new or changed"`
	Shade    *Shade    `json:"shade,omitempty" jsonschema:"a building or a tree next door, only for the shade on the solar panels, new or changed"`
	Sky      *Sky      `json:"sky,omitempty" jsonschema:"latitude and north, without which nothing can be said about the sun"`
	Radio    *Radio    `json:"radio,omitempty" jsonschema:"for the radio map: data of a device that is there, what walls take, or measured signals"`
	Remove   []string  `json:"remove,omitempty" jsonschema:"planned lines, devices and fields of panels to drop, or shade that is no longer there"`
	Built    []string  `json:"built,omitempty" jsonschema:"planned lines, devices and fields of panels that are built now; they become existing"`
	Measured []Measure `json:"measured,omitempty" jsonschema:"with built: heights and depths found on site"`
	Discard  bool      `json:"discard,omitempty" jsonschema:"drop everything that is planned"`
}

// Done says what a change did.
type Done struct {
	Created []string `json:"created,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Built   []string `json:"built,omitempty"`
}

const (
	maxPoints    = 200
	maxName      = 120
	intoWall     = 600.0 // mm: a place this close beside a room belongs to its wall
	sigmaPlanned = 20.0
	sigmaGarden  = 50.0
	sigmaBuilt   = 10.0
	journal      = "observations/planning.jsonl"
)

// The system a new line of a type goes into when it starts at nothing that has one, and the device that ends it.
var trades = map[string]struct{ system, end string }{
	"elec:cable": {"elec:circuit", "elec:junction_box"}, "elec:conduit": {"elec:circuit", "elec:junction_box"},
	"elec:boundary_wire": {"elec:circuit", "elec:junction_box"}, "net:cable": {"net:ethernet", "net:outlet"},
	"net:bus_cable": {"net:knx", "net:outlet"}, "net:control_cable": {"net:control", "net:outlet"},
	"plumb:pipe": {"plumb:cold_water", "plumb:junction"}, "plumb:drip_line": {"plumb:irrigation", "plumb:line_end"},
	"hvac:pipe": {"hvac:heating_circuit", "hvac:junction"}, "hvac:duct": {"hvac:supply_air", "hvac:duct_junction"},
}

// Systems are the systems a line of a type can belong to; the first is the usual one.
func Systems(lineType string) []string {
	more := map[string][]string{"plumb:pipe": {"plumb:hot_water", "plumb:waste_water", "plumb:gas", "plumb:rain_water", "plumb:irrigation"},
		"hvac:pipe": {"hvac:cooling_circuit"}, "hvac:duct": {"hvac:extract_air"}}
	trade, ok := trades[lineType]
	if !ok {
		return nil
	}
	return append([]string{trade.system}, more[lineType]...)
}

// LineTypes are the types a line can be planned of, sorted.
func LineTypes() []string {
	var result []string
	for t := range trades {
		result = append(result, t)
	}
	slices.Sort(result)
	return result
}

type editor struct {
	b      *building.Building
	g      *geometry.Geometry
	files  map[string][]byte
	roots  map[string]*canon.Node
	before map[string]string // the files as parsed, to leave untouched ones alone
	points map[string]plane.P2
	number int
	rows   []*canon.Node // new observations
	day    string
	there  bool // the device that is entered hangs there already
}

var numbered = regexp.MustCompile(`\b(?:n|g|p|o|e|sys)-(?:plan(?:ning)?(?:-end)?|radio)-(\d+)\b`)

// highestNumber is the largest number that an id made here has in a file. The expression alone takes a quarter of a second for the
// files of a large building, so it only sees the places where one can be.
func highestNumber(data []byte) (most int) {
	for _, mark := range []string{"-plan", "-radio-"} {
		for from := 0; ; {
			i := bytes.Index(data[from:], []byte(mark))
			if i < 0 {
				break
			}
			i += from
			from = i + len(mark)
			for _, m := range numbered.FindAllSubmatch(data[max(i-4, 0):min(i+40, len(data))], -1) { // sys and what is before it
				if n, err := strconv.Atoi(string(m[1])); err == nil && n < 1_000_000 {
					most = max(most, n)
				}
			}
		}
	}
	return most
}

// WayNotDrawn is the property of a line that is straight only because nobody has said yet where it goes.
const WayNotDrawn = geometry.WayNotDrawn

// OpenEnd begins the id of the neutral end of a planned line: a place, not a device somebody chose.
const OpenEnd = "n-plan-end-"

// enteredDevice begins the id of a device that was there when somebody entered it here; it can be dropped here too.
const enteredDevice = "n-radio-"

// Entered says whether a device that is there was entered with this package.
func Entered(id string) bool { return strings.HasPrefix(id, enteredDevice) }

// Apply changes the model files of a building. It returns all files; those that are no longer needed are left out.
func Apply(b *building.Building, g *geometry.Geometry, files map[string][]byte, r Request, day string) (map[string][]byte, Done, error) {
	e := &editor{b: b, g: g, files: map[string][]byte{}, roots: map[string]*canon.Node{}, before: map[string]string{}, points: map[string]plane.P2{}, day: day}
	for name, data := range files {
		e.files[name] = data // a confirmation or a note keeps a number taken after its object is gone
		e.number = max(e.number, highestNumber(data))
	}
	for _, p := range g.Points {
		if p.X != nil && p.Y != nil {
			e.points[p.ID] = plane.P2{*p.X, *p.Y}
		}
	}
	given := 0
	for _, is := range []bool{r.Line != nil, r.Device != nil, r.Panels != nil, r.Shade != nil, r.Sky != nil, r.Radio != nil, len(r.Remove) > 0, len(r.Built) > 0, r.Discard} {
		if is {
			given++
		}
	}
	if given != 1 || len(r.Measured) > 0 && len(r.Built) == 0 {
		return nil, Done{}, fault.New(fault.Usage, "", "give one of line, device, panels, shade, sky, radio, remove, built or discard, not several at once")
	}
	var done Done
	var err error
	switch {
	case r.Line != nil:
		err = e.line(r.Line, &done)
	case r.Device != nil:
		var id string
		if e.there = r.Device.Exists; e.there && (!radio.Sends(r.Device.Type) || r.Device.Storey == "" && r.Device.Room == "") {
			return nil, Done{}, fault.New(fault.Usage, "exists", "only a router, an access point or a repeater in the building can be entered as already there")
		}
		if id, err = e.device("", r.Device.Type, r.Device.Name, r.Device.Place, ""); err == nil {
			done.Created = []string{id}
			err = e.radioData(id, r.Device.Type, r.Device.RadioData)
		}
	case r.Panels != nil:
		err = e.panels(r.Panels, &done)
	case r.Shade != nil:
		err = e.shade(r.Shade, &done)
	case r.Sky != nil:
		err = e.sky(r.Sky)
	case r.Radio != nil:
		err = e.radio(r.Radio, &done)
	case len(r.Remove) > 0:
		err = e.remove(r.Remove, &done)
	case len(r.Built) > 0:
		err = e.build(r.Built, r.Measured, &done)
	default:
		if all := Planned(b); len(all) > 0 {
			err = e.remove(all, &done)
		} else {
			err = fault.New(fault.Usage, "", "nothing is planned")
		}
	}
	if err != nil {
		return nil, Done{}, err
	}
	for name, root := range e.roots {
		if out := root.YAML(); string(out) != e.before[name] {
			e.files[name] = out
		}
	}
	if len(e.rows) > 0 {
		e.files[journal] = append(slices.Clone(e.files[journal]), canon.JSONL(e.rows)...)
	}
	return e.files, done, nil
}

// Planned lists the ids of all planned lines, devices, trenches and fields of solar panels.
func Planned(b *building.Building) []string {
	var result []string
	for _, s := range b.Systems {
		for _, g := range s.Segments {
			if g.State == building.Planned {
				result = append(result, g.ID)
			}
		}
		for _, n := range s.Nodes {
			if n.State == building.Planned {
				result = append(result, n.ID)
			}
		}
	}
	for _, x := range b.Elements {
		if isField(x) && x.State == building.Planned {
			result = append(result, x.ID)
		}
	}
	if b.Plot != nil {
		for _, x := range b.Plot.Elements {
			if x.State == building.Planned && x.Type == geometry.TrenchType {
				result = append(result, x.ID)
			}
		}
	}
	return result
}

// Files ----------------------------------------------------------------------------------------------------------------

func (e *editor) root(name string) (*canon.Node, error) {
	if root := e.roots[name]; root != nil {
		return root, nil
	}
	root, err := canon.ParseYAML(e.files[name], name)
	if err == nil {
		e.roots[name], e.before[name] = root, string(root.YAML())
	}
	return root, err
}

func (e *editor) names(prefix, suffix string) []string {
	var result []string
	for name := range e.files {
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			result = append(result, name)
		}
	}
	for name := range e.roots {
		if _, ok := e.files[name]; !ok && strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			result = append(result, name)
		}
	}
	slices.Sort(result)
	return result
}

func text(n *canon.Node, key string) string {
	if v := n.Get(key); v != nil && v.Kind == canon.String {
		return v.Text
	}
	return ""
}

func items(n *canon.Node, key string) []*canon.Node {
	if list := n.Get(key); list != nil && list.Kind == canon.List {
		return list.Items
	}
	return nil
}

// find returns the file and the object of a list of a system file or of the plot.
func (e *editor) find(list, id string) (name string, object *canon.Node, err error) {
	for _, name := range append(e.names("model/systems/", ".yaml"), e.names("model/plot.yaml", "")...) {
		root, err := e.root(name)
		if err != nil {
			return "", nil, err
		}
		for _, x := range items(root, list) {
			if text(x, "id") == id {
				return name, x, nil
			}
		}
	}
	return "", nil, nil
}

func (e *editor) push(name, list string, value any) error {
	node, err := canon.FromValue(value)
	if err != nil {
		return err
	}
	return e.pushNode(name, list, node)
}

func (e *editor) pushNode(name, list string, node *canon.Node) error {
	root, err := e.root(name)
	if err != nil {
		return err
	}
	l := root.Get(list)
	if l == nil || l.Kind != canon.List {
		l = &canon.Node{Kind: canon.List}
		root.Set(list, l)
	}
	l.Items = append(l.Items, node)
	return nil
}

func (e *editor) drop(name, list, id string) {
	if root := e.roots[name]; root != nil {
		if l := root.Get(list); l != nil {
			l.Items = slices.DeleteFunc(l.Items, func(x *canon.Node) bool { return text(x, "id") == id })
		}
	}
}

func (e *editor) next(prefix string) string {
	e.number++
	return prefix + strconv.Itoa(e.number)
}

func (e *editor) observe(row map[string]any) error {
	row["id"], row["time"] = e.next("o-planning-"), e.day
	node, err := canon.FromValue(row)
	if err != nil {
		return err
	}
	e.rows = append(e.rows, node)
	return nil
}

// forget takes the observations of removed objects out of all files, and their links to other programs.
func (e *editor) forget(gone map[string]bool) error {
	for _, name := range e.names("model/bindings/", ".yaml") {
		root, err := e.root(name)
		if err != nil {
			return err
		}
		if l := root.Get("bindings"); l != nil {
			l.Items = slices.DeleteFunc(l.Items, func(x *canon.Node) bool { return gone[text(x, "target")] })
		}
	}
	for _, name := range e.names("observations/", ".jsonl") {
		nodes, _, err := canon.ParseJSONL(e.files[name], name)
		if err != nil {
			return err
		}
		kept := slices.DeleteFunc(slices.Clone(nodes), func(n *canon.Node) bool {
			target, _, _ := strings.Cut(text(n, "target"), "/")
			return gone[target] || gone[text(n, "at")]
		})
		switch {
		case len(kept) == len(nodes):
		case len(kept) == 0:
			delete(e.files, name)
		default:
			e.files[name] = canon.JSONL(kept)
		}
	}
	return nil
}

// Places ----------------------------------------------------------------------------------------------------------------

type spot struct {
	room   string // empty: outside
	wall   [2]string
	along  float64
	depth  float64 // from the face into the room
	at     plane.P2
	height *float64
	ground *float64
}

// locate finds the wall a wanted place belongs to.
func (e *editor) locate(p Place) (spot, error) {
	s := spot{height: p.Height, ground: p.Depth}
	for _, v := range []*float64{p.Height, p.Depth, p.X, p.Y, p.Along} {
		if v != nil && (math.IsNaN(*v) || math.Abs(*v) > 1e7) {
			return s, fault.New(fault.Usage, "", "a number is out of range")
		}
	}
	if p.Opening != "" {
		return e.above(p)
	}
	if p.Depth != nil && (p.Room != "" || p.Storey != "") {
		return s, fault.New(fault.Usage, "depth", "a depth is below the ground outside; inside, give the height above the floor")
	}
	if p.Room != "" {
		room := e.b.Room(p.Room)
		if room == nil {
			return s, fault.New(fault.Ref, p.Room, "there is no such room; there are: %s", building.Nearest(p.Room, e.b.IDs("room")))
		}
		if len(p.Wall) != 2 {
			return s, fault.New(fault.Ref, p.Room, "give a room of the building and two corners of one of its walls")
		}
		if p.Along == nil {
			return s, fault.New(fault.Usage, p.Room, "a place at a wall needs along, the distance from the first of the two corners")
		}
		i, j, ok := e.wall(room.Boundary, p.Wall[0], p.Wall[1])
		if !ok {
			return s, fault.New(fault.Ref, p.Room, "these two corners are no wall of the room; its walls: %s", strings.Join(e.walls(room.Boundary), ", "))
		}
		s.room, s.wall, s.along = p.Room, [2]string{room.Boundary[i], room.Boundary[j]}, *p.Along
		if p.Wall[0] != room.Boundary[i] { // along was counted from the other corner
			a, ok := e.points[s.wall[0]]
			c, ok2 := e.points[s.wall[1]]
			if ok && ok2 {
				s.along = plane.Dist(a, c) - *p.Along
			}
		}
		return s, nil
	}
	if p.X == nil || p.Y == nil {
		return s, fault.New(fault.Usage, "", "a place needs x and y, or a room, a wall of it and along")
	}
	s.at = plane.P2{*p.X, *p.Y}
	if p.Storey == "" {
		if e.b.Plot == nil {
			return s, fault.New(fault.Usage, "", "the building has no plot; give the storey of the place")
		}
		switch {
		case p.Height != nil && p.Depth != nil:
			return s, fault.New(fault.Usage, "", "a place outside has a height above the ground or a depth below it, not both")
		case p.Height != nil && !(*p.Height >= 0):
			return s, fault.New(fault.Usage, "height", "outside, height counts up from the ground; for something in the ground give depth")
		case p.Depth != nil && !(*p.Depth >= 0):
			return s, fault.New(fault.Usage, "depth", "depth counts down from the ground; for something above it give height")
		}
		return s, nil
	}
	if e.b.Storey(p.Storey) == nil {
		return s, fault.New(fault.Ref, p.Storey, "there is no such storey; there are: %s. A place outside has none", building.Nearest(p.Storey, e.b.IDs("storey")))
	}
	best := math.Inf(1)
	for _, r := range e.g.Rooms {
		if r.Storey != p.Storey || r.State == building.Removed {
			continue
		}
		room := e.b.Room(r.ID)
		if room == nil {
			continue
		}
		inside := r.Polygon.Contains(s.at)
		for i, from := range room.Boundary {
			to := room.Boundary[(i+1)%len(room.Boundary)]
			a, ok := e.points[from]
			c, ok2 := e.points[to]
			if !ok || !ok2 || plane.Dist(a, c) < 1 {
				continue
			}
			gap := plane.SegmentDistance(s.at, a, c)
			if !inside {
				gap += intoWall // a room around the place counts before a wall beside it
				if gap > 2*intoWall {
					continue
				}
			}
			if gap < best {
				u := plane.Unit(a, c)
				n := plane.Left(u)
				d := plane.P2{s.at[0] - a[0], s.at[1] - a[1]}
				best, s.room, s.wall = gap, r.ID, [2]string{from, to}
				s.along, s.depth = plane.R1(d[0]*u[0]+d[1]*u[1]), plane.R1(d[0]*n[0]+d[1]*n[1])
			}
		}
	}
	if s.room == "" {
		return s, fault.New(fault.Usage, "", "this place is in no room and beside none; for a place outside leave the storey out")
	}
	return s, nil
}

// wall finds the wall with two ends, in the direction of the ring. Points between them that are said to lie on a straight
// line, such as those of windows and doors, are part of it.
func (e *editor) wall(ring []string, a, b string) (from, to int, ok bool) {
	i, j, n := slices.Index(ring, a), slices.Index(ring, b), len(ring)
	if i < 0 || j < 0 || i == j {
		return 0, 0, false
	}
	straight := func(from, to int) bool {
		for k := (from + 1) % n; k != to; k = (k + 1) % n {
			if x := e.b.Point(ring[k]); x == nil || len(x.On) != 2 {
				return false
			}
		}
		return true
	}
	if straight(i, j) {
		return i, j, true
	}
	return j, i, straight(j, i)
}

// walls are pairs of corners that wall takes, for a message.
func (e *editor) walls(ring []string) (pairs []string) {
	const most = 12
	corners := slices.DeleteFunc(slices.Clone(ring), func(id string) bool { return e.b.Point(id) != nil && len(e.b.Point(id).On) == 2 })
	for i, id := range corners {
		if i == most {
			return append(pairs, "…")
		}
		pairs = append(pairs, id+" – "+corners[(i+1)%len(corners)])
	}
	return pairs
}

// above is a place at the upper edge of a window, on the wall inside: on the side of the drive, else in the middle.
func (e *editor) above(p Place) (spot, error) {
	i := slices.IndexFunc(e.g.Openings, func(o *geometry.Opening) bool { return o.ID == p.Opening })
	if i < 0 {
		return spot{}, fault.New(fault.Ref, p.Opening, "there is no such window or door, or its place is not known")
	}
	o := e.g.Openings[i]
	room, face := o.Rooms[0], o.QuadInside
	if room == nil {
		room, face = o.Rooms[1], o.QuadOutside
	} else if o.Rooms[1] != nil {
		return spot{}, fault.New(fault.Usage, p.Opening, "this opening leads to another room; a shutter is on an outer wall")
	}
	if room == nil {
		return spot{}, fault.New(fault.Usage, p.Opening, "there is no room behind this opening; give a room, a wall and along")
	}
	if p.Height == nil {
		if !o.Determined || o.SillHeight.Value == nil || o.Height.Value == nil { // a height the program assumes for the picture does not count
			return spot{}, fault.New(fault.Usage, p.Opening, "nobody has measured how high this window reaches; give the height above the floor")
		}
		height := plane.R1(*o.SillHeight.Value + *o.Height.Value)
		p.Height = &height
	}
	outer := o.QuadOutside
	if o.Rooms[0] == nil {
		outer = o.QuadInside
	}
	start, along, share := face[0].Plan(), face[1].Plan().Sub(face[0].Plan()), 0.5
	if s := geometry.Shutters(e.b)[p.Opening]; s != nil && s.Side != "" {
		// whoever looks out from inside has the right hand on this side
		out := outer[0].Plan().Sub(start)
		share = 0
		if rightwards := along.Dot(plane.P2{out[1], -out[0]}) > 0; rightwards == (s.Side == "right") {
			share = 1
		}
	}
	place := start.Add(share, along)
	return e.locate(Place{Storey: o.Storey, X: &place[0], Y: &place[1], Height: p.Height})
}

// put writes a point or a node at a spot: its placement and what is known of it.
func (e *editor) put(id string, s spot, ceiling bool) (placement map[string]any, err error) {
	if s.room != "" {
		placement = map[string]any{"host": map[string]any{"room": s.room, "edge": []string{s.wall[0], s.wall[1]}}, "anchor": s.wall[0]}
		height, sigma, source := 0.0, sigmaPlanned, "plan"
		if e.there { // tapped on a plan by somebody who knows where it hangs
			sigma, source = sigmaGarden, "statement"
		}
		switch {
		case s.height != nil:
			height = *s.height
		case ceiling:
			placement["from"] = "ceiling"
		default:
			return nil, fault.New(fault.Usage, s.room, "a place in a room needs a height above the floor")
		}
		return placement, e.observe(map[string]any{"kind": "position", "target": id, "along": s.along, "height": height,
			"depth": s.depth, "sigma": sigma, "source": source})
	}
	point := e.next("p-plan-")
	if err := e.push("model/plot.yaml", "points", map[string]any{"id": point, "kind": "site"}); err != nil {
		return nil, err
	}
	if err := e.observe(map[string]any{"kind": "coordinate", "at": point, "value": []float64{plane.R1(s.at[0]), plane.R1(s.at[1])},
		"sigma": sigmaGarden, "source": "plan"}); err != nil {
		return nil, err
	}
	if s.ground != nil {
		if err := e.observe(map[string]any{"kind": "dimension", "target": point, "param": "depth", "value": *s.ground,
			"sigma": sigmaGarden, "source": "plan"}); err != nil {
			return nil, err
		}
	}
	if s.height != nil {
		if err := e.observe(map[string]any{"kind": "dimension", "target": id, "param": "height_above_ground", "value": *s.height,
			"sigma": sigmaPlanned, "source": "plan"}); err != nil {
			return nil, err
		}
	}
	return map[string]any{"host": map[string]any{"point": point}}, nil
}

// Lines and devices ------------------------------------------------------------------------------------------------------

func (e *editor) checkName(name string) error {
	if utf8.RuneCountInString(name) > maxName {
		return fault.New(fault.Limit, "name", "the name is too long")
	}
	return nil
}

// device adds a planned node to the system of the file, or to a planned system of its trade.
func (e *editor) device(file, kind, name string, place Place, prefix string) (string, error) {
	t, ok := e.b.Registry.Type(kind)
	if !ok || t.Category != "node" {
		return "", fault.New(fault.Usage, "type", "no such type of device: %s", kind)
	}
	if err := e.checkName(name); err != nil {
		return "", err
	}
	motor := kind == geometry.ShutterMotorType
	if motor {
		if err := e.driven(place.Opening); err != nil {
			return "", err
		}
	} else if place.Opening != "" {
		return "", fault.New(fault.Usage, "opening", "only a shutter motor is placed at a window; give x and y, or a room, a wall and along")
	}
	s, err := e.locate(place)
	if err != nil {
		return "", err
	}
	if file == "" {
		discipline, _, _ := strings.Cut(kind, ":")
		system := map[string]string{"elec": "elec:circuit", "net": "net:ethernet", "plumb": "plumb:cold_water", "hvac": "hvac:heating_circuit"}[discipline]
		if system == "" {
			return "", fault.New(fault.Usage, "type", "no such type of device: %s", kind)
		}
		if file, err = e.planned(system); err != nil {
			return "", err
		}
	}
	if prefix == "" {
		prefix = "n-plan-"
		if e.there {
			prefix = enteredDevice
		}
	}
	id := e.next(prefix)
	placement, err := e.put(id, s, e.b.Registry.Mount(kind) == "ceiling")
	if err != nil {
		return "", err
	}
	node := map[string]any{"id": id, "type": kind, "placement": placement, "state": "planned",
		"ports": []any{map[string]any{"id": "a", "role": "in"}}}
	if e.there {
		delete(node, "state")
	}
	if name != "" {
		node["name"] = name
	}
	if motor {
		node["props"] = map[string]any{geometry.ShutterMotorOf: place.Opening}
	}
	return id, e.push(file, "nodes", node)
}

// driven refuses a motor where there is no shutter to move, or a motor already.
func (e *editor) driven(opening string) error {
	if opening == "" {
		return fault.New(fault.Usage, "opening", "a shutter motor needs the window or door whose shutter it drives")
	}
	if geometry.Shutters(e.b)[opening] == nil {
		return fault.New(fault.Usage, opening, "no shutter is recorded at this window; say first that there is one or that one is planned")
	}
	for _, s := range e.b.Systems {
		for _, n := range s.Nodes {
			if n.Type == geometry.ShutterMotorType && n.Props[geometry.ShutterMotorOf] == opening && n.State != building.Removed {
				return fault.New(fault.Usage, opening, "there is a motor at this window already: %s", n.ID)
			}
		}
	}
	return nil
}

// moved records that a shutter has a motor, once that is built.
func (e *editor) moved(motor *building.Node) error {
	opening, _ := motor.Props[geometry.ShutterMotorOf].(string)
	if motor.Type != geometry.ShutterMotorType || geometry.Shutters(e.b)[opening] == nil {
		return nil // or the window has gone
	}
	rows, err := property.Rows(e.b, []property.Setting{{Target: opening, Key: geometry.ShutterDriveKey, Value: "motor"}}, property.Origin{Source: "statement", Date: e.day})
	for _, row := range rows {
		row.Prepend("id", canon.NewString(e.next("o-planning-")))
		e.rows = append(e.rows, row)
	}
	return err
}

// planned is the file of the planned system of a type, made when it is not there.
func (e *editor) planned(systemType string) (string, error) {
	begin, called, german := "planned-", "Planned", "Geplant"
	if e.there {
		begin, called, german = "entered-", "Entered by hand", "Von Hand eingetragen"
	}
	name := "model/systems/" + begin + strings.NewReplacer(":", "-", "_", "-").Replace(systemType) + ".yaml"
	if _, ok := e.files[name]; ok || e.roots[name] != nil {
		return name, nil
	}
	_, short, _ := strings.Cut(systemType, ":")
	root, err := canon.FromValue(map[string]any{"system": map[string]any{
		"id": "sys-" + begin + strings.ReplaceAll(short, "_", "-"), "type": systemType, "name": called,
		"names": map[string]any{"de": german}}, "nodes": []any{}, "segments": []any{}})
	if err != nil {
		return "", err
	}
	e.roots[name] = root
	return name, nil
}

// port finds the node an end is at, in the model or just made, and returns "node/port".
func (e *editor) port(end End, file, other string) (string, error) {
	if end.Node == "" {
		id, err := e.device(file, cmp.Or(end.Type, other), "", end.Place, map[bool]string{true: OpenEnd}[end.Type == ""])
		return id + "/a", err
	}
	_, node, err := e.find("nodes", end.Node)
	if err != nil || node == nil {
		return "", cmp.Or(err, error(fault.New(fault.Ref, end.Node, "there is no such device; there are: %s", building.Nearest(end.Node, e.b.IDs("node")))))
	}
	if ports := items(node, "ports"); len(ports) > 0 {
		return end.Node + "/" + text(ports[0], "id"), nil
	}
	ports, err := canon.FromValue([]any{map[string]any{"id": "a", "role": "in"}})
	if err != nil {
		return "", err
	}
	node.Set("ports", ports)
	return end.Node + "/a", nil
}

func (e *editor) line(l *Line, done *Done) error {
	trade, ok := trades[l.Type]
	if !ok {
		return fault.New(fault.Usage, "type", "no such type of line; known: %s", strings.Join(LineTypes(), ", "))
	}
	if len(l.Via) > maxPoints {
		return fault.New(fault.Limit, "via", "a line has at most %d points", maxPoints)
	}
	if l.System != "" {
		if !slices.Contains(Systems(l.Type), l.System) {
			return fault.New(fault.Usage, "system", "a line of this type belongs to one of: %s", strings.Join(Systems(l.Type), ", "))
		}
		trade.system = l.System
	}
	if err := e.checkName(l.Name); err != nil {
		return err
	}
	if err := e.checkName(l.Conduit); err != nil {
		return err
	}
	if l.From.Node != "" && l.From.Node == l.To.Node {
		return fault.New(fault.Usage, "to", "a line has two different ends")
	}
	id := l.ID
	segment := map[string]any{}
	file := ""
	// the system the file belongs to, if a line of this type can be part of it
	fits := func(name string) bool {
		kind := text(e.roots[name].Get("system"), "type")
		return kind == trade.system || l.System == "" && slices.Contains(Systems(l.Type), kind)
	}
	if id != "" {
		old := e.segment(id)
		if old == nil || old.State != building.Planned {
			return fault.New(fault.Ref, id, "there is no planned line of this id")
		}
		name, object, err := e.find("segments", id)
		if err != nil || object == nil {
			return cmp.Or(err, error(fault.New(fault.Ref, id, "there is no planned line of this id")))
		}
		segment, _ = object.Any().(map[string]any)
		if fits(name) { // drawn again, the line stays where it is
			file, trade.system = name, text(e.roots[name].Get("system"), "type")
		}
		if err := e.dropLine(old, []string{l.From.Node, l.To.Node}, map[string]bool{old.ID: true}, true, &Done{}); err != nil {
			return err
		}
	}
	// the line belongs to the system of the end that is there, so that it is part of it once it is built
	for _, end := range []End{l.From, l.To} {
		if end.Node == "" || file != "" {
			continue
		}
		name, _, err := e.find("nodes", end.Node)
		if err != nil {
			return err
		}
		if name != "" && fits(name) {
			file, trade.system = name, text(e.roots[name].Get("system"), "type")
		}
	}
	var err error
	if file == "" {
		if file, err = e.planned(trade.system); err != nil {
			return err
		}
	}
	from, err := e.port(l.From, file, trade.end)
	if err != nil {
		return at(err, "from")
	}
	route := []any{}
	for i, v := range l.Via {
		s, err := e.locate(v)
		if err != nil {
			return at(err, "point "+strconv.Itoa(i+1))
		}
		point := e.next("p-plan-")
		if s.room == "" { // a point of the plot, under which the line goes
			if s.height != nil {
				return at(fault.New(fault.Usage, "height", "outside, a line has points on or in the ground: give depth, or neither. Only a device at its end has a height there"), "point "+strconv.Itoa(i+1))
			}
			placement, err := e.put(point, s, false)
			if err != nil {
				return err
			}
			point = placement["host"].(map[string]any)["point"].(string)
		} else {
			placement, err := e.put(point, s, false)
			if err != nil {
				return err
			}
			if err := e.push(file, "points", map[string]any{"id": point, "kind": "route", "placement": placement}); err != nil {
				return err
			}
		}
		route = append(route, map[string]any{"via": point})
	}
	to, err := e.port(l.To, file, trade.end)
	if err != nil {
		return at(err, "to")
	}
	if id == "" {
		id = e.next("g-plan-")
	}
	maps.Copy(segment, map[string]any{"id": id, "type": l.Type, "from": from, "to": to, "route": route, "state": "planned"})
	if l.Name != "" {
		segment["name"] = l.Name
		delete(segment, "names")
	}
	props, _ := segment["props"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	if l.Size != nil && *l.Size > 0 && *l.Size < 1e5 {
		props["core.size"] = []float64{*l.Size}
	}
	if l.Conduit != "" {
		props["site.conduit"] = l.Conduit
	}
	for _, field := range l.Clear {
		switch field {
		case "name":
			delete(segment, "name")
			delete(segment, "names")
		case "size":
			delete(props, "core.size")
		case "conduit":
			delete(props, "site.conduit")
		default:
			return fault.New(fault.Usage, "clear", "only name, size and conduit can be emptied")
		}
	}
	if len(l.Via) > 0 {
		delete(props, WayNotDrawn)
	} else if l.From.Opening != "" || l.To.Opening != "" { // somebody named two ends, and nobody the way between them
		props[WayNotDrawn] = true
	}
	delete(segment, "props")
	if len(props) > 0 {
		segment["props"] = props
	}
	done.Created = []string{id}
	return e.push(file, "segments", segment)
}

func at(err error, place string) error {
	var list fault.List
	for _, p := range fault.All(err) {
		list = append(list, &fault.Error{Code: p.Code, Message: p.Message, Place: strings.TrimSuffix(place+": "+p.Place, ": ")})
	}
	return list
}

func (e *editor) segment(id string) *building.Segment {
	for _, s := range e.b.Systems {
		for _, g := range s.Segments {
			if g.ID == id {
				return g
			}
		}
	}
	return nil
}

func node(end string) string {
	id, _, _ := strings.Cut(end, "/")
	return id
}

// inUse tells whether something that stays needs a point: a line, a device, a thing of the plot or a measurement.
func (e *editor) inUse(point string, gone map[string]bool) bool {
	for _, s := range e.b.Systems {
		for _, g := range s.Segments {
			if !gone[g.ID] && slices.ContainsFunc(g.Route, func(v building.Via) bool { return v.Via == point }) {
				return true
			}
		}
		for _, n := range s.Nodes {
			if !gone[n.ID] && n.Placement != nil && n.Placement.Host.Point == point {
				return true
			}
		}
	}
	if p := e.b.Plot; p != nil {
		if slices.Contains(p.Boundary, point) {
			return true
		}
		for _, x := range p.Elements {
			if !gone[x.ID] && (x.At == point || x.Towards == point || slices.Contains(x.Line, point) || slices.Contains(x.Outline, point)) {
				return true
			}
		}
		for _, x := range p.Points {
			if x.ID != point && !gone[x.ID] && slices.Contains(x.On, point) {
				return true
			}
		}
	}
	return slices.ContainsFunc(e.b.Observations, func(o *observation.Observation) bool {
		return (o.From == point || o.To == point || slices.Contains(o.Points, point)) && !gone[o.Target.ID]
	})
}

func (e *editor) dropPoint(point string, gone map[string]bool) error {
	if !strings.HasPrefix(point, "p-plan-") || e.inUse(point, gone) {
		return nil
	}
	file, _, err := e.find("points", point)
	if err != nil || file == "" {
		return err
	}
	e.drop(file, "points", point)
	gone[point] = true
	return nil
}

// dropLine takes a planned line out with its points and with the neutral ends nothing else uses. A line that is drawn
// again keeps its id, and with it what was observed about it.
func (e *editor) dropLine(old *building.Segment, keep []string, dropping map[string]bool, again bool, done *Done) error {
	name, _, err := e.find("segments", old.ID)
	if err != nil {
		return err
	}
	if name == "" {
		return fault.New(fault.Ref, old.ID, "this one is not in a system or plot file; change it with edit_model")
	}
	e.drop(name, "segments", old.ID)
	done.Removed = append(done.Removed, old.ID)
	used := map[string]bool{}
	for _, s := range e.b.Systems {
		for _, g := range s.Segments {
			if !dropping[g.ID] {
				used[node(g.From)], used[node(g.To)] = true, true
			}
		}
	}
	gone := maps.Clone(dropping)
	var ends []string
	for _, end := range []string{node(old.From), node(old.To)} {
		if strings.HasPrefix(end, OpenEnd) && !used[end] && !slices.Contains(keep, end) {
			ends, gone[end] = append(ends, end), true
		}
	}
	for _, v := range old.Route {
		if err := e.dropPoint(v.Via, gone); err != nil {
			return err
		}
	}
	for _, end := range ends {
		if err := e.dropNode(end, gone); err != nil {
			return err
		}
	}
	if again {
		for id := range dropping {
			delete(gone, id)
		}
	}
	return e.forget(gone)
}

func (e *editor) dropNode(id string, gone map[string]bool) error {
	file, _, err := e.find("nodes", id)
	if err != nil {
		return err
	}
	if file == "" {
		return fault.New(fault.Ref, id, "this one is not in a system or plot file; change it with edit_model")
	}
	e.drop(file, "nodes", id)
	gone[id] = true
	if n := e.b.Node(id); n != nil && n.Placement != nil && n.Placement.Host.Point != "" {
		return e.dropPoint(n.Placement.Host.Point, gone)
	}
	return nil
}

func (e *editor) remove(ids []string, done *Done) error {
	var nodes []string
	lines := map[string]bool{}
	for _, id := range ids {
		if g := e.segment(id); g != nil {
			if g.State != building.Planned {
				return fault.New(fault.Usage, id, "only planned things can be dropped here")
			}
			lines[id] = true
		} else if n := e.b.Node(id); n != nil {
			if n.State != building.Planned && !Entered(id) {
				return fault.New(fault.Usage, id, "only planned things can be dropped here")
			}
			nodes = append(nodes, id)
		} else if x := e.b.Element(id); isField(x) && x.State == building.Planned || x != nil && x.Shade != nil {
			if err := e.dropField(id, done); err != nil {
				return err
			}
		} else if x := e.b.Element(id); x == nil || x.State != building.Planned || x.Type != geometry.TrenchType {
			return fault.New(fault.Ref, id, "there is no planned line or device of this id")
		} else if name, _, err := e.find("elements", id); err != nil {
			return err
		} else if name == "" {
			return fault.New(fault.Ref, id, "this one is not in a system or plot file; change it with edit_model")
		} else {
			e.drop(name, "elements", id)
			done.Removed = append(done.Removed, id)
			if err := e.forget(map[string]bool{id: true}); err != nil {
				return err
			}
		}
	}
	// a device takes its planned lines along; a line that is there keeps the device
	for _, s := range e.b.Systems {
		for _, g := range s.Segments {
			for _, id := range nodes {
				if node(g.From) == id || node(g.To) == id {
					if g.State != building.Planned {
						return fault.New(fault.Usage, id, "a line that is there ends at this device")
					}
					lines[g.ID] = true
				}
			}
		}
	}
	for _, s := range e.b.Systems {
		for _, g := range s.Segments {
			if lines[g.ID] {
				if err := e.dropLine(g, nodes, lines, false, done); err != nil {
					return err
				}
			}
		}
	}
	gone := map[string]bool{}
	for _, id := range nodes {
		if err := e.dropNode(id, gone); err != nil {
			return err
		}
		done.Removed = append(done.Removed, id)
	}
	if err := e.forget(gone); err != nil {
		return err
	}
	return e.sweep()
}

// sweep drops planned systems that hold nothing any more.
func (e *editor) sweep() error {
	for _, name := range []string{plannedPanels, aroundFile} {
		if root := e.roots[name]; root != nil && len(items(root, "elements")) == 0 {
			delete(e.files, name)
			delete(e.roots, name)
		}
	}
	gone := map[string]bool{}
	for _, name := range slices.Concat(e.names("model/systems/planned-", ".yaml"), e.names("model/systems/entered-", ".yaml")) {
		root, err := e.root(name)
		if err != nil {
			return err
		}
		if len(items(root, "nodes"))+len(items(root, "segments")) == 0 && path.Dir(name) == "model/systems" {
			if system := root.Get("system"); system != nil {
				gone[text(system, "id")] = true
			}
			delete(e.files, name)
			delete(e.roots, name)
		}
	}
	return e.forget(gone)
}

// build makes planned things existing, with what was measured while building them.
func (e *editor) build(ids []string, measured []Measure, done *Done) error {
	all := map[string]bool{}
	for _, id := range ids {
		all[id] = true
		if g := e.segment(id); g != nil {
			if g.State != building.Planned {
				return fault.New(fault.Usage, id, "this is not planned")
			}
			for _, end := range []string{node(g.From), node(g.To)} {
				if n := e.b.Node(end); n != nil && n.State == building.Planned {
					all[end] = true
				}
			}
		} else if n := e.b.Node(id); n != nil && n.State != building.Planned {
			return fault.New(fault.Usage, id, "this is not planned")
		}
	}
	points := map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(all)) { // in order, because new observations take their number here
		if x := e.b.Element(id); isField(x) && x.State == building.Planned {
			if err := e.buildField(id); err != nil {
				return err
			}
			done.Built = append(done.Built, id)
			continue
		}
		list := "segments"
		if e.b.Node(id) != nil {
			list, points[id] = "nodes", true
			if p := e.b.Node(id).Placement; p != nil && p.Host.Point != "" {
				points[p.Host.Point] = true
			}
		} else if g := e.segment(id); g != nil {
			for _, v := range g.Route {
				points[v.Via] = true
			}
		} else if x := e.b.Element(id); x != nil && x.Type == geometry.TrenchType && x.State == building.Planned {
			list = "elements"
		} else {
			return fault.New(fault.Ref, id, "there is no planned line or device of this id")
		}
		_, object, err := e.find(list, id)
		if err != nil {
			return err
		}
		if object == nil {
			return fault.New(fault.Ref, id, "this one is not in a system or plot file; change it with edit_model")
		}
		object.Delete("state")
		if n := e.b.Node(id); n != nil {
			if err := e.moved(n); err != nil {
				return err
			}
		}
		done.Built = append(done.Built, id)
	}
	slices.Sort(done.Built)
	for _, m := range measured {
		if !points[m.Point] {
			return fault.New(fault.Ref, m.Point, "this point is no part of what is built")
		}
		if err := e.measure(m); err != nil {
			return err
		}
	}
	return nil
}

func (e *editor) measure(m Measure) error {
	for _, v := range []*float64{m.Height, m.Depth} {
		if v != nil && (math.IsNaN(*v) || math.Abs(*v) > 1e5) {
			return fault.New(fault.Usage, m.Point, "a number is out of range")
		}
	}
	id := m.Point
	if n := e.b.Node(id); n != nil && n.Placement != nil && n.Placement.Host.Point != "" {
		id = n.Placement.Host.Point
	}
	if m.Height != nil && m.Depth == nil && id != m.Point { // a device outside that was planned above the ground
		var row map[string]any
		for _, o := range e.b.Rows() {
			if o.Kind == observation.Dimension && o.Target.ID == m.Point && o.Param == "height_above_ground" {
				row = map[string]any{"kind": "dimension", "target": m.Point, "param": o.Param, "value": *m.Height,
					"sigma": sigmaBuilt, "source": "survey", "supersedes": o.ID}
			}
		}
		if row != nil {
			return e.observe(row)
		}
	}
	switch outside := e.b.Outside(id); {
	case outside && m.Height != nil:
		return fault.New(fault.Usage, m.Point, "this point lies outside: give its depth, not a height")
	case !outside && m.Depth != nil:
		return fault.New(fault.Usage, m.Point, "this point lies in the building: give its height, not a depth")
	}
	var position, depth map[string]any
	for _, o := range e.b.Observations { // in order: the last one counts
		switch {
		case string(o.Kind) == "position" && o.Target.ID == id:
			position = map[string]any{"supersedes": o.ID, "along": o.Along, "height": o.Height, "depth": o.Depth}
		case string(o.Kind) == "dimension" && o.Target.ID == id && o.Param == "depth":
			depth = map[string]any{"supersedes": o.ID}
		}
	}
	if m.Height != nil && position == nil {
		return fault.New(fault.Usage, m.Point, "no height can be recorded for this point; change it with edit_model")
	}
	if m.Height != nil {
		position["kind"], position["target"], position["height"] = "position", id, *m.Height
		position["sigma"], position["source"] = sigmaBuilt, "survey"
		if err := e.observe(position); err != nil {
			return err
		}
	}
	if m.Depth != nil {
		if depth == nil {
			depth = map[string]any{}
		}
		depth["kind"], depth["target"], depth["param"], depth["value"] = "dimension", id, "depth", *m.Depth
		depth["sigma"], depth["source"] = sigmaBuilt, "survey"
		return e.observe(depth)
	}
	return nil
}
