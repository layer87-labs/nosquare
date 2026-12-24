package building

import (
	"slices"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/observation"
)

// Plot is what lies around the house. Its points and elements are kept apart from those of the building: the house is
// the same with and without them.
type Plot struct {
	ID string `json:"id"`
	Named
	Boundary []string   `json:"boundary"`
	Hints    *Hints     `json:"hints"`
	Points   []*Point   `json:"-"`
	Elements []*Element `json:"-"` // later ones lie on top of earlier ones
	// Observations say where the points are and how high the terrain is there.
	Observations []*observation.Observation `json:"-"`
}

// Hints are the limits for hints about lines in the ground, chosen by the people of this plot. There are no built-in ones.
type Hints struct {
	// Depth in mm below which a line is called shallow, by type of line, type of system or its first part (elec).
	Depth map[string]float64 `json:"depth"`
	// FromTree is the distance in mm below which a line is called close to a tree.
	FromTree float64 `json:"from_tree"`
}

// takeOutside moves the observations about places on the plot away from those of the house, which they do not change.
func (b *Building) takeOutside() {
	if b.Plot == nil {
		return
	}
	var house []*observation.Observation
	corner := b.groundCorners()
	beside := func(a, c string) bool { return corner[a] && (corner[c] || b.Storey(c) != nil) }
	for _, o := range b.Observations {
		places := slices.Concat([]string{o.At, o.From, o.To}, o.Points, o.Chord)
		switch o.Kind {
		case observation.Distance, observation.Offset, observation.Coordinate, observation.Angle, observation.Constraint,
			observation.LevelTransfer, observation.Note:
			if slices.ContainsFunc(places, b.Outside) || o.Kind == observation.LevelTransfer && (beside(o.From, o.To) || beside(o.To, o.From)) {
				b.Plot.Observations = append(b.Plot.Observations, o)
				continue
			}
		}
		house = append(house, o)
	}
	b.Observations = house
}

// groundCorners are the corners of the house on the outside only: a height measured there is that of the ground.
func (b *Building) groundCorners() map[string]bool {
	corner := map[string]bool{}
	for _, s := range b.Storeys {
		for _, ring := range s.Rings() {
			for _, id := range ring {
				corner[id] = true
			}
		}
	}
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			for _, id := range r.Boundary {
				delete(corner, id)
			}
		}
	}
	return corner
}

// GroundCorner reports whether the height of the ground can be measured at a corner of the house.
func (b *Building) GroundCorner(id string) bool { return b.groundCorners()[id] }

// Rows are all active observations, those of the house and those of the plot.
func (b *Building) Rows() []*observation.Observation {
	if b.Plot == nil {
		return b.Observations
	}
	return slices.Concat(b.Observations, b.Plot.Observations)
}

// Outside reports whether a point or element belongs to the plot.
func (b *Building) Outside(id string) bool {
	return b.Plot != nil && id != "" && b.index[id].owner == b.Plot.ID
}

func (l *loader) plot(f File) error {
	var content struct {
		Plot     *Plot      `json:"plot"`
		Points   []*Point   `json:"points"`
		Elements []*Element `json:"elements"`
	}
	if err := l.decode(f, &content); err != nil {
		return err
	}
	p := content.Plot
	p.Points, p.Elements = content.Points, content.Elements
	l.add(categoryPlot, p.ID, p, f.Path, "")
	for _, x := range p.Points {
		l.add(categoryPoint, x.ID, x, f.Path, p.ID)
	}
	for _, e := range p.Elements {
		l.add(categoryElement, e.ID, e, f.Path, p.ID)
	}
	l.b.Plot = p
	return nil
}

// stepped are the types that can have ground at two heights beside them.
var stepped = []string{"site:garden_wall", "site:bank"}

// paved are the types that can have a wanted fall.
var paved = []string{"site:driveway", "site:path", "site:terrace", "site:parking"}

func (r *references) plot() {
	p := r.b.Plot
	if p == nil {
		return
	}
	r.points(p.Boundary, r.place(p.ID)+" boundary")
	for _, x := range p.Points {
		if r.points(x.On, r.place(x.ID)); x.Placement != nil {
			r.fail(r.place(x.ID), "a point of the plot is measured, it has no placement")
		}
	}
	for _, e := range p.Elements {
		place := r.place(e.ID)
		r.points(slices.Concat(e.Outline, e.Line), place)
		r.need(e.At, place, categoryPoint)
		if r.points(e.Foot, place+" foot"); len(e.Foot) > 0 && (len(e.Line) < 2 || len(e.Foot) < 2 || e.Closed || !slices.Contains(stepped, e.Type)) {
			r.fail(place, "only a garden wall or a bank has a foot: an open line of two points or more beside its line")
		}
		shapes := 0
		for _, has := range []bool{len(e.Outline) > 0, len(e.Line) > 0, e.At != ""} {
			if has {
				shapes++
			}
		}
		if shapes != 1 {
			r.problems = append(r.problems, fault.New(fault.Ref, place, "an element of the plot has either an outline, a line or one point"))
		}
		if e.Placement != nil {
			r.fail(place, "an element of the plot stands on points, it has no placement")
		}
		if g := e.Grade; g != nil {
			r.need(g.From, place+" grade from", categoryPoint)
			r.need(g.To, place+" grade to", categoryPoint)
			if len(e.Outline) == 0 || !slices.Contains(paved, e.Type) || g.From == g.To {
				r.fail(place, "only a driveway, path, terrace or parking space has a wanted fall, from one point to another")
			}
		}
		r.need(e.Towards, place, categoryPoint)
		if e.Towards != "" && e.Towards == e.At {
			r.fail(place, "the front of an object looks to another point than the one it stands on")
		}
		if r.template(e, place); e.Object != "" && e.At == "" {
			r.fail(place, "an object of the plot stands on one point")
		}
	}
}
