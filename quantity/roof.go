package quantity

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/property"
)

// roofLayers lists the layers of the roofs with their area.
func (c *counter) roofLayers() (notes []string) {
	var both []string
	for _, r := range c.g.Geometry.Roofs {
		if r.State == building.Removed || !c.wanted(Roofs, r.Type, "") || !c.matches(r.Props) {
			continue
		}
		for i := range r.Planes {
			p := &r.Planes[i]
			if len(p.Layers) == 0 {
				continue
			}
			if sum, complete := p.LayerSum(); complete && p.Total != nil && p.Total.Value != nil {
				text := i18n.T(c.lang, "%s: the layers add up to %s mm, recorded for the whole are %s mm (%s).", cmp.Or(r.Names[c.lang], deref(r.Name), c.typeName(r.Type)),
					Number(sum, c.lang), Number(*p.Total.Value, c.lang), property.SourceName(p.TotalSource, c.lang))
				if !slices.Contains(both, text) {
					both = append(both, text)
				}
			}
			area := roofArea(p)
			if c.slopes == nil {
				c.slopes = map[string]float64{}
			}
			c.slopes[r.Type] += area
			basis := r.Provenance
			if !r.Determined {
				basis = observation.Assumed
			}
			for k := range p.Layers {
				l := &p.Layers[k]
				if l.Counts() {
					c.expect(r.Type, i18n.T(c.lang, "thickness of a layer"), 1, l.Thickness.Value == nil)
				}
				details := []string{c.layerThickness(l)}
				if l.Ribs() {
					details = append(details, c.between(l)...)
				}
				if r.State != "" && r.State != building.Existing {
					details = append(details, c.state(r.State))
				}
				c.add(Line{Group: Roofs, Type: r.Type, Name: l.Kind(c.lang) + ": " + c.materialName(l.Material), Details: details, Unit: "m2"}, "", area, basis, r.ID)
				notes = []string{i18n.T(c.lang, "Layers of a roof have the area of its slopes, overhang included and roof windows left out. Inside it is less.")}
			}
		}
	}
	return append(notes, both...)
}

// roofArea is what a plane has without its windows, in m².
func roofArea(p *geometry.RoofPlane) float64 {
	flat := p.Flat()
	area := p.Area
	for _, hole := range p.Holes {
		var ring plane.Ring
		for _, q := range hole {
			ring = append(ring, flat(q))
		}
		area -= math.Abs(ring.DoubleArea()) / 2e6
	}
	return plane.Round(area, 2)
}

// layerThickness is the thickness of a layer with where it comes from.
func (c *counter) layerThickness(l *geometry.WallLayer) string {
	switch {
	case l.Thickness.Value == nil:
		return i18n.T(c.lang, "thickness not known")
	case l.Remainder:
		return i18n.T(c.lang, "%s mm thick (what the other layers leave)", Number(*l.Thickness.Value, c.lang))
	}
	return i18n.T(c.lang, "%s mm thick (%s)", Number(*l.Thickness.Value, c.lang), property.SourceName(l.Source, c.lang))
}

func (c *counter) between(l *geometry.WallLayer) []string {
	var result []string
	if w, s := l.Width, l.Spacing; w != nil && w.Value != nil && s != nil && s.Value != nil {
		result = append(result, i18n.T(c.lang, "%s mm wide, every %s mm", Number(*w.Value, c.lang), Number(*s.Value, c.lang)))
	} else {
		var missing []string
		for _, x := range []struct {
			q    *geometry.Quantity
			text string
		}{{w, i18n.T(c.lang, "width")}, {s, i18n.T(c.lang, "spacing")}} {
			if x.q == nil || x.q.Value == nil {
				missing = append(missing, x.text)
			} else {
				result = append(result, x.text+" "+Number(*x.q.Value, c.lang)+" mm")
			}
		}
		result = append(result, i18n.T(c.lang, "not known: %s", strings.Join(missing, ", ")))
	}
	if l.Between == nil {
		return append(result, i18n.T(c.lang, "not known what is between them"))
	}
	return append(result, i18n.T(c.lang, "between them: %s", c.materialName(*l.Between)))
}

func (c *counter) materialName(material string) string {
	if name := c.g.Geometry.Materials[material].Names[c.lang]; name != "" {
		return name
	}
	return material
}
