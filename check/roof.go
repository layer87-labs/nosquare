package check

import (
	"strconv"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// onRoofs looks at what lies on the roofs: windows in one place, and panels that are there under something else.
func (c *checker) onRoofs() {
	var windows []*geometry.Element
	for _, e := range c.g.Elements {
		if e.Type == geometry.RoofWindowType && e.On != nil && len(e.Solids) > 0 && e.State != building.Removed {
			windows = append(windows, e)
		}
	}
	for i, a := range windows {
		one := plane.PlanRing(a.Solids[0].Top)
		for _, b := range windows[:i] {
			// a planned window may take the place of one that is there
			if *a.On != *b.On || (a.State == building.Planned) != (b.State == building.Planned) {
				continue
			}
			if two := plane.PlanRing(b.Solids[0].Top); one.Meets(two) && c.Intersection(c.Sound(one), c.Sound(two)).Area() > 100 {
				c.add(newFinding("roof_windows_overlap", []string{b.ID, a.ID}))
				break // one is enough to look at the place
			}
		}
	}
	for _, f := range c.g.Solar {
		if f.Unmet > 0 {
			c.add(newFinding("panels_left_out_unmet", []string{f.ID}, strconv.Itoa(f.Unmet)))
		}
		for _, id := range f.Collides {
			if f.State == building.Planned {
				c.add(newFinding("planned_panels_no_room", []string{f.ID, id}))
			} else if id == f.Roof {
				c.add(newFinding("panels_beyond_roof", []string{f.ID, id}))
			} else {
				c.add(newFinding("panels_collide", []string{f.ID, id}))
			}
		}
	}
}
