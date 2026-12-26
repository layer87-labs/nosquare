package geometry

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/plane"
)

// The front edge of a roof of 3 by 2 metres, and walls half a metre behind it.
func TestWallsBehindTheEdgeOfARoof(t *testing.T) {
	wall := func(from, to float64) plane.Ring {
		return plane.Ring{{from, 500}, {to, 500}, {to, 800}, {from, 800}}
	}
	for _, test := range []struct {
		name  string
		walls []plane.Ring
		want  string
	}{
		{"one from side to side", []plane.Ring{wall(0, 3000)}, "0..3000"},
		{"two that nearly meet", []plane.Ring{wall(0, 1500), wall(1503, 3000)}, "0..1503 1503..3000"},
		{"two with a gap", []plane.Ring{wall(0, 1500), wall(1510, 3000)}, "0..1500 1510..3000"},
		{"what closes the side meets its ends", []plane.Ring{wall(60, 2920)}, "0..3000"},
		{"its ends are further in", []plane.Ring{wall(120, 2880)}, "120..2880"},
		{"one that runs away at 75 degrees", []plane.Ring{{{1000, 300}, {1300, 1420}, {1100, 1420}, {800, 300}}}, "800..1000 1000..1300"},
		{"the side of one that runs away at 84 degrees", []plane.Ring{{{1000, 300}, {1120, 1440}, {920, 1440}, {800, 300}}}, "800..1000"},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := &work{Kit: plane.NewKit(t.Context())}
			var fronts []front
			for _, r := range test.walls {
				fronts = append(fronts, front{"s", r})
			}
			var got []string
			for _, c := range w.covers(plane.Ring{{0, 0}, {3000, 0}, {3000, 2000}, {0, 2000}}, 0, fronts, plane.Plane{}, "") {
				got = append(got, fmt.Sprintf("%.0f..%.0f", c.from, c.to))
			}
			if s := strings.Join(got, " "); s != test.want {
				t.Errorf("walls at %s, want %s", s, test.want)
			}
		})
	}
}

// A corner of two walls keeps its shape when a thin sheet beside it is cut off, however little that is of the piece.
func TestWithoutSheet(t *testing.T) {
	w := &work{Kit: plane.NewKit(t.Context())}
	between := plane.Polygon(plane.Ring{{0, 0}, {5000, 0}, {5000, 300}, {0, 300}})
	for _, test := range []struct {
		sheet, want float64 // m² of the piece in front of the wall, and of what is left
	}{
		{0, 0.09}, {0.0005, 0.0905}, {0.002, 0.09}, {0.03, 0.09}, {0.2, 0.09},
	} {
		high := 300 + test.sheet*1e6/300
		piece := plane.Polygon(plane.Ring{{0, 0}, {300, 0}, {300, high}, {0, high}})
		left := 0.0
		for _, s := range w.withoutSheet(piece, between) {
			left += s.Area() / 1e6
		}
		if math.Abs(left-test.want) > 1e-6 {
			t.Errorf("with %.4f m² in front of the wall %.4f m² are left, want %.4f", test.sheet, left, test.want)
		}
	}
}
