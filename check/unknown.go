package check

import (
	"maps"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
)

// unknown looks for what an element names and nothing knows: layers that are not in the building, and on the plot a
// property that is written like one of the program and is none. The building opens all the same.
func (c *checker) unknown() {
	var layers, properties []string
	own := map[string]bool{} // the beginnings of the keys that the program knows
	for _, u := range c.b.BuildUps {
		layers = append(layers, u.ID)
	}
	for _, p := range c.b.Registry.Properties() {
		properties = append(properties, p.Key)
		space, _, _ := strings.Cut(p.Key, ".")
		own[space] = true
	}
	say := func(rule string, e *building.Element, name string, there []string) {
		text := "–"
		if len(there) > 0 {
			text = building.Nearest(name, there)
		}
		f := newFinding(rule, []string{e.ID}, name, text)
		f.ID += "-" + strings.NewReplacer(".", "-", "_", "-").Replace(name)
		c.add(f)
	}
	elements := c.b.Elements
	if c.b.Plot != nil {
		elements = slices.Concat(elements, c.b.Plot.Elements)
	}
	for _, e := range elements {
		if e.State == building.Removed {
			continue
		}
		if e.BuildUp != nil && !slices.Contains(layers, *e.BuildUp) {
			say("build_up_unknown", e, *e.BuildUp, layers)
		}
		if !strings.HasPrefix(e.Type, "site:") {
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(e.Props)) {
			if space, _, _ := strings.Cut(key, "."); own[space] && !slices.Contains(properties, key) {
				say("property_unknown", e, key, properties)
			}
		}
	}
}
