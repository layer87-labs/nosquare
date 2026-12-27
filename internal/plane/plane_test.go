package plane

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/peterstace/simplefeatures/geom"

	"github.com/layer87-labs/nosquare/fault"
)

func rect(x0, y0, x1, y1 float64) Ring { return Ring{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}} }

func TestRoundLikePrintedDecimals(t *testing.T) {
	for _, test := range []struct {
		value  float64
		digits int
		want   float64
	}{{0.25, 1, 0.2}, {0.35, 1, 0.3}, {2.675, 2, 2.67}, {-1.25, 1, -1.2}, {1e15 + 0.3, 1, 1e15 + 0.3}, {-0.04, 1, 0}} {
		if got := Round(test.value, test.digits); math.Abs(got-test.want) > 0.05 {
			t.Errorf("Round(%v, %d) = %v, want %v", test.value, test.digits, got, test.want)
		}
	}
}

func TestCleanRemovesASpikeButKeepsAnAcuteCorner(t *testing.T) {
	cut := Ring{{0, 0}, {3000, 0}, {3000, 200}, {5000, 200.3}, {0, 200}}
	if got := cut.Clean(); !slices.Equal(got, rect(0, 0, 3000, 200)) {
		t.Errorf("%v", got)
	}
	wedge := Ring{{0, 0}, {3000, 0}, {3000, 40}, {0, 20}}
	if got := wedge.Clean(); !slices.Equal(got, wedge) {
		t.Errorf("%v", got)
	}
}

func TestOffsetKeepsCornersSharp(t *testing.T) {
	k := NewKit(t.Context())
	if got := k.Offset(Polygon(rect(0, 0, 1000, 500)), 10).Outline(); !slices.Equal(got, rect(-10, -10, 1010, 510)) {
		t.Errorf("%v", got)
	}
}

func TestWithoutHolesCoversTheSameArea(t *testing.T) {
	k := NewKit(t.Context())
	plate := k.Difference(Polygon(rect(0, 0, 1000, 1000)), Polygon(rect(200, 200, 400, 400)))
	plate = k.Difference(plate, Polygon(rect(600, 600, 900, 700)))
	sum := 0.0
	for _, p := range k.WithoutHoles(plate) {
		if len(p.Rings()) != 1 {
			t.Error("a piece has a hole")
		}
		sum += p.Area()
	}
	if want := 1e6 - 4e4 - 3e4; math.Abs(sum-want) > 1 {
		t.Errorf("%v, want %v", sum, want)
	}
}

func TestSoundKeepsTheLargerSideOfACrossing(t *testing.T) {
	k := NewKit(t.Context())
	got := k.Sound(Ring{{0, 0}, {4000, 0}, {0, 3000}, {2000, 3000}}).Area() // crosses at (1333.3, 2000)
	if math.Abs(got-4e6) > 1 || k.Err() != nil {
		t.Errorf("%v %v", got, k.Err())
	}
}

func TestSurfaceBetweenThreePointsIsAPlane(t *testing.T) {
	k := NewKit(t.Context())
	pts := []P3{{0, 0, 0}, {4000, 0, 40}, {4000, 3000, 40}, {0, 3000, 0}}
	s := NewSurface(k.Facets(pts, nil, nil))
	if got := s.Z(P2{1000, 1500}); math.Abs(got-10) > 1e-6 {
		t.Errorf("%v, want 10", got)
	}
}

func TestFarPointsAreRefused(t *testing.T) {
	k := NewKit(t.Context())
	k.At("w-far")
	k.Offset(Polygon(rect(0, 0, 1e12, 10)), 1)
	if !errors.Is(k.Err(), &fault.Error{Code: fault.Geometry}) {
		t.Errorf("%v", k.Err())
	}
}

// combine checks that the areas of two outlines add up, however they cross themselves and each other.
func combine(t *testing.T, k *Kit, a, b Ring) (s, o, either Shape) {
	t.Helper()
	s, o = k.Union(Polygon(a)), k.Union(Polygon(b))
	both, either, rest := k.Intersection(Polygon(a), Polygon(b)), k.Union(Polygon(a), Polygon(b)), k.Difference(Polygon(a), Polygon(b))
	if k.Err() != nil {
		return s, o, either
	}
	// corners move by up to one step of the grid
	moved := 0.0
	for _, r := range []Ring{a, b} {
		for i, p := range r {
			moved += 1e-6 * Dist(p, r[(i+1)%len(r)])
		}
	}
	if d := both.Area() + either.Area() - s.Area() - o.Area(); math.Abs(d) > 1e-3*(1+either.Area())+moved {
		t.Errorf("%v and %v: areas are off by %v", a, b, d)
	}
	if d := both.Area() + rest.Area() - s.Area(); math.Abs(d) > 1e-3*(1+s.Area())+moved {
		t.Errorf("%v and %v: difference is off by %v", a, b, d)
	}
	return s, o, either
}

// On a grid this small most outlines touch, retrace or cross themselves, and sides lie on each other.
func TestAreasOfTangledOutlinesAddUp(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	ring := func() (r Ring) {
		for range 3 + random.IntN(8) {
			r = append(r, P2{float64(random.IntN(5)) * 100, float64(random.IntN(5)) * 100})
		}
		return r
	}
	for range 1000 {
		k := NewKit(t.Context())
		combine(t, k, ring(), ring())
		if k.Err() != nil {
			t.Fatal(k.Err())
		}
	}
}

// The origin comes out of a computation as 0 or as -0; results used to differ from run to run.
func TestCornersAtMinusZeroGiveTheSameAreaEveryTime(t *testing.T) {
	a := Polygon(Ring{{0, 0}, {102.4, 0}, {0, 3005.2}, {2560, 409.6}})
	b := Polygon(Ring{{-694, 0}, {10, 0}, {0, 409.6}, {0, -694}})
	for range 200 {
		k := NewKit(t.Context())
		if got := k.Intersection(a, b).Area(); math.Abs(got-7.97) > 0.01 || k.Err() != nil {
			t.Fatalf("%v, want 7.97, %v", got, k.Err())
		}
	}
	k := NewKit(t.Context())
	k.Difference(Box(P2{-1, -1}, P2{1, 1}), Box(P2{-1e-7, -1e-7}, P2{1, 1})).g.TransformXY(func(p geom.XY) geom.XY {
		if p.X == 0 && math.Signbit(p.X) || p.Y == 0 && math.Signbit(p.Y) {
			t.Errorf("minus zero in %v", p)
		}
		return p
	})
}

func TestOutlineOfNothingButCrossingsIsRefused(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	var r Ring
	for range 5000 {
		r = append(r, P2{random.Float64() * 1e5, random.Float64() * 1e5})
	}
	k := NewKit(t.Context())
	k.Offset(Polygon(r), 10)
	if !errors.Is(k.Err(), &fault.Error{Code: fault.Limit}) {
		t.Errorf("%v", k.Err())
	}
}

// FuzzShapes combines two rings of any form: crossing themselves, without area, with points on top of each other.
func FuzzShapes(f *testing.F) {
	seed := func(numbers ...int16) (data []byte) {
		for _, n := range numbers {
			data = binary.LittleEndian.AppendUint16(data, uint16(n))
		}
		return data
	}
	f.Add(seed(0, 0, 100, 0, 100, 100, 0, 100), seed(50, 50, 150, 50, 150, 150, 50, 150), int16(20))
	f.Add(seed(0, 0, 100, 100, 100, 0, 0, 100), seed(0, 0, 100, 0, 50, 0), int16(-5))
	f.Add(seed(0, 0, 10, 0, 10, 10, 0, 0, 0, 10), seed(0, 0, 0, 0, 0, 0), int16(1))
	f.Fuzz(func(t *testing.T, first, second []byte, distance int16) {
		if len(first) > 256 || len(second) > 256 {
			return
		}
		ring := func(data []byte) (r Ring) {
			for ; len(data) >= 4; data = data[4:] {
				x, y := int16(binary.LittleEndian.Uint16(data)), int16(binary.LittleEndian.Uint16(data[2:]))
				r = append(r, P2{float64(x) / 10, float64(y) / 10})
			}
			return r.Clean()
		}
		a, b := ring(first), ring(second)
		if len(a) < 3 || len(b) < 3 {
			return
		}
		k := NewKit(t.Context())
		s, o, either := combine(t, k, a, b)
		k.Offset(either, float64(distance)/10)
		k.WithoutHoles(either)
		var pts []P3
		for i, p := range a {
			pts = append(pts, p.At(float64(i%3)))
		}
		k.Facets(pts, nil, []Shape{o})
		s.Inside()
		s.Deviation(o)
	})
}

// A pier of a wall that ends at the roof has a spike that is cut off: its corner must not be there twice.
func TestASpikeLeavesNoCornerTwice(t *testing.T) {
	ring := Ring{{0, 0}, {100, 0}, {100, 50}, {100, 200}, {100, 50}, {0, 50}}
	clean := ring.Clean()
	for i, p := range clean {
		if p == clean[(i+1)%len(clean)] {
			t.Errorf("%v is there twice in %v", p, clean)
		}
	}
	if len(clean) != 4 || clean.DoubleArea() != 10000 {
		t.Errorf("%v", clean)
	}
}

func TestACornerThatIsThereTwiceIsNoCrossing(t *testing.T) {
	k := NewKit(t.Context())
	ring := []P3{{0, 0, 0}, {300, 0, 0}, {300, 0, 0}, {300, 300, 0}, {100, 100, 0}, {0, 300, 0}, {0, 0, 0}}
	triangles, exact := k.Ends(ring, ring)
	area := 0.0
	for _, x := range triangles {
		area += math.Abs(Ring{ring[x[0]].Plan(), ring[x[1]].Plan(), ring[x[2]].Plan()}.DoubleArea()) / 2
	}
	if !exact || k.Err() != nil || math.Abs(area-PlanRing(ring).SquareMetres()*1e6) > 1 {
		t.Errorf("%v, exact %v, area %v, %v", triangles, exact, area, k.Err())
	}
}

func TestWhatCannotBeTakenApartIsTakenAsAWhole(t *testing.T) {
	k := NewKit(t.Context())
	low := []P3{{0, 0, 0}, {300, 300, 0}, {300, 0, 0}, {0, 300, 0}, {150, 400, 0}} // crosses itself
	high := make([]P3, len(low))
	for i, p := range low {
		high[i] = p.Plan().At(100)
	}
	bodies, exact := k.Convex(low, high)
	if exact || len(bodies) != 1 || k.Err() != nil {
		t.Fatalf("%d bodies, exact %v, %v", len(bodies), exact, k.Err())
	}
	for _, p := range low {
		if !bodies[0].Enters(p.Plan().At(-10), p.Plan().Add(0.01, Mid(low[0].Plan(), low[1].Plan()).Sub(p.Plan())).At(110)) {
			t.Errorf("%v lies outside", p)
		}
	}
}

func TestTryKeepsTheRestGoing(t *testing.T) {
	broken, wrong := errors.New("broken"), errors.New("wrong")
	k := NewKit(t.Context())
	k.At("before")
	if err := k.Try(func() { k.At("x"); k.Broken(broken) }); err != broken || k.Err() != nil {
		t.Errorf("%v, %v", err, k.Err())
	}
	if err := k.Try(func() { panic("a defect") }); err == nil || k.Err() != nil {
		t.Errorf("a defect: %v, %v", err, k.Err())
	}
	if err := k.Try(func() { k.Fail(wrong) }); err != nil || k.Err() != wrong {
		t.Errorf("wrong input: %v, %v", err, k.Err())
	}
	ctx, end := context.WithCancel(t.Context())
	k = NewKit(ctx)
	if err := k.Try(end); err != nil || !errors.Is(k.Err(), context.Canceled) {
		t.Errorf("the end: %v, %v", err, k.Err())
	}
}

// Weights give back the point, count only the two ends on a side, and find the same place in another ring.
func TestWeightsOfARing(t *testing.T) {
	ring := Ring{{0, 0}, {400, 0}, {400, 100}, {100, 100}, {100, 300}, {0, 300}} // an angle
	moved := make(Ring, len(ring))
	for i, p := range ring {
		moved[i] = P2{2*p[0] + p[1] + 7, p[1] - 3}
	}
	at := func(r Ring, weights []float64) (p P2) {
		for i, w := range weights {
			p = p.Add(w, r[i])
		}
		return p
	}
	for _, p := range []P2{{50, 50}, {300, 99}, {1, 299}, {0, 0}, {400, 100}, {250, 0}, {100, 200}, {200, 100}} {
		weights := ring.Weights(p)
		if got := at(ring, weights); Dist(got, p) > 1e-3 {
			t.Errorf("%v comes back as %v", p, got)
		}
		if got, want := at(moved, weights), (P2{2*p[0] + p[1] + 7, p[1] - 3}); Dist(got, want) > 1e-2 {
			t.Errorf("%v lies at %v in the other ring, not %v", p, got, want)
		}
	}
	if w := ring.Weights(P2{100, 0}); w[0] != 0.75 || w[1] != 0.25 || w[2] != 0 || w[5] != 0 {
		t.Errorf("on a side: %v", w)
	}
}
