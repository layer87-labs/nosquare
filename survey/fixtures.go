package survey

// Things that are not on any plan, said in one sentence: a chimney, a column, a kitchen unit.

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

var fixtureWords = []struct{ word, kind string }{
	{"dachfenster", geometry.RoofWindowType}, {"dachflächenfenster", geometry.RoofWindowType}, {"roof window", geometry.RoofWindowType},
	{"skylight", geometry.RoofWindowType},
	{"kamin", "core:chimney"}, {"schornstein", "core:chimney"}, {"chimney", "core:chimney"},
	{"stütze", "core:column"}, {"pfeiler", "core:column"}, {"column", "core:column"},
	{"küchenzeile", "core:kitchen_unit"}, {"nische", "core:niche"}, {"niche", "core:niche"},
}

const numberWithUnit = `(\d{1,6}(?:[.,]\d{1,4})?)\s*(meter|metern|meters|metres|millimeter|mm|zentimeter|cm|m)?`

var (
	depthPatterns = patterns(numberWithUnit+` (?:tief|deep)(?:[^\p{L}]|$)`, `(?:tiefe|depth) (?:ist |is |of )?`+numberWithUnit,
		`ragt (?:\p{L}+ ){0,3}?`+numberWithUnit+` (?:\p{L}+ ){0,2}?raum`)
	widthPatterns = patterns(numberWithUnit+` (?:breit|wide)(?:[^\p{L}]|$)`,
		`(?:breite|width) (?:ist |is |of )?`+numberWithUnit)
	distancePatterns = patterns(numberWithUnit+` (?:von|from|ab)(?:[^\p{L}]|$)`,
		`(?:seite|kante|side|edge) (?:sind es |ist es |is )?`+numberWithUnit)
	sillPatterns   = patterns(`(?:brüstung|brüstungshöhe|sill(?: height)?) (?:ist |is |bei |at )?` + numberWithUnit)
	heightPatterns = patterns(numberWithUnit + ` (?:hoch|high|tall)(?:[^\p{L}]|$)`)
	spokenDecimal  = regexp.MustCompile(`(\d+) komma (\d+)`)
	wallPattern    = regexp.MustCompile(`(?:wand|wall) (\d+) [-–] (\d+)`)
	cornerPattern  = regexp.MustCompile(`(?:von|from|ab) (?:der |the )?(?:ecke|corner) (\d+)`)
	wallSide       = regexp.MustCompile(`(oberen?|unteren?|linken?|rechten?|top|bottom|upper|lower|left|right) (?:wand|wall)|(?:wand|wall) (oben|unten|links|rechts)`)
	cornerSide     = regexp.MustCompile(`(obere|untere|linke|rechte|top|bottom|upper|lower|left|right)[nr]? (?:ecke|corner)`)
	farPattern     = regexp.MustCompile(`außenseite|außenkante|aussenseite|aussenkante|outer side|outer edge|far side|far edge|hinterkante|bis zum ende|(?:fernen?|hinteren?) (?:seite|kante)`)
	nearPattern    = regexp.MustCompile(`vorderkante|innenseite|innenkante|near side|near edge|inner side|bis zum anfang|bis er anfängt|(?:nahen?|nächsten?|vorderen?) (?:seite|kante)`)
)

func patterns(list ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(list))
	for i, p := range list {
		out[i] = regexp.MustCompile(p)
	}
	return out
}

// Fixture is what one sentence says about a thing against a wall. Lengths are mm; nil was not said.
type Fixture struct {
	Type     string   `json:"type"`
	Depth    *float64 `json:"depth_mm"`
	Width    *float64 `json:"width_mm"`
	Distance *float64 `json:"distance_mm"`
	Height   *float64 `json:"height_mm"`
	Sill     *float64 `json:"sill_mm,omitempty"` // niches and roof windows only
	Wall     []string `json:"wall"`
	Corner   string   `json:"corner,omitempty"`
	Edge     string   `json:"edge,omitempty"` // near or far side of the thing the distance reaches
	Question string   `json:"question,omitempty"`

	Side       string `json:"side,omitempty"`        // of the wall as the plan shows it: top, bottom, left, right
	CornerSide string `json:"corner_side,omitempty"` // which end of that wall the distance is measured from

	ask []i18n.Text
}

func millimetres(number, unit string) float64 {
	value, _ := strconv.ParseFloat(strings.ReplaceAll(number, ",", "."), 64)
	factor := 10.0
	switch {
	case unit == "m" || strings.HasPrefix(unit, "met"):
		factor = 1000
	case unit == "mm" || unit == "millimeter":
		factor = 1
	case unit == "" && strings.ContainsAny(number, ".,") && value < 10:
		factor = 1000
	}
	return math.Round(value*factor*10) / 10
}

// ParseFixture returns nil when the text names no such thing.
func ParseFixture(text string) *Fixture {
	lowered := strings.ToLower(norm.NFC.String(text[:min(len(text), MaxDictation)]))
	out := &Fixture{}
	for _, w := range fixtureWords {
		if strings.Contains(lowered, w.word) {
			out.Type = w.kind
			break
		}
	}
	if out.Type == "" {
		return nil
	}
	line := spokenDecimal.ReplaceAllString(strings.Join(tokenize(lowered), " "), "$1.$2")
	find := func(list []*regexp.Regexp) *float64 {
		for _, p := range list {
			if m := p.FindStringSubmatch(line); m != nil {
				v := millimetres(m[1], m[2])
				return &v
			}
		}
		return nil
	}
	out.Depth, out.Width = find(depthPatterns), find(widthPatterns)
	out.Distance, out.Height = find(distancePatterns), find(heightPatterns)
	if out.Type == geometry.NicheType || out.Type == geometry.RoofWindowType {
		out.Sill = find(sillPatterns)
	}
	if m := wallPattern.FindStringSubmatch(line); m != nil {
		out.Wall = m[1:3]
	}
	if m := cornerPattern.FindStringSubmatch(line); m != nil {
		out.Corner = m[1]
	}
	if m := wallSide.FindStringSubmatch(line); m != nil && out.Wall == nil {
		out.Side = side(m[1] + m[2])
	}
	if m := cornerSide.FindStringSubmatch(line); m != nil && out.Corner == "" {
		out.CornerSide = side(m[1])
	}
	if far, near := farPattern.MatchString(line), nearPattern.MatchString(line); far != near {
		out.Edge = "near"
		if far {
			out.Edge = "far"
		}
	}
	out.ask = missing(out)
	out.Question = out.Ask("en")
	return out
}

// side is a word for a side in either language as top, bottom, left or right.
func side(word string) string {
	for _, s := range []struct{ name, starts string }{
		{"top", "obe top upp"}, {"bottom", "unte bot low"}, {"left", "lin lef"}, {"right", "rec rig"},
	} {
		for _, start := range strings.Fields(s.starts) {
			if strings.HasPrefix(word, start) {
				return s.name
			}
		}
	}
	return ""
}

// missing lists what still has to be said.
func missing(out *Fixture) []i18n.Text {
	window := out.Type == geometry.RoofWindowType
	recess := window || out.Type == geometry.NicheType
	var ask []i18n.Text
	if out.Wall == nil {
		ask = append(ask, i18n.M("on which wall it stands (two corner numbers)"))
	}
	if out.Corner == "" {
		ask = append(ask, i18n.M("from which of the two corners the distance is measured"))
	}
	if out.Edge == "" {
		ask = append(ask, i18n.M("whether the distance goes to the near or the far side of it"))
	}
	for _, v := range []struct {
		name  i18n.Text
		given bool
	}{{i18n.M("the width"), out.Width != nil}, {i18n.M("the depth"), window || out.Depth != nil}, {i18n.M("the distance"), out.Distance != nil}} {
		if !v.given {
			ask = append(ask, v.name)
		}
	}
	if recess && out.Height == nil {
		ask = append(ask, i18n.M("the height"))
	}
	if recess && out.Sill == nil {
		ask = append(ask, i18n.M("the height of its lower edge above the floor"))
	}
	return ask
}

// Resolve turns "the left corner of the top wall" into the two corner numbers of that wall and the one measured
// from, as the plan of the room shows it. Nothing changes where the positions do not say which wall is meant.
func (f *Fixture) Resolve(room *Room) {
	if f.Side == "" || f.Wall != nil {
		return
	}
	// x to the right and y up on the sheet; how far a point lies towards a side
	towards := map[string]func(plane.P2) float64{
		"top": func(p plane.P2) float64 { return p[1] }, "bottom": func(p plane.P2) float64 { return -p[1] },
		"left": func(p plane.P2) float64 { return -p[0] }, "right": func(p plane.P2) float64 { return p[0] },
	}
	far := towards[f.Side]
	best, at := [2]string{}, math.Inf(-1)
	for i, p := range room.Corners {
		q := room.Corners[(i+1)%len(room.Corners)]
		a, okA := room.Positions[p]
		z, okZ := room.Positions[q]
		if !okA || !okZ {
			return
		}
		u := plane.Unit(a, z)
		if across := f.Side == "left" || f.Side == "right"; across != (math.Abs(u[1]) > math.Abs(u[0])) {
			continue
		}
		if middle := (far(a) + far(z)) / 2; middle > at {
			best, at = [2]string{p, q}, middle
		}
	}
	if best[0] == "" {
		return
	}
	f.Wall = []string{room.Marks[best[0]], room.Marks[best[1]]}
	if end, ok := towards[f.CornerSide]; ok && f.Corner == "" {
		a, z := room.Positions[best[0]], room.Positions[best[1]]
		switch {
		case end(a) > end(z):
			f.Corner = room.Marks[best[0]]
		case end(z) > end(a):
			f.Corner = room.Marks[best[1]]
		}
	}
	f.ask = missing(f)
	f.Question = f.Ask("en")
}

// Ask is the question about what the text left out, in a language; empty when nothing is missing.
func (f *Fixture) Ask(lang string) string {
	if len(f.ask) == 0 {
		return ""
	}
	parts := make([]string, len(f.ask))
	for i, part := range f.ask {
		parts[i] = part.In(lang)
	}
	return i18n.T(lang, "Please say %s.", strings.Join(parts, i18n.T(lang, ", and ")))
}
