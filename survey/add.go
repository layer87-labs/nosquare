package survey

// Helper marks on a wall, for places where a corner or a diagonal cannot be reached, and things standing against
// a wall. Both change the model and add the observations that place them.

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
)

const fixturesPath = "model/elements/fixtures.yaml"

func (c *Catalogue) room(id string) (*Room, error) {
	for _, r := range c.Rooms() {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, fault.New(fault.Ref, "--room", "no room %q", id)
}

func corner(r *Room, mark string) (string, error) {
	var found []string
	for p, m := range r.Marks {
		if strings.EqualFold(m, mark) {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		return "", fault.New(fault.Ref, r.ID, "%s has no point %q", r.Name, mark)
	}
	return found[0], nil
}

func freeID(b *building.Building, stem string) string {
	for n := 1; ; n++ {
		id := stem + "-" + strconv.Itoa(n)
		if b.Owner(id) == "" && b.Point(id) == nil && b.Element(id) == nil {
			return id
		}
	}
}

// file returns a copy of a model file that can be changed, comments kept.
func file(b *building.Building, match func(path string, root *canon.Node) bool) (string, *canon.Node, error) {
	for _, f := range b.Files {
		if match(f.Path, f.Root) {
			copied, err := canon.ParseYAML(f.Root.YAML(), f.Path)
			return f.Path, copied, err
		}
	}
	return "", nil, nil
}

func strs(values ...string) *canon.Node {
	list := &canon.Node{Kind: canon.List}
	for _, v := range values {
		list.Items = append(list.Items, canon.NewString(v))
	}
	return list
}

// change writes one model file and then adds observations; when the building no longer loads or refuses them, the
// file is put back.
func change(ctx context.Context, store building.Store, b *building.Building, path string, content []byte, date string,
	rows []*canon.Node) (err error) {
	var before []byte
	if slices.ContainsFunc(b.Files, func(f building.File) bool { return f.Path == path }) {
		if before, err = building.ReadFile(ctx, store, path, building.DefaultLimits.FileBytes); err != nil {
			return err
		}
	} else {
		before = []byte("elements: []\n")
	}
	if err := store.Write(ctx, path, content); err != nil {
		return fault.Wrap(fault.IO, path, err)
	}
	after, err := building.Load(ctx, store, building.Limits{})
	if err == nil {
		_, err = after.Add(ctx, store, date+"-sheet", rows, building.AddOptions{Confirmed: true})
	}
	if err != nil {
		if restore := store.Write(ctx, path, before); restore != nil {
			return fault.Wrap(fault.IO, path, restore)
		}
	}
	return err
}

// Mark is a helper point that was added.
type Mark struct {
	Point   string   `json:"point"`
	Measure []string `json:"measure,omitempty"` // the diagonal that replaces the blocked one
}

// AddPoint sets a mark on the wall from the first corner towards the second, distance mm from the first.
func (c *Catalogue) AddPoint(ctx context.Context, store building.Store, roomID string, wall [2]string, distance float64,
	to, date string) (*Mark, error) {
	if err := CheckDate(date); err != nil {
		return nil, err
	}
	room, err := c.room(roomID)
	if err != nil {
		return nil, err
	}
	a, err := corner(room, wall[0])
	if err != nil {
		return nil, err
	}
	z, err := corner(room, wall[1])
	if err != nil {
		return nil, err
	}
	note, target := helperNote, ""
	if to != "" {
		if target, err = corner(room, to); err != nil {
			return nil, err
		}
		note += target
	}
	b := c.Building
	id := freeID(b, "p-"+strings.TrimPrefix(room.ID, "r-")+"-mark")
	path, root, err := file(b, func(_ string, root *canon.Node) bool {
		s := root.Get("storey")
		return s != nil && s.Get("id") != nil && s.Get("id").Text == room.Storey
	})
	if err != nil || root == nil || root.Get("points") == nil {
		return nil, fault.New(fault.Ref, room.Storey, "no file of this storey with points: %v", err)
	}
	point := newRow()
	point.text("id", id)
	point.text("kind", "reference")
	point.Set("on", strs(a, z))
	point.text("note", note)
	points := root.Get("points")
	points.Items = append(points.Items, point.Node)

	laser := 3.0
	if i, ok := b.Config.Instruments["laser"]; ok {
		laser = i.Sigma
	}
	obs := newRow()
	obs.text("kind", "distance")
	obs.text("from", a)
	obs.text("to", id)
	obs.number("value", distance)
	obs.number("sigma", laser)
	obs.text("instrument", "laser")
	obs.text("source", "survey")
	obs.text("time", date)
	if err := change(ctx, store, b, path, root.YAML(), date, []*canon.Node{obs.Node}); err != nil {
		return nil, err
	}
	out := &Mark{Point: id}
	if target != "" {
		out.Measure = []string{id, target}
	}
	return out, nil
}

// NewFixture is a thing to add; lengths are mm.
type NewFixture struct {
	Room, Type, Name       string
	Wall                   [2]string
	Corner, Edge           string
	Distance, Width, Depth float64
	Height                 float64 // 0: the height of the room
	Sill                   float64 // niche and roof window: floor to its lower edge
	Assumed                bool
	Evidence, Date         string
}

// Added is the element that was created.
type Added struct {
	Element string  `json:"element"`
	Along   float64 `json:"along_mm"`
	Assumed bool    `json:"assumed"`
}

// AddFixture writes the element to model/elements/fixtures.yaml and its position and size as observations.
func (c *Catalogue) AddFixture(ctx context.Context, store building.Store, f NewFixture) (*Added, error) {
	if err := CheckDate(f.Date); err != nil {
		return nil, err
	}
	room, err := c.room(f.Room)
	if err != nil {
		return nil, err
	}
	var ends [2]string
	for i, mark := range f.Wall {
		if ends[i], err = corner(room, mark); err != nil {
			return nil, err
		}
	}
	anchor, err := corner(room, f.Corner)
	if err != nil {
		return nil, err
	}
	if anchor != ends[0] && anchor != ends[1] || f.Edge != "near" && f.Edge != "far" {
		return nil, fault.New(fault.Ref, room.ID, "the corner is one end of the wall, and the edge is near or far")
	}
	niche, window := f.Type == geometry.NicheType, f.Type == geometry.RoofWindowType
	if window && !(f.Width > 0 && f.Height > 0 && f.Sill > 0 && f.Distance >= 0) {
		return nil, fault.New(fault.Usage, "", "a roof window needs its width, its height up the slope and the sill, all positive")
	}
	if !window && !(f.Width > 0 && f.Depth > 0 && f.Distance >= 0) {
		return nil, fault.New(fault.Usage, "", "width and depth must be positive, the distance not negative")
	}
	along := f.Distance + f.Width/2
	if f.Edge == "far" {
		along = f.Distance - f.Width/2
	}
	height := f.Height
	if niche && !(height > 0 && f.Sill >= 0) {
		return nil, fault.New(fault.Usage, "", "a niche needs its height, and the sill is not negative")
	}
	if height == 0 {
		height = 2400
		if p := c.Facts.Points[anchor]; p.ZFloor != nil && p.ZCeiling != nil {
			height = *p.ZCeiling - *p.ZFloor
		}
	}
	_, name, ok := strings.Cut(f.Type, ":")
	if !ok || name == "" {
		return nil, fault.New(fault.Usage, "--type", "%q is not a type like core:chimney", f.Type)
	}
	b := c.Building
	id := freeID(b, "e-"+strings.ReplaceAll(name, "_", "-"))
	_, root, err := file(b, func(path string, _ *canon.Node) bool { return path == fixturesPath })
	if err != nil {
		return nil, err
	}
	if root == nil {
		root = &canon.Node{Kind: canon.Map}
		root.Set("elements", &canon.Node{Kind: canon.List})
	}
	if root.Get("elements") == nil {
		root.Set("elements", &canon.Node{Kind: canon.List})
	}
	host, placement, entry := newRow(), newRow(), newRow()
	host.text("room", room.ID)
	host.Set("edge", strs(ends[0], ends[1]))
	placement.Set("host", host.Node)
	placement.text("anchor", anchor)
	entry.text("id", id)
	entry.text("type", f.Type)
	entry.text("name", f.Name)
	entry.Set("placement", placement.Node)
	elements := root.Get("elements")
	elements.Items = append(elements.Items, entry.Node)

	source, sigma := "survey", 10.0
	if f.Assumed {
		source, sigma = "assumption", 100
	}
	common := func(r row) *canon.Node {
		r.number("sigma", sigma)
		r.text("instrument", "folding_rule")
		r.text("source", source)
		r.text("evidence", f.Evidence)
		r.text("time", f.Date)
		return r.Node
	}
	position := newRow()
	position.text("kind", string(observation.Position))
	position.text("target", id)
	position.number("along", along)
	position.number("height", f.Sill)
	position.number("depth", 0)
	rows := []*canon.Node{common(position)}
	for _, d := range []struct {
		param string
		value float64
	}{{"width", f.Width}, {"depth", f.Depth}, {"height", height}} {
		if window && d.param == "depth" {
			continue
		}
		r := newRow()
		r.text("kind", string(observation.Dimension))
		r.text("target", id)
		r.text("param", d.param)
		r.number("value", d.value)
		rows = append(rows, common(r))
	}
	if niche || window { // asked again as such, so that the sheet can correct each on its own
		for _, d := range []struct {
			param string
			value float64
		}{{"sill_height", f.Sill}, {"offset", along - f.Width/2}} {
			r := newRow()
			r.text("kind", string(observation.Dimension))
			r.text("target", id)
			r.text("param", d.param)
			r.number("value", d.value)
			rows = append(rows, common(r))
		}
	}
	if err := change(ctx, store, b, fixturesPath, root.YAML(), f.Date, rows); err != nil {
		return nil, err
	}
	return &Added{Element: id, Along: along, Assumed: f.Assumed}, nil
}
