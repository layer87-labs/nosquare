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
	entriesAtOnce  = 50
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
	// Reported were dropped although the check still reports them. They are named along with the open ones.
	Reported []todo.Item `json:"dropped_but_still_reported,omitempty"`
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

	New []NewEntry `json:"new,omitempty" jsonschema:"several new entries at once, up to 50, stored as one version; then leave out all the other fields"`
}

// NewEntry is one of several new entries.
type NewEntry struct {
	Finding string `json:"finding,omitempty" jsonschema:"id of a finding of check to put on the list"`
	Kind    string `json:"kind,omitempty" jsonschema:"question (default), contradiction, job or defect"`
	Text    string `json:"text,omitempty" jsonschema:"what it is about, in the words of the person; for a finding its own words are the default"`
	Place   string `json:"place,omitempty" jsonschema:"id of the object it is about, or the name of a room; empty: the whole building"`
	Who     string `json:"who,omitempty" jsonschema:"who is to clear it"`
	Due     string `json:"due,omitempty" jsonschema:"until when, as YYYY-MM-DD"`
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
	if a.Reported, err = j.reported(now, args); err != nil {
		return nil, err
	}
	return answeredWith(a, visibleJSON) // whole texts: what is read here may come back with a change
}

// reported are entries that somebody has dropped although the check still names them.
func (j *job) reported(now *state, args TodoArgs) ([]todo.Item, error) {
	if args.State != "" && args.State != "open" || args.Offset != 0 {
		return nil, nil
	}
	args.State = "dropped"
	items, err := j.entries(now, args)
	items = slices.DeleteFunc(items, func(x todo.Item) bool { return !x.Reported })
	items, _ = page(items, 0, offeredEntries, pageBytes/2)
	return items, err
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
	if a.Reported, err = j.reported(now, args.TodoArgs); err != nil {
		return nil, err
	}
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
	take := todo.Taker(now.b, now.found)
	for _, f := range now.found {
		if !isOpen(f) || len(offer.Entries) == offeredEntries {
			continue
		}
		if e, err := take(f.ID, t.Language); err == nil { // else it is on the list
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

// entry writes entries down or changes one.
func (j *job) entry(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args EntryArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	if len(args.New) > 0 {
		return j.newEntries(ctx, now, args)
	}
	was := todo.Item{Entry: building.Entry{Kind: "question", State: "open"}, Now: "open"}
	switch {
	case args.Number != 0:
		items := j.items(now)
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
	e, err := j.written(now, was, args)
	if err != nil {
		return nil, err
	}
	if args.Number != 0 && e == was.Entry {
		return j.changedTo(ctx, now, now, Change{Entry: &was})
	}
	after, _, err := j.setEntries(ctx, now, []building.Entry{e})
	if err != nil {
		return nil, err
	}
	items := j.items(after)
	i := len(items) - 1 // a new one has the highest number
	if args.Number != 0 {
		i = slices.IndexFunc(items, func(x todo.Item) bool { return x.Number == args.Number })
	}
	c := Change{Entry: &items[i]}
	if args.Number != 0 {
		c.EntryBefore = &was
	}
	// what somebody wrote down changes only when a person agrees, and nothing new begins as done
	c.NeedsConfirm = (args.Number != 0 || e.State != "open") && !t.Confirmed
	return j.changedTo(ctx, now, after, c)
}

func (j *job) newEntries(ctx context.Context, now *state, args EntryArgs) (*Result, error) {
	t := j.Input.Tool
	if args.Number != 0 || args.Finding != "" || args.Kind != nil || args.Text != nil || args.Place != nil || args.Who != nil ||
		args.Due != nil || args.State != nil || args.Answer != nil {
		return nil, fault.New(fault.Usage, "new", "with new, leave out all other fields")
	}
	if len(args.New) > entriesAtOnce {
		return nil, fault.New(fault.Limit, "new", "more than %d entries", entriesAtOnce)
	}
	given := func(text string) *string {
		if text == "" {
			return nil
		}
		return &text
	}
	var entries []building.Entry
	for _, n := range args.New {
		was := todo.Item{Entry: building.Entry{Kind: "question", State: "open"}, Now: "open"}
		if n.Finding != "" {
			taken, err := todo.Take(now.b, now.found, n.Finding, t.Language)
			if err != nil {
				return nil, err
			}
			if slices.ContainsFunc(entries, func(e building.Entry) bool { return e.Finding == taken.Finding }) {
				return nil, fault.New(fault.Exists, n.Finding, "is already on the list")
			}
			was.Entry = taken
		}
		e, err := j.written(now, was, EntryArgs{Kind: given(n.Kind), Text: given(n.Text), Place: given(n.Place), Who: given(n.Who), Due: given(n.Due)})
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	after, set, err := j.setEntries(ctx, now, entries)
	if err != nil {
		return nil, err
	}
	c := Change{}
	for _, e := range set {
		c.Entries = append(c.Entries, e.Number())
	}
	return j.changedTo(ctx, now, after, c)
}

// items is the whole list.
func (j *job) items(s *state) []todo.Item {
	return todo.Of(s.b, s.result, s.found, todo.Filter{}, j.Input.Tool.Language)
}

// written puts what is given into an entry. It returns the same entry when that changes nothing.
func (j *job) written(now *state, was todo.Item, args EntryArgs) (building.Entry, error) {
	t := j.Input.Tool
	e := was.Entry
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
		if room, part, _ := strings.Cut(e.Place, "/"); part != "" { // the floor or ceiling as heat_loss names it lies in the room
			if _, _, surface := now.surfaceOf(room, part); surface != nil {
				e.Place = room
			}
		}
		if _, category := now.b.Kind(e.Place); category == "" {
			if _, room, err := placeOf(now.b, "", e.Place); err == nil {
				e.Place = room
			} else if fault.CodeOf(err) == fault.Usage { // several rooms have this name
				return e, err
			}
		}
	}
	if set(&e.Answer, args.Answer) {
		e.Answered = t.day()
	}
	if args.State != nil && *args.State != was.Now {
		e.SetState(*args.State, t.day())
		if was.Reported { // taken up again, it follows the check as before
			e.Reopened = false
		}
	}
	if e.ID != "" && e == was.Entry {
		return e, nil
	}
	e.Changed, e.ChangedBy, e.ChangedVia = t.day(), firstRunes(t.By, building.MaxEntryName), t.Via
	if e.ID == "" {
		e.Date, e.By = e.Changed, e.ChangedBy
	}
	return e, nil
}

func (j *job) setEntries(ctx context.Context, now *state, entries []building.Entry) (after *state, set []building.Entry, err error) {
	memory := storage.NewMemory(now.files)
	if set, err = now.b.SetEntries(ctx, memory, entries); err != nil {
		return nil, nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, nil, err
	}
	after, err = j.replace(ctx, now, files)
	return after, set, err
}

func firstRunes(text string, runes int) string {
	if r := []rune(text); len(r) > runes {
		return string(r[:runes])
	}
	return text
}
