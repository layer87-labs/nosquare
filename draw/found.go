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
	here, behind := w.sees(w.m.wallsOf(w.room))
	top := cmp.Or(w.room.ClearHeight.Max, 2500)
	for _, f := range w.m.g.Found {
		style := foundStyle(f)
		at := func(x *geometry.FoundPoint) p2 { return p2{w.frame.s(x.P.Plan()), x.P[2] - w.zero} }
		draw := func(s Style, points ...p2) {
			c.line(s, points...)
			c.takeLines(c.mm(0.3), 1, points)
		}
		var first *p2
		var heights []string
		open, other := false, false
		// stub shows where a line goes on that nobody has followed; the direction is the one it has here
		stub := func(end, from *geometry.FoundPoint) {
			a, b := at(end), at(from)
			if length := plane.Dist(a, b); end.HeightKnown && from.HeightKnown && length > 1 {
				tip := a.Add(350, plane.Unit(b, a))
				tip = p2{min(max(tip[0], 0), w.length()), min(max(tip[1], 0), top)}
				draw(style.dashed("undetermined"), a, tip)
				c.text(c.letter(tip, "?", 3, style))
			}
		}
		for i, x := range f.Points {
			if !here(x) {
				continue
			}
			other = other || behind(x)
			p := at(x)
			if x.HeightKnown {
				c.circle(p, c.mm(0.7), style, "")
				heights = append(heights, c.Numbers.decimal(p[1]/1000, 2))
			} else {
				draw(style.dashed("undetermined"), p2{p[0], 0}, p2{p[0], top})
				p[1] = top / 2
				heights = append(heights, "?")
			}
			if first == nil {
				first = &p2{p[0], p[1]}
			}
			before, after := i > 0 && here(f.Points[i-1]), i+1 < len(f.Points) && here(f.Points[i+1])
			if after && !x.HeightKnown && !f.Points[i+1].HeightKnown { // anywhere between the two
				s := at(f.Points[i+1])[0]
				for _, z := range []float64{c.mm(1), top - c.mm(1)} {
					draw(style.dashed("undetermined"), p2{p[0], z}, p2{s, z})
				}
			} else if after {
				next, line := at(f.Points[i+1]), style
				if !x.Joined || !x.HeightKnown || !f.Points[i+1].HeightKnown {
					line = line.dashed("undetermined")
				}
				if !x.HeightKnown {
					p[1] = next[1]
				} else if !f.Points[i+1].HeightKnown {
					next[1] = p[1]
				}
				draw(line, p, next)
			}
			if !before && (i > 0 || f.OpenStart) {
				if open = true; after {
					stub(x, f.Points[i+1])
				}
			}
			if !after && (i+1 < len(f.Points) || f.OpenEnd) {
				if open = true; before {
					stub(x, f.Points[i-1])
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
	return m.warning("found_lost", lines)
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
func (m *Model) warning(note string, lines []string) []string {
	const most = 20
	if len(lines) == 0 {
		return nil
	}
	if more := len(lines) - most; more > 0 {
		lines = append(lines[:most], m.t.fill("found_more", "count", strconv.Itoa(more)))
	}
	return []string{m.t.fill(note, "lines", strings.Join(lines, ", "))}
}

// sees tells which places of found lines belong on this wall, one of all walls of its room: those seen here, and those
// seen from the room behind.
func (w *roomWall) sees(all []*roomWall) (here, behind func(x *geometry.FoundPoint) bool) {
	on := func(o *roomWall, at p2) bool {
		own := plane.SegmentDistance(at, o.p, o.q)
		return own < onWall && !slices.ContainsFunc(all, func(x *roomWall) bool { return plane.SegmentDistance(at, x.p, x.q) < own-1 })
	}
	// behind: seen from the other side, and whoever drills deep enough from here meets it as well. A thin wall that juts
	// into a room has the same room on both sides.
	behind = func(x *geometry.FoundPoint) bool {
		at := x.P.Plan()
		s, depth := w.frame.s(at), w.frame.depth(at)
		if x.Room == "" || x.Storey != w.room.Storey || s < 0 || s > w.length() || depth <= 0 || depth > inWall {
			return false
		}
		return x.Room != w.room.ID || !on(w, at) && slices.ContainsFunc(all, func(o *roomWall) bool { return o.u.Dot(w.u) < -0.7 && on(o, at) })
	}
	here = func(x *geometry.FoundPoint) bool {
		return x.Room == w.room.ID && on(w, x.P.Plan()) || behind(x)
	}
	return here, behind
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
			here, _ := w.sees(walls)
			for _, f := range m.g.Found {
				if slices.ContainsFunc(f.Points, here) {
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
