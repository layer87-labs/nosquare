package web

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	letters "github.com/layer87-labs/nosquare/internal/picture"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

// The section through the layers of a roof is drawn on the server. The outside is on top, as on the roof and in the form.

const (
	sectionWide    = 340.0 // of the drawing, in px at full size
	sectionBand    = 110.0 // of the layers in it
	sectionHigh    = 220.0 // of the known layers together, at most
	sectionScale   = 1.0   // px per mm, at most: one board alone does not fill the picture
	sectionUnknown = 26.0  // of a layer whose thickness nobody knows
	sectionLeast   = 1.5   // of any layer, so that it can be seen
	sectionLine    = 17.0  // of text
	sectionBeside  = 195.0 // for the texts, of the 201 that are left; fonts differ
)

// layersPicture is a section and what it says to somebody who cannot see it.
type layersPicture struct {
	Name    string // empty when there is only one
	Text    string
	Drawing *solarDrawing // nil without layers
}

type layersFigure struct {
	Pictures []layersPicture
	Unknown  bool // a layer without a known thickness is not to scale
	Thin     bool // a layer is drawn thicker than it is
	Ribs     bool
}

// thickOf is how thick a layer is, 0 when nobody knows.
func thickOf(l *survey.RoofLayer) float64 {
	if l.Thickness == nil || !(l.Thickness.Value > 0) {
		return 0
	}
	return l.Thickness.Value
}

func ribsOf(l *survey.RoofLayer) bool { return (&layerInput{Kind: l.Function}).ribs() }

// drawLayers draws lists of layers, each from inside to outside, at one scale so that they can be compared.
func drawLayers(names []string, lists [][]survey.RoofLayer, page *survey.LayersPage, language string) (f layersFigure) {
	most := 0.0
	for _, layers := range lists {
		sum := 0.0
		for i := range layers {
			sum += thickOf(&layers[i])
			f.Unknown = f.Unknown || thickOf(&layers[i]) == 0 && layers[i].Function != "membrane"
			f.Ribs = f.Ribs || ribsOf(&layers[i])
		}
		most = max(most, sum)
	}
	scale := sectionScale
	if most > 0 {
		scale = min(scale, sectionHigh/most)
	}
	for i, layers := range lists {
		p := layersPicture{Name: names[i]}
		for k := range layers {
			thick := thickOf(&layers[k])
			f.Thin = f.Thin || thick > 0 && thick*scale < sectionLeast && layers[k].Function != "membrane"
		}
		if len(layers) > 0 {
			p.Drawing, p.Text = drawSectionOf(layers, page, scale, language)
		}
		f.Pictures = append(f.Pictures, p)
	}
	return f
}

func drawSectionOf(layers []survey.RoofLayer, page *survey.LayersPage, scale float64, language string) (*solarDrawing, string) {
	t := func(key string, pairs ...string) string { return i18n.T(language, key, pairs...) }
	type row struct {
		high, y float64 // of the layer
		text    []string
		at      float64 // middle of the text
	}
	var rows []row
	var said []string
	total := 0.0
	for _, l := range slices.Backward(layers) {
		high := max(sectionLeast, thickOf(&l)*scale)
		if thickOf(&l) == 0 && l.Function != "membrane" {
			high = sectionUnknown
		}
		kind := l.Function
		for _, k := range page.Kinds {
			if k.ID == l.Function {
				kind = k.Name
			}
		}
		thick := t("layers.thickness_unknown")
		if thickOf(&l) > 0 {
			value, source := layerNumber(l.Thickness, language)
			if thick = value + "\u00a0mm"; source == "assumption" {
				thick += ", " + t("roof.source_assumption")
			}
		}
		text, whole := []string{kind, thick}, []string{kind, thick}
		if l.Material != "" {
			whole = append(whole, l.Material)
			if one := thick + " · " + l.Material; lettersWide(one, 12) <= sectionBeside {
				text[1] = one
			} else {
				text = append(text, l.Material)
			}
		}
		if ribsOf(&l) {
			between := t("layers.fact_between", "material", cmp.Or(l.Between, t("roof.unknown")))
			text, whole = append(text, between), append(whole, between)
		}
		said = append(said, strings.Join(whole, ", "))
		rows = append(rows, row{high: high, y: total, text: text})
		total += high
	}
	slices.Reverse(said)

	// The texts lie beside their layers; where these are too thin, the texts move apart.
	const gap = 8.0
	room := func(r *row) float64 { return float64(len(r.text))*sectionLine + gap }
	low, needed := 0.0, 0.0
	for i := range rows {
		r := &rows[i]
		r.at = max(low, r.y+r.high/2-room(r)/2)
		low = r.at + room(r)
		needed += room(r)
	}
	height := max(total, needed)
	top := (height - total) / 2
	low = height
	for i := range slices.Backward(rows) {
		r := &rows[i]
		r.at = min(r.at+top, low-room(r))
		low = r.at
	}
	low = 0
	for i := range rows { // from the top again, because moving up may have gone too far
		r := &rows[i]
		r.at = max(r.at, low)
		low = r.at + room(r)
	}

	const edge = 24.0 // for the words above and below
	d := &solarDrawing{Box: fmt.Sprintf("-1 0 %.0f %.0f", sectionWide, height+2*edge)}
	path := func(class, format string, args ...any) {
		d.Paths = append(d.Paths, solarPath{class, fmt.Sprintf(format, args...)})
	}
	box := func(class string, x, y, w, h float64) { path(class, "M%.1f %.1fh%.1fv%.1fh%.1fZ", x, y, w, h, -w) }
	label := func(x, y, size float64, class, text string) {
		d.Labels = append(d.Labels, solarLabel{X: math.Round(x*10) / 10, Y: math.Round(y*10) / 10, Size: size, Text: text, Class: class})
	}
	label(0, edge/2+top, 12, "", t("layers.picture_outside"))
	label(0, 1.5*edge+top+total, 12, "", t("layers.picture_inside"))
	for i, r := range rows {
		l := layers[len(layers)-1-i]
		y := edge + top + r.y
		middle, class := y+r.high/2, "solid"
		switch {
		case l.Function == "membrane":
			path("membrane", "M0 %.1fh%.1f", middle, sectionBand)
		case thickOf(&l) == 0:
			box("unknown", 0, y, sectionBand, r.high)
			label(sectionBand/2-4, middle, 14, "letter", "?")
		case ribsOf(&l):
			// One rafter as it is cut, and what lies beside it.
			const rib = 36.0
			filled := "soft"
			if l.Between == "" {
				filled = "gap"
			} else if slices.ContainsFunc(page.Airs, func(name string) bool { return strings.EqualFold(name, l.Between) }) {
				filled = "open"
			}
			box(filled, 0, y, sectionBand, r.high)
			box("solid", (sectionBand-rib)/2, y, rib, r.high)
			if r.high > 12 {
				path("grain", "M%.1f %.1fl%.1f %.1fm0 %.1fl%.1f %.1f", (sectionBand-rib)/2, y, rib, r.high, -r.high, -rib, r.high)
			}
		default:
			if l.Function == "insulation" {
				class = "soft"
			} else if l.Function == "air" {
				class = "open"
			}
			box(class, 0, y, sectionBand, r.high)
		}
		text := edge + r.at + gap/2 + sectionLine/2
		path("lead", "M%.1f %.1fL%.1f %.1fh6", sectionBand+2, middle, sectionBand+16, text)
		for k, line := range r.text {
			size, class := 12.0, ""
			if k == 0 {
				size, class = 13, "letter"
			}
			label(sectionBand+28, text+float64(k)*sectionLine, size, class, shortened(line, size, sectionBeside))
		}
	}
	return d, t("layers.picture", "layers", strings.Join(said, "; "))
}

// lettersWide is about how wide a text is in a browser. Nobody knows its font, so this is a wide one.
func lettersWide(text string, size float64) float64 {
	wide := 0.0
	for _, r := range text {
		if r >= 0x1100 { // scripts that the font at hand does not have; their letters are as wide as high
			wide += size
			continue
		}
		wide += 1.08 * letters.TextWidth(string(r), size)
	}
	return wide
}

// shortened is a text that fits beside a drawing. The whole of it stands in the words for the drawing.
func shortened(text string, size, room float64) string {
	if lettersWide(text, size) <= room {
		return text
	}
	runes := []rune(text)
	for len(runes) > 0 && lettersWide(string(runes)+"…", size) > room {
		runes = runes[:len(runes)-1]
	}
	return strings.TrimSpace(string(runes)) + "…"
}
