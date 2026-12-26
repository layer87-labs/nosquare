package draw

import (
	"cmp"
	"math"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Symbols of devices. Electrical ones follow the common installation symbols (DIN EN 60617, source textbook),
// sanitary ones show the footprint. A type without a symbol is a box with a short code; the legend explains it.

var sanitary = map[string]bool{
	"plumb:wc": true, "plumb:basin": true, "plumb:shower": true, "plumb:bathtub": true, "plumb:kitchen_sink": true,
	"plumb:washing_machine": true, "plumb:urinal": true, "plumb:bidet": true,
}

var codes = map[string]string{
	"elec:service_entry": "HA", "elec:meter": "Z", "net:knx_actuator": "A", "net:knx_power_supply": "SV", "net:rack": "R",
	"net:entry": "APL", "net:knx_presence": "PIR", "net:access_point": "AP", "plumb:water_entry": "WA",
	"plumb:sewer_outlet": "K", "plumb:storage": "WW", "plumb:gas_entry": "GA", "hvac:heat_pump": "WP",
	"hvac:outdoor_unit": "AG", "hvac:boiler": "HK", "hvac:district_heating": "FW", "hvac:chiller": "KM",
	"hvac:air_handler": "RLT", "hvac:fan_coil": "UK", "hvac:flue_top": "AM",
}

const detectorType = "elec:detector"

// detectorCodes are those of a detector by what it detects; one of which nobody knows that is only a detector.
var detectorCodes = map[string]string{
	"": "M", "smoke": "RM", "heat": "HM", "carbon_monoxide": "CO", "gas": "GM", "water": "WM", "motion": "BM",
}

// detects is what a detector watches for, empty for other devices and when nobody knows.
func detects(kind string, props map[string]any) string {
	if kind != detectorType {
		return ""
	}
	what, _ := props["elec.detects"].(string)
	return what
}

// deviceName is that of the type, with what a detector watches for.
func (m *Model) deviceName(kind, detects string) string {
	if detects == "" {
		return m.typeName(kind)
	}
	names := m.g.Properties["elec.detects"].Choices[detects]
	return m.typeName(kind) + ": " + cmp.Or(names[m.language], names["en"], detects)
}

var plainSymbol = map[string]bool{
	"plumb:junction": true, "hvac:junction": true, "hvac:duct_junction": true, "elec:junction_box": true,
}

// footprint draws a sanitary object to scale and returns its outline.
func (c *Canvas) footprint(n *geometry.Node, style Style) ring {
	at, u := n.Position.Plan(), n.Direction
	v := plane.Left(u)
	p := func(a, b float64) p2 { return at.Add(a*n.Size[0], u).Add(b*n.Size[1], v) }
	arc := func(x, y, rx, ry float64, steps int) []p2 {
		result := make([]p2, steps)
		for i := range result {
			sin, cos := math.Sincos(float64(i) * math.Pi / 12)
			result[i] = p(x+rx*cos, y+ry*sin)
		}
		return result
	}
	oval := func(x, y, rx, ry float64) { c.ring(style, "", arc(x, y, rx, ry, 24)...) }
	outline := ring{p(-0.5, 0), p(0.5, 0), p(0.5, 1), p(-0.5, 1)}
	switch shortType(n.Type) {
	case "wc":
		c.ring(style, "", p(-0.5, 0), p(0.5, 0), p(0.5, 0.25), p(-0.5, 0.25))
		oval(0, 0.62, 0.46, 0.38)
		return outline
	case "urinal":
		c.ring(style, "", append([]p2{p(-0.5, 0), p(0.5, 0)}, arc(0, 0.2, 0.5, 0.8, 13)...)...)
		return outline
	case "bidet":
		oval(0, 0.5, 0.48, 0.5)
		return outline
	}
	c.ring(style, "", outline...)
	bowls, taps := max(1, countOf(n, "plumb.bowls")), countOf(n, "plumb.taps")
	middle := func(i, of int) float64 { return (float64(i)+0.5)/float64(of) - 0.5 }
	for i := range taps { // drawn only when somebody counted them
		c.circle(p(middle(i, taps), 0.1), 22, style, "")
	}
	switch shortType(n.Type) {
	case "basin":
		for i := range bowls {
			oval(middle(i, bowls), 0.55, 0.38/float64(bowls), 0.32)
		}
	case "shower":
		c.line(style, p(-0.5, 0), p(0.5, 1))
		c.line(style, p(-0.5, 1), p(0.5, 0))
	case "bathtub":
		oval(0, 0.5, 0.45, 0.4)
	case "kitchen_sink":
		if bowls > 1 {
			for i := range bowls {
				x, half := middle(i, bowls), 0.42/float64(bowls)
				c.ring(style, "", p(x-half, 0.2), p(x+half, 0.2), p(x+half, 0.85), p(x-half, 0.85))
			}
			break
		}
		c.ring(style, "", p(-0.42, 0.2), p(0.02, 0.2), p(0.02, 0.85), p(-0.42, 0.85))
		for i := range 4 {
			x := 0.12 + float64(i)*0.09
			c.line(style, p(x, 0.25), p(x, 0.8))
		}
	case "washing_machine":
		oval(0, 0.5, 0.35, 0.35)
	}
	return outline
}

// countOf is a recorded number of bowls or taps, 0 when nobody counted them or it is no such number.
func countOf(n *geometry.Node, key string) int {
	if v, _ := n.Props[key].(float64); v == math.Trunc(v) && v >= 1 && v <= 4 {
		return int(v)
	}
	return 0
}

// device draws a symbol of a fixed size on paper; at is the point on the wall. It returns how far the symbol reaches
// into the room, in mm of the building.
func (c *Canvas) device(kind, detects string, at, u p2, style Style, mount string) float64 {
	v, m := plane.Left(u), c.mm(1)
	wall, base := mount == "wall", 0.0
	if wall {
		base = 0.4
	}
	p := func(a, b float64) p2 { return at.Add(a*m, u).Add(b*m, v) }
	square := func(x0, y0, x1, y1 float64) { c.ring(style, white, p(x0, y0), p(x1, y0), p(x1, y1), p(x0, y1)) }
	angle := angleOf(v)
	short := shortType(kind)
	switch {
	case kind == "elec:socket" || short == "outlet":
		shift := -2.0
		if wall {
			shift = 0
		}
		c.line(style, p(0, shift), p(0, shift+1.2))
		if kind == "elec:socket" {
			c.arc(p(0, shift+2.6), 1.4*m, angle+90, angle+270, style, "")
			c.line(style, p(-1.4, shift+1.2), p(1.4, shift+1.2))
		} else {
			c.line(style, p(-1.3, shift+2.7), p(-1.3, shift+1.2), p(1.3, shift+1.2), p(1.3, shift+2.7))
		}
		return 2.9 * m
	case kind == "elec:floor_box":
		square(-1.6, -1.6, 1.6, 1.6)
		c.arc(p(0, 0.8), m, angle+90, angle+270, style, "")
		return 1.6 * m
	case kind == "elec:switch":
		c.circle(p(0, base+0.8), 0.6*m, style, white)
		c.line(style, p(0.35, base+1.3), p(1.7, base+3.2), p(2.3, base+2.75))
		return 3.6 * m
	case kind == "net:knx_push_button":
		square(-1.1, base, 1.1, base+2.2)
		c.circle(p(0, base+1.1), 0.45*m, style, style.Color)
		return 2.6 * m
	case kind == "elec:luminaire" || kind == "elec:spotlight":
		r, s := 1.8, 0.0
		if kind == "elec:spotlight" {
			r = 1.1
		}
		if wall {
			s = base + r
		}
		q := r * 0.7071
		c.circle(p(0, s), r*m, style, white)
		c.line(style, p(-q, s-q), p(q, s+q))
		c.line(style, p(-q, s+q), p(q, s-q))
		return (s + r) * m
	case kind == "elec:board":
		square(-3, 0, 3, 2.4)
		c.ring(style, style.Color, p(-3, 0), p(3, 0), p(3, 2.4))
		return 2.4 * m
	case kind == "elec:connection" || kind == "elec:blank_box":
		fill := white
		if kind == "elec:connection" {
			fill = style.Color
		}
		c.line(style, p(0, 0), p(0, 1.2))
		c.circle(p(0, 2), 0.8*m, style, fill)
		return 2.8 * m
	case strings.Contains(short, "valve"):
		c.ring(style, white, p(-1.5, -0.8), p(1.5, 0.8), p(1.5, -0.8), p(-1.5, 0.8))
		return 0.8 * m
	case plainSymbol[kind]:
		c.circle(at, 0.5*m, style, style.Color)
		return 0.5 * m
	case strings.Contains(short, "manifold"):
		square(-3, 0, 3, 1.6)
		for i := range 5 {
			x := -2.4 + 1.2*float64(i)
			c.line(style, p(x, 0.4), p(x, 1.6))
		}
		return 1.6 * m
	case kind == "hvac:diffuser":
		square(-1.3, -1.3, 1.3, 1.3)
		c.line(style, p(-1.3, -1.3), p(1.3, 1.3))
		c.line(style, p(-1.3, 1.3), p(1.3, -1.3))
		return 1.3 * m
	}
	code := codeOf(kind, detects)
	half, middle := max(1.9, 0.75*float64(len(code))+0.6), 0.0
	if wall {
		middle = 1.8 + base
	}
	square(-half, middle-1.6, half, middle+1.6)
	text := c.letter(p(0, middle), code, 1.8, Style{Layer: style.Layer, Pen: "thin", Color: style.Color})
	text.Angle, text.Bold = upright(angleOf(u)), true
	c.text(text)
	return (middle + 1.6) * m
}

// codeOf is a short name in capitals for a type without a symbol.
func codeOf(kind, detects string) string {
	if kind == detectorType {
		return detectorCodes[detects]
	}
	if code := codes[kind]; code != "" {
		return code
	}
	code := ""
	for word := range strings.SplitSeq(shortType(kind), "_") {
		if word != "" && len(code) < 3 {
			code += strings.ToUpper(word[:1])
		}
	}
	return code
}
