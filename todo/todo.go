// Package todo is the list of what people want to deal with about a building: what they entered, with the place of each
// entry and the state it has now. An entry taken over from a finding of check follows the measurements.
package todo

import (
	"cmp"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// Item is an entry as it stands today.
type Item struct {
	building.Entry
	Number int `json:"number"`
	// Now is the state that counts: the one a person set, unless a finding says otherwise.
	Now string `json:"now"`
	// Note says why Now differs from State.
	Note string `json:"note,omitempty"`
	// Reported says that an entry was dropped although the check still reports its finding.
	Reported bool   `json:"still_reported,omitempty"`
	Room     string `json:"room,omitempty"` // id
	Storey   string `json:"storey,omitempty"`
	Where    string `json:"where"` // as people read it
}

// Filter limits a list; empty fields take everything.
type Filter struct {
	State, Kind, Who, Room string
}

// Of returns the entries with their state today, by number. findings are those of check for the same building.
func Of(b *building.Building, g *geometry.Result, findings []check.Finding, filter Filter, lang string) []Item {
	p := places(g)
	tie := check.Ties(b, findings)
	result := []Item{}
	for _, e := range b.Entries {
		item := Item{Entry: e, Number: e.Number(), Now: e.State}
		open := false
		if e.Finding != "" {
			i := tie(e.Finding)
			open = i >= 0 && findings[i].Status == check.Open
		}
		// a dropped entry stays dropped, with a word about it; else the measurements decide
		switch {
		case e.Finding == "":
		case e.State == "dropped":
			if item.Reported = open; item.Reported {
				item.Note = i18n.T(lang, "the check still reports it")
			}
		case open && e.State == "cleared" && check.IsOpenQuestion(e.Finding):
			// whoever answers a question of a drawing settles it; the check only repeats it
		case open && e.State == "cleared":
			item.Now, item.Note = "open", i18n.T(lang, "the check still reports it")
		case !open && e.State == "open" && !e.Reopened:
			item.Now, item.Note = "cleared", i18n.T(lang, "the check no longer reports it")
		}
		item.Room, item.Storey = p.room[e.Place], p.storey[e.Place]
		item.Where = p.name(b, e.Place, lang)
		if filter.State != "" && item.Now != filter.State || filter.Kind != "" && e.Kind != filter.Kind ||
			filter.Who != "" && !strings.EqualFold(e.Who, filter.Who) || filter.Room != "" && item.Room != filter.Room {
			continue
		}
		result = append(result, item)
	}
	slices.SortStableFunc(result, func(a, b Item) int { return cmp.Compare(a.Number, b.Number) })
	return result
}

// Take makes an entry of a finding, in the words of the finding. It stays tied to it.
func Take(b *building.Building, findings []check.Finding, id, lang string) (building.Entry, error) {
	return Taker(b, findings)(id, lang)
}

// Taker is Take for several findings of one state.
func Taker(b *building.Building, findings []check.Finding) func(id, lang string) (building.Entry, error) {
	tie, listed := check.Ties(b, findings), map[int]bool{}
	for _, e := range b.Entries {
		if e.Finding != "" {
			listed[tie(e.Finding)] = true
		}
	}
	return func(id, lang string) (building.Entry, error) {
		i := tie(id)
		if i < 0 {
			return building.Entry{}, fault.New(fault.Ref, id, "no such finding; nosquare check lists them")
		}
		if listed[i] {
			return building.Entry{}, fault.New(fault.Exists, id, "is already on the list")
		}
		return written(b, findings[i].In(lang)), nil
	}
}

func written(b *building.Building, f check.Finding) building.Entry {
	e := building.Entry{Kind: "question", Text: f.Message, State: "open", Finding: f.ID}
	if f.Class == check.Contradiction {
		e.Kind = "contradiction"
	}
	for _, object := range f.Objects {
		if _, ok := b.Props(object); ok {
			e.Place = object
			break
		}
	}
	return e
}

// KindName and StateName are the words of the list.
func KindName(kind, lang string) string {
	switch kind {
	case "question":
		return i18n.T(lang, "Question")
	case "contradiction":
		return i18n.T(lang, "Contradiction")
	case "job":
		return i18n.T(lang, "Job")
	case "defect":
		return i18n.T(lang, "Defect")
	}
	return kind
}

// StateName is the word for a state.
func StateName(state, lang string) string {
	switch state {
	case "open":
		return i18n.T(lang, "open")
	case "cleared":
		return i18n.T(lang, "cleared")
	case "dropped":
		return i18n.T(lang, "dropped")
	}
	return state
}
