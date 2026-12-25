package survey

import (
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Facts are what the catalogue and the sheet need to know from the derived geometry and the check. Lengths are mm.
// Nil and missing entries mean unknown, so the zero value describes a building nobody has measured.
type Facts struct {
	Points    map[string]PointFact
	Floorless map[string]bool    // rooms without a floor
	Surveyed  map[string]bool    // rooms whose geometry comes from measurements
	HasHeight map[string]bool    // rooms whose clear height is known
	Thickness map[string]float64 // mean thickness of a wall, unless only assumed
	// opening sizes that are known and not only assumed
	OpeningHeight map[string]float64
	Sill          map[string]float64
	StoreyHeight  map[string]float64
	Straightness  float64 // how far walls leave the straight line

	Walls    []WallShape
	Openings map[string]Quad // plan outline of openings, for the storey plan
	Suspects []Suspect       // observations that do not fit, worst first
	Rooms    map[string]Grade
	Storeys  map[string]Grade
	// Quality is the solver's own rating per room, whether surveyed or not.
	Quality map[string]geometry.Grade
}

// WallShape is the footprint of a wall on the plan.
type WallShape struct {
	Storey string
	Rings  []plane.Ring
}

// Quad is the outline of an opening: two points inside, two outside.
type Quad [4]plane.P2

// Suspect is an observation that does not fit the others.
type Suspect struct {
	ID      string
	Certain bool // a contradiction; otherwise chance could still explain it
	// Group is the number of suspects that explain the same conflict, First the one of them to measure again first.
	Group int
	First bool
	// WouldFit is the reading that a usual slip turned into this one, 0 when there is none.
	WouldFit float64
	// Point: it would fit if one end was held at the neighbouring point.
	Point bool
	// Likely: the first one is worth naming alone. Wall are the corners of the wall whose parts are to be repeated
	// together, on all of its parts; WallParts is their number.
	Likely    bool
	Wall      []string
	WallParts int
	AfterWall bool // another suspect of a conflict in which a wall is named
}

// Grade says what the data of a room or storey are good enough for.
type Grade string

// The grades, best first.
const (
	Drawing Grade = "drawing"
	View    Grade = "view"
	Sketch  Grade = "sketch"
)

// PointFact is a placed point.
type PointFact struct {
	X, Y             *float64
	SigmaXY          float64
	Determined       bool
	ZFloor, ZCeiling *float64
}
