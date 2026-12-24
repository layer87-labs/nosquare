package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// flightLine is where a flight begins or ends, with its directions along and to the left.
type flightLine struct{ at, u, v Point2 }

// stairBuilder collects the parts of a stair from bottom to top.
type stairBuilder struct {
	*work
	width, landing float64
	rise           float64
	tread          float64 // thickness of the boards of an open stair, 0 when the steps rest on each other
	closed         bool    // boards between the treads
	strings        int     // that carry the boards: one in the middle or two at the sides
	low, high      float64
	z              float64
	solids         []Solid
	carriers       []Solid
	line           []Point3
	shapes         []plane.Shape
}

func (w *work) stair(e *building.Element) *Stair {
	var ids []string
	risers := 0
	for _, f := range e.Flights {
		ids = append(ids, f.Line...)
		risers += f.Risers + max(f.Winders-1, 0)
	}
	if !w.known(ids...) {
		w.skip(e.ID, "undetermined", e.ID)
		return nil
	}
	if risers > w.options.MaxSolids {
		w.Fail(fault.New(fault.Limit, e.ID, "a stair of %d risers is not possible", risers))
		return nil
	}
	low, high := w.elevation(e.From), w.elevation(e.To)
	reaches := w.levelKnown(e.From) && w.levelKnown(e.To)
	if !reaches { // nobody knows how high it rises: it stays flat on the floor that is known, and has no body
		if !w.levelKnown(e.From) {
			low = high
		}
		high = low
	}
	raw := e.Reference == "raw"
	if raw && reaches {
		below, above := w.storeyBuildUp(e.From), w.storeyBuildUp(e.To)
		if below == nil || above == nil {
			w.skip(e.ID, "raw_height_not_convertible", e.ID)
		} else {
			low, high = low-below.number(), high-above.number()
		}
	}
	width, widthFrom := w.dims.value(e.ID, "width", 900)
	b := &stairBuilder{
		work: w, width: width, landing: w.dims.number(e.ID, "landing_depth", width), rise: (high - low) / float64(risers),
		low: low, high: high, z: low,
	}
	setting, stringers := e.Props["core.risers"], e.Props["core.stringers"]
	if !reaches {
	} else if e.Construction == "open" || setting == "open" || stringers == "one" || stringers == "two" {
		b.closed, b.strings = setting == "closed", 2
		switch stringers {
		case "none":
			b.strings = 0
		case "one":
			b.strings = 1
		}
		b.tread = w.dims.number(e.ID, "tread_thickness", 40)
	}
	going, counted := 0.0, 0
	var previous *flightLine
	for _, f := range e.Flights {
		a, c := w.xy[f.Line[0]], w.xy[f.Line[1]]
		u := plane.Unit(a, c)
		here := flightLine{a, u, plane.Left(u)}
		if previous != nil && f.Winders > 0 {
			b.winders(*previous, here, f.Winders)
		} else if previous != nil {
			b.addLanding(*previous, here)
		}
		if treads := f.Risers - 1; treads > 0 {
			going, counted = going+plane.Dist(a, c)/float64(treads), counted+1
		}
		b.flight(here, c, f.Risers)
		previous = &flightLine{c, here.u, here.v}
	}
	if math.Abs(b.z-high) > 1 {
		w.Fail(fault.New(fault.Geometry, e.ID, "stair does not reach the storey above"))
		return nil
	}
	result := &Stair{
		ID: e.ID, Named: e.Named, Type: e.Type, From: e.From, To: e.To, Risers: risers, WalkingLine: b.line,
		Solids: append(b.solids, b.carriers...), Props: e.Props, State: e.State.Or(), Provenance: w.weakest(ids...),
		Determined: w.determined(ids...), Width: Quantity{Value: pointer(r1(width)), Provenance: widthFrom, Determined: true},
	}
	if raw {
		result.Reference = "raw"
	}
	if q := w.dims.get(e.ID, "width"); q != nil {
		result.Width.Sigma = q.Sigma
	}
	height := orUnknown(w.storeyHeight(e.From))
	result.Rise = rounded(b.rise, height.uncertainty()/float64(risers), height.Provenance, height.Determined, 1)
	if !reaches {
		result.Solids, result.Rise = nil, unknown()
	}
	if counted > 0 {
		result.Going = quantity(going/float64(counted), w.plan.Sigma(ids[0])/float64(risers), result.Provenance)
	} else {
		result.Going = unknown()
	}
	var grown []plane.Shape
	for _, s := range b.shapes {
		grown = append(grown, w.Offset(s, 1))
	}
	for _, p := range w.Parts(w.Offset(w.Union(grown...), -1)) {
		result.Footprint = p.Outline()
		break
	}
	if len(result.Footprint) < 3 {
		w.skip(e.ID, "undetermined", e.ID)
		return nil
	}
	return result
}

// flight adds straight treads from the current height up to the edge at the end.
func (b *stairBuilder) flight(f flightLine, end Point2, risers int) {
	half := [2]float64{-b.width / 2, b.width / 2}
	length, treads := plane.Dist(f.at, end), risers-1
	b.line = append(b.line, f.at.At(b.z).Round())
	for k := range treads {
		going, top := length/float64(treads), b.z+float64(k+1)*b.rise
		step := plane.Rectangle(f.at, f.u, f.v, [2]float64{float64(k) * going, float64(k+1) * going}, half)
		b.step(step, top)
		b.riser(step[0], step[3], end, top)
		if b.Err() != nil {
			return
		}
	}
	if treads > 0 {
		b.shapes = append(b.shapes, plane.Polygon(plane.Rectangle(f.at, f.u, f.v, [2]float64{0, length}, half)))
		left, right := []Point2{f.at.Add(half[1], f.v), end.Add(half[1], f.v)}, []Point2{f.at.Add(half[0], f.v), end.Add(half[0], f.v)}
		b.riser(right[1], left[1], f.at, b.z+float64(risers)*b.rise)
		b.carry(right, left, b.z+b.rise, b.z+float64(risers)*b.rise)
	}
	b.z += float64(risers) * b.rise
	b.line = append(b.line, end.At(b.z).Round())
}

func (b *stairBuilder) step(ring plane.Ring, top float64) {
	thickness := b.tread
	if thickness == 0 {
		thickness = 2 * b.rise
	}
	b.solids = append(b.solids, b.flatPrism("step", ring, max(b.low, top-thickness), top))
}

// riser closes the gap below a tread along its front edge.
func (b *stairBuilder) riser(p, q, inside Point2, top float64) {
	const thickness = 20.0
	if !b.closed || plane.Dist(p, q) < 5 {
		return
	}
	n := plane.Left(plane.Unit(p, q))
	if inside.Sub(p).Dot(n) < 0 {
		p, q, n = q, p, Point2{-n[0], -n[1]}
	}
	ring := plane.Ring{p, q, q.Add(thickness, n), p.Add(thickness, n)}
	b.solids = append(b.solids, b.flatPrism("riser", ring, top-b.rise, top-b.tread))
}

// carry adds what boards rest on. The line over their front edges rises from..to.
func (b *stairBuilder) carry(one, other []Point2, from, to float64) {
	switch b.strings {
	case 2:
		middle := plane.Mid(along(one, 0.5), along(other, 0.5))
		b.stringBoard(one, middle, from, to, 45, 50, 230)
		b.stringBoard(other, middle, from, to, 45, 50, 230)
	case 1:
		const width = 160.0
		start, end := plane.Mid(one[0], other[0]), plane.Mid(one[len(one)-1], other[len(other)-1])
		aside := plane.Left(plane.Unit(start, end))
		side := []Point2{start.Add(-width/2, aside), end.Add(-width/2, aside)}
		under := b.rise + b.tread // the boards lie on brackets
		b.stringBoard(side, start, from, to, width, -under, under+180)
		steps := math.Round((to - from) / b.rise)
		for k := range int(steps) {
			length := plane.Dist(start, end) / steps
			ring := plane.Rectangle(start, plane.Unit(start, end), aside,
				[2]float64{(float64(k) + 0.2) * length, (float64(k) + 0.8) * length}, [2]float64{-width / 2, width / 2})
			top := from + float64(k)*b.rise - b.tread
			b.carriers = append(b.carriers, b.flatPrism("string", ring, max(b.low, top-b.rise), top))
		}
	}
}

// stringBoard adds a board on edge along one side of the treads; the line over the front edges rises from..to.
func (b *stairBuilder) stringBoard(side []Point2, inside Point2, from, to, thickness, above, below float64) {
	total := 0.0
	for i := range side[1:] {
		total += plane.Dist(side[i], side[i+1])
	}
	way := 0.0
	for i, q := range side[1:] {
		p := side[i]
		part := plane.Dist(p, q)
		if part < 5 {
			continue
		}
		start, end := from+(to-from)*way/total, from+(to-from)*(way+part)/total
		way += part
		n := plane.Left(plane.Unit(p, q))
		if inside.Sub(p).Dot(n) < 0 {
			n = Point2{-n[0], -n[1]}
		}
		ring := []Point3{p.At(start), q.At(end), q.Add(thickness, n).At(end), p.Add(thickness, n).At(start)}
		if plane.PlanRing(ring).DoubleArea() < 0 {
			slices.Reverse(ring)
		}
		bottom, top := slices.Clone(ring), ring
		for k := range ring {
			bottom[k][2] = max(ring[k][2]-below, b.low)
			top[k][2] = max(min(ring[k][2]+above, b.high), bottom[k][2])
		}
		b.carriers = append(b.carriers, b.prism("string", bottom, top))
	}
}

func (b *stairBuilder) addLanding(previous, following flightLine) {
	half := b.width / 2
	edge := []Point2{following.at.Add(-half, following.v), following.at.Add(half, following.v)}
	var ring plane.Ring
	if previous.u.Dot(following.u) > 0.99 { // straight on: the landing fills the gap
		ring = plane.Hull(append(edge, previous.at.Add(-half, previous.v), previous.at.Add(half, previous.v))...).Outline()
	} else {
		corners := plane.Rectangle(previous.at, previous.u, previous.v, [2]float64{0, b.landing}, [2]float64{-half, half})
		corners = append(corners, edge[0], edge[1], edge[0].Add(b.landing, previous.u), edge[1].Add(b.landing, previous.u))
		ring = plane.Hull(corners...).Outline()
	}
	if len(ring) < 3 { // the flights follow each other without a gap
		return
	}
	thickness := b.tread
	if thickness == 0 {
		thickness = b.rise
	}
	b.solids = append(b.solids, b.flatPrism("landing", ring, b.z-thickness, b.z))
	b.shapes = append(b.shapes, plane.Polygon(ring))
}

// winders adds the treads between two flights that turn: the inner and the outer string are each divided into equal
// parts. The first tread takes the place of the landing.
func (b *stairBuilder) winders(previous, following flightLine, count int) {
	inner, outer := b.sides(previous, following)
	for k := range count {
		from, to := float64(k)/float64(count), float64(k+1)/float64(count)
		in, out := part(inner, from, to), part(outer, from, to)
		ring := slices.Clone(in)
		for _, p := range slices.Backward(out) {
			ring = append(ring, p)
		}
		shape := b.Valid(ring)
		pieces := b.Parts(shape)
		if len(pieces) == 0 {
			continue
		}
		tread := pieces[0].Outline()
		middle := plane.Mid(along(in, 0.5), along(out, 0.5))
		b.step(tread, b.z)
		b.shapes = append(b.shapes, plane.Polygon(tread))
		b.riser(in[0], out[0], middle, b.z)
		b.carry(in, out, b.z, b.z+b.rise)
		b.line = append(b.line, middle.At(b.z).Round())
		b.z += b.rise
	}
	b.z -= b.rise
}

// sides returns the lines of the inner and the outer string between two flights.
func (b *stairBuilder) sides(previous, following flightLine) (inner, outer []Point2) {
	turn := previous.u.Cross(following.u)
	towards := turn
	if math.Abs(turn) <= 0.1 {
		towards = following.at.Sub(previous.at).Dot(previous.v)
	}
	inside := -1.0
	if towards > 0 {
		inside = 1
	}
	line := func(side float64) []Point2 {
		p, q := previous.at.Add(side*b.width/2, previous.v), following.at.Add(side*b.width/2, following.v)
		if math.Abs(turn) > 0.1 { // the strings meet in a corner
			return []Point2{p, p.Add(q.Sub(p).Cross(following.u)/turn, previous.u), q}
		}
		if side == inside {
			return []Point2{p, q}
		}
		// half turn: around the landing
		reach := max(q.Sub(p).Dot(previous.u), 0) + b.landing
		far := p.Add(reach, previous.u)
		return []Point2{p, far, q.Add(-q.Sub(far).Dot(previous.u), previous.u), q}
	}
	return line(inside), line(-inside)
}

func pathLength(line []Point2) float64 {
	sum := 0.0
	for i := range line[1:] {
		sum += plane.Dist(line[i], line[i+1])
	}
	return sum
}

// along is the point at a share of the length of a line.
func along(line []Point2, share float64) Point2 {
	rest := share * pathLength(line)
	for i, q := range line[1:] {
		length := plane.Dist(line[i], q)
		if rest <= length && length > 0 {
			return line[i].Add(rest/length, q.Sub(line[i]))
		}
		rest -= length
	}
	return line[len(line)-1]
}

// part is the piece of a line between two shares of its length.
func part(line []Point2, from, to float64) []Point2 {
	total := pathLength(line)
	result := []Point2{along(line, from)}
	way := 0.0
	for i, q := range line[1 : len(line)-1] {
		way += plane.Dist(line[i], q)
		if from*total+1e-6 < way && way < to*total-1e-6 {
			result = append(result, q)
		}
	}
	return append(result, along(line, to))
}
