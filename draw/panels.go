package draw

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// The drawing of a field of solar panels shows its side of the roof at right angles, so that lengths up the slope are
// true, with the recorded rafters below the panels. It has no hooks, rails or loads: nobody has worked them out.

// panelRow is the distance between two rows of dimensions, mm on paper: each has a word below its numbers.
const panelRow = 11.0

func (m *Model) panelsDrawing(f *geometry.SolarField, scale float64) *drawing {
	r, word := geometry.RaftersUnder(m.g, f.ID), m.t.word
	c := newCanvas(scale, m.numbers)
	k := m.kit
	k.At(f.ID)
	outline, flat := m.laidFlat(f.OnRoof)
	side := plane.Polygon(outline)
	c.fill(side, "#f6f1ee", "A-ROOF")
	c.outline(side, ink("A-ROOF", "visible").of(f.Roof))

	low, high := p2{r.Low[0], r.Low[1]}, p2{r.High[0], r.High[1]}
	style := ink("A-SOLAR", "thin").of(f.ID)
	if f.State == building.Planned {
		style.Dash = plannedDash
	}
	for _, x := range f.Panels {
		ring := make(plane.Ring, len(x.Solid.Bottom))
		for i, p := range x.Solid.Bottom {
			ring[i] = flat(p)
		}
		c.fill(plane.Polygon(ring), tint(m.colorOf(f.Type), 0.18), "A-SOLAR")
		c.outline(plane.Polygon(ring), style)
	}
	for _, o := range r.Openings {
		box := rectangle(o.Low[0], o.Low[1], o.High[0], o.High[1])
		c.fill(plane.Polygon(box), "#dcebf5", "A-GLAZING")
		c.ring(ink("A-GLAZING", "thin").of(o.Element), "", box...)
	}
	// a point from its place along the row of rafters and its place in their direction
	at := func(along, across float64) p2 {
		if r.Along == 1 {
			return p2{across, along}
		}
		return p2{along, across}
	}
	for i, x := range r.Under {
		from, to := at(x.At-x.Width/2, x.From), at(x.At+x.Width/2, x.To)
		c.outline(plane.Polygon(rectangle(from[0], from[1], to[0], to[1])), ink("S-RAFTER", "visible").dashed("hidden").in(memberColor).of(x.Element))
		number := c.letter(at(x.At, r.Side[1-r.Along]+c.mm(3)), strconv.Itoa(i+1), 2.5, ink("S-RAFTER", "thin").in(memberColor))
		c.text(number)
	}

	letters := false
	rows := [2]int{} // of dimensions drawn so far below and to the left
	dimension := func(axis int, far bool, places []float64, sources []observation.Provenance) {
		direction, away, start := p2{1, 0}, p2{0, -1}, p2{}
		if axis == 1 {
			direction, away = p2{0, 1}, p2{-1, 0}
		}
		offset := c.mm(panelRow * float64(rows[axis]+1))
		if far { // above and to the right, beyond the numbers of the rafters
			start = start.Add(-r.Side[1-axis], away)
			away, offset = p2{-away[0], -away[1]}, c.mm(panelRow+3)
		} else {
			rows[axis]++
		}
		rounding := 5.0
		texts := make([]string, len(sources))
		for i, p := range sources {
			if p != observation.Survey {
				rounding = 10
			}
			texts[i] = word[sourceWord[p]]
			if textWidth(texts[i], c.mm(c.textHeight()), false) > places[i+1]-places[i]-c.mm(1) {
				texts[i], letters = word[sourceWord[p]+"_short"], true
			}
		}
		x := rowAlong(start, direction, places, start.Add(offset, away), rounding)
		x.below, x.id = texts, f.ID
		c.chain(x)
	}
	if len(r.Under) > 0 {
		places, sources := []float64{r.Low[r.Along]}, []observation.Provenance{}
		for _, s := range r.Steps() {
			places, sources = append(places, places[len(places)-1]+s.Length), append(sources, s.Basis)
		}
		dimension(r.Along, false, places, sources)
		first, last := r.Under[0], r.Under[len(r.Under)-1]
		places, sources = []float64{0, first.At}, []observation.Provenance{observation.Weakest(r.Basis, first.Basis)}
		if len(r.Under) > 1 {
			places, sources = append(places, last.At), append(sources, observation.Weakest(first.Basis, last.Basis))
		}
		dimension(r.Along, false, append(places, r.Side[r.Along]), append(sources, observation.Weakest(r.Basis, last.Basis)))
	}
	for axis := range 2 {
		dimension(axis, false, []float64{0, low[axis], high[axis], r.Side[axis]}, []observation.Provenance{r.Basis, r.Basis, r.Basis})
		var edges []edge
		for _, o := range r.Openings {
			edges = append(edges, edge{o.Low[axis], o.Basis}, edge{o.High[axis], o.Basis})
		}
		if edges == nil {
			continue
		}
		edges = append(edges, edge{0, r.Basis}, edge{r.Side[axis], r.Basis})
		slices.SortStableFunc(edges, func(a, b edge) int { return compare(a.at, b.at) })
		places, sources := []float64{edges[0].at}, []observation.Provenance{}
		before := edges[0].basis
		for _, e := range edges[1:] {
			if e.at-places[len(places)-1] < 1 {
				before = observation.Weakest(before, e.basis)
				continue
			}
			places, sources = append(places, e.at), append(sources, observation.Weakest(before, e.basis))
			before = e.basis
		}
		dimension(axis, true, places, sources)
	}

	name := cmp.Or(m.name(f.Named), m.typeName(f.Type))
	d := &drawing{canvas: c, title: word["panels"], name: "panels-" + shortID(f.ID, "e-"), storeys: m.storeyIDs(), subtitle: name}
	count := m.t.fill("solar_count", "name", name, "count", strconv.Itoa(len(f.Panels)))
	if f.State == building.Planned {
		count += ", " + word["planned"]
	}
	d.notes = append(d.notes, count+".", word["panels_view"])
	if letters {
		d.notes = append(d.notes, word["panels_letters"])
	}
	switch {
	case !r.Recorded:
		c.text(c.letter(p2{r.Side[0] / 2, r.Side[1] + c.mm(3)}, word["rafters_none"], 3.5, ink("S-RAFTER", "thin").in(memberColor)))
		d.notes = append(d.notes, word["rafters_missing"], word["rafters_measure"])
	case len(r.Under) == 0:
		d.notes = append(d.notes, word["rafters_beside"])
	default:
		d.blocks = append(d.blocks, m.rafterTable(r))
	}
	if len(r.Askew) > 0 {
		d.notes = append(d.notes, word["rafters_askew"])
	}
	d.notes = append(d.notes, word["panels_note"])
	panel := word["panel"]
	if f.State == building.Planned {
		panel += ", " + word["planned"]
	}
	rowsOf := []legendRow{{stroke("thin", style.Dash, black), panel}}
	if len(r.Under) > 0 {
		rowsOf = append(rowsOf, legendRow{stroke("visible", "hidden", memberColor), word["rafter_below"]})
	}
	if len(r.Openings) > 0 {
		rowsOf = append(rowsOf, legendRow{func(c *Canvas, at p2) {
			c.fill(plane.Polygon(rectangle(at[0]-3, at[1]-1.5, at[0]+3, at[1]+1.5)), "#dcebf5", "A-SHEET")
		}, m.typeName(geometry.RoofWindowType)})
	}
	d.blocks = append(d.blocks, legend(word["legend"], rowsOf, 2))
	return d
}

type edge struct {
	at    float64
	basis observation.Provenance
}

var sourceWord = map[observation.Provenance]string{
	observation.Survey: "measured", observation.Plan: "from_plan", observation.Assumed: "assumed",
}

// rafterTable lists the rafters below the panels with their distances and where each comes from.
func (m *Model) rafterTable(r *geometry.Rafters) *Canvas {
	word := m.t.word
	edgeOf := []string{"from_left_edge", "from_lower_edge"}[r.Along]
	head := []string{word["number"], word["part"], word[edgeOf], word["to_next"], word["width"], word["source"]}
	steps := r.Steps()
	var rows [][]string
	for i, x := range r.Under {
		named, state := "", ""
		for _, e := range m.g.Elements {
			if e.ID == x.Element {
				named = cmp.Or(m.name(e.Named), m.typeName(e.Type))
			}
		}
		if x.State == building.Planned {
			state = ", " + word["planned"]
		}
		rounding := func(p observation.Provenance) float64 {
			if p == observation.Survey {
				return 5
			}
			return 10
		}
		next := "–"
		if i+1 < len(r.Under) {
			next = m.numbers.metres(steps[i+1].Length, rounding(steps[i+1].Basis))
		}
		place := observation.Weakest(r.Basis, x.Basis)
		rows = append(rows, []string{
			strconv.Itoa(i + 1), named + state, m.numbers.metres(x.At, rounding(place)), next,
			m.numbers.metres(x.Width, rounding(x.Size)) + " (" + word[sourceWord[x.Size]] + ")", word[sourceWord[x.Basis]],
		})
	}
	return table(word["rafters_below"], head, rows, []float64{10, 58, 28, 26, 30, 28})
}

// laidFlat is the outline of a side of a roof with its lower left corner at zero, and how a point gets onto it.
func (m *Model) laidFlat(on geometry.OnRoof) (outline plane.Ring, flat func(geometry.Point3) p2) {
	for _, r := range m.g.Roofs {
		for i := range r.Planes {
			if x := &r.Planes[i]; r.ID == on.Roof && x.ID == on.Plane {
				lay := x.Flat()
				for _, p := range x.Ring {
					outline = append(outline, lay(p))
				}
				origin, _ := outline.Bounds()
				flat = func(p geometry.Point3) p2 { return lay(p).Sub(origin) }
				for i, p := range outline {
					outline[i] = p.Sub(origin)
				}
			}
		}
	}
	return outline, flat
}
