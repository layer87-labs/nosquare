package survey

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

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
	// Changed says that the layers as built are others than when the plan was made.
	Changed bool `json:"changed,omitempty"`
	// Problem says why nobody can tell any more what the plan would change.
	Problem string `json:"problem,omitempty"`
}

// keptPlan is the property building.PlannedLayers.
type keptPlan struct {
	LayersArgs
	Of string `json:"of"` // builtMark when the plan was made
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

// builtMark is the same as long as nothing changes in what is recorded of the layers of a roof or a side.
func (s *state) builtMark(e *building.Element, side string) string {
	from := builtSide(e, side)
	var total *RoofValue
	if o := countingRow(s.dimensions(wholeOf(e, side), "thickness")); o != nil {
		total = layerValue(o)
	}
	data, err := json.Marshal([]any{from, s.layersOf(e, from), total})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// again are the arguments of a plan for the roof as it is now. A layer that is no longer there is a new one.
func (p *keptPlan) again(now *state, e *building.Element) *LayersArgs {
	a := p.LayersArgs
	built := now.layersOf(e, builtSide(e, a.Side))
	a.Layers = slices.Clone(a.Layers)
	for i := range a.Layers {
		if l := &a.Layers[i]; !slices.ContainsFunc(built, func(x RoofLayer) bool { return x.ID == l.ID }) {
			l.ID = ""
		}
	}
	return &a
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
	args := kept.again(now, e)
	p := &RoofPlan{Side: args.Side, Stays: args.Stays, Total: args.Total, Changed: kept.Of != now.builtMark(e, args.Side),
		Work: map[string]string{RoofOutside: "inside", RoofInside: "outside"}[args.Stays]}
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
	}
	c.Remarks = append(c.Remarks, j.layersLost(now, args, withdrawn)...)
	c.Remarks = append(append(c.Remarks, c.RoofLayers.remarks()...),
		"this is kept as a plan: roof_layers says what it would change; the roof that is stored as built, its drawings, quantities and heat loss stay as they are", layersRemark)

	kept := keptPlan{LayersArgs: *args, Of: now.builtMark(e, args.Side)}
	kept.Roof, kept.Plan, kept.Layers = "", "", slices.Clone(args.Layers)
	for i := range kept.Layers {
		l := &kept.Layers[i]
		var before RoofLayer
		if k := slices.IndexFunc(built, func(x RoofLayer) bool { return x.ID == l.ID }); k >= 0 {
			before = built[k]
		}
		l.Material, l.Between = now.materialAgain(l.Material, before.Material), now.materialAgain(l.Between, before.Between)
	}
	if err := b.setPlan(e.ID, &kept); err != nil {
		return nil, err
	}
	return j.changed(ctx, now, b.write(), c)
}

// done are the arguments when the work of a plan is done: the layers of the plan, when no others are given.
func (j *job) done(now *state, args *LayersArgs) (*LayersArgs, error) {
	if args.Plan == "" {
		return args, nil
	}
	if args.Plan != PlanDone {
		return nil, fault.New(fault.Usage, "plan", "plan is keep, drop or done")
	}
	for _, e := range j.roofs(now.b) {
		if e.ID != args.Roof {
			continue
		}
		kept, err := plannedFor(e)
		if err != nil || kept == nil {
			return nil, cmp.Or(err, error(fault.New(fault.Usage, args.Roof, "there is no plan for this roof")))
		}
		if args.Layers == nil {
			args = kept.again(now, e)
			args.Plan = PlanDone
		}
	}
	return args, nil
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
