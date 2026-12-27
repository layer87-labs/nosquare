package plane

import (
	"context"
	"math"
	"math/rand/v2"
	"testing"
)

func solid(kit *Kit, plan Ring, low, high float64) []Convex {
	var bottom, top []P3
	for _, p := range plan {
		bottom, top = append(bottom, p.At(low)), append(top, p.At(high))
	}
	bodies, _ := kit.Convex(bottom, top)
	return bodies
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
	upright, _ := kit.Convex([]P3{{0, 0, 0}, {0, 100, 0}, {0, 100, 100}, {0, 0, 100}}, []P3{{500, 0, 400}, {500, 100, 400}, {500, 100, 500}, {500, 0, 500}})
	if len(upright) != 1 {
		t.Fatalf("%d bodies for a leaning beam", len(upright))
	}
	if upright[0].Enters(P3{0, 50, 200}, P3{0, 50, 400}) || !upright[0].Enters(P3{250, 50, 0}, P3{250, 50, 1000}) {
		t.Error("a leaning beam is taken for its box")
	}
	few, _ := kit.Convex(make([]P3, 2), make([]P3, 2))
	other, _ := kit.Convex(make([]P3, 4), make([]P3, 3))
	if n := len(few) + len(other); n != 0 {
		t.Errorf("%d bodies out of nothing", n)
	}
	points, _ := kit.Convex(make([]P3, 4), make([]P3, 4))
	for _, x := range points {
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

// towards is the distance of a point from a triangle (C. Ericson, Real-Time Collision Detection, 5.1.5).
func towards(p, a, b, c P3) float64 {
	ab, ac, ap := sub3(b, a), sub3(c, a), sub3(p, a)
	d1, d2 := dot3(ab, ap), dot3(ac, ap)
	bp, cp := sub3(p, b), sub3(p, c)
	d3, d4, d5, d6 := dot3(ab, bp), dot3(ac, bp), dot3(ab, cp), dot3(ac, cp)
	va, vb, vc := d3*d6-d5*d4, d5*d2-d1*d6, d1*d4-d3*d2
	switch {
	case d1 <= 0 && d2 <= 0:
		return Dist3(p, a)
	case d3 >= 0 && d4 <= d3:
		return Dist3(p, b)
	case vc <= 0 && d1 >= 0 && d3 <= 0:
		return Dist3(p, along3(a, d1/(d1-d3), ab))
	case d6 >= 0 && d5 <= d6:
		return Dist3(p, c)
	case vb <= 0 && d2 >= 0 && d6 <= 0:
		return Dist3(p, along3(a, d2/(d2-d6), ac))
	case va <= 0 && d4-d3 >= 0 && d5-d6 >= 0:
		return Dist3(p, along3(b, (d4-d3)/(d4-d3+d5-d6), sub3(c, b)))
	}
	return Dist3(p, along3(along3(a, vb/(va+vb+vc), ab), vc/(va+vb+vc), ac))
}

// apart is the distance of a line from a body, found by halving: along a line the distance from a body without dents falls
// and then rises.
func apart(x *Convex, a, b P3) float64 {
	at := func(t float64) float64 {
		p, inside, least := along3(a, t, sub3(b, a)), true, math.Inf(1)
		for i, f := range x.faces {
			inside = inside && dot3(x.sides[i].n, p) <= x.sides[i].d
			for k := 1; k+1 < len(f); k++ {
				least = min(least, towards(p, f[0], f[k], f[k+1]))
			}
		}
		if inside {
			return 0
		}
		return least
	}
	from, to := 0.0, 1.0
	for range 100 {
		if s, t := from+(to-from)/3, to-(to-from)/3; at(s) < at(t) {
			to = t
		} else {
			from = s
		}
	}
	return at((from + to) / 2)
}

func TestHowFarALineIsFromALeaningBody(t *testing.T) {
	// a rafter that rises 4 in 5: below its middle, away from the ends
	rafter := Around([]P3{{0, 0, 0}, {80, 0, 0}, {80, 5000, 4000}, {0, 5000, 4000}}, []P3{{0, 0, 280}, {80, 0, 280}, {80, 5000, 4280}, {0, 5000, 4280}})
	for _, c := range []struct {
		a, b P3
		want float64
	}{
		{P3{40, 4970, 900}, P3{40, 4970, 1000}, 2323}, // 2976 mm below the end, at right angles to the slope
		{P3{40, 2500, 1500}, P3{40, 2500, 1900}, 78},
		{P3{40, 2500, 2380}, P3{40, 2500, 4000}, 78},
	} {
		if got := rafter.Gap(c.a, c.b); math.Abs(got-c.want) > 1 {
			t.Errorf("%v to %v: %v, want %v", c.a, c.b, got, c.want)
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	place := func(size float64) P3 {
		return P3{(r.Float64() - 0.5) * size, (r.Float64() - 0.5) * size, (r.Float64() - 0.5) * size}
	}
	for n := range 1500 {
		run, side, up := place(4000), place(400), place(400) // a leaning block with parallel sides
		var bottom, top []P3
		for _, p := range []P3{{}, side, along3(side, 1, run), run} {
			bottom, top = append(bottom, p), append(top, along3(p, 1, up))
		}
		x := Around(bottom, top)
		if x.Empty() || len(x.sides) < 6 {
			continue
		}
		a, b := place(5000), place(5000)
		if got, want := x.Gap(a, b), apart(&x, a, b); math.Abs(got-want) > 1 {
			t.Fatalf("%d: %v to %v is %v from %v, want %v", n, a, b, got, x.Corners, want)
		}
	}
}

// The faces of two round bars that cross say that they meet; only an axis across their edges tells that they do not.
func TestBarsThatCrossEdgeOnEdge(t *testing.T) {
	bar := func(z float64, across bool) Convex {
		var from, to []P3
		for _, c := range []P2{{10, 0}, {0, 10}, {-10, 0}, {0, -10}} {
			a, b := P3{-100, c[0], z + c[1]}, P3{100, c[0], z + c[1]}
			if across {
				a, b = P3{c[0], -100, z + c[1]}, P3{c[0], 100, z + c[1]}
			}
			from, to = append(from, a), append(to, b)
		}
		return Around(from, to)
	}
	low := bar(0, false)
	for z, want := range map[float64]float64{18: 2, 21: 0} {
		high := bar(z, true)
		close(t, "how deep", low.Inside(&high), want, 0.001)
	}
}

func TestClipIsWhatTwoRingsHaveInCommon(t *testing.T) {
	kit, r := NewKit(context.Background()), rand.New(rand.NewPCG(3, 4))
	some := func() Ring {
		var points []P2
		for range 3 + r.IntN(12) {
			points = append(points, P2{r.Float64() * 1000, r.Float64() * 1000}.Round())
		}
		return Hull(points...).Outline()
	}
	met := 0
	for range 500 {
		a, b := some(), some()
		want := kit.Intersection(Polygon(a), Polygon(b)).Area()
		got := math.Abs(Clip(a, b).DoubleArea()) / 2
		if math.Abs(got-want) > 300 { // the other one rounds its corners
			t.Fatalf("%v and %v share %v, want %v", a, b, got, want)
		}
		if want > 0 {
			met++
		}
	}
	if met < 200 || kit.Err() != nil {
		t.Errorf("%d meet, %v", met, kit.Err())
	}
}
