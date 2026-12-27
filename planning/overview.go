package planning

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Overview adds up all solar panels of a building, planned ones and those that are there. The viewer has the same rules in
// viewer/src/panels.ts.
type Overview struct {
	Panels int `json:"panels"`
	Built  int `json:"built,omitempty"` // how many of them are there already
	// Kilowatts are those of the panels whose power somebody has entered, WithoutPower how many have none.
	Kilowatts    *float64 `json:"kilowatts,omitempty"`
	WithoutPower int      `json:"without_power,omitempty"`
	// Yearly are kWh a year where a yield was entered, WithoutYearly how many panels are not in it. Shade is not taken off.
	Yearly        *float64    `json:"yearly,omitempty"`
	WithoutYearly int         `json:"without_yearly,omitempty"`
	Sides         []PanelSide `json:"sides"` // the one with the most power first
}

// PanelSide are the panels on one side of a roof, of one or more fields.
type PanelSide struct {
	Roof     string  `json:"roof"`
	RoofName string  `json:"roof_name"`
	Plane    string  `json:"plane"`
	Name     string  `json:"name"`  // of the roof and the side; where two are called the same, with the number out of Slopes
	Faces    string  `json:"faces"` // which way, if north is recorded; empty: nobody knows
	Pitch    float64 `json:"pitch_deg"`
	// FallUnknown says that Pitch is no knowledge.
	FallUnknown   bool     `json:"fall_unknown,omitempty"`
	Panels        int      `json:"panels"`
	Kilowatts     *float64 `json:"kilowatts,omitempty"`
	WithoutPower  int      `json:"without_power,omitempty"`
	Share         *float64 `json:"share,omitempty"` // of the power of all, when it is known of all
	Yearly        *float64 `json:"yearly,omitempty"`
	WithoutYearly int      `json:"without_yearly,omitempty"`
	// Lost is the share of the direct sun of a year that shade takes, when it was worked out for all panels here.
	Lost   *float64 `json:"lost,omitempty"`
	Fields []string `json:"fields"`
}

// overviewOf is nil without panels.
func overviewOf(b *building.Building, g *geometry.Geometry, lang string, slopes []Slope) *Overview {
	o := &Overview{Sides: []PanelSide{}}
	add := func(sum **float64, v float64) {
		if *sum == nil {
			*sum = new(float64)
		}
		**sum = math.Round((**sum+v)*1000) / 1000
	}
	for _, f := range g.Solar {
		n := len(f.Panels)
		if f.State == building.Removed || n == 0 {
			continue
		}
		roof, x := g.RoofSide(f.OnRoof)
		if x == nil {
			continue
		}
		i := slices.IndexFunc(o.Sides, func(s PanelSide) bool { return s.Roof == f.Roof && s.Plane == f.Plane })
		if i < 0 {
			side := PanelSide{Roof: f.Roof, RoofName: nameOf(b, f.Roof, lang), Plane: f.Plane, Pitch: x.Pitch, FallUnknown: roof.FallUnknown}
			if x.Pitch < 1 {
				side.Faces = i18n.T(lang, "flat roof")
			} else if k := g.Faces(x); k >= 0 {
				side.Faces = i18n.T(lang, "faces "+geometry.Compass[k])
			}
			i, o.Sides = len(o.Sides), append(o.Sides, side)
		}
		s := &o.Sides[i]
		s.Fields, s.Panels, o.Panels = append(s.Fields, f.ID), s.Panels+n, o.Panels+n
		if f.State.Or() == building.Existing {
			o.Built += n
		}
		if f.Power == nil {
			s.WithoutPower, o.WithoutPower = s.WithoutPower+n, o.WithoutPower+n
		}
		if f.Power == nil || f.Yield == nil {
			s.WithoutYearly, o.WithoutYearly = s.WithoutYearly+n, o.WithoutYearly+n
		}
		if f.Power != nil {
			power := kilowatts(*f.Power, n)
			add(&s.Kilowatts, power)
			add(&o.Kilowatts, power)
			if f.Yield != nil {
				add(&s.Yearly, yearly(power, *f.Yield))
				add(&o.Yearly, yearly(power, *f.Yield))
			}
		}
	}
	if o.Panels == 0 {
		return nil
	}
	for i := range o.Sides {
		if s := &o.Sides[i]; o.WithoutPower == 0 && *o.Kilowatts > 0 {
			share := math.Round(*s.Kilowatts / *o.Kilowatts * 1000) / 1000
			s.Share = &share
		}
	}
	names := map[string]int{}
	for i := range o.Sides {
		s := &o.Sides[i]
		s.Name = s.RoofName + ", " + cmp.Or(s.Faces, i18n.T(lang, "sloping side"))
		names[s.Name]++
	}
	for i := range o.Sides {
		s := &o.Sides[i]
		if k := slices.IndexFunc(slopes, func(x Slope) bool { return x.Roof == s.Roof && x.Plane == s.Plane }); k >= 0 && names[s.Name] > 1 {
			s.Name += fmt.Sprintf(" (%d)", slopes[k].Number)
		}
	}
	power := func(s PanelSide) float64 {
		if s.Kilowatts == nil {
			return 0
		}
		return *s.Kilowatts
	}
	slices.SortStableFunc(o.Sides, func(a, b PanelSide) int {
		return cmp.Or(cmp.Compare(power(b), power(a)), cmp.Compare(b.Panels, a.Panels))
	})
	return o
}

// Shade adds what shade takes, weighed by the panels of the fields of a side.
func (o *Overview) Shade(g *geometry.Geometry, sun *Sunshine) {
	if o == nil || sun == nil {
		return
	}
	for i := range o.Sides {
		s := &o.Sides[i]
		lost, known := 0.0, 0
		for _, f := range sun.Fields {
			if k := slices.IndexFunc(g.Solar, func(x *geometry.SolarField) bool { return x.ID == f.ID }); k >= 0 && !f.TooLarge && slices.Contains(s.Fields, f.ID) {
				lost, known = lost+f.Lost*float64(len(g.Solar[k].Panels)), known+len(g.Solar[k].Panels)
			}
		}
		if known == s.Panels {
			if lost /= float64(known); lost > 0 { // a little is not nothing
				lost = max(math.Round(lost*1000)/1000, 0.001)
			}
			s.Lost = &lost
		}
	}
}

// Number is a number with so many digits, halves rounded up as somebody would by hand: the viewer writes the same. With -1
// it has all the digits it needs and is not rounded.
func Number(lang string, v float64, digits int) string {
	if digits >= 0 {
		unit := math.Pow10(digits)
		v = math.Round(plane.Round(v*unit, 6)) / unit
	}
	text := strconv.FormatFloat(v, 'f', digits, 64)
	if lang == "de" {
		text = strings.ReplaceAll(text, ".", ",")
	}
	return text
}

// PowerText is the power of a side, for so many of its panels as have one.
func (s PanelSide) PowerText(lang string) string {
	return powerText(lang, s.Kilowatts, s.Panels, s.WithoutPower)
}

// PowerText is the power of all panels, for so many as have one.
func (o Overview) PowerText(lang string) string {
	return powerText(lang, o.Kilowatts, o.Panels, o.WithoutPower)
}

func powerText(lang string, kilowatts *float64, panels, without int) string {
	if kilowatts == nil {
		return i18n.T(lang, "power not entered")
	}
	text := Number(lang, *kilowatts, 1) + " kWp"
	if without > 0 {
		text += " " + i18n.T(lang, "for %d of %d", panels-without, panels)
	}
	return text
}

func kilowatts(power float64, panels int) float64 { return math.Round(power*float64(panels)) / 1000 }

func yearly(kilowatts, yield float64) float64 { return math.Round(kilowatts*yield/10) * 10 }
