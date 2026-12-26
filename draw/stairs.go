package draw

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

type stairLabel struct {
	stair *geometry.Stair
	free  shape  // where the label may stand
	way   string // says that the flight leads down, where another one leads up
}

func (p *plan) drawStairs() {
	m, k := p.m, p.m.kit
	var up, down []*geometry.Stair
	for _, s := range m.stairs {
		if s.From == p.id {
			up = append(up, s)
		}
		if s.To == p.id {
			down = append(down, s)
		}
	}
	var covered shape
	var labels []stairLabel
	for _, s := range up {
		k.At(s.ID)
		foot := k.Inner(s.Footprint)
		over := slices.ContainsFunc(down, func(d *geometry.Stair) bool {
			return k.Intersection(k.Inner(d.Footprint), foot).Area() > 0.2*foot.Area()
		})
		low, label := p.stairUp(s, over)
		covered, labels = k.Union(covered, low), append(labels, label)
	}
	for _, s := range down {
		steps := m.treads(s)
		free := k.Difference(k.Difference(k.Union(steps...), k.Grow(covered, 1)), p.solid)
		for _, x := range steps {
			p.outline(k.Intersection(x, free).Simplify(0.5), p.style("A-STAIR", "thin", "", s.ID))
		}
		meets := !covered.Empty() && !free.Empty() && covered.Gap(free) <= 0
		p.walkingLine(s, k.Grow(free, 5), !meets, false)
		// two flights on top of each other need one label
		twin := meets && slices.ContainsFunc(up, func(x *geometry.Stair) bool {
			return x.Risers == s.Risers && math.Abs(value(x.Rise)-value(s.Rise)) < 1
		})
		if !twin {
			labels = append(labels, stairLabel{s, free, p.m.t.word["way_down"]})
		}
	}
	for _, x := range labels {
		if len(up) == 0 {
			x.way = ""
		}
		p.stairLabel(x)
	}
	for _, s := range slices.Concat(up, down) {
		p.take(k.Difference(k.Union(m.treads(s)...), p.solid), 1.5, 0.3)
	}
}

func (m *Model) treads(s *geometry.Stair) []shape {
	result := make([]shape, len(s.Solids))
	for i, x := range s.Solids {
		result[i] = m.inner(x.Top)
	}
	return result
}

// stairUp draws the lower part solid, a cut line and the upper part dashed. It returns the area that the lower part
// covers.
func (p *plan) stairUp(s *geometry.Stair, overOther bool) (shape, stairLabel) {
	m, k := p.m, p.m.kit
	steps := m.treads(s)
	at, u, cut := p2{}, p2{}, false
	for i := 1; i < len(s.WalkingLine) && !cut; i++ {
		if a, b := s.WalkingLine[i-1], s.WalkingLine[i]; a[2] <= p.z && p.z < b[2] {
			at, u, cut = crossing(a, b, p.z-a[2], p.z-b[2]).Plan(), plane.Unit(a.Plan(), b.Plan()), true
		}
	}
	thin := p.style("A-STAIR", "thin", "", s.ID)
	if !cut {
		for _, x := range steps {
			p.outline(k.Difference(x, p.solid), thin)
		}
		whole := k.Union(steps...)
		return whole, stairLabel{s, whole, ""}
	}
	n := plane.Left(u)
	const slant, far = 0.5, 20000
	half := value(s.Width)/2 + p.mm(1.2)
	on := func(side, shift float64) p2 { return at.Add(side*half, n).Add(side*slant*half+shift, u) }
	before := k.Inner(ring{
		on(1, 0), on(-1, 0), on(-1, 0).Add(-far, n).Add(-far, u), on(1, 0).Add(far, n).Add(-far, u),
	})
	var low, rest []shape
	for i, x := range steps {
		_, top := heights(s.Solids[i])
		if top > p.z+3*value(s.Rise) {
			rest = append(rest, x)
			continue
		}
		low = append(low, x)
	}
	for _, x := range low {
		rest = append(rest, k.Difference(x, before))
		p.outline(k.Difference(k.Intersection(x, before), p.solid).Simplify(0.5), thin)
	}
	covered := k.Intersection(k.Union(low...), before)
	if !overOther {
		for _, x := range rest {
			p.outline(k.Difference(x, p.solid).Simplify(0.5), p.style("A-STAIR-ABOVE", "dim", "above", s.ID))
		}
	}
	for _, shift := range []float64{0, p.mm(1.2)} {
		p.line(thin, on(-1, shift), on(1, shift))
		p.takeLines(p.mm(0.5), 0.5, line{on(-1, shift), on(1, shift)})
	}
	p.walkingLine(s, k.Grow(covered, 5), false, !overOther)
	if overOther {
		return covered, stairLabel{s, covered, ""}
	}
	return covered, stairLabel{s, k.Union(steps...), ""}
}

func (p *plan) walkingLine(s *geometry.Stair, visible shape, full, dashed bool) {
	points := make(line, len(s.WalkingLine))
	for i, x := range s.WalkingLine {
		points[i] = x.Plan()
	}
	style := p.style("A-STAIR-LINE", "thin", "", s.ID)
	if full {
		p.line(style, points...)
	} else {
		inside, outside := points.Split(visible.Areas())
		p.lines(inside, style)
		if dashed {
			p.lines(outside, p.style("A-STAIR-LINE", "dim", "above", s.ID))
		}
	}
	if full || visible.Distance(points[0]) < 10 {
		p.circle(points[0], p.mm(0.7), style, white)
	}
	if end := points[len(points)-1]; full || dashed || visible.Distance(end) < 10 {
		u, a := plane.Unit(points[len(points)-2], end), p.mm(2.2)
		for _, side := range []float64{1, -1} {
			p.line(style, end, end.Add(-a, u).Add(a*0.35*side, plane.Left(u)))
		}
	}
}

// stairText names risers, rise and going. The rise is a storey height divided by the number of risers.
func (m *Model) stairText(s *geometry.Stair) string {
	text := general(float64(s.Risers)) + " " + m.t.word["risers"] + " " + m.numbers.metres(value(s.Rise), 1)
	if s.Going.Value != nil {
		text += "/" + m.numbers.metres(value(s.Going), 5)
	}
	if s.Type == "core:step" && !s.Determined { // of the template, nobody counted or measured them
		text = "~ " + text
	}
	return text
}

func (p *plan) stairLabel(x stairLabel) {
	if p.base {
		return
	}
	s, free := x.stair, x.free.Areas()
	text := strings.TrimSpace(x.way + " " + p.m.stairText(s))
	var flights []side
	for i := 1; i < len(s.WalkingLine); i++ {
		f := side{s.WalkingLine[i-1].Plan(), s.WalkingLine[i].Plan()}
		if f.length() < 1 {
			continue
		}
		if n := len(flights); n > 0 && plane.Unit(flights[n-1].p, flights[n-1].q).Dot(plane.Unit(f.p, f.q)) > 0.999 {
			flights[n-1].q = f.q
		} else {
			flights = append(flights, f)
		}
	}
	flights = slices.DeleteFunc(flights, func(f side) bool { return f.length() < 200 })
	slices.SortStableFunc(flights, func(a, b side) int { return compare(plane.R1(b.length()), plane.R1(a.length())) })
	var spots []spot
	for _, f := range flights {
		u := plane.Unit(f.p, f.q)
		angle := upright(angleOf(u))
		n, away := upOf(angle), p.mm(0.8+p.textHeight()/2)
		half := textWidth(text, p.mm(p.textHeight()), false) / 2
		for _, along := range []float64{0.5, 0.35, 0.65, 0.2, 0.8, 0.18, 0.15, 0.82, 0.88} {
			for _, side := range []float64{1, -1} {
				at := f.at(along).Add(away*side, n)
				inside, _ := line{at.Add(-half, u), at.Add(half, u)}.Split(free)
				length := 0.0
				for _, l := range inside {
					length += l.Length()
				}
				if length > 1.9*half {
					spots = append(spots, spot{at, text, angle})
				}
			}
		}
		beside := value(s.Width)/2 + away
		for _, try := range [][2]float64{{0.5, 0}, {0.35, 0}, {0.65, 0}, {0.5, 1}, {0.35, 1}, {0.65, 1}, {0.5, 2.2}} {
			for _, side := range []float64{1, -1} {
				d := (beside + try[1]*p.mm(p.textHeight()*1.5)) * side
				spots = append(spots, spot{f.at(try[0]).Add(d, n), text, angle})
			}
		}
	}
	p.place(spots, lettering{style: p.style("A-STAIR-TEXT", "thin", "", s.ID), mask: true, apart: true})
}

// built are the stairs as seen from the side: cast ones, and those nobody recorded a material of, have a straight
// soffit.
func (m *Model) built() []*geometry.Stair {
	result := slices.Clone(m.stairs)
	for i, s := range result {
		if stuff := material(s.Props); stuff == "" || m.pattern(stuff, "") == "concrete" {
			result[i] = cast(s)
		}
	}
	return result
}

// cast gives the flights of a stair a straight soffit. The geometry has one block per step, two risers high; the
// soffit runs through the lower front edges of the blocks and goes on under a landing until it meets its underside.
func cast(s *geometry.Stair) *geometry.Stair {
	result := *s
	result.Solids = slices.Clone(s.Solids)
	step := func(i int) bool {
		return i >= 0 && i < len(s.Solids) && s.Solids[i].Role == "step" && len(s.Solids[i].Bottom) > 2
	}
	shared := func(p p3, i int) bool {
		return step(i) && slices.ContainsFunc(s.Solids[i].Bottom, func(q p3) bool { return plane.Dist(p.Plan(), q.Plan()) < 1 })
	}
	for i, x := range s.Solids {
		if !step(i) {
			continue
		}
		low := x.Bottom[0][2]
		rise := 0.0
		if step(i + 1) {
			rise = s.Solids[i+1].Bottom[0][2] - low
		} else if step(i - 1) {
			rise = low - s.Solids[i-1].Bottom[0][2]
		}
		if rise <= 0 {
			continue
		}
		bottom := slices.Clone(x.Bottom)
		var front, back []p2
		for k, p := range bottom {
			switch {
			case shared(p, i-1) || !step(i-1) && step(i+1) && !shared(p, i+1):
				front = append(front, p.Plan())
			case shared(p, i+1) || !step(i+1):
				back = append(back, p.Plan())
				bottom[k][2] = low + rise
			default: // the outer corner of a winder
				bottom[k][2] = low + rise/2
			}
		}
		result.Solids[i].Bottom = bottom
		if i+1 >= len(s.Solids) || s.Solids[i+1].Role != "landing" || len(front) != 2 || len(back) != 2 {
			continue
		}
		under := s.Solids[i+1].Bottom[0][2]
		a, b := back[0], back[1]
		ahead := plane.Mid(a, b).Sub(plane.Mid(front[0], front[1]))
		if reach := (under - low - rise) / rise; reach > 0.01 && reach <= 2 {
			c, d := b.Add(reach, ahead), a.Add(reach, ahead)
			wedge := geometry.Solid{
				Role: "step", Bottom: []p3{a.At(low + rise), b.At(low + rise), c.At(under), d.At(under)},
				Top: []p3{a.At(under), b.At(under), c.At(under), d.At(under)},
			}
			if (ring{a, b, c, d}).DoubleArea() < 0 {
				slices.Reverse(wedge.Bottom)
				slices.Reverse(wedge.Top)
			}
			result.Solids = append(result.Solids, wedge)
		}
	}
	return &result
}
