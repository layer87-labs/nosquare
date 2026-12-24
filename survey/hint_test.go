package survey

import "testing"

func TestOneOfSeveralIsToBeRepeatedFirst(t *testing.T) {
	first, later := Suspect{Group: 6, First: true, WouldFit: 6030}, Suspect{Group: 6}
	for _, c := range []struct {
		locale, group string
		s             Suspect
		want          string
	}{
		{"en", "", first, " One of 6 values is wrong, most likely this one: start here. It would fit if it were 603 cm."},
		{"de", groupTape, first, " Einer von 6 Werten ist falsch, am ehesten dieser: hier anfangen. Es würde passen, wenn es 6,03 m wären."},
		{"en", "", later, " Only needed if the first one named was right."},
		{"en", "", Suspect{Group: 1, First: true}, ""},
	} {
		if got := TextsFor(c.locale).hint(&Item{Group: c.group}, c.s); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}
