package ifc

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// Every body of a wall is closed, does not cross itself and has the volume of its two rings, in the examples and in
// houses with floors that sag, floors that slope and walls that lean. A body whose top turns the other way than its
// foot has every edge twice and is none all the same: the reader of testdata/check.py finds it open.
func TestEveryBodyOfAWallIsClosed(t *testing.T) {
	cases := map[string]func() *houses.House{"slope": func() *houses.House { return houses.Slope(t) }}
	for _, name := range houses.Examples {
		cases[name] = func() *houses.House { return houses.Example(t, name) }
	}
	const survey = "observations/2026-01-10-a.jsonl"
	terraced := func(change func(*houses.House)) func() *houses.House {
		return func() *houses.House {
			h := houses.Example(t, "terraced-house")
			change(h)
			return h
		}
	}
	const sagging = `"target": {"room": "r-bedroom", "surface": "floor"}, "from": "p-bedroom-2", "to": "p-bedroom-3", "length": 1000, "value": `
	const leaning = `"target": {"wall": "w-bedroom-out-1", "room": "r-bedroom"}, "length": 1000, "value": `
	cases["a floor that sags more"] = terraced(func(h *houses.House) { h.Edit(survey, sagging+"11", sagging+"35") })
	cases["a floor that slopes"] = terraced(func(h *houses.House) {
		h.DropLines(survey, `"kind": "level_reading", "target": {"room": "r-bedroom"`)
		for _, x := range []struct {
			from, to string
			value    float64
		}{{"p-bedroom-1", "p-bedroom-2", 0}, {"p-bedroom-2", "p-bedroom-3", -20}, {"p-bedroom-4", "p-bedroom-1", 20}} {
			h.Add(houses.Row{"kind": "level_reading", "target": map[string]any{"room": "r-bedroom", "surface": "floor"},
				"from": x.from, "to": x.to, "length": 1000, "value": x.value, "sigma": 1})
		}
	})
	for name, lean := range map[string]string{"a wall that leans in": "-14", "a wall that leans far in": "-45", "a wall that leans far out": "45"} {
		cases[name] = terraced(func(h *houses.House) { h.Edit(survey, leaning+"14", leaning+lean) })
	}
	cases["all walls lean out"] = terraced(func(h *houses.House) {
		b, _ := houses.Example(t, "terraced-house").Derive()
		for _, s := range b.Storeys {
			for _, w := range s.Walls {
				for _, f := range w.Faces[:2] {
					if f.Room != "" && w.ID != "w-bedroom-out-1" {
						h.Add(houses.Row{"kind": "level_reading", "target": map[string]any{"wall": w.ID, "room": f.Room},
							"length": 1000, "value": 12, "sigma": 1})
					}
				}
			}
		}
	})
	for name, house := range cases {
		t.Run(name, func(t *testing.T) {
			_, r := house().Derive()
			bodies := 0
			for _, w := range r.Geometry.Walls {
				for i, s := range w.Solids {
					h := hullOf(context.Background(), s)
					if len(h.faces) == 0 {
						continue // thinner than what is written
					}
					bodies++
					open(t, w.ID, h)
					for _, f := range h.faces {
						if h.crosses(f) {
							t.Errorf("%s, body %d: a face crosses itself", w.ID, i)
						}
					}
					if low, high := plane.PlanRing(s.Bottom).DoubleArea(), plane.PlanRing(s.Top).DoubleArea(); low*high <= 0 {
						t.Errorf("%s, body %d turns inside out: %.0f and %.0f mm²", w.ID, i, low/2, high/2)
					}
					// a lid that is not flat may bulge by as much as its corners are off a plane
					room := 2*uneven(s.Top)*math.Abs(plane.PlanRing(s.Top).DoubleArea())/2 + 5e4 // mm³
					if got, want := h.volume(), ringed(s); math.Abs(got-want) > room {
						t.Errorf("%s, body %d has %.5f m³, not %.5f", w.ID, i, got/1e9, want/1e9)
					}
				}
			}
			if bodies == 0 {
				t.Error("no walls")
			}
		})
	}
}

// ringed is the volume between the rings of a solid, by its definition, as testdata/check.py has it.
func ringed(s geometry.Solid) float64 {
	cone := func(a, b, c p3) float64 { return dot(a, cross(b, c)) }
	low, high, total := s.Bottom, s.Top, 0.0
	for i := 1; i+1 < len(low); i++ {
		total += cone(high[0], high[i], high[i+1]) - cone(low[0], low[i], low[i+1])
	}
	for i := range low {
		j := (i + 1) % len(low)
		total += cone(low[i], low[j], high[j]) + cone(low[i], high[j], high[i])
	}
	return math.Abs(total) / 6
}

// uneven is how far the corners of a ring are off the plane through it, at most.
func uneven(ring []p3) float64 {
	middle, normal := planeOf(ring)
	most := 0.0
	for _, p := range ring {
		most = max(most, math.Abs(dot(minus(p, middle), normal)))
	}
	return most
}

// crosses reports whether two sides of a face cross, seen upright on it.
func (h *hull) crosses(face []int) bool {
	pts := make([]p3, len(face))
	for i, c := range face {
		pts[i] = h.points[c]
	}
	_, normal := planeOf(pts)
	size := []float64{math.Abs(normal[0]), math.Abs(normal[1]), math.Abs(normal[2])}
	away := slices.Index(size, slices.Max(size))
	ring := make([]p2, len(pts))
	for i, p := range pts {
		ring[i] = p2{p[(away+1)%3], p[(away+2)%3]}
	}
	side := func(a, b, c p2) float64 { return b.Sub(a).Cross(c.Sub(a)) / max(plane.Dist(a, b), 1) }
	apart := func(x, y float64) bool { return x > 0.05 && y < -0.05 || x < -0.05 && y > 0.05 } // mm, half of the last digit
	for i, a := range ring {
		b := ring[(i+1)%len(ring)]
		for j := range i {
			c, d := ring[j], ring[(j+1)%len(ring)]
			if apart(side(a, b, c), side(a, b, d)) && apart(side(c, d, a), side(c, d, b)) {
				return true
			}
		}
	}
	return false
}
