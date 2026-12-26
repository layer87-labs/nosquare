package cli

import (
	"strings"
	"testing"
)

// One measure alone gives usual steps around it, and a size that cannot be is refused with what can be.
func TestStepsWithAUsualSizeAndAnImpossibleOne(t *testing.T) {
	t.Parallel()
	root := house(t, "detached-house")
	add := func(set string) []string {
		return []string{"object", "add", "steps", root, "--room", "Kitchen", "--wall", "4-1", "--from-corner", "1", "--distance", "0", "--set", set, "--date", "2026-01-13"}
	}
	for _, c := range []struct {
		args []string
		code int
		want string
	}{
		{add("risers=1"), 2, "number of steps: 1 is not possible, only 2 to 20"},
		{add("risers=2.5"), 2, "number of steps: 2.5 is no whole number"},
		{add("width=100"), 2, "width: 100 mm is not possible, only 300 to 6000 mm"},
		{append(add("width=100"), "--lang", "de"), 2, "Breite: 100 mm geht nicht, nur 300 bis 6000 mm"},
		{add("depth=700"), 0, "added e-steps-1"},
		{[]string{"object", "set", "e-steps-1", root, "--set", "landing=1600"}, 2, "a landing of 1600 mm does not fit into a depth of 700 mm"},
		{[]string{"object", "set", "e-steps-1", root, "--set", "landing=1600,depth=2200"}, 0, "changed e-steps-1"},
	} {
		if code, out, err := runMain(t, "", c.args...); (code == 0) != (c.code == 0) || !strings.Contains(out+err, c.want) {
			t.Errorf("%v: %d %s%s", c.args, code, out, err)
		}
	}
}
