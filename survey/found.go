package survey

import (
	"slices"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/i18n"
)

// SpotText says where a line was seen, so that somebody else finds the place again: "Kitchen, wall 1-2, 120 cm from
// corner 1, 110 cm above the floor". The numbers are those of a measuring sheet. room is what to call the room.
func (c *Catalogue) SpotText(lang, room string, s building.Spot) string {
	return c.spotText(lang, room, s, true)
}

// LastingSpotText is for a text that is written down and stays. The corners of a room may get other numbers as long as
// not all of them are measured, and the old text would then name another wall; so it leaves wall and corner out.
func (c *Catalogue) LastingSpotText(lang, room string, s building.Spot) string {
	r := c.Room(s.Room)
	settled := r != nil && !slices.ContainsFunc(r.Boundary, func(p string) bool {
		_, known := r.Positions[p]
		return !known || !c.Facts.Points[p].Determined
	})
	return c.spotText(lang, room, s, settled)
}

func (c *Catalogue) spotText(lang, room string, s building.Spot, numbers bool) string {
	if s.Point != "" {
		return s.Point
	}
	parts, corner := []string{room}, ""
	if r := c.Room(s.Room); numbers && r != nil && len(s.Edge) == 2 {
		first, second := s.Edge[0], s.Edge[1]
		i, j := slices.Index(r.Corners, first), slices.Index(r.Corners, second)
		if i >= 0 && j >= 0 {
			if (i+1)%len(r.Corners) != j {
				first, second = second, first
			}
			parts = append(parts, i18n.T(lang, "wall %s", r.Marks[first]+"-"+r.Marks[second]))
			corner = r.Marks[s.Anchor]
		}
	}
	cm := func(mm float64) string { return strconv.FormatFloat(mm/10, 'f', -1, 64) }
	switch {
	case s.Along == nil || !numbers:
	case corner != "":
		parts = append(parts, i18n.T(lang, "%s cm from corner %s", cm(*s.Along), corner))
	default: // of a wall whose ends have no numbers
		parts = append(parts, i18n.T(lang, "%s cm from the corner", cm(*s.Along)))
	}
	if s.Height != nil {
		parts = append(parts, i18n.T(lang, "%s cm above the floor", cm(*s.Height)))
	}
	return strings.Join(parts, ", ")
}
