package plot

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// What a plot on a slope needs: heights at the corners of the house, walls and banks between two levels, and areas with a
// fall. All of it goes through points and heights that are measured like any other.

const (
	farthest = 20_000.0 // mm between the top and the foot of a wall or bank, and between their heights
	leastRun = 20.0     // mm in plan, closer lines cannot be told apart
	maxFall  = 100.0    // percent
)

// Ground records how far the ground lies below the floor of the ground storey, at a point of the plot or at an outer
// corner of the house. There it may differ from corner to corner; the house stays level.
func (c *Change) Ground(name string, below furniture.Measure) (string, error) {
	id, err := c.Places.Find(name)
	if err != nil {
		return "", err
	}
	if !c.Outside(id) && !c.b.GroundCorner(id) {
		return "", fault.New(fault.Usage, name, "the ground can be measured at points of the plot and at outer corners of the house")
	}
	if !(math.Abs(below.Value) <= farthest) {
		return "", fault.New(fault.Usage, name, "a height is at most 20 m above or below the floor")
	}
	c.Level(id, GroundStorey(c.b), below)
	return id, nil
}

// GroundAt returns what was recorded about the height of the ground at a point, from the floor of the ground storey.
func GroundAt(b *building.Building, id string) *observation.Observation {
	storey := GroundStorey(b)
	for _, o := range slices.Backward(b.Rows()) {
		if o.Kind == observation.LevelTransfer && (o.From == id && o.To == storey || o.To == id && o.From == storey) {
			return o
		}
	}
	return nil
}

// A Step is a garden wall or a bank between two levels, as somebody measures it: its upper edge goes from one point to
// another, and at both its foot lies so far beside and so far below.
type Step struct {
	Kind, Name string // wall or bank
	From, To   string // points, the ends of the upper edge
	Left       bool   // the lower ground is to the left when looking from From to To
	Away       furniture.Measure
	Down       [2]furniture.Measure // at From and To
	Planned    bool
}

// Step adds a wall or bank with two new points for its foot.
func (c *Change) Step(s Step) (string, error) {
	kind := map[string]string{"wall": "site:garden_wall", "bank": "site:bank"}[s.Kind]
	if kind == "" {
		return "", fault.New(fault.Usage, s.Kind, "a step in the ground is a wall or a bank")
	}
	ends, err := c.find([]string{s.From, s.To})
	if err != nil {
		return "", err
	}
	if ends[0] == ends[1] {
		return "", fault.New(fault.Usage, s.From, "a wall or bank goes from one point to another")
	}
	if !(s.Away.Value >= leastRun && s.Away.Value <= farthest) {
		return "", fault.New(fault.Usage, "", "the foot lies between 2 cm and 20 m beside the upper edge, measured level")
	}
	name := s.Name
	if name == "" {
		name = s.Kind
	}
	var foot []string
	for i, down := range s.Down {
		if !(down.Value > 0 && down.Value <= farthest) {
			return "", fault.New(fault.Usage, "", "the foot lies up to 20 m below the upper edge, and never above it")
		}
		id, _, err := c.Point(c.unnamed(c.Places.Label(ends[i])+"u"), "", nil)
		if err != nil {
			return "", err
		}
		left := s.Away
		if s.Left == (i == 1) { // seen from the other end the sides are swapped
			left.Value = -left.Value
		}
		c.Beside(id, ends[i], ends[1-i], &furniture.Measure{}, left)
		c.Level(id, ends[i], down)
		foot = append(foot, id)
	}
	entry := &canon.Node{Kind: canon.Map}
	id := c.free("e-", name)
	entry.Set("id", canon.NewString(id))
	entry.Set("type", canon.NewString(kind))
	if s.Name != "" {
		if len([]rune(s.Name)) > maxName {
			return "", fault.New(fault.Usage, s.Name, "a name has up to %d characters", maxName)
		}
		entry.Set("name", canon.NewString(s.Name))
	}
	entry.Set("line", texts(ends))
	entry.Set("foot", texts(foot))
	if s.Planned {
		entry.Set("state", canon.NewString(string(building.Planned)))
	}
	c.append("elements", entry)
	return id, nil
}

// unnamed is a name that no point has yet.
func (c *Change) unnamed(name string) string {
	if n := []rune(name); len(n) > maxName-4 {
		name = string(n[:maxName-4])
	}
	for n, stem := 2, name; ; n++ {
		if _, taken := c.Places.names[strings.ToLower(name)]; !taken {
			return name
		}
		name = stem + strconv.Itoa(n)
	}
}

// Foot says where the lower edge of a wall or bank runs, over points that are there.
func (c *Change) Foot(element string, points []string) error {
	ids, err := c.find(points)
	if err != nil {
		return err
	}
	entry := c.element(element)
	if entry == nil || entry.Get("line") == nil || len(ids) < 2 {
		return fault.New(fault.Usage, element, "only a garden wall or a bank has a foot: an open line of two points or more beside its line")
	}
	entry.Set("foot", texts(ids))
	c.model = true
	return nil
}

// Property writes a property of an element.
func (c *Change) Property(element, key string, value *canon.Node) {
	entry := c.element(element)
	if entry.Get("props") == nil {
		entry.Set("props", &canon.Node{Kind: canon.Map})
	}
	entry.Get("props").Set(key, value)
	c.model = true
}

func (c *Change) element(id string) *canon.Node {
	if list := c.root.Get("elements"); list != nil {
		for _, x := range list.Items {
			if x.Get("id").Text == id {
				return x
			}
		}
	}
	return nil
}

// Fall plans a surface that falls from one point to another. An area that is there keeps its surface, and a planned one
// with the same outline is added; one that is planned gets the fall itself. height is that of the new surface at from,
// above the floor of the ground storey; nil: the ground there stays as high as it was measured.
func (c *Change) Fall(area, from, to string, percent float64, height *float64) (string, error) {
	entry := c.element(area)
	if entry == nil {
		return "", fault.New(fault.Ref, area, "no such element on the plot")
	}
	ends, err := c.find([]string{from, to})
	if err != nil {
		return "", err
	}
	if ends[0] == ends[1] {
		return "", fault.New(fault.Usage, from, "a surface falls from one point to another")
	}
	if !(percent >= 0 && percent <= maxFall) {
		return "", fault.New(fault.Usage, area, "a fall is between 0 and 100 percent")
	}
	if height != nil && !(math.Abs(*height) <= farthest) {
		return "", fault.New(fault.Usage, area, "a height is at most 20 m above or below the floor")
	}
	grade := &canon.Node{Kind: canon.Map}
	grade.Set("from", canon.NewString(ends[0]))
	grade.Set("to", canon.NewString(ends[1]))
	grade.Set("fall", canon.NewNumber(percent))
	if height != nil {
		grade.Set("height", canon.NewNumber(*height))
	}
	if state := entry.Get("state"); state == nil || state.Text != string(building.Planned) {
		planned := &canon.Node{Kind: canon.Map}
		id := c.free("e-", area[min(2, len(area)):]+"-planned")
		planned.Set("id", canon.NewString(id))
		for _, key := range []string{"type", "name", "names", "outline"} {
			if v := entry.Get(key); v != nil {
				planned.Set(key, v)
			}
		}
		planned.Set("state", canon.NewString(string(building.Planned)))
		c.append("elements", planned)
		area, entry = id, planned
	}
	entry.Set("grade", grade)
	c.model = true
	return area, nil
}

// Built says that a planned surface or planned steps are there since a day. Heights and depths measured before count from
// the ground that was there then. What stood on the same points is removed. A planned shaft needs no day, because it moves
// no ground. measured says when something was measured there on that very day, before or after the work, "" when nobody has
// said it.
func (c *Change) Built(id, day, measured string) error {
	if c.IsShaft(id) {
		return c.builtShaft(c.b.Node(id))
	}
	entry := c.element(id)
	steps := entry != nil && entry.Get("type") != nil && entry.Get("type").Text == geometry.StepsType
	if entry == nil || entry.Get("grade") == nil && !steps || entry.Get("state") == nil || entry.Get("state").Text != string(building.Planned) {
		return fault.New(fault.Usage, id, "no such planned surface with a fall, and no such planned steps")
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return fault.New(fault.Usage, day, "a day is written like 2026-01-31")
	}
	if day > c.origin.Date { // depths would count from a surface that nobody has laid yet
		return fault.New(fault.Usage, day, "this day is still to come: say so when it is there")
	}
	if at := c.measuredOn(id, day); at != "" {
		switch measured {
		case AfterWork: // from this day on everything counts from the new ground
		case BeforeWork: // what was measured on this day counts from the old one, so the new one begins with the next
			next, _ := time.Parse(time.DateOnly, day)
			if day = next.AddDate(0, 0, 1).Format(time.DateOnly); day > c.origin.Date {
				return fault.New(fault.Usage, day, "something was measured here today, at %s, before the work. So the new ground counts from tomorrow on: say then that it is built, and measure the new ground after that", at)
			}
		default:
			return fault.New(fault.Usage, day, "something was measured here on this day, at %s. Say whether that was before or after the work, because depths count from it. If some of it was before and some after, go back to the version before the later values, say that it is built, and enter them again", at)
		}
	}
	entry.Set("state", canon.NewString(string(building.Existing)))
	if steps {
		c.Property(id, geometry.StepsSince, canon.NewString(day))
	} else {
		entry.Get("grade").Set("since", canon.NewString(day))
	}
	points := func(x *canon.Node) []string {
		var ids []string
		for _, p := range x.Get("outline").Items {
			ids = append(ids, p.Text)
		}
		return ids
	}
	same := slices.Equal[[]string]
	if steps {
		same = samePoints // the lower edge may have become the upper one
	}
	for _, x := range c.root.Get("elements").Items {
		state := x.Get("state")
		if x != entry && x.Get("outline") != nil && (state == nil || state.Text == string(building.Existing)) &&
			x.Get("type").Text == entry.Get("type").Text && same(points(x), points(entry)) {
			x.Set("state", canon.NewString(string(building.Removed)))
		}
	}
	c.model = true
	return nil
}

// When something was measured on the day on which the ground was changed.
const (
	BeforeWork = "before"
	AfterWork  = "after"
)

// CheckSince refuses a day for steps that are there already when it is still to come, or when something was measured there
// on it.
func CheckSince(b *building.Building, g *geometry.Geometry, id, day, today string) error {
	e := b.Element(id)
	if day == "" || b.Plot == nil || e == nil || e.Type != geometry.StepsType {
		return nil
	}
	if day > today {
		return fault.New(fault.Usage, day, "this day is still to come: say so when it is there")
	}
	c, err := Begin(b, g, furniture.Origin{Date: today})
	if err != nil {
		return err
	}
	if at := c.measuredOn(id, day); at != "" {
		return fault.New(fault.Usage, day, "something was measured here at this time, at %s, and depths count from it. If that was before the work, enter the day after it. If it was after the work, enter new steps on the same points as planned, and mark those as built", at)
	}
	return nil
}

// measuredOn names a point within an area at which a height or a depth was measured on a day, "" when there is none.
func (c *Change) measuredOn(area, day string) string {
	at := map[string]geometry.Point2{}
	for _, p := range c.g.Points {
		if p.X != nil && p.Y != nil {
			at[p.ID] = geometry.Point2{*p.X, *p.Y}
		}
	}
	var ring plane.Ring
	for _, p := range c.b.Element(area).Outline {
		if q, ok := at[p]; ok {
			ring = append(ring, q)
		}
	}
	if len(ring) < 3 {
		return ""
	}
	below := map[string]string{} // the point there that something lies or stands at
	for _, p := range c.g.Points {
		if q, ok := at[p.ID]; ok {
			if _, away := ring.Nearest(q); away < 10 || ring.Contains(q) {
				below[p.ID] = p.ID
			}
		}
	}
	for _, s := range c.b.Systems {
		for _, n := range s.Nodes {
			if n.Placement != nil && below[n.Placement.Host.Point] != "" {
				below[n.ID] = n.Placement.Host.Point
			}
		}
		for _, x := range s.Segments {
			for _, port := range []string{x.From, x.To} { // a line may begin or end there
				node, _, _ := strings.Cut(port, "/")
				if below[node] != "" {
					below[x.ID] = below[node]
				}
			}
			for _, v := range x.Route {
				if below[v.Via] != "" {
					below[x.ID] = v.Via
				}
			}
		}
	}
	for _, e := range c.b.Plot.Elements {
		for _, p := range e.Line {
			if below[p] != "" {
				below[e.ID] = p
			}
		}
	}
	for _, o := range c.b.Rows() {
		if !strings.HasPrefix(o.Time, day) {
			continue
		}
		var about []string
		switch {
		case o.Kind == observation.LevelTransfer:
			about = []string{o.From, o.To}
		case o.Kind == observation.Dimension && (o.Param == "depth" || o.Param == "height_above_ground"):
			about = []string{o.Target.ID}
			if _, point, along := strings.Cut(o.Target.ID, "/"); along {
				about = []string{point}
			}
		}
		for _, id := range about {
			if p := below[id]; p != "" {
				return c.Places.Label(p)
			}
		}
	}
	return ""
}

// Drop takes a planned surface away again, and a wall, a bank, steps or a shaft also when it was entered as one that is
// there. Such a one stays in the model, marked as a mistake: so the heights of its foot are not taken for those of the ground, and
// nothing remains unknown because of it. One that stood there and is gone only has the state removed.
func (c *Change) Drop(id string) error {
	if n := c.b.Node(id); n != nil && n.Type == geometry.ChamberType && n.State != building.Removed {
		return c.dropShaft(n)
	}
	list, entry := c.root.Get("elements"), c.element(id)
	if entry == nil {
		return fault.New(fault.Usage, id, "only walls, banks, steps, shafts and what is planned can be taken away here")
	}
	state, kind := "", ""
	if s := entry.Get("state"); s != nil {
		state = s.Text
	}
	if t := entry.Get("type"); t != nil {
		kind = t.Text
	}
	if (entry.Get("foot") != nil || kind == geometry.BankType || kind == geometry.StepsType) && state != string(building.Removed) {
		entry.Set("state", canon.NewString(string(building.Removed)))
		c.Property(id, "site.mistake", yesNo(true))
		return nil
	}
	if state != string(building.Planned) {
		return fault.New(fault.Usage, id, "only walls, banks, steps, shafts and what is planned can be taken away here")
	}
	list.Items = slices.DeleteFunc(list.Items, func(x *canon.Node) bool { return x.Get("id").Text == id })
	c.model = true
	return nil
}

// LevelWall records that the ground is as high on one side of a garden wall as on the other, or takes that back.
func (c *Change) LevelWall(id string, level bool) error {
	entry := c.element(id)
	if entry == nil || entry.Get("type") == nil || entry.Get("type").Text != geometry.WallType || entry.Get("foot") != nil {
		return fault.New(fault.Usage, id, "only a garden wall without a foot can have the same ground on both sides")
	}
	c.Property(id, "site.level", yesNo(level))
	return nil
}

func yesNo(v bool) *canon.Node { return &canon.Node{Kind: canon.Bool, Text: strconv.FormatBool(v)} }

// NewGround tells on which days the ground at a point was changed by a new surface or new steps, "" for a day that nobody
// knows. What was measured before such a day says nothing about the ground of today.
func NewGround(b *building.Building, g *geometry.Geometry) func(point string) []string {
	at := map[string]geometry.Point2{}
	for _, p := range g.Points {
		if p.X != nil && p.Y != nil {
			at[p.ID] = geometry.Point2{*p.X, *p.Y}
		}
	}
	type changed struct {
		ring plane.Ring
		day  string
	}
	var all []changed
	if b.Plot != nil {
		for _, e := range b.Plot.Elements {
			day, is := geometry.NewGroundSince(e)
			if !is {
				continue
			}
			var ring plane.Ring
			for _, p := range e.Outline {
				if q, ok := at[p]; ok {
					ring = append(ring, q)
				}
			}
			if len(ring) > 2 {
				all = append(all, changed{ring, day})
			}
		}
	}
	return func(point string) (days []string) {
		place, ok := at[point]
		if !ok {
			return nil
		}
		for _, x := range all {
			if _, away := x.ring.Nearest(place); away < 10 || x.ring.Contains(place) {
				days = append(days, x.day)
			}
		}
		return days
	}
}

// relaid reports whether the ground at a point was changed between a measurement and today. The height from before still
// says where the lines under it lie, so a new one does not replace it.
func (c *Change) relaid(id string, old *observation.Observation) bool {
	return slices.ContainsFunc(NewGround(c.b, c.g)(id), func(day string) bool {
		return day != "" && c.origin.Date >= day && geometry.MeasuredBefore(old.Time, day)
	})
}
