package building

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
)

// The types below are the model files as docs/data-model.md describes them. They hold no coordinates. Optional
// values that a reader has to tell from an empty one are pointers.

// Config is nosquare.yaml.
type Config struct {
	Schema      int                   `json:"schema"`
	Nosquare    string                `json:"nosquare"`
	Locale      string                `json:"locale"`
	Instruments map[string]Instrument `json:"instruments"`
}

// Instrument is a measuring device with its usual uncertainty in mm.
type Instrument struct {
	Sigma float64 `json:"sigma"`
}

// Named is the display name in the language of the building and in others.
type Named struct {
	Name  *string           `json:"name"`
	Names map[string]string `json:"names,omitempty"`
}

// Info is the building itself.
type Info struct {
	ID string `json:"id"`
	Named
	Description string `json:"description"`
	Datum       Datum  `json:"datum"`
}

// Datum fixes the coordinate system: origin, direction of the x axis, level zero.
type Datum struct {
	Point   string `json:"point"`
	XAxisTo string `json:"x_axis_to"`
	Storey  string `json:"storey"`
}

// Storey is an entry of the list of storeys, from bottom to top.
type Storey struct {
	ID string `json:"id"`
	Named
	Outline      []string   `json:"-"` // from the file of the storey
	OutlineParts [][]string `json:"-"`
	Rooms        []*Room    `json:"-"`
	Walls        []*Wall    `json:"-"`
	Openings     []*Opening `json:"-"`
}

// Rings returns the outside rings: the main one and those of separate parts.
func (s *Storey) Rings() [][]string {
	var rings [][]string
	for _, ring := range append([][]string{s.Outline}, s.OutlineParts...) {
		if len(ring) > 0 {
			rings = append(rings, ring)
		}
	}
	return rings
}

// Point is a named place without coordinates.
type Point struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Label     *string    `json:"label"`
	On        []string   `json:"on"` // lies on the straight line between these two
	Placement *Placement `json:"placement"`
	Note      string     `json:"note"`
}

// Placement ties something to the edge of a room or to an element; the numbers are a position observation.
type Placement struct {
	Host   Host    `json:"host"`
	Anchor string  `json:"anchor"`
	From   string  `json:"from"`  // zero of the height
	Align  string  `json:"align"` // what the distance along the edge leads to: middle (default) or side, the near one
	Turn   float64 `json:"turn"`  // degrees counter-clockwise from above
}

// Host is the edge of a room, an element with a run, an edge of a roof or a point of the plot.
type Host struct {
	Room    string   `json:"room"`
	Edge    []string `json:"edge"` // of the room, or of a plane of the roof named by Element
	Element string   `json:"element"`
	Point   string   `json:"point"` // of the plot
}

// State of construction; empty in the files means existing.
type State string

const (
	Existing          State = "existing"
	Planned           State = "planned"
	UnderConstruction State = "under_construction"
	Removed           State = "removed"
)

// Or returns the state, or existing when none is given.
func (s State) Or() State {
	if s == "" {
		return Existing
	}
	return s
}

// Layer of a wall, roof, floor or ceiling.
type Layer struct {
	ID       string `json:"id"`
	Function string `json:"function"`
	Material string `json:"material"`
	State    State  `json:"state"` // only of floors and ceilings
	// Between is the material between the rafters or battens of a roof, or between the joists of a floor or ceiling; nil when
	// nobody knows.
	Between *string `json:"between"`
}

// Surface is the floor or ceiling of a room.
type Surface struct {
	Surface    string     `json:"surface"` // level, plane, points, none, roof
	Breaklines [][]string `json:"breaklines"`
	Openings   []string   `json:"openings"` // stairs that cut the surface
	Layers     []Layer    `json:"layers"`
	State      State      `json:"state"`
}

// Room is a closed ring of points, counter-clockwise seen from above.
type Room struct {
	ID string `json:"id"`
	Named
	Type     string         `json:"type"`
	LOD      int            `json:"lod"`
	Boundary []string       `json:"boundary"`
	Floor    Surface        `json:"floor"`
	Ceiling  Surface        `json:"ceiling"`
	Props    map[string]any `json:"props"`
	State    State          `json:"state"`
}

// WasPlanned is a property for the program alone: an object that was taken out before anybody had it.
const WasPlanned = "object.was_planned"

// PlannedLayers is a property for the program alone: the layers that somebody plans for a roof, beside those it has. It is
// no input of anything that is computed.
const PlannedLayers = "core.planned_layers"

// ShownProps are the properties without those that are for the program alone.
func ShownProps(props map[string]any) map[string]any {
	shown := props
	for _, key := range []string{WasPlanned, PlannedLayers} {
		if _, some := shown[key]; some {
			shown = maps.Clone(shown)
			delete(shown, key)
		}
	}
	return shown
}

// Face is one side of a wall: an edge of a room or of the outside ring of a storey.
type Face struct {
	Room    string   `json:"room"`
	Outline string   `json:"outline"`
	Edge    []string `json:"edge"`
}

// Wall is the solid between two faces.
type Wall struct {
	ID string `json:"id"`
	Named
	Type    string         `json:"type"`
	Faces   []Face         `json:"faces"` // two
	BuildUp *string        `json:"build_up"`
	Top     string         `json:"top"` // storey, ceiling, roof, height
	Props   map[string]any `json:"props"`
	Note    string         `json:"note"`
	State   State          `json:"state"`
}

// BuildUp is a named sequence of layers from face 0 to face 1, of a roof from inside to outside.
type BuildUp struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Layers []Layer `json:"layers"`
}

// Jambs are the edges of an opening on the two faces of its wall.
type Jambs struct {
	Inside  []string `json:"inside"`
	Outside []string `json:"outside"`
}

// Sash is a part of the width of an opening.
type Sash struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Kind  string  `json:"kind"`
	Hinge *int    `json:"hinge,omitempty"`
}

// Opening is a window, door or passage.
type Opening struct {
	ID string `json:"id"`
	Named
	Type      string         `json:"type"`
	Host      string         `json:"host"`
	Jambs     Jambs          `json:"jambs"`
	Reference string         `json:"reference"`
	Hinge     string         `json:"hinge"`
	Continues []string       `json:"continues_in"` // walls of the storeys above that the same opening cuts
	Swing     string         `json:"swing"`
	Sashes    []Sash         `json:"sashes"`
	Props     map[string]any `json:"props"`
	Note      string         `json:"note"`
	State     State          `json:"state"`
}

// Flight is one straight part of a stair.
type Flight struct {
	Line    []string `json:"line"`
	Risers  int      `json:"risers"`
	Winders int      `json:"winders"` // wedge-shaped treads instead of a landing in front of this flight
}

// RoofPlane is one slope over its own points.
type RoofPlane struct {
	ID       string   `json:"id"`
	Points   []string `json:"points"`
	Material *string  `json:"material"`
	BuildUp  *string  `json:"build_up"` // when it differs from that of the roof
}

// How the lower end of a roof or the end of a member is cut.
const (
	CutSquare = "square" // at right angles to the slope
	CutPlumb  = "plumb"  // straight up and down
	CutLevel  = "level"  // like the floor
)

// Cuts are all of them.
var Cuts = []string{CutSquare, CutPlumb, CutLevel}

// Eaves is an edge of a roof where the water runs off, between two points that follow each other around a plane.
type Eaves struct {
	Edge []string `json:"edge"`
	Cut  string   `json:"cut"`
}

// At reports whether it lies between two points, whichever comes first.
func (e Eaves) At(a, c string) bool { return between(e.Edge, a, c) }

func between(edge []string, a, c string) bool {
	return edge[0] == a && edge[1] == c || edge[0] == c && edge[1] == a
}

// Ends are the cuts at both ends of a member, in the order of its line. In a file one word stands for both. Empty means
// that nobody has said it.
type Ends [2]string

// UnmarshalJSON reads one word or a pair.
func (e *Ends) UnmarshalJSON(data []byte) error {
	if both := ""; json.Unmarshal(data, &both) == nil {
		*e = Ends{both, both}
		return nil
	}
	var pair []string
	if err := json.Unmarshal(data, &pair); err != nil {
		return err
	}
	if len(pair) != 2 {
		return errors.New("ends are one word or a pair")
	}
	*e = Ends(pair)
	return nil
}

// Panels are solar panels that fill one plane of a roof as far as they have their place.
type Panels struct {
	Roof      string     `json:"roof"`
	Plane     string     `json:"plane"`
	Size      [2]float64 `json:"size"`  // width and length of a panel, mm
	Power     *float64   `json:"power"` // W of one panel
	Yield     *float64   `json:"yield"` // kWh a year per kWp on this side, if somebody knows it for the area
	Upright   bool       `json:"upright"`
	Gap       float64    `json:"gap"`       // between two panels
	Edge      float64    `json:"edge"`      // to the edges of the roof
	Clearance float64    `json:"clearance"` // around windows, chimneys and dormers
	// Places are the lower left corners of panels that are there, in mm along the roof and up the slope from the lower left
	// corner around the plane. Panels that are planned find their places themselves and have none, until somebody moves one.
	// An empty list is a planned field that found no room beside moved ones and stays empty.
	Places [][2]float64 `json:"places"`
	// Without are places, counted in the same way, over which no panel is planned.
	Without [][2]float64 `json:"without"`
}

// What the edge of a roof is clad with.
const (
	TrimWood    = "wood"
	TrimMetal   = "metal"
	TrimPlaster = "plaster"
	TrimNone    = "none" // nothing, so that one sees how the roof is built
)

// How the underside of a roof runs in front of the wall.
const (
	BelowSlope = "slope" // along the rafters
	BelowLevel = "level" // straight back to the wall, as a box
	BelowOpen  = "open"  // the rafters can be seen
)

// Trim is what one sees at the edge of a roof. What is empty nobody has said.
type Trim struct {
	Front    string `json:"front,omitempty"`    // the board or sheet in front of it, see TrimWood
	Below    string `json:"below,omitempty"`    // see BelowSlope
	Material string `json:"material,omitempty"` // of the underside when it differs from the front; not TrimNone
	Color    string `json:"color,omitempty"`    // see Colors
}

// Over is a trim whose gaps are filled from that of the whole roof.
func (t Trim) Over(roof *Trim) Trim {
	if roof == nil {
		return t
	}
	return Trim{cmp.Or(t.Front, roof.Front), cmp.Or(t.Below, roof.Below), cmp.Or(t.Material, roof.Material), cmp.Or(t.Color, roof.Color)}
}

// EdgeTrim is the trim of one edge of a roof, between two points that follow each other around a plane.
type EdgeTrim struct {
	Edge []string `json:"edge"`
	Trim
}

// At reports whether it belongs to the edge between two points, whichever comes first.
func (t EdgeTrim) At(a, c string) bool { return between(t.Edge, a, c) }

// Colors are the names of the colours of a roof. Any other colour is written as "#rrggbb".
var Colors = []string{"red", "brown", "anthracite", "grey", "green", "white"}

// Shade is something next door as far as its shadow needs it: a building with an outline, or a tree. It does not belong to
// the building and is counted nowhere. Lengths in mm, heights from the ground at the house.
type Shade struct {
	Outline [][2]float64 `json:"outline"`
	Height  float64      `json:"height"` // to the ridge, or to the top of a tree
	Eaves   *float64     `json:"eaves"`  // of a pitched roof over four corners
	Ridge   string       `json:"ridge"`  // the side of the outline it runs along: first or second
	At      *[2]float64  `json:"at"`     // of a tree
	Crown   float64      `json:"crown"`  // its width
}

// Grade is the wanted fall of a paved area on the plot.
type Grade struct {
	From   string   `json:"from"`   // the point at its upper end
	To     string   `json:"to"`     // the point it falls towards
	Fall   float64  `json:"fall"`   // percent
	Height *float64 `json:"height"` // of the surface at From above the finished floor of the datum; nil: that of the ground there
	Since  string   `json:"since"`  // day from which on it is there; what was measured before counts from the ground before
}

// Element is a stair, roof, beam, chimney or anything else that is neither room, wall nor opening.
type Element struct {
	ID string `json:"id"`
	Named
	Type      string      `json:"type"`
	Placement *Placement  `json:"placement"`
	Passes    []string    `json:"passes"`
	Room      string      `json:"room"`
	Run       []string    `json:"run"`
	From      string      `json:"from"`
	To        string      `json:"to"`
	Flights   []Flight    `json:"flights"`
	Planes    []RoofPlane `json:"planes"`
	BuildUp   *string     `json:"build_up"`  // roof: its layers
	Corners   string      `json:"corners"`   // roof: the side on which the points of its planes lie, outside (default) or inside
	EavesCut  string      `json:"eaves_cut"` // roof: how its eaves are cut, see CutSquare; empty when nobody has said it
	Eaves     []Eaves     `json:"eaves"`     // roof: those that are cut in another way than the rest

	CoveringColor string     `json:"covering_color"` // roof: when it is not that of the material, see Colors
	Trim          *Trim      `json:"trim"`           // roof: of all its edges
	Trims         []EdgeTrim `json:"trims"`          // roof: of those that differ

	Reference    string `json:"reference"`    // stair: finished or raw floors
	Construction string `json:"construction"` // stair: solid or open

	Line        []string `json:"line"` // structural member: ends of its axis with heights
	Closed      bool     `json:"closed"`
	Foot        []string `json:"foot"`    // plot: the lower edge of a wall between two levels or of a bank; line is the upper one
	Level       string   `json:"level"`   // which height of the cross-section the line gives
	Section     string   `json:"section"` // shape of the cross-section
	Ends        Ends     `json:"ends"`
	Towards     string   `json:"towards"` // array: repeated up to this point
	Last        bool     `json:"last"`
	Omit        []int    `json:"omit"`
	Over        string   `json:"over"` // lintel: the opening it spans
	LoadBearing *bool    `json:"load_bearing"`
	Fixed       *bool    `json:"fixed"` // free object: part of the house, or something to carry away; nil: as its type says

	Slabs   []string `json:"slabs"` // slab opening: storeys whose floor slab it cuts
	Outline []string `json:"outline"`
	Around  string   `json:"around"` // slab opening: element or stair it leaves room for

	At string `json:"at"` // plot: the point it stands on

	Object string            `json:"object"` // free object: name of its template
	Colors map[string]string `json:"colors"`
	Mirror bool              `json:"mirror"`

	Grade *Grade `json:"grade"`

	Panels *Panels `json:"panels"`
	Shade  *Shade  `json:"shade"`

	Props map[string]any `json:"props"`
	Note  string         `json:"note"`
	State State          `json:"state"`
}

// Axis is a named line of the grid.
type Axis struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Points []string `json:"points"`
}

// System is one connected network with a medium.
type System struct {
	ID string `json:"id"`
	Named
	Type     string     `json:"type"`
	Medium   *string    `json:"medium"`
	Source   *string    `json:"source"`
	FedBy    *string    `json:"fed_by"`
	Nodes    []*Node    `json:"-"`
	Segments []*Segment `json:"-"`
	Controls []Control  `json:"-"`
}

// Port is a typed connection of a node.
type Port struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

// Gang groups the inserts of a multi-gang frame.
type Gang struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
}

// HeatedSurface is the area of surface heating.
type HeatedSurface struct {
	Host  string  `json:"host"`
	On    string  `json:"on"` // floor or ceiling
	Inset float64 `json:"inset"`
}

// Node is a device or fitting.
type Node struct {
	ID string `json:"id"`
	Named
	Type      string         `json:"type"`
	Placement *Placement     `json:"placement"`
	Mount     string         `json:"mount"`
	Surface   *HeatedSurface `json:"surface"`
	Ports     []Port         `json:"ports"`
	Hidden    bool           `json:"hidden"`
	Gang      *Gang          `json:"gang"`
	Props     map[string]any `json:"props"`
	Note      string         `json:"note"`
	State     State          `json:"state"`
}

// Via is a point on the way of a segment.
type Via struct {
	Via string `json:"via"`
}

// Segment is a run from port to port, each written as <node>/<port>.
type Segment struct {
	ID string `json:"id"`
	Named
	Type  string         `json:"type"`
	From  string         `json:"from"`
	To    string         `json:"to"`
	Route []Via          `json:"route"`
	Props map[string]any `json:"props"`
	Note  string         `json:"note"`
	State State          `json:"state"`
}

// Control is a logical relation between nodes, e.g. a push button that acts on a luminaire.
type Control struct {
	ID       string  `json:"id"`
	From     string  `json:"from"`
	To       string  `json:"to"`
	Function string  `json:"function"`
	Channel  *string `json:"channel"`
}

// Binding joins an object to an entity of a home automation system.
type Binding struct {
	Target string `json:"target"`
	Entity string `json:"entity"`
	Role   string `json:"role"`
}

// Finding is an entry of findings.yaml.
type Finding struct {
	ID           string        `json:"id"`
	Rule         string        `json:"rule"`
	Objects      []string      `json:"objects"`
	Status       string        `json:"status"`
	Derived      *DerivedValue `json:"derived"`
	Confirmation *Confirmation `json:"confirmation"`
}

// DerivedValue is the value a finding had when it was confirmed.
type DerivedValue struct {
	Value float64 `json:"value"`
	Sigma float64 `json:"sigma"`
	Unit  string  `json:"unit"`
}

// Confirmation says that a deviation is real; it holds while the value stays within the band.
type Confirmation struct {
	Statement   string  `json:"statement"`
	By          string  `json:"by"`
	At          string  `json:"at"`
	ValidWithin float64 `json:"valid_within"`
}
