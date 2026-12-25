package survey

import "testing"

func TestOneOfSeveralIsToBeRepeatedFirst(t *testing.T) {
	first, later := Suspect{Group: 6, First: true, Likely: true, WouldFit: 6030}, Suspect{Group: 6}
	catalogue := &Catalogue{Storeys: []*Storey{{Rooms: []*Room{{Corners: []string{"a", "b", "c", "d"}, Marks: map[string]string{"a": "1", "b": "2", "c": "3", "d": "4"}}}}}}
	wall := []string{"c", "b"} // the model goes the other way round
	for _, c := range []struct {
		locale, group string
		s             Suspect
		want          string
	}{
		{"en", "", first, " One of 6 values is wrong, most likely this one: start here. It would fit if it were 603 cm."},
		{"de", groupTape, first, " Einer von 6 Werten ist falsch, am ehesten dieser: hier anfangen. Es würde passen, wenn es 6,03 m wären."},
		{"en", "", later, " Only needed if the first one named was right."},
		{"en", "", Suspect{Group: 1, First: true}, ""},
		{"en", "", Suspect{Group: 1, First: true, Point: true}, " It would fit if one end was held at the next point, such as the other edge of a door."},
		{"en", "", Suspect{Group: 6, First: true}, " One of 6 values is wrong, and nothing tells which. Start with this one."},
		{"en", "", Suspect{Group: 4, First: true, Wall: wall, WallParts: 3}, " Probably one of 3 values along this wall is wrong, and nothing tells which: measure this wall again, all parts. It is the wall from corner 2 to corner 3."},
		{"de", "", Suspect{Group: 4, First: true, Wall: wall, WallParts: 3}, " Wahrscheinlich ist einer von 3 Werten an dieser Wand falsch, und es lässt sich nicht sagen, welcher: diese Wand neu messen, alle Teilstücke. Es ist die Wand von Ecke 2 bis Ecke 3."},
		{"en", "", Suspect{Group: 4, Wall: wall, WallParts: 3}, " It belongs to the same wall: measure it again too."},
		{"en", "", Suspect{Group: 4, AfterWall: true}, " Only needed if this wall was right."},
		{"de", "", Suspect{Group: 4, AfterWall: true}, " Nur nötig, wenn diese Wand stimmt."},
	} {
		if got := catalogue.hint(TextsFor(c.locale), &Item{Group: c.group}, c.s); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}
