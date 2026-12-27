package planning

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	aroundFile    = "model/elements/around.yaml"
	neighbourType = "core:neighbour"
	mostAround    = 60
)

// Shade is a building or a tree next door. It is no part of the building and is counted nowhere.
type Shade struct {
	ID      string       `json:"id,omitempty" jsonschema:"one that is there and is changed: what is left out stays; empty: a new one"`
	Name    string       `json:"name,omitempty" jsonschema:"such as Garage next door; no names of people"`
	Beside  *Beside      `json:"beside,omitempty" jsonschema:"where it stands, from a side of the house"`
	Outline [][2]float64 `json:"outline,omitempty" jsonschema:"instead of beside, for a building: its corners, x and y in mm as read_model has them"`
	At      *[2]float64  `json:"at,omitempty" jsonschema:"instead of beside, for a tree: x and y in mm"`
	Crown   float64      `json:"crown,omitempty" jsonschema:"a tree, with the width of its crown in mm"`
	Height  *float64     `json:"height,omitempty" jsonschema:"needed for a new one: mm from the ground at the house to the ridge, the flat roof or the top of the tree"`
	Eaves   *float64     `json:"eaves,omitempty" jsonschema:"mm from the ground to where a pitched roof begins; left out: a flat roof"`
	Away    bool         `json:"away,omitempty" jsonschema:"the ridge runs away from the side of the house, or along the second side of the outline; else along it"`
	Clear   []string     `json:"clear,omitempty" jsonschema:"of one that is there: name, eaves (a flat roof then) or away to empty"`
}

// UnmarshalJSON takes a field that is given but empty for one to clear, which a missing field is not.
func (s *Shade) UnmarshalJSON(data []byte) error {
	type plain Shade
	if err := json.Unmarshal(data, (*plain)(s)); err != nil {
		return err
	}
	var given map[string]json.RawMessage
	if err := json.Unmarshal(data, &given); err != nil {
		return err
	}
	for _, x := range []struct {
		field string
		empty bool
	}{{"name", s.Name == ""}, {"eaves", s.Eaves == nil}, {"away", !s.Away}} {
		if _, there := given[x.field]; there && x.empty && !slices.Contains(s.Clear, x.field) {
			s.Clear = append(s.Clear, x.field)
		}
	}
	return nil
}

// kept fills what a change leaves out with what is there.
func (s Shade) kept(old *building.Element, sides []Side) (*Shade, error) {
	for _, field := range s.Clear {
		if !slices.Contains([]string{"name", "eaves", "away"}, field) {
			return nil, fault.New(fault.Usage, "clear", "only name, eaves and away can be emptied")
		}
	}
	was, clear := old.Shade, func(field string) bool { return slices.Contains(s.Clear, field) }
	place := besideOf(sides, was)
	if s.Beside != nil && place != nil && was.At == nil && s.Crown == 0 {
		b := *s.Beside
		if b.Width == 0 {
			b.Width = place.Width
		}
		if b.Depth == 0 {
			b.Depth = place.Depth
		}
		s.Beside = &b
	}
	if s.Beside == nil && s.At == nil && len(s.Outline) == 0 || s.Beside != nil && sameBeside(*s.Beside, place) {
		// the place stays as it is, to the millimetre
		s.Beside, s.At, s.Outline = nil, was.At, was.Outline
	}
	if s.Height == nil {
		s.Height = &was.Height
	}
	if was.At != nil && s.Crown == 0 && len(s.Outline) == 0 && (s.Beside == nil || s.Beside.Width == 0 && s.Beside.Depth == 0) {
		s.Crown = was.Crown // a tree that gets an outline or a width becomes a building
	}
	if s.Crown == 0 {
		if s.Eaves == nil && !clear("eaves") {
			s.Eaves = was.Eaves
		}
		if s.Eaves != nil && !clear("away") {
			s.Away = s.Away || was.Ridge == "second"
		}
	}
	return &s, nil
}

// Beside is a place beside the house, as a tape has it.
type Beside struct {
	Side     string  `json:"side" jsonschema:"letter of the side, as read_plan lists them under sides"`
	Start    float64 `json:"start" jsonschema:"mm along this side to where the thing begins, or to the middle of a tree, from its left corner for somebody who stands outside and looks at the house. Negative: it sticks out on the left"`
	Distance float64 `json:"distance" jsonschema:"mm from this side; 0: it touches the house"`
	Width    float64 `json:"width,omitempty" jsonschema:"mm along the side"`
	Depth    float64 `json:"depth,omitempty" jsonschema:"mm away from the house"`
}

// Sky is what has to be known about the place for the sun.
type Sky struct {
	Latitude  *float64 `json:"latitude,omitempty" jsonschema:"degrees, negative in the south. One decimal is enough and is all that is kept"`
	Facing    *Facing  `json:"facing,omitempty" jsonschema:"how north lies, from a compass"`
	North     *float64 `json:"north,omitempty" jsonschema:"instead of facing: degrees from the x axis of the building to north, counter-clockwise"`
	Estimated bool     `json:"estimated,omitempty" jsonschema:"true when north is only roughly known; every result then says so"`
}

// Facing says where a side of the house looks.
type Facing struct {
	Side    string  `json:"side" jsonschema:"letter of the side, as read_plan lists them under sides"`
	Degrees float64 `json:"degrees" jsonschema:"what a compass shows for somebody who stands at this side with the back to the house: 0 north, 90 east, 180 south, 270 west"`
}

// Side is a straight side of the house, seen from outside from its left corner to its right one.
type Side struct {
	Letter string     `json:"letter"`
	From   [2]float64 `json:"from"`
	To     [2]float64 `json:"to"`
	Length float64    `json:"length"` // mm
	Facing string     `json:"facing,omitempty"`
}

func (s Side) out() plane.P2 {
	d := plane.Unit(plane.P2(s.From), plane.P2(s.To))
	return plane.P2{d[1], -d[0]}
}

// Sides are the sides of the house around the storey on the ground.
func Sides(g *geometry.Geometry, lang string) []Side {
	ground := 0.0
	if q := g.Building.Ground; q != nil && q.Value != nil {
		ground = *q.Value
	}
	var ring plane.Ring
	for _, s := range g.Storeys { // from below
		if len(s.Outline) > 2 && (ring == nil || s.Elevation.Value != nil && *s.Elevation.Value < ground+1500) {
			ring = s.Outline
		}
	}
	sides := SidesOf(ring)
	if g.Building.North != nil {
		for i, s := range sides {
			out := s.out()
			turn := math.Mod(math.Round((*g.Building.North-math.Atan2(out[1], out[0])*180/math.Pi)*10)/10+720+22.5, 360)
			sides[i].Facing = i18n.T(lang, "faces "+geometry.Compass[int(turn/45)])
		}
	}
	return sides
}

// SidesOf are the straight sides of an outline with their letters.
func SidesOf(ring plane.Ring) []Side {
	if len(ring) == 0 {
		return []Side{}
	}
	if ring.DoubleArea() < 0 {
		ring = slices.Clone(ring)
		slices.Reverse(ring)
	}
	// begin at a real corner, then go on while the wall stays straight
	turns := func(a, b, c plane.P2) bool {
		return plane.Dist(a, b) > 1 && plane.Dist(b, c) > 1 && plane.Unit(a, b).Dot(plane.Unit(b, c)) < math.Cos(5*math.Pi/180)
	}
	var corners plane.Ring
	for i, p := range ring {
		if turns(ring[(i+len(ring)-1)%len(ring)], p, ring[(i+1)%len(ring)]) {
			corners = append(corners, p)
		}
	}
	result := []Side{}
	for i, p := range corners {
		q := corners[(i+1)%len(corners)]
		if plane.R1(plane.Dist(p, q)) < 500 || len(result) == 26 {
			continue
		}
		result = append(result, Side{Letter: string(rune('A' + len(result))), From: p, To: q, Length: math.Round(plane.Dist(p, q))})
	}
	return result
}

func (e *editor) side(letter string) (Side, error) {
	var known []string
	for _, s := range Sides(e.g, "") {
		if s.Letter == strings.ToUpper(strings.TrimSpace(letter)) {
			return s, nil
		}
		known = append(known, s.Letter)
	}
	return Side{}, fault.New(fault.Ref, "side", "the house has no side %s; it has %s", fmt.Sprintf("%.3s", letter), strings.Join(known, ", "))
}

func (e *editor) shade(s *Shade, done *Done) error {
	if err := e.checkName(s.Name); err != nil {
		return err
	}
	var object *canon.Node
	if s.ID != "" {
		old := e.b.Element(s.ID)
		if old == nil || old.Shade == nil {
			return fault.New(fault.Ref, s.ID, "there is no building or tree next door of this id")
		}
		var err error
		if _, object, err = e.findField(s.ID); err != nil {
			return err
		}
		if s, err = s.kept(old, Sides(e.g, "")); err != nil {
			return err
		}
	}
	tree := s.Crown != 0
	if tree && !(s.Crown > 0 && s.Crown <= 60_000) {
		return fault.New(fault.Usage, "crown", "a crown is up to 60 m wide")
	}
	if s.Height == nil || !(*s.Height >= 100 && *s.Height <= 300_000) || s.Eaves != nil && !(*s.Eaves >= 0 && *s.Eaves < *s.Height) {
		return fault.New(fault.Usage, "height", "a height lies between 0.1 and 300 m, and the eaves lie below the ridge")
	}
	// what does not go together is refused, or somebody believes that it counts
	b := s.Beside
	if b != nil && (len(s.Outline) > 0 || s.At != nil) {
		return fault.New(fault.Usage, "shade", "give either the side of the house it stands beside, or its place, not both")
	}
	if tree && (s.Eaves != nil || s.Away || b != nil && (b.Width != 0 || b.Depth != 0)) {
		return fault.New(fault.Usage, "shade", "a tree has a crown and a height, but no eaves, ridge, width or depth")
	}
	if s.Away && s.Eaves == nil {
		return fault.New(fault.Usage, "away", "only a pitched roof has a ridge: give the height of the eaves too")
	}
	outline, at := slices.Clone(s.Outline), s.At
	if b != nil {
		side, err := e.side(b.Side)
		if err != nil {
			return err
		}
		if !tree && !(b.Width > 0 && b.Depth > 0) {
			return fault.New(fault.Usage, "beside", "a place lies within 1000 m of the house, and a width is larger than 0")
		}
		along, out := plane.Unit(plane.P2(side.From), plane.P2(side.To)), side.out()
		place := func(a, b float64) [2]float64 { return plane.P2(side.From).Add(a, along).Add(b, out) }
		if tree {
			p := place(b.Start, b.Distance)
			at = &p
		} else {
			outline = [][2]float64{place(b.Start, b.Distance), place(b.Start+b.Width, b.Distance), place(b.Start+b.Width, b.Distance+b.Depth), place(b.Start, b.Distance+b.Depth)}
		}
	}
	if tree && (at == nil || len(s.Outline) > 0) || !tree && (at != nil || len(outline) < 3 || len(outline) > 40) {
		return fault.New(fault.Usage, "shade", "give an outline of 3 to 40 corners, or the side of the house it stands beside with its width and depth, or for a tree the width of its crown")
	}
	if at != nil {
		outline = [][2]float64{*at}
	}
	ring := plane.Ring{}
	for i, p := range outline {
		for k, v := range p {
			if !(math.Abs(v) <= 1_000_000) {
				return fault.New(fault.Usage, "shade", "a place lies within 1000 m of the house, and a width is larger than 0")
			}
			outline[i][k] = math.Round(v)
		}
		ring = append(ring, outline[i])
	}
	value := map[string]any{"height": math.Round(*s.Height)}
	kind := neighbourType
	if tree {
		kind = geometry.TreeType
		value["at"], value["crown"] = outline[0], math.Round(s.Crown)
	} else {
		if !ring.Simple() {
			return fault.New(fault.Usage, "outline", "the outline crosses itself")
		}
		value["outline"] = outline
		if s.Eaves != nil {
			if len(outline) != 4 {
				return fault.New(fault.Usage, "eaves", "a pitched roof needs four corners")
			}
			value["eaves"] = math.Round(*s.Eaves)
			value["ridge"] = map[bool]string{false: "first", true: "second"}[s.Away]
		}
	}
	if object != nil {
		node, err := canon.FromValue(value)
		if err != nil {
			return err
		}
		object.Set("type", canon.NewString(kind))
		object.Set("shade", node)
		old := e.b.Element(s.ID)
		if _, same := namesOf(old)[s.Name]; s.Name == "" && slices.Contains(s.Clear, "name") || s.Name != "" && !same { // a name that stays keeps its translations
			object.Delete("names")
			object.Delete("name")
			if s.Name != "" {
				object.Set("name", canon.NewString(s.Name))
			}
		}
		done.Created = []string{s.ID}
		return nil
	}
	all := 0
	for _, x := range e.b.Elements {
		if x.Shade != nil {
			all++
		}
	}
	if all >= mostAround {
		return fault.New(fault.Limit, "shade", "at most %d buildings and trees next door", mostAround)
	}
	id := e.next("e-plan-")
	element := map[string]any{"id": id, "type": kind, "shade": value}
	if s.Name != "" {
		element["name"] = s.Name
	}
	done.Created = []string{id}
	if err := e.begin(aroundFile); err != nil {
		return err
	}
	return e.push(aroundFile, "elements", element)
}

func namesOf(x *building.Element) map[string]bool {
	result := map[string]bool{}
	if x.Name != nil {
		result[*x.Name] = true
	}
	for _, name := range x.Names {
		result[name] = true
	}
	return result
}

// besideOf says where something next door stands in the words in which it is entered, or nil when it is not in line with
// any side of the house.
func besideOf(sides []Side, s *building.Shade) *Beside {
	var best *Beside
	nearest := math.Inf(1)
	for _, side := range sides {
		if side.Length == 0 {
			continue
		}
		along, out := plane.Unit(plane.P2(side.From), plane.P2(side.To)), side.out()
		in := func(p [2]float64) [2]float64 {
			d := plane.P2(p).Sub(plane.P2(side.From))
			return [2]float64{d.Dot(along), d.Dot(out)}
		}
		var b Beside
		var away float64
		if s.At != nil {
			at := in(*s.At)
			b = Beside{Side: side.Letter, Start: math.Round(at[0]), Distance: math.Round(at[1])}
			away = math.Hypot(at[1], max(0, -at[0], at[0]-side.Length)) // from the wall itself, not from its extension
			if at[1] < 0 {
				away += 1e6 // it stands behind this side
			}
		} else {
			if len(s.Outline) != 4 {
				return nil
			}
			p, q, r, o := in(s.Outline[0]), in(s.Outline[1]), in(s.Outline[2]), in(s.Outline[3])
			const little = 2.0 // mm: corners are rounded
			level := func(a, b float64) bool { return math.Abs(a-b) <= little }
			if !(q[0] > p[0] && r[1] > q[1] && level(p[1], q[1]) && level(r[1], o[1]) && level(p[0], o[0]) && level(q[0], r[0])) {
				continue
			}
			b = Beside{Side: side.Letter, Start: math.Round(p[0]), Distance: math.Round(p[1]), Width: math.Round(q[0] - p[0]), Depth: math.Round(o[1] - p[1])}
			away = math.Abs(p[1])
		}
		if best == nil || math.Round(away) < nearest {
			best, nearest = &b, math.Round(away)
		}
	}
	return best
}

func sameBeside(a Beside, b *Beside) bool {
	a.Side = strings.ToUpper(strings.TrimSpace(a.Side))
	return b != nil && a == *b
}

func (e *editor) sky(s *Sky) error {
	if s.Latitude == nil && s.North == nil && s.Facing == nil {
		return fault.New(fault.Usage, "sky", "give the latitude, north or both")
	}
	if s.North != nil && s.Facing != nil {
		return fault.New(fault.Usage, "sky", "give either north or the compass reading, not both")
	}
	if s.Estimated && s.North == nil && s.Facing == nil {
		return fault.New(fault.Usage, "sky", "only a direction can be roughly known: give the compass reading too")
	}
	if v := s.Latitude; v != nil {
		if !(math.Abs(*v) <= 66) {
			return fault.New(fault.Usage, "latitude", "a latitude lies between -66 and 66 degrees")
		}
		if err := e.about("latitude", math.Round(*v*10)/10, 0.1, false); err != nil {
			return err
		}
	}
	north := s.North
	if f := s.Facing; f != nil {
		side, err := e.side(f.Side)
		if err != nil {
			return err
		}
		if !(f.Degrees >= 0 && f.Degrees <= 360) {
			return fault.New(fault.Usage, "facing", "north lies between 0 and 360 degrees")
		}
		out := side.out()
		v := math.Atan2(out[1], out[0])*180/math.Pi + f.Degrees
		north = &v
	}
	if north == nil {
		return nil
	}
	if !(math.Abs(*north) <= 720) {
		return fault.New(fault.Usage, "north", "north lies between 0 and 360 degrees")
	}
	turned := math.Round(math.Mod(*north+720, 360)*10) / 10
	return e.about("north", turned, 5, s.Estimated)
}

// about records a number of the building as a whole and takes the place of the one before.
func (e *editor) about(param string, value, sigma float64, estimated bool) error {
	row := map[string]any{"kind": "dimension", "target": e.b.Info.ID, "param": param, "value": value, "sigma": sigma, "source": "survey"}
	if estimated {
		row["source"], row["sigma"] = "assumption", 3*sigma
	}
	for _, o := range e.b.Observations {
		if string(o.Kind) == "dimension" && o.Target.ID == e.b.Info.ID && o.Param == param {
			row["supersedes"] = o.ID
		}
	}
	return e.observe(row)
}

// Next is a building or a tree next door, in a list.
type Next struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Tree   bool    `json:"tree,omitempty"`
	Height float64 `json:"height"` // mm
	// Unnamed is true when Name is only what it is.
	Unnamed bool     `json:"unnamed,omitempty"`
	Crown   float64  `json:"crown,omitempty"` // of a tree
	Eaves   *float64 `json:"eaves,omitempty"`
	Away    bool     `json:"away,omitempty"`   // the ridge runs along the second side of the outline
	Beside  *Beside  `json:"beside,omitempty"` // left out when it is not in line with a side of the house
}

func around(b *building.Building, sides []Side, lang string) []Next {
	result := []Next{}
	for _, x := range b.Elements {
		if x.Shade == nil || x.State == building.Removed {
			continue
		}
		result = append(result, Next{ID: x.ID, Name: nameOf(b, x.ID, lang), Tree: x.Shade.At != nil, Height: x.Shade.Height,
			Unnamed: x.Names[i18n.Language(lang)] == "" && value(x.Name) == "", Crown: x.Shade.Crown, Eaves: x.Shade.Eaves,
			Away: x.Shade.Ridge == "second", Beside: besideOf(sides, x.Shade)})
	}
	return result
}
