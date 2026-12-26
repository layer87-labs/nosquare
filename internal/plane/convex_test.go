package plane

import (
	"context"
	"math"
	"testing"
)

func solid(kit *Kit, plan Ring, low, high float64) []Convex {
	var bottom, top []P3
	for _, p := range plan {
		bottom, top = append(bottom, p.At(low)), append(top, p.At(high))
	}
	return kit.Convex(bottom, top)
}

func box(x0, y0, z0, x1, y1, z1 float64) Convex {
	return solid(NewKit(context.Background()), Ring{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}, z0, z1)[0]
}

func volume(list ...Convex) (v float64) {
	const n = 20 // slices
	for _, x := range list {
		low, high := x.Bounds()
		for i := range n {
			z := low[2] + (float64(i)+0.5)/n*(high[2]-low[2])
			v += Polygon(x.Section(Plane{C: z})).Area() * (high[2] - low[2]) / n
		}
	}
	return v
}

func close(t *testing.T, what string, got, want, off float64) {
	t.Helper()
	if math.IsNaN(got) || math.Abs(got-want) > off {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func TestSolidsAsBodiesWithoutDents(t *testing.T) {
	kit := NewKit(context.Background())
	corner := Ring{{0, 0}, {300, 0}, {300, 100}, {100, 100}, {100, 300}, {0, 300}}
	parts := solid(kit, corner, 0, 100)
	if len(parts) < 2 {
		t.Fatalf("%d bodies for a corner", len(parts))
	}
	close(t, "volume of the corner", volume(parts...), 5e6, 1)
	for _, x := range parts {
		if x.Enters(P3{200, 200, -10}, P3{200, 200, 200}) {
			t.Error("the dent is filled")
		}
	}
	if x := solid(kit, Ring{{0, 0}, {100, 0}, {100, 50}, {0, 50}}, 0, 10); len(x) != 1 {
		t.Errorf("%d bodies for a box", len(x))
	}
	// the ends of a beam stand upright
	upright := kit.Convex([]P3{{0, 0, 0}, {0, 100, 0}, {0, 100, 100}, {0, 0, 100}}, []P3{{500, 0, 400}, {500, 100, 400}, {500, 100, 500}, {500, 0, 500}})
	if len(upright) != 1 {
		t.Fatalf("%d bodies for a leaning beam", len(upright))
	}
	if upright[0].Enters(P3{0, 50, 200}, P3{0, 50, 400}) || !upright[0].Enters(P3{250, 50, 0}, P3{250, 50, 1000}) {
		t.Error("a leaning beam is taken for its box")
	}
	if n := len(kit.Convex(make([]P3, 2), make([]P3, 2))) + len(kit.Convex(make([]P3, 4), make([]P3, 3))); n != 0 {
		t.Errorf("%d bodies out of nothing", n)
	}
	for _, x := range kit.Convex(make([]P3, 4), make([]P3, 4)) {
		if !x.Empty() {
			t.Error("a point is a body")
		}
	}
}

func TestCutsThroughABody(t *testing.T) {
	x := box(0, 0, 0, 100, 100, 100)
	slope := Plane{A: 1, C: 0} // z = x: half of the box is above it
	over := x.Over(slope, 0)
	close(t, "above a slope", volume(over), 5e5, 2000)
	close(t, "its plan", Polygon(over.Plan()).Area(), 1e4, 0.1)
	over = x.Over(slope, 50)
	close(t, "plan of what is 50 above", Polygon(over.Plan()).Area(), 5e3, 0.1)
	if y := x.Over(slope, 100); !y.Empty() && Polygon(y.Plan()).Area() > 0.1 {
		t.Error("it stands out more than it can")
	}
	close(t, "in a triangle", volume(x.Column(Ring{{0, 0}, {100, 0}, {0, 100}})), 5e5, 1)
	close(t, "cut by a slope", Polygon(x.Section(Plane{A: 0.5, C: 80})).Area(), 4e3, 0.1)
	if x.Section(Plane{C: 200}) != nil {
		t.Error("a plane above it cuts it")
	}
}

func TestHowFarBodiesAreApartOrInside(t *testing.T) {
	x := box(0, 0, 0, 100, 100, 100)
	for _, c := range []struct {
		name string
		a, b P3
		gap  float64
	}{
		{"through it", P3{-50, 50, 50}, P3{150, 50, 50}, 0},
		{"above it", P3{-50, 50, 130}, P3{150, 50, 130}, 30},
		{"ends in front of it", P3{50, 50, 140}, P3{50, 50, 300}, 40},
		{"beside an edge", P3{130, -50, 140}, P3{130, 150, 140}, 50},
		{"beside a corner", P3{101, 102, 102}, P3{200, 200, 200}, 3},
		{"along a side", P3{-50, 50, 100}, P3{150, 50, 100}, 0},
	} {
		close(t, c.name, x.Gap(c.a, c.b), c.gap, 0.001)
	}
	if x.Enters(P3{-50, 50, 100}, P3{150, 50, 100}) {
		t.Error("what only touches goes through")
	}
	from, to, ok := x.Span(P3{-100, 50, 50}, P3{300, 50, 50})
	if !ok {
		t.Fatal("it does not go through")
	}
	close(t, "from", from*400, 100, 1)
	close(t, "to", to*400, 200, 1)
	for _, c := range []struct {
		name string
		y    Convex
		want float64
	}{
		{"10 deep", box(90, 0, 0, 200, 100, 100), 10},
		{"touches", box(100, 0, 0, 200, 100, 100), 0},
		{"apart", box(300, 0, 0, 400, 100, 100), 0},
		{"at an edge", box(95, 0, 97, 200, 100, 200), 3},
	} {
		close(t, c.name, x.Inside(&c.y), c.want, 0.001)
		close(t, c.name+", the other way round", c.y.Inside(&x), c.want, 0.001)
	}
	// the box around a leaning board covers what its edge does not reach
	board := Around([]P3{{0, 0, 0}, {10, 0, 0}, {10, 100, 0}, {0, 100, 0}}, []P3{{500, 0, 500}, {510, 0, 500}, {510, 100, 500}, {500, 100, 500}})
	under := box(200, 0, 0, 300, 100, 150)
	close(t, "under a leaning board", board.Inside(&under), 0, 0)
	under = box(200, 0, 0, 300, 100, 250)
	if d := board.Inside(&under); d <= 0 {
		t.Error("it is not found in a leaning board")
	}
}

func TestNearestPlacesOfTwoPieces(t *testing.T) {
	for _, c := range []struct {
		a, b, c, d P3
		want       float64
	}{
		{P3{0, 0, 0}, P3{100, 0, 0}, P3{50, -50, 10}, P3{50, 50, 10}, 10},
		{P3{0, 0, 0}, P3{100, 0, 0}, P3{0, 5, 0}, P3{100, 5, 0}, 5},
		{P3{0, 0, 0}, P3{0, 0, 0}, P3{30, 40, 0}, P3{30, 40, 0}, 50},
		{P3{0, 0, 0}, P3{100, 0, 0}, P3{110, 10, 0}, P3{200, 100, 0}, math.Sqrt2 * 10},
	} {
		p, q := Nearest3(c.a, c.b, c.c, c.d)
		close(t, "distance", Dist3(p, q), c.want, 0.001)
	}
}
