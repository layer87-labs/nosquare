package heat

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
)

// deck is what lies between a room and whatever is above or below it. Its layers are recorded from two sides: those of the
// ceiling below and those of the floor above, each from the room into the structure.
type deck struct {
	layers []geometry.WallLayer // from the warm side to the cold one
	why    string               // there is no U-value from them
	// halved: the room on the other side has no layers recorded, and nobody knows how thick everything together is. Something
	// may be missing without anybody noticing.
	halved bool
	thick  *float64 // mm; nil when nobody knows
}

// carries says whether a layer holds the others up.
func carries(function string) bool { return function == "structure" || function == "joists" }

// existing are the layers of a floor or ceiling that are there, as those of a wall. Joists count like rafters: wood with
// something between. hung says that a ceiling hangs below them, with air above it that nobody has the figures for.
func existing(s *geometry.Surface) (layers []geometry.WallLayer, hung bool) {
	if s == nil {
		return nil, false
	}
	for _, l := range s.Layers {
		if l.State.Or() != building.Existing {
			continue
		}
		if l.Function == "suspended" || l.Drop != nil {
			hung = true
		}
		x := geometry.WallLayer{ID: l.ID, Function: l.Function, Material: l.Material, Thickness: l.Thickness, Between: l.Between, Width: l.Width, Spacing: l.Spacing}
		if l.Function == "joists" {
			x.Function = "rafters"
		}
		layers = append(layers, x)
	}
	return layers, hung
}

// carriers counts the layers of a surface that hold it up.
func carriers(s *geometry.Surface) (n int) {
	if s != nil {
		for _, l := range s.Layers {
			if l.State.Or() == building.Existing && carries(l.Function) {
				n++
			}
		}
	}
	return n
}

// deck finds the layers of a ceiling or floor on both of its sides.
func (v *valuer) deck(p *Part) (d deck) {
	near, far := v.room(p.Room), v.room(p.Beside)
	if near == nil {
		return d
	}
	one, two := near.Ceiling, (*geometry.Surface)(nil)
	if p.Kind == Floor {
		one = near.Floor
	}
	if far != nil {
		if two = far.Floor; p.Kind == Floor {
			two = far.Ceiling
		}
	}
	layers, hung := existing(one)
	others, hungToo := existing(two)
	if d.layers = layers; len(others) > 0 {
		slices.Reverse(others)
		d.layers = append(d.layers, others...)
	}
	if len(d.layers) == 0 {
		return d
	}
	above := near // the room whose floor this is
	if p.Kind == Ceiling {
		above = far
	}
	slab := v.slab(above)
	var solid []geometry.WallLayer // the raw slab; beams are none
	for i := range d.layers {
		if l := &d.layers[i]; l.Function == "structure" {
			if l.Thickness.Value == nil && slab != nil && carriers(one)+carriers(two) == 1 { // it is the slab, and that was recorded
				l.Thickness = *slab
			}
			solid = append(solid, *l)
		}
	}
	whole, known := v.between(p, near, far)
	switch {
	case carriers(one) > 0 && carriers(two) > 0:
		d.why = TwoSided
	case hung || hungToo:
		d.why = NoAir
	case unfit(d.layers, whole, known, carriers(one)+carriers(two) > 0), slab != nil && len(solid) == carriers(one)+carriers(two) && unfit(solid, *slab, true, true):
		d.why = NoSum
	case carriers(one)+carriers(two) == 0:
		d.why = NoCarrier
	}
	const sharp = 10.0 // mm; with a larger uncertainty a missing layer does not show
	d.halved = far != nil && (!known || *whole.Sigma > sharp) && (len(layers) == 0 || len(others) == 0)
	switch sum, complete := thickness(d.layers); {
	case known:
		d.thick = whole.Value
	case d.why == "" && complete && !d.halved:
		d.thick = &sum
	}
	return d
}

// describe says of a floor, ceiling or roof what matters for insulating it.
func (v *valuer) describe(p *Part) {
	var layers []geometry.WallLayer
	switch p.Kind {
	case RoofPart:
		layers = v.layers(p)
	case Ceiling, Floor:
		d := v.deck(p)
		p.thick, layers = d.thick, d.layers
	default:
		return
	}
	ribs, free, height, known := 0, 0, 0.0, true
	for i := range layers {
		l := &layers[i]
		if l.Function != "rafters" { // battens take no insulation
			continue
		}
		if ribs++; l.Between != nil && !hollow(l) {
			continue
		}
		free++ // empty, or nobody has said what lies there
		if l.Thickness.Value == nil {
			known = false
		} else {
			height += *l.Thickness.Value
		}
	}
	p.filled = ribs > 0 && free == 0
	if free > 0 && known {
		p.free = &height
	}
	p.solid = ribs == 0 && slices.ContainsFunc(layers, func(l geometry.WallLayer) bool { return carries(l.Function) })
}

// thickness adds up layers. complete is false when one of them is not known.
func thickness(layers []geometry.WallLayer) (sum float64, complete bool) {
	complete = true
	for i := range layers {
		if l := &layers[i]; l.Counts() {
			if l.Thickness.Value == nil {
				complete = false
				continue
			}
			sum += *l.Thickness.Value
		}
	}
	return sum, complete
}

func (v *valuer) room(id string) *geometry.Room {
	if i := slices.IndexFunc(v.g.Rooms, func(r *geometry.Room) bool { return r.ID == id && id != "" }); i >= 0 {
		return v.g.Rooms[i]
	}
	return nil
}

func (v *valuer) storey(id string) *geometry.Storey {
	if i := slices.IndexFunc(v.g.Storeys, func(s *geometry.Storey) bool { return s.ID == id }); i >= 0 {
		return v.g.Storeys[i]
	}
	return nil
}

// slab is how thick the raw slab below a room is, or nil when nobody has said it. A room may have one of its own, which is
// not in the geometry; then nothing is said here about that of its storey.
func (v *valuer) slab(r *geometry.Room) *geometry.Quantity {
	if r == nil || slices.ContainsFunc(v.b.Observations, func(o *observation.Observation) bool {
		return o.Param == "slab_thickness" && o.Target.ID == r.ID
	}) {
		return nil
	}
	if s := v.storey(r.Storey); s != nil && s.SlabThickness != nil && s.SlabThickness.Value != nil && s.SlabThickness.Provenance != observation.Assumed {
		return s.SlabThickness
	}
	return nil
}

// between is how thick everything between two rooms is, from the heights of the ceiling below and the floor above. known is
// false when one of them is not known for sure or is not level.
func (v *valuer) between(p *Part, near, far *geometry.Room) (whole geometry.Quantity, known bool) {
	if far == nil {
		return whole, false
	}
	low, high := near, far
	if p.Kind == Floor {
		low, high = far, near
	}
	level := func(r *geometry.Room, s *geometry.Surface) (z, variance float64, ok bool) {
		at := v.storey(r.Storey)
		if s == nil || len(s.Facets) == 0 || !s.Determined || s.Provenance == observation.Assumed || at == nil || !at.Elevation.Determined || at.Elevation.Provenance == observation.Assumed {
			return 0, 0, false
		}
		z = s.Facets[0][0][2]
		for _, facet := range s.Facets {
			for _, p := range facet {
				if math.Abs(p[2]-z) > 1 {
					return 0, 0, false
				}
			}
		}
		for _, sigma := range []*float64{s.Sigma, at.Elevation.Sigma} {
			if sigma != nil {
				variance += *sigma * *sigma
			}
		}
		return z, variance, true
	}
	under, one, ok := level(low, low.Ceiling)
	over, two, too := level(high, high.Floor)
	if !ok || !too || over <= under {
		return whole, false
	}
	thick, sigma := over-under, math.Sqrt(one+two)
	return geometry.Quantity{Value: &thick, Sigma: &sigma, Determined: true}, true
}

// unfit reports whether layers cannot add up to a thickness. Within the uncertainty of both, and always within a few
// millimetres, they agree, as those of a wall do.
func unfit(layers []geometry.WallLayer, whole geometry.Quantity, known, complete bool) bool {
	if !known || len(layers) == 0 {
		return false
	}
	const least = 5.0 // mm
	sum, all := thickness(layers)
	complete = complete && all
	variance := 0.0
	for _, q := range append([]geometry.WallLayer{{Thickness: whole}}, layers...) {
		if sigma := q.Thickness.Sigma; sigma != nil {
			variance += *sigma * *sigma
		}
	}
	tolerance := max(least, 3*math.Sqrt(variance))
	return sum > *whole.Value+tolerance || complete && sum < *whole.Value-tolerance
}

// text says where the U-value of a floor or ceiling comes from. air is the sentence for every part.
func (d *deck) text(p *Part, mixed bool, air, lang string) string {
	switch {
	case mixed && p.Kind == Floor:
		air = i18n.T(lang, "computed from the layers. The figures for the air at the surfaces, those for heat going down from an older edition, and the method for beams come from excerpts and were not checked in the original.")
	case mixed:
		air = i18n.T(lang, "computed from the layers. The figures for the air at the surfaces and the method for beams come from excerpts and were not checked in the original.")
	case p.Kind == Floor:
		air = i18n.T(lang, "computed from the layers. The figures for the air at the surfaces come from an excerpt, those for heat going down from an older edition, and were not checked in the original.")
	}
	if p.Kind == Floor && p.Other == Ground {
		air = i18n.T(lang, "%s What the ground itself holds back is not counted.", air)
	}
	if d.halved {
		air = i18n.T(lang, "%s Only one side has layers entered, the floor above or the ceiling below. If something is missing there, the value is wrong.", air)
	}
	return air
}
