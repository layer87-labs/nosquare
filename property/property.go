// Package property reads, recognises and lists what is said about the objects of a building beyond their measures: the
// glazing of a window, the material of a door. The registry has the known ones; any other key is kept as it is.
package property

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/visible"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
)

var (
	keyPattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*\.[A-Za-z][A-Za-z0-9_.]*$`)
	datePattern = regexp.MustCompile(`^\d{4}(-(0[1-9]|1[0-2])(-(0[1-9]|[12]\d|3[01]))?)?$`)
	numeric     = regexp.MustCompile(`^-?\d{1,15}([.,]\d{1,9})?$`)
)

// Key completes the short name of a known property: glazing is core.glazing. Any other key needs a namespace.
func Key(r *registry.Registry, name string) (string, error) {
	if !strings.Contains(name, ".") {
		if _, ok := r.Property("core." + name); ok {
			return "core." + name, nil
		}
	}
	if !keyPattern.MatchString(name) || len(name) > 100 {
		return "", fault.New(fault.Usage, name, "not a known property; one of your own needs a prefix, e.g. my.%s", "paint")
	}
	return name, nil
}

// Read turns text into the value of a property. Empty text gives nil: not recorded.
func Read(r *registry.Registry, key, text string) (any, error) {
	text = strings.TrimSpace(text)
	if blank(text) {
		return nil, nil
	}
	if key == "core.size" { // planned lines are compared with others by it: what nobody can read is not taken
		if value := number(text); numeric.MatchString(text) && !strings.Contains(text, ",") && value > 0 {
			return value, nil
		}
		return nil, fault.New(fault.Usage, key, "%q is no size: enter the outer diameter in mm as one number, with a point like 12.5. Width and height go into the model, as in core.size: [200, 100]", text)
	}
	p, known := r.Property(key)
	if !known {
		if numeric.MatchString(text) {
			return number(text), nil
		}
		return text, nil
	}
	for _, c := range p.Choices {
		if is(c, text) {
			return c.Value, nil
		}
	}
	switch p.Kind {
	case "choice":
		values := make([]string, len(p.Choices))
		for i, c := range p.Choices {
			values[i] = c.Value
		}
		return nil, fault.New(fault.Usage, key, "%q is not possible, only %s", text, strings.Join(values, ", "))
	case "number":
		if !numeric.MatchString(text) {
			return nil, fault.New(fault.Usage, key, "%q is not a number", text)
		}
		value := number(text)
		if p.Min != nil && value < *p.Min || p.Max != nil && value > *p.Max {
			return nil, fault.New(fault.Usage, key, "%s is out of range", text)
		}
		if p.Whole && value != math.Trunc(value) {
			return nil, fault.New(fault.Usage, key, "%s is no whole number", text)
		}
		return value, nil
	case "date":
		if !datePattern.MatchString(text) {
			return nil, fault.New(fault.Usage, key, "%q is not a date like 2026-12-23", text)
		}
	case "yes_no":
		switch strings.ToLower(text) {
		case "yes", "ja", "true":
			return true, nil
		case "no", "nein", "false":
			return false, nil
		}
		return nil, fault.New(fault.Usage, key, "%q is neither yes nor no", text)
	}
	return text, nil
}

// Said is a value that is a text, and nothing when there is none or nobody could read anything in it.
func Said(value any) string {
	text, _ := value.(string)
	if blank(text) {
		return ""
	}
	return text
}

func blank(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return !visible.Blank(r) })
}

func is(c registry.Choice, text string) bool {
	same := func(name string) bool { return strings.EqualFold(name, text) }
	return same(c.Value) || slices.ContainsFunc(slices.Collect(maps.Values(c.Names)), same) || slices.ContainsFunc(c.Words, same)
}

func number(text string) float64 {
	value, _ := strconv.ParseFloat(strings.Replace(text, ",", ".", 1), 64)
	return value
}

// Setting is one property of one object.
type Setting struct {
	Target string `json:"target"`
	Key    string `json:"key"`
	Value  any    `json:"value"`
}

// Origin says where settings come from.
type Origin struct{ Source, By, Date string }

// Rows returns the observations that record the settings. What is recorded already is left out.
func Rows(b *building.Building, settings []Setting, from Origin) ([]*canon.Node, error) {
	type about struct{ target, key string }
	active := map[about]*observation.Observation{}
	for _, o := range b.Rows() {
		if o.Kind == observation.Property {
			active[about{o.Target.ID, o.Param}] = o
		}
	}
	var rows []*canon.Node
	for _, s := range settings {
		if _, ok := b.Props(s.Target); !ok {
			return nil, fault.New(fault.Ref, s.Target, "there is no object with this id that can have properties")
		}
		before := active[about{s.Target, s.Key}]
		if before != nil && before.Content == s.Value && before.Source == from.Source {
			continue
		}
		value, err := canon.FromValue(s.Value)
		if err != nil {
			return nil, fault.Wrap(fault.Usage, s.Key, err)
		}
		row := &canon.Node{Kind: canon.Map}
		row.Set("kind", canon.NewString(string(observation.Property)))
		row.Set("target", canon.NewString(s.Target))
		row.Set("param", canon.NewString(s.Key))
		row.Set("value", value)
		row.Set("source", canon.NewString(from.Source))
		for _, field := range []struct{ key, text string }{{"by", from.By}, {"time", from.Date}} {
			if field.text != "" {
				row.Set(field.key, canon.NewString(field.text))
			}
		}
		if before != nil {
			row.Set("supersedes", canon.NewString(before.ID))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// Object is something that can have properties.
type Object struct {
	ID, Name, Kind, Category, Storey string
	Rooms                            []string
	Props                            map[string]any
}

// Objects lists everything that can have properties, in the order of the model.
func Objects(b *building.Building) []Object { return objects(b, b.Config.Locale) }

// called is a display name in a language, or that of the building.
func called(n building.Named, lang string) string {
	if name := n.Names[lang]; name != "" || n.Name == nil {
		return name
	}
	return *n.Name
}

func objects(b *building.Building, lang string) []Object {
	var list []Object
	add := func(id string, name building.Named, storey string, rooms ...string) {
		kind, category := b.Kind(id)
		props, _ := b.Props(id)
		rooms = slices.DeleteFunc(rooms, func(r string) bool { return r == "" })
		if storey == "" && len(rooms) > 0 {
			storey = b.Owner(rooms[0])
		}
		list = append(list, Object{id, called(name, lang), kind, category, storey, rooms, props})
	}
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			add(r.ID, r.Named, s.ID, r.ID)
		}
		beside := func(w *building.Wall) []string {
			var rooms []string
			for _, f := range w.Faces {
				rooms = append(rooms, f.Room)
			}
			return rooms
		}
		for _, w := range s.Walls {
			add(w.ID, w.Named, s.ID, beside(w)...)
		}
		for _, o := range s.Openings {
			add(o.ID, o.Named, s.ID, beside(b.Wall(o.Host))...)
		}
	}
	for _, e := range b.Elements {
		room := e.Room
		if room == "" && e.Placement != nil {
			room = e.Placement.Host.Room
		}
		add(e.ID, e.Named, e.From, room)
	}
	if b.Plot != nil {
		for _, e := range b.Plot.Elements {
			add(e.ID, e.Named, "")
		}
	}
	for _, s := range b.Systems {
		for _, n := range s.Nodes {
			room := ""
			if n.Placement != nil {
				room = n.Placement.Host.Room
			}
			add(n.ID, n.Named, "", room)
		}
		for _, g := range s.Segments {
			add(g.ID, g.Named, "")
		}
	}
	return list
}

// Used returns the keys that occur, the known ones first in the order of the registry.
func Used(r *registry.Registry, objects []Object) []string {
	found := map[string]bool{}
	for _, o := range objects {
		for key := range building.ShownProps(o.Props) {
			found[key] = true
		}
	}
	order := map[string]int{}
	for i, p := range r.Properties() {
		order[p.Key] = i + 1
	}
	return slices.SortedFunc(maps.Keys(found), func(a, b string) int {
		rank := func(key string) int { return cmp.Or(order[key], math.MaxInt) }
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b))
	})
}

// Label is the name of a property in a language; one of the user's own keeps its key.
func Label(r *registry.Registry, key, lang string) string {
	p, _ := r.Property(key)
	return cmp.Or(p.Names[lang], p.Names["en"], key)
}

// Text is a value as people read it, without its unit.
func Text(r *registry.Registry, key string, value any, lang string) string {
	switch v := value.(type) {
	case nil:
		return ""
	case bool:
		return map[string][2]string{"de": {"nein", "ja"}, "en": {"no", "yes"}}[lang][btoi(v)]
	case float64:
		text := canon.FormatNumber(v)
		if lang == "de" {
			text = strings.Replace(text, ".", ",", 1)
		}
		return text
	case string:
		p, _ := r.Property(key)
		for _, c := range p.Choices {
			if c.Value == v {
				return cmp.Or(c.Names[lang], c.Names["en"], v)
			}
		}
		return v
	}
	node, err := canon.FromValue(value)
	if err != nil {
		return ""
	}
	data, _ := node.MarshalJSON()
	return string(data)
}

func btoi(v bool) int {
	if v {
		return 1
	}
	return 0
}
