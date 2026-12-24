package survey

// The block of a room on the measuring sheet for what was found while the wall was open: a cable or pipe, the wall it
// is on, how high and how far from a corner. Like a depth outdoors, every length is in cm; a value that cannot be is
// held back and asked about, because somebody drills by it.

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/pdf"
)

const (
	foundPrefix = "found|" // of the names of these fields: found|<room>|<what>
	foundH      = 42       // caption and one row of fields
	higher      = 100.0    // mm a place may lie above the ceiling or beyond the wall before it is asked about
)

var foundFields = []struct {
	what  string
	width float64 // of the writing space, 0: the rest of the line
}{{"kind", 76}, {"wall", 44}, {"height", 56}, {"distance", 66}, {"look", 98}, {"note", 0}}

// foundBlock prints the optional row of a room.
func (d *drawer) foundBlock(room *Room) {
	d.need(foundH)
	d.y -= 10
	d.text(margin, d.y, d.t["found_title"], 8, pdf.Regular, black, pdf.Left, pageWidth-2*margin)
	d.y -= foundH - 12
	x := float64(margin)
	for _, f := range foundFields {
		width := f.width
		if width == 0 {
			width = pageWidth - margin - x
		}
		name := foundPrefix + room.ID + "|" + f.what
		d.field(name, d.t["found_"+f.what], x, d.y, width, 17, name, "", false)
		x += width + 8
	}
	d.y -= 4
}

// kinds are the words somebody writes into the field for the kind.
var kinds = map[string]string{
	"cable": "cable", "kabel": "cable", "leitung": "cable", "stromleitung": "cable", "datenleitung": "cable",
	"pipe": "pipe", "rohr": "pipe", "wasserleitung": "pipe", "heizungsrohr": "pipe",
	"duct": "duct", "leerrohr": "duct", "kanal": "duct", "conduit": "duct",
}

type foundRow struct {
	room   string
	values map[string]Named
}

// founds takes the values of the found blocks out of what was read, and records each complete line.
func (c *Catalogue) founds(ctx context.Context, store building.Store, values []Named, o ImportOptions, res *ImportResult) ([]Named, error) {
	names := o.Record.names()
	var rest []Named
	var rows []*foundRow
	byRoom := map[string]*foundRow{}
	for _, v := range values {
		name := v.Name
		if n := names[name]; n != "" {
			name = n
		}
		tail, ours := strings.CutPrefix(name, foundPrefix)
		if !ours {
			rest = append(rest, v)
			continue
		}
		if v.Value = strings.TrimSpace(v.Value); v.Value == "" {
			continue
		}
		room, what, _ := strings.Cut(tail, "|")
		if byRoom[room] == nil {
			byRoom[room] = &foundRow{room, map[string]Named{}}
			rows = append(rows, byRoom[room])
		}
		v.Name = name
		byRoom[room].values[what] = v
	}
	for _, row := range rows {
		if err := c.found(ctx, store, row, o, res); err != nil {
			return nil, err
		}
	}
	return rest, nil
}

func (c *Catalogue) found(ctx context.Context, store building.Store, row *foundRow, o ImportOptions, res *ImportResult) error {
	held, readings := len(res.Held), []Reading{}
	hold := func(what, reason string, read, expected *float64) {
		v := row.values[what]
		res.Held = append(res.Held, Held{Key: foundPrefix + row.room + "|" + what, Text: v.Value, Reason: reason, Read: read, Expected: expected})
	}
	room := c.Room(row.room)
	if room == nil {
		for _, f := range foundFields {
			if _, ok := row.values[f.what]; ok {
				hold(f.what, "unknown_field", nil, nil)
			}
		}
		return nil
	}
	written := func(what string) string { return row.values[what].Value }
	kind := kinds[strings.ToLower(written("kind"))]
	from, to, length := c.wall(room, written("wall"))
	for what, ok := range map[string]bool{"kind": kind != "", "wall": from != "", "distance": written("distance") != ""} {
		if !ok {
			hold(what, "unreadable", nil, nil)
		}
	}
	lengths := map[string]*float64{}
	for _, what := range []string{"height", "distance"} {
		if written(what) == "" {
			continue
		}
		cell, ok := ParseCell(written(what))
		if !ok || cell.Number == nil {
			hold(what, "unreadable", nil, nil)
			continue
		}
		unit := cell.Unit
		if unit == "" {
			unit = "cm"
		}
		mm := *cell.Number * unitFactor[unit]
		limit := length
		if what == "height" {
			limit = c.clearHeight(row.room)
		}
		problem := ""
		switch {
		case cell.Unit == "" && strings.ContainsAny(written(what), ".,") && math.Abs(*cell.Number) < 3:
			problem = "unit" // probably metres
		case mm < 0 || mm > 100_000 || limit > 0 && mm > limit+higher:
			problem = "implausible"
		}
		key := foundPrefix + row.room + "|" + what
		if problem != "" && !o.Confirmed && !o.Confirm[key] {
			var expected *float64
			if limit > 0 {
				expected = &limit
			}
			hold(what, problem, &mm, expected)
			continue
		}
		lengths[what] = &mm
		readings = append(readings, Reading{Key: key, Text: written(what), Value: &mm})
	}
	// a line is written down whole or not at all
	if len(res.Held) > held {
		slices.SortFunc(res.Held[held:], func(a, b Held) int { return strings.Compare(a.Key, b.Key) })
		return nil
	}
	f := building.Found{
		Kind: kind, Look: written("look"), Note: written("note"), Live: "unknown", By: o.By, Date: o.Date,
		Spots: []building.Spot{{Room: row.room, Edge: []string{from, to}, Anchor: from, Along: lengths["distance"], Height: lengths["height"]}},
	}
	same := func(a, b *float64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
	// reading the same sheet again adds nothing
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		return err
	}
	for _, old := range b.Found {
		for _, s := range old.Spots {
			if old.Kind == f.Kind && s.Room == row.room && s.Anchor == from && slices.Contains(s.Edge, to) && same(s.Along, f.Spots[0].Along) && same(s.Height, f.Spots[0].Height) {
				res.Unchanged = append(res.Unchanged, foundPrefix+row.room)
				return nil
			}
		}
	}
	res.Readings = append(res.Readings, readings...)
	if o.DryRun {
		res.Found = append(res.Found, "new")
		return nil
	}
	locale := c.Building.Config.Locale
	if o.Record != nil && o.Record.Locale != "" {
		locale = o.Record.Locale
	}
	question := TextsFor(locale).Get("found_question", "what", strings.TrimSpace(written("kind")+" "+f.Look), "room", room.Name)
	line, err := b.RecordFound(ctx, store, f, question, o.Date, "")
	if err != nil {
		return err
	}
	res.Found = append(res.Found, line.ID)
	return nil
}

// wall reads "2-3": the two corners of a wall, the first one is where the distance starts.
func (c *Catalogue) wall(room *Room, text string) (from, to string, length float64) {
	marks := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsDigit(r) && !unicode.IsLetter(r) })
	if len(marks) != 2 {
		return "", "", 0
	}
	points := [2]string{}
	for i, mark := range marks {
		for p, m := range room.Marks {
			if _, err := strconv.Atoi(mark); err == nil && m == mark || strings.EqualFold(m, mark) {
				points[i] = p
			}
		}
	}
	record := c.Building.Room(room.ID)
	if record == nil || points[0] == "" || points[1] == "" {
		return "", "", 0
	}
	length, straight, known := building.Straight(record.Boundary, func(id string) (float64, float64, bool) {
		p := c.Facts.Points[id]
		if p.X == nil || p.Y == nil {
			return 0, 0, false
		}
		return *p.X, *p.Y, true
	}, points[0], points[1])
	inBoundary := slices.Contains(record.Boundary, points[0]) && slices.Contains(record.Boundary, points[1])
	if !inBoundary || points[0] == points[1] || known && !straight {
		return "", "", 0
	}
	return points[0], points[1], length
}

// clearHeight of a room, 0 while unknown.
func (c *Catalogue) clearHeight(room string) float64 {
	for _, r := range c.Derived.Geometry.Rooms {
		if r.ID == room {
			return r.ClearHeight.Max
		}
	}
	return 0
}

// Asked is the number of fields that ask for something; the optional found rows do not.
func (s *Sheet) Asked() int {
	n := 0
	for _, f := range s.Fields {
		if !strings.HasPrefix(f.Name, foundPrefix) {
			n++
		}
	}
	return n
}
