package advice

import (
	"bytes"
	"context"
	"slices"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/survey"
)

// PlannedRooms is the most rooms for which the shortest list of values is worked out. That takes time with the square
// of their number; a sheet for more rooms asks what is not measured yet by its priority.
const PlannedRooms = 30

// SheetRequest says which measuring sheet to make.
type SheetRequest struct {
	Rooms    []string // ids or names; empty means all
	Priority int      // 1 minimal, 2 normal (also for 0), 3 full
	// MissingOnly leaves out what has been measured; nil means yes once one of the rooms has a measurement.
	MissingOnly *bool
	Date        string // printed on the sheet, YYYY-MM-DD
	Locale      string // de or en; empty means the building's own
}

// MeasuringSheet is a sheet and what came with it.
type MeasuringSheet struct {
	PDF       []byte
	Record    *survey.Sheet // the caller saves it, Record.Save, so that the filled file can be imported
	Catalogue *survey.Catalogue
	Linked    survey.Linked // doors given their far edges: model files in the store have changed
	Unplanned bool          // more than PlannedRooms rooms: what is missing is asked by priority
}

// Sheet makes the measuring sheet of the building in a store.
func Sheet(ctx context.Context, store building.Store, request SheetRequest) (*MeasuringSheet, error) {
	c, err := survey.Open(ctx, store)
	if err != nil {
		return nil, err
	}
	linked, err := c.LinkDoors(ctx, store)
	if err != nil {
		return nil, err
	}
	if len(linked.Added) > 0 {
		if c, err = survey.FromBuilding(ctx, c.Building); err != nil {
			return nil, err
		}
	}
	if request.Locale != "" {
		c.Building.Config.Locale = request.Locale
	}
	rooms, err := c.FindRooms(request.Rooms)
	if err != nil {
		return nil, fault.Wrap(fault.Ref, "--rooms", err)
	}
	options := survey.Options{Priority: request.Priority, Rooms: request.Rooms}
	if request.MissingOnly != nil {
		options.MissingOnly = *request.MissingOnly
	} else {
		options.MissingOnly = c.Measured(rooms)
	}
	out := &MeasuringSheet{Catalogue: c, Linked: linked}
	if options.MissingOnly {
		count := len(rooms)
		if count == 0 {
			count = len(c.Rooms())
		}
		if out.Unplanned = count > PlannedRooms; !out.Unplanned {
			if options.Needed, options.After, err = Needed(ctx, c, rooms); err != nil {
				return nil, err
			}
		}
	}
	selection, err := c.Select(options)
	if err != nil {
		return nil, fault.Wrap(fault.Ref, "--rooms", err)
	}
	if c.FoundIn, err = foundIn(ctx, c); err != nil {
		return nil, err
	}
	var document bytes.Buffer
	if out.Record, err = c.WriteSheet(&document, selection, c.Building.Config.Locale, request.Date); err != nil {
		return nil, err
	}
	out.PDF = document.Bytes()
	return out, nil
}

// foundIn are the found lines in the walls of each room, by the rule of the drawing that the sheet refers to. For a room
// that cannot be drawn yet the model alone has to do, so that its sheet warns as well.
func foundIn(ctx context.Context, c *survey.Catalogue) (map[string]survey.FoundInRoom, error) {
	if len(c.Building.Found) == 0 {
		return nil, nil
	}
	around := map[string][]int{}
	for _, f := range c.Building.Found {
		for _, room := range board.RoomsAround(c.Building, f) {
			around[room] = append(around[room], f.Number())
		}
	}
	board.Attach(c.Building, c.Derived)
	m, err := draw.New(ctx, c.Derived.Geometry, c.Building.Config.Locale, 0)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	over := map[string][]int{}
	for _, f := range c.Derived.Geometry.FoundOver {
		if !slices.Contains(over[f.Room], f.Number) {
			over[f.Room] = append(over[f.Room], f.Number)
		}
	}
	found := map[string]survey.FoundInRoom{}
	for _, r := range c.Rooms() {
		in := survey.FoundInRoom{Numbers: around[r.ID]}
		if err == nil && m.Unrolls(r.ID) {
			in = survey.FoundInRoom{Numbers: m.FoundIn(r.ID), Drawn: true}
		}
		slices.Sort(in.Numbers)
		in.Over = slices.DeleteFunc(over[r.ID], func(n int) bool { return slices.Contains(in.Numbers, n) })
		slices.Sort(in.Over)
		found[r.ID] = in
	}
	return found, nil
}
