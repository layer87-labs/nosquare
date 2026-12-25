package geometry

import (
	"cmp"
	"maps"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

const (
	moreTries = 1000 // how often two places are followed further to find out that one of them cannot be
	mostSeen  = 100  // points that are looked at each time
)

// places gives the points of the plot a first place, which decides on which side of a line they end up. Which one
// it is does not depend on the order in which points and measurements are written down.
//
// What was measured comes first, and what somebody estimated only fills the gaps: an estimate must not hide that the
// measurements leave two places.
type places struct {
	w         *work
	placed    map[string]Point2
	starts    map[string]Point2 // the points of the plot among them
	todo      []*building.Point
	about     map[string][]*observation.Observation
	measured  map[string][]*observation.Observation // the same without estimates
	near      map[string][]string                   // points that are measured from one another
	two       []string                              // two places fit
	uncertain []string                              // these, and what has no place without them
	certain   map[string]bool                       // the measurements alone leave one place
	tries     int
}

func (w *work) placePlot(p *building.Plot) *places {
	h := &places{w: w, placed: maps.Clone(w.xy), starts: map[string]Point2{}, todo: slices.Clone(p.Points),
		about: map[string][]*observation.Observation{}, measured: map[string][]*observation.Observation{}, near: map[string][]string{}, tries: moreTries}
	join := func(ids []string) {
		for _, id := range ids {
			h.near[id] = append(h.near[id], ids...)
		}
	}
	for _, x := range p.Points {
		if len(x.On) == 2 {
			join([]string{x.ID, x.On[0], x.On[1]})
		}
	}
	for _, o := range p.Observations {
		ids := slices.Compact(slices.Sorted(slices.Values(o.Mentioned())))
		for _, id := range ids {
			h.about[id] = append(h.about[id], o)
			if o.Source != "assumption" {
				h.measured[id] = append(h.measured[id], o)
			}
		}
		if o.Source != "assumption" {
			join(ids)
		}
	}
	for id, ids := range h.near {
		h.near[id] = slices.Compact(slices.Sorted(slices.Values(ids)))
	}
	h.measure(false)
	for h.follow() {
		h.measure(false)
	}
	h.certain = map[string]bool{}
	for id := range h.starts {
		h.certain[id] = true
	}
	// from here on only what one of two places would settle
	likely := &places{w: w, placed: maps.Clone(h.placed), starts: map[string]Point2{}, todo: slices.Clone(h.todo), about: h.about, measured: h.measured}
	likely.estimate(false)
	for h.pick(h.measured, likely.placed) {
		h.measure(true)
	}
	h.estimate(false)
	for h.pick(h.about, h.placed) {
		h.estimate(true)
	}
	return h
}

// refuted reports whether an estimated place contradicts the measurements that place a point alone. The solver would begin
// at it, and could end at a place that the measurements exclude.
func (h *places) refuted(o *observation.Observation) bool {
	if o.Kind != observation.Coordinate || o.Source != "assumption" || len(o.Value) < 2 || !h.certain[o.At] {
		return false
	}
	misfit := 0.0
	for _, x := range h.w.b.Plot.Points {
		if x.ID == o.At {
			for _, l := range loci(x.ID, x.On, h.measured[x.ID], h.placed) {
				misfit += l.misfit(Point2{o.Value[0], o.Value[1]})
			}
		}
	}
	return misfit >= unlikely
}

// see tells where a point can be because of some measurements.
func (h *places) see(x *building.Point, rows map[string][]*observation.Observation, placed map[string]Point2) sight {
	found := loci(x.ID, x.On, rows[x.ID], placed)
	s := h.w.guess(x.On, found, placed)
	if len(s.others) > 0 && len(h.measured[x.ID]) < len(h.about[x.ID]) && oneAfterAll(s, found) {
		s.others = nil
	}
	return s
}

// oneAfterAll reports whether the measurements cannot tell two places apart: the middle fits as well.
func oneAfterAll(s sight, found []locus) bool {
	other := slices.MaxFunc(s.others, func(a, b Point2) int { return cmp.Compare(plane.Dist(a, s.at), plane.Dist(b, s.at)) })
	between, worse := s.at.Add(plane.Dist(s.at, other)/2, plane.Unit(s.at, other)), 0.0
	for _, l := range found {
		worse += l.misfit(between) - l.misfit(s.at)
	}
	return worse <= 1
}

// measure places every point that has one place by what was measured. A point already counts for the next one, which only
// shifts the start of the solver by some millimetres.
func (h *places) measure(unsure bool) {
	for progress := true; progress && h.w.ctx.Err() == nil; {
		progress = false
		for _, x := range slices.Clone(h.todo) {
			if s := h.see(x, h.measured, h.placed); s.ok && len(s.others) == 0 {
				progress = h.set(map[string]Point2{x.ID: s.at}, unsure)
			}
		}
	}
}

// estimate does the same with what was estimated, all points of a round at once: which side an estimate picks must not
// depend on the points before it.
func (h *places) estimate(unsure bool) {
	for progress := true; progress && h.w.ctx.Err() == nil; {
		now := map[string]Point2{}
		for _, x := range h.todo {
			if s := h.see(x, h.about, h.placed); s.ok && len(s.others) == 0 {
				now[x.ID] = s.at
			}
		}
		progress = h.set(now, unsure)
	}
}

// byID are the points without a place, in an order that is not the one of the file.
func (h *places) byID() []*building.Point {
	return slices.SortedFunc(slices.Values(h.todo), func(a, b *building.Point) int { return cmp.Compare(a.ID, b.ID) })
}

func (h *places) set(now map[string]Point2, unsure bool) bool {
	h.todo = slices.DeleteFunc(h.todo, func(x *building.Point) bool {
		at, found := now[x.ID]
		if found {
			h.placed[x.ID], h.starts[x.ID] = at, at
			if unsure {
				h.uncertain = append(h.uncertain, x.ID)
			}
		}
		return found
	})
	return len(now) > 0
}

// pick decides for one of two places, the more likely one, so that others can follow. Of points that are measured from one
// another only the first is decided at a time: it may settle the next.
func (h *places) pick(rows map[string][]*observation.Observation, likely map[string]Point2) bool {
	all := maps.Clone(likely)
	maps.Copy(all, h.placed)
	now := map[string]Point2{}
	for _, x := range h.byID() {
		if slices.ContainsFunc(h.near[x.ID], func(id string) bool { _, decided := now[id]; return decided }) {
			continue
		}
		s := h.see(x, rows, h.placed)
		if !s.ok || len(s.others) == 0 {
			continue
		}
		if better := h.w.guess(x.On, loci(x.ID, x.On, h.about[x.ID], all), all); better.ok {
			s.at = better.at
		}
		h.two, now[x.ID] = append(h.two, x.ID), s.at
	}
	return h.w.ctx.Err() == nil && h.set(now, true)
}

// follow finds points of which one place contradicts what was measured further on, and leaves them the other one.
func (h *places) follow() bool {
	now := map[string]Point2{}
	for _, x := range h.byID() {
		if h.tries <= 0 || h.w.ctx.Err() != nil {
			break
		}
		s := h.see(x, h.measured, h.placed)
		if !s.ok || len(s.others) == 0 {
			continue
		}
		var left []Point2
		for _, at := range append([]Point2{s.at}, s.others...) {
			if h.tries--; !h.contradicts(x, at) {
				left = append(left, at)
			}
		}
		if len(left) > 0 && len(left) <= len(s.others) && !slices.ContainsFunc(left, func(p Point2) bool { return plane.Dist(p, left[0]) > samePlace }) {
			now[x.ID] = left[0]
		}
	}
	return h.set(now, false)
}

// contradicts reports whether a point cannot be at a place because of the points measured from it, and those from them.
func (h *places) contradicts(x *building.Point, at Point2) bool {
	placed := maps.Clone(h.placed)
	placed[x.ID] = at
	open := map[string]*building.Point{}
	for _, p := range h.todo {
		open[p.ID] = p
	}
	delete(open, x.ID)
	seen := []*building.Point{}
	for reach := []string{x.ID}; len(reach) > 0 && len(seen) < mostSeen; {
		now := map[string]Point2{}
		for _, from := range reach {
			for _, id := range h.near[from] {
				p := open[id]
				if _, done := now[id]; p == nil || done {
					continue
				}
				s := h.see(p, h.measured, placed)
				if s.ok && s.misfit >= unlikely {
					return true
				}
				if s.ok && len(s.others) == 0 {
					now[id] = s.at
				}
			}
		}
		reach = slices.Sorted(maps.Keys(now))
		for _, id := range reach {
			placed[id] = now[id]
			seen = append(seen, open[id])
			delete(open, id)
		}
	}
	for _, p := range append(seen, x) { // with what has got a place since
		misfit := 0.0
		for _, l := range loci(p.ID, p.On, h.measured[p.ID], placed) {
			misfit += l.misfit(placed[p.ID])
		}
		if misfit >= unlikely {
			return true
		}
	}
	return false
}

// sight is what measurements say about a point: its most likely place, and others that are as good.
type sight struct {
	at     Point2
	misfit float64
	others []Point2
	ok     bool
}

// guess finds the most likely place of a point and others that are as good.
func (w *work) guess(on []string, loci []locus, placed map[string]Point2) sight {
	type candidate struct {
		at     Point2
		misfit float64
		house  bool
	}
	var all []candidate
	add := func(p Point2) {
		c := candidate{at: p}
		for _, l := range loci {
			c.misfit += l.misfit(p)
		}
		if len(on) == 2 && placed != nil { // between the two, not beyond them
			a, b := placed[on[0]], placed[on[1]]
			if along := p.Sub(a).Dot(plane.Unit(a, b)); along < -samePlace || along > plane.Dist(a, b)+samePlace {
				c.misfit += unlikely
			}
		}
		c.house = w.insideHouse(p)
		all = append(all, c)
	}
	best := slices.SortedStableFunc(slices.Values(loci), func(a, b locus) int {
		return cmp.Or(cmp.Compare(a.sigma, b.sigma), cmp.Compare(a.kind, b.kind), cmp.Compare(a.radius, b.radius), a.centre.Compare(b.centre), a.u.Compare(b.u))
	})
	best = best[:min(len(best), startFrom)]
	for i, l := range best {
		if l.kind == solve.Coordinate {
			add(l.centre)
		}
		for _, o := range best[:i] {
			for _, p := range o.meet(l) {
				add(p)
			}
		}
	}
	if len(all) == 0 {
		return sight{}
	}
	slices.SortStableFunc(all, func(a, b candidate) int {
		if fits := cmp.Compare(btoi(a.misfit >= unlikely), btoi(b.misfit >= unlikely)); fits != 0 {
			return fits
		}
		if a.misfit < unlikely { // both possible: the one in the garden
			if place := cmp.Compare(btoi(a.house), btoi(b.house)); place != 0 {
				return place
			}
		}
		return cmp.Or(cmp.Compare(r1(a.misfit), r1(b.misfit)), a.at.Round().Compare(b.at.Round()))
	})
	s := sight{at: all[0].at, misfit: all[0].misfit, ok: true}
	for _, c := range all[1:] {
		if plane.Dist(c.at, s.at) > samePlace && c.misfit < unlikely && !c.house && c.misfit < s.misfit+9 {
			s.others = append(s.others, c.at)
		}
	}
	return s
}

func btoi(v bool) int {
	if v {
		return 1
	}
	return 0
}
