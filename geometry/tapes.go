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

// ThicknessConflict is a wall whose thickness was measured and which a drawing shows differently at that place.
type ThicknessConflict struct {
	Wall            string
	Observations    []string // all measurements of this thickness
	Measured, Drawn float64  // mm, where they differ most

	usual  float64  // mm, the middle of the measured values
	places []string // where it was measured
	differ []string // the other ends of the first face at which the drawing contradicts as well
	exact  float64  // sigma of the most exact point that was drawn
}

// ThicknessConflicts are the walls with a measured thickness that the drawing contradicts.
func ThicknessConflicts(b *building.Building) []ThicknessConflict {
	return newModel(b).thicknessConflicts()
}

func (m *model) thicknessConflicts() []ThicknessConflict {
	drawn, taped := map[string]*observation.Observation{}, map[string][]*observation.Observation{}
	for _, o := range m.b.Observations {
		switch {
		case o.Kind == observation.Coordinate && o.Provenance() == observation.Plan:
			drawn[o.At] = o
		case o.Kind == observation.Thickness && o.Provenance() == observation.Survey:
			taped[o.Wall] = append(taped[o.Wall], o)
		}
	}
	if len(taped) == 0 || len(drawn) == 0 {
		return nil
	}
	var result []ThicknessConflict
	each(m.b, walls, func(wall *building.Wall) {
		if len(taped[wall.ID]) > 0 && len(wall.Faces) == 2 {
			if c := m.thicknessConflict(wall, taped[wall.ID], drawn); c != nil {
				result = append(result, *c)
			}
		}
	})
	return result
}

func (m *model) thicknessConflict(
	wall *building.Wall, taped []*observation.Observation, drawn map[string]*observation.Observation,
) *ThicknessConflict {
	near, far := m.face(wall.Faces[0]), m.face(wall.Faces[1])
	ends := [2]string{near[0], near[len(near)-1]}
	first, last := drawn[far[0]], drawn[far[len(far)-1]]
	if first == nil || last == nil || drawn[ends[0]] == nil || drawn[ends[1]] == nil {
		return nil
	}
	line := place(last).Sub(place(first))
	length := math.Hypot(line[0], line[1])
	if length < 1 {
		return nil
	}
	across := func(o *observation.Observation) float64 {
		d := place(o).Sub(place(first))
		return math.Abs(line[0]*d[1]-line[1]*d[0]) / length
	}
	along := func(o *observation.Observation) float64 {
		d := place(o).Sub(place(first))
		return (line[0]*d[0] + line[1]*d[1]) / length
	}
	thick := [2]float64{across(drawn[ends[0]]), across(drawn[ends[1]])}
	from, to := along(drawn[ends[0]]), along(drawn[ends[1]])

	c := &ThicknessConflict{Wall: wall.ID, exact: math.Inf(1)}
	rough := 0.0
	for _, o := range []*observation.Observation{first, last, drawn[ends[0]], drawn[ends[1]]} {
		c.exact, rough = min(c.exact, o.Sigma), max(rough, o.Sigma)
	}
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
	limit := 0.0
	for _, o := range taped {
		value, sigma, ok := m.plastered(wall, o)
		if !ok {
			continue
		}
		if p := at(o); !slices.Contains(c.places, p) {
			c.places = append(c.places, p)
		}
		values = append(values, value)
		limit = max(limit, contradict*math.Hypot(sigma, math.Hypot(rough, rough)))
		c.Observations = append(c.Observations, o.ID)
	}
	// at several places the measurements themselves say how the wall runs, whatever a rough drawing shows
	if len(c.places) == 1 {
		limit = min(limit, muchOff)
	}
	worst := 0.0
	for _, o := range taped {
		value, _, ok := m.plastered(wall, o)
		if !ok {
			continue
		}
		shown := nearest(thick, value) // when nobody knows where the place is, only what no end shows is a conflict
		if i := slices.Index(ends[:], at(o)); i >= 0 {
			shown = thick[i]
		} else if p := drawn[at(o)]; p != nil && math.Abs(to-from) > 1 {
			t := min(max((along(p)-from)/(to-from), 0), 1)
			shown = thick[0] + t*(thick[1]-thick[0])
		}
		if off := math.Abs(shown - value); off > limit && off > worst {
			worst, c.Measured, c.Drawn = off, value, shown
		}
	}
	if worst == 0 {
		return nil
	}
	c.usual = middle(values)
	for i, p := range ends {
		if !slices.Contains(c.places, p) && math.Abs(thick[i]-c.usual) > limit {
			c.differ = append(c.differ, p)
		}
	}
	return c
}

func nearest(of [2]float64, value float64) float64 {
	if math.Abs(of[1]-value) < math.Abs(of[0]-value) {
		return of[1]
	}
	return of[0]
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
func (m *model) sameAlong(add func(string, solve.Kind, float64, float64, ...string)) {
	for _, c := range m.thicknessConflicts() {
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
