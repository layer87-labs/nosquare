// Package observation describes what was measured, seen or assumed. Observations are append-only: a correction is a
// new one that supersedes an old one.
package observation

import (
	"encoding/json"
	"fmt"
)

// Kind says what a value means; docs/data-model.md has the table.
type Kind string

const (
	Distance        Kind = "distance"
	HeightBelowLine Kind = "height_below_line"
	HeightAboveLine Kind = "height_above_line"
	ClearHeight     Kind = "clear_height"
	LevelTransfer   Kind = "level_transfer"
	Thickness       Kind = "thickness"
	Offset          Kind = "offset"
	Plumb           Kind = "plumb"
	Angle           Kind = "angle"
	Dimension       Kind = "dimension"
	Chain           Kind = "chain"
	Coordinate      Kind = "coordinate"
	Position        Kind = "position"
	LevelReading    Kind = "level_reading"
	Slope           Kind = "slope"
	Constraint      Kind = "constraint"
	Property        Kind = "property"
	Photo           Kind = "photo"
	Note            Kind = "note"
	Skip            Kind = "skip"
	Signal          Kind = "signal"
)

// Observation is one line of a session file. Fields that do not belong to its kind are empty.
type Observation struct {
	ID         string   `json:"id"`
	Kind       Kind     `json:"kind"`
	Value      Value    `json:"value"`
	Sigma      float64  `json:"sigma"`
	Instrument string   `json:"instrument"`
	Source     string   `json:"source"`
	By         string   `json:"by"`
	Time       string   `json:"time"`
	Label      string   `json:"label"`
	Evidence   string   `json:"evidence"`
	Note       string   `json:"note"`
	Supersedes string   `json:"supersedes"`
	Reference  string   `json:"reference"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	At         string   `json:"at"`
	Wall       string   `json:"wall"`
	Chord      []string `json:"chord"`
	Over       float64  `json:"over"`
	Length     float64  `json:"length"`
	Target     Target   `json:"target"`
	Param      string   `json:"param"`
	Relation   string   `json:"relation"`
	Points     []string `json:"points"` // of a chain: empty where the drawing has no named point
	Unit       string   `json:"unit"`
	Along      float64  `json:"along"`
	Height     float64  `json:"height"`
	Depth      float64  `json:"depth"`

	Values []float64 `json:"values"` // chain: single dimensions in order
	Total  *float64  `json:"total"`  // chain: overall dimension as written
	Axis   string    `json:"axis"`   // chain: x or y; empty along the points
	Datum  string    `json:"datum"`  // raw when heights count from the raw structure

	Drawing  string `json:"drawing"`
	Revision string `json:"revision"`
	Issued   string `json:"issued"`
	Question bool   `json:"question"` // note: still to be answered

	Place *Place `json:"place"` // signal: where the device that shows it was held
	// Sender is the device of a signal as it was at that time.
	Sender *Sender `json:"sender"`

	AlongKnown bool `json:"-"` // offset: the place along the chord was measured too

	Content any `json:"-"` // property: text, number, yes or no; nil when it is not recorded
}

// Place is a spot in the plan of a storey, in mm.
type Place struct {
	Storey string  `json:"storey"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

// Sender is where a device hung, and the power it radiated in dBm; nil: not known.
type Sender struct {
	Place
	Height   *float64 `json:"height"` // mm above the floor of the storey
	Radiated *float64 `json:"radiated"`
}

// Value is a number, or the two or three numbers of a coordinate.
type Value []float64

// Number returns the value of everything that is not a coordinate.
func (v Value) Number() float64 {
	if len(v) == 0 {
		return 0
	}
	return v[0]
}

// UnmarshalJSON ignores values of photos and notes, which have no fixed form.
func (v *Value) UnmarshalJSON(data []byte) error {
	var number float64
	if json.Unmarshal(data, &number) == nil {
		*v = Value{number}
		return nil
	}
	var list []float64
	if json.Unmarshal(data, &list) == nil {
		*v = list
	}
	return nil
}

// Target is an id, possibly with a path to a layer, or a surface of a room or wall.
type Target struct {
	ID      string // `op-…`, `<build-up or wall>/<layer>` or `<room>/<floor|ceiling>/<layer>`
	Room    string
	Wall    string
	Surface string // floor or ceiling
}

// IsZero reports whether the observation has no target.
func (t Target) IsZero() bool { return t == Target{} }

// UnmarshalJSON accepts text or an object.
func (t *Target) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &t.ID) == nil {
		return nil
	}
	var object struct{ Room, Wall, Surface string }
	if err := json.Unmarshal(data, &object); err != nil {
		return fmt.Errorf("target: %w", err)
	}
	*t = Target{Room: object.Room, Wall: object.Wall, Surface: object.Surface}
	return nil
}

// Provenance is the class of a source.
type Provenance string

const (
	Survey  Provenance = "survey"  // measured on site
	Plan    Provenance = "plan"    // read off a drawing
	Assumed Provenance = "assumed" // neither
)

var provenances = [...]Provenance{Survey, Plan, Assumed} // from strong to weak

// Provenance returns the class of the source.
func (o *Observation) Provenance() Provenance {
	switch o.Source {
	case "survey", "photo", "lidar":
		return Survey
	case "plan":
		return Plan
	default:
		return Assumed
	}
}

// Dominant returns the class that carries the most weight, the sum of 1/sigma².
func Dominant(rows []*Observation) Provenance {
	weight := map[Provenance]float64{}
	for _, o := range rows {
		weight[o.Provenance()] += 1 / (o.Sigma * o.Sigma)
	}
	best := Assumed
	if len(rows) > 0 {
		best = Survey
	}
	for _, p := range provenances {
		if weight[p] > weight[best] {
			best = p
		}
	}
	return best
}

// Weakest returns the least certain class of a list; an empty list is assumed.
func Weakest(items ...Provenance) Provenance {
	if len(items) == 0 {
		return Assumed
	}
	found := map[Provenance]bool{}
	for _, p := range items {
		found[p] = true
	}
	switch {
	case found[Assumed]:
		return Assumed
	case found[Plan]:
		return Plan
	default:
		return Survey
	}
}
