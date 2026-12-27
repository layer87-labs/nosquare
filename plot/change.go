package plot

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
)

// File holds the plot of a building.
const File = "model/plot.yaml"

const (
	levelSigma = 15.0
	depthSigma = 50.0
	sizeSigma  = 30.0
	estimated  = 300.0 // at least, for what somebody paced off
)

// TapeSigma is the uncertainty of a length across a garden: grass, slope and a sagging tape count for more than the
// instrument does.
func TapeSigma(length float64) float64 { return max(20, math.Round(length*0.002)) }

// Change collects what is to be written: points, elements and measurements, all or nothing.
type Change struct {
	Places *Places

	b      *building.Building
	g      *geometry.Geometry
	root   *canon.Node
	model  bool     // the file changes
	others []*other // files of systems that change
	rows   []*canon.Node
	origin furniture.Origin
	added  map[string]bool // points
	next   map[string]int  // number for the next id with a stem
	gone   map[string]bool // what was taken out of the model, with everything measured and said about it
}

// Outside reports whether a point belongs to the plot, or was added to it by this change.
func (c *Change) Outside(id string) bool { return c.added[id] || c.b.Outside(id) }

// Begin starts a change of a building with its derived geometry.
func Begin(b *building.Building, g *geometry.Geometry, origin furniture.Origin) (*Change, error) {
	if origin.Source == "" {
		origin.Source = "survey"
	}
	c := &Change{Places: NewPlaces(g), b: b, g: g, origin: origin, root: &canon.Node{Kind: canon.Map},
		added: map[string]bool{}, next: map[string]int{}}
	for _, f := range b.Files {
		if f.Path == File {
			root, err := canon.ParseYAML(f.Root.YAML(), File)
			if err != nil {
				return nil, err
			}
			c.root = root
		}
	}
	if c.root.Get("plot") == nil {
		plot := &canon.Node{Kind: canon.Map}
		plot.Set("id", canon.NewString("plot-1"))
		c.root.Set("plot", plot)
		c.model = true
	}
	return c, nil
}

func (c *Change) append(list string, entry *canon.Node) {
	if c.root.Get(list) == nil {
		c.root.Set(list, &canon.Node{Kind: canon.List})
	}
	target := c.root.Get(list)
	target.Items = append(target.Items, entry)
	c.model = true
}

func texts(values []string) *canon.Node {
	list := &canon.Node{Kind: canon.List}
	for _, v := range values {
		list.Items = append(list.Items, canon.NewString(v))
	}
	return list
}

var (
	notSlug = regexp.MustCompile(`[^a-z0-9]+`)
	umlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
)

const maxName = 80

func (c *Change) free(prefix, name string) string {
	stem := strings.Trim(notSlug.ReplaceAllString(umlauts.Replace(strings.ToLower(name)), "-"), "-")
	if len(stem) > 40 {
		stem = strings.Trim(stem[:40], "-")
	}
	if stem == "" {
		stem = "1"
	}
	taken := func(id string) bool {
		for _, o := range c.others {
			for _, x := range append([]*canon.Node{o.root.Get("system")}, itemsOf(o.root, "nodes")...) {
				if x != nil && x.Get("id") != nil && x.Get("id").Text == id {
					return true
				}
			}
		}
		if _, category := c.b.Kind(id); category != "" {
			return true
		}
		for _, list := range []string{"points", "elements"} {
			if n := c.root.Get(list); n != nil && slices.ContainsFunc(n.Items, func(x *canon.Node) bool { return x.Get("id").Text == id }) {
				return true
			}
		}
		return false
	}
	stem = prefix + stem
	id := stem
	for n := max(c.next[stem], 2); c.next[stem] > 0 || taken(id); n++ {
		id = stem + "-" + strconv.Itoa(n)
		c.next[stem] = n + 1
		if !taken(id) {
			break
		}
	}
	c.next[stem] = max(c.next[stem], 2)
	return id
}

func itemsOf(n *canon.Node, key string) []*canon.Node {
	if list := n.Get(key); list != nil && list.Kind == canon.List {
		return list.Items
	}
	return nil
}

// Point returns the point with a name and adds it when there is none. on is empty or names the two ends of a line, such
// as a fence, on which it lies.
func (c *Change) Point(name, kind string, on []string) (id string, added bool, err error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxName {
		return "", false, fault.New(fault.Usage, name, "a point needs a name of up to %d characters", maxName)
	}
	if id, err := c.Places.Find(name); err == nil {
		if !c.Outside(id) {
			return "", false, fault.New(fault.Usage, name, "a corner or point of the house is called this; choose another name")
		}
		if len(on) > 0 {
			return "", false, fault.New(fault.Usage, name, "this point is there; what line it lies on is in %s", File)
		}
		return id, false, nil
	} else if _, taken := c.Places.names[strings.ToLower(name)]; taken { // by two
		return "", false, err
	}
	if kind == "" {
		kind = "site"
	}
	entry := &canon.Node{Kind: canon.Map}
	id = c.free("p-", name)
	entry.Set("id", canon.NewString(id))
	entry.Set("kind", canon.NewString(kind))
	entry.Set("label", canon.NewString(name))
	if len(on) > 0 {
		ends, err := c.find(on)
		if err != nil {
			return "", false, err
		}
		if len(ends) != 2 || ends[0] == ends[1] {
			return "", false, fault.New(fault.Usage, name, "a line has two ends, e.g. S1,S2")
		}
		entry.Set("on", texts(ends))
	}
	c.append("points", entry)
	c.added[id] = true
	c.Places.Name(name, id)
	c.Places.Name(id, id)
	return id, true, nil
}

func (c *Change) find(names []string) ([]string, error) {
	ids := make([]string, len(names))
	for i, name := range names {
		id, err := c.Places.Find(name)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

// Boundary says which points the plot goes around, one after the other.
func (c *Change) Boundary(points []string) error {
	ids, err := c.find(points)
	if err != nil {
		return err
	}
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return fault.New(fault.Usage, points[i], "a boundary names each point once; the last one joins the first by itself")
		}
	}
	if len(ids) < 3 {
		return fault.New(fault.Usage, strings.Join(points, ", "), "a boundary needs at least three points")
	}
	c.root.Get("plot").Set("boundary", texts(ids))
	c.model = true
	return nil
}

// Name sets the name of the plot; an empty one takes it away.
func (c *Change) Name(name string) error {
	name = strings.TrimSpace(name)
	if len([]rune(name)) > maxName {
		return fault.New(fault.Usage, name, "a name has up to %d characters", maxName)
	}
	if about := c.root.Get("plot"); name == "" {
		about.Delete("name")
	} else {
		about.Set("name", canon.NewString(name))
	}
	c.model = true
	return nil
}

// Shapes are the ways in which an element of the plot can stand on points.
var Shapes = map[string]string{
	"site:lawn": "outline", "site:bed": "outline", "site:terrace": "outline", "site:driveway": "outline", "site:path": "outline",
	"site:water": "outline", "site:hole": "outline", "site:outbuilding": "outline", "site:meadow": "outline",
	"site:parking": "outline", "site:basin": "outline", "site:raised_bed": "outline", "site:compost": "outline", "site:sandbox": "outline",
	"site:fence": "line", "site:garden_wall": "line", "site:hedge": "line", "site:gate": "line", "site:trench": "line", "site:bank": "line",
	"site:steps": "outline",
	"site:tree":  "at",
}

// Sizes are the dimensions that can be measured on an element of the plot.
var Sizes = []string{"height", "width", "depth", "crown", "trunk"}

// Element adds a lawn, a fence, a tree or another thing that stands on points of the plot.
func (c *Change) Element(kind, name string, points []string, closed bool, state building.State, sizes map[string]furniture.Measure) (string, error) {
	kind = strings.TrimPrefix(strings.ReplaceAll(kind, "-", "_"), "site:")
	shape, known := Shapes["site:"+kind]
	if !known {
		var all []string
		for k := range Shapes {
			all = append(all, strings.TrimPrefix(k, "site:"))
		}
		slices.Sort(all)
		return "", fault.New(fault.Usage, kind, "no such thing for a plot, only %s", strings.Join(all, ", "))
	}
	ids, err := c.find(points)
	if err != nil {
		return "", err
	}
	if least := map[string]int{"outline": 3, "line": 2, "at": 1}[shape]; len(ids) < least || shape == "at" && len(ids) > 1 {
		return "", fault.New(fault.Usage, kind, "needs %d points", least)
	}
	if "site:"+kind == geometry.StepsType {
		if err := c.stepsAt(ids, state == building.Planned); err != nil {
			return "", err
		}
	}
	if name == "" {
		name = kind
	} else if len([]rune(name)) > maxName {
		return "", fault.New(fault.Usage, name, "a name has up to %d characters", maxName)
	}
	entry := &canon.Node{Kind: canon.Map}
	id := c.free("e-", name)
	entry.Set("id", canon.NewString(id))
	entry.Set("type", canon.NewString("site:"+kind))
	if name != kind {
		entry.Set("name", canon.NewString(name))
	}
	if shape == "at" {
		entry.Set("at", canon.NewString(ids[0]))
	} else {
		entry.Set(shape, texts(ids))
	}
	if closed {
		if shape != "line" {
			return "", fault.New(fault.Usage, kind, "only a line can be closed")
		}
		entry.Set("closed", &canon.Node{Kind: canon.Bool, Text: "true"})
	}
	if state != "" {
		entry.Set("state", canon.NewString(string(state)))
	}
	c.append("elements", entry)
	for _, param := range Sizes {
		if m, ok := sizes[param]; ok {
			c.Size(id, param, m)
		}
	}
	return id, nil
}

func (c *Change) row(kind observation.Kind, m furniture.Measure, sigma float64, set func(*canon.Node), same func(*observation.Observation) bool) {
	row := &canon.Node{Kind: canon.Map}
	row.Set("kind", canon.NewString(string(kind)))
	set(row)
	source := c.origin.Source
	if m.Estimated {
		source, sigma = "assumption", max(estimated, sigma*3)
	}
	row.Set("value", canon.NewNumber(m.Value))
	row.Set("sigma", canon.NewNumber(sigma))
	c.signed(row, source, func(o *observation.Observation) bool { return o.Kind == kind && same(o) })
}

// signed adds a row with where it comes from.
func (c *Change) signed(row *canon.Node, source string, same func(*observation.Observation) bool) {
	row.Set("source", canon.NewString(source))
	for _, f := range []struct{ key, text string }{{"evidence", c.origin.Evidence}, {"by", c.origin.By}, {"time", c.origin.Date}} {
		if f.text != "" {
			row.Set(f.key, canon.NewString(f.text))
		}
	}
	for _, o := range slices.Backward(c.b.Rows()) { // a value measured again replaces the one before
		if same(o) {
			row.Set("supersedes", canon.NewString(o.ID))
			break
		}
	}
	c.rows = append(c.rows, row)
}

// Distance records the length between two points.
func (c *Change) Distance(from, to string, m furniture.Measure) error {
	if from == to {
		return fault.New(fault.Usage, from, "a distance is between two points")
	}
	if m.Value <= 0 {
		return fault.New(fault.Usage, c.Places.Label(from), "a distance is longer than 0")
	}
	c.row(observation.Distance, m, TapeSigma(m.Value), func(r *canon.Node) {
		r.Set("from", canon.NewString(from))
		r.Set("to", canon.NewString(to))
	}, func(o *observation.Observation) bool {
		return o.From == from && o.To == to || o.From == to && o.To == from
	})
	return nil
}

// Beside records how far along the line a-b a point lies, and how far to its left; with nil only the distance to the
// line.
func (c *Change) Beside(at, a, b string, along *furniture.Measure, left furniture.Measure) {
	length := math.Abs(left.Value)
	if along != nil {
		length = max(length, along.Value)
		left.Estimated = left.Estimated || along.Estimated
	}
	c.row(observation.Offset, left, TapeSigma(length), func(r *canon.Node) {
		r.Set("at", canon.NewString(at))
		r.Set("chord", texts([]string{a, b}))
		if along != nil {
			r.Set("along", canon.NewNumber(along.Value))
		}
	}, func(o *observation.Observation) bool {
		return o.At == at && slices.Equal(o.Chord, []string{a, b})
	})
}

// Level records how much higher the second lies than the first: points of the terrain, or the floor of a storey.
func (c *Change) Level(from, to string, higher furniture.Measure) {
	c.row(observation.LevelTransfer, higher, levelSigma, func(r *canon.Node) {
		r.Set("from", canon.NewString(from))
		r.Set("to", canon.NewString(to))
	}, func(o *observation.Observation) bool {
		return (o.From == from && o.To == to || o.From == to && o.To == from) && !c.relaid(from, o)
	})
}

// Depth records how deep the top of the lines at a point, or of one line or trench, lies below the terrain.
func (c *Change) Depth(target string, m furniture.Measure) {
	c.dimension(target, "depth", m, depthSigma)
}

// Size records a dimension of an element.
func (c *Change) Size(target, param string, m furniture.Measure) {
	c.dimension(target, param, m, sizeSigma)
}

func (c *Change) dimension(target, param string, m furniture.Measure, sigma float64) {
	c.row(observation.Dimension, m, sigma, func(r *canon.Node) {
		r.Set("target", canon.NewString(target))
		r.Set("param", canon.NewString(param))
	}, func(o *observation.Observation) bool { return o.Target.ID == target && o.Param == param })
}

// Rows are the measurements collected so far.
func (c *Change) Rows() []*canon.Node { return c.rows }

// putBack undoes what was written to a file. One that was not there goes away again; a store that cannot do that keeps
// what an empty file of this kind looks like.
func putBack(ctx context.Context, store building.Store, f *other) error {
	if f.before != nil {
		return store.Write(ctx, f.path, f.before)
	}
	if r, ok := store.(building.Remover); ok {
		return r.Remove(ctx, f.path)
	}
	for _, list := range []string{"points", "elements", "nodes"} {
		if f.root.Get(list) != nil {
			f.root.Set(list, &canon.Node{Kind: canon.List})
		}
	}
	return store.Write(ctx, f.path, f.root.YAML())
}

// missing refuses a file that has come since the building was read: it would be replaced, and taken away when the change
// fails.
func missing(ctx context.Context, store building.Store, path string) error {
	file, err := store.Open(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fault.Wrap(fault.IO, path, err)
	}
	_ = file.Close()
	return fault.New(fault.IO, path, "this file was not there when the change began; repeat it")
}

// Write saves the points and devices and adds the measurements to a session. When the building no longer loads or
// refuses them, the files are put back.
func (c *Change) Write(ctx context.Context, store building.Store, session string) ([]*canon.Node, error) {
	b := c.b
	changed := slices.Clone(c.others)
	forgotten, err := c.withoutGone(ctx, store)
	if err != nil {
		return nil, err
	}
	changed = append(changed, forgotten...)
	if c.model {
		var before []byte
		if slices.ContainsFunc(b.Files, func(f building.File) bool { return f.Path == File }) {
			data, err := building.ReadFile(ctx, store, File, building.DefaultLimits.FileBytes)
			if err != nil {
				return nil, err
			}
			before = data
		}
		changed = append(changed, &other{path: File, root: c.root, before: before})
	}
	written := 0
	// restore puts back what was written, also when one of the files refuses, and says why.
	restore := func(why error) error {
		for _, f := range changed[:written] {
			if err := putBack(ctx, store, f); err != nil {
				why = append(slices.Clone(fault.All(why)), fault.Wrap(fault.IO, f.path, err))
			}
		}
		return why
	}
	if len(changed) > 0 {
		for _, f := range changed {
			if f.before == nil {
				if err := missing(ctx, store, f.path); err != nil {
					return nil, restore(err)
				}
			}
			if err := store.Write(ctx, f.path, f.bytes()); err != nil {
				return nil, restore(fault.Wrap(fault.IO, f.path, err))
			}
			written++
		}
		after, err := building.Reload(ctx, store, c.b)
		if err != nil {
			return nil, restore(err)
		}
		b = after
	}
	if len(c.rows) == 0 {
		return nil, nil
	}
	added, err := b.Add(ctx, store, session, c.rows, building.AddOptions{Confirmed: true})
	if err != nil {
		return nil, restore(err)
	}
	return added, nil
}
