package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/registry"
)

// split separates a building directory at the end from the other arguments.
func split(args []string) (rest []string, dir string) {
	if n := len(args); n > 0 && !strings.Contains(args[n-1], "=") {
		if info, err := os.Stat(args[n-1]); err == nil && info.IsDir() {
			return args[:n-1], args[n-1]
		}
	}
	return args, "."
}

func sources(flags *flag.FlagSet, standard string) *property.Origin {
	from := &property.Origin{}
	flags.StringVar(&from.Source, "source", standard, "survey (measured), plan, photo, statement or assumption")
	flags.StringVar(&from.By, "by", "", "who said or measured it")
	flags.StringVar(&from.Date, "date", today(), "when, as YYYY-MM-DD")
	return from
}

// where selects objects by type, room and storey.
type where struct{ kinds, room, storey string }

func selection(flags *flag.FlagSet) *where {
	w := &where{}
	flags.StringVar(&w.kinds, "type", "", "only these types or categories, e.g. window,door or core:stair")
	flags.StringVar(&w.room, "room", "", "only in this room, name or id")
	flags.StringVar(&w.storey, "storey", "", "only in this storey, name or id")
	return w
}

func (w *where) list() []string {
	var kinds []string
	for _, k := range strings.FieldsFunc(w.kinds, func(r rune) bool { return r == ',' || r == ' ' }) {
		if !strings.Contains(k, ":") && !slices.Contains([]string{"room", "wall", "opening", "element", "node", "segment"}, k) {
			k = "core:" + k
		}
		kinds = append(kinds, k)
	}
	return kinds
}

// place turns the names of --room and --storey into ids; both may be given by id or name in any language.
func (w *where) place(b *building.Building) (room, storey string, err error) {
	is := func(id, wanted string, n building.Named) bool {
		if id == wanted || n.Name != nil && strings.EqualFold(*n.Name, wanted) {
			return true
		}
		for _, name := range n.Names {
			if strings.EqualFold(name, wanted) {
				return true
			}
		}
		return false
	}
	for _, s := range b.Storeys {
		if w.storey != "" && is(s.ID, w.storey, s.Named) {
			storey = s.ID
		}
		for _, r := range s.Rooms {
			if w.room != "" && is(r.ID, w.room, r.Named) {
				room = r.ID
			}
		}
	}
	if w.room != "" && room == "" {
		return "", "", fault.New(fault.Ref, "--room", "there is no room %q", w.room)
	}
	if w.storey != "" && storey == "" {
		return "", "", fault.New(fault.Ref, "--storey", "there is no storey %q", w.storey)
	}
	return room, storey, nil
}

func (w *where) objects(b *building.Building) ([]property.Object, error) {
	room, storey, err := w.place(b)
	if err != nil {
		return nil, err
	}
	kinds := w.list()
	return slices.DeleteFunc(property.Objects(b), func(o property.Object) bool {
		return len(kinds) > 0 && !slices.Contains(kinds, o.Kind) && !slices.Contains(kinds, o.Category) ||
			room != "" && !slices.Contains(o.Rooms, room) || storey != "" && o.Storey != storey
	}), nil
}

func propSetCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	from, which := sources(flags, "statement"), selection(flags)
	session := flags.String("session", "", "default: <date>-properties")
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
		var targets []string
		var values []property.Setting
		for _, arg := range args {
			name, text, assigned := strings.Cut(arg, "=")
			if !assigned {
				targets = append(targets, arg)
				continue
			}
			key, err := property.Key(b.Registry, name)
			if err != nil {
				return result{}, err
			}
			value, err := property.Read(b.Registry, key, text)
			if err != nil {
				return result{}, err
			}
			values = append(values, property.Setting{Key: key, Value: value})
		}
		if len(targets) == 0 && *which != (where{}) {
			found, err := which.objects(b)
			if err != nil {
				return result{}, err
			}
			for _, o := range found {
				targets = append(targets, o.ID)
			}
		}
		if len(targets) == 0 || len(values) == 0 {
			return result{}, fault.New(fault.Usage, "prop set", "name the objects, by id or with --type and --room, and the values, e.g. glazing=triple")
		}
		var settings []property.Setting
		for _, id := range targets {
			for _, v := range values {
				settings = append(settings, property.Setting{Target: id, Key: v.Key, Value: v.Value})
			}
		}
		for _, s := range settings {
			if day, _ := s.Value.(string); s.Key == geometry.StepsSince && day != "" {
				derived, err := geometry.Derive(ctx, b, geometry.Options{})
				if err == nil {
					err = plot.CheckSince(b, derived.Geometry, s.Target, day, today())
				}
				if err != nil {
					return result{}, err
				}
			}
		}
		rows, err := property.Rows(b, settings, *from)
		if err != nil {
			return result{}, err
		}
		if len(rows) > 0 {
			_, err = b.Add(ctx, store, cmp.Or(*session, from.Date+"-properties"), rows, building.AddOptions{Confirmed: true})
			if err != nil {
				return result{}, err
			}
		}
		out := result{next: "nosquare derive", data: struct {
			Objects []string `json:"objects"`
			Added   int      `json:"added"`
		}{targets, len(rows)}}
		for _, v := range values {
			out.lines = append(out.lines, property.Label(b.Registry, v.Key, a.lang)+": "+a.value(b.Registry, v.Key, v.Value))
		}
		out.lines = append(out.lines, a.t("recorded for %d object(s), %d value(s) are new", len(targets), len(rows)))
		return out, nil
	}
}

// value is a property as people read it.
func (a *app) value(r *registry.Registry, key string, value any) string {
	if value == nil {
		return a.t("not recorded")
	}
	text := property.Text(r, key, value, a.lang)
	if p, _ := r.Property(key); p.Unit != "" {
		text += " " + p.Unit
	}
	return text
}

func propListCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	which := selection(flags)
	known := flags.Bool("known", false, "list the known properties and their choices instead")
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
		if *known {
			return a.knownProperties(b, which.list()), nil
		}
		objects, err := which.objects(b)
		if err != nil {
			return result{}, err
		}
		type entry struct {
			Target string  `json:"target"`
			Key    string  `json:"key"`
			Value  any     `json:"value"`
			Source *string `json:"source"`
			Known  bool    `json:"known"`
		}
		entries := []entry{}
		out := result{next: "nosquare prop set <id> <key>=<value>"}
		for _, o := range objects {
			if len(args) > 0 && !slices.Contains(args, o.ID) {
				continue
			}
			var keys []string
			for _, p := range b.Registry.Properties() {
				if _, there := o.Props[p.Key]; there || len(args) > 0 && p.Fits(o.Kind, o.Category) {
					keys = append(keys, p.Key)
				}
			}
			for _, key := range property.Used(b.Registry, []property.Object{o}) {
				if !slices.Contains(keys, key) {
					keys = append(keys, key)
				}
			}
			for _, key := range keys {
				e := entry{Target: o.ID, Key: key, Value: o.Props[key]}
				if text, ok := e.Value.(string); ok && property.Said(text) == "" {
					e.Value = nil // nobody can read it
				}
				_, e.Known = b.Registry.Property(key)
				line := o.ID + "  " + property.Label(b.Registry, key, a.lang) + ": " + a.value(b.Registry, key, e.Value)
				if e.Value != nil {
					source := b.PropertySources[o.ID][key]
					if source != "" {
						e.Source = &source
					}
					line += "  [" + property.SourceName(source, a.lang) + "]"
				}
				if !e.Known && !strings.HasPrefix(key, "core.") {
					line += "  " + a.t("(own)")
				}
				entries, out.lines = append(entries, e), append(out.lines, line)
			}
		}
		out.data = struct {
			Properties []entry `json:"properties"`
		}{entries}
		return out, nil
	}
}

func (a *app) knownProperties(b *building.Building, kinds []string) result {
	out := result{next: "nosquare prop set <id> <key>=<value>"}
	list := []registry.Property{}
	for _, p := range b.Registry.Properties() {
		if len(kinds) > 0 && !slices.ContainsFunc(kinds, func(k string) bool { return p.Fits(k, "opening") || p.Fits(k, "element") }) {
			continue
		}
		list = append(list, p)
		var values []string
		for _, c := range p.Choices {
			values = append(values, c.Value+" ("+property.Text(b.Registry, p.Key, c.Value, a.lang)+")")
		}
		what := strings.Join(values, ", ")
		if p.Kind != "choice" {
			what = strings.TrimSuffix(strings.TrimSpace(a.t(p.Kind)+" "+p.Unit)+": "+what, ": ")
		}
		out.lines = append(out.lines, strings.TrimPrefix(p.Key, "core.")+"  "+property.Label(b.Registry, p.Key, a.lang)+"  "+what)
	}
	out.data = struct {
		Known []registry.Property `json:"known"`
	}{list}
	return out
}

func exportCSVCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	target := flags.String("output", "", "file to write (default: <building>.csv in the current directory)")
	kinds := flags.String("type", "", "only these types or categories, e.g. window,door; default: everything with a property")
	return a.withResult(0, func(_ context.Context, d derived, _ []string) (result, error) {
		var table bytes.Buffer
		n, err := property.WriteCSV(&table, d.b, d.r.Geometry, (&where{kinds: *kinds}).list(), a.lang)
		if err != nil {
			return result{}, err
		}
		file := cmp.Or(*target, filepath.Base(d.root)+".csv")
		if err := os.WriteFile(file, table.Bytes(), 0o644); err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		return result{data: struct {
			File string `json:"file"`
			Rows int    `json:"rows"`
		}{file, n}, lines: []string{a.t("wrote %s", file), a.t("%d rows", n)}, next: "open it in a spreadsheet"}, nil
	})
}

// properties answers a dictated sentence about properties; nil when it is about something else.
func (a *app) properties(ctx context.Context, args []string) (*result, error) {
	var b *building.Building
	if len(args) > 1 {
		dir, err := directory(args, 1)
		if err != nil {
			return nil, err
		}
		store, _, err := a.open(dir)
		if err != nil {
			return nil, err
		}
		defer func() { _ = store.Close() }() // only read
		if b, err = building.Load(ctx, store, building.Limits{}); err != nil {
			return nil, err
		}
	}
	r, err := registry.New()
	if err != nil {
		return nil, err
	}
	if b != nil {
		r = b.Registry
	}
	p := property.Parse(args[0], r, b)
	if p == nil {
		return nil, nil
	}
	out := &result{data: struct {
		Properties *property.Proposal `json:"properties"`
	}{p}}
	command := "nosquare prop set " + strings.Join(p.Targets, " ")
	for _, v := range p.Values {
		out.lines = append(out.lines, property.Label(r, v.Key, a.lang)+": "+a.value(r, v.Key, v.Value))
		text := property.Text(r, "", v.Value, "en")
		if strings.ContainsAny(text, " '\"") {
			text = strconv.Quote(text)
		}
		command += " " + strings.TrimPrefix(v.Key, "core.") + "=" + text
	}
	if len(p.Targets) > 0 {
		out.lines = append(out.lines, a.t("for %d object(s): %s", len(p.Targets), strings.Join(p.Targets, ", ")))
	}
	switch {
	case b == nil:
		out.next = "give the building directory to find the objects"
	case p.Question != "":
		p.Question = p.Ask(a.lang)
		out.next = p.Question
	default:
		out.lines = append(out.lines, command)
		out.next = "read this back; after a yes run the command above"
	}
	return out, nil
}
