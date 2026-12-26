package check

import (
	"context"
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// cone stands on its tip above a place.
func cone(x, y float64) geometry.Solid {
	var s geometry.Solid
	for i := range 12 {
		sin, cos := math.Sincos(float64(i) * math.Pi / 6)
		s.Bottom, s.Top = append(s.Bottom, geometry.Point3{x + cos, y + sin, 0}), append(s.Top, geometry.Point3{x + 100*cos, y + 100*sin, 1000})
	}
	return s
}

func heap(t *testing.T, x0 float64) *standing {
	x := &standing{}
	for i := range 10 {
		p, ok := partOf(cone(x0+float64(i)*50, 0))
		if !ok || p.leans == nil {
			t.Fatal("no body")
		}
		x.parts = append(x.parts, p)
	}
	return x
}

func checking(ctx context.Context) *checker { return &checker{Kit: plane.NewKit(ctx)} }

// One comparison of two things with many leaning parts can take minutes: it asks whether somebody still waits.
func TestNobodyWaitsForBodiesToBeCompared(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	c, a, b := checking(ctx), heap(t, 0), heap(t, 30)
	if deep := c.overlap(a, b); deep <= tight || c.work == 0 {
		t.Fatalf("%v after %d", deep, c.work)
	}
	stop()
	c = checking(ctx)
	if c.overlap(a, b); c.work != 0 {
		t.Errorf("went on to %d", c.work)
	}
	if n := len(c.bodies(cone(0, 0))); n != 0 {
		t.Errorf("made %d bodies", n)
	}
}

// When the effort for a building is used up, the boxes around bodies count: a finding too many, and none too few.
func TestTheEffortForBodiesEnds(t *testing.T) {
	c := checking(t.Context())
	low, ok := partOf(cone(0, 0))
	beside, fine := partOf(cone(150, 0))
	if !ok || !fine {
		t.Fatal("no bodies")
	}
	exact := c.overlap(&standing{parts: []part{low}}, &standing{parts: []part{beside}})
	once := c.work
	if once < 1000 || exact <= 0 {
		t.Fatalf("%v after %d", exact, once)
	}
	c.work = maxWork
	if rough := c.overlap(&standing{parts: []part{low}}, &standing{parts: []part{beside}}); rough < exact {
		t.Errorf("%v, and %v when it is looked at closely", rough, exact)
	}
	if deep := c.inside(low.body(), beside.body()); !math.IsInf(deep, 1) {
		t.Errorf("still looks: %v", deep)
	}
}
