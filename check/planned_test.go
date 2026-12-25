package check

import (
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
)

// Threat: a pipe is planned into the side of a duct, because only the middle of the duct is looked at.
func TestWhatIsLeftBetweenTwoLines(t *testing.T) {
	along := func(y, z float64) (a, b geometry.Point3) {
		return geometry.Point3{0, y, z}, geometry.Point3{2000, y, z}
	}
	up := func(y float64) (a, b geometry.Point3) { return geometry.Point3{0, y, 0}, geometry.Point3{0, y, 2000} }
	for _, c := range []struct {
		name string
		size any
		at   func() (a, b geometry.Point3)
		y, z float64
		want float64
	}{
		{"inside a round one", []any{400.0}, func() (a, b geometry.Point3) { return along(0, 0) }, 150, 0, 0},
		{"beside a round one", []any{400.0}, func() (a, b geometry.Point3) { return along(0, 0) }, 250, 0, 50},
		{"no size", nil, func() (a, b geometry.Point3) { return along(0, 0) }, 150, 0, 150},
		{"beside a flat one", []any{600.0, 300.0}, func() (a, b geometry.Point3) { return along(0, 0) }, 350, 0, 50},
		{"above a flat one", []any{600.0, 300.0}, func() (a, b geometry.Point3) { return along(0, 0) }, 0, 250, 100},
		{"a flat one on its way up can be turned", []any{300.0, 600.0}, func() (a, b geometry.Point3) { return up(0) }, 290, 0, 0},
	} {
		a, b := c.at()
		size := thick(&geometry.Segment{Size: c.size}, straight(a, b, false, 0))
		d, e := along(c.y, c.z)
		if got := free(a, b, d, e, size[0]/2, size[1]/2); got != c.want {
			t.Errorf("%s: %v mm, want %v", c.name, got, c.want)
		}
	}
}

// Threat: the way of a line from the roof into a storey without a height is looked for above the roof.
func TestALineFromTheRoofGoesDown(t *testing.T) {
	ground := 0.0
	c := checker{g: &geometry.Geometry{Storeys: []*geometry.Storey{{ID: "s-ground", Elevation: geometry.Quantity{Value: &ground}}, {ID: "s-attic"}}}}
	line := straight(geometry.Point3{0, 0, 8000}, geometry.Point3{0, 0, 200}, false, 0)
	for _, x := range [][]stretch{
		c.between(line, "", "s-attic", 1, 1),
		c.between(straight(line.b, line.a, false, 0), "s-attic", "", 1, 1),
	} {
		if len(x) != 2 || x[0].box.high[2] != 8000 || x[0].box.low[2] != 0 || x[1].floor != "s-attic" || x[1].box.low[2] != 200 {
			t.Errorf("%+v", x)
		}
	}
}
