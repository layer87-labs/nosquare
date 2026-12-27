package plot

import (
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"strconv"
	"testing"

	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// walked is a point of the middle line, worked out here once more: its place, its direction and how wide it is to be there.
type walked struct {
	at, way plane.P2
	width   float64
	station float64
}

// walk goes along the middle line from the places, radii and widths alone.
func walk(at []plane.P2, radius, widths []float64) (all []walked) {
	n := len(at)
	turn, cut, station := make([]float64, n), make([]float64, n), make([]float64, n)
	way := func(i int) plane.P2 { return plane.Unit(at[i-1], at[i]) }
	for i := 1; i < n-1; i++ {
		turn[i] = math.Atan2(way(i).Cross(way(i+1)), way(i).Dot(way(i+1)))
		if math.Abs(turn[i]) < leastTurn*math.Pi/180 {
			turn[i] = 0
		}
		cut[i] = radius[i] * math.Tan(math.Abs(turn[i])/2)
	}
	arc := func(i int) float64 { return math.Abs(turn[i]) * radius[i] }
	for i := 1; i < n; i++ {
		station[i] = station[i-1] + arc(i-1)/2 + plane.Dist(at[i-1], at[i]) - cut[i-1] - cut[i] + arc(i)/2
	}
	add := func(p, way plane.P2, s float64) {
		if s < 5 || s > station[n-1]-5 { // the ends lie at whole millimetres
			return
		}
		for i := 1; i < n; i++ {
			if s <= station[i]+1e-6 {
				f := (s - station[i-1]) / (station[i] - station[i-1])
				all = append(all, walked{p, way, widths[i-1] + f*(widths[i]-widths[i-1]), s})
				return
			}
		}
	}
	const step = 150.0
	for i := 1; i < n; i++ {
		begin, length := at[i-1].Add(cut[i-1], way(i)), plane.Dist(at[i-1], at[i])-cut[i-1]-cut[i]
		for s := step / 2; s < length; s += step {
			add(begin.Add(s, way(i)), way(i), station[i-1]+arc(i-1)/2+s)
		}
		if cut[i] > 0 {
			side := math.Copysign(1, turn[i])
			start := at[i].Add(-cut[i], way(i))
			centre := start.Add(side*radius[i], plane.Left(way(i)))
			for s := step / 2; s < arc(i); s += step {
				sin, cos := math.Sincos(side * s / radius[i])
				v, w := start.Sub(centre), way(i)
				add(centre.Add(1, plane.P2{v[0]*cos - v[1]*sin, v[0]*sin + v[1]*cos}), plane.P2{w[0]*cos - w[1]*sin, w[0]*sin + w[1]*cos}, station[i]-arc(i)/2+s)
			}
		}
	}
	return all
}

// across measures from a point to the edge on one side.
func across(ring plane.Ring, p, out plane.P2) float64 {
	nearest := math.Inf(1)
	for i, a := range ring {
		b := ring[(i+1)%len(ring)]
		side := b.Sub(a)
		if d := out.Cross(side); math.Abs(d) > 1e-9 {
			far, along := a.Sub(p).Cross(side)/d, a.Sub(p).Cross(out)/d
			if far >= 0 && along >= -1e-9 && along <= 1+1e-9 {
				nearest = min(nearest, far)
			}
		}
	}
	return nearest
}

var suggested = regexp.MustCompile(`no radius above (\d+) mm`)

// Whatever course somebody asks for: the surface is as wide everywhere as the answer says, its middle line lies inside, no
// corner is there twice, and a radius that is said to fit fits.
func TestAnyCourseIsAsWideAsItSays(t *testing.T) {
	const slack = 40.0 // a bend is made of straight pieces, corners are whole millimetres
	b, r := houses.Slope(t).Derive()
	laid, refused, retried := 0, 0, 0
	for seed := range uint64(6000) {
		random := rand.New(rand.NewPCG(seed, 258))
		between := func(low, high float64) float64 { return math.Round(low + (high-low)*random.Float64()) }
		n := 2 + random.IntN(4)
		k := Course{ID: "e-new", Width: between(1000, 5000)}
		if random.IntN(3) > 0 {
			k.Radius = between(500, 9000)
		}
		at, widths, heading := []plane.P2{{0, -40000}}, []float64{}, 2*math.Pi*random.Float64()
		for i := range n {
			if i > 0 {
				length := between(400, 14000)
				at = append(at, whole(at[i-1].Add(length, plane.P2{math.Cos(heading), math.Sin(heading)})))
				heading += (random.Float64() - 0.5) * 5
			}
			w := Way{At: fmt.Sprintf("%g,%g", at[i][0], at[i][1])}
			widths = append(widths, k.Width)
			if random.IntN(3) == 0 {
				w.Width = between(1000, 5000)
				widths[i] = w.Width
			}
			k.Along = append(k.Along, w)
		}
		lay := func() (*Laid, plane.Ring, error) {
			c, err := Begin(b, r.Geometry, furniture.Origin{Source: "assumption"})
			if err != nil {
				t.Fatal(err)
			}
			x, err := c.Lay(k)
			if err != nil {
				return nil, nil, err
			}
			places := map[string]plane.P2{}
			for _, row := range c.rows {
				for i, v := range row.Get("value").Items {
					p := places[row.Get("at").Text]
					p[i], _ = strconv.ParseFloat(v.Text, 64)
					places[row.Get("at").Text] = p
				}
			}
			var ring plane.Ring
			for _, id := range itemsOf(c.element("e-new"), "outline") {
				ring = append(ring, places[id.Text])
			}
			return x, ring, nil
		}
		x, ring, err := lay()
		if err != nil {
			if m := suggested.FindStringSubmatch(err.Error()); m != nil {
				k.Radius, _ = strconv.ParseFloat(m[1], 64)
				if x, ring, err = lay(); err != nil {
					t.Fatalf("course %d: %s mm was said to fit: %v", seed, m[1], err)
				}
				retried++
			}
		}
		if err != nil {
			refused++
			continue
		}
		laid++
		radius, sharp := make([]float64, n), false
		for i, p := range x.Places {
			if radius[i] = k.Radius; i == 0 || i == n-1 || p.Turn == 0 {
				radius[i] = 0
			}
			sharp = sharp || p.Turn != 0 && k.Radius == 0
			if p.Width != widths[i] {
				t.Fatalf("course %d: %v wide at place %d, not %v", seed, p.Width, i+1, widths[i])
			}
		}
		for i, p := range ring {
			if plane.Dist(p, ring[(i+1)%len(ring)]) < 2 {
				t.Fatalf("course %d: a corner twice at %v", seed, p)
			}
		}
		middle := walk(at, radius, widths)
		for _, w := range middle {
			// beside a corner without a radius the way across ends at the edge of the next piece, further along the course
			least, most := w.width, w.width
			for _, o := range middle {
				if sharp && math.Abs(o.station-w.station) <= w.width {
					least = min(least, o.width)
				}
				if math.Abs(o.station-w.station) <= 300 { // the straight pieces of a bend, where the width grows fast
					most = max(most, o.width)
				}
			}
			left, right := across(ring, w.at, plane.Left(w.way)), across(ring, w.at, plane.P2{}.Sub(plane.Left(w.way)))
			switch {
			case !ring.Contains(w.at):
				t.Fatalf("course %d: the middle line leaves the surface at %v\n%+v", seed, w.at, k)
			case left+right < least-slack || left+right < x.Narrow-slack:
				t.Fatalf("course %d: %.0f mm wide at %v, not %.0f\n%+v", seed, left+right, w.at, w.width, k)
			case !sharp && left+right > most+slack:
				t.Fatalf("course %d: %.0f mm wide at %v, not only %.0f\n%+v", seed, left+right, w.at, w.width, k)
			}
		}
	}
	t.Logf("%d laid, %d of them with the radius that was said to fit, %d refused", laid, retried, refused)
	if laid < 2000 || retried < 200 || refused < 500 {
		t.Errorf("too few of a kind: %d laid, %d retried, %d refused", laid, retried, refused)
	}
}
