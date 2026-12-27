package draw

import (
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// battens draws those below panels: the counter battens up the slope, the battens across them, as they lie on the roof.
// Without a recorded width there is only the middle.
func (c *Canvas) battens(b *geometry.Battens) {
	for _, x := range []struct {
		of       *geometry.Batten
		across   bool
		layer    string
		color    string
		strength float64
	}{{b.Counter, false, "S-COUNTER", counterColor, 0.35}, {b.Battens, true, "S-BATTEN", battenColor, 0.3}} {
		if x.of == nil {
			continue
		}
		half := 0.0
		if x.of.Width.Value != nil {
			half = *x.of.Width.Value / 2
		}
		for _, s := range x.of.Strips {
			at := func(along, across float64) p2 {
				if x.across {
					return p2{across, along}
				}
				return p2{along, across}
			}
			if half == 0 {
				c.line(ink(x.layer, "thin").dashed("axis").in(x.color), at(s.At[0], s.From), at(s.At[1], s.To))
				continue
			}
			ring := plane.Polygon(plane.Ring{at(s.At[0]-half, s.From), at(s.At[0]+half, s.From), at(s.At[1]+half, s.To), at(s.At[1]-half, s.To)})
			c.fill(ring, tint(x.color, x.strength), x.layer)
			c.outline(ring, ink(x.layer, "thin").in(x.color))
		}
	}
}

func battenSymbol(b *geometry.Batten, color string) func(*Canvas, p2) {
	if b.Width.Value == nil {
		return stroke("thin", "axis", color)
	}
	return func(c *Canvas, at p2) {
		ring := plane.Polygon(rectangle(at[0]-5, at[1]-0.6, at[0]+5, at[1]+0.6))
		c.fill(ring, tint(color, 0.35), "A-SHEET")
		c.outline(ring, ink("A-SHEET", "thin").in(color))
	}
}

// battenNotes list what is recorded about them, and what is not.
func (m *Model) battenNotes(d *drawing, b *geometry.Battens) {
	word := m.t.word
	switch {
	case !b.Layers:
		d.notes = append(d.notes, word["battens_missing"], word["battens_enter"])
		return
	case b.Counter == nil && b.Battens == nil:
		d.notes = append(d.notes, word["battens_none"])
		return
	}
	missing, middle := false, false
	say := func(q geometry.Quantity) string {
		if q.Value == nil {
			missing = true
			return word["not_entered"]
		}
		return canon.FormatNumber(*q.Value) + " mm (" + word[sourceWord[q.Provenance]] + ")"
	}
	var rows [][]string
	for _, x := range []struct {
		of   *geometry.Batten
		name string
	}{{b.Counter, "counter_battens"}, {b.Battens, "battens"}} {
		if x.of == nil {
			continue
		}
		place, spacing := word["nowhere"], "–"
		switch x.of.Placed {
		case geometry.OnRafters:
			place = word["on_rafters"]
		case geometry.FromLowerEdge:
			place = word["from_eaves"]
			d.notes = append(d.notes, word["battens_first"])
		}
		if x.of == b.Battens || x.of.Spacing.Value != nil { // that of counter battens is the one of the rafters
			spacing = say(x.of.Spacing)
		}
		middle = middle || x.of.Width.Value == nil && len(x.of.Strips) > 0
		rows = append(rows, []string{word[x.name], say(x.of.Thickness), say(x.of.Width), spacing, place})
	}
	if middle {
		d.notes = append(d.notes, word["battens_middle"])
	}
	if missing {
		d.notes = append(d.notes, word["battens_enter"])
	}
	head := []string{word["part"], word["thickness_of"], word["width"], word["spacing_of"], word["place_of"]}
	d.blocks = append(d.blocks, table(word["battens_title"], head, rows, []float64{36, 34, 34, 34, 42}))
}
