package survey

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/draft"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/storage"
)

// How a building begins: empty, with its storeys, and then from a floor plan.

const maxNewStoreys = 12

// CreateArgs describe a new building.
type CreateArgs struct {
	Name     string `json:"name" jsonschema:"what the person calls it, otherwise something neutral such as House; nothing personal from a plan"`
	Language string `json:"language,omitempty" jsonschema:"de or en, for names and labels; default: the language of the person"`
	Storeys  int    `json:"storeys,omitempty" jsonschema:"number of storeys from the ground floor up, 1 to 12; default 1. Their ids are s-ground, s-upper, s-upper-2 and so on"`
	Basement bool   `json:"basement,omitempty" jsonschema:"whether there is a basement, s-basement"`
}

// PlanArgs bring a floor plan.
type PlanArgs struct {
	Plan    string `json:"plan" jsonschema:"the sheet as YAML, see read_model part=guide id=drawings; without names of people, addresses, plot or file numbers"`
	Replace bool   `json:"replace,omitempty" jsonschema:"enter the same revision of a drawing again, only for typing errors"`
}

func storeyNames(language string, upper int) (basement, ground string, above []string) {
	basement, ground = "Basement", "Ground floor"
	if language == "de" {
		basement, ground = "Keller", "Erdgeschoss"
	}
	for n := 1; n <= upper; n++ {
		switch {
		case language == "de" && upper == 1:
			above = append(above, "Obergeschoss")
		case language == "de":
			above = append(above, fmt.Sprintf("%d. Obergeschoss", n))
		case upper == 1:
			above = append(above, "Upper floor")
		default:
			above = append(above, fmt.Sprintf("Upper floor %d", n))
		}
	}
	return basement, ground, above
}

// CheckPlanArgs bring a floor plan that is only looked at.
type CheckPlanArgs struct {
	Plan string `json:"plan" jsonschema:"the sheet as YAML, as for enter_plan; without names of people, addresses, plot or file numbers"`
}

// PlanChecked is what a plan would give in an empty building.
type PlanChecked struct {
	Plan     *PlanRead       `json:"plan"`
	Findings FindingsChanged `json:"findings"` // such as a chain that does not add up to its total
	Remarks  []string        `json:"remarks,omitempty"`
}

// checkPlan reads a plan into a building that exists only for this answer.
func (j *job) checkPlan(ctx context.Context) (*Result, error) {
	var args CheckPlanArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(map[string][]byte{"plan": []byte(args.Plan)}); err != nil {
		return nil, err
	}
	memory := storage.NewMemory(nil)
	if _, err := building.Create(ctx, memory, "Plan", j.Input.Tool.Language); err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	now, err := j.open(ctx, files)
	if err != nil {
		return nil, err
	}
	after, c, err := j.drafted(ctx, now, PlanArgs{Plan: args.Plan})
	if err != nil {
		return nil, err
	}
	if c.Plan.Questions != "" {
		c.Plan.Questions = "The open questions get onto the to-do list of the person once the plan is entered."
	}
	return answered(PlanChecked{c.Plan, compareFindings(after.b, now.found, after.found), c.Remarks})
}

// create makes a building with empty storeys.
func (j *job) create(ctx context.Context) (*Result, error) {
	var args CreateArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	args.Storeys = max(args.Storeys, 1)
	if args.Storeys > maxNewStoreys {
		return nil, fault.New(fault.Usage, "storeys", "give 1 to %d storeys; more can be added later", maxNewStoreys)
	}
	if args.Name == "" {
		return nil, fault.New(fault.Usage, "name", "give the building a name")
	}
	if args.Language != "de" && args.Language != "en" {
		args.Language = j.Input.Tool.Language
	}
	memory := storage.NewMemory(nil)
	if _, err := building.Create(ctx, memory, args.Name, args.Language); err != nil {
		return nil, err
	}
	const main = "model/building.yaml"
	data, err := building.ReadFile(ctx, memory, main, j.Limits.Bytes)
	if err != nil {
		return nil, err
	}
	model, err := canon.ParseYAML(data, main)
	if err != nil {
		return nil, err
	}
	type storey struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	basement, ground, above := storeyNames(args.Language, args.Storeys-1)
	var storeys []storey // from bottom to top
	if args.Basement {
		storeys = append(storeys, storey{"basement", basement})
	}
	storeys = append(storeys, storey{"ground", ground})
	for n, name := range above {
		id := "upper"
		if n > 0 {
			id = fmt.Sprintf("upper-%d", n+1)
		}
		storeys = append(storeys, storey{id, name})
	}
	for i, s := range storeys {
		storeys[i].ID = "s-" + s.ID
		if s.ID == "ground" { // Create has made it
			continue
		}
		empty := []string{}
		file, err := canon.FromValue(map[string]any{"storey": map[string]any{"id": "s-" + s.ID, "outline": empty},
			"points": empty, "rooms": empty, "walls": empty, "openings": empty})
		if err != nil {
			return nil, err
		}
		if err := memory.Write(ctx, "model/storeys/"+s.ID+".yaml", file.YAML()); err != nil {
			return nil, err
		}
	}
	list, err := canon.FromValue(storeys)
	if err != nil {
		return nil, err
	}
	model.Set("storeys", list)
	if err := memory.Write(ctx, main, model.YAML()); err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	b, derived, err := j.derive(ctx, files)
	if err != nil {
		return nil, err
	}
	result, err := j.result(b, derived)
	if err != nil {
		return nil, err
	}
	result.Files = files
	return result, nil
}

// plan makes rooms, walls and openings from the dimension chains of a floor plan.
func (j *job) plan(ctx context.Context, now *state) (*Result, error) {
	var args PlanArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	after, c, err := j.drafted(ctx, now, args)
	if err != nil {
		return nil, err
	}
	return j.changedTo(ctx, now, after, c)
}

// drafted returns the state with the plan in it.
func (j *job) drafted(ctx context.Context, now *state, args PlanArgs) (*state, Change, error) {
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed}
	rooms, openings := j.sizes(now)
	now.letGo() // drafting loads the building two more times
	memory := storage.NewMemory(now.files)
	made, err := draft.Apply(ctx, memory, []byte(args.Plan), "plan", args.Replace)
	if err != nil {
		return nil, c, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, c, err
	}
	for _, remark := range made.Remarks {
		c.Remarks = append(c.Remarks, remark.In(j.Input.Tool.Language))
	}
	questions, err := j.ask(ctx, now, files, made.Questions)
	if err != nil {
		return nil, c, err
	}
	files, c.Entries = questions.files, questions.numbers
	if questions.left > 0 {
		c.Remarks = append(c.Remarks, i18n.T(j.Input.Tool.Language, "the to-do list takes no more questions at once; left with the drawing only: %d", questions.left))
	}
	if len(questions.gone) > 0 {
		c.Remarks = append(c.Remarks, i18n.T(j.Input.Tool.Language, "the drawing no longer asks this, so it is cleared on the to-do list: %s", strings.Join(questions.gone, ", ")))
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, c, err
	}
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, c, err
	}
	c.Plan = j.planRead(rooms, openings, now.found, after)
	if len(c.Entries) > 0 {
		c.Plan.Questions = "The open questions get onto the to-do list of the person together with the plan; entries has their numbers."
	}
	return after, c, nil
}

// drawingSilent is the answer of an entry that no person has settled: its question went from the drawing.
const drawingSilent = "the drawing no longer asks this"

// silent reports whether an entry was cleared that way. When the drawing asks again, the question is a new entry.
func silent(e building.Entry) bool {
	return e.State == "cleared" && (e.Answer == i18n.T("en", drawingSilent) || e.Answer == i18n.T("de", drawingSilent))
}

// noted is what became of the questions of a drawing.
type noted struct {
	files   map[string][]byte
	numbers []int    // of new entries on the to-do list
	left    int      // questions for which it has no room
	gone    []string // numbers of the entries that are cleared because the drawing no longer asks
}

// ask puts the open questions of a drawing, given by the ids of their rows, onto the to-do list. files are the state with
// the drawing in it. A question that is on the list already is not repeated: a drawing that is entered again numbers its
// rows anew, so the entry then follows the row that has its words.
func (j *job) ask(ctx context.Context, now *state, files map[string][]byte, rows []string) (noted, error) {
	a := noted{files: files}
	memory := storage.NewMemory(files)
	b, err := building.Load(ctx, memory, j.Limits.building())
	if err != nil {
		return a, err
	}
	before, after := map[string]*observation.Observation{}, map[string]*observation.Observation{} // by finding
	for _, o := range check.OpenQuestions(now.b) {
		before[check.OpenQuestion(o).ID] = o
	}
	for _, o := range check.OpenQuestions(b) {
		after[check.OpenQuestion(o).ID] = o
	}
	var set []building.Entry
	kept, seen := map[string]bool{}, map[string]bool{}
	t, fresh := j.Input.Tool, 0
	for _, o := range check.OpenQuestions(b) {
		text := firstRunes(o.Note, building.MaxEntryText)
		if !slices.Contains(rows, o.ID) || strings.TrimSpace(text) == "" || seen[text] {
			continue
		}
		seen[text] = true
		id := check.OpenQuestion(o).ID
		about := func(e building.Entry) bool { // the same question of this drawing, or somebody wrote it down
			if old := before[e.Finding]; old != nil {
				return old.Note == o.Note && old.Drawing == o.Drawing
			}
			return e.Text == text && (e.Finding == id || e.Finding == "" && !silent(e))
		}
		// the one that is tied to this very row comes first
		i := slices.IndexFunc(b.Entries, func(e building.Entry) bool { return e.Finding == id && about(e) })
		if i < 0 {
			i = slices.IndexFunc(b.Entries, func(e building.Entry) bool { return !kept[e.ID] && about(e) })
		}
		if i >= 0 {
			e := b.Entries[i]
			if kept[e.ID] = true; e.Finding != "" && e.Finding != id {
				e.Finding = id
				set = append(set, e)
			}
			continue
		}
		if fresh == entriesAtOnce || len(b.Entries)+fresh == building.MaxEntries {
			a.left++
			continue
		}
		fresh++
		by := firstRunes(t.By, building.MaxEntryName)
		set = append(set, building.Entry{Kind: "question", State: "open", Text: text, Finding: id,
			Date: t.day(), By: by, Changed: t.day(), ChangedBy: by, ChangedVia: t.Via})
	}
	for _, e := range b.Entries {
		old, is := before[e.Finding], after[e.Finding]
		if kept[e.ID] || old == nil && is == nil || old != nil && is != nil && old.Note == is.Note {
			continue
		}
		// Its question is gone from the drawing. The number of the row may stand for another one now or later.
		if e.Finding = ""; e.State == "open" {
			e.SetState("cleared", t.day())
			if e.Answer == "" {
				e.Answer = i18n.T(t.Language, drawingSilent)
			}
			e.Changed, e.ChangedBy, e.ChangedVia = t.day(), firstRunes(t.By, building.MaxEntryName), t.Via
			a.gone = append(a.gone, strconv.Itoa(e.Number()))
		}
		set = append(set, e)
	}
	if len(set) == 0 {
		return a, nil
	}
	if set, err = b.SetEntries(ctx, memory, set); err != nil {
		return a, err
	}
	for _, e := range set {
		if !slices.ContainsFunc(b.Entries, func(o building.Entry) bool { return o.ID == e.ID }) {
			a.numbers = append(a.numbers, e.Number())
		}
	}
	a.files, err = j.readBack(ctx, memory)
	return a, err
}

// PlanRead is what somebody holds against the paper: rooms and openings with their sizes, and what was left open.
// Lengths are mm, areas m².
type PlanRead struct {
	Rooms     []RoomRead    `json:"rooms"`
	Openings  []OpeningRead `json:"openings"`
	Unchanged int           `json:"unchanged"`      // rooms and openings that are as before
	More      int           `json:"more,omitempty"` // new or changed ones that are not listed
	Notices   []NoticeRead  `json:"notices,omitempty"`
	Questions string        `json:"questions,omitempty"`
}

// RoomRead is a new or changed room. Width and depth are those of the box around it, x and y its corner at the left
// and bottom, from the zero of the drawing.
type RoomRead struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	X      float64  `json:"x"`
	Y      float64  `json:"y"`
	Width  float64  `json:"width_x"`
	Depth  float64  `json:"depth_y"`
	Area   *float64 `json:"area"`
	Height float64  `json:"clear_height,omitempty"`

	Before *RoomRead `json:"before,omitempty"` // of a room that was there
}

// OpeningRead is a new or changed opening.
type OpeningRead struct {
	ID     string     `json:"id"`
	Type   string     `json:"type"`
	Rooms  []string   `json:"rooms"` // names; one for an outer wall
	Width  *float64   `json:"width"`
	Height *float64   `json:"height"`
	From   [2]float64 `json:"from"` // both jambs, x and y from the zero of the drawing
	To     [2]float64 `json:"to"`
	Sill   *float64   `json:"sill"` // from the finished floor; below 0 when it starts at the raw floor

	Before *OpeningRead `json:"before,omitempty"`
}

// NoticeRead is a new remark or question of the check.
type NoticeRead struct {
	Finding string `json:"finding"`
	Text    string `json:"text"`
}

func (j *job) planRead(oldRooms []RoomRead, oldOpenings []OpeningRead, known []check.Finding, after *state) *PlanRead {
	p := &PlanRead{Rooms: []RoomRead{}, Openings: []OpeningRead{}}
	rooms, openings := j.sizes(after)
	for _, r := range rooms {
		i := slices.IndexFunc(oldRooms, func(o RoomRead) bool { return o.ID == r.ID })
		if i >= 0 {
			if reflect.DeepEqual(oldRooms[i], r) {
				p.Unchanged++
				continue
			}
			r.Before = &oldRooms[i]
		}
		if len(p.Rooms) == shownRooms {
			p.More++
			continue
		}
		p.Rooms = append(p.Rooms, r)
	}
	for _, o := range openings {
		i := slices.IndexFunc(oldOpenings, func(x OpeningRead) bool { return x.ID == o.ID })
		if i >= 0 {
			if reflect.DeepEqual(oldOpenings[i], o) {
				p.Unchanged++
				continue
			}
			o.Before = &oldOpenings[i]
		}
		if len(p.Openings) == shownObjects {
			p.More++
			continue
		}
		p.Openings = append(p.Openings, o)
	}
	for _, f := range after.found {
		if f.Severity != check.Notice || len(p.Notices) == shownFindings ||
			slices.ContainsFunc(known, func(o check.Finding) bool { return o.ID == f.ID }) {
			continue
		}
		p.Notices = append(p.Notices, NoticeRead{f.ID, f.Message})
	}
	return p
}

// sizes are the rooms and openings of a building in the numbers that stand on a plan.
func (j *job) sizes(of *state) (rooms []RoomRead, openings []OpeningRead) {
	names, name := map[string]string{}, j.names(of)
	for _, r := range of.result.Geometry.Rooms {
		text := ""
		if r.Name != nil {
			text = *r.Name
		}
		names[r.ID] = name(r.ID, text)
		read := RoomRead{ID: r.ID, Name: names[r.ID], Area: r.Area.Value}
		if len(r.Polygon) > 0 {
			low, high := r.Polygon[0], r.Polygon[0]
			for _, corner := range r.Polygon {
				for i := range corner {
					low[i], high[i] = min(low[i], corner[i]), max(high[i], corner[i])
				}
			}
			read.X, read.Y = math.Round(low[0]), math.Round(low[1])
			read.Width, read.Depth = math.Round(high[0]-low[0]), math.Round(high[1]-low[1])
		}
		if r.ClearHeight.Determined {
			read.Height = math.Round(r.ClearHeight.Max)
		}
		rooms = append(rooms, read)
	}
	for _, o := range of.result.Geometry.Openings {
		read := OpeningRead{ID: o.ID, Type: o.Type, Width: o.Width.Value, Height: o.Height.Value, Sill: o.SillHeight.Value}
		for i := range read.From {
			read.From[i], read.To[i] = math.Round(o.QuadInside[0][i]), math.Round(o.QuadInside[1][i])
		}
		for _, id := range o.Rooms {
			if id != nil {
				read.Rooms = append(read.Rooms, names[*id])
			}
		}
		openings = append(openings, read)
	}
	return rooms, openings
}
