package draw

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// The drawing of a field of solar panels shows its side of the roof at right angles, so that lengths up the slope are
// true, with the recorded rafters below the panels. It has no hooks, rails or loads: nobody has worked them out.

// The colours of counter battens and battens, apart from the rafters and from each other.
const (
	counterColor = "#0f766e"
	battenColor  = "#b45309"
)

// panelRow is the distance between two rows of dimensions, mm on paper: each has a word below its numbers.
const panelRow = 11.0

// mostRows of rafters one above the other get dimensions.
const mostRows = 4

// mostListed pieces of rafters are in the list. A longer one fits on no sheet, whatever the scale.
const mostListed = 100

// facing says which way the side of a roof faces, to tell the sheets of several fields apart; empty when nobody knows.
func (m *Model) facing(on geometry.OnRoof) string {
	if _, x := m.g.RoofSide(on); x != nil {
		if n := m.g.Faces(x); n >= 0 {
			return ", " + m.t.word["faces_"+strings.ReplaceAll(geometry.Compass[n], "-", "_")]
		}
	}
	return ""
}

func (m *Model) panelsDrawing(f *geometry.SolarField, scale float64, battens bool) *drawing {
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
	unnamed := c.keptFree(m, f, r, flat)
	// a point from its place along the row of rafters and its place in their direction
	at := func(along, across float64) p2 {
		if r.Along == 1 {
			return p2{across, along}
		}
		return p2{along, across}
	}
	var laths *geometry.Battens
	if battens {
		laths = geometry.BattensUnder(m.g, f.ID)
		c.battens(laths)
	}
	for _, x := range r.Under {
		ends := [2]float64{x.At, x.At}
		if x.Ends != nil {
			ends = *x.Ends
		}
		half := x.Width / 2
		ring := plane.Ring{at(ends[0]-half, x.From), at(ends[0]+half, x.From), at(ends[1]+half, x.To), at(ends[1]-half, x.To)}
		c.outline(plane.Polygon(ring), ink("S-RAFTER", "visible").dashed("hidden").in(memberColor).of(x.Element))
	}
	// the numbers of rafters close to each other stand one above the other
	const numberHeight, level = 2.5, 3.2 // mm on paper
	lines, levels := r.Lines(), 0
	var taken []float64 // where the last number of every level ends
	for _, l := range lines {
		text, half := strconv.Itoa(l.Number), 0.0
		if half = textWidth(text, c.mm(numberHeight), false)/2 + c.mm(0.5); r.Along == 1 {
			half = c.mm(level) / 2
		}
		k := slices.IndexFunc(taken, func(end float64) bool { return end <= l.At-half })
		if k < 0 {
			k, taken = len(taken), append(taken, 0)
		}
		taken[k], levels = l.At+half, max(levels, k)
		c.text(c.letter(at(l.At, r.Side[1-r.Along]+c.mm(3+level*float64(k))), text, numberHeight, ink("S-RAFTER", "thin").in(memberColor)))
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
			away, offset = p2{-away[0], -away[1]}, c.mm(panelRow+3+level*float64(levels))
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
	rafterRows := r.Rows()
	if len(lines) > 0 {
		for _, row := range rafterRows[:min(len(rafterRows), mostRows)] {
			places, sources := []float64{r.Low[r.Along]}, []observation.Provenance{}
			for _, s := range row.Steps {
				places, sources = append(places, places[len(places)-1]+s.Length), append(sources, s.Basis)
			}
			// a rafter with its middle outside the panels: the row begins or ends with it, not with the edge
			if row.Steps[0].Length < 0 {
				places, sources = places[1:], sources[1:]
			}
			if n := len(sources); n > 0 && row.Steps[len(row.Steps)-1].Length < 0 {
				places, sources = places[:n], sources[:n-1]
			}
			dimension(r.Along, false, places, sources)
		}
		first, last := lines[0], lines[len(lines)-1]
		places, sources := []float64{0, first.At}, []observation.Provenance{observation.Weakest(r.Basis, first.Basis)}
		if len(lines) > 1 {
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
	d := &drawing{canvas: c, title: word["panels"], name: "panels-" + shortID(f.ID, "e-"), storeys: m.storeyIDs(), subtitle: name + m.facing(f.OnRoof)}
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
	case len(lines) == 0 && len(r.Askew) > 0: // said below
	case len(lines) == 0:
		d.notes = append(d.notes, word["rafters_beside"])
	default:
		d.blocks = append(d.blocks, m.rafterTable(r))
	}
	if len(r.Askew) > 0 {
		d.notes = append(d.notes, word["rafters_askew"])
	}
	if len(unnamed) > 0 {
		d.notes = append(d.notes, m.t.fill("panels_around", "names", strings.Join(unnamed, ", ")))
	}
	if slices.ContainsFunc(rafterRows, func(x geometry.RafterRow) bool {
		return slices.ContainsFunc(x.Steps, func(s geometry.Step) bool { return s.Between > 0 })
	}) {
		d.notes = append(d.notes, word["rafters_between"])
	}
	if len(rafterRows) > 1 {
		d.notes = append(d.notes, word["rafter_rows"])
	}
	if len(rafterRows) > mostRows {
		d.notes = append(d.notes, word["rafter_rows_more"])
	}
	if r.Crooked() > 0 {
		d.notes = append(d.notes, word["rafters_crooked"])
	}
	if len(lines) > 0 {
		d.notes = append(d.notes, word["rows_rounded"])
	}
	if laths != nil {
		m.battenNotes(d, laths)
	}
	d.notes = append(d.notes, word["panels_note"])
	panel := word["panel"]
	if f.State == building.Planned {
		panel += ", " + word["planned"]
	}
	rowsOf := []legendRow{{stroke("thin", style.Dash, black), panel}}
	if len(lines) > 0 {
		rowsOf = append(rowsOf, legendRow{stroke("visible", "hidden", memberColor), word["rafter_below"]})
	}
	if laths != nil {
		if b := laths.Counter; b != nil && len(b.Strips) > 0 {
			rowsOf = append(rowsOf, legendRow{battenSymbol(b, counterColor), word["counter_batten"]})
		}
		if b := laths.Battens; b != nil && len(b.Strips) > 0 {
			rowsOf = append(rowsOf, legendRow{battenSymbol(b, battenColor), word["batten"]})
		}
	}
	if len(r.Openings) > 0 {
		rowsOf = append(rowsOf, legendRow{func(c *Canvas, at p2) {
			c.fill(plane.Polygon(rectangle(at[0]-3, at[1]-1.5, at[0]+3, at[1]+1.5)), "#dcebf5", "A-SHEET")
		}, m.typeName(geometry.RoofWindowType)})
	}
	d.blocks = append(d.blocks, legend(word["legend"], rowsOf, 2))
	return d
}

// keptFree draws what the panels go around besides roof windows, such as a dormer or a chimney, each with its name. It
// gives the names that have no room in the drawing.
func (c *Canvas) keptFree(m *Model, f *geometry.SolarField, r *geometry.Rafters, flat func(geometry.Point3) p2) (unnamed []string) {
	var named []string
	for _, k := range f.KeptFree {
		if slices.ContainsFunc(r.Openings, func(o geometry.RoofOpening) bool { return o.Element == k.ID }) {
			continue
		}
		ring := make(plane.Ring, len(k.Ring))
		for i, p := range k.Ring {
			ring[i] = flat(p)
		}
		c.outline(plane.Polygon(ring), ink("A-ROOF", "thin").of(k.ID))
		name := m.nameOn(k.ID)
		if name == "" || slices.Contains(named, name) {
			continue
		}
		low, high := ring.Bounds()
		if textWidth(name, c.mm(2.5), false) > 0.9*(high[0]-low[0]) || c.mm(3.5) > high[1]-low[1] {
			if !slices.Contains(unnamed, name) {
				unnamed = append(unnamed, name)
			}
			continue
		}
		named = append(named, name)
		c.text(c.letter(low.Add(0.5, high.Sub(low)), name, 2.5, ink("A-ROOF", "thin")))
	}
	return slices.DeleteFunc(unnamed, func(name string) bool { return slices.Contains(named, name) })
}

// nameOn is the name of something on a roof; empty for a wall, which belongs to the dormer or gable it carries.
func (m *Model) nameOn(id string) string {
	for _, x := range m.g.Roofs {
		if x.ID == id {
			return cmp.Or(m.name(x.Named), m.typeName(x.Type))
		}
	}
	for _, x := range m.g.Elements {
		if x.ID == id {
			return cmp.Or(m.name(x.Named), m.typeName(x.Type))
		}
	}
	return ""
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
	// the next one beside it is not always the one with the next number
	next := map[int]struct {
		number int
		step   geometry.Step
	}{}
	for _, row := range r.Rows() {
		for i, n := range row.Numbers[1:] {
			if old, ok := next[row.Numbers[i]]; !ok || row.Steps[i+1].Length < old.step.Length {
				old.number, old.step = n, row.Steps[i+1]
				next[row.Numbers[i]] = old
			}
		}
	}
	rounding := func(p observation.Provenance) float64 {
		if p == observation.Survey {
			return 5
		}
		return 10
	}
	var rows [][]string
	for i, x := range r.Under {
		if len(rows) == mostListed && len(r.Under) > mostListed+1 {
			rows = append(rows, []string{"…", m.t.fill("and_more", "n", strconv.Itoa(len(r.Under)-mostListed)), "", "", "", ""})
			break
		}
		named, state := "", ""
		for _, e := range m.g.Elements {
			if e.ID == x.Element {
				named = cmp.Or(m.name(e.Named), m.typeName(e.Type))
			}
		}
		if x.State == building.Planned {
			state = ", " + word["planned"]
		}
		to := "–"
		if n, ok := next[x.Number]; ok && (i == 0 || r.Under[i-1].Number != x.Number) {
			if to = m.numbers.metres(n.step.Length, rounding(n.step.Basis)); n.number != x.Number+1 {
				to += " (" + word["number"] + " " + strconv.Itoa(n.number) + ")"
			}
		}
		step := rounding(observation.Weakest(r.Basis, x.Basis))
		at := m.numbers.metres(x.At, step)
		if x.Ends != nil {
			at = m.numbers.metres(x.Ends[0], step) + " – " + m.numbers.metres(x.Ends[1], step)
		}
		rows = append(rows, []string{
			strconv.Itoa(x.Number), named + state, at, to,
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
