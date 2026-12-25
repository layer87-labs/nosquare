package picture

import "image/color"

// Tones are the colours of the palette in a picture; the viewer has its own for a light and a dark page.
var Tones = map[string]color.RGBA{
	"wood": {186, 140, 92, 255}, "light_wood": {222, 190, 148, 255}, "dark_wood": {112, 78, 54, 255}, "white": {240, 240, 238, 255},
	"light_grey": {204, 206, 208, 255}, "grey": {150, 153, 156, 255}, "dark_grey": {84, 88, 92, 255}, "black": {42, 44, 46, 255},
	"metal": {176, 182, 188, 255}, "fabric": {158, 150, 160, 255}, "dark_fabric": {82, 86, 104, 255}, "stone": {178, 172, 162, 255},
	"brick": {170, 98, 78, 255}, "glass": {180, 212, 222, 255}, "green": {112, 150, 96, 255},
}
