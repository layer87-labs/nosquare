package web

import (
	"fmt"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey"
	"github.com/layer87-labs/nosquare/planning"
)

// The letters and the whole arrow are in the picture, wherever north is.
func TestNorthArrowIsInThePicture(t *testing.T) {
	sides := []planning.Side{
		{Letter: "A", From: [2]float64{0, 0}, To: [2]float64{10_000, 0}}, {Letter: "B", From: [2]float64{10_000, 0}, To: [2]float64{10_000, 7000}},
		{Letter: "C", From: [2]float64{10_000, 7000}, To: [2]float64{0, 7000}}, {Letter: "D", From: [2]float64{0, 7000}, To: [2]float64{0, 0}},
	}
	for degrees := 0.0; degrees < 360; degrees += 15 {
		d := drawAround(&survey.RoofAnswer{Plan: planning.Plan{Sides: sides}, North: &degrees})
		if d == nil {
			t.Fatal("no picture")
		}
		var x, y, w, h float64
		if _, err := fmt.Sscan(d.Box, &x, &y, &w, &h); err != nil {
			t.Fatal(err)
		}
		north := false
		for _, l := range d.Labels {
			north = north || l.Text == "N"
			if r := l.Size * 0.5; l.X-r < x || l.Y-r < y || l.X+r > x+w || l.Y+r > y+h {
				t.Errorf("north at %v: %s at %.0f,%.0f is cut off in %s", degrees, l.Text, l.X, l.Y, d.Box)
			}
		}
		if !north {
			t.Error("no north")
		}
		arrow := d.Paths[len(d.Paths)-1]
		for _, p := range strings.FieldsFunc(arrow.D, func(r rune) bool { return r == 'M' || r == 'L' || r == 'Z' }) {
			var at [2]float64
			if _, err := fmt.Sscan(p, &at[0], &at[1]); err != nil || at[0] < x || at[1] < y || at[0] > x+w || at[1] > y+h {
				t.Errorf("north at %v: the arrow reaches %v, outside of %s, %v", degrees, at, d.Box, err)
			}
		}
	}
}

// A long roof is wider than a phone, and the words below its picture say what to do then.
func TestALongRoofSlides(t *testing.T) {
	for width, slides := range map[float64]bool{5000: false, 80_000: true} {
		d := drawSide(&planning.Picture{Size: [2]float64{width, 6000}, Panels: []planning.PanelPlace{{Size: [2]float64{1134, 1762}}}})
		if d.Slides != slides {
			t.Errorf("%v mm: %v, %d px", width, d.Slides, d.Width)
		}
	}
}
