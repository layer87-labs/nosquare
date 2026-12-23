// Package dig answers the question before digging: which lines are recorded around a place, and how deep they lie. It
// tells what is known and how well; it never says that a place is free.
package dig

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const (
	// Within is how far around a place is looked at unless somebody says otherwise, in mm.
	Within = 1000.0
	// MaxWithin is the largest useful distance.
	MaxWithin = 100_000.0
	covered   = 20.0 // mm below the terrain from which on a device lies in the ground
)

// Place is where somebody wants to dig.
type Place struct {
	At geometry.Point2 `json:"at"`
	// Sigma is how well the place itself is known.
	Sigma float64 `json:"sigma"`
	// Certain is false when the measurements of the place allow another one too.
	Certain bool `json:"certain"`
}

// Kinds of what can lie in the ground.
const (
	Line   = "line"
	Device = "device"
	Trench = "trench"
)

// Buried is something in the ground.
type Buried struct {
	ID     string         `json:"id"`
	Kind   string         `json:"kind"`
	Type   string         `json:"type"`
	System string         `json:"system,omitempty"`
	State  building.State `json:"state"`
	// Distance is in plan from the place to the line, or to the edge of a device. Sigma holds for both places together.
	Distance float64 `json:"distance"`
	Sigma    float64 `json:"sigma"`
	// Certain is false when the measurements of the line allow another place too.
	Certain bool `json:"certain"`
	// Depth of the top below the terrain, nil when nobody recorded it.
	Depth      *float64 `json:"depth"`
	DepthSigma *float64 `json:"depth_sigma,omitempty"`
	// DepthSource says who tells the depth, of two points beside the place the weaker one. Only survey was measured on site.
	DepthSource geometry.Provenance `json:"depth_source,omitempty"`
	Props       map[string]any      `json:"props,omitempty"`
}

// Answer is what is recorded around a place, the nearest first.
type Answer struct {
	Place
	Within float64 `json:"within"`
	// House is true when the place is not in the garden: lines inside are not looked at.
	House bool     `json:"house"`
	Found []Buried `json:"found"`
}

// At lists the lines, devices and trenches around a place. What may lie within the distance when its place and the one
// asked for are off by twice their uncertainty is listed too.
func At(g *geometry.Geometry, place Place, within float64, house []plane.Ring) Answer {
	a := Answer{Place: place, Within: within, Found: []Buried{}}
	a.House = slices.ContainsFunc(house, func(r plane.Ring) bool { return r.Contains(place.At) })
	uncertain := map[string]bool{}
	for _, p := range g.Points {
		uncertain[p.ID] = !p.Determined
	}
	add := func(b Buried) bool {
		b.Sigma = math.Round(math.Hypot(b.Sigma, place.Sigma)*10) / 10
		b.Distance = math.Round(b.Distance*10) / 10
		near := b.Distance-2*b.Sigma <= within
		if near {
			a.Found = append(a.Found, b)
		}
		return near
	}
	listed := map[string]bool{}
	for _, system := range g.Systems {
		for _, s := range system.Segments {
			if s.State == building.Removed {
				continue
			}
			if b, ok := closest(s.Polyline, s.Ground, place.At, uncertain); ok {
				b.ID, b.Kind, b.Type, b.System, b.State, b.Props = s.ID, Line, s.Type, system.ID, s.State, maps.Clone(s.Props)
				listed[s.ID] = add(b)
			}
		}
		for _, n := range system.Nodes {
			if n.Ground == nil || n.State == building.Removed || !underground(n) {
				continue
			}
			distance := max(0, plane.Dist(n.Position.Plan(), place.At)-max(n.Size[0], n.Size[1])/2)
			add(Buried{
				ID: n.ID, Kind: Device, Type: n.Type, System: system.ID, State: n.State, Props: maps.Clone(n.Props), Distance: distance,
				Sigma: n.Ground.Sigma, Certain: !uncertain[n.Ground.Point],
				Depth: n.Ground.Depth, DepthSigma: n.Ground.DepthSigma, DepthSource: n.Ground.DepthProvenance,
			})
		}
	}
	if g.Site != nil {
		for _, t := range g.Site.Trenches { // one whose lines are listed says nothing new
			if t.State == building.Removed || slices.ContainsFunc(t.Segments, func(id string) bool { return listed[id] }) {
				continue
			}
			if b, ok := closest(t.Line, t.Ground, place.At, uncertain); ok {
				b.ID, b.Kind, b.Type, b.State, b.Props = t.ID, Trench, t.Type, t.State, maps.Clone(t.Props)
				add(b)
			}
		}
	}
	slices.SortStableFunc(a.Found, func(x, y Buried) int {
		return cmp.Or(cmp.Compare(x.Distance, y.Distance), cmp.Compare(x.ID, y.ID))
	})
	return a
}

// underground reports whether a part of a device lies in the ground, or nobody knows.
func underground(n *geometry.Node) bool {
	if n.Ground.Depth == nil && n.MountingHeight <= 0 {
		return true
	}
	return n.Position[2]-n.Size[2]/2 < n.Ground.Terrain-covered
}

// closest is where a line passes a place outside and how deep it lies there. False for a line that stays inside.
func closest(line []geometry.Point3, ground []*geometry.Ground, at plane.P2, uncertain map[string]bool) (best Buried, found bool) {
	if len(ground) != len(line) {
		return best, false
	}
	for i := 0; i+1 < len(line); i++ {
		p, q := ground[i], ground[i+1]
		if p == nil && q == nil {
			continue
		}
		a, b := line[i].Plan(), line[i+1].Plan()
		way := b.Sub(a)
		length, t := way.Dot(way), 0.0
		if length > 0 {
			t = min(1, max(0, at.Sub(a).Dot(way)/length))
		}
		x := Buried{Distance: plane.Dist(a.Add(t, way), at), Certain: true}
		for _, end := range []*geometry.Ground{p, q} {
			if end != nil {
				x.Sigma = max(x.Sigma, end.Sigma)
				x.Certain = x.Certain && !uncertain[end.Point]
			}
		}
		// at a device the line has no depth of its own; a leg without length has that of its other end
		one, other := p, q
		if length < 1 {
			one, other = cmp.Or(p, q), cmp.Or(q, p)
		}
		if one != nil && other != nil && one.Depth != nil && other.Depth != nil {
			depth := math.Round((*one.Depth+t*(*other.Depth-*one.Depth))*10) / 10
			x.Depth, x.DepthSource = &depth, observation.Weakest(one.DepthProvenance, other.DepthProvenance)
			sigma := 0.0
			for _, end := range []*geometry.Ground{one, other} {
				if end.DepthSigma != nil {
					sigma = max(sigma, *end.DepthSigma)
				}
			}
			if sigma > 0 {
				x.DepthSigma = &sigma
			}
		}
		if !found || x.Distance < best.Distance || x.Distance == best.Distance && best.Depth == nil && x.Depth != nil {
			best, found = x, true
		}
	}
	return best, found
}
