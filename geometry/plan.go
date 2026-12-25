package geometry

import (
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/solve"
)

const onLineSigma = 3.0 // a point declared on a side may leave the straight line by about this much

// planProblem translates observations into equations on positions in the plan.
func (m *model) planProblem() (*solve.Problem, []Skipped) {
	datum := m.b.Info.Datum
	problem := &solve.Problem{Origin: datum.Point, XAxis: datum.XAxisTo}
	var skipped []Skipped
	bowed := map[[3]string]bool{}
	for _, o := range m.b.Observations {
		if o.Kind == observation.Offset && len(o.Chord) == 2 {
			bowed[[3]string{o.At, o.Chord[0], o.Chord[1]}], bowed[[3]string{o.At, o.Chord[1], o.Chord[0]}] = true, true
		}
	}
	for _, p := range m.b.Points {
		if p.Placement != nil {
			continue
		}
		problem.Points = append(problem.Points, p.ID)
		if len(p.On) == 2 && !bowed[[3]string{p.ID, p.On[0], p.On[1]}] {
			problem.Equations = append(problem.Equations, solve.Equation{
				ID: onLinePrefix + p.ID, Kind: solve.Offset, Points: []string{p.ID, p.On[0], p.On[1]},
				Sigma: onLineSigma, Source: solve.Straight,
			})
		}
	}
	each(m.b, rooms, func(r *building.Room) {
		problem.Rings = append(problem.Rings, m.corners(r.Boundary))
		for _, side := range m.sides(r) {
			if len(side) > 2 {
				problem.Sides = append(problem.Sides, side)
			}
		}
	})
	doors, placed := m.doors(), m.placedPoints()
	for _, d := range doors {
		problem.Doors = append(problem.Doors, d)
	}
	edges := opposite(located(doors, placed))
	conflicts, beaten := m.thicknessConflicts(), map[string]bool{}
	for _, c := range conflicts {
		for _, id := range c.beaten {
			beaten[id] = true
		}
	}
	for _, o := range m.b.Observations {
		if beaten[o.ID] {
			continue // the thickness was measured
		}
		e, problemFound := m.planEquation(o, edges)
		if problemFound != nil {
			skipped = append(skipped, *problemFound)
		} else if e != nil {
			problem.Equations = append(problem.Equations, *e)
		}
	}
	problem.Equations = append(problem.Equations, m.defaults(problem.Equations, doors, placed, conflicts)...)
	return problem, skipped
}

func (m *model) planEquation(o *observation.Observation, edges map[string][2]string) (*solve.Equation, *Skipped) {
	e := &solve.Equation{ID: o.ID, Sigma: o.Sigma, Value: [2]float64{o.Value.Number()}, Source: solve.Source(o.Provenance())}
	if o.Provenance() == observation.Survey {
		e.Reading, e.Repeated = e.Value[0], m.b.Repeated(o)
	}
	switch o.Kind {
	case observation.Distance:
		e.Kind, e.Points = solve.Distance, []string{o.From, o.To}
		if o.Reference == "structural" {
			inset, ok := m.cornerPlaster(o.From, o.To)
			if !ok {
				return nil, &Skipped{o.ID, "reference_not_convertible", []string{o.From, o.To}}
			}
			e.Value[0], e.Sigma = e.Value[0]-inset.value, math.Hypot(e.Sigma, inset.sigma)
		}
	case observation.Coordinate:
		e.Kind, e.Points, e.Value = solve.Coordinate, []string{o.At}, [2]float64{o.Value[0], o.Value[1]}
	case observation.Thickness:
		return m.thicknessEquation(o, e, edges)
	case observation.Offset:
		e.Kind, e.Points = solve.Offset, append([]string{o.At}, o.Chord...)
	case observation.Angle:
		e.Kind, e.Points = solve.Angle, []string{o.At, o.From, o.To}
	case observation.Note: // measured up to the furniture
		if len(o.Value) != 1 || o.From == "" || o.To == "" {
			return nil, nil
		}
		e.Kind, e.Points = solve.AtLeast, []string{o.From, o.To}
		if e.Sigma == 0 {
			e.Sigma = boundSigma
		}
	case observation.Constraint:
		if len(o.Points) == 0 {
			return nil, nil // about heights or walls
		}
		p := o.Points
		e.Value = [2]float64{}
		count := 0
		switch o.Relation {
		case "perpendicular":
			if count = 3; len(p) == count {
				e.Kind, e.Points, e.Value[0] = solve.Parallel, []string{p[1], p[0], p[1], p[2]}, 90
			}
		case "parallel":
			count, e.Kind, e.Points = 4, solve.Parallel, p
		case "collinear":
			count, e.Kind, e.Points = 3, solve.Offset, p
		case "plumb":
			count, e.Kind, e.Points = 2, solve.Same, p
		case "equal":
			count, e.Kind, e.Points = 4, solve.Equal, p
		}
		if len(p) != count {
			return nil, &Skipped{o.ID, "constraint_malformed", p}
		}
	default:
		return nil, nil
	}
	return e, nil
}

func (m *model) thicknessEquation(
	o *observation.Observation, e *solve.Equation, edges map[string][2]string,
) (*solve.Equation, *Skipped) {
	wall := m.b.Wall(o.Wall)
	value, sigma, ok := m.plastered(wall, o)
	if !ok {
		return nil, &Skipped{o.ID, "reference_not_convertible", []string{wall.ID}}
	}
	e.Value[0], e.Sigma = value, sigma
	points, sign := m.across(wall, o.At, edges)
	if sign == 0 {
		return nil, &Skipped{o.ID, "point_not_on_wall", append([]string{wall.ID}, points...)}
	}
	e.Kind, e.Points, e.Value[0] = solve.Offset, points, sign*e.Value[0]
	return e, nil
}

// cornerPlaster is the plaster on the two walls that end a side measured in the raw structure. Diagonals cannot be
// converted.
func (m *model) cornerPlaster(p, q string) (extra, bool) {
	for _, s := range m.b.Storeys {
		for _, room := range s.Rooms {
			ring := m.corners(room.Boundary)
			i, j := slices.Index(ring, p), slices.Index(ring, q)
			if d := max(i-j, j-i); i < 0 || j < 0 || d != 1 && d != len(ring)-1 {
				continue
			}
			total, found := extra{}, 0
			for _, storey := range m.b.Storeys {
				for _, wall := range storey.Walls {
					for side, face := range wall.Faces {
						if face.Room != room.ID || slices.Contains(face.Edge, p) == slices.Contains(face.Edge, q) {
							continue
						}
						value, ok := m.plaster(wall, side)
						if !ok {
							return extra{}, false
						}
						total = extra{total.value + value.value, math.Hypot(total.sigma, value.sigma)}
						found++
					}
				}
			}
			return total, found == 2
		}
	}
	return extra{}, false
}

// weakest is the provenance of the least certain of several points.
func (w *work) weakest(points ...string) Provenance {
	found := make([]Provenance, len(points))
	for i, p := range points {
		if found[i] = w.pointProvenance[p]; found[i] == "" {
			found[i] = observation.Assumed
		}
	}
	return observation.Weakest(found...)
}

// touched returns the points whose position an observation says something about. Uncertainties in degrees and in mm
// cannot be weighed against each other: angles do not decide where a point came from.
func (m *model) touched(o *observation.Observation) []string {
	switch o.Kind {
	case observation.Distance, observation.Coordinate, observation.Thickness, observation.Offset, observation.Constraint:
	default:
		return nil
	}
	if o.Relation == "perpendicular" || o.Relation == "parallel" {
		return nil
	}
	var result []string
	for _, p := range slices.Concat([]string{o.At, o.From, o.To}, o.Points, o.Chord) {
		if opening := m.b.Opening(p); opening != nil {
			p = opening.Jambs.Inside[0]
		}
		if p != "" && !slices.Contains(result, p) {
			result = append(result, p)
		}
	}
	return result
}

func outward(f building.Face) bool { return f.Outline != "" }
