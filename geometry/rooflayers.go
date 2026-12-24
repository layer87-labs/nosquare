package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// The two sides of a roof. The points of its planes lie on one of them, see building.Element.Corners.
const (
	RoofOutside = "outside" // the covering
	RoofInside  = "inside"  // the slope that one sees in the room
)

const (
	usualRoof      = 200.0 // mm, drawn while nobody knows the thickness
	leastTolerance = 5.0   // mm, as check allows between a sum and a thickness of the whole
)

// ribs are the kinds of layers that consist of two materials.
var ribs = []string{"rafters", "battens", "counter_battens"}

// Counts says whether a layer of a roof belongs to its thickness. A membrane of which nobody has said how thick it is does
// not: it is thinner than anything one can measure on a roof. Its thickness stays unknown.
func (l *WallLayer) Counts() bool { return l.Function != "membrane" || l.Thickness.known() }

// Ribs says whether a layer consists of rafters or battens with something between them.
func (l *WallLayer) Ribs() bool { return slices.Contains(ribs, l.Function) }

// Kind is how people call what a layer does.
func (l *WallLayer) Kind(lang string) string {
	switch l.Function {
	case "plaster":
		return i18n.T(lang, "Plaster")
	case "structure":
		return i18n.T(lang, "Structure")
	case "infill":
		return i18n.T(lang, "Infill")
	case "insulation":
		return i18n.T(lang, "Insulation")
	case "cladding", "suspended":
		return i18n.T(lang, "Cladding")
	case "air":
		return i18n.T(lang, "Air gap")
	case "membrane":
		return i18n.T(lang, "Membrane")
	case "boards":
		return i18n.T(lang, "Boards")
	case "joists":
		return i18n.T(lang, "Joists")
	case "screed":
		return i18n.T(lang, "Screed")
	case "finish":
		return i18n.T(lang, "Finish")
	case "rafters":
		return i18n.T(lang, "Rafters")
	case "battens":
		return i18n.T(lang, "Battens")
	case "counter_battens":
		return i18n.T(lang, "Counter battens")
	case "sarking":
		return i18n.T(lang, "Layer on the rafters")
	case "covering":
		return i18n.T(lang, "Covering")
	}
	return l.Function
}

// OutsideKnown says whether the heights of the covering of a plane are more than drawn. They are not when the roof was
// given from inside and nobody knows how thick it is.
func (r *Roof) OutsideKnown(p *RoofPlane) bool {
	return r.Corners != RoofInside || p.Thickness.Determined
}

// LayerSum is what the layers that count add up to, and false when one of them was not recorded.
func (x *RoofPlane) LayerSum() (float64, bool) {
	sum, _, _, complete := addUp(x.Layers)
	return plane.R1(sum), complete
}

func addUp(layers []WallLayer) (sum, sigma float64, class Provenance, complete bool) {
	var classes []Provenance
	complete = true
	for i := range layers {
		switch l := &layers[i]; {
		case !l.Counts():
		case !l.Thickness.known() || l.Remainder:
			complete = false
		default:
			sum, sigma = sum+l.Thickness.number(), math.Hypot(sigma, l.Thickness.uncertainty())
			classes = append(classes, l.Thickness.Provenance)
		}
	}
	return sum, sigma, observation.Weakest(classes...), complete && len(classes) > 0
}

// betterKnown says whether a is of a stronger class than b, or of the same and more exact.
func betterKnown(a, b Quantity) bool {
	if a.Provenance != b.Provenance {
		return observation.Weakest(a.Provenance, b.Provenance) == b.Provenance
	}
	return a.uncertainty() < b.uncertainty()
}

// roofLayers says whether something needs the format 1.8.
func (g *Geometry) roofLayers() bool {
	return slices.ContainsFunc(g.Roofs, func(r *Roof) bool {
		return r.Corners != "" || slices.ContainsFunc(r.Planes, func(p RoofPlane) bool { return p.BuildUp != nil })
	})
}

// roofing is what a plane of a roof consists of and how thick that makes it.
type roofing struct {
	thickness Quantity
	buildUp   *string
	layers    []WallLayer
	total     *Quantity
	source    string // of the total
	material  *string
}

// roofThickness adds up the layers of a plane. A thickness given for the whole counts when it is better known than the
// sum, or when a layer is not known. Without either nobody knows.
func (m *model) roofThickness(e *building.Element, p *building.RoofPlane) roofing {
	buildUp, own := m.b.RoofBuildUp(e, p)
	total, source, owner := m.dims.get(e.ID+"/"+p.ID, "thickness"), m.dims.source(e.ID+"/"+p.ID, "thickness"), e.ID
	if own {
		owner = "" // what was said of the roof is not said of this plane
	} else if total == nil {
		total, source = m.dims.get(e.ID, "thickness"), m.dims.source(e.ID, "thickness")
	}
	if buildUp == nil {
		if total == nil {
			total = pointer(assume(usualRoof))
		}
		return roofing{thickness: *total, material: p.Material}
	}
	result := roofing{buildUp: &buildUp.ID, layers: m.layers(owner, buildUp), total: total, source: source, material: p.Material}
	for i, l := range buildUp.Layers {
		layer := &result.layers[i]
		if layer.Source = m.dims.source(owner+"/"+l.ID, "thickness"); layer.Source == "" {
			layer.Source = m.dims.source(buildUp.ID+"/"+l.ID, "thickness")
		}
		if layer.Between = l.Between; layer.Ribs() {
			layer.Width, layer.Spacing = pointer(m.ofLayer(owner, buildUp.ID, l.ID, "width")), pointer(m.ofLayer(owner, buildUp.ID, l.ID, "spacing"))
		}
	}
	if last := result.layers[len(result.layers)-1]; result.material == nil && last.Function == "covering" {
		result.material = &last.Material
	}
	sum, sigma, class, complete := addUp(result.layers)
	switch added := quantity(sum, sigma, class); {
	case complete && (total == nil || !betterKnown(*total, added)):
		result.thickness = added
	case total != nil:
		result.thickness = *total
		if !complete {
			fillRemainder(result.layers, *total, (*WallLayer).Counts)
		}
	default:
		result.thickness = assume(max(usualRoof, sum))
	}
	return result
}

func (m *model) ofLayer(owner, buildUp, layer, param string) Quantity {
	if q := m.dims.get(owner+"/"+layer, param); q != nil {
		return *q
	}
	return orUnknown(m.dims.get(buildUp+"/"+layer, param))
}

// lift is how far straight up the covering lies above the points of a plane, and how thick the roof is there: nothing and
// nil when the points lie on the covering. Without a determined thickness it is only a guess.
func (w *work) lift(e *building.Element, p *building.RoofPlane) (up float64, thickness *Quantity) {
	if e.Corners != RoofInside {
		return 0, nil
	}
	var corners []Point3
	for _, id := range p.Points {
		corners = append(corners, w.xy[id].At(w.freeZ[id]))
	}
	thickness = pointer(w.roofThickness(e, p).thickness)
	return thickness.number() * math.Hypot(1, plane.Fit(corners).Gradient()), thickness
}

// RoofChange is what other layers do to a roof when one of its sides stays where it is.
type RoofChange struct {
	// Corners are the points of the roof and by how much the height recorded for each has to change, in mm.
	Corners map[string]float64 `json:"corners"`
	Planes  []PlaneChange      `json:"planes"`
}

// PlaneChange are the measures of a plane before and after.
type PlaneChange struct {
	Plane  string        `json:"plane"`
	Before PlaneMeasures `json:"before"`
	After  PlaneMeasures `json:"after"`
}

// PlaneMeasures are the heights of the lowest and highest corner of a plane on both sides. A side that depends on a
// thickness nobody knows is nil.
type PlaneMeasures struct {
	Thickness Quantity    `json:"thickness"`
	Outside   *[2]float64 `json:"outside"`
	Inside    *[2]float64 `json:"inside"`
}

// ChangeRoof compares a roof derived with its old and with its new layers from the same points, and says which heights to
// record so that a side stays: RoofInside when layers are added outside, RoofOutside when they are added inside. Nothing
// has to be recorded when the points lie on the side that stays.
//
// Two planes of different pitch would move a corner that they share by slightly different heights. It then moves by the
// middle, as long as that is within what the height recorded for it is uncertain anyway.
func ChangeRoof(e *building.Element, before, after *Roof, stays string) (*RoofChange, error) {
	if stays != RoofInside && stays != RoofOutside {
		return nil, fault.New(fault.Usage, e.ID, "either the inside or the outside of the roof stays")
	}
	given := RoofOutside
	if e.Corners == RoofInside {
		given = RoofInside
	}
	result := &RoofChange{Corners: map[string]float64{}}
	moves := map[string][2]float64{} // the smallest and the largest that the planes of a corner ask for
	find := func(r *Roof, id string) *RoofPlane {
		if r != nil {
			for i := range r.Planes {
				if r.Planes[i].ID == id {
					return &r.Planes[i]
				}
			}
		}
		return nil
	}
	for _, p := range e.Planes {
		old, now := find(before, p.ID), find(after, p.ID)
		if old == nil || now == nil {
			return nil, fault.New(fault.Geometry, e.ID, "the plane %s has no place yet", p.ID)
		}
		up := 0.0
		if stays != given {
			if !old.Thickness.Determined || !now.Thickness.Determined {
				return nil, fault.New(fault.Geometry, e.ID, "the thickness of the roof is not known before and after, so nobody can say where its other side stays")
			}
			up = plane.R1(now.drop() - old.drop())
			if given == RoofInside {
				up = -up
			}
		}
		for _, id := range p.Points {
			both, seen := moves[id]
			if !seen {
				both = [2]float64{up, up}
			}
			moves[id] = [2]float64{min(both[0], up), max(both[1], up)}
			if both = moves[id]; both[1]-both[0] > max(leastTolerance, 3*before.sigmas[id]) {
				return nil, fault.New(fault.Geometry, e.ID, "the planes that meet at %s would move by different heights; measure its corners again, or keep the other side", id)
			}
			result.Corners[id] = plane.R1((both[0] + both[1]) / 2)
		}
		result.Planes = append(result.Planes, PlaneChange{p.ID, old.measures(given, 0), now.measures(given, up)})
	}
	return result, nil
}

// drop is how far straight down the inside lies below the covering.
func (x *RoofPlane) drop() float64 { return x.Ring[0][2] - x.Underside[0][2] }

func (x *RoofPlane) measures(given string, up float64) PlaneMeasures {
	heights := func(ring []Point3) *[2]float64 {
		low, high := math.Inf(1), math.Inf(-1)
		for _, p := range ring {
			low, high = min(low, p[2]), max(high, p[2])
		}
		return &[2]float64{plane.R1(low + up), plane.R1(high + up)}
	}
	result := PlaneMeasures{Thickness: x.Thickness}
	if x.Thickness.Determined || given == RoofOutside {
		result.Outside = heights(x.Ring)
	}
	if x.Thickness.Determined || given == RoofInside {
		result.Inside = heights(x.Underside)
	}
	return result
}
