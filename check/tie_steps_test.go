package check

import (
	"strconv"
	"testing"

	"github.com/layer87-labs/nosquare/observation"
)

// Threat: somebody enters the same value over and over, and every row leads through all rows before it.
func TestALongChainOfRepetitionsIsWalkedOnce(t *testing.T) {
	const count = 2000
	row := func(n, old int) *observation.Observation {
		o := &observation.Observation{ID: "o-" + strconv.Itoa(n), Kind: observation.Distance, From: "p-a", To: "p-b", Value: observation.Value{1000}, Source: "survey"}
		if old >= 0 {
			o.Supersedes = "o-" + strconv.Itoa(old)
		}
		return o
	}
	var forward, backward, circle []*observation.Observation
	for n := range count {
		forward = append(forward, row(n, n-1))
		backward = append(backward, row(count-1-n, count-2-n))
		circle = append(circle, row(n, (n+count-1)%count))
	}
	for name, rows := range map[string][]*observation.Observation{"forward": forward, "backward": backward, "circle": circle} {
		first, steps := firsts(rows)
		if steps > count || steps < count-1 {
			t.Errorf("%s: %d steps for %d rows", name, steps, count)
		}
		for _, o := range rows {
			if first[o.ID] != "o-0" {
				t.Fatalf("%s: %s leads to %q", name, o.ID, first[o.ID])
			}
		}
	}
}
