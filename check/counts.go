package check

import (
	"maps"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/observation"
)

// counts finds numbers of things that are no whole number. The program refuses to enter them, but not to read them.
func (c *checker) counts() {
	half := func(id string, word, value any) {
		if v, ok := value.(float64); ok && v != math.Trunc(v) {
			c.add(newFinding("count_not_whole", []string{id}, word, number(v)))
		}
	}
	for _, o := range c.b.Rows() {
		e := c.b.Element(o.Target.ID)
		if o.Kind != observation.Dimension || len(o.Value) != 1 || e == nil || e.Object == "" || e.State == building.Removed {
			continue
		}
		if t := c.b.Template(e.Object); t.Param(o.Param) != nil && t.Param(o.Param).Whole {
			half(e.ID, t.Word(o.Param), o.Value[0])
		}
	}
	for _, s := range c.g.Systems {
		for _, n := range s.Nodes {
			for _, key := range slices.Sorted(maps.Keys(n.Props)) {
				if p, _ := c.b.Registry.Property(key); p.Whole {
					half(n.ID, key, n.Props[key])
				}
			}
		}
	}
}
