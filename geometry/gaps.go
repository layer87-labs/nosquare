package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

// Weak assumptions where nobody said anything, so that a few measurements already give a shape.
const (
	squareSigma  = 2.0 // degrees; corners of a room nobody measured diagonally
	revealSigma  = 3.0 // degrees; door reveals nobody measured crosswise
	doorWidth    = 850.0
	doorSigma    = 300.0
	boundSigma   = 10.0  // mm; a length measured to the furniture in front of the corner is the least the wall has
	plannedSigma = 3.0   // mm; what a measurement still to be taken will be good for
	mostBowed    = 200.0 // mm; an opening edge further off its wall is a wrong measurement
)

// usualThickness of an outside wall and of an inner one, with sigma.
var usualThickness = map[bool][2]float64{true: {300, 100}, false: {120, 40}}

const (
	onLinePrefix  = "on:"
	defaultPrefix = "default:"
)

func each[T any](b *building.Building, of func(*building.Storey) []T, do func(T)) {
	for _, s := range b.Storeys {
		for _, x := range of(s) {
			do(x)
		}
	}
}

func rooms(s *building.Storey) []*building.Room       { return s.Rooms }
func walls(s *building.Storey) []*building.Wall       { return s.Walls }
func openings(s *building.Storey) []*building.Opening { return s.Openings }

// sides of a room run from corner to corner with the points on them, in ring order.
func (m *model) sides(room *building.Room) [][]string {
	corners := m.corners(room.Boundary)
	if len(corners) == 0 {
		return nil
	}
	start := slices.Index(room.Boundary, corners[0])
	var result [][]string
	for _, p := range slices.Concat(room.Boundary[start:], room.Boundary[:start]) {
		if !m.onLine(p) {
			result = append(result, nil)
		}
		result[len(result)-1] = append(result[len(result)-1], p)
	}
	for i := range result {
		result[i] = append(result[i], corners[(i+1)%len(corners)])
	}
	return result
}

// door is an opening between two rooms: p, q in ring order, r opposite p, s opposite q.
type door [4]string

func (d door) near() pair { return newPair(d[0], d[1]) }
func (d door) far() pair  { return newPair(d[2], d[3]) }

type pair [2]string

func newPair(p, q string) pair { return pair{min(p, q), max(p, q)} }

func (m *model) door(o *building.Opening) (door, bool) {
	if len(o.Jambs.Inside) != 2 || len(o.Jambs.Outside) != 2 {
		return door{}, false
	}
	var sides [][2]string
	for _, face := range m.b.Wall(o.Host).Faces {
		if face.Room == "" {
			continue
		}
		ring := m.b.Room(face.Room).Boundary
		for _, jambs := range [][]string{o.Jambs.Inside, o.Jambs.Outside} {
			i, j := slices.Index(ring, jambs[0]), slices.Index(ring, jambs[1])
			if i < 0 || j < 0 {
				continue
			}
			i, j = min(i, j), max(i, j)
			if 2*(j-i) > len(ring) { // the side runs over the end of the list
				i, j = j, i
			}
			sides = append(sides, [2]string{ring[i], ring[j]})
		}
	}
	if len(sides) != 2 {
		return door{}, false
	}
	near, far := sides[0], sides[1]
	if slices.Contains(near[:], far[0]) || slices.Contains(near[:], far[1]) {
		return door{}, false
	}
	return door{near[0], near[1], far[1], far[0]}, true
}

func (m *model) doors() []door {
	var result []door
	each(m.b, openings, func(o *building.Opening) {
		if d, ok := m.door(o); ok {
			result = append(result, d)
		}
	})
	return result
}

// placedPoints are drawn, are corners, or are connected to one of those by measured distances.
func (m *model) placedPoints() map[string]bool {
	near, seen := map[string][]string{}, map[string]bool{}
	var queue []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			queue = append(queue, p)
		}
	}
	each(m.b, rooms, func(r *building.Room) {
		for _, p := range m.corners(r.Boundary) {
			add(p)
		}
	})
	for _, o := range m.b.Observations {
		switch o.Kind {
		case observation.Distance:
			near[o.From], near[o.To] = append(near[o.From], o.To), append(near[o.To], o.From)
		case observation.Coordinate:
			add(o.At)
		}
	}
	for len(queue) > 0 {
		p := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, q := range near[p] {
			add(q)
		}
	}
	return seen
}

// located are the doors with a known place on at least one side of the wall.
func located(doors []door, placed map[string]bool) []door {
	return slices.DeleteFunc(slices.Clone(doors), func(d door) bool {
		return !(placed[d[0]] && placed[d[1]]) && !(placed[d[2]] && placed[d[3]])
	})
}

// opposite gives for every edge of a door the two edges on the other side of the wall.
func opposite(doors []door) map[string][2]string {
	result := map[string][2]string{}
	for _, d := range doors {
		p, q, r, s := d[0], d[1], d[2], d[3]
		result[p], result[q], result[r], result[s] = [2]string{s, r}, [2]string{s, r}, [2]string{p, q}, [2]string{p, q}
	}
	return result
}

// across is the point and the line on the other face between which a thickness is measured. The sign says on which
// side of the line the point lies; 0 when the point is not on the wall.
func (m *model) across(wall *building.Wall, at string, opposite map[string][2]string) (points []string, sign float64) {
	if o := m.b.Opening(at); o != nil {
		at = o.Jambs.Inside[0]
	}
	sides := [2][]string{m.face(wall.Faces[0]), m.face(wall.Faces[1])}
	here := 0
	if !slices.Contains(sides[0], at) {
		here = 1
	}
	if !slices.Contains(sides[here], at) {
		return []string{at}, 0
	}
	other := sides[1-here]
	first, last := other[0], other[len(other)-1]
	// through a door the wall is measured to the far edge of the opening, not to the far face as a whole
	if edges, ok := opposite[at]; ok {
		first, last = edges[0], edges[1]
	}
	sign = -1
	if outward(wall.Faces[1-here]) {
		sign = 1
	}
	return []string{at, first, last}, sign
}

// defaults fill the gaps that the equations leave.
func (m *model) defaults(equations []solve.Equation, doors []door, placed map[string]bool) []solve.Equation {
	drawn, measured := map[string]bool{}, map[pair]bool{}
	for _, e := range equations {
		switch e.Kind {
		case solve.Coordinate:
			drawn[e.Points[0]] = true
		case solve.Distance:
			measured[newPair(e.Points[0], e.Points[1])] = true
		}
	}
	var result []solve.Equation
	add := func(id string, kind solve.Kind, value, sigma float64, points ...string) {
		result = append(result, solve.Equation{
			ID: defaultPrefix + id, Kind: kind, Points: points, Value: [2]float64{value}, Sigma: sigma, Source: solve.Default,
		})
	}
	for _, d := range located(doors, placed) {
		p, q, r, s := d[0], d[1], d[2], d[3]
		if !measured[newPair(p, s)] && !measured[newPair(q, r)] {
			add("reveal:"+p, solve.Parallel, 90, revealSigma, p, q, p, r)
			add("reveal:"+q, solve.Parallel, 90, revealSigma, p, q, q, s)
		}
	}
	each(m.b, rooms, func(room *building.Room) {
		ring := m.corners(room.Boundary)
		n, chords, free := len(ring), 0, false
		for i, p := range ring {
			free = free || !drawn[p]
			for _, q := range ring[i+1:] {
				if measured[newPair(p, q)] {
					chords++
				}
			}
		}
		if n < 4 || n%2 == 1 || chords >= 2*n-3 || !free {
			return
		}
		for i, p := range ring {
			add("square:"+p, solve.Parallel, 90, squareSigma, p, ring[(i+n-1)%n], p, ring[(i+1)%n])
		}
	})
	m.usualThicknesses(drawn, add)
	for _, d := range doors {
		p, q, r, s := d[0], d[1], d[2], d[3]
		if !placed[p] && !placed[q] && !placed[r] && !placed[s] || measured[d.near()] || measured[d.far()] ||
			placed[p] && placed[q] || placed[r] && placed[s] || drawn[p] && drawn[q] || drawn[r] && drawn[s] {
			continue
		}
		// with one edge known the door has some width; otherwise the other edge could be anywhere
		add("width:"+p, solve.Distance, doorWidth, doorSigma, p, q)
	}
	return result
}

func (m *model) usualThicknesses(drawn map[string]bool, add func(string, solve.Kind, float64, float64, ...string)) {
	known, measured := map[bool][]float64{}, map[string]bool{}
	for _, o := range m.b.Observations {
		if o.Kind == observation.Thickness {
			outside := external(m.b.Wall(o.Wall))
			known[outside], measured[o.Wall] = append(known[outside], o.Value.Number()), true
		}
	}
	each(m.b, walls, func(wall *building.Wall) {
		if measured[wall.ID] || len(wall.Faces) != 2 || wall.Faces[0].Room == "" && wall.Faces[1].Room == "" {
			return
		}
		near, other := wall.Faces[0], wall.Faces[1]
		if outward(near) {
			near, other = other, near
		}
		here, far := m.face(near), m.face(other)
		ends, last := []string{here[0], here[len(here)-1]}, far[len(far)-1]
		if drawn[ends[0]] && drawn[ends[1]] && drawn[far[0]] && drawn[last] {
			return
		}
		usual := usualThickness[outward(other)]
		value := usual[0]
		if rows := known[outward(other)]; len(rows) > 0 {
			value = middle(rows)
		}
		if !outward(other) {
			value = -value
		}
		for _, p := range ends {
			add("thickness:"+wall.ID+":"+p, solve.Offset, value, usual[1], p, far[0], last)
		}
	})
}

func middle(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	n := len(sorted)
	return (sorted[(n-1)/2] + sorted[n/2]) / 2
}

// Planned is what measurements that nobody has taken yet would tell the solver. The key takes the place of the id.
// Heights and the like are left out.
func Planned(b *building.Building, templates []*observation.Observation) []solve.Equation {
	m := newModel(b)
	edges := opposite(located(m.doors(), m.placedPoints()))
	var result []solve.Equation
	for _, t := range templates {
		e := solve.Equation{ID: t.ID, Kind: solve.Offset, Sigma: plannedSigma, Source: solve.Survey}
		switch t.Kind {
		case observation.Distance:
			e.Kind, e.Points = solve.Distance, []string{t.From, t.To}
		case observation.Offset:
			e.Points = append([]string{t.At}, t.Chord...)
		case observation.Thickness:
			points, sign := m.across(b.Wall(t.Wall), t.At, edges)
			if sign == 0 {
				continue
			}
			e.Points = points
		default:
			continue
		}
		result = append(result, e)
	}
	return result
}

// OpeningOf gives the opening that every edge point belongs to.
func OpeningOf(b *building.Building) map[string]string {
	result := map[string]string{}
	each(b, openings, func(o *building.Opening) {
		for _, p := range slices.Concat(o.Jambs.Inside, o.Jambs.Outside) {
			result[p] = o.ID
		}
	})
	return result
}

// putInOrder moves points on a wall that nobody measured, or measured wrongly, and that ended up behind each other or
// behind a corner, to the straight wall in the order the model lists them. It returns the points it moved.
func putInOrder(sides [][]string, xy map[string]Point2) []string {
	var moved []string
	for _, side := range sides {
		if slices.ContainsFunc(side, func(p string) bool { _, known := xy[p]; return !known }) {
			continue
		}
		points := side[1 : len(side)-1]
		a, b := xy[side[0]], xy[side[len(side)-1]]
		length := math.Hypot(b[0]-a[0], b[1]-a[1])
		gap := min(10, length/float64(len(points)+1))
		u := b.Sub(a)
		if length > 0 {
			u = Point2{u[0] / length, u[1] / length}
		}
		along, bowed := make([]float64, len(points)), 0.0
		least, before := math.Inf(1), 0.0
		for i, p := range points {
			d := xy[p].Sub(a)
			along[i] = d.Dot(u)
			bowed = max(bowed, math.Abs(d[1]*u[0]-d[0]*u[1]))
			least, before = min(least, along[i]-before), along[i]
		}
		least = min(least, length-before)
		if least >= min(1, gap) && bowed < mostBowed {
			continue
		}
		low := 0.0
		for i := range along {
			along[i] = max(along[i], low+gap)
			low = along[i]
		}
		high := length
		for i := len(along) - 1; i >= 0; i-- {
			along[i] = min(along[i], high-gap)
			high = along[i]
		}
		for i, p := range points {
			xy[p] = a.Add(along[i], u).Round()
		}
		moved = append(moved, points...)
	}
	return moved
}

// Conflict is a group of measurements that cannot all be right.
type Conflict struct {
	Strength   string    `json:"strength"` // contradiction or recheck
	TestValue  float64   `json:"test_value"`
	Suspects   []Suspect `json:"suspects"`    // explain it equally well
	LessLikely []string  `json:"less_likely"` // explain it less well
	// RepeatFirst is the suspect whose repetition decides most: by what people usually get wrong and how rooms usually
	// look. A guess, the measurements themselves cannot tell. It is empty when there is one suspect.
	RepeatFirst string `json:"repeat_first,omitempty"`
	// Likely tells that RepeatFirst alone is worth naming: of random surveys with one wrong value, at least four out of
	// five such guesses are right. Otherwise nothing tells which one is wrong.
	Likely bool `json:"likely,omitempty"`
	// RepeatWall is the side of a room, corner to corner, whose parts cannot be told apart. RepeatParts are its suspects:
	// all of them are worth repeating.
	RepeatWall  []string `json:"repeat_wall,omitempty"`
	RepeatParts []string `json:"repeat_parts,omitempty"`
}

// InOrder are the suspects, the one to measure again first in front.
func (c *Conflict) InOrder() []Suspect {
	i := slices.IndexFunc(c.Suspects, func(s Suspect) bool { return s.ID == c.RepeatFirst })
	if i <= 0 {
		return c.Suspects
	}
	return slices.Concat(c.Suspects[i:i+1], c.Suspects[:i], c.Suspects[i+1:])
}

// ToRepeat are the suspects in the order in which they are worth repeating: those along the same wall together.
func (c *Conflict) ToRepeat() []Suspect {
	result := slices.Clone(c.InOrder())
	slices.SortStableFunc(result, func(a, b Suspect) int {
		rank := func(s Suspect) int {
			if slices.Contains(c.RepeatParts, s.ID) {
				return 0
			}
			return 1
		}
		return rank(a) - rank(b)
	})
	return result
}

// Suspect is a measurement with its difference from what the others predict.
type Suspect struct {
	ID    string  `json:"id"`
	OffBy float64 `json:"off_by"`
	// WouldFit is a reading that would fit the others and that a usual slip turns into this one: digits (two swapped),
	// metre (one too many or too few, or the first digit), decimal (ten centimetres) or unit. A guess; nothing uses it.
	// The slip point has no such reading: one end was perhaps held at the neighbouring point, the other edge of a door.
	WouldFit *float64 `json:"would_fit,omitempty"`
	Slip     string   `json:"slip,omitempty"`
}

// Quality says what rooms and storeys are good enough for.
type Quality struct {
	Rooms   map[string]Grade `json:"rooms"`
	Storeys map[string]Grade `json:"storeys"`
}

// Grade is drawing, view or sketch with the standard deviation of the least certain distance between two corners.
type Grade struct {
	Grade string   `json:"grade"`
	Sigma *float64 `json:"sigma"`
}

func (w *work) quality() Quality {
	result := Quality{map[string]Grade{}, map[string]Grade{}}
	drawn := map[string]*Room{}
	for _, r := range w.out.Rooms {
		drawn[r.ID] = r
	}
	rate := func(rooms []*building.Room, limit float64) Grade {
		var points []string
		known, heights := true, true
		for _, r := range rooms {
			for _, p := range w.corners(r.Boundary) {
				if !slices.Contains(points, p) {
					points = append(points, p)
				}
			}
			room := drawn[r.ID]
			known = known && room != nil
			heights = heights && room != nil && room.ClearHeight.Determined
		}
		if !known {
			return Grade{Grade: solve.Sketch}
		}
		sigma, placed := w.plan.Spread(points)
		found := Grade{Grade: solve.Grade(sigma, placed, limit)}
		if placed {
			found.Sigma = pointer(r1(sigma))
		}
		// a drawing needs heights as well; a view gets by with a usual one
		if found.Grade == solve.Drawing && !heights {
			found.Grade = solve.View
		}
		return found
	}
	for _, s := range w.b.Storeys {
		if len(s.Rooms) > 0 {
			result.Storeys[s.ID] = rate(s.Rooms, solve.DrawingStorey)
		}
		for _, r := range s.Rooms {
			result.Rooms[r.ID] = rate([]*building.Room{r}, solve.DrawingRoom)
		}
	}
	return result
}

// PlanProblem is what the observations say about positions in the plan, as input for a solver. Skipped are those that
// cannot be used.
func PlanProblem(b *building.Building) (*solve.Problem, []Skipped) { return newModel(b).planProblem() }
