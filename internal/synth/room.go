package synth

import (
	"context"
	"math"
	"strconv"

	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/solve"
)

// Slips of somebody who measures one room.
var Slips = []string{"digits", "metre", "unit", "any"}

// Blame is what became of one wrong value in a room of four walls and two diagonals, which all explain it equally well.
type Blame struct {
	Slip    string
	Noticed bool // there is a conflict and the wrong value is among its suspects
	Among   int
	First   bool // it is the one to measure again first
	Second  bool // it is the one after that
	Guess   Guess
	Guessed bool // a slip was named for the first one, and with it the value that was meant
	Point   bool // it was said that one end was held at the neighbouring point
	Right   bool // and it leads to the right value
}

// Room measures a random room with one wrong value. Its corners are off a rectangle by a centimetre or so, and in a share
// of the rooms one of them by up to 40 cm, so that two walls run askew; half of them are read with a tape in centimetres, half with a laser in millimetres.
func Room(ctx context.Context, seed uint64, askew float64) (*Blame, error) {
	random := newSource(seed, 7)
	w, d := random.between(1500, 7500), random.between(1500, 7500)
	at := []point{{0, 0}, {w, 0}, {w, d}, {0, d}}
	for i := range at {
		at[i] = at[i].Add(12, point{random.NormFloat64(), random.NormFloat64()})
	}
	if random.Float64() < askew {
		at[random.IntN(4)][random.IntN(2)] += random.between(-400, 400)
	}
	step := 1.0
	if random.Float64() < 0.5 {
		step = 10
	}
	names := []string{"a", "b", "c", "d"}
	p := &solve.Problem{Points: names, Origin: "a", XAxis: "b", Rings: [][]string{names}}
	for _, k := range [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 0}, {0, 2}, {1, 3}} {
		value := math.Round((plane.Dist(at[k[0]], at[k[1]])+2*random.NormFloat64())/step) * step
		p.Equations = append(p.Equations, solve.Equation{ID: names[k[0]] + names[k[1]], Kind: solve.Distance,
			Points: []string{names[k[0]], names[k[1]]}, Value: [2]float64{value}, Reading: value, Sigma: math.Hypot(3, step/4), Source: solve.Survey})
	}
	b := &Blame{Slip: Slips[seed%uint64(len(Slips))]}
	wrong, right := -1, 0.0
	for wrong < 0 {
		i := random.IntN(len(p.Equations))
		right = p.Equations[i].Value[0]
		if value := slipped(right, step, b.Slip, random); value >= 10 && math.Abs(value-right) >= smallestError {
			wrong, p.Equations[i].Value[0], p.Equations[i].Reading = i, value, value
		}
	}
	s, err := solve.Robust{}.Solve(ctx, p)
	if err != nil {
		return nil, err
	}
	for _, c := range s.Conflicts {
		for i, x := range c.Suspects {
			if x.ID != p.Equations[wrong].ID {
				continue
			}
			likelier := 0
			for _, y := range c.Suspects {
				if y.Chance > x.Chance {
					likelier++
				}
			}
			first := c.Suspects[c.First()]
			b.Noticed, b.Among, b.First, b.Second = true, len(c.Suspects), i == c.First(), likelier == 1
			b.Guess = guessed(s, p.Equations[wrong].ID)
			b.Point = first.Slip != nil && first.Slip.Kind == solve.Point
			b.Guessed = first.Slip != nil && !b.Point
			b.Right = b.Guessed && b.First && math.Abs(first.Slip.Value-right) < 5
			return b, nil
		}
	}
	return b, nil
}

func slipped(number, step float64, kind string, random source) float64 {
	sign := float64(1 - 2*random.IntN(2))
	switch kind {
	case "digits":
		digits := []byte(strconv.Itoa(int(number / step)))
		i := random.IntN(len(digits) - 1)
		digits[i], digits[i+1] = digits[i+1], digits[i]
		value, _ := strconv.ParseFloat(string(digits), 64)
		return value * step
	case "metre":
		if random.Float64() < 0.5 && number > 1000 { // the first digit was swallowed
			return math.Mod(number, 1000)
		}
		return number + sign*1000
	case "unit":
		return number / 100
	}
	return number + sign*math.Round(random.between(smallestError, 600)/step)*step
}
