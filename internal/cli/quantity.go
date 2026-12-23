package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/quantity"
)

// fittingType turns "socket" or "radiator" into the full type the registry knows.
func fittingType(b *building.Building, name string) (string, error) {
	if strings.Contains(name, ":") {
		return name, nil
	}
	for _, space := range []string{"elec", "net", "hvac", "plumb", "core"} {
		if _, ok := b.Registry.Type(space + ":" + name); ok {
			return space + ":" + name, nil
		}
	}
	return "", fault.New(fault.Usage, "--type", "%q is not a known type, e.g. socket, switch, outlet or radiator", name)
}

func countSetCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	room := flags.String("room", "", "the room, name or id")
	kind := flags.String("type", "", "what, e.g. socket, switch, outlet or radiator")
	count := flags.Int("count", -1, "how many units; 0 removes the entry")
	gangs := flags.Int("gangs", 1, "inserts per frame, e.g. 2 for a double socket")
	id := flags.String("id", "", "change this entry")
	source := flags.String("source", "survey", "survey (counted), plan, photo, statement or assumed")
	note := flags.String("note", "", "a remark")
	return func(ctx context.Context, args []string) (r result, err error) {
		args, dir := split(args)
		store, _, err := a.open(dir)
		if err != nil {
			return result{}, err
		}
		defer func() { err = errors.Join(err, store.Close()) }()
		b, err := building.Load(ctx, store, building.Limits{})
		if err != nil {
			return result{}, err
		}
		if *count < 0 || *kind == "" || *room == "" {
			return result{}, fault.New(fault.Usage, "count set", "--room, --type and --count are needed")
		}
		roomID, _, err := (&where{room: *room}).place(b)
		if err != nil {
			return result{}, err
		}
		entry := building.Fitting{ID: *id, Room: roomID, Count: *count, Source: *source, Note: *note}
		if *gangs != 1 {
			entry.Gangs = *gangs
		}
		if entry.Type, err = fittingType(b, *kind); err != nil {
			return result{}, err
		}
		for _, arg := range args {
			name, text, assigned := strings.Cut(arg, "=")
			if !assigned {
				return result{}, fault.New(fault.Usage, arg, "expected key=value")
			}
			key, err := property.Key(b.Registry, name)
			if err != nil {
				return result{}, err
			}
			value, err := property.Read(b.Registry, key, text)
			if err != nil {
				return result{}, err
			}
			if value != nil {
				if entry.Props == nil {
					entry.Props = map[string]any{}
				}
				entry.Props[key] = value
			}
		}
		written, err := b.SetFittings(ctx, store, []building.Fitting{entry})
		if err != nil {
			return result{}, err
		}
		line := a.t("recorded %s: %d", written[0].ID, written[0].Count)
		if written[0].Count == 0 {
			line = a.t("removed %s", written[0].ID)
		}
		return result{data: struct {
			Entries []building.Fitting `json:"entries"`
		}{written}, lines: []string{line}, next: "nosquare quantities"}, nil
	}
}

func countListCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (r result, err error) {
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		store, _, err := a.open(dir)
		if err != nil {
			return result{}, err
		}
		defer func() { err = errors.Join(err, store.Close()) }()
		b, err := building.Load(ctx, store, building.Limits{})
		if err != nil {
			return result{}, err
		}
		out := result{next: "nosquare count set --room <room> --type <type> --count <n>", data: struct {
			Entries []building.Fitting `json:"entries"`
		}{slices.Concat([]building.Fitting{}, b.Fittings)}}
		for _, f := range b.Fittings {
			t, _ := b.Registry.Type(f.Type)
			line := fmt.Sprintf("%s  %d × %s", f.ID, f.Count, cmp.Or(t.Names[a.lang], t.Names["en"], f.Type))
			if f.Gangs > 1 {
				line += "  " + a.t("%d gangs", f.Gangs)
			}
			for _, p := range b.Registry.Properties() {
				if value, ok := f.Props[p.Key]; ok {
					line += "  " + property.Label(b.Registry, p.Key, a.lang) + ": " + a.value(b.Registry, p.Key, value)
				}
			}
			out.lines = append(out.lines, line+"  ["+property.SourceName(f.Source, a.lang)+"]")
		}
		return out, nil
	}
}

func quantitiesCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	which := selection(flags)
	format := flags.String("format", "text", "text, csv, xlsx or pdf")
	target := flags.String("output", "", "file to write (default: <building>-quantities.<format>)")
	title := flags.String("title", "", "heading of the PDF, e.g. Enquiry: windows")
	project := flags.String("project", "", "line under the heading of the PDF; nothing from the building is added by itself")
	address := flags.String("address", "", "address or sender to print on the PDF")
	var conditions []string
	flags.Func("where", "only what has this property, e.g. glazing=double; may be repeated", func(v string) error {
		conditions = append(conditions, v)
		return nil
	})
	return a.withResult(0, func(_ context.Context, d derived, _ []string) (result, error) {
		if !slices.Contains([]string{"text", "csv", "xlsx", "pdf"}, *format) {
			return result{}, fault.New(fault.Usage, "--format", "has to be text, csv, xlsx or pdf")
		}
		sel := quantity.Selection{Types: strings.FieldsFunc(which.kinds, func(r rune) bool { return r == ',' || r == ' ' })}
		var err error
		if sel.Room, sel.Storey, err = which.place(d.b); err != nil {
			return result{}, err
		}
		for _, condition := range conditions {
			name, text, assigned := strings.Cut(condition, "=")
			if !assigned {
				return result{}, fault.New(fault.Usage, "--where", "expected key=value")
			}
			key, err := property.Key(d.b.Registry, name)
			if err != nil {
				return result{}, err
			}
			value, err := property.Read(d.b.Registry, key, text)
			if err != nil {
				return result{}, err
			}
			sel.Where = append(sel.Where, property.Setting{Key: key, Value: value})
		}
		list, err := quantity.Of(d.b, d.r, sel, a.lang)
		if err != nil {
			return result{}, err
		}
		if *format == "text" && *target == "" {
			return result{data: list, lines: a.quantityLines(list), next: "nosquare quantities --format pdf"}, nil
		}
		var content bytes.Buffer
		switch *format {
		case "xlsx":
			err = list.WriteXLSX(&content)
		case "pdf":
			err = list.WritePDF(&content, quantity.Letter{Title: *title, Project: *project, Address: strings.ReplaceAll(*address, `\n`, "\n"), Date: today()})
		case "csv":
			err = list.WriteCSV(&content)
		default:
			content.WriteString(strings.Join(a.quantityLines(list), "\n") + "\n")
		}
		if err != nil {
			return result{}, err
		}
		file := cmp.Or(*target, filepath.Base(d.root)+"-quantities."+strings.Replace(*format, "text", "txt", 1))
		if err := os.WriteFile(file, content.Bytes(), 0o644); err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		return result{data: struct {
			File  string `json:"file"`
			Lines int    `json:"lines"`
		}{file, len(list.Lines)}, lines: []string{a.t("wrote %s", file)}, next: "check the gaps before you send it"}, nil
	})
}

func (a *app) quantityLines(list *quantity.List) []string {
	out := []string{a.t("Overview")}
	for _, t := range list.Totals {
		line := "  " + t.Heading(a.lang)
		if by := t.ByStorey(a.lang); by != "" {
			line += " (" + by + ")"
		}
		out = append(out, line)
	}
	next := 0
	var group quantity.Group
	kind := ""
	for _, l := range list.Lines {
		if l.Group != group || l.Type != kind {
			group, kind = l.Group, l.Type
			out = append(out, list.Totals[next].Heading(a.lang))
			next++
		}
		parts := []string{l.Name}
		if size := l.SizeText(a.lang); size != "" {
			parts = append(parts, size)
		}
		parts = append(parts, l.Details...)
		out = append(out, fmt.Sprintf("%3s  %8s  %s", strconv.Itoa(l.Number), l.Amount(a.lang), strings.Join(parts, "; ")))
		out = append(out, "               "+l.Where(a.lang)+"  ["+l.From(a.lang)+"]")
	}
	if len(list.Gaps) > 0 {
		out = append(out, a.t("Not recorded"))
		for _, g := range list.Gaps {
			out = append(out, "  "+g.Text)
		}
	}
	return append(out, list.Notes...)
}

// fittings answers a dictated count such as "kitchen: three double sockets"; nil when it is about something else.
func (a *app) fittings(ctx context.Context, args []string) (*result, error) {
	if len(args) < 2 {
		return nil, nil // the rooms are needed
	}
	dir, err := directory(args, 1)
	if err != nil {
		return nil, err
	}
	store, _, err := a.open(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = store.Close() }() // only read
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		return nil, err
	}
	p := quantity.Parse(args[0], b)
	if p == nil {
		return nil, nil
	}
	out := &result{data: struct {
		Fittings *quantity.Proposal `json:"fittings"`
	}{p}}
	if question := p.Ask(a.lang); question != "" {
		out.next = question
		return out, nil
	}
	for _, f := range p.Entries {
		command := fmt.Sprintf("nosquare count set --room %s --type %s --count %d", f.Room, f.Type, f.Count)
		if f.Gangs > 1 {
			command += fmt.Sprintf(" --gangs %d", f.Gangs)
		}
		for key, value := range f.Props {
			command += " " + strings.TrimPrefix(key, "core.") + "=" + property.Text(b.Registry, "", value, "en")
		}
		out.lines = append(out.lines, command)
	}
	out.next = "read this back; after a yes run the commands above"
	return out, nil
}
