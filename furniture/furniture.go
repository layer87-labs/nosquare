// Package furniture puts free objects into the rooms of a building and changes them. It writes the model and the
// observations with the measures; package object builds the shapes.
package furniture

import (
	"context"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/object"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
)

const modelPath = "model/elements/furniture.yaml"

// Measure is a value with the information whether it is only estimated.
type Measure struct {
	Value     float64
	Estimated bool
}

var length = regexp.MustCompile(`^(~?)(-?\d{1,6}(?:[.,]\d{1,4})?)\s*(mm|cm|m|)$`)

// ParseMeasure reads 2400 (mm), 240cm or 2.4m; a ~ in front marks an estimate.
func ParseMeasure(text string) (Measure, error) {
	m := length.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return Measure{}, fault.New(fault.Usage, text, "not a length like 2400, 240cm or ~2.4m")
	}
	value, err := strconv.ParseFloat(strings.Replace(m[2], ",", ".", 1), 64)
	if err != nil {
		return Measure{}, fault.Wrap(fault.Usage, text, err)
	}
	return Measure{math.Round(value*map[string]float64{"mm": 1, "": 1, "cm": 10, "m": 1000}[m[3]]*10) / 10, m[1] != ""}, nil
}

// Origin says where measures come from.
type Origin struct{ Source, Evidence, By, Date string }

// Change is what is wanted of an object; nil and empty fields keep what is there.
type Change struct {
	Name   string
	Room   string
	Edge   []string // corners of the wall, as in the ring of the room
	Anchor string   // the corner from which the distance counts
	Along  *Measure // from the anchor to the near side, or to the middle when Middle is set
	Middle bool
	Out    *Measure // from the wall to the back
	Above  *Measure // from the floor to the bottom
	Turn   *float64
	Mirror *bool
	// Fixed says that it is part of the house, or that it can be carried away. What the type says already is not stored.
	Fixed  *bool
	Colors map[string]string
	Params map[string]Measure
	Note   string
	Origin Origin
	// Told: the place is one that somebody wants or names, not one that was measured.
	Told    bool
	Planned *bool // whether nobody has it yet; nil: as it was, and a new one is there
}

// Add puts an object made from a template into a room and returns its id.
func Add(ctx context.Context, store building.Store, b *building.Building, template string, c Change) (string, error) {
	t := b.Template(template)
	if t == nil {
		return "", fault.New(fault.Ref, template, "there is no such template; nosquare object list shows them")
	}
	if c.Room == "" || len(c.Edge) != 2 {
		return "", fault.New(fault.Usage, "", "an object needs a room and a wall")
	}
	if c.Mirror == nil && t.Object.Corner != "" && c.Along != nil && c.Along.Value == 0 {
		// seen from the front the ring of the room runs from right to left
		c.Mirror = pointer((t.Object.Corner == "left") == (c.Anchor == c.Edge[0]))
	}
	id := free(b, "e-"+template)
	entry := &canon.Node{Kind: canon.Map}
	entry.Set("id", canon.NewString(id))
	entry.Set("type", canon.NewString(t.Object.Type))
	entry.Set("object", canon.NewString(template))
	if c.Along == nil {
		return "", fault.New(fault.Usage, "", "an object needs its distance from a corner")
	}
	if c.Out == nil {
		c.Out = &Measure{Estimated: c.Along.Estimated}
	}
	if c.Above == nil {
		c.Above = &Measure{Estimated: c.Along.Estimated}
	}
	if err := apply(entry, b, t, c); err != nil {
		return "", err
	}
	root, err := modelFile(b)
	if err != nil {
		return "", err
	}
	elements := root.Get("elements")
	elements.Items = append(elements.Items, entry)
	return id, commit(ctx, store, b, map[string]*canon.Node{modelPath: root}, rows(b, id, c), c.Origin.Date)
}

// modelFile is a copy of the file that new objects go into.
func modelFile(b *building.Building) (*canon.Node, error) {
	root := &canon.Node{Kind: canon.Map}
	for _, f := range b.Files {
		if f.Path == modelPath {
			copied, err := canon.ParseYAML(f.Root.YAML(), f.Path)
			if err != nil {
				return nil, err
			}
			root = copied
		}
	}
	if root.Get("elements") == nil {
		root.Set("elements", &canon.Node{Kind: canon.List})
	}
	return root, nil
}

// Piece is one object of an arrangement: one that is there, or a new one made from a template.
type Piece struct {
	ID       string
	Template string // only without an ID
	Change
}

// Arrange places several objects at once and takes others out of the room. An object that was marked as gone comes back
// when it is placed. The ids are those of the pieces, in their order.
func Arrange(ctx context.Context, store building.Store, b *building.Building, pieces []Piece, without []string, date string) ([]string, error) {
	roots := map[string]*canon.Node{}
	entry := func(id string) (*building.Element, *canon.Node, error) {
		e, path, root, found, err := find(b, id)
		if err == nil && e.Object == "" {
			err = fault.New(fault.Ref, id, "there is no object with this id")
		}
		if err != nil {
			return nil, nil, err
		}
		if roots[path] == nil {
			roots[path] = root
			return e, found, nil
		}
		i := slices.IndexFunc(roots[path].Get("elements").Items, func(n *canon.Node) bool { return n.Get("id").Text == id })
		return e, roots[path].Get("elements").Items[i], nil
	}
	var ids []string
	var measured []*canon.Node
	taken := map[string]bool{}
	for _, p := range pieces {
		id, template := p.ID, p.Template
		var node *canon.Node
		if id != "" {
			e, found, err := entry(id)
			if err != nil {
				return nil, err
			}
			template, node = e.Object, found
			if e.State == building.Removed {
				node.Delete("state")
				if planned, _ := e.Props[building.WasPlanned].(bool); planned {
					setPlanned(node, true)
				}
			}
			forget(node)
			if p.Above != nil {
				node.Get("placement").Delete("from")
			}
		}
		t := b.Template(template)
		if t == nil {
			return nil, fault.New(fault.Ref, template, "there is no such template; nosquare object list shows them")
		}
		if node == nil {
			for n := 1; id == "" || taken[id]; n++ {
				if free := "e-" + template + "-" + strconv.Itoa(n); !taken[free] {
					if _, category := b.Kind(free); category == "" {
						id = free
					}
				}
			}
			taken[id] = true
			node = &canon.Node{Kind: canon.Map}
			node.Set("id", canon.NewString(id))
			node.Set("type", canon.NewString(t.Object.Type))
			node.Set("object", canon.NewString(template))
			if roots[modelPath] == nil {
				root, err := modelFile(b)
				if err != nil {
					return nil, err
				}
				roots[modelPath] = root
			}
			list := roots[modelPath].Get("elements")
			if list == nil {
				list = &canon.Node{Kind: canon.List}
				roots[modelPath].Set("elements", list)
			}
			list.Items = append(list.Items, node)
		}
		if err := apply(node, b, t, p.Change); err != nil {
			return nil, err
		}
		ids = append(ids, id)
		measured = append(measured, rows(b, id, p.Change)...)
	}
	for _, id := range without {
		e, node, err := entry(id)
		if err != nil {
			return nil, err
		}
		takeOut(e, node)
	}
	return ids, commit(ctx, store, b, roots, measured, date)
}

func setPlanned(node *canon.Node, planned bool) {
	if node.Delete("state"); planned {
		node.Set("state", canon.NewString(string(building.Planned)))
	}
}

// takeOut marks an object as gone, and remembers when nobody had it.
func takeOut(e *building.Element, node *canon.Node) {
	if e.State != building.Removed { // it may have been planned an earlier time
		forget(node)
	}
	if e.State == building.Planned && e.Object != "" {
		props := node.Get("props")
		if props == nil {
			props = &canon.Node{Kind: canon.Map}
			node.Set("props", props)
		}
		props.Set(building.WasPlanned, &canon.Node{Kind: canon.Bool, Text: "true"})
	}
	node.Set("state", canon.NewString(string(building.Removed)))
}

// forget removes the mark of a piece that is back.
func forget(node *canon.Node) {
	if props := node.Get("props"); props != nil {
		if props.Delete(building.WasPlanned); len(props.Keys) == 0 {
			node.Delete("props")
		}
	}
}

// Weaker names the sizes that somebody has measured or read off a plan and that a change replaces with an estimate.
func Weaker(b *building.Building, id string, sizes map[string]Measure) (result []*observation.Observation) {
	for _, name := range sorted(sizes) {
		if !sizes[name].Estimated {
			continue
		}
		for _, o := range slices.Backward(b.Observations) {
			if o.Target.ID == id && o.Kind == observation.Dimension && o.Param == name && len(o.Value) == 1 {
				if o.Source == "survey" || o.Source == "lidar" || o.Source == "plan" {
					result = append(result, o)
				}
				break
			}
		}
	}
	return result
}

// Measured is the place of an object that somebody has measured or read off a plan; nil when there is none.
func Measured(b *building.Building, id string) *observation.Observation {
	for _, o := range slices.Backward(b.Observations) {
		if o.Target.ID == id && o.Kind == observation.Position && slices.Contains([]string{"survey", "lidar", "plan"}, o.Source) {
			return o
		}
	}
	return nil
}

// Set changes an object that is there.
func Set(ctx context.Context, store building.Store, b *building.Building, id string, c Change) error {
	e, path, root, entry, err := find(b, id)
	if err == nil && e.Object == "" {
		err = fault.New(fault.Ref, id, "there is no object with this id")
	}
	if err != nil {
		return err
	}
	if err := apply(entry, b, b.Template(e.Object), c); err != nil {
		return err
	}
	return commit(ctx, store, b, map[string]*canon.Node{path: root}, rows(b, id, c), c.Origin.Date)
}

// Remove marks an object or any other element as gone. Its measures stay in the observations.
func Remove(ctx context.Context, store building.Store, b *building.Building, id string) error {
	e, path, root, entry, err := find(b, id)
	if err != nil {
		return err
	}
	takeOut(e, entry)
	return commit(ctx, store, b, map[string]*canon.Node{path: root}, nil, "")
}

func pointer[T any](value T) *T { return &value }

func free(b *building.Building, stem string) string {
	for n := 1; ; n++ {
		id := stem + "-" + strconv.Itoa(n)
		if _, category := b.Kind(id); category == "" {
			return id
		}
	}
}

func find(b *building.Building, id string) (*building.Element, string, *canon.Node, *canon.Node, error) {
	e := b.Element(id)
	if e == nil {
		return nil, "", nil, nil, fault.New(fault.Ref, id, "there is no object with this id")
	}
	for _, f := range b.Files {
		list := f.Root.Get("elements")
		if !strings.HasPrefix(f.Path, "model/elements/") || list == nil {
			continue
		}
		for i, item := range list.Items {
			if item.Get("id").Text == id {
				root, err := canon.ParseYAML(f.Root.YAML(), f.Path)
				if err != nil {
					return nil, "", nil, nil, err
				}
				return e, f.Path, root, root.Get("elements").Items[i], nil
			}
		}
	}
	return nil, "", nil, nil, fault.New(fault.Ref, id, "there is no object with this id")
}

// apply writes everything that is not a measure into the entry of the model.
func apply(entry *canon.Node, b *building.Building, t *object.Template, c Change) error {
	given := map[string]float64{}
	for name, m := range c.Params {
		if t.Param(name) == nil {
			var known []string
			for _, p := range t.Params {
				known = append(known, p.Name)
			}
			return fault.New(fault.Usage, name, "%s has no such parameter, only %s", t.Name, strings.Join(known, ", "))
		}
		given[name] = m.Value
	}
	if err := t.Check(given); err != nil {
		return err
	}
	if id := entry.Get("id"); id != nil && len(given) > 0 { // together with what was entered before
		before := map[string]float64{}
		for _, p := range t.Params {
			if all := b.Values(id.Text, p.Name); len(all) > 0 && len(all[len(all)-1].Value) == 1 {
				before[p.Name] = all[len(all)-1].Value[0]
			}
		}
		if t.Check(before) == nil { // else it could not be built before either, and a change may be the way out
			maps.Copy(before, given)
			if err := t.Check(before); err != nil {
				return err
			}
		}
	}
	if _, err := t.Build(given, nil, false); err != nil {
		return err
	}
	if c.Planned != nil {
		forget(entry)
		setPlanned(entry, *c.Planned)
	}
	if c.Name != "" {
		entry.Set("name", canon.NewString(c.Name))
	}
	if c.Note != "" {
		entry.Set("note", canon.NewString(c.Note))
	}
	if len(c.Colors) > 0 {
		colors := entry.Get("colors")
		if colors == nil {
			colors = &canon.Node{Kind: canon.Map}
		}
		for _, name := range sorted(c.Colors) {
			if _, ok := t.Colors[name]; !ok {
				return fault.New(fault.Usage, name, "%s has no such colour, only %s", t.Name, strings.Join(sorted(t.Colors), ", "))
			}
			if !object.Palette[c.Colors[name]] {
				return fault.New(fault.Usage, c.Colors[name], "not a colour, only %s", strings.Join(sorted(object.Palette), ", "))
			}
			colors.Set(name, canon.NewString(c.Colors[name]))
		}
		entry.Set("colors", colors)
	}
	if c.Mirror != nil {
		entry.Delete("mirror")
		if *c.Mirror {
			entry.Set("mirror", &canon.Node{Kind: canon.Bool, Text: "true"})
		}
	}
	if c.Fixed != nil {
		entry.Delete("fixed")
		kind := ""
		if v := entry.Get("type"); v != nil {
			kind = v.Text
		}
		if t, _ := b.Registry.Type(kind); *c.Fixed != registry.BuiltIn(kind, t.Group) {
			entry.Set("fixed", &canon.Node{Kind: canon.Bool, Text: strconv.FormatBool(*c.Fixed)})
		}
	}
	placement := entry.Get("placement")
	if placement == nil {
		placement = &canon.Node{Kind: canon.Map}
	}
	if len(c.Edge) == 2 {
		host := &canon.Node{Kind: canon.Map}
		host.Set("room", canon.NewString(c.Room))
		host.Set("edge", &canon.Node{Kind: canon.List, Items: []*canon.Node{canon.NewString(c.Edge[0]), canon.NewString(c.Edge[1])}})
		placement.Set("host", host)
	}
	if c.Anchor != "" {
		placement.Set("anchor", canon.NewString(c.Anchor))
	}
	if c.Along != nil {
		placement.Delete("align")
		if !c.Middle {
			placement.Set("align", canon.NewString("side"))
		}
	}
	if c.Turn != nil {
		placement.Delete("turn")
		if *c.Turn != 0 {
			placement.Set("turn", canon.NewNumber(*c.Turn))
		}
	}
	entry.Set("placement", placement)
	return nil
}

func sorted[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// rows are the observations with the measures; they replace those that are there.
func rows(b *building.Building, id string, c Change) []*canon.Node {
	var result []*canon.Node
	of := func(all []*observation.Observation, match func(*observation.Observation) bool) (result []*observation.Observation) {
		for _, o := range slices.Backward(all) {
			if o.Target.ID == id && match(o) {
				result = append(result, o)
			}
		}
		return result
	}
	// Everything that nothing has replaced yet, newest first. Somebody may have measured again without saying what that
	// replaces, and the value of an older drawing would count again without that of the later one.
	var stored []*observation.Observation
	for _, s := range b.Sessions {
		stored = append(stored, s.Rows...)
	}
	stored = observation.NotSuperseded(stored)
	add := func(row *canon.Node, estimated bool, match func(*observation.Observation) bool) {
		before := of(stored, match)
		source, sigma := c.Origin.Source, 10.0
		if c.Told && row.Get("along") != nil {
			source, sigma = "statement", 50
		}
		if estimated {
			source = "assumption"
		}
		if source == "assumption" {
			sigma = 100
		}
		// A row replaces one other, so there is one for each. Together they are as uncertain as one.
		row.Set("sigma", canon.NewNumber(math.Round(sigma*math.Sqrt(float64(max(len(before), 1)))*10)/10))
		row.Set("source", canon.NewString(source))
		for _, field := range []struct{ key, text string }{{"evidence", c.Origin.Evidence}, {"by", c.Origin.By}, {"time", c.Origin.Date}} {
			if field.text != "" {
				row.Set(field.key, canon.NewString(field.text))
			}
		}
		result = append(result, row)
		for i, o := range before {
			if i > 0 {
				row = &canon.Node{Kind: canon.Map, Keys: slices.Clone(row.Keys), Items: slices.Clone(row.Items)}
				result = append(result, row)
			}
			row.Set("supersedes", canon.NewString(o.ID))
		}
	}
	start := func(kind observation.Kind) *canon.Node {
		row := &canon.Node{Kind: canon.Map}
		row.Set("kind", canon.NewString(string(kind)))
		row.Set("target", canon.NewString(id))
		return row
	}
	if c.Along != nil || c.Out != nil || c.Above != nil {
		position := func(o *observation.Observation) bool { return o.Kind == observation.Position }
		before := of(b.Observations, position)
		row, estimated := start(observation.Position), false
		for _, m := range []struct {
			key string
			new *Measure
			old func(*observation.Observation) float64
		}{
			{"along", c.Along, func(o *observation.Observation) float64 { return o.Along }},
			{"height", c.Above, func(o *observation.Observation) float64 { return o.Height }},
			{"depth", c.Out, func(o *observation.Observation) float64 { return o.Depth }},
		} {
			value := 0.0
			if m.new != nil {
				value, estimated = m.new.Value, estimated || m.new.Estimated
			} else if len(before) > 0 {
				value, estimated = mean(before, m.old), estimated || before[0].Source == "assumption"
			}
			row.Set(m.key, canon.NewNumber(value))
		}
		add(row, estimated, position)
	}
	for _, name := range sorted(c.Params) {
		m := c.Params[name]
		row := start(observation.Dimension)
		row.Set("param", canon.NewString(name))
		row.Set("value", canon.NewNumber(m.Value))
		add(row, m.Estimated, func(o *observation.Observation) bool {
			return o.Kind == observation.Dimension && o.Param == name
		})
	}
	return result
}

// mean is what several measures of one place give together, as the geometry takes them.
func mean(rows []*observation.Observation, value func(*observation.Observation) float64) float64 {
	if len(rows) == 1 {
		return value(rows[0])
	}
	total, sum := 0.0, 0.0
	for _, o := range rows {
		weight := 1 / (o.Sigma * o.Sigma)
		total, sum = total+weight, sum+weight*value(o)
	}
	return math.Round(sum/total*10) / 10
}

// commit writes model files and adds the observations. When the building no longer loads or refuses them, the files
// are put back.
func commit(ctx context.Context, store building.Store, b *building.Building, roots map[string]*canon.Node,
	added []*canon.Node, date string) error {
	before := map[string][]byte{}
	back := func(err error) error {
		for _, path := range sorted(before) {
			if restore := store.Write(ctx, path, before[path]); restore != nil {
				return fault.Wrap(fault.IO, path, restore)
			}
		}
		return err
	}
	for _, path := range sorted(roots) {
		old := []byte("elements: []\n")
		if slices.ContainsFunc(b.Files, func(f building.File) bool { return f.Path == path }) {
			data, err := building.ReadFile(ctx, store, path, building.DefaultLimits.FileBytes)
			if err != nil {
				return back(err)
			}
			old = data
		}
		if err := store.Write(ctx, path, roots[path].YAML()); err != nil {
			return back(fault.Wrap(fault.IO, path, err))
		}
		before[path] = old
	}
	after, err := building.Reload(ctx, store, b)
	if err == nil && len(added) > 0 {
		_, err = after.Add(ctx, store, date+"-objects", added, building.AddOptions{Confirmed: true})
	}
	if err != nil {
		return back(err)
	}
	return nil
}
