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
	"github.com/layer87-labs/nosquare/observation"
)

// Lines outside: a plan for each trade with the depth at every point, and trenches cut across. Whoever digs relies on
// them, so an unknown depth is shown as unknown.

// plotSize is the longer side of the plot in mm.
func (m *Model) plotSize() float64 {
	b := m.g.Site.Box
	return max(b[1][0]-b[0][0], b[1][1]-b[0][1])
}

// stretch is a part of a line outside whose depth is known from one end to the other, or not.
type stretch struct {
	points line
	known  bool
	broken bool // it is known at both ends, but the ground does not run straight between them
}

// buried is the course of a line on the plot; the house is left out.
func buried(g *geometry.Segment, house []area) []stretch {
	var result []stretch
	for i := 1; i < len(g.Polyline) && len(g.Ground) == len(g.Polyline); i++ {
		a, b := g.Ground[i-1], g.Ground[i]
		p, q := g.Polyline[i-1].Plan(), g.Polyline[i].Plan()
		if a == nil && b == nil || plane.Dist(p, q) < 1 {
			continue
		}
		known := (a == nil || a.Depth != nil) && (b == nil || b.Depth != nil)
		broken := known && a != nil && a.StepAfter
		known = known && !broken
		_, free := line{p, q}.Split(house)
		for _, l := range free {
			if n := len(result) - 1; n >= 0 && result[n].known == known && result[n].broken == broken {
				if last := result[n].points; plane.Dist(last[len(last)-1], l[0]) < 1 {
					result[n].points = append(last, l[1:]...)
					continue
				}
			}
			result = append(result, stretch{slices.Clone(l), known, broken})
		}
	}
	return result
}

// inside is the course of a line on a storey without what lies in the garden.
func (m *Model) inside(g *geometry.Segment, low, high float64, house []area) (parts []line, risers []p2) {
	parts, risers = course(g.Polyline, low, high)
	if !slices.ContainsFunc(g.Ground, func(x *geometry.Ground) bool { return x != nil }) {
		return parts, risers
	}
	var kept []line
	for _, l := range parts {
		within, _ := l.Split(house)
		kept = append(kept, within...)
	}
	return kept, slices.DeleteFunc(risers, func(p p2) bool {
		return !slices.ContainsFunc(house, func(a area) bool { return a.Contains(p) })
	})
}

// outdoors are the systems of a discipline with something on the plot.
func (m *Model) outdoors(kind string) []*geometry.System {
	house := m.house().Areas()
	return slices.DeleteFunc(slices.Clone(m.systems), func(s *geometry.System) bool {
		return m.discipline(s) != kind ||
			!slices.ContainsFunc(s.Nodes, func(n *geometry.Node) bool { return n.Ground != nil && m.shows(n.State) }) &&
				!slices.ContainsFunc(s.Segments, func(g *geometry.Segment) bool { return m.shows(g.State) && len(buried(g, house)) > 0 })
	})
}

// marks names the points of the lines outside: with their label, the others with a number.
func (m *Model) marks() map[string]string {
	result, next := map[string]string{}, 1
	see := func(g *geometry.Ground) {
		if g == nil || result[g.Point] != "" {
			return
		}
		if p := m.point(g.Point); p != nil && p.Label != nil && *p.Label != "" {
			result[g.Point] = *p.Label
			return
		}
		result[g.Point] = strconv.Itoa(next)
		next++
	}
	for _, s := range m.systems {
		for _, g := range s.Segments {
			for _, x := range g.Ground {
				see(x)
			}
		}
		for _, n := range s.Nodes {
			see(n.Ground)
		}
	}
	return result
}

// houseCorner is a corner of the house that things in the garden are measured from.
type houseCorner struct {
	name string
	at   p2
}

// corners of the house, clockwise from the upper left of the plan: A, B, C.
func (m *Model) corners(house shape) []houseCorner {
	var result []houseCorner
	areas := house.Simplify(20).Areas()
	slices.SortStableFunc(areas, func(a, b area) int { return compare(even(b.Size()), even(a.Size())) })
	for _, a := range areas {
		r := slices.Clone(a[0])
		slices.Reverse(r)
		first := 0
		for i, p := range r {
			if even((p[0]-p[1])/10) < even((r[first][0]-r[first][1])/10) {
				first = i
			}
		}
		for i := range r {
			n := len(result)
			name := string(rune('A' + n%26))
			if n >= 26 {
				name += strconv.Itoa(n / 26)
			}
			result = append(result, houseCorner{name, r[(first+i)%len(r)]})
		}
	}
	return result
}

// taped says how to find a place with a tape from the house: along a wall and out from it when it lies beside the
// house, otherwise the distances to two or three corners that can be seen from there. It always fits one place only. The corners it uses are added to used.
func (m *Model) taped(at p2, corners []houseCorner, house []area, used map[string]bool) string {
	sees := func(from, p p2) bool {
		within, _ := line{from.Add(0.002, p.Sub(from)), p.Add(0.002, from.Sub(p))}.Split(house)
		return len(within) == 0
	}
	write := func(mm float64) string { return m.numbers.decimal(mm/1000, 2) }
	type wall struct {
		a, b       houseCorner
		along, out float64
	}
	best, found := wall{}, false
	for i, a := range corners {
		b := corners[(i+1)%len(corners)]
		length := plane.Dist(a.at, b.at)
		if length < 1500 {
			continue
		}
		u := plane.Unit(a.at, b.at)
		along, out := at.Sub(a.at).Dot(u), at.Sub(a.at).Dot(plane.Left(u)) // clockwise: outside is on the left
		if settled(along) < 0 || settled(along-length) > 0 || settled(out) < 0 || settled(out-2500) > 0 ||
			!sees(at, a.at.Add(along, u).Add(1, plane.Left(u))) {
			continue
		}
		if !found || settled(out-best.out) < 0 {
			best, found = wall{a, b, along, out}, true
		}
	}
	if found {
		if settled(best.along-plane.Dist(best.a.at, best.b.at)/2) > 0 { // from the nearer corner
			best.a, best.b, best.along = best.b, best.a, plane.Dist(best.a.at, best.b.at)-best.along
		}
		used[best.a.name], used[best.b.name] = true, true
		return m.t.fill("taped_wall", "from", best.a.name, "to", best.b.name, "along", write(best.along), "out", write(best.out))
	}
	// Two distances fit two places, one on either side of the line between the corners. A pair is good enough when a tape
	// cannot reach the other place from both corners; otherwise a third corner tells which one it is.
	const (
		least = 0.2  // sine of the angle between both tapes; in line they say little about the place
		apart = 1000 // mm between what the third tape shows at both places
	)
	good, taken := math.Inf(-1), []houseCorner(nil)
	try := func(worth float64, picked ...houseCorner) {
		if worth = plane.Round(worth, 4); worth > good {
			good, taken = worth, picked
		}
	}
	for i, a := range corners {
		for _, b := range corners[i+1:] {
			if !sees(at, a.at) || !sees(at, b.at) || plane.Dist(a.at, b.at) < 1000 {
				continue
			}
			angle := math.Abs(plane.Unit(at, a.at).Cross(plane.Unit(at, b.at)))
			if settled(angle-least) < 0 {
				continue
			}
			// the closer to a right angle both tapes meet, the better; long ones are worse
			worth := angle - (plane.Dist(at, a.at)+plane.Dist(at, b.at))/1e5
			other := reflected(at, a.at, b.at)
			if !sees(other, a.at) || !sees(other, b.at) {
				try(worth, a, b)
				continue
			}
			for _, c := range corners {
				if c != a && c != b && sees(at, c.at) &&
					settled(math.Abs(plane.Dist(at, c.at)-plane.Dist(other, c.at))-apart) >= 0 {
					try(worth-0.5-plane.Dist(at, c.at)/1e5, a, b, c)
				}
			}
		}
	}
	if taken == nil {
		return "–"
	}
	parts := make([]string, len(taken))
	for i, c := range taken {
		parts[i], used[c.name] = c.name+" "+write(plane.Dist(at, c.at)), true
	}
	return strings.Join(parts, " · ")
}

// reflected is the place on the other side of a line with the same distances to both its ends.
func reflected(at, a, b p2) p2 {
	side := plane.Left(plane.Unit(a, b))
	return at.Add(-2*at.Sub(a).Dot(side), side)
}

// depthText is a depth in cm without a unit, or ?. One that nobody measured on site has a ~.
func (m *Model) depthText(g *geometry.Ground) string {
	if g.Depth == nil {
		return "?"
	}
	return about(g) + m.numbers.metres(*g.Depth, 10)
}

func about(grounds ...*geometry.Ground) string {
	if slices.ContainsFunc(grounds, func(g *geometry.Ground) bool { return g.DepthProvenance != observation.Survey }) {
		return "~"
	}
	return ""
}

// depthBetween is the depth of a line at a place between two of its points.
func (m *Model) depthBetween(p, q *geometry.Ground, share float64) string {
	if p == nil || q == nil || p.Depth == nil || q.Depth == nil || p.StepAfter && share > 0 && share < 1 {
		return "?"
	}
	return about(p, q) + m.numbers.metres(*p.Depth+(*q.Depth-*p.Depth)*share, 10)
}

// spread95 is the uncertainty of a depth in cm.
func spread95(g *geometry.Ground) string {
	if g.Depth == nil || g.DepthSigma == nil {
		return ""
	}
	return "±" + general(max(1, math.Ceil(settled(2**g.DepthSigma/10))))
}

// lineName is the name of a line and its size. One without a name has that of its system and says where it leads.
func (m *Model) lineName(s *geometry.System, g *geometry.Segment) string {
	name := m.name(g.Named)
	size := sizeText(g.Size)
	if name != "" {
		return strings.TrimSpace(name + " " + size)
	}
	name = strings.TrimSpace(cmp.Or(m.name(s.Named), m.typeName(g.Type)) + " " + size)
	id, _, _ := strings.Cut(g.To, "/")
	for _, other := range m.systems {
		for _, n := range other.Nodes {
			if n.ID == id {
				return name + " " + m.t.word["leads_to"] + " " + cmp.Or(m.name(n.Named), m.typeName(n.Type))
			}
		}
	}
	return name
}

type outdoorView struct {
	*services
	house    shape
	marks    map[string]string
	unknown  bool // a depth is not known
	planning bool
	covered  bool // something is watered
}

func (m *Model) outdoorDrawing(kind string, scale float64) *drawing {
	c, word := newCanvas(scale, m.numbers), m.t.word
	v := &outdoorView{
		services: &services{
			plan: &plan{Canvas: c, m: m, color: black}, systems: m.outdoors(kind), numbers: m.numbered(kind),
		},
		house: m.house(), marks: m.marks(),
	}
	corners := m.corners(v.house)
	c.fill(v.house, "#d9d9d9", "A-OUTLINE")
	c.outline(v.house, ink("A-OUTLINE", "visible"))
	c.take(v.house, 0.5, 0)
	first := len(c.Items)
	used := map[string]bool{}
	v.trenches()
	v.lines()
	rows := v.where(corners, used)
	last := len(c.Items)
	for _, x := range corners {
		if used[x.name] {
			style := ink("P-TEXT", "thin")
			c.circle(x.at, c.mm(0.5), style, black)
			middle, _ := v.house.Centroid()
			inward := plane.Unit(x.at, middle)
			c.place([]spot{{x.at.Add(c.mm(3), inward), x.name, 0}, {x.at.Add(c.mm(5), inward), x.name, 0}},
				lettering{style: style, height: 2.5, bold: true, mask: true})
		}
	}
	v.depths()
	v.falls()
	v.covers()
	drawn := slices.Clone(c.Items[last:])
	c.Items = c.Items[:last]
	m.plot(c, v.house, plotStyle{color: pale})
	plot := slices.Clone(c.Items[last:])
	c.Items = slices.Concat(plot, c.Items[:first], c.Items[first:last], drawn)
	d := &drawing{
		canvas: c, title: word["outdoor"] + " " + cmp.Or(m.t.disciplines[kind], kind), name: "outdoor-" + kind,
		storeys: m.storeyIDs(), north: true, blocks: append([]*Canvas{v.legend()}, rows...),
		notes: []string{word["depth_note"], word["dig_note"]},
	}
	d.notes = append(d.notes, m.plannedNote(m.plannedOutside(), 20)...)
	if v.unknown {
		d.notes = append(d.notes, word["depth_unknown_note"])
	}
	if m.graded() {
		d.notes = append(d.notes, word["planned_surface_note"])
	}
	if m.sloped() {
		d.notes = append(d.notes, word["slope_note"])
	}
	return d
}

// numbered gives every system of a discipline the number it has on all plans.
func (m *Model) numbered(kind string) map[string]int {
	result := map[string]int{}
	for _, s := range m.systems {
		if m.discipline(s) == kind {
			result[s.ID] = len(result) + 1
		}
	}
	return result
}

func (v *outdoorView) trenches() {
	for _, t := range v.m.g.Site.Trenches {
		if !shown(t.State) || len(t.Line) < 2 {
			continue
		}
		width := max(value(t.Width), v.mm(1.6))
		s := v.m.kit.Difference(v.m.kit.Band(plane.PlanRing(t.Line), width), v.house)
		v.fill(s, "#efe3d3", "P-TRENCH")
		v.outline(s, ink("P-TRENCH", "dim").in(pale).of(t.ID))
	}
}

func (v *outdoorView) lines() {
	house := v.house.Areas()
	var lines []serviceRun
	var watered []Item
	for _, s := range v.systems {
		color, layer := v.m.colorOf(s.Type), layerOf(s)
		for _, g := range s.Segments {
			if !v.m.shows(g.State) {
				continue
			}
			parts := buried(g, house)
			certain := g.Determined || slices.ContainsFunc(parts, func(x stretch) bool { return !x.known && !x.broken }) // that is why it is not
			for _, x := range parts {
				style := Style{layer, "visible", "", color, g.ID}
				if !x.known || !certain {
					style.Dash, v.unknown = "undetermined", true
				}
				if g.State == building.Planned {
					style.Dash, v.planning = plannedDash, true
				}
				lines = append(lines, serviceRun{run{laneKey{v.numbers[s.ID]*1000 + len(lines), false}, x.points}, g, style})
			}
		}
		for _, n := range s.Nodes {
			if v.m.shows(n.State) && len(n.Coverage) > 2 {
				watered = append(watered, Path{Points: n.Coverage, Style: Style{layer, "dim", "hidden", color, n.ID}, Closed: true, Stroke: true})
			}
		}
	}
	v.covered = len(watered) > 0
	v.Items = append(v.Items, watered...)
	runs := make([]run, len(lines))
	for i, l := range lines {
		runs[i] = l.run
	}
	for i, l := range spread(runs, v.mm(0.9)) {
		lines[i].run.points = l
		v.line(lines[i].style, l...)
		v.takeLines(v.mm(0.4), 0.3, l)
	}
	for _, s := range v.systems {
		for _, n := range s.Nodes {
			if n.Ground != nil && v.m.shows(n.State) {
				v.node(n, s)
			}
		}
	}
	v.sizeLabels(lines)
}

// lying is a line at a point.
type lying struct {
	system  *geometry.System
	segment *geometry.Segment
	ground  *geometry.Ground
}

// at lists the points outside in the order of the lines, each with the lines that lie there.
func (v *outdoorView) at() (order []string, there map[string][]lying, places map[string]p2) {
	there, places = map[string][]lying{}, map[string]p2{}
	for _, s := range v.systems {
		for _, g := range s.Segments {
			if !v.m.shows(g.State) {
				continue
			}
			for i, x := range g.Ground {
				if x == nil {
					continue
				}
				if _, known := places[x.Point]; !known {
					order = append(order, x.Point)
					places[x.Point] = g.Polyline[i].Plan()
				}
				if !slices.ContainsFunc(there[x.Point], func(o lying) bool { return o.segment == g }) {
					there[x.Point] = append(there[x.Point], lying{s, g, x})
				}
			}
		}
	}
	return order, there, places
}

// depths writes the name of every point with the depths of the lines there.
func (v *outdoorView) depths() {
	order, there, places := v.at()
	devices := map[string]bool{}
	for _, s := range v.systems {
		for _, n := range s.Nodes {
			if n.Ground != nil && v.m.shows(n.State) && !plainSymbol[n.Type] {
				devices[n.Ground.Point] = true
			}
		}
	}
	for _, id := range order {
		var values []string
		for _, x := range there[id] {
			if text := v.m.depthText(x.ground); !slices.Contains(values, text) {
				values = append(values, text)
			}
			v.unknown = v.unknown || x.ground.Depth == nil
		}
		text := v.marks[id] + ": " + strings.Join(values, " / ")
		style := ink("P-TEXT", "thin")
		at, away := places[id], 0.6
		if devices[id] {
			away = 2 // beside the symbol
		} else {
			v.circle(at, v.mm(0.45), style, black)
		}
		t := v.around(at, away, text, lettering{style: style, height: 2, bold: true, mask: true})
		if box := t.box(0); plane.Dist(at, nearestOf(box, at)) > v.mm(away+2.4) {
			lead := ink("P-TEXT", "dim")
			v.Items = append(v.Items, Path{Points: []p2{at, nearestOf(box, at)}, Style: lead, Stroke: true})
		}
	}
}

func nearestOf(r ring, at p2) p2 {
	p, _ := r.Nearest(at)
	return p
}

// where is the table what lies where and how deep.
func (v *outdoorView) where(corners []houseCorner, used map[string]bool) []*Canvas {
	m, word, house := v.m, v.m.t.word, v.house.Areas()
	order, there, places := v.at()
	var rows [][]string
	for _, id := range order {
		for i, x := range there[id] {
			depth, off := m.depthText(x.ground), spread95(x.ground)
			if x.ground.Depth == nil {
				depth = word["depth_unknown"]
			} else if x.ground.DepthProvenance != observation.Survey {
				depth += " (" + cmp.Or(word[map[observation.Provenance]string{
					observation.Plan: "from_plan", observation.Assumed: "assumed",
				}[x.ground.DepthProvenance]], string(x.ground.DepthProvenance)) + ")"
			}
			row := []string{"", m.lineName(x.system, x.segment), depth, off, "", ""}
			if i == 0 {
				row[0] = v.marks[id]
				if p := m.point(id); p != nil && !p.Determined {
					row[4] = word["place_unknown"]
				} else {
					row[4] = m.taped(places[id], corners, house, used)
					row[5] = "±" + general(max(1, math.Ceil(settled(2*x.ground.Sigma/10))))
				}
			}
			rows = append(rows, row)
			if p := x.ground.Planned; p != nil {
				depth, off := word["depth_unknown"], ""
				if p.Depth != nil {
					later := &geometry.Ground{Depth: p.Depth, DepthSigma: p.DepthSigma, DepthProvenance: x.ground.DepthProvenance}
					depth, off = m.depthText(later), spread95(later)
				}
				rows = append(rows, []string{"", word["below_planned"], depth, off, "", ""})
			}
		}
	}
	var result []*Canvas
	head := []string{word["point"], word["line"], word["depth"], "±", word["taped"], "±"}
	size := len(rows)
	if size > 30 {
		size = (size + 1) / 2
	}
	for part := range slices.Chunk(rows, max(size, 1)) {
		result = append(result, table(word["where"], head, part, []float64{15, 62, 24, 12, 55, 12}))
	}
	return append(result, v.crossings()...)
}

// crossings lists where lines cross, of all trades: whoever follows one line meets the other.
func (v *outdoorView) crossings() []*Canvas {
	m, word := v.m, v.m.t.word
	type owner struct {
		system  *geometry.System
		segment *geometry.Segment
	}
	owners := map[string]owner{}
	for _, s := range m.systems {
		for _, g := range s.Segments {
			owners[g.ID] = owner{s, g}
		}
	}
	var rows [][]string
	for _, x := range m.g.Site.Crossings {
		a, b := owners[x.Segments[0]], owners[x.Segments[1]]
		if a.segment == nil || b.segment == nil || !shown(a.segment.State) || !shown(b.segment.State) ||
			!slices.Contains(v.systems, a.system) && !slices.Contains(v.systems, b.system) {
			continue
		}
		depth := [2]string{m.depthAt(a.segment, x.At, x.Depths[0]), m.depthAt(b.segment, x.At, x.Depths[1])}
		if x.Depths[0] != nil && x.Depths[1] != nil && settled(*x.Depths[0]-*x.Depths[1]) > 0 {
			a, b, depth[0], depth[1] = b, a, depth[1], depth[0]
		}
		style := ink("P-TEXT", "thin")
		v.circle(x.At, v.mm(1.2), style, "")
		name := string(rune('a' + len(rows)%26))
		if n := len(rows) / 26; n > 0 {
			name += strconv.Itoa(n)
		}
		v.around(x.At, 1.2, name, lettering{style: style, height: 2, bold: true, mask: true})
		rows = append(rows, []string{name, m.lineName(a.system, a.segment), depth[0], m.lineName(b.system, b.segment), depth[1]})
	}
	if len(rows) == 0 {
		return nil
	}
	head := []string{word["point"], word["line"], word["depth"], word["crosses"], word["depth"]}
	return []*Canvas{table(word["crossings"], head, rows, []float64{15, 66, 16, 67, 16})}
}

// depthAt is the depth of a line where it crosses another one, with the mark of the points on both sides.
func (m *Model) depthAt(g *geometry.Segment, at p2, depth *float64) string {
	if depth == nil {
		return "?"
	}
	sign, nearest := "~", math.Inf(1)
	for i := 1; i < len(g.Polyline) && len(g.Ground) == len(g.Polyline); i++ {
		p, q := g.Ground[i-1], g.Ground[i]
		on, _ := ring{g.Polyline[i-1].Plan(), g.Polyline[i].Plan()}.Nearest(at)
		if away := settled(plane.Dist(on, at)); away < nearest && p != nil && q != nil {
			nearest, sign = away, about(p, q)
		}
	}
	return sign + m.numbers.metres(*depth, 10)
}

func (v *outdoorView) legend() *Canvas {
	m, word := v.m, v.m.t.word
	var rows []legendRow
	for i, s := range v.systems {
		if !slices.ContainsFunc(v.systems[:i], func(o *geometry.System) bool { return o.Type == s.Type }) {
			rows = append(rows, legendRow{stroke("visible", "", m.colorOf(s.Type)), m.typeName(s.Type)})
		}
	}
	if v.unknown {
		rows = append(rows, legendRow{stroke("visible", "undetermined", black), word["depth_unknown_line"]})
	}
	if v.covered {
		rows = append(rows, legendRow{stroke("dim", "hidden", m.colorOf(v.systems[0].Type)), word["watered"]})
	}
	rows = append(rows, legendRow{func(c *Canvas, at p2) {
		c.circle(at.Add(-6, p2{1, 0}), 0.45, sheetInk, black)
		c.write(at[0]-4.5, at[1], "E1: 60", 2, bold)
	}, word["depth_mark"]})
	if len(m.g.Site.Trenches) > 0 {
		rows = append(rows, legendRow{func(c *Canvas, at p2) {
			c.ring(ink("A-SHEET", "dim").in(pale), "#efe3d3", rectangle(at[0]-6, at[1]-0.8, at[0]+6, at[1]+0.8)...)
		}, word["trench"]})
	}
	slices.SortStableFunc(v.types, func(a, b deviceType) int {
		return cmp.Compare(m.deviceName(a.kind, a.detects), m.deviceName(b.kind, b.detects))
	})
	for _, t := range v.types {
		rows = append(rows, legendRow{func(c *Canvas, at p2) {
			c.device(t.kind, t.detects, p2{at[0], at[1] - 1.4}, p2{1, 0}, sheetInk.in(t.color), "wall")
		}, m.deviceName(t.kind, t.detects)})
	}
	if v.planning {
		rows = append(rows, legendRow{stroke("visible", plannedDash, black), word["legend_planned"]})
	}
	return legend(word["legend"], rows, 3)
}
