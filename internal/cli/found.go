package cli

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/survey"
)

// foundFlags are what a person says about a found line.
type foundFlags struct {
	flags                                                             *flag.FlagSet
	kind, look, color, size, live, guess, by, circuit, from, to, note *string
	spots                                                             repeated
}

func foundParts(flags *flag.FlagSet) *foundFlags {
	f := &foundFlags{flags: flags,
		kind:    flags.String("kind", "", "cable, pipe or duct"),
		look:    flags.String("look", "", "what it looks like, e.g. NYM or copper"),
		color:   flags.String("color", "", "its colour"),
		size:    flags.String("size", "", "size as read off or estimated, e.g. 3x1.5 or 22 mm"),
		live:    flags.String("live", "", "live, dead or unknown; never a proof"),
		guess:   flags.String("guess", "", "what it might be"),
		by:      flags.String("by", "", "who says so"),
		circuit: flags.String("circuit", "", "the circuit, once it is known"),
		from:    flags.String("from", "", "node at the one end, once known"),
		to:      flags.String("to", "", "node at the other end, once known"),
		note:    flags.String("note", "", "anything else"),
	}
	flags.Var(&f.spots, "spot", "where it was seen as room:wall:cm:height, e.g. kitchen:1-2:120:110, or a point of the model; repeat along the line")
	return f
}

// spot reads room:wall:distance:height, with the corner numbers of `object walls` and lengths in cm.
func spot(b *building.Building, c *survey.Catalogue, text string) (building.Spot, error) {
	parts := strings.Split(text, ":")
	if len(parts) == 1 && b.Point(parts[0]) != nil {
		return building.Spot{Point: parts[0]}, nil
	}
	usage := fault.New(fault.Usage, "--spot", "is room:wall:cm:height, e.g. kitchen:1-2:120:110")
	if len(parts) < 2 || len(parts) > 4 {
		return building.Spot{}, usage
	}
	id, err := roomID(c, parts[0])
	if err != nil {
		return building.Spot{}, err
	}
	ends, err := wallFlag(parts[1])
	if err != nil {
		return building.Spot{}, err
	}
	rooms := c.Rooms()
	room := rooms[slices.IndexFunc(rooms, func(r *survey.Room) bool { return r.ID == id })]
	var corners []string
	for _, end := range ends {
		n, err := strconv.Atoi(end)
		if err != nil || n < 1 || n > len(room.Corners) {
			return building.Spot{}, fault.New(fault.Ref, end, "the room has no such corner")
		}
		corners = append(corners, room.Corners[n-1])
	}
	length, straight, known := building.Straight(room.Boundary, func(id string) (float64, float64, bool) {
		p, ok := room.Positions[id]
		return p[0], p[1], ok
	}, corners[0], corners[1])
	if known && !straight {
		return building.Spot{}, fault.New(fault.Usage, "--spot", "the corners %s are not the two ends of one wall", parts[1])
	}
	result := building.Spot{Room: id, Edge: corners, Anchor: corners[0]}
	for i, target := range []**float64{&result.Along, &result.Height} {
		if len(parts) > i+2 && parts[i+2] != "" {
			v, err := strconv.ParseFloat(strings.ReplaceAll(parts[i+2], ",", "."), 64)
			if err != nil || !(v >= 0 && v < 100_000) {
				return result, usage
			}
			mm := v * 10
			*target = &mm
		}
	}
	if known && result.Along != nil && !board.OnWall(length, *result.Along) {
		return result, fault.New(fault.Usage, "--spot", "the wall is only %.0f cm long", length/10)
	}
	return result, nil
}

func (p *foundFlags) apply(b *building.Building, c *survey.Catalogue, f *building.Found) error {
	given := visited(p.flags)
	for name, part := range map[string][2]*string{"kind": {p.kind, &f.Kind}, "look": {p.look, &f.Look}, "color": {p.color, &f.Color},
		"size": {p.size, &f.Size}, "live": {p.live, &f.Live}, "guess": {p.guess, &f.Guess}, "by": {p.by, &f.By}, "note": {p.note, &f.Note}} {
		if given[name] {
			*part[1] = strings.TrimSpace(*part[0])
		}
	}
	for name, part := range map[string][2]*string{"from": {p.from, &f.From}, "to": {p.to, &f.To}} {
		if given[name] {
			*part[1] = ""
			if *part[0] != "" {
				node, err := boxNode(b, *part[0])
				if err != nil {
					return err
				}
				*part[1] = node
			}
		}
	}
	if given["circuit"] {
		f.Circuit = ""
		if *p.circuit != "" {
			id, err := circuit(b, *p.circuit)
			if err != nil {
				return err
			}
			f.Circuit = id
		}
	}
	for _, text := range p.spots {
		s, err := spot(b, c, text)
		if err != nil {
			return err
		}
		f.Spots = append(f.Spots, s)
	}
	return nil
}

func foundWrite(a *app, flags *flag.FlagSet, needsID bool) func(context.Context, []string) (result, error) {
	parts := foundParts(flags)
	return func(ctx context.Context, args []string) (result, error) {
		before := 0
		if needsID {
			before = 1
		}
		if len(args) < before {
			return result{}, fault.New(fault.Usage, "found set", "the number of the found line is needed")
		}
		dir, err := directory(args, before)
		if err != nil {
			return result{}, err
		}
		return a.withBuilding(ctx, args, before, func(store building.Store, b *building.Building) (result, error) {
			c, err := survey.Open(ctx, store)
			if err != nil {
				return result{}, fault.Wrap(fault.IO, dir, err)
			}
			f := building.Found{Kind: "cable", Live: "unknown", Date: today()}
			if needsID {
				id := args[0]
				if _, err := strconv.Atoi(id); err == nil {
					id = "found-" + id
				}
				old := b.Line(id)
				if old == nil {
					return result{}, fault.New(fault.Ref, id, "no such found line")
				}
				f = *old
			}
			if err := parts.apply(b, c, &f); err != nil {
				return result{}, err
			}
			where := f.ID
			if len(f.Spots) > 0 {
				where = foundWhere(c, f.Spots[0], a.lang, c.LastingSpotText)
			}
			question := i18n.T(a.lang, "Where does the line found here lead? (%s)", strings.TrimSpace(cmp.Or(f.Look, i18n.T(a.lang, f.Kind))+" "+f.Size)+", "+where)
			written, err := b.RecordFound(ctx, store, f, question, today(), "cli")
			if err != nil {
				return result{}, err
			}
			out := result{data: struct {
				Found *building.Found `json:"found"`
			}{written}, lines: []string{a.t("recorded as found line %d", written.Number())}, next: "nosquare found list"}
			if written.OpenEnds() > 0 {
				out.lines = append(out.lines, a.t("its ends are not all known: the question is on the to-do list"))
			}
			return out, nil
		})
	}
}

func foundAddCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	return foundWrite(a, flags, false)
}

func foundSetCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	return foundWrite(a, flags, true)
}

// foundWhere describes a spot in words.
func foundWhere(c *survey.Catalogue, s building.Spot, lang string, text func(lang, room string, s building.Spot) string) string {
	name := s.Room
	if room := c.Building.Room(s.Room); room != nil {
		name = room.Names[lang]
		if name == "" && room.Name != nil {
			name = *room.Name
		}
	}
	return text(lang, cmp.Or(name, s.Room), s)
}

func foundListCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		c, err := survey.NewCatalogue(ctx, d.b, survey.FactsFrom(d.b, d.r))
		if err != nil {
			return result{}, err
		}
		type line struct {
			*building.Found
			OpenEnds int `json:"open_ends"`
			Points   any `json:"points"`
		}
		lines := []line{}
		out := result{next: "nosquare found set <number> --circuit <name>"}
		locate := board.NewLocator(d.b, d.r)
		board.Attach(d.b, d.r)
		for _, f := range d.b.Found {
			lines = append(lines, line{f, f.OpenEnds(), locate(f)})
			head := []string{i18n.T(a.lang, f.Kind), f.Look, f.Color, f.Size, said(f, a.lang)}
			head = slices.DeleteFunc(head, func(s string) bool { return s == "" })
			out.lines = append(out.lines, fmt.Sprintf("%3d  %s", f.Number(), strings.Join(head, " · ")))
			for _, s := range f.Spots {
				out.lines = append(out.lines, "     "+foundWhere(c, s, a.lang, c.SpotText))
			}
			if f.Guess != "" {
				out.lines = append(out.lines, "     "+a.t("guess: %s", f.Guess))
			}
			if slices.ContainsFunc(d.r.Geometry.FoundOver, func(x geometry.FoundBehind) bool { return x.Number == f.Number() }) {
				out.lines = append(out.lines, "     "+a.t("found high up, in a high room or below the floor; whether it also runs through another storey nobody can tell, because the height of a storey is missing"))
			}
			if n := f.OpenEnds(); n > 0 {
				out.lines = append(out.lines, "     "+a.t("%d end(s) not known", n))
			}
		}
		if len(lines) == 0 {
			out.lines = []string{a.t("no found lines recorded")}
			out.next = "nosquare found add --spot <room:wall:cm:height>"
		} else {
			out.lines = append(out.lines, board.Notice(a.lang))
		}
		out.data = struct {
			Found any `json:"found"`
		}{lines}
		return out, nil
	})
}

// said is what somebody says about a line being live: never without who said it, and never as a fact.
func said(f *building.Found, lang string) string {
	if f.Live == "unknown" {
		return i18n.T(lang, "not known whether live")
	}
	who := cmp.Or(f.By, i18n.T(lang, "nobody named"))
	if f.Date != "" {
		who += ", " + f.Date
	}
	if f.Live == "dead" {
		return i18n.T(lang, "said to be dead (%s)", who)
	}
	return i18n.T(lang, "said to be live (%s)", who)
}

func foundRemoveCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "found remove", "the number of the found line is needed")
		}
		return a.withBuilding(ctx, args, 1, func(store building.Store, b *building.Building) (result, error) {
			id := args[0]
			if _, err := strconv.Atoi(id); err == nil {
				id = "found-" + id
			}
			if err := b.RemoveFound(ctx, store, id); err != nil {
				return result{}, err
			}
			return result{data: struct {
				Removed string `json:"removed"`
			}{id}, lines: []string{a.t("removed %s", id)}, next: "nosquare found list"}, nil
		})
	}
}
