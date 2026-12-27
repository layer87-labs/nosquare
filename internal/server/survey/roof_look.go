package survey

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/planning"
)

// ToolRoofLook records what a roof looks like: its covering and its colour, and how its eaves and verges are clad.
const ToolRoofLook = "roof_look"

// The kinds of edges of a roof that nothing continues.
const (
	EdgeEaves = "eaves"
	EdgeVerge = "verge" // also the upper edge of a shed roof
)

// Coverings are the materials that the page offers for a roof. Any other one can be recorded as a layer.
var Coverings = []string{"clay tiles", "concrete roof tiles", "slate", "standing seam zinc", "standing seam aluminium", "bitumen sheet", "gravel", "green roof"}

var ownColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// RoofLook is what is recorded about the look of one roof. What is empty nobody has said.
type RoofLook struct {
	Roof string `json:"roof"`
	Name string `json:"name"`
	// Covering is a material of the model, Called what people call it.
	Covering string        `json:"covering,omitempty"`
	Called   string        `json:"called,omitempty"`
	Mixed    bool          `json:"mixed,omitempty"`  // its sides have different ones
	Shared   bool          `json:"shared,omitempty"` // something else has the same layers, so the covering is changed there
	Offered  []Object      `json:"offered"`          // coverings
	Color    string        `json:"color,omitempty"`
	Trim     building.Trim `json:"trim"`
	Edges    []LookEdge    `json:"edges"`
	Flat     bool          `json:"flat,omitempty"`
}

// LookEdge is an edge of a roof that no other plane of it continues.
type LookEdge struct {
	Edge    [2]string      `json:"edge"`
	Kind    string         `json:"kind"`
	Side    int            `json:"side"` // number of the side of the roof
	Name    string         `json:"name,omitempty"`
	Length  float64        `json:"length"`
	Own     *building.Trim `json:"own,omitempty"`     // recorded for this edge alone
	Instead string         `json:"instead,omitempty"` // why a level box is not drawn, see geometry.SideTrim
}

// LookArgs are what ToolRoofLook takes. Without Covering that stays as it is, and an empty one means that nobody knows it.
// What is not among Edges is like the rest.
type LookArgs struct {
	Roof     string        `json:"roof"`
	Covering *string       `json:"covering,omitempty"`
	Color    string        `json:"color"`
	Trim     building.Trim `json:"trim"`
	Edges    []LookSaid    `json:"edges,omitempty"`
}

// LookSaid is what somebody has said about one edge.
type LookSaid struct {
	Edge [2]string     `json:"edge"`
	Trim building.Trim `json:"trim"`
}

// coveringOf is the outermost covering among the layers of a roof, or nothing.
func (s *state) coveringOf(e *building.Element) *building.Layer {
	if e.BuildUp == nil {
		return nil
	}
	layers := s.buildUp(*e.BuildUp).Layers
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].Function == "covering" {
			return &layers[i]
		}
	}
	return nil
}

func (j *job) roofLooks(now *state) (looks []RoofLook) {
	g, lang := now.result.Geometry, i18n.Language(j.Input.Tool.Language)
	slopes := planning.Slopes(now.b, g, lang)
	for _, r := range g.Roofs {
		e := now.b.Element(r.ID)
		if t, _ := now.b.Registry.Type(r.Type); r.State == building.Removed || e == nil || t.Appearance == "glass" {
			continue
		}
		one := RoofLook{Roof: r.ID, Name: cmp.Or(e.Names[lang], colorOf(e.Name), i18n.T(lang, "Roof")), Color: e.CoveringColor, Flat: true}
		if e.Trim != nil {
			one.Trim = *e.Trim
		}
		if layer := now.coveringOf(e); layer != nil {
			one.Covering, one.Shared = layer.Material, now.sharesLayers(e, "")
		} else {
			for i, p := range e.Planes {
				material := colorOf(p.Material)
				if i == 0 {
					one.Covering = material
				}
				one.Mixed = one.Mixed || material != one.Covering
			}
		}
		if one.Mixed || one.Covering == unknownLayers {
			one.Covering = ""
		}
		one.Called = now.materialName(one.Covering, lang)
		for _, m := range Coverings {
			one.Offered = append(one.Offered, Object{ID: m, Name: now.materialName(m, lang)})
		}
		for i := range r.Planes {
			x := &r.Planes[i]
			one.Flat = one.Flat && x.Pitch < flatRoof
			k := slices.IndexFunc(slopes, func(s planning.Slope) bool { return s.Roof == r.ID && s.Plane == x.ID })
			for side := range x.Ring {
				edge := LookEdge{Edge: x.Edge(side), Kind: EdgeVerge, Length: plane.R1(plane.Dist(x.Ring[side].Plan(), x.Ring[(side+1)%len(x.Ring)].Plan()))}
				if edge.Length < 100 || !free(e, edge.Edge) {
					continue
				}
				if slices.ContainsFunc(x.Eaves, func(e geometry.Eaves) bool { return e.Side == side }) {
					edge.Kind = EdgeEaves
				}
				if k >= 0 {
					edge.Side, edge.Name = slopes[k].Number, wayOf(slopes[k], lang)
				}
				if at := slices.IndexFunc(e.Trims, func(t building.EdgeTrim) bool { return t.At(edge.Edge[0], edge.Edge[1]) }); at >= 0 {
					edge.Own = &e.Trims[at].Trim
				}
				if at := slices.IndexFunc(x.Trims, func(t geometry.SideTrim) bool { return t.Side == side }); at >= 0 {
					edge.Instead = x.Trims[at].Instead
				}
				one.Edges = append(one.Edges, edge)
			}
		}
		looks = append(looks, one)
	}
	return looks
}

// flatRoof is the pitch in degrees below which a roof is drawn without tiles and boards.
const flatRoof = 8

// free says of an edge that only one plane of the roof has it.
func free(e *building.Element, edge [2]string) bool {
	count := 0
	for _, p := range e.Planes {
		for k, a := range p.Points {
			if (building.Eaves{Edge: edge[:]}).At(a, p.Points[(k+1)%len(p.Points)]) {
				count++
			}
		}
	}
	return count == 1
}

func trimKnown(t building.Trim) bool {
	return slices.Contains([]string{"", building.TrimWood, building.TrimMetal, building.TrimPlaster, building.TrimNone}, t.Front) &&
		slices.Contains([]string{"", building.BelowSlope, building.BelowLevel, building.BelowOpen}, t.Below) &&
		slices.Contains([]string{"", building.TrimWood, building.TrimMetal, building.TrimPlaster}, t.Material) && colorKnown(t.Color)
}

func colorKnown(color string) bool {
	return color == "" || slices.Contains(building.Colors, color) || ownColor.MatchString(color)
}

func trimNode(t building.Trim, pairs ...any) *canon.Node {
	for _, x := range [][2]string{{"front", t.Front}, {"below", t.Below}, {"material", t.Material}, {"color", t.Color}} {
		if x[1] != "" {
			pairs = append(pairs, x[0], x[1])
		}
	}
	return fields(pairs...)
}

func (j *job) lookWrite(ctx context.Context, now *state) (*Result, error) {
	var args LookArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	looks := j.roofLooks(now)
	i := slices.IndexFunc(looks, func(r RoofLook) bool { return r.Roof == args.Roof })
	if i < 0 {
		return nil, fault.New(fault.Ref, args.Roof, "there is no roof of this name whose look can be entered")
	}
	was := looks[i]
	if !colorKnown(args.Color) || !trimKnown(args.Trim) {
		return nil, fault.New(fault.Usage, args.Roof, "choose one of the colours and ways to clad the edge; a colour of your own is written like #7a3b2e")
	}
	list := nodes()
	for _, x := range args.Edges {
		if !trimKnown(x.Trim) || !slices.ContainsFunc(was.Edges, func(y LookEdge) bool { return y.Edge == x.Edge }) {
			return nil, fault.New(fault.Usage, args.Roof, "choose how each edge is clad")
		}
		if x.Trim != (building.Trim{}) {
			list.Items = append(list.Items, trimNode(x.Trim, "edge", x.Edge[:]))
		}
	}
	b := &roomBuilder{editor: newEditor(now.files), now: now, taken: map[string]bool{}}
	path, elements, at, err := b.find("element", args.Roof)
	if err != nil {
		return nil, err
	}
	roof, e := elements.Items[at], now.b.Element(args.Roof)
	for _, x := range e.Trims { // of an edge that is not in the form
		if !slices.ContainsFunc(was.Edges, func(y LookEdge) bool { return x.At(y.Edge[0], y.Edge[1]) }) {
			list.Items = append(list.Items, trimNode(x.Trim, "edge", x.Edge))
		}
	}
	set := func(key string, value *canon.Node, given bool) {
		if given {
			roof.Set(key, value)
		} else {
			roof.Delete(key)
		}
	}
	set("covering_color", canon.NewString(args.Color), args.Color != "")
	set("trim", trimNode(args.Trim), args.Trim != building.Trim{})
	set("trims", list, len(list.Items) > 0)
	b.dirty[path] = true
	if args.Covering != nil {
		if err := b.covering(e, roof, &was, strings.TrimSpace(*args.Covering)); err != nil {
			return nil, err
		}
	}
	return j.changed(ctx, now, b.write(), Change{NeedsConfirm: !j.Input.Tool.Confirmed})
}

// covering changes the material of the covering where it is recorded: in the layers of the roof, or on its sides.
func (b *roomBuilder) covering(e *building.Element, roof *canon.Node, was *RoofLook, name string) error {
	material := b.now.materialAgain(name, was.Covering)
	switch {
	case material == was.Covering && !was.Mixed:
		return nil
	case utf8.RuneCountInString(material) > longestName:
		return fault.New(fault.Usage, "layers", "the name of a material has at most %d characters", longestName)
	case was.Shared:
		return fault.New(fault.Usage, e.ID, "something else has the same layers as this roof; change the covering there")
	}
	if layer := b.now.coveringOf(e); layer != nil {
		root, err := b.editor.root(buildingFile)
		if err != nil {
			return err
		}
		for _, up := range root.Get("build_ups").Items {
			if text(up, "id") != *e.BuildUp {
				continue
			}
			for _, l := range up.Get("layers").Items {
				if text(l, "id") == layer.ID {
					l.Set("material", canon.NewString(cmp.Or(material, unknownLayers)))
				}
			}
		}
		b.dirty[buildingFile] = true
		return nil
	}
	for _, p := range roof.Get("planes").Items {
		if material == "" {
			p.Delete("material")
		} else {
			p.Set("material", canon.NewString(material))
		}
	}
	return nil
}
