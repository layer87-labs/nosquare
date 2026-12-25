// Package plot surveys what lies around the house: from which corners a place is measured best, how the places people
// name are found, and how points, elements and measurements are written into the model.
package plot

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const (
	straight   = 15.0  // degrees: a smaller turn in the wall is no corner to measure from
	cornerAt   = 50.0  // mm between a corner of the outline and its point
	behind     = 100.0 // mm inside the house: the line of sight is blocked
	maxTape    = 30000.0
	references = 3
)

// Corner is a corner of the house as seen from the garden. The marks go clockwise around the house as seen from above.
type Corner struct {
	Mark  string          `json:"mark"` // A, B, …
	Point string          `json:"point"`
	At    geometry.Point2 `json:"at"`
}

// House returns the outlines of the storey at the height of the terrain and its corners.
func House(g *geometry.Geometry) ([]plane.Ring, []Corner) {
	var storey *geometry.Storey
	ground := 0.0
	if q := g.Building.Ground; q != nil && q.Value != nil {
		ground = *q.Value
	}
	from := func(s *geometry.Storey) float64 {
		if s.Elevation.Value == nil {
			return math.Inf(1)
		}
		return math.Abs(*s.Elevation.Value - ground)
	}
	for _, s := range g.Storeys {
		if len(s.Outline) > 2 && (storey == nil || from(s) < from(storey)) {
			storey = s
		}
	}
	if storey == nil {
		return nil, nil
	}
	rings := append([]plane.Ring{storey.Outline}, storey.OutlineParts...)
	if len(storey.OutlineParts) > 0 {
		rings = storey.OutlineParts
	}
	var corners []Corner
	for _, ring := range rings {
		ring = slices.Clone(ring)
		low, high := ring.Bounds()
		start := 0
		for i, p := range ring { // the corner at the top left comes first
			if plane.Dist(p, plane.P2{low[0], high[1]}) < plane.Dist(ring[start], plane.P2{low[0], high[1]}) {
				start = i
			}
		}
		step := 1
		if area(ring) > 0 {
			step = len(ring) - 1
		}
		for i := range ring {
			k := (start + i*step) % len(ring)
			before, here, after := ring[(k+len(ring)-1)%len(ring)], ring[k], ring[(k+1)%len(ring)]
			u, v := plane.Unit(before, here), plane.Unit(here, after)
			if math.Abs(math.Atan2(u.Cross(v), u.Dot(v))) < straight*math.Pi/180 {
				continue
			}
			if id := nearest(g, storey.ID, here); id != "" {
				corners = append(corners, Corner{Mark: letters(len(corners)), Point: id, At: here})
			}
		}
	}
	return rings, corners
}

func area(r plane.Ring) float64 {
	sum := 0.0
	for i, p := range r {
		sum += p.Cross(r[(i+1)%len(r)])
	}
	return sum / 2
}

// letters counts A … Z, AA, AB, …
func letters(n int) string {
	if n < 26 {
		return string(rune('A' + n))
	}
	return letters(n/26-1) + letters(n%26)
}

func nearest(g *geometry.Geometry, storey string, at plane.P2) string {
	best, id := cornerAt, ""
	for _, p := range g.Points {
		if p.Storey == nil || *p.Storey != storey || p.X == nil || p.Y == nil {
			continue
		}
		d := plane.Dist(at, plane.P2{*p.X, *p.Y})
		if p.Kind == "outline" { // several points can share a corner: the one of the outline is the outside
			d -= 1
		}
		if d < best {
			best, id = d, p.ID
		}
	}
	return id
}

// Places finds points by what people call them.
type Places struct {
	names  map[string]string // lower case name to id; empty when two have it
	labels map[string]string // id to the shortest name
}

// NewPlaces collects the corners of the house, and the points of the plot by id and label.
func NewPlaces(g *geometry.Geometry) *Places {
	p := &Places{names: map[string]string{}, labels: map[string]string{}}
	for _, x := range g.Points {
		p.names[strings.ToLower(x.ID)] = x.ID
	}
	_, corners := House(g)
	for _, c := range corners {
		p.Name(c.Mark, c.Point)
	}
	if g.Site != nil {
		for _, x := range g.Points {
			if x.Storey == nil && x.Label != nil {
				p.Name(*x.Label, x.ID)
			}
		}
	}
	return p
}

// Names are all names except the ids, to be kept with a printed sheet.
func (p *Places) Names() map[string]string {
	names := map[string]string{}
	for name, id := range p.names {
		if id != "" && name != id {
			names[name] = id
		}
	}
	return names
}

// RecordedPlaces finds points by the names that were printed on a sheet, and points of the plot by their labels of today.
// Letters of house corners that are not on the sheet are unknown: they could mean another corner now.
func RecordedPlaces(names map[string]string, b *building.Building) *Places {
	p := &Places{names: map[string]string{}, labels: map[string]string{}}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if b.Point(names[name]) != nil {
			p.Name(name, names[name])
		}
	}
	if b.Plot != nil {
		for _, x := range b.Plot.Points {
			p.names[strings.ToLower(x.ID)] = x.ID
			if x.Label == nil {
				continue
			}
			if _, taken := p.names[strings.ToLower(strings.TrimSpace(*x.Label))]; !taken {
				p.Name(*x.Label, x.ID)
			}
		}
	}
	return p
}

// Name lets a point be found by another name. A name that two points have finds neither.
func (p *Places) Name(name, id string) {
	key := strings.ToLower(strings.TrimSpace(name))
	if before, taken := p.names[key]; taken && before != id {
		id = ""
	}
	p.names[key] = id
	if id != "" && p.labels[id] == "" {
		p.labels[id] = strings.TrimSpace(name)
	}
}

// Label is how a point is called on paper.
func (p *Places) Label(id string) string {
	return cmp.Or(p.labels[id], strings.TrimPrefix(id, "p-"))
}

// Has reports whether a point is called this, or two are.
func (p *Places) Has(name string) bool {
	key := strings.ToLower(strings.TrimSpace(name))
	_, known := p.names[key]
	_, short := p.names["p-"+key]
	return known || short
}

// Find returns the id of a point.
func (p *Places) Find(name string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, k := range []string{key, "p-" + key} {
		if id, known := p.names[k]; known {
			if id == "" {
				return "", fault.New(fault.Ref, name, "two points are called this; give the id")
			}
			return id, nil
		}
	}
	return "", fault.New(fault.Ref, name, "there is no such point or corner on the plot")
}

// From is a point to measure from.
type From struct {
	Point string
	At    plane.P2
}

// Best returns up to three points from which a place is measured well: in sight, near, and in directions that cross.
func Best(at plane.P2, from []From, house []plane.Ring) []From {
	var seen []From
	for _, f := range from {
		if d := plane.Dist(at, f.At); d > 300 && d < maxTape && !blocked(at, f.At, house) {
			seen = append(seen, f)
		}
	}
	slices.SortStableFunc(seen, func(a, b From) int { return cmp.Compare(plane.Dist(at, a.At), plane.Dist(at, b.At)) })
	var best []From
	for len(best) < references && len(seen) > 0 {
		pick, value := 0, -1.0
		for i, f := range seen {
			crossing := 1.0
			for _, b := range best {
				crossing = min(crossing, math.Abs(plane.Unit(at, f.At).Cross(plane.Unit(at, b.At))))
			}
			// a point beyond ten metres is worth half of one close by
			if v := (0.05 + crossing) / (1 + plane.Dist(at, f.At)/10000); v > value {
				pick, value = i, v
			}
		}
		best = append(best, seen[pick])
		seen = slices.Delete(seen, pick, pick+1)
	}
	return best
}

func blocked(a, b plane.P2, house []plane.Ring) bool {
	const steps = 60
	for i := 1; i < steps; i++ {
		p := a.Add(float64(i)/steps, b.Sub(a))
		for _, ring := range house {
			if _, d := ring.Nearest(p); d > behind && ring.Contains(p) {
				return true
			}
		}
	}
	return false
}
