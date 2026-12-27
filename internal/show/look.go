package show

import (
	"encoding/hex"
	"fmt"
	"image/color"
	"regexp"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/picture"
)

// tokens are the colours of the 3D view on a light page (TOKENS in viewer/src/scene/styles.ts), so that a person and an AI
// talk about the same thing. A test compares them.
var tokens = map[string]string{
	"facade": "#efeeec", "wall": "#f3f2f0", "floor": "#dcd8d0", "wood": "#dccbb2", "tile": "#cfd6d9", "carpet": "#c9c6cf",
	"concrete": "#c9c8c4", "brick": "#c08d76", "roof": "#b9806b", "gravel": "#c9c5bb", "terrain": "#c3c8ab", "planting": "#a9bd8f",
	"solar": "#33415a", "solar_frame": "#a4abb4", "next_door": "#c9c9cf", "metal": "#aab0b7", "ceramic": "#fbfbfa", "dark": "#3d4148", "device": "#dfe1e4",
	"stair": "#dfcaa9", "element": "#d4d2cd", "frame": "#ffffff", "leaf": "#e3d3bb", "threshold": "#d3cec4", "glass": "#aecbd9", "shutter": "#c3c6c9",
	"lamp": "#fff3cf", "light_wood": "#dec6a0", "dark_wood": "#6e4e36", "white": "#f4f4f2", "light_grey": "#d2d4d6",
	"grey": "#96999d", "dark_grey": "#56595e", "black": "#2a2b2e", "fabric": "#9e96a0", "dark_fabric": "#525668",
	"stone": "#b2aca2", "green": "#6e9458", "sand": "#e3d2a6", "system": "#71717a",
}

const (
	seePlanned  = 0.55 // of what is behind it: 1 minus the opacity in the 3D view
	seeAround   = 0.65
	seeGlass    = 0.66
	seeInFront  = 0.75
	beingBuilt  = "#b45309" // edges
	usualRoof   = "roof"
	usualMetal  = "metal"
	usualObject = "element"
)

var background = color.RGBA{250, 250, 248, 255}

// paint is the colour of a token, or of a value like #aabbcc from the registry of types.
func paint(name string) color.RGBA {
	if token, ok := tokens[name]; ok {
		name = token
	}
	if digits, ok := strings.CutPrefix(name, "#"); ok && len(digits) == 6 {
		if v, err := hex.DecodeString(digits); err == nil {
			return color.RGBA{v[0], v[1], v[2], 255}
		}
	}
	return paint(usualObject)
}

// look is how something is drawn. What stands for planned, being built and not known is said here and nowhere else; what will
// be removed gets its own look here too, once a model can say so.
func look(name string, state building.State, known, furniture bool) picture.Part {
	p := picture.Part{Color: paint(name), Dashed: !known && !furniture}
	switch state {
	case building.Planned:
		if !furniture { // whether furniture is planned is said beside the picture, as in the 3D view
			p.Clear, p.Dashed = seePlanned, true
		}
	case building.UnderConstruction:
		p.Edge = paint(beingBuilt)
	}
	if name == "glass" {
		p.Clear = max(p.Clear, seeGlass)
	}
	return p
}

var categories = map[string]string{
	"wood": "wood", "ceramic": "tile", "stone": "tile", "textile": "carpet", "concrete": "concrete", "glass": "glass", "metal": "metal",
	"masonry": "brick", "roof_tile": "roof", "gravel": "gravel", "planting": "planting", "photovoltaics": "solar",
}

var materials = []struct {
	is    *regexp.Regexp
	token string
}{
	{regexp.MustCompile(`oak|wood|timber|parquet|spruce|pine|larch|board|beech|osb|laminate|cork`), "wood"},
	{regexp.MustCompile(`tile|ceramic|porcelain|stone|slate|terrazzo|marble|granite`), "tile"},
	{regexp.MustCompile(`carpet|textile|linoleum|vinyl|rubber`), "carpet"},
	{regexp.MustCompile(`concrete|screed|cement`), "concrete"},
	{regexp.MustCompile(`glass`), "glass"},
	{regexp.MustCompile(`steel|metal|zinc|alumin`), "metal"},
	{regexp.MustCompile(`clay|brick`), "brick"},
}

func ofMaterial(g *geometry.Geometry, material any, usual string) string {
	name, _ := material.(string)
	if name == "" {
		return usual
	}
	if known, ok := g.Materials[name]; ok && known.Registered {
		if token, ok := categories[known.Category]; ok {
			return token
		}
		return usual
	}
	for _, m := range materials {
		if m.is.MatchString(strings.ToLower(name)) {
			return m.token
		}
	}
	return usual
}

func ofFinish(g *geometry.Geometry, s *geometry.Surface) string {
	for _, l := range s.Layers {
		if l.State.Or() == building.Existing && l.Function != "insulation" {
			return ofMaterial(g, l.Material, "floor")
		}
	}
	return "floor"
}

var ceramic = regexp.MustCompile(`wc|basin|bathtub|shower|urinal|sink|radiator|socket|switch|push_button|outlet|blank_box|presence|access_point|diffuser|room_controller`)

func ofDevice(kind string) string {
	switch {
	case strings.Contains(kind, "luminaire"), strings.Contains(kind, "spotlight"):
		return "lamp"
	case strings.Contains(kind, "gutter"), strings.Contains(kind, "downpipe"):
		return "metal"
	case ceramic.MatchString(kind):
		return "ceramic"
	}
	return "device"
}

func ofElement(g *geometry.Geometry, e *geometry.Element) string {
	_, kind, _ := strings.Cut(e.Type, ":")
	material := e.Props["core.material"]
	switch {
	case strings.Contains(kind, "boxed"):
		return "wall"
	case g.Types[e.Type].Group == "structure" || strings.Contains(kind, "beam") || strings.Contains(kind, "joist") || strings.Contains(kind, "column"):
		if material == nil {
			if strings.Contains(kind, "ring") || strings.Contains(kind, "lintel") || strings.Contains(kind, "upstand") {
				return "concrete"
			}
			return "wood"
		}
		if known := g.Materials[fmt.Sprint(material)]; known.Registered && known.Category == "wood" && known.Color != nil {
			return *known.Color // its own kind of wood, as in the 3D view
		}
		return ofMaterial(g, material, "wood")
	case strings.Contains(kind, "chimney"):
		return "brick"
	case strings.Contains(kind, "window"), strings.Contains(kind, "skylight"), g.Types[e.Type].Appearance == "glass":
		return "glass"
	case strings.Contains(kind, "lift"):
		return "metal"
	}
	return ofMaterial(g, material, usualObject)
}
