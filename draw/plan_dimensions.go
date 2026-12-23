package draw

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	rowDistance = 7.0  // of dimension rows, paper mm
	thinnest    = 60.0 // mm; the end of a facade closer to a room is no wall
)

// facade is what the rows outside one side of the building show.
type facade struct {
	side  side
	u     p2
	step  float64
	rows  []facadeRow
	lines []side // where the rows stand
}

// facadeRow has places along the side; heights are those of the openings, one per interval, empty for walls.
type facadeRow struct {
	kind    string
	places  []float64
	heights []string
}

type namedAxis struct {
	at   float64
	axis *geometry.Axis
}

// innerDimensions are the lengths of the sides of each room, inside, unless a row outside says the same; doors of inner
// walls once each.
func (p *plan) innerDimensions() {
	if p.Scale > 100 {
		return
	}
	var rooms []measuredRoom
	for _, r := range p.m.roomsOn(p.id) {
		if p.m.knows(r) != unmeasured && r.Floor.Kind != "none" {
			s := p.m.kit.Inner(r.Polygon)
			rooms = append(rooms, measuredRoom{r, s, p.m.tapedSides(r, sides(s))})
		}
	}
	jambs := map[side][]float64{}
	if p.Scale <= 50 {
		jambs = p.doorPlaces(rooms)
	}
	for _, r := range rooms {
		p.m.kit.At(r.room.ID)
		full := chooseSides(r.sides, p.mm(9), jambs)
		for _, s := range r.sides {
			var rows [][]float64
			if places := jambs[s]; places != nil {
				rows = append(rows, places)
			}
			if slices.Contains(full, s) && !p.saidOutside(r.area, s) {
				rows = append(rows, []float64{0, s.length()})
			}
			if len(rows) > 0 {
				p.roomChain(r, s, rows)
			}
		}
	}
}

type measuredRoom struct {
	room  *geometry.Room
	area  shape
	sides []side
}

// chooseSides picks the sides worth a dimension; those in first are preferred to an equal one. Two sides of a
// rectangle describe it; a crooked room needs every side that differs from the opposite one.
func chooseSides(all []side, least float64, first map[side][]float64) []side {
	long := slices.DeleteFunc(slices.Clone(all), func(s side) bool { return s.length() < least })
	slices.SortStableFunc(long, func(a, b side) int {
		if x, y := first[a] != nil, first[b] != nil; x != y {
			if x {
				return -1
			}
			return 1
		}
		return compare(even(b.length()), even(a.length()))
	})
	var chosen []side
	for _, s := range long {
		u := plane.Unit(s.p, s.q)
		if !slices.ContainsFunc(chosen, func(o side) bool {
			return math.Abs(u.Dot(plane.Unit(o.p, o.q))) > 0.98 && math.Abs(o.length()-s.length()) < 10
		}) {
			chosen = append(chosen, s)
		}
	}
	return chosen
}

type doorAt struct {
	id     string
	places [2]float64
}

// doorPlaces finds the doors along the sides of the rooms, each on that side of its wall that shows more of them.
func (p *plan) doorPlaces(rooms []measuredRoom) map[side][]float64 {
	type found struct {
		room  measuredRoom
		side  side
		doors []doorAt
	}
	var all []*found
	for _, o := range p.m.openingsOn(p.id) {
		if outer(o) || !o.Determined || shortType(o.Type) == "window" {
			continue
		}
		for i, quad := range [2][4]p2{flatQuad(o.QuadInside), flatQuad(o.QuadOutside)} {
			at := slices.IndexFunc(rooms, func(r measuredRoom) bool { return r.room.ID == *o.Rooms[i] })
			if at < 0 {
				continue
			}
			for _, s := range rooms[at].sides {
				if s.length() < p.mm(9) || plane.SegmentDistance(quad[0], s.p, s.q) >= 15 ||
					plane.SegmentDistance(quad[1], s.p, s.q) >= 15 {
					continue
				}
				u := plane.Unit(s.p, s.q)
				a, b := quad[0].Sub(s.p).Dot(u), quad[1].Sub(s.p).Dot(u)
				f := slices.IndexFunc(all, func(f *found) bool { return f.side == s && f.room.room == rooms[at].room })
				if f < 0 {
					f = len(all)
					all = append(all, &found{room: rooms[at], side: s})
				}
				all[f].doors = append(all[f].doors, doorAt{o.ID, [2]float64{min(a, b), max(a, b)}})
				break
			}
		}
	}
	slices.SortStableFunc(all, func(a, b *found) int {
		return cmp.Or(cmp.Compare(len(b.doors), len(a.doors)), compare(value(b.room.room.Area), value(a.room.room.Area)),
			cmp.Compare(a.room.room.ID, b.room.room.ID), a.side.p.Compare(b.side.p), a.side.q.Compare(b.side.q))
	})
	done, result := map[string]bool{}, map[side][]float64{}
	for _, f := range all {
		if !slices.ContainsFunc(f.doors, func(d doorAt) bool { return !done[d.id] }) {
			continue
		}
		places := []float64{0, f.side.length()}
		var starts []float64
		for _, d := range f.doors {
			done[d.id] = true
			places = append(places, d.places[:]...)
			starts = append(starts, d.places[0])
		}
		result[f.side] = distinct(places, 2)
		p.doors[f.side] = starts
	}
	return result
}

// distinct sorts values and leaves out those closer than a gap to the one before.
func distinct(values []float64, gap float64) []float64 {
	values = slices.Clone(values)
	slices.Sort(values)
	var result []float64
	for _, v := range values {
		if len(result) == 0 || v-result[len(result)-1] > gap {
			result = append(result, v)
		}
	}
	return result
}

// saidOutside reports whether a row of dimensions outside shows this side of a room that lies at the facade.
func (p *plan) saidOutside(room shape, s side) bool {
	v := plane.Unit(s.p, s.q)
	for _, f := range p.outside {
		if math.Abs(f.u.Dot(v)) < 0.98 || gapTo(room, f.side) > 900 {
			continue
		}
		a, b := s.p.Sub(f.side.p).Dot(f.u), s.q.Sub(f.side.p).Dot(f.u)
		low, high := min(a, b), max(a, b)
		for _, r := range f.rows {
			for i := 1; i < len(r.places); i++ {
				if math.Abs(r.places[i-1]-low) < f.step && math.Abs(r.places[i]-high) < f.step {
					return true
				}
			}
		}
	}
	return false
}

// gapTo is the distance of a shape from a line.
func gapTo(s shape, l side) float64 {
	best := math.Inf(1)
	for _, a := range s.Areas() {
		if a.Contains(l.p) {
			return 0
		}
		for _, r := range a {
			for i, q := range r {
				best = min(best, segmentGap(l.p, l.q, q, r[(i+1)%len(r)]))
			}
		}
	}
	return best
}

// roomChain puts rows of dimensions along a side where there is space for them.
func (p *plan) roomChain(r measuredRoom, s side, rows [][]float64) {
	u := plane.Unit(s.p, s.q)
	n := plane.Left(u) // into the room
	gap := p.mm(p.textHeight() + 2.5)
	by := step(ofRoom(r.room))
	if r.room.Measured != nil { // only the sides that were measured get here
		by = step(quality{provenance: observation.Survey})
	}
	room := p.m.kit.Grow(r.area, 5).Areas()
	depth := 0.0
	for _, a := range r.area.Areas()[:1] {
		for _, q := range a[0] {
			depth = max(depth, q.Sub(s.p).Dot(n))
		}
	}
	least, best := math.Inf(1), 0.0
	var places []float64 // of the texts in their intervals, per row
	for i := 1; i < 40; i++ {
		d := p.mm(3) + float64(i-1)*p.mm(1)
		if d > depth*0.85 {
			break
		}
		here := strip(s.p.Add(d, n), s.q.Add(d, n), p.mm(0.4))
		inside := 0.0
		for _, a := range room {
			inside += a.Shared(here)
		}
		cost := (1-inside/area{here}.Size())*6 + 0.04*float64(i)
		var chosen []float64
		for k, ts := range rows {
			if cost >= least {
				break
			}
			from, to := s.p.Add(d+float64(k)*gap, n), s.q.Add(d+float64(k)*gap, n)
			cost += p.cost(strip(from, to, p.mm(0.4)))
			used, f := p.textSpace(ts, from, u, by)
			cost += 1.5 * used
			chosen = append(chosen, f)
		}
		if cost < least-1e-9 {
			least, best, places = cost, d, chosen
		}
	}
	if math.IsInf(least, 1) {
		return
	}
	for k, ts := range rows {
		x := rowAlong(s.p, u, ts, s.p.Add(best+float64(k)*gap, n), by)
		x.layer, x.inside, x.id, x.at, x.openings = "A-DIMS-INSIDE", true, r.room.ID, places[k], map[int]bool{}
		for j, t := range ts[:len(ts)-1] {
			x.openings[j] = len(ts) > 2 && slices.Contains(p.doors[s], t)
		}
		p.chain(x)
	}
}

func ofRoom(r *geometry.Room) quality { return quality{provenance: r.Provenance} }

// textSpace finds where in their intervals the texts of a row stand best, and how much that place is used.
func (p *plan) textSpace(ts []float64, origin, u p2, by float64) (used, place float64) {
	options := []float64{0.5}
	if len(ts) == 2 {
		options = []float64{0.5, 0.35, 0.65, 0.2, 0.8}
	}
	least := math.Inf(1)
	length := ts[len(ts)-1]
	for _, f := range options {
		sum := math.Abs(f-0.5) * 0.1
		for i := 1; i < len(ts); i++ {
			half := textWidth(p.Numbers.metres(ts[i]-ts[i-1], by), p.mm(p.textHeight()), false)/2 + p.mm(0.4)
			centre := ts[i-1] + (ts[i]-ts[i-1])*f
			from, to := max(0, centre-half), min(centre+half, length)
			if to > from {
				sum += p.cost(strip(origin.Add(from, u), origin.Add(to, u), p.mm(p.textHeight()+0.7)))
			}
		}
		if sum < least-1e-9 {
			least, place = sum, f
		}
	}
	return least, place
}

// outerDimensions stand in front of each facade, from the building outwards: openings and piers, wall axes or room and
// wall depths, overall. A building with wings gets a set for every part of the facade and its overall size.
func (p *plan) outerDimensions() {
	outlines := p.m.outlines(p.storey)
	if len(outlines) == 0 {
		return
	}
	var content []line
	for _, x := range p.Items {
		if path, ok := x.(Path); ok {
			l := line(path.Points)
			if path.Closed && len(l) > 0 {
				l = append(slices.Clone(l), l[0])
			}
			content = append(content, l)
		}
	}
	done := map[int]bool{}
	var sets []*facadeSet
	for i, o := range outlines {
		others := p.m.kit.Union(slices.Delete(slices.Clone(outlines), i, i+1)...)
		sets = append(sets, p.facadeSets(o, others, content, done)...)
	}
	slices.SortStableFunc(sets, func(a, b *facadeSet) int { return compare(a.order, b.order) })
	for _, set := range sets {
		p.drawFacade(set)
	}
	// parts that touch have one overall size
	for _, block := range p.m.kit.Grow(p.m.kit.Union(outlines...), joint).Areas() {
		var all []side
		for _, o := range outlines {
			if s := sides(o); block.Contains(s[0].p) {
				all = append(all, s...)
			}
		}
		p.overall(all)
	}
}

// joint is the widest gap between two parts of a building that stand against each other, mm.
const joint = 100.0

// facadeSets are the rows for one part of the building; others are the parts beside it.
func (p *plan) facadeSets(outline, others shape, content []line, done map[int]bool) []*facadeSet {
	all, first := sides(outline), len(p.outside)
	var sets []*facadeSet
	for i, s := range all {
		if s.length() < p.mm(12) {
			continue
		}
		u := plane.Unit(s.p, s.q)
		rows, by := p.facadeRows(s, done)
		front := plane.Polygon(strip(s.p, s.q, joint)) // half of it lies outside
		against := p.m.kit.Intersection(others, front).Area() > front.Area()/4
		if against && (len(rows) == 0 || rows[0].kind != "openings") {
			continue
		}
		rows = slices.DeleteFunc(rows, func(r facadeRow) bool { return saidOpposite(p.outside[first:], u, r, by) })
		set := &facadeSet{facade: &facade{side: s, u: u, step: by, rows: rows}, axes: p.axisList}
		set.nearest, set.farthest = p.before(s, content, outline, others)
		// between two wings there is no way out; beside one wing the longer facade has the shorter way past the other
		before, after := all[(i+len(all)-1)%len(all)], all[(i+1)%len(all)]
		switch {
		case set.farthest < outside:
		case before.q.Sub(before.p).Cross(s.q.Sub(s.p)) < 0 || s.q.Sub(s.p).Cross(after.q.Sub(after.p)) < 0:
			set.order = s.length()
		default:
			set.order = outside
		}
		p.outside, sets = append(p.outside, set.facade), append(sets, set)
	}
	return sets
}

// outside is farther in front of a facade than anything drawn, mm.
const outside = 1e6

// facadeSet are the rows of a facade that wait for a place.
type facadeSet struct {
	*facade
	axes              []namedAxis
	nearest, farthest float64
	order             float64
}

// before says how far in front of a facade its dimensions begin, beyond steps and terraces, and where the building goes
// on. Where one of the others leaves no space for them, they stand beyond it.
func (p *plan) before(s side, content []line, building, others shape) (nearest, farthest float64) {
	k, u := p.m.kit, plane.Unit(s.p, s.q)
	n, margin := p2{u[1], -u[0]}, min(300, s.length()/4)
	a, b := s.p.Add(margin, u), s.q.Add(-margin, u)
	strip := func(from, to float64) ring { return ring{a.Add(from, n), b.Add(from, n), b.Add(to, n), a.Add(to, n)} }
	distance := func(to shape, from float64) float64 {
		result := outside
		for _, x := range k.Intersection(to, plane.Polygon(strip(from, outside))).Areas() {
			for _, q := range x[0] {
				result = min(result, q.Sub(s.p).Dot(n))
			}
		}
		return result
	}
	if farthest = distance(building, 100); farthest < outside {
		return p.mm(8), farthest
	}
	if gap := distance(others, 0); gap > p.mm(40) {
		farthest = gap
	}
	window := []area{{strip(-100, outside)}}
	for _, l := range content {
		inside, _ := l.Split(window)
		for _, part := range inside {
			for _, q := range part {
				if d := q.Sub(s.p).Dot(n); d < farthest-1 {
					nearest = max(nearest, d)
				}
			}
		}
	}
	return nearest + p.mm(8), farthest
}

// drawFacade draws the rows of a facade where they get in the way of nothing, as close to it as possible.
func (p *plan) drawFacade(set *facadeSet) {
	s, u, by, rows, nearest := set.side, set.u, set.step, set.rows, set.nearest
	if len(rows) == 0 {
		return
	}
	n := p2{u[1], -u[0]}
	depths := make([]float64, len(rows)) // of the rows behind the first one
	depth := 0.0
	for i, r := range rows {
		depths[i] = depth
		tight := 0.0
		for i := 1; i < len(r.places); i++ {
			if r.places[i]-r.places[i-1] < p.mm(p.textHeight()*2) {
				tight = 1
			}
		}
		if r.heights != nil && p.Scale <= 100 {
			tight = 2.5
		}
		depth += p.mm(rowDistance + tight)
	}
	least, d := math.Inf(1), nearest
	places, chosen := make([]float64, len(rows)), make([]float64, len(rows)) // of the texts in their intervals
	for away := 0.0; away <= 200 && 0.015*away < least; away += 1.5 {
		first := nearest + p.mm(away)
		cost := 0.015 * away
		if last := first + depths[len(rows)-1] + p.mm(4); last > set.farthest {
			cost += 10 * (last - set.farthest) / p.mm(1)
		}
		for i := range rows {
			if cost >= least {
				break
			}
			from := s.p.Add(first+depths[i], n)
			to := from.Add(s.length(), u)
			used, f := p.textSpace(rows[i].places, from, u, by)
			if cost += used + p.cost(strip(from, to, p.mm(0.6))); p.besideRow(side{from, to}) {
				cost++
			}
			cost += 1.5 * float64(p.crossedRows(side{from, to}))
			chosen[i] = f
		}
		if cost < least-1e-9 {
			least, d = cost, first
			copy(places, chosen)
		}
	}
	lines := make([]side, len(rows))
	for i := range rows {
		from := s.p.Add(d+depths[i], n)
		lines[i] = side{from, from.Add(s.length(), u)}
	}
	set.lines = lines
	named := false
	for i, r := range rows {
		x := rowAlong(s.p, u, r.places, s.p.Add(d+depths[i], n), by)
		x.at, x.openings = places[i], map[int]bool{}
		for i, h := range r.heights {
			x.openings[i] = h != ""
		}
		if p.Scale <= 100 {
			x.below = r.heights
		}
		p.chain(x)
		named = named || r.kind == "axes"
	}
	if named {
		for _, a := range set.axes {
			p.drawAxis(s.p.Add(a.at, u), n, d+depth+p.mm(1), a.axis)
		}
	}
}

// besideRow reports whether a row would stand too close to a parallel one of another facade.
func (p *plan) besideRow(s side) bool {
	u := plane.Unit(s.p, s.q)
	for _, f := range p.outside {
		if math.Abs(f.u.Dot(u)) < 0.98 {
			continue
		}
		for _, l := range f.lines {
			a, b := l.p.Sub(s.p).Dot(u), l.q.Sub(s.p).Dot(u)
			if max(a, b) > 0 && min(a, b) < s.length() && math.Abs(l.p.Sub(s.p).Cross(u)) < p.mm(rowDistance-1) {
				return true
			}
		}
	}
	return false
}

// crossedRows counts the rows of other facades at an angle that a row would cross or touch with its texts.
func (p *plan) crossedRows(s side) int {
	n, u := 0, plane.Unit(s.p, s.q)
	for _, f := range p.outside {
		if math.Abs(f.u.Dot(u)) > 0.98 {
			continue
		}
		for _, l := range f.lines {
			if segmentGap(s.p, s.q, l.p, l.q) < p.mm(6) {
				n++
			}
		}
	}
	return n
}

// overall adds the size of a building with wings where no facade shows it.
func (p *plan) overall(all []side) {
	longest := all[0]
	for _, s := range all {
		if s.length() > longest.length() {
			longest = s
		}
	}
	u := plane.Unit(longest.p, longest.q)
	for _, v := range []p2{u, plane.Left(u)} {
		low, high, front := math.Inf(1), math.Inf(-1), math.Inf(-1)
		n := p2{v[1], -v[0]}
		for _, s := range all {
			low, high, front = min(low, s.p.Dot(v)), max(high, s.p.Dot(v)), max(front, s.p.Dot(n))
		}
		// a side out of square is a little longer or shorter than the building
		if slices.ContainsFunc(p.outside, func(f *facade) bool {
			return math.Abs(f.u.Dot(v)) > 0.98 && f.side.length() > 0.97*(high-low)
		}) {
			continue
		}
		s := side{p2{}.Add(low, v).Add(front, n), p2{}.Add(high, v).Add(front, n)}
		nearest := p.mm(8)
		for _, b := range p.texts {
			for _, q := range b {
				if along := q.Dot(v); low < along && along < high {
					nearest = max(nearest, q.Dot(n)-front+p.mm(4))
				}
			}
		}
		whole := &facade{side: s, u: v, step: 10, rows: []facadeRow{{kind: "overall", places: []float64{0, high - low}}}}
		p.outside = append(p.outside, whole)
		p.drawFacade(&facadeSet{facade: whole, nearest: nearest, farthest: outside})
	}
}

// saidOpposite reports whether the row of another side of the same part of the building shows the same dimensions.
func saidOpposite(part []*facade, u p2, r facadeRow, by float64) bool {
	if r.kind == "openings" {
		return false
	}
	n := len(r.places)
	for _, f := range part {
		same := u.Dot(f.u)
		if math.Abs(same) <= 0.99 {
			continue
		}
		for _, o := range f.rows {
			if o.kind != r.kind || len(o.places) != n {
				continue
			}
			equal := true
			for i := 1; i < n; i++ {
				j := i
				if same < 0 {
					j = n - i
				}
				equal = equal && math.Abs(r.places[i]-r.places[i-1]-(o.places[j]-o.places[j-1])) <= by
			}
			if equal {
				return true
			}
		}
	}
	return false
}

func (p *plan) drawAxis(foot, n p2, d float64, axis *geometry.Axis) {
	r, height := p.mm(4), 3.5
	if p.Scale > 100 {
		r, height = p.mm(3), 2.5
	}
	start := axis.Line[0]
	if axis.Line[1].Sub(foot).Dot(n) < start.Sub(foot).Dot(n) {
		start = axis.Line[1]
	}
	end := foot.Add(d, n)
	p.line(p.style("A-GRID", "dim", "axis", axis.ID), start, end)
	p.takeLines(p.mm(0.3), 0.3, line{start, end})
	centre, style := foot.Add(d+r, n), p.style("A-GRID", "thin", "", axis.ID)
	p.circle(centre, r, style, white)
	name := p.letter(centre, axis.Name, height, style)
	name.Bold = true
	p.text(name)
}

// facadeRows are the rows for one side of the building, and their rounding.
func (p *plan) facadeRows(s side, axesDone map[int]bool) ([]facadeRow, float64) {
	u, length := plane.Unit(s.p, s.q), s.length()
	along := func(a p2) float64 { return a.Sub(s.p).Dot(u) }
	type gap struct{ from, to, height float64 }
	var openings []gap
	var inner []float64
	var parts []quality
	for _, w := range p.m.wallsOn(p.id) {
		outside := w.Faces[1].Line
		a, b := outside[0], outside[len(outside)-1]
		if !w.External || math.Abs(u.Dot(plane.Unit(a, b))) < 0.98 || plane.SegmentDistance(plane.Mid(a, b), s.p, s.q) > 80 {
			continue
		}
		if a.Sub(w.Faces[0].Line[0]).Dot(p2{u[1], -u[0]}) < 0 { // of the part beside this one
			continue
		}
		for _, x := range w.Faces[0].Line {
			inner = append(inner, along(x))
		}
		parts = append(parts, quality{provenance: w.Provenance})
		for _, o := range p.m.openings {
			if !slices.Contains(w.Openings, o.ID) || !outer(o) {
				continue
			}
			t0, t1 := along(o.QuadOutside[0].Plan()), along(o.QuadOutside[1].Plan())
			openings = append(openings, gap{min(t0, t1), max(t0, t1), value(o.Height)})
			parts = append(parts, quality{provenance: o.Provenance})
		}
	}
	by := 10.0
	if len(parts) > 0 {
		by = step(parts...)
	}
	var rows []facadeRow
	slices.SortFunc(openings, func(a, b gap) int {
		return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.to, b.to), cmp.Compare(a.height, b.height))
	})
	if len(openings) > 0 {
		r := facadeRow{kind: "openings", places: []float64{0}, heights: []string{}}
		add := func(t float64, height string) {
			r.places, r.heights = append(r.places, t), append(r.heights, height)
		}
		for _, o := range openings {
			if o.from-r.places[len(r.places)-1] > 1 {
				add(o.from, "")
			}
			add(o.to, p.Numbers.metres(o.height, by))
		}
		if length-r.places[len(r.places)-1] > 1 {
			add(length, "")
		}
		rows = append(rows, r)
	}
	p.axisList = nil
	key := int(remainder(even(angleOf(u)/10), 18))
	if !axesDone[key] {
		p.axisList = p.crossingAxes(s, u)
	}
	if len(p.axisList) > 1 {
		axesDone[key] = true
		places := []float64{0, length}
		for _, a := range p.axisList {
			places = append(places, a.at)
		}
		rows = append(rows, facadeRow{kind: "axes", places: distinct(places, 2)})
	} else {
		places := []float64{0, length}
		for _, t := range inner {
			if thinnest < t && t < length-thinnest {
				places = append(places, t)
			}
		}
		places = distinct(places, 2)
		same := len(rows) > 0 && len(rows[0].places) == len(places)
		for i := 0; same && i < len(places); i++ {
			same = math.Abs(rows[0].places[i]-places[i]) < 1
		}
		if len(places) > 2 && !same {
			rows = append(rows, facadeRow{kind: "walls", places: places})
		}
	}
	if len(rows) == 0 || len(rows[len(rows)-1].places) > 2 {
		rows = append(rows, facadeRow{kind: "overall", places: []float64{0, length}})
	}
	return rows, by
}

func (p *plan) crossingAxes(s side, u p2) []namedAxis {
	var result []namedAxis
	for i := range p.m.g.Grid {
		axis := &p.m.g.Grid[i]
		v := plane.Unit(axis.Line[0], axis.Line[1])
		cross := u.Cross(v)
		if math.Abs(cross) < 0.9 {
			continue
		}
		if t := axis.Line[0].Sub(s.p).Cross(v) / cross; -2000 < t && t < s.length()+2000 {
			result = append(result, namedAxis{t, axis})
		}
	}
	slices.SortStableFunc(result, func(a, b namedAxis) int { return compare(a.at, b.at) })
	return result
}

func (p *plan) sectionMarks() {
	if len(p.markers) == 0 {
		return
	}
	low, high := p.bounds()
	edge := p.mm(0.1)
	frame := area{rectangle(low[0]-edge, low[1]-edge, high[0]+edge, high[1]+edge)}
	far := 10 * (high[0] - low[0] + high[1] - low[1])
	for _, k := range p.markers {
		u := plane.Unit(k.P, k.Q)
		inside, _ := line{k.P.Add(-far, u), k.Q.Add(far, u)}.Split([]area{frame})
		if len(inside) == 0 {
			continue
		}
		p.sectionMark(k, inside[0][0], u)
		last := inside[len(inside)-1]
		p.sectionMark(k, last[len(last)-1], p2{-u[0], -u[1]})
	}
}

// sectionMark is the heavy stroke at one end of a section line, with an arrow and the letter; u points to the
// building.
func (p *plan) sectionMark(k Marker, end, u p2) {
	id := "section-" + k.Letter
	for range 4 { // clear of the dimensions of a building that is out of square
		if p.cost(strip(end.Add(-p.mm(6), u), end, p.mm(4))) < 0.2 {
			break
		}
		end = end.Add(-p.mm(1.5), u)
	}
	start := end.Add(-p.mm(6), u)
	p.line(ink("A-SECTION-MARK", "cut").of(id), start, end)
	tip, back := start.Add(p.mm(5), k.Look), start.Add(p.mm(2), k.Look)
	p.line(ink("A-SECTION-MARK", "visible"), start, tip)
	p.ring(ink("A-SECTION-MARK", "thin"), black, tip, back.Add(p.mm(1.3), u), back.Add(-p.mm(1.3), u))
	letter := p.letter(start.Add(p.mm(2.7), u).Add(-p.mm(3), k.Look), k.Letter, 5, ink("A-SECTION-MARK", "thin"))
	letter.Bold = true
	p.text(letter)
}
