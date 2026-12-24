package survey

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

// Cables and pipes that somebody came across with a wall open. Of most only one place is known at first; the open ends
// become a question on the to-do list.

// LinesArgs choose what to read.
type LinesArgs struct {
	Room   string `json:"room,omitempty" jsonschema:"only lines seen in this room, id or name"`
	Offset int    `json:"offset,omitempty" jsonschema:"where to go on, from next_offset"`
}

// LinesPageArgs are those of the page: Room is the one of the form, Number the line to change.
type LinesPageArgs struct {
	LinesArgs
	Number int `json:"number,omitempty"`
}

// LinesAnswer are found lines.
type LinesAnswer struct {
	Count  int         `json:"count"`
	Lines  []FoundLine `json:"found_lines"` // the newest first
	Offset int         `json:"next_offset,omitempty"`
}

// FoundLine is one of them, with everything it names in words.
type FoundLine struct {
	*building.Found
	Number      int      `json:"number"`
	KindName    string   `json:"kind_name"`
	Where       []string `json:"where"` // one text for each spot
	Rooms       []string `json:"rooms"` // ids
	FromName    string   `json:"from_name,omitempty"`
	ToName      string   `json:"to_name,omitempty"`
	CircuitName string   `json:"circuit_name,omitempty"`
	OpenEnds    int      `json:"open_ends"`
}

// LinesPage is what the page needs besides.
type LinesPage struct {
	LinesAnswer
	Edit     *FoundLine      `json:"edit,omitempty"`
	Storeys  []OutlineStorey `json:"storeys"`
	Room     *RoomSketch     `json:"room,omitempty"` // the one that was asked for
	Places   []BoxPlace      `json:"places"`         // what a line may lead to
	Circuits []Object        `json:"circuits"`
}

// RoomSketch is a room to find the right wall in. Lengths are mm.
type RoomSketch struct {
	Object
	Ring     []plane.P2    `json:"ring"`
	Walls    []RoomWall    `json:"walls"` // clockwise, with the numbers of the corners as on a measuring sheet
	Openings [][2]plane.P2 `json:"openings"`
}

// RoomWall is one side of a room. Seen from inside, its first corner is on the left.
type RoomWall struct {
	Wall    string      `json:"wall"` // 1-2
	Length  float64     `json:"length"`
	Ends    [2]plane.P2 `json:"ends"`
	Outside bool        `json:"outside"`
	To      string      `json:"to,omitempty"` // name of the room behind it

	points [2]string
}

// FoundArgs write one line. What is left out stays as it is.
type FoundArgs struct {
	Number  int        `json:"number,omitempty" jsonschema:"the found line to change; leave it out for a new one"`
	Kind    *string    `json:"kind,omitempty" jsonschema:"cable (default), pipe or duct"`
	Spots   []SpotArgs `json:"spots,omitempty" jsonschema:"where it was seen, in the order in which it runs; with number they are added to those that are there"`
	Look    *string    `json:"look,omitempty" jsonschema:"what it looks like or what is printed on it, e.g. NYM or copper"`
	Color   *string    `json:"color,omitempty"`
	Size    *string    `json:"size,omitempty" jsonschema:"as read off or estimated, e.g. 3x1.5 or 22 mm"`
	Live    *string    `json:"live,omitempty" jsonschema:"what the person says: live, dead or unknown (default). Never a proof"`
	By      *string    `json:"by,omitempty" jsonschema:"who says that it is live or dead; default: the person"`
	Guess   *string    `json:"guess,omitempty" jsonschema:"what it might be, in the words of the person"`
	From    *string    `json:"from,omitempty" jsonschema:"what it comes from, once known: id or name of a socket, board, valve and so on; empty: not known"`
	To      *string    `json:"to,omitempty" jsonschema:"what it leads to, once known"`
	Circuit *string    `json:"circuit,omitempty" jsonschema:"its circuit, once known: id or name"`
	Note    *string    `json:"note,omitempty"`
	Remove  bool       `json:"remove,omitempty" jsonschema:"take out a line that was written down by mistake; only with number"`
}

// SpotArgs are one place on a wall, or a point outside.
type SpotArgs struct {
	Room   string   `json:"room,omitempty" jsonschema:"id or name"`
	Wall   string   `json:"wall,omitempty" jsonschema:"the wall by its two corner numbers as on a measuring sheet, e.g. 1-2; along_mm counts from the first. Seen from inside the room, wall 1-2 has corner 1 on the left"`
	Along  *float64 `json:"along_mm,omitempty" jsonschema:"from the first corner of the wall"`
	Height *float64 `json:"height_mm,omitempty" jsonschema:"above the finished floor"`
	Point  string   `json:"point,omitempty" jsonschema:"instead of a wall: id of a point of the model, e.g. of the plot"`
}

const (
	shownLines  = 100
	highestSpot = 10_000 // mm above the floor
)

func (j *job) lines(ctx context.Context, now *state) (*Result, error) {
	var args LinesPageArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	names, places := j.everything(now)
	all := j.foundLines(now, names)
	room := ""
	if args.Room != "" {
		var err error
		if _, room, err = placeOf(now.b, "", args.Room); err != nil {
			return nil, err
		}
	}
	list := func(lines []FoundLine) LinesAnswer {
		a := LinesAnswer{Count: len(lines)}
		a.Lines, a.Offset = page(lines, args.Offset, shownLines, pageBytes)
		return a
	}
	if j.Input.Tool.Name == ToolLines {
		if room != "" {
			all = slices.DeleteFunc(all, func(l FoundLine) bool { return !slices.Contains(l.Rooms, room) })
		}
		return answeredWith(list(all), visibleJSON)
	}
	answer := LinesPage{LinesAnswer: list(all), Places: places, Circuits: []Object{}}
	if args.Number != 0 {
		if answer.Edit = lineOf(all, args.Number); answer.Edit == nil {
			return nil, fault.New(fault.Ref, "number", "no such found line")
		}
	}
	var err error
	if answer.Storeys, err = j.storeys(ctx, now); err != nil {
		return nil, err
	}
	if room != "" {
		if answer.Room, err = j.roomSketch(ctx, now, room); err != nil {
			return nil, err
		}
	}
	for _, s := range now.b.Systems {
		answer.Circuits = append(answer.Circuits, Object{s.ID, names.of(s.Named, s.Type, s.ID)})
	}
	return answeredWith(answer, visibleJSON)
}

// everything are the names of all nodes, not only of the electrical ones.
func (j *job) everything(now *state) (*objectNames, []BoxPlace) {
	names := &objectNames{now: now, lang: j.Input.Tool.Language, room: j.names(now), every: true}
	return names, names.places()
}

func (j *job) foundLines(now *state, names *objectNames) []FoundLine {
	lines := []FoundLine{}
	for _, f := range now.b.Found {
		line := FoundLine{Found: f, Number: f.Number(), KindName: i18n.T(j.Input.Tool.Language, f.Kind), Where: []string{}, Rooms: []string{},
			FromName: names.all[f.From].Name, ToName: names.all[f.To].Name, OpenEnds: f.OpenEnds()}
		if s := now.b.System(f.Circuit); s != nil {
			line.CircuitName = names.of(s.Named, s.Type, s.ID)
		}
		for _, s := range f.Spots {
			line.Where = append(line.Where, j.spotText(now, names, s))
			if s.Room != "" && !slices.Contains(line.Rooms, s.Room) {
				line.Rooms = append(line.Rooms, s.Room)
			}
		}
		lines = append(lines, line)
	}
	slices.SortStableFunc(lines, func(a, b FoundLine) int { return cmp.Compare(b.Number, a.Number) })
	return lines
}

func (j *job) spotText(now *state, names *objectNames, s building.Spot) string {
	if s.Point != "" {
		return s.Point
	}
	name := ""
	if r := now.b.Room(s.Room); r != nil && r.Name != nil {
		name = *r.Name
	}
	lang, parts := j.Input.Tool.Language, []string{names.room(s.Room, name)}
	if s.Along != nil {
		parts = append(parts, i18n.T(lang, "%s cm from the corner", strconv.FormatFloat(*s.Along/10, 'f', -1, 64)))
	}
	if s.Height != nil {
		parts = append(parts, i18n.T(lang, "%s cm above the floor", strconv.FormatFloat(*s.Height/10, 'f', -1, 64)))
	}
	return strings.Join(parts, ", ")
}

// roomSketch is what somebody needs to say which wall it is.
func (j *job) roomSketch(ctx context.Context, now *state, id string) (*RoomSketch, error) {
	c, err := j.catalogue(ctx, now)
	if err != nil {
		return nil, err
	}
	name, rooms := j.names(now), c.Rooms()
	i := slices.IndexFunc(rooms, func(r *survey.Room) bool { return r.ID == id })
	if i < 0 {
		return nil, fault.New(fault.Ref, id, "no such room")
	}
	r := rooms[i]
	sketch := &RoomSketch{Object: Object{id, name(id, r.Name)}, Ring: []plane.P2{}, Walls: []RoomWall{}, Openings: [][2]plane.P2{}}
	for i, p := range r.Corners {
		q := r.Corners[(i+1)%len(r.Corners)]
		sketch.Ring = append(sketch.Ring, r.Positions[p])
		wall := RoomWall{Wall: r.Marks[p] + "-" + r.Marks[q], Length: math.Round(plane.Dist(r.Positions[p], r.Positions[q])),
			Ends: [2]plane.P2{r.Positions[p], r.Positions[q]}, points: [2]string{p, q}}
		for _, w := range now.result.Geometry.Walls {
			ours := slices.IndexFunc(w.Faces, func(f geometry.WallFace) bool {
				return f.Room != nil && *f.Room == id && slices.Contains(f.Points, p) && slices.Contains(f.Points, q)
			})
			if ours < 0 {
				continue
			}
			wall.Outside = w.External
			for k, other := range w.Faces {
				if k == ours || other.Room == nil {
					continue
				}
				if behind := now.b.Room(*other.Room); behind != nil {
					text := ""
					if behind.Name != nil {
						text = *behind.Name
					}
					wall.To = name(behind.ID, text)
				}
			}
		}
		sketch.Walls = append(sketch.Walls, wall)
	}
	for _, o := range now.result.Geometry.Openings {
		for side, quad := range [2][4]geometry.Point3{o.QuadInside, o.QuadOutside} {
			if o.Rooms[side] != nil && *o.Rooms[side] == id {
				sketch.Openings = append(sketch.Openings, [2]plane.P2{quad[0].Plan(), quad[1].Plan()})
			}
		}
	}
	return sketch, nil
}

func (j *job) spot(ctx context.Context, now *state, given SpotArgs) (building.Spot, error) {
	if given.Point != "" {
		if now.b.Point(given.Point) == nil {
			return building.Spot{}, fault.New(fault.Ref, given.Point, "no such point")
		}
		return building.Spot{Point: given.Point}, nil
	}
	if given.Room == "" {
		return building.Spot{}, fault.New(fault.Usage, "room", "a found line needs a place where it was seen")
	}
	_, id, err := placeOf(now.b, "", given.Room)
	if err != nil {
		return building.Spot{}, err
	}
	sketch, err := j.roomSketch(ctx, now, id)
	if err != nil {
		return building.Spot{}, err
	}
	var walls []string
	for _, w := range sketch.Walls {
		walls = append(walls, w.Wall)
		edge := w.points
		if first, second, _ := strings.Cut(w.Wall, "-"); given.Wall == second+"-"+first {
			edge[0], edge[1] = edge[1], edge[0]
		} else if given.Wall != w.Wall {
			continue
		}
		for _, x := range []struct {
			value *float64
			most  float64
		}{{given.Along, w.Length}, {given.Height, highestSpot}} {
			if x.value != nil && !(*x.value >= 0 && *x.value <= x.most) {
				return building.Spot{}, fault.New(fault.Usage, given.Wall, "%s mm does not fit; it has to be between 0 and %s mm",
					strconv.FormatFloat(*x.value, 'f', -1, 64), strconv.FormatFloat(x.most, 'f', -1, 64))
			}
		}
		return building.Spot{Room: id, Edge: edge[:], Anchor: edge[0], Along: given.Along, Height: given.Height}, nil
	}
	return building.Spot{}, fault.New(fault.Ref, given.Wall, "no such wall; the room has %s", strings.Join(walls, ", "))
}

func (j *job) found(ctx context.Context, now *state) (*Result, error) {
	t := j.Input.Tool
	var args FoundArgs
	if err := t.arguments(&args); err != nil {
		return nil, err
	}
	f, c := building.Found{Kind: "cable", Live: "unknown", Date: t.day()}, Change{}
	names, _ := j.everything(now)
	if args.Number != 0 {
		if c.LineBefore = lineOf(j.foundLines(now, names), args.Number); c.LineBefore == nil {
			return nil, fault.New(fault.Ref, "number", "no such found line")
		}
		f = *c.LineBefore.Found
		f.Spots = slices.Clone(f.Spots)
	} else if args.Remove {
		return nil, fault.New(fault.Usage, "remove", "needs the number of the line")
	}
	if err := j.describe(ctx, now, &f, args); err != nil {
		return nil, err
	}
	memory, number := storage.NewMemory(now.files), args.Number
	if args.Remove {
		if err := now.b.RemoveFound(ctx, memory, f.ID); err != nil {
			return nil, err
		}
	} else {
		if len(f.Spots) == 0 {
			return nil, fault.New(fault.Usage, "spots", "a found line needs a place where it was seen")
		}
		about := strings.TrimSpace(fmt.Sprintf("%s %s", cmp.Or(f.Look, i18n.T(t.Language, f.Kind)), f.Size)) + ", " + j.spotText(now, names, f.Spots[0])
		written, err := now.b.RecordFound(ctx, memory, f, i18n.T(t.Language, "Where does the line found here lead? (%s)", about), t.day(), cmp.Or(t.Via, "ai"))
		if err != nil {
			return nil, err
		}
		number = written.Number()
	}
	files, err := j.readBack(ctx, memory)
	if err != nil {
		return nil, err
	}
	if err := j.Limits.weigh(files); err != nil {
		return nil, err
	}
	after, err := j.open(ctx, files)
	if err != nil {
		return nil, err
	}
	if !args.Remove {
		names, _ := j.everything(after)
		c.Line = lineOf(j.foundLines(after, names), number)
	}
	c.NeedsConfirm = args.Number != 0 && !t.Confirmed
	return j.changedTo(now, after, c)
}

// describe puts what was given into the line.
func (j *job) describe(ctx context.Context, now *state, f *building.Found, args FoundArgs) error {
	t := j.Input.Tool
	for _, x := range []struct{ to, given *string }{{&f.Kind, args.Kind}, {&f.Look, args.Look}, {&f.Color, args.Color}, {&f.Size, args.Size},
		{&f.Live, args.Live}, {&f.By, args.By}, {&f.Guess, args.Guess}, {&f.Note, args.Note}} {
		if x.given != nil {
			*x.to = strings.TrimSpace(*x.given)
		}
	}
	if args.Live != nil && args.By == nil && f.Live != "unknown" { // such a statement needs somebody who made it
		f.By, f.Date = t.By, t.day()
	}
	for _, x := range []struct{ to, given *string }{{&f.From, args.From}, {&f.To, args.To}} {
		if x.given == nil {
			continue
		}
		*x.to = ""
		if *x.given != "" {
			node, err := namedNode(now.b, *x.given)
			if err != nil {
				return err
			}
			*x.to = node
		}
	}
	if args.Circuit != nil {
		f.Circuit = ""
		if *args.Circuit != "" {
			circuits, err := circuitsNamed(now.b, []string{*args.Circuit})
			if err != nil {
				return err
			}
			f.Circuit = circuits[0]
		}
	}
	for _, given := range args.Spots {
		s, err := j.spot(ctx, now, given)
		if err != nil {
			return err
		}
		f.Spots = append(f.Spots, s)
	}
	return nil
}

func lineOf(lines []FoundLine, number int) *FoundLine {
	if i := slices.IndexFunc(lines, func(l FoundLine) bool { return l.Number == number }); i >= 0 {
		return &lines[i]
	}
	return nil
}
