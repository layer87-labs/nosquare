package plane

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// noneAcross fails when a triangle reaches over a line, and tells the area the triangles cover, in mm².
func noneAcross(t *testing.T, facets [][]P3, lines [][]P3) float64 {
	t.Helper()
	area := 0.0
	for _, f := range facets {
		area += PlanRing(f).DoubleArea() / 2
		for i := range f {
			a, b := f[i].Plan(), f[(i+1)%3].Plan()
			for _, l := range lines {
				for j := 1; j < len(l); j++ {
					c, d := l[j-1].Plan(), l[j].Plan()
					side := func(p, q, r P2) float64 { return q.Sub(p).Cross(r.Sub(p)) }
					if side(a, b, c)*side(a, b, d) < 0 && side(c, d, a)*side(c, d, b) < 0 {
						t.Errorf("%v-%v crosses %v-%v", a, b, c, d)
					}
				}
			}
		}
	}
	return area
}

func TestAStepIsNotARamp(t *testing.T) {
	kit := NewKit(t.Context())
	ring := []P3{{0, 0, 0}, {10000, 0, 0}, {10000, 5000, 0}, {10000, 5200, 1000}, {10000, 20000, 1000}, {0, 20000, 1000}, {0, 5200, 1000}, {0, 5000, 0}}
	top, foot := []P3{{0, 5200, 1000}, {10000, 5200, 1000}}, []P3{{0, 5000, 0}, {10000, 5000, 0}}
	// without the lines the point in the middle would reach over them
	facets, lost := kit.Stepped(ring, []P3{{5000, 4900, 0}, {5000, 5300, 1000}}, [][]P3{top, foot})
	if kit.Err() != nil || len(lost) != 0 {
		t.Fatal(kit.Err(), lost)
	}
	s := NewSurface(facets)
	for _, c := range []struct{ y, z float64 }{{100, 0}, {4999, 0}, {5100, 500}, {5201, 1000}, {19000, 1000}} {
		for _, x := range []float64{10, 3000, 5000, 9990} {
			if z := s.Z(P2{x, c.y}); math.Abs(z-c.z) > 6 {
				t.Errorf("at %v, %v: %v instead of %v", x, c.y, z, c.z)
			}
		}
	}
	noneAcross(t, facets, [][]P3{top, foot})
}

func TestLinesThatCannotBeKept(t *testing.T) {
	kit := NewKit(t.Context())
	bend := []P3{{0, 0, 0}, {9000, 0, 0}, {9000, 9000, 0}, {6000, 9000, 0}, {6000, 3000, 0}, {3000, 3000, 0}, {3000, 9000, 0}, {0, 9000, 0}}
	lines := [][]P3{
		{{1000, 1000, 0}, {8000, 1000, 0}},
		{{4000, 500, 0}, {4000, 2000, 0}},  // across the first
		{{1500, 8000, 0}, {7500, 8000, 0}}, // out of the ring and in again
		{{1000, 2000, 0}, {2000, 2000, 0}, {2000, 7000, 0}},
	}
	facets, lost := kit.Stepped(bend, nil, lines)
	if kit.Err() != nil || !slices.Equal(lost, []int{1, 2}) {
		t.Fatal(kit.Err(), lost)
	}
	if area := noneAcross(t, facets, [][]P3{lines[0], lines[3]}); math.Abs(area-63e6) > 1 {
		t.Error("area", area)
	}
}

func TestRandomLinesAreKept(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	for round := range 300 {
		kit := NewKit(t.Context())
		at := func() P3 { return P3{float64(1 + r.IntN(19)), float64(1 + r.IntN(19)), 0} } // many on one line, many twice
		var inside []P3
		var lines [][]P3
		for range r.IntN(30) {
			inside = append(inside, at())
		}
		for range 1 + r.IntN(6) {
			lines = append(lines, []P3{at(), at(), at()})
		}
		facets, lost := kit.Stepped([]P3{{0, 0, 0}, {20, 0, 0}, {20, 20, 0}, {0, 20, 0}}, inside, lines)
		if kit.Err() != nil {
			t.Fatal(round, kit.Err())
		}
		var kept [][]P3
		for i, l := range lines {
			if !slices.Contains(lost, i) {
				kept = append(kept, l)
			}
		}
		if slices.Contains(lost, 0) {
			t.Error(round, "the first line has nothing in its way", lines[0])
		}
		if area := noneAcross(t, facets, kept); math.Abs(area-400) > 1e-6 {
			t.Error(round, "area", area)
		}
	}
}

// Each panic that is caught holds a stack. Of thousands only the first ones are kept.
func TestOnlyTheFirstDefectsAreKept(t *testing.T) {
	k := NewKit(t.Context())
	for i := range 3 * MostDefects {
		if err := k.Try(func() { panic(i) }); err == nil {
			t.Fatal("a panic went by")
		}
	}
	if len(k.Defects) != MostDefects || k.Err() != nil {
		t.Errorf("%d are kept, %v", len(k.Defects), k.Err())
	}
}
