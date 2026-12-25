package synth

import (
	"slices"

	"github.com/layer87-labs/nosquare/solve"
)

// Guess is what the program says about the first conflict of a survey with one wrong value when several suspects explain
// it equally well.
type Guess struct {
	Several bool    // there is such a conflict
	Says    string  // one, wall or unsure: what somebody is asked to measure again
	Right   bool    // the wrong value is among what is asked for
	First   bool    // the value named first is the wrong one
	Chance  float64 // that the program gives to the value named first
	Asked   int     // how many values that is
}

// What the program can say.
const (
	One    = "one"    // most likely this one
	Wall   = "wall"   // this wall again, all parts
	Unsure = "unsure" // start with this one, nothing tells which
)

func guessed(s *solve.Solution, guilty string) Guess {
	if len(s.Conflicts) == 0 || len(s.Conflicts[0].Suspects) < 2 {
		return Guess{}
	}
	c := s.Conflicts[0]
	first := c.Suspects[c.First()]
	g := Guess{Several: true, First: first.ID == guilty, Chance: first.Chance, Asked: 1}
	g.Right = g.First
	switch {
	case len(c.Parts) > 0:
		g.Says, g.Asked = Wall, len(c.Parts)
		g.Right = slices.ContainsFunc(c.Parts, func(i int) bool { return c.Suspects[i].ID == guilty })
	case first.Chance >= solve.Likely:
		g.Says = One
	default:
		g.Says = Unsure
	}
	return g
}

// Tally counts guesses: shares in percent of those with several suspects.
type Tally struct {
	Cases  int      `json:"cases"`
	First  *float64 `json:"named_first"`
	Claims *float64 `json:"claimed"`
	// what is asked for, how often and how often the wrong value is among it
	One         int      `json:"one"`
	OneRight    *float64 `json:"one_right"`
	Wall        int      `json:"wall"`
	WallRight   *float64 `json:"wall_right"`
	WallParts   *float64 `json:"wall_parts"` // on average
	Unsure      int      `json:"unsure"`
	UnsureRight *float64 `json:"unsure_right"`
}

// Count makes a tally of guesses.
func Count(guesses []Guess) Tally {
	var first share
	kinds := map[string]*share{One: {}, Wall: {}, Unsure: {}}
	claims, parts := 0.0, 0.0
	for _, g := range guesses {
		if !g.Several {
			continue
		}
		first.count(g.First)
		kinds[g.Says].count(g.Right)
		claims += g.Chance
		if g.Says == Wall {
			parts += float64(g.Asked)
		}
	}
	mean := func(sum float64, count int, unit float64) *float64 {
		if count == 0 {
			return nil
		}
		x := tenth(unit * sum / float64(count))
		return &x
	}
	return Tally{Cases: first.all, First: first.percent(), Claims: mean(claims, first.all, 100),
		One: kinds[One].all, OneRight: kinds[One].percent(), Wall: kinds[Wall].all, WallRight: kinds[Wall].percent(),
		WallParts: mean(parts, kinds[Wall].all, 1), Unsure: kinds[Unsure].all, UnsureRight: kinds[Unsure].percent()}
}
