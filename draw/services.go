package draw

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

var disciplineOrder = []string{"water", "heating", "power", "control", "ventilation", "gas", "exhaust", "irrigation"}

var disciplineByPrefix = map[string]string{"plumb": "water", "hvac": "heating", "elec": "power", "net": "control"}

// belowFloor: what lies this far below a floor belongs to that floor (geometry format 1.1), mm.
const belowFloor = 130

func (m *Model) discipline(s *geometry.System) string {
	prefix, _, _ := strings.Cut(s.Type, ":")
	found := cmp.Or(m.g.Types[s.Type].Discipline, disciplineByPrefix[prefix], prefix)
	if found == "water" && prefix == "hvac" {
		return "heating"
	}
	return found
}

// disciplines are the kinds of services in the building in the usual order.
func (m *Model) disciplines() []string {
	var result []string
	for _, s := range m.systems {
		if d := m.discipline(s); (len(s.Nodes) > 0 || len(s.Segments) > 0) && !slices.Contains(result, d) {
			result = append(result, d)
		}
	}
	rank := func(d string) int {
		if i := slices.Index(disciplineOrder, d); i >= 0 {
			return i
		}
		return len(disciplineOrder)
	}
	slices.SortFunc(result, func(a, b string) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b)) })
	return result
}

// layerOf is the CAD layer: elec:circuit becomes S-ELEC-CIRCUIT.
func layerOf(s *geometry.System) string {
	return "S-" + strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '-'
	}, strings.ToUpper(s.Type))
}

var hexColor = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// colorOf returns #rrggbb. A building can bring types of its own, with anything as the colour, and it ends up in files.
func (m *Model) colorOf(kind string) string {
	c := m.g.Types[kind].Color
	if c == nil || !hexColor.MatchString(*c) {
		return "#404040"
	}
	if s := *c; len(s) == 4 {
		return string([]byte{'#', s[1], s[1], s[2], s[2], s[3], s[3]})
	}
	return *c
}

// storeyRange is the range of heights of what belongs to a storey.
func (m *Model) storeyRange(storey string) (low, high float64) {
	low, high = math.Inf(-1), math.Inf(1)
	i := slices.IndexFunc(m.g.Storeys, func(s *geometry.Storey) bool { return s.ID == storey })
	if i > 0 {
		low = value(m.g.Storeys[i].Elevation) - belowFloor
	}
	if i+1 < len(m.g.Storeys) {
		high = value(m.g.Storeys[i+1].Elevation) - belowFloor
	}
	return low, high
}

// course is the horizontal run of a line within a storey and the places where it leaves the storey.
func course(polyline []p3, low, high float64) (parts []line, risers []p2) {
	var current line
	end := func() {
		if current != nil {
			parts = append(parts, current)
			current = nil
		}
	}
	low, high = settled(low), settled(high)
	for i := 1; i < len(polyline); i++ {
		p, q := polyline[i-1], polyline[i]
		a, b := settled(min(p[2], q[2])), settled(max(p[2], q[2]))
		if plane.Dist(p.Plan(), q.Plan()) < 1 { // steep
			inside := a < high && b >= low
			if inside && (a < low || b >= high) {
				risers = append(risers, p.Plan())
			}
			if !inside {
				end()
			}
			continue
		}
		if middle := settled((a + b) / 2); middle < low || middle >= high {
			end()
			continue
		}
		if current != nil && plane.Dist(current[len(current)-1], p.Plan()) > 1 {
			end()
		}
		if current == nil {
			current = line{p.Plan()}
		}
		current = append(current, q.Plan())
	}
	end()
	return parts, risers
}

// deviceType is a kind of device on a plan, for the legend.
type deviceType struct{ kind, color, detects string }

// serviceRun is one line of a services plan.
type serviceRun struct {
	run     run
	segment *geometry.Segment
	style   Style
}

// services is the floor plan pale with the lines and devices of one discipline on top.
type services struct {
	*plan
	kind            string
	systems         []*geometry.System
	numbers         map[string]int
	types           []deviceType
	placed          []p2
	risers, returns bool
	planning        bool
}

func (v *services) known(n *geometry.Node, color string) {
	what := detects(n.Type, n.Props)
	if !slices.ContainsFunc(v.types, func(t deviceType) bool { return t.kind == n.Type && t.detects == what }) {
		v.types = append(v.types, deviceType{n.Type, color, what})
	}
}

func (v *services) draw() {
	v.building()
	low, high := v.m.storeyRange(v.id)
	type place struct {
		x, y float64
		key  laneKey
	}
	house := v.m.house().Areas()
	garden := v.m.around && v.m.onGround(v.storey)
	var lines []serviceRun
	var marks []riser
	seen := map[place]bool{}
	for _, s := range v.systems {
		color, layer := v.m.colorOf(s.Type), layerOf(s)
		for _, n := range s.Nodes {
			if n.Surface != nil && n.Storey == v.id && v.m.shows(n.State) {
				v.heatedArea(n, color, layer)
			}
		}
		for _, g := range s.Segments {
			if !v.m.shows(g.State) {
				continue
			}
			parts, places := v.m.inside(g, low, high, house)
			if garden {
				for _, x := range buried(g, house) {
					parts = append(parts, x.points)
				}
			}
			back := strings.Contains(g.From+g.To, "return")
			v.returns = v.returns || back && len(parts) > 0
			style := Style{layer, "visible", "", color, g.ID}
			if back {
				style.Dash = "hidden"
			}
			if !g.Determined {
				style.Dash = "undetermined"
			}
			if g.State == building.Planned {
				style.Dash, v.planning = plannedDash, true
			}
			key := laneKey{v.numbers[s.ID], back}
			for _, l := range parts {
				lines = append(lines, serviceRun{run{key, l}, g, style})
			}
			for _, at := range places {
				here := place{even(at[0] / 20), even(at[1] / 20), key}
				if !seen[here] {
					seen[here] = true
					marks = append(marks, riser{at, style})
				}
			}
		}
	}
	runs := make([]run, len(lines))
	for i, l := range lines {
		runs[i] = l.run
	}
	for i, l := range spread(runs, v.mm(1.1)) {
		lines[i].run.points = l
		v.line(lines[i].style, l...)
		v.takeLines(v.mm(0.4), 0.25, l)
	}
	v.riserMarks(marks)
	for _, s := range v.systems {
		for _, n := range s.Nodes {
			if (n.Storey == v.id || garden && n.Ground != nil) && v.m.shows(n.State) && n.Surface == nil {
				v.node(n, s)
			}
		}
	}
	v.consumers(lines)
	if v.numbered() {
		v.numberLabels(lines)
	} else {
		v.sizeLabels(lines)
	}
	v.stamps()
}

// consumers ends the lines that lead to a device of another discipline, such as the cable of a heat pump: the device has
// no symbol on this plan, so its name stands at a stroke across the end of the line.
func (v *services) consumers(lines []serviceRun) {
	drawn, others := map[string]bool{}, map[string]*geometry.Node{}
	for _, s := range v.m.systems {
		here := slices.Contains(v.systems, s)
		for _, n := range s.Nodes {
			if here {
				drawn[n.ID] = true
			} else if n.Storey == v.id && v.m.shows(n.State) && !sanitary[n.Type] {
				others[n.ID] = n
			}
		}
	}
	named := map[string]bool{}
	for _, x := range lines {
		for _, end := range []string{x.segment.From, x.segment.To} {
			id, _, _ := strings.Cut(end, "/")
			n := others[id]
			if n == nil || drawn[id] {
				continue
			}
			l := x.run.points
			at, before := l[len(l)-1], l[len(l)-2]
			if plane.Dist(l[0], n.Position.Plan()) < plane.Dist(at, n.Position.Plan()) {
				at, before = l[0], l[1]
			}
			if plane.Dist(at, n.Position.Plan()) > v.mm(8) { // another part of the line gets there
				continue
			}
			along := plane.Unit(before, at)
			style := Style{Layer: x.style.Layer, Pen: "visible", Color: x.style.Color, ID: n.ID}
			v.line(style, at.Add(-v.mm(1.2), plane.Left(along)), at.Add(v.mm(1.2), plane.Left(along)))
			if named[id] {
				continue
			}
			named[id] = true
			text := cmp.Or(v.m.name(n.Named), v.m.typeName(n.Type))
			half := textWidth(text, v.mm(small), false) / 2
			wall := plane.Unit(p2{}, n.Direction)
			room := plane.Left(wall)
			var spots []spot
			for _, d := range []float64{2.6, 5, 8, 11} { // in the room beside the line, otherwise around its end
				for _, u := range []p2{wall, {-wall[0], -wall[1]}} {
					aside := half*math.Abs(u[0]) + v.mm(1.5)
					spots = append(spots, spot{at.Add(v.mm(d), room).Add(aside, u), text, 0})
				}
			}
			for _, u := range []p2{along, {0, 1}, {0, -1}} {
				spots = append(spots, spot{at.Add(v.mm(2.6), u).Add(half*u[0], p2{1, 0}), text, 0})
			}
			style.Pen = "thin"
			v.place(spots, lettering{style: style, height: small, mask: true})
		}
	}
}

// numbered plans show the number of a circuit at its line and its devices.
func (v *services) numbered() bool { return v.kind == "power" || v.kind == "control" }

type riser struct {
	at    p2
	style Style
}

// riserMarks are dots where lines leave the storey, those in one place side by side.
func (v *services) riserMarks(risers []riser) {
	v.risers = len(risers) > 0
	var marks []p2
	apart := v.mm(2.3)
	for _, r := range risers {
		for slices.ContainsFunc(marks, func(o p2) bool { return plane.Dist(r.at, o) < apart-1 }) {
			r.at[0] += apart
		}
		marks = append(marks, r.at)
		r.style.Pen, r.style.Dash = "thin", ""
		v.circle(r.at, v.mm(1), r.style, white)
		v.circle(r.at, v.mm(0.35), r.style, r.style.Color)
	}
}

// longest is the longest straight piece of a line.
func longest(l line) side {
	best := side{l[0], l[1]}
	for i := 2; i < len(l); i++ {
		if s := (side{l[i-1], l[i]}); even(s.length()) > even(best.length()) {
			best = s
		}
	}
	return best
}

func byLength(lines []serviceRun, length func(line) float64) []serviceRun {
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b serviceRun) int {
		return compare(even(length(b.run.points)), even(length(a.run.points)))
	})
	return lines
}

type written struct {
	text string
	at   p2
}

// nearby reports whether the same text stands within a distance already.
func nearby(done []written, text string, at p2, distance float64) bool {
	return slices.ContainsFunc(done, func(w written) bool { return w.text == text && plane.Dist(at, w.at) < distance })
}

// numberLabels writes the numbers of the circuits on their lines, on long straight pieces, once per circuit and
// neighbourhood.
func (v *services) numberLabels(lines []serviceRun) {
	var done []written
	for _, x := range byLength(lines, func(l line) float64 { return longest(l).length() }) {
		s, number := longest(x.run.points), strconv.Itoa(x.run.key.number)
		centre := plane.Mid(s.p, s.q)
		if s.length() < v.mm(14) || nearby(done, number, centre, v.mm(45)) {
			continue
		}
		angle := upright(angleOf(plane.Unit(s.p, s.q)))
		var spots []spot
		for _, f := range []float64{0.5, 0.35, 0.65, 0.2, 0.8} {
			spots = append(spots, spot{s.at(f), number, angle})
		}
		style := Style{Layer: x.style.Layer, Pen: "thin", Color: x.style.Color, ID: x.segment.ID}
		text, _ := v.place(spots, lettering{style: style, bold: true, mask: true})
		v.takeRing(text.box(v.mm(1.2)), 1, 0.5)
		done = append(done, written{number, centre})
	}
}

// sizeLabels writes the sizes of pipes and ducts at the longest straight piece, once per size and neighbourhood.
func (v *services) sizeLabels(lines []serviceRun) {
	var done []written
	for _, x := range byLength(lines, line.Length) {
		text := sizeText(x.segment.Size)
		s := longest(x.run.points)
		centre := plane.Mid(s.p, s.q)
		if text == "" || s.length() < textWidth(text, v.mm(small), false)+v.mm(4) || nearby(done, text, centre, v.mm(35)) {
			continue
		}
		angle := upright(angleOf(plane.Unit(s.p, s.q)))
		var spots []spot
		for _, f := range []float64{0.5, 0.3, 0.7} {
			for _, side := range []float64{1, -1} {
				spots = append(spots, spot{s.at(f).Add(side*v.mm(1.6), upOf(angle)), text, angle})
			}
		}
		style := Style{Layer: x.style.Layer, Pen: "thin", Color: x.style.Color, ID: x.segment.ID}
		v.place(spots, lettering{style: style, height: small, mask: true})
		done = append(done, written{text, centre})
	}
}

// sizeText is Ø22 for a pipe and 200×100 for a duct; empty when no size is known.
func sizeText(size any) string {
	numbers, _ := size.([]any)
	var parts []string
	for _, n := range numbers {
		if x, ok := n.(float64); ok {
			parts = append(parts, general(x))
		}
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return "Ø" + parts[0]
	}
	return parts[0] + "×" + parts[1]
}

func (v *services) node(n *geometry.Node, s *geometry.System) {
	color, layer := v.m.colorOf(s.Type), layerOf(s)
	v.known(n, color)
	style := Style{Layer: layer, Pen: "thin", Color: color, ID: n.ID}
	if n.State == building.Planned {
		style.Dash, v.planning = "hidden", true
	}
	if sanitary[n.Type] {
		return // the floor plan shows it to scale
	}
	at, u := n.Position.Plan(), plane.Unit(p2{}, n.Direction)
	mount := n.Mount
	if mount == "" {
		mount = "wall"
		if plainSymbol[n.Type] {
			mount = "inline"
		}
	}
	if n.Ground != nil {
		mount = "inline"
	}
	if mount == "wall" {
		if spot := v.free(at, u, n.Type); spot != at {
			line := style
			line.Pen = "dim"
			v.line(line, at, spot)
			at = spot
		}
	}
	v.placed = append(v.placed, at)
	if !n.Determined {
		style.Dash = "undetermined"
	}
	reach, w := v.device(n.Type, detects(n.Type, n.Props), at, u, style, mount), plane.Left(u)
	style.Dash = ""
	v.take(v.m.kit.Around(line{at, at.Add(reach, w)}, v.mm(1.6), false), 1.5, 0.3)
	if !v.numbered() || n.Type == "elec:board" {
		return
	}
	number := strconv.Itoa(v.numbers[s.ID])
	spots := []spot{{at.Add(reach+v.mm(0.5+v.textHeight()/2), w), number, 0}}
	for _, d := range []float64{1, -1} {
		spots = append(spots, spot{at.Add(d*v.mm(3.2), u).Add(reach/2, w), number, 0})
	}
	v.place(spots, lettering{style: style, bold: true, mask: true})
}

// free moves the symbols of devices next to each other on a wall apart; the first one stays on its place.
func (v *services) free(at, u p2, kind string) p2 {
	width := v.mm(3.4)
	if kind == "elec:board" || strings.Contains(kind, "manifold") {
		width = v.mm(6.4)
	}
	spot := at
	for i := range 8 {
		for _, side := range []float64{1, -1} {
			spot = at.Add(side*float64(i)*width, u)
			if !slices.ContainsFunc(v.placed, func(p p2) bool { return plane.Dist(spot, p) < width-1 }) {
				return spot
			}
		}
	}
	return spot
}

func (v *services) heatedArea(n *geometry.Node, color, layer string) {
	v.known(n, color)
	style := Style{Layer: layer, Pen: "hatch", Color: color, ID: n.ID}
	v.line(style, plane.PlanRing(n.Surface.Pattern)...)
	style.Pen, style.Dash = "thin", "hidden"
	v.ring(style, "", plane.PlanRing(n.Surface.Polygon)...)
}

func (v *services) blocks() []*Canvas {
	m, word := v.m, v.m.t.word
	var rows []legendRow
	for i, s := range v.systems {
		if !slices.ContainsFunc(v.systems[:i], func(o *geometry.System) bool { return o.Type == s.Type }) {
			rows = append(rows, legendRow{stroke("visible", "", m.colorOf(s.Type)), m.typeName(s.Type)})
		}
	}
	if v.returns {
		rows = append(rows, legendRow{stroke("visible", "hidden", m.colorOf(v.systems[0].Type)), word["return"]})
	}
	if v.planning {
		rows = append(rows, legendRow{stroke("visible", plannedDash, m.colorOf(v.systems[0].Type)), word["legend_planned"]})
	}
	if v.risers {
		rows = append(rows, legendRow{func(c *Canvas, at p2) {
			c.circle(at, 1, sheetInk, white)
			c.circle(at, 0.35, sheetInk, black)
		}, word["riser"]})
	}
	slices.SortStableFunc(v.types, func(a, b deviceType) int {
		return cmp.Compare(m.deviceName(a.kind, a.detects), m.deviceName(b.kind, b.detects))
	})
	for _, t := range v.types {
		symbol := func(c *Canvas, at p2) {
			c.device(t.kind, t.detects, p2{at[0], at[1] - 1.4}, p2{1, 0}, sheetInk.in(t.color), "wall")
		}
		if t.kind == "hvac:surface_heating" {
			symbol = stroke("hatch", "", t.color)
		}
		if !sanitary[t.kind] {
			rows = append(rows, legendRow{symbol, m.deviceName(t.kind, t.detects)})
		}
	}
	var lines [][]string
	for _, s := range v.systems {
		length := "–" // to 10 cm: more would pretend an accuracy no route has
		if total := m.lengthOf(s); total > 0 {
			length = m.numbers.decimal(total/1000, 1) + " m"
		}
		lines = append(lines, []string{strconv.Itoa(v.numbers[s.ID]), m.name(s.Named), m.typeName(s.Type), length})
	}
	if v.kind == "heating" {
		for _, s := range v.systems {
			for _, n := range s.Nodes {
				if n.Surface == nil || n.Storey != v.id || n.Surface.Area == 0 {
					continue
				}
				room := ""
				if r := m.room[n.Room]; r != nil {
					room = m.name(r.Named)
				}
				name := cmp.Or(m.name(n.Named), m.typeName(n.Type))
				lines = append(lines, []string{"", name, room, squareMetres(n.Surface.Area, m)})
			}
		}
	}
	result := []*Canvas{legend(word["legend"], rows, 3)}
	head := []string{word["number"], word["circuits"], word["kind"], word["length"]}
	size := len(lines)
	if size > 24 { // long lists run in two tables side by side
		size = (size + 1) / 2
	}
	for part := range slices.Chunk(lines, max(size, 1)) {
		result = append(result, table(word["circuits"], head, part, []float64{12, 88, 50, 30}))
	}
	return result
}

// lengthOf adds up the lines of a system that these drawings show, in the whole building. What is only planned or gone
// is no length of what is there.
func (m *Model) lengthOf(s *geometry.System) float64 {
	total := 0.0
	for _, g := range s.Segments {
		if m.shows(g.State) {
			total += g.Length
		}
	}
	return plane.R1(total)
}

// withoutAWay names the systems of a drawing whose length has lines in it that are straight only because nobody has drawn
// their way yet.
func (m *Model) withoutAWay(systems []*geometry.System) (names []string) {
	for _, s := range systems {
		if slices.ContainsFunc(s.Segments, func(g *geometry.Segment) bool {
			straight, _ := g.Props[geometry.WayNotDrawn].(bool)
			return straight && m.shows(g.State)
		}) {
			names = append(names, m.name(s.Named))
		}
	}
	return names
}

// systemsOn are those of a discipline with something to show on a storey.
func (m *Model) systemsOn(storey, kind string) []*geometry.System {
	low, high := m.storeyRange(storey)
	house := m.house().Areas()
	var result []*geometry.System
	for _, s := range m.systems {
		if m.discipline(s) != kind {
			continue
		}
		here := slices.ContainsFunc(s.Nodes, func(n *geometry.Node) bool { return n.Storey == storey })
		length := 0.0
		for _, g := range s.Segments {
			parts, _ := m.inside(g, low, high, house)
			for _, l := range parts {
				length += l.Length()
			}
		}
		if here || length > 100 {
			result = append(result, s)
		}
	}
	return result
}

func (m *Model) servicesDrawing(storey, kind string, scale float64) *drawing {
	v := &services{plan: m.newBase(storey, scale), kind: kind, systems: m.systemsOn(storey, kind), numbers: m.numbered(kind)}
	v.draw()
	if m.around && m.onGround(v.storey) {
		first := len(v.Items)
		m.plot(v.Canvas, m.house(), plotStyle{color: pale})
		v.under(first)
	}
	word := m.t.word
	notes := []string{word["length_note"], word["drilling_note"]}
	if m.around && m.onGround(v.storey) {
		notes = append(notes, m.plannedNote(m.plannedOutside(), 20)...)
	}
	if lost := m.linesLeftOut(func(x lostLine) bool { return m.discipline(x.system) == kind }); lost != nil {
		notes = slices.Concat(notes, lost, []string{word["left_out_lengths"]})
	}
	if names := m.withoutAWay(v.systems); names != nil {
		notes = append(notes, m.t.fill("straight_lengths", "names", strings.Join(names, ", ")))
	}
	notes = slices.Concat(notes, m.foundElsewhere(storey), m.lostLines(storey, ""))
	return &drawing{
		canvas: v.Canvas, title: word["systems"] + " " + cmp.Or(m.t.disciplines[kind], kind),
		name: "services-" + kind + "-" + shortID(storey, "s-"), storeys: []string{storey},
		subtitle: m.name(m.storey[storey].Named), north: true, blocks: v.blocks(),
		notes: append(notes, m.leftOut()...),
	}
}
