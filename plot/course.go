package plot

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	mostPlaces   = 50
	mostCorners  = 400    // of the outline
	narrowest    = 300.0  // mm
	widest       = 30_000 // mm
	leastInside  = 100.0  // mm, radius of the inner edge
	widestBend   = 1e6    // mm
	sharpestTurn = 150.0  // degrees; beyond it the outer corner of a bend without a radius lies too far out
	leastTurn    = 0.5    // degrees, less is straight on
	bendError    = 25.0   // mm between a bend and the straight pieces it is made of
	samePlace    = 2.0    // mm, corners of one edge that are closer are one
	courseSigma  = 20.0   // mm of a corner that was worked out
	meetsWithin  = 20.0   // mm
	looksWithin  = 5000.0 // mm from an end to what it may lead to
	computedNote = "worked out from the middle line and the width of "
)

// CourseKinds are the surfaces that can be planned by a Course.
var CourseKinds = []string{"driveway", "path", "terrace"}

// Course is a planned surface as people think of a driveway: where its middle line runs, how wide it is and how round its
// bends are. What becomes of it is an ordinary outline.
type Course struct {
	ID     string // of a planned surface that gets a new outline, or of the new one; "" makes one from Name
	Kind   string // one of CourseKinds, "" a driveway
	Name   string
	Along  []Way
	Width  float64
	Radius float64 // of the middle line, 0 for corners without a radius
	// Fall is in percent from the first place to the last, negative when it rises; Height that of the surface at the first
	// place, above the finished floor of the ground storey.
	Fall, Height *float64
}

// Way is a place on the middle line.
type Way struct {
	At      string    // a point, or x,y in mm
	Between [2]string // for the first and the last: the two corners where the surface ends, instead of At and Width
	Width   float64   // 0: that of the course; between two places it changes evenly
	Radius  *float64  // nil: that of the course
}

// Laid is what became of a course. Lengths are mm.
type Laid struct {
	ID     string        `json:"id"`
	Length float64       `json:"middle_line_mm"`
	Narrow float64       `json:"smallest_width_mm"`
	Inner  *float64      `json:"smallest_inner_radius_mm,omitempty"` // 0 where it turns without a radius
	Outer  *float64      `json:"smallest_outer_radius_mm,omitempty"`
	Places []CoursePlace `json:"places"`
	Ends   [2]CourseEnd  `json:"ends"` // the first place and the last one
	// Boundary says what the gaps to it rest on, one of the constants below.
	Boundary string   `json:"boundary"`
	Stay     []string `json:"points_that_stay,omitempty"` // of the outline and the fall before, because something stands on them or was measured there
	// Unknown are garages and sheds that have no place yet, and the house when nobody knows its outline: nearby cannot name them.
	Unknown  []string `json:"without_a_place,omitempty"`
	Leftover []string `json:"-"` // points of the outline before that it does not need any more
}

// What is known about the boundary where a course begins or ends.
const (
	BoundaryRecorded = "recorded"
	BoundaryGuessed  = "guessed"   // from an estimate, or its corners rest on one
	BoundaryUnknown  = "not_known" // it is there, but a corner has no place, or two
	BoundaryMissing  = "none"      // nobody has entered one
)

// CoursePlace is one place of the course.
type CoursePlace struct {
	At     string   `json:"at"`
	Here   plane.P2 `json:"x_y"`
	Width  float64  `json:"width_mm"` // square to the way
	Turn   float64  `json:"turns_deg,omitempty"`
	To     string   `json:"to,omitempty"` // left or right
	Middle *float64 `json:"middle_radius_mm,omitempty"`
	Inner  *float64 `json:"inner_radius_mm,omitempty"` // where it is smallest in this bend
	Outer  *float64 `json:"outer_radius_mm,omitempty"`
	// Corner is how far the outer corner of a turn without a radius lies from this place, when that is more than the width.
	Corner float64 `json:"outer_corner_mm,omitempty"`
}

// CourseEnd is one of the two ends and what is there.
type CourseEnd struct {
	Left   string `json:"left"` // point, as seen in the direction of the course
	Right  string `json:"right"`
	Nearby []Met  `json:"nearby"`
}

// Met is the boundary or a building near the end of a course.
type Met struct {
	What    string   `json:"what"` // boundary, house or building
	ID      string   `json:"id,omitempty"`
	Name    string   `json:"name,omitempty"`
	Between []string `json:"between,omitempty"` // two points of the boundary
	// Left and Right are what is missing at the two corners of the end, negative for what lies beyond.
	Planned bool    `json:"planned,omitempty"` // a building that is not there yet
	Guessed bool    `json:"guessed,omitempty"` // its place, or that of a point the course ends at, is assumed: so the gaps are a guess
	Left    float64 `json:"gap_left_mm"`
	Right   float64 `json:"gap_right_mm"`
	Meets   bool    `json:"meets"`
}

// node is a place while the outline is worked out.
type node struct {
	CoursePlace
	at          plane.P2
	station     float64 // of its middle along the course
	turn, r, t  float64 // radians, positive to the left; radius; from the corner to where the bend begins
	ends        [2]string
	left, right plane.P2 // of an end between two points
	id          string   // of the point at this place
}

var coordinates = regexp.MustCompile(`^(-?\d{1,7}(?:\.\d+)?)\s*,\s*(-?\d{1,7}(?:\.\d+)?)$`)

func (c *Change) spot(text string) (at plane.P2, id string, err error) {
	if m := coordinates.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		for i := range at {
			at[i], _ = strconv.ParseFloat(m[i+1], 64)
		}
		return at, "", nil
	}
	if id, err = c.Places.Find(text); err != nil {
		return at, "", err
	}
	at, err = c.placed(id)
	return at, id, err
}

// Lay plans a surface along a course, or gives a planned one another outline.
func (c *Change) Lay(k Course) (*Laid, error) {
	entry, err := c.surface(&k)
	if err != nil {
		return nil, err
	}
	nodes, err := c.nodes(k)
	if err != nil {
		return nil, err
	}
	left, right, err := sides(nodes)
	if err != nil {
		return nil, err
	}
	ring := around(left, right)

	stem := "p-" + strings.TrimPrefix(k.ID, "e-") + "-"
	before := namedIn(entry)
	taken := c.taken(entry)
	var ids []string
	n := 0
	for i, p := range ring {
		id := ""
		for _, e := range []struct {
			node  *node
			which int
			at    int
		}{{nodes[0], 1, 0}, {nodes[len(nodes)-1], 1, len(right) - 1}, {nodes[len(nodes)-1], 0, len(right)}, {nodes[0], 0, len(ring) - 1}} {
			if e.at == i {
				id = e.node.ends[e.which]
			}
		}
		if id == "" {
			id, n = c.worked(taken, func(n int) string { return stem + strconv.Itoa(n) }, n, p, k.ID)
		}
		ids = append(ids, id)
	}
	laid := &Laid{ID: k.ID, Boundary: c.boundaryIs()}
	entry.Set("outline", texts(ids))
	c.model = true
	if err := c.falls(k, entry, nodes, stem, taken); err != nil {
		return nil, err
	}
	now := namedIn(c.element(k.ID))
	for _, id := range before {
		switch {
		case !strings.HasPrefix(id, stem) || slices.Contains(now, id):
		case taken.usable(id):
			laid.Leftover = append(laid.Leftover, id)
		default:
			laid.Stay = append(laid.Stay, id)
		}
	}

	laid.Length = math.Round(nodes[len(nodes)-1].station)
	for i, x := range nodes {
		if laid.Places = append(laid.Places, x.CoursePlace); i == 0 || x.Width < laid.Narrow {
			laid.Narrow = x.Width
		}
		if x.Inner != nil {
			if laid.Inner == nil || *x.Inner < *laid.Inner {
				laid.Inner = x.Inner
			}
		}
		if x.Outer != nil {
			if laid.Outer == nil || *x.Outer < *laid.Outer {
				laid.Outer = x.Outer
			}
		}
	}
	last := len(right) - 1
	laid.Unknown = c.withoutPlace()
	laid.Ends[0] = c.end(nodes[0], ids[len(ids)-1], ids[0], left[0], right[0])
	laid.Ends[1] = c.end(nodes[len(nodes)-1], ids[last+1], ids[last], left[len(left)-1], right[last])
	return laid, nil
}

// namedIn returns the points of the outline and the fall of a surface.
func namedIn(surface *canon.Node) (ids []string) {
	for _, x := range itemsOf(surface, "outline") {
		ids = append(ids, x.Text)
	}
	for _, end := range []string{"from", "to"} {
		if at := surface.Get("grade").Get(end); at != nil && !slices.Contains(ids, at.Text) {
			ids = append(ids, at.Text)
		}
	}
	return ids
}

// surface finds the planned surface with the id, or makes one without an outline.
func (c *Change) surface(k *Course) (*canon.Node, error) {
	k.Kind = strings.TrimPrefix(k.Kind, "site:")
	if k.ID != "" {
		if entry := c.element(k.ID); entry != nil {
			state, kind := entry.Get("state"), entry.Get("type")
			if state == nil || state.Text != string(building.Planned) {
				return nil, fault.New(fault.Exists, k.ID, "this is there already: plan the new surface over it, with an id of its own")
			}
			if own := strings.TrimPrefix(kind.Text, "site:"); !slices.Contains(CourseKinds, own) || k.Kind != "" && k.Kind != own {
				return nil, fault.New(fault.Usage, k.ID, "this is a %s: a course is for a planned %s", kind.Text, strings.Join(CourseKinds, ", "))
			}
			if k.Name != "" {
				entry.Set("name", canon.NewString(k.Name))
			}
			return entry, nil
		}
		if _, category := c.b.Kind(k.ID); category != "" {
			return nil, fault.New(fault.Exists, k.ID, "something else has this id")
		}
	}
	if k.Kind == "" {
		k.Kind = CourseKinds[0]
	}
	if !slices.Contains(CourseKinds, k.Kind) {
		return nil, fault.New(fault.Usage, k.Kind, "a course is for one of %s", strings.Join(CourseKinds, ", "))
	}
	if len([]rune(k.Name)) > maxName {
		return nil, fault.New(fault.Usage, k.Name, "a name has up to %d characters", maxName)
	}
	if k.ID == "" {
		name := k.Name
		if name == "" {
			name = k.Kind
		}
		k.ID = c.free("e-", name)
	}
	entry := &canon.Node{Kind: canon.Map}
	entry.Set("id", canon.NewString(k.ID))
	entry.Set("type", canon.NewString("site:"+k.Kind))
	if k.Name != "" {
		entry.Set("name", canon.NewString(k.Name))
	}
	entry.Set("state", canon.NewString(string(building.Planned)))
	c.append("elements", entry)
	return entry, nil
}

func (c *Change) nodes(k Course) ([]*node, error) {
	if len(k.Along) < 2 || len(k.Along) > mostPlaces {
		return nil, fault.New(fault.Usage, "along", "a course has 2 to %d places, from where it starts to where it ends", mostPlaces)
	}
	var nodes []*node
	for i, w := range k.Along {
		place := fmt.Sprintf("along %d", i+1)
		wrong := func(err error) error {
			if p := fault.All(err); len(p) > 0 {
				return fault.New(p[0].Code, strings.TrimSuffix(place+": "+p[0].Place, ": "), "%s", p[0].Message)
			}
			return err
		}
		x := &node{}
		inside := i > 0 && i < len(k.Along)-1
		if w.Between != [2]string{} {
			if inside || w.At != "" || w.Width != 0 {
				return nil, fault.New(fault.Usage, place, "between is only for the first and the last place, without at and width: the surface ends exactly at these two points")
			}
			for n, name := range w.Between {
				at, id, err := c.spot(name)
				if err != nil {
					return nil, wrong(err)
				}
				if x.ends[n] = id; n == 0 {
					x.left = at
				} else {
					x.right = at
				}
			}
			x.at, x.At = plane.Mid(x.left, x.right), w.Between[0]+" to "+w.Between[1]
		} else {
			at, id, err := c.spot(w.At)
			if err != nil {
				return nil, wrong(err)
			}
			x.at, x.id, x.At = at, id, w.At
			x.Width = w.Width
			if x.Width == 0 {
				x.Width = k.Width
			}
			if !(x.Width >= narrowest && x.Width <= widest) {
				return nil, fault.New(fault.Usage, place, "the width is missing here, or not between 30 cm and 30 m")
			}
		}
		x.Here = x.at.Round()
		if x.r = k.Radius; w.Radius != nil {
			x.r = *w.Radius
		}
		if !(x.r >= 0 && x.r <= widestBend) {
			return nil, fault.New(fault.Usage, place, "a radius is between 0 and 1 km")
		}
		nodes = append(nodes, x)
	}
	for i, x := range nodes[1:] {
		if plane.Dist(nodes[i].at, x.at) < narrowest {
			return nil, fault.New(fault.Usage, fmt.Sprintf("along %d", i+2), "this place lies less than 30 cm from the one before it")
		}
	}
	for i, x := range nodes {
		if x.Width != 0 {
			continue
		}
		way := plane.Unit(nodes[0].at, nodes[1].at)
		if i > 0 {
			way = plane.Unit(nodes[i-1].at, x.at)
		}
		across := x.left.Sub(x.right).Dot(plane.Left(way))
		if across < 0 {
			x.left, x.right, across = x.right, x.left, -across
			x.ends[0], x.ends[1] = x.ends[1], x.ends[0]
		}
		if x.Width = math.Round(across); across < narrowest || across < plane.Dist(x.left, x.right)/2 {
			return nil, fault.New(fault.Usage, fmt.Sprintf("along %d", i+1), "the way runs along these two points and not through between them")
		}
	}
	return nodes, nil
}

// around is the ring between both sides.
func around(left, right plane.Ring) plane.Ring {
	ring := slices.Clone(right)
	for _, p := range slices.Backward(left) {
		ring = append(ring, p)
	}
	return ring
}

// sides are both edges of the surface from its start to its end, or why there can be none.
func sides(nodes []*node) (left, right plane.Ring, err error) {
	if err := bends(nodes); err != nil {
		return nil, nil, err
	}
	if left, right, err = edges(nodes); err != nil {
		return nil, nil, err
	}
	if len(left)+len(right) > mostCorners {
		return nil, nil, fault.New(fault.Usage, "along", "this course needs more than %d corners; plan it in two parts", mostCorners)
	}
	if ring := around(left, right); !ring.Simple() || ring.DoubleArea() <= 0 {
		return nil, nil, fault.New(fault.Usage, "along", "with this width the two edges cross each other: the course runs into itself")
	}
	return left, right, nil
}

// inside is how much of a straight piece a corner without a radius takes up on its inner side: up to where the edges meet,
// and up to where one stands square to the next piece with the whole width.
func (x *node) inside(width float64) float64 {
	if x.turn == 0 || x.r > 0 {
		return 0
	}
	return width / 2 * max(math.Tan(math.Abs(x.turn)/2), math.Abs(math.Sin(x.turn)))
}

func tooClose(i int) error {
	return fault.New(fault.Usage, fmt.Sprintf("along %d", i+1), "with this width there is no room for an edge between this place and the one before: move the two apart, or give the bends a radius")
}

// largest is the greatest radius that no bend may go beyond for all of them to have room, 0 when there is none.
func largest(nodes []*node) float64 {
	capped := func(r float64) []*node {
		all := make([]*node, len(nodes))
		for i, x := range nodes {
			y := *x
			y.r = min(y.r, r)
			y.t = y.r * math.Tan(math.Abs(y.turn)/2)
			all[i] = &y
		}
		return all
	}
	low, high := 0.0, 0.0
	for _, x := range nodes {
		high = max(high, x.r)
	}
	for range 60 {
		middle := (low + high) / 2
		if roomFor(capped(middle)) < 0 {
			low = middle
		} else {
			high = middle
		}
	}
	r := math.Floor(low)
	if r < 1 {
		return 0
	}
	if _, _, err := sides(capped(r)); err != nil { // too small for the width, or its edges have no room
		return 0
	}
	return r
}

// roomFor returns the first piece of the middle line that is shorter than the bends at its ends need, -1 without one.
func roomFor(nodes []*node) int {
	for i := 1; i < len(nodes); i++ {
		if plane.Dist(nodes[i-1].at, nodes[i].at)-nodes[i-1].t-nodes[i].t < -0.5 {
			return i
		}
	}
	return -1
}

// bends works out where every bend begins and ends, and how far along the course each place lies.
func bends(nodes []*node) error {
	arc := func(x *node) float64 { return x.r * math.Abs(x.turn) }
	for i, x := range nodes {
		if i == 0 || i == len(nodes)-1 {
			x.r = 0
			continue
		}
		u, v := plane.Unit(nodes[i-1].at, x.at), plane.Unit(x.at, nodes[i+1].at)
		x.turn = math.Atan2(u.Cross(v), u.Dot(v))
		degrees := math.Abs(x.turn) * 180 / math.Pi
		if degrees < leastTurn {
			x.turn, x.r = 0, 0
			continue
		}
		if degrees > sharpestTurn {
			return fault.New(fault.Usage, fmt.Sprintf("along %d", i+1), "the course turns back here by %.0f degrees; put two places there instead of one", degrees)
		}
		x.t = x.r * math.Tan(math.Abs(x.turn)/2)
		if x.Turn, x.To = plane.R1(degrees), "left"; x.turn < 0 {
			x.To = "right"
		}
	}
	if i := roomFor(nodes); i > 0 {
		if nodes[i-1].t > nodes[i].t {
			i--
		}
		place := fmt.Sprintf("along %d", i+1)
		if r := largest(nodes); r > 0 {
			return fault.New(fault.Usage, place, "a radius of %.0f mm has no room here: a place beside it is too close. With no radius above %.0f mm all bends fit, or move the places apart", nodes[i].r, r)
		}
		return fault.New(fault.Usage, place, "a radius of %.0f mm has no room here: a place beside it is too close, and a smaller radius is too small for this width. Move the places apart, or give 0 for a corner without a radius", nodes[i].r)
	}
	for i := 1; i < len(nodes); i++ {
		a, b := nodes[i-1], nodes[i]
		b.station = a.station + arc(a)/2 + max(plane.Dist(a.at, b.at)-a.t-b.t, 0) + arc(b)/2
	}
	for i := 1; i < len(nodes); i++ {
		a, b := nodes[i-1], nodes[i]
		wide := max(a.Width, b.Width)
		need := a.inside(wide) + b.inside(wide)
		if a.turn*b.turn < 0 { // on the two sides of the surface
			need = max(a.inside(wide), b.inside(wide))
		}
		if plane.Dist(a.at, b.at)-a.t-b.t < need {
			return tooClose(i)
		}
	}
	for i, x := range nodes {
		if x.turn == 0 {
			continue
		}
		if x.r == 0 {
			x.Inner, x.Outer = new(0.0), nil
			continue
		}
		least, most := math.Inf(1), 0.0
		for _, s := range []float64{x.station - arc(x)/2, x.station, x.station + arc(x)/2} {
			w := widthAt(nodes, s)
			least, most = min(least, w), max(most, w)
		}
		if x.r-most/2 < leastInside {
			return fault.New(fault.Usage, fmt.Sprintf("along %d", i+1),
				"the radius counts for the middle line: with a width of %.0f mm it has to be at least %.0f mm, or 0 for a corner without a radius", most, math.Ceil(most/2+leastInside))
		}
		x.Middle, x.Inner, x.Outer = new(math.Round(x.r)), new(math.Round(x.r-most/2)), new(math.Round(x.r+least/2))
	}
	return nil
}

// widthAt is the width at a place along the course; between two places it changes evenly.
func widthAt(nodes []*node, station float64) float64 {
	for i := 1; i < len(nodes); i++ {
		if a, b := nodes[i-1], nodes[i]; station <= b.station || i == len(nodes)-1 {
			f := min(max((station-a.station)/(b.station-a.station), 0), 1)
			return a.Width + f*(b.Width-a.Width)
		}
	}
	return 0
}

// edges are both sides of the surface from its start to its end. Every piece of them has to run the way the middle line
// does; where one runs back, two corners lie too close together for the width.
func edges(nodes []*node) (left, right plane.Ring, err error) {
	sides := [2]plane.Ring{}
	last := len(nodes) - 1
	add := func(i int, way plane.P2, points [2]plane.P2) {
		for n, p := range points {
			ring := sides[n]
			if len(ring) > 0 {
				before := ring[len(ring)-1]
				if plane.Dist(before, p) <= samePlace {
					if i == last && len(ring) > 1 { // the end stays where it is
						ring[len(ring)-1] = p
					}
					continue
				}
				if p.Sub(before).Dot(way) <= 0 && err == nil {
					err = tooClose(i)
				}
			}
			sides[n] = append(ring, p)
		}
	}
	beside := func(at, out plane.P2, width float64) [2]plane.P2 {
		return [2]plane.P2{at.Add(width/2, out), at.Add(-width/2, out)}
	}
	rounded := func(points [2]plane.P2) [2]plane.P2 { return [2]plane.P2{whole(points[0]), whole(points[1])} }
	ends := func(x *node, out plane.P2) [2]plane.P2 {
		if x.left != x.right {
			return [2]plane.P2{x.left, x.right}
		}
		return beside(x.at, out, x.Width)
	}
	half := func(x *node) float64 { return x.r * math.Abs(x.turn) / 2 }
	var from [2]plane.P2 // where the edges of a straight piece begin
	for i, x := range nodes {
		if i == 0 {
			from = ends(x, plane.Left(plane.Unit(x.at, nodes[1].at)))
			add(i, plane.P2{}, rounded(from))
			continue
		}
		way := plane.Unit(nodes[i-1].at, x.at)
		out := plane.Left(way)
		if i == last {
			add(i, way, rounded(ends(x, out)))
			continue
		}
		next := nodes[i+1]
		on := plane.Unit(x.at, next.at)
		if x.r == 0 { // where the edges of both straight pieces meet
			to := beside(x.at, out, x.Width)
			begin := beside(x.at, plane.Left(on), x.Width)
			end := beside(next.at.Add(-next.t, on), plane.Left(on), widthAt(nodes, next.station-half(next)))
			if i+1 == last {
				end = ends(next, plane.Left(on))
			}
			// Where the width changes, that is not where they would meet with the width of this place. The one further
			// out counts, so that the surface is nowhere narrower than it says.
			outwards := turned(out, x.turn/2)
			corner := beside(x.at, outwards, x.Width/math.Cos(x.turn/2))
			for n, far := range []float64{1, -1} {
				p, ok := meet(from[n], to[n], begin[n], end[n])
				if ok && plane.Dist(p, corner[n]) < x.Width && far*p.Sub(corner[n]).Dot(outwards) > 0 {
					corner[n] = p
				}
			}
			outer := corner[0]
			if x.turn > 0 {
				outer = corner[1]
			}
			if away := math.Round(plane.Dist(outer, x.at)); away > x.Width {
				x.Corner = away
			}
			add(i, way, rounded(corner))
			from = begin
			continue
		}
		side := math.Copysign(1, x.turn)
		centre := x.at.Add(-x.t, way).Add(side*x.r, out)
		// an even number, so that a corner lies in the middle, where the width begins to change in another way
		pieces := 2 * math.Ceil(math.Abs(x.turn)/(4*math.Acos(1-min(bendError/(x.r+x.Width/2), 1))))
		for n := 0.0; n <= pieces; n++ {
			outwards := turned(out, x.turn*n/pieces)
			from = beside(centre.Add(-side*x.r, outwards), outwards, widthAt(nodes, x.station+half(x)*(2*n/pieces-1)))
			if n > 0 {
				way = turned(plane.Unit(nodes[i-1].at, x.at), x.turn*(n-0.5)/pieces)
			}
			add(i, way, rounded(from))
		}
	}
	return sides[0], sides[1], err
}

// meet is where the line through a and b meets the one through c and d; ok is false when they are nearly parallel.
func meet(a, b, c, d plane.P2) (p plane.P2, ok bool) {
	u, v := b.Sub(a), d.Sub(c)
	across := u.Cross(v)
	if math.Abs(across) <= 1e-3*plane.Dist(a, b)*plane.Dist(c, d) {
		return p, false
	}
	return a.Add(c.Sub(a).Cross(v)/across, u), true
}

func whole(p plane.P2) plane.P2 { return plane.P2{math.Round(p[0]) + 0, math.Round(p[1]) + 0} }

func turned(v plane.P2, angle float64) plane.P2 {
	sin, cos := math.Sincos(angle)
	return plane.P2{v[0]*cos - v[1]*sin, v[0]*sin + v[1]*cos}
}

// taken is what is known about the points of a building while a course looks for some of its own.
type taken struct {
	points map[string]bool // those of the plot
	other  map[string]bool // ids that something besides the surface and the point itself names
	laid   map[string]bool // a course has worked out their place
	known  func(id string) bool
}

func (c *Change) taken(surface *canon.Node) *taken {
	t := &taken{points: map[string]bool{}, other: map[string]bool{}, laid: map[string]bool{},
		known: func(id string) bool { _, category := c.b.Kind(id); return category != "" }}
	var walk func(*canon.Node)
	walk = func(n *canon.Node) {
		if n == surface {
			return
		}
		if n.Kind == canon.String {
			t.other[n.Text] = true
		}
		for _, x := range n.Items {
			walk(x)
		}
	}
	for i, key := range c.root.Keys {
		if key != "points" {
			walk(c.root.Items[i])
		}
	}
	for _, x := range itemsOf(c.root, "points") {
		t.points[x.Get("id").Text] = true
		for i, key := range x.Keys {
			if key != "id" {
				walk(x.Items[i])
			}
		}
	}
	for _, f := range c.b.Files {
		if f.Path != File {
			walk(f.Root)
		}
	}
	for _, f := range c.b.Found { // these two are not among the files of the model
		for _, s := range f.Spots {
			t.other[s.Point] = true
		}
	}
	for _, e := range c.b.Entries {
		t.other[e.Place] = true
	}
	for _, o := range c.b.Rows() {
		if _, at, is := strings.Cut(o.Target.ID, "/"); is { // the depth of a line at a point
			t.other[at] = true
		}
		for _, id := range o.Mentioned() {
			if o.Kind == observation.Coordinate && strings.HasPrefix(o.Note, computedNote) {
				t.laid[id] = true
			} else {
				t.other[id] = true
			}
		}
	}
	return t
}

// usable reports whether a course may put its point with this id somewhere else: nobody has it yet, or it is there and
// nothing but the place that was worked out is known of it. Whatever stands on a point, and a height that was measured
// there, stay where they are.
func (t *taken) usable(id string) bool {
	if !t.points[id] {
		return !t.known(id)
	}
	return t.laid[id] && !t.other[id]
}

// worked records a place that was worked out, for the first usable of the points id(1), id(2) and so on that comes after
// a number, and adds the point when it is not there yet.
func (c *Change) worked(t *taken, id func(int) string, after int, at plane.P2, of string) (string, int) {
	n := after + 1
	for !t.usable(id(n)) {
		n++
	}
	point := id(n)
	if !t.points[point] {
		t.points[point] = true
		entry := &canon.Node{Kind: canon.Map}
		entry.Set("id", canon.NewString(point))
		entry.Set("kind", canon.NewString("site"))
		c.append("points", entry)
		c.added[point] = true
		c.Places.Name(point, point)
	}
	row := &canon.Node{Kind: canon.Map}
	row.Set("kind", canon.NewString(string(observation.Coordinate)))
	row.Set("at", canon.NewString(point))
	row.Set("value", &canon.Node{Kind: canon.List, Items: []*canon.Node{canon.NewNumber(at[0]), canon.NewNumber(at[1])}})
	row.Set("sigma", canon.NewNumber(courseSigma))
	row.Set("note", canon.NewString(computedNote+of))
	c.signed(row, "assumption", func(o *observation.Observation) bool { return o.Kind == observation.Coordinate && o.At == point })
	return point, n
}

// falls gives the surface its fall from one end to the other. One that is there keeps it, and its ends move along.
func (c *Change) falls(k Course, entry *canon.Node, nodes []*node, stem string, taken *taken) error {
	if k.Fall == nil && k.Height != nil {
		return fault.New(fault.Usage, "height", "a height needs a fall, 0 for a level surface")
	}
	ends := [2]string{}
	first, last := nodes[0], nodes[len(nodes)-1]
	for i, x := range []*node{first, last} {
		if x.id != "" && k.Fall != nil {
			ends[i] = x.id
			continue
		}
		name := stem + [2]string{"from", "to"}[i]
		called := func(n int) string {
			if n == 1 {
				return name
			}
			return name + "-" + strconv.Itoa(n)
		}
		grade, key := entry.Get("grade"), ""
		for _, end := range []string{"from", "to"} {
			if at := grade.Get(end); at != nil && (at.Text == name || strings.HasPrefix(at.Text, name+"-")) {
				key = end
			}
		}
		if k.Fall == nil && key == "" {
			continue
		}
		if ends[i], _ = c.worked(taken, called, 0, whole(x.at), k.ID); k.Fall == nil {
			grade.Set(key, canon.NewString(ends[i]))
		}
	}
	if k.Fall == nil {
		return nil
	}
	fall, height := *k.Fall, k.Height
	if fall < 0 {
		if height != nil { // it counts at the upper end
			height = new(math.Round(*height - fall/100*plane.Dist(first.at, last.at)))
		}
		fall, ends = -fall, [2]string{ends[1], ends[0]}
	}
	_, err := c.Fall(k.ID, ends[0], ends[1], fall, height)
	return err
}

func (c *Change) boundaryIs() string {
	if c.b.Plot == nil || len(c.b.Plot.Boundary) == 0 {
		return BoundaryMissing
	}
	site := c.g.Site
	switch {
	case site == nil || site.Boundary == nil:
		return BoundaryUnknown
	case site.Boundary.Provenance == observation.Assumed || !site.Boundary.Determined:
		return BoundaryGuessed
	}
	return BoundaryRecorded
}

// withoutPlace lists what could stand at an end of the course, but nobody knows where it is.
func (c *Change) withoutPlace() (ids []string) {
	if house, _ := House(c.g); len(house) == 0 {
		ids = append(ids, "house")
	}
	for _, e := range c.b.Plot.Elements {
		placed := c.g.Site != nil && slices.ContainsFunc(c.g.Site.Objects, func(o *geometry.SiteObject) bool { return o.ID == e.ID })
		if e.Type == "site:outbuilding" && e.State != building.Removed && !placed {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// end looks what lies at an end of the course.
func (c *Change) end(place *node, leftID, rightID string, left, right plane.P2) CourseEnd {
	end := CourseEnd{Left: leftID, Right: rightID, Nearby: []Met{}}
	assumed := func(ids ...string) bool {
		return slices.ContainsFunc(c.g.Points, func(p *geometry.Point) bool {
			return slices.Contains(ids, p.ID) && (p.Provenance == observation.Assumed || !p.Determined)
		})
	}
	uncertain := assumed(place.id, place.ends[0], place.ends[1]) // points somebody named; a place in numbers is where it is
	look := func(m Met, ring plane.Ring, within bool) {
		m.Guessed = m.Guessed || uncertain
		gap := func(p plane.P2) float64 {
			_, away := ring.Nearest(p)
			if ring.Contains(p) != within {
				away = -away
			}
			return math.Round(away) + 0
		}
		if m.Left, m.Right = gap(left), gap(right); min(math.Abs(m.Left), math.Abs(m.Right)) <= looksWithin {
			m.Meets = max(math.Abs(m.Left), math.Abs(m.Right)) <= meetsWithin
			end.Nearby = append(end.Nearby, m)
		}
	}
	site := c.g.Site
	if is := c.boundaryIs(); is == BoundaryRecorded || is == BoundaryGuessed {
		ring := plane.PlanRing(site.Boundary.Ring)
		m, middle, least := Met{What: "boundary", Guessed: is == BoundaryGuessed}, plane.Mid(left, right), math.Inf(1)
		for i, p := range ring {
			n := (i + 1) % len(ring)
			if away := plane.SegmentDistance(middle, p, ring[n]); away < least && len(ring) == len(site.Boundary.Points) {
				least, m.Between = away, []string{site.Boundary.Points[i], site.Boundary.Points[n]}
			}
		}
		look(m, ring, true)
	}
	house, corners := House(c.g)
	for _, ring := range house {
		look(Met{What: "house", Guessed: slices.ContainsFunc(corners, func(k Corner) bool { return slices.Contains(ring, k.At) && assumed(k.Point) })}, ring, false)
	}
	if site != nil {
		for _, o := range site.Objects {
			if o.Type == "site:outbuilding" && o.State != building.Removed && len(o.Ring) > 2 {
				m := Met{What: "building", ID: o.ID, Planned: o.State == building.Planned, Guessed: o.Provenance == observation.Assumed || !o.Determined}
				if o.Name != nil {
					m.Name = *o.Name
				}
				look(m, plane.PlanRing(o.Ring), false)
			}
		}
	}
	return end
}
