package geometry

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Rafters is what is recorded below a field of solar panels. Lengths are mm on the side of the roof, in true size: the
// first of two numbers along the roof from its left end, the second up the slope from its lower end, as seen by somebody
// who stands before the house. Nothing in it says whether the roof carries the panels.
type Rafters struct {
	Field string     `json:"field"`
	Side  [2]float64 `json:"side"`  // of the box around the side of the roof
	Low   [2]float64 `json:"low"`   // lower left corner of the box around the panels
	High  [2]float64 `json:"high"`  // upper right corner
	Basis Provenance `json:"basis"` // of the edges of the roof
	// Along is 0 when the rafters run up the slope and their places are counted along the roof, and 1 when it is the other
	// way round.
	Along int `json:"along"`
	// Recorded is false when nobody has entered rafters on this side. Then nobody knows whether there are any. One at an
	// angle beside the panels, such as at a valley, does not count: it says nothing about those below them.
	Recorded bool     `json:"recorded"`
	Under    []Rafter `json:"under"` // from the left, or from below; pieces with one number follow each other
	// Askew names those below the panels that run in another direction, such as at a hip. They have no distance.
	Askew []string `json:"askew,omitempty"`
	// Openings are the roof windows on this side.
	Openings []RoofOpening `json:"openings,omitempty"`

	apart [2][]Rafter // those that lie below no panel, by the direction in which they are counted
}

// Rafter is one rafter, or one piece of it: what goes on above a window has the same number, and its own ends, width and
// source.
type Rafter struct {
	Number  int     `json:"number"` // from 1 on, in the order of the places
	Element string  `json:"element"`
	At      float64 `json:"at"`   // its middle, halfway between its ends
	From    float64 `json:"from"` // where it begins and ends in its direction
	To      float64 `json:"to"`
	// Ends are the places of its middle at From and To, when it does not run quite straight.
	Ends  *[2]float64    `json:"ends,omitempty"`
	Width float64        `json:"width"`
	Basis Provenance     `json:"basis"`       // of its place
	Size  Provenance     `json:"width_basis"` // of its cross-section
	State building.State `json:"state"`
}

// place is where its middle lies at a point of its length.
func (r *Rafter) place(at float64) float64 {
	if r.Ends == nil || r.To <= r.From {
		return r.At
	}
	return r.Ends[0] + (r.Ends[1]-r.Ends[0])*(at-r.From)/(r.To-r.From)
}

// RoofOpening is a roof window.
type RoofOpening struct {
	Element string     `json:"element"`
	Low     [2]float64 `json:"low"`
	High    [2]float64 `json:"high"`
	Basis   Provenance `json:"basis"`
}

const (
	belowRoof  = 1200.0 // mm: what lies deeper below the covering does not carry it
	otherPitch = 0.1    // by which the depth of a rafter may change per length: more has another pitch than the roof
	skewPitch  = 0.36   // the same for a rafter that belongs to no other side: about 20 degrees

	// Lengths are entered in whole mm and rounded to tenths once the building is turned. So the limits lie between two mm:
	// the viewer, which rounds at other places, comes to the same answer.
	overlap  = 0.5  // mm by which a rafter reaches below a panel: less only touches its edge
	sameLine = 9.5  // mm between the middles of two pieces of one rafter
	crooked  = 4.5  // mm between the places of the two ends of a rafter, from which on both are told
	together = 99.5 // mm of the length of two rafters for which they are beside each other
)

// RaftersUnder finds the recorded rafters below a field of panels, or nil when nobody knows where its side of the roof
// is or no panel lies there.
func RaftersUnder(g *Geometry, field string) *Rafters {
	i := slices.IndexFunc(g.Solar, func(f *SolarField) bool { return f.ID == field })
	if i < 0 || len(g.Solar[i].Panels) == 0 {
		return nil
	}
	f := g.Solar[i]
	r, x := g.RoofSide(f.OnRoof)
	if x == nil || len(x.Ring) < 3 {
		return nil
	}
	s := bounded(newSlope(r, x))
	low, _ := gridRing(&s.slope).Bounds()
	box := func(points []Point3) (a, b [2]float64) {
		ring := make(plane.Ring, len(points))
		for i, p := range points {
			ring[i] = s.of(p.Plan()).Sub(low)
		}
		from, to := ring.Bounds()
		return [2]float64{plane.R1(from[0]), plane.R1(from[1])}, [2]float64{plane.R1(to[0]), plane.R1(to[1])}
	}
	result := &Rafters{Field: f.ID, Basis: basis(f.Provenance, f.Determined), Under: []Rafter{}}
	_, result.Side = box(x.Ring)
	var panels [][2][2]float64
	result.Low, result.High = [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, p := range f.Panels {
		a, b := box(p.Solid.Bottom)
		panels = append(panels, [2][2]float64{a, b})
		for n := range 2 {
			result.Low[n], result.High[n] = min(result.Low[n], a[n]), max(result.High[n], b[n])
		}
	}
	var found [2][]Rafter
	others := othersThan(g, x)
	for _, e := range g.Elements {
		if e.State == building.Removed {
			continue
		}
		if e.On != nil && *e.On == f.OnRoof && e.Type == RoofWindowType {
			var points []Point3
			for _, y := range e.Solids {
				points = append(points, y.Top...)
			}
			if len(points) > 0 {
				a, b := box(points)
				result.Openings = append(result.Openings, RoofOpening{e.ID, a, b, observation.Weakest(result.Basis, basis(e.Provenance, e.Determined))})
			}
			continue
		}
		if !strings.HasSuffix(e.Type, ":rafter") || len(e.Solids) == 0 {
			continue
		}
		pieces := max(1, len(e.Solids)/max(1, e.Count)) // a profile consists of several solids
		for k := 0; k+pieces <= len(e.Solids); k += pieces {
			var points []Point3
			for _, y := range e.Solids[k : k+pieces] {
				points = append(points, y.Bottom...)
				points = append(points, y.Top...)
			}
			if !s.carries(e.Solids[k], others) {
				continue
			}
			a, b := box(points)
			along, straight := s.runs(e.Direction)
			if straight {
				result.Recorded = true
				result.apart[along] = append(result.apart[along], Rafter{At: plane.R1((a[along] + b[along]) / 2), From: a[1-along], To: b[1-along]})
			}
			if !slices.ContainsFunc(e.Solids[k:k+pieces], func(y Solid) bool {
				ring := make([]Point2, len(y.Bottom))
				for i, p := range y.Bottom {
					ring[i] = s.of(p.Plan()).Sub(low)
				}
				return slices.ContainsFunc(panels, func(p [2][2]float64) bool { return reachesBelow(ring, p) })
			}) {
				continue
			}
			result.Recorded = true
			if !straight {
				if !slices.Contains(result.Askew, e.ID) {
					result.Askew = append(result.Askew, e.ID)
				}
				continue
			}
			_, width, _ := e.Extent()
			x := Rafter{
				Element: e.ID, At: plane.R1((a[along] + b[along]) / 2), From: a[1-along], To: b[1-along], Width: width,
				Basis: basis(e.Provenance, e.Determined), Size: e.SizeProvenance, State: e.State.Or(),
			}
			run := [2]float64{e.Direction.Dot(s.u), e.Direction.Dot(s.up) * s.slant}
			if off := run[along] / run[1-along] * (x.To - x.From) / 2; 2*math.Abs(off) >= crooked {
				x.Ends = &[2]float64{plane.R1(x.At - off), plane.R1(x.At + off)}
			}
			found[along], result.apart[along] = append(found[along], x), result.apart[along][:len(result.apart[along])-1]
		}
	}
	if len(found[1]) > len(found[0]) {
		result.Along = 1
	}
	for _, x := range found[1-result.Along] {
		if !slices.Contains(result.Askew, x.Element) {
			result.Askew = append(result.Askew, x.Element)
		}
	}
	under := found[result.Along]
	slices.SortStableFunc(under, func(a, b Rafter) int { return cmp.Compare(a.At, b.At) })
	first := 0.0
	for _, x := range under {
		if n := len(result.Under); n == 0 {
			x.Number = 1
		} else if x.Number = result.Under[n-1].Number; x.At-first >= sameLine {
			x.Number++
		}
		if n := len(result.Under); n == 0 || x.Number > result.Under[n-1].Number {
			first = x.At
		}
		result.Under = append(result.Under, x)
	}
	slices.SortStableFunc(result.Under, func(a, b Rafter) int {
		return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(math.Floor(a.From+0.5), math.Floor(b.From+0.5)),
			cmp.Compare(math.Floor(a.At+0.5), math.Floor(b.At+0.5)), cmp.Compare(a.Element, b.Element))
	})
	return result
}

// Line are the pieces of a rafter that share a number.
type Line struct {
	Number int
	At     float64    // the middle of them
	Basis  Provenance // the weakest
	Pieces []Rafter
}

// Lines are the rafters by their numbers.
func (r *Rafters) Lines() (lines []Line) {
	for _, x := range r.Under {
		if n := len(lines); n == 0 || lines[n-1].Number != x.Number {
			lines = append(lines, Line{Number: x.Number})
		}
		l := &lines[len(lines)-1]
		l.Pieces = append(l.Pieces, x)
	}
	for i := range lines {
		l := &lines[i]
		low, high := math.Inf(1), math.Inf(-1)
		var sources []Provenance
		for _, x := range l.Pieces {
			low, high, sources = min(low, x.At), max(high, x.At), append(sources, x.Basis)
		}
		l.At, l.Basis = plane.R1((low+high)/2), observation.Weakest(sources...)
	}
	return lines
}

// Planned is how many of the rafters are only planned, wholly or in part.
func (r *Rafters) Planned() (n int) {
	for _, l := range r.Lines() {
		if slices.ContainsFunc(l.Pieces, func(x Rafter) bool { return x.State == building.Planned }) {
			n++
		}
	}
	return n
}

// Crooked is by how much the places of the two ends of a rafter differ at most, 0 when all run straight.
func (r *Rafters) Crooked() (most float64) {
	for _, x := range r.Under {
		if x.Ends != nil {
			most = max(most, math.Abs(x.Ends[1]-x.Ends[0]))
		}
	}
	return most
}

// Step is one distance in a row: how long it is, and the weakest source of its two ends.
type Step struct {
	Length float64    `json:"length"`
	Basis  Provenance `json:"basis"`
	// Between counts recorded rafters that lie between the two but below no panel.
	Between int `json:"between,omitempty"`
}

// Spacing are the distances between neighbours below the panels, each once, without those between which more rafters lie.
// Wide are the few that are much wider than the usual ones, such as at a dormer: they are told apart, so that nobody takes
// them for a spacing that changes.
func (r *Rafters) Spacing() (usual, wide []Step) {
	told := map[[2]int]bool{}
	for _, row := range r.Rows() {
		for i, s := range row.Steps[1 : len(row.Steps)-1] {
			if pair := [2]int{row.Numbers[i], row.Numbers[i+1]}; s.Between == 0 && !told[pair] {
				told[pair], usual = true, append(usual, s)
			}
		}
	}
	if len(usual) == 0 {
		return nil, nil
	}
	lengths := make([]float64, len(usual))
	for i, s := range usual {
		lengths[i] = s.Length
	}
	slices.Sort(lengths)
	limit := 1.5 * lengths[(len(lengths)-1)/2]
	for _, s := range usual {
		if s.Length > limit {
			wide = append(wide, s)
		}
	}
	if 3*len(wide) > len(usual) { // not a few: the spacing does change
		return usual, nil
	}
	return slices.DeleteFunc(usual, func(s Step) bool { return s.Length > limit }), wide
}

// RafterRow are rafters that lie beside each other. There is a second row where some lie further up than others and have
// other places: between them there is no distance.
type RafterRow struct {
	Numbers []int `json:"numbers"`
	// Steps lead from the edge of the panels over the middles of the rafters to the other edge. The first and the last
	// are below zero where the middle of a rafter lies outside the edge.
	Steps []Step `json:"steps"`
}

// Rows are the rows of rafters below the panels, the lowest first.
func (r *Rafters) Rows() []RafterRow {
	lines := r.Lines()
	if len(lines) == 0 {
		return nil
	}
	across := 1 - r.Along
	low, high := r.Low[across], r.High[across]
	cuts := []float64{low, high}
	for _, x := range r.Under {
		cuts = append(cuts, min(max(x.From, low), high), min(max(x.To, low), high))
	}
	slices.Sort(cuts)
	type band struct {
		from, height float64
		in           []int // of lines
	}
	var bands []band
	for i := range cuts[1:] {
		b := band{from: cuts[i], height: cuts[i+1] - cuts[i]}
		if b.height <= 0 {
			continue
		}
		middle := cuts[i] + b.height/2
		for k, l := range lines {
			if slices.ContainsFunc(l.Pieces, func(x Rafter) bool { return x.From <= middle && middle <= x.To }) {
				b.in = append(b.in, k)
			}
		}
		bands = append(bands, b)
	}
	within := func(a, b []int) bool {
		return !slices.ContainsFunc(a, func(k int) bool { return !slices.Contains(b, k) })
	}
	var rows []band
	take := func(b band) {
		if len(b.in) == 0 || slices.ContainsFunc(rows, func(x band) bool { return within(b.in, x.in) }) {
			return
		}
		rows = append(slices.DeleteFunc(rows, func(x band) bool { return within(x.in, b.in) }), b)
	}
	for _, b := range bands {
		if b.height >= together {
			take(b)
		}
	}
	for _, b := range bands { // a short piece belongs to a row all the same
		if slices.ContainsFunc(b.in, func(k int) bool {
			return !slices.ContainsFunc(rows, func(x band) bool { return slices.Contains(x.in, k) })
		}) {
			take(b)
		}
	}
	slices.SortStableFunc(rows, func(a, b band) int { return cmp.Compare(a.from, b.from) })
	result := make([]RafterRow, len(rows))
	for i, b := range rows {
		at, from := r.Low[r.Along], r.Basis
		for _, k := range b.in {
			l := lines[k]
			result[i].Numbers = append(result[i].Numbers, l.Number)
			result[i].Steps = append(result[i].Steps, Step{Length: plane.R1(l.At - at), Basis: observation.Weakest(from, l.Basis)})
			at, from = l.At, l.Basis
		}
		result[i].Steps = append(result[i].Steps, Step{Length: plane.R1(r.High[r.Along] - at), Basis: observation.Weakest(from, r.Basis)})
		at = r.Low[r.Along]
		for k := range result[i].Steps {
			end := at + result[i].Steps[k].Length
			for _, x := range r.apart[r.Along] {
				if middle := b.from + b.height/2; x.At > at+sameLine && x.At < end-sameLine && x.From <= middle && middle <= x.To {
					result[i].Steps[k].Between++
				}
			}
			at = end
		}
	}
	return result
}

func basis(p Provenance, determined bool) Provenance {
	if !determined || p == "" {
		return observation.Assumed
	}
	return p
}

// RoofSide finds the roof and the side of it that something lies on, or nothing.
func (g *Geometry) RoofSide(on OnRoof) (*Roof, *RoofPlane) {
	for _, r := range g.Roofs {
		if r.ID != on.Roof {
			continue
		}
		for i := range r.Planes {
			if r.Planes[i].ID == on.Plane {
				return r, &r.Planes[i]
			}
		}
	}
	return nil, nil
}

// Compass has the directions a side of a roof can face, an eighth of a circle each, from north on over the east.
var Compass = []string{"north", "north-east", "east", "south-east", "south", "south-west", "west", "north-west"}

// Faces is the direction out of Compass that a side of a roof faces, -1 when it is flat or nobody knows where north is.
func (g *Geometry) Faces(x *RoofPlane) int {
	if x.Azimuth == nil || x.Pitch < 1 || g.Building.North == nil {
		return -1
	}
	turn := math.Mod(math.Round((*g.Building.North-*x.Azimuth)*10)/10+720+22.5, 360)
	return int(turn / 45)
}

// reachesBelow tells whether an outline without inward corners lies below a panel by more than a touch. Of a rafter at an
// angle the box around it says nothing: that of a valley rafter covers half the roof.
func reachesBelow(ring []Point2, panel [2][2]float64) bool {
	corners := []Point2{{panel[0][0], panel[0][1]}, {panel[1][0], panel[0][1]}, {panel[1][0], panel[1][1]}, {panel[0][0], panel[1][1]}}
	axes := []Point2{{1, 0}, {0, 1}}
	for i, p := range ring {
		if q := ring[(i+1)%len(ring)]; plane.Dist(p, q) > 1 {
			axes = append(axes, plane.Left(plane.Unit(p, q)))
		}
	}
	reach := func(points []Point2, axis Point2) (low, high float64) {
		low, high = math.Inf(1), math.Inf(-1)
		for _, p := range points {
			low, high = min(low, p.Dot(axis)), max(high, p.Dot(axis))
		}
		return low, high
	}
	return !slices.ContainsFunc(axes, func(axis Point2) bool {
		a, b := reach(ring, axis)
		c, d := reach(corners, axis)
		return min(b, d)-max(a, c) <= overlap
	})
}

// boundedSlope knows the box around its side of the roof, so that rafters elsewhere are told apart at once.
type boundedSlope struct {
	slope
	low, high Point2
}

func bounded(s slope) boundedSlope {
	low, high := s.ring.Bounds()
	return boundedSlope{s, low, high}
}

// othersThan are the other sides of all roofs, on which a rafter could lie instead.
func othersThan(g *Geometry, x *RoofPlane) (others []boundedSlope) {
	for _, r := range g.Roofs {
		if r.State == building.Removed || r.Type == RoofWindowType {
			continue
		}
		for i := range r.Planes {
			if y := &r.Planes[i]; y != x && len(y.Ring) >= 3 {
				others = append(others, bounded(newSlope(r, y)))
			}
		}
	}
	return others
}

// carries tells whether a rafter lies below the slope along all of its part that is on it, and belongs to it: one with the
// pitch of another side that lies closer above it belongs there. So the rafters of the main roof do not count for a dormer.
func (s *boundedSlope) carries(rafter Solid, others []boundedSlope) bool {
	deep, follows, near := s.depth(rafter)
	if !near {
		return false
	}
	return !slices.ContainsFunc(others, func(o boundedSlope) bool {
		other, its, _ := o.depth(rafter)
		return its && (!follows || other < deep-sameLine)
	})
}

// depth is how deep a rafter lies below the slope, along its part that is on it. It follows the slope when it lies close
// below the covering and has its pitch; near is less strict, for a rafter that was entered with another pitch.
func (s *boundedSlope) depth(rafter Solid) (mean float64, follows, near bool) {
	if len(rafter.Bottom) != 4 || len(rafter.Top) != 4 {
		return 0, false, false
	}
	end := func(i, j int) (p Point3) { // the middle of one end
		for n := range p {
			p[n] = (rafter.Bottom[i][n] + rafter.Bottom[j][n] + rafter.Top[i][n] + rafter.Top[j][n]) / 4
		}
		return p
	}
	a, c := end(0, 1), end(2, 3)
	if min(a[0], c[0]) > s.high[0] || max(a[0], c[0]) < s.low[0] || min(a[1], c[1]) > s.high[1] || max(a[1], c[1]) < s.low[1] {
		return 0, false, false // on another roof
	}
	inside, sum, least, most := 0, 0.0, math.Inf(1), math.Inf(-1)
	const samples = 20
	for k := range samples {
		t := (float64(k) + 0.5) / samples
		at := a.Plan().Add(t, c.Plan().Sub(a.Plan()))
		if !s.ring.Contains(at) {
			continue
		}
		deep := (s.top.Z(at) - a[2] - t*(c[2]-a[2])) / s.slant
		inside, sum, least, most = inside+1, sum+deep, min(least, deep), max(most, deep)
	}
	if inside < 2 || most > belowRoof || least < -50 {
		return 0, false, false
	}
	length := math.Sqrt(math.Pow(c[0]-a[0], 2)+math.Pow(c[1]-a[1], 2)+math.Pow(c[2]-a[2], 2)) * float64(inside) / samples
	return sum / float64(inside), most-least <= otherPitch*length+sameLine, most-least <= skewPitch*length+sameLine
}

// runs is the direction in the grid in which the places of members are counted: 0 when they run up the slope.
func (s *slope) runs(direction Point2) (along int, straight bool) {
	const least = 0.999 // of the cosine: 2.5 degrees
	if math.Abs(direction.Dot(s.up)) > least {
		return 0, true
	}
	return 1, math.Abs(direction.Dot(s.u)) > least
}
