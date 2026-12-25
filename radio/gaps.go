package radio

import (
	"cmp"
	"math"
	"slices"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// What nobody has entered must not let a signal pass for free. This file finds it: storeys without a height, and
// rooms with no wall between them.

const (
	sheet     = 20.0    // mm: how thick a floor counts of which only the place is known
	aside     = 1e5     // mm: how far such a floor goes on beside the building
	overhead  = 10000.0 // mm: how high a wall counts of which nobody knows where it ends, on the highest storey
	gapStep   = 500.0   // mm along the side of a room between two looks at what is behind it
	touching  = 30.0    // mm: rooms this close are one open space, as with a line drawn between kitchen and living room
	widestGap = 1500.0  // mm between two rooms that a wall is expected to fill
)

// Open is a pair of rooms that touch each other without a wall.
type Open struct{ Storey, One, Other string }

func (r *reader) box(low, high float64) Part {
	a, b := r.g.Building.Box[0], r.g.Building.Box[1]
	x0, y0, x1, y1 := a[0]-aside, a[1]-aside, b[0]+aside, b[1]+aside
	return Part{Ring: [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}, Low: low, High: high}
}

// skipped lays an unknown floor under the first storey whose height is known again after some without one: whoever
// goes through there passes walls and floors of which nobody knows how high they are.
func (r *reader) skipped() {
	if r.floor == nil {
		return // devices on other storeys are left out then
	}
	var between []string
	below := false
	for _, s := range r.g.Storeys {
		if s.Elevation.Value == nil {
			between = append(between, s.ID)
			continue
		}
		if below && len(between) > 0 {
			for _, id := range between {
				at := *s.Elevation.Value
				r.add(Barrier{ID: "height/" + id, Group: "height/" + id, Thickness: sheet, Never: true, Parts: []Part{r.box(at-sheet, at)}},
					i18n.T(r.lang, "%s: how high it lies is not known", r.names[id]))
			}
		}
		between, below = nil, true
	}
}

// reach is up to where something on a storey counts that has no height of its own.
func (r *reader) reach(storey string) (low, high float64) {
	if low = r.level.Floor; storey != r.level.ID {
		low = *r.heights[storey]
	}
	i := slices.IndexFunc(r.g.Storeys, func(s *geometry.Storey) bool { return s.ID == storey })
	for _, s := range r.g.Storeys[i+1:] {
		if s.Elevation.Value != nil && r.heights[storey] != nil && *s.Elevation.Value > low {
			return low, *s.Elevation.Value
		}
	}
	return low, low + overhead
}

type span struct{ a, b geometry.Point2 }

// gaps finds where a room lies beside another one without anything recorded between them. Rooms that touch are one open
// space and are only told; where there is a distance between them something stands there that nobody has entered.
func (r *reader) gaps(storey string) {
	type side struct {
		room *geometry.Room
		span
	}
	var sides []side
	for _, x := range r.g.Rooms {
		if x.Storey == storey && x.State != building.Removed && len(x.Polygon) > 2 {
			for i, p := range x.Polygon {
				sides = append(sides, side{x, span{p, x.Polygon[(i+1)%len(x.Polygon)]}})
			}
		}
	}
	var walls []span // also of removed ones: there the way is free, and somebody has said so
	for _, w := range r.g.Walls {
		if w.Storey == storey {
			for _, ring := range w.Footprint {
				for i, p := range ring {
					walls = append(walls, span{p, ring[(i+1)%len(ring)]})
				}
			}
		}
	}
	found := map[[2]string]*Barrier{}
	low, high := r.reach(storey)
	for _, s := range sides {
		dx, dy := s.b[0]-s.a[0], s.b[1]-s.a[1]
		long := math.Hypot(dx, dy)
		if long < 1 {
			continue
		}
		dx, dy = dx/long, dy/long
		nx, ny := dy, -dx // away from the room
		if s.room.Polygon.Contains(geometry.Point2{(s.a[0]+s.b[0])/2 + nx, (s.a[1]+s.b[1])/2 + ny}) {
			nx, ny = -nx, -ny
		}
		n := max(1, math.Ceil(long/gapStep))
		for i := range int(n) {
			t := (float64(i) + 0.5) * long / n
			from := geometry.Point2{s.a[0] + dx*t, s.a[1] + dy*t}
			to := geometry.Point2{from[0] + nx*widestGap, from[1] + ny*widestGap}
			var other *geometry.Room
			far := math.Inf(1)
			for _, o := range sides {
				if o.room == s.room {
					continue
				}
				// a room may overlap this one by a little when both were measured
				if f, ok := cross(geometry.Point2{from[0] - nx*touching, from[1] - ny*touching}, to, o.a, o.b); ok {
					if d := f*(widestGap+touching) - touching; d < far {
						far, other = d, o.room
					}
				}
			}
			if other == nil {
				continue
			}
			begin, end := geometry.Point2{from[0] - nx, from[1] - ny}, geometry.Point2{from[0] + nx*(max(far, 0)+1), from[1] + ny*(max(far, 0)+1)}
			if slices.ContainsFunc(walls, func(w span) bool { _, ok := cross(begin, end, w.a, w.b); return ok }) {
				continue
			}
			pair := [2]string{min(s.room.ID, other.ID), max(s.room.ID, other.ID)}
			if far <= touching {
				if o := (Open{storey, pair[0], pair[1]}); !slices.Contains(r.level.Touching, o) {
					r.level.Touching = append(r.level.Touching, o)
				}
				continue
			}
			if found[pair] == nil {
				found[pair] = &Barrier{ID: "gap/" + pair[0] + "/" + pair[1], Group: "gap/" + storey, Thickness: far, Never: true}
			}
			found[pair].Thickness = min(found[pair].Thickness, far)
			// a little wider than what was looked at, so that nothing slips through at the corners
			half := long/n/2 + far
			corner := func(along, out float64) [2]float64 {
				return [2]float64{from[0] + dx*along + nx*out, from[1] + dy*along + ny*out}
			}
			found[pair].Parts = append(found[pair].Parts, Part{Ring: [][2]float64{corner(-half, 0), corner(half, 0), corner(half, far), corner(-half, far)}, Low: low, High: high})
		}
	}
	all := make([]*Barrier, 0, len(found))
	for _, b := range found {
		all = append(all, b)
	}
	slices.SortFunc(all, func(a, b *Barrier) int { return cmp.Compare(a.ID, b.ID) })
	for _, b := range all {
		r.add(*b, i18n.T(r.lang, "%s: rooms with no wall entered between them", r.names[storey]))
	}
}

// cross says where the way from a to b meets the line from c to d, as a part of the way.
func cross(a, b, c, d geometry.Point2) (float64, bool) {
	ux, uy, vx, vy := b[0]-a[0], b[1]-a[1], d[0]-c[0], d[1]-c[1]
	k := ux*vy - uy*vx
	if math.Abs(k) < 1e-9 {
		return 0, false
	}
	f, g := ((c[0]-a[0])*vy-(c[1]-a[1])*vx)/k, ((c[0]-a[0])*uy-(c[1]-a[1])*ux)/k
	f, g = round6(f), round6(g)
	return f, f >= 0 && f <= 1 && g >= 0 && g <= 1
}
