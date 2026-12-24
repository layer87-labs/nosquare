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
		for _, line := range a.radio(d.AllRadio()) {
			r.lines = append(r.lines, "    "+line)
		}
		r.lines = append(r.lines, "    "+a.t("%s, read on %s", d.Sheet, d.Read))
	}
	if more := len(found) - maxDevices; more > 0 {
		r.lines = append(r.lines, a.t("and %d more; add a word", more))
	}
	return r, nil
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
