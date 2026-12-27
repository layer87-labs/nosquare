package survey

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"math"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare/advice"
	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

// What comes out of a building on paper, and what comes back: measuring sheets and drawings.

const (
	maxPages   = 60  // of drawings in one document
	maxForeign = 100 // fields in a returned PDF that no sheet of the building has
)

// MaxForm is the size of the form with which the browser sends back the values of a sheet it has shown.
const MaxForm = 1 << 20

// OutlineStorey is a storey to choose from.
type OutlineStorey struct {
	ID    string        `json:"id"`
	Name  string        `json:"name"`
	Rooms []OutlineRoom `json:"rooms"`
}

// OutlineRoom is a room to choose.
type OutlineRoom struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SheetArgs choose what a measuring sheet asks.
type SheetArgs struct {
	Storey     string   `json:"storey,omitempty" jsonschema:"only this storey, e.g. s-ground"`
	Rooms      []string `json:"rooms,omitempty" jsonschema:"only these rooms, ids or names"`
	Everything bool     `json:"everything,omitempty" jsonschema:"everything again; default: only what is still missing"`
	Outside    bool     `json:"outside,omitempty" jsonschema:"the sheet for the plot instead: points outside by their distances from corners of the house, heights of the terrain and depths of lines"`
}

// SheetAnswer describes a new sheet. Record is what a later import needs to know about it.
type SheetAnswer struct {
	ID     string          `json:"id"`
	Fields int             `json:"fields"`
	Pages  int             `json:"pages"`
	Record json.RawMessage `json:"record"`
}

// WallsOfRoom is the type of drawing with the walls of one room.
const WallsOfRoom = "room"

// PanelsOnRoof is the type of drawing with the rafters below solar panels, one page for each field.
const PanelsOnRoof = "panels"

// Drawings are the types of drawings a page offers for the whole building.
var Drawings = []string{"plan", "section", "elevation", "site", "outdoor"}

// DrawArgs choose a drawing.
type DrawArgs struct {
	Type      string `json:"type,omitempty" jsonschema:"plan (default), section, elevation, site (the house on its plot), outdoor (the lines outside with their depths and trenches), panels (every field of solar panels, planned ones too, with the recorded rafters below it and their distances, no rails or hooks) or room (all walls of one room unrolled, with the lines found in them from either side; needs room)"`
	Room      string `json:"room,omitempty" jsonschema:"for the type room: the id of the room, e.g. r-kitchen"`
	Storey    string `json:"storey,omitempty" jsonschema:"only this storey, for plans"`
	Furniture bool   `json:"furniture,omitempty" jsonschema:"show furniture and other free objects"`
	Plot      bool   `json:"plot,omitempty" jsonschema:"floor plans, sections and elevations show the plot around the house too"`
	Planned   bool   `json:"planned,omitempty" jsonschema:"also draw planned lines and devices"`
	Battens   bool   `json:"battens,omitempty" jsonschema:"for the type panels: also draw the counter battens and battens recorded among the layers of the roof"`
	Field     string `json:"field,omitempty" jsonschema:"for the type panels: only this field, by its id in read_plan"`
}

// DrawingAnswer comes with a drawing.
type DrawingAnswer struct {
	Room string `json:"room,omitempty"` // the name of the room whose walls it shows
	Side string `json:"side,omitempty"` // the side of the roof of the one field of solar panels it shows
}

// Known fills in the default, and drops a storey where it has no meaning.
func (a DrawArgs) Known() DrawArgs {
	if a.Type == "" && a.Room != "" {
		a.Type = WallsOfRoom
	}
	a.Type = cmp.Or(a.Type, Drawings[0])
	if a.Type != Drawings[0] {
		a.Storey = ""
	}
	if a.Type == WallsOfRoom {
		a.Plot = false
	} else {
		a.Room = ""
	}
	return a
}

// ReturnedArgs come with a filled sheet (Tool.PDF).
type ReturnedArgs struct {
	Date  string `json:"date"`
	By    string `json:"by"`
	Sheet string `json:"sheet"`
}

// PaperValue is one value of a sheet, for somebody who compares it with the paper.
type PaperValue struct {
	Key      string   `json:"key"`
	Number   int      `json:"number"` // 0 when the sheet does not know the field
	Room     string   `json:"room"`
	Label    string   `json:"label"`
	Text     string   `json:"text"`
	Value    *float64 `json:"value"` // mm
	Expected *float64 `json:"expected"`
	Note     string   `json:"note"`
	Reason   string   `json:"reason"` // why it is held back
}

// Doubtful tells whether a person can take the value nevertheless.
func (v PaperValue) Doubtful() bool {
	switch v.Reason {
	case "unknown_field", "unreadable", "unreadable_kind", "unreadable_wall", "point_without_name", "unknown_point", "name_of_the_house", "name_twice", "measured_twice":
		return false
	}
	return true
}

// ReturnedAnswer is the preview of an import. Nothing has been changed.
type ReturnedAnswer struct {
	Sheet       string           `json:"sheet"`
	Evidence    string           `json:"evidence"`
	Handwriting bool             `json:"handwriting"` // there is nothing but ink
	Ink         bool             `json:"ink"`         // there is ink beside the values
	Entries     []ImportEntry    `json:"entries"`
	Accepted    []PaperValue     `json:"accepted"`
	Held        []PaperValue     `json:"held"`
	Unchanged   int              `json:"unchanged"`
	FoundLines  []string         `json:"found_lines"` // lines somebody came across, where they were seen
	Remarks     []string         `json:"remarks"`
	Heights     []PaperHeight    `json:"heights"`  // of which an assumption leaves little
	Findings    []survey.Finding `json:"findings"` // contradictions that the accepted values lead to
}

// PaperHeight is a height that the model hardly follows, because a floor is assumed to lie as high as its storey.
type PaperHeight struct {
	PaperValue
	Comes  *float64 `json:"comes"`  // mm, what the model takes
	Floor  string   `json:"floor"`  // the room whose floor is held
	Follow bool     `json:"follow"` // whether that floor can follow as a whole
}

func plainAnswer(answer any) (*Result, error) {
	data, err := json.Marshal(answer)
	return &Result{Answer: data}, err
}

func (j *job) catalogue(ctx context.Context, now *state) (*survey.Catalogue, error) {
	c, err := survey.NewCatalogue(ctx, now.b, survey.FactsFrom(now.b, now.result))
	if err != nil {
		return nil, err
	}
	c.Derived = now.result
	if j.Input.Tool.Language != "" {
		c.Building.Config.Locale = j.Input.Tool.Language
	}
	return c, nil
}

func (j *job) outline(ctx context.Context, now *state) (*Result, error) {
	list, err := j.storeys(ctx, now)
	if err != nil {
		return nil, err
	}
	return plainAnswer(list)
}

func (j *job) storeys(ctx context.Context, now *state) ([]OutlineStorey, error) {
	c, err := j.catalogue(ctx, now)
	if err != nil {
		return nil, err
	}
	name := j.names(now)
	list := []OutlineStorey{}
	for _, s := range c.Storeys {
		storey := OutlineStorey{ID: s.ID, Name: name(s.ID, s.Name), Rooms: []OutlineRoom{}}
		for _, r := range s.Rooms {
			storey.Rooms = append(storey.Rooms, OutlineRoom{r.ID, name(r.ID, r.Name)})
		}
		list = append(list, storey)
	}
	return list, nil
}

// names returns the names of storeys and rooms in the language of the person, if they have one.
func (j *job) names(now *state) func(id, name string) string {
	own := map[string]string{}
	for _, s := range now.b.Storeys {
		own[s.ID] = s.Names[j.Input.Tool.Language]
		for _, r := range s.Rooms {
			own[r.ID] = r.Names[j.Input.Tool.Language]
		}
	}
	return func(id, name string) string { return short(harmlessText(cmp.Or(own[id], name, id))) }
}

// linked gives doors the edges on their far side, so that a sheet can ask through them. It leads to the same names
// every time, so that an import finds what the sheet has asked although nothing was stored in between.
func (j *job) linked(ctx context.Context, now *state) (*survey.Catalogue, *storage.Memory, *state, error) {
	c, err := j.catalogue(ctx, now)
	if err != nil {
		return nil, nil, nil, err
	}
	memory := storage.NewMemory(now.files)
	added, err := c.LinkDoors(ctx, memory)
	if err != nil || len(added.Added) == 0 {
		return c, memory, now, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, nil, nil, err
	}
	next, err := j.open(ctx, files)
	if err != nil {
		return nil, nil, nil, err
	}
	c, err = j.catalogue(ctx, next)
	return c, memory, next, err
}

// sheet draws a measuring sheet.
func (j *job) sheet(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args SheetArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	if args.Outside {
		return j.sheetOutside(ctx, now, args.Everything)
	}
	if args.Storey != "" && len(args.Rooms) == 0 {
		at := slices.IndexFunc(now.b.Storeys, func(s *building.Storey) bool { return s.ID == args.Storey })
		if at < 0 {
			return nil, fault.New(fault.Ref, args.Storey, "no such storey")
		}
	}
	if args.Storey != "" && len(args.Rooms) == 0 {
		for _, s := range now.b.Storeys {
			if s.ID != args.Storey {
				continue
			}
			for _, r := range s.Rooms {
				args.Rooms = append(args.Rooms, r.ID)
			}
		}
		if len(args.Rooms) == 0 {
			return nil, fault.New(fault.Empty, args.Storey, "this storey has no rooms")
		}
	}
	if !slices.ContainsFunc(now.b.Storeys, func(s *building.Storey) bool { return len(s.Rooms) > 0 }) {
		return nil, fault.New(fault.Empty, "", "this building has no rooms yet")
	}
	request := advice.SheetRequest{Rooms: args.Rooms, Date: t.day(), Locale: t.Language}
	if args.Everything {
		request.MissingOnly = new(bool)
	}
	// Doors get their far edges in this memory only. An import finds the same ones again, see linked.
	made, err := advice.Sheet(ctx, storage.NewMemory(now.files), request)
	if err != nil {
		return nil, err
	}
	sheet, out := made.Record, made.PDF
	if !slices.ContainsFunc(sheet.Fields, func(f survey.SheetField) bool {
		return !strings.HasPrefix(f.Name, "notes|") && !strings.HasPrefix(f.Name, "found|")
	}) {
		return nil, fault.New(fault.Empty, "", "nothing is missing; ask everything to measure again")
	}
	return sheetMade(sheet, out)
}

// sheetOutside is the sheet for the plot.
func (j *job) sheetOutside(ctx context.Context, now *state, all bool) (*Result, error) {
	c, err := j.catalogue(ctx, now)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	sheet, err := c.PlotSheet(&out, c.Building.Config.Locale, j.Input.Tool.day(), all)
	if err != nil {
		return nil, err
	}
	return sheetMade(sheet, out.Bytes())
}

// foundField takes the key of a value in a found row of a sheet apart: found|<room>|<what>.
func foundField(key string) (room, what string, ok bool) {
	tail, ok := strings.CutPrefix(key, "found|")
	if !ok {
		return "", "", false
	}
	return strings.Cut(tail, "|")
}

// outsideLabels names the values of a sheet for the plot by what people call its points: "D–S1", "W1, depth".
func outsideLabels(lang string, b *building.Building, record *survey.Sheet, values []survey.Named) func(key string) string {
	var printed map[string]string
	if record != nil {
		printed = record.Places
	}
	places, rows := plot.RecordedPlaces(printed, b), map[string]string{}
	for _, v := range values {
		if row, new := strings.CutSuffix(v.Name, "|name"); new && strings.HasPrefix(row, "plot|") {
			rows[row] = v.Value
			if id := "p-" + strings.ToLower(v.Value); b.Point(id) == nil {
				places.Name(v.Value, id)
			}
		}
	}
	level := func(point string) string { return point + ", " + i18n.T(lang, "height of the terrain") }
	outdoors := func(id string) bool { return b.Outside(id) || b.Point(id) == nil && strings.HasPrefix(id, "p-") }
	label := func(id string) string {
		if outdoors(id) {
			return places.Label(id)
		}
		return strings.ToUpper(places.Label(id)) // a letter; the sheet keeps names in small ones
	}
	return func(key string) string {
		parts := strings.Split(key, "|")
		if len(parts) < 3 {
			return ""
		}
		switch kind, one, two := parts[0], parts[1], parts[2]; {
		case kind == "plot":
			row := cmp.Or(rows[kind+"|"+one], strings.TrimPrefix(one, "p-"))
			switch two {
			case "depth":
				return row + ", " + i18n.T(lang, "depth")
			case "level":
				return level(row)
			}
			return row
		case kind == "distance" && (outdoors(one) || outdoors(two)):
			return label(one) + "–" + label(two)
		case kind == "dimension" && two == "depth" && outdoors(one):
			return label(one) + ", " + i18n.T(lang, "depth")
		case kind == "transfer" && (outdoors(one) || outdoors(two)):
			if !outdoors(one) {
				one = two
			}
			return level(label(one))
		}
		return ""
	}
}

func sheetMade(sheet *survey.Sheet, document []byte) (*Result, error) {
	record, err := json.Marshal(sheet)
	if err != nil {
		return nil, err
	}
	r, err := plainAnswer(SheetAnswer{sheet.ID, sheet.Asked(), sheet.Pages, record})
	if err == nil {
		r.Document = document
	}
	return r, err
}

func (t *Tool) day() string {
	if len(t.Time) >= len(time.DateOnly) {
		return t.Time[:len(time.DateOnly)]
	}
	return ""
}

var fieldNumber = regexp.MustCompile(`^\d+$`)

func said(name *string) string {
	if name == nil {
		return ""
	}
	return *name
}

// record finds the sheet that values belong to, in the files of the building or among those the server remembers, and
// puts it into the files. A number means something else on every sheet, so with several sheets
// one has to say which.
func (j *job) record(ctx context.Context, now *state, id string, entries []survey.Named) (*survey.Sheet, error) {
	var known []string
	for name := range now.files {
		if dir, base := path.Split(name); dir == "sheets/" && path.Ext(base) == ".json" {
			known = append(known, strings.TrimSuffix(base, ".json"))
		}
	}
	for sheet := range j.Input.Tool.Sheets {
		if !slices.Contains(known, sheet) {
			known = append(known, sheet)
		}
	}
	slices.Sort(known)
	numbered := slices.ContainsFunc(entries, func(e survey.Named) bool { return fieldNumber.MatchString(e.Name) })
	switch {
	case id != "" && !slices.Contains(known, id): // the names of fields can be the same in another building
		return nil, fault.New(fault.Sheet, "sheet", "this building does not know the sheet %s", cut(id))
	case id == "" && len(known) > 1 && numbered:
		return nil, fault.New(fault.Sheet, "sheet", "there are several sheets (%s); say which one, its id is in the footer", cut(strings.Join(known, ", ")))
	case id == "" && len(known) == 1:
		id = known[0]
	}
	if name := "sheets/" + id + ".json"; now.files[name] == nil && j.Input.Tool.Sheets[id] != nil {
		data, err := unpack(j.Input.Tool.Sheets[id], maxAnswer)
		if err != nil {
			return nil, err
		}
		now.files[name] = data
	}
	return survey.LoadSheet(ctx, storage.NewMemory(now.files), id)
}

// formSize is about what the browser has to send to store the values.
func formSize(a ReturnedAnswer) int {
	values, _ := json.Marshal(a.Entries) // texts only
	size := len(url.QueryEscape(string(values))) + 4<<10
	for _, held := range a.Held {
		size += len("&take=") + len(url.QueryEscape(held.Key))
	}
	return size
}

// returned reads a filled sheet and shows what an import would lead to.
func (j *job) returned(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args ReturnedArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	read, err := survey.ReadReturned("sheet.pdf", t.PDF)
	if err != nil {
		return nil, err
	}
	if read.Building != "" && read.Building != now.b.Info.ID {
		return nil, fault.New(fault.Sheet, "sheet", "this sheet belongs to another building")
	}
	out := ReturnedAnswer{Sheet: cmp.Or(read.Sheet, args.Sheet), Evidence: survey.Evidence(t.PDF), Handwriting: read.Handwriting, Ink: read.Ink,
		Entries: []ImportEntry{}, Accepted: []PaperValue{}, Held: []PaperValue{}, Remarks: []string{}, FoundLines: []string{}, Findings: []survey.Finding{}}
	if read.Handwriting {
		return plainAnswer(out)
	}
	values := survey.Fields(read.Values, nil)
	record, err := j.record(ctx, now, out.Sheet, values)
	if err != nil {
		return nil, err
	}
	values = survey.Fields(read.Values, record)
	if len(values) > survey.MaxEntries {
		return nil, fault.New(fault.Limit, "sheet", "more than %d values", survey.MaxEntries)
	}
	labels := map[string]survey.SheetField{}
	if record != nil {
		out.Sheet = record.ID
		for _, f := range record.Fields {
			key, _, _ := strings.Cut(f.Name, "#")
			labels[key] = f
			labels[f.Name] = f
		}
	}
	for _, v := range values {
		out.Entries = append(out.Entries, ImportEntry{Field: v.Name, Value: v.Value})
	}
	c, memory, _, err := j.linked(ctx, now)
	if err != nil {
		return nil, err
	}
	before := map[string]bool{}
	for _, f := range c.Findings(t.Language) {
		before[f.ID] = true
	}
	// the memory is thrown away: importing for real shows which contradictions the values lead to
	result, err := c.Import(ctx, memory, values, survey.ImportOptions{Evidence: out.Evidence, Date: args.Date, By: cmp.Or(args.By, t.By), Record: record})
	if err != nil {
		return nil, err
	}
	name, asked, outside := j.names(now), c.Items, outsideLabels(t.Language, now.b, record, values)
	value := func(key, text string) PaperValue {
		f, room := labels[key], ""
		if item := asked[key]; item != nil {
			if r := c.Room(item.Room); r != nil {
				room = name(r.ID, r.Name)
			}
		}
		if id, what, found := foundField(key); found {
			if r := c.Room(id); r != nil {
				room = name(r.ID, r.Name)
			}
			f.Label = survey.TextsFor(t.Language).Get("found_" + what)
		}
		return PaperValue{Key: key, Room: room, Number: f.Number, Label: harmlessText(cmp.Or(outside(key), f.Label, key)), Text: harmlessText(text)}
	}
	for _, r := range result.Readings {
		v := value(r.Key, r.Text)
		v.Value = r.Value
		if r.Note != "" {
			v.Note = i18n.T(t.Language, r.Note)
		}
		out.Accepted = append(out.Accepted, v)
	}
	for _, h := range result.Held {
		v := value(h.Key, h.Text)
		v.Value, v.Expected, v.Reason = h.Read, h.Expected, h.Reason
		if _, what, found := foundField(h.Key); found && h.Reason == "unreadable" && (what == "kind" || what == "wall") {
			v.Reason += "_" + what // these are no lengths
		}
		out.Held = append(out.Held, v)
	}
	foreign := 0
	for _, h := range result.Held {
		if h.Reason == "unknown_field" {
			foreign++
		}
	}
	if foreign > maxForeign {
		return nil, fault.New(fault.Limit, "sheet", "more than %d fields that are on no sheet", maxForeign)
	}
	if form := formSize(out); form > MaxForm {
		return nil, fault.New(fault.Limit, "sheet", "the values are too large to show")
	}
	out.Unchanged = len(result.Unchanged)
	for _, r := range result.Remarks {
		out.Remarks = append(out.Remarks, harmlessText(r))
	}
	if len(result.Added) > 0 || len(result.Found) > 0 {
		files, err := j.readBack(ctx, memory)
		if err != nil {
			return nil, err
		}
		after, err := j.open(ctx, files)
		if err != nil {
			return nil, err
		}
		if c, err = j.catalogue(ctx, after); err != nil {
			return nil, err
		}
		if len(result.Found) > 0 {
			names, _ := j.everything(after)
			lines, err := j.foundLines(ctx, after, names)
			if err != nil {
				return nil, err
			}
			for _, line := range lines {
				if slices.Contains(result.Found, line.ID) {
					out.FoundLines = append(out.FoundLines, harmlessText(line.KindName+": "+strings.Join(line.Where, "; ")))
				}
			}
		}
		out.Heights = heldHeights(result.Added, now, after, name, value)
		for _, f := range c.Findings(t.Language) {
			if !before[f.ID] {
				f.Where, f.Message = harmlessText(f.Where), harmlessText(f.Message)
				out.Findings = append(out.Findings, f)
			}
		}
	}
	// a height that is held back and ticked is stored without another page, so it is looked at here as if it were taken
	doubtful := map[string]bool{}
	for _, h := range result.Held {
		if strings.HasPrefix(h.Key, "transfer|") && h.Read != nil {
			doubtful[h.Key] = true
		}
	}
	if len(doubtful) > 0 {
		if c, memory, _, err = j.linked(ctx, now); err != nil {
			return nil, err
		}
		taken, err := c.Import(ctx, memory, values, survey.ImportOptions{Evidence: out.Evidence, Date: args.Date, By: cmp.Or(args.By, t.By), Record: record, Confirm: doubtful})
		if err != nil {
			return nil, err
		}
		files, err := j.readBack(ctx, memory)
		if err != nil {
			return nil, err
		}
		after, err := j.open(ctx, files)
		if err != nil {
			return nil, err
		}
		for _, h := range heldHeights(taken.Added, now, after, name, value) {
			if doubtful[h.Key] {
				out.Heights = append(out.Heights, h)
			}
		}
	}
	return plainAnswer(out)
}

// heldHeights are the new heights of which an assumption about a floor leaves little. The person decides about them before
// anything is stored.
func heldHeights(added []*canon.Node, now, after *state, name func(id, name string) string, value func(key, text string) PaperValue) (heights []PaperHeight) {
	rows := after.b.Rows()
	for _, c := range beside(added, now, after) {
		i := slices.IndexFunc(rows, func(o *observation.Observation) bool { return o.ID == c.ID })
		if len(c.holders) == 0 || !tiesFloor(c.holders[0]) || c.Result == nil || i < 0 { // other heights are among the findings
			continue
		}
		comes, ok := c.Result.Value.(float64)
		if !ok {
			continue
		}
		comes = math.Round(comes)
		room := c.moves
		if room == "" {
			room = c.holders[0].Target.Room
		}
		h := PaperHeight{PaperValue: value(survey.KeyOf(after.b, rows[i]), ""), Comes: &comes, Follow: c.moves != ""}
		entered := rows[i].Value.Number()
		h.Value = &entered
		if r := after.b.Room(room); r != nil {
			called := ""
			if r.Name != nil {
				called = *r.Name
			}
			h.Floor = name(r.ID, called)
		}
		heights = append(heights, h)
	}
	return heights
}

// drawing makes one document of all sheets of a type.
func (j *job) drawing(ctx context.Context, now *state) (*Result, error) {
	var args DrawArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	args = args.Known()
	answer := DrawingAnswer{}
	if args.Type == WallsOfRoom {
		room := now.b.Room(args.Room)
		if args.Room == "" {
			return nil, fault.New(fault.Usage, "room", "say of which room to draw the walls")
		} else if room == nil {
			return nil, fault.New(fault.Ref, cut(args.Room), "no such room")
		}
		answer.Room = j.names(now)(room.ID, said(room.Name))
	} else if args.Type == PanelsOnRoof {
		args.Planned = true
		if args.Field != "" {
			if answer.Side = sideOf(now.b, now.result.Geometry, args.Field, j.Input.Tool.Language); answer.Side == "" {
				return nil, fault.New(fault.Ref, cut(args.Field), "no such field of solar panels")
			}
		}
	} else if !slices.Contains(Drawings, args.Type) {
		return nil, fault.New(fault.Usage, "type", "no such type of drawing; known: %s", strings.Join(append(slices.Clone(Drawings), PanelsOnRoof, WallsOfRoom), ", "))
	}
	m, err := j.drawable(ctx, now)
	if err != nil {
		return nil, err
	}
	if args.Type == WallsOfRoom && !m.Unrolls(args.Room) {
		return nil, fault.New(fault.Empty, args.Room, "nobody has measured this room yet, so its walls cannot be drawn")
	}
	request := draw.Request{Types: []string{args.Type}, Storey: args.Storey, Room: args.Room, Furniture: args.Furniture, Planned: args.Planned, Battens: args.Battens, Field: args.Field}
	if args.Plot {
		request.Show = draw.Plot
	}
	count, err := m.Count(request)
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, fault.New(fault.Empty, args.Type, "there is nothing to draw")
	}
	if count > maxPages {
		return nil, fault.New(fault.Limit, "", "%d drawings are too many for one document; choose a storey", count)
	}
	sheets := make([]*draw.Sheet, count)
	if err := m.Draw(ctx, request, draw.Meta{Date: lastObserved(now.b)}, func(i int, s *draw.Sheet) error {
		sheets[i] = s
		return nil
	}); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := draw.PDF(&out, sheets...); err != nil {
		return nil, err
	}
	r, err := plainAnswer(answer)
	if err == nil {
		r.Document = out.Bytes()
	}
	return r, err
}

// sideOf is what the side of the roof is called on which a field of panels lies, with a number where there are more fields.
func sideOf(b *building.Building, g *geometry.Geometry, field, lang string) string {
	i := slices.IndexFunc(g.Solar, func(f *geometry.SolarField) bool { return f.ID == field })
	if i < 0 {
		return ""
	}
	on, name := g.Solar[i].OnRoof, field
	for _, s := range planning.Slopes(b, g, lang) {
		if s.Roof == on.Roof && s.Plane == on.Plane {
			name = s.Name
		}
	}
	number, all := 0, 0
	for k, f := range g.Solar {
		if f.OnRoof == on {
			all++
			if k <= i {
				number++
			}
		}
	}
	if all > 1 {
		name += " " + strconv.Itoa(number)
	}
	return name
}

func (j *job) drawable(ctx context.Context, now *state) (*draw.Model, error) {
	board.AttachIn(cmp.Or(j.Input.Tool.Language, now.b.Config.Locale), now.b, now.result)
	data, err := canon.JSON(now.result.Geometry)
	if err != nil {
		return nil, err
	}
	g, err := draw.Parse(data) // a drawing shows what every other reader gets
	if err != nil {
		return nil, err
	}
	return draw.New(ctx, g, j.Input.Tool.Language, 0)
}

// pictures are the Drawings in small, all in one SVG.
func (j *job) pictures(ctx context.Context, now *state) (*Result, error) {
	m, err := j.drawable(ctx, now)
	if err != nil {
		return nil, err
	}
	picture, err := m.Previews(ctx, Drawings...)
	if err != nil {
		return nil, err
	}
	return &Result{Document: picture, Answer: json.RawMessage("{}")}, nil
}

// lastObserved is the day of the last measurement, or empty.
func lastObserved(b *building.Building) string {
	last := ""
	for _, s := range b.Sessions {
		days := []string{path.Base(s.Path)}
		for _, o := range s.Rows {
			days = append(days, o.Time)
		}
		for _, day := range days {
			if day = day[:min(len(day), len(time.DateOnly))]; day > last {
				if _, err := time.Parse(time.DateOnly, day); err == nil {
					last = day
				}
			}
		}
	}
	return last
}
