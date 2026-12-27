package geometry

import (
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
)

// The types below are geometry.json, format 1.11. schema/geometry.schema.json describes every field.

// Point2 is a place in the plan, Point3 one with a height; both in mm.
type (
	Point2 = plane.P2
	Point3 = plane.P3
)

// Provenance is the class of source that carries most of the weight of a value.
type Provenance = observation.Provenance

// Quantity is a value with its uncertainty.
type Quantity struct {
	Value      *float64   `json:"value"`
	Sigma      *float64   `json:"sigma"`
	Provenance Provenance `json:"provenance"`
	Determined bool       `json:"determined"`
}

// Geometry is the content of geometry.json.
type Geometry struct {
	Format       string         `json:"format"`
	Version      string         `json:"version"`
	Generator    Generator      `json:"generator"`
	InputHash    string         `json:"input_hash"`
	Locale       string         `json:"locale"`
	Units        Units          `json:"units"`
	Building     Building       `json:"building"`
	Grid         []Axis         `json:"grid"`
	Storeys      []*Storey      `json:"storeys"`
	Points       []*Point       `json:"points"`
	Rooms        []*Room        `json:"rooms"`
	Walls        []*Wall        `json:"walls"`
	Openings     []*Opening     `json:"openings"`
	Slabs        []*Slab        `json:"slabs"`
	Roofs        []*Roof        `json:"roofs"`
	Stairs       []*Stair       `json:"stairs"`
	Elements     []*Element     `json:"elements"`
	SlabOpenings []*SlabOpening `json:"slab_openings,omitempty"`
	Systems      []*System      `json:"systems"`
	Site         *Site          `json:"site,omitempty"`
	Solar        []*SolarField  `json:"solar,omitempty"`
	Around       []*Around      `json:"around,omitempty"` // next door, only for its shadow
	// Found are cables and pipes that somebody came across. They are not derived from measurements: whoever shows or
	// draws a building attaches them, and derived/geometry.json never holds them.
	Found []*Found `json:"found,omitempty"`
	// FoundUnplaced are the places in rooms at which such a line was seen and that nobody can draw yet.
	FoundUnplaced []FoundUnplaced `json:"found_unplaced,omitempty"`
	// FoundBehind are the rooms on the other side of the walls these lines may be in: people drill there as well.
	FoundBehind []FoundBehind `json:"found_behind,omitempty"`
	// FoundOver are rooms of other storeys that a line seen high up or below the floor may reach. Nobody can tell,
	// because the height of one of the two storeys is not known.
	FoundOver []FoundBehind `json:"found_over,omitempty"`

	// Broken is what could not be computed and is missing here or simpler than it is; the rest is as it should be.
	Broken []*Broken `json:"broken,omitempty"`

	Types     map[string]registry.Description         `json:"types"`
	Materials map[string]registry.MaterialDescription `json:"materials"`

	Objects         map[string]*ObjectShape                 `json:"objects,omitempty"`
	Properties      map[string]registry.PropertyDescription `json:"properties,omitempty"`
	PropertySources map[string]map[string]string            `json:"property_sources,omitempty"` // object, key
}

// Generator names what has computed the file.
type Generator struct {
	Tool    string `json:"tool"`
	Version string `json:"version"`
	Solver  string `json:"solver"`
}

// Units are always the same; they are in the file for readers that do not know the format.
type Units struct {
	Length string `json:"length"`
	Angle  string `json:"angle"`
	Area   string `json:"area"`
	Volume string `json:"volume"`
}

// Building is the building as a whole.
type Building struct {
	ID string `json:"id"`
	building.Named
	North *float64 `json:"north_deg"`
	// NorthProvenance says how much north can be trusted; empty without one.
	NorthProvenance Provenance `json:"north_provenance,omitempty"`
	// Latitude is in degrees, for the way of the sun.
	Latitude *Quantity      `json:"latitude,omitempty"`
	Ground   *Quantity      `json:"ground"`
	Datum    building.Datum `json:"datum"`
	Box      [2]Point3      `json:"bbox"`
}

// Axis is a named line of the grid.
type Axis struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Line [2]Point2 `json:"line"`
}

// Storey is one level with its totals.
type Storey struct {
	ID string `json:"id"`
	building.Named
	Order         int          `json:"order"`
	Elevation     Quantity     `json:"elevation"`
	Height        *Quantity    `json:"height"`
	Outline       plane.Ring   `json:"outline" canon:"nullable"`
	OutlineParts  []plane.Ring `json:"outline_parts,omitempty"`
	GrossArea     *Quantity    `json:"gross_area"`
	NetArea       float64      `json:"net_area"`
	Rooms         []string     `json:"rooms"`
	FloorBuildUp  *Quantity    `json:"floor_build_up,omitempty"`
	RawElevation  *Quantity    `json:"raw_elevation,omitempty"`
	SlabThickness *Quantity    `json:"slab_thickness,omitempty"`
}

// Point is a named point with everything that is known about its position.
type Point struct {
	ID           string     `json:"id"`
	Label        *string    `json:"label"`
	Kind         string     `json:"kind"`
	Storey       *string    `json:"storey"`
	Room         *string    `json:"room"`
	X            *float64   `json:"x"`
	Y            *float64   `json:"y"`
	Z            *float64   `json:"z"`
	ZFloor       *float64   `json:"z_floor"`
	ZCeiling     *float64   `json:"z_ceiling"`
	SigmaXY      *float64   `json:"sigma_xy"`
	SigmaFloor   *float64   `json:"sigma_floor"`
	SigmaCeiling *float64   `json:"sigma_ceiling"`
	Provenance   Provenance `json:"provenance"`
	Determined   bool       `json:"determined"`

	// Ground is the height of the terrain here as it was measured, nil when nobody has; not in the file.
	Ground *Quantity `json:"-"`
}

// Solid has vertical edges between a lower and an upper ring with the same number of points.
type Solid struct {
	Role   string   `json:"role"`
	Bottom []Point3 `json:"bottom"`
	Top    []Point3 `json:"top"`
}

// SurfaceLayer is a layer of a floor or ceiling, from the finished surface on.
type SurfaceLayer struct {
	ID        string         `json:"id"`
	Function  string         `json:"function"`
	Material  string         `json:"material"`
	State     building.State `json:"state"`
	Thickness Quantity       `json:"thickness"`
	Drop      *Quantity      `json:"drop"`
	// Between is what lies between joists; nil when nobody knows. Width and Spacing are theirs, nil when unknown.
	Between *string   `json:"between,omitempty"`
	Width   *Quantity `json:"width,omitempty"`
	Spacing *Quantity `json:"spacing,omitempty"`
}

// Slope is direction and steepness of a surface that is not level.
type Slope struct {
	PerMetre  float64 `json:"mm_per_m"`
	Direction float64 `json:"direction_deg"`
}

// Void is the empty space behind a ceiling.
type Void struct {
	Start  float64  `json:"start"`
	Height Quantity `json:"height"`
}

// Surface is a floor or ceiling as planar facets.
type Surface struct {
	Kind        string         `json:"kind"`
	Facets      [][]Point3     `json:"facets"`
	Slope       *Slope         `json:"slope"`
	Layers      []SurfaceLayer `json:"layers"`
	Sigma       *float64       `json:"sigma"`
	Assumptions []string       `json:"assumptions"`
	State       building.State `json:"state"`
	Provenance  Provenance     `json:"provenance"`
	Determined  bool           `json:"determined"`
	Void        *Void          `json:"void,omitempty"`
	BuildUp     *Quantity      `json:"build_up,omitempty"`
}

// ClearHeight is the range of the height of a room.
type ClearHeight struct {
	Min        float64    `json:"min"`
	Max        float64    `json:"max"`
	Sigma      *float64   `json:"sigma"`
	Provenance Provenance `json:"provenance"`
	Determined bool       `json:"determined"`
}

// RawRoom is a room without plaster and floor.
type RawRoom struct {
	Polygon     plane.Ring `json:"polygon"`
	Area        float64    `json:"area"`
	ClearHeight *float64   `json:"clear_height"`
}

// Room is a room between finished surfaces.
type Room struct {
	ID string `json:"id"`
	building.Named
	Type        string         `json:"type"`
	Storey      string         `json:"storey"`
	LOD         int            `json:"lod"`
	Points      []string       `json:"points"`
	Polygon     plane.Ring     `json:"polygon"`
	PolygonTop  plane.Ring     `json:"polygon_top" canon:"nullable"`
	Floor       *Surface       `json:"floor"`
	Ceiling     *Surface       `json:"ceiling"`
	Area        Quantity       `json:"area"`
	Perimeter   float64        `json:"perimeter"`
	ClearHeight ClearHeight    `json:"clear_height"`
	Volume      float64        `json:"volume"`
	Raw         *RawRoom       `json:"raw,omitempty"`
	Props       map[string]any `json:"props"`
	State       building.State `json:"state"`
	Provenance  Provenance     `json:"provenance"`
	Determined  bool           `json:"determined"`
	Measured    *Measured      `json:"measured,omitempty"` // only of a room that is not determined
}

// Measured is what was measured on site of a room that is not determined, and what it takes to determine it.
type Measured struct {
	Sides   [][2]string `json:"sides"`   // corner to corner
	Height  bool        `json:"height"`  // the clear height
	Missing []string    `json:"missing"` // of sides, diagonal, openings, height
}

// WallFace is one side of a wall.
type WallFace struct {
	Room        *string  `json:"room"`
	Points      []string `json:"points"`
	Line        []Point2 `json:"line"`
	Lean        Quantity `json:"lean"` // mm per m, positive away from the room
	Assumptions []string `json:"assumptions"`
}

// WallThickness is the range of the distance between the faces.
type WallThickness struct {
	Min        float64    `json:"min"`
	Max        float64    `json:"max"`
	Mean       float64    `json:"mean"`
	Sigma      float64    `json:"sigma"`
	Provenance Provenance `json:"provenance"`
	Determined bool       `json:"determined"`
}

// WallLayer is a layer of a wall, from face 0 to face 1, or of a roof, from inside to outside.
type WallLayer struct {
	ID        string   `json:"id"`
	Function  string   `json:"function"`
	Material  string   `json:"material"`
	Thickness Quantity `json:"thickness"`
	Remainder bool     `json:"remainder"` // what the others leave of the wall or roof

	// The rest is only there for roofs. Source is that of the thickness as it was recorded, empty without one.
	Source string `json:"source,omitempty"`
	// Between is the material between rafters or battens; nil when nobody knows. Width and Spacing are theirs.
	Between *string   `json:"between,omitempty"`
	Width   *Quantity `json:"width,omitempty"`
	Spacing *Quantity `json:"spacing,omitempty"`
}

// Wall is a wall with its openings cut out.
type Wall struct {
	ID string `json:"id"`
	building.Named
	Type        string         `json:"type"`
	Storey      string         `json:"storey"`
	External    bool           `json:"external"`
	Faces       []WallFace     `json:"faces"`
	Footprint   []plane.Ring   `json:"footprint"`
	Solids      []Solid        `json:"solids"`
	Thickness   WallThickness  `json:"thickness"`
	BuildUp     *string        `json:"build_up"`
	Layers      []WallLayer    `json:"layers"`
	Openings    []string       `json:"openings"`
	LoadBearing *bool          `json:"load_bearing,omitempty"`
	Props       map[string]any `json:"props"`
	State       building.State `json:"state"`
	Provenance  Provenance     `json:"provenance"`
	Determined  bool           `json:"determined"`
}

// Opening is a window, door or passage. The quads run lower left, lower right, upper right, upper left.
type Opening struct {
	ID string `json:"id"`
	building.Named
	Type        string          `json:"type"`
	Storey      string          `json:"storey"`
	Wall        string          `json:"wall"`
	Rooms       [2]*string      `json:"rooms"`
	Reference   string          `json:"reference"`
	QuadInside  [4]Point3       `json:"quad_inside"`
	QuadOutside [4]Point3       `json:"quad_outside"`
	Width       Quantity        `json:"width"`
	Height      Quantity        `json:"height"`
	SillHeight  Quantity        `json:"sill_height"`
	ClearWidth  *Quantity       `json:"clear_width"`
	ClearHeight *Quantity       `json:"clear_height"`
	Hinge       *int            `json:"hinge"`
	Swing       *int            `json:"swing"`
	Sashes      []building.Sash `json:"sashes,omitempty"`
	Walls       []string        `json:"walls,omitempty"` // when it goes through several storeys
	Storeys     []string        `json:"storeys,omitempty"`
	Shutter     *Shutter        `json:"shutter,omitempty"`
	Glass       *DoorGlass      `json:"glass,omitempty"` // of a door
	Props       map[string]any  `json:"props"`
	State       building.State  `json:"state"`
	Provenance  Provenance      `json:"provenance"`
	Determined  bool            `json:"determined"`
}

// Slab is the construction below the floor of a room.
type Slab struct {
	ID         string         `json:"id"`
	Storey     string         `json:"storey"`
	Room       string         `json:"room"`
	Solids     []Solid        `json:"solids"`
	State      building.State `json:"state"`
	Provenance Provenance     `json:"provenance"`
	Determined bool           `json:"determined"`
}

// RoofPlane is one slope.
type RoofPlane struct {
	ID        string   `json:"id"`
	Ring      []Point3 `json:"ring"`
	Underside []Point3 `json:"underside"`
	Thickness Quantity `json:"thickness"`
	// BuildUp and Layers are absent when no layers are recorded. Total is the thickness as it was given for the whole; only
	// beside layers. Thickness is their sum when all are known, unless the total is better known.
	BuildUp *string     `json:"build_up,omitempty"`
	Layers  []WallLayer `json:"layers,omitempty"`
	Total   *Quantity   `json:"total,omitempty"`
	// TotalSource is that of Total, as Source of a layer.
	TotalSource string   `json:"total_source,omitempty"`
	Pitch       float64  `json:"pitch_deg"`
	Azimuth     *float64 `json:"azimuth_deg"`
	Area        float64  `json:"area"`
	Material    *string  `json:"material"`
	// Holes are the roof windows in it, on the upper side.
	Holes [][]Point3 `json:"holes,omitempty"`

	// Eaves are its edges where the water runs off, since 1.10. The underside ends where they are cut.
	Eaves []Eaves `json:"eaves,omitempty"`
	// Trims are its edges that are clad in another way than Roof.Trim says, or with a box below, since 1.11.
	Trims []SideTrim `json:"trims,omitempty"`

	points []roofPoint // as recorded, in the order of Ring, for ChangeRoof
	below  []Point3    // the underside before its eaves were cut
}

// Roof is a set of slopes; cheeks close upright gaps between them.
type Roof struct {
	ID string `json:"id"`
	building.Named
	Type string `json:"type"`
	// Corners is RoofInside when the heights were given there, and empty when they were given on the covering.
	Corners string `json:"corners,omitempty"`
	// FallUnknown says of a flat roof that nobody knows its fall: it is level here, and is hardly so in truth.
	FallUnknown bool        `json:"fall_unknown,omitempty"`
	Planes      []RoofPlane `json:"planes"`
	Cheeks      []Solid     `json:"cheeks,omitempty"`
	// CheeksPlanned are the cheeks of the house with the plan, when a planned wall closes a gap or a planned roof makes one; nil when they are the same.
	CheeksPlanned *[]Solid `json:"cheeks_planned,omitempty"`
	// CoveringColor and Trim are what somebody has said about its look, since 1.11.
	CoveringColor string         `json:"covering_color,omitempty"`
	Trim          *building.Trim `json:"trim,omitempty"`
	Props         map[string]any `json:"props"`
	State         building.State `json:"state"`
	Provenance    Provenance     `json:"provenance"`
	Determined    bool           `json:"determined"`

	sigmas map[string]float64 // of the heights recorded for its points, for ChangeRoof
}

// Stair is a stair with all its flights.
type Stair struct {
	ID string `json:"id"`
	building.Named
	Type        string         `json:"type"`
	From        string         `json:"from"`
	To          string         `json:"to"`
	Risers      int            `json:"risers"`
	Rise        Quantity       `json:"rise"`
	Going       Quantity       `json:"going"`
	Width       Quantity       `json:"width"`
	WalkingLine []Point3       `json:"walking_line"`
	Footprint   plane.Ring     `json:"footprint"`
	Solids      []Solid        `json:"solids"`
	Reference   string         `json:"reference,omitempty"`
	Props       map[string]any `json:"props"`
	State       building.State `json:"state"`
	Provenance  Provenance     `json:"provenance"`
	Determined  bool           `json:"determined"`
}

// Element is a beam, column, chimney, fixture or structural member.
type Element struct {
	ID string `json:"id"`
	building.Named
	Type           string     `json:"type"`
	Storey         string     `json:"storey"`
	Storeys        []string   `json:"storeys"`
	Room           *string    `json:"room"`
	Position       Point3     `json:"position"`
	Direction      Point2     `json:"direction"`
	Size           [3]float64 `json:"size"`
	SizeProvenance Provenance `json:"size_provenance"` // of what was entered; see docs/geometry-format.md
	Axis           *[2]Point3 `json:"axis"`
	Spacing        *float64   `json:"spacing"`
	Solids         []Solid    `json:"solids"`
	Sigma          *float64   `json:"sigma"`
	LoadBearing    *bool      `json:"load_bearing,omitempty"`
	Section        string     `json:"section,omitempty"`
	Count          int        `json:"count,omitempty"`
	Pitch          *float64   `json:"pitch_deg,omitempty"`
	Opening        string     `json:"opening,omitempty"`
	Object         string     `json:"object,omitempty"` // key in objects; solids is empty then
	On             *OnRoof    `json:"on,omitempty"`     // a roof window: the plane it lies in
	Shutter        *Shutter   `json:"shutter,omitempty"`
	// Assumed are the measures of its template that nobody entered: they are drawn with the usual value.
	Assumed    []string       `json:"assumed,omitempty"`
	Fixed      *bool          `json:"fixed,omitempty"` // when somebody said it; nil: its type decides, see BuiltIn
	Steps      *Steps         `json:"steps,omitempty"`
	Props      map[string]any `json:"props"`
	State      building.State `json:"state"`
	Provenance Provenance     `json:"provenance"`
	Determined bool           `json:"determined"`
}

// ObjectShape is what free objects of the same kind and size look like. Its origin is the position of the element, x
// runs along its direction and y to the left of it.
type ObjectShape struct {
	Parts []ObjectPart `json:"parts"`
}

// ObjectPart are the solids of one colour.
type ObjectPart struct {
	Color  string  `json:"color"`
	Solids []Solid `json:"solids"`
}

// SlabOpening is a hole in slabs that belongs to no stair.
type SlabOpening struct {
	ID string `json:"id"`
	building.Named
	Type       string         `json:"type"`
	Storeys    []string       `json:"storeys"`
	Around     string         `json:"around,omitempty"`
	Outline    plane.Ring     `json:"outline"`
	Props      map[string]any `json:"props"`
	State      building.State `json:"state"`
	Provenance Provenance     `json:"provenance"`
	Determined bool           `json:"determined"`
}

// System is one network.
type System struct {
	ID string `json:"id"`
	building.Named
	Type         string             `json:"type"`
	Medium       *string            `json:"medium"`
	Source       *string            `json:"source"`
	FedBy        *string            `json:"fed_by"`
	Nodes        []*Node            `json:"nodes"`
	ForeignNodes []string           `json:"foreign_nodes"`
	Segments     []*Segment         `json:"segments"`
	Controls     []building.Control `json:"controls"`
	Length       float64            `json:"length"`
}

// Gang is the place of a node in a multi-gang frame.
type Gang struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
	Count int    `json:"count"`
}

// Port is a connection of a node.
type Port struct {
	ID       string `json:"id"`
	Role     string `json:"role"`
	Position Point3 `json:"position"`
}

// HeatedSurface is the area of surface heating with a schematic run of the pipe.
type HeatedSurface struct {
	On      string   `json:"on"`
	Polygon []Point3 `json:"polygon"`
	Pattern []Point3 `json:"pattern" canon:"nullable"`
	Area    float64  `json:"area"`
}

// Node is a device or fitting.
type Node struct {
	ID string `json:"id"`
	building.Named
	Type           string         `json:"type"`
	Storey         string         `json:"storey"`
	Room           string         `json:"room"`
	Element        *string        `json:"element"`
	Position       Point3         `json:"position"`
	Direction      Point2         `json:"direction"`
	Mount          string         `json:"mount"`
	Size           [3]float64     `json:"size"`
	MountingHeight float64        `json:"mounting_height"`
	Hidden         bool           `json:"hidden"`
	Gang           *Gang          `json:"gang"`
	Ports          []Port         `json:"ports"`
	Surface        *HeatedSurface `json:"surface"`
	Ground         *Ground        `json:"ground,omitempty"`   // outside: what is above and below
	Cover          *Quantity      `json:"cover,omitempty"`    // of a shaft: height of its cover
	Coverage       plane.Ring     `json:"coverage,omitempty"` // what a sprinkler waters
	Sigma          float64        `json:"sigma"`
	Props          map[string]any `json:"props"`
	State          building.State `json:"state"`
	Provenance     Provenance     `json:"provenance"`
	Determined     bool           `json:"determined"`
}

// Segment is a run of pipe, cable or duct between two ports.
type Segment struct {
	ID string `json:"id"`
	building.Named
	Type          string         `json:"type"`
	From          string         `json:"from"`
	To            string         `json:"to"`
	Points        []*string      `json:"points"` // null for the ends
	Polyline      []Point3       `json:"polyline"`
	Ground        []*Ground      `json:"ground,omitempty"` // parallel to Polyline, nil inside the house and at a port
	Storeys       []string       `json:"storeys"`
	Length        float64        `json:"length"`
	LengthOutside float64        `json:"length_outside,omitempty"` // from the wall on
	Catchment     *Catchment     `json:"catchment,omitempty"`      // of a gutter
	Fall          *Fall          `json:"fall,omitempty"`           // of a gutter
	Size          any            `json:"size"`
	Sigma         float64        `json:"sigma"`
	Props         map[string]any `json:"props"`
	State         building.State `json:"state"`
	Provenance    Provenance     `json:"provenance"`
	Determined    bool           `json:"determined"`
}

// Report is report.json: how well the measurements fit.
type Report struct {
	InputHash             string     `json:"input_hash"`
	Conflicts             []Conflict `json:"conflicts"`
	Suspects              []Residual `json:"suspects"`
	Quality               Quality    `json:"quality"`
	Scatter               float64    `json:"scatter"`      // of the measurements, as a multiple of the assumed one
	Straightness          *float64   `json:"straightness"` // how far points leave the straight wall
	FoldedRooms           []string   `json:"folded_rooms"`
	Defaults              []string   `json:"defaults"` // gaps that a usual value fills
	OverriddenAssumptions []string   `json:"overridden_assumptions"`
	Skipped               []Skipped  `json:"skipped"`
	UndeterminedPoints    []string   `json:"undetermined_points"`
	Redundancy            Redundancy `json:"redundancy"`
	LargestResiduals      []Residual `json:"largest_residuals"`
}

// Residual is what is left of a measurement after the adjustment.
type Residual struct {
	ID           string   `json:"id"`
	Residual     float64  `json:"residual"`
	Sigma        float64  `json:"sigma"`
	Standardized *float64 `json:"standardized"`
}

// Skipped is an observation or object that could not be used, with the rule of the finding it leads to.
type Skipped struct {
	ID      string   `json:"id"`
	Rule    string   `json:"rule"`
	Objects []string `json:"objects"`
}

// Redundancy says how many measurements the others can check.
type Redundancy struct {
	Measurements int `json:"measurements"`
	Checkable    int `json:"checkable"`
}

// Found is a cable or pipe of which only a part is known.
type Found struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Kind   string `json:"kind"`
	Look   string `json:"look,omitempty"`
	Color  string `json:"color,omitempty"`
	Size   string `json:"size,omitempty"`
	// Live is what somebody says, never a proof: live, dead or unknown.
	Live    string `json:"live"`
	By      string `json:"by,omitempty"`
	Date    string `json:"date,omitempty"`
	Guess   string `json:"guess,omitempty"`
	Note    string `json:"note,omitempty"`
	Circuit string `json:"circuit,omitempty"` // its name
	// OpenStart and OpenEnd say that the line goes on there and nobody knows where.
	OpenStart bool          `json:"open_start"`
	OpenEnd   bool          `json:"open_end"`
	Points    []*FoundPoint `json:"points"`
}

// FoundUnplaced is a found line in a room whose wall, or the distance along it, is not known.
type FoundUnplaced struct {
	ID       string `json:"id"`
	Number   int    `json:"number"`
	Storey   string `json:"storey"`
	Room     string `json:"room"`
	RoomName string `json:"room_name"`
}

// FoundBehind says that a line may lie in a wall of another room than the one it was found in.
type FoundBehind struct {
	Room     string `json:"room"`
	Number   int    `json:"number"`
	RoomName string `json:"room_name"` // of the room it was found in
}

// FoundPoint is a place where a found line was seen, or the node where it is known to end.
type FoundPoint struct {
	P Point3 `json:"p"`
	// Where the height is not known the line runs somewhere on the vertical from Floor to Top.
	HeightKnown bool    `json:"height_known"`
	Floor       float64 `json:"floor"`
	Top         float64 `json:"top"`
	Storey      string  `json:"storey,omitempty"`
	Room        string  `json:"room,omitempty"`
	// Joined: this place and the next were seen on the same wall. Every other stretch is a guess and drawn broken.
	Joined bool `json:"joined,omitempty"`
}
