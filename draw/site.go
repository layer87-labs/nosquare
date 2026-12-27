package draw

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// hasOutline reports whether something says where the house ends.
func (m *Model) hasOutline() bool {
	return len(m.roofs) > 0 || slices.ContainsFunc(m.g.Storeys, func(s *geometry.Storey) bool { return len(m.outlines(s)) > 0 })
}

// emptyPlot reports whether nothing on the plot has a place that could be drawn.
func (m *Model) emptyPlot() bool {
	c := newCanvas(500, m.numbers)
	m.plot(c, shape{}, plotStyle{color: pale})
	return len(c.Items) == 0
}

// siteDrawing is the roof seen from above on the outline of the building, with the plot around it if there is one. It is
// not an official site plan.
func (m *Model) siteDrawing(scale float64) *drawing {
	type slope struct {
		high float64
		roof *geometry.Roof
		geometry.RoofPlane
	}
	c, k, word := newCanvas(scale, m.numbers), m.kit, m.t.word
	var slopes []slope
	for _, r := range m.roofs {
		for _, x := range r.Planes {
			high := math.Inf(-1)
			for _, p := range x.Ring {
				high = max(high, p[2])
			}
			slopes = append(slopes, slope{high, r, x})
		}
	}
	var covered shape
	elements := slices.Clone(m.elements)
	slices.SortFunc(elements, func(a, b *geometry.Element) int { return cmp.Compare(a.ID, b.ID) })
	for _, e := range elements {
		if len(e.Solids) == 0 || e.Type == "core:ceiling_void" {
			continue
		}
		k.At(e.ID)
		var tops []shape
		for _, s := range e.Solids {
			tops = append(tops, m.inner(s.Top))
		}
		top := k.Union(tops...)
		_, high := heightsOf(e.Solids)
		roof := math.Inf(1) // the lowest one above or around the element
		for _, x := range slopes {
			if m.inner(x.Ring).Gap(top) <= 0 {
				roof = min(roof, x.high)
			}
		}
		if math.IsInf(roof, 1) || high > roof {
			c.outline(top, ink("A-ELEMENT", "visible").of(e.ID))
			c.take(top, 2, 0.3)
			covered = k.Union(covered, top)
		}
	}
	for _, s := range m.g.Storeys {
		for _, o := range m.outlines(s) {
			c.takeLines(c.mm(0.3), 0.4, plane.Outlines(o.Areas())...)
		}
	}
	slices.SortStableFunc(slopes, func(a, b slope) int {
		return cmp.Or(compare(even(b.high), even(a.high)), cmp.Compare(a.ID, b.ID))
	})
	var named []p2
	for _, x := range slopes {
		k.At(x.ID)
		free := k.Difference(m.inner(x.Ring), k.Grow(covered, 1))
		c.outline(free.Simplify(1), ink("A-ROOF", "visible").of(x.roof.ID))
		m.onRoof(c, geometry.OnRoof{Roof: x.roof.ID, Plane: x.ID}, free)
		named = m.slope(c, x.RoofPlane, x.roof.OutsideKnown(&x.RoofPlane), free, named)
		covered = k.Union(covered, free)
	}
	m.gutters(c)
	inner, outer := k.Grow(covered, -1).Areas(), k.Grow(covered, 1).Areas()
	for _, s := range m.g.Storeys {
		for _, o := range m.outlines(s) {
			for _, l := range plane.Outlines(o.Areas()) {
				hidden, _ := l.Split(inner)
				_, outside := l.Split(outer)
				if covered.Empty() {
					hidden = []line{l}
				}
				c.lines(hidden, ink("A-OUTLINE", "thin").dashed("hidden").of(s.ID))
				c.lines(outside, ink("A-OUTLINE", "visible").of(s.ID))
			}
		}
	}
	low, high := c.bounds()
	corners, u := m.extent(), m.mainDirection()
	for _, e := range []side{{corners[0], corners[1]}, {corners[3], corners[0]}} {
		if !m.hasOutline() {
			break // the garden alone has no house to measure
		}
		d := plane.Unit(e.p, e.q)
		n, reach := p2{d[1], -d[0]}, math.Inf(-1)
		for _, p := range rectangle(low[0], low[1], high[0], high[1]) {
			reach = max(reach, p.Sub(e.p).Dot(n))
		}
		c.chain(rowAlong(e.p, d, []float64{0, e.length()}, e.p.Add(reach+c.mm(10), n), 10))
	}
	d := &drawing{
		canvas: c, title: word["site"], name: "site", storeys: m.storeyIDs(), north: true, notes: []string{word["site_note"]},
	}
	if m.around {
		house, first := m.house(), len(c.Items)
		m.plot(c, k.Union(covered, house), plotStyle{black, true})
		c.under(first)
		m.setbacks(c, house)
		d.title, d.blocks, d.notes[0] = word["site_plan"], m.areaTable(), word["site_plan_note"]
		if b := m.g.Site.Boundary; b != nil {
			d.notes = append(d.notes, m.t.fill("plot_accuracy", "value", general(math.Ceil(settled(2*b.Sigma/10)))))
		}
		if m.sloped() {
			d.notes = append(d.notes, word["slope_note"])
		}
		if !m.g.Site.Terrain.Determined {
			d.notes = append(d.notes, word["terrain_unknown"])
		}
		d.notes = append(d.notes, m.plannedNote(m.plannedOutside(), 20)...)
		d.notes = append(append(d.notes, m.roofNotes()...), m.solarNotes()...)
		return d
	}
	if ground := m.g.Building.Ground; ground != nil && ground.Value != nil {
		at := p2{corners[2][0] + u[0]*c.mm(8), corners[2][1] + c.mm(4)}
		text := c.letter(at, word["terrain"]+" "+m.numbers.level(*ground.Value, step(of(*ground))), 0, ink("A-LEVELS", "thin"))
		text.Align = Left
		c.text(text)
	} else {
		d.notes = append(d.notes, word["terrain_unknown"])
	}
	d.notes = append(append(d.notes, m.roofNotes()...), m.solarNotes()...)
	return d
}

// onRoof draws the windows and the solar panels of a slope as far as they are seen from above.
func (m *Model) onRoof(c *Canvas, on geometry.OnRoof, free shape) {
	for _, f := range m.solar() {
		if f.OnRoof != on {
			continue
		}
		style := ink("A-SOLAR", "thin").of(f.ID)
		if f.State == building.Planned {
			style.Dash = plannedDash
		}
		for _, x := range f.Panels {
			top := m.kit.Intersection(m.inner(x.Solid.Top), free)
			c.fill(top, tint(m.colorOf(f.Type), 0.18), "A-SOLAR")
			c.outline(top, style)
			c.take(top, 0.5, 0.1)
		}
	}
	for _, e := range m.elements {
		if e.On == nil || *e.On != on {
			continue
		}
		for _, s := range e.Solids {
			top := m.kit.Intersection(m.inner(s.Top), free)
			c.fill(top, "#dcebf5", "A-GLAZING")
			c.outline(top, ink("A-GLAZING", "thin").of(e.ID))
			c.take(top, 1, 0.3)
		}
	}
}

// solarNotes say how many panels there are and what nobody has looked at.
func (m *Model) solarNotes() []string {
	var notes []string
	for _, f := range m.solar() {
		key, power := "solar_count", ""
		if f.Power != nil {
			key, power = "solar_power", m.numbers.decimal(*f.Power*float64(len(f.Panels))/1000, 2)
		}
		note := m.t.fill(key, "name", cmp.Or(m.name(f.Named), m.typeName(f.Type)), "count", strconv.Itoa(len(f.Panels)), "power", power)
		if f.State == building.Planned {
			note += ", " + m.t.word["planned"]
		}
		notes = append(notes, note+".")
	}
	if notes != nil {
		notes = append(notes, m.t.word["solar_note"])
	}
	return notes
}

// slope draws an arrow down a roof with its pitch, and the levels of the highest and the lowest edge. Named are the
// edges that have a text already: two slopes share the ridge. Without a known outer side there are no levels.
func (m *Model) slope(c *Canvas, x geometry.RoofPlane, known bool, free shape, named []p2) []p2 {
	areas := free.Areas()
	if len(areas) == 0 {
		return named
	}
	largest := areas[0]
	for _, a := range areas {
		if even(a.Size()) > even(largest.Size()) {
			largest = a
		}
	}
	centre, _ := largest.Shape().Centroid()
	if !largest.Contains(centre) {
		centre = largest.Shape().Inside()
	}
	style := ink("A-ROOF-TEXT", "thin")
	if x.Pitch < 1 || x.Azimuth == nil {
		var rows []Text
		if x.Material != nil && m.materialName(*x.Material) != "" {
			name := c.letter(centre, m.materialName(*x.Material), 0, style)
			name.Bold = true
			rows = append(rows, name)
		}
		if known {
			rows = append(rows, c.letter(centre, m.numbers.level(x.Ring[0][2], 10), 0, style))
		}
		for i, r := range rows {
			r.At[1] -= float64(i) * c.mm(c.textHeight()+1.2)
			c.text(r)
		}
		return named
	}
	type edge struct {
		side
		height float64 // of both ends together, rounded
		level  bool
		z      float64
	}
	var eave, ridge edge
	lowest := x.Ring[0]
	for i, p := range x.Ring {
		q := x.Ring[(i+1)%len(x.Ring)]
		if p[2] < lowest[2] {
			lowest = p
		}
		e := edge{side{p.Plan(), q.Plan()}, even(p[2] + q[2]), math.Abs(p[2]-q[2]) <= 50, (p[2] + q[2]) / 2}
		longer := func(o edge) bool { return even(e.length()) > even(o.length()) }
		if i == 0 || e.height < eave.height || e.height == eave.height && longer(eave) {
			eave = e
		}
		if i == 0 || e.height > ridge.height || e.height == ridge.height && longer(ridge) {
			ridge = e
		}
	}
	u := plane.Unit(eave.p, eave.q)
	n := p2{u[1], -u[0]} // down the slope
	if lowest.Plan().Sub(centre).Dot(n) < 0 {
		n = p2{-n[0], -n[1]}
	}
	low, high := largest.Bounds()
	half := min(min(high[0]-low[0], high[1]-low[1])*0.3, c.mm(14))
	start, end := centre.Add(-half, n), centre.Add(half, n)
	c.line(style, start, end)
	for _, side := range []float64{1, -1} {
		c.line(style, end, end.Add(-c.mm(2.2), n).Add(c.mm(2.2)*0.35*side, u))
	}
	c.take(m.kit.Around(line{start, end}, c.mm(0.4), false), 1, 0.5)
	angle, away := upright(angleOf(n)), c.mm(0.9+c.textHeight()/2)
	pitch := m.numbers.decimal(x.Pitch, 1) + "°"
	c.place([]spot{
		{centre.Add(away, upOf(angle)), pitch, angle}, {centre.Add(-away, upOf(angle)), pitch, angle},
	}, lettering{style: style})
	angle = upright(angleOf(u))
	for i, e := range []edge{eave, ridge} {
		at, v := plane.Mid(e.p, e.q), upOf(angle)
		if !known || e.length() < c.mm(22) || !e.level ||
			slices.ContainsFunc(named, func(o p2) bool { return plane.Dist(at, o) < 100 }) {
			continue
		}
		named = append(named, at)
		if centre.Sub(at).Dot(v) <= 0 {
			v = p2{-v[0], -v[1]}
		}
		text := m.t.word[[]string{"eaves", "ridge"}[i]] + " " + m.numbers.level(e.z, 10)
		var spots []spot
		for _, far := range []float64{0, 3, 6} {
			for _, d := range []float64{0, 20, -20} {
				spots = append(spots, spot{at.Add(away+c.mm(far), v).Add(c.mm(d), u), text, angle})
			}
		}
		c.place(spots, lettering{style: style, mask: true})
	}
	return named
}
