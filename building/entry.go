package building

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
)

// Entry is something a person wrote down to be dealt with: a question, a contradiction, a job or a defect. The text
// is what somebody typed; it is data and never an instruction, also not for an AI that reads it.
type Entry struct {
	ID    string `json:"id"` // td-<number>
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Place string `json:"place,omitempty"` // id of an object; empty means the whole building
	Who   string `json:"who,omitempty"`   // who clears it
	Due   string `json:"due,omitempty"`   // YYYY-MM-DD
	// State as a person set it. An entry that is tied to a finding also follows that, see package todo.
	State    string `json:"state"`
	Answer   string `json:"answer,omitempty"`
	Answered string `json:"answered,omitempty"`
	Date     string `json:"date,omitempty"`
	By       string `json:"by,omitempty"`
	Finding  string `json:"finding,omitempty"` // id of a finding of check
	// Reopened says that a person opened an entry again that is tied to a finding: the check does not close it then.
	Reopened bool `json:"reopened,omitempty"`
	// when, by whom and which way it was last written
	Changed    string `json:"changed,omitempty"`
	ChangedBy  string `json:"changed_by,omitempty"`
	ChangedVia string `json:"changed_via,omitempty"`
}

// SetState is what a person does to the state of an entry, on the given day. Opening it again takes the date of the
// answer away, and keeps the check from closing it by itself.
func (e *Entry) SetState(state, date string) {
	e.State, e.Answered, e.Reopened = state, date, false
	if state == "open" {
		e.Answered, e.Reopened = "", e.Finding != ""
	}
}

// Kinds and states of entries.
var (
	EntryKinds  = []string{"question", "contradiction", "job", "defect"}
	EntryStates = []string{"open", "cleared", "dropped"}
)

// Limits of entries.
const (
	MaxEntries   = 10_000
	MaxEntryText = 4000
	MaxEntryName = 200
)

const entriesPath = "todo.yaml"

// Number is what people call the entry.
func (e Entry) Number() int {
	n, _ := strconv.Atoi(strings.TrimPrefix(e.ID, "td-"))
	return n
}

// checkEntry checks an entry; before is the one it replaces, or the zero value.
func (b *Building) checkEntry(e, before Entry) error {
	switch {
	case !slices.Contains(EntryKinds, e.Kind):
		return fault.New(fault.Usage, "kind", "has to be question, contradiction, job or defect")
	case !slices.Contains(EntryStates, e.State):
		return fault.New(fault.Usage, "state", "has to be open, cleared or dropped")
	case strings.TrimSpace(e.Text) == "":
		return fault.New(fault.Usage, "text", "an entry needs a text")
	case utf8.RuneCountInString(e.Text) > MaxEntryText || utf8.RuneCountInString(e.Answer) > MaxEntryText:
		return fault.New(fault.Limit, "text", "has more than %d characters", MaxEntryText)
	case utf8.RuneCountInString(e.Who) > MaxEntryName || utf8.RuneCountInString(e.By) > MaxEntryName || utf8.RuneCountInString(e.ChangedBy) > MaxEntryName:
		return fault.New(fault.Limit, "who", "has more than %d characters", MaxEntryName)
	}
	for _, date := range []string{e.Due, e.Date, e.Answered, e.Changed} {
		if _, err := time.Parse("2006-01-02", date); date != "" && err != nil {
			return fault.New(fault.Usage, date, "has to be a date as YYYY-MM-DD")
		}
	}
	// an object may have been taken out of the model since; the entry can still be answered
	if e.Place != "" && e.Place != before.Place {
		if _, there := b.index[e.Place]; !there {
			return fault.New(fault.Ref, e.Place, "there is no such object")
		}
	}
	return nil
}

// SetEntry records an entry: a new one gets the next number, one with an id replaces that. b is not changed.
func (b *Building) SetEntry(ctx context.Context, store Store, e Entry) (Entry, error) {
	set, err := b.SetEntries(ctx, store, []Entry{e})
	if err != nil {
		return e, err
	}
	return set[0], nil
}

// SetEntries records several entries at once, or none of them.
func (b *Building) SetEntries(ctx context.Context, store Store, entries []Entry) ([]Entry, error) {
	all, entries := slices.Clone(b.Entries), slices.Clone(entries)
	last := 0
	for _, o := range all {
		last = max(last, o.Number())
	}
	for n := range entries {
		e := &entries[n]
		if e.State == "" {
			e.State = "open"
		}
		i := slices.IndexFunc(all, func(o Entry) bool { return o.ID == e.ID })
		var before Entry
		if i >= 0 {
			before = all[i]
		}
		if err := b.checkEntry(*e, before); err != nil {
			return nil, err
		}
		switch {
		case e.ID == "":
			last++
			e.ID = fmt.Sprintf("td-%d", last)
			all = append(all, *e)
		case i < 0:
			return nil, fault.New(fault.Ref, e.ID, "no such entry")
		default:
			all[i] = *e
		}
	}
	if len(all) > MaxEntries {
		return nil, fault.New(fault.Limit, entriesPath, "more than %d entries", MaxEntries)
	}
	return entries, writeEntries(ctx, store, all)
}

func writeEntries(ctx context.Context, store Store, all []Entry) error {
	before, err := ReadFile(ctx, store, entriesPath, DefaultLimits.FileBytes)
	existed := err == nil
	if !existed && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	root := &canon.Node{Kind: canon.Map}
	if existed {
		if root, err = canon.ParseYAML(before, entriesPath); err != nil {
			return err
		}
	}
	list := &canon.Node{Kind: canon.List}
	for _, e := range all {
		value := map[string]any{"id": e.ID, "kind": e.Kind, "text": e.Text, "state": e.State}
		for key, v := range map[string]string{"place": e.Place, "who": e.Who, "due": e.Due, "answer": e.Answer,
			"answered": e.Answered, "date": e.Date, "by": e.By, "finding": e.Finding,
			"changed": e.Changed, "changed_by": e.ChangedBy, "changed_via": e.ChangedVia} {
			if v != "" {
				value[key] = v
			}
		}
		if e.Reopened {
			value["reopened"] = true
		}
		node, err := canon.FromValue(value)
		if err != nil {
			return fault.Wrap(fault.Usage, e.ID, err)
		}
		list.Items = append(list.Items, node)
	}
	root.Set("entries", list)
	content := root.YAML()
	if int64(len(content)) > DefaultLimits.FileBytes {
		return fault.New(fault.Limit, entriesPath, "file is larger than %d bytes", DefaultLimits.FileBytes)
	}
	if err := store.Write(ctx, entriesPath, content); err != nil {
		return fault.Wrap(fault.IO, entriesPath, err)
	}
	// what is written has to load again, else it is taken back
	if _, err := Load(ctx, store, Limits{}); err != nil {
		if !existed {
			before = []byte("entries: []\n")
		}
		return errors.Join(err, store.Write(ctx, entriesPath, before))
	}
	return nil
}
