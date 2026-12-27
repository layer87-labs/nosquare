package survey

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"math"
	"runtime"
	"slices"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/advice"
	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/internal/visible"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
	"github.com/layer87-labs/nosquare/todo"
)

// What AI clients ask about a building or change in it. All of it reads files of strangers, so it runs in the process of
// its own like every other computation.

// Names of the tools that need the core.
const (
	ToolStatus    = "status"
	ToolCheck     = "check"
	ToolNext      = "next"
	ToolRead      = "read"
	ToolCompare   = "compare"
	ToolRestore   = "restore" // puts Newer in place of the present state
	ToolAdd       = "add"
	ToolImport    = "import"
	ToolEdit      = "edit"
	ToolCreate    = "create"     // without files: makes them
	ToolCheckPlan = "check_plan" // without files and leaves none
	ToolPlan      = "plan"
	// for pages, see paper.go
	ToolOutline  = "outline"
	ToolSheet    = "sheet"
	ToolReturned = "returned"
	ToolDraw     = "draw"
	ToolPictures = "pictures" // small ones of all Drawings
	// see quantities.go
	ToolQuantities = "quantities"
	ToolCounted    = "counted" // the same for a page or as a file
	// see entries.go
	ToolTodo  = "todo"
	ToolList  = "list" // the same for a page or as a file
	ToolEntry = "entry"
	// see boards.go
	ToolBoards = "boards"
	ToolBoxes  = "boxes" // the same for a page or as a file
	ToolBoard  = "board" // writes into one
	// see boards_form.go: what the form in the browser needs, and what it sends
	ToolBoardEdit = "board_edit"
	ToolBoardForm = "board_form"
	ToolDig       = "dig"
	ToolGround    = "dig_page" // the same, also without a place
	ToolLines     = "found_lines"
	ToolSeen      = "found_page" // the same, with all a page needs
	ToolFound     = "found"      // writes one
	ToolShutters  = "shutters"   // of all windows, for the page
	ToolShutter   = "shutter"    // writes that of a window
	ToolParts     = "parts"      // what is built in, for the page, see parts.go
	ToolPart      = "part"       // places, changes or removes one of them
	ToolRoom      = "room"       // makes one, see rooms.go
	// see heat.go
	ToolHeat      = "heat"      // what goes out through walls, roof and windows, also with measures that are only tried
	ToolHeatPage  = "heat_page" // the same, with all a page needs
	ToolWriteHeat = "heat_write"
	ToolArrange   = "arrange" // tries furniture and stores nothing, see arrange.go
	ToolShow      = "show"    // a picture of the building, see show.go
)

// Tool is one question or change.
type Tool struct {
	Name     string
	Args     []byte // JSON, one of the types below
	Language string
	By, Time string
	Via      string // ToolEntry: which way it came: browser or ai
	// Confirmed takes values far from what was expected, and changes entries of the to-do list.
	Confirmed bool
	Newer     map[string][]byte // ToolCompare: the state to compare with; ToolRestore: the one to go back to
	Sheets    map[string][]byte // ToolImport, ToolReturned: records of sheets by id, as ToolSheet has made them, gzip
	PDF       []byte            // ToolReturned: the filled sheet
	Evidence  string            // ToolImport: hash of the file the values come from; default: of the arguments
	Take      []string          // ToolImport after a preview in the browser: keys of doubtful values to take, no others
	Chosen    bool              // whether Take has been decided
	Follow    []string          // ToolImport after such a preview: keys of heights that a whole floor follows, see PaperHeight
}

const (
	answerBytes = 120 << 10 // of one answer; hosted clients cut off at about 150 000 characters
	planBytes   = 4 << 20   // of what the planning page draws on
	pageBytes   = 40 << 10  // of the objects in one answer
	noteLength  = 2000      // of one text
)

// state is a building with its result.
type state struct {
	files   map[string][]byte
	b       *building.Building
	result  *geometry.Result
	found   []check.Finding
	heights map[string]float64 // what the method above reads

	// instead of the result, once that is no longer needed
	summary   *Summary
	forms     map[string]form
	insulated []heat.Built
}

func (j *job) open(ctx context.Context, files map[string][]byte) (*state, error) {
	b, result, err := j.derive(ctx, files)
	if err != nil {
		return nil, &Unopened{err}
	}
	found, err := check.Run(ctx, b, result, result.Geometry.InputHash)
	for _, f := range found {
		j.caught(f.Defect)
	}
	now := &state{files: files, b: b, result: result, found: found}
	return now.in(j.Input.Tool.Language), err
}

// in returns the state for one tool, with its findings in a language. Some tools set the language of the building or
// attach the found lines to the geometry; both stay in the copy, so that the state can serve the next tool.
func (s state) in(language string) *state {
	b, result, g := *s.b, *s.result, *s.result.Geometry
	result.Geometry = &g
	s.b, s.result = &b, &result
	s.found = slices.Clone(s.found)
	for i := range s.found {
		s.found[i] = s.found[i].In(language)
	}
	return &s
}

func (j *job) tool(ctx context.Context, files map[string][]byte) (*Result, error) {
	t := j.Input.Tool
	if t.Name == ToolCompare {
		return j.compare(ctx, files)
	}
	now, err := j.open(ctx, files)
	if err != nil && t.Name == ToolRestore && fault.CodeOf(err) != "" {
		return j.restoreUnseen(ctx, t.Newer)
	} else if err != nil {
		return nil, err
	}
	return j.use(ctx, now)
}

// use runs the tool on a state that is open.
func (j *job) use(ctx context.Context, now *state) (*Result, error) {
	incomplete := ""
	if now.result != nil {
		incomplete = now.result.Geometry.Incomplete(j.Input.Tool.Language)
	}
	result, err := j.answerOf(ctx, now)
	if err == nil && incomplete != "" && bytes.HasPrefix(result.Answer, []byte("{\"")) { // whoever reads on must know it
		note, err := canon.JSON(map[string]string{"incomplete": visibleText(incomplete)})
		if err != nil {
			return nil, err
		}
		note = bytes.TrimSuffix(bytes.TrimSpace(note), []byte("}"))
		result.Answer = slices.Concat(note, []byte(","), result.Answer[1:])
	}
	return result, err
}

func (j *job) answerOf(ctx context.Context, now *state) (*Result, error) {
	switch j.Input.Tool.Name {
	case ToolStatus:
		return j.status(ctx, now)
	case ToolCheck:
		return j.check(now)
	case ToolNext:
		return j.next(ctx, now)
	case ToolRead:
		return j.read(ctx, now)
	case ToolShow:
		return j.show(ctx, now)
	case ToolArrange:
		return j.tryArrangement(ctx, now)
	case ToolAdd:
		return j.addRows(ctx, now)
	case ToolImport:
		return j.importSheet(ctx, now)
	case ToolEdit:
		return j.edit(ctx, now)
	case ToolRestore:
		result, err := j.changed(ctx, now, j.Input.Tool.Newer, Change{NeedsConfirm: !j.Input.Tool.Confirmed})
		return result, inEarlier(err)
	case ToolPlanning:
		return j.planning(ctx, now)
	case ToolRadio, ToolRadioPage:
		return j.radio(ctx, now)
	case ToolRoof:
		return j.roof(ctx, now)
	case ToolSun:
		return j.sun(ctx, now)
	case ToolPlanned, ToolDrafting:
		return j.planned(ctx, now)
	case ToolPlan:
		return j.plan(ctx, now)
	case ToolOutline:
		return j.outline(ctx, now)
	case ToolSheet:
		return j.sheet(ctx, now)
	case ToolReturned:
		return j.returned(ctx, now)
	case ToolQuantities, ToolCounted:
		return j.quantities(ctx, now)
	case ToolPictures:
		return j.pictures(ctx, now)
	case ToolDraw:
		return j.drawing(ctx, now)
	case ToolTodo:
		return j.todo(now)
	case ToolList:
		return j.list(ctx, now)
	case ToolEntry:
		return j.entry(ctx, now)
	case ToolBoards, ToolBoxes:
		return j.boards(ctx, now)
	case ToolBoard:
		return j.board(ctx, now)
	case ToolBoardEdit:
		return j.boardEdit(now)
	case ToolBoardForm:
		return j.boardForm(ctx, now)
	case ToolDig, ToolGround:
		return j.dig(ctx, now)
	case ToolLines, ToolSeen:
		return j.lines(ctx, now)
	case ToolFound:
		return j.found(ctx, now)
	case ToolHeat, ToolHeatPage:
		return j.heat(ctx, now)
	case ToolWriteHeat:
		return j.writeHeat(ctx, now)
	case ToolShutters:
		return j.shutters(now)
	case ToolShutter:
		return j.shutter(ctx, now)
	case ToolParts:
		return j.parts(ctx, now)
	case ToolPart:
		return j.part(ctx, now)
	case ToolRoom:
		return j.room(ctx, now)
	case ToolSlope:
		return j.slopePage(now)
	case ToolSlopeDay:
		return j.slopeDay(now)
	case ToolSlopeForm:
		return j.slopeWrite(ctx, now)
	case ToolRoofPage:
		return j.roofPage(now)
	case ToolRoofForm:
		return j.roofWrite(ctx, now)
	case ToolLayersPage:
		return j.layersPage(ctx, now)
	case ToolLayersForm:
		return j.layersWrite(ctx, now)
	case ToolRoofWindows:
		return answeredWithin(j.windowsNow(now), visibleJSON, planBytes)
	case ToolRoofWindow:
		return j.windowWrite(ctx, now)
	case ToolRoofEaves:
		return j.eavesWrite(ctx, now)
	case ToolRoofLook:
		return j.lookWrite(ctx, now)
	case ToolFloorLayersPage:
		return j.floorLayersPage(ctx, now)
	case ToolFloorLayersForm:
		return j.floorLayersWrite(ctx, now)
	}
	return nil, fault.New(fault.Usage, "", "unknown tool")
}

// arguments reads what the client has sent. The interface of the tools has checked its form already.
func (t *Tool) arguments(target any) error {
	if err := json.Unmarshal(t.Args, target); err != nil {
		return fault.New(fault.Usage, "", "the arguments are not readable")
	}
	return nil
}

// answered turns an answer into JSON, with all texts of the building cut to a length and free of control characters.
func answered(answer any) (*Result, error) { return answeredWith(answer, harmlessJSON) }

func answeredWith(answer any, clean func([]byte) ([]byte, error)) (*Result, error) {
	return answeredWithin(answer, clean, answerBytes)
}

// answeredWithin is for an answer that only a page of this server reads and that no AI client has to take in.
func answeredWithin(answer any, clean func([]byte) ([]byte, error), limit int) (*Result, error) {
	data, err := canon.JSON(answer)
	if err != nil {
		return nil, err
	}
	if data, err = clean(data); err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fault.New(fault.Limit, "", "the answer is larger than %d bytes; ask for a smaller part", limit)
	}
	return &Result{Answer: data}, nil
}

func harmlessJSON(data []byte) ([]byte, error) { return cleanJSON(data, harmlessText) }

// visibleJSON keeps the length of texts, for those that a person goes on writing.
func visibleJSON(data []byte) ([]byte, error) { return cleanJSON(data, visibleText) }

func cleanJSON(data []byte, clean func(string) string) ([]byte, error) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return json.Marshal(cleaned(value, clean))
}

func cleaned(value any, clean func(string) string) any {
	switch v := value.(type) {
	case string:
		return clean(v)
	case []any:
		for i := range v {
			v[i] = cleaned(v[i], clean)
		}
	case map[string]any:
		for key, item := range v {
			if other := clean(key); other != key {
				delete(v, key)
				key = other
			}
			v[key] = cleaned(item, clean)
		}
	}
	return value
}

// visibleText is a text without control characters and others that nobody sees.
func visibleText(text string) string { return visible.Text(text, "\n") }

func harmlessText(text string) string {
	text = visibleText(text)
	if len(text) <= noteLength {
		return text
	}
	n := noteLength
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n] + "…"
}

// Reading ------------------------------------------------------------------------------------------------------------------

const shownRooms = 40

func (j *job) status(ctx context.Context, now *state) (*Result, error) {
	measures, err := advice.Next(ctx, now.b, now.result, 3)
	if err != nil {
		return nil, err
	}
	p := check.Survey(now.b, now.result, now.found, measures)
	rooms := len(p.Rooms)
	p.Rooms = p.Rooms[:min(rooms, shownRooms)]
	p.OpenFindings = p.OpenFindings[:min(len(p.OpenFindings), 100)]
	return answered(struct {
		Summary   Summary        `json:"summary"`
		RoomCount int            `json:"room_count"` // Progress names the least certain ones only
		Progress  check.Progress `json:"progress"`
		Findings  findingCounts  `json:"findings"`
		Next      string         `json:"next"`
	}{summaryOf(now.b, now.result), rooms, p, count(now.found), j.nextStep(now)})
}

// nextStep is the advice of the core, which speaks of the command line.
func (j *job) nextStep(now *state) string {
	c := count(now.found)
	switch {
	case c.Contradictions > 0:
		return "check: something contradicts; measure again what the findings name"
	case len(now.result.Report.UndeterminedPoints) > 0 || c.Open > 0:
		return "next_measurements: what helps most"
	}
	return "nothing is open; view_link shows the building"
}

type findingCounts struct {
	Contradictions int `json:"contradictions"`
	Open           int `json:"other_open"`
	Confirmed      int `json:"confirmed"`
	Notices        int `json:"notices"`
}

func count(found []check.Finding) (c findingCounts) {
	for _, f := range found {
		switch {
		case f.Severity == check.Error:
			c.Contradictions++
		case f.Status == check.Confirmed:
			c.Confirmed++
		case f.Severity == check.Notice:
			c.Notices++
		default:
			c.Open++
		}
	}
	return c
}

// CheckArgs and the other types are the arguments of the tools.
type CheckArgs struct {
	All    bool `json:"all,omitempty" jsonschema:"also findings that a person has confirmed as real, and notices"`
	Offset int  `json:"offset,omitempty" jsonschema:"continue at next_offset of the last answer"`
}

const shownFindings = 60

func (j *job) check(now *state) (*Result, error) {
	var args CheckArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	found := now.found
	if !args.All {
		found = slices.DeleteFunc(slices.Clone(found), func(f check.Finding) bool { return !isOpen(f) })
	}
	shown, next := page(found, args.Offset, shownFindings, pageBytes)
	return answered(struct {
		Counts   findingCounts   `json:"counts"`
		Findings []check.Finding `json:"findings"`
		Offset   int             `json:"next_offset,omitempty"`
		Next     string          `json:"next"`
	}{count(now.found), shown, next, j.nextStep(now)})
}

func isOpen(f check.Finding) bool {
	return f.Severity == check.Error || f.Status == check.Open && f.Severity != check.Notice
}

// page returns the items from an offset on that fit into one answer, and the offset of the rest.
func page[T any](items []T, offset, limit, bytes int) (shown []T, next int) {
	shown = []T{}
	for i := max(offset, 0); i < len(items); i++ {
		data, err := canon.JSON(items[i])
		if err == nil {
			data, err = json.Marshal(json.RawMessage(data)) // as it is sent, where < > & take six bytes each
		}
		if err != nil {
			continue
		}
		if bytes -= len(data); len(shown) > 0 && bytes < 0 || len(shown) == limit {
			return shown, i
		}
		shown = append(shown, items[i])
	}
	return shown, 0
}

// NextArgs says how many measurements to name.
type NextArgs struct {
	Count int `json:"count,omitempty" jsonschema:"how many, 1 to 20; default 5"`
}

func (j *job) next(ctx context.Context, now *state) (*Result, error) {
	var args NextArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	measures, err := advice.Next(ctx, now.b, now.result, min(max(cmp.Or(args.Count, 5), 1), 20))
	if err != nil {
		return nil, err
	}
	return answered(struct {
		Measures []advice.Measure `json:"measurements"`
		Next     string           `json:"next"`
	}{measures, "measure, then import_sheet with the key as field"})
}

// Changing -----------------------------------------------------------------------------------------------------------------

// Change is the answer to every tool that changes something, before and after it is stored.
type Change struct {
	Applied      bool              `json:"applied"`
	NeedsConfirm bool              `json:"needs_confirmation"`
	Doubtful     []string          `json:"doubtful,omitempty"` // why a confirmation is needed
	Import       any               `json:"import,omitempty"`
	EntryBefore  *todo.Item        `json:"entry_before,omitempty"`
	Entry        *todo.Item        `json:"entry,omitempty"`
	Entries      []int             `json:"entries,omitempty"` // numbers of several new ones
	Box          *board.Box        `json:"box,omitempty"`     // a distribution board as it is afterwards, without its devices
	Devices      []*board.Item     `json:"devices,omitempty"` // of a distribution board, those that were written, as they are afterwards
	LineBefore   *FoundLine        `json:"found_line_before,omitempty"`
	Line         *FoundLine        `json:"found_line,omitempty"`   // as it is afterwards
	Room         *Object           `json:"room,omitempty"`         // the new one of ToolRoom
	RoofLayers   *LayersEffect     `json:"roof_layers,omitempty"`  // what other layers do to a roof and the rooms below it
	Roof         *PresentRoof      `json:"roof,omitempty"`         // as it is afterwards
	Plan         *PlanRead         `json:"plan,omitempty"`         // what a floor plan was read as, to compare with it
	Added        []*canon.Node     `json:"observations,omitempty"` // as they were understood
	Values       []Counted         `json:"values,omitempty"`       // what else there is for the same thing as a new value
	MoreValues   int               `json:"values_not_shown,omitempty"`
	Names        map[string]string `json:"names,omitempty"` // the ids behind the names that steps of a plan gave with as
	Panels       *PanelsChange     `json:"panels,omitempty"`
	Heat         *HeatChange       `json:"heat,omitempty"`
	Twice        []heat.Twice      `json:"counts_twice,omitempty"` // measures of the heat loss that may be what is built now
	Surfaces     []NewSurface      `json:"new_surfaces,omitempty"` // planned ones that are new or lie differently
	SurfacesAre  string            `json:"new_surfaces_are,omitempty"`
	Courses      []*CourseLaid     `json:"courses,omitempty"`                 // surfaces planned by their middle line, in the order of the steps
	MoreSurfaces []string          `json:"new_surfaces_not_listed,omitempty"` // ids of more of them
	Difference   Difference        `json:"difference"`
	Findings     FindingsChanged   `json:"findings"`
	Before       Summary           `json:"before"`
	After        Summary           `json:"after"`
	Remarks      []string          `json:"remarks,omitempty"`
}

// FindingsChanged says what a change did to the findings.
type FindingsChanged struct {
	Opened []check.Finding `json:"opened"`
	Closed []string        `json:"closed"`
	Counts findingCounts   `json:"counts"`
}

// compareFindings takes a contradiction for the same as the to-do list does. b is the building after the change.
func compareFindings(b *building.Building, before, after []check.Finding) FindingsChanged {
	was, is := check.Ties(b, before), check.Ties(b, after)
	open := func(found []check.Finding, i int) bool { return i >= 0 && isOpen(found[i]) }
	changed := FindingsChanged{Opened: []check.Finding{}, Closed: []string{}, Counts: count(after)}
	for _, f := range after {
		if isOpen(f) && !open(before, was(f.ID)) && len(changed.Opened) < shownFindings {
			changed.Opened = append(changed.Opened, f)
		}
	}
	for _, f := range before {
		if isOpen(f) && !open(after, is(f.ID)) && len(changed.Closed) < shownFindings {
			changed.Closed = append(changed.Closed, f.ID)
		}
	}
	return changed
}

// changed computes the new state and compares it with the present one, as the last step of a tool.
func (j *job) changed(ctx context.Context, now *state, files map[string][]byte, c Change) (*Result, error) {
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	return j.changedTo(ctx, now, after, c)
}

// letGo gives up the geometry of a state before a new one is made, because both together would need almost twice the
// memory; what a comparison needs of it stays. Nothing may look at s.result after.
func (s *state) letGo(ctx context.Context) {
	if s.result != nil {
		s.heights = heightsOf(s.result.Geometry)
		s.insulated = heat.Insulated(s.b, s.result.Geometry)
		s.summary, s.forms, s.result = new(summaryOf(s.b, s.result)), formsOf(ctx, s.result.Geometry), nil
	}
}

// replace computes the new state in place of the present one, which it lets go.
func (j *job) replace(ctx context.Context, now *state, files map[string][]byte) (*state, error) {
	j.before = now.b
	now.letGo(ctx)
	runtime.GC() // so that the new geometry takes the place of the old one, not memory of its own
	return j.open(ctx, files)
}

func (j *job) changedTo(ctx context.Context, now, after *state, c Change) (*Result, error) {
	if err := j.newGround(now, after); err != nil {
		return nil, err
	}
	if err := j.countsTwice(ctx, &c, now, after); err != nil {
		return nil, err
	}
	c.Difference = difference(now.b, after.b)
	c.Difference.tellFiles(now.files, after.files)
	c.Values = beside(c.Added, now, after)
	if j.Input.Tool != nil && j.Input.Tool.Via != "browser" && !j.Input.Tool.Confirmed {
		if doubts := withheld(c.Values, after.b.Rows()); len(doubts) > 0 {
			c.Doubtful, c.NeedsConfirm = append(c.Doubtful, doubts...), true
		}
	}
	c.Values, c.MoreValues = shown(c.Values)
	if now.result != after.result { // what is written about heat or a board moves nothing
		if now.forms == nil {
			now.forms = formsOf(ctx, now.result.Geometry)
		}
		forms := formsOf(ctx, after.result.Geometry)
		c.Difference.tellMoves(now.forms, forms)
		if c.Surfaces, c.MoreSurfaces = newSurfaces(ctx, c, now.forms, forms, after, j.Input.Tool.Language); c.Surfaces != nil {
			c.SurfacesAre = newSurfaceIs
		}
	}
	c.Findings = compareFindings(after.b, now.found, after.found)
	if c.After = summaryOf(after.b, after.result); now.summary != nil {
		c.Before = *now.summary
	} else {
		c.Before = summaryOf(now.b, now.result)
	}
	clean := harmlessJSON
	if c.Entry != nil { // whole, because it may come back
		clean = visibleJSON
	}
	answer, err := answeredWith(c, clean)
	if err != nil {
		return nil, err
	}
	result, err := j.result(after.b, after.result)
	if err != nil {
		return nil, err
	}
	result.Files, result.Answer = after.files, answer.Answer
	result.Summary.Changes = c.Difference.tally
	return result, nil
}

// distance lets the core compare new measurements with the present geometry.
func (s *state) distance(from, to string) (float64, bool) {
	var a, b *geometry.Point
	for _, p := range s.result.Geometry.Points {
		switch p.ID {
		case from:
			a = p
		case to:
			b = p
		}
	}
	if a == nil || b == nil || a.X == nil || a.Y == nil || b.X == nil || b.Y == nil {
		return 0, false
	}
	return math.Hypot(*a.X-*b.X, *a.Y-*b.Y), true
}

// AddArgs are measurements in the format of the core.
type AddArgs struct {
	Session      string           `json:"session,omitempty" jsonschema:"name of the measuring session: lowercase letters, digits and dashes; default: today's"`
	Observations []map[string]any `json:"observations" jsonschema:"observations as read_model part=schema id=observation describes them, lengths in mm; id, by and time are filled in"`
}

// foreign refuses rows of an AI client that carry the mark of the roof form: the form would take them for its own.
func foreign(raw []byte) error {
	type row struct {
		Instrument string `json:"instrument"`
	}
	var rows []row
	if json.Unmarshal(raw, &rows) == nil && slices.Contains(rows, row{roofWriter}) { // a row that cannot be read fails later
		return fault.New(fault.Usage, "instrument", "the instrument \"form\" marks what the roof form of the web page has written; name the instrument that was used, or leave it out")
	}
	return nil
}

func (j *job) addRows(ctx context.Context, now *state) (*Result, error) {
	var args struct {
		Session      string          `json:"session"`
		Observations json.RawMessage `json:"observations"`
	}
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if err := foreign(args.Observations); err != nil {
		return nil, err
	}
	files, added, doubtful, err := j.observe(ctx, now, args.Session, args.Observations)
	if err != nil {
		return nil, err
	}
	return j.changed(ctx, now, files, Change{Added: added, NeedsConfirm: len(doubtful) > 0, Doubtful: doubtful})
}

// observe appends rows. Values far from the present geometry are taken too, but named.
func (j *job) observe(ctx context.Context, now *state, session string, raw []byte) (files map[string][]byte, added []*canon.Node, doubtful []string, err error) {
	rows, err := canon.ParseJSON(raw, "observations")
	if err != nil {
		return nil, nil, nil, err
	}
	if rows.Kind != canon.List || len(rows.Items) == 0 {
		return nil, nil, nil, fault.New(fault.Usage, "observations", "give a list with at least one observation")
	}
	if slices.ContainsFunc(rows.Items, signal) {
		if err := planning.Heard(now.b, now.result.Geometry, rows.Items); err != nil {
			return nil, nil, nil, err
		}
	}
	items, err := takePlaces(now.b, rows.Items)
	if err != nil {
		return nil, nil, nil, err
	}
	t := j.Input.Tool
	options := building.AddOptions{By: t.By, Time: t.Time, Confirmed: t.Confirmed, Expect: now.distance}
	session = cmp.Or(session, t.Time[:10]+"-ai")
	store := storage.NewMemory(now.files)
	added, err = now.b.Add(ctx, store, session, items, options)
	if fault.CodeOf(err) == fault.Expectation {
		for _, problem := range fault.All(err) {
			if problem.Code != fault.Expectation {
				return nil, nil, nil, err
			}
			doubtful = append(doubtful, problem.Message)
		}
		options.Confirmed = true
		added, err = now.b.Add(ctx, store, session, items, options)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if !t.Confirmed {
		doubtful = append(doubtful, guesses(now.b, added)...)
	}
	files, err = j.readBack(ctx, store)
	return files, added, doubtful, err
}

// ImportArgs are the values of a measuring sheet as somebody has read them.
type ImportArgs struct {
	Date    string        `json:"date" jsonschema:"day of the measurements, YYYY-MM-DD"`
	By      string        `json:"by,omitempty" jsonschema:"who has measured; default: the person of this connection"`
	Sheet   string        `json:"sheet,omitempty" jsonschema:"id in the footer of the sheet; default: the latest one"`
	Entries []ImportEntry `json:"entries" jsonschema:"one per value"`
}

// ImportEntry is one value.
type ImportEntry struct {
	Field     string `json:"field" jsonschema:"number on the sheet, or the key that next_measurements names"`
	Value     string `json:"value" jsonschema:"exactly as written, e.g. 370 or 3,70 m; x for not possible"`
	From      string `json:"from,omitempty" jsonschema:"point or mark, when the value was taken from somewhere else"`
	To        string `json:"to,omitempty"`
	Qualifier string `json:"qualifier,omitempty" jsonschema:"approx: roughly; bound: at least; blocked: could not be measured"`
	Assumed   bool   `json:"assumed,omitempty" jsonschema:"estimated from a photo or plan, not measured"`
	Replaces  string `json:"replaces,omitempty" jsonschema:"id of the observation that this value corrects"`
}

func (j *job) importSheet(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args ImportArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	entries := make([]survey.Named, 0, len(args.Entries))
	for _, e := range args.Entries {
		entries = append(entries, survey.Named{Name: e.Field, Entry: survey.Entry{Value: e.Value, From: e.From, To: e.To,
			Qualifier: e.Qualifier, Assumed: e.Assumed, Replaces: e.Replaces}})
	}
	files := maps.Clone(now.files) // without the record of a sheet that the server remembers
	record, err := j.record(ctx, now, args.Sheet, entries)
	if err != nil {
		return nil, err
	}
	catalogue, store, _, err := j.linked(ctx, now)
	if err != nil {
		return nil, err
	}
	options := survey.ImportOptions{Evidence: cmp.Or(t.Evidence, survey.Evidence(t.Args)), Date: args.Date, By: cmp.Or(args.By, t.By), Record: record, DryRun: true}
	if t.Chosen {
		options.Confirm = map[string]bool{}
		for _, key := range slices.Concat(t.Take, t.Follow) { // a floor can follow only what is taken
			options.Confirm[key] = true
		}
	}
	careful, err := catalogue.Import(ctx, store, entries, options)
	if err != nil {
		return nil, err
	}
	c := Change{Import: careful}
	for _, held := range careful.Held {
		c.Doubtful = append(c.Doubtful, held.Key+": "+held.Text+" ("+held.Reason+")")
	}
	c.NeedsConfirm = len(careful.Held) > 0 && !t.Confirmed && !t.Chosen
	options.Confirmed, options.DryRun = len(careful.Held) > 0 && !t.Chosen, false // the preview shows what a confirmation would lead to
	taken, err := catalogue.Import(ctx, store, entries, options)
	if err != nil {
		return nil, err
	}
	if !t.Confirmed && !t.Chosen {
		c.Doubtful = append(c.Doubtful, guesses(now.b, taken.Added)...)
		c.NeedsConfirm = len(c.Doubtful) > 0
	}
	if t.Chosen { // the person has seen every value in the preview; a long sheet must not fail because of telling it again
		c = Change{}
	} else {
		c.Added = taken.Added
	}
	if t.Confirmed {
		c.Import = taken
	}
	if len(taken.Added) == 0 && len(taken.Found) == 0 { // then neither the record nor the edges of doors are worth a version
		return j.changed(ctx, now, files, c)
	}
	if files, err = j.readBack(ctx, store); err != nil {
		return nil, err
	}
	if files, err = j.follow(ctx, now, files, taken.Added, t.Follow); err != nil {
		return nil, err
	}
	if record != nil {
		files["sheets/latest"] = []byte(record.ID + "\n")
	}
	return j.changed(ctx, now, files, c)
}

// inEarlier says that a mistake is in the version to go back to: the same places are in the present one.
func inEarlier(err error) error {
	if fault.CodeOf(err) == "" {
		return err
	}
	return at(err, "in the earlier version")
}

// restoreUnseen goes back when the present version cannot be read any more, which is when it is needed most. Nobody can say
// what it changes, and the preview says so.
func (j *job) restoreUnseen(ctx context.Context, files map[string][]byte) (*Result, error) {
	if err := j.Limits.weigh(files); err != nil {
		return nil, inEarlier(err)
	}
	after, err := j.open(ctx, files)
	if err != nil {
		return nil, inEarlier(err)
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed, Remarks: []string{"The present version cannot be read, so nobody can say what differs. This is what the earlier one holds."},
		Findings: FindingsChanged{Opened: []check.Finding{}, Closed: []string{}, Counts: count(after.found)}, After: summaryOf(after.b, after.result)}
	c.Difference = Difference{Added: []AddedObject{}, Changed: []ChangedObject{}, Removed: []Named{}}
	answer, err := answered(c)
	if err != nil {
		return nil, err
	}
	result, err := j.result(after.b, after.result)
	if err != nil {
		return nil, err
	}
	result.Files, result.Answer = after.files, answer.Answer
	return result, nil
}

// compare says what has changed between two states, for somebody whose change comes too late.
func (j *job) compare(ctx context.Context, files map[string][]byte) (*Result, error) {
	newer := j.Input.Tool.Newer
	if err := j.Limits.weigh(newer); err != nil {
		return nil, err
	}
	before, err := building.Load(ctx, storage.NewMemory(files), j.limits())
	if err != nil {
		return nil, err
	}
	after, err := building.Load(ctx, storage.NewMemory(newer), j.limits())
	if err != nil {
		return nil, err
	}
	d := difference(before, after)
	d.tellFiles(files, newer)
	return answered(d)
}
