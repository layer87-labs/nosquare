package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/advice"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/skill"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

const maxReturned = 32 << 20

func today() string { return time.Now().Format("2006-01-02") }

// withCatalogue opens the building around a directory and lists what can be measured.
func (a *app) withCatalogue(ctx context.Context, dir string, do func(*storage.Dir, string, *survey.Catalogue) (result, error)) (r result, err error) {
	store, root, err := a.open(dir)
	if err != nil {
		return result{}, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	c, err := survey.Open(ctx, store)
	if err != nil {
		return result{}, err
	}
	c.Building.Config.Locale = a.lang // --lang or the building's own
	return do(store, root, c)
}

func roomID(c *survey.Catalogue, name string) (string, error) {
	found, err := c.FindRooms([]string{name})
	if err != nil || len(found) != 1 {
		return "", fault.New(fault.Ref, "--room", "%q does not name one room: %v", name, err)
	}
	for id := range found {
		return id, nil
	}
	return "", nil
}

func planCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	output := flags.String("o", "", "output file; default: sheets/<date>-<sheet id>.pdf in the building")
	priority := flags.Int("priority", 2, "1 minimal, 2 normal, 3 full")
	rooms := flags.String("rooms", "", "comma separated room names or ids")
	missing := flags.Bool("missing-only", false, "leave out what has been measured and ask only what a drawing needs; default once a room has measurements")
	date := flags.String("date", today(), "printed on the sheet")
	outdoors := flags.Bool("plot", false, "the sheet for outdoors: points of the plot, distances from house corners, depth of lines")
	return func(ctx context.Context, args []string) (result, error) {
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		if *outdoors {
			if err := survey.CheckDate(*date); err != nil {
				return result{}, err
			}
			all := false
			flags.Visit(func(f *flag.Flag) { all = all || f.Name == "missing-only" && !*missing })
			return a.plotSheet(ctx, dir, *output, *date, all)
		}
		if *priority < 1 || *priority > 3 {
			return result{}, fault.New(fault.Usage, "--priority", "is 1, 2 or 3")
		}
		if err := survey.CheckDate(*date); err != nil {
			return result{}, err
		}
		store, root, err := a.open(dir)
		if err != nil {
			return result{}, err
		}
		return func() (r result, err error) {
			defer func() { err = errors.Join(err, store.Close()) }()
			// a large building makes much garbage; collecting it sooner keeps the peak low at no cost in time
			defer debug.SetGCPercent(debug.SetGCPercent(50))
			request := advice.SheetRequest{Priority: *priority, Date: *date, Locale: a.lang}
			for _, name := range strings.Split(*rooms, ",") {
				if strings.TrimSpace(name) != "" {
					request.Rooms = append(request.Rooms, name)
				}
			}
			flags.Visit(func(f *flag.Flag) {
				if f.Name == "missing-only" {
					request.MissingOnly = missing
				}
			})
			made, err := advice.Sheet(ctx, store, request)
			if err != nil {
				return result{}, err
			}
			c, sheet, linked := made.Catalogue, made.Record, made.Linked
			target := *output
			if target == "" {
				name := "sheets/" + *date + "-" + sheet.ID + ".pdf"
				target, err = filepath.Join(root, name), store.Write(ctx, name, made.PDF)
			} else {
				err = os.WriteFile(target, made.PDF, 0o644)
			}
			if err != nil {
				return result{}, fault.Wrap(fault.IO, target, err)
			}
			if err := sheet.Save(ctx, store); err != nil {
				return result{}, err
			}
			lines := []string{a.t("wrote %s", target),
				a.t("sheet %s: %d fields on %d pages", sheet.ID, sheet.Asked(), sheet.Pages)}
			unplaced := []string{}
			for _, r := range c.UnplacedRooms() {
				unplaced = append(unplaced, r.ID)
				lines = append(lines, a.t("WARNING %s: corners without approximate position, so its plan is only a sketch and its corner numbers are arbitrary; add coordinate observations first", r.ID))
			}
			if made.Unplanned {
				lines = append(lines, a.t("note    more than %d rooms: all that is missing is asked; choose rooms for the shortest list", advice.PlannedRooms))
			}
			for _, id := range linked.Added {
				lines = append(lines, a.t("added   %s: its edges on the far face, so that the sheet asks through the door", id))
			}
			unlinked := []string{}
			for _, o := range c.UnlinkedDoors() {
				unlinked = append(unlinked, o.ID)
				why, ok := linked.Skipped[o.ID]
				if !ok {
					why = i18n.M("its wall is unknown")
				}
				lines = append(lines, a.t("note    %s: no crosswise measures, %s", o.ID, why.In(a.lang)))
			}
			return result{
				data: struct {
					File     string   `json:"file"`
					Sheet    string   `json:"sheet"`
					Pages    int      `json:"pages"`
					Fields   int      `json:"fields"`
					Linked   []string `json:"doors_linked"`
					Unlinked []string `json:"doors_without_outside_jambs"`
					Unplaced []string `json:"rooms_without_positions"`
				}{target, sheet.ID, sheet.Pages, sheet.Asked(), append([]string{}, linked.Added...), unlinked, unplaced},
				lines: lines,
				next:  "fill it in, then nosquare obs import <file.pdf>",
			}, nil
		}()
	}
}

func readLimited(file string) ([]byte, error) {
	opened, err := os.Open(file)
	if err != nil {
		return nil, fault.Wrap(fault.IO, file, err)
	}
	defer func() { _ = opened.Close() }() // only read
	data, err := io.ReadAll(io.LimitReader(opened, maxReturned+1))
	if err != nil {
		return nil, fault.Wrap(fault.IO, file, err)
	}
	if len(data) > maxReturned {
		return nil, fault.New(fault.Limit, file, "is larger than %d MiB", maxReturned>>20)
	}
	return data, nil
}

// readEntries reads `{"<field number or key>": "370" | {"value": …}}`, optionally below "values", in file order.
func readEntries(data []byte, place string) ([]survey.Named, error) {
	node, err := canon.ParseJSON(data, place)
	if err != nil {
		return nil, err
	}
	if inner := node.Get("values"); inner != nil {
		node = inner
	}
	if node.Kind != canon.Map {
		return nil, fault.New(fault.Schema, place, "is not an object of values")
	}
	var out []survey.Named
	for i, name := range node.Keys {
		v, named := node.Items[i], survey.Named{Name: name}
		if v.Kind != canon.Map {
			if v.Kind != canon.String && v.Kind != canon.Number {
				return nil, fault.New(fault.Schema, place, "%s: a value is text, a number or an object", name)
			}
			named.Value = v.Text
		} else {
			for k, key := range v.Keys {
				field := v.Items[k]
				switch key {
				case "value":
					named.Value = field.Text
				case "from":
					named.From = field.Text
				case "to":
					named.To = field.Text
				case "qualifier":
					named.Qualifier = field.Text
				case "assumed":
					named.Assumed = field.Text == "true"
				default:
					return nil, fault.New(fault.Schema, place, "%s: unknown property %q", name, key)
				}
			}
		}
		out = append(out, named)
	}
	return out, nil
}

type importData struct {
	*survey.ImportResult
	Added    []string         `json:"added"`
	Rows     []*canon.Node    `json:"rows"`
	Findings []survey.Finding `json:"findings"`
}

func importCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	values := flags.String("values", "", `JSON file: {"<field number or key>": "370" or {"value": …, "from": …, "to": …}}`)
	sheetID := flags.String("sheet", "", "sheet id of the footer; default: the latest")
	confirmed := flags.Bool("confirmed", false, "accept every doubtful value; only after a person said so")
	confirm := map[string]bool{}
	flags.Func("confirm", "accept one doubtful value, by key; repeatable", func(s string) error {
		confirm[s] = true
		return nil
	})
	dry := flags.Bool("dry-run", false, "write nothing")
	by := flags.String("by", "", "who measured")
	date := flags.String("date", today(), "day of the measurements")
	return func(ctx context.Context, args []string) (result, error) {
		file := ""
		// `obs import --values v.json <directory>` has no file argument
		if len(args) > 0 {
			if info, err := os.Stat(args[0]); *values == "" || err != nil || !info.IsDir() {
				file, args = args[0], args[1:]
			}
		}
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		if file == "" && *values == "" {
			return result{}, fault.New(fault.Usage, "obs import", "give a returned file or --values")
		}
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
			returned, id := &survey.Returned{}, *sheetID
			var data []byte
			if file != "" {
				if data, err = readLimited(file); err != nil {
					return result{}, err
				}
				if returned, err = survey.ReadReturned(file, data); err != nil {
					return result{}, err
				}
				if returned.Building != "" && returned.Building != c.Building.Info.ID {
					return result{}, fault.New(fault.Sheet, file, "sheet of %s, this is %s", returned.Building, c.Building.Info.ID)
				}
				if id == "" {
					id = returned.Sheet
				}
			}
			record, err := survey.LoadSheet(ctx, store, id)
			if err != nil {
				return result{}, err
			}
			if record == nil && id != "" { // names of fields can be the same in another building
				return result{}, fault.New(fault.Sheet, id, "this building does not know the sheet %s", id)
			}
			entries := survey.Fields(returned.Values, record)
			if *values != "" {
				if data, err = readLimited(*values); err != nil {
					return result{}, err
				}
				more, err := readEntries(data, *values)
				if err != nil {
					return result{}, err
				}
				entries = append(entries, more...)
			} else if returned.Handwriting {
				return byEye(a, file, record, returned.Ink), nil
			}
			imported, err := c.Import(ctx, store, entries, survey.ImportOptions{
				Evidence: survey.Evidence(data), Date: *date, By: *by, Confirmed: *confirmed, Confirm: confirm,
				DryRun: *dry, Record: record,
			})
			if err != nil {
				return result{}, err
			}
			after := c
			if !*dry && len(imported.Added)+len(imported.Found) > 0 {
				if after, err = survey.Open(ctx, store); err != nil {
					return result{}, err
				}
			}
			locale := c.Building.Config.Locale
			if record != nil && record.Locale != "" && a.lang == "" {
				locale = record.Locale
			}
			return importReport(a, imported, after.Findings(locale), *dry, returned.Ink), nil
		})
	}
}

func mm(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64) + " mm"
}

func importReport(a *app, r *survey.ImportResult, findings []survey.Finding, dry, ink bool) result {
	var lines []string
	for _, v := range r.Readings {
		lines = append(lines, strings.TrimRight(a.t("read    %s: %q -> %s %s", v.Key, v.Text, mm(v.Value), a.t(v.Note)), " "))
	}
	for _, id := range r.Found {
		if id == "new" {
			lines = append(lines, a.t("a found line would be written down"))
		} else {
			lines = append(lines, a.t("found line written down: %s", id))
		}
	}
	for _, h := range r.Held {
		expected := ""
		if h.Expected != nil {
			expected = a.t(", expected about %s", mm(h.Expected))
		}
		lines = append(lines, a.t("HELD    %s: %q %s%s", h.Key, h.Text, a.t(h.Reason), expected))
	}
	for _, id := range r.Points {
		lines = append(lines, a.t("added %s", id))
	}
	for _, v := range r.Remarks {
		lines = append(lines, a.t("remark  %s", v))
	}
	contradiction := false
	for _, f := range findings {
		contradiction = contradiction || f.Severity == "error"
		lines = append(lines, fmt.Sprintf("%-7s %s", a.t(f.Severity), f.Message))
	}
	if len(findings) == 0 {
		lines = append(lines, a.t("no contradictions among the measured values"))
	}
	verb := "added"
	if dry {
		verb = "would add"
	}
	lines = append(lines, a.t("%s %d, unchanged %d, held %d", a.t(verb), len(r.Added), len(r.Unchanged), len(r.Held)))
	if ink {
		lines = append(lines, a.t("the PDF also has ink annotations: read the file and look at them"))
	}
	out := result{lines: lines, next: "nosquare derive, then nosquare plan --missing-only"}
	switch {
	case len(r.Held) > 0:
		out.next = "read the held values back to the person; repeat with --confirm KEY only for those they confirm"
	case contradiction:
		out.next = "nosquare plan --missing-only puts the values to measure again on the first page"
	}
	switch {
	case len(r.Held) > 0 || contradiction:
		out.code = exitFindings
	case len(r.Added)+len(r.Unchanged) == 0:
		out.code = exitNothing
		out.next = "nothing in this input is a value: check the file or ask for the numbers"
	}
	data := importData{ImportResult: r, Added: []string{}, Rows: r.Added, Findings: findings}
	for _, row := range r.Added {
		if id := row.Get("id"); id != nil {
			data.Added = append(data.Added, id.Text)
		}
	}
	out.data = data
	return out
}

// byEye is the answer to a flattened, hand-written or photographed sheet: a person or a model reads the file itself.
func byEye(a *app, file string, record *survey.Sheet, ink bool) result {
	reason := "no field values, flattened or photographed"
	if ink {
		reason = "no field values, but ink annotations"
	}
	fields := []survey.SheetField{}
	if record != nil {
		fields = record.Fields
	}
	lines := []string{a.t("nothing machine readable: %s", a.t(reason)), a.t("open and read %s", file)}
	for _, f := range fields {
		lines = append(lines, a.t("%4d  page %d  %s  [%s]", f.Number, f.Page, f.Label, f.Name))
	}
	return result{code: exitNothing, lines: lines,
		data: struct {
			Handwriting bool                `json:"handwriting"`
			File        string              `json:"file"`
			Expected    []survey.SheetField `json:"expected"`
		}{true, file, fields},
		next: `read the values, read them back, then nosquare obs import <file> --values read.json ({"<number>": "370"})`,
	}
}

func parseCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	room := flags.String("room", "", "room name or id, when the text does not name it")
	sheetID := flags.String("sheet", "", "sheet id, for field numbers; default: the latest")
	return func(ctx context.Context, args []string) (result, error) {
		if len(args) < 1 {
			return result{}, fault.New(fault.Usage, "obs parse", "give the dictated text")
		}
		text := args[0]
		if fixture := survey.ParseFixture(text); fixture != nil {
			next := "read it back, then nosquare fixture add"
			// "the left corner of the top wall" needs the room, for its corner numbers
			if fixture.Side != "" && *room != "" && len(args) > 1 {
				if err := a.resolve(ctx, args, *room, fixture); err != nil {
					return result{}, err
				}
			}
			if fixture.Question != "" {
				fixture.Question = fixture.Ask(a.lang)
				next = fixture.Question
			}
			node, err := canon.FromValue(fixture)
			if err != nil {
				return result{}, err
			}
			var lines []string
			for i, key := range node.Keys {
				if v := node.Items[i]; v.Kind != canon.Null {
					value, err := v.MarshalJSON()
					if err != nil {
						return result{}, err
					}
					lines = append(lines, key+": "+string(value))
				}
			}
			return result{data: struct {
				Fixture *survey.Fixture `json:"fixture"`
			}{fixture}, lines: lines, next: next}, nil
		}
		if about, err := a.fittings(ctx, args); about != nil || err != nil {
			if err != nil {
				return result{}, err
			}
			return *about, nil
		}
		if about, err := a.properties(ctx, args); about != nil || err != nil {
			if err != nil {
				return result{}, err
			}
			return *about, nil
		}
		dictation := survey.Parse(text)
		if len(args) == 1 {
			var lines []string
			for _, v := range dictation.Values {
				readings := make([]string, len(v.Candidates))
				for i, c := range v.Candidates {
					readings[i] = c.Reading
				}
				lines = append(lines, v.Heard+": "+strings.Join(readings, " | "))
			}
			return result{data: struct {
				Values []survey.Value `json:"values"`
			}{dictation.Values}, lines: lines, code: nothing(len(dictation.Values)),
				next: "give the building directory to assign the values"}, nil
		}
		dir, err := directory(args, 1)
		if err != nil {
			return result{}, err
		}
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
			id := ""
			if *room != "" {
				if id, err = roomID(c, *room); err != nil {
					return result{}, err
				}
			}
			record, err := survey.LoadSheet(ctx, store, *sheetID)
			if err != nil {
				return result{}, err
			}
			p := c.Propose(dictation, id, record)
			room := p.Room
			if room == "" {
				room = a.t("? (not recognised; repeat with --room)")
			}
			lines := []string{a.t("room    %s", room)}
			for _, x := range p.Assignments {
				lines = append(lines, strings.TrimRight(fmt.Sprintf("%s: %s %s", x.Label, mm(x.Value), a.t(x.Note)), " "))
			}
			for _, x := range p.Ambiguous {
				readings := make([]string, len(x.Candidates))
				for i, c := range x.Candidates {
					readings[i] = c.Reading
				}
				label := x.Label
				if label == "" {
					label = "?"
				}
				lines = append(lines, a.t("ASK     %s %q: %s", label, x.Heard, strings.Join(readings, " | ")))
			}
			for _, u := range p.Unassigned {
				lines = append(lines, a.t("UNUSED  %q", u.Heard))
			}
			return result{data: p, lines: lines, code: nothing(len(p.Assignments) + len(p.Ambiguous)),
				next: "read this back; after a yes save the JSON and nosquare obs import --values <file>"}, nil
		})
	}
}

func (a *app) resolve(ctx context.Context, args []string, room string, fixture *survey.Fixture) error {
	dir, err := directory(args, 1)
	if err != nil {
		return err
	}
	_, err = a.withCatalogue(ctx, dir, func(_ *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
		id, err := roomID(c, room)
		if err != nil {
			return result{}, err
		}
		for _, r := range c.Rooms() {
			if r.ID == id {
				fixture.Resolve(r)
			}
		}
		return result{}, nil
	})
	return err
}

var wallMarks = regexp.MustCompile(`^([0-9A-Za-z]+)-([0-9A-Za-z]+)$`)

func wallFlag(value string) ([2]string, error) {
	m := wallMarks.FindStringSubmatch(value)
	if m == nil {
		return [2]string{}, fault.New(fault.Usage, "--wall", "give two corner numbers like 1-2")
	}
	return [2]string{m[1], m[2]}, nil
}

func pointCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	room := flags.String("room", "", "room name or id (required)")
	wall := flags.String("wall", "", "corner numbers, e.g. 1-2; the distance counts from the first (required)")
	at := flags.Float64("at", 0, "cm from the first corner (required)")
	to := flags.String("to", "", "corner the diagonal will be measured to")
	date := flags.String("date", today(), "day of the measurement")
	return func(ctx context.Context, args []string) (result, error) {
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		ends, err := wallFlag(*wall)
		if err != nil {
			return result{}, err
		}
		if !(*at > 0 && *at < 100000) {
			return result{}, fault.New(fault.Usage, "--at", "is a length in cm")
		}
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
			id, err := roomID(c, *room)
			if err != nil {
				return result{}, err
			}
			mark, err := c.AddPoint(ctx, store, id, ends, *at*10, *to, *date)
			if err != nil {
				return result{}, err
			}
			return result{data: mark, lines: []string{a.t("added %s", mark.Point)},
				next: "nosquare plan --missing-only asks for the diagonal from the mark"}, nil
		})
	}
}

func fixtureCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	var f survey.NewFixture
	flags.StringVar(&f.Room, "room", "", "room name or id (required)")
	flags.StringVar(&f.Type, "type", "core:chimney", "element type")
	flags.StringVar(&f.Name, "name", "", "display name")
	wall := flags.String("wall", "", "corner numbers of the wall it stands against, e.g. 2-3 (required)")
	flags.StringVar(&f.Corner, "from-corner", "", "corner the distance is measured from (required)")
	distance := flags.Float64("distance", -1, "cm (required)")
	flags.StringVar(&f.Edge, "edge", "", "near or far: which side of the thing the distance reaches (required)")
	width := flags.Float64("width", 0, "cm, along the wall (required)")
	depth := flags.Float64("depth", 0, "cm, into the room (required, but not for a roof window)")
	height := flags.Float64("height", 0, "cm; default: room height, needed for a niche and for a roof window, whose height goes up the slope")
	sill := flags.Float64("sill", 0, "cm; niche or roof window: floor to its lower edge")
	flags.BoolVar(&f.Assumed, "assumed", false, "estimated from a photo or plan, not measured")
	flags.StringVar(&f.Evidence, "evidence", "", "what it was taken from")
	flags.StringVar(&f.Date, "date", today(), "day of the measurement")
	return func(ctx context.Context, args []string) (result, error) {
		dir, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		if f.Wall, err = wallFlag(*wall); err != nil {
			return result{}, err
		}
		for _, v := range []float64{*distance, *width, *depth, *height, *sill} {
			if !(v >= 0 && v < 100000) {
				return result{}, fault.New(fault.Usage, "", "--distance, --width and --depth are required lengths in cm")
			}
		}
		f.Distance, f.Width, f.Depth, f.Height = *distance*10, *width*10, *depth*10, *height*10
		f.Sill = *sill * 10
		return a.withCatalogue(ctx, dir, func(store *storage.Dir, _ string, c *survey.Catalogue) (result, error) {
			if f.Room, err = roomID(c, f.Room); err != nil {
				return result{}, err
			}
			added, err := c.AddFixture(ctx, store, f)
			if err != nil {
				return result{}, err
			}
			return result{data: added,
				lines: []string{a.t("added %s, centre %.0f mm from the corner", added.Element, added.Along)},
				next:  "nosquare derive, then nosquare plan --missing-only"}, nil
		})
	}
}

var skillVersion = regexp.MustCompile(`(?m)^version: .*$`)

func skillCommand(a *app, _ *flag.FlagSet) func(context.Context, []string) (result, error) {
	return func(ctx context.Context, args []string) (r result, err error) {
		if len(args) != 1 {
			return result{}, fault.New(fault.Usage, "skill install", "give the building directory")
		}
		store, err := storage.OpenDir(args[0])
		if err != nil {
			return result{}, fault.Wrap(fault.IO, args[0], err)
		}
		defer func() { err = errors.Join(err, store.Close()) }()
		const target = ".claude/skills/nosquare"
		names, err := fs.Glob(skill.Files, "nosquare/*.md")
		if err != nil {
			return result{}, err
		}
		for _, name := range names {
			data, err := skill.Files.ReadFile(name)
			if err != nil {
				return result{}, err
			}
			if path.Base(name) == "SKILL.md" {
				data = skillVersion.ReplaceAll(data, []byte("version: "+nosquare.Version))
			}
			if err := store.Write(ctx, target+"/"+path.Base(name), data); err != nil {
				return result{}, fault.Wrap(fault.IO, target, err)
			}
		}
		where := filepath.Join(args[0], target)
		return result{data: struct {
			Directory string `json:"directory"`
		}{where}, lines: []string{a.t("installed %s", where)}, next: "start the agent in the building directory"}, nil
	}
}

// nothing is the exit code when an input held no value at all.
func nothing(found int) int {
	if found == 0 {
		return exitNothing
	}
	return 0
}
