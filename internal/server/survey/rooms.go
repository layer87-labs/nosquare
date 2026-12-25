package survey

import (
	"cmp"
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/storage"
)

// A room typed in by hand, for people without a floor plan or an AI client. What they give is a statement, less sure
// than a drawing; the measuring sheet that comes next replaces it value by value.

// RoomArgs describe a room with four walls, or an L. Lengths are mm. Seen from above, wall a is at the bottom, b on the
// left, c at the top and d on the right; a is the one towards the room beside.
type RoomArgs struct {
	Storey   string        `json:"storey"`
	Name     string        `json:"name"`
	Width    float64       `json:"width"`            // of walls a and c
	Depth    float64       `json:"depth"`            // of walls b and d
	Height   float64       `json:"height"`           // clear
	Cut      *RoomCut      `json:"cut,omitempty"`    // the corner that an L lacks
	Outer    float64       `json:"outer"`            // thickness of walls to the outside
	Usual    bool          `json:"usual,omitempty"`  // nobody has measured Outer
	Beside   string        `json:"beside,omitempty"` // a room of the same storey; of another one: the room is put above or below it
	Wall     string        `json:"wall,omitempty"`   // of the room beside, by its corner numbers
	Between  float64       `json:"between,omitempty"`
	FromEnd  bool          `json:"from_end,omitempty"` // Shift counts from the second corner of that wall
	Shift    float64       `json:"shift,omitempty"`    // below 0 the room reaches beyond the corner
	Openings []RoomOpening `json:"openings,omitempty"`
}

// RoomCut is what is taken out of a corner.
type RoomCut struct {
	Corner string  `json:"corner"` // ab, bc, cd or da
	Width  float64 `json:"width"`
	Depth  float64 `json:"depth"`
}

// RoomOpening is a door, a window or a passage.
type RoomOpening struct {
	Wall   string   `json:"wall"`
	Kind   string   `json:"kind"`
	Width  float64  `json:"width"`
	Height float64  `json:"height"`
	Sill   *float64 `json:"sill,omitempty"`
	Along  *float64 `json:"along,omitempty"` // from the left corner, seen from inside; otherwise it is in the middle
}

const (
	statedSigma  = 20.0   // mm, of a length that somebody types in
	assumedSigma = 100.0  // mm, of one that nobody has measured
	longestSide  = 50_000 // mm
	shortestSide = 300
	farthestWall = 1000.0 // sides further apart have no wall between them
	apart        = 2000.0 // from a room that stands alone to the others
	mostOpenings = 12
	usualSlab    = 300.0 // from the ceiling to the next floor while nobody knows it
)

var openingTypes = map[string]string{"door": "core:door", "window": "core:window", "passage": "core:passage"}

func fields(pairs ...any) *canon.Node {
	n := &canon.Node{Kind: canon.Map}
	for i := 0; i < len(pairs); i += 2 {
		var v *canon.Node
		switch x := pairs[i+1].(type) {
		case *canon.Node:
			v = x
		case string:
			v = canon.NewString(x)
		case float64:
			v = canon.NewNumber(x)
		case bool:
			v = &canon.Node{Kind: canon.Bool, Text: strconv.FormatBool(x)}
		case []string:
			v = &canon.Node{Kind: canon.List}
			for _, s := range x {
				v.Items = append(v.Items, canon.NewString(s))
			}
		}
		n.Set(pairs[i].(string), v)
	}
	return n
}

func nodes(items ...*canon.Node) *canon.Node { return &canon.Node{Kind: canon.List, Items: items} }

// roomBuilder puts the new room into the file of its storey.
type roomBuilder struct {
	*plane.Kit
	*editor
	now    *state
	args   *RoomArgs
	storey *building.Storey
	root   *canon.Node // file of the storey
	at     map[string]plane.P2
	rows   []*canon.Node
	taken  map[string]bool

	id    string
	ring  plane.Ring // counter-clockwise
	ids   []string
	walls map[string][2]string // a to d: the corners, the left one first, seen from inside
	rooms []flat               // the others of the storey
	made  []*newWall
}

// flat is a room with its real corners.
type flat struct {
	id      string
	corners []string
	ring    plane.Ring
	shape   plane.Shape
}

func (f *flat) side(i int) (ids [2]string, a, b plane.P2) {
	k := (i + 1) % len(f.corners)
	return [2]string{f.corners[i], f.corners[k]}, f.ring[i], f.ring[k]
}

func (j *job) room(ctx context.Context, now *state) (*Result, error) {
	var args RoomArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if err := args.check(); err != nil {
		return nil, err
	}
	b := &roomBuilder{Kit: plane.NewKit(ctx), editor: newEditor(now.files), now: now, args: &args, storey: now.b.Storey(args.Storey),
		at: map[string]plane.P2{}, taken: map[string]bool{}, walls: map[string][2]string{}}
	if b.storey == nil {
		return nil, fault.New(fault.Ref, args.Storey, "no such storey")
	}
	origin, u, err := j.roomOrigin(ctx, now, &args)
	if err != nil {
		return nil, err
	}
	if err := b.build(origin, u); err != nil {
		return nil, err
	}
	if err := b.Err(); err != nil {
		return nil, err
	}
	files := b.write()
	model, err := building.Load(ctx, storage.NewMemory(files), j.Limits.building())
	if err != nil {
		return nil, err
	}
	raw, err := canon.JSON(nodes(b.rows...))
	if err != nil {
		return nil, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed, Room: &Object{b.id, args.Name}}
	if files, c.Added, _, err = j.observe(ctx, &state{files: files, b: model, result: now.result}, "rooms", raw); err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	for _, f := range after.found { // the reveals of what is there turn with the wall, which only the result shows
		known := func(o check.Finding) bool { return o.Rule == f.Rule && slices.Equal(o.Objects, f.Objects) }
		if f.Rule == "opening_outside_wall" && !slices.ContainsFunc(now.found, known) {
			return nil, inTheCorner(f.Objects[0])
		}
	}
	return j.changedTo(ctx, now, after, c)
}

func inTheCorner(opening string) error {
	return fault.New(fault.Usage, opening, "a door or a window of the room beside would end up in the corner of the new room; move the room along the wall")
}

func (a *RoomArgs) check() error {
	a.Name = strings.TrimSpace(a.Name)
	if a.Name == "" {
		return fault.New(fault.Usage, "name", "give the room a name")
	}
	for _, side := range []float64{a.Width, a.Depth} {
		if !(side >= shortestSide && side <= longestSide) {
			return fault.New(fault.Usage, "width", "a wall is between 30 cm and 50 m long")
		}
	}
	if !(a.Height >= 1000 && a.Height <= 20_000) {
		return fault.New(fault.Usage, "height", "a room is between 1 m and 20 m high")
	}
	if !(a.Outer >= 20 && a.Outer <= farthestWall) || a.Wall != "" && !(a.Between >= 20 && a.Between <= farthestWall) {
		return fault.New(fault.Usage, "outer", "a wall is between 2 cm and 1 m thick")
	}
	if !(math.Abs(a.Shift) <= longestSide) {
		return fault.New(fault.Usage, "shift", "a wall is between 30 cm and 50 m long")
	}
	if c := a.Cut; c != nil && (!slices.Contains([]string{"ab", "bc", "cd", "da"}, c.Corner) ||
		!(c.Width >= 50 && c.Width <= a.Width-shortestSide && c.Depth >= 50 && c.Depth <= a.Depth-shortestSide)) {
		return fault.New(fault.Usage, "cut", "the missing corner has to be smaller than the room")
	}
	if len(a.Openings) > mostOpenings {
		return fault.New(fault.Usage, "openings", "at most %d doors and windows at once", mostOpenings)
	}
	for _, o := range a.Openings {
		if openingTypes[o.Kind] == "" || len(o.Wall) != 1 || !strings.Contains("abcd", o.Wall) {
			return fault.New(fault.Usage, "openings", "an opening is a door, a window or a passage in wall a, b, c or d")
		}
		if !(o.Width >= 100 && o.Width <= longestSide) || !(o.Height >= 100 && o.Height <= a.Height) ||
			o.Sill != nil && !(*o.Sill >= 0 && *o.Sill+o.Height <= a.Height) {
			return fault.New(fault.Usage, "openings", "a door or a window has to fit under the ceiling: height and sill together at most the height of the room")
		}
	}
	return nil
}

// roomOrigin is the bottom left corner of the new room and the direction of its wall a.
func (j *job) roomOrigin(ctx context.Context, now *state, a *RoomArgs) (origin, u plane.P2, err error) {
	u = plane.P2{1, 0}
	if a.Beside == "" {
		right, bottom, some := 0.0, 0.0, false
		for _, r := range now.result.Geometry.Rooms {
			if r.Storey == a.Storey && len(r.Polygon) > 0 {
				low, high := r.Polygon.Bounds()
				if !some {
					right, bottom, some = high[0], low[1], true
				}
				right, bottom = max(right, high[0]), min(bottom, low[1])
			}
		}
		if some {
			right += apart + 2*a.Outer
		}
		return plane.P2{right, bottom}, u, nil
	}
	sketch, err := j.roomSketch(ctx, now, a.Beside)
	if err != nil {
		return origin, u, err
	}
	if !sketch.Measured {
		return origin, u, fault.New(fault.Usage, a.Beside, "the corners of %s are not known yet, so nothing can be put beside it; measure it first", sketch.Name)
	}
	if !slices.ContainsFunc(now.b.Storey(a.Storey).Rooms, func(r *building.Room) bool { return r.ID == a.Beside }) {
		a.Wall = ""
		origin, _ = plane.Ring(sketch.Ring).Bounds()
		return origin, u, nil
	}
	i := slices.IndexFunc(sketch.Walls, func(w RoomWall) bool { return w.Wall == a.Wall })
	if i < 0 {
		return origin, u, fault.New(fault.Usage, a.Beside, "choose the wall of %s that the new room is behind", sketch.Name)
	}
	ends := sketch.Walls[i].points
	for _, w := range now.result.Geometry.Walls {
		mine := func(f geometry.WallFace) bool {
			return f.Room != nil && *f.Room == a.Beside && slices.Contains(f.Points, ends[0]) && slices.Contains(f.Points, ends[1])
		}
		// what was measured on that wall is worth more than what somebody types for the new room
		if t := w.Thickness; slices.ContainsFunc(w.Faces, mine) && t.Determined && t.Provenance == observation.Survey && t.Max-t.Min < 20 {
			a.Between = t.Mean
		}
	}
	p, q := sketch.Ring[i], sketch.Ring[(i+1)%len(sketch.Ring)]
	u = plane.Unit(p, q)
	start := a.Shift
	if a.FromEnd {
		start = plane.Dist(p, q) - a.Shift - a.Width
	}
	return p.Add(start, u).Add(a.Between, plane.Left(u)), u, nil
}

func (b *roomBuilder) build(origin, u plane.P2) (err error) {
	if _, b.root, err = b.storeyFile(b.storey.ID); err != nil {
		return err
	}
	for _, p := range b.now.result.Geometry.Points {
		if p.Determined && p.X != nil && p.Y != nil {
			b.at[p.ID] = plane.P2{*p.X, *p.Y}
		}
	}
	for _, r := range b.now.result.Geometry.Rooms {
		if r.Storey == b.storey.ID && len(r.Polygon) > 0 {
			room := flat{id: r.ID}
			for _, p := range b.now.b.Room(r.ID).Boundary {
				at, known := b.at[p]
				if known && len(b.now.b.Point(p).On) != 2 {
					room.corners, room.ring = append(room.corners, p), append(room.ring, at)
				}
			}
			if len(room.ring) > 2 {
				room.shape = plane.Polygon(room.ring)
				b.rooms = append(b.rooms, room)
			}
		}
	}
	datum := b.now.b.Info.Datum
	for i, p := range []string{datum.Point, datum.XAxisTo} { // those of a new building have no place yet
		if _, known := b.at[p]; !known && len(b.now.result.Geometry.Rooms) == 0 {
			b.say("coordinate", "at", p, "value", &canon.Node{Kind: canon.List, Items: []*canon.Node{canon.NewNumber(float64(i * 1000)), canon.NewNumber(0)}}, "sigma", statedSigma)
		}
	}
	b.corners(origin, u)
	shape := plane.Polygon(b.ring)
	for _, r := range b.rooms {
		if b.Intersection(shape, r.shape).Area() > 1e4 {
			name := r.id
			if known := b.now.b.Room(r.id).Name; known != nil {
				name = *known
			}
			return fault.New(fault.Usage, r.id, "the room would lie over %s; check the wall, the sizes and the distance", name)
		}
	}
	if err := b.surround(flat{b.id, b.ids, b.ring, shape}); err != nil {
		return err
	}
	b.levels()
	b.touch("rooms", fields("id", b.id, "name", b.args.Name, "type", "core:room", "lod", 1.0, "boundary", b.ids,
		"floor", fields("surface", "level"), "ceiling", fields("surface", "level")))
	b.say("constraint", "relation", "level", "target", fields("room", b.id, "surface", "floor"), "to", b.storey.ID, "sigma", 5.0, "source", "assumption")
	b.say("constraint", "relation", "level", "target", fields("room", b.id, "surface", "ceiling"), "sigma", 5.0, "source", "assumption")
	b.say("clear_height", "at", b.ids[0], "value", b.args.Height, "sigma", statedSigma)
	for i := range b.args.Openings {
		if err := b.opening(&b.args.Openings[i]); err != nil {
			return err
		}
	}
	return nil
}

// touch adds an object to a list of the storey.
func (b *roomBuilder) touch(list string, item *canon.Node) {
	n := b.root.Get(list)
	if n == nil || n.Kind != canon.List {
		n = nodes()
		b.root.Set(list, n)
	}
	n.Items = append(n.Items, item)
	for path, root := range b.roots {
		b.dirty[path] = b.dirty[path] || root == b.root
	}
}

func (b *roomBuilder) say(kind string, pairs ...any) {
	row := fields(append([]any{"kind", kind}, pairs...)...)
	if row.Get("source") == nil {
		row.Set("source", canon.NewString("statement"))
	}
	b.rows = append(b.rows, row)
}

func (b *roomBuilder) point(id, kind string, at plane.P2, on []string) string {
	id = b.free(id)
	n := fields("id", id, "kind", kind)
	if on != nil {
		n.Set("on", fields("on", on).Get("on"))
	}
	b.touch("points", n)
	at = plane.P2{plane.R1(at[0]) + 0, plane.R1(at[1]) + 0}
	b.at[id] = at
	source, sigma := "statement", statedSigma
	if kind == "outline" && b.args.Usual {
		source, sigma = "assumption", assumedSigma
	}
	b.say("coordinate", "at", id, "value", &canon.Node{Kind: canon.List, Items: []*canon.Node{canon.NewNumber(at[0]), canon.NewNumber(at[1])}}, "sigma", sigma, "source", source)
	return id
}

// outlineID is the next one for a corner of the outline.
func (b *roomBuilder) outlineID() string {
	for n := 1; ; n++ {
		id := "p-" + b.storey.ID[2:] + "-x" + strconv.Itoa(n)
		if _, category := b.now.b.Kind(id); category == "" && !b.taken[id] {
			return id
		}
	}
}

// free makes an id that nothing has.
func (b *roomBuilder) free(wanted string) string {
	for n, id := 2, wanted; ; n++ {
		if _, category := b.now.b.Kind(id); category == "" && !b.taken[id] {
			b.taken[id] = true
			return id
		}
		id = wanted + "-" + strconv.Itoa(n)
	}
}

var (
	noSlug       = regexp.MustCompile(`[^a-z0-9]+`)
	plainLetters = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
)

func slug(name string) string {
	s := strings.Trim(noSlug.ReplaceAllString(plainLetters.Replace(strings.ToLower(name)), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return cmp.Or(s, "room")
}

// corners lays out the room and names its walls.
func (b *roomBuilder) corners(origin, u plane.P2) {
	w, d := b.args.Width, b.args.Depth
	b.id = b.free("r-" + slug(b.args.Name))
	// clockwise from the bottom right, so that wall a runs from the first to the second one
	path := []plane.P2{{w, 0}, {0, 0}, {0, d}, {w, d}}
	starts := map[string]int{"a": 0, "b": 1, "c": 2, "d": 3}
	ends := map[string]int{"a": 1, "b": 2, "c": 3, "d": 0}
	if c := b.args.Cut; c != nil {
		i := map[string]int{"ab": 1, "bc": 2, "cd": 3, "da": 0}[c.Corner]
		corner := path[i]
		inward := plane.P2{math.Copysign(c.Width, w/2-corner[0]), math.Copysign(c.Depth, d/2-corner[1])}
		first, second := corner.Add(1, plane.P2{0, inward[1]}), corner.Add(1, plane.P2{inward[0], 0})
		if c.Corner == "ab" || c.Corner == "cd" { // wall a or c comes first
			first, second = second, first
		}
		path = slices.Replace(path, i, i+1, first, corner.Add(1, inward), second)
		for wall, k := range starts {
			if k >= i { // the wall that begins at the corner now begins after the cut
				starts[wall] = k + 2
			}
		}
		for wall, k := range ends {
			if k > i {
				ends[wall] = k + 2
			}
		}
	}
	n := plane.Left(u)
	points := make([]string, len(path))
	stem := b.id[2:]
	for i, p := range path {
		at := origin.Add(p[0], u).Add(p[1], n)
		points[i] = b.point("p-"+stem+"-"+strconv.Itoa(i+1), "corner", at, nil)
	}
	for wall, k := range starts {
		b.walls[wall] = [2]string{points[k], points[ends[wall]]}
	}
	b.ids = slices.Clone(points)
	slices.Reverse(b.ids)
	for _, p := range b.ids {
		b.ring = append(b.ring, b.at[p])
	}
}

// newWall is a wall that the new room is part of, or one whose other side has changed because of it.
type newWall struct {
	id      string
	room    string    // of its face 0
	edge    [2]string // of face 0, counter-clockwise
	behind  string    // room of face 1; empty: the outside
	other   [2]string // edge of face 1
	overlap [2]plane.P2
	gap     float64
}

func (w *newWall) length() float64 { return plane.Dist(w.overlap[0], w.overlap[1]) }

// holds reports whether a place is within the wall, seen along it.
func (w *newWall) holds(p plane.P2) bool {
	u := plane.Unit(w.overlap[0], w.overlap[1])
	t := p.Sub(w.overlap[0]).Dot(u)
	return t >= -1 && t <= w.length()+1
}

// loop is an outside ring of the storey.
type loop struct {
	ids  []string
	ring plane.Ring
}

// real is the ring as a room without a name; it leaves out what lies on a side, so that one wall does not end at every jamb.
func (l *loop) real() (result flat) {
	n := len(l.ids)
	for i, p := range l.ring {
		before, after := l.ring[(i+n-1)%n], l.ring[(i+1)%n]
		if math.Abs(plane.Unit(before, p).Cross(plane.Unit(p, after))) > 0.001 {
			result.corners, result.ring = append(result.corners, l.ids[i]), append(result.ring, p)
		}
	}
	result.shape = plane.Polygon(l.ring)
	return result
}

// untouched reports whether the outline between two of its points is the one that was there.
func (b *roomBuilder) untouched(l *loop, from, to string) bool {
	way := func(ids []string, from, to string) (between []string) {
		i, k := slices.Index(ids, from), slices.Index(ids, to)
		for n := i; i >= 0 && k >= 0; n = (n + 1) % len(ids) {
			between = append(between, ids[n])
			if n == k {
				break
			}
		}
		return between
	}
	for _, ids := range b.storey.Rings() {
		old, back := way(ids, from, to), way(ids, to, from)
		if len(old) == 0 {
			continue
		}
		if len(back) < len(old) {
			old, from, to = back, to, from
		}
		return slices.Equal(way(l.ids, from, to), old)
	}
	return false
}

// facing finds the walls between a side of a room and the sides of something else.
func (b *roomBuilder) facing(room string, edge [2]string, to *flat, others []flat) (found []newWall) {
	if b.Err() != nil {
		return nil
	}
	direction := -1.0
	if to.id == "" {
		direction = 1
	}
	p, q := b.at[edge[0]], b.at[edge[1]]
	for i := range to.corners {
		ids, a, c := to.side(i)
		gap, span, strip, ok := plane.Facing(p, q, a, c, direction)
		if !ok || gap > farthestWall {
			continue
		}
		band := plane.Polygon(strip)
		if slices.ContainsFunc(others, func(r flat) bool { return b.Intersection(band, r.shape).Area() > 0.01*band.Area() }) {
			continue
		}
		if to.id == "" && b.Difference(band, to.shape).Area() > 0.25*band.Area() { // measured walls are not parallel
			continue // the far side of a recess, with the open air in between
		}
		way := q.Sub(p)
		found = append(found, newWall{room: room, edge: edge, behind: to.id, other: ids, gap: gap,
			overlap: [2]plane.P2{p.Add(span[0], way), p.Add(span[1], way)}})
	}
	slices.SortStableFunc(found, func(x, y newWall) int { return cmp.Compare(y.length(), x.length()) })
	return found
}

// surround draws the outside of the storey around the new room and puts walls between it and what is there.
func (b *roomBuilder) surround(room flat) error {
	loops, err := b.outside(room.shape)
	if err != nil {
		return err
	}
	all := append(slices.Clone(b.rooms), room)
	outwards := func(id string, edge [2]string) (found []newWall) {
		for _, l := range loops {
			real := l.real()
			found = append(found, b.facing(id, edge, &real, all)...)
		}
		// the nearest one counts where two lie behind each other
		slices.SortStableFunc(found, func(x, y newWall) int { return cmp.Compare(x.gap, y.gap) })
		for i := 0; i < len(found); i++ {
			found = append(found[:i+1], slices.DeleteFunc(found[i+1:], func(w newWall) bool {
				return found[i].holds(plane.Mid(w.overlap[0], w.overlap[1])) || w.gap > found[i].gap+50 && w.length() <= w.gap // the corner of a recess
			})...)
		}
		slices.SortStableFunc(found, func(x, y newWall) int { return cmp.Compare(y.length(), x.length()) })
		return found
	}
	// what a side of a room that was there has behind it now, and its walls that no longer fit
	type change struct {
		pool []*newWall
		old  []*building.Wall
	}
	sides, order := map[[2]string]*change{}, [][2]string{}
	at := func(edge [2]string) *change {
		if sides[edge] == nil {
			sides[edge], order = &change{}, append(order, edge)
		}
		return sides[edge]
	}
	kept := map[[2][2]string]bool{}
	for _, w := range b.storey.Walls {
		out := slices.IndexFunc(w.Faces, func(f building.Face) bool { return f.Outline != "" })
		in := slices.IndexFunc(w.Faces, func(f building.Face) bool { return f.Room != "" })
		if out < 0 || in < 0 {
			continue
		}
		edge, ok := b.sideOf(w.Faces[in])
		if !ok {
			continue // of a room that nobody has measured
		}
		if other := w.Faces[out].Edge; b.disturbed(edge, other, loops, room.shape) {
			c := at(edge)
			c.old = append(c.old, w)
		} else {
			kept[[2][2]string{edge, {other[0], other[1]}}], kept[[2][2]string{edge, {other[1], other[0]}}] = true, true
		}
	}
	for _, r := range b.rooms {
		for i := range r.corners {
			edge, _, _ := r.side(i)
			if c := sides[edge]; c != nil {
				for _, w := range outwards(r.id, edge) {
					if !kept[[2][2]string{edge, w.other}] {
						c.pool = append(c.pool, &w)
					}
				}
			}
			for _, w := range b.facing(r.id, edge, &room, all) {
				c := at(edge)
				c.pool = append(c.pool, &w)
			}
		}
	}
	for _, edge := range order {
		c := sides[edge]
		if len(c.pool) < len(c.old) {
			return fault.New(fault.Usage, "", "the room does not fit there; check the wall, the sizes and the distance")
		}
		for i, w := range c.pool {
			if i < len(c.old) {
				w.id = c.old[i].ID
				b.turn(c.old[i], w)
			}
			b.wall(w)
		}
		for _, old := range c.old {
			if err := b.rehost(old, c.pool); err != nil {
				return err
			}
		}
	}
	for i := range room.corners {
		edge, _, _ := room.side(i)
		for _, w := range outwards(room.id, edge) {
			b.wall(&w)
		}
	}
	return nil
}

// item is an object of the file of the storey.
func (b *roomBuilder) item(list, id string) *canon.Node {
	if n := b.root.Get(list); n != nil {
		for _, x := range n.Items {
			if text(x, "id") == id {
				return x
			}
		}
	}
	return nil
}

func (b *roomBuilder) face(room, outline string, edge [2]string) *canon.Node {
	if room != "" {
		return fields("room", room, "edge", edge[:])
	}
	return fields("outline", outline, "edge", edge[:])
}

// wall writes a wall unless it was there, and remembers it for the openings.
func (b *roomBuilder) wall(w *newWall) {
	if w.id == "" {
		name := "w-" + w.room[2:] + "-out"
		if w.behind != "" {
			name = "w-" + w.room[2:] + "-" + w.behind[2:]
		}
		w.id = b.free(name)
		b.touch("walls", fields("id", w.id, "type", "core:wall",
			"faces", nodes(b.face(w.room, "", w.edge), b.face(w.behind, b.storey.ID, w.other))))
		b.say("constraint", "relation", "plumb", "target", fields("wall", w.id), "sigma", 5.0, "source", "assumption")
	}
	b.made = append(b.made, w)
}

// turn gives a wall that was an outer one what lies behind it now.
func (b *roomBuilder) turn(old *building.Wall, w *newWall) {
	n := b.item("walls", old.ID)
	n.Set("faces", nodes(b.face(w.room, "", w.edge), b.face(w.behind, b.storey.ID, w.other)))
	if w.behind != "" {
		n.Delete("build_up") // that of an outer wall
		if props := n.Get("props"); props != nil {
			props.Delete("Pset_WallCommon.IsExternal")
		}
	}
}

// rehost brings the openings of a wall to the part of it that they are in now.
func (b *roomBuilder) rehost(old *building.Wall, parts []*newWall) error {
	for _, s := range b.now.b.Storeys { // a window that goes through several storeys
		for _, o := range s.Openings {
			if slices.Contains(o.Continues, old.ID) && slices.ContainsFunc(parts, func(w *newWall) bool { return w.behind != "" }) {
				return fault.New(fault.Usage, o.ID, "a window that goes through several storeys is in that wall; no room fits behind it")
			}
		}
	}
	for _, o := range b.storey.Openings {
		if o.Host != old.ID {
			continue
		}
		n := b.item("openings", o.ID)
		p, known := b.at[o.Jambs.Inside[0]]
		q, both := b.at[o.Jambs.Inside[1]]
		i := slices.IndexFunc(parts, func(w *newWall) bool { return known && both && w.holds(p) && w.holds(q) })
		if i < 0 || parts[i].behind != "" && len(o.Continues) > 0 {
			return inTheCorner(o.ID)
		}
		n.Set("host", canon.NewString(parts[i].id))
		n.Get("jambs").Delete("outside") // on the outline as it was
	}
	return nil
}

// sideOf is the side of a room that a face of a wall lies on, counter-clockwise.
func (b *roomBuilder) sideOf(f building.Face) ([2]string, bool) {
	p, known := b.at[f.Edge[0]]
	q, both := b.at[f.Edge[1]]
	i := slices.IndexFunc(b.rooms, func(r flat) bool { return r.id == f.Room })
	if i < 0 || !known || !both {
		return [2]string{}, false
	}
	best, nearest := [2]string{}, math.Inf(1)
	for k := range b.rooms[i].corners {
		edge, a, c := b.rooms[i].side(k)
		if d := plane.SegmentDistance(p, a, c) + plane.SegmentDistance(q, a, c); d < nearest {
			best, nearest = edge, d
		}
	}
	return best, true
}

// disturbed reports whether an outer wall has lost its straight edge of the outline, or has the new room behind it.
func (b *roomBuilder) disturbed(edge [2]string, other []string, loops []loop, room plane.Shape) bool {
	if !slices.ContainsFunc(loops, func(l loop) bool { return b.untouched(&l, other[0], other[1]) }) {
		return true
	}
	p, q, a, c := b.at[edge[0]], b.at[edge[1]], b.at[other[0]], b.at[other[1]]
	if c.Sub(a).Dot(q.Sub(p)) < 0 {
		a, c = c, a
	}
	_, _, strip, ok := plane.Facing(p, q, a, c, 1)
	return ok && b.Intersection(plane.Polygon(strip), room).Area() > 1e4
}

// outside is the outline of the storey with the new room. It stays as it is when the room lies within.
func (b *roomBuilder) outside(room plane.Shape) ([]loop, error) {
	var before []loop
	var shape plane.Shape
	for _, ids := range b.storey.Rings() {
		l := loop{ids: ids}
		for _, id := range ids {
			at, known := b.at[id]
			if !known {
				return nil, fault.New(fault.Usage, id, "the outline of this storey is not known yet; measure it first")
			}
			l.ring = append(l.ring, at)
		}
		before = append(before, l)
		shape = b.Union(shape, plane.Polygon(l.ring))
	}
	if len(before) > 0 && b.Difference(room, shape).Area() < 0.01*room.Area() {
		return before, nil
	}
	if len(before) == 0 {
		for _, r := range b.rooms {
			shape = b.Union(shape, b.Offset(r.shape, b.args.Outer))
		}
	}
	shape = b.Union(shape, b.Offset(room, b.args.Outer))
	var loops []loop
	used := map[string]bool{}
	for _, part := range b.Parts(shape) {
		ring := part.Simplify(5).Outline()
		l := loop{ids: make([]string, len(ring)), ring: ring}
		type extra struct {
			side int
			t    float64
			id   string
		}
		var extras []extra
		for _, old := range before {
			for i, p := range old.ring {
				if used[old.ids[i]] {
					continue
				}
				if k := slices.IndexFunc(ring, func(q plane.P2) bool { return plane.Dist(p, q) < 2 }); k >= 0 {
					if l.ids[k] == "" {
						l.ids[k], used[old.ids[i]] = old.ids[i], true
					}
					continue
				}
				for k, a := range ring {
					if c := ring[(k+1)%len(ring)]; plane.SegmentDistance(p, a, c) < 2 {
						extras, used[old.ids[i]] = append(extras, extra{k, plane.Dist(a, p), old.ids[i]}), true
						break
					}
				}
			}
		}
		for i, id := range l.ids {
			if id == "" {
				l.ids[i] = b.point(b.outlineID(), "outline", ring[i], nil)
			}
		}
		slices.SortFunc(extras, func(x, y extra) int { return cmp.Or(cmp.Compare(y.side, x.side), cmp.Compare(y.t, x.t)) })
		for _, x := range extras { // from the end, so that the places of the others stay
			l.ids = slices.Insert(l.ids, x.side+1, x.id)
			l.ring = slices.Insert(l.ring, x.side+1, b.at[x.id])
		}
		loops = append(loops, l)
	}
	if len(before) > 0 { // the main part stays the first one
		slices.SortStableFunc(loops, func(x, y loop) int {
			main := func(l loop) int {
				return -len(slices.DeleteFunc(slices.Clone(l.ids), func(id string) bool { return !slices.Contains(before[0].ids, id) }))
			}
			return cmp.Compare(main(x), main(y))
		})
	}
	head := b.root.Get("storey")
	rings := nodes()
	for i, l := range loops {
		ids := fields("ids", l.ids).Get("ids")
		if i == 0 {
			head.Set("outline", ids)
		} else {
			rings.Items = append(rings.Items, ids)
		}
	}
	if head.Delete("outline_parts"); len(rings.Items) > 0 {
		head.Set("outline_parts", rings)
	}
	return loops, nil
}

// levels puts a storey whose height nobody knows on top of the one below, or below the one above.
func (b *roomBuilder) levels() {
	storeys, known := b.now.b.Storeys, map[string]bool{}
	for _, s := range b.now.result.Geometry.Storeys {
		known[s.ID] = s.Elevation.Determined
	}
	here := slices.Index(storeys, b.storey)
	near := -1
	for i, s := range storeys {
		if known[s.ID] && (near < 0 || max(i-here, here-i) < max(near-here, here-near)) {
			near = i
		}
	}
	if near < 0 || near == here {
		return
	}
	for i := min(here, near); i < max(here, near); i++ {
		height := b.args.Height
		for _, r := range b.now.result.Geometry.Rooms {
			if i != here && r.Storey == storeys[i].ID && r.ClearHeight.Determined {
				height = max(height, r.ClearHeight.Max)
			}
		}
		b.say("level_transfer", "from", storeys[i].ID, "to", storeys[i+1].ID, "value", height+usualSlab, "sigma", 100.0, "source", "assumption")
	}
}

// opening puts a door or a window into one of the walls of the new room.
func (b *roomBuilder) opening(o *RoomOpening) error {
	left, right := b.at[b.walls[o.Wall][0]], b.at[b.walls[o.Wall][1]]
	u := plane.Unit(left, right)
	var here []*newWall
	for _, w := range b.made {
		ours, room := w.edge, w.room
		if room != b.id {
			ours, room = w.other, w.behind
		}
		if room == b.id && slices.Contains(ours[:], b.walls[o.Wall][0]) && slices.Contains(ours[:], b.walls[o.Wall][1]) {
			here = append(here, w)
		}
	}
	name := strings.ToUpper(o.Wall)
	if len(here) == 0 {
		return fault.New(fault.Usage, name, "nothing is known about what is behind wall %s; leave its doors and windows out", name)
	}
	// windows look outside, doors lead into other rooms; then the longest part
	slices.SortStableFunc(here, func(x, y *newWall) int {
		likely := func(w *newWall) int {
			if (w.behind == "") == (o.Kind == "window") {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(likely(x), likely(y)), cmp.Compare(y.length(), x.length()))
	})
	var start float64
	if o.Along != nil {
		start = *o.Along
	} else {
		start = plane.Mid(here[0].overlap[0], here[0].overlap[1]).Sub(left).Dot(u) - o.Width/2
	}
	from, to := left.Add(start, u), left.Add(start+o.Width, u)
	i := slices.IndexFunc(here, func(w *newWall) bool { return w.holds(from) && w.holds(to) })
	if i < 0 {
		return fault.New(fault.Usage, name, "a door or a window does not fit into wall %s; check its width and its distance from the corner", name)
	}
	w := here[i]
	a, c := b.at[w.edge[0]], b.at[w.edge[1]]
	along, length := plane.Unit(a, c), plane.Dist(a, c)
	places := []float64{from.Sub(a).Dot(along), to.Sub(a).Dot(along)}
	slices.Sort(places)
	id := b.free("op-" + b.id[2:] + "-" + o.Kind)
	jambs := make([]string, 2)
	ring := b.item("rooms", w.room).Get("boundary")
	for n, t := range places {
		switch {
		case t < 1:
			jambs[n] = w.edge[0]
		case t > length-1:
			jambs[n] = w.edge[1]
		default:
			jambs[n] = b.jamb(ring, w.edge, t, "p-"+id[3:]+"-j"+strconv.Itoa(n+1))
		}
	}
	first := slices.IndexFunc(ring.Items, func(x *canon.Node) bool { return x.Text == jambs[0] })
	if ring.Items[(first+1)%len(ring.Items)].Text != jambs[1] {
		return fault.New(fault.Usage, name, "two doors or windows lie over each other in wall %s; give their distances from the corner", name)
	}
	b.touch("openings", fields("id", id, "type", openingTypes[o.Kind], "host", w.id, "jambs", fields("inside", jambs), "reference", "finished"))
	b.say("dimension", "target", id, "param", "height", "value", o.Height, "sigma", statedSigma)
	sill := o.Sill
	if sill == nil && o.Kind != "window" {
		sill = new(float64)
	}
	if sill != nil {
		b.say("dimension", "target", id, "param", "sill_height", "value", *sill, "sigma", statedSigma)
	}
	return nil
}

// jamb puts the edge of an opening on a side of a room.
func (b *roomBuilder) jamb(ring *canon.Node, edge [2]string, t float64, id string) string {
	a := b.at[edge[0]]
	u := plane.Unit(a, b.at[edge[1]])
	id = b.point(id, "opening_edge", a.Add(t, u), edge[:])
	n := len(ring.Items)
	k := slices.IndexFunc(ring.Items, func(x *canon.Node) bool { return x.Text == edge[0] }) + 1
	for ; ring.Items[k%n].Text != edge[1] && b.at[ring.Items[k%n].Text].Sub(a).Dot(u) < t; k++ {
	}
	if k > n {
		k -= n
	}
	ring.Items = slices.Insert(ring.Items, k, canon.NewString(id))
	return id
}
