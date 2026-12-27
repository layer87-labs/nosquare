package draw

import (
	"cmp"
	"math"
	"slices"
	"strconv"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// percent is how much something falls, with who says so.
func (m *Model) percent(f *geometry.AreaFall) string {
	key := map[observation.Provenance]string{observation.Survey: "fall_measured", observation.Plan: "fall_plan"}[f.Provenance]
	if f.Wanted {
		key = "fall_wanted"
	}
	return m.t.fill(cmp.Or(key, "fall_assumed"), "percent", m.numbers.decimal(f.Percent, 1))
}

// areaToday is nil when it could not be computed; the kit of the drawings says so.
func (m *Model) areaToday(a *geometry.SiteArea) *float64 {
	if m.today == nil {
		m.today = m.g.Today(m.kit)
	}
	return m.today.Area(a)
}

// areaRows are the texts below the name of an area.
func (m *Model) areaRows(a *geometry.SiteArea) []string {
	var rows []string
	switch count := geometry.Number(a.Props["site.steps"]); {
	case a.Bays() > 0:
		rows = append(rows, m.t.fill("spaces", "count", strconv.Itoa(a.Bays())))
	case a.Type == geometry.StepsType && count > 0:
		key := "steps_outside"
		if a.Rise != nil {
			key = "steps_outside_rise"
		}
		return append(rows, m.t.fill(key, "count", general(count), "rise", m.numbers.decimal(value(geometry.Quantity{Value: cmp.Or(a.Rise, new(float64))})/10, 1)))
	case a.Area.Value != nil:
		if area := m.areaToday(a); area != nil {
			rows = append(rows, m.numbers.decimal(*area, 1)+" m²")
		}
	}
	if a.Fall != nil {
		rows = append(rows, m.percent(a.Fall))
	}
	return rows
}

// fallArrow points downhill through the middle of an area; of steps outside it points up, as on a stair.
func (m *Model) fallArrow(c *Canvas, a *geometry.SiteArea, free shape, style Style) {
	var d p2
	switch {
	case a.Fall != nil && a.Fall.Direction != nil:
		d = *a.Fall.Direction
	case a.Type == geometry.StepsType && len(a.Marks) > 1:
		d = plane.Unit(plane.Mid(a.Marks[0][0].Plan(), a.Marks[0][1].Plan()), plane.Mid(a.Marks[1][0].Plan(), a.Marks[1][1].Plan()))
	default:
		return
	}
	if free.Empty() {
		return
	}
	middle := free.Inside()
	across, _ := line{middle.Add(-1e5, plane.Left(d)), middle.Add(1e5, plane.Left(d))}.Split(free.Areas())
	for _, l := range across { // beside the text
		if on, away := (ring{l[0], l[len(l)-1]}).Nearest(middle); away < 1 {
			middle = on.Add(min(plane.Dist(on, l[0]), 1e5)*0.7, plane.Unit(on, l[0]))
			break
		}
	}
	within, _ := line{middle.Add(-1e5, d), middle.Add(1e5, d)}.Split(free.Areas())
	for _, l := range within {
		p, q := l[0], l[len(l)-1]
		if _, away := (ring{p, q}).Nearest(middle); away > 1 {
			continue
		}
		if q.Sub(p).Dot(d) < 0 {
			p, q = q, p
		}
		half := min(plane.Dist(p, q)*0.4, c.mm(20))
		centre := plane.Mid(p, q)
		c.arrow(centre.Add(-half, d), centre.Add(half, d), style)
		return
	}
}

// arrow is a line with an open head.
func (c *Canvas) arrow(p, q p2, style Style) {
	d := plane.Unit(p, q)
	c.line(style, p, q)
	c.line(style, q.Add(-c.mm(1.8), d).Add(c.mm(0.7), plane.Left(d)), q, q.Add(-c.mm(1.8), d).Add(-c.mm(0.7), plane.Left(d)))
	c.takeLines(c.mm(0.8), 3, line{p, q})
}

// falls writes how much pipes outside fall, where the height of both ends of a leg was measured.
func (v *outdoorView) falls() {
	for _, s := range v.systems {
		for _, g := range s.Segments {
			if !v.m.shows(g.State) || len(g.Ground) != len(g.Polyline) {
				continue
			}
			for i, x := range g.Ground {
				if x == nil || x.FallAfter == nil {
					continue
				}
				p, q, fall := g.Polyline[i].Plan(), g.Polyline[i+1].Plan(), *x.FallAfter
				if fall < 0 {
					p, q = q, p
				}
				middle, d := plane.Mid(p, q), plane.Unit(p, q)
				style := ink("P-TEXT", "thin").of(g.ID)
				if fall != 0 && plane.Dist(p, q) > v.mm(8) {
					side := v.mm(1.6)
					v.arrow(middle.Add(-v.mm(3), d).Add(side, plane.Left(d)), middle.Add(v.mm(3), d).Add(side, plane.Left(d)), style)
				}
				key := "fall"
				if fall < 0 { // against the direction the pipe was recorded in
					key = "rise"
				}
				v.around(middle, 1.6, v.m.t.fill(key, "percent", v.m.numbers.decimal(math.Abs(fall), 1)), lettering{style: style, height: 2, mask: true})
			}
		}
	}
}

// covers writes the height of the covers of shafts.
func (v *outdoorView) covers() {
	for _, s := range v.systems {
		for _, n := range s.Nodes {
			if n.Cover == nil || !v.m.shows(n.State) {
				continue
			}
			level := "?"
			if n.Cover.Value != nil {
				level = v.m.numbers.level(*n.Cover.Value, 10)
			}
			v.around(n.Position.Plan(), 2, v.m.t.fill("cover", "level", level), lettering{style: ink("P-TEXT", "thin").of(n.ID), height: 2, mask: true})
		}
	}
}

// toCome reports whether an area is drawn although it is only planned.
func (m *Model) toCome(a *geometry.SiteArea) bool { return m.shows(a.State) && !shown(a.State) }

// surfaces draws what is planned over what is there today.
func (m *Model) surfaces(c *Canvas, mask shape, as plotStyle) []caption {
	var captions []caption
	line := func(layer, pen, id string) Style { return ink(layer, pen).in(as.color).of(id) }
	for _, a := range m.g.Site.Areas {
		if !m.toCome(a) {
			continue
		}
		free := m.kit.Difference(m.inner(a.Ring), mask).Simplify(0.5)
		c.outline(free, line("P-AREA", "visible", a.ID).dashed(plannedDash))
		rows := []string{m.nameToCome(a.SiteItem)}
		if as.detailed {
			rows = append(rows, m.areaRows(a)...)
			m.fallArrow(c, a, free, line("P-AREA", "thin", a.ID))
		}
		captions = append(captions, caption{free, rows, line("P-TEXT", "thin", a.ID), true})
	}
	for _, o := range m.g.Site.Objects {
		if o.State != building.Planned || !m.planned || len(o.Ring) < 3 || o.Type == geometry.VehicleType {
			continue
		}
		free := m.kit.Difference(m.inner(o.Ring), mask).Simplify(0.5)
		c.outline(free, line("P-OUTBUILDING", "visible", o.ID).dashed(plannedDash))
		c.take(free, 1, 0.3)
		captions = append(captions, caption{free, []string{m.nameToCome(o.SiteItem)}, line("P-TEXT", "thin", o.ID), true})
	}
	return captions
}

// plannedOutside are the names of all that is drawn on the plot and not there yet.
func (m *Model) plannedOutside() (names []string) {
	add := func(x geometry.SiteItem) {
		if name := m.itemName(x); m.shows(x.State) && !shown(x.State) && x.Type != geometry.VehicleType && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, a := range m.g.Site.Areas {
		add(a.SiteItem)
	}
	for _, o := range m.g.Site.Objects {
		add(o.SiteItem)
	}
	for _, b := range m.g.Site.Barriers {
		add(b.SiteItem)
	}
	for _, b := range m.g.Site.Banks {
		add(b.SiteItem)
	}
	return names
}

func (m *Model) graded() bool {
	return slices.ContainsFunc(m.g.Site.Areas, func(a *geometry.SiteArea) bool { return m.toCome(a) && a.Fall != nil && a.Fall.Wanted })
}

// sloped reports whether something on the plot has a fall or lies on two levels.
func (m *Model) sloped() bool {
	s := m.g.Site
	return slices.ContainsFunc(s.Areas, func(a *geometry.SiteArea) bool {
		return m.shows(a.State) && (a.Fall != nil || a.Type == geometry.StepsType)
	}) || slices.ContainsFunc(s.Banks, func(b *geometry.Bank) bool { return m.shows(b.State) }) ||
		slices.ContainsFunc(s.Barriers, func(b *geometry.Barrier) bool { return m.shows(b.State) && len(b.Foot) > 0 })
}

// surfaceToCome draws the planned surfaces where the plane of a section cuts them.
func (v *standing) surfaceToCome(depth float64) {
	for _, a := range v.m.g.Site.Areas {
		if v.m.toCome(a) && len(a.Planned) > 2 {
			for _, l := range v.cutAt(depth, [][]p3{a.Planned}) {
				v.toCome = true
				v.line(ink("A-TERRAIN", "visible").dashed(plannedDash).of(a.ID), l...)
			}
		}
	}
}
