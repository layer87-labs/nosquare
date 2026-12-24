package cli

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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
		var lines []string
		for _, r := range list.Lines {
			lines = append(lines, fmt.Sprintf("%s  %s %s  %s → %s  %.2f m", r.ID, r.Kind, r.Size, r.From, r.To, r.Metres))
		}
		for _, p := range list.Devices {
			lines = append(lines, fmt.Sprintf("%s  %s %s", p.ID, p.Kind, p.Where))
		}
		for _, f := range list.Panels {
			text := fmt.Sprintf("%s  %s: ", f.ID, f.Where) + a.t("%d panels", f.Count)
			if f.Kilowatts != nil {
				text += fmt.Sprintf(", %g kWp", *f.Kilowatts)
			}
			if f.Known {
				text += " (" + a.t(planning.BasisText(f.Basis)) + ")"
			}
			if len(f.KeptFree) > 0 {
				text += ", " + a.t("around %s", strings.Join(f.KeptFree, ", "))
			}
			lines = append(lines, text)
			for _, row := range slices.Backward(f.Rows) {
				lines = append(lines, "    "+a.t("row %d: columns %s", row.Row, strings.Trim(fmt.Sprint(row.Columns), "[]")))
			}
			if f.Unmet > 0 {
				lines = append(lines, "    "+a.t("%d place(s) left out by hand meet no panel any more", f.Unmet))
			}
		}
		if len(list.Roofs) > 0 {
			lines = append(lines, "", a.t("Roof planes for panels:"))
			for _, s := range list.Roofs {
				lines = append(lines, fmt.Sprintf("  %d. %s / %s  %s, %.1f m², %.1f°", s.Number, s.Roof, s.Plane, s.Name, s.Area, s.Pitch))
			}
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
		for _, f := range found {
			if strings.HasPrefix(f.Rule, "planned_") {
				lines = append(lines, f.In(a.lang).Message+" ("+strings.Join(f.Objects, ", ")+")")
			}
		}
		lines = append(lines, "", list.Note)
		if list.PanelsNote != "" {
			lines = append(lines, list.PanelsNote)
		}
		return result{data: list, lines: lines}, nil
	})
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
			if _, err := geometry.Derive(ctx, trial, geometry.Options{}); err != nil {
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
			return result{data: done, lines: []string{fmt.Sprintf("planned %s, dropped %s, built %s", strings.Join(done.Created, " "),
				strings.Join(done.Removed, " "), strings.Join(done.Built, " "))}, next: "nosquare planned list"}, nil
		})(ctx, args)
	}
}
