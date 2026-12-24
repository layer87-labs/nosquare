package arrange

import (
	"container/heap"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// Distances from which on something is worth a line. None of them is taken from a standard.
const (
	inFront   = 300.0  // mm in front of a door, a window or a socket
	narrow    = 700.0  // a way narrower than this is named
	flat      = 30.0   // what is lower does not stop a door or a person: a carpet
	overhead  = 2000.0 // what hangs higher is in nobody's way
	atLeast   = 20.0   // mm that measures may be off
	finest    = 25.0   // mm between the places of a way that are looked at
	mostCells = 300    // of a side of the room
)

// Fact is something that can be measured in an arrangement. It is no opinion.
type Fact struct {
	Kind      string   `json:"kind"` // overlap, outside, front, door, window, behind or passage
	Objects   []string `json:"objects"`
	MM        *float64 `json:"mm,omitempty"`
	Degrees   *float64 `json:"degrees,omitempty"` // how far a leaf opens
	Estimated bool     `json:"estimated,omitempty"`
	Text      string   `json:"text"`
}

// Facts are what is in the way of what. Unknown says what nobody could look at, because a size or the way a door opens is
// not known.
func (r *Room) Facts() (facts []Fact, unknown []string) {
	facts, unknown = []Fact{}, []string{}
	f := finder{Room: r, facts: &facts, unknown: &unknown}
	if r.Height == 0 {
		f.missing("The height of the room is not known.")
	}
	for i := range r.Pieces {
		p := &r.Pieces[i]
		var sizes []string
		for _, x := range []struct {
			name, param string
			drawn       float64
		}{{r.t("width"), "width", p.box[0]}, {r.t("depth"), "depth", p.box[1]}, {r.t("height"), "height", p.box[2]}} {
			if p.Sizes[x.param] == "unknown" {
				sizes = append(sizes, r.t("%s (drawn as %s cm)", x.name, r.cm(x.drawn)))
			}
		}
		if len(sizes) > 0 {
			f.missing("%s: not known are %s.", p.Name, strings.Join(sizes, ", "))
		}
		if !p.flatKnown() {
			f.missing("%s: whether it fits cannot be said without its width and depth.", p.Name)
		}
	}
	for i := range r.Pieces {
		f.bounds(&r.Pieces[i])
	}
	f.collisions()
	for i := range r.Openings {
		f.opening(&r.Openings[i])
	}
	for i := range r.Fixed {
		f.behind(&r.Fixed[i])
	}
	f.ways()
	return facts, unknown
}

func (p *Piece) flatKnown() bool {
	return p.Sizes["width"] != "unknown" && p.Sizes["depth"] != "unknown"
}
func (p *Piece) tallKnown() bool { return p.Sizes["height"] != "unknown" }
func (p *Piece) estimated() bool {
	return p.Sizes["width"] == "estimated" || p.Sizes["depth"] == "estimated" || p.Sizes["height"] == "estimated"
}

type finder struct {
	*Room
	facts   *[]Fact
	unknown *[]string
}

func (f *finder) missing(format string, args ...any) {
	if text := f.t(format, args...); !slices.Contains(*f.unknown, text) {
		*f.unknown = append(*f.unknown, text)
	}
}

func (f *finder) add(kind string, mm float64, objects []string, format string, args ...any) *Fact {
	x := Fact{Kind: kind, Objects: objects, Text: f.t(format, args...)}
	if mm >= 0 {
		mm = math.Round(mm)
		x.MM = &mm
	}
	for i := range f.Pieces {
		x.Estimated = x.Estimated || slices.Contains(objects, f.Pieces[i].ID) && f.Pieces[i].estimated()
	}
	if x.Estimated {
		x.Text += " " + f.t("(a size is only estimated)")
	}
	*f.facts = append(*f.facts, x)
	return &(*f.facts)[len(*f.facts)-1]
}

func (f *finder) piece(id string) *Piece {
	for i := range f.Pieces {
		if f.Pieces[i].ID == id {
			return &f.Pieces[i]
		}
	}
	return nil
}

func (f *finder) nameOf(id string) string {
	if p := f.piece(id); p != nil {
		return p.Name
	}
	for _, x := range f.Fixed {
		if x.ID == id {
			return x.Name
		}
	}
	return id
}

// collisions takes what check has found about the solids and leaves out what rests on a size that nobody knows.
func (f *finder) collisions() {
	for _, x := range f.found {
		if x.Rule != "objects_overlap" && x.Rule != "fixture_through_surface" || x.Value == nil || len(x.Objects) != 2 {
			continue
		}
		a, b := f.piece(x.Objects[0]), f.piece(x.Objects[1])
		if a == nil && b == nil {
			continue
		}
		if x.Rule == "fixture_through_surface" { // floor and ceiling: see bounds
			if a != nil && a.flatKnown() && x.Objects[1] == "walls" && f.inside(a) {
				f.add("outside", *x.Value, x.Objects[:1], "%s reaches %s cm beyond the walls.", a.Name, f.cm(*x.Value))
			}
			continue
		}
		standing, sure := true, true
		for _, p := range []*Piece{a, b} {
			if p != nil {
				sure = sure && p.flatKnown()
				standing = standing && p.Above < flat
			}
		}
		if !sure {
			continue
		}
		if !standing && (a != nil && !a.tallKnown() || b != nil && !b.tallKnown()) {
			f.missing("Whether %s and %s are in each other's way depends on a height that is not known.", f.nameOf(x.Objects[0]), f.nameOf(x.Objects[1]))
			continue
		}
		f.add("overlap", *x.Value, x.Objects, "%s and %s overlap by %s cm.", f.nameOf(x.Objects[0]), f.nameOf(x.Objects[1]), f.cm(*x.Value))
	}
}

// inside reports whether the middle of a piece is in the room.
func (r *Room) inside(p *Piece) bool { return r.ring.Contains(r.frame.from(plane.P2{p.X, p.Y})) }

// bounds looks whether a piece is in the room at all, whatever its size, and whether it fits between floor and ceiling.
func (f *finder) bounds(p *Piece) {
	if !f.inside(p) {
		f.add("outside", -1, []string{p.ID}, "%s stands outside of the room.", p.Name)
		return
	}
	if below := f.floor - p.low; below > atLeast {
		f.add("outside", below, []string{p.ID}, "%s reaches %s cm below the floor.", p.Name, f.cm(below))
	}
	if gap, near := f.front(p); near {
		f.add("front", gap, []string{p.ID}, "The front of %s is %s cm from a wall.", p.Name, f.cm(gap))
	}
	if f.ceiling == nil || f.Height == 0 {
		return
	}
	sloping := f.Lowest < f.Height-atLeast
	switch over := f.over(p); {
	case p.Above >= f.ceiling.Z(f.frame.from(plane.P2{p.X, p.Y}))-f.floor:
		f.add("outside", -1, []string{p.ID}, "%s is above the ceiling.", p.Name)
	case sloping && !(p.tallKnown() && p.flatKnown()):
		f.missing("Whether %s fits under the slope cannot be said without its width, depth and height.", p.Name)
	case !p.tallKnown() || over <= atLeast:
	case sloping:
		f.add("outside", over, []string{p.ID}, "%s is %s cm too high for its place under the slope.", p.Name, f.cm(over))
	default:
		f.add("outside", over, []string{p.ID}, "%s is %s cm too high for the room.", p.Name, f.cm(over))
	}
}

// over is how far a piece reaches through the ceiling, wherever above it that is.
func (r *Room) over(p *Piece) float64 {
	worst := 0.0
	try := func(at plane.P2, z float64) {
		if r.ring.Contains(at) {
			worst = max(worst, z-r.ceiling.Z(at))
		}
	}
	for _, s := range p.parts {
		_, top := heights(s)
		level := !slices.ContainsFunc(s.Top, func(q plane.P3) bool { return top-q[2] > 1 })
		for _, q := range s.Top {
			try(q.Plan(), q[2])
		}
		if !level || len(s.hull) == 0 {
			continue
		}
		for i, a := range s.hull { // the ceiling can be lowest between two corners
			b := s.hull[(i+1)%len(s.hull)]
			steps := min(math.Ceil(plane.Dist(a, b)/100), 40)
			for k := 0.0; k < steps; k++ {
				try(a.Add(k/steps, b.Sub(a)), top)
			}
		}
		for _, facet := range r.ceiling.Facets {
			for _, q := range facet {
				if s.hull.Contains(q.Plan()) {
					try(q.Plan(), top)
				}
			}
		}
	}
	return worst
}

// fronted are the templates with doors, drawers or a seat on one side.
var fronted = []string{"wardrobe", "fridge", "chest-of-drawers", "shelf", "kitchen-base", "stove", "sofa"}

// front is how far the front of a piece is from the wall it looks at, when that is near.
func (r *Room) front(p *Piece) (gap float64, near bool) {
	if !slices.Contains(fronted, p.Template) || p.Sizes["depth"] == "unknown" {
		return 0, false
	}
	back, middle := plane.Mid(p.corner[0], p.corner[1]), plane.Mid(p.corner[2], p.corner[3])
	way := plane.Unit(back, middle)
	if !r.ring.Contains(back.Add(plane.Dist(back, middle)/2, way)) {
		return 0, false
	}
	gap = math.Inf(1)
	for i, a := range r.ring { // the first wall ahead
		wall := r.ring[(i+1)%len(r.ring)].Sub(a)
		across := way.Cross(wall)
		if math.Abs(across) < 1e-6 {
			continue
		}
		d := a.Sub(middle)
		if ahead, along := d.Cross(wall)/across, d.Cross(way)/across; along >= 0 && along <= 1 && ahead > -plane.Dist(back, middle)/2 {
			gap = min(gap, ahead)
		}
	}
	return max(gap, 0), gap < inFront
}

// strip is a rectangle in front of a line between two points.
func strip(a, b, inward plane.P2, from, to float64) plane.Ring {
	ring := plane.Ring{a.Add(from, inward), b.Add(from, inward), b.Add(to, inward), a.Add(to, inward)}
	if ring.DoubleArea() < 0 {
		slices.Reverse(ring)
	}
	return ring
}

// ahead is what of the solids of a piece between two heights lies in a strip: the range along a direction and the nearest
// distance from its line.
func (p *Piece) ahead(window plane.Ring, a, b, inward plane.P2, low, high float64) (from, to, gap float64, some bool) {
	u := plane.Unit(a, b)
	from, to, gap = math.Inf(1), math.Inf(-1), math.Inf(1)
	for _, s := range p.parts {
		bottom, top := heights(s)
		if top <= low || bottom >= high || len(s.hull) == 0 {
			continue
		}
		part := s.hull.ClipConvex(window)
		if len(part) < 3 || math.Abs(part.DoubleArea()) < 200 {
			continue
		}
		for _, q := range part {
			d := q.Sub(a)
			from, to, gap, some = min(from, d.Dot(u)), max(to, d.Dot(u)), min(gap, d.Dot(inward)), true
		}
	}
	return from, to, max(gap, 0), some
}

func heights(s painted) (low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)
	for _, p := range slices.Concat(s.Bottom, s.Top) {
		low, high = min(low, p[2]), max(high, p[2])
	}
	return low, high
}

func (f *finder) opening(o *Opening) {
	width := plane.Dist(o.a, o.b)
	low := o.low + flat
	for i := range f.Pieces {
		p := &f.Pieces[i]
		if !p.flatKnown() {
			continue
		}
		reach := inFront
		if o.Opens == "unknown" {
			reach = width
		}
		from, to, _, near := p.ahead(strip(o.a, o.b, o.inward, 0, reach), o.a, o.b, o.inward, low, o.high)
		if o.Kind == "window" && !p.tallKnown() {
			if _, _, _, there := p.ahead(strip(o.a, o.b, o.inward, 0, reach), o.a, o.b, o.inward, math.Inf(-1), math.Inf(1)); there && p.low < o.high {
				f.missing("Whether %s stands in front of the glass of %s depends on its height, which is not known.", p.Name, o.Name)
			}
			continue
		}
		if !near || to-from <= atLeast {
			continue
		}
		if o.Opens == "unknown" {
			f.missing("%s: nobody recorded which way it opens. %s stands within the reach of a leaf that opens into the room.", o.Name, p.Name)
		}
		from, to, gap, there := p.ahead(strip(o.a, o.b, o.inward, 0, inFront), o.a, o.b, o.inward, low, o.high)
		if !there || to-from <= atLeast {
			continue
		}
		if o.Kind == "window" {
			f.add("window", to-from, []string{p.ID, o.ID}, "%s stands %s cm in front of %s, over %s of its %s cm.", p.Name, f.cm(gap), o.Name, f.cm(to-from), f.cm(width))
		} else {
			f.add("door", to-from, []string{p.ID, o.ID}, "%s stands %s cm in front of %s, over %s of its %s cm.", p.Name, f.cm(gap), o.Name, f.cm(to-from), f.cm(width))
		}
	}
	for _, leaf := range o.leaves {
		whole := angle(leaf[1].Sub(leaf[0]), leaf[2].Sub(leaf[0]))
		best, by := math.Abs(whole), (*Piece)(nil)
		for i := range f.Pieces {
			p := &f.Pieces[i]
			if !p.flatKnown() || p.low >= o.high || o.Kind == "window" && !p.tallKnown() {
				continue
			}
			if free := p.stops(leaf, whole, low, o.high); free < best {
				best, by = free, p
			}
		}
		if by == nil {
			continue
		}
		degrees, kind := math.Floor(best/5)*5, map[bool]string{true: "window", false: "door"}[o.Kind == "window"]
		if degrees == 0 {
			f.add(kind, -1, []string{by.ID, o.ID}, "%s does not open; %s is in the way.", o.Name, by.Name).Degrees = &degrees
			continue
		}
		x := f.add(kind, -1, []string{by.ID, o.ID}, "%s opens only to about %s of %s degrees; %s is in the way.",
			o.Name, strconv.FormatFloat(degrees, 'f', -1, 64), strconv.FormatFloat(math.Round(math.Abs(whole)), 'f', -1, 64), by.Name)
		x.Degrees = &degrees
	}
}

func angle(a, b plane.P2) float64 { return math.Atan2(a.Cross(b), a.Dot(b)) * 180 / math.Pi }

// stops is how many degrees a leaf turns before it meets the piece.
func (p *Piece) stops(leaf [3]plane.P2, whole, low, high float64) float64 {
	hinge, length := leaf[0], plane.Dist(leaf[0], leaf[1])
	u := plane.Unit(leaf[0], leaf[1])
	sign := math.Copysign(1, whole)
	for turned := 1.0; turned <= math.Abs(whole); turned++ {
		sin, cos := math.Sincos(sign * turned * math.Pi / 180)
		way := plane.P2{}.Add(cos, u).Add(sin, plane.Left(u))
		for _, s := range p.parts {
			bottom, top := heights(s)
			if top > low && bottom < high && len(s.hull) > 0 && meets(s.hull, hinge.Add(1, way), hinge.Add(length-atLeast/2, way)) {
				return turned - 1
			}
		}
	}
	return math.Abs(whole)
}

// meets reports whether a line between two points runs through a convex ring.
func meets(ring plane.Ring, a, b plane.P2) bool {
	from, to := 0.0, 1.0
	d := b.Sub(a)
	for i, p := range ring {
		q := ring[(i+1)%len(ring)]
		n := plane.Left(q.Sub(p)) // inwards
		start, way := a.Sub(p).Dot(n), d.Dot(n)
		if way == 0 {
			if start < 0 {
				return false
			}
			continue
		}
		if t := -start / way; way > 0 {
			from = max(from, t)
		} else {
			to = min(to, t)
		}
	}
	return from < to
}

func (f *finder) behind(x *Fixed) {
	n := x.node
	if n == nil {
		return
	}
	wide := max(n.Size[0], 40)
	if !x.known && wide > 300 { // only its middle is certain
		wide = 200
	}
	u := plane.Unit(plane.P2{}, n.Direction)
	inward := plane.Left(u)
	middle := n.Position.Plan()
	a, b := middle.Add(-wide/2, u), middle.Add(wide/2, u)
	window := strip(a, b, inward, 0, n.Size[1]+inFront)
	for i := range f.Pieces {
		p := &f.Pieces[i]
		if !p.flatKnown() {
			continue
		}
		if !p.tallKnown() {
			if _, _, _, there := p.ahead(window, a, b, inward, math.Inf(-1), math.Inf(1)); there {
				f.missing("Whether %s hides %s depends on its height, which is not known.", p.Name, x.Name)
			}
			continue
		}
		if _, _, gap, there := p.ahead(window, a, b, inward, x.low, x.high); there {
			f.add("behind", gap, []string{p.ID, x.ID}, "%s (%s cm above the floor) is behind %s, which stands %s cm from the wall there.", x.Name, f.cm(x.Height), p.Name, f.cm(gap))
		}
	}
}

// obstacle is something a person walks around.
type obstacle struct {
	id   string // empty: the walls
	name string
	ring plane.Ring
}

// place is one that a person can be in, with the widest way there.
type place struct {
	cell int
	wide float64
}

type queue []place

func (q queue) Len() int { return len(q) }
func (q queue) Less(i, j int) bool {
	return q[i].wide > q[j].wide || q[i].wide == q[j].wide && q[i].cell < q[j].cell
}
func (q queue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)   { *q = append(*q, x.(place)) }
func (q *queue) Pop() any     { old := *q; x := old[len(old)-1]; *q = old[:len(old)-1]; return x }

// ways looks for the widest way from a door to every other opening and every piece, as a round thing would roll there,
// and names the narrowest place on it.
func (f *finder) ways() {
	all := []obstacle{{ring: f.ring}}
	for i := range f.Pieces {
		p := &f.Pieces[i]
		if p.flatKnown() && p.low < f.floor+overhead && !(p.tallKnown() && p.high < f.floor+flat) {
			all = append(all, obstacle{p.ID, p.Name, p.hull})
		}
	}
	for _, x := range f.Fixed {
		if len(x.hull) > 0 && x.low < f.floor+overhead {
			all = append(all, obstacle{x.ID, x.Name, x.hull})
		}
	}
	if len(f.Pieces) == 0 {
		return
	}
	start := -1
	for i, o := range f.Openings {
		if o.Kind != "window" && (start < 0 || plane.R1(plane.Dist(o.a, o.b)) > plane.R1(plane.Dist(f.Openings[start].a, f.Openings[start].b))) {
			start = i
		}
	}
	if start < 0 {
		f.missing("No door is recorded, so nobody can say how wide the ways are.")
		return
	}
	low, high := f.ring.Bounds()
	cell := max(finest, (high[0]-low[0])/mostCells, (high[1]-low[1])/mostCells)
	nx, ny := int((high[0]-low[0])/cell)+1, int((high[1]-low[1])/cell)+1
	at := func(c int) plane.P2 {
		return plane.P2{low[0] + (float64(c%nx)+0.5)*cell, low[1] + (float64(c/nx)+0.5)*cell}
	}
	free, next := make([]float64, nx*ny), make([]int, nx*ny)
	boxes := make([][2]plane.P2, len(all))
	for k, o := range all {
		boxes[k][0], boxes[k][1] = o.ring.Bounds()
	}
	for c := range free {
		p := at(c)
		if !f.ring.Contains(p) {
			continue
		}
		_, best := f.ring.Nearest(p)
		for k := 1; k < len(all) && best > 0; k++ {
			dx := max(boxes[k][0][0]-p[0], p[0]-boxes[k][1][0], 0)
			dy := max(boxes[k][0][1]-p[1], p[1]-boxes[k][1][1], 0)
			if math.Hypot(dx, dy) >= best {
				continue
			}
			if all[k].ring.Contains(p) {
				best = 0
			} else if _, d := all[k].ring.Nearest(p); d < best {
				best, next[c] = d, k
			}
		}
		free[c] = plane.R1(best)
	}
	from := f.Openings[start]
	wide, neck, done := make([]float64, nx*ny), make([]int, nx*ny), make([]bool, nx*ny)
	q := &queue{}
	for c := range free {
		if free[c] > 0 && plane.SegmentDistance(at(c), from.a, from.b) <= free[c]+cell {
			wide[c], neck[c] = free[c], c
			heap.Push(q, place{c, free[c]})
		}
	}
	type goal struct {
		name     string
		id       string
		obstacle int      // index in all, or -1
		line     *Opening // that it leads to
		reached  int      // cell, -1: none
		hull     plane.Ring
	}
	var goals []goal
	for i := range f.Openings {
		if i != start {
			goals = append(goals, goal{name: f.Openings[i].Name, id: f.Openings[i].ID, obstacle: -1, line: &f.Openings[i], reached: -1})
		}
	}
	for k, o := range all {
		if f.piece(o.id) != nil {
			goals = append(goals, goal{name: o.name, id: o.id, obstacle: k, reached: -1, hull: o.ring})
		}
	}
	for left := len(goals); q.Len() > 0 && left > 0; {
		x := heap.Pop(q).(place)
		c := x.cell
		if done[c] {
			continue
		}
		done[c] = true
		for i := range goals {
			g := &goals[i]
			if g.reached < 0 && (g.obstacle >= 0 && next[c] == g.obstacle || g.line != nil && plane.SegmentDistance(at(c), g.line.a, g.line.b) <= free[c]+cell) {
				g.reached = c
				left--
			}
		}
		for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			i, j := c%nx+d[0], c/nx+d[1]
			if i < 0 || j < 0 || i >= nx || j >= ny {
				continue
			}
			n := j*nx + i
			w := min(wide[c], free[n])
			if done[n] || w <= wide[n] {
				continue
			}
			wide[n], neck[n] = w, neck[c]
			if free[n] < wide[c] {
				neck[n] = n
			}
			heap.Push(q, place{n, w})
		}
	}
	type narrowness struct {
		a, b  int
		mm    float64
		goals []goal
	}
	var places []narrowness
	for _, g := range goals {
		if g.reached < 0 {
			if g.line == nil && slices.ContainsFunc(all[1:], func(o obstacle) bool {
				return o.id != g.id && !slices.ContainsFunc(g.hull, func(p plane.P2) bool { _, d := o.ring.Nearest(p); return !o.ring.Contains(p) && d > atLeast })
			}) {
				continue // it stands on or under something else, such as a chair at a table
			}
			f.add("passage", 0, []string{from.ID, g.id}, "No way leads from %s to %s.", from.Name, g.name)
			continue
		}
		width := 2 * wide[g.reached]
		if width >= narrow {
			continue
		}
		a, b, exact := between(all, at(neck[g.reached]), next[neck[g.reached]])
		if math.Abs(exact-width) <= 2*cell {
			width = exact
		}
		width = math.Round(width)
		i := slices.IndexFunc(places, func(p narrowness) bool { return p.a == a && p.b == b && math.Abs(p.mm-width) <= cell })
		if i < 0 {
			places, i = append(places, narrowness{a, b, width, nil}), len(places)
		}
		places[i].goals = append(places[i].goals, g)
	}
	for _, p := range places {
		objects, names := []string{}, []string{}
		for _, k := range []int{p.a, p.b} {
			if id := all[k].id; id != "" && !slices.Contains(objects, id) {
				objects = append(objects, id)
			}
		}
		for _, g := range p.goals {
			if names = append(names, g.name); !slices.Contains(objects, g.id) {
				objects = append(objects, g.id)
			}
		}
		way := strings.Join(names, ", ")
		switch { // the walls are the first obstacle, and a before b
		case p.b == 0:
			f.add("passage", p.mm, objects, "%s cm wide between two walls, on the widest way from %s to: %s.", f.cm(p.mm), from.Name, way)
		case p.a == 0:
			f.add("passage", p.mm, objects, "%s cm wide between the wall and %s, on the widest way from %s to: %s.", f.cm(p.mm), all[p.b].name, from.Name, way)
		default:
			f.add("passage", p.mm, objects, "%s cm wide between %s and %s, on the widest way from %s to: %s.", f.cm(p.mm), all[p.a].name, all[p.b].name, from.Name, way)
		}
	}
}

// between finds the two things on both sides of a narrow place, and how far they are apart.
func between(all []obstacle, p plane.P2, nearest int) (a, b int, gap float64) {
	first, _ := all[nearest].ring.Nearest(p)
	away := first.Sub(p)
	b, gap = nearest, math.Inf(1)
	var second plane.P2
	for k, o := range all {
		for i, x := range o.ring {
			y := o.ring[(i+1)%len(o.ring)]
			s := plane.Ring{x, y}
			q, d := s.Nearest(p)
			if d < gap && q.Sub(p).Dot(away) < 0 {
				b, gap, second = k, d, q
			}
		}
	}
	if math.IsInf(gap, 1) {
		return nearest, nearest, gap
	}
	gap = plane.Dist(first, second)
	if a != b && nearest != b { // the exact distance between the two, not the one through this place
		best := math.Inf(1)
		for _, x := range [2][2]int{{nearest, b}, {b, nearest}} {
			for _, q := range all[x[0]].ring {
				if _, d := all[x[1]].ring.Nearest(q); plane.Dist(q, p) < 2*gap {
					best = min(best, d)
				}
			}
		}
		gap = min(gap, best)
	}
	return min(nearest, b), max(nearest, b), gap
}
