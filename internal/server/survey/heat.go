package survey

import (
	"context"
	"fmt"
	"maps"
	"math"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/storage"
)

// HeatArgs asks what goes out through the skin of the heated rooms.
type HeatArgs struct {
	Try     []MeasureArgs `json:"try,omitempty" jsonschema:"insulation or new windows to try, instead of the planned ones; nothing is stored. All in one call are put on together, so compare variants in separate calls"`
	Typical string        `json:"typical,omitempty" jsonschema:"also list typical U-values for a kind of part: wall, inner_wall, window, door, roof, roof_window, ceiling, floor or step"`
}

// HeatPageArgs are those of ToolHeatPage.
type HeatPageArgs struct {
	HeatArgs
	Step string `json:"step,omitempty"` // the screen; the one with the rooms needs no areas
}

// MeasureArgs is a measure as a person or a client names it.
type MeasureArgs struct {
	ID           string   `json:"id,omitempty" jsonschema:"of a planned measure to change it; empty: a new one"`
	Kind         string   `json:"kind" jsonschema:"outside_wall, inside_wall, roof, top_ceiling (a ceiling from above), ceiling_below (in the heated room, under its ceiling), floor_on_top (in the heated room, on its floor), cellar_ceiling (a floor from below) or windows"`
	Objects      []string `json:"objects" jsonschema:"ids of groups or objects, as heat_loss has them, for example r-kitchen/floor or r-kitchen/ceiling"`
	Thickness    float64  `json:"thickness,omitempty" jsonschema:"of the insulation, in mm"`
	Conductivity float64  `json:"conductivity,omitempty" jsonschema:"of the insulation, in W/(m K)"`
	U            float64  `json:"u,omitempty" jsonschema:"of new windows or doors, in W/(m² K)"`
	Share        float64  `json:"rafter_share,omitempty" jsonschema:"insulation between the rafters of a roof or the beams of a floor or ceiling: their share of the area, 0 to 1; the method for this is only known from an excerpt and was not checked in the original, which the source of the value says too"`
	Wood         float64  `json:"rafter_conductivity,omitempty" jsonschema:"and the conductivity of their wood, in W/(m K)"`
}

// WriteHeatArgs change what is said about heat. What is not named stays.
type WriteHeatArgs struct {
	Rooms        []RoomsHeated           `json:"rooms,omitempty"`
	Temperatures *building.Temperatures  `json:"temperatures,omitempty" jsonschema:"to compute with, in °C, as the person says them"`
	Forget       []string                `json:"forget,omitempty" jsonschema:"temperatures to take back: inside, outside, ground, loft, unheated or neighbour"`
	Beyond       []BeyondArgs            `json:"beyond,omitempty" jsonschema:"what is on the other side"`
	Values       []ValueArgs             `json:"values,omitempty" jsonschema:"U-values"`
	Materials    []building.Conductivity `json:"materials,omitempty" jsonschema:"conductivities of layers in W/(m K), by the recorded name of the material or what people call it; 0 takes one back"`
	Measures     []MeasureArgs           `json:"measures,omitempty" jsonschema:"insulation or new windows to plan"`
	Drop         []string                `json:"drop,omitempty" jsonschema:"ids of planned measures to drop"`
}

// RoomsHeated says whether rooms are heated.
type RoomsHeated struct {
	Rooms       []string `json:"rooms" jsonschema:"ids of rooms"`
	Heated      bool     `json:"heated"`
	Temperature *float64 `json:"temperature,omitempty" jsonschema:"in °C, when these rooms differ from the others"`
}

// Assumed takes back what was said about the other side: what the model says counts again.
const Assumed = "assumed"

// BeyondArgs says what is on the other side of parts.
type BeyondArgs struct {
	Objects []string `json:"objects" jsonschema:"ids of groups or objects"`
	Is      string   `json:"is" jsonschema:"outside, ground, loft, unheated, neighbour_heated, neighbour_unheated, unknown when nobody knows, or assumed to take back what was said"`
}

// ValueArgs gives parts a U-value: entered, or chosen from the typical ones.
type ValueArgs struct {
	Objects      []string     `json:"objects" jsonschema:"ids of groups or objects"`
	U            float64      `json:"u,omitempty" jsonschema:"in W/(m² K), as the person knows it"`
	To           float64      `json:"to,omitempty" jsonschema:"upper end when only a range is known"`
	Typical      *heat.Choice `json:"typical,omitempty" jsonschema:"instead of u: a typical value the person has chosen; it only counts while no U-value is recorded at the part and its layers give none"`
	Thickness    float64      `json:"added_thickness,omitempty" jsonschema:"insulation that was put on later and is not in the value, in mm"`
	Conductivity float64      `json:"added_conductivity,omitempty" jsonschema:"and its conductivity in W/(m K)"`
	Remove       bool         `json:"remove,omitempty" jsonschema:"take the value back"`
}

// HeatAnswer is what ToolHeat answers.
type HeatAnswer struct {
	*heat.Envelope
	Parts     bool     `json:"parts,omitempty"` // hides the parts: the groups say enough
	Unchecked string   `json:"unchecked,omitempty"`
	Typical   *Typical `json:"typical,omitempty"`
	// Planned are layers that are only planned, so they are in no figure here.
	Planned []PlannedLayers `json:"planned_not_counted,omitempty"`

	// for a page
	Floors   map[string]string   `json:"floors,omitempty"` // names of the storeys
	Said     *building.Heat      `json:"said,omitempty"`
	Fits     map[string][]string `json:"fits,omitempty"`     // measures by group
	Usual    map[string]*Typical `json:"usual,omitempty"`    // typical values by kind of part
	Material map[string][]string `json:"material,omitempty"` // without a conductivity, by group
}

// Typical are values to choose from for one kind of part.
type Typical struct {
	Source string       `json:"source"`
	About  string       `json:"about,omitempty"`
	Link   string       `json:"link"`
	Values []TypicalRow `json:"values"`
}

// TypicalRow is a construction with its values by the time it was built.
type TypicalRow struct {
	Table   int            `json:"table"`
	Row     int            `json:"row,omitempty"`
	Kind    string         `json:"kind,omitempty"` // instead of a row: from the lowest to the highest value of all rows for it
	Name    string         `json:"name"`
	Classes []TypicalClass `json:"classes"`
}

// TypicalClass is one value. Times for which the source has none are left out.
type TypicalClass struct {
	Class string  `json:"class"`
	Name  string  `json:"name"`
	U     float64 `json:"u"`
	To    float64 `json:"to,omitempty"`
}

// HeatChange is what a change does to the estimate.
type HeatChange struct {
	Before *heat.Sum  `json:"before,omitempty"` // missing when only rooms or temperatures change
	After  *heat.Sum  `json:"after,omitempty"`
	Plan   *heat.Plan `json:"plan,omitempty"` // with the planned measures
	// Lacking names whole rooms and storeys that are in none of these figures, and Gaps everything that is not in the areas.
	Lacking string     `json:"lacking,omitempty"`
	Gaps    []heat.Gap `json:"gaps,omitempty"`
	Note    string     `json:"note"`
}

func typicalFor(kind, lang string) *Typical {
	all := heat.TypicalValues()
	t := &Typical{Source: all.Source.Names.In(lang), About: all.Source.About.In(lang), Link: all.Source.Link, Values: []TypicalRow{}}
	for i := range all.Tables {
		table := &all.Tables[i]
		unsure := TypicalRow{Table: table.Table, Kind: kind, Name: i18n.T(lang, "I do not know which one")}
		for k, class := range table.Classes {
			if u, ok := table.Range(kind, k); ok && u.Low != u.High {
				unsure.Classes = append(unsure.Classes, TypicalClass{class.ID, class.Names.In(lang), u.Low, u.High})
			}
		}
		if len(unsure.Classes) > 0 {
			t.Values = append(t.Values, unsure)
		}
		for _, r := range table.Rows {
			if !slices.Contains(r.Kinds, kind) {
				continue
			}
			row := TypicalRow{Table: table.Table, Row: r.Row, Name: r.Names.In(lang)}
			for i, u := range r.U {
				if u != nil {
					row.Classes = append(row.Classes, TypicalClass{table.Classes[i].ID, table.Classes[i].Names.In(lang), *u, 0})
				}
			}
			if len(row.Classes) > 0 {
				t.Values = append(t.Values, row)
			}
		}
	}
	if len(t.Values) == 0 {
		return nil
	}
	return t
}

func (j *job) heat(ctx context.Context, now *state) (*Result, error) {
	var args HeatPageArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	lang, page := j.Input.Tool.Language, j.Input.Tool.Name == ToolHeatPage
	e := heat.Rooms(now.b, now.result.Geometry, lang)
	var surface *heat.Surface
	if warm := slices.ContainsFunc(e.Rooms, func(r heat.Room) bool { return r.Heated != nil && *r.Heated }); len(args.Try) > 0 || warm && !(page && args.Step == "rooms") {
		var err error
		if surface, err = j.cutSurface(ctx, now); err != nil {
			return nil, err
		}
		e = surface.Skin(now.b, now.result.Geometry, lang)
	}
	if len(args.Try) > 0 {
		h := now.b.Heat.Clone()
		h.Measures = nil
		if err := measures(&h, e, args.Try); err != nil {
			return nil, err
		}
		if err := h.Check(); err != nil {
			return nil, err
		}
		stored := now.b.Heat
		now.b.Heat = &h
		e = surface.Skin(now.b, now.result.Geometry, lang)
		now.b.Heat = stored
		if e.Plan != nil {
			e.Plan.New(func(string) bool { return false })
		}
	}
	a := HeatAnswer{Envelope: e, Planned: j.notCounted(now)}
	if e.Plan != nil {
		a.Unchecked = heat.Unchecked(lang)
	}
	if !page {
		if args.Typical != "" {
			if a.Typical = typicalFor(args.Typical, lang); a.Typical == nil {
				return nil, fault.New(fault.Ref, "typical", "there is no such typical value")
			}
		}
		return answered(a)
	}
	said := now.b.Heat.Clone()
	a.Said, a.Fits, a.Usual, a.Material = &said, map[string][]string{}, map[string]*Typical{}, map[string][]string{}
	storeys, err := j.storeys(ctx, now)
	if err != nil {
		return nil, err
	}
	a.Floors = map[string]string{}
	for _, s := range storeys {
		a.Floors[s.ID] = s.Name
	}
	for i := range e.Groups {
		x := &e.Groups[i]
		for _, kind := range building.MeasureKinds {
			if heat.Fits(kind, x, e) {
				a.Fits[x.ID] = append(a.Fits[x.ID], kind)
			}
		}
		if a.Usual[x.Kind] == nil {
			a.Usual[x.Kind] = typicalFor(x.Kind, lang)
		}
	}
	for _, p := range e.Parts {
		for _, m := range p.Conductivity {
			if !slices.Contains(a.Material[p.Group], m) {
				a.Material[p.Group] = append(a.Material[p.Group], m)
			}
		}
	}
	return answeredWithin(a, visibleJSON, planBytes)
}

// cutSurface cuts the surface of a building and collects what is left over more often than usual: a large house comes close to the
// memory that a computation may take.
func (j *job) cutSurface(ctx context.Context, now *state) (*heat.Surface, error) {
	defer debug.SetGCPercent(debug.SetGCPercent(30))
	surface, err := heat.Cut(ctx, now.b, now.result.Geometry)
	if err == nil {
		j.caught(surface.Defects...)
	}
	return surface, err
}

// parts turns ids of groups into those of their objects, and refuses what the house does not have.
func parts(e *heat.Envelope, ids []string) ([]string, error) {
	var objects []string
	add := func(id string) {
		if !slices.Contains(objects, id) {
			objects = append(objects, id)
		}
	}
	for _, id := range ids {
		if i := slices.IndexFunc(e.Groups, func(x heat.Group) bool { return x.ID == id }); i >= 0 {
			for _, o := range e.Groups[i].Object {
				add(o)
			}
		} else if e.Known(id) {
			add(id)
		} else if e.Uncomputed(id) {
			return nil, uncomputed(id)
		} else {
			return nil, fault.New(fault.Ref, id, "no such part of the house")
		}
	}
	if len(objects) == 0 {
		return nil, fault.New(fault.Usage, "objects", "name at least one part of the house")
	}
	return objects, nil
}

// uncomputed refuses to record something for a part of the house that is there, but not in the estimate.
func uncomputed(id string) error {
	return fault.New(fault.Ref, id, "this is in the model, but it could not be computed; so nothing can be recorded for it now, and what is recorded stays. check says what to look at")
}

func measures(h *building.Heat, e *heat.Envelope, given []MeasureArgs) error {
	last := 0
	for _, m := range h.Measures {
		n, _ := strconv.Atoi(strings.TrimPrefix(m.ID, "measure-"))
		last = max(last, n)
	}
	for _, x := range given {
		objects, err := parts(e, x.Objects)
		if err != nil {
			return err
		}
		m := building.Measure{ID: x.ID, Kind: x.Kind, Objects: objects, U: x.U}
		if x.Thickness != 0 || x.Conductivity != 0 {
			m.Insulation = &building.Insulation{Thickness: x.Thickness, Conductivity: x.Conductivity}
		}
		if x.Share != 0 || x.Wood != 0 {
			m.Rafters = &building.Rafters{Share: x.Share, Conductivity: x.Wood}
		}
		if m.ID == "" {
			last++
			m.ID = fmt.Sprintf("measure-%d", last)
			h.Measures = append(h.Measures, m)
		} else if i := slices.IndexFunc(h.Measures, func(o building.Measure) bool { return o.ID == m.ID }); i >= 0 {
			h.Measures[i] = m
		} else {
			return fault.New(fault.Ref, m.ID, "no such measure")
		}
	}
	return nil
}

func (j *job) writeHeat(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args WriteHeatArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	// which rooms are heated and how warm it is can be said without knowing the surface, and for a large house that is most of
	// the work
	var surface *heat.Surface
	before := heat.Rooms(now.b, now.result.Geometry, t.Language)
	if len(args.Beyond)+len(args.Values)+len(args.Materials)+len(args.Measures)+len(args.Drop) > 0 {
		var err error
		if surface, err = j.cutSurface(ctx, now); err != nil {
			return nil, err
		}
		before = surface.Skin(now.b, now.result.Geometry, t.Language)
	}
	h := now.b.Heat.Clone()
	layered := heat.Materials(now.result.Geometry)
	for i := range args.Materials {
		x := &args.Materials[i]
		said := slices.Clone(layered) // an entry whose layer is gone can still be taken back
		for _, o := range h.Materials {
			if !slices.Contains(said, o.Material) {
				said = append(said, o.Material)
			}
		}
		name, err := now.recordedAs(x.Material, said)
		if err != nil {
			return nil, err
		}
		x.Material = name
	}
	if err := args.apply(&h, before, layered); err != nil {
		return nil, err
	}
	memory := storage.NewMemory(nil)
	if err := now.b.SetHeat(ctx, memory, h); err != nil {
		return nil, err
	}
	written, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	files := maps.Clone(now.files)
	maps.Copy(files, written)
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	next := &state{files: files, b: now.b.WithHeat(h), result: now.result, found: now.found} // the geometry does not depend on heat
	c := Change{NeedsConfirm: !t.Confirmed, Heat: &HeatChange{Note: before.Note}}
	if surface != nil {
		after := surface.Skin(next.b, next.result.Geometry, t.Language)
		c.Heat.Before, c.Heat.After, c.Heat.Plan = &before.Total, &after.Total, after.Plan
		c.Heat.Lacking, c.Heat.Gaps = after.Lacking, after.Gaps
		if after.Plan != nil {
			after.Plan.New(func(id string) bool {
				return now.b.Heat != nil && slices.ContainsFunc(now.b.Heat.Measures, func(m building.Measure) bool { return m.ID == id })
			})
			c.Remarks = append(slices.Clone(after.Plan.Open), heat.Unchecked(t.Language))
		}
	}
	if c.Remarks = append(omitted(now.b.Heat, h), c.Remarks...); c.Heat.Lacking != "" {
		c.Remarks = append([]string{c.Heat.Lacking}, c.Remarks...)
	}
	surface, before = nil, nil
	runtime.GC() // what follows needs room for the whole geometry as text
	return j.changedTo(ctx, now, next, c)
}

// omitted says which insulation and which rafters go because a new value or a changed measure does not name them. Both are
// written as a whole: a new U-value may well have the insulation in it.
func omitted(was *building.Heat, is building.Heat) (lost []string) {
	if was == nil {
		return nil
	}
	const text = "no longer recorded, because it was left out: "
	bare := map[string]bool{}
	for _, v := range is.Values {
		for _, object := range v.Objects {
			bare[object] = v.Added == nil
		}
	}
	for _, v := range was.Values {
		objects := slices.DeleteFunc(slices.Clone(v.Objects), func(object string) bool { return !bare[object] })
		if v.Added != nil && len(objects) > 0 {
			lost = append(lost, fmt.Sprintf("%sinsulation of %g mm that was put on later (%s)", text, v.Added.Thickness, strings.Join(objects, ", ")))
		}
	}
	for _, m := range was.Measures {
		i := slices.IndexFunc(is.Measures, func(x building.Measure) bool { return x.ID == m.ID })
		if i >= 0 && m.Rafters != nil && is.Measures[i].Rafters == nil {
			lost = append(lost, fmt.Sprintf("%srafter_share %g and rafter_conductivity %g of %s", text, m.Rafters.Share, m.Rafters.Conductivity, m.ID))
		}
	}
	return lost
}

// countsTwice names the measures of the heat loss whose insulation may be what this change says is built.
func (j *job) countsTwice(ctx context.Context, c *Change, now, after *state) error {
	if after.b.Heat == nil || now == after {
		return nil
	}
	least := math.Inf(1)
	for _, m := range after.b.Heat.Measures {
		if m.Insulation != nil {
			least = min(least, m.Thickness)
		}
	}
	if math.IsInf(least, 1) {
		return nil
	}
	before := now.insulated
	if now.result != nil {
		before = heat.Insulated(now.b, now.result.Geometry)
	}
	if !slices.ContainsFunc(heat.Insulated(after.b, after.result.Geometry), func(x heat.Built) bool {
		return x.Thickness >= least-heat.Alike && !slices.Contains(before, x)
	}) {
		return nil // the surface takes most of the time, and most changes have nothing to do with it
	}
	surface, err := j.cutSurface(ctx, after)
	if err != nil {
		return err
	}
	c.Twice = surface.Skin(after.b, after.result.Geometry, j.Input.Tool.Language).Again(before)
	for _, x := range c.Twice {
		c.Remarks = append(c.Remarks, fmt.Sprintf("%s (write_heat, drop: %s)", x.Text, x.Measure))
	}
	surface = nil
	runtime.GC()
	return nil
}

// PlannedLayers says that layers are planned which the heat loss leaves out.
type PlannedLayers struct {
	Roof string `json:"roof,omitempty"` // or a floor or ceiling:
	Room string `json:"room,omitempty"`
	Part string `json:"part,omitempty"`
	Text string `json:"text"`
}

// notCounted names the first roof with a plan, and the first floor or ceiling with planned layers.
func (j *job) notCounted(now *state) (list []PlannedLayers) {
	lang := j.Input.Tool.Language
	for _, e := range j.roofs(now.b) {
		if e.Props[building.PlannedLayers] != nil {
			list = append(list, PlannedLayers{Roof: e.ID, Text: i18n.T(lang, "The planned layers of the roof are not counted here.")})
			break
		}
	}
	for _, storey := range now.b.Storeys {
		for _, r := range storey.Rooms {
			for _, part := range []string{"floor", "ceiling"} {
				if _, _, s := now.surfaceOf(r.ID, part); s != nil && slices.ContainsFunc(s.Layers, func(l building.Layer) bool { return l.State == building.Planned }) {
					return append(list, PlannedLayers{Room: r.ID, Part: part, Text: i18n.T(lang, "Planned layers of floors and ceilings are not counted here.")})
				}
			}
		}
	}
	return list
}

// recordedAs finds a recorded material by what people call it. The recorded name itself always counts.
func (s *state) recordedAs(name string, recorded []string) (string, error) {
	if slices.Contains(recorded, name) {
		return name, nil
	}
	var found []string
	for _, m := range recorded {
		if slices.ContainsFunc([]string{m, s.materialName(m, "en"), s.materialName(m, "de")}, func(x string) bool { return strings.EqualFold(oneLine(x), oneLine(name)) }) {
			found = append(found, m)
		}
	}
	switch len(found) {
	case 0:
		return name, nil
	case 1:
		return found[0], nil
	}
	return "", fault.New(fault.Usage, "material", "several recorded materials are called %s: %s; use the recorded name", name, strings.Join(found, ", "))
}

// known refuses a material that no recorded layer has: its conductivity would do nothing, and nobody would notice.
func known(material string, layered []string) error {
	const longest, most = 200, 20
	switch {
	case len([]rune(material)) > longest:
		return fault.New(fault.Usage, "material", "the name is too long; %d characters are possible", longest)
	case slices.Contains(layered, material):
		return nil
	case len(layered) == 0:
		return fault.New(fault.Ref, material, "no layer has this material, because no layers are recorded")
	}
	return fault.New(fault.Ref, material, "no layer has this material; recorded are %s", strings.Join(layered[:min(len(layered), most)], ", "))
}

func (args *WriteHeatArgs) apply(h *building.Heat, e *heat.Envelope, layered []string) error {
	for _, x := range args.Rooms {
		if len(x.Rooms) == 0 {
			return fault.New(fault.Usage, "rooms", "name at least one room")
		}
		for _, id := range x.Rooms {
			if !slices.ContainsFunc(e.Rooms, func(r heat.Room) bool { return r.ID == id }) {
				if e.Uncomputed(id) {
					return uncomputed(id)
				}
				return fault.New(fault.Ref, id, "no such room")
			}
			room := building.HeatRoom{Room: id, Heated: x.Heated, Temperature: x.Temperature}
			if i := slices.IndexFunc(h.Rooms, func(r building.HeatRoom) bool { return r.Room == id }); i < 0 {
				h.Rooms = append(h.Rooms, room)
			} else {
				if room.Temperature == nil && h.Rooms[i].Heated == x.Heated {
					room.Temperature = h.Rooms[i].Temperature
				}
				h.Rooms[i] = room
			}
		}
	}
	if args.Temperatures != nil || len(args.Forget) > 0 {
		if h.Temperatures == nil {
			h.Temperatures = &building.Temperatures{}
		}
		given := args.Temperatures
		if given == nil {
			given = &building.Temperatures{}
		}
		to, known := h.Temperatures, 0
		for _, x := range []struct {
			name string
			to   **float64
			from *float64
		}{{"inside", &to.Inside, given.Inside}, {"outside", &to.Outside, given.Outside}, {"ground", &to.Ground, given.Ground}, {"loft", &to.Loft, given.Loft}, {"unheated", &to.Unheated, given.Unheated}, {"neighbour", &to.Neighbour, given.Neighbour}} {
			if slices.Contains(args.Forget, x.name) {
				*x.to = nil
				known++
			}
			if x.from != nil {
				*x.to = x.from
			}
		}
		if known < len(args.Forget) {
			return fault.New(fault.Usage, "forget", "has to be one of %s", "inside, outside, ground, loft, unheated, neighbour")
		}
	}
	for _, x := range args.Beyond {
		objects, err := parts(e, x.Objects)
		if err != nil {
			return err
		}
		if x.Is != heat.Unknown && x.Is != Assumed && !slices.Contains(building.BeyondKinds, x.Is) {
			return fault.New(fault.Usage, "is", "has to be one of %s", strings.Join(append(slices.Clone(building.BeyondKinds), heat.Unknown, Assumed), ", "))
		}
		h.Beyond = slices.DeleteFunc(h.Beyond, func(o building.Beyond) bool { return slices.Contains(objects, o.Object) })
		for _, o := range objects {
			// not known is what the model says by itself, except for a wall that it takes to look outside
			if x.Is != Assumed && (x.Is != heat.Unknown || e.Assumable(o)) {
				h.Beyond = append(h.Beyond, building.Beyond{Object: o, Is: x.Is})
			}
		}
	}
	for _, x := range args.Values {
		if err := x.apply(h, e); err != nil {
			return err
		}
	}
	for _, x := range args.Materials {
		stored := slices.ContainsFunc(h.Materials, func(o building.Conductivity) bool { return o.Material == x.Material })
		if err := known(x.Material, layered); err != nil && !stored {
			return err
		}
		h.Materials = slices.DeleteFunc(h.Materials, func(o building.Conductivity) bool { return o.Material == x.Material })
		if x.Conductivity != 0 {
			h.Materials = append(h.Materials, x)
		}
	}
	for _, id := range args.Drop {
		i := slices.IndexFunc(h.Measures, func(m building.Measure) bool { return m.ID == id })
		if i < 0 {
			return fault.New(fault.Ref, id, "no such measure")
		}
		h.Measures = slices.Delete(h.Measures, i, i+1)
	}
	return measures(h, e, args.Measures)
}

func (x *ValueArgs) apply(h *building.Heat, e *heat.Envelope) error {
	objects, err := parts(e, x.Objects)
	if err != nil {
		return err
	}
	v := building.UValue{Objects: objects, U: x.U, To: x.To}
	switch {
	case x.Remove:
	case x.Typical != nil && (x.U != 0 || x.To != 0):
		return fault.New(fault.Usage, "typical", "give either a value of your own or a typical one")
	case x.Typical != nil:
		u, place, err := heat.TypicalValues().Value(*x.Typical)
		if err != nil {
			return err
		}
		for i := range e.Parts {
			if p := &e.Parts[i]; slices.Contains(objects, p.Object) && !heat.TypicalValues().Fits(*x.Typical, p.Kind) {
				return fault.New(fault.Usage, "typical", "this typical value is meant for another kind of part")
			}
		}
		if v.U, v.Typical = u.Low, place; u.High > u.Low {
			v.To = u.High
		}
	case x.U == 0:
		return fault.New(fault.Usage, "u", "a U-value is missing")
	}
	if x.Thickness != 0 || x.Conductivity != 0 {
		v.Added = &building.Insulation{Thickness: x.Thickness, Conductivity: x.Conductivity}
	}
	for i := range h.Values {
		h.Values[i].Objects = slices.DeleteFunc(h.Values[i].Objects, func(o string) bool { return slices.Contains(objects, o) })
	}
	h.Values = slices.DeleteFunc(h.Values, func(o building.UValue) bool { return len(o.Objects) == 0 })
	if !x.Remove {
		h.Values = append(h.Values, v)
	}
	return nil
}
