package geometry

import (
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Site is the plot around the house. Areas, barriers, objects and trenches are in the order of the model.
type Site struct {
	ID string `json:"id"`
	building.Named
	Box       [2]Point3     `json:"bbox"`
	Boundary  *Boundary     `json:"boundary,omitempty"`
	Terrain   Terrain       `json:"terrain"`
	Areas     []*SiteArea   `json:"areas"`
	Barriers  []*Barrier    `json:"barriers"`
	Objects   []*SiteObject `json:"objects"`
	Trenches  []*Trench     `json:"trenches"`
	Banks     []*Bank       `json:"banks,omitempty"`
	Crossings []Crossing    `json:"crossings"`
	// Unplaced is recorded in the garden, but a point it needs has no place yet, so it is nowhere else in the geometry.
	Unplaced []Unplaced `json:"unplaced,omitempty"`
	// Found are lines somebody came across in the garden and of which only spots are known.
	Found []FoundLine `json:"found,omitempty"`
}

// FoundLine is a run of spots in the garden at which a found line was seen. Between them it probably runs straight;
// where it leads beyond them nobody knows.
type FoundLine struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"` // cable, pipe or duct
	Spots  []Point3  `json:"spots"`
	Ground []*Ground `json:"ground"` // one per spot
}

// Unplaced is a line, device or trench in the garden that cannot be drawn.
type Unplaced struct {
	ID string `json:"id"`
	building.Named
	Kind   string         `json:"kind"` // line, device, trench or found
	Type   string         `json:"type"`
	System string         `json:"system,omitempty"`
	State  building.State `json:"state"`
	// Runs are the parts whose place is known, each without a gap. What lies between and beyond them nobody knows.
	Runs []KnownRun `json:"runs,omitempty"`
	// Missing are the points and devices without a place, in the order of the line.
	Missing []MissingPlace `json:"missing,omitempty"`
}

// KnownRun is a part of a line or trench, a single point at least.
type KnownRun struct {
	Line   []Point3  `json:"line"`
	Ground []*Ground `json:"ground"` // one per point, nil inside the house and at a device
}

// MissingPlace is what has to be measured before a line can be drawn.
type MissingPlace struct {
	ID string `json:"id"`
	building.Named
	Kind string `json:"kind"`           // point or device
	Room string `json:"room,omitempty"` // in which it is
}

// Boundary is the edge of the plot.
type Boundary struct {
	Points     []string   `json:"points"`
	Ring       []Point3   `json:"ring"`
	Edge       []Point3   `json:"edge,omitempty"` // Ring with every place on its sides where the ground bends
	Area       Quantity   `json:"area"`
	Perimeter  float64    `json:"perimeter"`
	Sigma      float64    `json:"sigma"`
	Provenance Provenance `json:"provenance"`
	Determined bool       `json:"determined"`
}

// Terrain is the surface of the plot without the house. It is not determined when no height was measured.
type Terrain struct {
	Facets     [][]Point3 `json:"facets"`
	Determined bool       `json:"determined"`
	// AtHouse is true when the ground was measured at a corner of the house and is known at the others too. Without it only
	// the one height of the building says anything about the ground at the walls.
	AtHouse bool `json:"at_house,omitempty"`
	// Outline goes around everything that has a place, when the boundary is not known. The facets outside it are a strip
	// that belongs to nothing: it only carries on the heights of the edge beside it.
	Outline []Point3 `json:"outline,omitempty"`
}

// Ground says how deep something lies outside. Without a Depth nobody knows.
type Ground struct {
	Point           string     `json:"point"`
	Terrain         float64    `json:"terrain"`
	Depth           *float64   `json:"depth"`
	DepthSigma      *float64   `json:"depth_sigma,omitempty"`
	DepthProvenance Provenance `json:"depth_provenance,omitempty"`
	Sigma           float64    `json:"sigma"` // of the place in plan
	// StepAfter is true when the ground does not run straight to the next point, or nobody can tell, e.g. because of a wall
	// or bank: how deep the line lies in between nobody knows.
	StepAfter bool `json:"step_after,omitempty"`
	// FallAfter is how much a pipe falls up to the next point, in percent; negative when it rises. Absent unless the
	// height is known at both.
	FallAfter *float64 `json:"fall_after,omitempty"`
	// Planned is there where an area with a new surface is planned.
	Planned *PlannedGround `json:"planned,omitempty"`

	z    *float64  // where it lies, when that is known although Depth is not, or not from the present surface
	sure bool      // its height is known, not only its depth
	lies *Quantity // that height, with what it rests on
}

// Lies is the height at which something lies, nil unless the ground it was measured from has a measured height.
func (g *Ground) Lies() *Quantity { return g.lies }

// PlannedGround says how something will lie below a surface that is planned. Nil is unknown.
type PlannedGround struct {
	Area       string   `json:"area"`
	Terrain    *float64 `json:"terrain"`
	Depth      *float64 `json:"depth"` // below the planned surface, negative above it
	DepthSigma *float64 `json:"depth_sigma,omitempty"`

	DepthProvenance Provenance `json:"-"`
}

// AreaFall is how much an area falls.
type AreaFall struct {
	Percent    float64    `json:"percent"`
	Sigma      *float64   `json:"sigma,omitempty"`
	Direction  *Point2    `json:"direction,omitempty"` // downhill; absent on level ground
	Provenance Provenance `json:"provenance"`
	Wanted     bool       `json:"wanted,omitempty"` // it is what somebody wants, not what was measured
}

// SiteItem is what everything on the plot has in common.
type SiteItem struct {
	ID string `json:"id"`
	building.Named
	Type       string         `json:"type"`
	Points     []string       `json:"points"`
	Sigma      float64        `json:"sigma"`
	Props      map[string]any `json:"props"`
	State      building.State `json:"state"`
	Provenance Provenance     `json:"provenance"`
	Determined bool           `json:"determined"`
}

// SiteArea is a lawn, bed, terrace, driveway, path or pond.
type SiteArea struct {
	SiteItem
	Ring   []Point3   `json:"ring"`
	Facets [][]Point3 `json:"facets"` // without the house and without what lies on top
	Area   Quantity   `json:"area"`
	// Marks are the lines on the ground between parking spaces, and at both ends of the row.
	// Of steps outside they are the edges of the steps, from the bottom up.
	Marks [][2]Point3 `json:"marks,omitempty"`
	Fall  *AreaFall   `json:"fall,omitempty"`
	// Planned is the outline at the height of the surface to come; Ring lies on the ground as it is.
	Planned []Point3 `json:"planned,omitempty"`
	// PlannedFrom is the height of the ground that Planned starts from, nil when somebody has entered one.
	PlannedFrom *Quantity `json:"-"`

	Rise   *float64 `json:"rise,omitempty"`   // of one step
	Solids []Solid  `json:"solids,omitempty"` // of the steps
}

// Bank is a slope between two levels.
type Bank struct {
	SiteItem
	Top    []Point3   `json:"top"`
	Foot   []Point3   `json:"foot"` // in the direction of Top; empty when nobody recorded it
	Facets [][]Point3 `json:"facets"`
	Length float64    `json:"length"`           // of the top
	Height *Quantity  `json:"height,omitempty"` // of the top above the foot halfway along, absent when not measured
	Pitch  *float64   `json:"pitch_deg,omitempty"`
}

// Barrier is a fence, garden wall, hedge or gate.
type Barrier struct {
	SiteItem
	Line   []Point3 `json:"line"`
	Foot   []Point3 `json:"foot,omitempty"` // of a wall between two levels: the lower ground along it
	Closed bool     `json:"closed"`
	Length float64  `json:"length"`
	Height Quantity `json:"height"`
	Width  Quantity `json:"width"`
	Solids []Solid  `json:"solids"`
}

// SiteObject is a tree, an outbuilding or something else that stands on the plot.
type SiteObject struct {
	SiteItem
	Position       Point3     `json:"position"`
	Size           [3]float64 `json:"size"` // of a tree: crown, trunk, height
	SizeProvenance Provenance `json:"size_provenance"`
	Ring           []Point3   `json:"ring,omitempty"`
	Solids         []Solid    `json:"solids"`
	// AreasBelow is how many of the areas lie below one with an outline, from the first on: the others were recorded later
	// and lie on top of it. Nil means all of them, or that nothing on the plot is planned or gone, so that nobody has to know.
	AreasBelow *int `json:"areas_below,omitempty"`
	below      *int // the same, also when nothing is planned or gone; not in the file
	// Object is the shape of what was made from a template, a key of objects, instead of Solids. Position is then the
	// middle of its back, and Direction runs along the back; the front lies to the left of it.
	Object    string  `json:"object,omitempty"`
	Direction *Point2 `json:"direction,omitempty"`
	// Assumed are the measures of its template that nobody entered: they are drawn with the usual value.
	Assumed []string `json:"assumed,omitempty"`
	Fixed   *bool    `json:"fixed,omitempty"` // as of an element
	Steps   *Steps   `json:"steps,omitempty"`
}

// Trench is shared by all lines whose route follows it.
type Trench struct {
	SiteItem
	Line     []Point3  `json:"line"`
	Ground   []*Ground `json:"ground"` // one per point
	Width    Quantity  `json:"width"`
	Length   float64   `json:"length"`
	Segments []string  `json:"segments"`
}

// Crossing is a place where two lines cross in plan.
type Crossing struct {
	Segments  [2]string   `json:"segments"`
	At        plane.P2    `json:"at"`
	Depths    [2]*float64 `json:"depths"`
	Clearance *float64    `json:"clearance"` // between the tops of both
}

// items lists everything on the plot.
func (s *Site) items() []*SiteItem {
	var all []*SiteItem
	for _, x := range s.Areas {
		all = append(all, &x.SiteItem)
	}
	for _, x := range s.Barriers {
		all = append(all, &x.SiteItem)
	}
	for _, x := range s.Objects {
		all = append(all, &x.SiteItem)
	}
	for _, x := range s.Trenches {
		all = append(all, &x.SiteItem)
	}
	for _, x := range s.Banks {
		all = append(all, &x.SiteItem)
	}
	return all
}

// sloped reports whether something on the plot needs what format 1.8 has added for slopes.
func (g *Geometry) sloped() bool {
	added := func(all []*Ground) bool {
		return slices.ContainsFunc(all, func(x *Ground) bool {
			return x != nil && (x.StepAfter || x.FallAfter != nil || x.Planned != nil)
		})
	}
	for _, x := range g.Systems {
		if slices.ContainsFunc(x.Nodes, func(n *Node) bool { return n.Cover != nil || added([]*Ground{n.Ground}) }) ||
			slices.ContainsFunc(x.Segments, func(l *Segment) bool { return added(l.Ground) }) {
			return true
		}
	}
	s := g.Site
	if s == nil {
		return false
	}
	return s.Terrain.AtHouse || len(s.Banks) > 0 || s.Boundary != nil && s.Boundary.Edge != nil ||
		slices.ContainsFunc(s.Areas, func(a *SiteArea) bool { return a.Fall != nil || a.Type == StepsType }) ||
		slices.ContainsFunc(s.Barriers, func(b *Barrier) bool { return len(b.Foot) > 0 }) ||
		slices.ContainsFunc(s.Trenches, func(t *Trench) bool { return added(t.Ground) }) ||
		slices.ContainsFunc(s.Found, func(f FoundLine) bool { return added(f.Ground) }) ||
		slices.ContainsFunc(s.Unplaced, func(u Unplaced) bool {
			return slices.ContainsFunc(u.Runs, func(r KnownRun) bool { return added(r.Ground) })
		})
}
