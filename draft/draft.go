// Package draft makes rooms, walls and openings from the dimension chains of a construction drawing.
//
// A drawing is typed in as one YAML sheet: chains with named marks, rooms by their marks, the wall thicknesses that
// occur and openings by their marks. Nothing is guessed: a wall is only built where the distance between two rooms is
// one of the given thicknesses, everything else is reported.
package draft

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/schema"
)

const (
	drawnBy  = "core.drawing" // property that marks what a drawing has written
	facing   = 1000.0         // mm; sides further apart are not reported as a missing wall
	maxSheet = 1 << 20
	maxRooms = 500
	maxSides = 200
	maxItems = 2000
)

var (
	types     = map[string]string{"door": "core:door", "window": "core:window", "passage": "core:passage"}
	placeText = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_.]*)(?:([+-])([0-9]+(?:\.[0-9]+)?))?$`)
	notSlug   = regexp.MustCompile(`[^a-z0-9]+`)
)

// Result is what was written, and what the drawing leaves open.
type Result struct {
	Files    []string
	Rooms    []string
	Walls    []string
	Openings []string
	// Questions are the ids of the rows that hold those of the sheet.
	Questions []string
	Remarks   []i18n.Text
}

// ring is a room or the outline of a storey, counter-clockwise, as drawn and with finished surfaces.
type ring struct {
	id       string
	points   []string
	drawn    plane.Ring
	finished plane.Ring
	skin     []float64 // per side: from the drawn to the finished surface
	boundary []string  // with jambs
	ways     [][2]way  // of the corners as drawn, in x and y
	told     bool      // a size of it was stated by somebody
}

func (r *ring) side(i int) (plane.P2, plane.P2) { return r.drawn[i], r.drawn[(i+1)%len(r.drawn)] }

// compass names the side as seen on the sheet, north being +y.
func (r *ring) compass(i int) string {
	a, b := r.side(i)
	u := plane.Unit(a, b)
	switch [2]float64{math.Round(u[1]), math.Round(-u[0])} {
	case [2]float64{0, -1}:
		return "south"
	case [2]float64{1, 0}:
		return "east"
	case [2]float64{0, 1}:
		return "north"
	case [2]float64{-1, 0}:
		return "west"
	}
	return "sloping"
}

func (r *ring) edge(i int) []string { return []string{r.points[i], r.points[(i+1)%len(r.points)]} }

type wall struct {
	id      string
	kind    *wallKind
	a, b    *ring
	i, j    int
	outside bool
	span    [2]float64 // overlap, as shares of side i of a
	gap     float64    // between the sides as drawn
}

// side returns the ring of the wall that belongs to a room, and its side.
func (w *wall) side(room string) (*ring, int) {
	if w.a.id == room {
		return w.a, w.i
	}
	return w.b, w.j
}

type located struct {
	storey string
	ring   *ring
}

type drafter struct {
	*plane.Kit
	b     *building.Building
	spec  *sheet
	where string

	raw      bool
	marks    map[string]map[string]float64 // axis -> mark -> coordinate
	ways     map[[2]string]way             // (axis, mark) -> the stated values between it and the zero
	atMark   map[[2]string]string          // (axis, mark) -> a point that lies there
	rows     []*canon.Node
	remarks  []i18n.Text
	problems fault.List
	rooms    map[string]located
	walls    map[string][]*wall
	points   map[string][]*canon.Node
	placed   map[string]plane.P2
	order    []*storey
	drafted  map[string]*storeyNodes
	stands   standing
	whole    bool      // the heights of the sheet count from one storey to the next
	lone     []*storey // those that got their height from the one where heights start
	bare     bool      // leaves out new floor build-ups, because they would move a storey

	// what cannot be judged because of a mistake that is named already
	vague    map[string]bool // axes on which marks are missing
	unread   map[string]bool // rooms and storeys, by id
	nameless bool            // a room without a readable id was left out
	loose    bool            // the kinds of walls or the sizes are not all known
}

type storeyNodes struct{ outline, points, rooms, walls, openings []*canon.Node }

func (d *drafter) fail(place, format string, args ...any) {
	if len(d.problems) < 100 {
		d.problems = append(d.problems, fault.New(fault.Geometry, d.where+" ("+place+")", format, args...))
	}
}

func (d *drafter) remark(format string, args ...any) {
	d.remarks = append(d.remarks, i18n.M(format, args...))
}

func number(v float64) string { return canon.FormatNumber(plane.R1(v) + 0) }

func (d *drafter) chains() {
	for n, c := range d.spec.Chains {
		place := "chain " + strconv.Itoa(n+1) + " (" + c.Axis + ")"
		known := d.marks[c.Axis]
		if len(c.Marks) != len(c.Values)+1 {
			d.fail(place, "%d dimensions need %d marks, there are %d", len(c.Values), len(c.Values)+1, len(c.Marks))
			d.vague[c.Axis] = true
			continue
		}
		at, ways := make([]float64, 1, len(c.Marks)), make([]way, 1, len(c.Marks))
		stated := d.statedIn(place, c)
		for k, v := range c.Values {
			at = append(at, at[k]+v)
			ways = append(ways, ways[k])
			if stated[k] {
				ways[k+1] ^= wayOver(n, k)
			}
		}
		shift, shared, from := c.From, false, way(0)
		for k, m := range c.Marks {
			if m != nil {
				if v, ok := known[*m]; ok {
					shift, shared, from = v-at[k], true, d.ways[[2]string{c.Axis, *m}]^ways[k]
					break
				}
			}
		}
		if !shared && len(known) > 0 {
			if !d.vague[c.Axis] {
				d.fail(place, "shares no mark with the chains of this axis above it")
			}
			d.vague[c.Axis] = true
			continue
		}
		for k, m := range c.Marks {
			if m == nil {
				continue
			}
			v := at[k] + shift
			if before, ok := known[*m]; !ok {
				known[*m] = v
				d.ways[[2]string{c.Axis, *m}] = from ^ ways[k]
			} else if math.Abs(before-v) > 0.5 {
				d.remark("chain %d: %s lies at %s mm, an earlier chain puts it at %s mm; the earlier one is used",
					n+1, *m, number(v), number(before))
			}
		}
	}
}

// coordinate returns the place on an axis; false when no chain has the mark.
func (d *drafter) coordinate(axis string, p place, where string) (float64, bool) {
	if p.text == "" {
		return p.number, true
	}
	m := placeText.FindStringSubmatch(p.text)
	if m != nil {
		if at, ok := d.marks[axis][m[1]]; ok {
			offset, _ := strconv.ParseFloat(m[3], 64) // empty means zero
			if m[2] == "-" {
				offset = -offset
			}
			return at + offset, true
		}
	}
	if !d.vague[axis] {
		d.fail(where, "%s is no mark of a chain along %s", p.text, axis)
	}
	return 0, false
}

// marked reports whether any chain has the mark of a place.
func (d *drafter) marked(p place) bool {
	m := placeText.FindStringSubmatch(p.text)
	if p.text == "" || m == nil {
		return p.text == ""
	}
	_, x := d.marks["x"][m[1]]
	_, y := d.marks["y"][m[1]]
	return x || y
}

var axes = [2]string{"x", "y"}

func (d *drafter) ring(id, prefix string, o outline, where string) *ring {
	corners := o.Corners
	if o.Box != nil {
		x0, y0, x1, y1 := o.Box[0], o.Box[1], o.Box[2], o.Box[3]
		corners = [][2]place{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	}
	if len(corners) > maxSides {
		d.fail(where, "more than %d corners", maxSides)
		return nil
	}
	corners = slices.Clone(corners)
	known := true
	named := map[string]bool{} // the marks of a box are used twice, but named once
	pts := make(plane.Ring, len(corners))
	for i, c := range corners {
		for k, axis := range axes {
			if key := axis + " " + c[k].text; !named[key] {
				at, ok := d.coordinate(axis, c[k], id)
				pts[i][k], known = at, known && ok
				named[key] = c[k].text != "" && !ok
			}
		}
	}
	if !known {
		return nil
	}
	short := false
	for i, p := range pts {
		short = short || plane.Dist(p, pts[(i+1)%len(pts)]) < 1
	}
	if short || pts.Crossing() || math.Abs(pts.DoubleArea()) < 1 {
		d.fail(id, "the corners do not make a room")
		return nil
	}
	if pts.DoubleArea() < 0 {
		slices.Reverse(pts)
		slices.Reverse(corners)
	}
	r := &ring{id: id, drawn: pts, points: make([]string, len(pts)), ways: make([][2]way, len(pts))}
	for n := range pts {
		for k, axis := range axes {
			r.ways[n][k] = d.wayTo(axis, corners[n][k])
			r.told = r.told || r.ways[n][k] != r.ways[0][k]
		}
	}
	for n := range pts {
		r.points[n] = "p-" + prefix + strconv.Itoa(n+1)
	}
	for n, p := range r.points {
		for k, axis := range axes {
			if name := corners[n][k].text; name != "" {
				if _, mark := d.marks[axis][name]; mark {
					if _, taken := d.atMark[[2]string{axis, name}]; !taken {
						d.atMark[[2]string{axis, name}] = p
					}
				}
			}
		}
	}
	return r
}

// build goes on after a mistake as far as what follows can be judged without what is wrong, so that all mistakes of a
// sheet are named together. Whether there were any is in d.problems.
func (d *drafter) build() error {
	d.chains()
	d.checkStated()
	outlines := map[string]*ring{}
	count := 0
	storeys, openings := map[string]bool{}, map[string]bool{}
	for _, s := range d.order {
		id := "s-" + s.ID
		if storeys[id] {
			d.fail(id, "a storey is listed twice")
			d.unread[id], d.nameless = true, true
			continue
		}
		storeys[id] = true
		for _, o := range s.Openings {
			if openings[o.ID] {
				d.fail("op-"+o.ID, "an opening is listed twice")
			}
			openings[o.ID] = true
		}
		if s.Outline != nil {
			if outlines[id] = d.ring(id, s.ID+"-x", *s.Outline, id); outlines[id] == nil {
				d.unread[id] = true
			}
		}
		for _, r := range s.Rooms {
			if count++; count > maxRooms {
				return fault.New(fault.Limit, d.where, "more than %d rooms", maxRooms)
			}
			if _, twice := d.rooms["r-"+r.ID]; twice {
				d.fail("r-"+r.ID, "a room is listed twice")
				d.unread[id] = true
				continue
			}
			made := d.ring("r-"+r.ID, r.ID+"-", r.outline, "r-"+r.ID)
			if made == nil {
				d.unread[id], d.unread["r-"+r.ID] = true, true
				continue
			}
			d.rooms[made.id] = located{id, made}
		}
	}
	for _, s := range d.order {
		id := "s-" + s.ID
		var rings []*ring
		for _, r := range s.Rooms {
			if at := d.rooms["r-"+r.ID]; at.ring != nil && at.storey == id && !slices.Contains(rings, at.ring) {
				rings = append(rings, at.ring)
			}
		}
		if d.overlaps(rings) || d.loose {
			d.unread[id] = true
		}
		if d.unread[id] { // a room too few or in the wrong place changes which walls there are
			continue
		}
		d.walls[id] = d.findWalls(rings, outlines[id])
		d.finish(rings, outlines[id], d.walls[id])
	}
	if err := d.Err(); err != nil {
		return err
	}
	d.levels()
	for _, s := range d.order {
		switch {
		case d.unread["s-"+s.ID]:
			for i := range s.Openings[:min(len(s.Openings), maxItems)] {
				d.sides("s-"+s.ID, &s.Openings[i])
			}
		case len(s.Rooms) > 0:
			d.storey(s, outlines["s-"+s.ID])
			d.toldWalls("s-" + s.ID)
		}
	}
	if err := d.Err(); err != nil || len(d.problems) > 0 {
		return err
	}
	for _, c := range d.spec.Chains {
		points := list()
		for _, m := range c.Marks {
			node := &canon.Node{Kind: canon.Null}
			if m != nil {
				if p, ok := d.atMark[[2]string{c.Axis, *m}]; ok {
					node = canon.NewString(p)
				}
			}
			points.Items = append(points.Items, node)
		}
		row := object("kind", "chain", "axis", c.Axis, "points", points, "values", c.Values)
		if c.Total != nil {
			row.Set("total", canon.NewNumber(*c.Total))
		}
		if d.raw {
			row.Set("reference", canon.NewString("structural"))
		}
		d.sayWho(row, c)
		d.rows = append(d.rows, row)
	}
	d.toldThicknesses()
	for _, question := range d.spec.Questions {
		d.rows = append(d.rows, object("kind", "note", "note", question, "question", true))
	}
	return nil
}

func (d *drafter) overlaps(rings []*ring) (found bool) {
	for n, a := range rings {
		for _, b := range rings[n+1:] {
			if d.Intersection(plane.Polygon(a.drawn), plane.Polygon(b.drawn)).Area() > 1e4 {
				d.fail(a.id, "%s and %s overlap", a.id, b.id)
				found = true
			}
		}
	}
	return found
}

func (d *drafter) findWalls(rings []*ring, outline *ring) []*wall {
	tolerance := 5.0
	if d.spec.Tolerance != nil {
		tolerance = *d.spec.Tolerance
	}
	type pair struct {
		a, b    *ring
		outside bool
	}
	var pairs []pair
	for n, a := range rings {
		for _, b := range rings[n+1:] {
			pairs = append(pairs, pair{a, b, false})
		}
	}
	if outline != nil {
		for _, a := range rings {
			pairs = append(pairs, pair{a, outline, true})
		}
	}
	shapes := map[*ring]plane.Shape{}
	bare := map[*ring]map[int]bool{}
	for _, r := range rings {
		shapes[r], bare[r] = plane.Polygon(r.drawn), map[int]bool{}
		for i := range r.points {
			bare[r][i] = true
		}
	}
	var found []*wall
	used := map[string]int{}
	for _, p := range pairs {
		low, high := p.b.drawn.Bounds()
		from, to := p.a.drawn.Bounds()
		if !p.outside && (low[0] > to[0]+facing || low[1] > to[1]+facing || high[0] < from[0]-facing || high[1] < from[1]-facing) {
			continue // too far apart to share a wall
		}
		direction := -1.0
		if p.outside {
			direction = 1
		}
		for i := range p.a.points {
			if d.Err() != nil {
				return found
			}
			for j := range p.b.points {
				a0, a1 := p.a.side(i)
				b0, b1 := p.b.side(j)
				gap, span, strip, ok := plane.Facing(a0, a1, b0, b1, direction)
				if !ok || gap > facing {
					continue
				}
				band := plane.Polygon(strip)
				blocked := slices.ContainsFunc(rings, func(r *ring) bool {
					return d.Intersection(band, shapes[r]).Area() > 0.01*band.Area()
				})
				if blocked {
					continue
				}
				delete(bare[p.a], i)
				other := p.b.id
				var otherName any = other
				if p.outside {
					other, otherName = "outside", i18n.M("outside")
				} else {
					delete(bare[p.b], j)
				}
				kind := &d.spec.Walls[0]
				for k := range d.spec.Walls {
					if math.Abs(d.spec.Walls[k].Thickness-gap) < math.Abs(kind.Thickness-gap) {
						kind = &d.spec.Walls[k]
					}
				}
				if math.Abs(kind.Thickness-gap) > tolerance {
					d.remark("no wall between %s (%s) and %s: %s mm is none of the given thicknesses",
						p.a.id, i18n.M(p.a.compass(i)), otherName, number(gap))
					continue
				}
				second := "out"
				if !p.outside {
					second = other[2:]
				}
				name := "w-" + p.a.id[2:] + "-" + second
				used[name]++
				id := name
				if used[name] > 1 || p.outside {
					id = name + "-" + strconv.Itoa(used[name])
				}
				found = append(found, &wall{id: id, kind: kind, a: p.a, b: p.b, i: i, j: j, outside: p.outside, span: span, gap: gap})
			}
		}
	}
	sorted := slices.SortedFunc(slices.Values(rings), func(a, b *ring) int { return cmp.Compare(a.id, b.id) })
	for _, r := range sorted {
		for i := range r.points {
			if bare[r][i] {
				d.remark("no wall on side %s of %s", i18n.M(r.compass(i)), r.id)
			}
		}
	}
	return found
}

func (d *drafter) plaster(k *wallKind) float64 {
	if k.Plaster != nil {
		return *k.Plaster
	}
	return d.spec.Plaster
}

// finish applies that drawings show the masonry: rooms get smaller by the plaster, the outline grows by what lies
// outside.
func (d *drafter) finish(rings []*ring, outline *ring, walls []*wall) {
	all := rings
	if outline != nil {
		all = append(slices.Clone(rings), outline)
	}
	for _, r := range all {
		r.skin = make([]float64, len(r.points))
		for i := range r.points {
			if !d.raw {
				break
			}
			var skins []float64
			for _, w := range walls {
				switch {
				case r == outline && w.outside && w.j == i:
					outside := 0.0
					if w.kind.Outside != nil {
						outside = *w.kind.Outside
					}
					skins = append(skins, outside)
				case r != outline && (w.a == r && w.i == i || w.b == r && w.j == i):
					skins = append(skins, d.plaster(w.kind))
				}
			}
			slices.Sort(skins)
			skins = slices.Compact(skins)
			switch {
			case len(skins) > 1:
				d.fail(r.id, "side %s has walls with different plaster; divide it with a corner", i18n.M(r.compass(i)))
				r.skin[i] = skins[len(skins)-1]
			case len(skins) == 1:
				r.skin[i] = skins[0]
			case r != outline:
				r.skin[i] = d.spec.Plaster
			}
		}
		out := make([]float64, len(r.skin))
		for i, s := range r.skin {
			out[i] = -s
			if r == outline {
				out[i] = s
			}
		}
		r.finished = r.drawn.Offset(out)
		r.boundary = slices.Clone(r.points)
		if len(r.finished) != len(r.points) {
			d.fail(r.id, "sides in one line need the same plaster")
			r.finished = r.drawn
		}
	}
}

// layers of a wall from the first room outwards.
func (d *drafter) layers(k *wallKind) []layer {
	if k.Layers != nil {
		return k.Layers
	}
	if !d.raw {
		return nil
	}
	structure := layer{"structure", cmp.Or(k.Material, "masonry"), k.Thickness}
	var plaster []layer
	if inside := d.plaster(k); inside > 0 {
		plaster = []layer{{"plaster", "plaster", inside}}
	}
	layers := append(slices.Clone(plaster), structure)
	if k.Outside == nil {
		return append(layers, plaster...)
	}
	if *k.Outside > 0 {
		layers = append(layers, layer{"insulation", "insulation", *k.Outside})
	}
	return layers
}

func (d *drafter) sigma() float64 {
	if d.spec.Sigma != nil {
		return *d.spec.Sigma
	}
	return 10
}

func (d *drafter) row(sigma float64, pairs ...any) {
	row := object(pairs...)
	row.Set("sigma", canon.NewNumber(sigma))
	d.rows = append(d.rows, row)
}

func (d *drafter) heights() string {
	fallback := "finished"
	if d.raw {
		fallback = "raw"
	}
	return cmp.Or(d.spec.Heights, fallback)
}

func (d *drafter) point(storey, id, kind string, at plane.P2, on []string, told bool) {
	node := object("id", id, "kind", kind)
	if on != nil {
		node.Set("on", value(on))
	}
	d.points[storey] = append(d.points[storey], node)
	at = plane.P2{plane.R1(at[0]) + 0, plane.R1(at[1]) + 0}
	d.placed[id] = at
	d.value(told, "kind", "coordinate", "at", id, "value", []float64{at[0], at[1]})
}

func (d *drafter) assume(relation string, target *canon.Node, pairs ...any) {
	row := object("kind", "constraint", "relation", relation, "target", target, "sigma", 5.0, "source", "assumption")
	for i := 0; i < len(pairs); i += 2 {
		row.Set(pairs[i].(string), value(pairs[i+1]))
	}
	d.rows = append(d.rows, row)
}

func (d *drafter) storey(s *storey, outline *ring) {
	id := "s-" + s.ID
	drawing := d.spec.Drawing.Number
	out := &storeyNodes{}
	d.drafted[id] = out
	if outline != nil {
		for i, p := range outline.points {
			d.point(id, p, "outline", outline.finished[i], nil, outline.told)
			out.outline = append(out.outline, canon.NewString(p))
		}
	}
	for _, spec := range s.Rooms {
		r := d.rooms["r-"+spec.ID].ring
		for i, p := range r.points {
			d.point(id, p, "corner", r.finished[i], nil, r.told)
		}
		ceiling := cmp.Or(spec.Ceiling, "level")
		props := object(drawnBy, drawing)
		if spec.Use != "" {
			props.Set("core.use", canon.NewString(spec.Use))
		}
		if spec.Floor != "" { // no layer: a layer without its thickness would leave the raw heights unknown
			props.Set("core.floor_covering", canon.NewString(spec.Floor))
		}
		out.rooms = append(out.rooms, object(
			"id", r.id, "name", spec.Name, "type", cmp.Or(spec.Type, "core:room"), "lod", 1.0,
			"boundary", list(), "floor", object("surface", "level"), "ceiling", object("surface", ceiling),
			"props", props))
		d.assume("level", object("room", r.id, "surface", "floor"), "to", id)
		height := cmp.Or(spec.ClearHeight, s.ClearHeight)
		if ceiling != "none" && height != nil {
			stated := s.Stated
			if spec.ClearHeight != nil {
				stated = spec.Stated
			}
			d.value(says(stated, "clear_height"), "kind", "clear_height", "at", r.points[0], "value", *height, "datum", d.heights())
		}
		if ceiling == "level" {
			d.assume("level", object("room", r.id, "surface", "ceiling"))
		}
	}
	for _, w := range d.walls[id] {
		other := object("room", w.b.id, "edge", w.b.edge(w.j))
		if w.outside {
			other = object("outline", id, "edge", w.b.edge(w.j))
		}
		entry := object("id", w.id, "type", cmp.Or(w.kind.Type, "core:wall"),
			"faces", list(object("room", w.a.id, "edge", w.a.edge(w.i)), other))
		if len(d.layers(w.kind)) > 0 {
			entry.Set("build_up", canon.NewString("b-"+w.kind.ID))
		}
		entry.Set("top", canon.NewString(cmp.Or(w.kind.Top, "storey")))
		props := object(drawnBy, drawing)
		if w.outside {
			props.Set("Pset_WallCommon.IsExternal", value(true))
		}
		if w.kind.LoadBearing != nil {
			props.Set("Pset_WallCommon.LoadBearing", value(*w.kind.LoadBearing))
		}
		entry.Set("props", props)
		out.walls = append(out.walls, entry)
		d.assume("plumb", object("wall", w.id))
	}
	for i := range s.Openings {
		if i >= maxItems {
			d.fail(id, "more than %d openings", maxItems)
			break
		}
		if entry := d.opening(id, &s.Openings[i]); entry != nil {
			out.openings = append(out.openings, entry)
		}
	}
	// the boundaries are complete only now that every opening has placed its jambs
	for i, spec := range s.Rooms {
		out.rooms[i].Set("boundary", value(d.rooms["r-"+spec.ID].ring.boundary))
	}
	out.points = d.points[id]
}

type hit struct {
	wall  *wall
	along [2]float64
	axis  int
}

// host finds the one wall between two rooms (or a room and the outside) in which both jambs lie.
func (d *drafter) host(storey, room, to string, span [2]place, side, where string) (hit, bool) {
	var found []hit
	for _, w := range d.walls[storey] {
		if w.a.id != room && (w.outside || w.b.id != room) {
			continue
		}
		other := ""
		if !w.outside {
			other = w.b.id
			if other == room {
				other = w.a.id
			}
		}
		if other != to {
			continue
		}
		if own, k := w.side(room); side != "" && own.compass(k) != side {
			continue
		}
		a, b := w.a.side(w.i)
		axis := 0
		if math.Abs(b[0]-a[0]) <= math.Abs(b[1]-a[1]) {
			axis = 1
		}
		unknown := false
		for _, p := range span {
			if m := placeText.FindStringSubmatch(p.text); m != nil {
				_, known := d.marks[axes[axis]][m[1]]
				unknown = unknown || !known
			}
		}
		if unknown {
			continue
		}
		var along [2]float64
		for n := range along {
			along[n], _ = d.coordinate(axes[axis], span[n], where) // known, see above
		}
		start, end := a[axis]+w.span[0]*(b[axis]-a[axis]), a[axis]+w.span[1]*(b[axis]-a[axis])
		if min(along[0], along[1]) >= min(start, end)-1 && max(along[0], along[1]) <= max(start, end)+1 &&
			math.Abs(along[0]-along[1]) >= 1 {
			found = append(found, hit{w, along, axis})
		}
	}
	var target any = to
	if to == "" {
		target = i18n.M("outside")
	}
	switch len(found) {
	case 0:
		d.fail(where, "no wall between %s and %s contains both jambs %s and %s", room, target, spell(span[0]), spell(span[1]))
		return hit{}, false
	case 1:
		return found[0], true
	}
	sides := make([]i18n.Text, len(found))
	for i, h := range found {
		own, k := h.wall.side(room)
		sides[i] = i18n.M(own.compass(k))
	}
	d.fail(where, "%d walls between %s and %s fit; name the side of %s: %s", len(found), room, target, room, sides)
	return hit{}, false
}

func spell(p place) string {
	if p.text != "" {
		return p.text
	}
	return number(p.number)
}

// sides returns the rooms on both sides of an opening and reports what is wrong with it apart from the walls.
func (d *drafter) sides(storey string, spec *opening) (room, to string, ok bool) {
	id := "op-" + spec.ID
	room, ok = "r-"+spec.Room, true
	if spec.To != "" && spec.To != "outside" {
		to = "r-" + spec.To
	}
	for _, r := range []string{room, to} {
		if r == "" || d.rooms[r].storey == storey {
			continue
		}
		if ok = false; !d.unread[r] && !d.nameless {
			d.fail(id, "%s is no room of this storey", r)
		}
	}
	if into := "r-" + spec.Opens; spec.Opens != "" && into != room && into != to {
		d.fail(id, "%s is on neither side of the opening", into)
	}
	for _, p := range spec.Span {
		if !d.marked(p) {
			if ok = false; !d.vague["x"] && !d.vague["y"] {
				d.fail(id, "%s is no mark of a chain", p.text)
			}
		}
	}
	for _, name := range spec.Through {
		if above := "r-" + name; d.rooms[above].ring == nil && !d.unread[above] && !d.nameless {
			d.fail(id, "%s is no room of this drawing", above)
		}
	}
	return room, to, ok
}

func (d *drafter) opening(storey string, spec *opening) *canon.Node {
	id := "op-" + spec.ID
	room, to, ok := d.sides(storey, spec)
	if !ok {
		return nil
	}
	h, ok := d.host(storey, room, to, spec.Span, spec.Side, id)
	if !ok {
		return nil
	}
	r, i := h.wall.a, h.wall.i
	a, c := r.finished[i], r.finished[(i+1)%len(r.points)]
	along := h.along
	if (along[0] > along[1]) != (c[h.axis] < a[h.axis]) {
		along[0], along[1] = along[1], along[0]
	}
	from, till := d.wayTo(axes[h.axis], spec.Span[0]), d.wayTo(axes[h.axis], spec.Span[1])
	told := r.told || from != till || from != r.ways[i][h.axis] // its width, or how far from the corner it lies
	jambs := make([]string, 2)
	for n, at := range along {
		jambs[n] = d.jamb(storey, r, i, h.axis, at, "p-"+spec.ID+"-j"+strconv.Itoa(n+1), told)
	}
	for n, p := range jambs {
		for _, s := range spec.Span {
			key := [2]string{axes[h.axis], s.text}
			if at, mark := d.marks[axes[h.axis]][s.text]; mark && at == along[n] {
				if _, taken := d.atMark[key]; !taken {
					d.atMark[key] = p
				}
			}
		}
	}
	reference := "finished"
	if d.raw {
		reference = "structural"
	}
	kind := cmp.Or(types[spec.Type], spec.Type)
	entry := object("id", id, "type", kind, "host", h.wall.id)
	if spec.Name != "" {
		entry.Set("name", canon.NewString(spec.Name))
	}
	entry.Set("jambs", object("inside", jambs))
	entry.Set("reference", canon.NewString(reference))
	entry.Set("props", object(drawnBy, d.spec.Drawing.Number))
	if spec.Opens != "" {
		entry.Set("swing", canon.NewString("r-"+spec.Opens))
	}
	if spec.Hinge != nil {
		if at, known := d.coordinate(axes[h.axis], *spec.Hinge, id); !known {
			// named already
		} else if n := slices.Index(along[:], at); n < 0 {
			d.fail(id, "the hinge has to be one of the two places of the span")
		} else {
			entry.Set("hinge", canon.NewString(jambs[n]))
		}
	}
	var upper []string
	for _, name := range spec.Through {
		above := "r-" + name
		at, exists := d.rooms[above]
		if !exists || d.unread[at.storey] {
			continue
		}
		side := spec.Side
		if side == "" && r.id == room {
			side = r.compass(i)
		}
		if up, ok := d.host(at.storey, above, "", spec.Span, side, id); ok {
			upper = append(upper, up.wall.id)
		}
	}
	if upper != nil {
		entry.Set("continues_in", value(upper))
	}
	d.value(says(spec.Stated, "height"), "kind", "dimension", "target", id, "param", "height", "value", spec.Height, "reference", reference)
	sill := spec.Sill
	if sill == nil && d.heights() == "raw" && spec.Type != "window" {
		// a door drawn without a sill stands on the raw floor, not on the finished one
		sill = new(float64)
	}
	if sill != nil {
		d.value(says(spec.Stated, "sill"), "kind", "dimension", "target", id, "param", "sill_height", "value", *sill,
			"datum", d.heights(), "reference", reference)
	}
	return entry
}

// jamb returns the point at a place on a side; an existing one when a corner or another jamb is already there.
func (d *drafter) jamb(storey string, r *ring, i, axis int, at float64, id string, told bool) string {
	n := len(r.points)
	ends := r.edge(i)
	a, c := r.finished[i], r.finished[(i+1)%n]
	if math.Abs(a[axis]-at) <= r.skin[(i+n-1)%n]+1 {
		return ends[0]
	}
	if math.Abs(c[axis]-at) <= r.skin[(i+1)%n]+1 {
		return ends[1]
	}
	k := slices.Index(r.boundary, ends[0])
	for range r.boundary {
		k++
		p := r.boundary[k%len(r.boundary)]
		if p == ends[1] {
			break
		}
		if math.Abs(d.placed[p][axis]-at) <= 1 {
			return p
		}
		if (d.placed[p][axis]-at)*(c[axis]-a[axis]) > 0 {
			break
		}
	}
	t := (at - a[axis]) / (c[axis] - a[axis])
	d.point(storey, id, "opening_edge", a.Add(t, c.Sub(a)), ends, told)
	r.boundary = slices.Insert(r.boundary, k, id)
	return id
}

// overlay shows a building as it will be once the new files are written.
type overlay struct {
	building.Reader
	files map[string][]byte
}

func (o overlay) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	if data, ok := o.files[path]; ok {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	return o.Reader.Open(ctx, path)
}

func (o overlay) List(ctx context.Context, dir string) ([]string, error) {
	names, err := o.Reader.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	for path := range o.files {
		if strings.HasPrefix(path, dir+"/") && !slices.Contains(names, path) {
			names = append(names, path)
		}
	}
	slices.Sort(names)
	return names, nil
}

func read(ctx context.Context, r building.Reader, path string) (*canon.Node, error) {
	data, err := building.ReadFile(ctx, r, path, building.DefaultLimits.FileBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return canon.ParseYAML(data, path)
}

func slug(s string) string {
	return strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// sameStorey is how close two storeys lie when they are most likely one, in mm. Split levels differ by more.
const sameStorey = 300

// Apply writes the storeys of a drawing into a building, all or nothing. where names the sheet in messages; replace
// writes a revision again that is already there.
func Apply(ctx context.Context, store building.Store, data []byte, where string, replace bool) (*Result, error) {
	result, moves, err := apply(ctx, store, data, where, replace, false)
	if moves {
		result, _, err = apply(ctx, store, data, where, replace, true)
	}
	return result, err
}

// apply writes nothing and tells so when a sheet that must not move a storey would move one by its floor build-ups; bare
// leaves those out.
func apply(ctx context.Context, store building.Store, data []byte, where string, replace, bare bool) (_ *Result, moves bool, _ error) {
	if len(data) > maxSheet {
		return nil, false, fault.New(fault.Limit, where, "the sheet is larger than %d bytes", maxSheet)
	}
	node, err := canon.ParseYAML(data, where)
	if err != nil {
		return nil, false, err
	}
	spec, d := &sheet{}, &drafter{
		where: where, ways: map[[2]string]way{}, marks: map[string]map[string]float64{"x": {}, "y": {}}, atMark: map[[2]string]string{},
		rooms: map[string]located{}, walls: map[string][]*wall{}, points: map[string][]*canon.Node{},
		placed: map[string]plane.P2{}, drafted: map[string]*storeyNodes{}, vague: map[string]bool{}, unread: map[string]bool{},
	}
	problems := schema.Check(schema.Draft, "", node, where)
	if len(problems) > 0 && !d.leaveOut(node, problems) {
		return nil, false, problems
	}
	if err := node.Decode(spec); err != nil {
		return nil, false, append(problems, fault.Wrap(fault.Parse, where, err))
	}
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		return nil, false, err
	}
	b.Files = nil // nothing here looks at the files as they were written, and the building is about to be loaded again
	session := "drawing-" + slug(spec.Drawing.Number)
	if spec.Drawing.Revision != "" {
		session += "-" + slug(spec.Drawing.Revision)
	}
	path := "observations/" + session + ".jsonl"
	if !replace && slices.ContainsFunc(b.Sessions, func(s building.Session) bool { return s.Path == path }) {
		problems = append(problems, fault.New(fault.Exists, path, "this revision is already drafted; a changed drawing has a new revision"))
	}
	d.Kit, d.b, d.spec, d.raw, d.bare = plane.NewKit(ctx), b, spec, spec.Sizes == "raw", bare
	for i := range spec.Storeys {
		d.order = append(d.order, &spec.Storeys[i])
	}
	slices.SortStableFunc(d.order, func(a, b *storey) int { return cmp.Compare(a.Elevation, b.Elevation) })
	if err := d.stand(ctx, path); err != nil {
		return nil, false, err
	}
	if err := d.build(); err != nil {
		return nil, false, err
	}
	if err := append(problems, d.problems...).Err(); err != nil {
		return nil, false, err
	}
	files, err := d.modelFiles(ctx, store)
	if err != nil {
		return nil, false, err
	}
	var lines []*canon.Node
	var questions []string
	for n, row := range append(d.datum(path), d.rows...) {
		line := object("id", fmt.Sprintf("o-%s-%04d", session, n+1), "source", "plan", "instrument", "plan")
		for i, k := range row.Keys {
			line.Set(k, row.Items[i])
		}
		if source := text(line, "source"); source == "assumption" || source == "statement" {
			line.Delete("instrument")
		}
		line.Set("drawing", canon.NewString(spec.Drawing.Number))
		if spec.Drawing.Revision != "" {
			line.Set("revision", canon.NewString(spec.Drawing.Revision))
		}
		line.Set("issued", canon.NewString(spec.Drawing.Issued))
		lines = append(lines, line)
		if text(line, "question") == "true" {
			questions = append(questions, text(line, "id"))
		}
	}
	files[path] = canon.JSONL(lines)
	made, err := building.Load(ctx, overlay{store, files}, building.Limits{})
	if err != nil {
		return nil, false, err
	}
	if moved, err := d.checkLevels(ctx, made); err != nil || moved && !d.whole && !bare && d.newBuildUp() {
		return nil, err == nil, err
	}
	result := &Result{Remarks: d.remarks, Questions: questions}
	for name := range files {
		result.Files = append(result.Files, name)
	}
	slices.Sort(result.Files)
	for _, name := range result.Files {
		if err := store.Write(ctx, name, files[name]); err != nil {
			return nil, false, fault.Wrap(fault.IO, name, err)
		}
	}
	for _, s := range d.order {
		if made := d.drafted["s-"+s.ID]; made != nil {
			for _, x := range made.rooms {
				result.Rooms = append(result.Rooms, text(x, "id"))
			}
			for _, x := range made.walls {
				result.Walls = append(result.Walls, text(x, "id"))
			}
			for _, x := range made.openings {
				result.Openings = append(result.Openings, text(x, "id"))
			}
		}
	}
	return result, false, nil
}

// datum gives a new building, whose origin has no place yet, the zero of the first chains. path is the file that is written.
func (d *drafter) datum(path string) []*canon.Node {
	placed := map[string]bool{}
	var replaced []*observation.Observation // these place nothing any more
	for _, file := range d.b.Sessions {
		if file.Path == path {
			replaced = file.Rows
		}
	}
	for _, o := range d.b.Observations {
		if o.Kind == observation.Coordinate && !slices.Contains(replaced, o) {
			placed[o.At] = true
		}
	}
	rooms := 0
	for _, s := range d.b.Storeys {
		rooms += len(s.Rooms)
	}
	var out []*canon.Node
	for _, p := range []struct {
		id string
		at []float64
	}{{d.b.Info.Datum.Point, []float64{0, 0}}, {d.b.Info.Datum.XAxisTo, []float64{1000, 0}}} {
		if !placed[p.id] || rooms == 0 {
			out = append(out, object("kind", "coordinate", "at", p.id, "value", p.at, "sigma", d.sigma()))
		}
	}
	return out
}

func emptyStorey(id string) *canon.Node {
	return object("storey", object("id", id, "outline", list()), "points", list(), "rooms", list(), "walls", list(),
		"openings", list())
}

// short is the id of a storey as a sheet has it, cut for a message.
func short(id string) string {
	if id = strings.TrimPrefix(id, "s-"); len(id) > 40 { // ids are ASCII
		id = id[:40] + "…"
	}
	return id
}

// namesStoreys refuses a storey that the building does not know while the one its heights count from is still empty and
// not in the sheet: it is most likely the same storey under another id, and the building would have it twice. Where it
// may well be a new one, it only says what looks like the same.
func (d *drafter) namesStoreys() error {
	listed := map[string]bool{}
	for _, s := range d.order {
		listed["s-"+s.ID] = true
	}
	empty := func(s *building.Storey) bool {
		return len(s.Rooms) == 0 && len(s.Walls) == 0 && len(s.Openings) == 0 && len(s.Rings()) == 0
	}
	var free []string
	for _, have := range d.b.Storeys {
		if empty(have) && !listed[have.ID] {
			free = append(free, short(have.ID))
		}
	}
	first, known := d.b.Storey(d.b.Info.Datum.Storey), d.elevations()
	for n, s := range d.order {
		id := short(s.ID)
		for _, below := range d.order[:n] {
			if math.Abs(below.Elevation-s.Elevation) < sameStorey {
				d.remark("the storeys %s and %s lie at the same height", short(below.ID), id)
			}
		}
		if d.b.Storey("s-"+s.ID) != nil {
			continue
		}
		if first != nil && !listed[first.ID] {
			if empty(first) {
				return fault.New(fault.Ref, d.where+" (s-"+id+")", "there is no storey %s. Without rooms so far: %s. "+
					"If one of these is meant, use its id instead of %s. If %s is another storey, also list {id: %s, elevation: 0} in the sheet",
					id, strings.Join(free, ", "), id, id, short(first.ID))
			}
			if math.Abs(s.Elevation) < sameStorey {
				d.remark("the storeys %s and %s lie at the same height", short(first.ID), id)
			}
		}
		for _, have := range d.b.Storeys {
			if at, ok := known[have.ID]; ok && have != first && !listed[have.ID] && math.Abs(at-s.Elevation) < sameStorey {
				d.remark("the storeys %s and %s lie at the same height", short(have.ID), id)
			}
		}
		if len(free) > 0 {
			d.remark("storey %s is new; still without rooms: %s", id, strings.Join(free, ", "))
		}
	}
	return nil
}

// elevations are the heights of the storeys the building has, as far as somebody recorded them, above the one from which
// they count. Raw and finished floors are not told apart: that is less than two storeys differ by.
func (d *drafter) elevations() map[string]float64 {
	steps := map[string][]*observation.Observation{}
	for _, o := range d.b.Observations {
		if o.Kind == observation.LevelTransfer {
			steps[o.From], steps[o.To] = append(steps[o.From], o), append(steps[o.To], o)
		}
	}
	known := map[string]float64{d.b.Info.Datum.Storey: 0}
	for next := []string{d.b.Info.Datum.Storey}; len(next) > 0; next = next[1:] {
		for _, o := range steps[next[0]] {
			to, at := o.To, known[next[0]]+o.Value.Number()
			if to == next[0] {
				to, at = o.From, known[next[0]]-o.Value.Number()
			}
			if _, seen := known[to]; !seen {
				known[to] = at
				next = append(next, to)
			}
		}
	}
	return known
}

func (d *drafter) modelFiles(ctx context.Context, store building.Reader) (map[string][]byte, error) {
	const main = "model/building.yaml"
	model, err := read(ctx, store, main)
	if err != nil {
		return nil, err
	}
	if model == nil {
		return nil, fault.New(fault.IO, main, "the file is missing")
	}
	files := map[string][]byte{}
	known := map[string]*canon.Node{}
	var order []string
	for _, s := range items(model.Get("storeys")) {
		known[text(s, "id")] = s
		order = append(order, text(s, "id"))
	}
	drafted := map[string]*storey{}
	for _, s := range d.order {
		id := "s-" + s.ID
		drafted[id] = s
		if known[id] == nil {
			known[id] = object("id", id, "name", cmp.Or(s.Name, s.ID))
		}
		if s.Name != "" {
			known[id].Set("name", canon.NewString(s.Name))
		}
	}
	if err := d.namesStoreys(); err != nil {
		return nil, err
	}
	for n, s := range d.order { // from bottom to top
		id := "s-" + s.ID
		if slices.Contains(order, id) {
			continue
		}
		at := len(order)
		if n > 0 {
			at = slices.Index(order, "s-"+d.order[n-1].ID) + 1
		} else {
			for _, above := range d.order[1:] {
				if i := slices.Index(order, "s-"+above.ID); i >= 0 {
					at = i
					break
				}
			}
		}
		order = slices.Insert(order, at, id)
	}
	storeys := list()
	for _, id := range order {
		storeys.Items = append(storeys.Items, known[id])
	}
	model.Set("storeys", storeys)
	var ups []*canon.Node
	for i := range d.spec.Walls {
		kind := &d.spec.Walls[i]
		layers := d.layers(kind)
		if len(layers) == 0 {
			continue
		}
		parts := list()
		for n, x := range layers {
			id := x.Function + "_" + strconv.Itoa(n+1)
			parts.Items = append(parts.Items, object("id", id, "function", x.Function, "material", x.Material))
			pairs := []any{"kind", "dimension", "target", "b-" + kind.ID + "/" + id, "param", "thickness", "value", x.Thickness}
			if says(kind.Stated, "thickness") && (kind.Layers != nil || x.Function == "structure") {
				d.value(true, pairs...)
			} else {
				d.row(2, pairs...)
			}
		}
		ups = append(ups, object("id", "b-"+kind.ID, "name", cmp.Or(kind.Name, kind.ID), "layers", parts))
	}
	if ups != nil {
		model.Set("build_ups", merge(items(model.Get("build_ups")), ups, func(*canon.Node) bool { return false }))
	}
	files[main] = model.YAML()
	drawing := d.spec.Drawing.Number
	before := map[string]bool{} // points that an older revision of this drawing has placed
	for _, s := range d.b.Sessions {
		for _, o := range s.Rows {
			if o.Kind == observation.Coordinate && o.Drawing == drawing {
				before[o.At] = true
			}
		}
	}
	for _, s := range d.order {
		id := "s-" + s.ID
		name := "model/storeys/" + s.ID + ".yaml"
		old, err := read(ctx, store, name)
		if err != nil {
			return nil, err
		}
		made := d.drafted[id]
		if made == nil {
			if old == nil {
				files[name] = emptyStorey(id).YAML()
			}
			continue
		}
		fresh := object("storey", object("id", id, "outline", list(made.outline...)), "points", list(made.points...),
			"rooms", list(made.rooms...), "walls", list(made.walls...), "openings", list(made.openings...))
		if old == nil {
			files[name] = fresh.YAML()
			continue
		}
		head := deep(old.Get("storey"), object("id", id))
		if made.outline != nil {
			head.Set("outline", list(made.outline...))
		}
		old.Set("storey", head)
		old.Set("points", merge(items(old.Get("points")), made.points, func(p *canon.Node) bool { return before[text(p, "id")] }))
		for _, part := range []struct {
			key   string
			nodes []*canon.Node
		}{{"rooms", made.rooms}, {"walls", made.walls}, {"openings", made.openings}} {
			old.Set(part.key, merge(items(old.Get(part.key)), part.nodes, func(x *canon.Node) bool {
				return text(x, "props", drawnBy) == drawing
			}))
		}
		files[name] = old.YAML()
	}
	return files, nil
}
