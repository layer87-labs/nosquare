package building

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
)

// Fitting says that a room has a number of equal things whose position is not recorded: "three double sockets in the
// kitchen". Count is the number of units, Gangs how many inserts each has, so that entry is six sockets in three
// frames. Things placed in the plan are nodes of a system and are not repeated here.
type Fitting struct {
	ID    string `json:"id"`
	Type  string `json:"type"` // e.g. elec:socket
	Room  string `json:"room"`
	Count int    `json:"count"`
	// Gangs is how many inserts share one frame, e.g. 2 for a double socket; 0 and 1 are a frame of its own.
	Gangs  int            `json:"gangs,omitempty"`
	Props  map[string]any `json:"props,omitempty"`
	Source string         `json:"source,omitempty"` // as of an observation: survey, photo, plan, statement, assumed
	Note   string         `json:"note,omitempty"`
}

// HasFrame says whether inserts of the type sit in frames, which can hold several.
func HasFrame(kind string) bool {
	return kind == "elec:socket" || kind == "elec:switch" || kind == "net:outlet" || kind == "net:knx_push_button"
}

// Limits of fitting entries.
const (
	MaxFittings = 10_000
	MaxCount    = 1000
	MaxGangs    = 8
)

const fittingsPath = "model/fittings.yaml"

// same reports whether two entries count the same thing in the same place.
func (f Fitting) same(o Fitting) bool {
	return f.Type == o.Type && f.Room == o.Room && max(f.Gangs, 1) == max(o.Gangs, 1) &&
		fmt.Sprint(f.Props) == fmt.Sprint(o.Props) // fmt prints map keys sorted
}

// SetFittings records counts. An entry with the id, or else with the type, room, frame and properties of an existing
// one replaces it; a count of 0 removes it. It returns the entries with their ids. b is not changed: load again.
func (b *Building) SetFittings(ctx context.Context, store Store, entries []Fitting) (result []Fitting, err error) {
	all := slices.Clone(b.Fittings)
	for _, e := range entries {
		if e.Count < 0 || e.Count > MaxCount {
			return nil, fault.New(fault.Usage, "count", "has to be between 0 and %d", MaxCount)
		}
		if e.Gangs < 0 || e.Gangs > MaxGangs {
			return nil, fault.New(fault.Usage, "gangs", "has to be between 1 and %d", MaxGangs)
		}
		if e.Gangs > 1 && !HasFrame(e.Type) {
			return nil, fault.New(fault.Usage, "gangs", "only sockets, switches, data outlets and push buttons share a frame")
		}
		if _, category := b.Kind(e.Room); category != categoryRoom {
			return nil, fault.New(fault.Ref, e.Room, "no such room")
		}
		i := slices.IndexFunc(all, func(o Fitting) bool {
			if e.ID != "" {
				return o.ID == e.ID
			}
			return o.same(e)
		})
		switch {
		case i < 0 && e.ID != "":
			return nil, fault.New(fault.Ref, e.ID, "no such entry")
		case i < 0 && e.Count == 0:
			return nil, fault.New(fault.Ref, e.Room, "no such entry")
		case i < 0:
			e.ID = b.fittingID(e, all)
			all = append(all, e)
		case e.Count == 0:
			e.ID = all[i].ID
			all = slices.Delete(all, i, i+1)
		default:
			e.ID = all[i].ID
			all[i] = e
		}
		result = append(result, e)
	}
	if len(all) > MaxFittings {
		return nil, fault.New(fault.Limit, fittingsPath, "more than %d entries", MaxFittings)
	}
	return result, writeFittings(ctx, store, all)
}

func (b *Building) fittingID(e Fitting, all []Fitting) string {
	_, kind, _ := strings.Cut(e.Type, ":")
	base := "fit-" + strings.TrimPrefix(e.Room, "r-") + "-" + strings.ReplaceAll(kind, "_", "-")
	taken := func(id string) bool {
		_, used := b.index[id]
		return used || slices.ContainsFunc(all, func(o Fitting) bool { return o.ID == id })
	}
	id := base
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

func writeFittings(ctx context.Context, store Store, all []Fitting) (err error) {
	before, err := ReadFile(ctx, store, fittingsPath, DefaultLimits.FileBytes)
	existed := err == nil
	if !existed && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	root := &canon.Node{Kind: canon.Map}
	if existed {
		if root, err = canon.ParseYAML(before, fittingsPath); err != nil {
			return err
		}
	}
	list := &canon.Node{Kind: canon.List}
	for _, f := range all {
		value := map[string]any{"id": f.ID, "type": f.Type, "room": f.Room, "count": f.Count}
		if f.Gangs > 1 {
			value["gangs"] = f.Gangs
		}
		if len(f.Props) > 0 {
			value["props"] = maps.Clone(f.Props)
		}
		if f.Source != "" {
			value["source"] = f.Source
		}
		if f.Note != "" {
			value["note"] = f.Note
		}
		node, err := canon.FromValue(value)
		if err != nil {
			return fault.Wrap(fault.Usage, f.ID, err)
		}
		list.Items = append(list.Items, node)
	}
	root.Set("fittings", list)
	if err := store.Write(ctx, fittingsPath, root.YAML()); err != nil {
		return fault.Wrap(fault.IO, fittingsPath, err)
	}
	// what is written has to load again, else it is taken back
	if _, err := Load(ctx, store, Limits{}); err != nil {
		if !existed {
			before = []byte("fittings: []\n")
		}
		return errors.Join(err, store.Write(ctx, fittingsPath, before))
	}
	return nil
}
