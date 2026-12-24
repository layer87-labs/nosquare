package geometry

import "testing"

// Every addition to the format is a reason of its own for the newer version, also when it is the only one.
func TestEveryAdditionRaisesTheFormatAlone(t *testing.T) {
	line := func(x Ground) *Geometry {
		return &Geometry{Systems: []*System{{Segments: []*Segment{{Ground: []*Ground{nil, &x}}}}}}
	}
	step := []*Ground{{StepAfter: true}, {}}
	for name, g := range map[string]*Geometry{
		"an unknown depth between two points": line(Ground{StepAfter: true}),
		"the fall of a pipe":                  line(Ground{FallAfter: new(float64)}),
		"a line below a planned surface":      line(Ground{Planned: &PlannedGround{}}),
		"a device below a planned surface":    {Systems: []*System{{Nodes: []*Node{{Ground: &Ground{Planned: &PlannedGround{}}}}}}},
		"the cover of a shaft":                {Systems: []*System{{Nodes: []*Node{{Cover: &Quantity{}}}}}},
		"the ground at the house":             {Site: &Site{Terrain: Terrain{AtHouse: true}}},
		"a bank":                              {Site: &Site{Banks: []*Bank{{}}}},
		"a bend on the boundary":              {Site: &Site{Boundary: &Boundary{Edge: []Point3{{}}}}},
		"the fall of an area":                 {Site: &Site{Areas: []*SiteArea{{Fall: &AreaFall{}}}}},
		"steps outside":                       {Site: &Site{Areas: []*SiteArea{{SiteItem: SiteItem{Type: StepsType}}}}},
		"a wall with a foot":                  {Site: &Site{Barriers: []*Barrier{{Foot: []Point3{{}}}}}},
		"a trench":                            {Site: &Site{Trenches: []*Trench{{Ground: step}}}},
		"a found line":                        {Site: &Site{Found: []FoundLine{{Ground: step}}}},
		"a line that is only known in part":   {Site: &Site{Unplaced: []Unplaced{{Runs: []KnownRun{{Ground: step}}}}}},
	} {
		if got := g.formatVersion(); got != "1.8" {
			t.Errorf("%s: %s", name, got)
		}
	}
	plain := line(Ground{Terrain: 1})
	plain.Site = &Site{Boundary: &Boundary{}, Terrain: Terrain{Determined: true}, Areas: []*SiteArea{{}}, Barriers: []*Barrier{{}}, Trenches: []*Trench{{Ground: []*Ground{{}}}}}
	if got := plain.formatVersion(); got != "1.7" {
		t.Error("nothing new in it, but", got)
	}
}
