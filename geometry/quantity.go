package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

func pointer[T any](value T) *T { return &value }

func r1(value float64) float64 { return plane.R1(value) }

// quantity rounds a determined value and its uncertainty to 0.1.
func quantity(value, sigma float64, provenance Provenance) Quantity {
	return rounded(value, sigma, provenance, true, 1)
}

func rounded(value, sigma float64, provenance Provenance, determined bool, digits int) Quantity {
	return Quantity{
		pointer(plane.Round(value, digits)), pointer(plane.Round(sigma, digits)), provenance, determined,
	}
}

// unknown is a quantity that nobody has measured.
func unknown() Quantity { return Quantity{Provenance: observation.Assumed} }

// assume is a default: a value without uncertainty that does not count as determined.
func assume(value float64) Quantity {
	return Quantity{Value: pointer(r1(value)), Provenance: observation.Assumed}
}

func (q *Quantity) known() bool { return q != nil && q.Value != nil }

// number returns the value, or 0 when there is none.
func (q *Quantity) number() float64 {
	if !q.known() {
		return 0
	}
	return *q.Value
}

func (q *Quantity) uncertainty() float64 {
	if q == nil || q.Sigma == nil {
		return 0
	}
	return *q.Sigma
}

func orUnknown(q *Quantity) Quantity {
	if q == nil {
		return unknown()
	}
	return *q
}

// revalued is a copy of an observation after a conversion.
func revalued(o *observation.Observation, value, sigma float64) *observation.Observation {
	changed := *o
	changed.Value, changed.Sigma = observation.Value{value}, sigma
	return &changed
}

// combine is the mean of several observations of the same thing, weighted by 1/sigma².
func combine(rows []*observation.Observation) Quantity {
	total, sum := 0.0, 0.0
	for _, o := range rows {
		w := 1 / (o.Sigma * o.Sigma)
		total += w
		sum += w * o.Value.Number()
	}
	return quantity(sum/total, 1/math.Sqrt(total), observation.Dominant(rows))
}

// dimensions are the `dimension` observations by target and parameter.
type dimensions map[[2]string][]*observation.Observation

// Sources tells where measures of an element come from: the weakest source of those named, as SizeProvenance counts it.
// One without a dimension is assumed. The underside of a beam is a measure like any other.
func Sources(b *building.Building) func(id string, params ...string) Provenance {
	d := newDimensions(b.Rows())
	return func(id string, params ...string) Provenance {
		found := make([]Provenance, len(params))
		for i, param := range params {
			_, found[i] = d.value(id, param, 0)
		}
		return observation.Weakest(found...)
	}
}

// Taken is what the model takes for a dimension of which there are one or more values. Nil: it is not the same everywhere,
// because some count from the raw floor or from ground that was changed since.
func Taken(b *building.Building, target, param string) *Quantity {
	rows := newDimensions(b.Rows())[[2]string{target, param}]
	if len(rows) == 0 || slices.ContainsFunc(rows, func(o *observation.Observation) bool { return o.Datum != "" && o.Datum != "finished" }) ||
		param == "depth" || param == "height_above_ground" || param == "ground" {
		return nil
	}
	if slices.Contains(ShutterMeasures, param) { // never a mean, see shutter
		o := observation.Counts(rows)
		return pointer(quantity(o.Value.Number(), o.Sigma, o.Provenance()))
	}
	return pointer(combine(rows))
}

func newDimensions(rows []*observation.Observation) dimensions {
	d := dimensions{}
	for _, o := range rows {
		if o.Kind == observation.Dimension {
			key := [2]string{o.Target.ID, o.Param}
			d[key] = append(d[key], o)
		}
	}
	return d
}

func (d dimensions) get(target, param string) *Quantity {
	if rows := d[[2]string{target, param}]; len(rows) > 0 {
		return pointer(combine(rows))
	}
	return nil
}

// sources from strong to weak; provenance puts them into three classes.
var sources = []string{"survey", "lidar", "photo", "plan", "statement", "assumption"}

// source is where a dimension comes from; empty without one. Of several observations it is the one with the most weight
// in the class that provenance names, so both always say the same.
func (d dimensions) source(target, param string) string {
	rows := d[[2]string{target, param}]
	class, weight := observation.Dominant(rows), map[string]float64{}
	for _, o := range rows {
		if o.Provenance() == class {
			weight[o.Source] += 1 / (o.Sigma * o.Sigma)
		}
	}
	best := ""
	for _, s := range sources {
		if weight[s] > weight[best] {
			best = s
		}
	}
	return best
}

func (d dimensions) value(target, param string, standard float64) (float64, Provenance) {
	if q := d.get(target, param); q != nil {
		return q.number(), q.Provenance
	}
	return standard, observation.Assumed
}

func (d dimensions) number(target, param string, standard float64) float64 {
	value, _ := d.value(target, param, standard)
	return value
}

// model joins the building and its dimensions: everything that needs no coordinates.
type model struct {
	b      *building.Building
	dims   dimensions
	roomOf map[string]string // boundary point -> room
}

func newModel(b *building.Building) *model {
	m := &model{b, newDimensions(b.Observations), map[string]string{}}
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			for _, p := range r.Boundary {
				m.roomOf[p] = r.ID
			}
		}
	}
	return m
}

// facePoints lists the points of a face in ring direction: the room, or for the outside ring the building, is on
// the left.
func (m *model) facePoints(room, outline string, edge []string) []string {
	ring := m.b.FaceRing(building.Face{Room: room, Outline: outline, Edge: edge})
	i, j := slices.Index(ring, edge[0]), slices.Index(ring, edge[1])
	way := func(from, to int) []string {
		var points []string
		for k := range (to-from+len(ring))%len(ring) + 1 {
			points = append(points, ring[(from+k)%len(ring)])
		}
		return points
	}
	// the shorter way round: fewest real corners between the ends, however many jambs lie on the side
	forward, backward := way(i, j), way(j, i)
	a, b := len(m.straight(forward)), len(m.straight(backward))
	if b < a || a == b && len(backward) < len(forward) {
		return backward
	}
	return forward
}

func (m *model) face(f building.Face) []string { return m.facePoints(f.Room, f.Outline, f.Edge) }

// onLine reports whether a point is declared to lie on the line between two others.
func (m *model) onLine(point string) bool { return len(m.b.Point(point).On) == 2 }

// straight leaves out the points that lie on the line between others: only real bends remain.
func (m *model) straight(points []string) []string {
	var result []string
	for i, p := range points {
		if i == 0 || i == len(points)-1 || !m.onLine(p) {
			result = append(result, p)
		}
	}
	return result
}

// corners are the points of a ring without those that lie on its sides.
func (m *model) corners(ring []string) []string {
	return slices.DeleteFunc(slices.Clone(ring), m.onLine)
}

// bends are the points of a ring that give it its shape: all but those that lie on a side, between the two points whose
// line they are on. A point that is on the line of others elsewhere can be a bend.
func (m *model) bends(ring []string) []string {
	var result []string
	for i, p := range ring {
		on := m.b.Point(p).On
		end := func(step int) string {
			for k := 1; k < len(ring); k++ {
				q := ring[((i+step*k)%len(ring)+len(ring))%len(ring)]
				if other := m.b.Point(q).On; slices.Contains(on, q) || len(other) != 2 || !slices.Contains(on, other[0]) || !slices.Contains(on, other[1]) {
					return q
				}
			}
			return p
		}
		if len(on) == 2 {
			if a, b := end(-1), end(1); a != b && slices.Contains(on, a) && slices.Contains(on, b) {
				continue
			}
		}
		result = append(result, p)
	}
	return result
}

// extra is a thickness that a raw dimension has to be converted by.
type extra struct{ value, sigma float64 }

const bothSides = -1

// plaster is the known thickness of the plaster on one side of a wall or on both; false when a layer is unknown.
func (m *model) plaster(w *building.Wall, side int) (extra, bool) {
	buildUp := m.b.BuildUp(w)
	if buildUp == nil {
		return extra{}, false
	}
	total := extra{}
	add := func(layer building.Layer) bool {
		if layer.Function != "plaster" {
			return true
		}
		q := m.layer(w.ID, buildUp.ID, layer.ID)
		if q == nil {
			return false
		}
		total = extra{total.value + q.number(), math.Hypot(total.sigma, q.uncertainty())}
		return true
	}
	layers := buildUp.Layers
	if len(layers) == 0 {
		return extra{}, true
	}
	if side != 1 && !add(layers[0]) {
		return extra{}, false
	}
	if side != 0 && len(layers) > 1 && !add(layers[len(layers)-1]) {
		return extra{}, false
	}
	return total, true
}

// layers are those of a build-up with their thickness in this wall or roof.
func (m *model) layers(owner string, b *building.BuildUp) []WallLayer {
	var result []WallLayer
	for _, l := range b.Layers {
		result = append(result, WallLayer{ID: l.ID, Function: l.Function, Material: l.Material, Thickness: orUnknown(m.layer(owner, b.ID, l.ID))})
	}
	return result
}

// fillRemainder gives the only layer without a thickness what the others leave of the whole.
func fillRemainder(layers []WallLayer, whole Quantity, counts func(*WallLayer) bool) {
	missing, count := 0, 0
	rest, sigma := whole.number(), whole.uncertainty()
	for i := range layers {
		if l := &layers[i]; !l.Thickness.known() && counts(l) {
			missing, count = i, count+1
		} else {
			rest, sigma = rest-l.Thickness.number(), math.Hypot(sigma, l.Thickness.uncertainty())
		}
	}
	if count == 1 && rest > 0 {
		layers[missing].Thickness, layers[missing].Remainder = quantity(rest, sigma, whole.Provenance), true
	}
}

// layer is the thickness of a layer in this wall or roof or, without one, in its build-up.
func (m *model) layer(owner, buildUp, layer string) *Quantity {
	if q := m.dims.get(owner+"/"+layer, "thickness"); q != nil {
		return q
	}
	return m.dims.get(buildUp+"/"+layer, "thickness")
}

func surfaceOf(r *building.Room, part string) *building.Surface {
	if part == "floor" {
		return &r.Floor
	}
	return &r.Ceiling
}

// buildUp is the distance from the finished surface to the raw structure: the existing layers, else the value of
// the storey.
func (m *model) buildUp(room, part string) *Quantity {
	var found []*Quantity
	layered := false
	for _, layer := range surfaceOf(m.b.Room(room), part).Layers {
		if layer.State.Or() != building.Existing {
			continue
		}
		layered = true
		if layer.Function != "structure" && layer.Function != "joists" {
			found = append(found, m.dims.get(room+"/"+part+"/"+layer.ID, "thickness"))
		}
	}
	if !layered {
		return m.dims.get(m.b.Owner(room), part+"_build_up")
	}
	total, sigma, provenance := 0.0, 0.0, []Provenance{observation.Plan}
	for i, q := range found {
		if q == nil {
			return nil
		}
		if i == 0 {
			provenance = nil
		}
		total, sigma, provenance = total+q.number(), math.Hypot(sigma, q.uncertainty()), append(provenance, q.Provenance)
	}
	return pointer(quantity(total, sigma, observation.Weakest(provenance...)))
}

// storeyBuildUp is the floor build-up of a storey: its own value, or what all rooms have in common.
func (m *model) storeyBuildUp(storey string) *Quantity {
	if own := m.dims.get(storey, "floor_build_up"); own != nil {
		return own
	}
	var common *Quantity
	for _, r := range m.b.Storey(storey).Rooms {
		if r.Floor.Surface == "none" || m.b.Registry.Outdoor(r.Type) {
			continue
		}
		q := m.buildUp(r.ID, "floor")
		if q == nil || common != nil && q.number() != common.number() {
			return nil
		}
		if common == nil {
			common = q
		}
	}
	return common
}
