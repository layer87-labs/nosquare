package plane

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"

	"github.com/peterstace/simplefeatures/geom"

	"github.com/layer87-labs/nosquare/fault"
)

// farthest is the largest coordinate the polygon operations accept, 10 km from the datum. Beyond it a tenth of a
// millimetre and an area are no longer exact.
const farthest = 1e7

// Kit runs polygon operations and remembers the first failure, so that a chain of operations needs one check at its
// end. After a failure, or when the context ends, every operation returns nothing. A Kit is not safe for concurrent
// use.
type Kit struct {
	ctx   context.Context
	place string
	err   error
	input bool // whether err says that the input is wrong

	// Extra says that the whole stands without what is being computed: something too far away is no wrong input then.
	Extra bool

	// Defects are the first panics that Try has caught, MostDefects of them at most. Nobody sees them otherwise.
	Defects []*fault.Panic

	// Probe is called before every operation. Tests let them fail with it, one after the other.
	Probe func()
}

// MostDefects is how many panics are kept for a log, with a stack each.
const MostDefects = 20

// NewKit returns a Kit that works until the context ends.
func NewKit(ctx context.Context) *Kit {
	k := &Kit{ctx: ctx}
	if probe, ok := ctx.Value(probed{}).(func(*Kit)); ok {
		k.Probe = func() { probe(k) }
	}
	return k
}

type probed struct{}

// Probed is a context whose Kits call probe before every operation, for tests of what is made from a building.
func Probed(ctx context.Context, probe func()) context.Context {
	return ProbedKit(ctx, func(*Kit) { probe() })
}

// ProbedKit is Probed for a probe that says something to the Kit, as that a shape cannot be computed.
func ProbedKit(ctx context.Context, probe func(*Kit)) context.Context {
	return context.WithValue(ctx, probed{}, probe)
}

// At names the object that is worked on; it becomes the place of an error.
func (k *Kit) At(place string) { k.place = place }

// Err returns the first failure.
func (k *Kit) Err() error { return k.err }

// Fail records that the input is wrong, unless there is a failure already.
func (k *Kit) Fail(err error) {
	if k.err == nil {
		k.err, k.input = err, true
	}
}

// Broken records that something cannot be computed, unless there is a failure already. A Try around it goes on.
func (k *Kit) Broken(err error) {
	if k.err == nil {
		k.err = err
	}
}

// Try does something that may turn out impossible to compute without ending the rest. It returns what went wrong, and the
// Kit goes on as if nothing had happened; whoever calls it drops what is unfinished and says so. The end of the context
// stays an end, and so do a failure from before and one of the input.
func (k *Kit) Try(do func()) error {
	if k.stopped() {
		return nil
	}
	defer func(place string) { k.place = place }(k.place)
	defect := func() (err error) {
		defer fault.Recover(&err)
		do()
		return nil
	}()
	if caught := new(fault.Panic); errors.As(defect, &caught) {
		if len(k.Defects) < MostDefects { // each holds a stack, and a large building can have the same defect in every part
			k.Defects = append(k.Defects, caught)
		}
	}
	if ended := k.ctx.Err(); ended != nil {
		k.err = ended
		return nil
	}
	if k.input {
		return nil
	}
	failed := k.err
	k.err = nil
	return cmp.Or(failed, defect)
}

// Stopped reports whether the context has ended or something has failed. Long loops without operations of the Kit ask it.
func (k *Kit) Stopped() bool { return k.stopped() }

func (k *Kit) stopped() bool {
	if k.err == nil {
		k.err = k.ctx.Err()
	}
	return k.err != nil
}

func (k *Kit) probe() {
	if k.Probe != nil && k.err == nil {
		k.Probe()
	}
}

// Shape is a flat area: any number of polygons, with or without holes. The zero value is empty.
type Shape struct {
	g   geom.Geometry
	raw bool // may cross or touch itself; Kit repairs it before it combines it with others
}

// Polygon is the area inside a ring; a ring of fewer than three points has none.
func Polygon(r Ring) Shape {
	if len(r) < 3 {
		return Shape{}
	}
	return Shape{geom.NewPolygon([]geom.LineString{lineString(r, true)}).AsGeometry(), true}
}

// Box is an axis-parallel rectangle.
func Box(low, high P2) Shape {
	return Polygon(Ring{low, {high[0], low[1]}, high, {low[0], high[1]}})
}

func lineString(pts []P2, closed bool) geom.LineString {
	coordinates := make([]float64, 0, 2*len(pts)+2)
	for _, p := range pts {
		p = onGrid(p)
		coordinates = append(coordinates, p[0], p[1])
	}
	if closed {
		coordinates = append(coordinates, coordinates[0], coordinates[1])
	}
	return geom.NewLineString(geom.NewSequence(coordinates, geom.DimXY))
}

// Empty reports whether there is no area.
func (s Shape) Empty() bool { return s.g.IsEmpty() }

// Area in mm².
func (s Shape) Area() float64 { return s.g.Area() }

// Bounds returns the lower left and the upper right corner.
func (s Shape) Bounds() (low, high P2) {
	a, b, ok := s.g.Envelope().MinMaxXYs()
	if !ok {
		return P2{}, P2{}
	}
	return P2{a.X, a.Y}, P2{b.X, b.Y}
}

// Centroid is the centre of the area.
func (s Shape) Centroid() (P2, bool) {
	xy, ok := s.g.Centroid().XY()
	return P2{xy.X, xy.Y}, ok
}

func (k *Kit) run(operation func([]geom.Geometry) (geom.Geometry, error), inputs ...Shape) Shape {
	if k.probe(); k.stopped() {
		return Shape{}
	}
	in := make([]geom.Geometry, len(inputs))
	for i, s := range inputs {
		if !k.near(s) {
			return Shape{}
		}
		in[i] = s.g
	}
	if len(in) > 1 {
		if k.weave(in); k.err != nil {
			return Shape{}
		}
	}
	g, err := operation(in)
	if err != nil {
		// results of earlier operations may have corners that differ in the last bit only
		for i := range in {
			in[i] = k.untangle(Shape{g: in[i]})
		}
		if k.err != nil {
			return Shape{}
		}
		g, err = operation(in)
	}
	if err != nil {
		k.Broken(fault.New(fault.Geometry, k.place, "outlines cannot be combined, probably one crosses itself: %.200s", err))
		return Shape{}
	}
	return Shape{g: snap(g), raw: true}
}

// near fails for coordinates that are too large to calculate with, or no numbers.
func (k *Kit) near(s Shape) bool {
	low, high := s.Bounds()
	if low[0] >= -farthest && low[1] >= -farthest && high[0] <= farthest && high[1] <= farthest {
		return true
	}
	err := fault.New(fault.Geometry, k.place, "lies more than %d km from the datum", int(farthest/1e6))
	if k.Extra {
		k.Broken(err)
	} else {
		k.Fail(err)
	}
	return false
}

// Union joins shapes.
func (k *Kit) Union(shapes ...Shape) Shape {
	all := make([]Shape, 0, len(shapes))
	for _, s := range shapes {
		if s = k.repair(s); !s.Empty() {
			all = append(all, s)
		}
	}
	if len(all) == 0 {
		return Shape{}
	}
	return k.run(geom.UnionMany, all...)
}

// Intersection is what two shapes have in common.
func (k *Kit) Intersection(a, b Shape) Shape {
	a, b = k.repair(a), k.repair(b)
	if a.Empty() || b.Empty() {
		return Shape{}
	}
	return k.run(func(in []geom.Geometry) (geom.Geometry, error) { return geom.Intersection(in[0], in[1]) }, a, b)
}

// Difference takes b out of a.
func (k *Kit) Difference(a, b Shape) Shape {
	a, b = k.repair(a), k.repair(b)
	if a.Empty() || b.Empty() {
		return a
	}
	return k.run(func(in []geom.Geometry) (geom.Geometry, error) { return geom.Difference(in[0], in[1]) }, a, b)
}

const mitreLimit = 5

// Offset moves the outline outwards, or inwards for a negative distance, and keeps its corners sharp.
func (k *Kit) Offset(s Shape, distance float64) Shape {
	if s = k.repair(s); s.Empty() {
		return Shape{}
	}
	return k.run(func(in []geom.Geometry) (geom.Geometry, error) {
		return geom.Buffer(in[0], distance, geom.BufferJoinStyleMitre(mitreLimit))
	}, s)
}

// Band is the strip along a line with a width on both sides together; its ends are cut off flat.
func (k *Kit) Band(line []P2, width float64) Shape {
	if len(line) < 2 {
		return Shape{}
	}
	return k.run(func([]geom.Geometry) (geom.Geometry, error) {
		return geom.Buffer(lineString(line, false).AsGeometry(), width/2,
			geom.BufferJoinStyleMitre(mitreLimit), geom.BufferEndCapFlat())
	}, Box(line[0], line[len(line)-1]))
}

// Hull is the convex hull of points.
func Hull(pts ...P2) Shape { return Shape{g: lineString(pts, false).AsGeometry().ConvexHull()} }

// polygons lists the pieces in an order that depends on nothing but their shape.
func (s Shape) polygons() []geom.Polygon {
	var result []geom.Polygon
	for _, part := range s.g.Dump() {
		if p, ok := part.AsPolygon(); ok && !p.IsEmpty() {
			result = append(result, p)
		}
	}
	if len(result) > 1 {
		keys := make(map[string]Ring, len(result))
		key := func(p geom.Polygon) Ring {
			id := string(p.AsBinary())
			if _, known := keys[id]; !known {
				keys[id] = outer(p).Clean()
			}
			return keys[id]
		}
		slices.SortStableFunc(result, func(a, b geom.Polygon) int { return key(a).Compare(key(b)) })
	}
	return result
}

func outer(p geom.Polygon) Ring { return ringOf(p.ForceCCW().ExteriorRing()) }

func ringOf(l geom.LineString) Ring {
	sequence := l.Coordinates()
	r := make(Ring, 0, sequence.Length())
	for i := range sequence.Length() - 1 {
		xy := sequence.GetXY(i)
		r = append(r, P2{xy.X, xy.Y})
	}
	return r
}

// Parts returns the pieces that are wider than 1 mm; anything thinner is rounding, not building.
func (k *Kit) Parts(s Shape) []Shape {
	var result []Shape
	for _, p := range s.polygons() {
		part := Shape{g: p.AsGeometry()}
		if hasRoom(p) || !k.inner(part, 0.5).Empty() {
			result = append(result, part)
		}
	}
	return result
}

// hasRoom answers most cases without a buffer: the centre of a compact piece is far from its outline.
func hasRoom(p geom.Polygon) bool {
	xy, ok := p.Centroid().XY()
	if !ok || p.NumInteriorRings() > 0 {
		return false
	}
	r, centre := outer(p), P2{xy.X, xy.Y}
	_, distance := r.Nearest(centre)
	return distance > 0.6 && r.Contains(centre)
}

func (k *Kit) inner(s Shape, distance float64) Shape {
	return k.run(func(in []geom.Geometry) (geom.Geometry, error) { return geom.Buffer(in[0], -distance) }, s)
}

// Outline is the outer ring of the first piece, clean.
func (s Shape) Outline() Ring {
	for _, p := range s.polygons() {
		return outer(p).Clean()
	}
	return nil
}

// WithoutHoles covers a shape with pieces that have no hole, by cutting through the holes.
func (k *Kit) WithoutHoles(s Shape) []Shape {
	type piece struct {
		shape Shape
		ring  Ring
	}
	var pieces []piece
	todo := []Shape{s}
	for cuts := 0; len(todo) > 0; {
		here := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, part := range k.Parts(here) {
			p := withoutSpecks(part.g.MustAsPolygon())
			part = Shape{g: p.AsGeometry()}
			if p.NumInteriorRings() == 0 {
				if r := part.Outline(); len(r) >= 3 {
					pieces = append(pieces, piece{part, r})
				}
				continue
			}
			if cuts++; cuts > maxHoles {
				k.Broken(fault.New(fault.Limit, k.place, "an area has more than %d holes", maxHoles))
				return nil
			}
			centre := throughHole(p)
			low, high := part.Bounds()
			todo = append(todo,
				k.Intersection(part, Box(P2{low[0] - 1, low[1] - 1}, P2{centre, high[1] + 1})),
				k.Intersection(part, Box(P2{centre, low[1] - 1}, P2{high[0] + 1, high[1] + 1})))
		}
	}
	slices.SortStableFunc(pieces, func(a, b piece) int { return a.ring.Compare(b.ring) })
	result := make([]Shape, len(pieces))
	for i, p := range pieces {
		result[i] = p.shape
	}
	return result
}

const maxHoles = 10_000

// withoutSpecks drops holes that vanish when coordinates are rounded; the library leaves some where sides meet.
func withoutSpecks(p geom.Polygon) geom.Polygon {
	rings := p.DumpRings()
	real := slices.DeleteFunc(slices.Clone(rings[1:]), func(l geom.LineString) bool { return len(ringOf(l).Clean()) < 3 })
	if len(real) == len(rings)-1 {
		return p
	}
	return geom.NewPolygon(append(rings[:1:1], real...))
}

// throughHole returns the x of a cut through the first hole.
func throughHole(p geom.Polygon) float64 {
	holes := make([]Ring, p.NumInteriorRings())
	for i := range holes {
		holes[i] = ringOf(p.InteriorRingN(i))
	}
	first := slices.MinFunc(holes, func(a, b Ring) int { return a.Clean().Compare(b.Clean()) })
	if centre, ok := Polygon(first).Centroid(); ok {
		return centre[0]
	}
	return first[0][0]
}

// Rings returns all outlines, outer and inner ones.
func (s Shape) Rings() []Ring {
	var rings []Ring
	for _, p := range s.polygons() {
		for _, l := range p.DumpRings() {
			rings = append(rings, ringOf(l))
		}
	}
	return rings
}

// Deviation is how far the outlines of two shapes are apart at their corners (discrete Hausdorff distance); 0 when
// one is empty.
func (s Shape) Deviation(other Shape) float64 {
	a, b := s.Rings(), other.Rings()
	worst := 0.0
	for range 2 {
		for _, r := range a {
			for _, p := range r {
				nearest := math.Inf(1)
				for _, o := range b {
					_, d := o.Nearest(p)
					nearest = min(nearest, d)
				}
				if len(b) > 0 {
					worst = max(worst, nearest)
				}
			}
		}
		a, b = b, a
	}
	return worst
}

// Simplify leaves out vertices that are closer than a tolerance to the line without them.
func (s Shape) Simplify(tolerance float64) Shape {
	var polygons []geom.Polygon
	for _, p := range s.polygons() {
		var rings []geom.LineString
		for i, l := range p.DumpRings() {
			if r := simplify(ringOf(l), tolerance); len(r) >= 3 {
				rings = append(rings, lineString(r, true))
			} else if i == 0 {
				break
			}
		}
		if len(rings) > 0 {
			polygons = append(polygons, geom.NewPolygon(rings))
		}
	}
	return Shape{geom.NewMultiPolygon(polygons).AsGeometry(), true}
}

// thinned marks the points of a line that are needed to follow it within a tolerance (Douglas and Peucker).
func thinned(open []P2, tolerance float64) []bool {
	keep := make([]bool, len(open))
	keep[0], keep[len(open)-1] = true, true
	type span struct{ from, to int }
	for todo := []span{{0, len(open) - 1}}; len(todo) > 0; {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		farthest, distance := -1, tolerance
		for i := s.from + 1; i < s.to; i++ {
			if d := SegmentDistance(open[i], open[s.from], open[s.to]); d > distance {
				farthest, distance = i, d
			}
		}
		if farthest >= 0 {
			keep[farthest] = true
			todo = append(todo, span{s.from, farthest}, span{farthest, s.to})
		}
	}
	return keep
}

func simplify(r Ring, tolerance float64) Ring {
	first := 0
	for i, p := range r {
		if p.Compare(r[first]) < 0 {
			first = i // an extreme point is a real corner
		}
	}
	open := slices.Concat(r[first:], r[:first+1])
	keep := thinned(open, tolerance)
	var result Ring
	for i, p := range open[:len(open)-1] {
		if keep[i] {
			result = append(result, p)
		}
	}
	return result
}

// Inside returns a point within the largest piece, halfway across at mid height.
func (s Shape) Inside() P2 {
	var best P2
	widest := -1.0
	for _, p := range s.polygons() {
		low, high := Shape{g: p.AsGeometry()}.Bounds()
		rings := Shape{g: p.AsGeometry()}.Rings()
		// halfway between the vertices next to the middle: the line meets no vertex
		middle, below, above := (low[1]+high[1])/2, low[1], high[1]
		for _, r := range rings {
			for _, v := range r {
				if v[1] <= middle {
					below = max(below, v[1])
				} else {
					above = min(above, v[1])
				}
			}
		}
		y := (below + above) / 2
		for _, span := range crossings(y, rings...) {
			if width := span[1] - span[0]; width > widest {
				widest, best = width, P2{(span[0] + span[1]) / 2, y}
			}
		}
	}
	return best
}

// Crossings returns the parts of the horizontal line at y that lie inside a shape, from left to right.
func (s Shape) Crossings(y float64) [][2]float64 { return crossings(y, s.Rings()...) }

func crossings(y float64, rings ...Ring) [][2]float64 {
	var xs []float64
	for _, r := range rings {
		for i, a := range r {
			b := r[(i+1)%len(r)]
			if (a[1] > y) != (b[1] > y) {
				xs = append(xs, a[0]+(y-a[1])/(b[1]-a[1])*(b[0]-a[0]))
			}
		}
	}
	slices.Sort(xs)
	var result [][2]float64
	for i := 0; i+1 < len(xs); i += 2 {
		result = append(result, [2]float64{xs[i], xs[i+1]})
	}
	return result
}

// Near is a quick test on the bounding boxes: false when two shapes are certainly further apart than a distance.
func (s Shape) Near(other Shape, distance float64) bool {
	low, high := s.Bounds()
	from, to := other.Bounds()
	return !s.Empty() && !other.Empty() && low[0] <= to[0]+distance && from[0] <= high[0]+distance &&
		low[1] <= to[1]+distance && from[1] <= high[1]+distance
}

// Covers is the length of the part of a closed line that lies inside a shape.
func (s Shape) Covers(ring Ring) float64 {
	rings := s.Rings()
	sum := 0.0
	for i, a := range ring {
		b := ring[(i+1)%len(ring)]
		length := Dist(a, b)
		if length == 0 {
			continue
		}
		u := Unit(a, b)
		turned := make([]Ring, len(rings)) // the line becomes the x axis
		for j, r := range rings {
			for _, p := range r {
				d := p.Sub(a)
				turned[j] = append(turned[j], P2{d.Dot(u), u.Cross(d)})
			}
		}
		for _, span := range crossings(0, turned...) {
			sum += max(min(span[1], length)-max(span[0], 0), 0)
		}
	}
	return sum
}

// Distance of a point from a shape; 0 inside.
func (s Shape) Distance(p P2) float64 {
	d, ok := geom.Distance(s.g, geom.XY{X: p[0], Y: p[1]}.AsPoint().AsGeometry())
	if !ok {
		return math.Inf(1)
	}
	return d
}

// Gap is the distance between two shapes; 0 when they touch.
func (s Shape) Gap(other Shape) float64 {
	d, ok := geom.Distance(s.g, other.g)
	if !ok {
		return math.Inf(1)
	}
	return Round(d, 6)
}

// Sound is the area inside a ring. Of one that crosses itself, because of a wrong measurement, it is the largest part.
func (k *Kit) Sound(r Ring) Shape {
	k.probe()
	s := Polygon(r)
	inside := k.repair(s)
	if s.g.Validate() == nil {
		return inside
	}
	largest := Shape{}
	for _, part := range k.Parts(inside) {
		if part.Area() > largest.Area() {
			largest = part
		}
	}
	return largest
}

// Valid is the area inside a ring that may cross itself.
func (k *Kit) Valid(r Ring) Shape {
	s := Polygon(r)
	if s.Empty() {
		return s
	}
	return k.run(func(in []geom.Geometry) (geom.Geometry, error) { return geom.Buffer(in[0], 0) }, s)
}
