package survey

// The catalogue of everything that can be measured in a building, derived from its topology.

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	levelLength = 1000.0
	bowed       = 5.0 // walls that leave the straight line by more: ask for the edges of the openings
	helperNote  = "aux:"
)

var beamTypes = map[string]bool{"core:beam": true, "core:boxed_beam": true, "core:joists": true}

// Room is a room as the person measuring walks and sees it.
type Room struct {
	ID, Name, Storey string
	Corners          []string          // clockwise from the top left one; number n is Corners[n-1]
	Marks            map[string]string // point -> corner number, `3a` edge of opening 3, `B1` beam end, `H1` helper
	Boundary         []string          // all points of the ring, clockwise from corner 1
	Positions        map[string]plane.P2
	Items            []*Item
	Beams            []*building.Element
}

// Opening is a numbered window, door or passage.
type Opening struct {
	ID, Type, Name, Storey string
	Number                 int
	Rooms                  []string
	// width, height, sill, thickness, thickness_b; doors between two rooms also cross_a, cross_b
	Items map[string]*Item
	// Outside are the measures for the shutter, where one is there or planned.
	Outside []*Item
}

// Storey is one storey with its rooms in walking order.
type Storey struct {
	ID, Name string
	Rooms    []*Room
	Openings []*Opening
	Items    []*Item // not tied to one room
}

// Catalogue is everything that can be measured.
type Catalogue struct {
	// Derived is what the facts come from; set by Open.
	Derived *geometry.Result
	// FoundIn are the lines that were found in the walls of a room, seen from either side; set by advice.Sheet.
	FoundIn  map[string]FoundInRoom
	Building *building.Building
	Facts    Facts
	Storeys  []*Storey
	Items    map[string]*Item
	Order    []*Item // in the order in which they were asked for
}

// FoundInRoom are found lines by their numbers, and whether there is a drawing of the walls of the room.
type FoundInRoom struct {
	Numbers []int
	Drawn   bool
	Over    []int // seen high up or below the floor in another storey; whether they reach this room nobody can tell
}

// Rooms returns all rooms in walking order.
func (c *Catalogue) Rooms() []*Room {
	var out []*Room
	for _, s := range c.Storeys {
		out = append(out, s.Rooms...)
	}
	return out
}

func pair(a, b string) string {
	if b < a {
		a, b = b, a
	}
	return a + "|" + b
}

// KeyOf is the item an observation answers; empty for observations the sheet does not ask for.
func KeyOf(b *building.Building, o *observation.Observation) string {
	switch o.Kind {
	case observation.Skip, observation.Note:
		if strings.Contains(o.Label, "|") {
			return o.Label
		}
	case observation.Distance:
		return "distance|" + pair(o.From, o.To)
	case observation.ClearHeight:
		return "height|" + o.At
	case observation.Dimension:
		target := o.Target.ID
		if strings.HasPrefix(target, "op-") && (o.Param == "height" || o.Param == "height_left" || o.Param == "height_right") {
			return "opening|" + target + "|height"
		}
		if o.Param == "sill_height" {
			return "opening|" + target + "|sill"
		}
		return "dimension|" + target + "|" + o.Param
	case observation.Thickness:
		if strings.HasPrefix(o.At, "op-") {
			return "opening|" + o.At + "|thickness"
		}
		for _, s := range b.Storeys {
			for _, e := range s.Openings {
				if e.Host != o.Wall {
					continue
				}
				// the second edge of one side lies opposite the second edge of the other
				for _, edges := range [][]string{e.Jambs.Inside, e.Jambs.Outside} {
					if i := slices.Index(edges, o.At); i >= 0 && i < 2 {
						return "opening|" + e.ID + "|" + [2]string{"thickness", "thickness_b"}[i]
					}
				}
			}
		}
		return "thickness|" + o.Wall + "|" + o.At
	case observation.Offset:
		return "bow|" + o.At
	case observation.LevelTransfer:
		if b.Outside(o.From) || b.Outside(o.To) { // people measure these from either end
			return "transfer|" + pair(o.From, o.To)
		}
		return "transfer|" + o.From + "|" + o.To
	case observation.LevelReading:
		if o.Target.Surface != "" {
			return "level|" + o.Target.Room + "|" + o.Target.Surface + "|" + o.From + "|" + o.To
		}
		return "lean|" + o.Target.Wall + "|" + o.Target.Room
	}
	return ""
}

func deref(s *string, or string) string {
	if s == nil || *s == "" {
		return or
	}
	return *s
}

type builder struct {
	ctx         context.Context
	b           *building.Building
	f           Facts
	c           *Catalogue
	measured    map[string][]*observation.Observation
	blocked     map[string][]*observation.Observation
	dimensions  map[string]*observation.Observation // target|param
	lineHeights map[string]bool
	shutters    map[string]*geometry.Shutter
	invented    map[string]bool // points drawn somewhere so that the sketch can show them
}

// NewCatalogue lists what can be measured in a building.
func NewCatalogue(ctx context.Context, b *building.Building, facts Facts) (*Catalogue, error) {
	w := &builder{
		ctx: ctx, b: b, f: facts, c: &Catalogue{Building: b, Facts: facts, Items: map[string]*Item{}},
		measured: map[string][]*observation.Observation{}, blocked: map[string][]*observation.Observation{},
		dimensions: map[string]*observation.Observation{}, lineHeights: map[string]bool{}, invented: map[string]bool{},
		shutters: geometry.Shutters(b),
	}
	halves := map[string]int{}
	for _, o := range b.Observations {
		if key := KeyOf(b, o); key != "" && (o.Kind == observation.Skip || o.Kind == observation.Note) {
			w.blocked[key] = append(w.blocked[key], o)
		} else if key != "" && o.Provenance() == observation.Survey {
			w.measured[key] = append(w.measured[key], o)
		}
		switch o.Kind {
		case observation.Dimension:
			w.dimensions[o.Target.ID+"|"+o.Param] = o
		case observation.HeightBelowLine:
			halves[o.At] |= 1
		case observation.HeightAboveLine:
			halves[o.At] |= 2
		}
	}
	for at, have := range halves { // floor to line plus line to ceiling is a measured room height
		w.lineHeights[at] = have == 3
	}
	for index, spec := range b.Storeys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := w.storey(index, spec); err != nil {
			return nil, err
		}
	}
	return w.c, nil
}

func (w *builder) storey(index int, spec *building.Storey) error {
	order := walkingOrder(w.b, spec)
	storey := &Storey{ID: spec.ID, Name: deref(spec.Name, spec.ID), Openings: numberOpenings(w.b, spec, order)}
	numbers := map[string]int{}
	for _, o := range storey.Openings {
		numbers[o.ID] = o.Number
	}
	for _, r := range order {
		room, err := w.room(spec, r, numbers)
		if err != nil {
			return err
		}
		storey.Rooms = append(storey.Rooms, room)
	}
	for _, o := range storey.Openings {
		w.opening(storey, o)
	}
	for _, o := range storey.Openings {
		w.shutter(storey, o)
	}
	for _, room := range storey.Rooms {
		if err := w.roomItems(spec, room); err != nil {
			return err
		}
	}
	w.storeyItems(index, spec, storey)
	w.c.Storeys = append(w.c.Storeys, storey)
	return nil
}

func wallRooms(b *building.Building, wall string, rank map[string]int) []string {
	var out []string
	if w := b.Wall(wall); w != nil {
		for _, f := range w.Faces {
			if _, ok := rank[f.Room]; ok {
				out = append(out, f.Room)
			}
		}
	}
	return out
}

// walkingOrder goes breadth first through the openings, starting behind an outside door or at the first room.
func walkingOrder(b *building.Building, storey *building.Storey) []*building.Room {
	rooms, rank := map[string]*building.Room{}, map[string]int{}
	for i, r := range storey.Rooms {
		rooms[r.ID], rank[r.ID] = r, i
	}
	links := map[string][]string{}
	var entries []string
	for _, o := range storey.Openings {
		inside := wallRooms(b, o.Host, rank)
		switch {
		case len(inside) == 2 && !strings.Contains(o.Type, "window"):
			links[inside[0]] = append(links[inside[0]], inside[1])
			links[inside[1]] = append(links[inside[1]], inside[0])
		case len(inside) == 1 && strings.Contains(o.Type, "door"):
			entries = append(entries, inside[0])
		}
	}
	for _, r := range storey.Rooms {
		entries = append(entries, r.ID)
	}
	seen := map[string]bool{}
	var out []*building.Room
	for _, start := range entries {
		for queue := []string{start}; len(queue) > 0; {
			here := queue[0]
			queue = queue[1:]
			if !seen[here] && rooms[here] != nil {
				seen[here] = true
				out = append(out, rooms[here])
				queue = append(queue, links[here]...)
			}
		}
	}
	return out
}

// OpeningNumbers are the numbers of windows and doors as a measuring sheet has them, on each storey from 1.
func OpeningNumbers(b *building.Building) map[string]int {
	numbers := map[string]int{}
	for _, s := range b.Storeys {
		for _, o := range numberOpenings(b, s, walkingOrder(b, s)) {
			numbers[o.ID] = o.Number
		}
	}
	return numbers
}

func numberOpenings(b *building.Building, storey *building.Storey, order []*building.Room) []*Opening {
	rank := map[string]int{}
	for i, r := range order {
		rank[r.ID] = i
	}
	type row struct {
		first, n int
		opening  *Opening
	}
	var rows []row
	for n, o := range storey.Openings {
		sides := wallRooms(b, o.Host, rank)
		first := len(rank)
		for _, s := range sides {
			first = min(first, rank[s])
		}
		rows = append(rows, row{first, n, &Opening{
			ID: o.ID, Type: o.Type, Name: deref(o.Name, ""), Storey: storey.ID, Rooms: sides, Items: map[string]*Item{},
		}})
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Or(cmp.Compare(a.first, b.first), cmp.Compare(a.n, b.n)) })
	out := make([]*Opening, len(rows))
	for i, r := range rows {
		r.opening.Number = i + 1
		out[i] = r.opening
	}
	return out
}

func (w *builder) position(p string) (plane.P2, bool) {
	q, ok := w.f.Points[p]
	if !ok || q.X == nil || q.Y == nil {
		return plane.P2{}, false
	}
	return plane.P2{*q.X, *q.Y}, true
}

func (w *builder) determined(points ...string) bool {
	for _, p := range points {
		if !w.f.Points[p].Determined {
			return false
		}
	}
	return true
}

func (w *builder) onWall(p string) bool {
	q := w.b.Point(p)
	return q != nil && len(q.On) > 0
}

func (w *builder) room(storey *building.Storey, spec *building.Room, numbers map[string]int) (*Room, error) {
	ring := slices.Clone(spec.Boundary) // model rings run counter-clockwise, people count clockwise
	slices.Reverse(ring)
	var real []string
	positions := map[string]plane.P2{}
	for _, p := range ring {
		if at, ok := w.position(p); ok {
			positions[p] = at
		}
		if !w.onWall(p) {
			real = append(real, p)
		}
	}
	if len(real) < 3 {
		return nil, fmt.Errorf("room %s: fewer than three corners", spec.ID)
	}
	first := slices.Index(ring, real[0])
	if len(positions) == len(ring) {
		topLeft := plane.P2{math.Inf(1), math.Inf(-1)}
		for _, p := range real {
			topLeft = plane.P2{min(topLeft[0], positions[p][0]), max(topLeft[1], positions[p][1])}
		}
		best := slices.MinFunc(real, func(a, b string) int {
			return cmp.Compare(plane.Dist(positions[a], topLeft), plane.Dist(positions[b], topLeft))
		})
		first = slices.Index(ring, best)
	}
	ring = append(ring[first:], ring[:first]...)
	room := &Room{
		ID: spec.ID, Name: deref(spec.Name, spec.ID), Storey: storey.ID, Boundary: ring, Positions: positions,
		Marks: map[string]string{},
	}
	for _, p := range ring {
		if !w.onWall(p) {
			room.Corners = append(room.Corners, p)
			room.Marks[p] = strconv.Itoa(len(room.Corners))
		}
	}
	seen := map[string]int{}
	for _, p := range ring {
		for _, o := range storey.Openings {
			if slices.Contains(o.Jambs.Inside, p) || slices.Contains(o.Jambs.Outside, p) {
				seen[o.ID]++
				room.Marks[p] = strconv.Itoa(numbers[o.ID]) + string("ab"[min(seen[o.ID], 2)-1])
			}
		}
	}
	w.spread(room)
	return room, nil
}

// spread puts jambs that nobody has measured yet, and therefore sit on one spot, evenly on their side.
func (w *builder) spread(room *Room) {
	var starts []int
	for _, c := range room.Corners {
		starts = append(starts, slices.Index(room.Boundary, c))
	}
	starts = append(starts, len(room.Boundary))
	for i := 0; i+1 < len(starts); i++ {
		a, c := starts[i], starts[i+1]
		side, end := room.Boundary[a:c], room.Boundary[c%len(room.Boundary)]
		from, ok1 := room.Positions[side[0]]
		to, ok2 := room.Positions[end]
		if !ok1 || !ok2 || w.determined(side[1:]...) || apart(room.Positions, side, from, to) {
			continue
		}
		for k, p := range side[1:] {
			room.Positions[p] = from.Add(float64(k+1)/float64(len(side)), to.Sub(from))
			w.invented[p] = true
		}
	}
}

// apart reports whether the points of a side lie one after the other, as a plan places them.
func apart(at map[string]plane.P2, side []string, from, to plane.P2) bool {
	u, last := plane.Unit(from, to), 0.0
	for _, p := range side[1:] {
		q, ok := at[p]
		if !ok || q.Sub(from).Dot(u) < last+5 {
			return false
		}
		last = q.Sub(from).Dot(u)
	}
	return last < to.Sub(from).Dot(u)-5
}

// item returns the item of a key, creating it if this is the first place that asks for it: that place owns it.
func (w *builder) item(i Item) *Item {
	if found := w.c.Items[i.Key]; found != nil {
		return found
	}
	i.Measured, i.Blocked = w.measured[i.Key], w.blocked[i.Key]
	w.c.Items[i.Key] = &i
	w.c.Order = append(w.c.Order, &i)
	return &i
}

func (w *builder) distance(p, q string, i Item) *Item {
	a, ok1 := w.position(p)
	b, ok2 := w.position(q)
	if ok1 && ok2 && w.determined(p, q) {
		expected := plane.Dist(a, b)
		i.Expected, i.ExpectedSigma = &expected, math.Hypot(w.f.Points[p].SigmaXY, w.f.Points[q].SigmaXY)
	} else if ok1 && ok2 && !w.invented[p] && !w.invented[q] && plane.Dist(a, b) >= 50 {
		guess := plane.Dist(a, b)
		i.Guess = &guess
	}
	if i.Instrument == "" {
		i.Instrument = "laser"
	}
	i.Key = "distance|" + pair(p, q)
	i.Template = observation.Observation{Kind: observation.Distance, From: p, To: q}
	return w.item(i)
}

func (w *builder) dimension(target, param string, i Item) *Item {
	if known := w.dimensions[target+"|"+param]; known != nil {
		expected := known.Value.Number()
		i.Expected, i.ExpectedSigma = &expected, known.Sigma
	}
	if i.Instrument == "" {
		i.Instrument = "folding_rule"
	}
	i.Key = "dimension|" + target + "|" + param
	i.Template = observation.Observation{Kind: observation.Dimension, Target: observation.Target{ID: target}, Param: param}
	return w.item(i)
}

// diagonals are a triangulation of the corners, which determines the shape, and then the others inside the room,
// longest first, which check it. The first len(corners)-3 determine.
func (w *builder) diagonals(room *Room) ([][2]int, error) {
	n := len(room.Corners)
	if n <= 4 {
		if n == 4 {
			return [][2]int{{0, 2}, {1, 3}}, nil
		}
		return nil, nil
	}
	ring := make(plane.Ring, 0, n)
	for _, p := range room.Corners {
		if at, ok := room.Positions[p]; ok {
			ring = append(ring, at)
		}
	}
	var fan [][2]int
	for j := 2; j < n-1; j++ {
		fan = append(fan, [2]int{0, j})
	}
	fan = append(fan, [2]int{1, 3})
	if len(ring) != n {
		return fan, nil
	}
	diagonal := func(a, b int) ([2]int, bool) {
		if a > b {
			a, b = b, a
		}
		return [2]int{a, b}, b-a >= 2 && !(a == 0 && b == n-1)
	}
	kit := plane.NewKit(w.ctx)
	var chosen [][2]int
	for _, t := range kit.Triangles(ring) {
		for _, side := range [][2]int{{t[0], t[1]}, {t[1], t[2]}, {t[2], t[0]}} {
			if d, ok := diagonal(side[0], side[1]); ok && !slices.Contains(chosen, d) {
				chosen = append(chosen, d)
			}
		}
	}
	if kit.Err() != nil {
		return fan, w.ctx.Err() // a ring that crosses itself: the measurements will straighten it
	}
	slices.SortFunc(chosen, func(a, b [2]int) int { return slices.Compare(a[:], b[:]) })
	var extra [][2]int
	for a := range n {
		for b := a + 2; b < n; b++ {
			d, ok := diagonal(a, b)
			if ok && !slices.Contains(chosen, d) && covers(ring, ring[a], ring[b], 1) {
				extra = append(extra, d)
			}
		}
	}
	slices.SortStableFunc(extra, func(a, b [2]int) int {
		return cmp.Compare(plane.Dist(ring[b[0]], ring[b[1]]), plane.Dist(ring[a[0]], ring[a[1]]))
	})
	return append(chosen, extra...), nil
}

// sides cuts the ring at its corners; each side holds both its corners.
func sides(room *Room) [][]string {
	var out [][]string
	for _, p := range append(slices.Clone(room.Boundary), room.Boundary[0]) {
		if len(out) > 0 {
			out[len(out)-1] = append(out[len(out)-1], p)
		}
		if slices.Contains(room.Corners, p) {
			out = append(out, []string{p})
		}
	}
	return out[:len(out)-1]
}

func markOr(room *Room, p string) string { return cmp.Or(room.Marks[p], "?") }

func dash(room *Room, p, q string) string { return markOr(room, p) + "–" + markOr(room, q) }

func (w *builder) roomItems(storey *building.Storey, room *Room) error {
	sid, corners := room.Storey, room.Corners
	n := len(corners)
	own := func(i *Item) {
		if i.Room == room.ID && !slices.Contains(room.Items, i) {
			room.Items = append(room.Items, i)
		}
	}
	item := func(group string, priority int, p, q string) *Item {
		return w.distance(p, q, Item{Group: group, Priority: priority, Storey: sid, Label: dash(room, p, q), Room: room.ID})
	}
	for i := range n {
		own(item("side", 1, corners[i], corners[(i+1)%n]))
	}
	diagonals, err := w.diagonals(room)
	if err != nil {
		return err
	}
	for k, d := range diagonals {
		priority := 2
		if k < n-2 { // n-3 determine the shape, one more checks it
			priority = 1
		}
		own(item("diagonal", priority, corners[d[0]], corners[d[1]]))
	}
	widths := map[string]bool{}
	for _, o := range storey.Openings {
		if len(o.Jambs.Inside) == 2 {
			widths[pair(o.Jambs.Inside[0], o.Jambs.Inside[1])] = true
		}
	}
	all := sides(room)
	for _, side := range all {
		segments := len(side) - 1
		if segments < 2 {
			continue
		}
		for k := range segments {
			p, q := side[k], side[k+1]
			if widths[pair(p, q)] {
				continue // asked once, as the width of the opening
			}
			priority := 1
			if strings.TrimRight(room.Marks[p], "ab") == strings.TrimRight(room.Marks[q], "ab") {
				priority = 3
			} else if k == segments-1 {
				priority = 2
			}
			own(item("section", priority, p, q))
		}
		for _, p := range side[1:segments] {
			mark := room.Marks[p]
			if len(room.Positions) == 0 || mark == "" || mark[0] < '0' || mark[0] > '9' {
				continue
			}
			priority := 3
			if w.f.Straightness > bowed {
				priority = 2
			}
			zero := 0.0 // distance from a string between the two corners, positive into the room
			own(w.item(Item{
				Key: "bow|" + p, Group: "bow", Priority: priority, Storey: sid, Instrument: "folding_rule", Label: mark,
				Room: room.ID, Expected: &zero, ExpectedSigma: 30,
				Template: observation.Observation{Kind: observation.Offset, At: p, Chord: []string{side[segments], side[0]}},
			}))
		}
		if segments > 3 { // two openings: without this nobody can tell which of the sections is wrong
			own(item("section", 2, side[0], side[2]))
		}
	}
	if p, q, ok := w.brace(room, all); ok {
		own(item("diagonal", 2, p, q))
	}
	w.helpers(room, own, item)
	for k, p := range corners {
		var expected *float64
		if f := w.f.Points[p]; f.ZFloor != nil && f.ZCeiling != nil {
			height := *f.ZCeiling - *f.ZFloor
			expected = &height
		}
		priority := 2
		if k == 0 {
			priority = 1
		}
		i := w.item(Item{
			Key: "height|" + p, Group: "height", Priority: priority, Storey: sid, Instrument: "laser",
			Label: room.Marks[p], Room: room.ID, Expected: expected, ExpectedSigma: 20,
			Template: observation.Observation{Kind: observation.ClearHeight, At: p},
		})
		i.Known = w.lineHeights[p]
		own(i)
	}
	w.beams(room, own, item)
	w.niches(room, own)
	if !w.f.Floorless[room.ID] {
		lod := 1
		if r := w.b.Room(room.ID); r != nil && r.LOD > 0 {
			lod = r.LOD
		}
		for k := range min(2, n) {
			p, q := corners[k], corners[(k+1)%n]
			priority := 3
			if lod >= 2 {
				priority = 2
			}
			key := "level|" + room.ID + "|floor|"
			i := w.item(Item{
				Key: key + p + "|" + q, Group: "level", Priority: priority, Storey: sid, Instrument: "spirit_level",
				Label: room.Marks[p] + "→" + room.Marks[q], Room: room.ID,
				Template: observation.Observation{Kind: observation.LevelReading, From: p, To: q, Length: levelLength,
					Target: observation.Target{Room: room.ID, Surface: "floor"}},
			})
			if len(i.Measured) == 0 { // a reading taken in the opposite direction answers the same question
				i.Measured = w.measured[key+q+"|"+p]
			}
			own(i)
		}
	}
	return nil
}

// brace is the longest line in sight from the edge of an opening to a corner: it ties the walls to each other.
func (w *builder) brace(room *Room, all [][]string) (string, string, bool) {
	ring := make(plane.Ring, 0, len(room.Corners))
	for _, p := range room.Boundary {
		if _, ok := room.Positions[p]; !ok {
			return "", "", false
		}
	}
	if !w.determined(room.Corners...) {
		return "", "", false
	}
	for _, p := range room.Corners {
		ring = append(ring, room.Positions[p])
	}
	best, from, to := 0.0, "", ""
	for _, side := range all {
		for _, p := range side[1 : len(side)-1] {
			if room.Marks[p] == "" || !w.determined(p) {
				continue
			}
			for _, q := range room.Corners {
				a, c := room.Positions[p], room.Positions[q]
				if q != side[0] && q != side[len(side)-1] && covers(ring, a, c, 1) {
					// of equally long lines the last by name, so that the choice does not depend on the order
					d := math.Round(plane.Dist(a, c))
					if cmp.Or(cmp.Compare(d, best), strings.Compare(p, from), strings.Compare(q, to)) > 0 {
						best, from, to = d, p, q
					}
				}
			}
		}
	}
	return from, to, from != ""
}

// helpers are marks on a wall, set because a corner or a diagonal cannot be reached (`nosquare point add`).
func (w *builder) helpers(room *Room, own func(*Item), item func(string, int, string, string) *Item) {
	number := 0
	for _, point := range w.b.Points {
		to, aux := strings.CutPrefix(point.Note, helperNote)
		if point.Kind != "reference" || !aux || len(point.On) != 2 ||
			!slices.Contains(room.Corners, point.On[0]) || !slices.Contains(room.Corners, point.On[1]) {
			continue
		}
		number++
		mark := "H" + strconv.Itoa(number)
		room.Marks[point.ID] = mark
		if at, ok := w.position(point.ID); ok {
			room.Positions[point.ID] = at
		}
		own(item("section", 1, point.On[0], point.ID))
		if room.Marks[to] != "" {
			own(item("diagonal", 1, point.ID, to))
		}
	}
}

func (w *builder) beams(room *Room, own func(*Item), item func(string, int, string, string) *Item) {
	sid := room.Storey
	for _, e := range w.b.Elements {
		if e.Room != room.ID || !beamTypes[e.Type] {
			continue
		}
		room.Beams = append(room.Beams, e)
		name := deref(e.Name, e.ID)
		own(w.dimension(e.ID, "underside",
			Item{Group: "underside", Priority: 1, Storey: sid, Label: name, Instrument: "laser", Room: room.ID}))
		params := [][2]string{{"width", "beam_size"}, {"height", "beam_size"}}
		if e.Type == "core:joists" {
			params = append(params, [2]string{"spacing", "spacing"})
		}
		for _, p := range params {
			own(w.dimension(e.ID, p[0], Item{Group: p[1], Priority: 2, Storey: sid, Label: name, Room: room.ID}))
		}
		for _, p := range e.Run {
			point := w.b.Point(p)
			if point == nil {
				continue
			}
			i := slices.IndexFunc(point.On, func(c string) bool { return slices.Contains(room.Corners, c) })
			if i < 0 {
				continue
			}
			if room.Marks[p] == "" {
				room.Marks[p] = "B" + strconv.Itoa(len(room.Beams))
			}
			if at, ok := w.position(p); ok {
				room.Positions[p] = at
			}
			own(item("section", 2, point.On[i], p))
		}
	}
}

// stairwells asks, on the storey a stair arrives at, for the hole in its floor: with the height through it, this ties
// the two storeys together and gives the thickness of the slab.
func (w *builder) stairwells(index int, storey *Storey, add func(*Item)) {
	for _, e := range w.b.Elements {
		if e.To != storey.ID || len(e.Flights) == 0 {
			continue
		}
		name := deref(e.Name, e.ID)
		if from := w.b.StoreyIndex(e.From); from >= 0 && from < index {
			add(w.item(Item{
				Key: "transfer|" + e.From + "|" + storey.ID, Group: "storey", Priority: 1, Storey: e.From,
				Instrument: "laser", Label: "↑", Expected: known(w.f.StoreyHeight, e.From), ExpectedSigma: 50,
				Template: observation.Observation{Kind: observation.LevelTransfer, From: e.From, To: storey.ID},
			}))
		}
		add(w.dimension(storey.ID, "slab_thickness", Item{Group: "slab", Priority: 1, Storey: storey.ID, Label: name}))
		for _, p := range []struct {
			param    string
			priority int
		}{{"opening_length", 1}, {"opening_width", 1}, {"width", 1}, {"opening_to_wall_a", 2}, {"opening_to_wall_b", 2}} {
			add(w.dimension(e.ID, p.param, Item{Group: "stair", Priority: p.priority, Storey: storey.ID, Label: name}))
		}
	}
}

// niches asks every number of a recess or a roof window: where it starts, how wide, high and deep it is and where its
// lower edge is.
func (w *builder) niches(room *Room, own func(*Item)) {
	for _, e := range w.b.Elements {
		group := map[string]string{geometry.NicheType: "niche", geometry.RoofWindowType: "roof_window"}[e.Type]
		if group == "" || e.Placement == nil || e.Placement.Host.Room != room.ID {
			continue
		}
		wall := make([]string, len(e.Placement.Host.Edge))
		for i, p := range e.Placement.Host.Edge {
			wall[i] = room.Marks[p]
		}
		name := strings.Join(wall, "-")
		if e.Name != nil {
			name = *e.Name + " " + name
		}
		for _, p := range []string{"offset", "width", "height", "depth", "sill_height"} {
			if group == "roof_window" && p == "depth" {
				continue
			}
			label := name
			if p == "offset" {
				label = room.Marks[e.Placement.Anchor] + " (" + name + ")"
			}
			own(w.dimension(e.ID, p, Item{Group: group, Priority: 1, Storey: room.Storey, Label: label, Room: room.ID}))
		}
	}
}

func known(values map[string]float64, key string) *float64 {
	if v, ok := values[key]; ok {
		return &v
	}
	return nil
}

func (w *builder) opening(storey *Storey, o *Opening) {
	spec := w.b.Opening(o.ID)
	if spec == nil || len(spec.Jambs.Inside) != 2 {
		return
	}
	sid, label, window := storey.ID, strconv.Itoa(o.Number), strings.Contains(o.Type, "window")
	inside, outside := spec.Jambs.Inside, spec.Jambs.Outside
	o.Items["width"] = w.distance(inside[0], inside[1],
		Item{Group: "width", Priority: 1, Storey: sid, Label: label, Instrument: "folding_rule", Opening: o.ID})
	reference := cmp.Or(spec.Reference, "finished")
	if reference == "finished" {
		reference = "reveal"
	}
	sill := 3
	if window {
		sill = 1
	}
	for _, d := range []struct {
		name, group, param string
		priority           int
		expected           *float64
	}{
		{"height", "opening_height", "height", 1, known(w.f.OpeningHeight, o.ID)},
		{"sill", "sill", "sill_height", sill, known(w.f.Sill, o.ID)},
	} {
		o.Items[d.name] = w.item(Item{
			Key: "opening|" + o.ID + "|" + d.name, Group: d.group, Priority: d.priority, Storey: sid,
			Instrument: "folding_rule", Label: label, Opening: o.ID, Expected: d.expected, ExpectedSigma: 30,
			Template: observation.Observation{Kind: observation.Dimension, Target: observation.Target{ID: o.ID},
				Param: d.param, Reference: reference},
		})
	}
	marks := map[string]string{}
	for _, r := range storey.Rooms {
		if r.Marks[inside[0]] != "" {
			marks = r.Marks
			break
		}
	}
	first, second := cmp.Or(marks[inside[0]], label), cmp.Or(marks[inside[1]], label)
	other := 1 // the wall thickness at both jambs: what a door needs to tie its two rooms
	if window {
		other = 2
	}
	for _, t := range []struct {
		name, at, mark string
		priority       int
	}{{"thickness", o.ID, first, 1}, {"thickness_b", inside[1], second, other}} {
		o.Items[t.name] = w.item(Item{
			Key: "opening|" + o.ID + "|" + t.name, Group: "thickness", Priority: t.priority, Storey: sid,
			Instrument: "folding_rule", Label: t.mark, Opening: o.ID, Expected: known(w.f.Thickness, spec.Host),
			ExpectedSigma: 40,
			Template:      observation.Observation{Kind: observation.Thickness, Wall: spec.Host, At: t.at, Reference: "finished"},
		})
	}
	if joinsRooms(w.b, spec) {
		// the two sides of a wall are tied to each other here and nowhere else: this is what joins the rooms
		for _, c := range []struct{ name, from, to, mark string }{
			{"cross_a", inside[0], outside[1], first}, {"cross_b", inside[1], outside[0], second},
		} {
			o.Items[c.name] = w.distance(c.from, c.to, Item{Group: "cross", Priority: 1, Storey: sid,
				Label: c.mark + "–" + c.mark, Instrument: "folding_rule", Opening: o.ID})
		}
	}
}

// The measures for a shutter are asked by themselves: nothing about the shape of the rooms depends on them.
const (
	groupShutterOpening = "shutter_opening"
	groupShutterSpace   = "shutter_space"
	groupShutterBox     = "shutter_box"
)

func shutterGroup(param string) string {
	switch {
	case strings.HasPrefix(param, "outside_"):
		return groupShutterOpening
	case strings.HasPrefix(param, "shutter_box_"):
		return groupShutterBox
	}
	return groupShutterSpace
}

// ShutterBounds are the smallest and the largest value in mm that one of geometry.ShutterMeasures can sensibly have.
func ShutterBounds(param string) (low, high float64) {
	if param == "shutter_box_width" { // as wide as the opening, not as high as a box
		param = "outside_"
	}
	bounds := ranges[shutterGroup(param)]
	return bounds[0], bounds[1]
}

// ForShutter reports whether a value is only for a shutter outside a window.
func (i *Item) ForShutter() bool {
	return i.Group == groupShutterOpening || i.Group == groupShutterSpace || i.Group == groupShutterBox
}

// shutter asks for what is needed at a window that is to get a shutter, and for nothing at the others: whoever lives with
// one keeps the sheet they know, and measures its box on the page of the shutters if they want to.
func (w *builder) shutter(storey *Storey, o *Opening) {
	s := w.shutters[o.ID]
	if s == nil || s.State != building.Planned {
		return
	}
	for _, param := range s.Wanted() {
		i := w.dimension(o.ID, param, Item{Group: shutterGroup(param), Priority: 2, Storey: storey.ID, Label: strconv.Itoa(o.Number), Opening: o.ID})
		if known := s.Rows[param]; known != nil { // the same number as everywhere else
			value := known.Value.Number()
			i.Expected, i.ExpectedSigma = &value, known.Sigma
			if i.Measured = nil; known.Provenance() == observation.Survey {
				i.Measured = []*observation.Observation{known}
			}
		}
		o.Outside = append(o.Outside, i)
	}
}

// joinsRooms reports whether an opening has two edges on each side, one side in each of two rooms' rings.
func joinsRooms(b *building.Building, o *building.Opening) bool {
	wall := b.Wall(o.Host)
	if wall == nil || len(o.Jambs.Inside) != 2 || len(o.Jambs.Outside) != 2 {
		return false
	}
	var sides [][]string
	for _, f := range wall.Faces {
		room := b.Room(f.Room)
		if room == nil {
			continue
		}
		for _, jambs := range [][]string{o.Jambs.Inside, o.Jambs.Outside} {
			if slices.Contains(room.Boundary, jambs[0]) && slices.Contains(room.Boundary, jambs[1]) {
				sides = append(sides, jambs)
			}
		}
	}
	return len(sides) == 2 && !slices.Contains(sides[0], sides[1][0]) && !slices.Contains(sides[0], sides[1][1])
}

func (w *builder) storeyItems(index int, spec *building.Storey, storey *Storey) {
	sid := storey.ID
	add := func(i *Item) { storey.Items = append(storey.Items, i) }
	w.stairwells(index, storey, add)
	if index+1 < len(w.b.Storeys) {
		upper := w.b.Storeys[index+1].ID
		add(w.item(Item{
			Key: "transfer|" + sid + "|" + upper, Group: "storey", Priority: 1, Storey: sid, Instrument: "laser",
			Label: "↑", Expected: known(w.f.StoreyHeight, sid), ExpectedSigma: 50,
			Template: observation.Observation{Kind: observation.LevelTransfer, From: sid, To: upper},
		}))
	}
	for _, o := range storey.Openings {
		s := w.b.Opening(o.ID)
		if strings.Contains(o.Type, "window") || s == nil || len(s.Jambs.Outside) == 0 || len(s.Jambs.Inside) == 0 {
			continue
		}
		p, q := s.Jambs.Inside[0], s.Jambs.Outside[0]
		add(w.item(Item{
			Key: "transfer|" + p + "|" + q, Group: "step", Priority: 2, Storey: sid, Instrument: "folding_rule",
			Label: strconv.Itoa(o.Number), Opening: o.ID,
			Template: observation.Observation{Kind: observation.LevelTransfer, From: p, To: q},
		}))
	}
	if ring := spec.Outline; index == 0 {
		for k := range ring {
			label := fmt.Sprintf("A%d–A%d", k+1, (k+1)%len(ring)+1)
			add(w.distance(ring[k], ring[(k+1)%len(ring)], Item{Group: "side", Priority: 3, Storey: sid, Label: label}))
		}
	}
	rooms := map[string]*Room{}
	for _, r := range storey.Rooms {
		rooms[r.ID] = r
	}
	for _, wall := range spec.Walls {
		face := slices.IndexFunc(wall.Faces, func(f building.Face) bool { return rooms[f.Room] != nil })
		if face < 0 || !slices.ContainsFunc(wall.Faces, func(f building.Face) bool { return f.Outline != "" }) ||
			len(wall.Faces[face].Edge) != 2 {
			continue
		}
		f := wall.Faces[face]
		room := rooms[f.Room]
		add(w.item(Item{
			Key: "lean|" + wall.ID + "|" + room.ID, Group: "lean", Priority: 3, Storey: sid, Instrument: "spirit_level",
			Label: room.Name + " " + dash(room, f.Edge[1], f.Edge[0]),
			Template: observation.Observation{Kind: observation.LevelReading, Length: levelLength,
				Target: observation.Target{Wall: wall.ID, Room: room.ID}},
		}))
	}
}

// UnlinkedDoors are the openings between two rooms that the model gives no edges on the far side. Without them
// neither the second wall face nor the crosswise distances can be asked for, and nothing ties the two rooms.
func (c *Catalogue) UnlinkedDoors() []*Opening {
	var out []*Opening
	for _, s := range c.Storeys {
		for _, o := range s.Openings {
			spec := c.Building.Opening(o.ID)
			if len(o.Rooms) == 2 && !strings.Contains(o.Type, "window") && spec != nil && len(spec.Jambs.Outside) != 2 {
				out = append(out, o)
			}
		}
	}
	return out
}

// UnplacedRooms have corners that nothing puts anywhere, not even roughly.
func (c *Catalogue) UnplacedRooms() []*Room {
	var out []*Room
	for _, r := range c.Rooms() {
		if slices.ContainsFunc(r.Corners, func(p string) bool { _, ok := r.Positions[p]; return !ok }) {
			out = append(out, r)
		}
	}
	return out
}
