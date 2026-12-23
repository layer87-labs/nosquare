package survey

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/draft"
	"github.com/layer87-labs/nosquare/fault"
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
	memory := storage.NewMemory(now.files)
	made, err := draft.Apply(ctx, memory, []byte(args.Plan), "plan", args.Replace)
	if err != nil {
		return nil, err
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	c := Change{NeedsConfirm: !j.Input.Tool.Confirmed}
	for _, remark := range made.Remarks {
		c.Remarks = append(c.Remarks, remark.In(j.Input.Tool.Language))
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.open(ctx, files)
	if err != nil {
		return nil, err
	}
	c.Plan = j.planRead(now, after)
	return j.changedTo(now, after, c)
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

func (j *job) planRead(now, after *state) *PlanRead {
	p := &PlanRead{Rooms: []RoomRead{}, Openings: []OpeningRead{}}
	oldRooms, oldOpenings := j.sizes(now)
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
			slices.ContainsFunc(now.found, func(o check.Finding) bool { return o.ID == f.ID }) {
			continue
		}
		p.Notices = append(p.Notices, NoticeRead{f.ID, f.Message})
		if f.Class == check.Question {
			p.Questions = "The open questions are kept with the drawing. To get them onto the to-do list of the person, " +
				"store the plan, then call write_entry with their finding ids."
		}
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
