package geometry

import (
	"cmp"
	"maps"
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
	before = "\x00" // stands between the id of a point and the day until which it had a height
	anyDay = "~"    // later than every day: nobody knows when the ground was changed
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
	switch len(day) {
	case len("2006"), len("2006-01"): // some day in it: only what was measured later counts from the new ground
		return day + "-99", true
	case len("2006-01-02"):
		return day, true
	}
	return "", true
}

// MeasuredBefore reports whether something was measured before a day. When nobody knows one of the two, it was.
func MeasuredBefore(measured, day string) bool {
	return day == "" || day == anyDay || len(measured) < len("2006-01-02") || measured[:len("2006-01-02")] < day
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
