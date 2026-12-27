package survey

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
)

// A simple roof typed in by hand: a gable or a hipped roof with its ridge in the middle, a shed roof or a flat roof, over a
// house with four sides. What somebody has given is kept as dimensions of the roof, each with its source, and the corners are computed
// from it and from the walls. A roof that did not come from here, or that somebody has changed since, is only shown.

const (
	ToolRoofPage = "roof_page"  // what the form needs, and the roof that is there
	ToolRoofForm = "roof_write" // makes the roof or changes it

	roofType      = "core:roof"
	roofFile      = "model/elements/roof.yaml"
	roofChoice    = "core.simple_roof" // property of a roof made here: what was chosen in the form
	roofWriter    = "form"             // instrument of its corners
	roofThickness = 200.0              // what the geometry takes while nobody knows it
	lowestPitch   = 3.0
	steepestPitch = 75.0
	steepestFall  = 10.0 // percent, of a flat roof
	leastFall     = 0.01 // one that is less cannot be told from a level roof, as corners have tenths of a millimetre
)

// Shapes and ways to measure a height.
const (
	RoofGable   = "gable"
	RoofHip     = "hip" // its ridge runs along the longer sides, and its eaves are at the same height all around
	RoofShed    = "shed"
	RoofFlat    = "flat"
	RoofInside  = "inside"  // from the floor to the slope that one sees in the room, at the inner side of the wall
	RoofOutside = "outside" // to the top of the covering, at the outer side of the wall
)

// The values of the form.
const (
	RoofEaves     = "eaves" // of a flat roof: its height, at the low side when it falls
	RoofRidge     = "ridge" // of a shed roof: at the high wall
	RoofPitch     = "pitch"
	RoofHipPitch  = "hip_pitch" // of the short sides of a hipped roof, which here can only be that of the long ones
	RoofFall      = "fall"      // of a flat roof, in percent
	RoofOverhang  = "overhang"
	RoofSides     = "sides" // overhang everywhere but at the eaves; flat and hipped roofs have only the other one
	RoofThickness = "thickness"
)

// RoofValues are all of them in the order of the form.
var RoofValues = []string{RoofEaves, RoofRidge, RoofPitch, RoofHipPitch, RoofFall, RoofOverhang, RoofSides, RoofThickness}

var roofLimits = map[string][2]float64{RoofEaves: {0, 30_000}, RoofRidge: {0, 40_000}, RoofPitch: {lowestPitch, steepestPitch}, RoofHipPitch: {lowestPitch, steepestPitch}, RoofFall: {0, steepestFall},
	RoofOverhang: {0, 3000}, RoofSides: {0, 3000}, RoofThickness: {20, 1000}}

// roofParam is the name of a value in the files.
func roofParam(value, heights string) string {
	switch {
	case value == RoofEaves || value == RoofRidge:
		return value + map[string]string{RoofInside: "_height_inside", RoofOutside: "_height"}[heights]
	case value == RoofSides:
		return "overhang_sides"
	}
	return value
}

// RoofArgs are what somebody types in. What is missing from Values is not known.
type RoofArgs struct {
	Shape   string               `json:"shape"`
	Heights string               `json:"heights"`
	From    string               `json:"from,omitempty"` // the storey from whose floor the heights count; default: the top one
	Over    string               `json:"over,omitempty"` // the storey whose outline the roof covers; needed when they differ
	Eaves   string               `json:"eaves"`          // letter of the side with the eaves, or of one of the two; of a flat roof the one that it falls to, empty when nobody knows; a hipped roof needs none
	Values  map[string]RoofValue `json:"values"`
}

// RoofValue is a length in mm, the pitch in degrees or the fall in percent, and where it comes from: survey, plan or assumption.
type RoofValue struct {
	Value  float64 `json:"value"`
	Source string  `json:"source"`
}

// RoofPageArgs choose the outline to show.
type RoofPageArgs struct {
	Over string `json:"over,omitempty"`
}

// RoofPage is what ToolRoofPage answers.
type RoofPage struct {
	// Obstacle says why there can be no roof yet: rooms, apart, wings or height.
	Obstacle string       `json:"obstacle,omitempty"`
	Storeys  []Object     `json:"storeys"`         // whose floor is known, from the top; the first one carries the roof
	Empty    []Object     `json:"empty,omitempty"` // above it, without rooms
	Covers   []RoofCover  `json:"covers,omitempty"`
	Over     string       `json:"over,omitempty"`  // the outline that Sides belong to; empty: to be chosen from Covers
	Sides    []RoofEdge   `json:"sides,omitempty"` // four
	Rooms    []FloorRoom  `json:"rooms,omitempty"`
	Openings [][2]P2      `json:"openings,omitempty"`
	Basis    string       `json:"basis,omitempty"` // provenance of length and width of the house
	Roof     *PresentRoof `json:"roof,omitempty"`
	Windows  RoofWindows  `json:"windows"`
	// Cuts are the eaves of all roofs, and how they are cut.
	Cuts []RoofCuts `json:"cuts,omitempty"`
	// Looks are what the roofs are covered and clad with.
	Looks []RoofLook `json:"looks,omitempty"`
}

// P2 is a place on the plan in mm.
type P2 = [2]float64

// RoofCover is an outline that a roof could lie over.
type RoofCover struct {
	Object
	Width float64 `json:"width"`
	Depth float64 `json:"depth"`
}

// RoofEdge is a side of the house, seen from outside from its left corner.
type RoofEdge struct {
	Letter string  `json:"letter"`
	From   P2      `json:"from"`
	To     P2      `json:"to"`
	Length float64 `json:"length"`
}

// PresentRoof is the roof that is there.
type PresentRoof struct {
	// Planned says that somebody has kept a plan to rebuild it, see RoofPlan.
	Planned bool   `json:"planned,omitempty"`
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Simple  bool   `json:"simple"` // the form can change it
	// Args are what somebody gave, with Simple only.
	Args     *RoofArgs `json:"args,omitempty"`
	Pitch    float64   `json:"pitch,omitempty"` // computed
	Moved    bool      `json:"moved,omitempty"` // the walls or a value have changed since
	Carries  bool      `json:"carries,omitempty"`
	Sloping  []string  `json:"sloping,omitempty"`   // names of the rooms that it cuts into
	Against  []string  `json:"against,omitempty"`   // names of those whose ceiling was measured higher
	Lower    []Lower   `json:"lower,omitempty"`     // rooms whose ceiling was measured lower than the slope
	Level    []Level   `json:"level,omitempty"`     // rooms whose ceiling may be level
	Layered  *Layered  `json:"layered,omitempty"`   // when the model does not take the thickness of Args
	FromName string    `json:"from_name,omitempty"` // of the storey
	// Others are the values of Args that somebody else has recorded, not the form.
	Others []string `json:"others,omitempty"`
	raised []string // walls that the form lets go up to the roof
}

// Lower is a room whose ceiling should follow the roof and was measured lower than it.
type Lower struct {
	Name string  `json:"name"`
	By   float64 `json:"by"` // mm, at the corner where it is most
}

// Level is a room that was measured where the slope is, at a height that a level ceiling could have as well. The model
// lets it go up to the height that somebody has only stated.
type Level struct {
	Name     string  `json:"name"`
	Measured float64 `json:"measured"`
	Top      float64 `json:"top"`
}

// Layered is the thickness that the model takes when it is not the one of the form: the least and the most of the planes,
// and whether it is known for all of them. Layers says whether it comes from layers, else it was recorded for the planes.
type Layered struct {
	Low    float64 `json:"low"`
	High   float64 `json:"high"`
	Known  bool    `json:"known"`
	Layers bool    `json:"layers,omitempty"`
	Whole  bool    `json:"whole,omitempty"` // the thickness of the form still counts for one of them
	// Missing says that a layer is unknown; without it, Known is false because nothing is recorded for one of the sides.
	Missing bool   `json:"missing,omitempty"`
	Basis   string `json:"basis"` // the weakest class of what is known
}

// layered is empty when the thickness of the form counts everywhere, or when nobody knows any.
func layered(now *state, id string, a *RoofArgs) *Layered {
	typed, given := a.Values[RoofThickness]
	l, other := Layered{Low: math.Inf(1), High: math.Inf(-1), Known: true}, false
	var classes []observation.Provenance
	for _, r := range now.result.Geometry.Roofs {
		if r.ID != id {
			continue
		}
		for _, p := range r.Planes {
			if p.Thickness.Value == nil {
				return nil
			}
			v := *p.Thickness.Value
			l.Low, l.High, l.Known = min(l.Low, v), max(l.High, v), l.Known && p.Thickness.Determined
			if p.Thickness.Determined {
				classes = append(classes, p.Thickness.Provenance)
			}
			l.Missing = l.Missing || len(p.Layers) > 0 && !p.Thickness.Determined
			whole := p.Total != nil && p.Total.Value != nil && *p.Total.Value == v
			l.Layers = l.Layers || len(p.Layers) > 0 && !whole
			same := given && typed.Value == v
			l.Whole = l.Whole || same && (whole || len(p.Layers) == 0)
			other = other || p.Thickness.Determined && !same
		}
	}
	if !l.Layers && !other {
		return nil
	}
	l.Basis = string(observation.Weakest(classes...))
	return &l
}

// roofPlace is the house as a rectangle: along the eaves and across them.
type roofPlace struct {
	corner plane.P2 // left end of the eaves, seen from outside
	u, n   plane.P2
	length float64
	width  float64
}

func (p roofPlace) at(along, across float64) plane.P2 {
	return p.corner.Add(along, p.u).Add(across, p.n)
}

func (p roofPlace) across(q plane.P2) float64 { return q.Sub(p.corner).Dot(p.n) }

// fourSides are those of the box around an outline, along its longest side, with the letters that the page for solar panels uses.
func fourSides(ring plane.Ring) (sides []roofPlace, ok bool) {
	edges := planning.SidesOf(ring)
	if len(edges) < 3 {
		return nil, false
	}
	longest := edges[0]
	for _, e := range edges {
		if e.Length > longest.Length+1 {
			longest = e
		}
	}
	u := plane.Unit(longest.From, longest.To)
	// the side that comes nearest to the direction of side A gets its letter
	first := plane.Unit(edges[0].From, edges[0].To)
	for range 3 {
		if u.Dot(first) > math.Sqrt2/2-1e-9 {
			break
		}
		u = plane.Left(u)
	}
	for range 4 {
		n := plane.Left(u)
		low, high := plane.P2{math.Inf(1), math.Inf(1)}, plane.P2{math.Inf(-1), math.Inf(-1)}
		for _, p := range ring {
			a, b := p.Dot(u), p.Dot(n)
			low, high = plane.P2{min(low[0], a), min(low[1], b)}, plane.P2{max(high[0], a), max(high[1], b)}
		}
		sides = append(sides, roofPlace{corner: plane.P2{}.Add(low[0], u).Add(low[1], n), u: u, n: n, length: high[0] - low[0], width: high[1] - low[1]})
		u = n
	}
	// a bay or a crooked wall is no wing
	return sides, math.Abs(ring.DoubleArea())/2 >= 0.93*sides[0].length*sides[0].width
}

const roofLetters = "ABCD"

// roofBase is the part of a building that a roof needs.
type roofBase struct {
	page   *RoofPage
	top    *geometry.Storey
	floors map[string]*geometry.Storey
	sides  []roofPlace
	under  []string // the storeys that the roof lies over: from the one whose outline it covers to the top
}

func (j *job) roofBase(now *state, over string) *roofBase {
	lang := i18n.Language(j.Input.Tool.Language)
	b := &roofBase{page: &RoofPage{Storeys: []Object{}}, floors: map[string]*geometry.Storey{}}
	name := func(s *geometry.Storey) Object { return Object{s.ID, cmp.Or(s.Names[lang], colorOf(s.Name), s.ID)} }
	storeys := slices.Clone(now.result.Geometry.Storeys)
	slices.SortStableFunc(storeys, func(x, y *geometry.Storey) int { return y.Order - x.Order })
	for _, s := range storeys {
		if b.top == nil && len(s.Outline) < 3 {
			if len(s.Rooms) == 0 {
				b.page.Empty = append(b.page.Empty, name(s))
				continue
			}
			b.page.Obstacle = "apart" // rooms whose place is not known
			return b
		}
		if b.top == nil {
			b.top = s
		}
		if s.Elevation.Value != nil && s.Elevation.Determined {
			b.floors[s.ID] = s
			b.page.Storeys = append(b.page.Storeys, name(s))
		}
	}
	if b.top == nil {
		b.page.Obstacle = "rooms"
		return b
	}
	if b.floors[b.top.ID] == nil {
		b.page.Obstacle = "height"
		return b
	}
	if len(b.top.OutlineParts) > 0 {
		b.page.Obstacle = "apart"
		return b
	}
	var covers []*geometry.Storey
	found := map[string][]roofPlace{}
	differ := false
	for _, s := range storeys {
		if s != b.top && (len(s.Outline) < 3 || len(s.OutlineParts) > 0 || s.Order < 0) {
			continue
		}
		sides, ok := fourSides(s.Outline)
		if !ok {
			continue
		}
		covers, found[s.ID] = append(covers, s), sides
		low, high := s.Outline.Bounds()
		topLow, topHigh := b.top.Outline.Bounds()
		for i := range low {
			differ = differ || math.Abs(low[i]-topLow[i]) > 300 || math.Abs(high[i]-topHigh[i]) > 300
		}
	}
	if len(covers) == 0 || found[b.top.ID] == nil && !differ {
		b.page.Obstacle = "wings"
		return b
	}
	covered := covers[0]
	if differ {
		covered = nil
		for _, s := range covers {
			b.page.Covers = append(b.page.Covers, RoofCover{name(s), math.Round(found[s.ID][0].length), math.Round(found[s.ID][0].width)})
			if s.ID == over {
				covered = s
			}
		}
		if covered == nil {
			return b
		}
	}
	b.page.Over, b.sides = covered.ID, found[covered.ID]
	for _, s := range storeys {
		if s.Order >= covered.Order && s.Order <= b.top.Order {
			b.under = append(b.under, s.ID)
		}
	}
	for i, p := range b.sides {
		b.page.Sides = append(b.page.Sides, RoofEdge{Letter: roofLetters[i : i+1], From: p.corner, To: p.at(p.length, 0), Length: math.Round(p.length)})
	}
	for _, r := range now.result.Geometry.Rooms {
		if r.Storey == covered.ID && r.State != building.Removed && len(r.Polygon) > 2 {
			room := FloorRoom{Name: harmlessText(cmp.Or(r.Names[lang], colorOf(r.Name)))}
			for _, p := range r.Polygon {
				room.Polygon = append(room.Polygon, []float64{p[0], p[1]})
			}
			b.page.Rooms = append(b.page.Rooms, room)
		}
	}
	for _, o := range now.result.Geometry.Openings {
		if o.Storey == covered.ID && o.State != building.Removed {
			from, to := o.QuadOutside[0], o.QuadOutside[1]
			b.page.Openings = append(b.page.Openings, [2]P2{{from[0], from[1]}, {to[0], to[1]}})
		}
	}
	b.page.Basis = string(outlineBasis(now, covered.ID))
	return b
}

// outlineBasis says how length and width of the house are known.
func outlineBasis(now *state, storey string) observation.Provenance {
	at := map[string]observation.Provenance{}
	for _, p := range now.result.Geometry.Points {
		at[p.ID] = p.Provenance
	}
	var found []observation.Provenance
	for _, ring := range now.b.Storey(storey).Rings() {
		for _, p := range ring {
			found = append(found, at[p])
		}
	}
	return observation.Weakest(found...)
}

// roofShapes are the measures that each shape has.
var roofShapes = map[string][]string{
	RoofGable: {RoofEaves, RoofRidge, RoofPitch, RoofOverhang, RoofSides, RoofThickness},
	RoofHip:   {RoofEaves, RoofRidge, RoofPitch, RoofHipPitch, RoofOverhang, RoofThickness},
	RoofShed:  {RoofEaves, RoofRidge, RoofPitch, RoofOverhang, RoofSides, RoofThickness},
	RoofFlat:  {RoofEaves, RoofFall, RoofOverhang, RoofThickness},
}

func (a *RoofArgs) check() error {
	if roofShapes[a.Shape] == nil {
		return fault.New(fault.Usage, "shape", "a simple roof is a gable roof, a hipped roof, a shed roof or a flat roof")
	}
	if a.Heights != RoofInside && a.Heights != RoofOutside {
		return fault.New(fault.Usage, "heights", "say whether the heights were measured inside or outside")
	}
	for name := range a.Values {
		if !slices.Contains(roofShapes[a.Shape], name) {
			return fault.New(fault.Usage, "values", "a roof has no such measure")
		}
	}
	for _, name := range RoofValues { // in this order, so that two mistakes always give the same answer
		v, given := a.Values[name]
		if !given {
			continue
		}
		limits := roofLimits[name]
		if v.Source != "survey" && v.Source != "plan" && v.Source != "assumption" {
			return fault.New(fault.Usage, name, "say for every measure whether it is measured, read off a plan or estimated")
		}
		if name == RoofFall && v.Value > 0 && v.Value < leastFall {
			return fault.New(fault.Usage, name, "a fall below %g percent is as good as level; enter 0 for it", leastFall)
		}
		if v.Value >= limits[0] && v.Value <= limits[1] { // not a number is never inside
			continue
		}
		switch name {
		case RoofPitch, RoofHipPitch:
			return fault.New(fault.Usage, name, "the pitch lies between %g and %g degrees", limits[0], limits[1])
		case RoofFall:
			return fault.New(fault.Usage, name, "a flat roof falls by at most %g percent; a steeper one is a shed roof", limits[1])
		case RoofEaves, RoofRidge:
			return fault.New(fault.Usage, name, "a height lies between 0 and %g m", limits[1]/1000)
		case RoofThickness:
			return fault.New(fault.Usage, name, "a roof is between 2 cm and 1 m thick")
		}
		return fault.New(fault.Usage, name, "an overhang is at most 3 m")
	}
	_, eaves := a.Values[RoofEaves]
	_, ridge := a.Values[RoofRidge]
	_, pitch := a.Values[RoofPitch]
	if a.Shape == RoofFlat {
		if !eaves {
			return fault.New(fault.Usage, "values", "give the height of the roof")
		}
		if a.Values[RoofFall].Value > 0 && a.Eaves == "" {
			return fault.New(fault.Usage, "eaves", "choose the side of the house that the roof falls to")
		}
		return nil
	}
	if !eaves || !ridge && !pitch {
		return fault.New(fault.Usage, "values", "give the height at the eaves, and the height of the ridge or the pitch")
	}
	if ridge && pitch {
		return fault.New(fault.Usage, "values", "give either the height of the ridge or the pitch, not both")
	}
	return nil
}

// roofPlan is a roof as it is computed from its values.
type roofPlan struct {
	place  roofPlace
	points []plane.P3
	slope  float64    // rise over run
	hip    bool       // all four sides rise as steeply
	drops  thickness4 // of each plane, from the points to the underside, straight down
}

// thickness4 has a number for every plane that a simple roof can have.
type thickness4 [4]float64

// peak is the place above which the roof is highest.
func (p *roofPlan) peak() plane.P2 {
	if len(p.points) == 4 {
		return p.place.at(0, p.place.width)
	}
	return p.place.at(p.place.length/2, p.place.width/2)
}

func (p *roofPlan) pitch() float64 { return plane.R1(math.Atan(p.slope) * 180 / math.Pi) }

// underside is the height of the slope as one sees it in the room.
func (p *roofPlan) underside(at plane.P2) float64 {
	across, drop := p.place.across(at), p.drops[0]
	if p.hip {
		start := plane.P2{p.points[0][0], p.points[0][1]}
		along, low := at.Sub(p.place.corner).Dot(p.place.u), start.Sub(p.place.corner).Dot(p.place.u)
		best := math.Inf(1)
		for i, rise := range []float64{(across - p.place.across(start)) * p.slope, (p.place.width - across - p.place.across(start)) * p.slope,
			(p.place.length - along - low) * p.slope, (along - low) * p.slope} {
			if rise < best {
				best, drop = rise, p.drops[i]
			}
		}
		return p.points[0][2] + best - drop
	}
	if len(p.points) == 6 && across > p.place.width/2 {
		across, drop = p.place.width-across, p.drops[1]
	}
	return p.points[0][2] + (across-p.place.across(plane.P2{p.points[0][0], p.points[0][1]}))*p.slope - drop
}

// thicknesses are those of all planes with the values of a. roof is the one that is there and was are its values: with
// layers its thickness is their sum, unless what is recorded for the whole is better known.
func (now *state) thicknesses(roof *building.Element, was, a *RoofArgs) (thick thickness4) {
	typed, given := a.Values[RoofThickness]
	for i := range thick {
		if thick[i] = roofThickness; given {
			thick[i] = typed.Value
		}
	}
	if roof == nil {
		return thick
	}
	before, recorded := was.Values[RoofThickness]
	for _, r := range now.result.Geometry.Roofs {
		if r.ID != roof.ID {
			continue
		}
		for i := range thick {
			p := roof.Planes[min(i, len(roof.Planes)-1)]
			k := slices.IndexFunc(r.Planes, func(x geometry.RoofPlane) bool { return x.ID == p.ID })
			if k < 0 || r.Planes[k].Thickness.Value == nil {
				continue
			}
			x := &r.Planes[k]
			_, own := now.b.RoofBuildUp(roof, &p)
			own = own || slices.ContainsFunc(now.b.Observations, func(o *observation.Observation) bool {
				return o.Kind == observation.Dimension && o.Param == "thickness" && o.Target.ID == roof.ID+"/"+p.ID
			})
			switch {
			case own || given == recorded && typed == before:
				thick[i] = *x.Thickness.Value
			case len(x.Layers) > 0:
				var total *geometry.Quantity
				if given {
					sigma := doubtOf(typed.Source)
					total = &geometry.Quantity{Value: &typed.Value, Sigma: &sigma, Provenance: roofClass[typed.Source], Determined: true}
				}
				thick[i] = *x.ThicknessWith(total).Value
			}
		}
	}
	return thick
}

// doubtOf is the uncertainty in mm of a length that somebody has typed in.
func doubtOf(source string) float64 {
	switch source {
	case "survey":
		return 10
	case "plan":
		return 30
	}
	return 200
}

// computed is where the corners of the roof are: on the underside or on the covering, as corners says.
func (b *roofBase) computed(now *state, a *RoofArgs, corners string, thick thickness4) (*roofPlan, error) {
	i := -1
	if a.Shape == RoofFlat && a.Eaves == "" {
		i = 0 // it is level, as far as anybody knows
	}
	if a.Shape == RoofHip {
		if i = 0; b.sides[1].length > b.sides[0].length+1 {
			i = 1
		}
		if k := strings.Index(roofLetters, a.Eaves); a.Eaves != "" && k >= 0 && k < len(b.sides) && math.Abs(b.sides[0].length-b.sides[1].length) < shortestRidge {
			i = k // without a ridge both ways are as good, and what lies on the roof keeps its side
		}
		a.Eaves = roofLetters[i : i+1]
	} else if len(a.Eaves) == 1 {
		for k := range b.sides {
			if roofLetters[k] == a.Eaves[0] {
				i = k
			}
		}
	}
	if i < 0 {
		return nil, fault.New(fault.Usage, "eaves", "choose the side of the house with the eaves")
	}
	floor := b.floors[cmp.Or(a.From, b.top.ID)]
	if floor == nil {
		return nil, fault.New(fault.Usage, "from", "the height of this storey is not known")
	}
	value := func(name string) float64 { return a.Values[name].Value }
	p := &roofPlan{place: b.sides[i]}
	// between the two places at which the heights were taken
	start, end := 0.0, p.place.width
	if a.Heights == RoofInside {
		near, far := math.Inf(1), math.Inf(-1)
		for _, r := range now.result.Geometry.Rooms {
			if r.Storey == b.top.ID && r.State != building.Removed {
				for _, q := range r.Polygon {
					near, far = min(near, p.place.across(q)), max(far, p.place.across(q))
				}
			}
		}
		start, end = max(near, 0), min(far, p.place.width)
	}
	if a.Shape == RoofGable || a.Shape == RoofHip {
		start, end = min(start, p.place.width-end), p.place.width/2
	}
	run := end - start
	if !(run >= 300) {
		return nil, fault.New(fault.Usage, "eaves", "the house is too narrow on this side for a roof")
	}
	if a.Shape == RoofFlat {
		p.slope = value(RoofFall) / 100
	} else if v, ok := a.Values[RoofPitch]; ok {
		p.slope = math.Tan(v.Value * math.Pi / 180)
	} else {
		p.slope = (value(RoofRidge) - value(RoofEaves)) / run
		if p.slope <= 0 {
			return nil, fault.New(fault.Usage, "values", "the highest place has to lie above the eaves")
		}
		if degrees := p.pitch(); degrees < lowestPitch || degrees > steepestPitch {
			return nil, fault.New(fault.Usage, "values", "these heights give a pitch of %g degrees; a simple roof has between %g and %g. Check the heights and the side of the eaves", degrees, lowestPitch, steepestPitch)
		}
	}
	reach := 0.0 // level, from the short side of a hipped roof to its ridge
	if a.Shape == RoofHip {
		// With another pitch, the covering or the underside of the sides would not meet along the hips: a side lies its
		// thickness straight below its corners, and that depends on the pitch.
		if v, ok := a.Values[RoofHipPitch]; ok && math.Abs(v.Value-math.Atan(p.slope)*180/math.Pi) > samePitch {
			return nil, fault.New(fault.Usage, RoofHipPitch, "the short sides have %g degrees and the long ones %g. A hipped roof can only be entered here when all sides are as steep; one with other short sides can be entered by an AI client as points and planes, or comes with the files of the building", v.Value, p.pitch())
		}
		p.hip, reach = true, p.place.width/2
	}
	slant := math.Hypot(1, p.slope)
	at := *floor.Elevation.Value + value(RoofEaves) - start*p.slope // over the outer side of the wall
	switch {
	case corners != RoofInside:
		if p.drops = p.straightDown(thick); a.Heights == RoofInside {
			at += p.drops[0]
		}
	case a.Heights == RoofOutside:
		at -= thick[0] * slant
	}
	over, sides := value(RoofOverhang), value(RoofSides)
	if a.Shape == RoofFlat || a.Shape == RoofHip {
		sides = over
	}
	corner := func(along, across float64) {
		rise := across
		if a.Shape == RoofGable || a.Shape == RoofHip {
			rise = min(across, p.place.width-across)
		}
		q := p.place.at(along, across)
		p.points = append(p.points, plane.P3{plane.R1(q[0]) + 0, plane.R1(q[1]) + 0, plane.R1(at+rise*p.slope) + 0})
	}
	left, right := -sides, p.place.length+sides
	corner(left, -over)
	corner(right, -over)
	switch {
	case a.Shape == RoofHip:
		if p.place.length-2*reach < shortestRidge { // the four sides meet in one place
			corner(p.place.length/2, p.place.width/2)
		} else {
			corner(p.place.length-reach, p.place.width/2)
			corner(reach, p.place.width/2)
		}
		corner(right, p.place.width+over)
		corner(left, p.place.width+over)
	case a.Shape != RoofGable:
		corner(right, p.place.width+sides)
		corner(left, p.place.width+sides)
	default:
		corner(right, p.place.width/2)
		corner(left, p.place.width/2)
		corner(right, p.place.width+over)
		corner(left, p.place.width+over)
	}
	if a.Shape == RoofFlat { // its corners stay where they are when somebody finds out where it falls to
		p.points = slices.Concat(p.points[4-i:], p.points[:4-i])
	}
	return p, nil
}

// shortestRidge is the length below which the ridge of a hipped roof is one place.
const shortestRidge = 50.0

// samePitch is by how many degrees two sides may differ that are meant to be as steep: nobody measures better.
const samePitch = 0.5

func (p *roofPlan) straightDown(thick thickness4) thickness4 {
	for i := range thick {
		thick[i] *= math.Hypot(1, p.slope)
	}
	return thick
}

// roofTolerance is how far a ceiling may reach into the slope before the two contradict each other: old walls are crooked.
const roofTolerance = 50.0

// reading is a height of a ceiling that somebody has recorded at a point, as it was recorded and not as it was adjusted.
type reading struct {
	at       plane.P2
	value    float64 // from the floor
	ceiling  float64 // the same as a level
	floor    float64
	leeway   float64
	recorded observation.Provenance
}

// readings are the heights of the ceiling at each point.
func readings(now *state) map[string][]reading {
	points := map[string]*geometry.Point{}
	for _, x := range now.result.Geometry.Points {
		points[x.ID] = x
	}
	rooms := map[string]*geometry.Room{}
	for _, r := range now.result.Geometry.Rooms {
		rooms[r.ID] = r
	}
	// Clear heights that contradict each other pull the adjusted floor along. Where nobody has measured the floor itself,
	// it is the level that it is assumed to have.
	level, looked := map[string]float64{}, map[string]bool{}
	for _, s := range now.result.Geometry.Storeys {
		if s.Elevation.Value != nil {
			level[s.ID] = *s.Elevation.Value
		}
	}
	base := map[string]string{}
	for _, o := range now.b.Observations {
		switch o.Kind {
		case observation.HeightBelowLine, observation.LevelTransfer:
			for _, id := range []string{o.At, o.From, o.To} {
				if x := points[id]; x != nil && x.Room != nil {
					looked[*x.Room] = true
				}
			}
		case observation.LevelReading, observation.Slope:
			looked[o.Target.Room] = looked[o.Target.Room] || o.Target.Surface == "floor"
		case observation.Constraint:
			if o.Relation == "level" && o.Target.Surface == "floor" {
				base[o.Target.Room] = o.To
			}
		}
	}
	floorAt := func(x *geometry.Point) float64 {
		if z, ok := level[base[*x.Room]]; ok && !looked[*x.Room] {
			return z
		}
		return *x.ZFloor
	}
	lines := map[string][]float64{} // reference lines of the rooms
	usable := func(o *observation.Observation) (*geometry.Point, bool) {
		x := points[o.At]
		return x, x != nil && x.Room != nil && rooms[*x.Room] != nil && x.X != nil && x.ZFloor != nil
	}
	for _, o := range now.b.Observations {
		if x, ok := usable(o); ok && o.Kind == observation.HeightBelowLine {
			lines[*x.Room] = append(lines[*x.Room], floorAt(x)+o.Value.Number())
		}
	}
	found := map[string][]reading{}
	for _, o := range now.b.Observations {
		x, ok := usable(o)
		if !ok {
			continue
		}
		floor, top := floorAt(x), 0.0
		switch o.Kind {
		case observation.ClearHeight:
			top = floor + o.Value.Number()
			if o.Datum == "raw" {
				r := rooms[*x.Room]
				if r.Floor == nil || r.Ceiling == nil || r.Floor.BuildUp == nil || r.Ceiling.BuildUp == nil || r.Floor.BuildUp.Value == nil || r.Ceiling.BuildUp.Value == nil {
					continue // the model does not use it either
				}
				top -= *r.Floor.BuildUp.Value + *r.Ceiling.BuildUp.Value
			}
		case observation.HeightAboveLine:
			line := lines[*x.Room]
			if len(line) == 0 {
				continue
			}
			for _, z := range line {
				top += z / float64(len(line))
			}
			top += o.Value.Number()
		default:
			continue
		}
		found[o.At] = append(found[o.At], reading{plane.P2{*x.X, *x.Y}, top - floor, top, floor, max(roofTolerance, 3*o.Sigma), o.Provenance()})
	}
	return found
}

// cutRoom is a room whose ceiling would stick out of the slope. against is set when that contradicts what somebody has
// measured or read off a plan.
type cutRoom struct {
	*geometry.Room
	against *against
}

// against is the place where a known height and the slope differ most, both from the floor.
type against struct{ known, slope float64 }

// cuts are the rooms under the roof that it cuts into. below reports that the roof ends below a ceiling altogether.
// roof is the class of its heights.
func (b *roofBase) cuts(now *state, p *roofPlan, roof observation.Provenance) (rooms []cutRoom, below bool) {
	points := map[string]*geometry.Point{}
	for _, x := range now.result.Geometry.Points {
		points[x.ID] = x
	}
	said := readings(now)
	highest := p.underside(p.peak())
	for _, r := range now.result.Geometry.Rooms {
		if !slices.Contains(b.under, r.Storey) || r.State == building.Removed || len(r.Polygon) == 0 {
			continue
		}
		height := math.Inf(-1)
		for _, id := range r.Points {
			if x := points[id]; x != nil && x.ZCeiling != nil {
				height = max(height, *x.ZCeiling)
			}
		}
		var known []reading
		for _, x := range now.result.Geometry.Points { // in the order of the files
			if x.Room != nil && *x.Room == r.ID {
				known = append(known, said[x.ID]...)
			}
		}
		if math.IsInf(height, -1) && len(known) == 0 {
			continue
		}
		below = below || height > highest+roofTolerance
		for _, x := range known {
			height = max(height, x.ceiling)
		}
		c := cutRoom{Room: r, against: p.against(r, known, roof)}
		level := r.Ceiling != nil && r.Ceiling.Kind == "level"
		sticksOut := c.against != nil
		for i, q := range r.Polygon {
			z := height
			if !level { // a corner that somebody has measured speaks for itself
				if x := strongest(said[r.Points[i]]); x != nil && x.recorded != observation.Assumed {
					z = x.ceiling
				} else if x := points[r.Points[i]]; r.Ceiling != nil && r.Ceiling.Kind != "roof" && x != nil && x.ZCeiling != nil {
					z = *x.ZCeiling
				}
			}
			sticksOut = sticksOut || p.underside(q) < z-roofTolerance
		}
		if sticksOut {
			rooms = append(rooms, c)
		}
	}
	return rooms, below
}

// strongest is the reading that counts at a point: the class first, then the smaller uncertainty.
func strongest(list []reading) (best *reading) {
	for i := range list {
		x := &list[i]
		if best == nil || x.recorded == best.recorded && x.leeway <= best.leeway ||
			x.recorded != best.recorded && observation.Weakest(x.recorded, best.recorded) == best.recorded {
			best = x
		}
	}
	return best
}

// against compares what is known of a ceiling with the slope, place by place: at the knee wall a ceiling is low, and only
// there. Nothing outdoes a measured height, and only a measured roof outdoes one from a plan. Heights that are the same
// where the slope is not belong to a level ceiling; that one is as high where nobody has measured.
func (p *roofPlan) against(r *geometry.Room, known []reading, roof observation.Provenance) *against {
	at := map[plane.P2][]reading{}
	var places []plane.P2
	for _, x := range known {
		if x.recorded == observation.Survey || x.recorded == observation.Plan && roof != observation.Survey {
			if at[x.at] == nil {
				places = append(places, x.at)
			}
			at[x.at] = append(at[x.at], x)
		}
	}
	if len(places) == 0 {
		return nil
	}
	var worst *against
	compare := func(x *reading, q plane.P2) {
		if under := p.underside(q); under < x.ceiling-x.leeway && (worst == nil || x.ceiling-under > worst.known-worst.slope) {
			worst = &against{x.value, under - x.floor}
		}
	}
	low, high := math.Inf(1), math.Inf(-1)
	lowest, highest := math.Inf(1), math.Inf(-1)
	var one *reading
	leeway := roofTolerance
	for _, q := range places {
		x := strongest(at[q])
		compare(x, q)
		low, high = min(low, x.ceiling), max(high, x.ceiling)
		lowest, highest = min(lowest, p.underside(q)), max(highest, p.underside(q))
		if leeway = max(leeway, x.leeway); one == nil || x.ceiling < one.ceiling {
			one = x
		}
	}
	if r.Ceiling != nil && r.Ceiling.Kind == "level" && high-low <= leeway && highest-lowest > 2*leeway {
		for _, q := range r.Polygon {
			compare(one, q)
		}
	}
	return worst
}

// lower is how far the corners of a ceiling that follows the roof lie below the slope by what was measured, 0 when they
// agree. A corner counts only where another height of the room reaches the slope: otherwise the ceiling may be level there.
func (p *roofPlan) lower(r *geometry.Room, said map[string][]reading) (by float64) {
	if r.Ceiling == nil || r.Ceiling.Kind != "roof" {
		return 0
	}
	highest := math.Inf(-1)
	for _, id := range r.Points {
		for _, x := range said[id] {
			highest = max(highest, x.ceiling)
		}
	}
	for _, id := range r.Points {
		x := strongest(said[id])
		if x == nil || x.recorded == observation.Assumed {
			continue
		}
		if under := p.underside(x.at); under-x.ceiling > x.leeway && highest > under+roofTolerance {
			by = max(by, under-x.ceiling)
		}
	}
	return by
}

// leastLevel is a height below which nobody expects a level ceiling: what was measured there is a knee wall.
const leastLevel = 1800.0

// maybeLevel is the height of a ceiling that was measured the same everywhere and only where the slope is, 0 when there
// is no doubt. It could be level just there; the model follows the slope up to a height that nobody has measured.
func (p *roofPlan) maybeLevel(r *geometry.Room, said map[string][]reading) float64 {
	if r.Ceiling == nil || r.Ceiling.Kind != "roof" {
		return 0
	}
	low, high, sum, n := math.Inf(1), math.Inf(-1), 0.0, 0.0
	touches := false
	for _, id := range r.Points {
		x := strongest(said[id])
		if x == nil || x.recorded == observation.Assumed {
			continue
		}
		low, high, sum, n = min(low, x.value), max(high, x.value), sum+x.value, n+1
		touches = touches || math.Abs(p.underside(x.at)-x.ceiling) <= x.leeway
	}
	if !touches || low < leastLevel || high-low > roofTolerance || r.ClearHeight.Max <= high+roofTolerance {
		return 0
	}
	return math.Round(sum / n)
}

func (c *cutRoom) called(lang string) string { return roomCalled(c.Room, lang) }

func roomCalled(r *geometry.Room, lang string) string {
	return cmp.Or(r.Names[lang], colorOf(r.Name), r.ID)
}

func metresIn(mm float64, lang string) string {
	text := strconv.FormatFloat(max(mm, 0)/1000, 'f', 2, 64)
	if lang == "de" {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

var roofClass = map[string]observation.Provenance{"survey": observation.Survey, "plan": observation.Plan, "assumption": observation.Assumed}

// known is how well the heights of the roof are known.
func (a *RoofArgs) known() observation.Provenance {
	var classes []observation.Provenance
	for _, name := range []string{RoofEaves, RoofRidge, RoofPitch, RoofHipPitch, RoofFall} {
		if v, ok := a.Values[name]; ok {
			classes = append(classes, roofClass[v.Source])
		} else if name == RoofFall && a.Shape == RoofFlat || name == RoofHipPitch && a.Shape == RoofHip {
			classes = append(classes, observation.Assumed)
		}
	}
	return observation.Weakest(classes...)
}

// presentRoof is the roof of the building, and what the form knows about it.
func (j *job) presentRoof(b *building.Building) (*building.Element, *PresentRoof, map[string][]*observation.Observation) {
	var roofs []*building.Element
	for _, e := range b.Elements {
		if (e.Type == roofType || len(e.Planes) > 0) && e.State != building.Removed {
			roofs = append(roofs, e)
		}
	}
	if len(roofs) == 0 {
		return nil, nil, nil
	}
	e := roofs[0]
	lang := i18n.Language(j.Input.Tool.Language)
	r := &PresentRoof{ID: e.ID, Planned: e.Props[building.PlannedLayers] != nil, Name: cmp.Or(e.Names[lang], colorOf(e.Name), i18n.T(lang, "Roof"))}
	choice, _ := e.Props[roofChoice].(map[string]any)
	word := func(key string) string { s, _ := choice[key].(string); return s }
	if walls, _ := choice["walls"].([]any); len(walls) > 0 {
		for _, x := range walls {
			if id, ok := x.(string); ok {
				r.raised = append(r.raised, id)
			}
		}
	}
	a := &RoofArgs{Shape: word("shape"), Heights: word("heights"), From: word("from"), Over: word("over"), Eaves: word("falls_to"), Values: map[string]RoofValue{}}
	planes := map[string]int{RoofGable: 2, RoofHip: 4, RoofShed: 1, RoofFlat: 1}[a.Shape]
	if len(roofs) > 1 || planes == 0 || len(e.Planes) != planes || e.Placement != nil || a.Heights != RoofInside && a.Heights != RoofOutside {
		return e, r, nil
	}
	ids := roofCorners(e)
	if ids == nil {
		return e, r, nil
	}
	// every corner has the one row that the form has written, and nothing else speaks of it
	rows := map[string][]*observation.Observation{}
	for _, o := range b.Observations {
		if o.Kind == observation.Dimension && o.Target.ID == e.ID {
			for _, name := range RoofValues {
				if o.Param == roofParam(name, a.Heights) {
					rows[name] = append(rows[name], o)
				} else if o.Param == roofParam(name, RoofInside) || o.Param == roofParam(name, RoofOutside) {
					return e, r, nil // measured in the other way by somebody else
				}
			}
			continue
		}
		for _, id := range o.Mentioned() {
			if slices.Contains(ids, id) && o.Kind != observation.Note && o.Kind != observation.Photo {
				rows[id] = append(rows[id], o)
			}
		}
	}
	for _, id := range ids {
		if x := rows[id]; len(x) != 1 || x[0].Kind != observation.Coordinate || x[0].Instrument != roofWriter || len(x[0].Value) != 3 {
			return e, r, nil
		}
	}
	for _, name := range RoofValues {
		var others []*observation.Observation // what somebody else has recorded counts more than what the form wrote
		for _, o := range rows[name] {
			if o.Instrument != roofWriter {
				others = append(others, o)
			}
		}
		if len(others) > 0 {
			r.Others = append(r.Others, name)
		} else {
			others = rows[name] // the form keeps one row for a value; a second one that says otherwise is not its own
		}
		for i, o := range others {
			if valueOf(o) != valueOf(others[max(i-1, 0)]) {
				r.Others = nil
				return e, r, nil
			}
			a.Values[name] = valueOf(o)
		}
	}
	if a.Shape == RoofFlat && a.Values[RoofFall].Value > 0 {
		a.Eaves = "?" // the corners say it, see eavesOf
	}
	if a.check() != nil {
		r.Others = nil
		return e, r, nil
	}
	r.Simple, r.Args, r.Carries = true, a, carries(b, e)
	return e, r, rows
}

// valueOf is a row as the form shows it.
func valueOf(o *observation.Observation) RoofValue {
	source := map[observation.Provenance]string{observation.Survey: "survey", observation.Plan: "plan"}[o.Provenance()]
	return RoofValue{o.Value.Number(), cmp.Or(source, "assumption")}
}

// roofCorners are the points of a roof in the order in which the form makes them, or nothing when it has other planes.
func roofCorners(e *building.Element) []string {
	ids := slices.Clone(e.Planes[0].Points)
	if len(e.Planes) > 1 {
		if len(ids) < 3 || len(e.Planes[1].Points) != len(ids) {
			return nil
		}
		ids = append(ids, e.Planes[1].Points[len(ids)-2:]...)
	}
	planes := roofPlanes(map[int]string{1: RoofFlat, 2: RoofGable, 4: RoofHip}[len(e.Planes)], ids)
	if len(planes) != len(e.Planes) {
		return nil
	}
	for i, p := range e.Planes {
		if p.ID != strconv.Itoa(i+1) || !slices.Equal(p.Points, planes[i]) {
			return nil
		}
	}
	return ids
}

// carries reports whether something lies on the roof or hangs from it and would lose its place with another shape.
func carries(b *building.Building, roof *building.Element) bool {
	on := func(p *building.Placement) bool { return p != nil && p.Host.Element == roof.ID }
	for _, e := range b.Elements {
		if on(e.Placement) || e.Panels != nil && e.Panels.Roof == roof.ID {
			return true
		}
	}
	for _, s := range b.Systems {
		if slices.ContainsFunc(s.Nodes, func(n *building.Node) bool { return on(n.Placement) }) {
			return true
		}
	}
	return false
}

// eavesOf finds the side of the house that the eaves of a roof run along.
func (b *roofBase) eavesOf(rows map[string][]*observation.Observation, e *building.Element, a *RoofArgs) string {
	ids := roofCorners(e)
	at := func(i int) plane.P3 {
		v := rows[ids[i%len(ids)]][0].Value
		return plane.P3{v[0], v[1], v[2]}
	}
	low := 0
	if a.Shape == RoofFlat {
		if a.Values[RoofFall].Value == 0 {
			return a.Eaves
		}
		for i := range ids {
			if at(i)[2]+at(i + 1)[2] < at(low)[2]+at(low + 1)[2] {
				low = i
			}
		}
	}
	u := plane.Unit(at(low).Plan(), at(low+1).Plan())
	for i, s := range b.sides {
		if s.u.Dot(u) > math.Sqrt2/2 {
			return roofLetters[i : i+1]
		}
	}
	return ""
}

// turned reports whether what lies on a flat roof would lie on it another way round.
func turned(e *building.Element, rows map[string][]*observation.Observation, plan *roofPlan) bool {
	grid := func(at func(i int) geometry.Point3) plane.P2 {
		var side geometry.RoofPlane
		for i := range plan.points {
			side.Ring = append(side.Ring, at(i))
		}
		flat := side.Flat()
		return flat(geometry.Point3{10_000}).Sub(flat(geometry.Point3{}))
	}
	ids := roofCorners(e)
	was := grid(func(i int) geometry.Point3 { return geometry.Point3(rows[ids[i]][0].Value) })
	return plane.Dist(was, grid(func(i int) geometry.Point3 { return geometry.Point3(plan.points[i]) })) > 500
}

func (j *job) roofPage(now *state) (*Result, error) {
	var args RoofPageArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	page := j.roofNow(now, args.Over)
	page.Windows, page.Cuts, page.Looks = j.windowsNow(now), j.roofCuts(now), j.roofLooks(now)
	return answeredWithin(page, visibleJSON, planBytes)
}

// roofNow is the page without the windows.
func (j *job) roofNow(now *state, over string) *RoofPage {
	e, present, rows := j.presentRoof(now.b)
	if over == "" && present != nil && present.Simple {
		over = present.Args.Over
	}
	base := j.roofBase(now, over)
	base.page.Roof = present
	if present != nil && present.Simple {
		present.Layered = layered(now, e.ID, present.Args)
	}
	if present != nil && present.Simple {
		if base.floors[cmp.Or(present.Args.From, "-")] == nil && present.Args.From != "" {
			present.Args.From = ""
		}
		for _, s := range base.page.Storeys {
			if base.top != nil && s.ID == cmp.Or(present.Args.From, base.top.ID) {
				present.FromName = s.Name
			}
		}
		if len(base.sides) > 0 {
			ids := roofCorners(e)
			present.Args.Eaves = base.eavesOf(rows, e, present.Args)
			p, err := base.computed(now, present.Args, e.Corners, now.thicknesses(e, present.Args, present.Args))
			if present.Moved = err != nil || len(p.points) != len(ids); err == nil {
				present.Pitch = p.pitch()
				for i, id := range ids[:min(len(ids), len(p.points))] {
					v := rows[id][0].Value
					present.Moved = present.Moved || plane.Dist3(p.points[i], plane.P3{v[0], v[1], v[2]}) > 20
				}
				cut, _ := base.cuts(now, p, present.Args.known())
				lang := i18n.Language(j.Input.Tool.Language)
				for _, r := range cut {
					if r.against != nil {
						present.Against = append(present.Against, r.called(lang))
					} else {
						present.Sloping = append(present.Sloping, r.called(lang))
					}
				}
				said := readings(now)
				for _, r := range now.result.Geometry.Rooms {
					if !slices.Contains(base.under, r.Storey) || r.State == building.Removed {
						continue
					}
					if by := p.lower(r, said); by > 0 {
						present.Lower = append(present.Lower, Lower{roomCalled(r, lang), by})
					}
					if height := p.maybeLevel(r, said); height > 0 {
						present.Level = append(present.Level, Level{roomCalled(r, lang), height, r.ClearHeight.Max})
					}
				}
			}
		}
	}
	return base.page
}

func (j *job) roofWrite(ctx context.Context, now *state) (*Result, error) {
	var args RoofArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	files, added, err := j.roofed(ctx, now, &args)
	if err != nil {
		return nil, err
	}
	return j.changed(ctx, now, files, Change{NeedsConfirm: !j.Input.Tool.Confirmed, Added: added})
}

// roofed are the files with the roof as args have it, and the rows that are new.
func (j *job) roofed(ctx context.Context, now *state, args *RoofArgs) (files map[string][]byte, added []*canon.Node, err error) {
	if err := args.check(); err != nil {
		return nil, nil, err
	}
	old, present, rows := j.presentRoof(now.b)
	if present != nil && !present.Simple {
		return nil, nil, fault.New(fault.Usage, present.ID, "this form cannot show the roof that is there, so it does not change it")
	}
	base := j.roofBase(now, args.Over)
	if base.page.Obstacle != "" {
		return nil, nil, fault.New(fault.Usage, "roof", "the walls do not carry a simple roof yet")
	}
	if len(base.sides) == 0 {
		return nil, nil, fault.New(fault.Usage, "over", "choose the storey that the roof lies over")
	}
	corners := ""
	if args.Heights == RoofInside { // then nothing that is assumed about the thickness gets into the corners
		corners = RoofInside
	}
	var was *RoofArgs
	if present != nil {
		was = present.Args
	}
	if args.Shape == RoofHip { // the house says it, and the roof that is there when the house is square
		if args.Eaves = ""; was != nil && was.Shape == RoofHip {
			args.Eaves = base.eavesOf(rows, old, was)
		}
	}
	plan, err := base.computed(now, args, corners, now.thicknesses(old, was, args))
	if err != nil {
		return nil, nil, err
	}
	cut, below := base.cuts(now, plan, args.known())
	if below {
		return nil, nil, fault.New(fault.Usage, "values", "the roof would end below the ceiling of the rooms; check the heights and the floor they count from")
	}
	if i := slices.IndexFunc(cut, func(r cutRoom) bool { return r.against != nil }); i >= 0 {
		r, lang := cut[i], i18n.Language(j.Input.Tool.Language)
		if args.Shape == RoofFlat {
			return nil, nil, fault.New(fault.Usage, r.ID, "the ceiling of %s is known to be %s m high, and this roof would leave only %s m at one corner. Check the height, the fall and the floor it counts from; a ceiling that was measured stays as it is",
				harmlessText(r.called(lang)), metresIn(r.against.known, lang), metresIn(r.against.slope, lang))
		}
		return nil, nil, fault.New(fault.Usage, r.ID, "the ceiling of %s is known to be %s m high, and this roof would leave only %s m at one corner. Check the heights and the side of the eaves; a ceiling that was measured stays as it is",
			harmlessText(r.called(lang)), metresIn(r.against.known, lang), metresIn(r.against.slope, lang))
	}
	choice := fields("shape", args.Shape, "heights", args.Heights, "from", cmp.Or(args.From, base.top.ID), "over", base.page.Over)

	if args.Shape == RoofFlat && args.Eaves != "" && args.Values[RoofFall].Value == 0 {
		if _, level := args.Values[RoofFall]; !level { // where to, and nobody knows how much
			choice.Set("falls_to", canon.NewString(args.Eaves))
		}
	}

	b := &roomBuilder{editor: newEditor(now.files), now: now, taken: map[string]bool{}} // for its ids and rows
	var id string
	var ids []string
	keep := false
	if old != nil {
		ids = roofCorners(old)
		keep = present.Args.Shape == args.Shape && len(ids) == len(plan.points) && (args.Shape == RoofFlat || base.eavesOf(rows, old, present.Args) == args.Eaves)
		if keep && present.Carries && args.Shape == RoofFlat && turned(old, rows, plan) {
			return nil, nil, fault.New(fault.Usage, old.ID, "solar panels, windows or gutters are on this roof, and with another fall they would lie the other way round. Remove them first")
		}
		if !keep && present.Carries {
			return nil, nil, fault.New(fault.Usage, old.ID, "solar panels, windows or gutters are on this roof. Remove them before you give it another shape or other eaves")
		}
	}
	before, raised := "", []string(nil)
	if old != nil {
		before, raised = present.Args.Over, present.raised
	}
	if raised, err = b.reach(base.under, cut, before, raised); err != nil {
		return nil, nil, err
	}
	if len(raised) > 0 {
		choice.Set("walls", fields("walls", raised).Get("walls"))
	}
	if old == nil {
		if id, ids, err = b.newRoof(args.Shape, corners, len(plan.points), choice); err != nil {
			return nil, nil, err
		}
	} else {
		id = old.ID
		if !keep {
			held, err := b.held(now.b, id, ids)
			if err != nil {
				return nil, nil, err
			}
			if held {
				return nil, nil, fault.New(fault.Usage, id, "somebody has recorded something at a corner or on one side of this roof. It would lose its place with another shape or other eaves, so the roof stays as it is")
			}
		}
		if ids, err = b.reshape(id, ids, present.Args.Shape, args.Shape, corners, len(plan.points), choice); err != nil {
			return nil, nil, err
		}
	}
	b.roofRows(id, ids, args, plan, observation.Provenance(base.page.Basis), rows)

	files = b.write()
	if len(b.rows) > 0 {
		model, err := building.Load(ctx, storage.NewMemory(files), j.limits())
		if err != nil {
			return nil, nil, err
		}
		raw, err := canon.JSON(nodes(b.rows...))
		if err != nil {
			return nil, nil, err
		}
		if files, added, _, err = j.observe(ctx, &state{files: files, b: model, result: now.result}, "roof", raw); err != nil {
			return nil, nil, err
		}
	}
	return files, added, nil
}

// roofPlanes are the corners of each plane, nothing when they are not as many as the shape has. A gable roof becomes a
// hipped one with the same corners. Five corners are those of a hipped roof whose sides meet in one place.
func roofPlanes(shape string, ids []string) [][]string {
	switch {
	case len(ids) == 4 && (shape == RoofShed || shape == RoofFlat):
		return [][]string{ids}
	case len(ids) == 6 && shape == RoofGable:
		return [][]string{ids[:4], {ids[3], ids[2], ids[4], ids[5]}}
	case len(ids) == 6 && shape == RoofHip:
		return [][]string{ids[:4], {ids[3], ids[2], ids[4], ids[5]}, {ids[1], ids[4], ids[2]}, {ids[5], ids[0], ids[3]}}
	case len(ids) == 5 && shape == RoofHip:
		return [][]string{ids[:3], {ids[2], ids[3], ids[4]}, {ids[1], ids[3], ids[2]}, {ids[4], ids[0], ids[2]}}
	}
	return nil
}

func roofName(shape string) (name, german string) {
	switch shape {
	case RoofShed:
		return "Shed roof", "Pultdach"
	case RoofFlat:
		return "Flat roof", "Flachdach"
	case RoofHip:
		return "Hipped roof", "Walmdach"
	}
	return "Gable roof", "Satteldach"
}

// held reports whether something that the form did not write speaks of a corner or of one side of the roof.
func (b *roomBuilder) held(model *building.Building, id string, ids []string) (bool, error) {
	place := func(text string) bool { return slices.Contains(ids, text) || strings.HasPrefix(text, id+"/") }
	for _, s := range model.Sessions {
		for _, o := range s.Rows { // replaced ones too: they are the history of somebody else
			if (o.Instrument != roofWriter || o.Kind != observation.Coordinate) && slices.ContainsFunc(append(o.Mentioned(), o.Target.ID), place) {
				return true, nil
			}
		}
	}
	var speaks func(n *canon.Node) bool
	speaks = func(n *canon.Node) bool {
		if n == nil {
			return false
		}
		if n.Kind == canon.String {
			return place(n.Text)
		}
		mine := text(n, "id") == id
		if n.Kind == canon.Map && slices.Contains(ids, text(n, "id")) { // the corner itself
			return len(n.Keys) > 2 || text(n, "kind") != "roof"
		}
		for i, x := range n.Items {
			if mine && n.Keys[i] == "planes" {
				for _, side := range x.Items { // what all are covered with goes over to another shape
					known := 2
					if side.Get("material") != nil {
						known++
					}
					if len(side.Keys) > known || text(side, "material") != text(x.Items[0], "material") {
						return true
					}
				}
				continue
			}
			if speaks(x) {
				return true
			}
		}
		return false
	}
	for path := range b.files {
		if strings.HasSuffix(path, ".yaml") {
			root, err := b.editor.root(path)
			if err != nil {
				return false, err
			}
			if speaks(root) {
				return true, nil
			}
		}
	}
	return false, nil
}

// reshape gives the roof its planes. The element stays with everything that is recorded on it, and so do its corners;
// what the new shape has too many of goes.
func (b *roomBuilder) reshape(id string, ids []string, before, shape, side string, corners int, choice *canon.Node) ([]string, error) {
	path, list, i, err := b.find("element", id)
	if err != nil {
		return nil, err
	}
	roof := list.Items[i]
	roof.Get("props").Set(roofChoice, choice)
	if side == RoofInside {
		roof.Set("corners", canon.NewString(side))
	} else {
		roof.Delete("corners")
	}
	b.dirty[path] = true
	was, _ := roofName(before)
	if name, german := roofName(shape); shape != before && text(roof, "name") == was { // nobody has given it another one
		roof.Set("name", canon.NewString(name))
		roof.Set("names", fields("de", german))
	}
	if len(ids) == corners && before == shape {
		return ids, nil
	}
	arrange := func(ids []string) {
		planes := roof.Get("planes")
		for i, points := range roofPlanes(shape, ids) {
			if i < len(planes.Items) {
				planes.Items[i].Set("points", fields("points", points).Get("points"))
			} else {
				side := fields("id", strconv.Itoa(i+1), "points", points)
				if material := text(planes.Items[0], "material"); material != "" {
					side.Set("material", canon.NewString(material))
				}
				planes.Items = append(planes.Items, side)
			}
		}
		planes.Items = planes.Items[:len(roofPlanes(shape, ids))]
	}
	if len(ids) >= corners {
		gone := ids[corners:]
		ids = ids[:corners]
		arrange(ids)
		if len(gone) == 0 {
			return ids, nil
		}
		for _, p := range gone {
			if err := b.step(step{Op: "remove", Kind: "point", ID: p}); err != nil {
				return nil, err
			}
		}
		// their places were only computed, and held has seen that nobody else speaks of them
		rest := newEditor(b.write())
		if _, err := rest.forget(b.now.b, gone); err != nil {
			return nil, err
		}
		*b.editor = *rest
		return ids, nil
	}
	path, list, _, err = b.find("point", ids[0])
	if err != nil {
		return nil, err
	}
	ids = slices.Clone(ids)
	for len(ids) < corners {
		p := b.free("p-" + strings.TrimPrefix(id, "e-") + "-" + strconv.Itoa(len(ids)+1))
		ids = append(ids, p)
		list.Items = append(list.Items, fields("id", p, "kind", "roof"))
	}
	b.dirty[path] = true
	arrange(ids)
	return ids, nil
}

// newRoof writes the planes over corners that have no place yet.
func (b *roomBuilder) newRoof(shape, side string, corners int, choice *canon.Node) (id string, ids []string, err error) {
	root := &canon.Node{Kind: canon.Map}
	if b.files[roofFile] != nil {
		if root, err = b.editor.root(roofFile); err != nil {
			return "", nil, err
		}
	}
	b.roots[roofFile], b.dirty[roofFile] = root, true
	push := func(list string, item *canon.Node) {
		n := root.Get(list)
		if n == nil || n.Kind != canon.List {
			n = nodes()
			root.Set(list, n)
		}
		n.Items = append(n.Items, item)
	}
	id = b.free("e-roof")
	for i := range corners {
		p := b.free("p-" + id[2:] + "-" + strconv.Itoa(i+1))
		ids = append(ids, p)
		push("points", fields("id", p, "kind", "roof"))
	}
	planes := nodes()
	for i, corners := range roofPlanes(shape, ids) {
		planes.Items = append(planes.Items, fields("id", strconv.Itoa(i+1), "points", corners))
	}
	name, german := roofName(shape)
	roof := fields("id", id, "name", name, "names", fields("de", german), "type", roofType)
	if side == RoofInside {
		roof.Set("corners", canon.NewString(side))
	}
	roof.Set("planes", planes)
	roof.Set("props", fields(roofChoice, choice))
	push("elements", roof)
	return id, ids, nil
}

// reach lets the outer walls of the storeys under the roof go up to it, and the ceilings that it cuts follow it. A wall
// or a ceiling that somebody has described otherwise stays. Below another storey a wall goes up only where it stands
// free. Walls of a storey that the roof lay over before, and does not any more, end at their storey again, unless somebody
// else has raised them. before is the storey whose outline it covered; raised are the walls that the form has raised, and
// what comes back are those that it has raised now.
func (b *roomBuilder) reach(storeys []string, rooms []cutRoom, before string, raised []string) (now []string, err error) {
	order, lowest := map[string]int{}, math.MaxInt
	for _, s := range b.now.result.Geometry.Storeys {
		if order[s.ID] = s.Order; s.ID == before {
			lowest = s.Order
		}
	}
	for _, s := range b.now.b.Storeys {
		under := slices.Contains(storeys, s.ID)
		if !under && order[s.ID] < lowest {
			continue
		}
		path, root, err := b.storeyFile(s.ID)
		if err != nil {
			return nil, err
		}
		b.root = root
		for _, w := range s.Walls {
			if !slices.ContainsFunc(w.Faces, func(f building.Face) bool { return f.Outline != "" }) {
				continue
			}
			switch {
			case under && w.Top == "":
				b.item("walls", w.ID).Set("top", canon.NewString("roof"))
				now = append(now, w.ID)
			case w.Top == "roof" && slices.Contains(raised, w.ID):
				if under {
					now = append(now, w.ID)
					continue
				}
				b.item("walls", w.ID).Delete("top")
			default:
				continue
			}
			b.dirty[path] = true
		}
		for _, r := range rooms {
			if r.Storey != s.ID {
				continue
			}
			if ceiling := b.item("rooms", r.ID).Get("ceiling"); text(ceiling, "surface") == "level" {
				ceiling.Set("surface", canon.NewString("roof"))
				b.dirty[path] = true
			}
		}
	}
	slices.Sort(now)
	return now, nil
}

// roofRows writes what somebody gave and the corners that follow from it. A row that says the same stays.
func (b *roomBuilder) roofRows(id string, ids []string, a *RoofArgs, plan *roofPlan, outline observation.Provenance, rows map[string][]*observation.Observation) {
	classes := []observation.Provenance{outline}
	doubt := statedSigma
	// what is not known any more, or was given in another way, is taken back by a remark
	var gone []*observation.Observation
	for _, name := range RoofValues {
		v, given := a.Values[name]
		if given {
			sigma := doubtOf(v.Source)
			if name == RoofPitch || name == RoofHipPitch {
				doubt, sigma = max(doubt, sigma), max(sigma/40, 1) // degrees
			}
			if name == RoofFall {
				doubt, sigma = max(doubt, sigma), max(sigma/200, 0.5) // percent
			}
			if name != RoofThickness || a.Heights != RoofInside { // the corners do not depend on it
				doubt = max(doubt, sigma)
				classes = append(classes, roofClass[v.Source])
			}
			same := false
			for _, o := range rows[name] {
				if o.Param == roofParam(name, a.Heights) && valueOf(o) == v {
					same = true
				} else {
					gone = append(gone, o)
				}
			}
			if !same {
				pairs := []any{"target", id, "param", roofParam(name, a.Heights), "value", v.Value, "sigma", sigma, "instrument", roofWriter, "source", v.Source}
				if n := len(gone); n > 0 && len(rows[name]) > 0 {
					pairs, gone = append(pairs, "supersedes", gone[n-1].ID), gone[:n-1]
				}
				b.say("dimension", pairs...)
			}
			continue
		}
		gone = append(gone, rows[name]...)
		if name == RoofOverhang || name == RoofSides && slices.Contains(roofShapes[a.Shape], name) { // the roof goes on, nobody has said how far
			classes = append(classes, observation.Assumed)
		}
		if name == RoofFall && a.Shape == RoofFlat || name == RoofHipPitch && a.Shape == RoofHip { // level in the model or as steep as the long sides, and nobody has said so
			classes, doubt = append(classes, observation.Assumed), max(doubt, doubtOf("assumption"))
		}
	}
	for _, o := range gone {
		b.say("note", "target", id, "note", "no longer given: "+o.Param, "supersedes", o.ID, "source", "statement")
	}
	source := map[observation.Provenance]string{observation.Survey: "survey", observation.Plan: "plan"}[observation.Weakest(classes...)]
	for i, p := range ids {
		q := plan.points[i]
		pairs := []any{"at", p, "value", &canon.Node{Kind: canon.List, Items: []*canon.Node{canon.NewNumber(q[0]), canon.NewNumber(q[1]), canon.NewNumber(q[2])}},
			"sigma", doubt, "instrument", roofWriter, "source", cmp.Or(source, "statement")}
		if x := rows[p]; len(x) > 0 {
			o := x[0]
			if slices.Equal(o.Value, observation.Value{q[0], q[1], q[2]}) && o.Source == cmp.Or(source, "statement") && o.Sigma == doubt {
				continue
			}
			pairs = append(pairs, "supersedes", o.ID)
		}
		b.say("coordinate", pairs...)
	}
}
