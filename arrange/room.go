// Package arrange looks at the furniture of one room: where every piece stands, what is in the way of what, and a
// picture of it. It judges no taste, and nothing from a size that nobody knows.
package arrange

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
)

// Room is a room with what stands in it. Places are in mm from the lower left of the plan, x to the right and y up.
type Room struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Height   float64      `json:"highest_ceiling,omitempty"` // above the floor; 0: not known
	Lowest   float64      `json:"lowest_ceiling,omitempty"`  // the same without a slope
	Corners  []Corner     `json:"corners"`
	Openings []Opening    `json:"openings"`
	Fixed    []Fixed      `json:"fixed"`
	Pieces   []Piece      `json:"pieces"`
	Gone     []TakenPiece `json:"taken_out,omitempty"` // of this room, measured and marked as gone

	frame   frame
	ring    plane.Ring
	floor   float64
	facets  [][]plane.P3
	ceiling *plane.Surface // nil: not known
	walls   []plane.Ring
	lang    string
	found   []check.Finding
}

// Corner is numbered as on the measuring sheets.
type Corner struct {
	Corner string  `json:"corner"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

// Opening is a door, a window or a passage.
type Opening struct {
	ID     string     `json:"id"`
	Kind   string     `json:"kind"`
	Name   string     `json:"name"`
	From   [2]float64 `json:"from"`
	To     [2]float64 `json:"to"`
	Sill   float64    `json:"sill"`
	Top    float64    `json:"top"`
	Opens  string     `json:"opens,omitempty"` // into_room, away or unknown; empty for a passage
	a, b   plane.P2   // in the building, seen from inside
	inward plane.P2
	low    float64
	high   float64
	outer  [2]plane.P2
	leaves [][3]plane.P2 // hinge, closed, open; only those that open into this room
}

// Fixed is something that is no furniture: a radiator, a socket, a chimney.
type Fixed struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`
	Name   string  `json:"name"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Height float64 `json:"height"` // of its middle above the floor
	node   *geometry.Node
	known  bool // whether its size is one that somebody gave
	solids []geometry.Solid
	hull   plane.Ring
	low    float64
	high   float64
}

// Piece is a free object. A size that nobody knows is missing.
type Piece struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Template string            `json:"template"`
	X        float64           `json:"x"` // of its middle
	Y        float64           `json:"y"`
	Turn     float64           `json:"turn"` // degrees counter-clockwise; 0: its back is towards the lower edge of the plan
	Above    float64           `json:"above,omitempty"`
	Width    float64           `json:"width,omitempty"`
	Depth    float64           `json:"depth,omitempty"`
	Height   float64           `json:"height,omitempty"`
	Sizes    map[string]string `json:"sizes"` // where each one comes from: measured, plan, told, estimated or unknown
	Planned  bool              `json:"planned,omitempty"`

	box    [3]float64 // as drawn
	parts  []painted
	hull   plane.Ring
	low    float64
	high   float64
	corner [4]plane.P2
	number string // at the end of its name, to tell it from others
}

type painted struct {
	geometry.Solid
	color string
	hull  plane.Ring
}

// TakenPiece is one that used to stand in the room.
type TakenPiece struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Template string `json:"template"`
	box      [3]float64
}

// Depth is how deep a piece of this room is drawn, also one that is taken out; 0 when there is no such piece.
func (r *Room) Depth(id string) float64 {
	for _, p := range r.Pieces {
		if p.ID == id {
			return p.box[1]
		}
	}
	for _, p := range r.Gone {
		if p.ID == id {
			return p.box[1]
		}
	}
	return 0
}

// frame lies along the longest wall of a room, so that a crooked house does not make every number crooked. It is turned
// by less than 45 degrees against the other drawings.
type frame struct{ origin, u plane.P2 }

func (f frame) to(p plane.P2) plane.P2 {
	d := p.Sub(f.origin)
	return plane.P2{d.Dot(f.u), d.Dot(plane.Left(f.u))}
}

func (f frame) from(p plane.P2) plane.P2 { return f.origin.Add(p[0], f.u).Add(p[1], plane.Left(f.u)) }

func frameOf(ring plane.Ring) frame {
	u, longest := plane.P2{1, 0}, 0.0
	for i, p := range ring {
		q := ring[(i+1)%len(ring)]
		if length := plane.R1(plane.Dist(p, q)); length > longest+1 {
			u, longest = plane.Unit(p, q), length
		}
	}
	for range 3 { // the nearest to the x axis of its four directions
		if u[0] < math.Sqrt2/2-1e-9 {
			u = plane.Left(u)
		}
	}
	u = plane.P2{plane.Round(u[0], 6), plane.Round(u[1], 6)}
	f := frame{u: u}
	low := plane.P2{math.Inf(1), math.Inf(1)}
	for _, p := range ring {
		at := f.to(p)
		low = plane.P2{min(low[0], at[0]), min(low[1], at[1])}
	}
	f.origin = f.from(low)
	return f
}

// Of describes a room. marks are the numbers of its corners by point; found is what check says about the building.
func Of(b *building.Building, g *geometry.Geometry, id string, marks map[string]string, found []check.Finding, lang string) (*Room, error) {
	i := slices.IndexFunc(g.Rooms, func(r *geometry.Room) bool { return r.ID == id && r.State != building.Removed })
	if i < 0 {
		return nil, fault.New(fault.Ref, id, "no such room")
	}
	source := g.Rooms[i]
	r := &Room{ID: id, Name: named(source.Names, source.Name, id, lang), lang: lang, ring: source.Polygon, found: found,
		Corners: []Corner{}, Openings: []Opening{}, Fixed: []Fixed{}, Pieces: []Piece{}}
	if len(r.ring) < 3 {
		return nil, fault.New(fault.Usage, id, "the corners of %s are not known yet, so nothing can be placed; measure it first", r.Name)
	}
	r.frame = frameOf(r.ring)
	if source.Floor != nil && len(source.Floor.Facets) > 0 {
		r.facets, r.floor = source.Floor.Facets, math.Inf(1)
		for _, f := range r.facets {
			for _, p := range f {
				r.floor = min(r.floor, p[2])
			}
		}
	}
	// A room that is open to the storey above has only a usual height there.
	if source.ClearHeight.Determined && source.Ceiling != nil && len(source.Ceiling.Facets) > 0 && len(r.facets) > 0 {
		r.Height, r.Lowest = math.Round(source.ClearHeight.Max), math.Round(source.ClearHeight.Min)
		r.ceiling = underLining(source, plane.NewSurface(r.facets))
	}
	for _, p := range g.Points {
		if mark := marks[p.ID]; mark != "" && !strings.ContainsFunc(mark, unicode.IsLetter) && p.X != nil && p.Y != nil {
			at := r.frame.to(plane.P2{*p.X, *p.Y})
			r.Corners = append(r.Corners, Corner{mark, math.Round(at[0]), math.Round(at[1])})
		}
	}
	slices.SortFunc(r.Corners, func(a, b Corner) int { return cmp.Or(len(a.Corner)-len(b.Corner), strings.Compare(a.Corner, b.Corner)) })
	r.openings(g)
	for _, w := range g.Walls {
		if w.State != building.Removed && slices.ContainsFunc(w.Faces, func(f geometry.WallFace) bool { return f.Room != nil && *f.Room == id }) {
			r.walls = append(r.walls, w.Footprint...)
		}
	}
	r.fixtures(b, g)
	r.furniture(b, g)
	r.tellApart()
	return r, nil
}

// underLining is the ceiling that a person sees: the clear height ends below what hangs from it, the surface does not.
func underLining(room *geometry.Room, floor *plane.Surface) *plane.Surface {
	highest := math.Inf(-1)
	for _, f := range room.Ceiling.Facets {
		for _, p := range f {
			highest = max(highest, p[2]-floor.Z(p.Plan()))
		}
	}
	drop := highest - room.ClearHeight.Max
	if drop < 1 {
		return plane.NewSurface(room.Ceiling.Facets)
	}
	facets := make([][]plane.P3, len(room.Ceiling.Facets))
	for i, f := range room.Ceiling.Facets {
		for _, p := range f {
			facets[i] = append(facets[i], p.Plan().At(p[2]-drop))
		}
	}
	return plane.NewSurface(facets)
}

func named(names map[string]string, name *string, or, lang string) string {
	if n := names[i18n.Language(lang)]; n != "" {
		return n
	}
	if name != nil && *name != "" {
		return *name
	}
	return or
}

func (r *Room) t(format string, args ...any) string { return i18n.T(r.lang, format, args...) }

// Centimetres writes a length in mm for people.
func (r *Room) Centimetres(mm float64) string { return r.cm(mm) }

func (r *Room) cm(mm float64) string {
	text := strconv.FormatFloat(math.Round(mm)/10, 'f', -1, 64)
	if i18n.Language(r.lang) == "de" {
		text = strings.ReplaceAll(text, ".", ",")
	}
	return text
}

func (r *Room) openings(g *geometry.Geometry) {
	rooms := map[string]string{}
	for _, x := range g.Rooms {
		rooms[x.ID] = named(x.Names, x.Name, x.ID, r.lang)
	}
	for _, o := range g.Openings {
		if o.State == building.Removed {
			continue
		}
		for side, room := range o.Rooms {
			if room == nil || *room != r.ID {
				continue
			}
			quad, other := o.QuadInside, o.QuadOutside
			if side == 1 {
				quad, other = other, quad
			}
			x := Opening{ID: o.ID, Kind: "passage", a: quad[0].Plan(), b: quad[1].Plan(), low: quad[0][2], high: quad[3][2], outer: [2]plane.P2{other[0].Plan(), other[1].Plan()}}
			switch {
			case strings.Contains(o.Type, "window") || strings.Contains(o.Type, "skylight"):
				x.Kind = "window"
			case strings.Contains(o.Type, "door") || strings.Contains(o.Type, "gate"):
				x.Kind = "door"
			}
			if plane.Dist(x.a, x.b) < 1 {
				continue
			}
			x.inward = plane.Left(plane.Unit(x.a, x.b))
			if !r.ring.Contains(plane.Mid(x.a, x.b).Add(50, x.inward)) {
				x.inward = plane.P2{-x.inward[0], -x.inward[1]}
			}
			word := map[string]string{"window": r.t("Window"), "door": r.t("Door"), "passage": r.t("Passage")}[x.Kind]
			switch own, behind := named(o.Names, o.Name, "", r.lang), o.Rooms[1-side]; {
			case own != "" && strings.Contains(strings.ToLower(own), strings.ToLower(word)):
				x.Name = own
			case own != "":
				x.Name = word + " " + own
			case behind != nil && *behind != r.ID:
				x.Name = r.t("%s to %s", word, rooms[*behind])
			default:
				x.Name = word
			}
			for _, l := range draw.DoorLeaves(o) {
				if o.Swing != nil && *o.Swing == side {
					x.leaves = append(x.leaves, [3]plane.P2{l[0], l[1], l[2]})
				}
			}
			switch {
			case x.Kind == "passage" || o.Type == "core:sliding_door":
			case len(x.leaves) > 0:
				x.Opens = "into_room"
			case o.Swing != nil:
				x.Opens = "away"
			default:
				x.Opens = "unknown"
			}
			from, to := r.frame.to(x.a).Round(), r.frame.to(x.b).Round()
			x.From, x.To = [2]float64{math.Round(from[0]), math.Round(from[1])}, [2]float64{math.Round(to[0]), math.Round(to[1])}
			x.Sill, x.Top = math.Round(x.low-r.floor), math.Round(x.high-r.floor)
			r.Openings = append(r.Openings, x)
		}
	}
}

func extent(solids []geometry.Solid) (hull plane.Ring, low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)
	var all []plane.P2
	for _, s := range solids {
		for _, p := range slices.Concat(s.Bottom, s.Top) {
			low, high = min(low, p[2]), max(high, p[2])
			all = append(all, p.Plan())
		}
	}
	return convex(all), low, high
}

// convex is the hull of points, counter-clockwise; none when they have no area.
func convex(points []plane.P2) plane.Ring {
	if len(points) < 3 {
		return nil
	}
	hull := plane.Hull(points...)
	if hull.Area() < 1 {
		return nil
	}
	return hull.Outline()
}

func (r *Room) fixtures(b *building.Building, g *geometry.Geometry) {
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			// what is built in, hangs in a line or on the ceiling cannot be hidden by furniture
			if n.Room != r.ID || n.State == building.Removed || !n.Determined || n.Hidden || n.Surface != nil || n.Mount != "wall" {
				continue
			}
			if _, away := r.ring.Nearest(n.Position.Plan()); away > 150 && !r.ring.Contains(n.Position.Plan()) {
				continue // on the other side of the wall
			}
			kind := b.Registry.Describe(n.Type, "node").Names
			at := r.frame.to(n.Position.Plan())
			f := Fixed{ID: n.ID, Kind: cmp.Or(kind[i18n.Language(r.lang)], kind["en"], n.Type), X: math.Round(at[0]), Y: math.Round(at[1]),
				Height: math.Round(n.Position[2] - r.floor), node: n, known: r.source(b, n.ID, "width") != "unknown"}
			f.Name = named(n.Names, n.Name, f.Kind, r.lang)
			f.low, f.high = n.Position[2]-n.Size[2]/2, n.Position[2]+n.Size[2]/2
			r.Fixed = append(r.Fixed, f)
		}
	}
	for _, e := range g.Elements {
		if e.Room == nil || *e.Room != r.ID || e.On != nil || e.State == building.Removed || e.Object != "" && !g.BuiltIn(e) || e.Type == geometry.TerraceRoofType ||
			e.Type == "core:ceiling_void" || e.Type == geometry.NicheType {
			continue
		}
		solids := e.Solids
		if e.Object != "" { // built in, such as a partition
			solids = g.ObjectSolids(e)
		}
		if len(solids) == 0 {
			continue
		}
		kind := b.Registry.Describe(e.Type, "element").Names
		f := Fixed{ID: e.ID, Kind: cmp.Or(kind[i18n.Language(r.lang)], kind["en"], e.Type), solids: solids}
		f.Name = named(e.Names, e.Name, f.Kind, r.lang)
		f.hull, f.low, f.high = extent(solids)
		if len(f.hull) == 0 {
			continue
		}
		low, high := f.hull.Bounds()
		at := r.frame.to(plane.Mid(low, high))
		f.X, f.Y, f.Height = math.Round(at[0]), math.Round(at[1]), math.Round((f.low+f.high)/2-r.floor)
		r.Fixed = append(r.Fixed, f)
	}
}

// source says where a size comes from.
func (r *Room) source(b *building.Building, id, param string) string {
	for _, o := range slices.Backward(b.Observations) {
		if o.Target.ID != id || o.Kind != observation.Dimension || o.Param != param {
			continue
		}
		switch o.Source {
		case "plan":
			return "plan"
		case "statement":
			return "told"
		case "assumption", "photo":
			return "estimated"
		}
		return "measured"
	}
	return "unknown"
}

func (r *Room) furniture(b *building.Building, g *geometry.Geometry) {
	for _, e := range b.Elements {
		if e.Object == "" || e.Placement == nil || e.Placement.Host.Room != r.ID || e.Placement.Host.Element != "" || BuiltIn(b, e) {
			continue
		}
		template := b.Template(e.Object)
		name := named(e.Names, e.Name, "", r.lang)
		if name == "" {
			name = cmp.Or(template.Object.Names[i18n.Language(r.lang)], template.Object.Name)
		}
		i := slices.IndexFunc(g.Elements, func(x *geometry.Element) bool { return x.ID == e.ID })
		if e.State == building.Removed {
			gone := TakenPiece{ID: e.ID, Name: name, Template: e.Object}
			if i >= 0 {
				gone.box = g.Elements[i].Size
			}
			r.Gone = append(r.Gone, gone)
			continue
		}
		if i < 0 || g.Objects[g.Elements[i].Object] == nil {
			continue
		}
		x := g.Elements[i]
		p := Piece{ID: e.ID, Name: name, Template: e.Object, box: x.Size, Sizes: map[string]string{}, Planned: e.State == building.Planned}
		for param, to := range map[string]*float64{"width": &p.Width, "depth": &p.Depth, "height": &p.Height} {
			p.Sizes[param] = r.source(b, e.ID, param)
			if p.Sizes[param] != "unknown" {
				*to = x.Size[map[string]int{"width": 0, "depth": 1, "height": 2}[param]]
			}
		}
		u := plane.Unit(plane.P2{}, x.Direction)
		n := plane.Left(u)
		middle := x.Position.Plan().Add(x.Size[1]/2, n)
		at := r.frame.to(middle)
		p.X, p.Y, p.Above = math.Round(at[0]), math.Round(at[1]), math.Round(x.Position[2]-r.floor)
		p.Turn = plane.R1(math.Atan2(r.frame.u.Cross(u), r.frame.u.Dot(u)) * 180 / math.Pi)
		if p.Turn < 0 {
			p.Turn = plane.R1(p.Turn + 360)
		}
		if p.Turn >= 360 {
			p.Turn = 0
		}
		copy(p.corner[:], plane.Rectangle(x.Position.Plan(), u, n, [2]float64{-x.Size[0] / 2, x.Size[0] / 2}, [2]float64{0, x.Size[1]}))
		solids := g.ObjectSolids(x)
		p.hull, p.low, p.high = extent(solids)
		if len(p.hull) == 0 {
			continue
		}
		k := 0
		for _, part := range g.Objects[x.Object].Parts {
			for range part.Solids {
				s := solids[k]
				var flat []plane.P2
				for _, q := range slices.Concat(s.Bottom, s.Top) {
					flat = append(flat, q.Plan())
				}
				p.parts = append(p.parts, painted{s, part.Color, convex(flat)})
				k++
			}
		}
		r.Pieces = append(r.Pieces, p)
	}
}

// tellApart gives the names that several things in the room have a number, one that nothing else is called.
func (r *Room) tellApart() {
	var names []*string
	for i := range r.Openings {
		names = append(names, &r.Openings[i].Name)
	}
	for i := range r.Fixed {
		names = append(names, &r.Fixed[i].Name)
	}
	first := len(names)
	for i := range r.Pieces {
		names = append(names, &r.Pieces[i].Name)
	}
	same := map[string]int{}
	for _, name := range names {
		same[*name]++
	}
	number := map[string]int{}
	for i, name := range names {
		base := *name
		for same[base] > 1 {
			number[base]++
			if suffix := " " + strconv.Itoa(number[base]); same[base+suffix] == 0 {
				*name = base + suffix
				same[*name] = 1
				if i >= first {
					r.Pieces[i-first].number = suffix
				}
				break
			}
		}
	}
}

// Wall is a side of the room between two corners, counter-clockwise, seen by a piece that is to stand somewhere.
type Wall struct {
	Corners [2]string // their numbers
	A, B    plane.P2
}

// Hang turns a place in the plan of the room into one at a wall: the wall that the back of the piece is most nearly
// parallel to, the nearer one of two. along is the way from its first point to the middle of the back, out the gap behind it.
func (r *Room) Hang(walls []Wall, x, y, turn, depth float64) (w Wall, along, out, rest float64) {
	sin, cos := math.Sincos(turn * math.Pi / 180)
	u := plane.P2{}.Add(cos, r.frame.u).Add(sin, plane.Left(r.frame.u))
	back := r.frame.from(plane.P2{x, y}).Add(-depth/2, plane.Left(u))
	best := [2]float64{math.Inf(1), math.Inf(1)} // degrees, mm
	for _, c := range walls {
		v := plane.Unit(c.A, c.B)
		off := plane.R1(math.Atan2(v.Cross(u), v.Dot(u)) * 180 / math.Pi)
		d := back.Sub(c.A)
		gap := plane.R1(d.Cross(v) * -1)
		// a wall that the piece is not in front of is as far away as its end
		past := max(-d.Dot(v), d.Dot(v)-plane.Dist(c.A, c.B), 0)
		key := [2]float64{math.Abs(off), plane.R1(math.Hypot(gap, past))}
		if key[0] < best[0]-0.5 || key[0] < best[0]+0.5 && key[1] < best[1] {
			best, w, along, out, rest = key, c, plane.R1(d.Dot(v)), gap, off
		}
	}
	if math.Abs(rest) < 0.05 {
		rest = 0
	}
	return w, along, out, rest
}

// BuiltIn reports whether an object is part of the house and no furniture that could stand elsewhere.
func BuiltIn(b *building.Building, e *building.Element) bool {
	if e.Fixed != nil {
		return *e.Fixed
	}
	t, _ := b.Registry.Type(e.Type)
	return registry.BuiltIn(e.Type, t.Group)
}
