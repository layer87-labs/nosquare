package draw

import (
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
)

// besideTheRoof lists the thin lines behind the cut of the terraced house that go past its outer walls or over its ridge.
// The house is not square: its eaves and its ridge run up to half a metre to the side on the way to the back.
func besideTheRoof(t *testing.T, change func(*geometry.Geometry)) [][]p2 {
	t.Helper()
	g := load(t, "terraced-house")
	if change != nil {
		change(g)
	}
	s := named(t, sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"section"}, Section: &[2][2]float64{{2600, -2000}, {2600, 13000}}, Scale: 50}), "section-a")
	var cuts []line
	var result [][]p2
	for _, x := range s.Drawing.Flat() {
		if path, ok := x.(Path); ok && path.Style.Layer == "A-SECTION" {
			cuts = append(cuts, append(slices.Clone(path.Points), path.Points[0]))
		}
	}
	for _, x := range s.Drawing.Flat() {
		path, ok := x.(Path)
		if !ok || path.Style.Layer != "A-BEYOND" {
			continue
		}
		if slices.ContainsFunc(path.Points, func(p p2) bool {
			outside := p[1] > 5300 && p[1] < 11300 && (p[0] < 1950 || p[0] > 12800) // over the upper storey, beside its walls
			return (outside || p[1] > 11150 && p[1] < 11250) && !slices.ContainsFunc(cuts, func(l line) bool { return l.Distance(p) < 20 })
		}) {
			result = append(result, path.Points)
		}
	}
	return result
}

func TestARoofThatRunsAskewShowsOnlyItsProfile(t *testing.T) {
	if lines := besideTheRoof(t, nil); len(lines) > 0 {
		t.Error(lines)
	}
}

// The same when its eaves and its ridge rise on the way, by some centimetres in a house.
func TestARoofWhoseEavesRiseShowsOnlyItsProfile(t *testing.T) {
	for _, rise := range []float64{0.005, 0.012, 0.03} {
		lines := besideTheRoof(t, func(g *geometry.Geometry) {
			for _, r := range g.Roofs {
				for _, x := range r.Planes {
					for _, ring := range [][]geometry.Point3{x.Ring, x.Underside} {
						for i := range ring {
							ring[i][2] += rise * (ring[i][0] - 2600)
						}
					}
				}
			}
		})
		if len(lines) > 0 {
			t.Errorf("%v: %v", rise, lines)
		}
	}
}

// What is something else behind the cut stays: a lower roof of its own that begins further back, and a part of the same
// roof that juts out there.
func TestOtherEavesBehindTheCutStay(t *testing.T) {
	other := func(g *geometry.Geometry) {
		for _, ring := range [][]geometry.Point3{{{100, -900, 5400}, {1700, -850, 5400}, {1700, 300, 6000}, {100, 250, 6000}}} {
			var below []geometry.Point3
			for _, p := range ring {
				p[2] -= 200
				below = append(below, p)
			}
			roof := *g.Roofs[0]
			roof.ID, roof.Planes = "e-other", []geometry.RoofPlane{{ID: "top", Ring: ring, Underside: below}}
			g.Roofs = append(g.Roofs, &roof)
		}
	}
	wing := func(g *geometry.Geometry) { // beyond x 1500 the front eaves are 600 mm further out, on the same slope
		x := &g.Roofs[0].Planes[0]
		for _, r := range []*[]geometry.Point3{&x.Ring, &x.Underside} {
			ring := *r
			a, b := ring[0], ring[1]
			at := func(x, out float64) geometry.Point3 {
				y := a[1] + (b[1]-a[1])*(x-a[0])/(b[0]-a[0])
				return geometry.Point3{x, y - out, a[2] - out}
			}
			*r = append([]geometry.Point3{at(a[0], 600), at(1500, 600), at(1500, 0), b}, ring[2:]...)
		}
	}
	for name, change := range map[string]func(*geometry.Geometry){"another roof": other, "a wing of the same roof": wing} {
		found := slices.ContainsFunc(besideTheRoof(t, change), func(l []p2) bool {
			return slices.ContainsFunc(l, func(p p2) bool { return p[0] < 1300 })
		})
		if !found {
			t.Errorf("%s is not drawn", name)
		}
	}
}

// A gutter shows its profile where it is cut, at the height it has there, and not once more at its far end.
func TestAGutterShowsItsProfileAtTheCut(t *testing.T) {
	g := load(t, "terraced-house")
	from := load(t, "detached-house")
	for _, s := range from.Systems {
		for _, x := range s.Segments {
			if x.ID == "g-gutter-south" {
				gutter := *x
				gutter.Polyline = []geometry.Point3{{0, -430, 5600}, {5200, -280, 5500}}
				system := *s
				system.Segments, system.Nodes = []*geometry.Segment{&gutter}, nil
				g.Systems = append(g.Systems, &system)
			}
		}
	}
	s := named(t, sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"section"}, Section: &[2][2]float64{{2600, -2000}, {2600, 13000}}, Scale: 50}), "section-a")
	low, high := 1e9, -1e9
	for _, x := range s.Drawing.Flat() {
		if path, ok := x.(Path); ok && path.Style.Layer == "A-BEYOND" {
			for _, p := range path.Points {
				if p[0] < 1690 && p[1] > 5300 && p[1] < 5700 {
					low, high = min(low, p[1]), max(high, p[1])
				}
			}
		}
	}
	if high < 5545 || high > 5555 || low < 5470 {
		t.Errorf("a gutter from %.0f to %.0f, want its upper edge at 5550", low, high)
	}
}

// Behind a section along the eaves the slope rises to the back. It is no edge that runs askew, however flat it is: the
// slope and its far end stay to be seen. The same in a house that is a little askew itself.
func TestAFlatSlopeBehindTheCutStays(t *testing.T) {
	for _, degrees := range []float64{1, 3, 10, 14} {
		for _, askew := range []float64{0, 0.02} {
			g := load(t, "terraced-house")
			rise := math.Tan(degrees * math.Pi / 180)
			at := func(x, y, down float64) geometry.Point3 {
				return geometry.Point3{x + askew*y, y, 12500 + y*rise - down}
			}
			roof := *g.Roofs[0]
			roof.Planes = []geometry.RoofPlane{{
				ID:        "top",
				Ring:      []geometry.Point3{at(-300, 0, 0), at(5500, 0, 0), at(5500, 9000, 0), at(-300, 9000, 0)},
				Underside: []geometry.Point3{at(-300, 0, 200), at(5500, 0, 200), at(5500, 9000, 200), at(-300, 9000, 200)},
			}}
			g.Roofs = []*geometry.Roof{&roof}
			s := named(t, sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"section"}, Section: &[2][2]float64{{-2000, 3000}, {8000, 3000}}, Scale: 50}), "section-a")
			highest := 0.0
			for _, x := range s.Drawing.Flat() {
				if path, ok := x.(Path); ok && path.Style.Layer == "A-BEYOND" {
					for _, p := range path.Points {
						highest = max(highest, p[1])
					}
				}
			}
			if want := 12500 + 9000*rise; math.Abs(highest-want) > 5 {
				t.Errorf("%.0f degrees, askew %.2f: the roof is seen up to %.0f, want %.0f", degrees, askew, highest, want)
			}
		}
	}
}
