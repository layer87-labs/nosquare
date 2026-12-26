package geometry_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// beside is a dormer with its own outline whose roof hangs over in front and at both sides.
func beside(front, left, right float64, walls ...string) cottage {
	return dormer(func(c *cottage) {
		c.recessed, c.front = true, ""
		c.eaves, c.left, c.right = 1000-front, 2500-left, 5500+right
		c.change = func(h *houses.House) {
			for _, x := range walls { // such as "2 planned" or "4 80" for one that is 80 mm too low
				number, what, _ := strings.Cut(x, " ")
				id := "w-att-" + number
				old := `id: "` + id + `", type: "core:wall", top: "roof"`
				var low float64
				if _, err := fmt.Sscan(what, &low); err != nil {
					h.Edit("model/storeys/attic.yaml", old, old+`, state: "`+what+`"`)
					continue
				}
				h.Edit("model/storeys/attic.yaml", old, strings.Replace(old, `"roof"`, `"height"`, 1))
				h.Add(houses.Row{"kind": "dimension", "target": id, "param": "height", "value": 5247 - 2800 - low})
			}
		}
	})
}

// leak looks for a way from outside into the attic, between the roof of the dormer and the one below it. It goes from
// place to place through the air, 50 mm at a time.
func leak(t *testing.T, g *geometry.Geometry) (at geometry.Point3, open bool) {
	t.Helper()
	const step, up = 50, 25
	top := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer")
	main := plane.Fit(houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Planes[0].Ring)
	room := plane.PlanRing(houses.By(t, g.Rooms, func(x *geometry.Room) string { return x.ID }, "r-att").Floor.Facets[0])
	soffit, ring := plane.Fit(top.Planes[0].Underside), plane.PlanRing(top.Planes[0].Ring)
	type body struct {
		ring      plane.Ring
		low, high plane.Plane
	}
	var bodies []body
	add := func(solids []geometry.Solid) {
		for _, s := range solids {
			if r := plane.PlanRing(s.Bottom); math.Abs(r.DoubleArea()) > 1 {
				bodies = append(bodies, body{r, plane.Fit(s.Bottom), plane.Fit(s.Top)})
			}
		}
	}
	add(top.Cheeks)
	for _, w := range g.Walls {
		if w.State != "planned" && w.State != "removed" {
			add(w.Solids)
		}
	}
	low, high := ring.Bounds()
	n := [2]int{int((high[0]-low[0])/step) + 3, int((high[1]-low[1])/step) + 3}
	place := func(i, j int) geometry.Point2 {
		return geometry.Point2{low[0] + (float64(i)-1.03)*step, low[1] + (float64(j)-1.03)*step}
	}
	free := func(i, j, k int) (geometry.Point3, bool) {
		p := place(i, j)
		z := 4800 + (float64(k)+0.41)*up
		if z < main.Z(p) || ring.Contains(p) && z > soffit.Z(p) {
			return p.At(z), false
		}
		return p.At(z), !slices.ContainsFunc(bodies, func(b body) bool { return b.ring.Contains(p) && b.low.Z(p) <= z && z <= b.high.Z(p) })
	}
	const levels = 40
	seen := map[[3]int]bool{}
	next := [][3]int{}
	for i := range n[0] {
		for k := range levels {
			if _, ok := free(i, 0, k); ok {
				next = append(next, [3]int{i, 0, k})
			}
		}
	}
	for len(next) > 0 {
		c := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[c] || c[0] < 0 || c[1] < 0 || c[2] < 0 || c[0] >= n[0] || c[1] >= n[1] || c[2] >= levels {
			continue
		}
		seen[c] = true
		p, ok := free(c[0], c[1], c[2])
		if !ok {
			continue
		}
		if ring.Contains(p.Plan()) && room.Contains(p.Plan()) {
			return p, true
		}
		for i := range c {
			for _, d := range []int{-1, 1} {
				to := c
				to[i] += d
				next = append(next, to)
			}
		}
	}
	return at, false
}

// Beside the dormer the walls of the attic stand further back than its front wall. Where no wall closes the step between
// the two, the roof is closed at its edge.
func TestADormerThatHangsOverAtTheSidesIsClosed(t *testing.T) {
	for _, side := range []float64{100, 200, 400} {
		for _, walls := range [][]string{
			nil, {"2 planned"}, {"4 planned"}, {"2 removed"}, {"4 removed"}, {"2 80"}, {"4 150"}, {"2 planned", "4 80"},
			{"3 removed"}, {"3 planned"}, {"3 80"}, {"2 removed", "3 removed", "4 removed"}, {"1 planned"}, {"5 150"},
		} {
			t.Run(fmt.Sprint(side, walls), func(t *testing.T) {
				t.Parallel()
				_, r := beside(300, side, side, walls...).build(t).Derive()
				if p, open := leak(t, r.Geometry); open {
					t.Errorf("open to %v", p)
				}
				roof := houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-dormer")
				if walls == nil {
					for _, c := range roof.Cheeks { // the walls stand there, and nothing in front of them
						if low, _ := plane.PlanRing(c.Bottom).Bounds(); low[1] < 1990 {
							t.Errorf("a piece in front of a wall: %v", c.Bottom)
						}
					}
				}
			})
		}
	}
}

// Dormers as they may come, the same ones in every run: they follow from the seed alone, and -short takes the first ten.
func TestRandomDormersAreClosed(t *testing.T) {
	const seed = 226
	random := rand.New(rand.NewPCG(seed, 1))
	states := []string{"", "", "", "planned", "removed", "80", "150", "20"}
	count := 30
	if testing.Short() {
		count = 10
	}
	for i := range count {
		var walls []string
		for k := 1; k <= 5; k++ {
			if s := states[random.IntN(len(states))]; s != "" {
				walls = append(walls, fmt.Sprint(k, " ", s))
			}
		}
		over := func() float64 { return []float64{0, 60, 100, 150, 200, 400, 700}[random.IntN(7)] }
		c := beside(over(), over(), over(), walls...)
		t.Run(fmt.Sprint(i, " ", c.eaves, c.left, c.right, walls), func(t *testing.T) {
			t.Parallel()
			_, r := c.build(t).Derive()
			if p, open := leak(t, r.Geometry); open {
				t.Errorf("seed %d, case %d, open to %v: roof from x %v to %v, front edge at y %v, walls %q", seed, i, p, c.left, c.right, c.eaves, walls)
			}
		})
	}
}
