package geometry

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Between two points of a line its depth is only known where the ground runs straight from one to the other, as the line
// does. These are the limits for that.
const (
	nearStep    = 1000.0 // mm around the end of a wall or bank, or around one of which not everything is known
	leastSpread = 30.0   // mm the ground may leave the straight way, also when the heights are more exact
	mostSpread  = 100.0  // and at most, however uncertain they are
)

// vague is a wall or bank of which nobody can tell where the ground steps, or how high.
type vague struct {
	id        string
	lines     [][]Point3 // what is known of its top and its foot, without heights
	somewhere bool       // no line of it has a place as a whole: it may be anywhere
	plain     bool       // a garden wall without a foot: it may as well stand on level ground
	said      bool       // somebody said that the ground is as high on both sides, and no height speaks against it
	hint      string     // what to say when a line passes it; empty when it is said anyway
}

// neverThere reports whether a wall or bank was entered by mistake. One that was removed did shape the ground.
func neverThere(e *building.Element) bool { return mistaken(e.State, e.Props) }

func mistaken(state building.State, props map[string]any) bool {
	mistake, _ := props["site.mistake"].(bool)
	return mistake && state.Or() == building.Removed
}

// levelBoth reports whether somebody said that the ground is as high on both sides of a garden wall. Measured heights
// count more than that.
func levelBoth(e *building.Element) bool {
	level, _ := e.Props["site.level"].(bool)
	return level && e.Type == WallType && len(e.Foot) == 0
}

// vagueSteps are the walls and banks that do not shape the terrain although the ground may step there: something about
// them is missing, they are being built, or they were removed and nobody has said what became of the ground.
func (w *work) vagueSteps() {
	p := w.plot
	for _, e := range w.b.Plot.Elements {
		state := e.State.Or()
		if state == building.Planned || neverThere(e) || e.Type != BankType && e.Type != WallType && len(e.Foot) == 0 ||
			slices.ContainsFunc(p.steps, func(s step) bool { return s.id == e.ID && s.high }) {
			continue
		}
		v := vague{id: e.ID, plain: e.Type == WallType && len(e.Foot) == 0}
		whole := false
		for _, ids := range [][]string{e.Line, e.Foot} {
			var line []Point3
			for _, id := range ids {
				if xy, ok := w.xy[id]; ok {
					line = append(line, xy.At(0))
				}
			}
			if len(line) > 0 && e.Closed {
				line = append(line, line[0])
			}
			if len(line) > 0 {
				v.lines = append(v.lines, line)
				whole = whole || len(line) >= len(ids)
			}
		}
		v.somewhere = !whole
		if v.said = levelBoth(e); v.said && whole && w.stepsAt(v.lines[0]) {
			v.said, v.plain = false, false
			w.skip(e.ID, contradicted, e.ID)
			p.vague = append(p.vague, v)
			continue
		}
		switch {
		case v.said:
			v.hint = contradicted
		case state != building.Existing:
			v.hint = "step_unsettled"
		case v.plain:
			v.hint = "wall_ground_missing"
		case len(e.Foot) == 0:
			w.skip(e.ID, "step_foot_missing", e.ID)
		}
		p.vague = append(p.vague, v)
	}
}

// contradicted is the rule for a garden wall that is said to have the same ground on both sides although measured
// heights differ.
const contradicted = "level_contradicted"

// measuredBeside is a height that was measured close to a wall: how far along the wall, and how sure it is.
type measuredBeside struct{ along, z, sigma float64 }

// stepsAt reports whether heights measured close to a wall differ from one side to the other. Those on the wall itself
// belong to both. A wall may run downhill, so a height is compared with the ones across at the same place along it.
func (w *work) stepsAt(line []Point3) bool {
	p, planned := w.plot, w.plannedEdges()
	var groups [3][]measuredBeside // to the right of the wall, on it, to the left
	for _, id := range slices.Sorted(maps.Keys(p.terrain)) {
		xy, ok := w.xy[id]
		if !ok || slices.Contains(planned, id) {
			continue
		}
		if side, along, away := beside(line, xy); away < nearStep {
			groups[side+1] = append(groups[side+1], measuredBeside{along, p.terrain[id], p.sigmas[id]})
		}
	}
	for _, g := range groups {
		slices.SortStableFunc(g, func(a, b measuredBeside) int { return cmp.Compare(a.along, b.along) })
	}
	// compared tells whether a height has others across at its place along the wall, and whether one differs from them.
	compared := func(some, others []measuredBeside, anywhere bool) (at, differs bool) {
		for _, x := range some {
			i, _ := slices.BinarySearchFunc(others, x.along, func(o measuredBeside, at float64) int { return cmp.Compare(o.along, at) })
			low, high := others[max(i-1, 0)], others[min(i, len(others)-1)]
			if !anywhere && (x.along < low.along-1 || x.along > high.along+1) {
				continue
			}
			z := low.z
			if length := high.along - low.along; length > 0 {
				z += min(max((x.along-low.along)/length, 0), 1) * (high.z - low.z)
			}
			at = true
			differs = differs || math.Abs(x.z-z) > spreadOf(math.Hypot(x.sigma, max(low.sigma, high.sigma)))
		}
		return at, differs
	}
	for _, pair := range [][2]int{{0, 1}, {0, 2}, {1, 2}} {
		a, b := groups[pair[0]], groups[pair[1]]
		if len(a) == 0 || len(b) == 0 {
			continue
		}
		one, differs := compared(a, b, false)
		two, differ := compared(b, a, false)
		if !one && !two { // none lies across from another: the next one has to do
			_, differ = compared(a, b, true)
		}
		if differs || differ {
			return true
		}
	}
	return false
}

// beside tells on which side of a line a place lies, 1 for the left, -1 for the right and 0 for on it, how far along the
// line that is and how far away from it.
func beside(line []Point3, at Point2) (side int, along, away float64) {
	run, off := 0.0, 0.0
	away = math.Inf(1)
	for i := 1; i < len(line); i++ {
		a, b := line[i-1].Plan(), line[i].Plan()
		length := plane.Dist(a, b)
		if length == 0 {
			continue
		}
		u := plane.Unit(a, b)
		t := min(max(at.Sub(a).Dot(u), 0), length)
		// At a corner two pieces are as close: the one that the place lies further off from knows the side.
		if gap, turn := plane.Dist(a.Add(t, u), at), u.Cross(at.Sub(a)); gap < away-1e-6 || gap < away+1e-6 && math.Abs(turn) > math.Abs(off) {
			away, off, along = gap, turn, run+t
		}
		run += length
	}
	switch {
	case off > 1:
		side = 1
	case off < -1:
		side = -1
	}
	return side, along, away
}

// otherSide reports whether a way leads from one side of a line to the other, also past its end. One that runs along
// the line does not.
func otherSide(line []Point3, a, b Point2) bool {
	from, _, _ := beside(line, a)
	to, _, _ := beside(line, b)
	return from != to || crossed(a, b, line)
}

// withoutWrongLevels takes the statement off the walls whose measured heights speak against it, so that no reader of
// the file relies on it.
func (w *work) withoutWrongLevels() {
	if w.out.Site == nil {
		return
	}
	for _, b := range w.out.Site.Barriers {
		if slices.ContainsFunc(w.skipped, func(s Skipped) bool { return s.ID == b.ID && s.Rule == contradicted }) {
			b.Props = maps.Clone(b.Props)
			delete(b.Props, "site.level")
		}
	}
}

// breaks marks the points of a line after which its depth is not known until the next one.
func (w *work) breaks(line []Point3, ground []*Ground) {
	for i := 1; i < len(ground); i++ {
		if p, q := ground[i-1], ground[i]; p != nil && q != nil && w.doubtful(p, q, line[i-1].Plan(), line[i].Plan()) {
			p.StepAfter = true
		}
	}
}

// doubtful reports whether the ground between two points of a line may leave the straight way from one to the other by
// more than the depths are uncertain.
func (w *work) doubtful(p, q *Ground, a, b Point2) bool {
	s := w.plot
	za, onA := s.terrain[p.Point]
	zb, onB := s.terrain[q.Point]
	spread := w.spread(p, q)
	level := onA && onB && math.Abs(za-zb) <= spread
	for _, v := range s.vague {
		if v.plain && level || !v.somewhere && !slices.ContainsFunc(v.lines, func(l []Point3) bool { return wayTo(a, b, l) < nearStep }) {
			continue
		}
		if v.said && (math.Abs(p.Terrain-q.Terrain) <= spread || !v.somewhere && !otherSide(v.lines[0], a, b)) {
			continue
		}
		hint := v.hint
		if v.said && !(onA && onB) {
			hint = "level_unmeasured" // one of the heights is only what the terrain has there
		}
		if hint != "" && !slices.ContainsFunc(w.skipped, func(x Skipped) bool { return x.ID == v.id && x.Rule == hint }) {
			w.skip(v.id, hint, v.id)
		}
		return true
	}
	if s.broken(a, b) || slices.ContainsFunc(s.steps, func(x step) bool { return x.high && x.passedClosely(a, b) }) {
		return true
	}
	return p.Depth != nil && q.Depth != nil && w.uneven(a, b, p.Terrain, q.Terrain, spread)
}

// spread is how far the ground may leave the straight way between two points before that says more than the uncertainty
// of their depths and heights, which is twice their standard deviation.
func (w *work) spread(p, q *Ground) float64 {
	sigma := 0.0
	for _, g := range []*Ground{p, q} {
		if g.DepthSigma != nil {
			sigma = max(sigma, math.Hypot(*g.DepthSigma, w.plot.sigmas[g.Point]))
		}
	}
	return spreadOf(sigma)
}

func spreadOf(sigma float64) float64 { return min(max(2*sigma, leastSpread), mostSpread) }

// uneven reports whether the terrain leaves the straight way from a to b: at an edge between two of its pieces, or at a
// height that was measured close by.
func (w *work) uneven(a, b Point2, za, zb, spread float64) bool {
	p := w.plot
	if p.surface.Empty() {
		return p.measured // there are heights, but no surface that follows them
	}
	d := b.Sub(a)
	length := d.Dot(d)
	if length < 1 {
		return false
	}
	straight := func(t float64) float64 { return za + t*(zb-za) }
	low, high := Point2{min(a[0], b[0]), min(a[1], b[1])}, Point2{max(a[0], b[0]), max(a[1], b[1])}
	for _, f := range p.surface.Facets {
		for i, u := range f {
			v := f[(i+1)%len(f)]
			if max(u[0], v[0]) < low[0] || min(u[0], v[0]) > high[0] || max(u[1], v[1]) < low[1] || min(u[1], v[1]) > high[1] {
				continue
			}
			side := v.Plan().Sub(u.Plan())
			turn := d.Cross(side)
			if math.Abs(turn) < 1e-9 {
				continue
			}
			from := u.Plan().Sub(a)
			t, along := from.Cross(side)/turn, from.Cross(d)/turn
			if t >= 0 && t <= 1 && along >= 0 && along <= 1 && math.Abs(u[2]+along*(v[2]-u[2])-straight(t)) > spread {
				return true
			}
		}
	}
	for _, q := range p.shown { // steeper than 45 degrees from there to the line
		t := min(max(q.Plan().Sub(a).Dot(d)/length, 0), 1)
		on := a.Add(t, d)
		away := plane.Dist(on, q.Plan())
		if away < nearStep && math.Abs(q[2]-straight(t))-away > spread && !p.overStep(on, q.Plan()) {
			return true
		}
	}
	return false
}

// passedClosely reports whether a way passes a wall or bank just beyond one of its ends, where the ground goes over from
// one level to the other and nobody has recorded how.
func (s step) passedClosely(a, b Point2) bool {
	if ring := between(s.top, s.foot); s.upright && ring != nil {
		if on := plane.Mid(a, b); ring.Contains(on) {
			if _, away := ring.Nearest(on); away > 1 { // it ends in the wall itself
				return true
			}
		}
	}
	reach := nearStep
	for _, q := range s.top {
		reach = max(reach, q[2]-alongLine(s.foot, q.Plan())[2])
	}
	for _, line := range [][]Point3{s.top, s.foot} {
		first, last := line[0].Plan(), line[len(line)-1].Plan()
		for _, end := range [][2]Point2{{line[1].Plan(), first}, {line[len(line)-2].Plan(), last}} {
			on := end[1].Add(reach, plane.Unit(end[0], end[1]))
			if crossed(a, b, []Point3{end[1].At(0), on.At(0)}) {
				return true
			}
		}
	}
	return false
}

// wayTo is how close a way comes to a line in plan, 0 when it crosses it.
func wayTo(a, b Point2, line []Point3) float64 {
	if crossed(a, b, line) {
		return 0
	}
	gap := math.Inf(1)
	for i, p := range line {
		gap = min(gap, plane.SegmentDistance(p.Plan(), a, b))
		if i > 0 {
			q := line[i-1].Plan()
			gap = min(gap, plane.SegmentDistance(a, q, p.Plan()), plane.SegmentDistance(b, q, p.Plan()))
		}
	}
	return gap
}
