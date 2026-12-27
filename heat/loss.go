package heat

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Range goes from the lowest to the highest value that fits what is known.
type Range struct {
	Low  float64 `json:"low"`
	High float64 `json:"high"`
}

func (r Range) plus(o Range) Range { return Range{r.Low + o.Low, r.High + o.High} }

// rounded goes outwards, so that nothing that fits falls out.
func (r Range) rounded(digits int) Range {
	if r.Low == r.High {
		return Range{plane.Round(r.Low, digits), plane.Round(r.High, digits)}
	}
	step := math.Pow(10, float64(digits))
	return Range{math.Floor(plane.Round(r.Low*step, 6)) / step, math.Ceil(plane.Round(r.High*step, 6)) / step}
}

func (r Range) middle() float64 { return (r.Low + r.High) / 2 }

// Loss is what goes through a part, nil while something is missing for it.
type Loss struct {
	PerKelvin *Range `json:"watts_per_kelvin,omitempty"` // area times U-value; does not depend on temperatures
	Watts     *Range `json:"watts,omitempty"`
}

// Sum adds up parts, and says of how much area it knows nothing.
type Sum struct {
	Area  float64 `json:"area"`            // m² of all parts
	Watts Range   `json:"watts,omitempty"` // left out at 0, and while nothing is known; Text tells the two apart
	// Figure is the loss as people should read it, with no more digits than are known. Text says too how much of it is
	// estimated. Both are empty while nothing is known.
	Figure string `json:"figure,omitempty"`
	Text   string `json:"text,omitempty"`
	At     string `json:"at,omitempty"` // the temperatures it holds for
	// Estimated is how much of it, in W, comes from U-values that nobody has measured or read for this house, or that are only
	// known as a range.
	Estimated float64 `json:"watts_estimated,omitempty"`
	// Unsure is the area that comes from sizes which are estimated or not determined.
	Unsure float64 `json:"area_estimated,omitempty"`
	// Without is the area without a figure. The sum is too low by whatever goes through it.
	Without float64 `json:"without,omitempty"`
	// Missing says why, with the area each reason holds for.
	Missing []Missing `json:"missing,omitempty"`

	lacks   string           // names of rooms and storeys that are not in it, for Text
	step    float64          // Figure is rounded to multiples of it
	rough   bool             // an estimated U-value is in it
	exact   bool             // and a part with one value
	degrees map[string]Range // by what is on the other side, and "inside"
}

// Missing is a reason why parts have no figure.
type Missing struct {
	Why  string  `json:"why"`
	Text string  `json:"text"`
	Area float64 `json:"area"`
}

// Known reports whether there is a figure for anything in it.
func (s Sum) Known() bool { return s.Area-s.Without > leastPart }

func (s *Sum) add(p *Part) {
	s.Area += p.Area
	if p.Watts != nil {
		s.Watts = s.Watts.plus(*p.Watts)
		if *p.Watts != (Range{}) && p.U != nil {
			switch wide := p.Watts.Low != p.Watts.High; {
			case p.U.Estimated:
				s.rough = true
				s.Estimated += p.Watts.middle()
				s.exact = s.exact || !wide
			case wide:
				s.Estimated += p.Watts.middle()
			default:
				s.exact = true
			}
			s.at("inside", *p.Inside)
			s.at(p.Other, *p.Beyond)
		}
	} else {
		s.Without += p.Area
	}
	if p.Basis == observation.Assumed {
		s.Unsure += p.Area
	}
	for _, why := range p.Missing {
		i := slices.IndexFunc(s.Missing, func(m Missing) bool { return m.Why == why })
		if i < 0 {
			i, s.Missing = len(s.Missing), append(s.Missing, Missing{Why: why})
		}
		s.Missing[i].Area += p.Area
	}
}

func (s *Sum) at(where string, degrees float64) {
	if s.degrees == nil {
		s.degrees = map[string]Range{}
	}
	d, ok := s.degrees[where]
	if !ok {
		d = Range{degrees, degrees}
	}
	s.degrees[where] = Range{min(d.Low, degrees), max(d.High, degrees)}
}

// words writes a loss for people: as a range when it is known no better than that. Beside parts with one value a range that
// is no wider than one step of a figure with two digits is left out, also where only one digit is shown.
func (s *Sum) words(lang string) {
	digits := 2
	partly := s.rough && math.Abs(s.Estimated-s.Watts.middle()) > 0.5
	if s.rough && !partly {
		digits = 1
	}
	switch {
	case s.Watts == Range{}:
		s.Figure = "0 W"
	case s.Watts.Low != s.Watts.High && (!s.exact || s.Watts.High-s.Watts.Low > stepOf(s.Watts.middle(), 2)):
		s.step = stepOf(s.Watts.High, digits)
		s.Figure = i18n.T(lang, "%s to %s W", figure(s.Watts.Low, digits, -1, lang), figure(s.Watts.High, digits, 1, lang))
	default:
		s.step = stepOf(s.Watts.middle(), digits)
		s.Figure = i18n.T(lang, "about %s W", figure(s.Watts.middle(), digits, 0, lang))
	}
	s.Text = s.Figure
	switch {
	case s.rough && !partly:
		s.Text = i18n.T(lang, "%s, estimated", s.Figure)
	case s.exact && s.Estimated != 0:
		s.Text = i18n.T(lang, "%s, about %s W of it estimated", s.Figure, figure(s.Estimated, 2, 0, lang))
	}
	if s.lacks != "" {
		s.Text = i18n.T(lang, "%s, without %s", s.Text, s.lacks)
	}
}

// temperatures says for which ones it holds.
func (s *Sum) temperatures(lang string) string {
	var list []string
	for _, where := range []string{"inside", Outside, Loft, Unheated, Ground, NeighbourUnheated} {
		d, ok := s.degrees[where]
		if !ok {
			continue
		}
		value := exactly(d.Low, lang)
		if d.High != d.Low {
			value = between(lang, value, exactly(d.High, lang))
		}
		switch where {
		case "inside":
			value = i18n.T(lang, "%s °C inside", value)
		case Outside:
			value = i18n.T(lang, "%s °C outside", value)
		case Loft:
			value = i18n.T(lang, "%s °C in the loft", value)
		case Unheated:
			value = i18n.T(lang, "%s °C in rooms without heating", value)
		case Ground:
			value = i18n.T(lang, "%s °C in the ground", value)
		case NeighbourUnheated:
			value = i18n.T(lang, "%s °C in the neighbour's house", value)
		}
		list = append(list, value)
	}
	if len(list) == 0 {
		return ""
	}
	return i18n.T(lang, "Computed with %s.", strings.Join(list, ", "))
}

// between names both ends of a range. The numbers in the text set it apart from "door to hall", which other languages say in
// another way.
func between(lang, low, high string) string { return i18n.T(lang, "%[1]s to %[2]s", low, high) }

func exactly(v float64, lang string) string {
	return decimal(strconv.FormatFloat(v, 'f', -1, 64), lang)
}

func (s *Sum) finish(lang string) {
	if s.Known() {
		s.words(lang)
		s.At = s.temperatures(lang)
	}
	s.Area, s.Without, s.Unsure, s.Estimated = plane.Round(s.Area, 2), plane.Round(s.Without, 2), plane.Round(s.Unsure, 2), plane.Round(s.Estimated, 0)
	s.Watts = s.Watts.rounded(0)
	for i := range s.Missing {
		m := &s.Missing[i]
		m.Area, m.Text = plane.Round(m.Area, 2), MissingText(m.Why, lang)
	}
}

// Why a part has no figure, besides the names of temperatures.
const (
	NoOther = "other"
	NoU     = "u_value"
)

// lose computes area times U-value times difference of temperature for every part.
func (e *Envelope) lose(t *building.Temperatures, own map[string]*float64) {
	for i := range e.Parts {
		p := &e.Parts[i]
		if p.U != nil {
			r := Range{p.Area * p.U.Low, p.Area * p.U.High}
			p.PerKelvin = &r
		}
		if p.Inside = own[p.Room]; p.Inside == nil {
			p.Inside = t.Inside
		}
		if p.Other == NeighbourHeated { // taken to be as warm as this house: nothing goes through, whatever the wall is
			p.Beyond, p.Watts = p.Inside, &Range{}
			continue
		}
		need := ""
		switch p.Other {
		case Outside:
			p.Beyond, need = t.Outside, "outside"
		case Ground:
			p.Beyond, need = t.Ground, "ground"
		case Loft:
			p.Beyond, need = t.Loft, "loft"
		case Unheated:
			if p.Beyond, need = own[p.Beside], "unheated"; p.Beyond == nil {
				p.Beyond = t.Unheated
			}
		case NeighbourUnheated:
			p.Beyond, need = t.Neighbour, "neighbour"
		default:
			p.Missing = append(p.Missing, NoOther)
		}
		if p.U == nil {
			p.Missing = append(p.Missing, cmp.Or(p.Why, NoU))
		}
		for _, x := range []struct {
			known *float64
			name  string
		}{{p.Inside, "inside"}, {p.Beyond, need}} {
			if x.known == nil && x.name != "" {
				p.Missing = append(p.Missing, x.name)
				if !slices.Contains(e.Needs, x.name) {
					e.Needs = append(e.Needs, x.name)
				}
			}
		}
		if len(p.Missing) == 0 {
			d := *p.Inside - *p.Beyond
			low, high := p.PerKelvin.Low*d, p.PerKelvin.High*d
			p.Watts = &Range{min(low, high), max(low, high)}
		}
	}
	order := []string{"inside", "outside", "loft", "unheated", "ground", "neighbour"}
	slices.SortFunc(e.Needs, func(a, b string) int { return slices.Index(order, a) - slices.Index(order, b) })
}

func (e *Envelope) sum(lang string) {
	for i := range e.Parts {
		p := &e.Parts[i]
		e.Total.add(p)
		if k := slices.IndexFunc(e.Rooms, func(r Room) bool { return r.ID == p.Room }); k >= 0 {
			e.Rooms[k].add(p)
		}
		if p.Watts != nil {
			w := p.Watts.rounded(1)
			p.Watts = &w
		}
		if p.PerKelvin != nil {
			w := p.PerKelvin.rounded(2)
			p.PerKelvin = &w
		}
	}
	losing := e.Total.Area // walls to a heated neighbour have a figure, but it is 0 W and says nothing about the rest
	for _, p := range e.Parts {
		if p.Other == NeighbourHeated {
			losing -= p.Area
		}
	}
	e.Partial = e.Total.Without > losing/2 || len(e.without) > 0
	e.Total.lacks = few(e.without, lang)
	e.Total.finish(lang)
	for i := range e.Rooms {
		e.Rooms[i].finish(lang)
		e.Rooms[i].At = "" // that of the whole house says it
	}
	e.Note, e.Day = strings.TrimSpace(e.incomplete+" "+Note(lang)), i18n.T(lang, "When it is milder, less goes out. The figure says nothing about a whole year or about money.")
}

// Note belongs beside every figure.
func Note(lang string) string {
	return i18n.T(lang, "Rough estimate, the way Nosquare computes it at present. Air, thermal bridges and the sun are not in it. We do not think of everything. This is no full simulation and proves nothing. Nobody can rely on it. Have it checked by a professional before you act on it.")
}

// MissingText says why a part has no figure.
func MissingText(why, lang string) string {
	switch why {
	case NoOther:
		return i18n.T(lang, "not known what is on the other side")
	case NoU:
		return i18n.T(lang, "no U-value")
	case NoFilling:
		return i18n.T(lang, "no U-value, because nobody has said what lies between the rafters, beams or battens")
	case NoSum:
		return i18n.T(lang, "no U-value from the layers, because they do not add up to the thickness that is known otherwise; one of the two is wrong")
	case NoAir:
		return i18n.T(lang, "no U-value from the layers, because there is air between them and Nosquare has no figures for that")
	case NoSpace:
		return i18n.T(lang, "no U-value from the layers, because rafters, beams or battens are entered as wider than it is from the middle of one to the next; one of the two is wrong")
	case NoCarrier:
		return i18n.T(lang, "no U-value from the layers, because the one that carries the floor or ceiling is not among them, such as concrete or beams")
	case TwoSided:
		return i18n.T(lang, "no U-value from the layers, because what carries is entered twice, with the floor above and with the ceiling below")
	case "inside":
		return i18n.T(lang, "no temperature for the heated rooms")
	case "outside":
		return i18n.T(lang, "no temperature for outside")
	case "ground":
		return i18n.T(lang, "no temperature for the ground")
	case "loft":
		return i18n.T(lang, "no temperature for the loft")
	case "unheated":
		return i18n.T(lang, "no temperature for the unheated rooms")
	case "neighbour":
		return i18n.T(lang, "no temperature for the neighbour's house")
	}
	return why
}

// significant rounds to some digits that count: more would look as if somebody had measured it. way is -1 for down, 1 for up
// and 0 for the nearest.
func significant(v float64, digits, way int) float64 {
	if v == 0 {
		return 0
	}
	places := digits - 1 - int(math.Floor(math.Log10(math.Abs(v))))
	step := math.Pow(10, math.Abs(float64(places)))
	if places < 0 {
		step = 1 / step
	}
	x := plane.Round(v*step, 6)
	switch way {
	case -1:
		x = math.Floor(x)
	case 1:
		x = math.Ceil(x)
	default:
		x = math.Round(x)
	}
	return x / step
}

// stepOf is the size of the last digit that counts.
func stepOf(v float64, digits int) float64 {
	if v == 0 {
		return 0
	}
	return math.Pow(10, math.Floor(math.Log10(math.Abs(v)))+1-float64(digits))
}

func figure(v float64, digits, way int, lang string) string {
	return exactly(plane.Round(significant(v, digits, way), 6), lang)
}

// Figure writes a value for people, rounded to two digits.
func Figure(v float64, lang string) string { return figure(v, 2, 0, lang) }

// Decimal writes a measure with some digits after the point.
func Decimal(v float64, digits int, lang string) string {
	return decimal(strconv.FormatFloat(plane.Round(v, digits), 'f', digits, 64), lang)
}

func decimal(text, lang string) string {
	if i18n.Language(lang) == "de" {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

// lessText says what a change saves, or that it costs more. It is rounded from its own value: the difference of two rounded
// figures can be many times what is really saved.
func lessText(r Range, rough bool, lang string) string {
	digits := 2
	if rough {
		digits = 1
	}
	if r == (Range{}) || r.Low < 0 && r.High > 0 {
		return i18n.T(lang, "about the same")
	}
	more := r.High <= 0
	if more {
		r = Range{-r.High, -r.Low}
	}
	value := i18n.T(lang, "about %s", figure(r.Low, digits, 0, lang))
	if r.Low != r.High {
		value = between(lang, figure(r.Low, digits, -1, lang), figure(r.High, digits, 1, lang))
	}
	if more {
		value = i18n.T(lang, "%s W more", value)
	} else {
		value = i18n.T(lang, "%s W less", value)
	}
	if rough {
		return i18n.T(lang, "%s, estimated", value)
	}
	return value
}

// UText writes a U-value for people.
func UText(u *U, lang string) string {
	if u == nil {
		return i18n.T(lang, "not known")
	}
	if u.Low == u.High {
		return Figure(u.High, lang)
	}
	low, high := figure(u.Low, 2, -1, lang), figure(u.High, 2, 1, lang)
	return between(lang, low, high)
}
