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

// cut is a place where a trench is drawn across. Points with the same content share one.
type cut struct {
	trench *geometry.Trench
	points []string
	ground *geometry.Ground
	lines  []lying
}

// trenchCuts are the different cross-sections of the trenches.
func (m *Model) trenchCuts() []cut {
	if m.g.Site == nil {
		return nil
	}
	marks := m.marks()
	var result []cut
	for _, t := range m.g.Site.Trenches {
		if !shown(t.State) {
			continue
		}
		first := len(result)
		for i, id := range t.Points {
			if i >= len(t.Ground) || t.Ground[i] == nil {
				continue
			}
			c := cut{t, []string{marks[id]}, t.Ground[i], nil}
			for _, s := range m.systems {
				for _, g := range s.Segments {
					if !shown(g.State) || !slices.Contains(t.Segments, g.ID) {
						continue
					}
					if at := slices.IndexFunc(g.Ground, func(x *geometry.Ground) bool { return x != nil && x.Point == id }); at >= 0 {
						c.lines = append(c.lines, lying{s, g, g.Ground[at]})
					}
				}
			}
			alike := func(a, b *geometry.Ground) bool {
				return m.depthText(a) == m.depthText(b) && spread95(a) == spread95(b) && a.DepthProvenance == b.DepthProvenance
			}
			same := func(o cut) bool {
				return alike(o.ground, c.ground) && slices.EqualFunc(o.lines, c.lines, func(a, b lying) bool {
					return a.segment == b.segment && alike(a.ground, b.ground)
				})
			}
			if n := slices.IndexFunc(result[first:], same); n >= 0 {
				result[first+n].points = append(result[first+n].points, marks[id])
			} else {
				result = append(result, c)
			}
		}
	}
	return result
}

// trenchRow is the width on paper, mm, after which the next cross-sections go below: what an A1 sheet holds.
const trenchRow = 480

// trenchDrawing shows the trenches cut across, side by side in rows, seen along the way of their points.
func (m *Model) trenchDrawing(scale float64) *drawing {
	c, word := newCanvas(scale, m.numbers), m.t.word
	row, down, at, unknown := newCanvas(scale, m.numbers), 0.0, 0.0, false
	finish := func() {
		if len(row.Items) == 0 {
			return
		}
		low, high := row.bounds()
		if len(c.Items) > 0 {
			down -= high[1] + c.mm(12)
		}
		for _, x := range row.Items {
			c.add(x.moved(p2{0, down}))
		}
		down += low[1]
		row, at = newCanvas(scale, m.numbers), 0
	}
	for _, x := range m.trenchCuts() {
		var missing bool
		at, missing = m.trenchCut(row, x, at)
		unknown = unknown || missing
		if at > c.mm(trenchRow) {
			finish()
		}
	}
	finish()
	d := &drawing{
		canvas: c, title: word["trenches"], name: "outdoor-trenches", storeys: m.storeyIDs(),
		notes: []string{word["trench_note"], word["depth_note"], word["dig_note"]},
	}
	if unknown {
		d.notes = append(d.notes, word["depth_unknown_note"])
	}
	return d
}

// trenchCut draws one cross-section to the right of a place and returns where the next one may begin.
func (m *Model) trenchCut(c *Canvas, x cut, left float64) (next float64, unknown bool) {
	word := m.t.word
	radius := func(l lying) float64 {
		numbers, _ := l.segment.Size.([]any)
		if len(numbers) > 0 {
			if d, ok := numbers[0].(float64); ok && d > 0 {
				return max(d/2, c.mm(0.5))
			}
		}
		return c.mm(0.5)
	}
	width, bottom := max(value(x.trench.Width), c.mm(6)), known(x.ground.Depth)
	for _, l := range x.lines {
		if l.ground.Depth != nil {
			bottom = max(bottom, *l.ground.Depth+2*radius(l))
		}
		unknown = unknown || l.ground.Depth == nil
	}
	unknown = unknown || x.ground.Depth == nil
	open := bottom == 0
	if open {
		bottom = 400
	}
	const soil = 140.0
	chain := left + c.mm(6)
	x0 := chain + c.mm(4) + soil
	x1 := x0 + width
	earth := []shape{
		plane.Polygon(rectangle(x0-soil, -bottom-c.mm(6), x0, 0)), plane.Polygon(rectangle(x1, -bottom-c.mm(6), x1+soil, 0)),
	}
	if !open {
		earth = append(earth, plane.Polygon(rectangle(x0, -bottom-c.mm(6), x1, -bottom)))
	}
	for _, s := range earth {
		c.hatch(s, "earth", "P-TRENCH", x.trench.ID)
	}
	surface := ink("A-TERRAIN", "cut").of(x.trench.ID)
	c.line(surface, p2{x0 - soil, 0}, p2{x1 + soil, 0})
	walls := ink("P-TRENCH", "visible").of(x.trench.ID)
	if x.trench.Width.Value == nil || !x.trench.Width.Determined || x.ground.Depth == nil {
		walls.Dash = "undetermined"
	}
	if open {
		c.line(walls, p2{x0, 0}, p2{x0, -bottom})
		c.line(walls, p2{x1, 0}, p2{x1, -bottom})
	} else {
		c.line(walls, p2{x0, 0}, p2{x0, -bottom}, p2{x1, -bottom}, p2{x1, 0})
	}
	if x.ground.Depth != nil {
		r := rowAlong(p2{x0 - soil, 0}, p2{0, -1}, []float64{0, *x.ground.Depth}, p2{chain, 0}, 10)
		r.layer, r.sign = "P-DIMS", about(x.ground)
		c.chain(r)
	}
	if w := x.trench.Width; w.Value != nil {
		r := rowAlong(p2{x0, -bottom - c.mm(6)}, p2{1, 0}, []float64{0, *w.Value}, p2{0, -bottom - c.mm(12)}, 10)
		r.layer = "P-DIMS"
		if settled(*w.Value-width) < 0 { // drawn wider than it is: too narrow for its symbols
			r = rowAlong(p2{}, p2{1, 0}, nil, p2{}, 10)
		}
		c.chain(r)
	}
	// the lines from top to bottom, with their texts on the right
	lines := slices.Clone(x.lines)
	slices.SortStableFunc(lines, func(a, b lying) int {
		depth := func(l lying) float64 {
			if l.ground.Depth == nil {
				return math.MaxFloat64
			}
			return *l.ground.Depth
		}
		return compare(depth(a), depth(b))
	})
	texts, row := x1+soil+c.mm(5), 0.0
	widest := 0.0
	for i, l := range lines {
		color := m.colorOf(l.system.Type)
		style := Style{layerOf(l.system), "thin", "", color, l.segment.ID}
		label := m.lineName(l.system, l.segment)
		r := radius(l)
		centre := p2{x0 + width*(float64(i)+1)/float64(len(lines)+1), -bottom / 2}
		if l.ground.Depth != nil {
			centre[1] = -*l.ground.Depth - r
			c.circle(centre, r, style, color)
			label = strings.TrimSpace(m.depthText(l.ground)+" "+spread95(l.ground)) + "  " + label
		} else {
			mark := c.letter(centre, "?", 3.5, style)
			mark.Bold = true
			c.text(mark)
			label = word["depth_unknown"] + ": " + label
		}
		down := min(centre[1], row-c.mm(4)) // texts do not touch
		row = down
		lead := style
		lead.Pen = "dim"
		c.line(lead, centre.Add(r, p2{1, 0}), p2{texts - c.mm(3), down}, p2{texts - c.mm(1), down})
		for n, part := range wrap(label, 60, 2) {
			t := c.letter(p2{texts, down - float64(n)*c.mm(3)}, part, 2, ink("P-TEXT", "thin").of(l.segment.ID))
			t.Align = Left
			c.text(t)
			widest = max(widest, t.width())
			row = down - float64(n)*c.mm(3)
		}
	}
	if tape, _ := x.trench.Props["site.warning_tape"].(bool); tape {
		t := c.letter(p2{texts, row - c.mm(5)}, word["warning_tape"], 2, ink("P-TEXT", "thin").of(x.trench.ID))
		t.Align = Left
		c.text(t)
		widest = max(widest, t.width())
	}
	title := c.letter(p2{x0 - soil, c.mm(9)}, m.itemName(x.trench.SiteItem), 2.5, ink("P-TEXT", "thin").of(x.trench.ID))
	title.Align, title.Bold = Left, true
	c.text(title)
	points := c.letter(p2{x0 - soil, c.mm(5)}, word["at_point"]+" "+strings.Join(x.points, ", "), 2, ink("P-TEXT", "thin").of(x.trench.ID))
	points.Align = Left
	c.text(points)
	return max(texts+widest, x0-soil+max(title.width(), points.width())) + c.mm(4), unknown
}

// profile is the ground where a plane parallel to the view meets it, from left to right.
func (v *standing) profile(depth float64) []line {
	return v.cutAt(depth, v.m.g.Site.Terrain.Facets)
}

func (v *standing) cutAt(depth float64, facets [][]p3) []line {
	var ground []line
	for _, f := range facets {
		var ends line
		for i, p := range f {
			q := f[(i+1)%len(f)]
			if a, b := v.frame.depth(p.Plan())-depth, v.frame.depth(q.Plan())-depth; (a < 0) != (b < 0) {
				on := crossing(p, q, a, b)
				at := p2{v.frame.s(on.Plan()), on[2]}
				ends = append(ends, p2{plane.Round(at[0], 1), plane.Round(at[1], 1)})
			}
		}
		slices.SortFunc(ends, p2.Compare)
		for i := 0; i+1 < len(ends); i += 2 {
			if ends[i] != ends[i+1] {
				ground = append(ground, line{ends[i], ends[i+1]})
			}
		}
	}
	slices.SortFunc(ground, func(a, b line) int { return cmp.Or(a[0].Compare(b[0]), a[1].Compare(b[1])) })
	return ground
}

// plannedNote names what is drawn and not there yet, but not more than most.
func (m *Model) plannedNote(names []string, most int) []string {
	if len(names) == 0 {
		return nil
	}
	if rest := len(names) - most; rest > 0 {
		names = append(slices.Clone(names[:most]), m.t.fill("and_more", "n", strconv.Itoa(rest)))
	}
	return []string{m.t.fill("planned_outside", "names", strings.Join(names, ", "))}
}

// surroundings draws what stands on the plot behind and in front of a view, and the ground where the plane of the view
// meets it. Hidden is what the building covers. Body is what a section cuts; it is empty for an elevation.
func (v *standing) surroundings(depth float64, hidden, body shape, cut bool) {
	m, k, site := v.m, v.m.kit, v.m.g.Site
	flat := func(p p3) p2 { return p2{v.frame.s(p.Plan()), p[2]} }
	style := ink("P-VIEW", "dim").in(pale)
	silhouette := func(id string, near float64, rings ...[]p3) {
		if cut && settled(near-depth) < 0 {
			return
		}
		var pts []p2
		for _, r := range rings {
			for _, p := range r {
				pts = append(pts, flat(p))
			}
		}
		s := plane.Hull(pts...)
		if near > 0 || cut {
			s = k.Difference(s, hidden)
		}
		v.outline(s.Simplify(0.5), style.of(id))
	}
	nearest := func(rings ...[]p3) float64 {
		near := math.Inf(1)
		for _, r := range rings {
			for _, p := range r {
				near = min(near, v.frame.depth(p.Plan()))
			}
		}
		return near
	}
	solids := func(id string, all []geometry.Solid) {
		for _, s := range all {
			silhouette(id, nearest(s.Bottom, s.Top), s.Bottom, s.Top)
		}
	}
	// toCome draws something that is only planned in its own way, and notes its name when one sees it.
	toCome := func(x geometry.SiteItem, item func()) {
		before, present := len(v.Items), style
		style = ink("A-TERRAIN", "thin").dashed(plannedDash)
		if item(); len(v.Items) > before {
			if name := cmp.Or(m.name(x.Named), m.typeName(x.Type)); !slices.Contains(v.planned, name) {
				v.planned = append(v.planned, name)
			}
		}
		style = present
	}
	draw := func(x geometry.SiteItem, item func()) {
		if k.At(x.ID); shown(x.State) {
			item()
		} else if m.shows(x.State) {
			toCome(x, item)
		}
	}
	for _, b := range site.Barriers {
		draw(b.SiteItem, func() { solids(b.ID, b.Solids) })
	}
	for _, b := range site.Banks {
		if len(b.Foot) > 1 {
			draw(b.SiteItem, func() { silhouette(b.ID, nearest(b.Top, b.Foot), b.Top, b.Foot) })
		}
	}
	object := func(o *geometry.SiteObject) {
		k.At(o.ID)
		if len(o.Ring) > 0 || o.Type != geometry.TreeType {
			solids(o.ID, m.g.SolidsOf(o))
			return
		}
		crown, trunk, height := o.Size[0], o.Size[1], o.Size[2]
		near := v.frame.depth(o.Position.Plan())
		if cut && settled(near-depth) < 0 {
			return
		}
		foot := flat(o.Position)
		up := min(crown/2, height/2)
		var leaves []p2
		for i := range 36 {
			sin, cos := sincos(float64(i) * 10)
			leaves = append(leaves, p2{foot[0] + crown/2*cos, foot[1] + height - up + up*sin})
		}
		tree := k.Union(plane.Hull(leaves...), plane.Polygon(rectangle(foot[0]-trunk/2, foot[1], foot[0]+trunk/2, foot[1]+height-up)))
		if near > 0 || cut {
			tree = k.Difference(tree, hidden)
		}
		v.outline(tree.Simplify(0.5), style.of(o.ID))
	}
	for _, o := range site.Objects {
		draw(o.SiteItem, func() { object(o) })
	}
	if !cut { // a section shows where it cuts the new surface, see surfaceToCome
		for _, a := range site.Areas {
			if m.toCome(a) && len(a.Planned) > 2 {
				k.At(a.ID)
				toCome(a.SiteItem, func() { silhouette(a.ID, nearest(a.Planned), a.Planned) })
			}
		}
	}
	earth := v.mm(4)
	for _, l := range v.profile(depth) {
		_, free := l.Split(k.Grow(body, 1).Areas())
		if !cut {
			free = []line{l}
		}
		for _, l := range free {
			a, b := l[0], l[len(l)-1]
			v.hatch(plane.Polygon(ring{{a[0], a[1] - earth}, {b[0], b[1] - earth}, b, a}), "earth", "A-TERRAIN", "")
			v.line(ink("A-TERRAIN", "cut"), a, b)
		}
	}
	if !cut {
		return
	}
	v.surfaceToCome(depth)
	type hit struct {
		at    p2
		text  string
		style Style
	}
	var hits []hit
	house := m.house().Areas()
	for _, s := range m.systems {
		for _, g := range s.Segments {
			if !shown(g.State) || len(g.Ground) != len(g.Polyline) {
				continue
			}
			for i := 1; i < len(g.Polyline); i++ {
				p, q := g.Polyline[i-1], g.Polyline[i]
				a, b := v.frame.depth(p.Plan())-depth, v.frame.depth(q.Plan())-depth
				if g.Ground[i-1] == nil && g.Ground[i] == nil || (a < 0) == (b < 0) {
					continue
				}
				at := crossing(p, q, a, b)
				if slices.ContainsFunc(house, func(x area) bool { return x.Contains(at.Plan()) }) {
					continue
				}
				text := cmp.Or(m.name(s.Named), m.typeName(s.Type)) + " " + m.depthBetween(g.Ground[i-1], g.Ground[i], a/(a-b))
				hits = append(hits, hit{flat(at), text, Style{layerOf(s), "thin", "", m.colorOf(s.Type), g.ID}})
			}
		}
	}
	// from right to left, each text beside its line and below those further right: no line runs through a text
	slices.SortStableFunc(hits, func(a, b hit) int { return compare(even(b.at[0]), even(a.at[0])) })
	for _, x := range hits {
		half := textWidth(x.text, v.mm(small), false)/2 + v.mm(0.8)
		var spots []spot
		for down := 6.0; down < 24; down += 3 { // below the strip of earth
			spots = append(spots, spot{x.at.Add(-v.mm(down), p2{0, 1}).Add(half, p2{1, 0}), x.text, 0})
		}
		t, _ := v.place(spots, lettering{style: x.style, height: small, mask: true})
		lead := x.style
		lead.Pen = "dim"
		v.line(lead, x.at, p2{x.at[0], t.At[1]})
		v.circle(x.at, v.mm(0.6), x.style, x.style.Color)
	}
}
