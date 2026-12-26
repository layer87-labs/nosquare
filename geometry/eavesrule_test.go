package geometry

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Whatever shape a roof plane has and however far its eaves should be cut, the underside lies below the covering and does
// not cross itself, no corner goes past the end of a side, and what is said of the cut is what is there.
func TestTheUndersideStaysBelowTheCovering(t *testing.T) {
	r := rand.New(rand.NewPCG(227, 1))
	between := func(low, high float64) float64 { return low + r.Float64()*(high-low) }
	cut, plumb, bent := 0, 0, 0
	for range 20000 {
		// an eaves with up to four bends, some of them close to each other, and a ridge
		width, high := between(300, 12000), between(200, 6000)
		var ring plane.Ring
		at := 0.0
		for range r.IntN(5) {
			if at += between(20, width); at > width-20 {
				break
			}
			ring = append(ring, Point2{at, between(-1, 1) * []float64{20, 60, 300, 850}[r.IntN(4)]})
		}
		ring = append(append(plane.Ring{{0, 0}}, ring...), Point2{width, between(-300, 300)}, Point2{between(width/3, width*1.2), high}, Point2{between(-width/5, width/3), high})
		if !ring.Simple() || ring.DoubleArea() <= 0 {
			continue
		}
		slope, thick := between(0.1, 3), between(20, 500)
		x := RoofPlane{Thickness: Quantity{Value: &thick}}
		for _, p := range ring {
			x.Ring = append(x.Ring, p.At(slope*p[1]).Round())
		}
		x.Underside = x.Inside()
		var eaves []Eaves
		var depths []float64
		n := len(ring)
		for k := range n - 3 {
			if r.IntN(8) > 0 && plane.Dist(ring[k], ring[k+1]) >= leastEaves {
				depth := []float64{0, between(0, 900), 212}[r.IntN(3)]
				eaves, depths = append(eaves, Eaves{Side: k, Cut: building.CutSquare}), append(depths, r1(depth))
			}
		}
		under := cutUnderside(&x, eaves, depths, make([]bool, len(eaves)))
		seen, covering := plane.PlanRing(under), plane.PlanRing(x.Ring)
		if len(seen) != n || !seen.Simple() || seen.DoubleArea() <= 0 {
			t.Fatalf("%v: %v crosses itself, depths %v", ring, seen, depths)
		}
		for i, p := range seen {
			if plane.Polygon(covering).Distance(p) > 1 {
				t.Fatalf("%v: %v lies outside, depths %v", ring, p, depths)
			}
			for _, k := range []int{i, (i + n - 1) % n} {
				a, b := covering[k], covering[(k+1)%n]
				if along := math.Abs(p.Sub(covering[i]).Dot(plane.Unit(a, b))); along > plane.Dist(a, b) && plane.Dist(a, b) >= leastEaves {
					t.Fatalf("%v: %v moves by %.0f along a side of %.0f", ring, p, along, plane.Dist(a, b))
				}
			}
			if height := x.Soffit().Z(p); math.Abs(height-under[i][2]) > 1 {
				t.Fatalf("%v: a corner at %.0f, the underside there at %.0f", ring, under[i][2], height)
			}
		}
		for i, e := range eaves {
			a, b := covering[e.Side], covering[(e.Side+1)%n]
			in := plane.Left(plane.Unit(a, b))
			from, to := seen[e.Side].Sub(a).Dot(in), seen[(e.Side+1)%n].Sub(a).Dot(in)
			if deepest := max(from, to); math.Abs(deepest-e.Depth) > 0.3 || deepest > depths[i]+0.3 || min(from, to) < -0.3 || e.Stops != (min(from, to) < depths[i]-1) && math.Abs(min(from, to)-depths[i]+1) > 0.3 {
				t.Fatalf("%v: from %.1f to %.1f deep, wanted %.1f: %+v", ring, from, to, depths[i], e)
			}
			switch {
			case depths[i] == 0:
				plumb++
			case e.Stops:
				bent++
			default:
				cut++
			}
		}
	}
	if min(cut, plumb, bent) < 1000 {
		t.Error("too few of a kind to say anything:", cut, plumb, bent)
	}
}
