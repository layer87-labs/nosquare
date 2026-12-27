package quantity

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/property"
)

// outside is the room of everything on the plot.
const outside = ""

// drainage counts gutters and downpipes in metres, and their brackets and bends as far as they are known.
func (c *counter) drainage() {
	for _, s := range c.g.Geometry.Systems {
		for _, g := range s.Segments {
			parts := map[string]float64{"plumb:gutter_bracket": geometry.Number(g.Props["plumb.brackets"])}
			switch g.Type {
			case geometry.GutterType:
			case geometry.RainPipeType:
				parts = map[string]float64{"plumb:rain_pipe_bracket": geometry.Number(g.Props["plumb.brackets"]), "plumb:rain_pipe_bend": float64(g.Bends())}
			default:
				continue
			}
			if g.State == building.Removed || !c.matches(g.Props) {
				continue
			}
			details := append(c.details(g.Props, "core.material"), c.diameter(g)...)
			if g.State != building.Existing {
				details = append(details, c.state(g.State))
			}
			add := func(kind, unit string, n float64, basis observation.Provenance) {
				if n > 0 && c.wanted(Plumbing, kind, outside) {
					c.add(Line{Group: Plumbing, Type: kind, Name: c.typeName(kind), Unit: unit, Details: details}, outside, n, basis, g.ID)
				}
			}
			add(g.Type, "m", round2(g.Length/1000), g.Provenance)
			for _, kind := range slices.Sorted(maps.Keys(parts)) {
				basis := g.Provenance
				if kind == "plumb:rain_pipe_bend" && !slices.ContainsFunc(g.Points, func(p *string) bool { return p != nil }) {
					basis = observation.Assumed // nobody recorded the way, it is the usual one
				}
				add(kind, "", parts[kind], basis)
			}
		}
	}
}

// diameter is the size of a line as a detail, empty when none is recorded.
func (c *counter) diameter(g *geometry.Segment) []string {
	sizes, _ := g.Size.([]any)
	if len(sizes) == 0 {
		return nil
	}
	var parts []string
	for _, v := range sizes {
		parts = append(parts, property.Text(c.b.Registry, "", v, c.lang))
	}
	return []string{"⌀ " + strings.Join(parts, " × ") + " mm"}
}

// outdoors counts what lies and stands on the plot. Lines count from the wall of the house on.
func (c *counter) outdoors() {
	site := c.g.Geometry.Site
	if site == nil {
		return
	}
	line := func(kind, unit string, n float64, state building.State, basis observation.Provenance, props map[string]any, id string, details ...string) {
		if state == building.Removed || n <= 0 || !c.wanted(Outdoors, kind, outside) || !c.matches(props) {
			return
		}
		if state == building.Planned || state == building.UnderConstruction {
			details = append(details, c.state(state))
		}
		c.add(Line{Group: Outdoors, Type: kind, Name: c.typeName(kind), Unit: unit, Details: details}, outside, n, basis, id)
	}
	today := c.g.Geometry.Today(c.kit)
	for _, x := range site.Areas {
		if n := x.Bays(); n > 0 {
			line(x.Type, "", float64(n), x.State, x.Provenance, x.Props, x.ID, c.details(x.Props, "site.reserved_for", "site.surface")...)
			continue
		}
		if x.Type == geometry.StepsType {
			if n := geometry.Number(x.Props["site.steps"]); n > 0 {
				line(x.Type, "", n, x.State, x.Provenance, x.Props, x.ID, c.details(x.Props, "site.surface", "core.material")...)
				continue
			}
		}
		area := today.Area(x)
		if area == nil {
			continue // the kit says why
		}
		line(x.Type, "m2", *area, x.State, x.Provenance, x.Props, x.ID, c.details(x.Props, "site.surface")...)
	}
	for _, x := range site.Barriers {
		var details []string
		if h := known(x.Height); h != nil {
			details = append(details, i18n.T(c.lang, "height %s cm", property.Text(c.b.Registry, "", math.Round(*h/10), c.lang)))
		}
		details = append(details, c.details(x.Props, "site.gate_kind", "site.species", "core.material")...)
		if x.Type == geometry.GateType {
			details = append(details, i18n.T(c.lang, "opening %s cm", property.Text(c.b.Registry, "", math.Round(x.Length/10), c.lang)))
			line(x.Type, "", 1, x.State, x.Provenance, x.Props, x.ID, details...)
			continue
		}
		line(x.Type, "m", round2(x.Length/1000), x.State, x.Provenance, x.Props, x.ID, details...)
	}
	for _, x := range site.Banks {
		var details []string
		if x.Height != nil {
			details = append(details, i18n.T(c.lang, "height %s cm", property.Text(c.b.Registry, "", math.Round(*x.Height.Value/10), c.lang)))
		}
		line(x.Type, "m", round2(x.Length/1000), x.State, x.Provenance, x.Props, x.ID, details...)
	}
	for _, x := range site.Objects {
		if x.Type == geometry.VehicleType {
			continue // to see whether it fits, nothing to buy
		}
		line(x.Type, "", 1, x.State, x.Provenance, x.Props, x.ID, c.details(x.Props, "site.gate_kind", "site.species")...)
	}
	for _, x := range site.Trenches {
		line(x.Type, "m", round2(x.Length/1000), x.State, x.Provenance, x.Props, x.ID, c.details(x.Props, "site.warning_tape")...)
	}
	for _, s := range c.g.Geometry.Systems {
		for _, n := range s.Nodes {
			if n.Ground != nil {
				line(n.Type, "", 1, n.State, n.Provenance, n.Props, n.ID, c.details(n.Props, "plumb.radius", "plumb.arc", "plumb.volume", "core.manufacturer")...)
			}
		}
		for _, g := range s.Segments {
			if g.Ground == nil || g.Type == geometry.GutterType || g.Type == geometry.RainPipeType { // those are counted with the house
				continue
			}
			var details []string
			if cable, _ := g.Props["elec.cable"].(string); cable != "" {
				details = append(details, cable)
			}
			details = append(details, c.details(g.Props, "core.material", "site.conduit")...)
			details = append(details, c.diameter(g)...)
			if straight, _ := g.Props[geometry.WayNotDrawn].(bool); straight {
				details = append(details, i18n.T(c.lang, notDrawn))
			}
			line(g.Type, "m", round2(g.LengthOutside/1000), g.State, g.Provenance, g.Props, g.ID, details...)
		}
	}
}
