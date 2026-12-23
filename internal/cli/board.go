package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/quantity"
)

type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, " ") }
func (r *repeated) Set(s string) error { *r = append(*r, s); return nil }

// deviceFlags are the parts of a device that a person sets.
type deviceFlags struct {
	flags                                                *flag.FlagSet
	kind, label, text, char, rcdType, fedBy, state, note *string
	phase, circuit                                       *string
	row, poles                                           *int
	slot, width, rating, residual                        *float64
	neutral                                              *bool
	channels                                             repeated
	// own are the names of the flags of a device
	own map[string]bool
}

func deviceParts(flags *flag.FlagSet) *deviceFlags {
	common := map[string]bool{}
	flags.VisitAll(func(x *flag.Flag) { common[x.Name] = true })
	f := &deviceFlags{flags: flags,
		kind:     flags.String("kind", "", strings.Join(building.DeviceKinds, ", ")),
		label:    flags.String("label", "", "what is written next to it, e.g. F7"),
		text:     flags.String("text", "", "what it is for"),
		char:     flags.String("char", "", "characteristic: B, C, D, K or Z"),
		rcdType:  flags.String("rcd-type", "", "type of a residual current device: AC, A, F or B"),
		fedBy:    flags.String("fed-by", "", "label of the device in front of it"),
		state:    flags.String("state", "", "known, assumed or unknown"),
		note:     flags.String("note", "", "anything else"),
		phase:    flags.String("phase", "", "L1, L2, L3, several with commas"),
		circuit:  flags.String("circuit", "", "circuits it protects, by name or id, with commas"),
		row:      flags.Int("row", 0, "row from the top, from 1"),
		poles:    flags.Int("poles", 0, "1 to 4"),
		slot:     flags.Float64("slot", 0, "position in the row in modules from 1 (default: after the last one)"),
		width:    flags.Float64("width", 0, "width in modules of 18 mm (default: the usual one of the kind)"),
		rating:   flags.Float64("rating", 0, "rated current in A"),
		residual: flags.Float64("residual", 0, "rated residual current in mA"),
		neutral:  flags.Bool("neutral", false, "the neutral is switched too"),
	}
	flags.Var(&f.channels, "channel", "output of an actuator or port of a panel as name=id,id (nodes or circuits); repeat for each")
	f.own = map[string]bool{}
	flags.VisitAll(func(x *flag.Flag) { f.own[x.Name] = !common[x.Name] })
	return f
}

func list(s string) []string {
	var result []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

// circuit finds an electrical circuit by id or by its name in any language.
func circuit(b *building.Building, wanted string) (string, error) {
	var found []string
	for _, s := range b.Systems {
		if !strings.HasPrefix(s.Type, "elec:") {
			continue
		}
		if s.ID == wanted {
			return s.ID, nil
		}
		if named(s.Named, wanted) {
			found = append(found, s.ID)
		}
	}
	switch len(found) {
	case 0:
		return "", fault.New(fault.Ref, wanted, "no such circuit")
	case 1:
		return found[0], nil
	}
	return "", fault.New(fault.Usage, wanted, "several have this name; give the id: %s", strings.Join(found, ", "))
}

func named(n building.Named, wanted string) bool {
	if n.Name != nil && strings.EqualFold(*n.Name, wanted) {
		return true
	}
	for _, name := range n.Names {
		if strings.EqualFold(name, wanted) {
			return true
		}
	}
	return false
}

// device finds a device by id or label; inside says which box is meant when a label is used in several.
func device(b *building.Building, wanted, inside string) (*building.Device, *building.Board, error) {
	if d, x := b.Device(wanted); d != nil {
		return d, x, nil
	}
	var found *building.Device
	var on *building.Board
	for _, x := range b.Boards {
		for _, d := range x.Devices {
			if strings.EqualFold(board.Label(d), wanted) && (inside == "" || x.Node == inside) {
				if found != nil {
					return nil, nil, fault.New(fault.Usage, wanted, "several boxes have this label; give the id or --board")
				}
				found, on = d, x
			}
		}
	}
	if found == nil {
		return nil, nil, fault.New(fault.Ref, wanted, "no such device")
	}
	return found, on, nil
}

// apply puts the flags that were given over a device.
func (f *deviceFlags) apply(b *building.Building, d *building.Device, inside string) error {
	given := map[string]bool{}
	f.flags.Visit(func(x *flag.Flag) { given[x.Name] = true })
	for name, part := range map[string][2]*string{"kind": {f.kind, &d.Kind}, "label": {f.label, &d.Label}, "text": {f.text, &d.Text},
		"state": {f.state, &d.State}, "note": {f.note, &d.Note}} {
		if given[name] {
			*part[1] = strings.TrimSpace(*part[0])
		}
	}
	if given["char"] {
		d.Characteristic = strings.ToUpper(*f.char)
	}
	if given["rcd-type"] {
		d.ResidualType = strings.ToUpper(*f.rcdType)
	}
	if given["row"] {
		d.Row = *f.row
	}
	if given["slot"] {
		d.Slot = *f.slot
	}
	if given["width"] {
		d.Width = *f.width
	}
	if given["poles"] {
		d.Poles = *f.poles
	}
	if given["rating"] {
		d.Rating = *f.rating
	}
	if given["residual"] {
		d.Residual = *f.residual
	}
	if given["neutral"] {
		d.Neutral = *f.neutral
	}
	if given["phase"] {
		d.Phases = list(strings.ToUpper(*f.phase))
	}
	if given["fed-by"] {
		d.FedBy = ""
		if *f.fedBy != "" {
			front, _, err := device(b, *f.fedBy, inside)
			if err != nil {
				// a feeder in another box
				if front, _, err = device(b, *f.fedBy, ""); err != nil {
					return err
				}
			}
			d.FedBy = front.ID
		}
	}
	if given["circuit"] {
		d.Circuits = nil
		for _, name := range list(*f.circuit) {
			id, err := circuit(b, name)
			if err != nil {
				return err
			}
			d.Circuits = append(d.Circuits, id)
		}
	}
	if given["channel"] {
		d.Channels = nil
		for _, entry := range f.channels {
			name, targets, _ := strings.Cut(entry, "=")
			channel := &building.Channel{Name: strings.TrimSpace(name)}
			for _, target := range list(targets) {
				if b.Node(target) != nil {
					channel.Nodes = append(channel.Nodes, target)
				} else if id, err := circuit(b, target); err == nil {
					channel.Circuits = append(channel.Circuits, id)
				} else if strings.HasPrefix(target, "n-") || strings.HasPrefix(target, "sys-") || fault.CodeOf(err) != fault.Ref {
					return err // a mistyped id must not end up as text
				} else {
					channel.Text = strings.TrimSpace(channel.Text + " " + target)
				}
			}
			d.Channels = append(d.Channels, channel)
		}
	}
	return nil
}

// withBuilding opens the building of a directory to change it; no geometry is derived.
func (a *app) withBuilding(ctx context.Context, args []string, before int, run func(store building.Store, b *building.Building) (result, error)) (r result, err error) {
	dir, err := directory(args, before)
	if err != nil {
		return result{}, err
	}
	store, _, err := a.open(dir)
	if err != nil {
		return result{}, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		return result{}, err
	}
	return run(store, b)
}

// save writes a board after a change and reports it.
func (a *app) save(ctx context.Context, store building.Store, b *building.Building, x building.Board, line string) (result, error) {
	x.Date = today()
	written, err := b.SetBoard(ctx, store, x)
	if err != nil {
		return result{}, err
	}
	return result{data: struct {
		Board *building.Board `json:"board"`
	}{written}, lines: []string{line}, next: "nosquare board list"}, nil
}

func boxNode(b *building.Building, wanted string) (string, error) {
	if b.Node(wanted) != nil {
		return wanted, nil
	}
	var found []string
	for _, s := range b.Systems {
		for _, n := range s.Nodes {
			if named(n.Named, wanted) {
				found = append(found, n.ID)
			}
		}
	}
	switch len(found) {
	case 0:
		return "", fault.New(fault.Ref, wanted, "no such node")
	case 1:
		return found[0], nil
	}
	return "", fault.New(fault.Usage, wanted, "several have this name; give the id: %s", strings.Join(found, ", "))
}

func clone(x *building.Board) building.Board {
	copied := *x
	copied.Devices = slices.Clone(x.Devices)
	return copied
}

func boardAddCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	parts := deviceParts(flags)
	rows := flags.Int("rows", 0, "rows of the box (default: as many as needed)")
	modules := flags.Int("modules", 0, "width of a row in modules (default 12)")
	boxFeed := flags.String("box-fed-by", "", "label of the device in another box that feeds this box")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "board add", "the node of the box is needed, by id or name")
		}
		return a.withBuilding(ctx, args, 1, func(store building.Store, b *building.Building) (result, error) {
			node, err := boxNode(b, args[0])
			if err != nil {
				return result{}, err
			}
			x := building.Board{Node: node, Modules: 12, Rows: 1}
			if have := b.Board(node); have != nil {
				x = clone(have)
			}
			x.Modules, x.Rows = cmp.Or(*modules, x.Modules), cmp.Or(*rows, x.Rows)
			if *boxFeed != "" {
				front, _, err := device(b, *boxFeed, "")
				if err != nil {
					return result{}, err
				}
				x.FedBy = front.ID
			}
			if *parts.kind == "" { // only the box
				device := false
				flags.Visit(func(x *flag.Flag) {
					device = device || !slices.Contains([]string{"rows", "modules", "box-fed-by"}, x.Name) && parts.own[x.Name]
				})
				if device {
					return result{}, fault.New(fault.Usage, "--kind", "a device needs --kind")
				}
				return a.save(ctx, store, b, x, a.t("recorded the box %s", node))
			}
			d := &building.Device{Row: 1}
			if err := parts.apply(b, d, node); err != nil {
				return result{}, err
			}
			if d.Slot == 0 {
				d.Slot = 1
				for _, other := range x.Devices {
					if other.Row == d.Row {
						d.Slot = max(d.Slot, other.Slot+other.Width)
					}
				}
			}
			if *rows == 0 {
				x.Rows = max(x.Rows, d.Row)
			}
			x.Devices = append(x.Devices, d)
			return a.save(ctx, store, b, x, a.t("recorded %s", cmp.Or(d.Label, board.KindName(d.Kind, a.lang))))
		})
	}
}

func boardSetCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	parts := deviceParts(flags)
	inside := flags.String("board", "", "node of the box, when a label is used in several")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "board set", "the label or id of the device is needed")
		}
		return a.withBuilding(ctx, args, 1, func(store building.Store, b *building.Building) (result, error) {
			old, on, err := device(b, args[0], *inside)
			if err != nil {
				return result{}, err
			}
			d := *old
			if err := parts.apply(b, &d, on.Node); err != nil {
				return result{}, err
			}
			x := clone(on)
			x.Devices[slices.Index(x.Devices, old)] = &d
			x.Rows = max(x.Rows, d.Row)
			return a.save(ctx, store, b, x, a.t("recorded %s", board.Label(&d)))
		})
	}
}

func boardRemoveCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	inside := flags.String("board", "", "node of the box, when a label is used in several")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "board remove", "the label or id of the device is needed")
		}
		return a.withBuilding(ctx, args, 1, func(store building.Store, b *building.Building) (result, error) {
			old, on, err := device(b, args[0], *inside)
			if err != nil {
				return result{}, err
			}
			x := clone(on)
			x.Devices = slices.DeleteFunc(x.Devices, func(d *building.Device) bool { return d == old })
			return a.save(ctx, store, b, x, a.t("removed %s", board.Label(old)))
		})
	}
}

// electrical says in a few words what a device is, e.g. "B16, 3-pole".
func electrical(d *building.Device, lang string) string {
	var parts []string
	if d.Rating > 0 {
		parts = append(parts, fmt.Sprintf("%s%g A", d.Characteristic, d.Rating))
	}
	if d.Residual > 0 {
		parts = append(parts, fmt.Sprintf("%g mA", d.Residual))
	}
	if d.ResidualType != "" {
		parts = append(parts, i18n.T(lang, "type %s", d.ResidualType))
	}
	if d.Poles > 1 || d.Neutral {
		text := fmt.Sprintf("%d", max(d.Poles, 1))
		if d.Neutral {
			text += "+N"
		}
		parts = append(parts, i18n.T(lang, "%s-pole", text))
	}
	return strings.Join(parts, ", ")
}

func boardListCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		view := board.Of(d.b, d.r, a.lang)
		out := result{next: "nosquare board print", data: struct {
			Boards []*board.Box `json:"boards"`
		}{view.Boxes}}
		for _, box := range view.Boxes {
			head := []string{box.Name, box.Where, a.t("%d rows of %d modules", box.Rows, box.Modules)}
			if box.FedBy != "" {
				head = append(head, a.t("fed by %s", box.FedBy))
			}
			out.lines = append(out.lines, strings.Join(head, " · "))
			for _, x := range box.Items {
				parts := []string{x.What}
				if e := electrical(x.Device, a.lang); e != "" {
					parts = append(parts, e)
				}
				if len(x.Rooms) > 0 {
					parts = append(parts, strings.Join(x.Rooms, ", "))
				}
				if x.Residual != "" && x.ResidualID != x.Device.ID {
					parts = append(parts, a.t("behind %s", x.Residual))
				}
				if len(x.Phases) > 0 {
					parts = append(parts, strings.Join(x.Phases, "+"))
				}
				out.lines = append(out.lines, fmt.Sprintf("  %d/%-4g %-5s %s", x.Device.Row, x.Device.Slot, board.Label(x.Device), strings.Join(parts, " · ")))
				for _, c := range x.Channels {
					out.lines = append(out.lines, fmt.Sprintf("            %s: %s", c.Name, c.What))
				}
			}
		}
		if len(view.Boxes) == 0 {
			out.lines = []string{a.t("no boxes recorded yet")}
			out.next = "nosquare board add <node> --kind breaker --label F1"
		}
		return out, nil
	})
}

func boardPrintCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	only := flags.String("board", "", "node of one box (default: all)")
	format := flags.String("format", "pdf", "pdf: the sheet for the door; strips: cover strips at 1:1; csv, xlsx: the circuit list")
	height := flags.Float64("strip-height", 0, "height of a cover strip in mm (default 18)")
	landscape := flags.Bool("landscape", false, "paper across")
	title := flags.String("title", "", "heading instead of the name of the box")
	target := flags.String("output", "", "file to write (default: named after the building)")
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		view := board.Of(d.b, d.r, a.lang)
		if len(view.Boxes) == 0 {
			return result{}, fault.New(fault.Ref, "board", "no boxes recorded yet")
		}
		options := board.Print{Landscape: *landscape, Title: *title}
		if *only != "" {
			node, err := boxNode(d.b, *only)
			if err != nil {
				return result{}, err
			}
			options.Boards = []string{node}
		}
		if *height != 0 && *format != "strips" {
			return result{}, fault.New(fault.Usage, "--strip-height", "belongs to --format strips")
		}
		var content bytes.Buffer
		name, next := "-board.pdf", "print it at 100 % and put it into the door of the box"
		var err error
		switch *format {
		case "pdf":
			err = view.WritePDF(&content, options)
		case "strips":
			name, next = "-board-strips.pdf", "print at 100 %, check the line of 100 mm, then cut out the strips"
			err = view.WriteStrips(&content, options, *height)
		case "csv":
			name, next = "-circuits.csv", "nosquare board list"
			err = quantity.TextCSV(&content, a.lang, view.Table(options))
		case "xlsx":
			name, next = "-circuits.xlsx", "nosquare board list"
			err = quantity.TextXLSX(&content, []int{24, 8, 5, 8, 26, 34, 40, 16, 6, 9, 10, 14}, view.Table(options))
		default:
			err = fault.New(fault.Usage, "--format", "has to be pdf, strips, csv or xlsx")
		}
		if err != nil {
			return result{}, err
		}
		file := cmp.Or(*target, filepath.Base(d.root)+name)
		if err := os.WriteFile(file, content.Bytes(), 0o644); err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		return result{data: struct {
			File string `json:"file"`
		}{file}, lines: []string{a.t("wrote %s", file)}, next: next}, nil
	})
}

func boardOffCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	inside := flags.String("board", "", "node of the box, when a label is used in several")
	return a.withResult(1, func(ctx context.Context, d derived, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "board off", "the label or id of the device is needed")
		}
		found, _, err := device(d.b, args[0], *inside)
		if err != nil {
			return result{}, err
		}
		view := board.Of(d.b, d.r, a.lang)
		off := view.Off(found.ID)
		out := result{data: off, next: "nosquare board list"}
		add := func(head string, items []string) {
			if len(items) > 0 {
				out.lines = append(out.lines, head+": "+strings.Join(items, ", "))
			}
		}
		names := func(items []*board.Item) []string {
			var result []string
			for _, x := range items {
				result = append(result, board.Label(x.Device)+" ("+x.What+")")
			}
			return result
		}
		out.lines = []string{a.t("%s feeds according to the record:", board.Label(found))}
		add(a.t("devices"), names(off.Devices))
		add(a.t("circuits"), off.Circuits)
		add(a.t("rooms"), off.Rooms)
		if len(off.Circuits)+len(off.Devices)+len(off.Nodes) == 0 {
			out.lines = append(out.lines, a.t("nothing recorded, which does not mean nothing"))
		}
		add(a.t("also fed from elsewhere, switching %s off may not be enough", board.Label(found)), names(off.AlsoFedBy))
		out.lines = append(out.lines, board.Notice(a.lang))
		return out, nil
	})
}

func boardForCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(1, func(ctx context.Context, d derived, args []string) (result, error) {
		if len(args) == 0 {
			return result{}, fault.New(fault.Usage, "board for", "the node is needed, by id or name")
		}
		node, err := boxNode(d.b, args[0])
		if err != nil {
			return result{}, err
		}
		view := board.Of(d.b, d.r, a.lang)
		chains := view.For(node)
		out := result{data: struct {
			Node   string          `json:"node"`
			Chains [][]*board.Item `json:"chains"`
		}{node, chains}, next: "nosquare board off <label>"}
		for _, chain := range chains {
			var parts []string
			for _, x := range chain {
				part := board.Mark(x.Device) + " " + x.Kind
				if r := board.Rating(x.Device); r != "" {
					part += " " + r
				}
				parts = append(parts, part+" ["+view.Box(x.Board).Name+"]")
			}
			out.lines = append(out.lines, strings.Join(parts, " ← "))
		}
		if len(chains) == 0 {
			out.lines = []string{a.t("no device is recorded for %s; it may still be live", node)}
		}
		out.lines = append(out.lines, board.Notice(a.lang))
		return out, nil
	})
}

func boardPhasesCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		view := board.Of(d.b, d.r, a.lang)
		loads := view.Loads()
		out := result{data: struct {
			Phases []board.Load `json:"phases"`
		}{loads}, next: "nosquare prop set <id> elec.power=<watt>"}
		for _, l := range loads {
			out.lines = append(out.lines, a.t("%s: %d W recorded for %d of %d consumers", l.Phase, int(math.Round(l.Watt)), l.Known, l.Total))
		}
		return out, nil
	})
}
