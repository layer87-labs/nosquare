package plot

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/internal/visible"
	"github.com/layer87-labs/nosquare/observation"
)

// Steps outside and inspection shafts, entered on points that are there.

// StepsCount is the property that says how many steps there are.
const StepsCount = "site.steps"

const maxSteps = 100 // as in the registry

// Stairs are steps outside between two edges, each from one point to another.
type Stairs struct {
	Name      string
	Low, High [2]string
	Count     *float64 // nil: nobody has counted them
	Planned   bool
}

// Stairs adds steps outside. The two points of the upper edge may come in either order.
func (c *Change) Stairs(s Stairs) (string, error) {
	ids, err := c.find([]string{s.Low[0], s.Low[1], s.High[0], s.High[1]})
	if err != nil {
		return "", err
	}
	ring := make(plane.Ring, len(ids))
	for i, id := range ids {
		if !c.Outside(id) || slices.Contains(ids[:i], id) {
			return "", fault.New(fault.Usage, id, "steps need four different points of the plot: two at the lower edge and two at the upper one")
		}
		if ring[i], err = c.placeOf(id); err != nil {
			return "", err
		}
	}
	if ring.Crossing() {
		ids[2], ids[3], ring[2], ring[3] = ids[3], ids[2], ring[3], ring[2]
	}
	if ring.Crossing() || math.Abs(ring.DoubleArea()) < 2*100*100 {
		return "", fault.New(fault.Usage, s.Low[0], "these four points give no steps: the edges cross, or all lie in one line")
	}
	state := building.State("")
	if s.Planned {
		state = building.Planned
	}
	id, err := c.Element("steps", s.Name, ids, false, state, nil)
	if err != nil || s.Count == nil {
		return id, err
	}
	return id, c.count(id, *s.Count)
}

// samePoints reports whether two outlines have the same points, in whatever order.
func samePoints(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(p string) bool { return !slices.Contains(b, p) })
}

// stepsAt refuses a second flight of steps on the same points, in whatever order they come. A planned one may replace one
// that is there.
func (c *Change) stepsAt(ids []string, planned bool) error {
	if c.b.Plot == nil {
		return nil
	}
	for _, e := range c.b.Plot.Elements {
		if e.Type == geometry.StepsType && e.State != building.Removed && samePoints(e.Outline, ids) {
			if err := alreadyThere(e.Named, e.ID, e.State, planned); err != nil {
				return err
			}
		}
	}
	return nil
}

// alreadyThere refuses what would be counted twice. Only a planned one may stand beside one that is there: when it is
// built, the other is removed.
func alreadyThere(n building.Named, id string, state building.State, planned bool) error {
	if n.Name != nil && *n.Name != "" {
		id = *n.Name
	}
	id = visible.Text(id, "")
	switch {
	case state == building.Planned:
		return fault.New(fault.Usage, "", "at this place \"%s\" is planned already. Say that it is built when it is there, or take it back", id)
	case planned:
		return nil
	}
	return fault.New(fault.Usage, "", "at this place there is \"%s\" already. Change that one, or take it back if it was entered by mistake. If a new one will replace it, enter the new one as planned", id)
}

// Count records how many steps there are.
func (c *Change) Count(id string, n float64) error {
	if e := c.b.Element(id); e == nil || e.Type != geometry.StepsType || e.State == building.Removed {
		return fault.New(fault.Usage, id, "there are no such steps outside")
	}
	return c.count(id, n)
}

func (c *Change) count(id string, n float64) error {
	if !(n >= 1 && n <= maxSteps) || n != math.Floor(n) {
		return fault.New(fault.Usage, "", "steps are counted in whole numbers from 1 to %d", maxSteps)
	}
	row := &canon.Node{Kind: canon.Map}
	row.Set("kind", canon.NewString(string(observation.Property)))
	row.Set("target", canon.NewString(id))
	row.Set("param", canon.NewString(StepsCount))
	row.Set("value", canon.NewNumber(n))
	c.signed(row, c.origin.Source, func(o *observation.Observation) bool {
		return o.Kind == observation.Property && o.Target.ID == id && o.Param == StepsCount
	})
	return nil
}

// placeOf is where a point of the building lies.
func (c *Change) placeOf(id string) (plane.P2, error) {
	i := slices.IndexFunc(c.g.Points, func(p *geometry.Point) bool { return p.ID == id && p.X != nil && p.Y != nil })
	if i < 0 {
		return plane.P2{}, fault.New(fault.Usage, c.Places.Label(id), "this point has no place yet: measure it first")
	}
	return plane.P2{*c.g.Points[i].X, *c.g.Points[i].Y}, nil
}

// A Shaft is an inspection shaft on a point of the plot.
type Shaft struct {
	Water, Name, At string             // Water: waste, rain, or any when nobody knows or both run through it
	Above           *furniture.Measure // of its cover above the ground around it, negative below; nil: not measured
	Planned         bool
}

// shaftSystems are the systems for shafts whose pipes nobody has entered, by what runs through them.
var shaftSystems = map[string]struct{ kind, name, german string }{
	"waste": {"plumb:waste_water", "Inspection shafts, waste water", "Kontrollschächte Abwasser"},
	"rain":  {"plumb:rain_water", "Inspection shafts, rain water", "Kontrollschächte Regenwasser"},
	"any":   {"plumb:drainage", "Inspection shafts", "Kontrollschächte"},
}

// Shaft adds an inspection shaft. It gets into a system for such shafts, without a source and without lines.
func (c *Change) Shaft(s Shaft) (string, error) {
	system, ok := shaftSystems[s.Water]
	if !ok {
		return "", fault.New(fault.Usage, s.Water, "say what runs through the shaft: waste water, rain water, or that nobody knows")
	}
	if len([]rune(s.Name)) > maxName {
		return "", fault.New(fault.Usage, s.Name, "a name has up to %d characters", maxName)
	}
	at, err := c.Places.Find(s.At)
	if err != nil {
		return "", err
	}
	if !c.Outside(at) {
		return "", fault.New(fault.Usage, s.At, "a shaft stands on a point of the plot")
	}
	if _, err := c.placeOf(at); err != nil {
		return "", err
	}
	for _, x := range c.b.Systems {
		for _, n := range x.Nodes {
			if n.Type == geometry.ChamberType && n.State != building.Removed && n.Placement != nil && n.Placement.Host.Point == at {
				if err := alreadyThere(n.Named, n.ID, n.State, s.Planned); err != nil {
					return "", err
				}
			}
		}
	}
	nodes, err := c.shafts("shafts-"+s.Water, system.kind, system.name, system.german)
	if err != nil {
		return "", err
	}
	name := s.Name
	if name == "" {
		name = "shaft"
	}
	id := c.free("n-", name)
	values := map[string]any{
		"id": id, "type": geometry.ChamberType, "placement": map[string]any{"host": map[string]any{"point": at}},
		"ports": []any{map[string]any{"id": "in", "role": "in"}, map[string]any{"id": "out", "role": "out"}},
	}
	if s.Name != "" {
		values["name"] = s.Name
	}
	if s.Planned {
		values["state"] = string(building.Planned)
	}
	node, err := canon.FromValue(values)
	if err != nil {
		return "", err
	}
	nodes.Items = append(nodes.Items, node)
	if s.Above != nil {
		return id, c.cover(id, *s.Above)
	}
	return id, nil
}

// shafts returns the nodes of the system for shafts, which is made when it is not there.
func (c *Change) shafts(stem, kind, name, german string) (*canon.Node, error) {
	for n := 1; ; n++ {
		if n > 1 {
			stem = strings.TrimSuffix(stem, "-"+strconv.Itoa(n-1)) + "-" + strconv.Itoa(n)
		}
		file := "model/systems/" + stem + ".yaml"
		found, err := c.file(file)
		if err != nil {
			return nil, err
		}
		if found == nil {
			root, err := canon.FromValue(map[string]any{"system": map[string]any{"id": c.free("sys-", stem), "type": kind, "name": name, "names": map[string]any{"de": german}},
				"nodes": []any{}, "segments": []any{}})
			if err != nil {
				return nil, err
			}
			found = &other{path: file, root: root}
		}
		system, nodes := found.root.Get("system"), found.root.Get("nodes")
		if system == nil || system.Get("type") == nil || system.Get("type").Text != kind || system.Get("source") != nil || nodes == nil || nodes.Kind != canon.List {
			continue // somebody else's file of the same name
		}
		c.use(found)
		return nodes, nil
	}
}

// other is a file besides that of the plot that changes.
type other struct {
	path   string
	root   *canon.Node
	before []byte // what is written when the building refuses the change; nil: there was no such file
	lines  []byte // a file of measurements as it becomes, in place of root
}

func (o *other) bytes() []byte {
	if o.root == nil {
		return o.lines
	}
	return o.root.YAML()
}

// file reads another file of the model; what use does not get stays untouched. It is nil when there is none.
func (c *Change) file(path string) (*other, error) {
	for _, o := range c.others {
		if o.path == path {
			return o, nil
		}
	}
	for _, f := range c.b.Files {
		if f.Path == path {
			before := f.Root.YAML()
			root, err := canon.ParseYAML(before, path)
			return &other{path: path, root: root, before: before}, err
		}
	}
	return nil, nil
}

func (c *Change) use(o *other) {
	if !slices.Contains(c.others, o) {
		c.others = append(c.others, o)
	}
}

// Cover records how far the cover of a shaft lies above the ground around it, or below with a minus.
func (c *Change) Cover(id string, above furniture.Measure) error {
	if n := c.b.Node(id); n == nil || n.Type != geometry.ChamberType || n.State == building.Removed {
		return fault.New(fault.Usage, id, "there is no such inspection shaft")
	}
	return c.cover(id, above)
}

func (c *Change) cover(id string, above furniture.Measure) error {
	const most = 2000.0
	if !(math.Abs(above.Value) <= most) {
		return fault.New(fault.Usage, id, "a cover lies at most 2 m above or below the ground")
	}
	// The same may have been said as how deep the shaft lies. That would go before, so it is replaced.
	about := map[string]bool{}
	for _, o := range c.b.Rows() {
		if o.Kind == observation.Dimension && o.Target.ID == id && (o.Param == "depth" || o.Param == "height_above_ground") {
			about[o.Param] = true
		}
	}
	if len(about) > 1 {
		return fault.New(fault.Usage, id, "the height of this cover is recorded in two ways; change it with edit_model or in the files")
	}
	c.row(observation.Dimension, above, sizeSigma, func(r *canon.Node) {
		r.Set("target", canon.NewString(id))
		r.Set("param", canon.NewString("height_above_ground"))
	}, func(o *observation.Observation) bool { return o.Target.ID == id && about[o.Param] })
	return nil
}

// Connected reports whether a line ends at a node, or its system starts there.
func Connected(b *building.Building, id string) bool {
	for _, s := range b.Systems {
		if s.Source != nil && *s.Source == id {
			return true
		}
		for _, g := range s.Segments {
			for _, end := range []string{g.From, g.To} {
				if node, _, _ := strings.Cut(end, "/"); node == id {
					return true
				}
			}
		}
	}
	return false
}

// dropShaft marks a shaft as entered by mistake, as Drop does with a wall. With lines at it, it was there.
func (c *Change) dropShaft(n *building.Node) error {
	if Connected(c.b, n.ID) {
		return fault.New(fault.Usage, n.ID, "lines end at this shaft; take them away first")
	}
	x, err := c.node(n.ID)
	if err != nil {
		return err
	}
	x.Set("state", canon.NewString(string(building.Removed)))
	if x.Get("props") == nil {
		x.Set("props", &canon.Node{Kind: canon.Map})
	}
	x.Get("props").Set("site.mistake", yesNo(true))
	return nil
}

// IsShaft reports whether an object of the building is an inspection shaft.
func (c *Change) IsShaft(id string) bool {
	n := c.b.Node(id)
	return n != nil && n.Type == geometry.ChamberType
}

// AreSteps reports whether an element is steps outside.
func (c *Change) AreSteps(id string) bool {
	e := c.b.Element(id)
	return e != nil && e.Type == geometry.StepsType
}

// builtShaft says that a planned shaft is there. One that stood at the same point is removed. Lines at it stay there: at
// which side of the new one they end only somebody who was there can say.
func (c *Change) builtShaft(n *building.Node) error {
	if n.State != building.Planned {
		return fault.New(fault.Usage, n.ID, "this is not planned")
	}
	x, err := c.node(n.ID)
	if err != nil {
		return err
	}
	x.Delete("state")
	for _, old := range Replaces(c.b, n) {
		if x, err = c.node(old.ID); err != nil {
			return err
		}
		x.Set("state", canon.NewString(string(building.Removed)))
	}
	return nil
}

// Replaces are the shafts that stand where a planned one will.
func Replaces(b *building.Building, n *building.Node) (found []*building.Node) {
	if n.Type != geometry.ChamberType || n.State != building.Planned || n.Placement == nil || n.Placement.Host.Point == "" {
		return nil
	}
	for _, s := range b.Systems {
		for _, x := range s.Nodes {
			if x != n && x.Type == n.Type && x.State.Or() == building.Existing && x.Placement != nil && x.Placement.Host.Point == n.Placement.Host.Point {
				found = append(found, x)
			}
		}
	}
	return found
}

// ReplacesSteps are the steps that stand where planned ones will.
func ReplacesSteps(b *building.Building, e *building.Element) (found []*building.Element) {
	if e.Type != geometry.StepsType || e.State != building.Planned {
		return nil
	}
	for _, x := range b.Plot.Elements {
		if x != e && x.Type == e.Type && x.State.Or() == building.Existing && samePoints(x.Outline, e.Outline) {
			found = append(found, x)
		}
	}
	return found
}

// node is the entry of a device in the file of its system, to change it.
func (c *Change) node(id string) (*canon.Node, error) {
	is := func(x *canon.Node) bool { return x.Get("id") != nil && x.Get("id").Text == id }
	for _, f := range c.b.Files {
		if !strings.HasPrefix(f.Path, "model/systems/") || !slices.ContainsFunc(itemsOf(f.Root, "nodes"), is) {
			continue
		}
		found, err := c.file(f.Path)
		if err != nil {
			return nil, err
		}
		c.use(found)
		nodes := itemsOf(found.root, "nodes")
		return nodes[slices.IndexFunc(nodes, is)], nil
	}
	return nil, fault.New(fault.Usage, id, "there is no such inspection shaft")
}
