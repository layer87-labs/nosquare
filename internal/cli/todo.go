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
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/todo"
)

// entryFlags are the parts of an entry that a person sets.
type entryFlags struct {
	flags                                          *flag.FlagSet
	kind, text, place, who, due, state, answer, by *string
}

func entryParts(flags *flag.FlagSet) entryFlags {
	return entryFlags{flags,
		flags.String("kind", "", "question, contradiction, job or defect"),
		flags.String("text", "", "what it is about"),
		flags.String("place", "", "a room by name or id, the id of anything else, or empty for the whole building"),
		flags.String("who", "", "who clears it"),
		flags.String("due", "", "until when, as YYYY-MM-DD"),
		flags.String("state", "", "open, cleared or dropped"),
		flags.String("answer", "", "what came of it"),
		flags.String("by", "", "who wrote it down"),
	}
}

// apply puts the flags that were given over an entry.
func (f entryFlags) apply(b *building.Building, e *building.Entry) {
	given := map[string]bool{}
	f.flags.Visit(func(x *flag.Flag) { given[x.Name] = true })
	for name, part := range map[string]struct {
		from *string
		to   *string
	}{"kind": {f.kind, &e.Kind}, "text": {f.text, &e.Text}, "who": {f.who, &e.Who}, "due": {f.due, &e.Due},
		"answer": {f.answer, &e.Answer}, "by": {f.by, &e.By}} {
		if given[name] {
			*part.to = strings.TrimSpace(*part.from)
		}
	}
	if given["place"] {
		e.Place = strings.TrimSpace(*f.place)
		if room, _, err := (&where{room: e.Place}).place(b); err == nil && room != "" {
			e.Place = room
		}
	}
	if given["answer"] {
		e.Answered = today()
	}
	if given["state"] {
		e.SetState(strings.TrimSpace(*f.state), today())
	}
}

func todoWrite(a *app, flags *flag.FlagSet, needsID bool) func(context.Context, []string) (result, error) {
	parts := entryParts(flags)
	return func(ctx context.Context, args []string) (r result, err error) {
		var id string
		before := 0
		if needsID {
			before = 1
		}
		if len(args) < before {
			return result{}, fault.New(fault.Usage, "todo set", "the number of the entry is needed")
		}
		dir, err := directory(args, before)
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
		entry := building.Entry{State: "open", Date: today()}
		if needsID {
			id = args[0]
			if _, err := strconv.Atoi(id); err == nil {
				id = "td-" + id
			}
			i := slices.IndexFunc(b.Entries, func(e building.Entry) bool { return e.ID == id })
			if i < 0 {
				return result{}, fault.New(fault.Ref, id, "no such entry")
			}
			entry = b.Entries[i]
		}
		parts.apply(b, &entry)
		entry.Kind = cmp.Or(entry.Kind, "question")
		entry.Changed, entry.ChangedBy, entry.ChangedVia = today(), "", "cli"
		entry, err = b.SetEntry(ctx, store, entry)
		if err != nil {
			return result{}, err
		}
		return result{data: struct {
			Entry building.Entry `json:"entry"`
		}{entry}, lines: []string{a.t("recorded as number %d", entry.Number())}, next: "nosquare todo list"}, nil
	}
}

func todoAddCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	return todoWrite(a, flags, false)
}

func todoSetCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	return todoWrite(a, flags, true)
}

func todoTakeCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	who := flags.String("who", "", "who clears it")
	due := flags.String("due", "", "until when, as YYYY-MM-DD")
	return a.withResult(1, func(ctx context.Context, d derived, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "todo take", "the id of a finding is needed")
		}
		found, err := d.findings(ctx)
		if err != nil {
			return result{}, err
		}
		entry, err := todo.Take(d.b, found, args[0], a.lang)
		if err != nil {
			return result{}, err
		}
		entry.Who, entry.Due, entry.Date = *who, *due, today()
		entry.Changed, entry.ChangedVia = today(), "cli"
		if entry, err = d.b.SetEntry(ctx, d.store, entry); err != nil {
			return result{}, err
		}
		return result{data: struct {
			Entry building.Entry `json:"entry"`
		}{entry}, lines: []string{a.t("recorded as number %d", entry.Number())}, next: "nosquare todo list"}, nil
	})
}

func todoFilter(flags *flag.FlagSet, state string) func(*building.Building) (todo.Filter, error) {
	s := flags.String("state", state, "open, cleared, dropped or all")
	kind := flags.String("kind", "", "question, contradiction, job or defect")
	who := flags.String("who", "", "who clears it")
	room := flags.String("room", "", "only in this room, name or id")
	return func(b *building.Building) (todo.Filter, error) {
		filter := todo.Filter{State: *s, Kind: *kind, Who: *who}
		if filter.State == "all" {
			filter.State = ""
		}
		var err error
		filter.Room, _, err = (&where{room: *room}).place(b)
		return filter, err
	}
}

func (d derived) todo(ctx context.Context, filter todo.Filter) ([]todo.Item, []check.Finding, error) {
	found, err := d.findings(ctx)
	if err != nil {
		return nil, nil, err
	}
	return todo.Of(d.b, d.r, found, filter, d.lang), found, nil
}

func todoListCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	filtered := todoFilter(flags, "open")
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		filter, err := filtered(d.b)
		if err != nil {
			return result{}, err
		}
		items, _, err := d.todo(ctx, filter)
		if err != nil {
			return result{}, err
		}
		out := result{next: "nosquare todo set <number> --state cleared --answer <text>", data: struct {
			Entries []todo.Item `json:"entries"`
		}{items}}
		for _, x := range items {
			head := []string{todo.KindName(x.Kind, a.lang), x.Where, todo.StateName(x.Now, a.lang)}
			if x.Who != "" {
				head = append(head, a.t("for %s", x.Who))
			}
			if x.Due != "" {
				head = append(head, a.t("until %s", x.Due))
			}
			out.lines = append(out.lines, fmt.Sprintf("%3d  %s", x.Number, strings.Join(head, " · ")))
			out.lines = append(out.lines, indented(x.Text)...)
			if x.Answer != "" {
				out.lines = append(out.lines, indented(a.t("Answer")+": "+x.Answer)...)
			}
			if x.Note != "" {
				out.lines = append(out.lines, indented(x.Note)...)
			}
		}
		if len(items) == 0 {
			out.lines = []string{a.t("nothing on the list")}
		}
		return out, nil
	})
}

func todoExportCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	filtered := todoFilter(flags, "open")
	format := flags.String("format", "pdf", "pdf or csv")
	target := flags.String("output", "", "file to write (default: <building>-todo.<format>)")
	title := flags.String("title", "", "heading of the PDF instead of the standard one")
	project := flags.String("project", "", "line under the heading of the PDF; nothing from the building is added by itself")
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		if *format != "pdf" && *format != "csv" {
			return result{}, fault.New(fault.Usage, "--format", "has to be pdf or csv")
		}
		filter, err := filtered(d.b)
		if err != nil {
			return result{}, err
		}
		items, _, err := d.todo(ctx, filter)
		if err != nil {
			return result{}, err
		}
		var content bytes.Buffer
		if *format == "csv" {
			err = todo.WriteCSV(&content, items, a.lang)
		} else {
			err = todo.WritePDF(&content, d.r, d.b, items, todo.Letter{Title: *title, For: filter.Who, Project: *project, Date: today()}, a.lang)
		}
		if err != nil {
			return result{}, err
		}
		file := cmp.Or(*target, filepath.Base(d.root)+"-todo."+*format)
		if err := os.WriteFile(file, content.Bytes(), 0o644); err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		return result{data: struct {
			File    string `json:"file"`
			Entries int    `json:"entries"`
		}{file, len(items)}, lines: []string{a.t("wrote %s", file)}, next: "send it to who has to answer"}, nil
	})
}

// indented keeps the lines of a text that somebody has written.
func indented(text string) []string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = "     " + lines[i]
	}
	return lines
}
