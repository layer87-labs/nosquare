package web

import (
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/planning"
)

// solarAll is the block with all panels of the building and what each side of the roofs has of them.
type solarAll struct {
	Total, Yearly string
	Notes         []string
	Sides         []solarSum
}

type solarSum struct {
	Name, Facts, Power, Share string
	Fields                    string // for the address of the 3D view
	First                     string
}

// allPanels is nil where there is only one field: its own block says the same.
func allPanels(language string, o *planning.Overview, local func(v float64, digits int) string) *solarAll {
	if o == nil {
		return nil
	}
	say := func(key string, values ...string) string { return i18n.T(language, key, values...) }
	count := func(n int) string {
		if n == 1 {
			return say("solar.count_one")
		}
		return say("solar.count", "n", strconv.Itoa(n))
	}
	join := func(parts ...string) string {
		return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
	}
	kilowatts := func(v *float64) string {
		if v == nil {
			return ""
		}
		return local(*v, 1) + " kWp"
	}
	a := &solarAll{Total: join(count(o.Panels), kilowatts(o.Kilowatts))}
	if o.Yearly != nil {
		a.Yearly = say("solar.yearly", "n", local(*o.Yearly, 0))
	}
	if n := o.WithoutPower; n > 0 && n < o.Panels {
		a.Notes = append(a.Notes, say("solar.power_only", "n", strconv.Itoa(o.Panels-n), "all", strconv.Itoa(o.Panels)))
	}
	if n := o.WithoutYearly; n > 0 && n < o.Panels {
		a.Notes = append(a.Notes, say("solar.yearly_only", "n", strconv.Itoa(o.Panels-n), "all", strconv.Itoa(o.Panels)))
	}
	if n := o.Built; n > 0 && n < o.Panels {
		a.Notes = append(a.Notes, say("solar.built_of", "n", strconv.Itoa(n)))
	}
	fields := 0
	for _, s := range o.Sides {
		fields += len(s.Fields)
		x := solarSum{Name: s.RoofName, Power: kilowatts(s.Kilowatts), Fields: strings.Join(s.Fields, ","), First: s.Fields[0]}
		if x.Name += ", " + s.Faces; s.Faces == "" {
			x.Name = s.RoofName + ", " + s.Plane
		}
		if x.Power == "" {
			x.Power = say("solar.no_power")
		}
		pitch, lost := local(s.Pitch, 0)+"°", ""
		if s.FallUnknown {
			pitch = say("solar.fall_unknown")
		} else if s.Pitch < 1 {
			pitch = ""
		}
		if s.Lost != nil {
			n := local(*s.Lost*100, 0)
			if n == "0" && *s.Lost > 0 {
				n = say("solar.under_one")
			}
			lost = say("solar.side_lost", "n", n)
		}
		x.Facts = join(count(s.Panels), pitch, lost)
		share, yearly := "", ""
		if s.Share != nil {
			share = local(*s.Share*100, 0) + " %"
		}
		if s.Yearly != nil {
			yearly = local(*s.Yearly, 0) + " kWh"
			if n := s.WithoutYearly; n > 0 {
				yearly += " " + say("solar.for_some", "n", strconv.Itoa(s.Panels-n), "all", strconv.Itoa(s.Panels))
			}
		}
		x.Share = join(share, yearly)
		a.Sides = append(a.Sides, x)
	}
	if fields < 2 {
		return nil
	}
	return a
}
