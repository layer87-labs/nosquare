package survey

// Puts dictated values on the items of a building: what a person reads back before anything is written.

import (
	"slices"
	"strconv"
	"strings"
)

// FindRoom returns the room whose name was said; nil when none or several equally well.
func (c *Catalogue) FindRoom(words []string) *Room {
	spoken := " " + strings.Join(words, " ") + " "
	longest, hits := 0, map[string]*Room{}
	for _, r := range c.Rooms() {
		for _, name := range []string{strings.ToLower(r.Name), strings.ReplaceAll(strings.TrimPrefix(r.ID, "r-"), "-", " "), r.ID} {
			if !strings.Contains(spoken, " "+name+" ") || len(name) < longest {
				continue
			}
			if len(name) > longest {
				longest, hits = len(name), map[string]*Room{}
			}
			hits[r.ID] = r
		}
	}
	if len(hits) != 1 {
		return nil
	}
	for _, r := range hits {
		return r
	}
	return nil
}

// Entry is one value to import: the text of a field, and what differs from what the field asks for.
type Entry struct {
	Value     string `json:"value"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"` // a point, a mark, or `wall:<mark>-<mark>`
	Qualifier string `json:"qualifier,omitempty"`
	Assumed   bool   `json:"assumed,omitempty"`
	Replaces  string `json:"replaces,omitempty"`
}

// Assignment is a value that found its item.
type Assignment struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	Heard string   `json:"heard"`
	Value *float64 `json:"value_mm"`
	Note  string   `json:"note,omitempty"`
}

// Undecided is a value somebody has to decide about.
type Undecided struct {
	Key        string      `json:"key,omitempty"`
	Label      string      `json:"label,omitempty"`
	Heard      string      `json:"heard"`
	Candidates []Candidate `json:"candidates,omitempty"`
	Value      *float64    `json:"value_mm,omitempty"`
	Note       string      `json:"note,omitempty"`
}

// Proposal is what the dictation means. Values can be given to Import as they are, once a person has agreed.
type Proposal struct {
	Room        string           `json:"room,omitempty"`
	Assignments []Assignment     `json:"assignments"`
	Ambiguous   []Undecided      `json:"ambiguous"`
	Unassigned  []Undecided      `json:"unassigned"`
	Values      map[string]Entry `json:"values"`
}

type assigner struct {
	c      *Catalogue
	room   *Room
	fields map[string]string // number on the sheet -> name
	used   map[string]bool
}

func (a *assigner) next(groups ...string) *Item {
	if a.room == nil {
		return nil
	}
	for _, group := range groups {
		for _, i := range a.room.Items {
			if i.Group == group && !a.used[i.Key] {
				return i
			}
		}
	}
	return nil
}

func (a *assigner) between(ref string) *Item {
	if a.room == nil {
		return nil
	}
	wanted := strings.Split(strings.ToUpper(ref), "-")
	slices.Sort(wanted)
	for _, i := range a.room.Items {
		got := strings.Split(strings.ToUpper(i.Label), "–")
		slices.Sort(got)
		if slices.Equal(got, wanted) {
			return i
		}
	}
	return nil
}

func (a *assigner) opening(v Value) *Item {
	kind := v.OpeningKind
	if kind == "opening" {
		kind = ""
	}
	var found []*Opening
	for _, s := range a.c.Storeys {
		if a.room != nil && s.ID != a.room.Storey {
			continue
		}
		for _, o := range s.Openings {
			switch {
			case v.Opening != 0:
				if o.Number == v.Opening {
					found = append(found, o)
				}
			case strings.Contains(o.Type, kind) && (a.room == nil || slices.Contains(o.Rooms, a.room.ID)):
				found = append(found, o)
			}
		}
	}
	if len(found) != 1 {
		return nil
	}
	o := found[0]
	// the first of these that the opening has and that has no value yet
	free := func(names ...string) *Item {
		for _, n := range names {
			if i := o.Items[n]; i != nil && !a.used[i.Key] {
				return i
			}
		}
		return nil
	}
	switch v.Keyword {
	case "":
		return free("width", "height", "sill", "thickness")
	case "width", "height", "sill":
		return o.Items[v.Keyword]
	case "thickness":
		return free("thickness", "thickness_b")
	case "cross":
		return free("cross_a", "cross_b")
	}
	return nil
}

func (a *assigner) item(v Value) *Item {
	number := v.Ref != "" && !strings.Contains(v.Ref, "-")
	switch {
	case number && v.Keyword == "":
		key, _, _ := strings.Cut(a.fields[v.Ref], "#")
		return a.c.Items[key]
	case strings.Contains(v.Ref, "-"):
		return a.between(v.Ref)
	case v.OpeningKind != "":
		return a.opening(v)
	case v.Keyword == "height":
		if v.Ref == "" {
			return a.next("height")
		}
		if a.room != nil {
			for _, i := range a.room.Items {
				if i.Group == "height" && i.Label == v.Ref {
					return i
				}
			}
		}
		return nil
	case v.Keyword == "underside":
		return a.next("underside")
	case v.Keyword == "diagonal", v.Keyword == "cross": // without an opening, crosswise means a diagonal
		return a.next("diagonal")
	case v.Keyword != "":
		return nil
	}
	return a.next("side", "diagonal")
}

// resolve decides a unit that only the expected value can decide, and says so; it never decides a grouping.
func resolve(item *Item, v Value) (*float64, string) {
	if len(v.Candidates) == 1 {
		return v.Candidates[0].MM, ""
	}
	if item == nil || item.Expected == nil {
		return nil, ""
	}
	var hits []Candidate
	for _, c := range v.Candidates {
		if c.MM == nil {
			return nil, ""
		}
		if fits(item, *c.MM, 3, false) {
			hits = append(hits, c)
		}
	}
	if len(hits) != 1 {
		return nil, ""
	}
	if strings.HasSuffix(hits[0].Reading, " m") {
		return hits[0].MM, "read as metres"
	}
	return hits[0].MM, "read as centimetres"
}

func (c *Catalogue) describe(i *Item) string {
	text := named(TextsFor(c.Building.Config.Locale), i)
	for _, r := range c.Rooms() {
		if r.ID == i.Room {
			return r.Name + " " + text
		}
	}
	return text
}

// Propose assigns what was dictated, in the order in which it was said. roomID is empty when the text names the
// room; record is the sheet whose field numbers may have been said.
func (c *Catalogue) Propose(d Dictation, roomID string, record *Sheet) Proposal {
	a := &assigner{c: c, fields: record.names(), used: map[string]bool{}}
	for _, r := range c.Rooms() {
		if r.ID == roomID {
			a.room = r
		}
	}
	if a.room == nil && roomID == "" {
		a.room = c.FindRoom(d.Words)
	}
	out := Proposal{Assignments: []Assignment{}, Ambiguous: []Undecided{}, Unassigned: []Undecided{}, Values: map[string]Entry{}}
	if a.room != nil {
		out.Room = a.room.ID
	}
	for _, v := range d.Values {
		item := a.item(v)
		key, label := "", ""
		if item != nil {
			a.used[item.Key] = true
			key, label = item.Key, c.describe(item)
		}
		if v.Qualifier == "skip" || v.Qualifier == "blocked" {
			if item == nil {
				out.Unassigned = append(out.Unassigned, Undecided{Heard: v.Heard, Note: v.Qualifier})
				continue
			}
			out.Assignments = append(out.Assignments, Assignment{Key: key, Label: label, Heard: v.Heard, Note: v.Qualifier})
			out.Values[key] = Entry{Value: map[string]string{"skip": "x", "blocked": "b"}[v.Qualifier]}
			continue
		}
		mm, note := resolve(item, v)
		switch {
		case mm == nil:
			out.Ambiguous = append(out.Ambiguous, Undecided{Key: key, Label: label, Heard: v.Heard, Candidates: v.Candidates})
		case item == nil:
			out.Unassigned = append(out.Unassigned, Undecided{Heard: v.Heard, Value: mm})
		default:
			entry := Entry{Value: strconv.FormatFloat(*mm/10, 'f', -1, 64) + " cm", Qualifier: v.Qualifier}
			if v.Qualifier != "" && note == "" {
				note = "approximate"
				if v.Qualifier == "bound" {
					note = "at least this (furniture)"
				}
			}
			out.Assignments = append(out.Assignments, Assignment{key, label, v.Heard, mm, note})
			out.Values[key] = entry
		}
	}
	return out
}

func (s *Sheet) names() map[string]string {
	out := map[string]string{}
	if s != nil {
		for _, f := range s.Fields {
			out[strconv.Itoa(f.Number)] = f.Name
		}
	}
	return out
}
