package heat

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Where a U-value comes from.
const (
	Entered  = "entered"  // by a person
	Recorded = "recorded" // by a person, at the part itself
	Listed   = "typical"  // chosen from typical values
	Layers   = "layers"   // computed from the layers and the conductivities a person has entered
)

// Resistances between air and surface in m² K/W, by the direction of the heat. They are ascribed to the French rules for the
// thermal computation of existing buildings, "Méthodes Parois opaques". Seen only as an excerpt, not checked in the original:
// https://rt-re-batiment.developpement-durable.gouv.fr/IMG/pdf/4-fascicule_parois_opaques_methodes.pdf
// The figure for heat that goes down was only seen in an excerpt of an older edition.
const (
	insideWall     = 0.13
	insideUpward   = 0.10
	insideDownward = 0.17
	outsideAlways  = 0.04
)

// U is what a square metre lets through, in W/(m² K).
type U struct {
	Low    float64 `json:"low"`
	High   float64 `json:"high"`
	Source string  `json:"source"`
	// Estimated: nobody has measured or read it anywhere for this house.
	Estimated bool   `json:"estimated"`
	Text      string `json:"text"` // where it comes from, in words
}

// surfaces are the resistances between air and the surfaces of a part, both sides together, from the least to the most they can
// be. That the other side holds back at most as much as the one in the room where no wind blows is an assumption of this
// program, from no publication. Ground lies against it without any air, and what the ground itself holds back is not counted.
func surfaces(p *Part, sheltered bool) (least, most float64) {
	in := insideWall
	switch p.Kind {
	case RoofPart, Ceiling:
		in = insideUpward
	case Floor:
		in = insideDownward
	}
	switch p.Other {
	case Ground:
		return in, in
	case Outside:
		if !sheltered {
			return in + outsideAlways, in + outsideAlways
		}
	case Unknown:
		return in, 2 * in
	}
	return in + outsideAlways, 2 * in
}

// with is a U-value after more insulation: U = 1 / (1/U0 + d/λ).
func with(u, thickness, conductivity float64) float64 {
	return 1 / (1/u + thickness/1000/conductivity)
}

// valuer knows the U-values of the parts.
type valuer struct {
	b         *building.Building
	g         *geometry.Geometry
	lang      string
	given     map[string]*building.UValue
	materials map[string]float64
}

func newValuer(b *building.Building, g *geometry.Geometry, lang string) *valuer {
	v := &valuer{b, g, lang, map[string]*building.UValue{}, map[string]float64{}}
	if b.Heat != nil {
		for i := range b.Heat.Values {
			for _, o := range b.Heat.Values[i].Objects {
				v.given[o] = &b.Heat.Values[i]
			}
		}
		for _, m := range b.Heat.Materials {
			v.materials[m.Material] = m.Conductivity
		}
	}
	return v
}

// of is the U-value of a part, or nil. unknown names the materials without a conductivity while everything else that is
// needed to compute it from layers is there; why says what else stands in the way. A typical value comes last: it only counts
// while nobody has given a U-value and the layers give none.
func (v *valuer) of(p *Part) (result *U, unknown []string, why string) {
	x := v.given[p.Object]
	if x != nil && x.Typical == "" {
		return v.chosen(x, p), nil, ""
	}
	result, unknown, why = v.known(p)
	if result == nil && x != nil {
		return v.chosen(x, p), unknown, ""
	}
	if result != nil && x != nil && x.Added != nil {
		result.Text = i18n.T(v.lang, "%s (the %g cm of insulation added later are not counted here)", result.Text, x.Added.Thickness/10)
	}
	return result, unknown, why
}

// chosen is the U-value somebody has given for a part, with insulation that came later.
func (v *valuer) chosen(x *building.UValue, p *Part) *U {
	u := &U{Low: x.U, High: max(x.U, x.To), Source: Entered, Text: i18n.T(v.lang, "entered")}
	if list := TypicalValues(); x.Typical != "" && !list.fits(x, p.Kind) {
		u.Estimated, u.Text = true, i18n.T(v.lang, "where the value comes from is not known: the typical values do not have it at the place it names")
	} else if x.Typical != "" {
		u.Source, u.Estimated, u.Text = Listed, true, i18n.T(v.lang, "typical value, not measured here: %s", TypicalValues().Describe(x.Typical, v.lang))
		if s := TypicalValues().Source; s.Short != "" && strings.HasPrefix(x.Typical, s.ID+"/") {
			u.Text = i18n.T(v.lang, "%s from %s", u.Text, s.Short)
		}
	}
	if x.Added != nil {
		u.Low, u.High = with(u.Low, x.Added.Thickness, x.Added.Conductivity), with(u.High, x.Added.Thickness, x.Added.Conductivity)
		u.Text = i18n.T(v.lang, "%s, with %g cm of insulation added later", u.Text, x.Added.Thickness/10)
	}
	return u.rounded()
}

// known is the U-value that is recorded at a part, or that its layers give.
func (v *valuer) known(p *Part) (result *U, unknown []string, why string) {
	if value, ok := v.recorded(p); ok {
		return (&U{Low: value, High: value, Source: Recorded, Estimated: v.b.PropertySources[p.Object]["core.u_value"] == "assumption", Text: i18n.T(v.lang, "recorded at the part")}).rounded(), nil, ""
	}
	layers := v.layers(p)
	if len(layers) == 0 {
		return nil, nil, ""
	}
	var between deck
	if p.Kind == Ceiling || p.Kind == Floor {
		if between = v.deck(p); between.why != "" {
			return nil, nil, between.why
		}
	} else if v.contradict(p) {
		return nil, nil, NoSum
	}
	low, high, unknown, why := v.through(layers, p)
	if len(unknown) > 0 || why != "" {
		return nil, unknown, why
	}
	mixed := slices.ContainsFunc(layers, func(l geometry.WallLayer) bool { return l.Ribs() && !hollow(&l) })
	text := i18n.T(v.lang, "computed from the layers. The figures for the air at the surfaces come from an excerpt and were not checked in the original.")
	if p.Kind == Ceiling || p.Kind == Floor {
		text = between.text(p, mixed, text, v.lang)
	} else if mixed {
		text = i18n.T(v.lang, "computed from the layers. The figures for the air at the surfaces and the method for rafters come from excerpts and were not checked in the original.")
	}
	return (&U{Low: low, High: high, Source: Layers, Estimated: true, Text: text}).rounded(), nil, ""
}

func (u *U) rounded() *U {
	u.Low, u.High = plane.Round(u.Low, 3), plane.Round(u.High, 3)
	return u
}

// recorded is the U-value that is written at a wall, a window or a roof.
func (v *valuer) recorded(p *Part) (float64, bool) {
	var props map[string]any
	switch p.Kind {
	case Wall, InnerWall:
		if x := v.wall(p.Object); x != nil {
			props = x.Props
		}
	case Window, Door:
		if i := slices.IndexFunc(v.g.Openings, func(x *geometry.Opening) bool { return x.ID == p.Object }); i >= 0 {
			props = v.g.Openings[i].Props
		}
	case RoofPart, RoofWindow:
		if r, _ := v.slope(p.Object); r != nil {
			props = r.Props
		}
		if i := slices.IndexFunc(v.g.Elements, func(x *geometry.Element) bool { return x.ID == p.Object }); i >= 0 {
			props = v.g.Elements[i].Props
		}
	}
	switch x := props["core.u_value"].(type) {
	case float64:
		return x, x > 0
	case int:
		return float64(x), x > 0
	}
	return 0, false
}

func (v *valuer) wall(id string) *geometry.Wall {
	if i := slices.IndexFunc(v.g.Walls, func(x *geometry.Wall) bool { return x.ID == id }); i >= 0 {
		return v.g.Walls[i]
	}
	return nil
}

func (v *valuer) slope(object string) (*geometry.Roof, *geometry.RoofPlane) {
	for _, r := range v.g.Roofs {
		for i := range r.Planes {
			if r.ID+"/"+r.Planes[i].ID == object {
				return r, &r.Planes[i]
			}
		}
	}
	return nil, nil
}

// layers are those of a part, from inside to outside.
func (v *valuer) layers(p *Part) []geometry.WallLayer {
	switch p.Kind {
	case RoofPart:
		if _, s := v.slope(p.Object); s != nil {
			return s.Layers
		}
	case Wall, InnerWall:
		if x := v.wall(p.Object); x != nil && len(x.Faces) == 2 {
			layers := slices.Clone(x.Layers)
			if x.Faces[1].Room != nil && *x.Faces[1].Room == p.Room {
				slices.Reverse(layers)
			}
			return layers
		}
	case Ceiling, Floor:
		return v.deck(p).layers
	}
	return nil
}

// contradict reports whether the layers of a part cannot add up to its thickness.
func (v *valuer) contradict(p *Part) (bad bool) {
	if p.Kind == RoofPart {
		if _, s := v.slope(p.Object); s != nil {
			_, bad = s.Contradicts()
		}
	} else if x := v.wall(p.Object); x != nil {
		_, bad = x.Contradicts()
	}
	return bad
}

// air reports whether air is recorded in a part, or a covering, which has air behind it.
func (v *valuer) air(p *Part) bool {
	layers := v.layers(p)
	for i := range layers {
		if l := &layers[i]; l.Counts() && (airy(l) || hollow(l)) {
			return true
		}
	}
	return false
}

// unnamed is what people write for a material they do not know.
const unnamed = "unknown"

// Materials are those of all layers of walls, roofs, floors and ceilings, by name.
func Materials(g *geometry.Geometry) (names []string) {
	add := func(layers []geometry.WallLayer) {
		for i := range layers {
			l := &layers[i]
			for _, name := range []*string{&l.Material, l.Between} {
				if name != nil && *name != "" && *name != "air" && *name != unnamed && !slices.Contains(names, *name) {
					names = append(names, *name)
				}
			}
		}
	}
	for _, x := range g.Walls {
		add(x.Layers)
	}
	for _, r := range g.Roofs {
		for i := range r.Planes {
			add(r.Planes[i].Layers)
		}
	}
	for _, r := range g.Rooms {
		for _, s := range []*geometry.Surface{r.Floor, r.Ceiling} {
			layers, _ := existing(s)
			add(layers)
		}
	}
	slices.Sort(names)
	return names
}

func isAir(l *geometry.WallLayer) bool { return l.Function == "air" || l.Material == "air" }

// hollow are rafters or battens with nothing between them.
func hollow(l *geometry.WallLayer) bool { return l.Ribs() && l.Between != nil && *l.Between == "air" }

// airy is what lets the wind through at the outside: tiles, battens, the air below them, and foils.
func airy(l *geometry.WallLayer) bool {
	return isAir(l) || l.Function == "covering" || !l.Counts() || hollow(l) && l.Function != "rafters"
}

// Why there is no U-value from the layers although they are recorded.
const (
	NoFilling = "filling" // nobody has said what lies between the ribs
	NoSum     = "sum"     // they do not add up to the thickness recorded for the whole
	NoAir     = "air"     // there is air between, and how much that holds back is not known here
	NoSpace   = "spacing" // rafters or beams are wider than it is from the middle of one to the next
	NoCarrier = "carrier" // of a floor or ceiling: what carries it is not among them
	TwoSided  = "twice"   // what carries it is among those of the floor and among those of the ceiling below
)

// through computes the U-value of layers. Tiles and what is below them count as nothing, but the wind does not blow on what
// follows them, see surfaces. Air between two layers holds back some heat. How much depends on how it moves, and this program
// has no figures for it, so there is no U-value then; the same goes for empty rafters.
//
// A layer of rafters with insulation between them is worked out in two ways, and the truth lies between: heat that only
// goes straight through gives the upper bound of the resistance, heat that spreads freely within each layer the lower
// one. The method is ascribed to the Irish Technical Guidance Document L (2022). Seen only as an excerpt, not checked in the
// original:
// https://assets.gov.ie/static/documents/technical-guidance-document-l-conservation-of-fuel-and-energy-dwellings-2022.pdf
func (v *valuer) through(layers []geometry.WallLayer, p *Part) (low, high float64, unknown []string, why string) {
	sheltered := false
	for len(layers) > 0 && airy(&layers[len(layers)-1]) {
		sheltered = sheltered || layers[len(layers)-1].Counts()
		layers = layers[:len(layers)-1]
	}
	least, most := surfaces(p, sheltered)
	type way struct{ share, resistance float64 }
	need := func(material string) {
		if v.materials[material] == 0 && !slices.Contains(unknown, material) {
			unknown = append(unknown, material)
		}
	}
	var counted []*geometry.WallLayer
	for i := range layers {
		l := &layers[i]
		switch {
		case l.Ribs() && l.Between == nil:
			return 0, 0, nil, NoFilling
		case isAir(l) || hollow(l):
			why = NoAir
			continue
		case !l.Counts():
			continue
		case l.Ribs() && l.Width != nil && l.Width.Value != nil && l.Spacing != nil && l.Spacing.Value != nil && *l.Spacing.Value < *l.Width.Value:
			return 0, 0, nil, NoSpace
		case l.Material == unnamed || l.Ribs() && *l.Between == unnamed:
			return 0, 0, nil, NoU
		case l.Thickness.Value == nil || *l.Thickness.Value <= 0,
			l.Ribs() && (l.Width == nil || l.Width.Value == nil || l.Spacing == nil || l.Spacing.Value == nil || *l.Width.Value <= 0):
			return 0, 0, nil, NoU
		}
		need(l.Material)
		if l.Ribs() {
			need(*l.Between)
		}
		counted = append(counted, l)
	}
	switch {
	case why != "":
		return 0, 0, nil, why
	case len(unknown) > 0:
		return 0, 0, unknown, ""
	case len(counted) == 0:
		return 0, 0, nil, NoU
	}
	compute := func(surfaces float64) (straight, spread float64) {
		ways := []way{{1, surfaces}}
		spread = surfaces
		for _, l := range counted {
			d := *l.Thickness.Value / 1000
			r := d / v.materials[l.Material]
			if !l.Ribs() {
				spread += r
				for k := range ways {
					ways[k].resistance += r
				}
				continue
			}
			share := *l.Width.Value / *l.Spacing.Value
			between := d / v.materials[*l.Between]
			spread += 1 / (share/r + (1-share)/between)
			if len(ways) > 64 {
				return 0, 0
			}
			var next []way
			for _, w := range ways {
				next = append(next, way{w.share * share, w.resistance + r}, way{w.share * (1 - share), w.resistance + between})
			}
			ways = next
		}
		sum := 0.0
		for _, w := range ways {
			sum += w.share / w.resistance
		}
		return 1 / sum, spread
	}
	best, _ := compute(most)
	_, worst := compute(least)
	if best == 0 || worst == 0 {
		return 0, 0, nil, NoU
	}
	return 1 / math.Max(best, worst), 1 / worst, nil, ""
}
