package survey

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
)

// A planned rebuilding of a roof beside the roof as it is. The plan is kept as what somebody would type into the form, on
// the roof itself, and is no input of anything: geometry, heat and quantities go on with what is built. What it would
// change is computed again whenever somebody looks at it. There is one plan for each roof.

// What to do with the plan of a roof, in LayersArgs and LayersEdit.
const (
	PlanKeep = "keep" // the layers are the plan, nothing is built
	PlanDrop = "drop" // the plan goes, the roof stays as it is
	PlanDone = "done" // the work is done: the layers are built and the plan goes
)

// RoofPlan is a plan as the page shows it.
type RoofPlan struct {
	Side   string      `json:"side,omitempty"` // the only side it is about
	Work   string      `json:"work"`           // inside or outside, as in LayersEdit
	Stays  string      `json:"stays"`
	Layers []RoofLayer `json:"layers"` // from inside to outside
	Total  *RoofValue  `json:"total,omitempty"`
	// Today are the layers as built, when those of the page are of another side.
	Today  []RoofLayer   `json:"today,omitempty"`
	Effect *LayersEffect `json:"effect,omitempty"`
	// Changed says that the layers as built are others than when the plan was made. What the plan leaves as it was has the
	// values of today; Clashes are what both have changed.
	Changed bool        `json:"changed,omitempty"`
	Clashes []PlanClash `json:"clashes,omitempty"`
	// Problem says why nobody can tell any more what the plan would change.
	Problem string `json:"problem,omitempty"`
}

// keptPlan is the property building.PlannedLayers.
type keptPlan struct {
	LayersArgs
	Was builtLayers `json:"was"` // when the plan was made
}

// builtLayers is what is recorded of the layers of a roof or a side.
type builtLayers struct {
	Layers []RoofLayer `json:"layers"`
	Total  *RoofValue  `json:"total,omitempty"`
}

// PlanClash is something that was recorded of the roof after the plan was made, and that the plan would replace.
type PlanClash struct {
	Layer    string `json:"layer,omitempty"` // empty: the whole roof or side
	Function string `json:"function,omitempty"`
	// What is thickness, width, spacing, material, between or function; new for a layer that the plan does not have, gone for
	// one that is no longer there and that the plan has, and order when the layers lie in another order.
	What    string     `json:"what"`
	Today   *RoofValue `json:"today,omitempty"`
	Planned *RoofValue `json:"planned,omitempty"`
	// Is and Then are the same for what is no number.
	Is   string `json:"is,omitempty"`
	Then string `json:"then,omitempty"`
}

// plannedFor reads the plan of a roof; nil when there is none.
func plannedFor(e *building.Element) (*keptPlan, error) {
	value, some := e.Props[building.PlannedLayers]
	if !some || value == nil {
		return nil, nil
	}
	unreadable := fault.New(fault.Usage, e.ID, "the plan for this roof cannot be read; discard it and make a new one")
	data, err := json.Marshal(value)
	if err != nil {
		return nil, unreadable
	}
	var p keptPlan
	if json.Unmarshal(data, &p) != nil || p.Stays == "" || len(p.Layers) == 0 || p.LayersArgs.check() != nil {
		return nil, unreadable
	}
	p.Roof, p.Plan = e.ID, ""
	return &p, nil
}

// builtSide is where a side has its layers from: itself, or the roof.
func builtSide(e *building.Element, side string) string {
	if side != "" && buildUpOf(e, side) == nil {
		return ""
	}
	return side
}

// builtNow is what is recorded today of the layers of a roof or a side.
func (s *state) builtNow(e *building.Element, side string) builtLayers {
	b := builtLayers{Layers: s.layersOf(e, builtSide(e, side))}
	for i := range b.Layers {
		if b.Layers[i].Material == unknownLayers {
			b.Layers[i].Material = ""
		}
	}
	if o := countingRow(s.dimensions(wholeOf(e, side), "thickness")); o != nil {
		b.Total = layerValue(o)
	}
	return b
}

func (b *builtLayers) layer(id string) *RoofLayer {
	for i := range b.Layers {
		if id != "" && b.Layers[i].ID == id {
			return &b.Layers[i]
		}
	}
	return nil
}

func (b *builtLayers) same(o builtLayers) bool {
	return equalValue(b.Total, o.Total) && slices.EqualFunc(b.Layers, o.Layers, func(x, y RoofLayer) bool {
		return x.ID == y.ID && x.Function == y.Function && x.Material == y.Material && x.Between == y.Between &&
			equalValue(x.Thickness, y.Thickness) && equalValue(x.Width, y.Width) && equalValue(x.Spacing, y.Spacing)
	})
}

// equalValue goes as far as the form shows a value, 0.0001 mm.
func equalValue(a, b *RoofValue) bool {
	shown := func(v *RoofValue) RoofValue { return RoofValue{Value: math.Round(v.Value * 1e4), Source: v.Source} }
	return a == b || a != nil && b != nil && shown(a) == shown(b)
}

// texts are the parts of a layer that are no numbers, and numbers the others.
func (l *RoofLayer) texts() map[string]*string {
	return map[string]*string{"function": &l.Function, "material": &l.Material, "between": &l.Between}
}

func (l *RoofLayer) numbers() map[string]**RoofValue {
	return map[string]**RoofValue{"thickness": &l.Thickness, "width": &l.Width, "spacing": &l.Spacing}
}

// again are the arguments of a plan for the roof as it is today. What the plan left as it was when it was made has the
// value of today. A layer that is no longer there is a new one.
func (p *keptPlan) again(today builtLayers) *LayersArgs {
	a := p.LayersArgs
	a.Layers = slices.Clone(a.Layers)
	for i := range a.Layers {
		l := &a.Layers[i]
		is, was := today.layer(l.ID), p.Was.layer(l.ID)
		if is == nil {
			l.ID = ""
		}
		if is == nil || was == nil {
			continue
		}
		then, before := is.texts(), was.texts()
		for name, text := range l.texts() {
			if *text == *before[name] {
				*text = *then[name]
			}
		}
		values, old := is.numbers(), was.numbers()
		for name, v := range l.numbers() {
			if equalValue(*v, *old[name]) {
				*v = *values[name]
			}
		}
	}
	if equalValue(a.Total, p.Was.Total) {
		a.Total = today.Total
	}
	return &a
}

// clashes are what was recorded after the plan was made and would not be there any more with these layers and this total.
func (p *keptPlan) clashes(now *state, today builtLayers, layers []RoofLayer, total *RoofValue) (list []PlanClash) {
	then := builtLayers{Layers: slices.Clone(layers), Total: total}
	for i := range then.Layers { // as people call it, when it comes from a form
		l, is := &then.Layers[i], today.layer(then.Layers[i].ID)
		if is == nil {
			is = &RoofLayer{}
		}
		l.Material, l.Between = now.materialAgain(l.Material, is.Material), now.materialAgain(l.Between, is.Between)
	}
	for i := range today.Layers {
		is := &today.Layers[i]
		was, l := p.Was.layer(is.ID), then.layer(is.ID)
		if was == nil {
			if l == nil {
				list = append(list, PlanClash{Layer: is.ID, Function: is.Function, What: "new", Today: is.Thickness, Is: is.Material})
			}
			continue
		}
		planned := &RoofLayer{}
		if l != nil {
			planned = l
		}
		for _, name := range []string{"function", "material", "between"} {
			if text := *is.texts()[name]; text != "" && text != *was.texts()[name] && text != *planned.texts()[name] {
				list = append(list, PlanClash{Layer: is.ID, Function: is.Function, What: name, Is: text, Then: *planned.texts()[name]})
			}
		}
		for _, name := range []string{"thickness", "width", "spacing"} {
			if v := *is.numbers()[name]; v != nil && !equalValue(v, *was.numbers()[name]) && !equalValue(v, *planned.numbers()[name]) {
				list = append(list, PlanClash{Layer: is.ID, Function: is.Function, What: name, Today: v, Planned: *planned.numbers()[name]})
			}
		}
	}
	for _, was := range p.Was.Layers {
		if today.layer(was.ID) == nil && slices.ContainsFunc(then.Layers, func(l RoofLayer) bool {
			return today.layer(l.ID) == nil && l.Function == was.Function && l.Material == was.Material
		}) {
			list = append(list, PlanClash{Layer: was.ID, Function: was.Function, What: "gone", Planned: was.Thickness, Then: was.Material})
		}
	}
	order := func(b, other, third *builtLayers) (ids []string) { // of the layers that all three have
		for _, l := range b.Layers {
			if other.layer(l.ID) != nil && third.layer(l.ID) != nil {
				ids = append(ids, l.ID)
			}
		}
		return ids
	}
	if is := order(&today, &p.Was, &then); !slices.Equal(is, order(&p.Was, &today, &then)) && !slices.Equal(is, order(&then, &today, &p.Was)) {
		list = append(list, PlanClash{What: "order"})
	}
	if today.Total != nil && !equalValue(today.Total, p.Was.Total) && !equalValue(today.Total, total) {
		list = append(list, PlanClash{What: "thickness", Today: today.Total, Planned: total})
	}
	return list
}

// remark is a clash as an AI client reads it.
func (c *PlanClash) remark() string {
	value := func(v *RoofValue, text string) string {
		if v != nil {
			return strings.TrimSpace(fmt.Sprintf("%s %g mm (%s)", text, v.Value, v.Source))
		}
		return cmp.Or(text, "nothing")
	}
	of := " of the layer " + c.Layer
	if c.Layer == "" {
		of = " of the whole"
	}
	switch c.What {
	case "new":
		return fmt.Sprintf("the layer %s, %s, was entered after the plan was made, and the plan does not have it: it is removed", c.Layer, value(c.Today, c.Is))
	case "gone":
		return fmt.Sprintf("the layer %s, %s, is no longer there, and the plan still has it: it is entered again", c.Layer, value(c.Planned, c.Then))
	case "order":
		return "the layers were put in another order after the plan was made: the order of the plan counts"
	}
	return fmt.Sprintf("the %s%s was recorded as %s after the plan was made: the plan replaces it by %s", c.What, of, value(c.Today, c.Is), value(c.Planned, c.Then))
}

// named are clashes with materials as people call them.
func (s *state) named(list []PlanClash, lang string) []PlanClash {
	for i := range list {
		if c := &list[i]; c.What != "function" {
			c.Is, c.Then = s.materialName(c.Is, lang), s.materialName(c.Then, lang)
		}
	}
	return list
}

// readPlan is the plan as the page shows it. What it changes takes a second computation, so only somebody who looks at
// the plan asks for it.
func (j *job) readPlan(ctx context.Context, now *state, e *building.Element, page *LayersPage, effect bool) (*RoofPlan, error) {
	kept, err := plannedFor(e)
	if err != nil {
		return &RoofPlan{Layers: []RoofLayer{}, Problem: fault.All(err)[0].In(j.Input.Tool.Language).Message}, nil
	}
	if kept == nil {
		return nil, nil
	}
	lang := page.lang
	today := now.builtNow(e, kept.Side)
	args := kept.again(today)
	p := &RoofPlan{Side: args.Side, Stays: args.Stays, Total: args.Total, Changed: !today.same(kept.Was),
		Clashes: now.named(kept.clashes(now, today, args.Layers, args.Total), lang),
		Work:    map[string]string{RoofOutside: "inside", RoofInside: "outside"}[args.Stays]}
	named := func(layers []RoofLayer) (list []RoofLayer) {
		for _, l := range layers {
			l.Material, l.Between = now.materialName(l.Material, lang), now.materialName(l.Between, lang)
			list = append(list, l)
		}
		return list
	}
	p.Layers = named(args.Layers)
	if args.Side != page.Side {
		p.Today = named(now.layersOf(e, builtSide(e, args.Side)))
	}
	if !effect {
		return p, nil
	}
	after, withdrawn, _, err := j.relayered(ctx, now, args)
	if err != nil {
		if code := fault.CodeOf(err); code != fault.Usage && code != fault.Ref && code != fault.Limit {
			return nil, err
		}
		p.Problem = fault.All(err)[0].In(j.Input.Tool.Language).Message
		return p, nil
	}
	p.Effect = j.effect(now, after, e.ID, args.Side, args.Stays)
	p.Effect.Withdrawn = withdrawn
	return p, nil
}

// editPlan does what args ask for with the plan of a roof, except when the work is done: that is a change of the layers.
func (j *job) editPlan(ctx context.Context, now *state, args *LayersArgs) (*Result, error) {
	roofs := j.roofs(now.b)
	i := slices.IndexFunc(roofs, func(e *building.Element) bool { return e.ID == args.Roof })
	if i < 0 {
		return nil, fault.New(fault.Ref, "roof", "there is no roof %q", args.Roof)
	}
	e := roofs[i]
	b := &roomBuilder{editor: newEditor(now.files), now: now, taken: map[string]bool{}}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed}
	if args.Plan == PlanDrop {
		if e.Props[building.PlannedLayers] == nil {
			return nil, fault.New(fault.Usage, args.Roof, "there is no plan for this roof")
		}
		if err := b.setPlan(e.ID, nil); err != nil {
			return nil, err
		}
		c.Remarks = []string{"the plan is discarded; the roof stays as it is recorded"}
		return j.changed(ctx, now, b.write(), c)
	}

	built := now.layersOf(e, builtSide(e, args.Side))
	switch {
	case args.Stays == "":
		return nil, fault.New(fault.Usage, "stays", "a plan is about work that is still to be done: say whether the roof is rebuilt from inside or from outside")
	case len(args.Layers) == 0:
		return nil, fault.New(fault.Usage, "layers", "a plan needs the layers that the roof is to have")
	case len(built) == 0:
		return nil, fault.New(fault.Usage, args.Roof, "first enter what the roof is made of today; without that nobody can say what the plan would change")
	}
	after, withdrawn, _, err := j.relayered(ctx, now, args) // what could not be built is no plan
	if err != nil {
		return nil, err
	}
	c.RoofLayers = j.effect(now, after, args.Roof, args.Side, args.Stays)
	c.RoofLayers.Withdrawn = withdrawn
	if old, wrong := plannedFor(e); old != nil || wrong != nil {
		c.Remarks = append(c.Remarks, "the plan that was there for this roof is replaced")
		if old != nil && old.Side == args.Side { // the new plan begins with the roof of today, so nothing names them later
			clashes := old.clashes(now, now.builtNow(e, old.Side), args.Layers, args.Total)
			for i := range clashes {
				c.Remarks = append(c.Remarks, clashes[i].remark())
			}
			if len(clashes) > 0 {
				c.Remarks = append(c.Remarks, "ask now which of these values is right: when this plan is done, nothing names them again")
			}
		}
	}
	c.Remarks = append(c.Remarks, j.layersLost(now, args, withdrawn)...)
	c.Remarks = append(append(c.Remarks, c.RoofLayers.remarks()...),
		"this is kept as a plan: roof_layers says what it would change; the roof that is stored as built, its drawings, quantities and heat loss stay as they are", layersRemark)

	kept := keptPlan{LayersArgs: *args, Was: now.builtNow(e, args.Side)}
	kept.Roof, kept.Plan, kept.Layers = "", "", slices.Clone(args.Layers)
	for i := range kept.Layers {
		l := &kept.Layers[i]
		var before RoofLayer
		if k := slices.IndexFunc(built, func(x RoofLayer) bool { return x.ID == l.ID }); k >= 0 {
			before = built[k]
		}
		l.Material, l.Between = now.materialAgain(l.Material, before.Material), now.materialAgain(l.Between, before.Between)
		if l.Material == unknownLayers {
			l.Material = ""
		}
	}
	if err := b.setPlan(e.ID, &kept); err != nil {
		return nil, err
	}
	return j.changed(ctx, now, b.write(), c)
}

// done are the arguments when the work of a plan is done: the layers of the plan, when no others are given.
// The clashes are what that replaces.
func (j *job) done(now *state, args *LayersArgs) (*LayersArgs, []PlanClash, error) {
	if args.Plan == "" {
		return args, nil, nil
	}
	if args.Plan != PlanDone {
		return nil, nil, fault.New(fault.Usage, "plan", "plan is keep, drop or done")
	}
	for _, e := range j.roofs(now.b) {
		if e.ID != args.Roof {
			continue
		}
		kept, err := plannedFor(e)
		if err != nil || kept == nil {
			return nil, nil, cmp.Or(err, error(fault.New(fault.Usage, args.Roof, "there is no plan for this roof")))
		}
		if args.Layers == nil {
			args = kept.again(now.builtNow(e, kept.Side))
			args.Plan = PlanDone
		}
		if args.Side != kept.Side {
			return nil, nil, fault.New(fault.Usage, "side", "the plan is about another part of the roof; enter this work without plan, or the plan with its own side")
		}
		return args, kept.clashes(now, now.builtNow(e, kept.Side), args.Layers, args.Total), nil
	}
	return args, nil, nil
}

// setPlan writes the plan of a roof, or takes it away.
func (b *roomBuilder) setPlan(id string, plan *keptPlan) error {
	path, list, i, err := b.find("element", id)
	if err != nil {
		return err
	}
	roof := list.Items[i]
	props := roof.Get("props")
	b.dirty[path] = true
	if plan == nil {
		if props != nil {
			if props.Delete(building.PlannedLayers); len(props.Keys) == 0 {
				roof.Delete("props")
			}
		}
		return nil
	}
	data, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	node, err := canon.ParseJSON(data, id)
	if err != nil {
		return err
	}
	if props == nil || props.Kind != canon.Map {
		props = fields()
		roof.Set("props", props)
	}
	props.Set(building.PlannedLayers, node)
	return nil
}
