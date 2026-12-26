package geometry

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// Rafters is what is recorded below a field of solar panels. Lengths are mm on the side of the roof, in true size: the
// first of two numbers along the roof from its left end, the second up the slope from its lower end, as seen by somebody
// who stands before the house. Nothing in it says whether the roof carries the panels.
type Rafters struct {
	Field string     `json:"field"`
	Side  [2]float64 `json:"side"`  // of the box around the side of the roof
	Low   [2]float64 `json:"low"`   // lower left corner of the box around the panels
	High  [2]float64 `json:"high"`  // upper right corner
	Basis Provenance `json:"basis"` // of the edges of the roof
	// Along is 0 when the rafters run up the slope and their places are counted along the roof, and 1 when it is the other
	// way round.
	Along int `json:"along"`
	// Recorded is false when nobody has entered rafters on this side. Then nobody knows whether there are any.
	Recorded bool     `json:"recorded"`
	Under    []Rafter `json:"under"` // from the left, or from below
	// Askew names those below the panels that run in another direction, such as at a hip. They have no distance.
	Askew []string `json:"askew,omitempty"`
	// Openings are the roof windows on this side.
	Openings []RoofOpening `json:"openings,omitempty"`
}

// Rafter is one rafter.
type Rafter struct {
	Element string         `json:"element"`
	At      float64        `json:"at"`   // its middle
	From    float64        `json:"from"` // where it begins and ends in its direction
	To      float64        `json:"to"`
	Width   float64        `json:"width"`
	Basis   Provenance     `json:"basis"`       // of its place
	Size    Provenance     `json:"width_basis"` // of its cross-section
	State   building.State `json:"state"`
}

// RoofOpening is a roof window.
type RoofOpening struct {
	Element string     `json:"element"`
	Low     [2]float64 `json:"low"`
	High    [2]float64 `json:"high"`
	Basis   Provenance `json:"basis"`
}

const (
	belowRoof = 1200.0 // mm: what lies deeper below the covering does not carry it
	sameLine  = 10.0   // mm between the middles of two pieces of one rafter
)

// RaftersUnder finds the recorded rafters below a field of panels, or nil when nobody knows where its side of the roof
// is or no panel lies there.
func RaftersUnder(g *Geometry, field string) *Rafters {
	i := slices.IndexFunc(g.Solar, func(f *SolarField) bool { return f.ID == field })
	if i < 0 || len(g.Solar[i].Panels) == 0 {
		return nil
	}
	f := g.Solar[i]
	r, x := g.roofPlane(f.OnRoof)
	if x == nil || len(x.Ring) < 3 {
		return nil
	}
	s := newSlope(r, x)
	low, _ := gridRing(&s).Bounds()
	box := func(points []Point3) (a, b [2]float64) {
		ring := make(plane.Ring, len(points))
		for i, p := range points {
			ring[i] = s.of(p.Plan()).Sub(low)
		}
		from, to := ring.Bounds()
		return [2]float64{plane.R1(from[0]), plane.R1(from[1])}, [2]float64{plane.R1(to[0]), plane.R1(to[1])}
	}
	result := &Rafters{Field: f.ID, Basis: basis(f.Provenance, f.Determined), Under: []Rafter{}}
	_, result.Side = box(x.Ring)
	var panels [][2][2]float64
	result.Low, result.High = [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, p := range f.Panels {
		a, b := box(p.Solid.Bottom)
		panels = append(panels, [2][2]float64{a, b})
		for n := range 2 {
			result.Low[n], result.High[n] = min(result.Low[n], a[n]), max(result.High[n], b[n])
		}
	}
	var found [2][]Rafter
	for _, e := range g.Elements {
		if e.State == building.Removed {
			continue
		}
		if e.On != nil && *e.On == f.OnRoof && e.Type == RoofWindowType {
			var points []Point3
			for _, y := range e.Solids {
				points = append(points, y.Top...)
			}
			if len(points) > 0 {
				a, b := box(points)
				result.Openings = append(result.Openings, RoofOpening{e.ID, a, b, observation.Weakest(result.Basis, basis(e.Provenance, e.Determined))})
			}
			continue
		}
		if !strings.HasSuffix(e.Type, ":rafter") || len(e.Solids) == 0 {
			continue
		}
		pieces := max(1, len(e.Solids)/max(1, e.Count)) // a profile consists of several solids
		for k := 0; k+pieces <= len(e.Solids); k += pieces {
			var points []Point3
			for _, y := range e.Solids[k : k+pieces] {
				points = append(points, y.Bottom...)
				points = append(points, y.Top...)
			}
			if !s.carries(e.Solids[k]) {
				continue
			}
			result.Recorded = true
			a, b := box(points)
			along, straight := s.runs(e.Direction)
			if !slices.ContainsFunc(panels, func(p [2][2]float64) bool {
				return a[0] < p[1][0] && b[0] > p[0][0] && a[1] < p[1][1] && b[1] > p[0][1]
			}) {
				continue
			}
			if !straight {
				if !slices.Contains(result.Askew, e.ID) {
					result.Askew = append(result.Askew, e.ID)
				}
				continue
			}
			_, width, _ := e.Extent()
			found[along] = append(found[along], Rafter{
				Element: e.ID, At: plane.R1((a[along] + b[along]) / 2), From: a[1-along], To: b[1-along], Width: width,
				Basis: basis(e.Provenance, e.Determined), Size: e.SizeProvenance, State: e.State.Or(),
			})
		}
	}
	if len(found[1]) > len(found[0]) {
		result.Along = 1
	}
	for _, x := range found[1-result.Along] {
		if !slices.Contains(result.Askew, x.Element) {
			result.Askew = append(result.Askew, x.Element)
		}
	}
	under := found[result.Along]
	slices.SortStableFunc(under, func(a, b Rafter) int { return cmp.Compare(a.At, b.At) })
	for _, x := range under {
		// a rafter that ends at a window goes on above it, often as an element of its own
		if n := len(result.Under); n > 0 && x.At-result.Under[n-1].At < sameLine {
			last := &result.Under[n-1]
			last.From, last.To = min(last.From, x.From), max(last.To, x.To)
			last.Basis, last.Size = observation.Weakest(last.Basis, x.Basis), observation.Weakest(last.Size, x.Size)
			continue
		}
		result.Under = append(result.Under, x)
	}
	return result
}

// Step is one distance in a row: how long it is, and the weakest source of its two ends.
type Step struct {
	Length float64    `json:"length"`
	Basis  Provenance `json:"basis"`
}

// Steps leads from the edge of the panels over the middles of the rafters to the other edge.
func (r *Rafters) Steps() []Step {
	if len(r.Under) == 0 {
		return nil
	}
	at, from := r.Low[r.Along], r.Basis
	var result []Step
	for _, x := range r.Under {
		result = append(result, Step{plane.R1(x.At - at), observation.Weakest(from, x.Basis)})
		at, from = x.At, x.Basis
	}
	return append(result, Step{plane.R1(r.High[r.Along] - at), observation.Weakest(from, r.Basis)})
}

func basis(p Provenance, determined bool) Provenance {
	if !determined || p == "" {
		return observation.Assumed
	}
	return p
}

func (g *Geometry) roofPlane(on OnRoof) (*Roof, *RoofPlane) {
	for _, r := range g.Roofs {
		if r.ID != on.Roof {
			continue
		}
		for i := range r.Planes {
			if r.Planes[i].ID == on.Plane {
				return r, &r.Planes[i]
			}
		}
	}
	return nil, nil
}

// carries tells whether a rafter lies close below the slope, along all of its part that is on it: those of the other
// side and of a roof further down do not.
func (s *slope) carries(rafter Solid) bool {
	if len(rafter.Bottom) != 4 || len(rafter.Top) != 4 {
		return false
	}
	end := func(i, j int) (p Point3) { // the middle of one end
		for n := range p {
			p[n] = (rafter.Bottom[i][n] + rafter.Bottom[j][n] + rafter.Top[i][n] + rafter.Top[j][n]) / 4
		}
		return p
	}
	a, c := end(0, 1), end(2, 3)
	inside := 0
	const samples = 20
	for k := range samples {
		t := (float64(k) + 0.5) / samples
		at := a.Plan().Add(t, c.Plan().Sub(a.Plan()))
		if !s.ring.Contains(at) {
			continue
		}
		inside++
		if deep := (s.top.Z(at) - a[2] - t*(c[2]-a[2])) / s.slant; deep < -50 || deep > belowRoof {
			return false
		}
	}
	return inside > 1
}

// runs is the direction in the grid in which the places of members are counted: 0 when they run up the slope.
func (s *slope) runs(direction Point2) (along int, straight bool) {
	const least = 0.999 // of the cosine: 2.5 degrees
	if math.Abs(direction.Dot(s.up)) > least {
		return 0, true
	}
	return 1, math.Abs(direction.Dot(s.u)) > least
}
