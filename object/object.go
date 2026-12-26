// Package object turns templates of free objects, a shelf or a corner bench, into simple solids. A template is a list
// of parts with sizes in millimetres; it can contain parameters and arithmetic, but no code. Templates may come from
// strangers: every size and number of parts is limited.
package object

import (
	"cmp"
	"embed"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/schema"
)

const (
	MaxSolids = 1000     // of one object, repeated parts counted one by one
	MaxBytes  = 64 << 10 // of a template
	MaxExtent = 50_000   // mm from the origin of an object, and largest value of an expression
)

// Dir is where the templates of a building are.
const Dir = "model/objects/"

//go:embed library/*.yaml
var library embed.FS

// Param is a size, count or angle that can differ from object to object.
type Param struct {
	Name    string   `json:"name"`
	Default float64  `json:"default"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Whole   bool     `json:"whole,omitempty"` // a number of things
}

// Repeat makes copies in a row: by the step from one to the next, or by the way from the first to the last.
type Repeat struct {
	Count Expr     `json:"count"`
	Step  [3]Expr  `json:"step"`
	Span  *[3]Expr `json:"span"`
}

// Part is one simple shape. x runs to the right as seen from the front, y away from the wall, z up.
type Part struct {
	Name      string    `json:"name"`
	Shape     string    `json:"shape"`
	At        [3]Expr   `json:"at"`
	Size      []Expr    `json:"size"`
	Thickness Expr      `json:"thickness"`
	Lies      string    `json:"lies"`
	Front     Expr      `json:"front"`
	Radius    Expr      `json:"radius"`
	RadiusTop Expr      `json:"radius_top"`
	Length    Expr      `json:"length"`
	To        [3]Expr   `json:"to"`
	Outline   [][2]Expr `json:"outline"`
	Along     string    `json:"along"`
	Turn      Expr      `json:"turn"`
	Color     string    `json:"color"`
	Repeat    []Repeat  `json:"repeat"`
}

// Template describes a kind of object.
type Template struct {
	Name   string // of the file, without .yaml
	Object struct {
		Name  string            `json:"name"`
		Names map[string]string `json:"names"`
		Type  string            `json:"type"`
		Note  string            `json:"note"`
		// Corner is the side, seen from the front, that belongs into a corner of the room: left, right or neither.
		Corner string `json:"corner"`
	} `json:"object"`
	Params []Param           `json:"params"`
	Colors map[string]string `json:"colors"`
	Parts  []Part            `json:"parts"`

	library bool // comes with the program
}

// Parse reads and checks a template; file is its path.
func Parse(data []byte, file string) (*Template, *canon.Node, error) {
	if len(data) > MaxBytes {
		return nil, nil, fault.New(fault.Limit, file, "file is larger than %d bytes", MaxBytes)
	}
	node, err := canon.ParseYAML(data, file)
	if err != nil {
		return nil, nil, err
	}
	if problems := schema.Check(schema.Model, "object_file", node, file); len(problems) > 0 {
		return nil, nil, problems
	}
	t, err := Decode(node, file)
	return t, node, err
}

// Decode takes a file that has passed its schema and checks what the schema cannot see.
func Decode(node *canon.Node, file string) (*Template, error) {
	t := &Template{Name: strings.TrimSuffix(path.Base(file), ".yaml")}
	if err := node.Decode(t); err != nil {
		return nil, fault.Wrap(fault.Schema, file, err)
	}
	seen := map[string]bool{}
	for _, p := range t.Params {
		if seen[p.Name] {
			return nil, fault.New(fault.Schema, file, "%s is used twice", p.Name)
		}
		seen[p.Name] = true
	}
	for _, name := range []string{"width", "depth", "height"} {
		if !seen[name] {
			return nil, fault.New(fault.Schema, file, "the parameter %s is missing", name)
		}
	}
	for _, p := range t.Parts {
		if _, ok := t.color(p, nil); !ok {
			return nil, fault.New(fault.Schema, file, "%q is neither a colour nor one of the names in colors", p.Color)
		}
	}
	if _, err := t.Build(nil, nil, false); err != nil {
		return nil, err
	}
	return t, nil
}

// Library returns the templates that come with the program, by name. It is not to be changed.
var Library = sync.OnceValue(func() map[string]*Template {
	entries, err := library.ReadDir("library")
	if err != nil {
		panic(err)
	}
	result := map[string]*Template{}
	for _, e := range entries {
		data, err := library.ReadFile("library/" + e.Name())
		if err != nil {
			panic(err)
		}
		t, _, err := Parse(data, e.Name())
		if err != nil {
			panic(err) // the tests load every template
		}
		t.library = true
		result[t.Name] = t
	}
	return result
})

// Source returns the text of a template of the library.
func Source(name string) ([]byte, error) {
	data, err := library.ReadFile("library/" + name + ".yaml")
	if err != nil {
		return nil, fault.New(fault.Ref, name, "there is no such template; nosquare object list shows them")
	}
	return data, nil
}

// Palette are the colours a part can have.
var Palette = func() map[string]bool {
	document, err := canon.ParseJSON(schema.Source(schema.Model), "")
	if err != nil {
		panic(err)
	}
	names := map[string]bool{}
	for _, n := range document.Get("$defs").Get("palette").Get("enum").Items {
		names[n.Text] = true
	}
	return names
}()

func (t *Template) color(p Part, changed map[string]string) (string, bool) {
	name := cmp.Or(p.Color, "light_wood")
	if own, ok := t.Colors[name]; ok {
		return cmp.Or(changed[name], own), true
	}
	return name, Palette[name]
}

// Param returns a parameter by name, or nil.
func (t *Template) Param(name string) *Param {
	if i := slices.IndexFunc(t.Params, func(p Param) bool { return p.Name == name }); i >= 0 {
		return &t.Params[i]
	}
	return nil
}

// Solid has vertical edges or flat inclined sides between a lower and an upper ring; both are level or, for sloping
// runs, planar, and counter-clockwise seen from above.
type Solid struct{ Bottom, Top []plane.P3 }

// Colored are the solids of one colour.
type Colored struct {
	Color  string
	Solids []Solid
}

// Shape is a built object. Its origin is the middle of the back at the bottom; x runs along the wall as the ring of
// the room does (to the left as seen from the front), y into the room, z up.
type Shape struct {
	Size  [3]float64 // width, depth, height
	Parts []Colored  // sorted by colour
}

// Count is the number of solids.
func (s *Shape) Count() int {
	n := 0
	for _, p := range s.Parts {
		n += len(p.Solids)
	}
	return n
}

// Build computes the solids. given replaces defaults of parameters, colors those of the template; mirror exchanges
// left and right.
func (t *Template) Build(given map[string]float64, colors map[string]string, mirror bool) (*Shape, error) {
	v, err := t.sizes(given)
	if err != nil {
		for _, e := range fault.All(err) {
			located := *e
			located.Code, located.Place = fault.Schema, t.Name
			return nil, &located
		}
	}
	result := &Shape{Size: [3]float64{plane.R1(v["width"]), plane.R1(v["depth"]), plane.R1(v["height"])}}
	if min(result.Size[0], result.Size[1], result.Size[2]) <= 0 {
		return nil, fault.New(fault.Schema, t.Name, "width, depth and height have to be positive")
	}
	byColor := map[string][]Solid{}
	count := 0
	for i, p := range t.Parts {
		solids, err := p.build(v, MaxSolids-count)
		if err != nil {
			for _, e := range fault.All(err) {
				located := *e
				located.Place = strings.TrimSpace(fmt.Sprintf("%s part %d (%s) %s", t.Name, i+1, cmp.Or(p.Name, p.Shape), e.Place))
				return nil, &located
			}
		}
		count += len(solids)
		color, _ := t.color(p, colors)
		byColor[color] = append(byColor[color], solids...)
	}
	for _, color := range slices.Sorted(maps.Keys(byColor)) {
		solids := byColor[color]
		for i := range solids {
			solids[i] = solids[i].intoRoom(v["width"], mirror)
		}
		if len(solids) > 0 {
			result.Parts = append(result.Parts, Colored{color, solids})
		}
	}
	if len(result.Parts) == 0 {
		return nil, fault.New(fault.Schema, t.Name, "the object has no parts with these parameters")
	}
	return result, nil
}

// intoRoom changes from the view from the front to the coordinates of a wall, whose ring runs the other way round.
func (s Solid) intoRoom(width float64, mirror bool) Solid {
	for _, ring := range [][]plane.P3{s.Bottom, s.Top} {
		for i, p := range ring {
			x := width/2 - p[0]
			if mirror {
				x = -x
			}
			ring[i] = plane.P3{x, p[1], p[2]}.Round()
		}
	}
	if !mirror {
		slices.Reverse(s.Bottom)
		slices.Reverse(s.Top)
	}
	return s
}
