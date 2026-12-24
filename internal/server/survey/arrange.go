package survey

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/arrange"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

// maxPieces is how many objects one arrangement moves, adds or leaves out.
const maxPieces = 40

// Arrangement says where furniture stands. What it does not name stays where it is.
type Arrangement struct {
	Room    string    `json:"room,omitempty" jsonschema:"id of the room; not needed when the building has only one"`
	Pieces  []PieceAt `json:"pieces,omitempty" jsonschema:"pieces to move or to add; all others stay where they are"`
	Without []string  `json:"without,omitempty" jsonschema:"ids of pieces to leave out of the room"`
}

// ArrangeArgs are an Arrangement to try, and how to show it.
type ArrangeArgs struct {
	Arrangement
	Picture string `json:"picture,omitempty" jsonschema:"both (default), view: in 3D, plan: from above, or none"`
	From    string `json:"from,omitempty" jsonschema:"corner number to look from in the 3D picture; default: the one from which least is hidden"`
}

// PieceAt is one piece of it: one that is there, or a new one.
type PieceAt struct {
	ID       string            `json:"id,omitempty" jsonschema:"piece that is there or was taken out; leave it out for a new one"`
	Template string            `json:"template,omitempty" jsonschema:"new piece: name from read_model part=objects, such as bed, table or shelf; box for anything of which only width, depth and height are known"`
	Name     string            `json:"name,omitempty" jsonschema:"what the person calls it"`
	X        *float64          `json:"x,omitempty" jsonschema:"mm to the middle of the piece, from the left of the plan; needed for a new one"`
	Y        *float64          `json:"y,omitempty" jsonschema:"mm to the middle of the piece, from the lower edge of the plan; needed for a new one"`
	Turn     *float64          `json:"turn,omitempty" jsonschema:"degrees counter-clockwise from above; 0: its back is towards the lower edge of the plan, 90: right, 180: upper, 270: left"`
	Above    string            `json:"above,omitempty" jsonschema:"height of its bottom above the floor, for what hangs on a wall"`
	Sizes    map[string]string `json:"sizes,omitempty" jsonschema:"what the person has measured, e.g. width: 140cm, depth: 2000; ~140cm when it is an estimate. Leave out what nobody knows"`
	Colors   map[string]string `json:"colors,omitempty" jsonschema:"e.g. body: white"`
	Mirror   *bool             `json:"mirror,omitempty" jsonschema:"left and right exchanged, e.g. for a corner sofa"`
	Planned  bool              `json:"planned,omitempty" jsonschema:"new piece that the person does not have yet"`
}

// ArrangeAnswer is a room as it would look.
type ArrangeAnswer struct {
	Room    *arrange.Room  `json:"room"`
	Facts   []arrange.Fact `json:"facts"`
	Unknown []string       `json:"unknown"`
	Tried   bool           `json:"tried"` // false: the room as it is
	Remark  string         `json:"remark"`
}

const (
	arrangedRemark = "Nothing is stored. To store it when the person wants that: edit_model with one operation {op: arrange, arrange: {room, pieces, without}} and the same values."
	presentRemark  = "This is the room as it is recorded. x and y count in mm from the lower left of the plan to the middle of a piece."
)

func (j *job) tryArrangement(ctx context.Context, now *state) (*Result, error) {
	var args ArrangeArgs
	if err := j.Input.Tool.arguments(&args); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"", "both", "view", "plan", "none"}, args.Picture) {
		return nil, fault.New(fault.Usage, "picture", "picture is both, view, plan or none")
	}
	id, err := j.roomFor(now.b, now.result.Geometry, args.Room)
	if err != nil {
		return nil, err
	}
	args.Room = id
	answer := ArrangeAnswer{Remark: presentRemark}
	if len(args.Pieces)+len(args.Without) > 0 {
		catalogue, err := j.catalogue(ctx, now)
		if err != nil {
			return nil, err
		}
		store := storage.NewMemory(now.files)
		if err := j.arrange(ctx, catalogue, store, args.Arrangement); err != nil {
			return nil, err
		}
		files, err := j.readBack(ctx, store)
		if err != nil {
			return nil, err
		}
		if now, err = j.open(ctx, files); err != nil {
			return nil, err
		}
		answer.Tried, answer.Remark = true, arrangedRemark
	}
	catalogue, err := j.catalogue(ctx, now)
	if err != nil {
		return nil, err
	}
	if answer.Room, err = arrange.Of(now.b, now.result.Geometry, id, roomOf(catalogue, id).Marks, now.found, j.Input.Tool.Language); err != nil {
		return nil, err
	}
	answer.Facts, answer.Unknown = answer.Room.Facts()
	result, err := answered(answer)
	if err != nil {
		return nil, err
	}
	if args.Picture != "plan" && args.Picture != "none" {
		view, err := answer.Room.View(args.From)
		if err != nil {
			return nil, err
		}
		result.Pictures = append(result.Pictures, view)
	}
	if args.Picture != "view" && args.Picture != "none" {
		plan, err := answer.Room.Plan()
		if err != nil {
			return nil, err
		}
		result.Pictures = append(result.Pictures, plan)
	}
	return result, nil
}

// roomFor takes the only room of a building when none is named.
func (j *job) roomFor(b *building.Building, g *geometry.Geometry, id string) (string, error) {
	var ids []string
	for _, r := range g.Rooms {
		if r.State != building.Removed {
			ids = append(ids, r.ID)
		}
	}
	switch {
	case id != "":
		if b.Room(id) == nil || !slices.Contains(ids, id) {
			return "", fault.New(fault.Ref, "room", "there is no %s %q", "room", short(id))
		}
		return id, nil
	case len(ids) == 0:
		return "", fault.New(fault.Usage, "room", "the building has no room yet")
	case len(ids) > 1:
		return "", fault.New(fault.Usage, "room", "say which room; the building has %d: %s", len(ids), strings.Join(ids[:min(len(ids), shownRooms)], ", "))
	}
	return ids[0], nil
}

func roomOf(c *survey.Catalogue, id string) *survey.Room {
	rooms := c.Rooms()
	if i := slices.IndexFunc(rooms, func(r *survey.Room) bool { return r.ID == id }); i >= 0 {
		return rooms[i]
	}
	return &survey.Room{}
}

func (j *job) storeArrangement(ctx context.Context, e *editor, a *Arrangement) error {
	if a == nil || len(a.Pieces)+len(a.Without) == 0 {
		return fault.New(fault.Usage, "", "arrange is missing")
	}
	return j.placing(ctx, e, func(catalogue *survey.Catalogue, store building.Store) error {
		var err error
		args := *a
		if args.Room, err = j.roomFor(catalogue.Building, catalogue.Derived.Geometry, a.Room); err != nil {
			return err
		}
		return j.arrange(ctx, catalogue, store, args)
	})
}

// arrange writes the places into the files in store. Trying and storing share it, so that what is stored is what was
// shown.
func (j *job) arrange(ctx context.Context, catalogue *survey.Catalogue, store building.Store, a Arrangement) error {
	if len(a.Pieces)+len(a.Without) > maxPieces {
		return fault.New(fault.Limit, "pieces", "at most %d pieces at once", maxPieces)
	}
	b, room := catalogue.Building, roomOf(catalogue, a.Room)
	r, err := arrange.Of(b, catalogue.Derived.Geometry, a.Room, room.Marks, nil, j.Input.Tool.Language)
	if err != nil {
		return err
	}
	var walls []arrange.Wall
	for i, p := range room.Corners { // clockwise; the walls of a geometry run the other way
		q := room.Corners[(i+1)%len(room.Corners)]
		from, known := room.Positions[q]
		if to, both := room.Positions[p]; known && both {
			walls = append(walls, arrange.Wall{Corners: [2]string{room.Marks[q], room.Marks[p]}, A: from, B: to})
		}
	}
	if len(walls) == 0 {
		return fault.New(fault.Usage, a.Room, "the corners of %s are not known yet, so nothing can be placed; measure it first", r.Name)
	}
	named := map[string]bool{}
	movable := func(place, id string) error {
		inside := slices.ContainsFunc(r.Pieces, func(p arrange.Piece) bool { return p.ID == id }) ||
			slices.ContainsFunc(r.Gone, func(p arrange.TakenPiece) bool { return p.ID == id })
		switch {
		case !inside:
			return fault.New(fault.Ref, place, "%q is no piece of furniture of this room", short(id))
		case named[id]:
			return fault.New(fault.Usage, place, "%s is named twice", id)
		}
		named[id] = true
		return nil
	}
	var pieces []furniture.Piece
	for i, p := range a.Pieces {
		place := "pieces " + strconv.Itoa(i+1)
		piece, err := j.pieceOf(b, r, walls, room, p, place, movable)
		if err != nil {
			return err
		}
		pieces = append(pieces, piece)
	}
	for _, id := range a.Without {
		if err := movable("without", id); err != nil {
			return err
		}
	}
	_, err = furniture.Arrange(ctx, store, b, pieces, a.Without, j.Input.Tool.Time[:10])
	return err
}

func (j *job) pieceOf(b *building.Building, r *arrange.Room, walls []arrange.Wall, room *survey.Room, p PieceAt, place string, movable func(place, id string) error) (piece furniture.Piece, err error) {
	c := furniture.Change{Name: strings.TrimSpace(p.Name), Mirror: p.Mirror, Colors: p.Colors, Params: map[string]furniture.Measure{}, Middle: true, Told: true,
		Origin: furniture.Origin{Source: "survey", By: j.Input.Tool.By, Date: j.Input.Tool.Time[:10]}}
	for _, name := range slices.Sorted(maps.Keys(p.Sizes)) {
		m, err := furniture.ParseMeasure(p.Sizes[name])
		if err != nil {
			return piece, at(err, place)
		}
		c.Params[name] = m
	}
	x, y, turn, depth := 0.0, 0.0, 0.0, 0.0
	switch {
	case p.ID != "" && p.Template != "":
		return piece, fault.New(fault.Usage, place, "give id for a piece that is there or template for a new one, not both")
	case p.ID != "":
		if err := movable(place, p.ID); err != nil {
			return piece, err
		}
		depth = r.Depth(p.ID)
		if i := slices.IndexFunc(r.Pieces, func(x arrange.Piece) bool { return x.ID == p.ID }); i >= 0 {
			x, y, turn = r.Pieces[i].X, r.Pieces[i].Y, r.Pieces[i].Turn
		} else if p.X == nil || p.Y == nil {
			return piece, fault.New(fault.Usage, place, "x and y are missing")
		}
	default:
		t := b.Template(p.Template)
		if t == nil {
			return piece, fault.New(fault.Ref, place, "there is no template %q; read_model part=objects lists them, and box stands for anything else", short(p.Template))
		}
		if p.X == nil || p.Y == nil {
			return piece, fault.New(fault.Usage, place, "x and y are missing")
		}
		for _, param := range t.Params {
			if param.Name == "depth" {
				depth = param.Default
			}
		}
		c.Out, c.Above = &furniture.Measure{}, &furniture.Measure{}
	}
	if m, given := c.Params["depth"]; given {
		depth = m.Value
	}
	if p.X != nil {
		x = *p.X
	}
	if p.Y != nil {
		y = *p.Y
	}
	if p.Turn != nil {
		turn = *p.Turn
	}
	if max(x, y) > 1e6 || min(x, y) < -1e6 || max(turn, -turn) > 3600 {
		return piece, fault.New(fault.Usage, place, "the place is far outside of the room")
	}
	if p.Above != "" {
		m, err := furniture.ParseMeasure(p.Above)
		if err != nil {
			return piece, at(err, place)
		}
		c.Above = &m
	}
	wall, along, out, rest := r.Hang(walls, x, y, turn, depth)
	c.Room = r.ID
	if c.Edge, c.Anchor, err = room.Wall(b.Room(r.ID).Boundary, wall.Corners, wall.Corners[0]); err != nil {
		return piece, at(err, place)
	}
	c.Along, c.Out, c.Turn = &furniture.Measure{Value: along}, &furniture.Measure{Value: out}, &rest
	return furniture.Piece{ID: p.ID, Template: p.Template, Planned: p.Planned, Change: c}, nil
}
