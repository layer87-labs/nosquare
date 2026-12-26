package geometry

import (
	"fmt"
	"math"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// object is a free object from a template. What looks the same is in the file once.
func (w *work) object(e *building.Element) *Element {
	at := w.place(e.ID, e.Placement)
	if at == nil {
		return nil
	}
	size, sizes, key := w.templated(e)
	if key == "" {
		return nil
	}
	return &Element{
		Room: w.roomOrBelow(at), Position: at.position, Direction: vector4(at.u), Size: size, SizeProvenance: sizes, Object: key,
		Sigma: &at.sigma, Provenance: at.provenance, Determined: at.determined,
	}
}

// templated builds the shape of an element from its template and returns the key it is filed under, none when it is
// impossible.
func (w *work) templated(e *building.Element) (size [3]float64, sizes Provenance, key string) {
	t := w.b.Template(e.Object)
	given := map[string]float64{}
	found := make([]Provenance, 0, 3)
	for _, p := range t.Params {
		q := w.dims.get(e.ID, p.Name)
		if q != nil {
			given[p.Name] = q.number()
			if p.Whole { // two people who counted differently do not make half a step
				given[p.Name] = counted(w.dims[[2]string{e.ID, p.Name}], given[p.Name])
			}
		}
		if p.Name == "width" || p.Name == "depth" || p.Name == "height" {
			if q != nil {
				found = append(found, q.Provenance)
			} else {
				found = append(found, observation.Assumed)
			}
		}
	}
	shape, err := t.Build(given, e.Colors, e.Mirror)
	if err != nil {
		w.skip(e.ID, "object_impossible", e.ID)
		return size, sizes, ""
	}
	if w.solids+shape.Count() > w.options.MaxSolids {
		w.tooManySolids(e.ID)
		return size, sizes, ""
	}
	result := &ObjectShape{}
	for _, c := range shape.Parts {
		part := ObjectPart{Color: c.Color}
		for _, s := range c.Solids {
			part.Solids = append(part.Solids, w.prism("body", s.Bottom, s.Top))
		}
		result.Parts = append(result.Parts, part)
	}
	return shape.Size, observation.Weakest(found...), w.shapeKey(e.Object, result)
}

// counted is the whole number next to the mean of what was counted, and what is no whole number when one of them is none.
func counted(rows []*observation.Observation, mean float64) float64 {
	for _, o := range rows {
		if o.Value[0] != math.Trunc(o.Value[0]) {
			return o.Value[0]
		}
	}
	return math.Round(mean)
}

// shapeKey files a shape under the name of its template, with a number when there are several.
func (w *work) shapeKey(name string, shape *ObjectShape) string {
	look, err := canon.JSON(shape)
	if err != nil {
		w.Fail(err)
		return ""
	}
	id := name + "\n" + string(look)
	if key, ok := w.objects[id]; ok {
		return key
	}
	key := name
	for w.out.Objects[key] != nil {
		w.variants[name]++ // counted, because a building may have very many
		key = fmt.Sprintf("%s-%d", name, w.variants[name]+1)
	}
	if w.out.Objects == nil {
		w.out.Objects = map[string]*ObjectShape{}
	}
	w.out.Objects[key], w.objects[id] = shape, key
	return key
}

// ObjectSolids returns the solids of a free object in the coordinates of the building; none for other elements.
func (g *Geometry) ObjectSolids(e *Element) []Solid {
	return g.shapeAt(e.Object, e.Position, e.Direction)
}

// SolidsOf returns the solids of something that stands on the plot in the coordinates of the building.
func (g *Geometry) SolidsOf(o *SiteObject) []Solid {
	if o.Object == "" {
		return o.Solids
	}
	return g.shapeAt(o.Object, o.Position, *o.Direction)
}

func (g *Geometry) shapeAt(key string, position Point3, direction Point2) []Solid {
	shape := g.Objects[key]
	if shape == nil {
		return nil
	}
	length := math.Hypot(direction[0], direction[1])
	u := Point2{direction[0] / length, direction[1] / length}
	v := plane.Left(u)
	ring := func(points []Point3) []Point3 {
		result := make([]Point3, len(points))
		for i, p := range points {
			result[i] = position.Plan().Add(p[0], u).Add(p[1], v).At(position[2] + p[2]).Round()
		}
		return result
	}
	var result []Solid
	for _, part := range shape.Parts {
		for _, s := range part.Solids {
			result = append(result, Solid{s.Role, ring(s.Bottom), ring(s.Top)})
		}
	}
	return result
}
