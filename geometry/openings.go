package geometry

import (
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const usualHead = 2010.0 // height of doors and passages without a measurement

// opening describes an opening and what it cuts out of its wall. Both inner jambs have a place.
func (w *work) opening(s *building.Storey, shape *wallShape, o *building.Opening) (*Opening, hole) {
	pair := o.Jambs.Inside
	inside := [2]Point2{w.xy[pair[0]], w.xy[pair[1]]}
	outside := [2]Point2{shape.at(1, shape.along(inside[0])), shape.at(1, shape.along(inside[1]))}
	if len(o.Jambs.Outside) == 2 && w.known(o.Jambs.Outside...) {
		outside = [2]Point2{w.xy[o.Jambs.Outside[0]], w.xy[o.Jambs.Outside[1]]}
	}
	result := &Opening{
		ID: o.ID, Named: o.Named, Type: o.Type, Storey: s.ID, Wall: shape.wall.ID, Reference: o.Reference,
		ClearWidth: w.dims.get(o.ID, "clear_width"), ClearHeight: w.dims.get(o.ID, "clear_height"),
		Sashes: o.Sashes, Props: o.Props, State: o.State.Or(), Provenance: w.weakest(pair...),
	}
	reference := referenceRoom(shape.wall)
	for i, f := range shape.wall.Faces {
		if f.Room != "" {
			result.Rooms[i] = pointer(f.Room)
		}
	}
	base := w.elevation(s.ID)
	if reference != "" {
		base = w.floorZ(reference, plane.Mid(inside[0], inside[1]))
	}
	if sill := w.sill(o, reference); sill != nil {
		result.SillHeight = *sill
	} else {
		result.SillHeight = Quantity{pointer(0.0), pointer(0.0), observation.Assumed, !strings.Contains(o.Type, "sill")}
	}
	bottom := base + result.SillHeight.number()

	standard := usualHead
	if o.Type == "core:window" {
		standard = 1300
	}
	var head [2]float64
	var measured *Quantity
	for i, param := range []string{"height_left", "height_right"} {
		q := w.dims.get(o.ID, param)
		if q == nil {
			q = w.dims.get(o.ID, "height")
		}
		if q == nil {
			head[i] = -1
			continue
		}
		head[i] = q.number()
		if measured == nil {
			measured = q
		}
	}
	for i, h := range head {
		if h < 0 {
			if head[i] = standard; measured != nil {
				head[i] = measured.number()
			}
		}
	}
	result.Height = assume(standard)
	if measured != nil {
		result.Height = *measured
		result.Height.Value = pointer(r1((head[0] + head[1]) / 2))
	}
	result.Determined = measured != nil && w.determined(pair...)
	if len(o.Jambs.Outside) == 2 && result.Determined && !w.inPlan(pair...) {
		result.Determined = w.together(slices.Concat(pair, o.Jambs.Outside)...)
	}

	u := plane.Unit(inside[1], inside[0])
	sigma := w.plan.Propagate(pair, [][2]float64{u, {-u[0], -u[1]}})
	result.Width = quantity(plane.Dist(inside[0], inside[1]), sigma, result.Provenance)
	result.QuadInside, result.QuadOutside = w.quad(o, inside, bottom, head), w.quad(o, outside, bottom, head)

	if result.Shutter = w.shutter(o.ID, o.Props, o.State.Or()); result.Shutter != nil {
		result.Shutter.hang(w, result)
	}
	if !w.addition(DetailMissing, o.ID, func() { result.Glass = w.doorGlass(o, result) }) {
		result.Glass = nil
	}

	if o.Hinge != "" {
		i := slices.Index(pair, o.Hinge)
		if i < 0 {
			i = slices.Index(o.Jambs.Outside, o.Hinge)
		}
		result.Hinge = &i
	}
	if o.Swing != "" {
		i := 1
		if o.Swing == shape.wall.Faces[0].Room {
			i = 0
		}
		result.Swing = &i
	}
	if above := slices.DeleteFunc(slices.Clone(o.Continues), func(wall string) bool { return !w.reaches(s.ID, wall) }); len(above) > 0 {
		result.Walls, result.Storeys = []string{shape.wall.ID}, []string{s.ID}
		for _, wall := range above {
			result.Walls, result.Storeys = append(result.Walls, wall), append(result.Storeys, w.b.Owner(wall))
		}
	}
	// measured along the wall of the opening, also when the hole goes on through the wall above
	from, to := shape.along(inside[0]), shape.along(inside[1])
	return result, hole{
		opening: o.ID, jambs: inside, low: constant(bottom),
		high: func(p Point2) float64 {
			k := min(max((shape.along(p)-from)/(to-from), 0), 1)
			return bottom + head[0] + k*(head[1]-head[0])
		},
	}
}

// reaches reports whether an opening of a storey can be cut into a wall above: only when it is known how high both lie.
func (w *work) reaches(storey, wall string) bool {
	upper := w.b.Owner(wall)
	return upper == storey || w.levelKnown(storey) && w.levelKnown(upper)
}

func (w *work) quad(o *building.Opening, line [2]Point2, bottom float64, head [2]float64) [4]Point3 {
	low, high := line, line
	u, length := plane.Unit(line[0], line[1]), plane.Dist(line[0], line[1])
	for param, edge := range map[string]*[2]Point2{"width_bottom": &low, "width_top": &high} {
		if width := w.dims.get(o.ID, param); width != nil {
			e := (width.number() - length) / 2
			edge[0], edge[1] = edge[0].Add(-e, u), edge[1].Add(e, u)
		}
	}
	return [4]Point3{
		low[0].At(bottom).Round(), low[1].At(bottom).Round(),
		high[1].At(bottom + head[1]).Round(), high[0].At(bottom + head[0]).Round(),
	}
}

// sill is the height above the finished floor; values from the raw floor are converted.
func (w *work) sill(o *building.Opening, room string) *Quantity {
	return w.aboveFloor(o.ID, "sill_height", room)
}

// aboveFloor is a height above the finished floor of a room; values from the raw floor are converted.
func (w *work) aboveFloor(id, param, room string) *Quantity {
	var rows []*observation.Observation
	for _, r := range w.dims[[2]string{id, param}] {
		if converted := w.finished(r, room); converted != nil {
			rows = append(rows, converted)
		} else {
			w.skip(r.ID, "raw_height_not_convertible", id)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return pointer(combine(rows))
}

// finished converts a height above the raw floor of a room; nil when the build-up of the floor is not known.
func (m *model) finished(o *observation.Observation, room string) *observation.Observation {
	if o.Datum != "raw" {
		return o
	}
	if room == "" {
		return nil
	}
	layers := m.buildUp(room, floor)
	if layers == nil {
		return nil
	}
	return revalued(o, o.Value.Number()-layers.number(), math.Hypot(o.Sigma, layers.uncertainty()))
}

// referenceRoom is the room whose floor the heights of a wall and its openings count from.
func referenceRoom(wall *building.Wall) string {
	for _, f := range wall.Faces {
		if f.Room != "" {
			return f.Room
		}
	}
	return ""
}

// FinishedHeights returns a function that gives the value of a height above the finished floor, whether it was read
// from the finished or from the raw floor. It is false when the build-up of the floor is not known.
func FinishedHeights(b *building.Building) func(*observation.Observation) (float64, bool) {
	m := newModel(b)
	return func(o *observation.Observation) (float64, bool) {
		wall := b.Wall(o.Target.ID)
		if opening := b.Opening(o.Target.ID); opening != nil {
			wall = b.Wall(opening.Host)
		}
		room := ""
		if wall != nil {
			room = referenceRoom(wall)
		}
		if o = m.finished(o, room); o == nil {
			return 0, false
		}
		return o.Value.Number(), true
	}
}
