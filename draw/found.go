package draw

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Found lines in a floor plan: magenta, broken where the height or the way on is not known, grey for what is said to be
// dead. The label says which line it is, so that the to-do list and the record can be looked up.
const (
	foundColor = "#c2187a"
	deadColor  = "#808080"
)

// foundLines draws the cables and pipes that somebody came across on this storey.
func (p *plan) foundLines() {
	for _, f := range p.m.g.Found {
		style := foundStyle(f)
		on := func(x *geometry.FoundPoint) bool { return x.Storey == p.id }
		var first *p2
		var heights []string
		for i, x := range f.Points {
			if !on(x) {
				continue
			}
			at := p2{x.P[0], x.P[1]}
			if first == nil {
				first = &at
			}
			p.circle(at, p.mm(0.7), style, "")
			if x.HeightKnown {
				heights = append(heights, p.Numbers.decimal((x.P[2]-p.zero)/1000, 2))
			} else {
				heights = append(heights, "?")
			}
			if i+1 < len(f.Points) && on(f.Points[i+1]) {
				line := style
				if !x.Joined || !x.HeightKnown || !f.Points[i+1].HeightKnown {
					line = line.dashed("undetermined")
				}
				p.line(line, at, p2{f.Points[i+1].P[0], f.Points[i+1].P[1]})
			}
		}
		if first == nil {
			continue
		}
		// the way on, where the direction is known; else the label says it
		stub := func(end, from int) {
			a, b := f.Points[end], f.Points[from]
			dx, dy := a.P[0]-b.P[0], a.P[1]-b.P[1]
			if length := math.Hypot(dx, dy); on(a) && length > 1 {
				tip := p2{a.P[0] + dx/length*350, a.P[1] + dy/length*350}
				p.line(style.dashed("undetermined"), p2{a.P[0], a.P[1]}, tip)
				p.text(p.letter(tip, "?", 3, style))
			}
		}
		if n := len(f.Points); n > 1 && f.OpenStart {
			stub(0, 1)
		}
		if n := len(f.Points); n > 1 && f.OpenEnd {
			stub(n-1, n-2)
		}
		text := p.m.foundLabel(f, heights, f.OpenStart || f.OpenEnd)
		var spots []spot
		for _, d := range []float64{3, -3, 7, -7, 11, -11} {
			spots = append(spots, spot{at: p2{first[0], first[1] + p.mm(d)}, value: text})
		}
		p.place(spots, lettering{style: style, mask: true, apart: true})
	}
}

func foundStyle(f *geometry.Found) Style {
	style := Style{Layer: "A-FOUND", Pen: "visible", Color: foundColor, ID: f.ID}
	if f.Live == "dead" {
		style = style.in(deadColor).dashed("hidden")
	}
	return style
}

// foundLabel names a found line; on tells whether it goes on to where nobody knows.
func (m *Model) foundLabel(f *geometry.Found, heights []string, on bool) string {
	word := m.t.word
	parts := []string{word["found"] + " " + strconv.Itoa(f.Number), strings.TrimSpace(f.Look + " " + f.Size),
		"h " + strings.Join(heights, " / ") + " m"}
	if f.Live == "dead" {
		parts = append(parts, strings.ReplaceAll(word["found_dead"], "{who}", cmp.Or(f.By, word["found_nobody"])))
	}
	if on {
		parts = append(parts, word["found_on"])
	}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
}

// foundLines draws the found lines on this wall, by the rule of the plan: broken where the height or the way is not
// known. Where nobody knows the height, the whole height of the wall is marked. Lines seen from the room behind count as
// far as recorded ones do.
func (w *roomWall) foundLines(c *Canvas) {
	if len(w.m.g.Found) == 0 {
		return
	}
	all := w.m.wallsOf(w.room)
	top := cmp.Or(w.room.ClearHeight.Max, 2500)
	for _, f := range w.m.g.Found {
		style := foundStyle(f)
		at := func(x foundPlace) p2 { return p2{w.frame.s(x.P.Plan()), x.P[2] - w.zero} }
		draw := func(s Style, points ...p2) {
			c.line(s, points...)
			c.takeLines(c.mm(0.3), 1, points)
		}
		var first *p2
		var heights []string
		open, other, over := false, false, false
		// stub shows where a line goes on that nobody has followed; the direction is the one it has here
		stub := func(end, from foundPlace) {
			a, b := at(end), at(from)
			if length := plane.Dist(a, b); end.HeightKnown && from.HeightKnown && length > 1 && !(end.behind && a[1] > top) {
				tip := a.Add(350, plane.Unit(b, a))
				tip = p2{min(max(tip[0], 0), w.length()), min(max(tip[1], 0), top)}
				draw(style.dashed("undetermined"), a, tip)
				c.text(c.letter(tip, "?", 3, style))
			}
		}
		places, last := w.places(all, f), -1
		for i, x := range places {
			if !x.here {
				continue
			}
			other = other || x.behind && w.frame.depth(x.P.Plan()) > 0
			p := at(x)
			above := x.behind && x.HeightKnown && p[1] > top // over the ceiling of this room: only the label tells of it
			if x.HeightKnown {
				if !x.cut && !above {
					c.circle(p, c.mm(0.7), style, "")
				}
				if x.of != last { // of a piece the heights are those where it was seen
					heights = append(heights, c.Numbers.decimal((f.Points[x.of].P[2]-w.zero)/1000, 2))
				}
			} else {
				draw(style.dashed("undetermined"), p2{p[0], 0}, p2{p[0], top})
				p[1] = top / 2
				if x.of != last {
					heights = append(heights, "?")
				}
			}
			last = x.of
			if first == nil {
				first, over = &p2{p[0], p[1]}, above
				if above {
					first[1] = top
				}
			}
			before, after := i > 0 && places[i-1].here, i+1 < len(places) && places[i+1].here
			if after && !x.HeightKnown && !places[i+1].HeightKnown { // anywhere between the two
				s := at(places[i+1])[0]
				for _, z := range []float64{c.mm(1), top - c.mm(1)} {
					draw(style.dashed("undetermined"), p2{p[0], z}, p2{s, z})
				}
			} else if after {
				next, line := at(places[i+1]), style
				if !x.Joined || !x.HeightKnown || !places[i+1].HeightKnown {
					line = line.dashed("undetermined")
				}
				if !x.HeightKnown {
					p[1] = next[1]
				} else if !places[i+1].HeightKnown {
					next[1] = p[1]
				}
				hidden := false
				if x.behind && places[i+1].behind {
					if p[1] > top && next[1] > top {
						hidden = true
					} else if p[1] > top {
						p = p2{p[0] + (next[0]-p[0])*(p[1]-top)/(p[1]-next[1]), top}
					} else if next[1] > top {
						next = p2{next[0] + (p[0]-next[0])*(next[1]-top)/(next[1]-p[1]), top}
					}
				}
				if !hidden {
					draw(line, p, next)
					if (x.cut || places[i+1].cut) && plane.Dist(p, next) < c.mm(1) { // it crosses the wall
						c.circle(next, c.mm(0.7), style, "")
					}
				}
			}
			if x.cut { // the line goes on as it was seen, only not behind this wall
				continue
			}
			if !before && (x.of > 0 || f.OpenStart) {
				if open = true; after {
					stub(x, places[i+1])
				}
			}
			if !after && (x.of+1 < len(f.Points) || f.OpenEnd) {
				if open = true; before {
					stub(x, places[i-1])
				}
			}
		}
		if first == nil {
			continue
		}
		text := w.m.foundLabel(f, heights, open)
		if other {
			text += " · " + w.m.t.word["found_behind"]
		}
		var spots []spot
		for _, d := range []float64{3, -3, 7, -7, 11, -11} {
			if over { // not onto the dimensions over the wall
				d = -math.Abs(d)
			}
			spots = append(spots, spot{at: p2{first[0], first[1] + c.mm(d)}, value: text})
		}
		c.place(spots, lettering{style: style, mask: true, apart: true})
	}
}

// lostLines is the note about the found lines of a storey, or of one of its rooms, whose place is not known. For a room
// those in the walls of the room behind count as well.
func (m *Model) lostLines(storey, room string) []string {
	var lines []string
	add := func(number int, name string) {
		lines = append(lines, m.t.word["found"]+" "+strconv.Itoa(number)+" ("+name+")")
	}
	for _, f := range m.g.FoundUnplaced {
		if f.Storey == storey && (room == "" || f.Room == room) {
			add(f.Number, f.RoomName)
		}
	}
	for _, f := range m.g.FoundBehind {
		if f.Room == room {
			add(f.Number, f.RoomName)
		}
	}
	return append(m.warning("found_lost", lines), m.overCeilings(storey, room)...)
}

// overCeilings is the note about lines high up or below the floor in another storey that may reach this one, or one of its rooms: the height
// of a storey is missing, so nobody can tell. A storey that has no sheet of its own for that reason is named.
func (m *Model) overCeilings(storey, room string) []string {
	var lines []string
	for _, f := range m.g.FoundOver {
		if m.storeyOf[f.Room] != storey || room != "" && f.Room != room {
			continue
		}
		if line := m.t.word["found"] + " " + strconv.Itoa(f.Number) + " (" + f.RoomName + ")"; !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	if i := slices.Index(m.gone, storey); i >= 0 {
		return m.warning("found_over_storey", lines, "storey", m.name(m.left[i])) // left begins with the storeys
	}
	return m.warning("found_over", lines)
}

// foundElsewhere is the note on a drawing that does not show the found lines of its storey.
func (m *Model) foundElsewhere(storey string) []string {
	var lines []string
	for _, f := range m.g.Found {
		if slices.ContainsFunc(f.Points, func(x *geometry.FoundPoint) bool { return x.Storey == storey }) {
			lines = append(lines, m.t.word["found"]+" "+strconv.Itoa(f.Number))
		}
	}
	return m.warning("found_elsewhere", lines)
}

// warning is a note that names found lines, the first of them when there are many.
func (m *Model) warning(note string, lines []string, more ...string) []string {
	const most = 20
	if len(lines) == 0 {
		return nil
	}
	if rest := len(lines) - most; rest > 0 {
		lines = append(lines[:most], m.t.fill("found_more", "count", strconv.Itoa(rest)))
	}
	return []string{m.t.fill(note, append(more, "lines", strings.Join(lines, ", "))...)}
}

// besideWall is how far next to a wall a line behind it still counts, mm. Behind the end of a partition no room begins, and
// people on both sides of the partition can drill there.
const besideWall = 200

// foundPlace is a place of a found line as one wall of a room meets it.
type foundPlace struct {
	*geometry.FoundPoint
	of     int  // the place in the line; for a cut the one towards that end
	here   bool // it belongs on this wall
	behind bool // it was seen from another room, or from the other side of a wall that juts into this one
	cut    bool // nobody looked here: the line passes, and its known piece is cut off where the wall ends
}

// places are those of a line with the pieces between them. A piece between two places seen on the same wall is known all
// along, so it also concerns a room behind it in which neither of the two lies.
func (w *roomWall) places(all []*roomWall, f *geometry.Found) []foundPlace {
	on := func(o *roomWall, at p2) bool {
		own := plane.SegmentDistance(at, o.p, o.q)
		return own < onWall && !slices.ContainsFunc(all, func(x *roomWall) bool { return plane.SegmentDistance(at, x.p, x.q) < own-1 })
	}
	// facing: seen from the room behind, or on the other face of a thin wall that juts into this room
	facing := func(points ...*geometry.FoundPoint) bool {
		seen := func(o *roomWall) bool {
			return !slices.ContainsFunc(points, func(x *geometry.FoundPoint) bool { return !on(o, x.P.Plan()) })
		}
		switch points[0].Room {
		case "":
			return false
		case w.room.ID:
			return !seen(w) && slices.ContainsFunc(all, func(o *roomWall) bool { return o.u.Dot(w.u) < -0.7 && seen(o) })
		}
		return true
	}
	// whoever drills deep enough from here meets it as well
	behind := func(x *geometry.FoundPoint) bool {
		if !w.level(x, x) || !facing(x) {
			return false
		}
		at := func(o *roomWall, more float64) bool {
			s, depth := o.frame.s(x.P.Plan()), o.frame.depth(x.P.Plan())
			return s >= -more && s <= o.length()+more && depth > o.near(x) && depth <= inWall
		}
		return at(w, 0) || at(w, besideWall) && !slices.ContainsFunc(all, func(o *roomWall) bool { return at(o, 0) })
	}
	var result []foundPlace
	for i, x := range f.Points {
		place := foundPlace{FoundPoint: x, of: i, behind: behind(x)}
		place.here = place.behind || x.Room == w.room.ID && on(w, x.P.Plan())
		result = append(result, place)
		if i+1 == len(f.Points) {
			break
		}
		y := f.Points[i+1]
		if !x.Joined || x.Room != y.Room || !w.level(x, y) || !facing(x, y) {
			continue
		}
		from, to := w.within(x, y, 0)
		along := math.Abs(plane.Unit(x.P.Plan(), y.P.Plan()).Dot(w.u)) > 0.7
		if from > to && along && !slices.ContainsFunc(all, func(o *roomWall) bool { a, b := o.within(x, y, 0); return a <= b }) {
			from, to = w.within(x, y, besideWall)
		}
		if from > to {
			continue
		}
		cut := func(t float64, end *geometry.FoundPoint, of int) {
			p := *end
			p.P[0], p.P[1] = x.P[0]+t*(y.P[0]-x.P[0]), x.P[1]+t*(y.P[1]-x.P[1])
			if x.HeightKnown && y.HeightKnown {
				p.P[2] = x.P[2] + t*(y.P[2]-x.P[2])
			}
			p.Joined = true
			result = append(result, foundPlace{&p, of, true, true, true})
		}
		if !place.here {
			cut(from, x, i)
		}
		if !behind(y) {
			cut(to, y, i+1)
		}
	}
	return result
}

// level reports whether a line between two places can be at the height of this room. On its own storey it always counts;
// what was seen high up beside a staircase is also in the walls of the storey above, and what lies below the floor of its
// room is in those of the storey below or over their ceiling.
func (w *roomWall) level(x, y *geometry.FoundPoint) bool {
	if x.Storey == w.room.Storey {
		return true
	}
	own := w.m.storey[x.Storey]
	if own == nil || own.Elevation.Value == nil {
		return false
	}
	low, high := math.Inf(1), math.Inf(-1)
	for _, p := range []*geometry.FoundPoint{x, y} {
		if p.HeightKnown {
			low, high = min(low, p.P[2]), max(high, p.P[2])
		} else {
			low, high = min(low, p.Floor), max(high, p.Top)
		}
	}
	return (low > *own.Elevation.Value-1 || underFloor(x, y)) && high > w.zero && low < w.top(x, y)
}

// underFloor reports whether one of the places was measured below the floor of the room it was seen from.
func underFloor(places ...*geometry.FoundPoint) bool {
	return slices.ContainsFunc(places, func(x *geometry.FoundPoint) bool { return x.Room != "" && x.HeightKnown && x.P[2] < x.Floor-1 })
}

// top is how high a line of another storey still counts for this room. For one below the floor of a storey above that is
// the floor of the next storey: what lies between a ceiling and the floor over it is met by whoever drills up.
func (w *roomWall) top(x, y *geometry.FoundPoint) float64 {
	top := w.zero + cmp.Or(w.room.ClearHeight.Max, 2500)
	own := w.m.storey[x.Storey]
	if !underFloor(x, y) || own == nil || own.Elevation.Value == nil || *own.Elevation.Value <= w.zero {
		return top
	}
	floor := w.zero // of the room; it can lie below that of its storey
	if s := w.m.storey[w.room.Storey]; s != nil && s.Elevation.Value != nil {
		floor = max(floor, *s.Elevation.Value)
	}
	next := *own.Elevation.Value
	for _, s := range w.m.storey {
		if s.Elevation.Value != nil && *s.Elevation.Value > floor {
			next = min(next, *s.Elevation.Value)
		}
	}
	return max(top, next)
}

// near is the smallest depth at which something seen from another room counts. Below the wall of a storey its lower part
// may show the same surface.
func (w *roomWall) near(x *geometry.FoundPoint) float64 {
	if x.Storey != w.room.Storey {
		return -onWall
	}
	return 0
}

// within is the part of a straight piece that lies behind this wall or so far beside it, from 0 to 1; from > to when there
// is none.
func (w *roomWall) within(x, y *geometry.FoundPoint, more float64) (from, to float64) {
	to = 1
	clip := func(a, b, low, high float64) {
		if math.Abs(b-a) < 1e-6 {
			if a < low || a > high {
				from, to = 1, 0
			}
			return
		}
		t, u := (low-a)/(b-a), (high-a)/(b-a)
		from, to = max(from, min(t, u)), min(to, max(t, u))
	}
	p, q := x.P.Plan(), y.P.Plan()
	clip(w.frame.s(p), w.frame.s(q), -more, w.length()+more)
	clip(w.frame.depth(p), w.frame.depth(q), w.near(x)+1, inWall)
	if x.Storey != w.room.Storey && x.HeightKnown && y.HeightKnown {
		clip(x.P[2], y.P[2], w.zero, w.top(x, y))
	}
	return from, to
}

// FoundIn are the numbers of the found lines that the sheet of a room shows on its walls or names as not measured.
func (m *Model) FoundIn(room string) []int {
	var numbers []int
	for _, f := range m.g.FoundUnplaced {
		if f.Room == room {
			numbers = append(numbers, f.Number)
		}
	}
	for _, f := range m.g.FoundBehind {
		if f.Room == room {
			numbers = append(numbers, f.Number)
		}
	}
	if r := m.room[room]; r != nil && len(m.g.Found) > 0 {
		walls := m.wallsOf(r)
		for _, w := range walls {
			for _, f := range m.g.Found {
				if slices.ContainsFunc(w.places(walls, f), func(x foundPlace) bool { return x.here }) {
					numbers = append(numbers, f.Number)
				}
			}
		}
	}
	slices.Sort(numbers)
	return slices.Compact(numbers)
}

// Unrolls reports whether there is a sheet of a room with its walls: somebody has measured it or read it off a plan.
func (m *Model) Unrolls(room string) bool {
	return slices.ContainsFunc(m.rooms, func(r *geometry.Room) bool { return r.ID == room && m.knows(r) != unmeasured })
}
