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
	// Reach is how far away somebody may have seen a line of unknown course for it to be named, in mm.
	Reach   = 10_000.0
	covered = 20.0 // mm below the terrain from which on a device lies in the ground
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
	// Found is a line somebody came across: only spots of it are known, the way between and beyond them is not.
	Found = "found"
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
	// Partly is true when only a part of the line has a place: this is about that part, the rest may lie anywhere.
	Partly bool `json:"partly,omitempty"`
	// Depth of the top below the terrain, nil when nobody recorded it.
	Depth      *float64 `json:"depth"`
	DepthSigma *float64 `json:"depth_sigma,omitempty"`
	// DepthSource says who tells the depth, of two points beside the place the weaker one. Only survey was measured on site.
	DepthSource geometry.Provenance `json:"depth_source,omitempty"`
	// BehindStep is true when a wall or bank lies between the place and the line: the depth counts from the ground above
	// the line, which may be higher or lower than at the place.
	BehindStep bool `json:"behind_step,omitempty"`
	// Rises is true when the line comes up to a device within the distance: on the way there it lies less deep.
	Rises bool           `json:"rises,omitempty"`
	Props map[string]any `json:"props,omitempty"`

	on plane.P2 // where it is nearest
}

// Seen is a line somebody came across near the place.
type Seen struct {
	ID   string `json:"id"`
	Type string `json:"type"` // cable, pipe or duct
	// Distance is to the nearest spot at which it was seen.
	Distance float64 `json:"distance"`
}

// Answer is what is recorded around a place, the nearest first.
type Answer struct {
	Place
	Within float64 `json:"within"`
	// House is true when the place is inside the house, where lines are not looked at.
	House bool     `json:"house"`
	Found []Buried `json:"found"`
	// Unplaced is recorded somewhere in the garden, but nobody knows where: it may lie here as well.
	Unplaced []geometry.Unplaced `json:"unplaced"`
	// Passing are found lines seen within Reach but not within the distance: where they lead is not known, maybe here.
	Passing []Seen `json:"passing"`
	// Elsewhere is drawn further away, but a second place fits its measurements: it may lie here as well. Missing are the
	// points that a distance more would settle.
	Elsewhere []geometry.Unplaced `json:"elsewhere,omitempty"`
	// Notice belongs to every answer, also to an empty one.
	Notice string `json:"notice"`
}

// Notice says what an answer is worth; it has a translation.
const Notice = "This is what is recorded, not proof that the ground is free. Ask the utilities for their plans, look for lines with a detector, and dig by hand near them."

// At lists the lines, devices and trenches around a place. What may lie within the distance when its place and the one
// asked for are off by twice their uncertainty is listed too.
func At(g *geometry.Geometry, place Place, within float64, house []plane.Ring) Answer {
	a := Answer{Place: place, Within: within, Found: []Buried{}, Unplaced: []geometry.Unplaced{}, Passing: []Seen{}, Notice: Notice}
	if g.Site != nil {
		a.Unplaced = append(a.Unplaced, g.Site.Unplaced...)
	}
	a.House = slices.ContainsFunc(house, func(r plane.Ring) bool { return r.Contains(place.At) })
	uncertain := map[string]bool{}
	for _, p := range g.Points {
		uncertain[p.ID] = !p.Determined
	}
	// near takes the uncertainty of the place asked for into account, then decides.
	near := func(b *Buried) bool {
		b.Sigma = math.Hypot(b.Sigma, place.Sigma)
		return b.Distance-2*b.Sigma <= within
	}
	steps := steps(g.Site)
	add := func(b Buried) {
		b.BehindStep = b.Depth != nil && slices.ContainsFunc(steps, func(line plane.Ring) bool { return between(place.At, b.on, line) })
		b.Distance, b.Sigma = math.Round(b.Distance*10)/10, math.Round(b.Sigma*10)/10
		a.Found = append(a.Found, b)
	}
	tells := map[string]bool{} // listed lines: is their depth known here?
	for _, system := range g.Systems {
		for _, s := range system.Segments {
			if s.State == building.Removed {
				continue
			}
			if b, ok := closest(s.Polyline, s.Ground, place.At, uncertain, near); ok {
				b.ID, b.Kind, b.Type, b.System, b.State, b.Props = s.ID, Line, s.Type, system.ID, s.State, maps.Clone(s.Props)
				add(b)
				tells[s.ID] = b.Depth != nil
			}
		}
		for _, n := range system.Nodes {
			if n.Ground == nil || n.State == building.Removed || !underground(n) {
				continue
			}
			// to its corners, however it is turned: rather a little too near than too far
			distance := max(0, plane.Dist(n.Position.Plan(), place.At)-math.Hypot(n.Size[0], n.Size[1])/2)
			b := Buried{
				ID: n.ID, Kind: Device, Type: n.Type, System: system.ID, State: n.State, Props: maps.Clone(n.Props), Distance: distance,
				Sigma: n.Ground.Sigma, Certain: !uncertain[n.Ground.Point],
				Depth: n.Ground.Depth, DepthSigma: n.Ground.DepthSigma, DepthSource: n.Ground.DepthProvenance, on: n.Position.Plan(),
			}
			if near(&b) {
				add(b)
			}
		}
	}
	if g.Site != nil {
		for _, f := range g.Site.Found {
			if b, ok := closest(twice(f.Spots), twice(f.Ground), place.At, uncertain, near); ok {
				b.ID, b.Kind, b.Type, b.State = f.ID, Found, f.Kind, building.Existing
				add(b)
			}
		}
		for _, u := range g.Site.Unplaced {
			if u.State == building.Removed {
				continue
			}
			var best *Buried
			rises := false
			for _, run := range u.Runs {
				if b, ok := closest(twice(run.Line), twice(run.Ground), place.At, uncertain, near); ok {
					if rises = rises || b.Rises; best == nil || b.Distance < best.Distance {
						best = &b
					}
				}
			}
			if best != nil { // it does not silence its trench, which may be known where the line is not
				best.ID, best.Kind, best.Type, best.System, best.State, best.Partly, best.Rises = u.ID, u.Kind, u.Type, u.System, u.State, true, rises
				add(*best)
			}
		}
		for _, t := range g.Site.Trenches {
			b, ok := closest(t.Line, t.Ground, place.At, uncertain, near)
			// one whose lines are listed says nothing new, unless only the trench has a depth
			if ok && t.State != building.Removed && !slices.ContainsFunc(t.Segments, func(id string) bool {
				known, listed := tells[id]
				return listed && (known || b.Depth == nil)
			}) {
				b.ID, b.Kind, b.Type, b.State, b.Props = t.ID, Trench, t.Type, t.State, maps.Clone(t.Props)
				add(b)
			}
		}
	}
	if g.Site != nil {
		a.Passing = passing(g.Site.Found, a.Found, place.At, max(Reach, within))
	}
	slices.SortStableFunc(a.Found, func(x, y Buried) int {
		return cmp.Or(cmp.Compare(x.Distance, y.Distance), cmp.Compare(x.ID, y.ID))
	})
	return a
}

// steps are the lines in the garden at which the ground may be higher on one side than on the other.
func steps(site *geometry.Site) []plane.Ring {
	var lines []plane.Ring
	if site == nil {
		return nil
	}
	for _, b := range site.Barriers {
		if level, _ := b.Props["site.level"].(bool); b.State == building.Planned || len(b.Foot) == 0 && (b.Type != geometry.WallType || level) {
			continue
		}
		line := plane.PlanRing(b.Line)
		if b.Closed && len(line) > 0 {
			line = append(line, line[0])
		}
		lines = append(lines, line, plane.PlanRing(b.Foot))
	}
	for _, b := range site.Banks {
		if b.State != building.Planned {
			lines = append(lines, plane.PlanRing(b.Top), plane.PlanRing(b.Foot))
		}
	}
	return lines
}

// between reports whether a line lies between two places, or touches the way from one to the other.
func between(p, q plane.P2, line plane.Ring) bool {
	if plane.Dist(p, q) < 1 {
		return false
	}
	side := func(a, b, c plane.P2) float64 { return b.Sub(a).Cross(c.Sub(a)) }
	for i := 1; i < len(line); i++ {
		a, b := line[i-1], line[i]
		if side(a, b, p)*side(a, b, q) <= 0 && side(p, q, a)*side(p, q, b) <= 0 && side(p, q, a) != side(p, q, b) {
			return true
		}
	}
	return false
}

// passing are the found lines that are not listed but may lead through here, each once: their spots, or the straight way
// between them, come closer than reach.
func passing(lines []geometry.FoundLine, listed []Buried, at plane.P2, reach float64) []Seen {
	out := []Seen{}
	for _, f := range lines {
		if slices.ContainsFunc(listed, func(b Buried) bool { return b.ID == f.ID }) {
			continue
		}
		way, spot := math.Inf(1), math.Inf(1)
		for i, p := range f.Spots {
			spot = min(spot, plane.Dist(p.Plan(), at))
			way = min(way, plane.SegmentDistance(at, f.Spots[max(i-1, 0)].Plan(), p.Plan()))
		}
		if way > reach {
			continue
		}
		spot = math.Round(spot*10) / 10
		if i := slices.IndexFunc(out, func(x Seen) bool { return x.ID == f.ID }); i >= 0 {
			out[i].Distance = min(out[i].Distance, spot)
			continue
		}
		out = append(out, Seen{f.ID, f.Kind, spot})
	}
	slices.SortStableFunc(out, func(x, y Seen) int { return cmp.Or(cmp.Compare(x.Distance, y.Distance), cmp.Compare(x.ID, y.ID)) })
	return out
}

// underground reports whether a part of a device lies in the ground, or nobody knows.
func underground(n *geometry.Node) bool {
	if n.Ground.Depth == nil && n.MountingHeight <= 0 {
		return true
	}
	return n.Position[2]-n.Size[2]/2 < n.Ground.Terrain-covered
}

// twice makes a line of a single point.
func twice[T any](line []T) []T {
	if len(line) == 1 {
		return []T{line[0], line[0]}
	}
	return line
}

// step reports whether a wall or bank lies between two points of a line: only at the points themselves a depth is known.
func step(p, q *geometry.Ground, t float64) bool {
	return p != nil && q != nil && p.StepAfter && t > 0 && t < 1
}

// depthOf is how deep something lies below the ground as it is, nil when nobody knows.
func depthOf(g *geometry.Ground) *geometry.Quantity {
	if g == nil || g.Depth == nil {
		return nil
	}
	return &geometry.Quantity{Value: g.Depth, Sigma: g.DepthSigma, Provenance: g.DepthProvenance, Determined: true}
}

// onTheWay is what holds between two points of a line, t of the way along: evenly from one to the other, and only as sure as
// the weaker one. Nil unless it is known at both.
func onTheWay(p, q *geometry.Quantity, t float64) *geometry.Quantity {
	if p == nil || q == nil {
		return nil
	}
	result := &geometry.Quantity{Value: new(math.Round((*p.Value+t*(*q.Value-*p.Value))*10) / 10), Provenance: observation.Weakest(p.Provenance, q.Provenance), Determined: true}
	sigma := 0.0
	for _, end := range []*geometry.Quantity{p, q} {
		if end.Sigma != nil {
			sigma = max(sigma, *end.Sigma)
		}
	}
	if sigma > 0 {
		result.Sigma = &sigma
	}
	return result
}

// closest is where a line passes a place outside and how deep it lies there: the nearest of the legs that count as near.
// A leg further away counts too when its place is so uncertain that it may lie here. False when none does.
func closest(line []geometry.Point3, ground []*geometry.Ground, at plane.P2, uncertain map[string]bool, near func(*Buried) bool) (best Buried, found bool) {
	if len(ground) != len(line) {
		return best, false
	}
	rises := false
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
		x := Buried{Distance: plane.Dist(a.Add(t, way), at), Certain: true, on: a.Add(t, way)}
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
		if deep := onTheWay(depthOf(one), depthOf(other), t); deep != nil && !step(p, q, t) {
			x.Depth, x.DepthSigma, x.DepthSource = deep.Value, deep.Sigma, deep.Provenance
		}
		if !near(&x) {
			continue
		}
		if length < 1 && (p == nil && line[i][2] > line[i+1][2]+covered || q == nil && line[i+1][2] > line[i][2]+covered) {
			rises = true
		}
		if !found || x.Distance < best.Distance || x.Distance == best.Distance && best.Depth == nil && x.Depth != nil {
			best, found = x, true
		}
	}
	best.Rises = rises
	return best, found
}
