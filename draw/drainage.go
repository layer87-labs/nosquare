package draw

import (
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// drainage are the gutters and downpipes: lines of a system, but also a part of the house that a view shows.
func (m *Model) drainage() []*geometry.Segment {
	var result []*geometry.Segment
	for _, s := range m.systems {
		for _, g := range s.Segments {
			if (g.Type == geometry.GutterType || g.Type == geometry.RainPipeType) && shown(g.State) {
				result = append(result, g)
			}
		}
	}
	return result
}

// downpipes draws the downpipes that the plan cuts as small rings at the wall.
func (p *plan) downpipes() {
	for _, g := range p.m.drainage() {
		if g.Type != geometry.RainPipeType {
			continue
		}
		for i := 1; i < len(g.Polyline); i++ {
			a, b := g.Polyline[i-1], g.Polyline[i]
			low, high := min(a[2], b[2]), max(a[2], b[2])
			// one that ends on the ground also counts for a storey whose cut is above its foot
			if high-low < 1 || low >= p.z || high < p.z {
				continue
			}
			at, r := crossing(a, b, a[2]-p.z, b[2]-p.z).Plan(), g.Width()/2
			ring := make([]p2, 16)
			for k := range ring {
				sin, cos := sincos(float64(k) * 360 / float64(len(ring)))
				ring[k] = at.Add(r, p2{cos, sin})
			}
			p.ring(p.style("A-DOWNPIPE", "thin", "", g.ID), white, ring...)
			break
		}
	}
}

// gutters draws the gutters along the eaves, seen from above.
func (m *Model) gutters(c *Canvas) {
	for _, g := range m.drainage() {
		style := ink("A-GUTTER", "thin").of(g.ID)
		if g.Type == geometry.GutterType {
			for _, s := range g.Body() {
				c.ring(style, "", plane.PlanRing(s.Top)...)
			}
		}
	}
}
