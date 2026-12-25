package geometry

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// The ground on a plot changes when an area gets a new surface or steps are built. What was measured before that day counts
// from the ground that was there then. A place that changed twice had three grounds, so every height and every depth
// belongs to the one between two of these days.

// StepsSince is the property with the day from which on steps outside are there. Without it they always were.
const StepsSince = "site.since"

const (
	before  = "\x00" // stands between the id of a point and the day until which it had a height
	someDay = "-99"  // after a month or a year: nobody knows the day in it
	anyDay  = "~"    // later than every day: nobody knows when the ground was changed
)

// change is a place where the ground is another one since a day.
type change struct {
	ring  plane.Ring
	day   string  // or anyDay
	area  *graded // nil: nobody knows how the new surface runs until it is measured
	never bool    // it was entered by mistake
}

func (c *change) covers(at Point2) bool { return inOutline(c.ring, at) }

func inOutline(ring plane.Ring, at Point2) bool {
	_, away := ring.Nearest(at)
	return away < onBoundary || ring.Contains(at)
}

// NewGroundSince is the day from which on the ground within the outline of an element is another one than before, "" when
// nobody knows the day. That also holds for one that was removed again: the ground from before does not come back.
func NewGroundSince(e *building.Element) (day string, changed bool) {
	state := e.State.Or()
	if state != building.Existing && state != building.Removed || len(e.Outline) < 3 {
		return "", false
	}
	if e.Grade != nil {
		return e.Grade.Since, state == building.Existing || e.Grade.Since != ""
	}
	since := e.Props[StepsSince]
	if e.Type != StepsType || since == nil {
		return "", false
	}
	day, _ = since.(string)
	if !readableDay.MatchString(day) {
		return "", true
	}
	if len(day) < len("2006-01-02") { // some day in it: only what was measured later counts from the new ground
		day += someDay
	}
	return day, true
}

// readableDay is a day, or as much of one as somebody knew. 12.05.2027 would sort before every other day.
var readableDay = regexp.MustCompile(`^[0-9]{4}(-(0[1-9]|1[0-2])(-(0[1-9]|[12][0-9]|3[01]))?)?$`)

// dayOf is the day on which something was measured, "" when nobody can read one.
func dayOf(measured string) string {
	const length = len("2006-01-02")
	if len(measured) < length || !readableDay.MatchString(measured[:length]) {
		return ""
	}
	return measured[:length]
}

// MeasuredBefore reports whether something was measured before a day. When nobody knows one of the two, it was.
func MeasuredBefore(measured, day string) bool {
	on := dayOf(measured)
	return day == "" || day == anyDay || on == "" || on < day
}

// dated leaves out what was measured where the ground was changed when nobody can tell which came first: it could count
// from either ground, so it says nothing. The place is named.
func (w *work) dated(id string, at Point2, rows []*observation.Observation) []*observation.Observation {
	if !slices.ContainsFunc(w.plot.changes, func(c *change) bool { return c.covers(at) }) {
		return rows
	}
	kept := slices.DeleteFunc(slices.Clone(rows), func(o *observation.Observation) bool {
		on := dayOf(o.Time)
		if on == "" && readableDay.MatchString(o.Time) { // only its month or year, which may be over before the change
			on = o.Time + someDay
			if slices.ContainsFunc(w.plot.changes, func(c *change) bool { return c.day <= on && c.covers(at) }) {
				return true
			}
		}
		return on == "" || slices.ContainsFunc(w.plot.changes, func(c *change) bool { // only the month or the year of the change is known
			part, some := strings.CutSuffix(c.day, someDay)
			return some && strings.HasPrefix(on, part) && c.covers(at)
		})
	})
	if len(kept) < len(rows) && !slices.ContainsFunc(w.skipped, func(s Skipped) bool { return s.ID == id && s.Rule == "ground_undated" }) {
		w.skip(id, "ground_undated", id)
	}
	return kept
}

// changedGround are the places on the plot where the ground was changed.
func (w *work) changedGround() []*change {
	var found []*change
	for _, e := range w.b.Plot.Elements {
		day, changed := NewGroundSince(e)
		if !changed || !w.known(e.Outline...) {
			continue
		}
		c := &change{ring: counterClockwise(w.at(e.Outline)), day: cmp.Or(day, anyDay), never: mistaken(e.State, e.Props)}
		if since := e.Props[StepsSince]; since != nil && day == "" {
			w.skip(e.ID, "ground_day_unreadable", e.ID)
		}
		if i := slices.IndexFunc(w.plot.graded, func(g *graded) bool { return g.e == e }); i >= 0 {
			c.area = w.plot.graded[i]
			c.area.since = c.day
		}
		found = append(found, c)
	}
	return found
}

// until is the day until which the ground was there that something was measured from: the first change after it. It is ""
// for the ground of today.
func (p *plot) until(at Point2, o *observation.Observation) string {
	day := ""
	for _, c := range p.changes {
		if (day == "" || c.day < day) && MeasuredBefore(o.Time, c.day) && c.covers(at) {
			day = c.day
		}
	}
	return day
}

// lastChange is the one that made the ground of today.
func (p *plot) lastChange(at Point2) *change {
	var last *change
	for _, c := range p.changes {
		if (last == nil || c.day >= last.day) && c.covers(at) {
			last = c
		}
	}
	return last
}

// plannedAt is the planned surface at a place. The last one lies on top.
func (p *plot) plannedAt(at Point2) *graded {
	for _, g := range slices.Backward(p.graded) {
		if !g.built() && inOutline(g.ring, at) {
			return g
		}
	}
	return nil
}

// heightID names the height that a point had until a day.
func heightID(point, until string) string {
	if until == "" {
		return point
	}
	return point + before + until
}

// pointOf is the point that a height belongs to.
func pointOf(height string) string {
	point, _, _ := strings.Cut(height, before)
	return point
}

// latest are those of some measurements that belong to the most recent ground, and the day until which that was there.
func (p *plot) latest(at Point2, rows []*observation.Observation) (list []*observation.Observation, until string) {
	for _, o := range rows {
		day := p.until(at, o)
		if len(list) > 0 && day != until {
			if day != "" && (until == "" || day < until) {
				continue
			}
			list = nil
		}
		list, until = append(list, o), day
	}
	return list, until
}

// upperEnd names the height of the ground that a surface keeps at its upper end: for a new one that before it was laid,
// for a planned one that of today. It is "" when nobody knows it.
func (p *plot) upperEnd(g *graded, at Point2) string {
	id := g.e.Grade.From
	if g.built() {
		if _, ok := p.terrain[heightID(id, g.since)]; ok {
			return heightID(id, g.since)
		}
		if last := p.lastChange(at); last != nil && last.day > g.since {
			return ""
		}
	}
	if _, ok := p.terrain[id]; ok {
		return id
	}
	return ""
}

// newSurface puts the ground of areas that are built to where it is now, and takes the heights from before away.
func (w *work) newSurface(known map[string]Point3) {
	for _, id := range slices.Sorted(maps.Keys(known)) {
		point := pointOf(id)
		if point == id {
			continue
		}
		at := known[id].Plan()
		if _, again := known[point]; !again {
			if c := w.plot.lastChange(at); c != nil && c.area != nil && c.area.known {
				known[point] = at.At(r1(c.area.surface.Z(at)))
			}
		}
		delete(known, id)
	}
	for _, c := range w.plot.changes {
		if c.area == nil || !c.area.known {
			continue
		}
		for _, id := range slices.Concat(c.area.e.Outline, []string{c.area.e.Grade.From, c.area.e.Grade.To}) {
			if _, there := known[id]; !there && w.plot.lastChange(w.xy[id]) == c {
				known[id] = w.xy[id].At(r1(c.area.surface.Z(w.xy[id])))
			}
		}
	}
}
