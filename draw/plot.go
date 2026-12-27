package draw

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// The plot around the house, as a part of any plan.

const pale = "#8c8c8c" // what is only there for orientation

// tint mixes a colour with white; share is how much of the colour is left.
func tint(color string, share float64) string {
	value, err := strconv.ParseUint(color[1:], 16, 32)
	if err != nil {
		return white
	}
	mixed := uint64(0)
	for shift := 16; shift >= 0; shift -= 8 {
		part := float64(value >> shift & 255)
		mixed = mixed<<8 | uint64(255-(255-part)*share+0.5)
	}
	return "#" + strconv.FormatUint(1<<24|mixed, 16)[1:]
}

// onGround reports whether a storey stands at the height of the garden.
func (m *Model) onGround(s *geometry.Storey) bool {
	ground := 0.0
	if g := m.g.Building.Ground; g != nil {
		ground = value(*g)
	}
	low := value(s.Elevation)
	high := low + 2500
	if i := slices.Index(m.g.Storeys, s); i+1 < len(m.g.Storeys) {
		high = value(m.g.Storeys[i+1].Elevation)
	}
	return settled(low-ground-1000) < 0 && settled(high-ground-1000) > 0
}

// house is the plan of the building where it stands in the garden.
func (m *Model) house() shape {
	var parts []shape
	for _, s := range m.g.Storeys {
		if m.onGround(s) {
			parts = append(parts, m.outlines(s)...)
		}
	}
	return m.kit.Union(parts...)
}

// under puts everything that came after the first items below them.
func (c *Canvas) under(first int) {
	c.Items = slices.Concat(c.Items[first:], c.Items[:first])
}

// plotStyle is how the plot looks: with sizes and levels on a site plan, otherwise pale and only with names.
type plotStyle struct {
	color    string
	detailed bool
}

// caption is a text in an area.
type caption struct {
	free  shape
	rows  []string
	style Style
	mask  bool // it lies on strokes
}

// plot draws the ground around the house. What the mask covers is left out.
func (m *Model) plot(c *Canvas, mask shape, as plotStyle) {
	s, k := m.g.Site, m.kit
	above := mask
	var captions []caption
	line := func(layer, pen, id string) Style { return ink(layer, pen).in(as.color).of(id) }
	k.At(s.ID)
	for _, o := range s.Objects {
		if len(o.Ring) < 3 || !shown(o.State) || o.Type == geometry.VehicleType { // a vehicle does not stay
			continue
		}
		whole := m.inner(o.Ring)
		if geometry.Overhead(o.Type) {
			continue // above everything else, so it hides nothing
		}
		if o.Object != "" {
			free := k.Difference(whole, mask).Simplify(0.5)
			c.fill(free, white, "P-OUTBUILDING")
			c.outline(free, line("P-OUTBUILDING", "thin", o.ID))
			if o.Steps != nil {
				for _, s := range m.g.SolidsOf(o) {
					c.outline(k.Intersection(m.inner(s.Top), free).Simplify(0.5), line("P-OUTBUILDING", "thin", o.ID))
				}
			}
			c.take(free, 1, 0.3)
			if name := m.name(o.Named); name != "" { // furniture without a name of its own explains itself
				captions = append(captions, caption{free, []string{name}, line("P-TEXT", "thin", o.ID), false})
			}
			above = k.Union(above, whole)
			continue
		}
		free := k.Difference(whole, mask)
		c.fill(free, "#e6e6e6", "P-OUTBUILDING")
		c.outline(free.Simplify(0.5), line("P-OUTBUILDING", "visible", o.ID))
		captions = append(captions, caption{free, []string{m.itemName(o.SiteItem)}, line("P-TEXT", "thin", o.ID), false})
		above = k.Union(above, whole)
	}
	for _, a := range slices.Backward(s.Areas) {
		if !shown(a.State) {
			continue
		}
		whole := m.inner(a.Ring)
		free := k.Difference(whole, k.Grow(above, 0.5)).Simplify(0.5)
		above = k.Union(above, whole)
		c.fill(free, tint(m.colorOf(a.Type), 0.22), "P-AREA")
		c.outline(free, line("P-AREA", "dim", a.ID))
		for _, x := range a.Marks {
			seen, _ := (plane.Line{x[0].Plan(), x[1].Plan()}).Split(free.Areas())
			c.lines(seen, line("P-AREA", "thin", a.ID))
		}
		rows := []string{m.itemName(a.SiteItem)}
		if as.detailed {
			rows = append(rows, m.areaRows(a)...)
			m.fallArrow(c, a, free, line("P-AREA", "thin", a.ID))
		}
		captions = append(captions, caption{free, rows, line("P-TEXT", "thin", a.ID), false})
	}
	for _, o := range s.Objects {
		if geometry.Overhead(o.Type) && len(o.Ring) > 2 && shown(o.State) {
			free := k.Difference(m.inner(o.Ring), mask).Simplify(0.5)
			c.outline(free, line("P-OUTBUILDING", "thin", o.ID).dashed("above"))
			captions = append(captions, caption{free, []string{m.itemName(o.SiteItem)}, line("P-TEXT", "thin", o.ID), false})
		}
	}
	captions = append(m.surfaces(c, mask, as), captions...)
	for _, b := range s.Banks {
		over := above
		if !shown(b.State) {
			if over = mask; !m.shows(b.State) {
				continue
			}
		}
		free := m.bank(c, b, over, as.color)
		rows := []string{m.nameToCome(b.SiteItem)}
		if as.detailed && b.Height != nil {
			rows = append(rows, m.t.fill("bank_height", "height", m.numbers.metres(*b.Height.Value, 10)))
		}
		captions = append(captions, caption{free, rows, line("P-TEXT", "thin", b.ID), true})
	}
	for _, b := range s.Barriers {
		if m.shows(b.State) {
			m.barrier(c, b, as.color)
		}
	}
	for _, o := range s.Objects {
		if len(o.Ring) > 0 || !m.shows(o.State) {
			continue
		}
		at, style := o.Position.Plan(), line("P-TREE", "thin", o.ID)
		if !shown(o.State) {
			c.circle(at, o.Size[0]/2, line("P-TREE", "visible", o.ID).dashed(plannedDash), "")
			c.circle(at, max(o.Size[1]/2, c.mm(0.4)), style, white)
			c.takeRing(square(at, c.mm(0.8)), 2, 0.5)
			continue
		}
		c.circle(at, o.Size[0]/2, style, "")
		c.circle(at, max(o.Size[1]/2, c.mm(0.4)), style, as.color)
		c.takeRing(square(at, c.mm(0.8)), 2, 0.5)
	}
	if s.Boundary != nil {
		m.boundary(c, s.Boundary, as)
	}
	// texts last, so that they find free places
	for _, x := range captions {
		c.caption(x.free, x.rows, x.style, x.mask)
	}
	for _, o := range s.Objects {
		if len(o.Ring) == 0 && m.shows(o.State) {
			c.around(o.Position.Plan(), 1, m.nameToCome(o.SiteItem), lettering{style: line("P-TEXT", "thin", o.ID), height: small, mask: true})
		}
	}
	if as.detailed {
		m.stepLevels(c)
	}
	for _, b := range s.Barriers {
		if m.shows(b.State) && (as.detailed || b.Type == geometry.GateType) {
			m.barrierName(c, b, line("P-TEXT", "thin", b.ID))
		}
	}
}

func (m *Model) itemName(x geometry.SiteItem) string {
	return cmp.Or(m.name(x.Named), m.typeName(x.Type))
}

// nameToCome is the name of something on the plot, and that it is only planned when it is.
func (m *Model) nameToCome(x geometry.SiteItem) string {
	if shown(x.State) {
		return m.itemName(x)
	}
	return m.itemName(x) + ", " + m.t.word["planned"]
}

func square(at p2, half float64) ring {
	return rectangle(at[0]-half, at[1]-half, at[0]+half, at[1]+half)
}

// caption writes rows of text into an area, or beside its middle when they are too large for it.
func (c *Canvas) caption(free shape, rows []string, style Style, mask bool) {
	areas := free.Areas()
	if len(areas) == 0 {
		return
	}
	largest := areas[0]
	for _, a := range areas {
		if even(a.Size()) > even(largest.Size()) {
			largest = a
		}
	}
	centre, _ := largest.Shape().Centroid()
	low, high := largest.Bounds()
	places := []p2{centre, largest.Shape().Inside()}
	for i := range 7 {
		for j := range 7 {
			x, y := float64(i+1)/8, float64(j+1)/8
			places = append(places, p2{low[0] + x*(high[0]-low[0]), low[1] + y*(high[1]-low[1])})
		}
	}
	block := func(at p2, angle float64) []Text {
		result := make([]Text, len(rows))
		for i, r := range rows {
			down := (float64(i) - float64(len(rows)-1)/2) * c.mm(small+1)
			result[i] = c.letter(at.Add(-down, upOf(angle)), r, small, style)
			result[i].Angle = angle
		}
		return result
	}
	var best []Text
	least := math.Inf(1)
	for n, at := range places {
		for i, angle := range []float64{0, 90} {
			texts := block(at, angle)
			cost := 0.01*float64(n) + 0.3*float64(i)
			for _, t := range texts {
				box := t.box(c.mm(0.4))
				cost += c.cost(box) + 3*(1-largest.Shared(box)/area{box}.Size())
			}
			if cost = plane.Round(cost, 5); cost < least {
				least, best = cost, texts
			}
		}
	}
	for _, t := range best {
		if mask {
			c.add(t.halo())
		}
		c.text(t)
	}
}

// around writes a text close to a point.
func (c *Canvas) around(at p2, away float64, value string, as lettering) Text {
	half := textWidth(value, c.mm(cmp.Or(as.height, c.textHeight())), as.bold) / 2
	var spots []spot
	for _, far := range []float64{0, 2, 4.5, 8} {
		reach := c.mm(away + far + 0.8)
		up := reach + c.mm(cmp.Or(as.height, c.textHeight())/2)
		for _, d := range []p2{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {0.7, 0.7}, {-0.7, 0.7}, {0.7, -0.7}, {-0.7, -0.7}} {
			side := 0.0
			if d[0] != 0 {
				side = math.Copysign(half, d[0])
			}
			spots = append(spots, spot{p2{at[0] + d[0]*reach + side, at[1] + d[1]*up}, value, 0})
		}
	}
	t, _ := c.place(spots, as)
	return t
}

// barrier draws a fence with crosses, a wall and a hedge as an area, and a gate as a bar between two posts. A planned one
// has a dash-dotted line and is not filled.
func (m *Model) barrier(c *Canvas, b *geometry.Barrier, color string) {
	l := line(plane.PlanRing(b.Line))
	if b.Closed {
		l = append(slices.Clone(l), l[0])
	}
	style := ink("P-BARRIER", "thin").in(color).of(b.ID)
	if !b.Determined {
		style.Dash = "undetermined"
	}
	small, gate, post, planned := style, "above", color, !shown(b.State)
	if planned {
		style.Pen, style.Dash, small.Dash = "visible", plannedDash, ""
		gate, post = plannedDash, white
	}
	switch foot := m.footOf(b.Solids); {
	case b.Type == geometry.GateType && len(l) > 1:
		c.line(style.dashed(gate), l...)
		for _, end := range []p2{l[0], l[len(l)-1]} {
			c.ring(small, post, square(end, c.mm(0.6))...)
		}
	case b.Type == "site:fence" || foot.Empty():
		c.line(style, l...)
		for i := 1; i < len(l); i++ {
			u, length := plane.Unit(l[i-1], l[i]), plane.Dist(l[i-1], l[i])
			count := max(1, math.Floor(settled(length/c.mm(6))))
			for j := range int(count) {
				at := l[i-1].Add((float64(j)+0.5)*length/count, u)
				for _, side := range []float64{1, -1} {
					d := u.Add(side, plane.Left(u))
					c.line(small, at.Add(-c.mm(0.6), d), at.Add(c.mm(0.6), d))
				}
			}
		}
	default:
		fill := "#bdbdbd"
		if b.Type == "site:hedge" {
			fill = tint(m.colorOf(b.Type), 0.45)
		}
		if !planned {
			c.fill(foot, fill, "P-BARRIER")
		}
		c.outline(foot.Simplify(0.5), style)
	}
	c.takeLines(c.mm(0.6), 0.5, l)
}

// bank draws the edges of a slope and strokes from its top downwards, a long and a short one by turns. What lies on it
// hides it. The shape is what is left to see.
func (m *Model) bank(c *Canvas, b *geometry.Bank, above shape, color string) shape {
	style := ink("P-BANK", "thin").in(color).of(b.ID)
	if !b.Determined || b.Height == nil {
		style.Dash = "undetermined"
	}
	if !shown(b.State) {
		style.Pen, style.Dash = "visible", plannedDash
	}
	top, foot := line(plane.PlanRing(b.Top)), line(plane.PlanRing(b.Foot))
	draw := func(style Style, l line) {
		_, free := l.Split(above.Areas())
		c.lines(free, style)
	}
	draw(style, top)
	if len(foot) < 2 {
		return m.kit.Difference(m.kit.Band(top, c.mm(8)), above)
	}
	foil := style
	foil.Pen = "dim"
	draw(foil, foot)
	foil.Dash = ""
	step, long := c.mm(2.5), true
	for i := 1; i < len(top); i++ {
		u, length := plane.Unit(top[i-1], top[i]), plane.Dist(top[i-1], top[i])
		count := int(max(1, math.Floor(settled(length/step))))
		for j := range count {
			at := top[i-1].Add((float64(j)+0.5)*length/float64(count), u)
			end, away := nearestOn(foot, at)
			if long = !long; !long {
				end = at.Add(away/2, plane.Unit(at, end))
			}
			draw(foil, line{at, end})
		}
	}
	return m.kit.Difference(m.inner(outlineOf(b)), above)
}

// outlineOf goes along the top of a bank and back along its foot.
func outlineOf(b *geometry.Bank) []p3 {
	around := slices.Clone(b.Top)
	for _, p := range slices.Backward(b.Foot) {
		around = append(around, p)
	}
	return around
}

// stepLevels writes the height of the ground at the ends of every wall and bank, above and below.
func (m *Model) stepLevels(c *Canvas) {
	write := func(id string, lines ...[]p3) {
		for _, l := range lines {
			if len(l) < 2 {
				continue
			}
			for _, p := range []p3{l[0], l[len(l)-1]} {
				c.around(p.Plan(), 0.4, m.numbers.level(p[2], 10), lettering{style: ink("P-TEXT", "thin").of(id), height: 1.8, mask: true})
			}
		}
	}
	for _, b := range m.g.Site.Banks {
		if shown(b.State) && b.Height != nil {
			write(b.ID, b.Top, b.Foot)
		}
	}
	for _, b := range m.g.Site.Barriers {
		if shown(b.State) && len(b.Foot) > 0 {
			write(b.ID, b.Line, b.Foot)
		}
	}
}

func nearestOn(l line, at p2) (p2, float64) {
	best, distance := l[0], math.Inf(1)
	for i := 1; i < len(l); i++ {
		if on, away := (ring{l[i-1], l[i]}).Nearest(at); away < distance {
			best, distance = on, away
		}
	}
	return best, distance
}

func (m *Model) barrierName(c *Canvas, b *geometry.Barrier, style Style) {
	if len(b.Line) < 2 {
		return
	}
	s, text := longest(line(plane.PlanRing(b.Line))), m.nameToCome(b.SiteItem)
	angle := upright(angleOf(plane.Unit(s.p, s.q)))
	if settled(s.length()-textWidth(text, c.mm(small), false)) < 0 {
		return // it would stand beside its neighbour
	}
	away := value(b.Width)/2 + c.mm(1+small/2)
	var spots []spot
	for _, far := range []float64{0, 2.5} {
		for _, f := range []float64{0.5, 0.35, 0.65, 0.2, 0.8} {
			for _, side := range []float64{1, -1} {
				spots = append(spots, spot{s.at(f).Add(side*(away+c.mm(far)), upOf(angle)), text, angle})
			}
		}
	}
	c.place(spots, lettering{style: style, height: small})
}

func (m *Model) point(id string) *geometry.Point {
	for _, p := range m.g.Points {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (m *Model) boundary(c *Canvas, b *geometry.Boundary, as plotStyle) {
	corners := plane.PlanRing(b.Ring)
	style := ink("P-BOUNDARY", "visible").in(as.color).dashed("axis")
	if !b.Determined {
		style.Dash = "undetermined"
	}
	c.ring(style, "", corners...)
	c.takeLines(c.mm(0.6), 0.5, append(slices.Clone(line(corners)), corners[0]))
	style.Dash = ""
	for i, at := range corners {
		style.Pen = "thin"
		c.circle(at, c.mm(0.8), style, white)
		c.takeRing(square(at, c.mm(0.8)), 2, 0.5)
		if !as.detailed {
			continue
		}
		q := corners[(i+1)%len(corners)]
		d := plane.Unit(at, q)
		out := p2{d[1], -d[0]}
		c.chain(rowAlong(at, d, []float64{0, plane.Dist(at, q)}, at.Add(c.mm(9), out), max(10, step(quality{b.Provenance, b.Sigma}))))
	}
	if !as.detailed {
		return
	}
	for i, at := range corners {
		text := ""
		if i < len(b.Points) {
			if p := m.point(b.Points[i]); p != nil && p.Label != nil {
				text = *p.Label
			}
		}
		if m.g.Site.Terrain.Determined {
			text += "  " + m.numbers.level(b.Ring[i][2], 10)
		}
		if text != "" {
			c.around(at, 1, text, lettering{style: ink("P-TEXT", "thin"), mask: true})
		}
	}
}

// setbacks measures from the house to every side of the boundary, square to it: from the nearest corner and from the
// next one that faces the same side.
func (m *Model) setbacks(c *Canvas, house shape) {
	b := m.g.Site.Boundary
	if b == nil {
		return
	}
	var corners []p2
	for _, a := range house.Simplify(20).Areas() {
		corners = append(corners, a[0]...)
	}
	sides, rounding := plane.PlanRing(b.Ring), max(10, step(quality{b.Provenance, b.Sigma}))
	for i, p := range sides {
		q := sides[(i+1)%len(sides)]
		d, length := plane.Unit(p, q), plane.Dist(p, q)
		in := plane.Left(d)
		type foot struct {
			corner     p2
			along, far float64
		}
		var feet []foot
		for _, x := range corners {
			f := foot{x, x.Sub(p).Dot(d), x.Sub(p).Dot(in)}
			if settled(f.along) > 0 && settled(f.along-length) < 0 && settled(f.far) > 0 {
				feet = append(feet, f)
			}
		}
		slices.SortStableFunc(feet, func(a, b foot) int { return compare(even(a.far/50), even(b.far/50)) })
		var done []foot
		for _, f := range feet {
			seen := line{f.corner.Add(1, p2{-in[0], -in[1]}), f.corner.Add(-f.far, in)}
			through, _ := seen.Split(house.Areas())
			apart := func(o foot) bool { return settled(math.Abs(o.along-f.along)-2000) < 0 }
			if len(through) > 0 || slices.ContainsFunc(done, apart) {
				continue
			}
			if done = append(done, f); len(done) > 2 {
				break
			}
			at := f.corner.Add(-f.far, in)
			r := rowAlong(at, in, []float64{0, f.far}, at, rounding)
			r.layer, r.inside = "P-DIMS", true
			c.chain(r)
		}
	}
}

// areaTable lists what the plot consists of.
func (m *Model) areaTable() []*Canvas {
	word, s := m.t.word, m.g.Site
	var rows [][]string
	size := func(q geometry.Quantity) string {
		if q.Value == nil {
			return "?"
		}
		text := m.numbers.decimal(*q.Value, 1) + " m²"
		if q.Sigma != nil {
			text += " ±" + m.numbers.decimal(max(0.1, 2**q.Sigma), 1)
		}
		return text
	}
	for _, a := range s.Areas {
		if m.shows(a.State) {
			surface, _ := a.Props["site.surface"].(string)
			kind := m.typeName(a.Type)
			if a.Bays() > 0 {
				kind = m.t.fill("spaces", "count", strconv.Itoa(a.Bays()))
			}
			name, area := m.itemName(a.SiteItem), a.Area
			if !shown(a.State) {
				name += ", " + word["planned"]
			}
			area.Value = m.areaToday(a)
			rows = append(rows, []string{name, kind, surface, size(area)})
		}
	}
	if s.Boundary != nil {
		rows = append(rows, []string{word["plot"], "", "", size(s.Boundary.Area)})
	}
	if len(rows) == 0 {
		return nil
	}
	return []*Canvas{table(word["plot_areas"], []string{word["name"], word["kind"], word["surface"], word["area"]}, rows, []float64{60, 45, 40, 35})}
}
