package draft

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

// A sheet can say of single values that a person has stated them, because the drawing does not have them. They go into the
// building with the source `statement` and count as told, not as read off a plan.

// toldSigma is how well a stated length is known at best, in mm, as for a room that somebody types in.
const toldSigma = 20.0

// way stands for the stated values between a mark and the zero of its axis: each has a number of its own, and those on
// the way are combined with xor. So two marks have the same way when no stated value lies between them, whichever chains
// lead there.
type way uint64

func wayOver(chain, value int) way {
	sum := sha256.Sum256(fmt.Appendf(nil, "%d %d", chain, value))
	return way(binary.BigEndian.Uint64(sum[:]))
}

func (d *drafter) wayTo(axis string, p place) way {
	if m := placeText.FindStringSubmatch(p.text); m != nil {
		return d.ways[[2]string{axis, m[1]}]
	}
	return 0
}

// statedIn tells for every value of a chain whether somebody has stated it.
func (d *drafter) statedIn(place string, c chain) []bool {
	stated := make([]bool, len(c.Values))
	for _, n := range c.Stated {
		if n > len(stated) {
			d.fail(place, "there is no value %d that could be stated", n)
			continue
		}
		stated[n-1] = true
	}
	return stated
}

func says(stated []string, name string) bool { return slices.Contains(stated, name) }

// checkStated refuses a word about a value that is not there.
func (d *drafter) checkStated() {
	check := func(id string, stated []string, given map[string]bool) {
		for _, name := range stated {
			if !given[name] {
				d.fail(id, "%s is said to be stated, but has no value here", name)
			}
		}
	}
	for _, s := range d.order {
		check("s-"+s.ID, s.Stated, map[string]bool{"elevation": true, "clear_height": s.ClearHeight != nil, "floor_build_up": s.FloorBuildUp != nil,
			"ceiling_build_up": s.CeilingBuildUp != nil, "slab_thickness": s.SlabThickness != nil})
		for _, r := range s.Rooms {
			check("r-"+r.ID, r.Stated, map[string]bool{"clear_height": r.ClearHeight != nil})
		}
		for _, o := range s.Openings {
			check("op-"+o.ID, o.Stated, map[string]bool{"height": true, "sill": o.Sill != nil})
		}
	}
}

// value records a length of the drawing, or one that somebody has stated.
func (d *drafter) value(told bool, pairs ...any) {
	if !told {
		d.row(d.sigma(), pairs...)
		return
	}
	d.row(max(d.sigma(), toldSigma), append(pairs, "source", "statement")...)
}

func (d *drafter) locale() string { return d.b.Config.Locale }

// sayWho notes on a chain which of its values were stated.
func (d *drafter) sayWho(row *canon.Node, c chain) {
	var told []string
	for _, n := range slices.Sorted(slices.Values(c.Stated)) {
		told = append(told, number(c.Values[n-1])+" ("+spellMark(c.Marks[n-1])+" – "+spellMark(c.Marks[n])+")")
	}
	switch len(told) {
	case 0:
	case len(c.Values):
		row.Set("source", canon.NewString("statement"))
	default:
		row.Set("note", canon.NewString(d.toldNote(strings.Join(told, ", "))))
	}
}

func spellMark(m *string) string {
	if m == nil {
		return "?"
	}
	return *m
}

// toldWalls records the thickness of each wall that somebody has stated, for its kind or as a value of a chain between its
// two sides. Where an older drawing holds such a row, this one says what it shows, so that the old one no longer counts.
// The corners of the rooms stay what they are: read off the drawing, when only the wall between them was said.
func (d *drafter) toldWalls(storey string) {
	for _, w := range d.walls[storey] {
		before, recorded := d.thicknessBefore(w)
		said, told := w.gap, w.crossesStated()
		if !told && says(w.kind.Stated, "thickness") {
			said, told = w.kind.Thickness, true
		}
		if !told && !recorded {
			continue
		}
		row := []any{"kind", "thickness", "wall", w.id, "at", cmp.Or(before, w.a.points[w.i]), "reference", "finished"}
		skins := w.a.skin[w.i] + w.b.skin[w.j]
		if told && skins != 0 { // what was said is the masonry
			row = append(row, "note", d.toldNote(w.kind.ID+" "+number(said)))
		}
		d.value(told, append(row, "value", plane.R1(said+skins))...)
	}
}

// thicknessBefore tells whether a drawing that is there already records the thickness of a wall, and where. The place is
// empty when it is no corner of the wall any more, because this sheet names the corners otherwise.
func (d *drafter) thicknessBefore(w *wall) (at string, recorded bool) {
	ends := append(w.a.edge(w.i), w.b.edge(w.j)...)
	for _, s := range d.b.Sessions {
		for _, o := range s.Rows {
			if o.Kind == observation.Thickness && o.Drawing != "" && o.Wall == w.id {
				if recorded = true; slices.Contains(ends, o.At) {
					return o.At, true
				}
			}
		}
	}
	return "", recorded
}

// crossesStated reports whether a stated value lies between the two sides of a wall.
func (w *wall) crossesStated() bool {
	a, b := w.a.side(w.i)
	for axis := range axes {
		if math.Abs(b[1-axis]-a[1-axis]) < 1 {
			continue // the wall runs along this axis
		}
		if w.a.ways[w.i][axis] != w.b.ways[w.j][axis] {
			return true
		}
	}
	return false
}

// toldThicknesses notes stated thicknesses that neither a wall nor a layer keeps.
func (d *drafter) toldThicknesses() {
	for i := range d.spec.Walls {
		k := &d.spec.Walls[i]
		used := false
		for _, walls := range d.walls {
			used = used || slices.ContainsFunc(walls, func(w *wall) bool { return w.kind == k })
		}
		if says(k.Stated, "thickness") && !used && len(d.layers(k)) == 0 {
			d.rows = append(d.rows, object("kind", "note", "source", "statement", "note", d.toldNote(k.ID+" "+number(k.Thickness))))
		}
	}
}

func (d *drafter) toldNote(what string) string {
	return i18n.T(d.locale(), "stated by somebody, not read off the drawing: %s", what)
}
