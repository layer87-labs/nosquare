package heat

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Kinds of measures.
const (
	OutsideWall   = "outside_wall"
	InsideWall    = "inside_wall"
	OnRoof        = "roof"
	TopCeiling    = "top_ceiling"
	CeilingBelow  = "ceiling_below" // in the heated room, under its ceiling
	FloorOnTop    = "floor_on_top"  // in the heated room, on its floor
	CellarCeiling = "cellar_ceiling"
	NewWindows    = "windows"
)

// Plan is what the planned measures would change, as far as it is computed. Before and after hold the same parts: those with a
// figure on both sides. While nothing that a measure covers has one, they hold only what the measures cover, and no figure: the
// loss of everything else would look like a result.
type Plan struct {
	Compared
	// Open names the measures that are not computed, or not for all they cover, and why.
	Open     []string  `json:"not_computed,omitempty"`
	Groups   []Change  `json:"groups"`
	Measures []Outcome `json:"measures"`
}

// Compared is the loss of some parts before and after.
type Compared struct {
	Before Sum    `json:"before"`
	After  Sum    `json:"after"`
	Saved  Range  `json:"saved,omitempty"` // W; left out at 0, and while nothing is known
	Text   string `json:"saved_text,omitempty"`
	// Small: what is saved is less than one step of the rounded figures before and after. They would show nothing or far too
	// much, so they have no text then.
	Small bool `json:"only_saved,omitempty"`

	rough bool // an estimated U-value is in what is saved
}

// Change is one group before and after, with all measures together.
type Change struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Compared
	U *U `json:"u,omitempty"` // after
}

// Outcome is one measure, computed as if it were the only one.
type Outcome struct {
	building.Measure
	Name string  `json:"name"`
	Area float64 `json:"area"` // m² that it covers
	Compared
	// Without is the area it covers for which nothing can be computed, because something is not known.
	Without float64 `json:"without,omitempty"`
	// Most is what goes through at most afterwards, also where nobody knows how the part is built today.
	Most *Most `json:"at_most,omitempty"`
	// Unfit are parts it was meant for where it does not go, with the reason.
	Unfit []string `json:"unfit,omitempty"`
	// Twice are layers that are built there, as thick as this, and may be the same work. over has the thicker ones too.
	Twice      []Twice `json:"counts_twice,omitempty"`
	over       []Twice
	Quantities []string `json:"quantities"`
	Changes    []string `json:"changes"`
	// Dangers are what to have checked first. Nosquare checks none of it.
	Dangers []string `json:"dangers"`
}

// Most is an upper bound for the loss after insulating: whatever a part lets through today, a layer of insulation all over it
// lets through no more than its conductivity divided by its thickness. It only holds for insulation outside, without gaps and
// without moving air behind it. Inside, ceilings and walls go through it, and at a ceiling the room behind gets colder.
type Most struct {
	Watts float64 `json:"watts"`
	Area  float64 `json:"area"` // m² that it holds for
	Text  string  `json:"text"`
	At    string  `json:"at"`
	Rest  string  `json:"rest,omitempty"` // about the area it does not hold for
}

// add counts a part with its loss before and after. Without one of the two it is in neither sum.
func (c *Compared) add(was, now *Part) {
	if was.Watts != nil && now.Watts != nil {
		c.Before.add(was)
		c.After.add(now)
		d := less(*was.Watts, *now.Watts)
		c.Saved = c.Saved.plus(d)
		c.rough = c.rough || d != Range{} && (was.U.Estimated || now.U.Estimated)
		return
	}
	missing := *was
	missing.Watts = nil
	c.Before.add(&missing)
	c.After.add(&missing)
}

func (c *Compared) finish(lang string) {
	c.Before.finish(lang)
	c.After.finish(lang)
	if c.Before.Known() {
		c.Text = lessText(c.Saved, c.rough, lang)
		if c.Small = c.Saved != (Range{}) && max(math.Abs(c.Saved.Low), math.Abs(c.Saved.High)) < max(c.Before.step, c.After.step); c.Small {
			c.Before.Figure, c.Before.Text, c.After.Figure, c.After.Text = "", "", "", ""
		}
	}
	c.Saved = c.Saved.rounded(0)
}

// fits says whether a measure can be put on a part. why is only there when it is meant for such parts but not for this one.
func fits(m *building.Measure, p *Part, lang string) (ok bool, why string) {
	const spare = 10.0 // mm; nobody measures rafters better than that
	tight := m.Rafters != nil && m.Insulation != nil && p.free != nil && m.Thickness > *p.free+spare
	if m.Rafters != nil && p.Kind == RoofPart {
		switch {
		case p.solid:
			return false, i18n.T(lang, "No rafters are recorded there, so nothing can go between them.")
		case p.filled:
			return false, i18n.T(lang, "Something lies between the rafters already. Nothing more goes in there.")
		case tight:
			return false, i18n.T(lang, "Between the rafters there is room for %s cm. The insulation is thicker.", decimal(strconv.FormatFloat(plane.Round(*p.free/10, 1), 'f', -1, 64), lang))
		}
	}
	if m.Rafters != nil && (p.Kind == Ceiling || p.Kind == Floor) {
		switch {
		case p.solid:
			return false, i18n.T(lang, "No beams are recorded there, so nothing can go between them.")
		case p.filled:
			return false, i18n.T(lang, "Something lies between the beams already. Nothing more goes in there.")
		case tight:
			return false, i18n.T(lang, "Between the beams there is room for %s cm. The insulation is thicker.", decimal(strconv.FormatFloat(plane.Round(*p.free/10, 1), 'f', -1, 64), lang))
		}
	}
	switch m.Kind {
	case OutsideWall:
		switch {
		case p.Kind != Wall:
			return false, ""
		case p.Other == NeighbourHeated || p.Other == NeighbourUnheated:
			return false, i18n.T(lang, "A house stands against it. There is no room for insulation outside.")
		case p.Other == Ground:
			return false, i18n.T(lang, "It stands in the ground. That needs a different way of insulating.")
		}
		return true, ""
	case InsideWall:
		return p.Kind == Wall || p.Kind == InnerWall, ""
	case OnRoof:
		return p.Kind == RoofPart, ""
	case TopCeiling:
		if p.Kind == Ceiling && p.Beside != "" && p.Other == Unknown {
			return false, i18n.T(lang, "Nobody has said whether the room above is heated.")
		}
		return p.Kind == Ceiling, ""
	case CeilingBelow:
		return p.Kind == Ceiling, ""
	case FloorOnTop:
		return p.Kind == Floor, ""
	case CellarCeiling:
		if p.Kind == Floor && p.Other == Ground {
			return false, i18n.T(lang, "It lies on the ground. Nobody can get below it.")
		}
		return p.Kind == Floor, ""
	case NewWindows:
		return p.Kind == Window || p.Kind == RoofWindow || p.Kind == Door, ""
	}
	return false, ""
}

// Fits reports whether a measure of this kind makes sense for a group at all.
func Fits(kind string, x *Group, e *Envelope) bool {
	for i := range e.Parts {
		if p := &e.Parts[i]; p.Group == x.ID {
			if ok, _ := fits(&building.Measure{Kind: kind}, p, ""); ok {
				return true
			}
		}
	}
	return false
}

// after is the U-value with a measure. One bound of the old value gives one bound of the new one.
func after(m *building.Measure, u *U, lang string) *U {
	r := *u
	r.Text = MeasureText(m.Kind, lang)
	switch {
	case m.Kind == NewWindows:
		r.Low, r.High, r.Estimated, r.Source = m.U, m.U, false, Entered
	case m.Rafters != nil:
		// the two bounds of a mixed layer, see valuer.through
		wood, wool := m.Thickness/1000/m.Rafters.Conductivity, m.Thickness/1000/m.Conductivity
		share := m.Rafters.Share
		r.Low = share/(1/u.Low+wood) + (1-share)/(1/u.Low+wool)
		r.High = 1 / (1/u.High + 1/(share/wood+(1-share)/wool))
		r.Estimated = true
	default:
		r.Low, r.High = with(u.Low, m.Thickness, m.Conductivity), with(u.High, m.Thickness, m.Conductivity)
	}
	return r.rounded()
}

// with is a part with a measure on it: with another U-value and what goes through then.
func (p *Part) with(m *building.Measure, lang string) (then Part, ok bool) {
	then = *p
	if then.Other == NeighbourHeated { // nothing goes through, whatever the wall is
		return then, true
	}
	if then.U == nil {
		if m.Kind != NewWindows { // new ones need no old value
			return then, false
		}
		then.U = &U{}
		then.Missing = slices.DeleteFunc(slices.Clone(p.Missing), func(x string) bool { return x == NoU })
	}
	then.U = after(m, then.U, lang)
	if then.Inside == nil || then.Beyond == nil || then.Other == Unknown {
		return then, true
	}
	d := *then.Inside - *then.Beyond
	low, high := then.Area*then.U.Low*d, then.Area*then.U.High*d
	then.Watts = &Range{min(low, high), max(low, high)}
	return then, true
}

// less is what is saved. Both ends of the old and the new value belong together, so they are not mixed.
func less(before, now Range) Range {
	a, b := before.Low-now.Low, before.High-now.High
	return Range{min(a, b), max(a, b)}
}

func (e *Envelope) plan(values *valuer, g *geometry.Geometry, measures []building.Measure, lang string) {
	if len(measures) == 0 {
		return
	}
	r := &Plan{Groups: make([]Change, len(e.Groups)), Measures: []Outcome{}}
	after := make([]Group, len(e.Groups))
	covered := make([]Compared, len(e.Groups)+1) // the same without the parts that no measure covers; the last one is the house
	for i, x := range e.Groups {
		r.Groups[i].ID, r.Groups[i].Name = x.ID, x.Name
	}
	for i := range e.Parts {
		p := &e.Parts[i]
		then, touched := *p, false
		for k := range measures {
			m := &measures[k]
			if !slices.Contains(m.Objects, p.Object) {
				continue
			}
			if ok, _ := fits(m, p, lang); ok {
				then, _ = then.with(m, lang)
				touched = true
			}
		}
		r.add(p, &then)
		if touched {
			covered[len(e.Groups)].add(p, &then)
		}
		if k := slices.IndexFunc(e.Groups, func(x Group) bool { return x.ID == p.Group }); k >= 0 {
			r.Groups[k].add(p, &then)
			if touched {
				covered[k].add(p, &then)
			}
			after[k].addU(&then, lang)
		}
	}
	if !covered[len(e.Groups)].Before.Known() {
		r.Compared = covered[len(e.Groups)]
	}
	r.Before.lacks, r.After.lacks = few(e.without, lang), few(e.without, lang)
	r.finish(lang)
	for i := range r.Groups {
		if x := covered[i]; x.Before.Area > 0 && !x.Before.Known() {
			r.Groups[i].Compared = x
		}
		r.Groups[i].finish(lang)
		r.Groups[i].U = after[i].U
	}
	for _, m := range measures {
		o := e.outcome(values, g, m, lang)
		r.Measures = append(r.Measures, o)
		if slices.ContainsFunc(m.Objects, e.Uncomputed) {
			r.Open = append(r.Open, i18n.T(lang, "%s: some of what it covers could not be computed. Its area, its quantities and what it saves are too small here.", o.Name))
			if o.Area == 0 {
				continue // that is all there is to say
			}
		}
		switch {
		case o.Without > 0:
			var why []string
			for _, x := range o.Before.Missing {
				why = append(why, x.Text)
			}
			if len(why) == 0 {
				why = append(why, MissingText(NoU, lang))
			}
			r.Open = append(r.Open, i18n.T(lang, "%s: not computed for %s m² (%s)", o.Name, Decimal(o.Without, 1, lang), strings.Join(why, ", ")))
		case o.Area == 0:
			why := i18n.T(lang, "There is nothing here that it fits.")
			if !slices.ContainsFunc(e.Parts, func(p Part) bool { return slices.Contains(m.Objects, p.Object) }) {
				why = i18n.T(lang, "It belongs to no room of which somebody has said that it is heated.")
			}
			if len(o.Unfit) > 0 {
				why = strings.Join(o.Unfit, " ")
			}
			r.Open = append(r.Open, i18n.T(lang, "%s: not computed. %s", o.Name, why))
		}
	}
	e.Plan = r
}

func (e *Envelope) outcome(values *valuer, g *geometry.Geometry, m building.Measure, lang string) Outcome {
	o := Outcome{Measure: m, Name: MeasureText(m.Kind, lang), Quantities: []string{}, Changes: []string{}, Dangers: append([]string{}, dangers(m.Kind, lang)...)}
	var on []*Part
	for i := range e.Parts {
		p := &e.Parts[i]
		if !slices.Contains(m.Objects, p.Object) {
			continue
		}
		ok, why := fits(&m, p, lang)
		if !ok {
			if why != "" && !slices.Contains(o.Unfit, why) {
				o.Unfit = append(o.Unfit, why)
			}
			continue
		}
		on = append(on, p)
		o.Area += p.Area
		then, _ := p.with(&m, lang)
		o.add(p, &then)
	}
	o.Without = o.Before.Without
	o.finish(lang)
	o.Area, o.Without = plane.Round(o.Area, 2), plane.Round(o.Without, 2)
	o.most(on, lang)
	if len(on) > 0 {
		o.quantities(g, on, lang)
		o.changes(g, on, lang)
		o.over = values.twice(&m, on)
		o.Twice = same(o.over, &m)
	}
	return o
}

// most works out Most, where it holds. Between rafters the wood goes past the insulation. Where a layer of air is recorded,
// the wind may blow behind the insulation. Parts whose size nobody has measured are left out.
func (o *Outcome) most(on []*Part, lang string) {
	if o.Kind != OutsideWall && o.Kind != OnRoof || o.Rafters != nil || slices.ContainsFunc(on, func(p *Part) bool { return p.air }) ||
		!slices.ContainsFunc(on, func(p *Part) bool { return p.U == nil }) {
		return
	}
	s, watts, area := Sum{}, 0.0, 0.0
	for _, p := range on {
		if p.Basis == observation.Assumed || p.Other != Outside || p.Inside == nil || p.Beyond == nil {
			continue
		}
		area += p.Area
		if d := *p.Inside - *p.Beyond; d > 0 {
			watts += p.Area * o.Conductivity / (o.Thickness / 1000) * d
			s.at("inside", *p.Inside)
			s.at(p.Other, *p.Beyond)
		}
	}
	if watts == 0 {
		return
	}
	value := figure(watts, 2, 1, lang)
	r := &Most{Watts: math.Ceil(watts), Area: plane.Round(area, 2), At: s.temperatures(lang)}
	r.Text = i18n.T(lang, "afterwards at most about %s W, if the insulation has no gaps and no air moves behind it", value)
	if rest := o.Area - area; rest > 0.05 {
		r.Rest = i18n.T(lang, "This holds for %s m². Nothing can be said about the other %s m².", Decimal(area, 1, lang), Decimal(rest, 1, lang))
	}
	o.Most = r
}

func distinct(on []*Part) []string {
	var ids []string
	for _, p := range on {
		if !slices.Contains(ids, p.Object) {
			ids = append(ids, p.Object)
		}
	}
	return ids
}

func (o *Outcome) quantities(g *geometry.Geometry, on []*Part, lang string) {
	add := func(format string, args ...any) { o.Quantities = append(o.Quantities, i18n.T(lang, format, args...)) }
	area := Decimal(o.Area, 1, lang)
	if o.Kind == NewWindows {
		if n := len(distinct(on)); n == 1 {
			add("1 piece, %s m²", area)
		} else {
			add("%d pieces, %s m² together", n, area)
		}
		return
	}
	thick := decimal(strconv.FormatFloat(plane.Round(o.Thickness/10, 1), 'f', -1, 64), lang)
	if o.Kind == OutsideWall || o.Kind == InsideWall {
		add("%s m² of insulation, %s cm thick, windows and doors left out", area, thick)
	} else {
		add("%s m² of insulation, %s cm thick", area, thick)
	}
	if o.Kind == OnRoof {
		add("The overhang of the roof is not in it.")
	}
	if o.Kind != OutsideWall && o.Kind != InsideWall {
		return
	}
	reveals, count := 0.0, 0
	for _, x := range g.Openings {
		walls := append([]string{x.Wall}, x.Walls...)
		if x.State == building.Removed || x.State == building.Planned || x.Width.Value == nil || x.Height.Value == nil ||
			!slices.ContainsFunc(on, func(p *Part) bool { return slices.Contains(walls, p.Object) }) {
			continue
		}
		reveals += 2 * (*x.Width.Value + *x.Height.Value) / 1000
		count++
	}
	if count == 1 {
		add("%s m around one window or door, sill included", Decimal(reveals, 1, lang))
	} else if count > 0 {
		add("%s m around %d windows and doors, sills included", Decimal(reveals, 1, lang), count)
	}
}

func (o *Outcome) changes(g *geometry.Geometry, on []*Part, lang string) {
	add := func(text string) { o.Changes = append(o.Changes, text) }
	if o.Kind == NewWindows {
		return
	}
	cm := func(mm float64) string { return Decimal(mm/10, 0, lang) }
	exact := func(mm float64) string { // with a millimetre where there is one
		return decimal(strconv.FormatFloat(plane.Round(mm/10, 1), 'f', -1, 64), lang)
	}
	grown := cm(o.Thickness)
	walls := map[string]*geometry.Wall{}
	low, high := math.Inf(1), 0.0
	for _, id := range distinct(on) {
		if i := slices.IndexFunc(g.Walls, func(x *geometry.Wall) bool { return x.ID == id }); i >= 0 {
			walls[id] = g.Walls[i]
			low, high = min(low, g.Walls[i].Thickness.Mean), max(high, g.Walls[i].Thickness.Mean)
		}
	}
	if len(walls) > 0 {
		if cm(low) == cm(high) {
			add(i18n.T(lang, "The walls grow from %s to %s cm.", cm(high), cm(high+o.Thickness)))
		} else {
			add(i18n.T(lang, "The walls grow from %s–%s to %s–%s cm.", cm(low), cm(high), cm(low+o.Thickness), cm(high+o.Thickness)))
		}
	}
	switch o.Kind {
	case OutsideWall:
		add(i18n.T(lang, "Windows and doors that stay where they are sit %s cm deeper from outside. Less light comes in.", grown))
		if left, ok := overhang(g, on, walls); !ok {
			add(i18n.T(lang, "How far the roof reaches over these walls is not known."))
		} else if left > o.Thickness {
			add(i18n.T(lang, "The roof reaches %s cm over the wall now, %s cm afterwards, at the narrowest place.", cm(left), cm(left-o.Thickness)))
		} else {
			add(i18n.T(lang, "The roof reaches %s cm over the wall at the narrowest place. That does not cover the insulation; the edge of the roof would have to be extended.", cm(left)))
		}
		if gap, ok := toBoundary(g, walls); !ok {
			add(i18n.T(lang, "The distance to the boundary is not known."))
		} else if gap > o.Thickness {
			add(i18n.T(lang, "To the boundary it is %s m now and %s m afterwards, at the narrowest place.", Decimal(gap/1000, 2, lang), Decimal((gap-o.Thickness)/1000, 2, lang)))
		} else {
			add(i18n.T(lang, "The insulation would reach over the boundary."))
		}
	case InsideWall:
		smaller := map[string]float64{}
		var order []string
		for _, p := range on {
			x := walls[p.Object]
			if x == nil {
				continue
			}
			for _, f := range x.Faces {
				if f.Room != nil && *f.Room == p.Room && !slices.Contains(order, p.Room+x.ID) {
					order = append(order, p.Room+x.ID)
					smaller[p.Room] += plane.Line(f.Line).Length() * o.Thickness / 1e6
				}
			}
		}
		for _, r := range g.Rooms {
			if d := smaller[r.ID]; d > 0 && r.Area.Value != nil {
				add(i18n.T(lang, "%s: from %s to about %s m²", named(r.Named, r.ID, lang), Decimal(*r.Area.Value, 1, lang), Decimal(*r.Area.Value-d, 1, lang)))
			}
		}
	case OnRoof:
		if o.Rafters == nil {
			add(i18n.T(lang, "On top of the rafters the roof grows by %s cm, and with it the edges, dormers and connections to chimneys.", grown))
		} else {
			switch room, known := spaces(on); {
			case !known:
				add(i18n.T(lang, "Between the rafters nothing grows, as long as they are at least %s cm high.", exact(o.Thickness)))
			case o.Thickness > room:
				add(i18n.T(lang, "Between the rafters there is room for %s cm, and the insulation is %s cm thick. Measure again whether it fits.", exact(room), exact(o.Thickness)))
			default:
				add(i18n.T(lang, "Between the rafters there is room for %s cm. Nothing grows.", exact(room)))
			}
		}
	case TopCeiling, CeilingBelow, FloorOnTop, CellarCeiling:
		if o.Rafters != nil {
			switch room, known := spaces(on); {
			case !known:
				add(i18n.T(lang, "Between the beams nothing grows, as long as they are at least %s cm high.", exact(o.Thickness)))
			case o.Thickness > room:
				add(i18n.T(lang, "Between the beams there is room for %s cm, and the insulation is %s cm thick. Measure again whether it fits.", exact(room), exact(o.Thickness)))
			default:
				add(i18n.T(lang, "Between the beams there is room for %s cm. Nothing grows.", exact(room)))
			}
			return
		}
		o.thicker(on, lang)
		inside := o.Kind == CeilingBelow || o.Kind == FloorOnTop
		switch o.Kind {
		case TopCeiling:
			add(i18n.T(lang, "Above the ceiling the floor of the loft lies %s cm higher.", grown))
			add(i18n.T(lang, "Doors and stairs up there stay where they are. Below a door %s cm are missing then, and the last step to the loft gets that much higher.", grown))
		case CeilingBelow:
			add(i18n.T(lang, "The heated rooms get %s cm lower.", grown))
		case FloorOnTop:
			add(i18n.T(lang, "The floor lies %s cm higher, and the rooms get that much lower.", grown))
			add(i18n.T(lang, "Doors, steps, window sills and radiators stay where they are. Below a door %s cm are missing then.", grown))
		case CellarCeiling:
			add(i18n.T(lang, "The rooms below get %s cm lower.", grown))
		}
		for _, r := range g.Rooms {
			if r.ClearHeight.Min > 0 && slices.ContainsFunc(on, func(p *Part) bool { return inside && p.Room == r.ID || !inside && p.Beside == r.ID }) {
				name, now, then := named(r.Named, r.ID, lang), Decimal(r.ClearHeight.Min/1000, 2, lang), Decimal(max(0, r.ClearHeight.Min-o.Thickness)/1000, 2, lang)
				if r.ClearHeight.Max > r.ClearHeight.Min+10 { // below a slope
					add(i18n.T(lang, "%s, at its lowest place: from %s to %s m", name, now, then))
				} else {
					add(i18n.T(lang, "%s: from %s to %s m", name, now, then))
				}
			}
		}
	}
}

// spaces is how much room there is between the rafters or beams of all these parts, in mm.
func spaces(on []*Part) (least float64, known bool) {
	least = math.Inf(1)
	for _, p := range on {
		if p.free == nil {
			return 0, false
		}
		least = min(least, *p.free)
	}
	return least, len(on) > 0
}

// thicker says how floors and ceilings grow, as far as it is known how thick they are.
func (o *Outcome) thicker(on []*Part, lang string) {
	low, high := math.Inf(1), 0.0
	for _, p := range on {
		if p.thick == nil {
			return
		}
		low, high = min(low, *p.thick), max(high, *p.thick)
	}
	cm := func(mm float64) string { return Decimal(mm/10, 0, lang) }
	if cm(low) == cm(high) {
		o.Changes = append(o.Changes, i18n.T(lang, "All layers together grow from %s to %s cm.", cm(high), cm(high+o.Thickness)))
	} else {
		o.Changes = append(o.Changes, i18n.T(lang, "All layers together grow from %s–%s to %s–%s cm.", cm(low), cm(high), cm(low+o.Thickness), cm(high+o.Thickness)))
	}
}

func outer(x *geometry.Wall) []plane.P2 {
	for _, f := range x.Faces {
		if f.Room == nil && len(f.Line) > 1 {
			return f.Line
		}
	}
	return nil
}

// overhang is how far the roof reaches over walls, at the narrowest place, in mm.
func overhang(g *geometry.Geometry, on []*Part, walls map[string]*geometry.Wall) (least float64, ok bool) {
	var slopes []plane.Ring
	for _, r := range g.Roofs {
		if r.State != building.Removed && r.State != building.Planned {
			for _, p := range r.Planes {
				slopes = append(slopes, plane.PlanRing(p.Ring))
			}
		}
	}
	covered := func(at plane.P2) bool {
		return slices.ContainsFunc(slopes, func(r plane.Ring) bool { return r.Contains(at) })
	}
	least = math.Inf(1)
	for _, p := range on {
		x := walls[p.Object]
		if x == nil || p.Direction == nil {
			continue
		}
		line := outer(x)
		out := plane.P2{math.Cos(*p.Direction * math.Pi / 180), math.Sin(*p.Direction * math.Pi / 180)}
		for i := 1; i < len(line); i++ {
			at := plane.Mid(line[i-1], line[i])
			if !covered(at.Add(-20, out)) { // no roof above this wall: a lower part of the house, or none recorded
				continue
			}
			d := 0.0
			for d < 3000 && covered(at.Add(d+5, out)) {
				d += 5
			}
			least, ok = min(least, d), true
		}
	}
	return least, ok
}

// toBoundary is the distance of walls from the boundary of the plot, at the narrowest place, in mm.
func toBoundary(g *geometry.Geometry, walls map[string]*geometry.Wall) (least float64, ok bool) {
	if g.Site == nil || g.Site.Boundary == nil || len(g.Site.Boundary.Ring) < 3 {
		return 0, false
	}
	ring := plane.PlanRing(g.Site.Boundary.Ring)
	least = math.Inf(1)
	for _, x := range walls {
		line := outer(x)
		for _, p := range line {
			_, d := ring.Nearest(p)
			least, ok = min(least, d), true
		}
		for _, p := range ring { // a corner of the plot next to a long wall
			if len(line) > 1 {
				least = min(least, plane.Line(line).Distance(p))
			}
		}
	}
	return least, ok
}

// MeasureText names a kind of measure.
func MeasureText(kind, lang string) string {
	switch kind {
	case OutsideWall:
		return i18n.T(lang, "Insulate walls outside")
	case InsideWall:
		return i18n.T(lang, "Insulate walls inside")
	case OnRoof:
		return i18n.T(lang, "Insulate the roof")
	case TopCeiling:
		return i18n.T(lang, "Insulate the top ceiling from above")
	case CeilingBelow:
		return i18n.T(lang, "Insulate the ceiling from below, in the room")
	case FloorOnTop:
		return i18n.T(lang, "Insulate on top of the floor, in the room")
	case CellarCeiling:
		return i18n.T(lang, "Insulate the cellar ceiling from below")
	case NewWindows:
		return i18n.T(lang, "New windows and doors")
	}
	return kind
}

// dangers are what a specialist should look at first, by kind of measure. They are questions and no statements about this house.
func dangers(kind, lang string) (list []string) {
	add := func(text string) { list = append(list, text) }
	switch kind {
	case OutsideWall:
		add(i18n.T(lang, "Fire: have a specialist say which insulation this building may have, and what has to go around windows and between floors."))
		add(i18n.T(lang, "Boundary: ask the building authority how close to it a thicker wall may come, and your neighbour if it reaches over."))
		add(i18n.T(lang, "Cold spots: have the joints at windows, ceilings, balconies and the base of the wall planned, so that no water settles there."))
	case InsideWall:
		add(i18n.T(lang, "Damp in the wall: have a specialist check whether the old wall gets colder and water settles behind the insulation."))
		add(i18n.T(lang, "Ends of wooden beams: if ceilings lie on this wall with wooden beams, have a specialist check whether their ends stay dry."))
		add(i18n.T(lang, "Tight layers: have it checked whether paint, tiles or foil on either side keep the wall from drying."))
		add(i18n.T(lang, "Cold spots: inner walls and ceilings that meet the outer wall interrupt the insulation. Have these places looked at."))
	case OnRoof, TopCeiling:
		add(i18n.T(lang, "Damp: have a specialist check whether air from the rooms can get into the insulation, and what keeps it out."))
		add(i18n.T(lang, "Fire: ask the chimney sweep how far insulation has to stay away from chimneys and flue pipes, and what may be used next to them."))
		add(i18n.T(lang, "Air in the roof: have it checked whether the roof needs air to move through it, and whether the insulation leaves room for that."))
	case CeilingBelow:
		add(i18n.T(lang, "Damp in the ceiling: have a specialist check whether what lies above the insulation gets colder and water settles there."))
		add(i18n.T(lang, "Fire: ask the chimney sweep how far insulation has to stay away from chimneys and flue pipes, and what may be used next to them."))
	case FloorOnTop:
		add(i18n.T(lang, "Damp in the floor: have a specialist check whether water can come up from below, and whether what lies under the insulation gets colder and stays dry."))
		add(i18n.T(lang, "Load: have it checked whether the insulation and what comes on top of it carry furniture, and whether the ceiling below carries both."))
	case CellarCeiling:
		add(i18n.T(lang, "Cold spots: ask how to deal with the places where the insulation stops at walls and pipes."))
	case NewWindows:
		add(i18n.T(lang, "Mould: have it checked whether the new windows are tighter than the old ones, whether the walls are then the coldest place, and how to air the rooms."))
		add(i18n.T(lang, "Joints: ask how the gap between window and wall is made tight and insulated."))
	}
	if slices.Contains([]string{TopCeiling, CeilingBelow, FloorOnTop, CellarCeiling}, kind) {
		add(i18n.T(lang, "Wooden beams: if there are any, have a specialist check whether they and their ends stay dry afterwards."))
		add(i18n.T(lang, "Sound: have it checked whether steps and voices are heard more afterwards, if somebody lives above or below."))
	}
	add(i18n.T(lang, "Old materials: have it checked before work starts whether there are hazardous substances in what is taken out, drilled or covered."))
	if kind == OutsideWall || kind == InsideWall || kind == OnRoof || kind == NewWindows {
		add(i18n.T(lang, "Listed building: ask the authority whether yours is one, and what is allowed then."))
	}
	add(i18n.T(lang, "This is not everything. Ask what else matters for your house."))
	return list
}

// Unchecked belongs beside the dangers.
func Unchecked(lang string) string {
	return i18n.T(lang, "Nosquare checks none of this: not damp, not sound, not fire protection, not building law, not whether the wall, the roof or the ceiling carries it. A professional has to.")
}
