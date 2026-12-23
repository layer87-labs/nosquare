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
	"github.com/layer87-labs/nosquare/quantity"
)

// The bill of quantities: as an answer for an AI client, as a page, and as a file for a supplier.

// QuantityArgs limit a list.
type QuantityArgs struct {
	Storey string   `json:"storey,omitempty" jsonschema:"only this storey, id or name"`
	Room   string   `json:"room,omitempty" jsonschema:"only this room, id or name"`
	Kinds  []string `json:"kinds,omitempty" jsonschema:"only these: windows, doors, electrical, frames, heating, plumbing, other, surfaces, or a type such as window, socket, switch, radiator"`
}

// CountedArgs are those of ToolCounted. With a format the result is a file.
type CountedArgs struct {
	Place  string `json:"place,omitempty"` // id of a storey or of a room
	Kind   string `json:"kind,omitempty"`
	Format string `json:"format,omitempty"`
}

// QuantityFormats are the files a list can be written to.
var QuantityFormats = []string{"pdf", "xlsx", "csv"}

// Kind is a group of lines to choose.
type Kind struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// CountedAnswer is what a page shows.
type CountedAnswer struct {
	Storeys []OutlineStorey `json:"storeys"`
	Kinds   []Kind          `json:"kinds"` // those there are in the building
	List    *quantity.List  `json:"list"`
}

// QuantityTotals answer a question that is too wide for a list of every line.
type QuantityTotals struct {
	Building  string           `json:"building"`
	Lang      string           `json:"lang"`
	Totals    []quantity.Total `json:"totals"`
	Gaps      []quantity.Gap   `json:"gaps"`
	Notes     []string         `json:"notes"`
	Shortened string           `json:"shortened"`
}

func (j *job) quantities(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args QuantityArgs
	var counted CountedArgs
	if t.Name == ToolQuantities {
		if err := t.arguments(&args); err != nil {
			return nil, err
		}
	} else {
		if err := t.arguments(&counted); err != nil {
			return nil, err
		}
		if now.b.Storey(counted.Place) != nil {
			args.Storey = counted.Place
		} else {
			args.Room = counted.Place
		}
		if counted.Kind != "" {
			args.Kinds = []string{counted.Kind}
		}
	}
	which := quantity.Selection{Types: args.Kinds}
	var err error
	if which.Storey, which.Room, err = placeOf(now.b, args.Storey, args.Room); err != nil {
		return nil, err
	}
	list, err := quantity.Of(now.b, now.result, which, t.Language)
	if err != nil {
		return nil, err
	}
	if t.Name == ToolQuantities {
		r, err := answered(list)
		if fault.CodeOf(err) == fault.Limit {
			return answered(QuantityTotals{list.Building, list.Lang, list.Totals, list.Gaps, list.Notes,
				"The single lines are too many for one answer, so they are left out. The totals are complete. For lines with sizes and rooms ask again with storey, room or kinds."})
		}
		return r, err
	}
	if counted.Format != "" {
		return listFile(list, counted.Format, t.day())
	}

	page := CountedAnswer{Kinds: []Kind{}, List: list}
	if page.Storeys, err = j.storeys(ctx, now); err != nil {
		return nil, err
	}
	all, err := quantity.Of(now.b, now.result, quantity.Selection{}, t.Language)
	if err != nil {
		return nil, err
	}
	for _, l := range all.Lines {
		if kind := (Kind{string(l.Group), quantity.GroupName(l.Group, t.Language)}); !slices.Contains(page.Kinds, kind) {
			page.Kinds = append(page.Kinds, kind)
		}
	}
	data, err := canon.JSON(page)
	if err != nil {
		return nil, err
	}
	data, err = harmlessJSON(data)
	return &Result{Answer: data}, err
}

func listFile(list *quantity.List, format, day string) (*Result, error) {
	write := map[string]func(io.Writer) error{
		"csv": list.WriteCSV, "xlsx": list.WriteXLSX,
		"pdf": func(w io.Writer) error {
			return list.WritePDF(w, quantity.Letter{Project: harmlessText(list.Building), Date: day})
		},
	}[format]
	if write == nil {
		return nil, fault.New(fault.Usage, "format", "no such format; known: %s", strings.Join(QuantityFormats, ", "))
	}
	data, err := canon.JSON(list) // names from the building without control and invisible characters, as everywhere else
	if err != nil {
		return nil, err
	}
	if data, err = harmlessJSON(data); err != nil {
		return nil, err
	}
	*list = quantity.List{}
	if err := json.Unmarshal(data, list); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := write(&out); err != nil {
		return nil, err
	}
	return &Result{Document: out.Bytes(), Answer: json.RawMessage("{}")}, nil
}

// placeOf finds a storey and a room by id or name. A name that several rooms have needs the storey as well.
func placeOf(b *building.Building, storey, room string) (storeyID, roomID string, err error) {
	is := func(n building.Named, id, wanted string) bool {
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
	var found []string
	for _, s := range b.Storeys {
		here := storey == "" || is(s.Named, s.ID, storey)
		if here && storey != "" {
			storeyID = s.ID
		}
		for _, r := range s.Rooms {
			if room != "" && here && is(r.Named, r.ID, room) {
				found = append(found, r.ID)
			}
		}
	}
	switch {
	case storey != "" && storeyID == "":
		return "", "", fault.New(fault.Ref, storey, "no such storey")
	case room == "":
		return storeyID, "", nil
	case len(found) == 0:
		return "", "", fault.New(fault.Ref, room, "no such room")
	case len(found) > 1:
		return "", "", fault.New(fault.Usage, room, "several rooms have this name: %s", strings.Join(found, ", "))
	}
	return storeyID, found[0], nil
}
