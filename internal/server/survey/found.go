package survey

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/board"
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
	Room   string `json:"room,omitempty" jsonschema:"only lines in the walls of this room, seen from it or from the room behind; id or name"`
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
	Drawn       bool     `json:"drawn"` // the 3D view can show where it is
	// Walls are the rooms in whose walls it is, seen from either side, that have a drawing of their walls.
	Walls []Object `json:"walls,omitempty"`

	// Perhaps are the rooms of other storeys that a line high up or below the floor may reach. Nobody can tell, because the height of a storey
	// is missing.
	Perhaps []Object `json:"perhaps_also_in,omitempty"`

	around []string // the rooms it concerns, also those that cannot be drawn yet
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
	Measured bool          `json:"measured"` // otherwise there is no ring
	Ring     []plane.P2    `json:"ring"`
	Walls    []RoomWall    `json:"walls"` // clockwise, with the numbers of the corners as on a measuring sheet
	Openings [][2]plane.P2 `json:"openings"`
}

// RoomWall is one side of a room. Seen from inside, its first corner is on the left.
type RoomWall struct {
	Wall    string  `json:"wall"`             // 1-2
	Length  float64 `json:"length,omitempty"` // left out while it is not known
	Outside bool    `json:"outside"`
	To      string  `json:"to,omitempty"` // name of the room behind it

	points [2]string
}

// FoundArgs write one line. What is left out stays as it is.
type FoundArgs struct {
	Number  int        `json:"number,omitempty" jsonschema:"the found line to change; leave it out for a new one"`
	Kind    *string    `json:"kind,omitempty" jsonschema:"cable (default), pipe or duct"`
	Spots   []SpotArgs `json:"spots,omitempty" jsonschema:"where it was seen, in the order in which it runs; with number they are added to those that are there"`
	Replace bool       `json:"replace_spots,omitempty" jsonschema:"with number: spots take the place of those that are there, because one was wrong"`
	Look    *string    `json:"look,omitempty" jsonschema:"what it looks like or what is printed on it, e.g. NYM or copper"`
	Color   *string    `json:"color,omitempty"`
	Size    *string    `json:"size,omitempty" jsonschema:"as read off or estimated, e.g. 3x1.5 or 22 mm"`
	Live    *string    `json:"live,omitempty" jsonschema:"what the person says: live, dead or unknown (default). It is no proof"`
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
	longestWall = 100_000
)

func (j *job) lines(ctx context.Context, now *state) (*Result, error) {
	var args LinesPageArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	names, places := j.everything(now)
	all, err := j.foundLines(ctx, now, names)
	if err != nil {
		return nil, err
	}
	room := ""
	if args.Room != "" {
		if _, room, err = placeOf(now.b, "", args.Room); err != nil {
			return nil, err
		}
	}
	if err := j.onWalls(ctx, now, all); err != nil {
		return nil, err
	}
	list := func(lines []FoundLine) LinesAnswer {
		a := LinesAnswer{Count: len(lines)}
		a.Lines, a.Offset = page(lines, args.Offset, shownLines, pageBytes)
		return a
	}
	if j.Input.Tool.Name == ToolLines {
		if room != "" {
			all = slices.DeleteFunc(all, func(l FoundLine) bool { return !slices.Contains(l.Rooms, room) && !slices.Contains(l.around, room) })
		}
		return answeredWith(list(all), visibleJSON)
	}
	answer := LinesPage{LinesAnswer: list(all), Places: places, Circuits: []Object{}}
	if args.Number != 0 {
		if answer.Edit = lineOf(all, args.Number); answer.Edit == nil {
			return nil, fault.New(fault.Ref, "number", "no such found line")
		}
	}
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

func (j *job) foundLines(ctx context.Context, now *state, names *objectNames) ([]FoundLine, error) {
	lines := []FoundLine{}
	if len(now.b.Found) == 0 {
		return lines, nil
	}
	c, err := j.catalogue(ctx, now)
	if err != nil {
		return nil, err
	}
	board.Attach(now.b, now.result)
	for _, f := range now.b.Found {
		line := FoundLine{Found: f, Number: f.Number(), KindName: i18n.T(j.Input.Tool.Language, f.Kind), Where: []string{}, Rooms: []string{},
			FromName: j.nodeName(now, names, f.From), ToName: j.nodeName(now, names, f.To), OpenEnds: f.OpenEnds(),
			Drawn: slices.ContainsFunc(now.result.Geometry.Found, func(x *geometry.Found) bool { return x.ID == f.ID })}
		if s := now.b.System(f.Circuit); s != nil {
			line.CircuitName = names.of(s.Named, s.Type, s.ID)
		}
		for _, s := range f.Spots {
			line.Where = append(line.Where, j.spotText(now, c.SpotText, names, s))
			if s.Room != "" && !slices.Contains(line.Rooms, s.Room) {
				line.Rooms = append(line.Rooms, s.Room)
			}
		}
		lines = append(lines, line)
	}
	slices.SortStableFunc(lines, func(a, b FoundLine) int { return cmp.Compare(b.Number, a.Number) })
	return lines, nil
}

// onWalls adds the rooms whose drawing shows a line: whoever drills on the other side of the wall needs to know as well.
func (j *job) onWalls(ctx context.Context, now *state, lines []FoundLine) error {
	if len(lines) == 0 {
		return nil
	}
	m, err := j.drawable(ctx, now)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	drawn := func(room string) bool { return err == nil && m.Unrolls(room) } // the list is needed without a drawing too
	of, name := map[int][]Object{}, j.names(now)
	for _, s := range now.b.Storeys {
		for _, r := range s.Rooms {
			if !drawn(r.ID) {
				continue
			}
			for _, number := range m.FoundIn(r.ID) {
				of[number] = append(of[number], Object{r.ID, name(r.ID, said(r.Name))})
			}
		}
	}
	for i, l := range lines {
		lines[i].Walls = of[l.Number]
		for _, f := range now.result.Geometry.FoundOver {
			if f.Number != l.Number || slices.ContainsFunc(lines[i].Perhaps, func(o Object) bool { return o.ID == f.Room }) {
				continue
			}
			said := ""
			if r := now.b.Room(f.Room); r != nil && r.Name != nil {
				said = *r.Name
			}
			lines[i].Perhaps = append(lines[i].Perhaps, Object{f.Room, name(f.Room, said)})
			lines[i].around = append(lines[i].around, f.Room)
		}
		for _, room := range lines[i].Walls {
			lines[i].around = append(lines[i].around, room.ID)
		}
		for _, room := range board.RoomsAround(now.b, l.Found) { // by the model alone, where there is no drawing to go by
			if !drawn(room) {
				lines[i].around = append(lines[i].around, room)
			}
		}
	}
	return nil
}

// spotText words a place with one of the two ways of the catalogue.
func (j *job) spotText(now *state, text func(lang, room string, s building.Spot) string, names *objectNames, s building.Spot) string {
	name := ""
	if r := now.b.Room(s.Room); r != nil && r.Name != nil {
		name = *r.Name
	}
	return text(j.Input.Tool.Language, names.room(s.Room, name), s)
}

// nodeName is that of any node, also of one that is no longer there.
func (j *job) nodeName(now *state, names *objectNames, id string) string {
	if o := names.all[id]; o.Name != "" || id == "" {
		return o.Name
	}
	if n := now.b.Node(id); n != nil {
		return names.of(n.Named, n.Type, n.ID) + " (" + i18n.T(j.Input.Tool.Language, "removed") + ")"
	}
	return id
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
	sketch.Measured = !slices.ContainsFunc(r.Corners, func(p string) bool { _, known := r.Positions[p]; return !known })
	for i, p := range r.Corners {
		q := r.Corners[(i+1)%len(r.Corners)]
		wall := RoomWall{Wall: r.Marks[p] + "-" + r.Marks[q], points: [2]string{p, q}}
		from, known := r.Positions[p]
		if to, both := r.Positions[q]; known && both {
			wall.Length = math.Round(plane.Dist(from, to))
		}
		if sketch.Measured {
			sketch.Ring = append(sketch.Ring, from)
		}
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
		if !sketch.Measured {
			break
		}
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
		if given.Room != "" || given.Wall != "" || given.Along != nil || given.Height != nil {
			return building.Spot{}, fault.New(fault.Usage, given.Point, "is either a point or a place on a wall")
		}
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
		length := w.Length
		if length == 0 { // a wall that nobody has measured yet
			length = longestWall
		}
		for _, x := range []struct {
			value *float64
			most  float64
			fits  func(mm float64) bool
		}{
			{given.Along, length, func(mm float64) bool { return board.OnWall(length, mm) }},
			{given.Height, highestSpot, func(mm float64) bool { return mm <= highestSpot }},
		} {
			if x.value != nil && !(*x.value >= 0 && x.fits(*x.value)) {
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
		lines, err := j.foundLines(ctx, now, names)
		if err != nil {
			return nil, err
		}
		if c.LineBefore = lineOf(lines, args.Number); c.LineBefore == nil {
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
		catalogue, err := j.catalogue(ctx, now)
		if err != nil {
			return nil, err
		}
		about := strings.TrimSpace(fmt.Sprintf("%s %s", cmp.Or(f.Look, i18n.T(t.Language, f.Kind)), f.Size)) + ", " + j.spotText(now, catalogue.LastingSpotText, names, f.Spots[0])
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
	after, err := j.replace(ctx, now, files)
	if err != nil {
		return nil, err
	}
	if !args.Remove {
		names, _ := j.everything(after)
		lines, err := j.foundLines(ctx, after, names)
		if err != nil {
			return nil, err
		}
		c.Line = lineOf(lines, number)
	}
	c.NeedsConfirm = args.Number != 0 && !t.Confirmed
	return j.changedTo(ctx, now, after, c)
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
	} else if args.Live != nil && args.By == nil {
		f.By = ""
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
	if args.Replace {
		f.Spots = nil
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
