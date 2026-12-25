package survey

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/storage"
)

// The layers of a roof typed in by hand. What somebody has given is kept as dimensions of the layers, each with its
// source. The page can show what a change does to the roof and to the rooms below it before anything is stored.

const (
	ToolLayersPage = "roof_layers_page" // the layers that are there, or what a draft of them would change
	ToolLayersForm = "roof_layers_write"

	mostLayers    = 30
	longestName   = 100       // characters of a material, as in the form
	unknownLayers = "unknown" // a material that nobody has named
)

// LayerKinds are the kinds of layers in the order in which they usually lie, from outside to inside.
var LayerKinds = []string{"covering", "battens", "counter_battens", "membrane", "sarking", "rafters", "insulation", "air", "boards", "cladding", "plaster"}

// RoofLayer is one layer. What is missing is not known.
type RoofLayer struct {
	// ID is empty for a new one.
	ID       string `json:"id,omitempty" jsonschema:"of a layer that is there, so that its measurements stay with it; leave it out for a new one"`
	Function string `json:"function" jsonschema:"of a roof: covering, battens, counter_battens, membrane, sarking (a layer on the rafters), rafters, insulation, air, boards, cladding or plaster"`
	Material string `json:"material,omitempty" jsonschema:"as people call it; leave it out when nobody knows"`
	// Between is for rafters and battens alone, as Width and Spacing.
	Between   string     `json:"between,omitempty" jsonschema:"rafters, battens and joists: what fills the spaces, air when they are empty; leave it out when nobody knows"`
	Thickness *RoofValue `json:"thickness,omitempty" jsonschema:"mm; leave it out when nobody knows"`
	Width     *RoofValue `json:"width,omitempty" jsonschema:"rafters, battens and joists: width of one, mm"`
	Spacing   *RoofValue `json:"spacing,omitempty" jsonschema:"rafters, battens and joists: from the middle of one to the next, mm"`
	// what the model calls both, for whoever reads them; they count for nothing when they come back
	Recorded        string `json:"recorded_material,omitempty" jsonschema:"only in answers: the name of material in the model"`
	RecordedBetween string `json:"recorded_between,omitempty" jsonschema:"only in answers: the name of between in the model"`
}

func (l *RoofLayer) ribs() bool {
	return l.Function == "joists" || (&geometry.WallLayer{Function: l.Function}).Ribs()
}

func (l *RoofLayer) values() map[string]*RoofValue {
	if !l.ribs() {
		return map[string]*RoofValue{"thickness": l.Thickness}
	}
	return map[string]*RoofValue{"thickness": l.Thickness, "width": l.Width, "spacing": l.Spacing}
}

// LayersArgs are the layers as they should be, from inside to outside.
type LayersArgs struct {
	Roof string `json:"roof"`
	// Side is a plane that gets layers of its own; empty for all that have those of the roof. Without layers it is built
	// like the roof again.
	Side   string      `json:"side,omitempty"`
	Layers []RoofLayer `json:"layers"`
	Total  *RoofValue  `json:"total,omitempty"`
	// Stays is the side that keeps its place when the roof is rebuilt: RoofInside or RoofOutside. Empty means that the roof
	// has been like this all along, and only its description changes.
	Stays string `json:"stays,omitempty"`
	// Plan is what this has to do with the plan of the roof, one of the Plan constants; empty when nothing.
	Plan string `json:"plan,omitempty"`
}

// LayersEdit is what an AI client sends. It has to say whether anything is built, which the form asks for as well.
type LayersEdit struct {
	Roof   string      `json:"roof" jsonschema:"id of the roof, as in read_model part=roof_layers"`
	Work   string      `json:"work,omitempty" jsonschema:"needed unless plan is drop, or done without layers. none: the roof has been like this all along and only its description changes, so its heights stay; inside: it is rebuilt from inside and the covering stays; outside: it is rebuilt from outside and the slope in the rooms stays. Ask the person, never choose for them"`
	Side   string      `json:"side,omitempty" jsonschema:"only when one side of the roof is built differently: its id, as in sides. An empty list of layers makes it like the roof again"`
	Layers []RoofLayer `json:"layers,omitempty" jsonschema:"needed unless plan is drop or done. All layers from inside to outside, also those that stay as they are: one that is missing is removed, and a value that is missing is withdrawn"`
	Total  *RoofValue  `json:"total,omitempty" jsonschema:"thickness of the whole roof, or of the whole side when side is given, in mm, only when somebody has given it, for example a plan; never the sum of the layers"`
	Plan   string      `json:"plan,omitempty" jsonschema:"for work that is only planned. keep: these layers are the one plan of this roof, and nothing that is stored as built changes; drop: the plan is given up; done: the work is done, so its layers count as built from now on and the plan goes, as it was planned when layers is left out, else with the layers given here. Leave it out when the layers are built already"`
}

func (e *LayersEdit) args() (*LayersArgs, error) {
	stays, ok := map[string]string{"none": "", "inside": RoofOutside, "outside": RoofInside}[e.Work]
	switch {
	case !slices.Contains([]string{"", PlanKeep, PlanDrop, PlanDone}, e.Plan):
		return nil, fault.New(fault.Usage, "plan", "plan is keep, drop or done")
	case e.Plan == PlanDrop && (e.Layers != nil || e.Total != nil || e.Side != "" || e.Work != ""):
		return nil, fault.New(fault.Usage, "plan", "to give the plan up, send only the roof and plan; layers, total, side and work do not count then")
	case e.Plan == PlanDone && e.Layers == nil && (e.Total != nil || e.Side != "" || e.Work != ""):
		return nil, fault.New(fault.Usage, "plan", "to enter the work as it was planned, send only the roof and plan; when something was built differently, send work and all layers too, and total and side if they are needed")
	case e.Plan == PlanDrop, e.Plan == PlanDone && e.Layers == nil:
		return &LayersArgs{Roof: e.Roof, Plan: e.Plan}, nil
	case !ok:
		return nil, fault.New(fault.Usage, "work", "say whether the roof has been like this all along (none) or is rebuilt from inside or outside; ask the person")
	case e.Layers == nil:
		return nil, fault.New(fault.Usage, "layers", "give all layers of the roof, from inside to outside")
	}
	return &LayersArgs{Roof: e.Roof, Side: e.Side, Layers: e.Layers, Total: e.Total, Stays: stays, Plan: e.Plan}, nil
}

// LayersPageArgs choose a roof, or ask what a draft would change.
type LayersPageArgs struct {
	Roof  string      `json:"roof,omitempty"`
	Side  string      `json:"side,omitempty"`
	Draft *LayersArgs `json:"draft,omitempty"`
}

// LayersPage is what ToolLayersPage answers.
type LayersPage struct {
	Roofs     []Object      `json:"roofs"`
	Roof      string        `json:"roof,omitempty"`
	Name      string        `json:"name,omitempty"`
	Sides     []LayersSide  `json:"sides"`
	Side      string        `json:"side,omitempty"`    // the one that this is about; empty: the roof
	Like      bool          `json:"like,omitempty"`    // of a side: it has no layers of its own, so these are those of the roof
	Layered   bool          `json:"layered,omitempty"` // of a side: the roof has layers, so what is given for all of it does not count here
	Shared    bool          `json:"shared,omitempty"`  // something else has the same layers, so the form leaves them alone
	Others    bool          `json:"others,omitempty"`  // a side of the roof has layers of its own, which are not shown
	Layers    []RoofLayer   `json:"layers"`            // from inside to outside
	Base      []RoofLayer   `json:"base,omitempty"`    // of a side with its own: those of the roof
	Total     *RoofValue    `json:"total,omitempty"`
	Thick     LayersThick   `json:"thick"`
	Kinds     []Object      `json:"kinds"`
	Materials []string      `json:"materials"`
	Airs      []string      `json:"airs"`             // what is only air, under all of its names, for a drawing
	Effect    *LayersEffect `json:"effect,omitempty"` // of the draft
	Plan      *RoofPlan     `json:"plan,omitempty"`   // the one plan of the roof, also when it is about another side

	lang string
}

// LayersSide is a side of a roof.
type LayersSide struct {
	ID  string `json:"id"`
	Own bool   `json:"own,omitempty"` // it has layers of its own
}

// LayersThick is how thick the sides of a roof are that have its layers.
type LayersThick struct {
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
	Known bool    `json:"known"`
	Basis string  `json:"basis"`
	// Sum is what the layers add up to when that does not fit the thickness recorded for the whole.
	Sum *float64 `json:"sum,omitempty"`
	// Whole is that thickness, which was given for this roof, or for a side of it.
	Whole  *float64 `json:"whole,omitempty"`
	OfRoof bool     `json:"of_roof,omitempty"`
}

// LayersEffect is what a draft changes.
type LayersEffect struct {
	Before LayersThick `json:"before"`
	After  LayersThick `json:"after"`
	// Inside and Outside are how far both sides of the roof move straight up, in mm; absent when nobody knows.
	Inside    *float64     `json:"inside,omitempty"`
	Outside   *float64     `json:"outside,omitempty"`
	Rooms     []LayersRoom `json:"rooms,omitempty"`     // whose height changes
	Withdrawn *RoofValue   `json:"withdrawn,omitempty"` // the thickness of the whole from before the work
	Clashes   []PlanClash  `json:"clashes,omitempty"`   // of a draft of the plan
}

// LayersRoom is a room below the roof: its lowest and its highest place, before and after.
type LayersRoom struct {
	Name   string     `json:"name"`
	Before [2]float64 `json:"before"`
	After  [2]float64 `json:"after"`
	// Fixed says that the ceiling does not follow the slope once the layers are stored: its height was recorded for itself.
	Fixed bool `json:"fixed,omitempty"`
}

func (a *LayersArgs) check() error {
	if a.Stays != "" && a.Stays != RoofInside && a.Stays != RoofOutside {
		return fault.New(fault.Usage, "stays", "either the inside or the outside of the roof stays")
	}
	if len(a.Layers) > mostLayers {
		return fault.New(fault.Usage, "layers", "this form takes at most %d layers", mostLayers)
	}
	limits := map[string][2]float64{"thickness": {0.1, 1000}, "width": {5, 1000}, "spacing": {20, 5000}}
	right := func(v *RoofValue, name string) error {
		if v == nil {
			return nil
		}
		if !slices.Contains([]string{"survey", "plan", "statement", "assumption"}, v.Source) {
			return fault.New(fault.Usage, name, "say for every measure whether it is measured, told, read off a plan or estimated")
		}
		if low, high := limits[name][0], limits[name][1]; !(v.Value >= low && v.Value <= high) {
			switch name {
			case "width":
				return fault.New(fault.Usage, name, "rafters, beams and battens are between %g and %g mm wide", low, high)
			case "spacing":
				return fault.New(fault.Usage, name, "from the middle of one rafter, beam or batten to the next it is between %g and %g mm", low, high)
			}
			return fault.New(fault.Usage, name, "a layer is between %g and %g mm thick", low, high)
		}
		return nil
	}
	seen := map[string]bool{}
	for i := range a.Layers {
		l := &a.Layers[i]
		if l.ID != "" && seen[l.ID] {
			return fault.New(fault.Usage, "layers", "a layer is there twice")
		}
		seen[l.ID] = true
		if !l.ribs() && (l.Between != "" || l.Width != nil || l.Spacing != nil) {
			return fault.New(fault.Usage, "layers", "only rafters, beams and battens have a width, a spacing and something between them")
		}
		for _, name := range []string{"thickness", "width", "spacing"} { // in this order, so that the answer is always the same
			if err := right(l.values()[name], name); err != nil {
				return err
			}
		}
		if l.Width != nil && l.Spacing != nil && l.Width.Value > l.Spacing.Value {
			return fault.New(fault.Usage, "spacing", "rafters, beams or battens cannot be wider (%g mm) than it is from the middle of one to the next (%g mm)", l.Width.Value, l.Spacing.Value)
		}
	}
	if a.Total != nil && !(a.Total.Value >= roofLimits[RoofThickness][0] && a.Total.Value <= roofLimits[RoofThickness][1]) {
		return fault.New(fault.Usage, RoofThickness, "a roof is between 2 cm and 1 m thick")
	}
	return right(a.Total, "thickness")
}

// layerValue is a row as the form shows it.
func layerValue(o *observation.Observation) *RoofValue {
	v := valueOf(o)
	if o.Source == "statement" {
		v.Source = "statement"
	}
	return &v
}

// layerDoubt is the uncertainty in mm of a measure of a layer.
func layerDoubt(source string) float64 {
	return map[string]float64{"survey": 2, "plan": 5, "statement": 10, "assumption": 20}[source]
}

func (s *state) dimensions(target, param string) (rows []*observation.Observation) {
	for _, o := range s.b.Observations {
		if o.Kind == observation.Dimension && o.Param == param && o.Target.ID == target {
			rows = append(rows, o)
		}
	}
	return rows
}

// countingRow is the row that says most: the class first, then the smaller uncertainty.
func countingRow(rows []*observation.Observation) (best *observation.Observation) {
	for _, o := range rows {
		if best == nil || o.Provenance() == best.Provenance() && o.Sigma < best.Sigma ||
			o.Provenance() != best.Provenance() && observation.Weakest(o.Provenance(), best.Provenance()) == best.Provenance() {
			best = o
		}
	}
	return best
}

// buildUpOf names the layers of a roof, or those that one of its sides has for itself.
func buildUpOf(e *building.Element, side string) *string {
	if side == "" {
		return e.BuildUp
	}
	for _, p := range e.Planes {
		if p.ID == side && p.BuildUp != nil && (e.BuildUp == nil || *p.BuildUp != *e.BuildUp) {
			return p.BuildUp
		}
	}
	return nil
}

// wholeOf is what a thickness of a whole roof, or of a whole side, is recorded on.
func wholeOf(e *building.Element, side string) string {
	if side == "" {
		return e.ID
	}
	return e.ID + "/" + side
}

// ofLayer are the rows about a layer that count: those of this roof, or else those of its build-up. What was said of the
// roof is not said of a side with layers of its own.
func (s *state) ofLayer(e *building.Element, side, layer, param string) []*observation.Observation {
	if rows := s.dimensions(e.ID+"/"+layer, param); side == "" && len(rows) > 0 {
		return rows
	}
	return s.dimensions(*buildUpOf(e, side)+"/"+layer, param)
}

func (s *state) buildUp(id string) *building.BuildUp {
	for _, x := range s.b.BuildUps {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// layersOf are the layers of a roof as the form shows them.
func (s *state) layersOf(e *building.Element, side string) (layers []RoofLayer) {
	id := buildUpOf(e, side)
	if id == nil {
		return nil
	}
	value := func(layer, param string) *RoofValue {
		if o := countingRow(s.ofLayer(e, side, layer, param)); o != nil {
			return layerValue(o)
		}
		return nil
	}
	for _, l := range s.buildUp(*id).Layers {
		x := RoofLayer{ID: l.ID, Function: l.Function, Material: l.Material, Thickness: value(l.ID, "thickness")}
		if x.ribs() {
			x.Width, x.Spacing = value(l.ID, "width"), value(l.ID, "spacing")
			if l.Between != nil {
				x.Between = *l.Between
			}
		}
		layers = append(layers, x)
	}
	return layers
}

// sharesLayers reports whether something other than this roof, or this side of it, is built in the same way.
func (s *state) sharesLayers(e *building.Element, side string) bool {
	id := buildUpOf(e, side)
	if id == nil {
		return false
	}
	same := func(other *string) bool { return other != nil && *other == *id }
	if side != "" && slices.ContainsFunc(e.Planes, func(p building.RoofPlane) bool { return p.ID != side && same(p.BuildUp) }) {
		return true
	}
	for _, x := range s.b.Elements {
		if x.ID != e.ID && (same(x.BuildUp) || slices.ContainsFunc(x.Planes, func(p building.RoofPlane) bool { return same(p.BuildUp) })) {
			return true
		}
	}
	return slices.ContainsFunc(s.b.Storeys, func(x *building.Storey) bool {
		return slices.ContainsFunc(x.Walls, func(w *building.Wall) bool { return same(w.BuildUp) })
	})
}

func (s *state) roof(id string) *geometry.Roof {
	for _, r := range s.result.Geometry.Roofs {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// plainPlanes are the sides of a roof that have its layers and not their own, or the one side that is named.
func (s *state) plainPlanes(e *building.Element, side string) (planes []*geometry.RoofPlane, others bool) {
	r := s.roof(e.ID)
	for i := range e.Planes {
		if side != "" && e.Planes[i].ID != side {
			continue
		}
		if side == "" && buildUpOf(e, e.Planes[i].ID) != nil {
			others = true
			continue
		}
		if r == nil {
			continue
		}
		for k := range r.Planes {
			if r.Planes[k].ID == e.Planes[i].ID {
				planes = append(planes, &r.Planes[k])
			}
		}
	}
	return planes, others
}

func (s *state) thick(e *building.Element, side string) (t LayersThick) {
	planes, _ := s.plainPlanes(e, side)
	var classes []observation.Provenance
	for i, p := range planes {
		if p.Thickness.Value == nil {
			return LayersThick{}
		}
		v := *p.Thickness.Value
		if i == 0 {
			t = LayersThick{Low: v, High: v, Known: true}
		}
		t.Low, t.High, t.Known = min(t.Low, v), max(t.High, v), t.Known && p.Thickness.Determined
		classes = append(classes, p.Thickness.Provenance)
		if sum, bad := p.Contradicts(); bad {
			ofRoof := countingRow(s.dimensions(wholeOf(e, p.ID), "thickness")) == nil
			if t.Sum == nil || ofRoof || !t.OfRoof {
				t.Sum, t.Whole, t.OfRoof = &sum, p.Total.Value, ofRoof
			}
		}
	}
	t.Basis = string(observation.Weakest(classes...))
	return t
}

func (j *job) roofs(b *building.Building) (roofs []*building.Element) {
	for _, e := range b.Elements {
		if len(e.Planes) > 0 && e.State != building.Removed {
			roofs = append(roofs, e)
		}
	}
	return roofs
}

func (j *job) layersPage(ctx context.Context, now *state) (*Result, error) {
	var args LayersPageArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	page, err := j.layersRead(ctx, now, args)
	if err != nil {
		return nil, err
	}
	return answeredWithin(page, visibleJSON, planBytes)
}

func (j *job) layersRead(ctx context.Context, now *state, args LayersPageArgs) (*LayersPage, error) {
	lang := i18n.Language(j.Input.Tool.Language)
	page := &LayersPage{lang: lang, Roofs: []Object{}, Layers: []RoofLayer{}}
	if args.Draft != nil {
		args.Roof, args.Side = args.Draft.Roof, args.Draft.Side
	}
	var e *building.Element
	for _, x := range j.roofs(now.b) {
		page.Roofs = append(page.Roofs, Object{x.ID, cmp.Or(x.Names[lang], colorOf(x.Name), i18n.T(lang, "Roof"))})
		if e == nil && args.Roof == "" || x.ID == args.Roof {
			e = x
			page.Roof, page.Name = x.ID, page.Roofs[len(page.Roofs)-1].Name
		}
	}
	if e == nil {
		return page, nil
	}
	page.Sides = []LayersSide{}
	for _, p := range e.Planes {
		page.Sides = append(page.Sides, LayersSide{p.ID, buildUpOf(e, p.ID) != nil})
	}
	if page.Side = args.Side; page.Side != "" && !slices.ContainsFunc(page.Sides, func(x LayersSide) bool { return x.ID == args.Side }) {
		return nil, fault.New(fault.Ref, "side", "this roof has no side %q", args.Side)
	}
	page.Shared, page.Thick = now.sharesLayers(e, page.Side), now.thick(e, page.Side)
	_, page.Others = now.plainPlanes(e, page.Side)
	from := page.Side
	page.Layered = from != "" && e.BuildUp != nil
	if page.Like = from != "" && buildUpOf(e, from) == nil; page.Like {
		from = ""
	}
	kinds := slices.Clone(LayerKinds)
	for _, l := range now.layersOf(e, from) {
		if !slices.Contains(kinds, l.Function) {
			kinds = append(kinds, l.Function)
		}
		now.name(&l, lang)
		page.Layers = append(page.Layers, l)
	}
	if from != "" {
		for _, l := range now.layersOf(e, "") {
			now.name(&l, lang)
			page.Base = append(page.Base, l)
		}
	}
	for _, k := range kinds {
		page.Kinds = append(page.Kinds, Object{k, (&geometry.WallLayer{Function: k}).Kind(lang)})
	}
	for _, m := range now.b.Registry.Materials() {
		if slices.Contains([]string{"wood", "insulation", "board", "membrane", "roof_tile", "plaster", "air"}, m.Category) {
			page.Materials = append(page.Materials, cmp.Or(m.Names[lang], m.Material))
		}
		if m.Category == "air" {
			for _, name := range append([]string{m.Material}, slices.Sorted(maps.Values(m.Names))...) { // a draft may have any of them
				if !slices.Contains(page.Airs, name) {
					page.Airs = append(page.Airs, name)
				}
			}
		}
	}
	slices.Sort(page.Materials)
	if o := countingRow(now.dimensions(wholeOf(e, page.Side), "thickness")); o != nil {
		page.Total = layerValue(o)
	}
	if args.Draft != nil {
		after, withdrawn, _, err := j.relayered(ctx, now, args.Draft)
		if err != nil {
			return nil, err
		}
		page.Effect = j.effect(now, after, e.ID, args.Draft.Side, args.Draft.Stays)
		page.Effect.Withdrawn = withdrawn
		if kept, err := plannedFor(e); args.Draft.Plan == PlanDone && err == nil && kept != nil && kept.Side == args.Draft.Side {
			page.Effect.Clashes = now.named(kept.clashes(now, now.builtNow(e, kept.Side), args.Draft.Layers, args.Draft.Total), lang)
		}
	}
	var err error
	page.Plan, err = j.readPlan(ctx, now, e, page, args.Draft == nil)
	return page, err
}

// layersPart is LayersPage as an AI client reads it.
func (j *job) layersPart(ctx context.Context, now *state, id string) (*Result, error) {
	id, side, _ := strings.Cut(id, "/")
	page, err := j.layersRead(ctx, now, LayersPageArgs{Roof: id, Side: side})
	if err != nil {
		return nil, err
	}
	if id != "" && page.Roof == "" {
		return nil, fault.New(fault.Ref, "id", "there is no roof %q", id)
	}
	return answeredWith(struct {
		*LayersPage
		Airs   any    `json:"airs,omitempty"` // hides that of the page
		Order  string `json:"order"`
		Remark string `json:"remark"`
	}{LayersPage: page, Order: "from inside to outside", Remark: layersRemark}, visibleJSON) // whole, because it comes back
}

const layersRemark = "What is missing is not known; say so and never fill it in. Nothing is said about heat, damp or load: before work on the roof a professional has to check all three."

// editLayers is what the form does, for an AI client. Its answer says what a person would see on the page.
func (j *job) editLayers(ctx context.Context, now *state, edit *LayersEdit) (*Result, error) {
	if edit == nil {
		return nil, fault.New(fault.Usage, "roof_layers", "say which roof and which layers")
	}
	args, err := edit.args()
	if err != nil {
		return nil, err
	}
	if args.Plan == PlanKeep || args.Plan == PlanDrop {
		return j.editPlan(ctx, now, args)
	}
	args, clashes, err := j.done(now, args)
	if err != nil {
		return nil, err
	}
	after, withdrawn, added, err := j.relayered(ctx, now, args)
	if err != nil {
		return nil, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed, Added: added, RoofLayers: j.effect(now, after, args.Roof, args.Side, args.Stays)}
	c.RoofLayers.Withdrawn = withdrawn
	c.Remarks = append(j.layersLost(now, args, withdrawn), c.RoofLayers.remarks()...)
	if args.Plan == PlanDone {
		for i := range clashes {
			c.Remarks = append(c.Remarks, clashes[i].remark())
		}
		c.Remarks = append(c.Remarks, "the plan goes, and its layers count as built. What was only planned or estimated keeps that source: ask what was really built, and have it measured")
	} else if slices.ContainsFunc(j.roofs(now.b), func(e *building.Element) bool { return e.ID == args.Roof && e.Props[building.PlannedLayers] != nil }) {
		c.Remarks = append(c.Remarks, "there is a plan for this roof, and it stays; when this is that work, use plan done")
	}
	c.Remarks = append(c.Remarks, layersRemark)
	return j.changedTo(ctx, now, after, c)
}

// layersLost names what the roof no longer has, because it is easily left out by mistake.
func (j *job) layersLost(now *state, args *LayersArgs, withdrawn *RoofValue) (list []string) {
	roofs := j.roofs(now.b)
	e := roofs[slices.IndexFunc(roofs, func(e *building.Element) bool { return e.ID == args.Roof })]
	from := args.Side
	if from != "" && buildUpOf(e, from) == nil {
		from = "" // what it had were the layers of the roof
	}
	if from != "" && len(args.Layers) == 0 {
		list = append(list, "the side "+from+" has the layers of the roof again, no longer its own")
	}
	whole := "roof"
	if args.Side != "" {
		whole = "side"
		if o := countingRow(now.dimensions(e.ID, "thickness")); from == "" && e.BuildUp != nil && o != nil && args.Total == nil {
			list = append(list, fmt.Sprintf("the %g mm given for the whole roof do not count for a side with layers of its own", layerValue(o).Value))
		}
	}
	for _, was := range now.layersOf(e, from) {
		if from != "" && len(args.Layers) == 0 {
			break // said already
		}
		i := slices.IndexFunc(args.Layers, func(l RoofLayer) bool { return l.ID == was.ID })
		if i < 0 {
			list = append(list, fmt.Sprintf("the layer %s is removed", was.ID))
			continue
		}
		for _, name := range []string{"thickness", "width", "spacing"} {
			if v := was.values()[name]; v != nil && args.Layers[i].values()[name] == nil {
				list = append(list, fmt.Sprintf("the %s of %s, %g mm, is no longer given", name, was.ID, v.Value))
			}
		}
		if was.Between != "" && args.Layers[i].Between == "" {
			list = append(list, fmt.Sprintf("what lies between %s is no longer given", was.ID))
		}
		if was.Material != unknownLayers && args.Layers[i].Material == "" {
			list = append(list, fmt.Sprintf("the material of %s is no longer given", was.ID))
		}
	}
	if o := countingRow(now.dimensions(wholeOf(e, args.Side), "thickness")); withdrawn != nil {
		list = append(list, fmt.Sprintf("the %g mm for the whole %s are from before the work and no longer count", withdrawn.Value, whole))
	} else if o != nil && args.Total == nil {
		list = append(list, fmt.Sprintf("the thickness of the whole %s, %g mm, is no longer given", whole, layerValue(o).Value))
	}
	return list
}

func (e *LayersEffect) remarks() (list []string) {
	if slices.ContainsFunc(e.Rooms, func(r LayersRoom) bool { return r.Fixed }) {
		list = append(list, "rooms marked as fixed have a ceiling with a height of its own, which stays as it is recorded; somebody has to measure it after the work")
	}
	if e.After.Sum != nil {
		list = append(list, fmt.Sprintf("the layers add up to %g mm, which does not fit the %g mm given for the whole; one of them is wrong", *e.After.Sum, *e.After.Whole))
	}
	if !e.After.Known {
		list = append(list, "a layer without a thickness is not known, so the thickness of the roof is not known either")
	}
	return list
}

func (j *job) layersWrite(ctx context.Context, now *state) (*Result, error) {
	var args LayersArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if args.Plan == PlanKeep || args.Plan == PlanDrop {
		return j.editPlan(ctx, now, &args)
	}
	done, _, err := j.done(now, &args)
	if err != nil {
		return nil, err
	}
	after, _, added, err := j.relayered(ctx, now, done)
	if err != nil {
		return nil, err
	}
	return j.changedTo(ctx, now, after, Change{NeedsConfirm: !j.Input.Tool.Confirmed, Added: added})
}

// materialName is what people call a material; empty when nobody has named it.
func (s *state) materialName(material, lang string) string {
	if material == unknownLayers {
		return ""
	}
	if m, ok := s.b.Registry.Material(material); ok {
		return cmp.Or(m.Names[lang], material)
	}
	return material
}

// name puts the names that people use into a layer, and beside them those of the model.
func (s *state) name(l *RoofLayer, lang string) {
	if l.Recorded, l.RecordedBetween = l.Material, l.Between; l.Material == unknownLayers {
		l.Recorded = ""
	}
	l.Material, l.Between = s.materialName(l.Material, lang), s.materialName(l.Between, lang)
}

// materialOf finds a material by what people call it. Any other text stays as it is.
func (s *state) materialOf(name string) string {
	name = oneLine(name)
	for _, m := range s.b.Registry.Materials() {
		if strings.EqualFold(m.Material, name) || strings.EqualFold(m.Names["en"], name) || strings.EqualFold(m.Names["de"], name) {
			return m.Material
		}
	}
	return name
}

func oneLine(text string) string { return strings.Join(strings.Fields(visibleText(text)), " ") }

// materialAgain is materialOf, but a name that nobody has touched stands for what is stored, to the letter.
func (s *state) materialAgain(name, stored string) string {
	for _, lang := range []string{"en", "de"} {
		if stored != "" && oneLine(name) == oneLine(s.materialName(stored, lang)) {
			return stored
		}
	}
	return s.materialOf(name)
}

// rebuilt reports whether the layers themselves are others now, not only what is known about them.
func rebuilt(before, after []RoofLayer) bool {
	if len(before) == 0 {
		return false // nobody had said what the roof is made of
	}
	old := map[string]RoofLayer{}
	for _, l := range before {
		old[l.ID] = l
	}
	for _, l := range after {
		was, ok := old[l.ID]
		if !ok || l.Thickness != nil && was.Thickness != nil && l.Thickness.Value != was.Thickness.Value {
			return true
		}
		delete(old, l.ID)
	}
	return len(old) > 0
}

// relayered is the building with other layers in a roof. withdrawn is a thickness of the whole from before the work. A
// roof that leaves a room no height is refused.
func (j *job) relayered(ctx context.Context, now *state, args *LayersArgs) (after *state, withdrawn *RoofValue, added []*canon.Node, err error) {
	if after, withdrawn, added, err = j.withLayers(ctx, now, args); err != nil {
		return nil, nil, nil, err
	}
	if err := j.Limits.weigh(after.files); err != nil { // nobody could open such a building again
		return nil, nil, nil, err
	}
	const least = 100.0 // mm
	for _, e := range j.roofs(now.b) {
		if e.ID != args.Roof {
			continue
		}
		for _, m := range now.ceilings(e, args.Side, after) {
			if m.moves && m.after[1] < least && m.before[1] >= least {
				return nil, nil, nil, fault.New(fault.Usage, e.ID, "these layers would leave the room %s no height; check how thick they are", roomCalled(m.room, i18n.Language(j.Input.Tool.Language)))
			}
		}
	}
	return after, withdrawn, added, nil
}

// withLayers is relayered without a look at the rooms.
func (j *job) withLayers(ctx context.Context, now *state, args *LayersArgs) (after *state, withdrawn *RoofValue, added []*canon.Node, err error) {
	if err := args.check(); err != nil {
		return nil, nil, nil, err
	}
	refuse := func(err error) (*state, *RoofValue, []*canon.Node, error) { return nil, nil, nil, err }
	i := slices.IndexFunc(j.roofs(now.b), func(e *building.Element) bool { return e.ID == args.Roof })
	if i < 0 {
		return refuse(fault.New(fault.Ref, "roof", "there is no roof %q", args.Roof))
	}
	e := j.roofs(now.b)[i]
	if args.Side != "" && !slices.ContainsFunc(e.Planes, func(p building.RoofPlane) bool { return p.ID == args.Side }) {
		return refuse(fault.New(fault.Ref, "side", "this roof has no side %q", args.Side))
	}
	if now.sharesLayers(e, args.Side) {
		return refuse(fault.New(fault.Usage, e.ID, "something else in this building has the same layers, so this form does not change them"))
	}
	own := buildUpOf(e, args.Side)
	if args.Side != "" && own != nil && len(args.Layers) == 0 && args.Total != nil {
		return refuse(fault.New(fault.Usage, "total", "a side that is like the roof again has no thickness of its own; leave it out"))
	}
	old := now.layersOf(e, args.Side)
	first := args.Side != "" && own == nil // so far it has the layers of the roof, which keep all that was said of them
	if first {
		if len(args.Layers) == 0 {
			return refuse(fault.New(fault.Usage, "side", "this side has no layers of its own that could be taken away"))
		}
		old = now.layersOf(e, "")
	}
	b := &roomBuilder{editor: newEditor(now.files), now: now, taken: map[string]bool{}}
	id, layers, err := b.layers(e, args.Side, old, args.Layers)
	if err != nil {
		return refuse(err)
	}
	if args.Plan == PlanDone {
		if err := b.setPlan(e.ID, nil); err != nil {
			return refuse(err)
		}
	}
	gone := map[string]bool{} // what was recorded of layers that are no longer there
	for _, l := range old {
		if first || slices.ContainsFunc(layers, func(x RoofLayer) bool { return x.ID == l.ID }) {
			continue
		}
		gone[*own+"/"+l.ID] = true
		if args.Side == "" {
			gone[e.ID+"/"+l.ID] = true
		}
	}
	rows := map[string]bool{}
	lost := func(o *observation.Observation) bool { return gone[o.Target.ID] || rows[o.Supersedes] }
	for _, s := range now.b.Sessions {
		for _, o := range s.Rows {
			if gone[o.Target.ID] {
				rows[o.ID] = true
			}
		}
	}
	rest := newEditor(b.write())
	if _, err := rest.drop(now.b, lost); err != nil {
		return refuse(err)
	}

	for _, l := range layers {
		for _, param := range []string{"thickness", "width", "spacing"} {
			v, target := l.values()[param], id+"/"+l.ID
			var before []*observation.Observation
			if own != nil {
				if before = now.ofLayer(e, args.Side, l.ID, param); len(before) > 0 {
					target = before[0].Target.ID
				}
			}
			sigma := 0.0
			if v != nil {
				sigma = layerDoubt(v.Source)
			}
			b.measure(target, param, v, sigma, before, "")
		}
	}
	total := now.dimensions(wholeOf(e, args.Side), "thickness")
	whole := args.Total
	if o := countingRow(total); args.Stays != "" && o != nil && whole != nil && *layerValue(o) == *whole && rebuilt(old, args.Layers) {
		whole, withdrawn = nil, whole // it was measured before the work
	}
	sigma := 0.0
	if whole != nil {
		sigma = doubtOf(whole.Source)
	}
	b.measure(wholeOf(e, args.Side), "thickness", whole, sigma, total, roofWriter)

	files := rest.files
	if files, added, err = j.recorded(ctx, now, files, b.rows); err != nil {
		return refuse(err)
	}
	if after, err = j.open(ctx, files); err != nil {
		return refuse(err)
	}
	if args.Stays == "" {
		return after, withdrawn, added, nil
	}
	if args.Side != "" && tilts(e, now.roof(e.ID), after.roof(e.ID), args) {
		return refuse(fault.New(fault.Usage, "side", "this work would move corners that the side shares with the rest of the roof, and the other sides would tilt; enter the work for the whole roof, or enter without work what this side is made of"))
	}
	change, err := geometry.ChangeRoof(e, now.roof(e.ID), after.roof(e.ID), args.Stays)
	if err != nil {
		if problem := *fault.All(err)[0]; problem.Code == fault.Geometry { // the person can do something about it
			problem.Code = fault.Usage
			return refuse(&problem)
		}
		return refuse(err)
	}
	if b.rows, err = j.moved(now, after, e, args.Side, change, args.Stays); err != nil || len(b.rows) == 0 {
		return after, withdrawn, added, err
	}
	files, more, err := j.recorded(ctx, after, files, b.rows)
	if err != nil {
		return refuse(err)
	}
	after, err = j.open(ctx, files)
	return after, withdrawn, append(added, more...), err
}

// tilts says whether work on one side moves a corner where another side begins. Corners are compared by their place, on
// the face that was measured, because two sides may have points of their own at the same spot.
func tilts(e *building.Element, before, after *geometry.Roof, args *LayersArgs) bool {
	given := cmp.Or(e.Corners, RoofOutside)
	if before == nil || after == nil || given == args.Stays {
		return false
	}
	face := func(p *geometry.RoofPlane) []geometry.Point3 {
		if given == RoofInside {
			return p.Underside
		}
		return p.Ring
	}
	at := func(r *geometry.Roof) *geometry.RoofPlane {
		for i := range r.Planes {
			if r.Planes[i].ID == args.Side {
				return &r.Planes[i]
			}
		}
		return nil
	}
	old, now := at(before), at(after)
	if old == nil || now == nil || !old.Thickness.Determined || !now.Thickness.Determined || *old.Thickness.Value == *now.Thickness.Value {
		return false // ChangeRoof has a word for a thickness that nobody knows
	}
	for i := range before.Planes {
		if other := &before.Planes[i]; other.ID != args.Side {
			for _, p := range face(old) {
				if slices.ContainsFunc(face(other), func(q geometry.Point3) bool { return math.Hypot(math.Hypot(p[0]-q[0], p[1]-q[1]), p[2]-q[2]) < 1 }) {
					return true
				}
			}
		}
	}
	return false
}

// recorded appends rows to files that may differ from those of now.
func (j *job) recorded(ctx context.Context, now *state, files map[string][]byte, rows []*canon.Node) (map[string][]byte, []*canon.Node, error) {
	if len(rows) == 0 {
		return files, nil, nil
	}
	model, err := building.Load(ctx, storage.NewMemory(files), j.Limits.building())
	if err != nil {
		return nil, nil, err
	}
	raw, err := canon.JSON(nodes(rows...))
	if err != nil {
		return nil, nil, err
	}
	files, added, _, err := j.observe(ctx, &state{files: files, b: model, result: now.result}, "roof", raw)
	return files, added, err
}

// measure writes a value when it is not what the rows say already. Rows that no longer hold are taken back.
func (b *roomBuilder) measure(target, param string, v *RoofValue, sigma float64, rows []*observation.Observation, writer string) {
	if o := countingRow(rows); o == nil && v == nil || o != nil && v != nil && *layerValue(o) == *v {
		return
	}
	if v != nil {
		pairs := []any{"target", target, "param", param, "value", v.Value, "sigma", sigma, "source", v.Source}
		if writer != "" {
			pairs = append(pairs, "instrument", writer)
		}
		if len(rows) > 0 {
			pairs, rows = append(pairs, "supersedes", rows[0].ID), rows[1:]
		}
		b.say("dimension", pairs...)
	}
	for _, o := range rows {
		b.say("note", "target", target, "note", "no longer given: "+param, "supersedes", o.ID, "source", "statement")
	}
}

// layers writes the build-up of a roof, or of one side, and gives every new layer an id. old are the layers that wanted
// may name. A side without layers of its own gets new ones, also where they are those of the roof.
func (b *roomBuilder) layers(e *building.Element, side string, old, wanted []RoofLayer) (id string, layers []RoofLayer, err error) {
	path, list, i, err := b.find("element", e.ID)
	if err != nil {
		return "", nil, err
	}
	own := buildUpOf(e, side)
	holder := list.Items[i] // that names the build-up
	if side != "" {
		planes := holder.Get("planes")
		if planes == nil || planes.Kind != canon.List {
			return "", nil, fault.New(fault.Ref, "side", "this roof has no side %q", side)
		}
		k := slices.IndexFunc(planes.Items, func(n *canon.Node) bool { return text(n, "id") == side })
		if k < 0 {
			return "", nil, fault.New(fault.Ref, "side", "this roof has no side %q", side)
		}
		holder = planes.Items[k]
	}
	taken := map[string]bool{}
	for _, l := range old {
		taken[l.ID] = true
	}
	for _, p := range e.Planes {
		taken[p.ID] = true
	}
	for _, s := range b.now.b.Sessions { // nothing that was once said of another layer comes back
		for _, o := range s.Rows {
			if _, layer, ok := strings.Cut(o.Target.ID, "/"); ok {
				taken[layer] = true
			}
		}
	}
	items := nodes()
	for _, l := range wanted {
		was := slices.IndexFunc(old, func(x RoofLayer) bool { return x.ID == l.ID && l.ID != "" })
		if l.ID != "" && was < 0 {
			return "", nil, fault.New(fault.Ref, "layers", "the layers have changed in the meantime")
		}
		if !slices.Contains(LayerKinds, l.Function) && (was < 0 || old[was].Function != l.Function) {
			return "", nil, fault.New(fault.Usage, "layers", "say of every layer what it is")
		}
		var before RoofLayer
		if was >= 0 {
			before = old[was]
		}
		if l.ID == "" || side != "" && own == nil {
			l.ID = l.Function
			for n := 2; taken[l.ID]; n++ {
				l.ID = l.Function + "_" + strconv.Itoa(n)
			}
			taken[l.ID] = true
		}
		l.Material, l.Between = cmp.Or(b.now.materialAgain(l.Material, before.Material), unknownLayers), b.now.materialAgain(l.Between, before.Between)
		for _, name := range [][2]string{{l.Material, before.Material}, {l.Between, before.Between}} { // one from the files may stay
			if name[0] != name[1] && utf8.RuneCountInString(name[0]) > longestName {
				return "", nil, fault.New(fault.Usage, "layers", "the name of a material has at most %d characters", longestName)
			}
		}
		item := fields("id", l.ID, "function", l.Function, "material", l.Material)
		if !l.ribs() {
			l.Between = ""
		} else if l.Between != "" {
			item.Set("between", canon.NewString(l.Between))
		}
		items.Items, layers = append(items.Items, item), append(layers, l)
	}
	root, err := b.editor.root(buildingFile)
	if err != nil {
		return "", nil, err
	}
	all := root.Get("build_ups")
	at := -1
	if all != nil && own != nil {
		at = slices.IndexFunc(all.Items, func(n *canon.Node) bool { return text(n, "id") == *own })
	}
	switch {
	case len(layers) == 0 && own == nil:
		return "", nil, nil
	case len(layers) == 0:
		holder.Delete("build_up")
		for _, p := range e.Planes {
			if side == "" && p.BuildUp != nil && *p.BuildUp == *e.BuildUp {
				return "", nil, fault.New(fault.Usage, e.ID, "a side of this roof names these layers itself; at least one has to stay")
			}
		}
		if all.Items = slices.Delete(all.Items, at, at+1); len(all.Items) == 0 {
			root.Delete("build_ups")
		}
	case at >= 0:
		id = *own
		all.Items[at].Set("layers", items)
	default:
		if all == nil || all.Kind != canon.List {
			all = nodes()
			root.Set("build_ups", all)
		}
		stem, name := "b-"+strings.TrimPrefix(e.ID, "e-"), cmp.Or(colorOf(e.Name), "Roof")
		if side != "" {
			stem, name = stem+"-"+strings.ReplaceAll(side, "_", "-"), name+", "+side
		}
		id = b.free(stem)
		all.Items = append(all.Items, fields("id", id, "name", name, "layers", items))
		holder.Set("build_up", canon.NewString(id))
	}
	b.dirty[path], b.dirty[buildingFile] = true, true
	return id, layers, nil
}

// moved are the rows that put the corners of a roof where they are after the work, computed from where they were. The
// heights that the roof form keeps move with the side that they were measured at.
func (j *job) moved(now, after *state, e *building.Element, side string, change *geometry.RoofChange, stays string) ([]*canon.Node, error) {
	b := &roomBuilder{}
	class := observation.Provenance(after.thick(e, side).Basis)
	source := func(o *observation.Observation, worst observation.Provenance) string {
		if observation.Weakest(o.Provenance(), worst) == o.Provenance() {
			return o.Source
		}
		return map[observation.Provenance]string{observation.Survey: "survey", observation.Plan: "plan", observation.Assumed: "statement"}[observation.Weakest(o.Provenance(), worst)]
	}
	const note = "computed: the roof has other layers now"
	named := map[string][]*observation.Observation{}
	for _, o := range now.b.Observations {
		if o.Kind != observation.Note && o.Kind != observation.Photo {
			for _, id := range o.Mentioned() {
				named[id] = append(named[id], o)
			}
		}
	}
	var done []string
	for _, p := range e.Planes {
		for _, id := range p.Points {
			up := change.Corners[id]
			if up == 0 || slices.Contains(done, id) {
				continue
			}
			done = append(done, id)
			rows := named[id]
			if len(rows) != 1 || rows[0].Kind != observation.Coordinate || len(rows[0].Value) != 3 {
				return nil, fault.New(fault.Usage, id, "the corners of this roof were measured in a way that this form cannot carry on; measure them again after the work, or keep the other side")
			}
			o := rows[0]
			at := &canon.Node{Kind: canon.List, Items: []*canon.Node{canon.NewNumber(o.Value[0]), canon.NewNumber(o.Value[1]), canon.NewNumber(plane.R1(o.Value[2] + up))}}
			pairs := []any{"at", id, "value", at, "sigma", o.Sigma, "source", source(o, class), "supersedes", o.ID, "note", note}
			if o.Instrument != "" {
				pairs = append(pairs, "instrument", o.Instrument)
			}
			b.say("coordinate", pairs...)
		}
	}
	_, form, rows := j.presentRoof(now.b)
	if form == nil || form.ID != e.ID || !form.Simple || form.Args.Heights == stays {
		return b.rows, nil
	}
	if side != "" {
		return nil, fault.New(fault.Usage, e.ID, "the heights of this roof were given once for all of its sides, on the side of the roof that would move here; enter the layers without work, or measure the heights of this side")
	}
	shift := j.effect(now, after, e.ID, "", stays)
	up := shift.Outside
	if form.Args.Heights == RoofInside {
		up = shift.Inside
	}
	given := RoofOutside
	if e.Corners == RoofInside {
		given = RoofInside
	}
	if form.Args.Heights == given { // after has the layers, but not yet the corners
		up = nil
		for _, id := range e.Planes[0].Points {
			v := change.Corners[id]
			up = &v
		}
	}
	if up == nil || *up == 0 {
		return b.rows, nil
	}
	for _, name := range []string{RoofEaves, RoofRidge} {
		for _, o := range rows[name] {
			b.say("dimension", "target", e.ID, "param", o.Param, "value", plane.R1(o.Value.Number()+*up), "sigma", o.Sigma, "source", source(o, class),
				"supersedes", o.ID, "instrument", roofWriter, "note", note)
		}
	}
	return b.rows, nil
}

// effect compares a roof and the rooms below it.
func (j *job) effect(now, after *state, id, side, stays string) *LayersEffect {
	find := func(s *state) *building.Element {
		for _, e := range s.b.Elements {
			if e.ID == id {
				return e
			}
		}
		return nil
	}
	e, then := find(now), find(after)
	r := &LayersEffect{Before: now.thick(e, side), After: after.thick(then, side)}
	old, _ := now.plainPlanes(e, side)
	fresh, _ := after.plainPlanes(then, side)
	was, is := now.roof(id), after.roof(id)
	if was == nil || is == nil {
		return r
	}
	knownInside, knownOutside := true, true
	most := func(best *float64, v float64) *float64 {
		if v = plane.R1(v); best == nil || math.Abs(v) > math.Abs(*best) {
			return &v
		}
		return best
	}
	for _, p := range old {
		k := slices.IndexFunc(fresh, func(x *geometry.RoofPlane) bool { return x.ID == p.ID })
		if k < 0 {
			continue
		}
		q := fresh[k]
		both := p.Thickness.Determined && q.Thickness.Determined
		knownInside = knownInside && (both || was.Corners == RoofInside)
		knownOutside = knownOutside && (both || was.Corners != RoofInside)
		for i := range min(len(p.Ring), len(q.Ring)) {
			r.Outside = most(r.Outside, q.Ring[i][2]-p.Ring[i][2])
			r.Inside = most(r.Inside, q.Underside[i][2]-p.Underside[i][2])
		}
	}
	if !knownOutside {
		r.Outside = nil
	}
	if !knownInside {
		r.Inside = nil
		return r
	}
	lang := i18n.Language(j.Input.Tool.Language)
	for _, m := range now.ceilings(e, side, after) {
		x := LayersRoom{Name: roomCalled(m.room, lang), Before: m.before, After: m.after}
		if stays == "" { // nothing is built, so the rooms are what the model makes of the description
			if m.then == nil || !m.differs(m.before) {
				continue
			}
			x.After = [2]float64{m.then.Min, m.then.Max}
		} else if !m.moves {
			continue
		} else {
			x.Fixed = m.then == nil || m.differs(m.after)
		}
		for _, h := range []*[2]float64{&x.Before, &x.After} { // where the slope meets the floor the room ends
			h[0], h[1] = max(h[0], 0), max(h[1], 0)
		}
		r.Rooms = append(r.Rooms, x)
	}
	return r
}

// movedCeiling is a ceiling when the slope above it moves: the lowest and the highest place over the floor right below.
type movedCeiling struct {
	room          *geometry.Room
	before, after [2]float64
	moves         bool
	then          *geometry.ClearHeight // what the model says once the layers are stored
}

// differs says whether the model has other heights than these, by more than rounding.
func (m *movedCeiling) differs(from [2]float64) bool {
	const same = 5.0
	return math.Abs(m.then.Min-from[0]) > same || math.Abs(m.then.Max-from[1]) > same
}

// ceilings are those of all rooms. A ceiling on the slope moves with it, a level one below it is cut when the slope comes
// down as far.
func (s *state) ceilings(e *building.Element, part string, after *state) (list []movedCeiling) {
	type side struct {
		shape         plane.Shape
		before, after plane.Plane
	}
	var sides []side
	old, _ := s.plainPlanes(e, "")
	if r := s.roof(e.ID); part != "" && r != nil { // a room may lie below other sides as well
		old = nil
		for i := range r.Planes {
			old = append(old, &r.Planes[i])
		}
	}
	for _, p := range old {
		for _, r := range after.result.Geometry.Roofs {
			for k := range r.Planes {
				if q := &r.Planes[k]; r.ID == e.ID && q.ID == p.ID {
					sides = append(sides, side{plane.Polygon(plane.PlanRing(p.Ring)), plane.Fit(p.Underside), plane.Fit(q.Underside)})
				}
			}
		}
	}
	slopes := func(q plane.P2) (before, after float64, found bool) {
		before, after = math.Inf(1), math.Inf(1)
		for _, x := range sides {
			if x.shape.Distance(q) < 1 {
				before, after, found = min(before, x.before.Z(q)), min(after, x.after.Z(q)), true
			}
		}
		return before, after, found
	}
	then := map[string]*geometry.ClearHeight{}
	for _, r := range after.result.Geometry.Rooms {
		then[r.ID] = &r.ClearHeight
	}
	const near = 100.0 // measured slopes and the roof differ a little
	for _, room := range s.result.Geometry.Rooms {
		if room.State == building.Removed || room.Ceiling == nil || room.Floor == nil || len(room.Floor.Facets) == 0 || len(room.Ceiling.Facets) == 0 {
			continue
		}
		drop := 0.0 // of a suspended ceiling
		for _, l := range room.Ceiling.Layers {
			if l.Drop != nil && l.Drop.Value != nil && l.State == building.Existing {
				drop = max(drop, *l.Drop.Value)
			}
		}
		floor := func(q plane.P2) float64 {
			best, distance := 0.0, math.Inf(1)
			for _, f := range room.Floor.Facets {
				if d := plane.Polygon(plane.PlanRing(f)).Distance(q); d < distance {
					best, distance = plane.Fit(f).Z(q), d
				}
			}
			return best
		}
		var places []geometry.Point3
		for _, facet := range room.Ceiling.Facets {
			var middle geometry.Point3
			for i, p := range facet {
				q := facet[(i+1)%len(facet)]
				places = append(places, p, geometry.Point3{(p[0] + q[0]) / 2, (p[1] + q[1]) / 2, (p[2] + q[2]) / 2})
				for k := range middle {
					middle[k] += p[k] / float64(len(facet))
				}
			}
			places = append(places, middle)
		}
		level := math.Inf(1) // of the part that does not follow the slope
		for _, p := range places {
			if b, _, found := slopes(plane.P2{p[0], p[1]}); found && room.Ceiling.Kind == "roof" && p[2] < b-1 {
				level = p[2]
			}
		}
		m := movedCeiling{room: room, before: [2]float64{math.Inf(1), math.Inf(-1)}, after: [2]float64{math.Inf(1), math.Inf(-1)}, then: then[room.ID]}
		for _, p := range places {
			q, z := plane.P2{p[0], p[1]}, p[2]
			if b, a, found := slopes(q); found && math.Abs(a-b) >= 0.5 {
				switch {
				case room.Ceiling.Kind == "roof" && z >= b-1:
					z = min(a, level)
				case room.Ceiling.Kind == "roof" || room.Ceiling.Kind == "level" || z < b-near:
					z = min(z, a)
				default:
					z += a - b
				}
			}
			m.moves = m.moves || math.Abs(z-p[2]) >= 1
			under := floor(q) + drop
			m.before = [2]float64{min(m.before[0], p[2]-under), max(m.before[1], p[2]-under)}
			m.after = [2]float64{min(m.after[0], z-under), max(m.after[1], z-under)}
		}
		for i := range 2 {
			m.before[i], m.after[i] = plane.R1(m.before[i]), plane.R1(m.after[i])
		}
		list = append(list, m)
	}
	return list
}
