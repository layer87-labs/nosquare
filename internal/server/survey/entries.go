package survey

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/todo"
)

// The to-do list of a building: what people wrote down themselves.

const (
	shownEntries   = 100
	entryBytes     = 200 << 10 // of the entries on one page
	offeredEntries = 50        // findings that a page offers to put on the list
	offeredPeople  = 100
)

// TodoArgs choose entries.
type TodoArgs struct {
	State  string `json:"state,omitempty" jsonschema:"open (default), cleared, dropped or all"`
	Kind   string `json:"kind,omitempty" jsonschema:"question, contradiction, job or defect"`
	Storey string `json:"storey,omitempty" jsonschema:"only this storey, id or name"`
	Room   string `json:"room,omitempty" jsonschema:"only this room, id or name"`
	Who    string `json:"who,omitempty" jsonschema:"only what this person is to clear"`
	Offset int    `json:"offset,omitempty" jsonschema:"continue at next_offset of the last answer"`
}

// ListArgs are those of ToolList, for a page. With a format the result is a file.
type ListArgs struct {
	TodoArgs
	Place  string `json:"place,omitempty"` // id of a storey or of a room, instead of both
	Edit   int    `json:"edit,omitempty"`  // number of an entry to show by itself as well
	Format string `json:"format,omitempty"`
}

// TodoFormats are the files the list can be written to.
var TodoFormats = []string{"pdf", "csv"}

// TodoAnswer is a part of the list.
type TodoAnswer struct {
	Count   int         `json:"count"` // of all that match
	Entries []todo.Item `json:"entries"`
	Offset  int         `json:"next_offset,omitempty"`
}

// ListAnswer is what a page shows.
type ListAnswer struct {
	TodoAnswer
	Storeys  []OutlineStorey `json:"storeys"`
	People   []string        `json:"people"`   // who has something to clear
	Findings []todo.Item     `json:"findings"` // open ones that are not on the list, as the entries they would make
	Edit     *todo.Item      `json:"edit,omitempty"`
}

// EntryArgs write one entry. What is left out stays as it is.
type EntryArgs struct {
	Number  int     `json:"number,omitempty" jsonschema:"the entry to change; leave it out for a new one"`
	Finding string  `json:"finding,omitempty" jsonschema:"only for a new one: id of a finding of check to put on the list; the entry then follows the measurements"`
	Kind    *string `json:"kind,omitempty" jsonschema:"question (default), contradiction, job or defect"`
	Text    *string `json:"text,omitempty" jsonschema:"what it is about, in the words of the person"`
	Place   *string `json:"place,omitempty" jsonschema:"id of the object it is about, or the name of a room; empty: the whole building"`
	Who     *string `json:"who,omitempty" jsonschema:"who is to clear it"`
	Due     *string `json:"due,omitempty" jsonschema:"until when, as YYYY-MM-DD"`
	State   *string `json:"state,omitempty" jsonschema:"open, cleared or dropped; only as the person has said"`
	Answer  *string `json:"answer,omitempty" jsonschema:"what came of it"`
}

func (j *job) entries(now *state, args TodoArgs) ([]todo.Item, error) {
	filter := todo.Filter{State: args.State, Kind: args.Kind, Who: args.Who}
	switch filter.State {
	case "":
		filter.State = "open"
	case "all":
		filter.State = ""
	}
	if filter.State != "" && !slices.Contains(building.EntryStates, filter.State) {
		return nil, fault.New(fault.Usage, "state", "has to be open, cleared or dropped")
	}
	if filter.Kind != "" && !slices.Contains(building.EntryKinds, filter.Kind) {
		return nil, fault.New(fault.Usage, "kind", "has to be question, contradiction, job or defect")
	}
	storey, room, err := placeOf(now.b, args.Storey, args.Room)
	if err != nil {
		return nil, err
	}
	filter.Room = room
	items := todo.Of(now.b, now.result, now.found, filter, j.Input.Tool.Language)
	if storey != "" {
		items = slices.DeleteFunc(items, func(x todo.Item) bool { return x.Storey != storey })
	}
	return items, nil
}

func (j *job) todo(now *state) (*Result, error) {
	var args TodoArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	items, err := j.entries(now, args)
	if err != nil {
		return nil, err
	}
	a := TodoAnswer{Count: len(items)}
	a.Entries, a.Offset = page(items, args.Offset, shownEntries, pageBytes)
	return answered(a)
}

func (j *job) list(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args ListArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	if now.b.Storey(args.Place) != nil {
		args.Storey = args.Place
	} else if args.Place != "" {
		args.Room = args.Place
	}
	items, err := j.entries(now, args.TodoArgs)
	if err != nil {
		return nil, err
	}
	if args.Format != "" {
		return j.entriesFile(now, items, args)
	}
	a := ListAnswer{TodoAnswer: TodoAnswer{Count: len(items)}, People: []string{}}
	a.Entries, a.Offset = page(items, args.Offset, shownEntries, entryBytes)
	if a.Storeys, err = j.storeys(ctx, now); err != nil {
		return nil, err
	}
	for _, x := range todo.Of(now.b, now.result, now.found, todo.Filter{}, t.Language) {
		if x.Who != "" && len(a.People) < offeredPeople && !slices.ContainsFunc(a.People, func(who string) bool { return strings.EqualFold(who, x.Who) }) {
			a.People = append(a.People, x.Who)
		}
		if x.Number == args.Edit {
			a.Edit = &x
		}
	}
	if args.Edit != 0 && a.Edit == nil {
		return nil, fault.New(fault.Ref, "edit", "no such entry")
	}
	slices.Sort(a.People)
	offer := *now.b
	offer.Entries = nil
	for _, f := range now.found {
		if !isOpen(f) || len(offer.Entries) == offeredEntries {
			continue
		}
		if e, err := todo.Take(now.b, now.found, f.ID, t.Language); err == nil { // else it is on the list
			offer.Entries = append(offer.Entries, e)
		}
	}
	a.Findings = todo.Of(&offer, now.result, now.found, todo.Filter{}, t.Language)
	data, err := canon.JSON(a)
	if err != nil {
		return nil, err
	}
	data, err = visibleJSON(data)
	return &Result{Answer: data}, err
}

func (j *job) entriesFile(now *state, items []todo.Item, args ListArgs) (*Result, error) {
	t := j.Input.Tool
	letter := todo.Letter{For: visibleText(args.Who), Project: j.names(now)("", summaryOf(now.b, now.result).Name), Date: t.day()}
	write := map[string]func(io.Writer) error{
		"csv": func(w io.Writer) error { return todo.WriteCSV(w, items, t.Language) },
		"pdf": func(w io.Writer) error {
			return todo.WritePDF(w, now.result, now.b, items, letter, t.Language)
		},
	}[args.Format]
	if write == nil {
		return nil, fault.New(fault.Usage, "format", "no such format; known: %s", strings.Join(TodoFormats, ", "))
	}
	data, err := canon.JSON(items)
	if err != nil {
		return nil, err
	}
	if data, err = visibleJSON(data); err != nil {
		return nil, err
	}
	items = nil
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := write(&out); err != nil {
		return nil, err
	}
	return &Result{Document: out.Bytes(), Answer: json.RawMessage("{}")}, nil
}

// entry writes an entry down or changes one.
func (j *job) entry(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args EntryArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	all := func(s *state) []todo.Item { return todo.Of(s.b, s.result, s.found, todo.Filter{}, t.Language) }
	was := todo.Item{Entry: building.Entry{Kind: "question", State: "open"}, Now: "open"}
	switch {
	case args.Number != 0:
		items := all(now)
		i := slices.IndexFunc(items, func(x todo.Item) bool { return x.Number == args.Number })
		if i < 0 {
			return nil, fault.New(fault.Ref, "number", "no such entry")
		}
		if args.Finding != "" {
			return nil, fault.New(fault.Usage, "finding", "only a new entry can be made of a finding")
		}
		was = items[i]
	case args.Finding != "":
		taken, err := todo.Take(now.b, now.found, args.Finding, t.Language)
		if err != nil {
			return nil, err
		}
		was.Entry = taken
	}
	e := was.Entry
	if args.Number == 0 {
		e.Date, e.By = t.day(), firstRunes(t.By, building.MaxEntryName)
	}
	// A page shows texts without characters that nobody sees. What comes back like that has not been changed.
	set := func(to, given *string) bool {
		if given == nil || strings.TrimSpace(*given) == strings.TrimSpace(visibleText(*to)) {
			return false
		}
		*to = strings.TrimSpace(*given)
		return true
	}
	set(&e.Kind, args.Kind)
	set(&e.Text, args.Text)
	set(&e.Who, args.Who)
	set(&e.Due, args.Due)
	if set(&e.Place, args.Place) && e.Place != "" {
		if _, category := now.b.Kind(e.Place); category == "" {
			if _, room, err := placeOf(now.b, "", e.Place); err == nil {
				e.Place = room
			} else if fault.CodeOf(err) == fault.Usage { // several rooms have this name
				return nil, err
			}
		}
	}
	if set(&e.Answer, args.Answer) {
		e.Answered = t.day()
	}
	if args.State != nil && *args.State != was.Now {
		e.SetState(*args.State, t.day())
	}
	if args.Number != 0 && e == was.Entry {
		return j.changedTo(now, now, Change{Entry: &was})
	}
	memory := storage.NewMemory(now.files)
	e, err := now.b.SetEntry(ctx, memory, e)
	if err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.open(ctx, files)
	if err != nil {
		return nil, err
	}
	items := all(after)
	i := slices.IndexFunc(items, func(x todo.Item) bool { return x.ID == e.ID })
	return j.changedTo(now, after, Change{Entry: &items[i]})
}

func firstRunes(text string, runes int) string {
	if r := []rune(text); len(r) > runes {
		return string(r[:runes])
	}
	return text
}
