package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

const (
	alongSigma = 5.0  // mm; a wall measured at one place is about as thick at its other end
	contradict = 2.5  // sigma; a drawing further off than this contradicts the measurement
	muchOff    = 30.0 // mm; a rough drawing contradicts from here on
	strays     = 10.0 // mm; a thickness further from all that was measured is not a measured one
)

// ThicknessConflict is a wall whose thickness was measured, and which a drawing shows differently at that place or for
// which somebody has stated another one.
type ThicknessConflict struct {
	Wall            string
	Observations    []string // all measurements of this thickness
	Measured, Other float64  // mm, where they differ most
	Told            bool     // the other value was stated by somebody, not drawn

	usual  float64  // mm, the middle of the measured values
	places []string // where it was measured
	differ []string // the other ends of the first face at which the drawing contradicts as well
	exact  float64  // sigma of the most exact point that was drawn
	beaten []string // other rows about this thickness that the measurement contradicts
}

// ThicknessConflicts are the walls with a measured thickness that a drawing or a statement contradicts.
func ThicknessConflicts(b *building.Building) []ThicknessConflict {
	return newModel(b).thicknessConflicts()
}

func (m *model) thicknessConflicts() []ThicknessConflict {
	drawn, taped, others := map[string]*observation.Observation{}, map[string][]*observation.Observation{}, map[string][]*observation.Observation{}
	for _, o := range m.b.Observations {
		switch {
		case o.Kind == observation.Coordinate && o.Provenance() != observation.Survey:
			drawn[o.At] = o
		case o.Kind == observation.Thickness && o.Provenance() == observation.Survey:
			taped[o.Wall] = append(taped[o.Wall], o)
		case o.Kind == observation.Thickness:
			others[o.Wall] = append(others[o.Wall], o)
		}
	}
	if len(taped) == 0 {
		return nil
	}
	var result []ThicknessConflict
	each(m.b, walls, func(wall *building.Wall) {
		if len(taped[wall.ID]) > 0 && len(wall.Faces) == 2 {
			if c := m.thicknessConflict(wall, taped[wall.ID], others[wall.ID], drawn); c != nil {
				result = append(result, *c)
			}
		}
	})
	return result
}

func (m *model) thicknessConflict(
	wall *building.Wall, taped, others []*observation.Observation, drawn map[string]*observation.Observation,
) *ThicknessConflict {
	near, far := m.face(wall.Faces[0]), m.face(wall.Faces[1])
	ends := [2]string{near[0], near[len(near)-1]}
	c := &ThicknessConflict{Wall: wall.ID}
	shown := drawnWall(near, far, drawn)
	at := func(o *observation.Observation) string {
		p := o.At
		if opening := m.b.Opening(p); opening != nil {
			p = opening.Jambs.Inside[0]
		}
		// the faces run in opposite directions, so the end of one lies across the start of the other
		switch p {
		case far[0]:
			return ends[1]
		case far[len(far)-1]:
			return ends[0]
		}
		return p
	}
	var values []float64
	exact := 0.0 // the least exact of the measurements
	for _, o := range taped {
		value, sigma, ok := m.plastered(wall, o)
		if !ok {
			continue
		}
		if p := at(o); !slices.Contains(c.places, p) {
			c.places = append(c.places, p)
		}
		values = append(values, value)
		exact = max(exact, sigma)
		c.Observations = append(c.Observations, o.ID)
	}
	if len(values) == 0 {
		return nil
	}
	// at several places the measurements themselves say how the wall runs, whatever a rough drawing shows
	limit := func(sigma float64) float64 {
		result := contradict * math.Hypot(exact, sigma)
		if len(c.places) == 1 {
			result = min(result, muchOff)
		}
		return result
	}
	worst := 0.0
	differs := func(measured, other, sigma float64, told bool) bool {
		off := math.Abs(other - measured)
		if off <= limit(sigma) {
			return false
		}
		if off > worst {
			worst, c.Measured, c.Other, c.Told = off, measured, other, told
		}
		return true
	}
	c.usual = middle(values)
	for _, o := range others {
		value, sigma, ok := m.plastered(wall, o)
		if !ok {
			continue
		}
		// what was measured at the same place, else the measured value that fits best
		here := slices.DeleteFunc(slices.Clone(taped), func(x *observation.Observation) bool { return at(x) != at(o) })
		if len(here) == 0 {
			here = taped
		}
		measured, off := 0.0, math.Inf(1)
		for _, x := range here {
			if v, _, ok := m.plastered(wall, x); ok && math.Abs(v-value) < off {
				measured, off = v, math.Abs(v-value)
			}
		}
		if !math.IsInf(off, 1) && differs(measured, value, sigma, o.Provenance() == observation.Assumed) {
			c.beaten = append(c.beaten, o.ID)
		}
	}
	if shown != nil {
		contradicted := false
		for _, o := range taped {
			if value, _, ok := m.plastered(wall, o); ok && differs(value, shown.at(at(o), value), shown.sigma, false) {
				contradicted = true
			}
		}
		for i, p := range ends {
			if contradicted && !slices.Contains(c.places, p) && math.Abs(shown.thick[i]-c.usual) > limit(shown.sigma) {
				c.differ = append(c.differ, p)
			}
		}
		c.exact = shown.exact
	}
	if worst == 0 {
		return nil
	}
	return c
}

// wallAsDrawn is what the corners of a wall say about its thickness, before anything is adjusted.
type wallAsDrawn struct {
	ends         [2]string  // of the first face
	thick        [2]float64 // there
	along        [2]float64 // where the ends lie along the second face
	sigma, exact float64    // of a thickness; of the most exact corner
	where        func(point string) (along float64, known bool)
}

// drawnWall is nil when a corner has no place of its own.
func drawnWall(near, far []string, drawn map[string]*observation.Observation) *wallAsDrawn {
	w := &wallAsDrawn{ends: [2]string{near[0], near[len(near)-1]}, exact: math.Inf(1)}
	rough := 0.0
	for _, p := range []string{far[0], far[len(far)-1], w.ends[0], w.ends[1]} {
		if drawn[p] == nil {
			return nil
		}
		w.exact, rough = min(w.exact, drawn[p].Sigma), max(rough, drawn[p].Sigma)
	}
	w.sigma = rough * math.Sqrt2
	start := place(drawn[far[0]])
	line := place(drawn[far[len(far)-1]]).Sub(start)
	length := math.Hypot(line[0], line[1])
	if length < 1 {
		return nil
	}
	w.where = func(p string) (float64, bool) {
		if drawn[p] == nil {
			return 0, false
		}
		d := place(drawn[p]).Sub(start)
		return (line[0]*d[0] + line[1]*d[1]) / length, true
	}
	for i, p := range w.ends {
		d := place(drawn[p]).Sub(start)
		w.thick[i] = math.Abs(line[0]*d[1]-line[1]*d[0]) / length
		w.along[i], _ = w.where(p)
	}
	return w
}

// at is the drawn thickness at a point of the wall. When nobody knows where that is, it is that of the end which fits a
// measured value better.
func (w *wallAsDrawn) at(point string, measured float64) float64 {
	if i := slices.Index(w.ends[:], point); i >= 0 {
		return w.thick[i]
	}
	from, to := w.along[0], w.along[1]
	if along, ok := w.where(point); ok && math.Abs(to-from) > 1 {
		t := min(max((along-from)/(to-from), 0), 1)
		return w.thick[0] + t*(w.thick[1]-w.thick[0])
	}
	if math.Abs(w.thick[1]-measured) < math.Abs(w.thick[0]-measured) {
		return w.thick[1]
	}
	return w.thick[0]
}

func place(o *observation.Observation) Point2 { return Point2{o.Value[0], o.Value[1]} }

// plastered is a measured thickness with the plaster on both sides.
func (m *model) plastered(wall *building.Wall, o *observation.Observation) (value, sigma float64, ok bool) {
	value, sigma = o.Value.Number(), o.Sigma
	if o.Reference == "structural" {
		plaster, ok := m.plaster(wall, bothSides)
		return value + plaster.value, math.Hypot(sigma, plaster.sigma), ok
	}
	return value, sigma, true
}

// sameAlong lets a wall that was measured at one place keep that thickness where only a drawing contradicts it. It is
// weaker than any measurement and stronger than the drawing. A wall measured at several places runs on as these say.
func (m *model) sameAlong(conflicts []ThicknessConflict, add func(string, solve.Kind, float64, float64, ...string)) {
	for _, c := range conflicts {
		if len(c.places) != 1 {
			continue
		}
		for _, p := range c.differ {
			points, sign := m.across(m.b.Wall(c.Wall), p, nil)
			add("same:"+c.Wall+":"+p, solve.Offset, sign*c.usual, min(alongSigma, c.exact/2), points...)
		}
	}
}

// offMeasured is how far a thickness lies outside the range of the measured ones.
func (m *model) offMeasured(wall *building.Wall, value float64) float64 {
	low, high := math.Inf(1), math.Inf(-1)
	for _, o := range m.b.WallObservations(wall.ID) {
		if o.Kind != observation.Thickness || o.Provenance() != observation.Survey {
			continue
		}
		if v, _, ok := m.plastered(wall, o); ok {
			low, high = min(low, v), max(high, v)
		}
	}
	if low > high {
		return 0
	}
	return max(low-value, value-high, 0)
}
