package draw

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	onWall = 150 // mm; a device this close to a wall hangs on it
	inWall = 300 // mm; lines are shown when they run up to this far behind the surface
)

// roomWall is one side of a room seen from inside. Views of it are in (s, z): s runs from the left corner, z from the
// finished floor.
type roomWall struct {
	m      *Model
	room   *geometry.Room
	letter string
	side         // left and right corner
	u      p2    // from left to right
	frame  frame // looks at the wall
	zero   float64
}

// wallsOf lists the sides in the order in which they are seen when turning clockwise, starting with the longest one.
func (m *Model) wallsOf(r *geometry.Room) []*roomWall {
	all := sides(m.kit.Inner(r.Polygon))
	slices.Reverse(all)
	start := 0
	for i, s := range all {
		all[i] = side{s.q, s.p}
		if even(s.length()) > even(all[start].length()) {
			start = i
		}
	}
	zero, ok := m.floorLevel(r)
	if s := m.storey[r.Storey]; !ok && s != nil { // a shaft or a void has no floor of its own
		zero = known(s.Elevation.Value)
	}
	var result []*roomWall
	for _, s := range slices.Concat(all[start:], all[:start]) {
		if s.length() <= 50 {
			continue
		}
		n := len(result)
		letter := string(rune('A' + n%26))
		if n >= 26 {
			letter = "A" + letter
		}
		u := plane.Unit(s.p, s.q)
		result = append(result, &roomWall{m, r, letter, s, u, frame{s.p, plane.Left(u)}, zero})
	}
	return result
}

// profile is the line of the floor or ceiling along the wall, 5 mm in front of it.
func (w *roomWall) profile(facets [][]p3) []p2 {
	length := w.length()
	found := map[float64]float64{}
	depth := func(p p3) float64 { return w.frame.depth(p.Plan()) + 5 }
	for _, f := range facets {
		for _, t := range triangles(f) {
			for i := range t {
				p, q := f[t[i]], f[t[(i+1)%3]]
				if a, b := depth(p), depth(q); (a < 0) != (b < 0) {
					at := crossing(p, q, a, b)
					if s := w.frame.s(at.Plan()); s >= -20 && s <= length+20 {
						found[even(min(max(s, 0), length))] = at[2] - w.zero
					}
				}
			}
		}
	}
	var points []p2
	for s, z := range found {
		points = append(points, p2{s, z})
	}
	if len(points) == 0 {
		return nil
	}
	slices.SortFunc(points, p2.Compare)
	if points[0][0] > 0 {
		points = slices.Insert(points, 0, p2{0, points[0][1]})
	}
	if last := points[len(points)-1]; last[0] < length-1 {
		points = append(points, p2{even(length), last[1]})
	}
	return points
}

func (w *roomWall) outline() shape {
	floor, ceiling := w.profile(w.room.Floor.Facets), w.profile(w.room.Ceiling.Facets)
	height := cmp.Or(w.room.ClearHeight.Max, 2500)
	if floor == nil {
		floor = []p2{{0, 0}, {w.length(), 0}}
	}
	if ceiling == nil {
		ceiling = []p2{{0, height}, {w.length(), height}}
	}
	slices.Reverse(ceiling)
	return w.m.kit.Inner(append(floor, ceiling...))
}

type wallOpening struct {
	*geometry.Opening // as seen from this side
	quad              [4]p2
}

func (w *roomWall) openings() []wallOpening {
	var result []wallOpening
	for _, o := range w.m.openings {
		for i, quad := range [][4]p3{o.QuadInside, o.QuadOutside} {
			if o.Rooms[i] == nil || *o.Rooms[i] != w.room.ID ||
				plane.SegmentDistance(plane.Mid(quad[0].Plan(), quad[1].Plan()), w.p, w.q) >= 20 {
				continue
			}
			x := wallOpening{Opening: o}
			for k, p := range quad {
				x.quad[k] = p2{w.frame.s(p.Plan()), p[2] - w.zero}
			}
			if q := x.quad; q[0][0] > q[1][0] {
				x.quad, x.Opening = [4]p2{q[1], q[0], q[3], q[2]}, mirrored(o)
			}
			result = append(result, x)
		}
	}
	slices.SortStableFunc(result, func(a, b wallOpening) int { return compare(a.quad[0][0], b.quad[0][0]) })
	return result
}

// mirrored is an opening as seen from the other side.
func mirrored(o *geometry.Opening) *geometry.Opening {
	other := func(end *int) *int {
		if end == nil {
			return nil
		}
		return new(1 - *end)
	}
	result := *o
	result.Hinge = other(o.Hinge)
	if o.Glass != nil {
		glass, wide := *o.Glass, plane.Dist(o.QuadInside[0].Plan(), o.QuadInside[1].Plan())
		glass.Panes = nil
		for _, x := range o.Glass.Panes {
			glass.Panes = append(glass.Panes, [4]float64{wide - x[2], x[1], wide - x[0], x[3]})
		}
		result.Glass = &glass
	}
	result.Sashes = make([]building.Sash, len(o.Sashes))
	for i, s := range o.Sashes {
		result.Sashes[i] = building.Sash{From: 1 - s.To, To: 1 - s.From, Kind: s.Kind, Hinge: other(s.Hinge)}
	}
	return &result
}

type wallDevice struct {
	*geometry.Node
	system *geometry.System
	at     p2
}

func (w *roomWall) devices() []wallDevice {
	most := cmp.Or(w.room.ClearHeight.Max, 1e9)
	var result []wallDevice
	for _, s := range w.m.systems {
		for _, n := range s.Nodes {
			if n.Room != w.room.ID || !w.m.shows(n.State) || n.Surface != nil || n.Mount == "ceiling" || n.Mount == "floor" ||
				strings.HasSuffix(n.Type, ":junction") {
				continue
			}
			at := n.Position.Plan()
			height := settled(n.Position[2] - w.zero)
			if height < 0 || height > most { // below the floor or above the ceiling
				continue
			}
			if settled(plane.SegmentDistance(at, w.p, w.q)) < onWall && math.Abs(plane.Unit(p2{}, n.Direction).Dot(w.u)) > 0.7 {
				result = append(result, wallDevice{n, s, p2{w.frame.s(at), height}})
			}
		}
	}
	slices.SortStableFunc(result, func(a, b wallDevice) int {
		return cmp.Or(compare(even(a.at[0]), even(b.at[0])), compare(a.at[1], b.at[1]),
			cmp.Compare(a.ID, b.ID))
	})
	return result
}

type wallLine struct {
	planned          bool
	id, layer, color string
	lines            []line
}

// lines are the pipes and cables in or on this wall, each one with all its pieces.
func (w *roomWall) lines(body []area) []*wallLine {
	var result []*wallLine
	for _, s := range w.m.systems {
		for _, g := range s.Segments {
			if !w.m.shows(g.State) {
				continue
			}
			x := &wallLine{id: g.ID, layer: layerOf(s), color: w.m.colorOf(s.Type), planned: g.State == building.Planned}
			for i := 1; i < len(g.Polyline); i++ {
				var ends line
				for _, p := range g.Polyline[i-1 : i+1] {
					if d := settled(w.frame.depth(p.Plan())); d >= -onWall && d <= inWall {
						ends = append(ends, p2{w.frame.s(p.Plan()), p[2] - w.zero})
					}
				}
				if len(ends) < 2 || ends.Length() <= 1 {
					continue
				}
				inside, _ := ends.Split(body)
				for _, l := range inside {
					if l.Length() > 1 {
						x.lines = append(x.lines, l)
					}
				}
			}
			if x.lines != nil {
				result = append(result, x)
			}
		}
	}
	return result
}

// drawServices shows there and back in one conduit as one dashed line.
func (w *roomWall) drawServices(c *Canvas, body []area) {
	drawn := map[string][]area{}
	for _, x := range w.lines(body) {
		dash, key := "hidden", x.layer
		if x.planned { // never merged away behind a line that is there
			dash, key = plannedDash, x.layer+" planned"
		}
		var rest []line
		for _, l := range plane.Merge(x.lines) {
			_, outside := l.Split(drawn[key])
			rest = append(rest, outside...)
		}
		for _, l := range x.lines {
			drawn[key] = append(drawn[key], w.m.kit.Around(l, 3, false).Areas()...)
		}
		for _, l := range plane.Merge(rest) {
			if l.Length() > 1 {
				c.lines([]line{l}, Style{x.layer, "visible", dash, x.color, x.id})
				c.takeLines(c.mm(0.3), 0.2, l)
			}
		}
	}
}

func (w *roomWall) drawElements(c *Canvas, body shape) {
	k := w.m.kit
	room := k.Grow(k.Inner(w.room.Polygon), 5)
	for _, e := range w.m.elements {
		if !slices.Contains(e.Storeys, w.room.Storey) || e.Type == "core:ceiling_void" || w.m.carries(e) {
			continue
		}
		k.At(e.ID)
		for _, x := range e.Solids {
			foot := w.m.footOf([]geometry.Solid{x})
			if gapTo(foot, w.side) >= 20 || foot.Gap(room) > 0 {
				continue
			}
			var points []p2
			for _, p := range slices.Concat(x.Bottom, x.Top) {
				points = append(points, p2{w.frame.s(p.Plan()), p[2] - w.zero})
			}
			if s := k.Intersection(plane.Hull(points...), body); s.Area() > 100 {
				c.outline(s, ink("A-ELEMENT", "visible").of(e.ID))
				c.take(s, 0.5, 0)
			}
		}
	}
}

// around is a circle as a counter-clockwise ring.
func around(centre p2, radius float64) ring {
	r := make(ring, 64)
	for i := range r {
		sin, cos := math.Sincos(float64(i) * math.Pi / 32)
		r[i] = p2{centre[0] + radius*cos, centre[1] + radius*sin}
	}
	return r
}

// drawDevices shows each device to scale with its number beside it.
func (w *roomWall) drawDevices(c *Canvas, devices []wallDevice, numbers map[string]int) {
	var placed []p2
	r := c.mm(1.7)
	for _, d := range devices {
		x, z, width, height := d.at[0], d.at[1], d.Size[0], d.Size[2]
		style := Style{Layer: layerOf(d.system), Pen: "thin", Color: w.m.colorOf(d.system.Type), ID: d.ID}
		if !d.Determined {
			style.Dash = "undetermined"
		}
		box := rectangle(x-width/2, z-height/2, x+width/2, z+height/2) // the position is the middle of the back
		c.ring(style, "", box...)
		c.takeRing(box, 1, 0.3)
		centre := p2{x, z + height/2 + r}
	search:
		for i := range 7 {
			away := r + c.mm(0.6) + float64(i)*c.mm(1.8)
			for _, a := range []float64{45, 90, 135, 0, 180, 270} {
				sin, cos := sincos(a)
				at := p2{x, z + sin*(height/2+away)}
				if math.Abs(cos) > 0.1 {
					at[0] += cos * (width/2 + away)
				}
				near := slices.ContainsFunc(placed, func(o p2) bool { return plane.Dist(at, o) <= 2*r+c.mm(0.3) })
				if !near && c.cost(around(at, r+c.mm(0.2))) < 0.25 {
					centre = at
					break search
				}
			}
		}
		placed = append(placed, centre)
		c.line(Style{Layer: style.Layer, Pen: "hatch", Color: style.Color}, d.at, centre)
		c.circle(centre, r, ink("A-NUMBER", "dim").of(d.ID), white)
		number := c.letter(centre, strconv.Itoa(numbers[d.ID]), small, ink("A-NUMBER", "thin").of(d.ID))
		number.Bold = true
		c.text(number)
	}
}

func (w *roomWall) draw(scale float64, numbers map[string]int) *Canvas {
	c, m := newCanvas(scale, w.m.numbers), w.m
	body := w.outline()
	c.outline(body, ink("A-ROOM-WALL", "cut"))
	w.drawServices(c, body.Areas())
	w.drawElements(c, body)
	w.drawMembers(c, body)
	openings, devices := w.openings(), w.devices()
	var holes []shape
	for _, o := range openings {
		drawOpening(c, m, o)
		holes = append(holes, plane.Polygon(o.quad[:]))
		c.take(holes[len(holes)-1], 0.3, 0)
	}
	w.drawDevices(c, devices, numbers)
	w.foundLines(c)
	below := w.dimensions(c, body, openings, devices)

	size := squareMetres(body.Area()/1e6, m)
	if len(holes) > 0 {
		net := body.Area() - m.kit.Intersection(m.kit.Union(holes...), body).Area()
		size += ", " + m.t.word["net"] + " " + squareMetres(net/1e6, m)
	}
	below -= c.mm(7)
	name := c.letter(p2{0, below}, m.t.word["wall"]+" "+w.letter, 3.5, ink("A-ROOM-TEXT", "thin"))
	name.Align, name.Bold = Left, true
	c.text(name)
	text := c.letter(p2{0, below - c.mm(5)}, size, 2, ink("A-ROOM-TEXT", "thin"))
	text.Align = Left
	c.text(text)
	return c
}

// dimensions returns the height of the lowest dimension line.
func (w *roomWall) dimensions(c *Canvas, body shape, openings []wallOpening, devices []wallDevice) float64 {
	length := w.length()
	_, corner := body.Bounds()
	top := corner[1]
	parts := []quality{ofRoom(w.room)}
	jambs, heights := []float64{0, length}, []float64{0}
	for _, o := range openings {
		parts = append(parts, quality{provenance: o.Provenance})
		for _, p := range o.quad[:2] {
			if p[0] > 2 && p[0] < length-2 {
				jambs = append(jambs, p[0])
			}
		}
		heights = append(heights, o.quad[0][1], o.quad[2][1])
	}
	across, up := step(parts...), step(append(slices.Clone(parts[1:]), ofClear(w.room.ClearHeight))...)
	right := p2{1, 0}
	y := -c.mm(8)
	if jambs = distinct(jambs, 2); len(jambs) > 2 {
		c.chain(rowAlong(p2{}, right, jambs, p2{0, y}, across))
		y -= c.mm(8)
	}
	c.chain(rowAlong(p2{}, right, []float64{0, length}, p2{0, y}, across))
	places := []float64{0, length}
	for _, d := range devices {
		if d.at[0] > 5 && d.at[0] < length-5 {
			places = append(places, even(d.at[0]))
		}
	}
	if places = distinct(places, 15); len(places) > 2 {
		x := rowAlong(p2{0, top}, right, places, p2{0, top + c.mm(8)}, across)
		x.layer = "A-DIMS-DEVICES"
		c.chain(x)
	}
	left, end := top, top
	if ceiling := w.profile(w.room.Ceiling.Facets); ceiling != nil {
		left, end = ceiling[0][1], ceiling[len(ceiling)-1][1]
	}
	c.chain(rowAlong(p2{}, p2{0, 1}, []float64{0, left}, p2{-c.mm(8), 0}, up))
	if heights = distinct(append(heights, end), 5); len(heights) > 2 {
		c.chain(rowAlong(p2{length, 0}, p2{0, 1}, heights, p2{length + c.mm(8), 0}, up))
	}
	return y
}

func drawOpening(c *Canvas, m *Model, o wallOpening) {
	quad, kind, thin := o.quad, m.symbol(o.Type), ink("A-OPENING", "dim").of(o.ID)
	c.ring(ink("A-OPENING", "visible").of(o.ID), "", quad[:]...)
	if kind != "core:window" && kind != "core:door" {
		c.line(thin, quad[0], quad[2])
		c.line(thin, quad[1], quad[3])
		return
	}
	on := func(p p2) p2 { return side{side{quad[0], quad[1]}.at(p[0]), side{quad[3], quad[2]}.at(p[0])}.at(p[1]) }
	usual, foot := "fixed", 1.0
	if kind == "core:door" {
		usual, foot = "turn", 0
	}
	for _, x := range panesOf(o.Opening) {
		c.ring(thin, "", on(p2{x[0], x[1]}), on(p2{x[2], x[1]}), on(p2{x[2], x[3]}), on(p2{x[0], x[3]}))
	}
	fz := min(0.2, 70/plane.Dist(quad[1], quad[2]))
	for _, s := range sashesOf(o.Opening, usual, o.Hinge) {
		x0, x1 := pane(s, min(0.2, 70/plane.Dist(quad[0], quad[1])))
		z0, z1 := fz*foot, 1-fz
		c.ring(thin, "", on(p2{x0, z0}), on(p2{x1, z0}), on(p2{x1, z1}), on(p2{x0, z1}))
		for _, l := range swings(s, x0, x1, z0, z1) {
			for i, p := range l {
				l[i] = on(p)
			}
			c.line(ink("A-OPENING", "hatch").dashed("hidden").of(o.ID), l...)
		}
	}
}

// onlyRoom is the same model with nothing but one room and what belongs to it.
func (m *Model) onlyRoom(r *geometry.Room) *Model {
	k, part := m.kit, *m
	room := k.Inner(r.Polygon)
	core := k.Grow(room, -20)
	part.rooms, part.roofs = []*geometry.Room{r}, nil
	part.openings, part.walls, part.elements, part.stairs, part.systems = nil, nil, nil, nil, nil
	walls := map[string]bool{}
	for _, o := range m.openings {
		if sameText(o.Rooms[0], &r.ID) || sameText(o.Rooms[1], &r.ID) {
			part.openings = append(part.openings, o)
			walls[o.Wall] = true
		}
	}
	for _, w := range m.wallsOn(r.Storey) {
		if walls[w.ID] || slices.ContainsFunc(w.Footprint, func(x ring) bool { return k.Inner(x).Gap(room) < 10 }) {
			part.walls = append(part.walls, w)
		}
	}
	for _, e := range m.elements {
		if e.Object != "" && sameText(e.Room, &r.ID) || slices.ContainsFunc(e.Solids, func(s geometry.Solid) bool { return m.inner(s.Bottom).Gap(core) <= 0 }) {
			part.elements = append(part.elements, e)
		}
	}
	for _, s := range m.stairs {
		if k.Inner(s.Footprint).Gap(core) <= 0 {
			part.stairs = append(part.stairs, s)
		}
	}
	for _, s := range m.systems {
		system := *s
		system.Nodes = slices.DeleteFunc(slices.Clone(s.Nodes), func(n *geometry.Node) bool { return n.Room != r.ID })
		part.systems = append(part.systems, &system)
	}
	return &part
}

const largestSheet = 1189 * 841

// roomDrawing is one room on a sheet: plan and all walls unrolled, for drilling, tiling and furniture. Without a
// scale it takes the largest usual one that still fits on A3, or a larger one on A2.
func (m *Model) roomDrawing(id string, scale float64) (*drawing, error) {
	type try struct{ scale, largest float64 }
	tries := []try{{20, 420 * 297}, {25, 594 * 420}, {50, 594 * 420}, {100, largestSheet}}
	if scale > 0 {
		tries = []try{{scale, largestSheet}}
	}
	for _, t := range tries {
		if d := m.roomSheet(m.room[id], t.scale, t.largest); d != nil {
			return d, nil
		}
	}
	return nil, tooLarge()
}

// roomSheet returns nil when the room needs more paper than the largest area in mm².
func (m *Model) roomSheet(room *geometry.Room, scale, largest float64) *drawing {
	walls, polygon, word := m.wallsOf(room), m.kit.Inner(room.Polygon), m.t.word
	low, high := polygon.Bounds()
	size := (high[0] - low[0]) * (high[1] - low[1])
	for _, w := range walls {
		size += w.outline().Area()
	}
	if size > largest*scale*scale {
		return nil // the bare views alone are larger than the paper
	}
	p := m.onlyRoom(room).newPlan(room.Storey, scale)
	p.clip = m.kit.Offset(polygon, max(450, scale*9))
	for _, w := range walls { // texts leave the places of the symbols free that come last
		for _, d := range w.devices() {
			if at := d.Position.Plan(); !sanitary[d.Type] {
				p.takeRing(strip(at, at.Add(p.mm(3.6), plane.Left(d.Direction)), p.mm(2)), 1.5, 0.6)
			}
		}
	}
	p.draw()
	numbers := map[string]int{}
	var rows [][]string
	for _, w := range walls {
		rows = append(rows, p.wallLetter(w, numbers)...)
	}
	views := []*Canvas{p.Canvas}
	for _, w := range walls {
		views = append(views, w.draw(scale, numbers))
	}
	var blocks []*Canvas
	if len(p.used) > 0 {
		blocks = append(blocks, m.materialLegend(p.used, p.Scale <= 50))
	}
	head := []string{
		word["number"], word["device"], word["wall"], word["from_left"], word["above_floor"], word["circuits"],
	}
	for part := range slices.Chunk(rows, 26) {
		blocks = append(blocks, table(word["devices"], head, part, []float64{12, 58, 16, 22, 24, 48}))
	}
	notes := append(m.lostLines(room.Storey, room.ID), word["drilling_note"], word["unrolled_note"])
	notes = append(notes, m.linesLeftOut(func(x lostLine) bool { return slices.Contains(x.rooms, room.ID) })...)
	d := &drawing{
		canvas: p.Canvas, title: word["room"] + " " + m.name(room.Named), name: "room-" + shortID(room.ID, "r-"),
		storeys: []string{room.Storey}, subtitle: m.name(m.storey[room.Storey].Named), north: true,
		blocks: append(blocks, m.keyPlan(nil, nil, room.ID)), notes: notes,
	}
	sizes, corners := make([]p2, len(views)), make([]p2, len(views))
	for i, v := range views {
		low, high := v.bounds()
		sizes[i], corners[i] = p2{}.Add(1/scale, high.Sub(low)), p2{low[0], high[1]}
	}
	a, places := pack(sizes, m.blockHeights(d), largest)
	if a == nil {
		return nil
	}
	whole := newCanvas(scale, m.numbers)
	for i, v := range views {
		whole.paste(v, p2{}.Add(scale, places[i]).Sub(corners[i]))
	}
	d.canvas, d.arranged = whole, a
	return d
}

// wallLetter writes the letter of a wall on the plan and draws its devices there. It numbers them and returns their
// rows in the table.
func (p *plan) wallLetter(w *roomWall, numbers map[string]int) [][]string {
	m, middle, out := p.m, plane.Mid(w.p, w.q), p2{w.u[1], -w.u[0]}
	var spots []spot
	for _, away := range []float64{4, 7.5, 11} {
		for _, d := range []float64{0, 0.2, -0.2, 0.35, -0.35} {
			spots = append(spots, spot{middle.Add(p.mm(away), out).Add(d*w.length(), w.u), w.letter, 0})
		}
	}
	p.place(spots, lettering{style: ink("A-ROOM-LETTER", "thin"), height: 3.5, bold: true, mask: true})
	var rows [][]string
	for _, d := range w.devices() {
		if numbers[d.ID] > 0 {
			continue
		}
		numbers[d.ID] = len(numbers) + 1
		by := step(quality{d.Provenance, d.Sigma})
		rows = append(rows, []string{
			strconv.Itoa(numbers[d.ID]), cmp.Or(m.name(d.Named), m.deviceName(d.Type, detects(d.Type, d.Props))), w.letter,
			m.numbers.metres(d.at[0], by), m.numbers.metres(d.at[1], by), m.name(d.system.Named),
		})
		if !sanitary[d.Type] {
			style := Style{Layer: layerOf(d.system), Pen: "thin", Color: m.colorOf(d.system.Type), ID: d.ID}
			p.device(d.Type, detects(d.Type, d.Props), d.Position.Plan(), d.Direction, style, "wall")
		}
	}
	return rows
}
