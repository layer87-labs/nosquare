package cli

import (
	"bytes"
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
)

func plannedListCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		list := planning.List(d.b, d.r.Geometry, a.lang)
		var err error
		if len(list.Panels) > 0 {
			if list.Sun, err = planning.Sun(ctx, d.b, d.r.Geometry, a.lang); err != nil {
				return result{}, err
			}
			list.Overview.Shade(d.r.Geometry, list.Sun)
		}
		var lines []string
		for _, r := range list.Lines {
			length := a.t("length not known")
			if r.Known {
				length = fmt.Sprintf("%.2f m", r.Metres)
			}
			text := fmt.Sprintf("%s  %s %s  %s → %s  %s", r.ID, r.Kind, cmp.Or(r.Size, r.Given), r.From, r.To, length)
			if r.Remark != "" {
				text += " (" + r.Remark + ")"
			}
			lines = append(lines, text)
		}
		for _, p := range list.Devices {
			text := fmt.Sprintf("%s  %s %s", p.ID, p.Kind, p.Where)
			if p.Given != "" {
				text += "  " + p.Given
			}
			lines = append(lines, text)
		}
		for _, f := range list.Panels {
			text := fmt.Sprintf("%s  %s: ", f.ID, f.Where) + a.t("%d panels", f.Count)
			if f.Kilowatts != nil {
				text += ", " + planning.Number(a.lang, *f.Kilowatts, 1) + " kWp"
			}
			if f.Known {
				text += " (" + a.t(planning.BasisText(f.Basis)) + ")"
			}
			if len(f.KeptFree) > 0 {
				text += ", " + a.t("around %s", planning.Names(a.lang, f.KeptFree))
			}
			if f.TooMany {
				text = fmt.Sprintf("%s  %s: ", f.ID, f.Where) + a.t("no panels, because the building has more than the program can lay")
			}
			lines = append(lines, text)
			if f.Pieces > 0 {
				lines = append(lines, "    "+a.t("this side consists of %d pieces; panels cannot cross the seams", f.Pieces))
			}
			if x := f.Closer; x != nil {
				lines = append(lines, "    "+a.t("with %s mm to the edges there is room for %d more; ask the installer whether that is enough", strconv.FormatFloat(x.Edge, 'f', -1, 64), x.More))
			}
			for _, row := range slices.Backward(f.Rows) {
				lines = append(lines, "    "+a.t("row %d: columns %s", row.Row, strings.Trim(fmt.Sprint(row.Columns), "[]")))
			}
			if f.Rafters != nil {
				lines = append(lines, "    "+f.Rafters.Text)
			}
			if f.Unmet > 0 {
				lines = append(lines, "    "+a.t("%d place(s) left out by hand meet no panel any more", f.Unmet))
			}
		}
		for _, f := range list.Panels {
			if f.Fixed {
				lines = append(lines, f.ID+"  "+a.t("panels on this side of the roof were moved, so all of them keep their places"))
			}
		}
		lines = append(lines, a.panelSides(list.Overview)...)
		for _, name := range list.Unplaced {
			lines = append(lines, a.t(planning.UnplacedText, name))
		}
		if list.Sun != nil {
			lines = append(lines, a.sun(list.Sun)...)
		}
		if len(list.Roofs) > 0 {
			lines = append(lines, "", a.t("Roof planes for panels:"))
			for _, s := range list.Roofs {
				pitch := fmt.Sprintf("%.1f°", s.Pitch)
				if s.FallUnknown {
					pitch = a.t("fall not known")
				}
				lines = append(lines, fmt.Sprintf("  %d. %s / %s  %s, %.1f m², %s", s.Number, s.Roof, s.Plane, s.Name, s.Area, pitch))
			}
		}
		if len(list.Sides) > 0 {
			lines = append(lines, "", a.t("Sides of the house:"))
			for _, s := range list.Sides {
				lines = append(lines, strings.TrimRight(fmt.Sprintf("  %s  %.2f m  %s", s.Letter, s.Length/1000, s.Facing), " "))
			}
		}
		for i, x := range list.Around {
			if i == 0 {
				lines = append(lines, "", a.t("Next door, only for the shade:"))
			}
			lines = append(lines, fmt.Sprintf("  %s  %s  %.1f m", x.ID, x.Name, x.Height/1000))
		}
		if len(list.Material) > 0 {
			lines = append(lines, "")
		}
		for _, m := range list.Material {
			lines = append(lines, fmt.Sprintf("%8.2f %-3s %s", m.Quantity, m.Unit, m.What))
		}
		found, err := check.Run(ctx, d.b, d.r, d.r.Geometry.InputHash)
		if err != nil {
			return result{}, err
		}
		// a line that meets several others in the same way has one row, which names each of them and leads with the nearest
		var rows [][]check.Finding
		for _, f := range found {
			if !strings.HasPrefix(f.Rule, "planned_") && (f.Rule != "line_size_unreadable" || len(list.Lines) == 0) {
				continue
			}
			i := slices.IndexFunc(rows, func(r []check.Finding) bool { return r[0].Rule == f.Rule && r[0].Objects[0] == f.Objects[0] })
			if i < 0 {
				rows = append(rows, []check.Finding{f})
			} else {
				rows[i] = append(rows[i], f)
			}
		}
		for _, r := range rows {
			slices.SortStableFunc(r, func(x, y check.Finding) int {
				if x.Value == nil || y.Value == nil {
					return 0
				}
				return cmp.Compare(*x.Value, *y.Value)
			})
			ids := r[0].Objects[:1:1]
			for _, f := range r {
				other := strings.Join(f.Objects[1:], ", ")
				if f.Value != nil && len(r) > 1 {
					other += " " + strconv.FormatFloat(*f.Value, 'f', -1, 64) + " " + f.Unit
				}
				if other != "" {
					ids = append(ids, other)
				}
			}
			lines = append(lines, r[0].In(a.lang).Message+" ("+strings.Join(ids, ", ")+")")
		}
		lines = append(lines, "", list.Note)
		if list.PanelsNote != "" {
			lines = append(lines, list.PanelsNote)
		}
		return result{data: list, lines: lines}, nil
	})
}

// sun says how much shade there is on the panels.
func (a *app) sun(s *planning.Sunshine) []string {
	lines := []string{""}
	if len(s.Missing) > 0 {
		return append(lines, a.t(planning.MissingText(s)))
	}
	seasons := map[string]string{"december": a.t("December"), "march": a.t("March and September"), "june": a.t("June")}
	for _, f := range s.Fields {
		if f.TooLarge {
			lines = append(lines, f.ID+"  "+a.t("too much to follow the shade; plan fewer panels"))
			continue
		}
		lines = append(lines, f.ID+"  "+a.t("shade takes %s %% of the direct sun of a year; %d panels lose less than 20 %%", planning.Percent(a.lang, f.Lost), f.Good))
		for _, p := range f.Shaded {
			lines = append(lines, "    "+a.t("row %d, column %d loses %s %%", p.Row, p.Column, planning.Percent(a.lang, p.Lost)))
		}
		for _, day := range f.Seasons {
			var hours []string
			for _, h := range day.Hours {
				hours = append(hours, fmt.Sprintf("%d:00 %s %%", h.Hour, planning.Percent(a.lang, h.Lost)))
			}
			lines = append(lines, "    "+seasons[day.Season]+": "+strings.Join(hours, ", "))
		}
	}
	if len(s.Uncounted) > 0 {
		lines = append(lines, a.t(planning.UncountedText, planning.Names(a.lang, s.Uncounted)))
	}
	if len(s.Open) > 0 {
		lines = append(lines, a.t(planning.OpenText, planning.Names(a.lang, s.Open)))
	}
	if len(s.LeftOut) > 0 {
		lines = append(lines, a.t(planning.LeftOutText, planning.Names(a.lang, s.LeftOut)))
	}
	if len(s.Guessed) > 0 {
		lines = append(lines, a.t(planning.GuessedText, planning.Names(a.lang, s.Guessed)))
	}
	if s.NorthAssumed {
		lines = append(lines, a.t(planning.AssumedNorth))
	}
	return append(lines, s.Note)
}

// applied is what a change did, and which other fields of solar panels it cost panels.
type applied struct {
	planning.Done
	Losses []planning.Loss `json:"losses,omitempty"`
}

func plannedApplyCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (_ result, err error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "planned apply", "a file with the change is needed, or - for the input")
		}
		var content []byte
		if args[0] == "-" {
			content, err = io.ReadAll(io.LimitReader(a.In, 1<<20))
		} else {
			content, err = os.ReadFile(args[0])
		}
		if err != nil {
			return result{}, fault.Wrap(fault.IO, args[0], err)
		}
		node, err := canon.ParseYAML(content, args[0]) // JSON is YAML
		if err != nil {
			return result{}, err
		}
		var request planning.Request
		if err := node.DecodeKnown(&request); err != nil {
			return result{}, fault.New(fault.Usage, args[0], "%v", err)
		}
		return a.withResult(1, func(ctx context.Context, d derived, _ []string) (result, error) {
			names, err := d.store.List(ctx, ".")
			if err != nil {
				return result{}, err
			}
			files := map[string][]byte{}
			for _, name := range names {
				if building.IsFile(name) {
					if files[name], err = building.ReadFile(ctx, d.store, name, 16<<20); err != nil {
						return result{}, err
					}
				}
			}
			after, done, err := planning.Apply(d.b, d.r.Geometry, files, request, today())
			if err != nil {
				return result{}, err
			}
			// nothing is written that would not load again
			trial, err := building.Load(ctx, storage.NewMemory(after), building.Limits{})
			if err != nil {
				return result{}, err
			}
			then, err := geometry.Derive(ctx, trial, geometry.Options{})
			if err != nil {
				return result{}, err
			}
			for name, data := range after {
				if !bytes.Equal(data, files[name]) {
					if err := d.store.Write(ctx, name, data); err != nil {
						return result{}, err
					}
				}
			}
			for name := range files {
				if _, kept := after[name]; !kept {
					if err := os.Remove(filepath.Join(d.root, filepath.FromSlash(name))); err != nil {
						return result{}, fault.Wrap(fault.IO, name, err)
					}
				}
			}
			lines := []string{}
			for _, x := range []struct {
				what string
				ids  []string
			}{{"planned", done.Created}, {"dropped", done.Removed}, {"built", done.Built}} {
				if len(x.ids) > 0 {
					lines = append(lines, x.what+" "+strings.Join(x.ids, " "))
				}
			}
			if len(lines) == 0 {
				lines = []string{"stored"}
			}
			losses := planning.Losses(d.b, d.r, then, done.Created, a.lang)
			for _, x := range losses {
				lines = append(lines, x.String(a.lang))
			}
			return result{data: applied{done, losses}, lines: lines, next: "nosquare planned list"}, nil
		})(ctx, args)
	}
}

// panelSides are the panels of the whole building by the sides of its roofs, where there is more than one.
func (a *app) panelSides(o *planning.Overview) []string {
	if o == nil || len(o.Sides) < 2 {
		return nil
	}
	sum := func(panels int, power string, yearly *float64, without int) string {
		text := a.t("%d panels", panels) + ", " + power
		if yearly != nil {
			text += ", " + a.t("about %s kWh a year", planning.Number(a.lang, *yearly, 0))
			if without > 0 {
				text += " (" + a.t("for %d of %d panels: the others have no yield entered", panels-without, panels) + ")"
			}
		}
		return text
	}
	lines := []string{"", a.t("All solar panels:") + " " + sum(o.Panels, o.PowerText(a.lang), o.Yearly, o.WithoutYearly)}
	for _, s := range o.Sides {
		text := "  " + s.Name + ": " + sum(s.Panels, s.PowerText(a.lang), s.Yearly, s.WithoutYearly)
		if s.Share != nil {
			text += ", " + planning.Percent(a.lang, *s.Share) + " %"
		}
		if s.Lost != nil {
			text += ", " + a.t("shade takes %s %% of the direct sun", planning.Percent(a.lang, *s.Lost))
		}
		lines = append(lines, text)
	}
	return lines
}
