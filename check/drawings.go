package check

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const rounding = 5.0 // mm; dimensions on drawings are rounded to half a centimetre

func byID(rows []*observation.Observation) map[string]*observation.Observation {
	result := make(map[string]*observation.Observation, len(rows))
	for _, o := range rows {
		result[o.ID] = o
	}
	return result
}

// sheet names the drawing of a row like `A-101 b (2026-03-02)`.
func sheet(o *observation.Observation) string {
	text := cmp.Or(o.Drawing, o.ID)
	if o.Revision != "" {
		text += " " + o.Revision
	}
	if o.Issued != "" {
		text += " (" + o.Issued + ")"
	}
	return text
}

type station struct {
	point string
	at    float64
}

// stations returns the distance of every named point of a chain from its beginning.
func stations(o *observation.Observation) []station {
	var result []station
	at := 0.0
	for i, p := range o.Points {
		if i > len(o.Values) {
			break
		}
		if i > 0 {
			at += o.Values[i-1]
		}
		if p != "" {
			result = append(result, station{p, at})
		}
	}
	return result
}

// drawings compares what drawings say with each other, with their own totals and with the result.
func (c *checker) drawings() {
	var rows []*observation.Observation
	for _, s := range c.b.Sessions {
		for _, o := range s.Rows {
			if !c.b.Withdrawn(o) {
				rows = append(rows, o)
			}
		}
	}
	rows = observation.NotSuperseded(rows)
	chains := slices.DeleteFunc(slices.Clone(rows), func(o *observation.Observation) bool { return o.Kind != observation.Chain })
	slices.SortStableFunc(chains, func(a, b *observation.Observation) int {
		return cmp.Or(observation.CompareIssue(a, b), cmp.Compare(a.ID, b.ID))
	})
	rowsThatCount := byID(c.b.Rows())
	counted := slices.DeleteFunc(slices.Clone(chains), func(o *observation.Observation) bool { return rowsThatCount[o.ID] == nil })
	// in the order in which one mistake explains the next difference
	d := &differences{checker: c, finished: geometry.FinishedHeights(c.b)}
	for _, o := range counted {
		d.chainAgainstTotal(o)
	}
	for _, pair := range observation.SameValue(rows) {
		d.values(pair)
	}
	for i, o := range chains {
		d.chainAgainstOthers(chains[:i], o)
	}
	for _, o := range counted {
		if !raw(o) {
			d.chainAgainstResult(o)
		}
	}
	d.report()
	for _, o := range OpenQuestions(c.b) {
		c.add(OpenQuestion(o))
	}
}

// OpenQuestions are the questions that drawings leave open and nobody has answered.
func OpenQuestions(b *building.Building) []*observation.Observation {
	return slices.DeleteFunc(slices.Clone(b.Rows()), func(o *observation.Observation) bool { return o.Kind != observation.Note || !o.Question })
}

// IsOpenQuestion tells whether a finding is a question that a drawing leaves open.
func IsOpenQuestion(finding string) bool { return strings.HasPrefix(finding, "f-open-question-") }

// OpenQuestion is what a check says about one of them.
func OpenQuestion(o *observation.Observation) Finding {
	return newFinding("open_question", []string{o.ID}, o.Note)
}

// cause is one mistake with all the places where it shows.
type cause struct {
	finding Finding
	sheets  string      // the two drawings that differ; empty for a cause that explains nothing else
	row     string      // the chain that does not add up
	size    float64     // of the difference
	points  []string    // where it shows
	more    []i18n.Text // further places, in words
}

// differences collects what drawings say differently, grouped by cause: a wall that has moved by 100 mm changes two
// rooms, their corners and every chain that crosses it, but it is one thing to look at.
type differences struct {
	*checker
	finished func(*observation.Observation) (float64, bool)
	causes   []*cause
}

// add reports a difference, or adds it to the cause that explains it. rows are the chains it was found in.
func (d *differences) add(next cause, place i18n.Text, rows ...string) {
	i := slices.IndexFunc(d.causes, func(c *cause) bool {
		if math.Abs(c.size-next.size) >= rounding {
			return false
		}
		return c.row != "" && slices.Contains(rows, c.row) || c.sheets != "" && c.sheets == next.sheets ||
			next.sheets == "" && slices.ContainsFunc(next.points, func(p string) bool { return slices.Contains(c.points, p) })
	})
	if i < 0 {
		d.causes = append(d.causes, &next)
		return
	}
	c := d.causes[i]
	c.more = append(c.more, place)
	for _, p := range next.points {
		if !slices.Contains(c.points, p) {
			c.points = append(c.points, p)
		}
	}
}

func (d *differences) report() {
	for _, c := range d.causes {
		f := c.finding
		for _, p := range c.points {
			if !slices.Contains(f.Objects, p) {
				f.Objects = append(f.Objects, p)
			}
		}
		if len(c.more) > 0 {
			places := c.more[:min(3, len(c.more))]
			if rest := len(c.more) - len(places); rest > 0 {
				f.say(i18n.M("%s; also %s and %d more", f.text, places, rest))
			} else {
				f.say(i18n.M("%s; also %s", f.text, places))
			}
		}
		d.found = append(d.found, f)
	}
}

func difference(pair observation.Competing, older, newer string, value float64, points ...string) Finding {
	used := i18n.M("both count, decide which one is right")
	if pair.Decided {
		used = i18n.M("the later one is used")
	}
	objects := append([]string{pair.Older.ID, pair.Newer.ID}, points...)
	return newFinding("drawing_difference", objects, sheet(pair.Older), older, sheet(pair.Newer), newer, used).
		with(plane.R1(value), "mm")
}

// raw rows are measured between unplastered walls: the same place has another value there.
func raw(o *observation.Observation) bool { return o.Reference == "structural" }

func sheets(pair observation.Competing) string { return sheet(pair.Older) + " / " + sheet(pair.Newer) }

// values compares two rows about the same thing.
func (d *differences) values(pair observation.Competing) {
	older, newer := pair.Older.Value, pair.Newer.Value
	if k := pair.Newer.Kind; (k == observation.Distance || k == observation.Thickness) && raw(pair.Older) != raw(pair.Newer) {
		return
	}
	if len(older) == 1 && len(newer) == 1 {
		before, after := older[0], newer[0]
		if pair.Older.Datum != pair.Newer.Datum { // one of them counts from the raw floor
			var okBefore, okAfter bool
			before, okBefore = d.finished(pair.Older)
			after, okAfter = d.finished(pair.Newer)
			if !okBefore || !okAfter {
				return
			}
		}
		if size := math.Abs(before - after); size >= 1 {
			f := difference(pair, number(older[0]), number(newer[0]), after-before)
			d.causes = append(d.causes, &cause{finding: f, size: size})
		}
		return
	}
	if pair.Newer.Kind != observation.Coordinate || len(older) < 2 || len(newer) < 2 {
		return
	}
	at := pair.Newer.At
	for i, axis := range []string{"x", "y"} {
		if size := math.Abs(older[i] - newer[i]); size >= rounding {
			f := difference(pair, axis+" = "+number(older[i]), axis+" = "+number(newer[i]), newer[i]-older[i], at)
			d.add(cause{finding: f, sheets: sheets(pair), size: size, points: []string{at}},
				i18n.M("%s of %s %s against %s", axis, at, number(older[i]), number(newer[i])))
		}
	}
}

func (d *differences) chainAgainstTotal(o *observation.Observation) {
	sum := 0.0
	for _, v := range o.Values {
		sum += v
	}
	if o.Total != nil && math.Abs(sum-*o.Total) >= rounding {
		size := math.Abs(sum - *o.Total)
		sum = plane.R1(sum)
		f := newFinding("chain_not_closed", []string{o.ID}, number(sum), number(*o.Total)).with(sum, "mm")
		d.causes = append(d.causes, &cause{finding: f, row: o.ID, size: size})
	}
}

func (d *differences) chainAgainstOthers(earlier []*observation.Observation, o *observation.Observation) {
	own := stations(o)
	for _, old := range earlier {
		if old.Axis != o.Axis || raw(old) != raw(o) {
			continue
		}
		first := map[string]float64{}
		for _, s := range stations(old) {
			first[s.point] = s.at
		}
		common := slices.DeleteFunc(slices.Clone(own), func(s station) bool { _, ok := first[s.point]; return !ok })
		for i := 1; i < len(common); i++ {
			p, q := common[i-1], common[i]
			before, after := math.Abs(first[q.point]-first[p.point]), math.Abs(q.at-p.at)
			if size := math.Abs(before - after); size >= rounding {
				pair := observation.Compete(old, o)
				f := difference(pair, number(before), number(after), after-before, p.point, q.point)
				d.add(cause{finding: f, sheets: sheets(pair), size: size, points: []string{p.point, q.point}},
					i18n.M("%s to %s %s against %s", p.point, q.point, number(before), number(after)), old.ID, o.ID)
			}
		}
	}
}

type pointAt struct {
	place    plane.P2
	surveyed bool
}

// chainAgainstResult compares every step of a chain with the points of the result.
func (d *differences) chainAgainstResult(o *observation.Observation) {
	if d.points == nil {
		d.points = map[string]pointAt{}
		for _, p := range d.g.Points {
			if p.X != nil && p.Determined {
				d.points[p.ID] = pointAt{plane.P2{*p.X, *p.Y}, p.Provenance == observation.Survey}
			}
		}
	}
	chain := stations(o)
	for i := 1; i < len(chain); i++ {
		p, q := chain[i-1], chain[i]
		a, okA := d.points[p.point]
		b, okB := d.points[q.point]
		if !okA || !okB {
			continue
		}
		way := b.place.Sub(a.place)
		actual, drawn := math.Hypot(way[0], way[1]), q.at-p.at
		switch o.Axis {
		case "x":
			actual = math.Abs(way[0])
		case "y":
			actual = math.Abs(way[1])
		}
		objects := []string{o.ID, p.point, q.point}
		surveyed, difference := a.surveyed || b.surveyed, actual-drawn
		if surveyed && math.Abs(difference) > 30 {
			d.measured("plan_deviation", plane.R1(difference), "mm", objects...)
		} else if !surveyed && math.Abs(difference) > 2*rounding {
			actual = plane.R1(actual)
			f := newFinding("chain_geometry_difference", objects, number(drawn), number(actual)).with(actual, "mm")
			d.add(cause{finding: f, size: math.Abs(difference), points: []string{p.point, q.point}},
				i18n.M("%s to %s %s, in the model %s", p.point, q.point, number(drawn), number(actual)), o.ID)
		}
	}
}
