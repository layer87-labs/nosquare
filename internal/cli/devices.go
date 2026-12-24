package cli

import (
	"cmp"
	"context"
	"flag"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/devices"
)

const maxDevices = 50 // on the screen; --json gives all

func devicesCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(_ context.Context, args []string) (result, error) {
		if a.lang == "" {
			a.lang = locale(".")
		}
		list, err := devices.All()
		if err != nil {
			return result{}, err
		}
		return a.devices(list, strings.Join(args, " "))
	}
}

func (a *app) devices(list *devices.List, words string) (result, error) {
	found, err := list.Find("", words)
	if err != nil {
		return result{}, err
	}
	r := result{data: struct {
		Devices []devices.Device `json:"devices"`
	}{found}, next: "read the data sheet before you buy or drill; being in the list is no recommendation"}
	if len(found) == 0 {
		r.code, r.lines = exitNothing, []string{a.t("no device in the list fits")}
		r.next = "enter its figures by hand, or add it to the list, see CONTRIBUTING.md"
		return r, nil
	}
	for _, d := range found[:min(len(found), maxDevices)] {
		title := d.Maker + " " + d.Model
		if d.Retired {
			title = a.t("%s (no longer sold)", title)
		}
		r.lines = append(r.lines, d.ID+"  "+title)
		for _, line := range a.device(d) {
			r.lines = append(r.lines, "    "+line)
		}
		r.lines = append(r.lines, "    "+a.t("%s, read on %s", d.Sheet, d.Read))
	}
	if more := len(found) - maxDevices; more > 0 {
		r.lines = append(r.lines, a.t("and %d more; add a word", more))
	}
	return r, nil
}

// device writes what the entry says, and names what it does not say.
func (a *app) device(d devices.Device) (lines []string) {
	var known, missing []string
	say := func(what string, there bool, text func() string) {
		if there {
			known = append(known, text())
		} else {
			missing = append(missing, what)
		}
	}
	say(a.t("size"), len(d.Size) == 3, func() string {
		return a.t("%s x %s x %s mm (width, depth, height)", canon.FormatNumber(d.Size[0]), canon.FormatNumber(d.Size[1]), canon.FormatNumber(d.Size[2]))
	})
	say(a.t("weight"), d.Weight != nil, func() string { return canon.FormatNumber(*d.Weight) + " kg" })
	say(a.t("power supply"), d.Supply != nil, func() string {
		var parts []string
		if d.Supply.PoE != "" {
			parts = append(parts, d.Supply.PoE)
		}
		if d.Supply.Class != nil {
			parts = append(parts, a.t("PoE class %d", *d.Supply.Class))
		}
		if d.Supply.Watts != nil {
			parts = append(parts, a.t("draws up to %s W", canon.FormatNumber(*d.Supply.Watts)))
		}
		return strings.Join(parts, ", ")
	})
	say(a.t("whether it may be outdoors"), d.Outdoor != nil, func() string {
		if *d.Outdoor {
			return a.t("also for outdoors")
		}
		return a.t("only for indoors")
	})
	if len(known) > 0 {
		lines = append(lines, strings.Join(known, "; "))
	}
	if d.Kind == "net:access_point" {
		lines = append(lines, a.radio(d.AllRadio())...)
	} else if d.Figures != nil {
		lines = append(lines, a.t("figures of this kind are only in --json so far"))
	}
	if len(missing) > 0 {
		lines = append(lines, a.t("not known: %s", strings.Join(missing, ", ")))
	}
	return lines
}

func (a *app) radio(r devices.Radio) (lines []string) {
	names := map[string]string{"wlan_24": "WLAN 2.4 GHz", "wlan_5": "WLAN 5 GHz", "wlan_6": "WLAN 6 GHz", "thread": "Thread"}
	for _, b := range r.Bands {
		number := func(v *float64, unit string) string {
			if v == nil {
				return a.t("unknown")
			}
			return canon.FormatNumber(*v) + " " + unit
		}
		line := cmp.Or(names[b.Band], b.Band)
		if b.Region != "" {
			line += " (" + strings.ToUpper(b.Region) + ")"
		} else {
			line += " (" + a.t("the sheet does not say where") + ")"
		}
		power := number(b.Power, "dBm")
		switch {
		case b.Power == nil:
		case r.PowerIs == "conducted":
			power = a.t("%s without the antenna", power)
		case r.PowerIs == "eirp":
			power = a.t("%s with the antenna", power)
		default:
			power = a.t("%s, with or without the antenna is not known", power)
		}
		lines = append(lines, a.t("%s: power %s; antenna gain %s", line, power, number(b.Gain, "dBi")))
	}
	return lines
}
