package planning

import (
	"strconv"
	"testing"
)

func TestHighestNumberOfAnID(t *testing.T) {
	whole := func(data []byte) (most int) {
		for _, m := range numbered.FindAllSubmatch(data, -1) {
			if n, err := strconv.Atoi(string(m[1])); err == nil && n < 1_000_000 {
				most = max(most, n)
			}
		}
		return most
	}
	for text, want := range map[string]int{
		"": 0, "n-plan-7": 7, `{"id":"o-planning-12","target":"g-plan-3"}`: 12, "sys-plan-4 xsys-plan-9 xn-plan-8": 4, "n-plan-end-31/a": 31, "n-radio-5, e-planning-end-6": 6,
		"n-plan-2x": 0, "n-plan-99999999 p-plan-1": 1, "-plan-3": 0, "n-plan-n-plan-14": 14, "sys-planned-3": 0, "n-plan-end-n-plan-end-n-plan-end-n-plan-end-77": 77,
	} {
		if got := highestNumber([]byte(text)); got != want || got != whole([]byte(text)) {
			t.Errorf("%q: %d, want %d, and %d with the expression alone", text, got, want, whole([]byte(text)))
		}
	}
}
