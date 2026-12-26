// Package registry knows the registered types and materials. An unknown one is kept and drawn generically; it is
// never an error.
package registry

import (
	"embed"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/schema"
)

//go:embed types/*.yaml
var core embed.FS

// Type is one entry of a registry file.
type Type struct {
	Type       string            `json:"type"`
	Category   string            `json:"category"`
	Names      map[string]string `json:"names"`
	IFC        string            `json:"ifc"`
	Layer      string            `json:"layer"`
	Symbol     string            `json:"symbol"`
	Color      *string           `json:"color"`
	Size       *[3]float64       `json:"size"`
	Mount      string            `json:"mount"`
	Discipline string            `json:"discipline"`
	ShutOff    *bool             `json:"shut_off"`
	Appearance string            `json:"appearance"`
	Outdoor    *bool             `json:"outdoor"`
	Group      string            `json:"group"`
	// LoadBearing is the default of elements of this type.
	LoadBearing *bool                 `json:"load_bearing"`
	Ports       map[string][3]float64 `json:"ports"` // offset by role: along, height, depth
}

// Material is a registered text for the material of a layer or element.
type Material struct {
	Material string            `json:"material"`
	Names    map[string]string `json:"names"`
	Category string            `json:"category"`
	Color    *string           `json:"color"`
}

// Description is what a view needs to show a type; it is complete for unknown types too.
type Description struct {
	Names      map[string]string `json:"names"`
	Category   string            `json:"category"`
	Layer      string            `json:"layer"`
	Symbol     string            `json:"symbol"`
	Color      *string           `json:"color"`
	IFC        string            `json:"ifc"`
	Registered bool              `json:"registered"`
	Mount      string            `json:"mount,omitempty"`
	Discipline string            `json:"discipline,omitempty"`
	ShutOff    *bool             `json:"shut_off,omitempty"`
	Appearance string            `json:"appearance,omitempty"`
	Outdoor    *bool             `json:"outdoor,omitempty"`
	Group      string            `json:"group,omitempty"`
}

// MaterialDescription is what a view needs to show a material.
type MaterialDescription struct {
	Names      map[string]string `json:"names"`
	Category   string            `json:"category"`
	Color      *string           `json:"color"`
	Registered bool              `json:"registered"`
}

// Property is something that can be said about objects of some types.
type Property struct {
	Key     string            `json:"key"`
	Names   map[string]string `json:"names"`
	Kind    string            `json:"kind"` // choice, number, text, date, yes_no
	Unit    string            `json:"unit"`
	Min     *float64          `json:"min"`
	Max     *float64          `json:"max"`
	Whole   bool              `json:"whole"`   // a number of things
	For     []string          `json:"for"`     // types and categories
	Choices []Choice          `json:"choices"` // of a text: suggestions
	Words   []string          `json:"words"`
}

// Choice is a possible value of a property.
type Choice struct {
	Value string            `json:"value"`
	Names map[string]string `json:"names"`
	Words []string          `json:"words"`
}

// Fits reports whether an object of a type and category can have the property.
func (p Property) Fits(kind, category string) bool {
	return slices.Contains(p.For, kind) || slices.Contains(p.For, category)
}

// PropertyDescription is what a view needs to show a property.
type PropertyDescription struct {
	Names   map[string]string            `json:"names"`
	Kind    string                       `json:"kind"`
	Unit    string                       `json:"unit,omitempty"`
	For     []string                     `json:"for"`
	Choices map[string]map[string]string `json:"choices,omitempty"` // those that occur
}

// Registry is read-only after New and safe for concurrent use.
type Registry struct {
	types     map[string]Type
	materials map[string]Material

	properties []Property
}

// File is a registry file of a building.
type File struct {
	Path string
	Data []byte
}

// New returns the types of the tool, extended or replaced by those of a building.
func New(extra ...File) (*Registry, error) {
	r := &Registry{types: map[string]Type{}, materials: map[string]Material{}}
	paths, err := fs.Glob(core, "types/*.yaml")
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		data, err := core.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := r.add(File{path, data}); err != nil {
			return nil, err
		}
	}
	for _, file := range extra {
		if err := r.add(file); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *Registry) add(file File) error {
	node, err := canon.ParseYAML(file.Data, file.Path)
	if err != nil {
		return err
	}
	if problems := schema.Check(schema.Types, "", node, file.Path); len(problems) > 0 {
		return problems
	}
	var content struct {
		Types     []Type     `json:"types"`
		Materials []Material `json:"materials"`

		Properties []Property `json:"properties"`
	}
	if err := node.Decode(&content); err != nil {
		return fault.Wrap(fault.Schema, file.Path, err)
	}
	for _, t := range content.Types {
		r.types[t.Type] = t
	}
	for _, m := range content.Materials {
		r.materials[m.Material] = m
	}
	for _, p := range content.Properties {
		if i := slices.IndexFunc(r.properties, func(q Property) bool { return q.Key == p.Key }); i >= 0 {
			r.properties[i] = p
		} else {
			r.properties = append(r.properties, p)
		}
	}
	return nil
}

// Type returns the entry of a type.
func (r *Registry) Type(name string) (Type, bool) {
	t, ok := r.types[name]
	return t, ok
}

// Types returns all entries in the order of their names.
func (r *Registry) Types() []Type {
	result := make([]Type, 0, len(r.types))
	for _, name := range slices.Sorted(maps.Keys(r.types)) {
		result = append(result, r.types[name])
	}
	return result
}

// Material returns the entry of a material.
func (r *Registry) Material(name string) (Material, bool) {
	m, ok := r.materials[name]
	return m, ok
}

// Materials returns all entries in the order of their texts.
func (r *Registry) Materials() []Material {
	result := make([]Material, 0, len(r.materials))
	for _, name := range slices.Sorted(maps.Keys(r.materials)) {
		result = append(result, r.materials[name])
	}
	return result
}

// Properties returns the known properties in the order of the files.
func (r *Registry) Properties() []Property { return r.properties }

// Property returns a known property.
func (r *Registry) Property(key string) (Property, bool) {
	for _, p := range r.properties {
		if p.Key == key {
			return p, true
		}
	}
	return Property{}, false
}

// Describe returns what a view needs. The names of values that occur are added with Use.
func (p Property) Describe() PropertyDescription {
	return PropertyDescription{Names: p.Names, Kind: p.Kind, Unit: p.Unit, For: p.For}
}

// Use adds the names of a value.
func (d *PropertyDescription) Use(p Property, value string) {
	for _, c := range p.Choices {
		if c.Value == value {
			if d.Choices == nil {
				d.Choices = map[string]map[string]string{}
			}
			d.Choices[value] = c.Names
		}
	}
}

// Size is the default box of a type: width, depth, height.
func (r *Registry) Size(name string) [3]float64 {
	if t := r.types[name]; t.Size != nil {
		return *t.Size
	}
	return [3]float64{100, 100, 100}
}

// Mount says how a node is usually mounted.
func (r *Registry) Mount(name string) string {
	if t := r.types[name]; t.Mount != "" {
		return t.Mount
	}
	return "wall"
}

// BuiltIn reports whether an object made from a template is part of the house by its type, unless somebody has said
// otherwise about it: steps, what is built into a room without dividing it, and a terrace roof.
func BuiltIn(kind, group string) bool {
	return group == "stair" || group == "fixed" || kind == "core:terrace_roof"
}

// Outdoor reports whether something of this type stands outside the building.
func (r *Registry) Outdoor(name string) bool {
	t := r.types[name]
	return t.Outdoor != nil && *t.Outdoor
}

// PortOffset is the place of a port relative to its node: along, height, depth.
func (r *Registry) PortOffset(name, role string) [3]float64 { return r.types[name].Ports[role] }

// Describe returns the entry a view needs.
func (r *Registry) Describe(name, category string) Description {
	t, registered := r.types[name]
	if !registered {
		label := name[strings.LastIndex(name, ":")+1:]
		label = strings.NewReplacer("-", " ", "_", " ").Replace(label)
		t = Type{Names: map[string]string{"en": label}, Category: category, IFC: "IfcBuildingElementProxy"}
	}
	d := Description{
		Names: maps.Clone(t.Names), Category: t.Category, Layer: t.Layer, Symbol: t.Symbol, Color: t.Color, IFC: t.IFC,
		Registered: registered, Mount: t.Mount, Discipline: t.Discipline, ShutOff: t.ShutOff, Appearance: t.Appearance,
		Outdoor: t.Outdoor, Group: t.Group,
	}
	if d.Layer == "" {
		d.Layer = "core:" + category
		if category == "system" {
			d.Layer = name
		}
	}
	if d.Symbol == "" {
		d.Symbol = name
	}
	return d
}

// DescribeMaterial returns the entry a view needs.
func (r *Registry) DescribeMaterial(name string) MaterialDescription {
	m, registered := r.materials[name]
	if !registered {
		m = Material{Names: map[string]string{"en": name}, Category: "unknown"}
	}
	return MaterialDescription{Names: maps.Clone(m.Names), Category: m.Category, Color: m.Color, Registered: registered}
}
