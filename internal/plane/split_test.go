package plane

import (
	"fmt"
	"testing"
)

// Corners of a zigzag that lie on the outline are computed there; the last bits must not cut the line.
func TestSplitKeepsAZigzagWhole(t *testing.T) {
	for n := 1; n <= 200; n++ {
		width, step := 100+0.1*float64(n), 100.0/3+0.01*float64(n)
		zigzag := Line{}
		for i := range 40 {
			zigzag = append(zigzag, P2{float64(i) * step, 0.7 + float64(i%2)*width})
		}
		area := Area{{{-10, 0.7}, {5000, 0.7}, {5000, 0.7 + width}, {-10, 0.7 + width}}}
		if inside, outside := zigzag.Split([]Area{area}); len(inside) != 1 || len(outside) != 0 {
			t.Fatalf("%d: %d pieces inside, %d outside", n, len(inside), len(outside))
		}
	}
}

func TestRest(t *testing.T) {
	third := 1.0 / 3
	for _, c := range []struct {
		spans []Span
		want  string
	}{
		{nil, "[[0 1]]"},
		{[]Span{{0.5, 0.75}, {0, 0.25}}, "[[0.25 0.5] [0.75 1]]"},
		{[]Span{{0, third}, {third + 1e-15, 1 - 1e-15}}, "[]"},
	} {
		if got := fmt.Sprint(Rest(c.spans)); got != c.want {
			t.Errorf("%v: %s, want %s", c.spans, got, c.want)
		}
	}
}
