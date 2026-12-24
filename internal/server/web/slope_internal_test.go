package web

import (
	"fmt"
	"math"
	"testing"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/internal/server/survey"
)

func TestALengthOutsideIsReadWithItsUnit(t *testing.T) {
	for text, want := range map[string]float64{
		"60": 600, "60 cm": 600, "0,6 m": 600, "0.6m": 600, "600 mm": 600, "-12": -120, "−12 cm": -120, "45,5": 455, " 1,20 M ": 1200, "0": 0,
	} {
		if v, err := groundLength(text); err != nil || v == nil || math.Abs(*v-want) > 1e-9 {
			t.Errorf("%q: %v %v, want %g", text, v, err, want)
		}
	}
	for _, text := range []string{"0,6", "1.5", "deep", "6 ft", "1e9", "Inf", "NaN", "0x10", "1,2,3", "12345678901", "60 cm cm"} {
		if v, err := groundLength(text); err == nil {
			t.Errorf("%q was read as %v", text, *v)
		}
	}
	if v, err := groundLength("  "); v != nil || err != nil {
		t.Error("nothing is no length")
	}
}

func TestTheNamesOfPointsDoNotLieOnEachOther(t *testing.T) {
	page := &survey.SlopePage{House: []plane.Ring{{{0, 0}, {8000, 0}, {8000, 10000}, {0, 10000}}}}
	for i := range 60 { // in pairs a hand's breadth apart, as at the top and the foot of a wall
		page.Points = append(page.Points, survey.SlopePoint{ID: fmt.Sprint(i), Label: fmt.Sprintf("Point %d", i), At: geometry.Point2{float64(i%10)*2500 - 5000, float64(i/20)*6000 + float64(i/10%2)*240}})
	}
	d := drawGround(page)
	if len(d.Labels) < 40 {
		t.Errorf("only %d of 60 names", len(d.Labels))
	}
	for i, a := range d.Labels {
		for _, b := range d.Labels[:i] {
			wide := 0.6 * a.Size * float64(utf8.RuneCountInString(a.Text)+utf8.RuneCountInString(b.Text)) / 2
			if math.Abs(a.X-b.X) < wide && math.Abs(a.Y-b.Y) < a.Size*0.95 {
				t.Errorf("%s lies on %s", a.Text, b.Text)
			}
		}
	}
}
