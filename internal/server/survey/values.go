package survey

import (
	"cmp"
	"context"
	"encoding/json"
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
	shownDoubts     = 30 // of one kind
)

// Counted says for a new value which others there are for the same thing, and what all of them come to.
type Counted struct {
	ID     string         `json:"id"` // the new one
	Beside []CountedValue `json:"counts_beside,omitempty"`
	Gone   []CountedValue `json:"no_longer_counts,omitempty"` // because of it
	More   int            `json:"more,omitempty"`
	Result *CountedValue  `json:"result,omitempty"` // what the model takes; missing where that is no single number
	// Held are assumptions that keep a floor from going where a new height wants it.
	Held []string `json:"held_by,omitempty"`
	// NotUsed says why the model takes no notice of the new value.
	NotUsed string `json:"not_used,omitempty"`
	asks    bool   // they leave so little of it that somebody has to decide
	moves   string // the room whose floor would move with `replaces: current`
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

// topics tells which rows are about the same thing. Every corner of a level floor is as high as the floor, so heights at
// two of them are; those of a floor with a slope are not.
type topics struct {
	rooms map[string]string // of the points around a level floor
	known map[*observation.Observation]string
}

func topicsIn(b *building.Building) *topics {
	t := &topics{map[string]string{}, map[*observation.Observation]string{}}
	for _, s := range b.Storeys {
		for _, r := range s.Rooms {
			if r.Floor.Surface != "level" {
				continue
			}
			for _, p := range r.Boundary {
				t.rooms[p] = r.ID
			}
		}
	}
	return t
}

func (t *topics) of(o *observation.Observation) string {
	text, ok := t.known[o]
	if !ok {
		x := o
		if from, to := t.rooms[o.From], t.rooms[o.To]; o.Kind == observation.LevelTransfer && from != to { // within one room it says how uneven the floor is
			copied := *o
			if from != "" {
				copied.From = "floor " + from
			}
			if to != "" {
				copied.To = "floor " + to
			}
			x = &copied
		}
		text = x.Thing()
		t.known[o] = text
	}
	return text
}

// turned says whether a height counts from the other end than another one about the same thing.
func (t *topics) turned(o, x *observation.Observation) bool {
	if o.Kind != observation.LevelTransfer {
		return false
	}
	end := func(id string) string { return cmp.Or(t.rooms[id], id) }
	return end(o.From) != end(x.From)
}

// about are the rows by what they are about.
func (t *topics) about(rows []*observation.Observation) map[string][]*observation.Observation {
	result := make(map[string][]*observation.Observation, len(rows))
	for _, o := range rows {
		result[t.of(o)] = append(result[t.of(o)], o)
	}
	return result
}

// beside looks up what counts beside new rows, and what no longer does. Rows about something new are left out.
func beside(added []*canon.Node, before, after *state) (all []Counted) {
	if len(added) == 0 {
		return nil
	}
	rows := after.b.Rows()
	now := make(map[string]*observation.Observation, len(rows))
	for _, o := range rows {
		now[o.ID] = o
	}
	var gone []*observation.Observation
	for _, x := range before.b.Rows() {
		if now[x.ID] == nil {
			gone = append(gone, x)
		}
	}
	t := topicsIn(after.b)
	about := t.about(rows)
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
			if h, ok := value.Value.(float64); ok && x.Kind == observation.LevelTransfer && t.turned(o, x) {
				value.Value = -h // as the new row has it, from the same end
			}
			*list = append(*list, value)
		}
		var rooms []string
		if o.Kind == observation.LevelTransfer {
			rooms = roomFloors(after.b, o)
		}
		for _, x := range gone {
			if !first[x.ID] && (x.ID == o.Supersedes || t.of(o) == t.of(x) || keeps(x, rooms)) {
				first[x.ID] = true
				tell(&c.Gone, x)
			}
		}
		same := about[t.of(o)]
		if adds(o) {
			for _, x := range same {
				if x != o {
					tell(&c.Beside, x)
				}
			}
		}
		c.hold(o, after, rows)
		width := widthOfJambs(o, after)
		if len(c.Beside)+len(c.Gone)+len(c.Held) == 0 && width == nil {
			continue
		}
		if c.Result = comesTo(o, after, same); width != nil {
			jambs := after.b.Opening(o.Target.ID).Jambs.Inside
			c.Result = &CountedValue{Value: *width}
			c.NotUsed = fmt.Sprintf("the width of an opening comes from its two jambs: give the distance from %s to %s", jambs[0], jambs[1])
		}
		all = append(all, c)
	}
	return all
}

const valuesBytes = 40 << 10 // of an answer that has much else to say

// shown cuts the values to what fits into an answer and counts the others. Those that need an answer go first when there is
// not room for all.
func shown(all []Counted) (kept []Counted, more int) {
	size, number, fits := 0, 0, make([]bool, len(all))
	for _, asks := range []bool{true, false} {
		for i, c := range all {
			if c.asks != asks {
				continue
			}
			data, err := json.Marshal(c)
			if err != nil || size+len(data) > valuesBytes || number == shownObjects {
				continue
			}
			size, number, fits[i] = size+len(data), number+1, true
		}
	}
	for i, c := range all {
		if fits[i] {
			kept = append(kept, c)
		}
	}
	return kept, len(all) - number
}

// widthOfJambs is the width of an opening for which a new row gives another one in vain: the model
// takes it from where the jambs lie. Nil: the row
// is about something else, or both say the same.
func widthOfJambs(o *observation.Observation, now *state) *float64 {
	if o.Kind != observation.Dimension || o.Param != "width" || now.b.Opening(o.Target.ID) == nil {
		return nil
	}
	for _, x := range now.result.Geometry.Openings {
		if x.ID == o.Target.ID && x.Width.Value != nil && math.Abs(*x.Width.Value-o.Value.Number()) >= 1 {
			return x.Width.Value
		}
	}
	return nil
}

// comesTo is what the model takes for the thing a row is about, where that is easy to say.
func comesTo(o *observation.Observation, now *state, same []*observation.Observation) *CountedValue {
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
		for _, x := range same {
			w := 1 / (x.Sigma * x.Sigma)
			total, along, height, depth = total+w, along+w*x.Along, height+w*x.Height, depth+w*x.Depth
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

// Of a height that an assumption holds, up to leastAsked may be lost without a question, and beyond that a tenth of it. How
// uncertain the height is does not matter: a rough one is entered in order to count as well.
const (
	leastTold  = 1.0  // mm
	leastAsked = 20.0 // mm
	partAsked  = 0.1
)

// hold fills in which assumptions keep the model from a new height.
func (c *Counted) hold(o *observation.Observation, now *state, rows []*observation.Observation) {
	if o.Kind != observation.LevelTransfer {
		return
	}
	d, known := now.higher(o)
	lost := math.Abs(d - o.Value.Number())
	if !known || lost < leastTold {
		return
	}
	rooms := roomFloors(now.b, o)
	for _, x := range rows {
		if keeps(x, rooms) {
			c.Held = append(c.Held, x.ID)
		}
	}
	c.asks = len(c.Held) > 0 && lost > max(leastAsked, partAsked*math.Abs(o.Value.Number()))
	if x := freed(now.b, o, rows); x != nil {
		c.moves = x.Target.Room
	}
}

// withheld asks about heights of which an assumption leaves little.
func withheld(values []Counted, rows []*observation.Observation) (doubtful []string) {
	more := 0
	for _, c := range values {
		if !c.asks || c.Result == nil {
			continue
		}
		if len(doubtful) == shownDoubts {
			more++
			continue
		}
		i := slices.IndexFunc(rows, func(o *observation.Observation) bool { return o.ID == c.ID })
		text := fmt.Sprintf("%s: a height of %g mm was entered, the model takes %v mm, because %s assumes that the floor lies as high as its storey",
			c.ID, rows[i].Value.Number(), c.Result.Value, strings.Join(c.Held, ", "))
		if c.moves != "" {
			text += fmt.Sprintf(". With replaces: current in add_observations the whole floor of %s moves to the new height", c.moves)
		}
		doubtful = append(doubtful, text)
	}
	if more > 0 {
		doubtful = append(doubtful, fmt.Sprintf("and %d more heights that an assumption holds", more))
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
	t := topicsIn(b)
	about := t.about(there)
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
		for _, x := range about[t.of(&o)] {
			if !gone[x.ID] {
				gone[x.ID] = true
				old = append(old, x)
			}
		}
		result = append(result, building.Replace(row, old, "replaced together with another value of the same thing")...)
		if o.Kind != observation.LevelTransfer {
			continue
		}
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

// guesses names estimates that take the place of something measured: that is asked about first. A measured value can also be
// taken out by a note, before or after the estimate.
func guesses(b *building.Building, added []*canon.Node) (doubtful []string) {
	t := topicsIn(b)
	estimates := map[string]string{} // by what they are about
	fresh := make([]*observation.Observation, 0, len(added))
	for _, node := range added {
		var o observation.Observation
		if node.Decode(&o) != nil {
			continue
		}
		fresh = append(fresh, &o)
		if o.Kind != observation.Note && o.Provenance() == observation.Assumed {
			estimates[t.of(&o)] = o.ID
		}
	}
	if len(estimates) == 0 {
		return nil
	}
	rows := map[string]*observation.Observation{}
	for _, o := range b.Rows() {
		rows[o.ID] = o
	}
	more := 0
	for _, o := range fresh {
		old := rows[o.Supersedes]
		if old == nil || old.Provenance() != observation.Survey {
			continue
		}
		estimate := estimates[t.of(old)]
		if o.Kind != observation.Note { // it says itself what it replaces
			estimate = ""
			if o.Provenance() == observation.Assumed {
				estimate = o.ID
			}
		}
		switch {
		case estimate == "":
		case len(doubtful) == shownDoubts:
			more++
		default:
			doubtful = append(doubtful, fmt.Sprintf("an estimate (%s) takes the place of a measured value: %s, %v", estimate, old.ID, countedValue(old).Value))
		}
	}
	if more > 0 {
		doubtful = append(doubtful, fmt.Sprintf("and %d more measured values that an estimate replaces", more))
	}
	return doubtful
}
