package survey

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/survey"
)

// What else is recorded about the thing that a new value is about.

const (
	replacesCurrent = "current"
	shownValues     = 10 // of one thing
)

// Counted says for a new value which others there are for the same thing, and what all of them come to.
type Counted struct {
	ID     string         `json:"id"` // the new one
	Beside []CountedValue `json:"counts_beside,omitempty"`
	Gone   []CountedValue `json:"no_longer_counts,omitempty"` // because of it
	More   int            `json:"more,omitempty"`
	Result *CountedValue  `json:"result,omitempty"` // what the model takes; missing where that is no single number
	// Held are assumptions that keep a floor from going where a new height wants it.
	Held  []string `json:"held_by,omitempty"`
	moves string   // the room whose floor would move with `replaces: current`
}

// CountedValue is one of them.
type CountedValue struct {
	ID     string  `json:"id,omitempty"`
	Value  any     `json:"value"`
	Sigma  float64 `json:"sigma,omitempty"`
	Source string  `json:"source,omitempty"`
}

func countedValue(o *observation.Observation) CountedValue {
	v := CountedValue{ID: o.ID, Sigma: o.Sigma, Source: o.Source}
	switch {
	case o.Kind == observation.Position:
		v.Value = map[string]float64{"along": o.Along, "height": o.Height, "depth": o.Depth}
	case o.Kind == observation.Constraint:
		v.Value = strings.TrimSpace(o.Relation + " " + o.To)
	case o.Kind == observation.Property:
		v.Value = o.Content
	case len(o.Value) == 1:
		v.Value = o.Value[0]
	default:
		v.Value = o.Value
	}
	return v
}

// adds says whether several rows of a kind about one thing count together.
func adds(o *observation.Observation) bool {
	switch o.Kind {
	case observation.Photo, observation.Note, observation.Skip, observation.Property, observation.Signal, observation.Constraint, observation.Chain:
		return false
	}
	return true
}

// beside looks up what counts beside new rows, and what no longer does. Rows about something new are left out.
func beside(added []*canon.Node, before, after *state) (all []Counted) {
	if len(added) == 0 {
		return nil
	}
	rows, was := after.b.Rows(), before.b.Rows()
	now := make(map[string]*observation.Observation, len(rows))
	for _, o := range rows {
		now[o.ID] = o
	}
	first := map[string]bool{} // rows that were told already
	for _, node := range added {
		o := now[text(node, "id")]
		if o == nil || o.Kind == observation.Note {
			continue
		}
		c := Counted{ID: o.ID}
		tell := func(list *[]CountedValue, x *observation.Observation) {
			if len(c.Beside)+len(c.Gone) == shownValues {
				c.More++
				return
			}
			value := countedValue(x)
			if h, ok := value.Value.(float64); ok && x.Kind == observation.LevelTransfer && x.From != o.From {
				value.Value = -h // as the new row has it, from the same end
			}
			*list = append(*list, value)
		}
		var rooms []string
		if o.Kind == observation.LevelTransfer {
			rooms = roomFloors(after.b, o)
		}
		for _, x := range was {
			if now[x.ID] == nil && !first[x.ID] && (x.ID == o.Supersedes || o.SameThing(x) || keeps(x, rooms)) {
				first[x.ID] = true
				tell(&c.Gone, x)
			}
		}
		if adds(o) {
			for _, x := range rows {
				if x != o && o.SameThing(x) {
					tell(&c.Beside, x)
				}
			}
		}
		c.hold(o, after, rows)
		if len(c.Beside)+len(c.Gone)+len(c.Held) == 0 {
			continue
		}
		if len(all) == shownObjects {
			break
		}
		c.Result = comesTo(o, after, rows)
		all = append(all, c)
	}
	return all
}

// comesTo is what the model takes for the thing a row is about, where that is easy to say.
func comesTo(o *observation.Observation, now *state, rows []*observation.Observation) *CountedValue {
	switch o.Kind {
	case observation.Distance:
		if d, known := now.distance(o.From, o.To); known {
			return &CountedValue{Value: plane.R1(d)}
		}
	case observation.LevelTransfer:
		if d, known := now.higher(o); known {
			return &CountedValue{Value: plane.R1(d)}
		}
	case observation.Dimension:
		if q := geometry.Taken(now.b, o.Target.ID, o.Param); q != nil && q.Value != nil && q.Sigma != nil {
			return &CountedValue{Value: *q.Value, Sigma: *q.Sigma, Source: string(q.Provenance)}
		}
	case observation.Position:
		var total, along, height, depth float64
		for _, x := range rows {
			if x.Kind == o.Kind && o.SameThing(x) {
				w := 1 / (x.Sigma * x.Sigma)
				total, along, height, depth = total+w, along+w*x.Along, height+w*x.Height, depth+w*x.Depth
			}
		}
		if total > 0 {
			return &CountedValue{Sigma: plane.R1(1 / math.Sqrt(total)),
				Value: map[string]float64{"along": plane.R1(along / total), "height": plane.R1(height / total), "depth": plane.R1(depth / total)}}
		}
	}
	return nil
}

// higher is how much higher the end of a height lies than its start, storeys and points in rooms. A level floor counts as
// a whole: a single corner can be pulled away from it, which moves neither the room nor what stands in it.
func (s *state) higher(o *observation.Observation) (float64, bool) {
	g, at := s.result.Geometry, map[string]*float64{}
	for _, x := range g.Storeys {
		at[x.ID] = x.Elevation.Value
	}
	for _, p := range g.Points {
		if p.ID == o.From || p.ID == o.To {
			at[p.ID] = p.ZFloor
		}
	}
	for _, r := range g.Rooms {
		if r.Floor == nil || r.Floor.Kind != "level" {
			continue
		}
		for _, id := range []string{o.From, o.To} {
			if slices.Contains(r.Points, id) {
				at[id] = middleOf(r.Floor)
			}
		}
	}
	from, to := at[o.From], at[o.To]
	if from == nil || to == nil || o.Datum == "raw" {
		return 0, false
	}
	return *to - *from, true
}

// roomFloors are the rooms with one of the two ends of a height at their corners, first that of the end, unless both lie
// in the same.
func roomFloors(b *building.Building, o *observation.Observation) (rooms []string) {
	for _, ends := range [][2]string{{o.To, o.From}, {o.From, o.To}} {
		for _, s := range b.Storeys {
			for _, r := range s.Rooms {
				if slices.Contains(r.Boundary, ends[0]) && !slices.Contains(r.Boundary, ends[1]) {
					rooms = append(rooms, r.ID)
				}
			}
		}
	}
	return rooms
}

// keeps says whether a row is the assumption that the floor of one of some rooms lies as high as a storey. A new room has
// one, and it keeps the floor in its place against a height that somebody measures at one corner.
func keeps(o *observation.Observation, rooms []string) bool {
	return o.Kind == observation.Constraint && o.Relation == "level" && o.To != "" && o.Target.Surface == "floor" &&
		o.Provenance() == observation.Assumed && slices.Contains(rooms, o.Target.Room)
}

// freed is the assumption that a height takes the place of: the one about the floor at its end, or else at its start. The
// other end has to stay tied to a storey, or both floors would hang in the air.
func freed(b *building.Building, o *observation.Observation, rows []*observation.Observation) *observation.Observation {
	if o.Kind != observation.LevelTransfer {
		return nil
	}
	rooms := roomFloors(b, o)
	for i, room := range rooms {
		tied := b.Storey(o.From) != nil || b.Storey(o.To) != nil
		for _, x := range rows {
			other := len(rooms) == 2 && x.Target.Room == rooms[1-i]
			tied = tied || other && x.Kind == observation.Constraint && x.Relation == "level" && x.To != "" && x.Target.Surface == "floor"
		}
		if k := slices.IndexFunc(rows, func(x *observation.Observation) bool { return keeps(x, []string{room}) }); tied && k >= 0 {
			return rows[k]
		}
	}
	return nil
}

const leastHeld = 20.0 // mm

// hold fills in which assumptions keep the model from a new height.
func (c *Counted) hold(o *observation.Observation, now *state, rows []*observation.Observation) {
	if o.Kind != observation.LevelTransfer {
		return
	}
	if d, known := now.higher(o); !known || math.Abs(d-o.Value.Number()) <= max(leastHeld, 2*o.Sigma) {
		return
	}
	rooms := roomFloors(now.b, o)
	for _, x := range rows {
		if keeps(x, rooms) {
			c.Held = append(c.Held, x.ID)
		}
	}
	if x := freed(now.b, o, rows); x != nil {
		c.moves = x.Target.Room
	}
}

// withheld asks about heights of which an assumption leaves little.
func withheld(values []Counted, rows []*observation.Observation) (doubtful []string) {
	for _, c := range values {
		i := slices.IndexFunc(rows, func(o *observation.Observation) bool { return o.ID == c.ID })
		if len(c.Held) == 0 || c.Result == nil || i < 0 {
			continue
		}
		text := fmt.Sprintf("%s: a height of %g mm was entered, the model takes %v mm, because %s assumes that the floor lies as high as its storey",
			c.ID, rows[i].Value.Number(), c.Result.Value, strings.Join(c.Held, ", "))
		if c.moves != "" {
			text += fmt.Sprintf(". With replaces: current in add_observations the whole floor of %s moves to the new height", c.moves)
		}
		doubtful = append(doubtful, text)
	}
	return doubtful
}

// takePlaces makes rows with `replaces: current` supersede all that counts today for the same thing. The rows of one call
// do not replace each other.
func takePlaces(b *building.Building, rows []*canon.Node) ([]*canon.Node, error) {
	if !slices.ContainsFunc(rows, func(row *canon.Node) bool { return row.Get("replaces") != nil }) {
		return rows, nil
	}
	var there []*observation.Observation
	for _, s := range b.Sessions {
		there = append(there, s.Rows...)
	}
	there = observation.NotSuperseded(there)
	gone := map[string]bool{}
	var result []*canon.Node
	for i, row := range rows {
		replaces := row.Get("replaces")
		if replaces == nil {
			result = append(result, row)
			continue
		}
		place := fmt.Sprintf("input row %d", i+1)
		if replaces.Kind != canon.String || replaces.Text != replacesCurrent {
			return nil, fault.New(fault.Usage, place, "replaces is %q, for all that counts today; one single value goes with supersedes and its id", replacesCurrent)
		}
		if row.Get("supersedes") != nil {
			return nil, fault.New(fault.Usage, place, "give replaces or supersedes, not both")
		}
		row.Delete("replaces")
		var o observation.Observation
		if row.Decode(&o) != nil { // the schema says more about it
			result = append(result, row)
			continue
		}
		switch o.Kind {
		case observation.Photo, observation.Note, observation.Skip, observation.Signal:
			return nil, fault.New(fault.Usage, place, "a row of the kind %s takes the place of nothing", string(o.Kind))
		}
		var old []*observation.Observation
		for _, x := range there {
			if !gone[x.ID] && o.SameThing(x) {
				gone[x.ID] = true
				old = append(old, x)
			}
		}
		result = append(result, building.Replace(row, old, "replaced together with another value of the same thing")...)
		x := freed(b, &o, slices.DeleteFunc(slices.Clone(there), func(x *observation.Observation) bool { return gone[x.ID] }))
		if x == nil {
			continue
		}
		gone[x.ID] = true
		level, err := loose(x)
		if err != nil {
			return nil, err
		}
		result = append(result, level)
	}
	return result, nil
}

// loose takes the place of the assumption that a floor lies at its storey: it only stays level in itself.
func loose(x *observation.Observation) (*canon.Node, error) {
	return canon.FromValue(map[string]any{"kind": "constraint", "relation": "level", "target": map[string]string{"room": x.Target.Room, "surface": "floor"},
		"sigma": x.Sigma, "source": x.Source, "supersedes": x.ID, "note": "its height was entered"})
}

// follow lets whole floors follow the heights of a sheet that a person has ticked, by their keys.
func (j *job) follow(ctx context.Context, now *state, files map[string][]byte, added []*canon.Node, keys []string) (map[string][]byte, error) {
	if len(keys) == 0 {
		return files, nil
	}
	b, err := j.load(ctx, files)
	if err != nil {
		return nil, err
	}
	rows := slices.Clone(b.Rows())
	var levels []*canon.Node
	for _, node := range added {
		i := slices.IndexFunc(rows, func(o *observation.Observation) bool { return o.ID == text(node, "id") })
		if i < 0 || !slices.Contains(keys, survey.KeyOf(b, rows[i])) {
			continue
		}
		x := freed(b, rows[i], rows)
		if x == nil {
			continue
		}
		rows = slices.DeleteFunc(rows, func(o *observation.Observation) bool { return o == x })
		level, err := loose(x)
		if err != nil {
			return nil, err
		}
		levels = append(levels, level)
	}
	if len(levels) == 0 {
		return files, nil
	}
	raw, err := canon.JSON(levels)
	if err != nil {
		return nil, err
	}
	files, _, _, err = j.observe(ctx, &state{files: files, b: b, result: now.result}, j.Input.Tool.Time[:10]+"-sheet", raw)
	return files, err
}

// guesses names estimates that take the place of something measured: that is asked about first.
func guesses(b *building.Building, added []*canon.Node) (doubtful []string) {
	rows := map[string]*observation.Observation{}
	for _, o := range b.Rows() {
		rows[o.ID] = o
	}
	replacing := "" // an estimate; the notes that follow it take out the others
	for _, node := range added {
		if text(node, "kind") != string(observation.Note) {
			replacing = ""
			if source := text(node, "source"); (&observation.Observation{Source: source}).Provenance() == observation.Assumed {
				replacing = text(node, "id")
			}
		}
		if old := rows[text(node, "supersedes")]; replacing != "" && old != nil && old.Provenance() == observation.Survey {
			doubtful = append(doubtful, fmt.Sprintf("an estimate (%s) takes the place of a measured value: %s, %v", replacing, old.ID, countedValue(old).Value))
		}
	}
	return doubtful
}
