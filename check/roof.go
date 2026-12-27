package check

import (
	"slices"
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

// roofLayers compares the layers of a roof with the thickness that was given for the whole.
func (c *checker) roofLayers() {
	for _, r := range c.g.Roofs {
		if r.State != building.Removed && slices.ContainsFunc(r.Planes, func(p geometry.RoofPlane) bool { return !r.OutsideKnown(&p) }) {
			c.add(newFinding("roof_thickness_missing", []string{r.ID}))
		}
		c.boxes(r)
		type sums struct{ layers, whole float64 }
		var order []sums
		planes := map[sums][]string{}
		for _, p := range r.Planes {
			total, contradicts := p.Contradicts()
			if !contradicts {
				continue
			}
			key := sums{total, *p.Total.Value}
			if planes[key] == nil {
				order = append(order, key)
			}
			planes[key] = append(planes[key], r.ID+"/"+p.ID)
		}
		for _, key := range order {
			objects := planes[key]
			if len(objects) == len(r.Planes) {
				objects = []string{r.ID}
			}
			c.add(newFinding("roof_layers_mismatch", objects, number(key.layers), number(key.whole)).with(key.layers, "mm"))
		}
	}
}

// boxes says where a level underside was asked for and there is no room for one.
func (c *checker) boxes(r *geometry.Roof) {
	if r.State == building.Removed {
		return
	}
	without := map[string]int{}
	for _, p := range r.Planes {
		for _, t := range p.Trims {
			without[t.Instead]++
		}
	}
	for _, x := range [][2]string{{geometry.BoxNoRoom, "roof_box_no_wall"}, {geometry.BoxOpening, "roof_box_opening"}} {
		if x[0] == geometry.BoxNoRoom && c.g.Incomplete("en") != "" { // the wall may be what could not be computed
			continue
		}
		if n := without[x[0]]; n > 0 {
			c.add(newFinding(x[1], []string{r.ID}, strconv.Itoa(n)))
		}
	}
}
