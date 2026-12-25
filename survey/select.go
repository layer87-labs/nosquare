package survey

import (
	"fmt"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
)

const maxRemeasure = 12

// Request is a value to measure again, with the observation that looks wrong.
type Request struct {
	Item        *Item
	Observation *observation.Observation
	Suspect     Suspect
}

// Options choose what goes on a sheet.
type Options struct {
	Priority    int // 1 minimal, 2 normal, 3 full
	MissingOnly bool
	Rooms       []string // ids or names; empty means all
	// Needed, when set, is all that is asked of what has not been measured: what a drawing needs.
	Needed map[string]bool
	// After is how good each room is expected to be once the needed values are measured.
	After map[string]geometry.Grade
}

// Selection is what goes on a sheet: what is missing or most useful.
type Selection struct {
	Options
	rooms     map[string]bool
	Remeasure []Request
	Blocked   []*Item
}

// Wants reports whether an item gets a field.
func (s *Selection) Wants(i *Item) bool {
	if i.Priority > s.Priority || slices.ContainsFunc(s.Remeasure, func(r Request) bool { return r.Item == i }) {
		return false
	}
	if i.IsMeasured() {
		return !s.MissingOnly
	}
	if len(i.Blocked) > 0 {
		return false
	}
	// with a plan of what is needed, the rest is only asked on request (priority 3)
	return s.Needed == nil || s.Priority > 2 || s.Needed[i.Key] || i.ForShutter()
}

// Known reports whether an item is printed as a number instead of being asked.
func (s *Selection) Known(i *Item) bool {
	return s.MissingOnly && i.IsMeasured() && i.Priority <= s.Priority
}

// Must reports whether a field is marked as one to fill.
func (s *Selection) Must(i *Item) bool {
	if s.Needed == nil {
		return i.Priority == 1
	}
	return s.Needed[i.Key]
}

// Room reports whether a room is on the sheet.
func (s *Selection) Room(id string) bool { return len(s.rooms) == 0 || s.rooms[id] }

func (s *Selection) anyRoom(ids []string) bool {
	return len(s.rooms) == 0 || slices.ContainsFunc(ids, s.Room)
}

// FindRooms resolves ids and names, without regard to case.
func (c *Catalogue) FindRooms(names []string) (map[string]bool, error) {
	found := map[string]bool{}
	for _, name := range names {
		wanted := strings.ToLower(strings.TrimSpace(name))
		hit := false
		var all []string
		for _, r := range c.Rooms() {
			all = append(all, r.Name)
			if wanted == r.ID || wanted == strings.TrimPrefix(r.ID, "r-") || wanted == strings.ToLower(r.Name) {
				found[r.ID], hit = true, true
			}
		}
		if !hit {
			return nil, fmt.Errorf("no room %q; rooms: %s", name, strings.Join(all, ", "))
		}
	}
	return found, nil
}

// Room is the room with an id; nil when there is none.
func (c *Catalogue) Room(id string) *Room {
	for _, r := range c.Rooms() {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// Measured reports whether a survey value exists for one of the rooms; no rooms means any.
func (c *Catalogue) Measured(rooms map[string]bool) bool {
	return slices.ContainsFunc(c.Rooms(), func(r *Room) bool {
		return (len(rooms) == 0 || rooms[r.ID]) && slices.ContainsFunc(r.Items, (*Item).IsMeasured)
	})
}

// Select chooses what goes on a sheet.
func (c *Catalogue) Select(o Options) (*Selection, error) {
	if o.Priority == 0 {
		o.Priority = 2
	}
	rooms, err := c.FindRooms(o.Rooms)
	if err != nil {
		return nil, err
	}
	s := &Selection{Options: o, rooms: rooms}
	active := map[string]*observation.Observation{}
	for _, row := range c.Building.Observations {
		active[row.ID] = row
	}
	var begun []string // the wall that is on the sheet already goes on it with all parts
	for _, suspect := range c.Facts.Suspects {
		row := active[suspect.ID]
		if row == nil || row.Provenance() != observation.Survey ||
			len(s.Remeasure) >= maxRemeasure && (len(begun) == 0 || !slices.Equal(suspect.Wall, begun)) {
			continue
		}
		item := c.Items[KeyOf(c.Building, row)]
		if item != nil && (item.Room == "" || s.Room(item.Room)) &&
			!slices.ContainsFunc(s.Remeasure, func(r Request) bool { return r.Item == item }) {
			s.Remeasure, begun = append(s.Remeasure, Request{item, row, suspect}), suspect.Wall
		}
	}
	for _, i := range c.Order {
		if len(i.Blocked) > 0 && !i.IsMeasured() && (i.Room == "" || s.Room(i.Room)) {
			s.Blocked = append(s.Blocked, i)
		}
	}
	return s, nil
}
