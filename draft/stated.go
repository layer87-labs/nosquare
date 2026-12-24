package draft

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/internal/i18n"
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
		row.Set("note", canon.NewString(i18n.T(d.locale(), "stated by somebody, not read off the drawing: %s", strings.Join(told, ", "))))
	}
}

func spellMark(m *string) string {
	if m == nil {
		return "?"
	}
	return *m
}

// toldThicknesses notes stated thicknesses that no layer keeps: with finished sizes a wall is as thick as the chains say.
func (d *drafter) toldThicknesses() {
	for i := range d.spec.Walls {
		if k := &d.spec.Walls[i]; says(k.Stated, "thickness") && len(d.layers(k)) == 0 {
			d.rows = append(d.rows, object("kind", "note", "source", "statement",
				"note", i18n.T(d.locale(), "stated by somebody, not read off the drawing: %s", k.ID+" "+number(k.Thickness))))
		}
	}
}
