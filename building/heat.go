package building

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/schema"
)

// Heat is what people have said about the heat of the house. Everything in it is optional, and what is missing is not known.
// Its objects may be gone from the model by now: package heat leaves those out and says so.
type Heat struct {
	Rooms  []HeatRoom `json:"rooms,omitempty"`
	Beyond []Beyond   `json:"beyond,omitempty"`
	// Materials are conductivities that a person has entered for the layers of walls and roofs.
	Materials []Conductivity `json:"materials,omitempty"`
	Values    []UValue       `json:"values,omitempty"`
	// Temperatures are those to compute with. Nobody has measured them; a person chooses them.
	Temperatures *Temperatures `json:"temperatures,omitempty"`
	// Measures are planned insulation and new windows. They change nothing in the model.
	Measures []Measure `json:"measures,omitempty"`
}

// Measure is insulation or new windows that somebody thinks about.
type Measure struct {
	ID      string   `json:"id"` // measure-<number>
	Kind    string   `json:"kind"`
	Objects []string `json:"objects"`
	*Insulation
	// U is that of new windows and doors, in W/(m² K).
	U float64 `json:"u,omitempty"`
	// Rafters is given when the insulation lies between them, or between the beams of a floor or ceiling, and grows nothing.
	Rafters *Rafters `json:"rafters,omitempty"`
}

// Rafters are the wood between which insulation lies.
type Rafters struct {
	Share        float64 `json:"share"`        // of the area, 0 to 1
	Conductivity float64 `json:"conductivity"` // of the wood
}

// MeasureKinds are what can be planned.
var MeasureKinds = []string{"outside_wall", "inside_wall", "roof", "top_ceiling", "ceiling_below", "floor_on_top", "cellar_ceiling", "windows"}

// Temperatures are in degrees Celsius; nil is not said.
type Temperatures struct {
	Inside    *float64 `json:"inside,omitempty" jsonschema:"in heated rooms"`
	Outside   *float64 `json:"outside,omitempty" jsonschema:"of the cold day to compute with"`
	Ground    *float64 `json:"ground,omitempty" jsonschema:"in the ground at the house"`
	Loft      *float64 `json:"loft,omitempty" jsonschema:"in a loft without heating"`
	Unheated  *float64 `json:"unheated,omitempty" jsonschema:"in rooms without heating"`
	Neighbour *float64 `json:"neighbour,omitempty" jsonschema:"in a neighbour's house that is not heated"`
}

// HeatRoom says whether a room is heated.
type HeatRoom struct {
	Room        string   `json:"room"`
	Heated      bool     `json:"heated"`
	Temperature *float64 `json:"temperature,omitempty"` // instead of the one for all rooms
}

// Beyond says what is on the other side of a wall, a ceiling or a floor.
type Beyond struct {
	Object string `json:"object"` // a wall, or <room>/ceiling, <room>/floor, <storey>/side-<letter>
	Is     string `json:"is"`     // one of BeyondKinds, or unknown where the model would assume something else
}

// Conductivity says how well a material conducts heat, in W/(m K).
type Conductivity struct {
	Material     string  `json:"material"`
	Conductivity float64 `json:"conductivity"`
}

// UValue is what a square metre of some parts lets through, in W/(m² K). Every object has at most one.
type UValue struct {
	Objects []string `json:"objects"`
	U       float64  `json:"u"`
	To      float64  `json:"to,omitempty"` // the upper end when only a range is known
	// Typical names the place in a list the value was chosen from, as <source>/<table>/<row or kind>/<class>. Empty: a person has
	// entered it.
	Typical string `json:"typical,omitempty"`
	// Added is insulation that was put on later and is not in U.
	Added *Insulation `json:"added,omitempty"`
}

// Insulation is a layer of it.
type Insulation struct {
	Thickness    float64 `json:"thickness"`    // mm
	Conductivity float64 `json:"conductivity"` // W/(m K)
}

// BeyondKinds are what can be on the other side.
var BeyondKinds = []string{"outside", "ground", "loft", "unheated", "neighbour_heated", "neighbour_unheated"}

const (
	heatPath = "model/heat.yaml"
	// MaxHeat limits every list in Heat.
	MaxHeat = 5000
)

// Clone is a copy that can be changed; of nothing it is an empty one.
func (h *Heat) Clone() Heat {
	if h == nil {
		return Heat{}
	}
	c := *h
	c.Rooms, c.Beyond, c.Materials, c.Values = slices.Clone(h.Rooms), slices.Clone(h.Beyond), slices.Clone(h.Materials), slices.Clone(h.Values)
	c.Measures = slices.Clone(h.Measures)
	for i := range c.Measures {
		c.Measures[i].Objects = slices.Clone(c.Measures[i].Objects)
	}
	for i := range c.Values {
		c.Values[i].Objects = slices.Clone(c.Values[i].Objects)
	}
	if h.Temperatures != nil {
		t := *h.Temperatures
		c.Temperatures = &t
	}
	return c
}

// sort puts every list into one order, so that the same content makes the same file.
func (h *Heat) sort() {
	slices.SortStableFunc(h.Rooms, func(a, b HeatRoom) int { return cmp.Compare(a.Room, b.Room) })
	slices.SortStableFunc(h.Materials, func(a, b Conductivity) int { return cmp.Compare(a.Material, b.Material) })
	for _, v := range h.Values {
		slices.Sort(v.Objects)
	}
	slices.SortStableFunc(h.Values, func(a, b UValue) int { return slices.Compare(a.Objects, b.Objects) })
	for _, m := range h.Measures {
		slices.Sort(m.Objects)
	}
	slices.SortStableFunc(h.Beyond, func(a, b Beyond) int { return cmp.Compare(a.Object, b.Object) })
}

// Check says what is wrong with it.
func (h *Heat) Check() error {
	for name, n := range map[string]int{"rooms": len(h.Rooms), "beyond": len(h.Beyond), "materials": len(h.Materials), "values": len(h.Values), "measures": len(h.Measures)} {
		if n > MaxHeat {
			return fault.New(fault.Limit, name, "more than %d entries", MaxHeat)
		}
	}
	if err := h.ranges(); err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, m := range h.Measures {
		switch {
		case ids[m.ID]:
			return fault.New(fault.Usage, m.ID, "%s is used twice", m.ID)
		case !slices.Contains(MeasureKinds, m.Kind):
			return fault.New(fault.Usage, "kind", "has to be one of %s", strings.Join(MeasureKinds, ", "))
		case m.Kind == "windows" && (m.U == 0 || m.Insulation != nil), m.Kind != "windows" && (m.U != 0 || m.Insulation == nil):
			return fault.New(fault.Usage, m.Kind, "new windows need a U-value, everything else a thickness and a conductivity")
		case m.Rafters != nil && !slices.Contains([]string{"roof", "top_ceiling", "ceiling_below", "floor_on_top", "cellar_ceiling"}, m.Kind):
			return fault.New(fault.Usage, m.Kind, "only a roof has rafters, and only floors and ceilings have beams")
		}
		ids[m.ID] = true
	}
	seen := map[string]bool{}
	for _, v := range h.Values {
		if v.To != 0 && v.To < v.U {
			return fault.New(fault.Usage, "to", "the upper end of a range lies below the lower one")
		}
		for _, o := range v.Objects {
			if seen[o] {
				return fault.New(fault.Usage, o, "has two U-values")
			}
			seen[o] = true
		}
	}
	return nil
}

// ranges are those of the schema, said in a way that helps whoever has typed a number.
func (h *Heat) ranges() error {
	var err error
	within := func(what string, v *float64, low, high float64, unit string) {
		if err == nil && v != nil && !(*v >= low && *v <= high) {
			err = fault.New(fault.Usage, what, "%g does not fit; it has to be between %g and %g %s", *v, low, high, unit)
		}
	}
	value := func(u *float64) { within("u", u, 0.05, 10, "W/(m²·K)") }
	layer := func(x *Insulation) {
		if x != nil {
			within("thickness", &x.Thickness, 5, 1000, "mm")
			within("conductivity", &x.Conductivity, 0.005, 0.5, "W/(m·K)")
		}
	}
	degrees := func(v *float64) { within("temperature", v, -60, 60, "°C") }
	if t := h.Temperatures; t != nil {
		for _, v := range []*float64{t.Inside, t.Outside, t.Ground, t.Loft, t.Unheated, t.Neighbour} {
			degrees(v)
		}
	}
	for _, r := range h.Rooms {
		degrees(r.Temperature)
	}
	for _, m := range h.Materials {
		within(m.Material, &m.Conductivity, 0.005, 500, "W/(m·K)")
	}
	for _, v := range h.Values {
		value(&v.U)
		if v.To != 0 {
			value(&v.To)
		}
		layer(v.Added)
	}
	for _, m := range h.Measures {
		if m.U != 0 {
			value(&m.U)
		}
		layer(m.Insulation)
		if m.Rafters != nil {
			within("share", &m.Rafters.Share, 0.01, 0.9, "")
			within("conductivity", &m.Rafters.Conductivity, 0.005, 500, "W/(m·K)")
		}
	}
	return err
}

// SetHeat records what has been said about heat, in place of what was there. b is not changed: WithHeat is the building that
// follows. Nothing else in the files depends on it, so nothing else is read again.
func (b *Building) SetHeat(ctx context.Context, store Store, h Heat) error {
	h = h.Clone()
	if err := h.Check(); err != nil {
		return err
	}
	h.sort()
	root, err := canon.FromValue(h)
	if err != nil {
		return fault.Wrap(fault.Usage, heatPath, err)
	}
	content := root.YAML()
	node, err := canon.ParseYAML(content, heatPath)
	if err != nil {
		return err
	}
	if problems := schema.Check(schema.Model, "heat_file", node, heatPath); len(problems) > 0 {
		return problems
	}
	if int64(len(content)) > DefaultLimits.FileBytes {
		return fault.New(fault.Limit, heatPath, "file is larger than %d bytes", DefaultLimits.FileBytes)
	}
	if err := store.Write(ctx, heatPath, content); err != nil {
		return fault.Wrap(fault.IO, heatPath, err)
	}
	return nil
}

// WithHeat is the same building after SetHeat. It shares everything else with b.
func (b *Building) WithHeat(h Heat) *Building {
	next, said := *b, h.Clone()
	said.sort()
	next.Heat = &said
	return &next
}
