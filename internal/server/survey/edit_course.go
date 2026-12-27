package survey

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/survey"
)

// Course is a planned driveway or path as people think of it. Lengths are texts as people give them: 4000, 400cm, 4m.
type Course struct {
	Type   string      `json:"type,omitempty" jsonschema:"driveway (default), path or terrace"`
	Along  []CourseWay `json:"along" jsonschema:"the middle line, place by place from where it starts to where it ends, e.g. from the road to the garage"`
	Width  string      `json:"width,omitempty" jsonschema:"where a place has none of its own, e.g. 4m"`
	Radius string      `json:"radius,omitempty" jsonschema:"of the middle line in every bend, e.g. 7m; the inner edge has half the width less. Without it, or with 0, the edges have a corner there"`
	Fall   *float64    `json:"fall_percent,omitempty" jsonschema:"from the first place straight to the last one, negative when the surface rises that way. For another direction set grade of the element afterwards"`
	Height *float64    `json:"height_mm,omitempty" jsonschema:"of the new surface at the first place, above the finished floor of the ground storey, so mostly negative; needs fall_percent"`
}

// CourseWay is one place of the middle line.
type CourseWay struct {
	At      string     `json:"at,omitempty" jsonschema:"a point of the plot or a corner of the house, by name or id, or a place as x,y in mm, e.g. 7200,-7000"`
	Between *[2]string `json:"between,omitempty" jsonschema:"only for the first and the last place, instead of at and width: the surface ends exactly at these two, e.g. both sides of the garage door; each as in at"`
	Width   string     `json:"width,omitempty" jsonschema:"here; from one place to the next it changes evenly"`
	Radius  string     `json:"radius,omitempty" jsonschema:"of this bend"`
}

// CourseLaid is what a course became.
type CourseLaid struct {
	*plot.Laid
	Is string `json:"is"`
}

const courseIs = "The outline was worked out from the middle line, width and radius that were given, and stored as ordinary corners, marked as assumed. " +
	"middle_radius_mm is the radius of the middle line, inner_radius_mm and outer_radius_mm those of the edges where they are smallest in that bend; an inner radius of 0 is a corner. " +
	"outer_corner_mm is there where a sharp turn has no radius: that far from the place its outer corner sticks out, more than the surface is wide. " +
	"width_mm is square to the way. nearby says what lies within 5 m of each end: gap_left_mm and gap_right_mm are what is missing at its two corners, negative where the surface reaches past it. " +
	"boundary says what a gap to the boundary rests on: recorded, guessed (then the gap is a guess too), not_known (a corner of the boundary has no place, so nothing can be said about it) or none. " +
	"guessed: true in nearby: the place of the boundary, the house, the building or of a point the surface ends at is assumed, so the gaps are a guess. planned: true: it is not there yet. " +
	"without_a_place are garages and sheds of which nobody knows where they stand, and the house without an outline: they may be there without nearby naming them. " +
	"points_that_stay are corners of the outline and points of the fall before that something else stands on or that were measured: they are where they were, and the surface has new ones. " +
	"Nobody has recorded on which side of the boundary the road is. " +
	"None of this says that a car, a trailer or a lorry gets round: compare the radii with those of the vehicle, or try it out on the ground."

// addCourse plans a surface along its middle line.
func (j *job) addCourse(ctx context.Context, e *editor, s step) (laid *CourseLaid, err error) {
	k := s.Course
	if k == nil {
		return nil, fault.New(fault.Usage, "", "course is missing")
	}
	course := plot.Course{ID: s.ID, Kind: k.Type, Fall: k.Fall, Height: k.Height}
	length := func(text, place string) (float64, error) {
		if text == "" {
			return 0, nil
		}
		m, err := furniture.ParseMeasure(text)
		if err != nil {
			return 0, at(err, place)
		}
		return m.Value, nil
	}
	if course.Width, err = length(k.Width, "width"); err != nil {
		return nil, err
	}
	if course.Radius, err = length(k.Radius, "radius"); err != nil {
		return nil, err
	}
	for i, w := range k.Along {
		way, place := plot.Way{At: w.At}, fmt.Sprintf("along %d", i+1)
		if w.Between != nil {
			way.Between = *w.Between
		}
		if way.Width, err = length(w.Width, place); err != nil {
			return nil, err
		}
		if w.Radius != "" {
			r, err := length(w.Radius, place)
			if err != nil {
				return nil, err
			}
			way.Radius = &r
		}
		course.Along = append(course.Along, way)
	}
	var values *canon.Node
	if len(s.Values) > 0 && string(s.Values) != "null" {
		if values, err = canon.ParseJSON(s.Values, "values"); err != nil || values.Kind != canon.Map {
			return nil, fault.New(fault.Usage, "values", "values have to be an object")
		}
		for _, key := range []string{"id", "type", "outline", "state"} {
			if values.Get(key) != nil {
				return nil, fault.New(fault.Usage, "values", "%s comes from the course; values are for the rest, such as name, props and build_up", key)
			}
		}
		if k.Fall != nil && values.Get("grade") != nil {
			return nil, fault.New(fault.Usage, "values", "give the fall once: fall_percent or grade")
		}
		course.Name = text(values, "name")
	}
	err = j.placing(ctx, e, func(catalogue *survey.Catalogue, store building.Store) error {
		change, err := plot.Begin(catalogue.Building, catalogue.Derived.Geometry, furniture.Origin{Source: "assumption", By: j.Input.Tool.By, Date: j.Input.Tool.day()})
		if err != nil {
			return err
		}
		found, err := change.Lay(course)
		if err != nil {
			return err
		}
		laid = &CourseLaid{found, courseIs}
		_, err = change.Write(ctx, store, j.Input.Tool.day()+"-plot")
		return err
	})
	if err != nil {
		return nil, err
	}
	if values != nil && len(values.Keys) > 0 {
		if err := e.set("element", laid.ID, values); err != nil {
			return nil, err
		}
	}
	return laid, nil
}

// cornersOf returns the points that a course worked out for planned surfaces that are gone now, except those that new
// measurements name.
func (e *editor) cornersOf(now *state, removed []string, measured []byte) (corners []string, err error) {
	worked, err := plot.WorkedOut(now.b, now.result.Geometry)
	if err != nil || len(worked) == 0 {
		return nil, err
	}
	there, err := e.there()
	if err != nil {
		return nil, err
	}
	for id, surface := range worked {
		named := bytes.Contains(measured, []byte(`"`+id+`"`)) || bytes.Contains(measured, []byte(`/`+id+`"`))
		if slices.Contains(removed, surface) && !there[surface] && !named {
			corners = append(corners, id)
		}
	}
	return corners, nil
}

// withoutLeftovers removes those of the corners that nothing needs any more, and returns their ids.
func (e *editor) withoutLeftovers(ids []string) (removed []string, err error) {
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		needed, err := e.needs(id)
		if err != nil {
			return nil, err
		}
		if needed {
			continue
		}
		if err := e.step(step{Op: "remove", Kind: "point", ID: id}); err != nil {
			return nil, err
		}
		removed = append(removed, id)
	}
	return removed, nil
}

// needs reports whether something in the model besides the point itself has its id, or the point is gone.
func (e *editor) needs(id string) (bool, error) {
	count := 0
	var walk func(*canon.Node)
	walk = func(n *canon.Node) {
		if n.Kind == canon.String && n.Text == id {
			count++
		}
		for _, x := range n.Items {
			walk(x)
		}
	}
	for _, path := range e.paths("model/") {
		if !strings.HasSuffix(path, ".yaml") {
			continue
		}
		root, err := e.root(path)
		if err != nil {
			return false, err
		}
		walk(root)
	}
	return count != 1, nil
}
