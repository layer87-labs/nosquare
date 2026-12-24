package survey

import (
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// How high a line runs above a floor nobody has measured is not known, and the page does not say a number.
func TestLinesOnAStoreyWithoutAHeightHaveNoHeight(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	r.Geometry.Storeys[1].Elevation = geometry.Quantity{}
	lines := 0
	for _, f := range floors(b, r.Geometry, "en", func(id, _ string) string { return id }) {
		for _, l := range f.Lines {
			for _, p := range l.Points {
				if f.ID == "s-upper" && p.Height != nil {
					t.Fatalf("%s runs %.0f mm above a floor of unknown height", l.ID, *p.Height)
				}
				if f.ID == "s-ground" && !p.Out && p.Height == nil {
					t.Fatalf("%s lacks its height on the ground floor", l.ID)
				}
			}
			if f.ID == "s-upper" {
				lines++
			}
		}
	}
	if lines == 0 {
		t.Error("no line on the upper storey")
	}
}
