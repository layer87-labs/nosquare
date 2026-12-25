package synth

import "testing"

// Four walls and two diagonals explain one wrong value equally well. What to repeat first is a guess, and here is how
// often it is right.
func TestTheWrongValueIsRepeatedFirst(t *testing.T) {
	const rooms = 2000
	for _, c := range []struct {
		askew       float64 // share of rooms that are not square
		first, slip int     // at least, in percent
	}{{0.2, 94, 95}, {1, 85, 93}} {
		noticed, first, guessed, right, all := 0, 0, 0, 0, 0
		kinds := map[string][2]int{}
		for seed := range uint64(rooms) {
			b, err := Room(t.Context(), seed, c.askew)
			if err != nil {
				t.Fatal(seed, err)
			}
			if b.First {
				all++
			}
			if !b.Noticed || b.Among < 2 {
				continue
			}
			k := kinds[b.Slip]
			noticed, k[1] = noticed+1, k[1]+1
			if b.First {
				first, k[0] = first+1, k[0]+1
			}
			kinds[b.Slip] = k
			if b.Guessed {
				guessed++
			}
			if b.Right {
				right++
			}
		}
		t.Logf("askew %.0f %%: %.1f %% of all are named first; of %d wrong values with several suspects %.1f %% are named first; a slip was named for %d, %.1f %% of them right; first of all by kind %v",
			100*c.askew, 100*float64(all)/rooms, noticed, 100*float64(first)/float64(noticed), guessed, 100*float64(right)/float64(guessed), kinds)
		if 100*first < c.first*noticed || 100*right < c.slip*guessed || noticed < rooms/2 {
			t.Errorf("askew %v: %d of %d first, %d of %d slips right", c.askew, first, noticed, right, guessed)
		}
	}
}

// In a house more suspects lie side by side. What somebody is asked to measure again has to contain the wrong value as
// often as the words say, and the chance must not promise more. Seeds other than those it was tuned on.
func TestWhatIsAskedForInAHouseContainsTheWrongValue(t *testing.T) {
	var guesses []Guess
	for seed := range uint64(12) {
		r, err := Run(t.Context(), "full", "lived-in", 20_000+seed, 15)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range r.Mistakes {
			guesses = append(guesses, m.Guess)
		}
	}
	s := Count(guesses)
	if s.Cases < 30 || s.One == 0 || s.Wall == 0 {
		t.Fatalf("%+v", s)
	}
	t.Logf("%d cases, %.1f %% named first, %.1f %% claimed; one: %d, %.1f %% right; wall: %d, %.1f %% right", s.Cases, *s.First, *s.Claims, s.One, *s.OneRight, s.Wall, *s.WallRight)
	if *s.OneRight < 80 || *s.WallRight < 90 || *s.Claims > *s.First+10 {
		t.Errorf("%d of one %.1f %%, %d of a wall %.1f %%, first %.1f %%, claimed %.1f %%", s.One, *s.OneRight, s.Wall, *s.WallRight, *s.First, *s.Claims)
	}
}
