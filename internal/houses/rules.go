package houses

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/storage"
)

// Rule has to hold for every invented house. Check returns what is wrong, one line each, and nothing when all is well.
type Rule struct {
	Name  string
	Check func(Design, *geometry.Geometry) []string
}

// Rules are all of them. A new one is a function here and a line in this list.
var Rules = []Rule{
	{"closed", Closed},
	{"dormer closed", DormerClosed},
	{"rooms empty", RoomsEmpty},
	{"nothing twice", NothingTwice},
	{"windows free", WindowsFree},
	{"walls alone", WallsAlone},
	{"walls whole", WallsWhole},
	{"no sheets", NoSheets},
	{"as without", AsWithout},
	{"measures kept", MeasuresKept},
	{"panels on the roof", PanelsOnTheRoof},
}

// body is a solid with its upright sides.
type body struct {
	id        string
	ring      plane.Ring
	low, high plane.Plane
	from, to  plane.P2 // the box around ring
}

func newBody(id string, bottom, top []plane.P3) (b body, ok bool) {
	b = body{id: id, ring: plane.PlanRing(bottom)}
	if math.Abs(b.ring.DoubleArea()) < 1 {
		return b, false
	}
	b.low, b.high = plane.Fit(bottom), plane.Fit(top)
	b.from, b.to = b.ring.Bounds()
	return b, true
}

func piece(b body) bool { return strings.HasPrefix(b.id, "piece") }

// at is what the body takes up of an upright line.
func (b body) at(p plane.P2) (span plane.Span, ok bool) {
	if p[0] < b.from[0] || p[0] > b.to[0] || p[1] < b.from[1] || p[1] > b.to[1] || !b.ring.Contains(p) {
		return span, false
	}
	return plane.Span{b.low.Z(p), b.high.Z(p)}, true
}

// closeTo is like at, also right beside the body: corners are rounded to 0.1 mm, so two that meet can leave a crack.
func (b body) closeTo(p plane.P2) (span plane.Span, ok bool) {
	const crack = 0.2
	if p[0] < b.from[0]-crack || p[0] > b.to[0]+crack || p[1] < b.from[1]-crack || p[1] > b.to[1]+crack {
		return span, false
	}
	if _, away := b.ring.Nearest(p); away > crack && !b.ring.Contains(p) {
		return span, false
	}
	return plane.Span{b.low.Z(p), b.high.Z(p)}, true
}

// kinds of solids. planned: of the house with the plan, so also what is only planned.
type kinds struct{ walls, planned, cheeks, slabs, roofs, openings bool }

// here says whether something with this state is there, now or with the plan.
func (k kinds) here(s building.State) bool { return stands(s) || k.planned && s == building.Planned }

// plans are the two views of a house: as it is, and with the plan. A planned roof that cuts through the one that stays is
// no plan to look at.
func (k kinds) plans(d Design) []kinds {
	if d.Over != "" {
		return []kinds{k}
	}
	with := k
	with.planned = true
	return []kinds{k, with}
}

// cheeks are the pieces that close a roof. Asked by its name, as versions before 0.15 have no list for the plan.
func cheeks(r *geometry.Roof, planned bool) []geometry.Solid {
	if field := reflect.ValueOf(r).Elem().FieldByName("CheeksPlanned"); planned && field.IsValid() && !field.IsNil() {
		return field.Elem().Interface().([]geometry.Solid)
	}
	return r.Cheeks
}

// add puts what one view shows beside what is there already.
func add(result, more []string, view kinds) []string {
	for _, line := range more {
		if !view.planned {
			result = append(result, line)
		} else if !slices.Contains(result, line) {
			result = append(result, line+", with the plan")
		}
	}
	return result
}

// bodies are the solids of a house.
func bodies(g *geometry.Geometry, want kinds) (result []body) {
	add := func(id string, bottom, top []plane.P3) {
		if b, ok := newBody(id, bottom, top); ok {
			result = append(result, b)
		}
	}
	solids := func(id string, all []geometry.Solid) {
		for _, s := range all {
			add(id, s.Bottom, s.Top)
		}
	}
	for _, w := range g.Walls {
		if want.walls && want.here(w.State) {
			solids("wall "+w.ID, w.Solids)
		}
	}
	for _, r := range g.Roofs {
		if !want.here(r.State) {
			continue
		}
		if want.cheeks {
			solids("piece below the edge of "+r.ID, cheeks(r, want.planned))
		}
		for _, p := range r.Planes {
			if want.roofs {
				add("roof "+r.ID+"/"+p.ID, p.Underside, p.Ring)
			}
		}
	}
	for _, s := range g.Slabs {
		if want.slabs {
			solids("slab "+s.ID, s.Solids)
		}
	}
	for _, o := range g.Openings {
		if in, out := o.QuadInside, o.QuadOutside; want.openings {
			add("opening "+o.ID, []plane.P3{in[0], in[1], out[1], out[0]}, []plane.P3{in[3], in[2], out[2], out[3]})
		}
	}
	return result
}

func stands(s building.State) bool { return s != building.Planned && s != building.Removed }

// Closed looks for a way from outside into a room. Air goes from place to place, 80 mm at a time, and only floors, walls,
// closed windows and roofs stop it. A storey with a wall that is missing or too low is open and not looked at here; the
// others still have to be closed.
func Closed(d Design, g *geometry.Geometry) []string {
	open := leaks(g, bodies(g, kinds{walls: true, cheeks: true, slabs: true, roofs: true, openings: true}), func(plane.P2) float64 { return math.Inf(-1) }, nil)
	return slices.DeleteFunc(open, func(line string) bool {
		room := strings.TrimPrefix(line, "r-")
		return !d.whole(room[:strings.Index(room, "-")])
	})
}

// DormerClosed looks for a way between the roof of a dormer and the one below it, also where walls are missing: there the
// roof is closed at its edge or further in, up to where the wall would be. So only what lies behind the outer walls of the
// dormer counts as its inside. Where its roof goes as far as the eaves, nothing lies below its front edge that a piece could
// stand on: without the wall there, the house is open.
func DormerClosed(d Design, g *geometry.Geometry) []string {
	if d.Dormer == "" || d.DormerSetback-d.DormerOverhang <= -d.Overhang && d.openFront() {
		return nil
	}
	const closed = 50 // a piece is 40 mm thick
	from, to, front := float64(d.DormerFrom+closed), float64(d.DormerTo-closed), float64(d.DormerSetback+closed)
	inside := plane.Ring{{from, front}, {to, front}, {to, float64(d.Depth)}, {from, float64(d.Depth)}}
	kit := plane.NewKit(context.Background())
	var main plane.Plane
	var above []plane.Ring
	for _, r := range g.Roofs {
		for _, p := range r.Planes {
			if r.ID == "e-roof" && p.ID == "south" {
				main = plane.Fit(p.Ring)
			} else if strings.HasPrefix(r.ID, "e-dormer") {
				above = append(above, kit.Intersection(plane.Polygon(plane.PlanRing(p.Ring)), plane.Polygon(inside)).Outline())
			}
		}
	}
	return leaks(g, bodies(g, kinds{walls: true, cheeks: true, roofs: true, openings: true}), main.Z, above)
}

// openFront says whether a wall in the front of the attic, where the dormer stands, is missing or too low.
func (d Design) openFront() bool {
	front := []string{"2"}
	if d.DormerSetback < d.Setback { // it stands in front of the others
		front = []string{"3"}
	} else if d.Split != 0 {
		front = []string{"1", "5"}
	}
	return slices.ContainsFunc(front, func(n string) bool { return d.Walls["w-attic-"+n] != "" })
}

// space is the inside of a room.
type space struct {
	*geometry.Room
	floor, ceiling surface
}

func spaces(g *geometry.Geometry) (result []space) {
	for _, r := range g.Rooms {
		result = append(result, space{r, newSurface(r.Floor.Facets), newSurface(r.Ceiling.Facets)})
	}
	return result
}

// surface is a floor or a ceiling. Below a dormer a ceiling has two parts, one above the other, and the upper one counts.
type surface []body

func newSurface(facets [][]plane.P3) (s surface) {
	for _, f := range facets {
		if b, ok := newBody("", f, f); ok {
			s = append(s, b)
		}
	}
	return s
}

func (s surface) Z(p plane.P2) float64 {
	z := math.Inf(-1)
	for _, b := range s {
		if span, ok := b.at(p); ok {
			z = max(z, span[1])
		}
	}
	return z
}

// gap is free air above a place.
type gap struct {
	plane.Span
	outside bool
}

// leaks names the rooms that air from outside gets into. There is none below ground. With above, only rooms below these
// rings count, and what lies between such a room and the roof above it.
func leaks(g *geometry.Geometry, bodies []body, ground func(plane.P2) float64, above []plane.Ring) (result []string) {
	const step, slit, top = 80.0, 20.0, 1e6
	low, high := plane.P2{math.Inf(1), math.Inf(1)}, plane.P2{math.Inf(-1), math.Inf(-1)}
	for _, b := range bodies {
		low, high = plane.P2{min(low[0], b.from[0]), min(low[1], b.from[1])}, plane.P2{max(high[0], b.to[0]), max(high[1], b.to[1])}
	}
	bottom := math.Inf(1)
	for _, s := range g.Storeys {
		bottom = min(bottom, *s.Elevation.Value)
	}
	rooms := spaces(g)
	air := func(p plane.P2) (free []gap) {
		taken := []plane.Span{{math.Inf(-1), max(bottom, ground(p))}}
		for _, b := range bodies {
			if span, ok := b.closeTo(p); ok {
				taken = append(taken, span)
			}
		}
		for _, r := range rooms { // floors and level ceilings are closed, whatever lies between the storeys
			if r.Polygon.Contains(p) {
				z := r.floor.Z(p)
				taken = append(taken, plane.Span{z - 1, z})
				if r.Ceiling.Kind != "roof" {
					z = r.ceiling.Z(p)
					taken = append(taken, plane.Span{z, z + 1})
				}
			}
		}
		slices.SortFunc(taken, func(a, b plane.Span) int { return cmp.Compare(a[0], b[0]) })
		z := taken[0][1]
		for _, span := range append(taken[1:], plane.Span{top, top}) {
			if span[0] > z {
				free = append(free, gap{Span: plane.Span{z, span[0]}})
			}
			z = max(z, span[1])
		}
		return free
	}
	nx, ny := int((high[0]-low[0])/step)+4, int((high[1]-low[1])/step)+4
	at := func(i int) plane.P2 { // never on the edge of anything that lies on whole centimetres
		return plane.P2{low[0] + (float64(i%nx)-1.034)*step, low[1] + (float64(i/nx)-1.047)*step}
	}
	columns := make([][]gap, nx*ny)
	for i := range columns {
		columns[i] = air(at(i))
	}
	common := func(a, b plane.Span) plane.Span { return plane.Span{max(a[0], b[0]), min(a[1], b[1])} }
	// passes looks closer at the way from one place to the next. A piece at the edge of a roof is only 40 mm thick, and at a
	// narrow way two sloping roofs may meet.
	passes := func(p, q plane.P2, way plane.Span) bool {
		parts := 8.0
		if way[1]-way[0] > 3*step {
			parts = 3
		}
		for k := 1.0; k < parts; k++ {
			widest := plane.Span{}
			for _, g := range air(p.Add(k/parts, q.Sub(p))) {
				if c := common(way, g.Span); c[1]-c[0] > widest[1]-widest[0] {
					widest = c
				}
			}
			if widest[1]-widest[0] < slit {
				return false
			}
		}
		return true
	}
	var next [][2]int // column and gap
	enter := func(from, to int, span plane.Span) {
		for k := range columns[to] {
			c := &columns[to][k]
			if way := common(c.Span, span); !c.outside && way[1]-way[0] > slit && passes(at(from), at(to), way) {
				c.outside = true
				next = append(next, [2]int{to, k})
			}
		}
	}
	enter(0, 0, plane.Span{math.Inf(-1), top})
	found := map[string]bool{}
	for len(next) > 0 {
		i, k := next[len(next)-1][0], next[len(next)-1][1]
		next = next[:len(next)-1]
		p, span := at(i), columns[i][k].Span
		in := false
		for _, r := range rooms {
			if !r.Polygon.Contains(p) || above != nil && !slices.ContainsFunc(above, func(x plane.Ring) bool { return x.Contains(p) }) {
				continue
			}
			from, to := max(span[0], r.floor.Z(p)), min(span[1], r.ceiling.Z(p))
			if above != nil && r.Storey == "s-attic" && r.Ceiling.Kind != "roof" && span[1] < top { // the room ends below the dormer, which is closed all the same
				from, to = max(span[0], ground(p)), span[1]
			}
			if to-from > slit {
				in = true
				if !found[r.ID] {
					found[r.ID] = true
					result = append(result, fmt.Sprintf("%s is open to the outside at x %.0f, y %.0f, z %.0f", r.ID, p[0], p[1], from))
				}
			}
		}
		if in {
			continue
		}
		x, y := i%nx, i/nx
		for _, to := range [][2]int{{x - 1, y}, {x + 1, y}, {x, y - 1}, {x, y + 1}} {
			if to[0] >= 0 && to[0] < nx && to[1] >= 0 && to[1] < ny {
				enter(i, to[1]*nx+to[0], span)
			}
		}
	}
	slices.Sort(result)
	return result
}

// RoomsEmpty looks for walls, slabs and pieces of a roof in the middle of a room. Pieces at the edge of a dormer are its
// sides, where it has no walls.
func RoomsEmpty(_ Design, g *geometry.Geometry) (result []string) {
	const step = 150.0
	all := bodies(g, kinds{walls: true, cheeks: true, slabs: true})
	var edge plane.Ring
	var parts []plane.Shape
	under := slices.DeleteFunc(bodies(g, kinds{roofs: true}), func(b body) bool { return !strings.HasPrefix(b.id, "roof e-dormer") })
	kit := plane.NewKit(context.Background())
	for _, r := range g.Roofs {
		if strings.HasPrefix(r.ID, "e-dormer") {
			for _, p := range r.Planes {
				parts = append(parts, plane.Polygon(plane.PlanRing(p.Ring)))
			}
		}
	}
	if parts != nil {
		edge = kit.Union(parts...).Outline()
	}
	// a side of a higher part of a dormer ends at the lower part beside it
	above := func(b body, p plane.P2) bool {
		return slices.ContainsFunc(under, func(o body) bool {
			_, away := o.ring.Nearest(p)
			return !strings.HasPrefix(o.id, "roof "+strings.TrimPrefix(b.id, "piece below the edge of ")+"/") && (away < 150 || o.ring.Contains(p)) && b.low.Z(p) > o.low.Z(p)-10
		})
	}
	for _, r := range spaces(g) {
		low, high := r.Polygon.Bounds()
		found := map[string]bool{}
		for y := low[1] + step/3; y < high[1]; y += step {
			for x := low[0] + step/3; x < high[0]; x += step {
				p := plane.P2{x, y}
				if !r.Polygon.Contains(p) {
					continue
				}
				if _, away := r.Polygon.Nearest(p); away < 20 {
					continue
				}
				side := false
				if edge != nil {
					_, away := edge.Nearest(p)
					side = away < 150
				}
				for _, b := range all {
					if piece(b) && (side || above(b, p)) {
						continue
					}
					if span, ok := b.at(p); ok && !found[b.id] && min(span[1], r.ceiling.Z(p))-max(span[0], r.floor.Z(p)) > 50 {
						found[b.id] = true
						result = append(result, fmt.Sprintf("%s stands in %s at x %.0f, y %.0f", b.id, r.ID, x, y))
					}
				}
			}
		}
	}
	return result
}

// NothingTwice looks for two solids in the same place. Some are meant to be: a roof is not cut out below its dormer, a
// slab reaches over the inner walls of the storey below, and pieces below the edge of a roof reach into the one below and
// into those of another roof. A ceiling has one part over each place too.
func NothingTwice(d Design, g *geometry.Geometry) (result []string) {
	for _, view := range (kinds{walls: true, cheeks: true, roofs: d.Dormer == ""}).plans(d) {
		result = add(result, twice(bodies(g, view)), view)
	}
	kit := plane.NewKit(context.Background())
	for _, r := range g.Rooms {
		for i, a := range r.Ceiling.Facets {
			for _, b := range r.Ceiling.Facets[:i] {
				both := kit.Intersection(plane.Polygon(plane.PlanRing(a)), plane.Polygon(plane.PlanRing(b)))
				if area := both.Area() / 1e6; area > 0.01 {
					at := both.Outline()[0]
					result = append(result, fmt.Sprintf("ceiling of %s has two parts one above the other, %.2f m² near x %.0f, y %.0f", r.ID, area, at[0], at[1]))
				}
			}
		}
	}
	return result
}

func twice(all []body) (result []string) {
	const step = 80.0
	all = slices.DeleteFunc(all, func(b body) bool {
		return strings.HasPrefix(b.id, "roof e-low") || strings.HasPrefix(b.id, "roof e-lean") || strings.HasPrefix(b.id, "roof e-over")
	})
	for i, a := range all {
		for _, b := range all[i+1:] {
			if piece(a) && (piece(b) && a.id != b.id || strings.HasPrefix(b.id, "roof")) || piece(b) && strings.HasPrefix(a.id, "roof") {
				continue
			}
			from, to := plane.P2{max(a.from[0], b.from[0]), max(a.from[1], b.from[1])}, plane.P2{min(a.to[0], b.to[0]), min(a.to[1], b.to[1])}
			litres, where := 0.0, plane.P3{}
			for y := from[1] + step/3; y < to[1]; y += step {
				for x := from[0] + step/4; x < to[0]; x += step { // not a quarter for both, or places lie on the edge of a hip
					p := plane.P2{x, y}
					s, ok := a.at(p)
					t, also := b.at(p)
					if z := max(s[0], t[0]); ok && also && min(s[1], t[1])-z > 10 {
						litres += (min(s[1], t[1]) - z) * step * step / 1e6
						where = p.At(z)
					}
				}
			}
			if litres > 2 {
				result = append(result, fmt.Sprintf("%s and %s share %.0f litres near x %.0f, y %.0f, z %.0f", a.id, b.id, litres, where[0], where[1], where[2]))
			}
		}
	}
	return result
}

// WindowsFree looks straight through every window, from 300 mm in the room to 800 mm outside. One in a wall that has been
// removed is gone with it.
func WindowsFree(d Design, g *geometry.Geometry) (result []string) {
	for _, view := range (kinds{walls: true, cheeks: true}).plans(d) {
		result = add(result, inWindows(g, view), view)
	}
	return result
}

func inWindows(g *geometry.Geometry, view kinds) (result []string) {
	all := bodies(g, view)
	gone := map[string]bool{}
	for _, w := range g.Walls {
		gone[w.ID] = !view.here(w.State)
	}
	for _, o := range g.Openings {
		if gone[o.Wall] {
			continue
		}
		seen := map[string]bool{}
		in, out := o.QuadInside, o.QuadOutside
		through := plane.Unit(plane.Mid(in[0].Plan(), in[1].Plan()), plane.Mid(out[0].Plan(), out[1].Plan()))
		for _, along := range []float64{0.1, 0.5, 0.9} {
			p := in[0].Plan().Add(along, in[1].Plan().Sub(in[0].Plan())).Add(-300, through)
			q := out[0].Plan().Add(along, out[1].Plan().Sub(out[0].Plan())).Add(800, through)
			for _, b := range all {
				for _, span := range (plane.Area{b.ring}).Covered(p, q) {
					middle := p.Add((span[0]+span[1])/2, q.Sub(p))
					for _, up := range []float64{0.1, 0.5, 0.9} {
						z := in[0][2] + up*(in[3][2]-in[0][2])
						if !seen[b.id] && b.low.Z(middle) < z && z < b.high.Z(middle) {
							seen[b.id] = true
							result = append(result, fmt.Sprintf("%s stands in %s at x %.0f, y %.0f, z %.0f", b.id, o.ID, middle[0], middle[1], z))
						}
					}
				}
			}
		}
	}
	return result
}

// NoSheets looks for pieces of a roof a few millimetres thick, which nobody could build. A narrow part of a longer piece is
// none, nor one at a wall that is no longer than a piece is thick: there an edge only just comes out of that wall. Also with a planned roof that cuts through the house.
func NoSheets(_ Design, g *geometry.Geometry) (result []string) {
	kit := plane.NewKit(context.Background())
	seen := map[string]bool{}
	for _, planned := range []bool{false, true} {
		var shapes, walls []plane.Shape
		pieces := bodies(g, kinds{cheeks: true, planned: planned})
		for _, x := range bodies(g, kinds{walls: true, planned: planned}) {
			walls = append(walls, plane.Polygon(x.ring))
		}
		for _, x := range pieces {
			shapes = append(shapes, plane.Polygon(x.ring))
		}
		for i, x := range pieces {
			thin := func(s plane.Shape) bool { return kit.Offset(s, -4).Empty() }
			if seen[x.id] || !thin(shapes[i]) || slices.ContainsFunc(shapes, func(s plane.Shape) bool { return !thin(s) && s.Near(shapes[i], 1) }) {
				continue
			}
			if plane.Dist(x.from, x.to) < 110 && slices.ContainsFunc(walls, func(s plane.Shape) bool { return s.Near(shapes[i], 1) }) {
				continue
			}
			seen[x.id] = true
			result = append(result, fmt.Sprintf("%s is a sheet at x %.0f, y %.0f", x.id, x.ring[0][0], x.ring[0][1]))
		}
	}
	return result
}

// WallsAlone looks at every outer wall that is there for a second one in front of it. A roof is closed at its edge only
// where no wall is.
func WallsAlone(d Design, g *geometry.Geometry) (result []string) {
	for _, view := range (kinds{}).plans(d) {
		result = add(result, before(g, view), view)
	}
	return slices.DeleteFunc(result, func(line string) bool {
		// beside a dormer without one of its side walls, the way from its edge to the end of its front is closed
		of, found := strings.CutPrefix(line, "piece below the edge of e-dormer stands in front of wall w-attic-")
		return found && d.DormerSetback < d.Setback && (d.Walls["w-attic-2"] != "" && strings.ContainsAny(of[:1], "13") ||
			d.Walls["w-attic-4"] != "" && strings.ContainsAny(of[:1], "35"))
	})
}

func before(g *geometry.Geometry, view kinds) (result []string) {
	walls, pieces := bodies(g, kinds{walls: true, planned: view.planned}), bodies(g, kinds{cheeks: true, planned: view.planned})
	roofs := bodies(g, kinds{roofs: true, planned: view.planned})
	for _, s := range g.Storeys {
		for i, a := range s.Outline {
			b := s.Outline[(i+1)%len(s.Outline)]
			out := plane.Left(plane.Unit(b, a))
			for _, along := range []float64{0.2, 0.35, 0.5, 0.65, 0.8} {
				p := a.Add(along, b.Sub(a))
				for _, w := range walls {
					stands, ok := w.at(p.Add(-60, out))
					if !ok {
						continue
					}
					for before := 20.0; before < 1500; before += 40 {
						at := p.Add(before, out)
						for _, x := range pieces {
							span, ok := x.at(at)
							if !ok {
								continue
							}
							for _, r := range roofs { // the foot of a piece lies in the roof below it, where nobody sees it
								if in, ok := r.at(at); ok && in[0] <= span[0]+1 {
									span[0] = max(span[0], in[1])
								}
							}
							if min(stands[1], span[1])-max(stands[0], span[0]) > 100 {
								line := fmt.Sprintf("%s stands in front of %s", x.id, w.id)
								if !slices.ContainsFunc(result, func(r string) bool { return strings.HasPrefix(r, line) }) {
									result = append(result, fmt.Sprintf("%s at x %.0f, y %.0f, z %.0f", line, at[0], at[1], max(stands[0], span[0])))
								}
							}
						}
					}
				}
			}
		}
	}
	return result
}

// WallsWhole looks for holes in the plan: between the outline of a storey and its rooms there is wall everywhere, also at
// the corners, up to the ceiling, and in the outer walls of full storeys up to the next floor or the roof. Storeys with a
// wall that is missing are not looked at.
func WallsWhole(d Design, g *geometry.Geometry) (result []string) {
	const step = 100.0
	all, roofs := bodies(g, kinds{walls: true}), bodies(g, kinds{roofs: true})
	for i, s := range g.Storeys {
		if !d.whole(s.ID[len("s-"):]) {
			continue
		}
		floor := *s.Elevation.Value
		window := floor + head + 300 // above a window there is wall too
		var walls []body             // those that reach this storey
		for _, w := range all {
			if slices.ContainsFunc(w.ring, func(p plane.P2) bool { return w.high.Z(p) > floor && w.low.Z(p) < window }) {
				walls = append(walls, w)
			}
		}
		rooms := slices.DeleteFunc(slices.Clone(g.Rooms), func(r *geometry.Room) bool { return r.Storey != s.ID })
		low, high := s.Outline.Bounds()
		holes, short := 0, 0
		var hole, end plane.P2
		for y := low[1] + step/3; y < high[1]; y += step {
			for x := low[0] + step/4; x < high[0]; x += step {
				p := plane.P2{x, y}
				if !s.Outline.Contains(p) || slices.ContainsFunc(rooms, func(r *geometry.Room) bool { return r.Polygon.Contains(p) }) {
					continue
				}
				top := math.Inf(-1)
				for _, w := range walls {
					if span, ok := w.at(p); ok && span[1] > floor && span[0] < window {
						top = max(top, span[1])
					}
				}
				if math.IsInf(top, -1) {
					holes, hole = holes+1, p
				} else if i < d.Storeys && top < d.wallTop(s, roofs, floor, p)-5 {
					short, end = short+1, p
				}
			}
		}
		if holes > 2 { // a point may lie on the edge between two parts
			result = append(result, fmt.Sprintf("no wall at %d places of %s, the last one at x %.0f, y %.0f", holes, s.ID, hole[0], hole[1]))
		}
		if short > 2 {
			result = append(result, fmt.Sprintf("a wall too low at %d places of %s, the last one at x %.0f, y %.0f", short, s.ID, end[0], end[1]))
		}
	}
	return result
}

// wallTop is how high a wall of a full storey has to reach at a place.
func (d Design) wallTop(s *geometry.Storey, roofs []body, floor float64, p plane.P2) float64 {
	ceiling := floor + float64(d.Height-300)
	if _, away := s.Outline.Nearest(p); away > float64(d.Wall-10) {
		return ceiling // between two rooms
	}
	top := floor + float64(d.Height)
	for _, r := range roofs {
		if span, ok := r.at(p); ok && span[0] > ceiling {
			top = min(top, span[0])
		}
	}
	return top
}

// AsWithout compares a house with the same one without a roof that must not change it: one that leans against a wall or
// ends inside it, one that is only planned or gone, and one that nobody has cut out where a storey stands in it.
func AsWithout(d Design, g *geometry.Geometry) (result []string) {
	bare := d.Without()
	if reflect.DeepEqual(bare, d) {
		return nil
	}
	files, err := bare.Files()
	if err != nil {
		return []string{err.Error()}
	}
	r, err := compute(files)
	if err != nil {
		return []string{"without it, the house does not open: " + err.Error()}
	}
	// a lean-to that is there has something to close where the wall above it is too low
	pieces := d.LeanState != "" || d.Over != "" || len(d.Walls) == 0
	// so has the face of a wall that lies a few mm in front of the eaves, because its windows were measured there
	sheets := d.LeanState != "" || d.Over != "" || d.Jambs == 0
	is, was := amounts(g, pieces, sheets), amounts(r.Geometry, pieces, sheets)
	for _, name := range slices.Sorted(maps.Keys(is)) {
		if math.Abs(is[name]-was[name]) > 0.005 {
			result = append(result, fmt.Sprintf("%s has %.3f m³, without the other roof %.3f", name, is[name], was[name]))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(was)) {
		if _, there := is[name]; !there {
			result = append(result, name+" is there only without the other roof")
		}
	}
	return result
}

// amounts are the volumes of the walls that stand, of the pieces of each roof that is there and of the air below each ceiling.
// sheets: with parts of walls thinner than 20 mm.
func amounts(g *geometry.Geometry, pieces, sheets bool) map[string]float64 {
	result := map[string]float64{}
	below := func(ring []plane.P3) float64 {
		at := plane.PlanRing(ring)
		c, _ := plane.Polygon(at).Centroid()
		return math.Abs(at.DoubleArea()) / 2 * plane.Fit(ring).Z(c) / 1e9
	}
	kit := plane.NewKit(context.Background())
	solids := func(name string, all []geometry.Solid) {
		for _, s := range all {
			if !sheets && kit.Offset(plane.Polygon(plane.PlanRing(s.Bottom)), -10).Empty() {
				continue
			}
			result[name] += below(s.Top) - below(s.Bottom)
		}
	}
	for _, w := range g.Walls {
		if stands(w.State) {
			result["wall "+w.ID] = 0
			solids("wall "+w.ID, w.Solids)
		}
	}
	for _, r := range g.Roofs {
		if pieces && stands(r.State) {
			solids("pieces of "+r.ID, r.Cheeks)
		}
	}
	for _, r := range g.Rooms {
		for _, f := range r.Ceiling.Facets {
			result["ceiling of "+r.ID] += below(f)
		}
	}
	return result
}

// compute derives the geometry of files, with versions of the program from before this package too.
func compute(files map[string][]byte) (*geometry.Result, error) {
	b, err := building.Load(context.Background(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		return nil, err
	}
	r, err := geometry.Derive(context.Background(), b, geometry.Options{})
	if err != nil {
		return nil, err
	}
	if defects := reflect.ValueOf(r).Elem().FieldByName("Defects"); defects.IsValid() && defects.Len() > 0 {
		return nil, fmt.Errorf("a panic cost a part of the building: %v", defects.Index(0))
	}
	return r, nil
}

// MeasuresKept compares the result with what the house was made from: areas, outlines, windows and heights.
func MeasuresKept(d Design, g *geometry.Geometry) (result []string) {
	compare := func(what string, got *float64, want, tolerance float64) {
		if got == nil {
			result = append(result, what+" is not known")
		} else if math.Abs(*got-want) > tolerance {
			result = append(result, fmt.Sprintf("%s is %.3f, it was made with %.3f", what, *got, want))
		}
	}
	exact := 0.003 // m²
	if d.Jambs != 0 {
		exact = float64(d.Width) * 6 / 1e6 // measurements that disagree move the front by some millimetres
	}
	rooms := map[string]float64{}
	for i, s := range g.Storeys {
		name := s.ID[len("s-"):]
		outer, inner := d.outlines(name)
		area := s.Outline.SquareMetres()
		compare("the area of "+s.ID, &area, outer.SquareMetres(), exact)
		if len(s.Outline) != len(outer) {
			result = append(result, fmt.Sprintf("the outline of %s has %d corners instead of %d", s.ID, len(s.Outline), len(outer)))
		}
		compare("the height of "+s.ID, s.Elevation.Value, float64(i*d.Height), 1)
		for k, r := range inner {
			rooms[fmt.Sprintf("r-%s-%c", name, 'a'+k)] = r.SquareMetres()
		}
	}
	if len(rooms) != len(g.Rooms) {
		result = append(result, fmt.Sprintf("there are %d rooms instead of %d", len(g.Rooms), len(rooms)))
	}
	for _, r := range g.Rooms {
		area := r.Polygon.SquareMetres()
		compare("the area of "+r.ID, &area, rooms[r.ID], exact)
		if r.Ceiling.Kind != "roof" {
			height := d.Height - 300
			if d.Low && r.Storey == "s-attic" {
				height = d.Knee - 100
			}
			compare("the clear height of "+r.ID, &r.ClearHeight.Min, float64(height), 1)
		}
	}
	for _, o := range g.Openings {
		compare("the width of "+o.ID, o.Width.Value, float64(d.Window), 1)
		compare("the height of "+o.ID, o.Height.Value, float64(head-d.sill(strings.HasPrefix(o.ID, "op-attic"))), 1)
	}
	return result
}

// PanelsOnTheRoof looks that solar panels lie on their side of the roof, beside each other and not below a dormer.
func PanelsOnTheRoof(d Design, g *geometry.Geometry) (result []string) {
	for _, f := range g.Solar {
		var on plane.Ring
		var dormer []plane.Ring
		for _, r := range g.Roofs {
			for _, p := range r.Planes {
				if ring := plane.PlanRing(p.Ring); r.ID == f.Roof && p.ID == f.Plane {
					on = ring
				} else if strings.HasPrefix(r.ID, "e-dormer") {
					dormer = append(dormer, ring)
				}
			}
		}
		kit := plane.NewKit(context.Background())
		shared := func(a, b plane.Ring) bool { return kit.Intersection(plane.Polygon(a), plane.Polygon(b)).Area() > 100 }
		for i, p := range f.Panels {
			ring := plane.PlanRing(p.Solid.Bottom)
			name := fmt.Sprintf("panel %d/%d of %s", p.Row, p.Column, f.ID)
			if slices.ContainsFunc(ring, func(q plane.P2) bool { return !on.Contains(q) }) {
				result = append(result, name+" sticks out of the roof")
			}
			if slices.ContainsFunc(dormer, func(x plane.Ring) bool { return shared(ring, x) }) {
				result = append(result, name+" lies below the dormer")
			}
			for _, other := range f.Panels[:i] {
				if shared(ring, plane.PlanRing(other.Solid.Bottom)) {
					result = append(result, fmt.Sprintf("%s lies on panel %d/%d", name, other.Row, other.Column))
				}
			}
		}
	}
	return result
}
