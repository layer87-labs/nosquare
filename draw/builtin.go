package draw

import (
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// builtIn gives objects from a template that are no furniture their bodies, so that every drawing shows them like the
// rest of the house.
func builtIn(g *geometry.Geometry, elements []*geometry.Element) []*geometry.Element {
	result := slices.Clone(elements)
	for i, e := range result {
		if e.Object != "" && len(e.Solids) == 0 && !g.Movable(e) {
			whole := *e
			whole.Solids = g.ObjectSolids(e)
			result[i] = &whole
		}
	}
	return result
}

// steps are those within a storey, described like a stair that ends on its landing.
func (m *Model) steps(storey string) []*geometry.Stair {
	var result []*geometry.Stair
	for _, e := range m.elements {
		if e.Steps == nil || storey != "" && !slices.Contains(e.Storeys, storey) {
			continue
		}
		known := func(v float64) geometry.Quantity { return geometry.Quantity{Value: &v} }
		s := &geometry.Stair{
			ID: e.ID, Named: e.Named, Type: e.Type, From: e.Storey, To: e.Storey, Risers: e.Steps.Risers,
			Rise: known(e.Steps.Rise), Going: geometry.Quantity{Value: e.Steps.Going}, Width: known(e.Size[0]),
			Solids: e.Solids, Props: e.Props, State: building.Existing, Determined: !e.Guessed("risers", "height", "depth", "landing"),
		}
		into := plane.Left(plane.Unit(p2{}, p2(e.Direction)))
		at := func(depth, height float64) p3 { return e.Position.Plan().Add(depth, into).At(e.Position[2] + height) }
		s.WalkingLine = []p3{at(e.Size[1], 0), at(e.Steps.Landing, e.Size[2]), at(e.Steps.Landing/2, e.Size[2])}
		result = append(result, s)
	}
	return result
}

// stepsInside draws steps within the storey, always the way up.
func (p *plan) stepsInside() {
	for _, s := range p.m.steps(p.id) {
		p.m.kit.At(s.ID)
		_, label := p.stairUp(s, false)
		if _, high := heightsOf(s.Solids); high <= p.z { // the cut runs above them, so the way up is seen to its end
			p.walkingLine(s, shape{}, true, false)
		}
		p.stairLabel(label)
		p.take(p.m.kit.Difference(p.m.kit.Union(p.m.treads(s)...), p.solid), 1.5, 0.3)
	}
}
