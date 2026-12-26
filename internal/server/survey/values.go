package survey

import (
	"fmt"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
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
			*list = append(*list, countedValue(x))
		}
		for _, x := range was {
			if now[x.ID] == nil && !first[x.ID] && (x.ID == o.Supersedes || o.SameThing(x)) {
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
		if len(c.Beside)+len(c.Gone) == 0 {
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
	}
	return result, nil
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
