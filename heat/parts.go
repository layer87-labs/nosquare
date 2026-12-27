package heat

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Part is a piece of the envelope: what lies between a heated room and something that may be colder.
type Part struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	Kind      string   `json:"kind"`
	Object    string   `json:"object"` // what a U-value is given for
	Room      string   `json:"room"`   // the heated room
	Beside    string   `json:"beside,omitempty"`
	Storey    string   `json:"storey"`
	Side      string   `json:"side,omitempty"`
	Direction *float64 `json:"direction_deg,omitempty"` // of the outside, counter-clockwise from the x axis
	// Other is what is on the other side. Said: a person has said so; else it follows from the model.
	Other string `json:"other"`
	Said  bool   `json:"other_said,omitempty"`
	// Assumed: taken to be outside because there is a window or a door in this side of the house.
	Assumed   bool                   `json:"other_assumed,omitempty"`
	assumable bool                   // or would be, if nobody had said anything
	Area      float64                `json:"area"` // m²
	Basis     observation.Provenance `json:"basis"`
	U         *U                     `json:"u,omitempty"` // nil: not known
	// Conductivity names the materials that are missing for a U-value from the layers.
	Conductivity []string `json:"conductivity_missing,omitempty"`
	air          bool     // a layer of air is recorded in it
	// of roofs, floors and ceilings: solid has no rafters or beams according to its layers, filled has something everywhere
	// between them. free is how high they are where nothing is recorded between them, in mm; nil when nobody knows.
	solid, filled bool
	free          *float64
	thick         *float64 // of a floor or ceiling with everything on both sides, in mm; nil when nobody knows
	Why           string   `json:"-"` // there is none from the layers, NoFilling or NoAir
	Loss
	// Missing says what it takes to compute the loss: other, u_value, or the name of a temperature.
	Missing []string `json:"missing,omitempty"`
	// Inside and Beyond are the temperatures on both sides, as far as they are known.
	Inside *float64 `json:"inside,omitempty"`
	Beyond *float64 `json:"beyond_temperature,omitempty"`
}

// Group is what people see as one thing: the outer wall of a side of the house, the windows in it, a slope of the roof.
type Group struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	Side   string   `json:"side,omitempty"`
	Facing string   `json:"facing,omitempty"`
	Other  string   `json:"other"`
	Beyond string   `json:"beyond"` // the same in words
	Object []string `json:"objects"`
	U      *U       `json:"u,omitempty"` // from the best to the worst of its parts
	// WithoutU is the area of which nobody knows the U-value.
	WithoutU float64 `json:"without_u,omitempty"`
	// Conductivity names the materials that are missing for a U-value from the layers, as they are recorded.
	Conductivity []string `json:"conductivity_missing,omitempty"`
	// Open: the model does not know for sure what is on the other side, so a person can say it.
	Open bool `json:"other_can_be_said,omitempty"`
	Said bool `json:"other_said,omitempty"` // and somebody has
	// Assumed: outside because there is a window or a door in this side of the house.
	Assumed bool `json:"other_assumed,omitempty"`
	// Assumable: it is, or would be if nobody had said anything.
	Assumable bool `json:"other_can_be_assumed,omitempty"`
	Sum
}

// Room is a room with what is known about its heating.
type Room struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Storey      string   `json:"storey"`
	Heated      *bool    `json:"heated"` // nil: nobody has said
	Area        float64  `json:"floor_area"`
	Temperature *float64 `json:"temperature,omitempty"` // of this room alone
	Sum
}

// Envelope is the skin of the heated rooms.
type Envelope struct {
	Rooms  []Room  `json:"rooms"`
	Groups []Group `json:"groups"`
	Parts  []Part  `json:"parts"`
	// Unsaid are rooms of which nobody has said whether they are heated. Their own walls are in no sum.
	Unsaid []string `json:"unsaid,omitempty"`
	// Unrecorded is the surface at places for which no room is recorded, in m².
	Unrecorded float64 `json:"unrecorded,omitempty"`
	Gaps       []Gap   `json:"gaps,omitempty"`
	// Gone are entries for things that are no longer in the model. They count for nothing.
	Gone []string `json:"gone,omitempty"`

	Total Sum `json:"total"`
	// Partial: most of the area through which something can go has no figure, or whole rooms are not in it. The total is then not
	// that of the house.
	Partial bool `json:"partial,omitempty"`
	// Lacking names whole rooms and storeys that are in no figure, in a sentence that belongs beside each of them. The texts of
	// Total and of the whole house in Plan name them as well.
	Lacking string `json:"lacking,omitempty"`
	// Needs are the temperatures that matter for this house and that nobody has said.
	Needs []string `json:"needs,omitempty"`
	Note  string   `json:"note"`

	incomplete string // that parts of the building are missing
	Day        string `json:"day"` // what a figure for one day does not say
	// Plan compares the house with the one after the planned measures; nil without any.
	Plan *Plan `json:"plan,omitempty"`

	known     map[string]bool // everything a person can say something about
	assumable map[string]bool // walls that count as looking outside unless somebody says something else

	without    []string          // the names in Lacking
	uncomputed func(string) bool // see Uncomputed
}

// Known reports whether an object is a part of the house that something can be said about.
func (e *Envelope) Known(object string) bool { return e.known[object] }

// Uncomputed reports whether an object is in the model and may be missing here only because something could not be computed.
func (e *Envelope) Uncomputed(object string) bool { return e.uncomputed(object) }

// Assumable reports whether a wall counts as looking outside unless somebody says something else.
func (e *Envelope) Assumable(object string) bool { return e.assumable[object] }

// Skin finds the envelope of the heated rooms and measures it. Areas are those of the outside of the house.
func Skin(ctx context.Context, b *building.Building, g *geometry.Geometry, lang string) (*Envelope, error) {
	c, err := Cut(ctx, b, g)
	if err != nil {
		return nil, err
	}
	return c.Skin(b, g, lang), nil
}

// Surface is that of all rooms, cut into pieces. It follows from the geometry alone and takes most of the time, so it is worth
// keeping while only what people have said about heat changes.
type Surface struct {
	faces []face
	gaps  []Gap
	// Defects are the panics that cost a room, for the log.
	Defects []*fault.Panic
}

// Cut finds the surface of all rooms.
func Cut(ctx context.Context, b *building.Building, g *geometry.Geometry) (*Surface, error) {
	return faces(ctx, b, g)
}

// Rooms is what can be said without the surface: which rooms are heated.
func Rooms(b *building.Building, g *geometry.Geometry, lang string) *Envelope {
	e := (&Surface{}).Skin(b, g, lang)
	e.Gone, e.Plan = nil, nil // without the surface nobody knows
	return e
}

// Skin is the envelope of the rooms that are heated according to b. g has to be the geometry the surface was cut from.
func (c *Surface) Skin(b *building.Building, g *geometry.Geometry, lang string) *Envelope {
	all, gaps := c.faces, c.gaps
	said := b.Heat.Clone()
	e := &Envelope{Rooms: []Room{}, Groups: []Group{}, Parts: []Part{}, Gaps: slices.Clone(gaps), known: map[string]bool{}, assumable: map[string]bool{}, incomplete: g.Incomplete(lang)}
	heated, own := map[string]*bool{}, map[string]*float64{}
	for _, r := range said.Rooms {
		heated[r.Room], own[r.Room] = &r.Heated, r.Temperature
	}
	rooms := map[string]bool{}
	for _, r := range g.Rooms {
		if r.State == building.Removed || b.Registry.Outdoor(r.Type) {
			continue
		}
		rooms[r.ID] = true
		area := 0.0
		if r.Area.Value != nil {
			area = *r.Area.Value
		}
		e.Rooms = append(e.Rooms, Room{ID: r.ID, Name: named(r.Named, r.ID, lang), Storey: r.Storey, Heated: heated[r.ID], Area: area, Temperature: own[r.ID]})
		if heated[r.ID] == nil {
			e.Unsaid = append(e.Unsaid, r.ID)
		}
	}
	beyond := map[string]string{}
	for _, x := range said.Beyond {
		beyond[x.Object] = x.Is
	}
	seen := map[string]bool{} // sides of the house with a window or a door
	for _, f := range all {
		if !f.paired && (f.kind == Window || f.kind == Door) {
			seen[f.side] = true
		}
		e.known[f.object] = true
		if f.besideObject != "" {
			e.known[f.besideObject] = true
		}
	}
	for _, f := range all {
		if !f.paired && f.kind == Wall && f.other == "" && seen[f.side] {
			e.assumable[f.object] = true
		}
	}
	basis := bases(g)
	unrecorded := 0.0
	for _, f := range all {
		one, two := heated[f.room], heated[f.beside]
		if !f.paired {
			if f.room == "" {
				unrecorded += f.area
			}
			if one == nil || !*one {
				continue
			}
			p := part(f)
			p.assumable = f.kind == Wall && f.other == "" && seen[f.side]
			switch is := beyond[f.object]; {
			case f.kind == Window || f.kind == Door || f.kind == RoofWindow || f.kind == Step && f.other == Outside:
				p.Other = Outside
			case f.kind == Wall && f.other == Ground:
			case is != "":
				p.Other, p.Said = is, true
			case f.other != "":
			case p.assumable:
				p.Other, p.Assumed = Outside, true
			default:
				p.Other = Unknown
			}
			p.Basis = basis.of(p)
			e.Parts = append(e.Parts, p)
			continue
		}
		warm, warmBeside := one != nil && *one, two != nil && *two
		if warm == warmBeside {
			continue
		}
		p, cold := part(f), two
		if warmBeside {
			p.Room, p.Beside, p.Object, cold = f.beside, f.room, f.besideObject, one
			if f.kind == Ceiling {
				p.Kind = Floor
			}
		}
		if p.Other = Unheated; cold == nil {
			p.Other = Unknown
		}
		p.Basis = basis.of(p)
		e.Parts = append(e.Parts, p)
	}
	e.Unrecorded = plane.Round(unrecorded, 2)
	for i := range e.Parts {
		p := &e.Parts[i]
		p.Area = plane.Round(p.Area, 2)
		p.ID = p.Object + "@" + p.Room
		if p.Beside != "" {
			p.ID += "@" + p.Beside
		} else if p.Kind == Wall && p.Other == Ground {
			p.ID += "@ground"
		}
	}
	e.Parts = slices.DeleteFunc(e.Parts, func(p Part) bool { return p.Area == 0 })
	values := newValuer(b, g, lang)
	for i := range e.Parts {
		e.Parts[i].U, e.Parts[i].Conductivity, e.Parts[i].Why = values.of(&e.Parts[i])
		e.Parts[i].air = values.air(&e.Parts[i])
		values.describe(&e.Parts[i])
	}
	if said.Temperatures == nil {
		said.Temperatures = &building.Temperatures{}
	}
	e.nameGaps(g, lang)
	e.lack(b, g, lang)
	e.lose(said.Temperatures, own)
	e.group(g, lang)
	e.plan(values, g, said.Measures, lang)
	e.sum(lang)
	for _, r := range said.Rooms {
		if !rooms[r.Room] && !e.Uncomputed(r.Room) {
			e.Gone = append(e.Gone, r.Room)
		}
	}
	gone := func(object string) {
		if !e.known[object] && !e.Uncomputed(object) && !slices.Contains(e.Gone, object) {
			e.Gone = append(e.Gone, object)
		}
	}
	for _, x := range said.Beyond {
		gone(x.Object)
	}
	for _, x := range said.Values {
		for _, o := range x.Objects {
			gone(o)
		}
	}
	for _, x := range said.Measures {
		for _, o := range x.Objects {
			gone(o)
		}
	}
	return e
}

func (e *Envelope) nameGaps(g *geometry.Geometry, lang string) {
	names := map[string]string{}
	for _, s := range g.Storeys {
		names[s.ID] = named(s.Named, s.ID, lang)
	}
	for _, r := range g.Rooms {
		names[r.ID] = named(r.Named, r.ID, lang)
	}
	for _, x := range g.Elements {
		names[x.ID] = named(x.Named, x.ID, lang)
	}
	for i := range e.Gaps {
		x := &e.Gaps[i]
		switch x.Name = cmp.Or(names[x.Object], x.Object); x.Why {
		case "elevation":
			x.Text = i18n.T(lang, "%s: the height is not known, so it is not in the areas.", x.Name)
		case "rooms":
			x.Text = i18n.T(lang, "%s: no room with a known height is recorded there, so it is not in the areas.", x.Name)
		case "floor":
			x.Text = i18n.T(lang, "%s: the floor lies higher or lower than the others of its storey. The areas do not show that.", x.Name)
		case "lost":
			x.Text = i18n.T(lang, "%s: could not be computed, so it is not in the areas. What lies beside it can count for too much or too little.", x.Name)
		case "lost_window":
			x.Text = i18n.T(lang, "%s: could not be computed, so its area counts as roof.", x.Name)
		default:
			x.Text = i18n.T(lang, "%s: the shape is not known, so it is not in the areas.", x.Name)
		}
	}
}

// lack finds the whole rooms and storeys that are in no figure. What nobody has measured counts only while it may be heated.
func (e *Envelope) lack(b *building.Building, g *geometry.Geometry, lang string) {
	name := func(text string) {
		if !slices.Contains(e.without, text) {
			e.without = append(e.without, text)
		}
	}
	lossy := slices.ContainsFunc(g.Broken, func(x *geometry.Broken) bool { return !x.OnlyLook() })
	for _, x := range e.Gaps {
		switch x.Why {
		case "lost":
			name(x.Name)
			lossy = true
		case "lost_window":
			lossy = true
		case "room", "elevation", "outline":
			if slices.ContainsFunc(e.Rooms, func(r Room) bool {
				return (r.ID == x.Object || r.Storey == x.Object) && (r.Heated == nil || *r.Heated)
			}) {
				name(x.Name)
			}
		}
	}
	for _, x := range g.Broken {
		if (x.Rule == geometry.NotComputed || x.Rule == geometry.GoneWith) && (b.Room(x.ID) != nil || b.Storey(x.ID) != nil) {
			name(named(x.Named, x.ID, lang))
		}
	}
	e.uncomputed = func(object string) bool {
		if !lossy || e.known[object] {
			return false
		}
		id, _, _ := strings.Cut(object, "/") // a floor, a side of a roof or of a storey
		_, category := b.Kind(id)
		return category != ""
	}
	if len(e.without) > 0 {
		e.Lacking = i18n.T(lang, "Not in the figures, because it could not be computed or its dimensions are missing: %s.", few(e.without, lang))
	}
}

// few names some and counts the others.
func few(names []string, lang string) string {
	const most = 4
	if len(names) > most {
		names = append(slices.Clone(names[:most-1]), i18n.T(lang, "%d more", len(names)-most+1))
	}
	return strings.Join(names, ", ")
}

func named(n building.Named, id, lang string) string {
	name := n.Names[i18n.Language(lang)]
	if name == "" && n.Name != nil {
		name = *n.Name
	}
	return cmp.Or(name, id)
}

func part(f face) Part {
	return Part{Kind: f.kind, Object: f.object, Room: f.room, Beside: f.beside, Storey: f.storey, Side: f.side, Direction: f.direction, Other: f.other, Area: f.area}
}

// provenances say how the measures of the parts are known.
type provenances map[string]observation.Provenance

func bases(g *geometry.Geometry) provenances {
	r := provenances{}
	add := func(id string, p observation.Provenance, determined bool) {
		if !determined {
			p = observation.Assumed
		}
		r[id] = p
	}
	for _, x := range g.Rooms {
		add(x.ID, x.Provenance, x.Determined)
	}
	for _, x := range g.Walls {
		add(x.ID, x.Provenance, x.Determined)
	}
	for _, x := range g.Openings {
		add(x.ID, observation.Weakest(x.Width.Provenance, x.Height.Provenance), x.Width.Determined && x.Height.Determined)
	}
	for _, x := range g.Roofs {
		add(x.ID, x.Provenance, x.Determined)
	}
	for _, x := range g.Elements {
		if x.On != nil {
			add(x.ID, x.SizeProvenance, true)
		}
	}
	return r
}

func (r provenances) of(p Part) observation.Provenance {
	object, _, _ := strings.Cut(p.Object, "/")
	switch p.Kind {
	case Window, Door, RoofWindow:
		return cmp.Or(r[object], observation.Assumed)
	case RoofPart:
		return observation.Weakest(cmp.Or(r[object], observation.Assumed), cmp.Or(r[p.Room], observation.Assumed))
	case Wall, InnerWall:
		if known, ok := r[object]; ok {
			return known
		}
	}
	return cmp.Or(r[p.Room], observation.Assumed)
}

// group gathers the parts that people see as one thing, in the order in which one walks around and through the house.
func (e *Envelope) group(g *geometry.Geometry, lang string) {
	index := map[string]int{}
	order := []string{Wall, Window, Door, RoofPart, RoofWindow, Step, Ceiling, Floor, InnerWall, ShutterBox}
	sorted := slices.Clone(e.Parts)
	slices.SortStableFunc(sorted, func(a, b Part) int {
		return cmp.Or(cmp.Compare(slices.Index(order, a.Kind), slices.Index(order, b.Kind)), cmp.Compare(a.Side, b.Side))
	})
	slopes := 0
	of := map[string]string{}
	for _, p := range sorted {
		id := p.Kind
		switch p.Kind {
		case Wall, Window, Door:
			if p.Other != Ground {
				id += "/" + p.Side
			}
		case RoofPart:
			id = p.Object
		}
		if p.Kind != Window && p.Kind != Door && p.Kind != RoofWindow && p.Kind != RoofPart {
			id += "/" + p.Other
		}
		i, ok := index[id]
		if !ok {
			i = len(e.Groups)
			index[id] = i
			if p.Kind == Wall && p.Other == Ground {
				p.Side, p.Direction = "", nil
			}
			x := Group{ID: id, Kind: p.Kind, Side: p.Side, Other: p.Other, Beyond: BeyondText(p.Other, lang), Assumed: p.Assumed}
			if p.Assumed {
				x.Beyond = i18n.T(lang, "outside air, assumed")
			}
			if p.Direction != nil {
				x.Facing = facing(g, *p.Direction, lang)
			}
			if p.Kind == RoofPart {
				slopes++
			}
			x.Name = groupName(x, slopes, lang)
			e.Groups = append(e.Groups, x)
		}
		x := &e.Groups[i]
		if p.Beside == "" && (p.Kind == Ceiling || p.Kind == Floor || p.Kind == Wall && (p.Other != Ground || p.Said)) {
			x.Open, x.Said = true, x.Said || p.Said
		}
		x.Assumable = x.Assumable || p.assumable
		x.add(&p)
		x.addU(&p, lang)
		for _, m := range p.Conductivity {
			if !slices.Contains(x.Conductivity, m) {
				x.Conductivity = append(x.Conductivity, m)
			}
		}
		if !slices.Contains(x.Object, p.Object) {
			x.Object = append(x.Object, p.Object)
		}
		of[p.ID] = id
	}
	for i := range e.Parts {
		e.Parts[i].Group = of[e.Parts[i].ID]
	}
	for i := range e.Groups {
		e.Groups[i].finish(lang)
		e.Groups[i].WithoutU = plane.Round(e.Groups[i].WithoutU, 2)
	}
}

func (x *Group) addU(p *Part, lang string) {
	switch {
	case p.U == nil:
		x.WithoutU += p.Area
	case x.U == nil:
		u := *p.U
		x.U = &u
	default:
		if x.U.Text != p.U.Text {
			x.U.Text = i18n.T(lang, "from several sources")
		}
		if x.U.Source != p.U.Source {
			x.U.Source = ""
		}
		x.U.Low, x.U.High, x.U.Estimated = min(x.U.Low, p.U.Low), max(x.U.High, p.U.High), x.U.Estimated || p.U.Estimated
	}
}

func groupName(x Group, number int, lang string) string {
	name := KindText(x.Kind, lang)
	switch {
	case x.Kind == Ceiling && (x.Other == Loft || x.Other == Outside):
		return i18n.T(lang, "Top ceiling")
	case x.Kind == Floor && x.Other == Ground:
		return i18n.T(lang, "Floor on the ground")
	case x.Kind == Wall && x.Other == Ground:
		return i18n.T(lang, "Wall in the ground")
	case x.Kind == RoofPart && x.Facing != "":
		return i18n.T(lang, "%s to the %s", name, x.Facing)
	case x.Kind == RoofPart:
		return i18n.T(lang, "%s, part %d", name, number)
	case x.Side != "" && x.Facing != "":
		return i18n.T(lang, "%s, side %s (%s)", name, x.Side, x.Facing)
	case x.Side != "":
		return i18n.T(lang, "%s, side %s", name, x.Side)
	}
	return name
}

// facing is the direction of the compass, or empty while nobody knows where north is.
func facing(g *geometry.Geometry, direction float64, lang string) string {
	if g.Building.North == nil {
		return ""
	}
	turn := math.Mod(math.Round((*g.Building.North-direction)*10)/10+720+22.5, 360)
	return [...]string{i18n.T(lang, "north"), i18n.T(lang, "north-east"), i18n.T(lang, "east"), i18n.T(lang, "south-east"),
		i18n.T(lang, "south"), i18n.T(lang, "south-west"), i18n.T(lang, "west"), i18n.T(lang, "north-west")}[int(turn/45)]
}

// KindText names a kind of part.
func KindText(kind, lang string) string {
	switch kind {
	case Wall:
		return i18n.T(lang, "Outer wall")
	case InnerWall:
		return i18n.T(lang, "Wall to rooms without heating")
	case Window:
		return i18n.T(lang, "Windows")
	case Door:
		return i18n.T(lang, "Doors")
	case RoofPart:
		return i18n.T(lang, "Roof")
	case RoofWindow:
		return i18n.T(lang, "Roof windows")
	case Ceiling:
		return i18n.T(lang, "Ceiling")
	case Floor:
		return i18n.T(lang, "Floor")
	case Step:
		return i18n.T(lang, "Sides of dormers and steps")
	case ShutterBox:
		return i18n.T(lang, "Shutter boxes")
	}
	return kind
}

// BeyondText names what is on the other side.
func BeyondText(other, lang string) string {
	switch other {
	case Outside:
		return i18n.T(lang, "outside air")
	case Ground:
		return i18n.T(lang, "ground")
	case Loft:
		return i18n.T(lang, "loft without heating")
	case Unheated:
		return i18n.T(lang, "unheated room")
	case NeighbourHeated:
		return i18n.T(lang, "neighbour, heated")
	case NeighbourUnheated:
		return i18n.T(lang, "neighbour, not heated")
	}
	return i18n.T(lang, "not known")
}
