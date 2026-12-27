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
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	mostPlaces   = 50
	mostCorners  = 400    // of the outline
	leastWidth   = 300.0  // mm
	widest       = 30_000 // mm
	leastInside  = 100.0  // mm, radius of the inner edge
	widestBend   = 1e6    // mm
	sharpestTurn = 150.0  // degrees; beyond it the outer corner of a bend without a radius lies too far out
	leastTurn    = 0.5    // degrees, less is straight on
	bendError    = 25.0   // mm between a bend and the straight pieces it is made of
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
	ID       string        `json:"id"`
	Length   float64       `json:"middle_line_mm"`
	Narrow   float64       `json:"smallest_width_mm"`
	Inner    *float64      `json:"smallest_inner_radius_mm,omitempty"` // 0 where it turns without a radius
	Outer    *float64      `json:"smallest_outer_radius_mm,omitempty"`
	Places   []CoursePlace `json:"places"`
	Ends     [2]CourseEnd  `json:"ends"` // the first place and the last one
	Leftover []string      `json:"-"`    // points of the outline before that it does not need any more
}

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
}

// CourseEnd is one of the two ends and what is there.
type CourseEnd struct {
	Left   string `json:"left"` // point, as seen in the direction of the course
	Right  string `json:"right"`
	Nearby []Met  `json:"nearby"`
}

// Met is the boundary or a building near the end of a course.
type Met struct {
	What    string    `json:"what"` // boundary, house or building
	ID      string    `json:"id,omitempty"`
	Name    string    `json:"name,omitempty"`
	Between [2]string `json:"between,omitzero"` // points of the boundary
	// Left and Right are what is missing at the two corners of the end, negative for what lies beyond.
	Left  float64 `json:"gap_left_mm"`
	Right float64 `json:"gap_right_mm"`
	Meets bool    `json:"meets"`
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
	if err := bends(nodes); err != nil {
		return nil, err
	}
	left, right := edges(nodes)
	if len(left)+len(right) > mostCorners {
		return nil, fault.New(fault.Usage, "along", "this course needs more than %d corners; plan it in two parts", mostCorners)
	}
	ring := slices.Clone(right)
	for _, p := range slices.Backward(left) {
		ring = append(ring, p)
	}
	if !ring.Simple() || ring.DoubleArea() <= 0 {
		return nil, fault.New(fault.Usage, "along", "with this width the two edges cross each other: two places lie too close together for it, or the course runs into itself")
	}

	stem := "p-" + strings.TrimPrefix(k.ID, "e-") + "-"
	before := itemsOf(entry, "outline")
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
			id, n = c.worked(func(n int) string { return stem + strconv.Itoa(n) }, n, p, k.ID)
		}
		ids = append(ids, id)
	}
	laid := &Laid{ID: k.ID}
	for _, x := range before {
		if _, ours := c.usable(x.Text); ours && strings.HasPrefix(x.Text, stem) && !slices.Contains(ids, x.Text) {
			laid.Leftover = append(laid.Leftover, x.Text)
		}
	}
	entry.Set("outline", texts(ids))
	c.model = true
	if err := c.falls(k, entry, nodes, stem); err != nil {
		return nil, err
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
	laid.Ends[0] = c.end(ids[len(ids)-1], ids[0], left[0], right[0])
	laid.Ends[1] = c.end(ids[last+1], ids[last], left[len(left)-1], right[last])
	return laid, nil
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
			if !(x.Width >= leastWidth && x.Width <= widest) {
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
		if plane.Dist(nodes[i].at, x.at) < leastWidth {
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
		if x.Width = math.Round(across); across < leastWidth || across < plane.Dist(x.left, x.right)/2 {
			return nil, fault.New(fault.Usage, fmt.Sprintf("along %d", i+1), "the way runs along these two points and not through between them")
		}
	}
	return nodes, nil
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
	for i := 1; i < len(nodes); i++ {
		a, b := nodes[i-1], nodes[i]
		straight := plane.Dist(a.at, b.at) - a.t - b.t
		if straight < 0 {
			tight := b
			if a.t > b.t {
				tight = a
			}
			k := slices.Index(nodes, tight)
			room := plane.Dist(a.at, b.at)
			if a.t > 0 && b.t > 0 {
				room /= 2
			}
			return fault.New(fault.Usage, fmt.Sprintf("along %d", k+1),
				"a radius of %.0f mm has no room here: the next place is too close for it. %.0f mm would fit, or move the places apart",
				tight.r, math.Floor(room/math.Tan(math.Abs(tight.turn)/2)))
		}
		b.station = a.station + arc(a)/2 + max(straight, 0) + arc(b)/2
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

// edges are both sides of the surface from its start to its end.
func edges(nodes []*node) (left, right plane.Ring) {
	add := func(at, out plane.P2, half float64) {
		left, right = append(left, whole(at.Add(half, out))), append(right, whole(at.Add(-half, out)))
	}
	for i, x := range nodes {
		if x.left != x.right {
			left, right = append(left, x.left), append(right, x.right)
			continue
		}
		if i == 0 {
			add(x.at, plane.Left(plane.Unit(x.at, nodes[1].at)), x.Width/2)
			continue
		}
		out := plane.Left(plane.Unit(nodes[i-1].at, x.at))
		if x.r == 0 {
			// where the edges of both pieces meet
			add(x.at, turned(out, x.turn/2), x.Width/2/math.Cos(x.turn/2))
			continue
		}
		side := math.Copysign(1, x.turn)
		start := x.at.Add(-x.t, plane.Unit(nodes[i-1].at, x.at))
		centre := start.Add(side*x.r, out)
		reach := x.r + x.Width/2
		pieces := max(2, math.Ceil(math.Abs(x.turn)/(2*math.Acos(1-min(bendError/reach, 1)))))
		for n := 0.0; n <= pieces; n++ {
			outwards := turned(out, x.turn*n/pieces)
			add(centre.Add(-side*x.r, outwards), outwards, widthAt(nodes, x.station+x.r*math.Abs(x.turn)*(n/pieces-0.5))/2)
		}
	}
	return left, right
}

func whole(p plane.P2) plane.P2 { return plane.P2{math.Round(p[0]) + 0, math.Round(p[1]) + 0} }

func turned(v plane.P2, angle float64) plane.P2 {
	sin, cos := math.Sincos(angle)
	return plane.P2{v[0]*cos - v[1]*sin, v[0]*sin + v[1]*cos}
}

// usable reports whether a course may put its point with this id somewhere else: nobody has it yet, or it is there and
// nothing but the place that was worked out is known of it. A height that was measured there stays where it is.
func (c *Change) usable(id string) (there, usable bool) {
	for _, x := range itemsOf(c.root, "points") {
		there = there || x.Get("id").Text == id
	}
	if !there {
		_, category := c.b.Kind(id)
		return false, category == ""
	}
	for _, o := range c.b.Rows() {
		if !slices.Contains(o.Mentioned(), id) {
			continue
		}
		if o.Kind != observation.Coordinate || !strings.HasPrefix(o.Note, computedNote) {
			return true, false
		}
		usable = true
	}
	return true, usable
}

// worked records a place that was worked out, for the first usable of the points id(1), id(2) and so on that comes after
// a number, and adds the point when it is not there yet.
func (c *Change) worked(id func(int) string, after int, at plane.P2, of string) (string, int) {
	n := after + 1
	there, usable := c.usable(id(n))
	for ; !usable; there, usable = c.usable(id(n)) {
		n++
	}
	point := id(n)
	if !there {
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
func (c *Change) falls(k Course, entry *canon.Node, nodes []*node, stem string) error {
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
		if ends[i], _ = c.worked(called, 0, whole(x.at), k.ID); k.Fall == nil {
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

// end looks what lies at an end of the course.
func (c *Change) end(leftID, rightID string, left, right plane.P2) CourseEnd {
	end := CourseEnd{Left: leftID, Right: rightID, Nearby: []Met{}}
	look := func(m Met, ring plane.Ring, within bool) {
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
	if site != nil && site.Boundary != nil {
		ring := plane.PlanRing(site.Boundary.Ring)
		m, middle, least := Met{What: "boundary"}, plane.Mid(left, right), math.Inf(1)
		for i, p := range ring {
			n := (i + 1) % len(ring)
			if away := plane.SegmentDistance(middle, p, ring[n]); away < least && len(ring) == len(site.Boundary.Points) {
				least, m.Between = away, [2]string{site.Boundary.Points[i], site.Boundary.Points[n]}
			}
		}
		look(m, ring, true)
	}
	house, _ := House(c.g)
	for _, ring := range house {
		look(Met{What: "house"}, ring, false)
	}
	if site != nil {
		for _, o := range site.Objects {
			if o.Type == "site:outbuilding" && o.State != building.Removed && len(o.Ring) > 2 {
				m := Met{What: "building", ID: o.ID}
				if o.Name != nil {
					m.Name = *o.Name
				}
				look(m, plane.PlanRing(o.Ring), false)
			}
		}
	}
	return end
}
