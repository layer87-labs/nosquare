package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Battens are the counter battens and the battens below a field of solar panels, as the layers of the roof have them.
// Only those outside the rafters are meant: boards in a room can hang on battens too.
type Battens struct {
	// Layers is false when nobody has entered the layers of this side of the roof. Then nobody knows what is there.
	Layers bool `json:"layers"`
	// Counter run up the roof on the rafters, for the air behind the tiles; nil when the layers have none.
	Counter *Batten `json:"counter_battens,omitempty"`
	// Battens run across, and the tiles hang on them; nil when the layers have none.
	Battens *Batten `json:"battens,omitempty"`
}

// Batten is a layer of battens. A measure that nobody has entered has no value.
type Batten struct {
	Layer     string   `json:"layer"`
	Material  string   `json:"material"`
	Thickness Quantity `json:"thickness"`
	Width     Quantity `json:"width"`
	Spacing   Quantity `json:"spacing"`
	// Placed says where the places in Strips come from, and Basis how well they are known. Without a source of places
	// there are no strips.
	Placed string     `json:"placed,omitempty"`
	Basis  Provenance `json:"basis,omitempty"`
	Strips []Strip    `json:"-"`
}

// The ways to know where battens lie.
const (
	OnRafters     = "rafters"    // counter battens lie on the recorded rafters
	FromLowerEdge = "lower_edge" // counted with the recorded spacing from the lower edge of the roof: nobody records the first one
)

// Strip is one batten where it lies below panels, in the lengths of Rafters: where it begins and ends, and its middle at
// both ends, which differ on a rafter that does not run quite straight.
type Strip struct {
	At   [2]float64 `json:"at"`
	From float64    `json:"from"`
	To   float64    `json:"to"`
}

// leastSpacing is the smallest distance of battens that is drawn, mm.
const leastSpacing = 50.0

// BattensUnder finds the recorded battens below a field of panels, or nil when RaftersUnder finds nothing for it.
func BattensUnder(g *Geometry, field string) *Battens {
	if r := RaftersUnder(g, field); r != nil {
		return r.Battens(g)
	}
	return nil
}

// Battens are the recorded battens below the field of panels whose rafters these are.
func (r *Rafters) Battens(g *Geometry) *Battens {
	f := g.Solar[slices.IndexFunc(g.Solar, func(f *SolarField) bool { return f.ID == r.Field })]
	roof, x := g.RoofSide(f.OnRoof)
	result := &Battens{Layers: len(x.Layers) > 0}
	for _, l := range outsideRafters(x.Layers) {
		b := &Batten{Layer: l.ID, Material: l.Material, Thickness: entered(&l.Thickness, l.Remainder), Width: entered(l.Width, false), Spacing: entered(l.Spacing, false)}
		if l.Function == "battens" {
			result.Battens = b
		} else {
			result.Counter = b
		}
	}

	s := newSlope(roof, x)
	low, _ := gridRing(&s).Bounds()
	panels := make([][2][2]float64, len(f.Panels))
	for i, p := range f.Panels {
		ring := make(plane.Ring, len(p.Solid.Bottom))
		for k, q := range p.Solid.Bottom {
			ring[k] = s.of(q.Plan()).Sub(low)
		}
		a, b := ring.Bounds()
		panels[i] = [2][2]float64{a, b}
	}
	// below gives the parts of a line that lie below panels; the gap between two of them is no end
	below := func(axis int, at float64) (parts [][2]float64) {
		gap := f.Gap/2 + 1
		for _, p := range panels {
			if p[0][axis]-gap <= at && at <= p[1][axis]+gap {
				parts = append(parts, [2]float64{p[0][1-axis], p[1][1-axis]})
			}
		}
		slices.SortFunc(parts, func(a, b [2]float64) int { return int(math.Copysign(1, a[0]-b[0])) })
		var joined [][2]float64
		for _, p := range parts {
			if n := len(joined); n > 0 && p[0] <= joined[n-1][1]+2*gap {
				joined[n-1][1] = max(joined[n-1][1], p[1])
				continue
			}
			joined = append(joined, p)
		}
		return joined
	}
	if b := result.Counter; b != nil && r.Along == 0 && len(r.Under) > 0 {
		b.Placed, b.Basis = OnRafters, r.Basis
		for _, x := range r.Under {
			b.Basis = observation.Weakest(b.Basis, x.Basis)
			for _, p := range below(0, x.At) {
				if from, to := max(p[0], x.From), min(p[1], x.To); from < to {
					b.Strips = append(b.Strips, Strip{[2]float64{x.place(from), x.place(to)}, from, to})
				}
			}
		}
	}
	if b := result.Battens; b != nil && b.Spacing.known() {
		if step := b.Spacing.number(); step >= max(leastSpacing, b.Width.number()) {
			b.Placed, b.Basis = FromLowerEdge, observation.Assumed
			for at := b.Width.number() / 2; at < r.High[1]; at += step {
				for _, p := range below(1, at) {
					b.Strips = append(b.Strips, Strip{[2]float64{plane.R1(at), plane.R1(at)}, p[0], p[1]})
				}
			}
		}
	}
	return result
}

// entered is a measure of a layer as somebody has recorded it. What the others leave of the roof nobody has.
func entered(q *Quantity, remainder bool) Quantity {
	if !q.known() || remainder {
		return Quantity{Provenance: observation.Assumed}
	}
	return *q
}

// outsideRafters are the layers of battens and counter battens that lie outside the rafters, from inside to outside, at
// most one of either kind counts: the outermost. Where no rafters are among the layers, only those right below the covering
// are sure to be outside.
func outsideRafters(layers []WallLayer) (found []WallLayer) {
	start := -1
	for i := range layers {
		if layers[i].Function == "rafters" {
			start = i
		}
	}
	if start < 0 {
		start = len(layers) - 1
		if start < 0 || layers[start].Function != "covering" {
			return nil
		}
		for start > 0 && slices.Contains([]string{"battens", "counter_battens", "air"}, layers[start-1].Function) {
			start--
		}
		start--
	}
	for _, l := range layers[start+1:] {
		if l.Function == "battens" || l.Function == "counter_battens" {
			found = append(found, l)
		}
	}
	return found
}
