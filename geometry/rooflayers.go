package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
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
	leastTolerance = 5.0   // mm, between two ways to know the same
	mostTolerance  = 20.0  // mm, by which planes may disagree about a corner, however uncertain its height is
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

// Contradicts says whether the layers cannot add up to the thickness that was recorded for the whole, and what those that
// are known add up to. Within the uncertainty of both, and always within a few millimetres, they agree.
func (x *RoofPlane) Contradicts() (sum float64, contradicts bool) {
	sum, sigma, _, complete := addUp(x.Layers)
	sum = plane.R1(sum)
	if sum == 0 || !x.Total.known() {
		return sum, false
	}
	whole, tolerance := x.Total.number(), max(leastTolerance, 3*math.Hypot(sigma, x.Total.uncertainty()))
	return sum, sum > whole+tolerance || complete && sum < whole-tolerance
}

// Contradicts says whether the layers of a wall cannot add up to its thickness, and what those that are known add up to.
func (w *Wall) Contradicts() (sum float64, contradicts bool) {
	variance := w.Thickness.Sigma * w.Thickness.Sigma
	known, complete := 0, true
	for i := range w.Layers {
		if w.Layers[i].Remainder {
			complete = false
			continue
		}
		known++
		q := w.Layers[i].Thickness
		if q.Value == nil {
			complete = false
		} else {
			sum += *q.Value
		}
		if q.Sigma != nil {
			variance += *q.Sigma * *q.Sigma
		}
	}
	sum = plane.R1(sum)
	tolerance := max(leastTolerance, 3*math.Sqrt(variance))
	return sum, known > 0 && (sum > w.Thickness.Max+tolerance || complete && sum < w.Thickness.Min-tolerance)
}

// afterWork says whether the thickness recorded for the whole is still the one from before the layers were changed. A
// layer that was only not known before changes nothing at the roof.
func (x *RoofPlane) afterWork(old *RoofPlane) bool {
	if !x.Total.known() || !old.Total.known() || x.TotalSource != old.TotalSource || *x.Total.Value != *old.Total.Value || x.Total.uncertainty() != old.Total.uncertainty() {
		return false
	}
	if _, contradicts := x.Contradicts(); contradicts {
		return true
	}
	if len(old.Layers) == 0 {
		return false
	}
	recorded := func(l *WallLayer) bool { return l.Thickness.known() && !l.Remainder }
	matched := 0
	for i := range x.Layers {
		now := &x.Layers[i]
		if !now.Counts() {
			continue
		}
		k := slices.IndexFunc(old.Layers, func(l WallLayer) bool { return l.ID == now.ID })
		if k < 0 {
			return true
		}
		before := &old.Layers[k]
		if before.Counts() {
			matched++
			if recorded(before) && recorded(now) && *before.Thickness.Value != *now.Thickness.Value {
				return true
			}
		}
	}
	for i := range old.Layers {
		if old.Layers[i].Counts() {
			matched--
		}
	}
	return matched != 0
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
	_, _, _, complete := addUp(result.layers)
	if result.thickness = thicknessOf(result.layers, total); total != nil && !complete {
		fillRemainder(result.layers, *total, (*WallLayer).Counts)
	}
	return result
}

// thicknessOf is that of a plane with layers.
func thicknessOf(layers []WallLayer, total *Quantity) Quantity {
	sum, sigma, class, complete := addUp(layers)
	switch added := quantity(sum, sigma, class); {
	case complete && (total == nil || !betterKnown(*total, added)):
		return added
	case total != nil:
		return *total
	}
	return assume(max(usualRoof, sum))
}

// ThicknessWith is how thick a plane with layers would be, had total been recorded for the whole.
func (x *RoofPlane) ThicknessWith(total *Quantity) Quantity {
	layers := slices.Clone(x.Layers)
	for i := range layers {
		if layers[i].Remainder { // what the total of now leaves
			layers[i].Thickness.Value = nil
		}
	}
	return thicknessOf(layers, total)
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

// PlaneMeasures are the heights of the lowest and highest corner of a plane, and of the underside straight below them.
// A side that depends on a thickness nobody knows is nil.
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
// middle, as long as they differ by no more than the height recorded for it is uncertain, and never by more than 20 mm.
// The measures after are those of the roof with the corners at their new heights, so they are what comes out once stored.
//
// A thickness recorded for the whole describes the roof as it was then. When layers change and it does not, the change is
// refused: the old thickness has to be superseded, by a new one or by a note. Both roofs have to come from Derive, since
// geometry.json does not have the points and their uncertainty; a roof read from it is refused.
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
		if len(old.points) == 0 || len(now.points) == 0 {
			return nil, fault.New(fault.Usage, e.ID, "a roof read from geometry.json does not say how sure its corners are; derive it from the building")
		}
		if now.afterWork(old) {
			return nil, fault.New(fault.Geometry, e.ID, "the %s mm recorded for the whole describe the roof before its layers changed; measure it again, or withdraw that value", canon.FormatNumber(*now.Total.Value))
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
			if both = moves[id]; both[1]-both[0] > min(mostTolerance, max(leastTolerance, 3*before.sigmas[id])) {
				return nil, fault.New(fault.Geometry, e.ID, "the planes that meet at %s would move by different heights; measure its corners again, or keep the other side", id)
			}
			result.Corners[id] = plane.R1((both[0] + both[1]) / 2)
		}
	}
	for _, p := range e.Planes {
		old, now := find(before, p.ID), find(after, p.ID)
		result.Planes = append(result.Planes, PlaneChange{p.ID, old.measures(given, nil), now.measures(given, result.Corners)})
	}
	return result, nil
}

// drop is how far straight down the inside lies below the covering.
func (x *RoofPlane) drop() float64 { return x.Ring[0][2] - x.Inside()[0][2] }

// measures are those of the plane after its points have moved. The inside counts straight below the corners of the
// covering, however the eaves are cut: only so the heights before and after belong to the same place.
func (x *RoofPlane) measures(given string, moved map[string]float64) PlaneMeasures {
	corners := make([]Point3, len(x.points))
	for i, p := range x.points {
		corners[i] = p.at
		corners[i][2] += moved[p.id]
	}
	outside, inside, _ := roofSides(corners, given, x.Thickness.number())
	heights := func(ring []Point3) *[2]float64 {
		low, high := math.Inf(1), math.Inf(-1)
		for _, p := range ring {
			low, high = min(low, p[2]), max(high, p[2])
		}
		return &[2]float64{plane.R1(low), plane.R1(high)}
	}
	result := PlaneMeasures{Thickness: x.Thickness}
	if x.Thickness.Determined || given == RoofOutside {
		result.Outside = heights(outside)
	}
	if x.Thickness.Determined || given == RoofInside {
		result.Inside = heights(inside)
	}
	return result
}

// roofPoint is a corner of a plane as it was recorded.
type roofPoint struct {
	id string
	at Point3
}

// roofSides are both sides of a plane whose corners were given on one of them, and its slope.
func roofSides(corners []Point3, given string, thickness float64) (outside, inside []Point3, fit plane.Plane) {
	fit = plane.Fit(corners)
	drop := thickness * math.Hypot(1, fit.Gradient())
	up := 0.0
	if given == RoofInside {
		up = drop
	}
	for _, q := range corners {
		top := q[2] + up
		outside = append(outside, Point3{q[0], q[1], top}.Round())
		inside = append(inside, Point3{q[0], q[1], top - drop}.Round())
	}
	return outside, inside, fit
}
