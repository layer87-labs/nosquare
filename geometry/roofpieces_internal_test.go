package geometry

import (
	"fmt"
	"testing"
)

// A roof of very many pieces with many fields on it. Each side is followed once, and only neighbours are compared.
func TestPiecesOfASideTakeLittle(t *testing.T) {
	const columns, rows = 20, 20
	roof := &Roof{ID: "e-r", Type: "core:roof"}
	var sides []OnRoof
	for n := range columns * rows {
		x, y := float64(n%columns)*600, float64(n/columns)*400
		id := fmt.Sprintf("p%d", n)
		roof.Planes = append(roof.Planes, RoofPlane{ID: id, Ring: []Point3{{x, y, 3000 + y/2}, {x + 600, y, 3000 + y/2}, {x + 600, y + 400, 3200 + y/2}, {x, y + 400, 3200 + y/2}}})
		if n%10 == 0 {
			sides = append(sides, OnRoof{"e-r", id})
		}
	}
	g := &Geometry{Roofs: []*Roof{roof}}
	found, compared := g.pieces(sides, 20_000)
	for _, on := range sides {
		if found[on] != columns*rows {
			t.Fatalf("%s: %d pieces", on.Plane, found[on])
		}
	}
	if compared > 20*columns*rows { // each piece has 8 others around it
		t.Errorf("%d pairs were compared", compared)
	}
	if found, compared = g.pieces(sides, 100); len(found) != 0 || compared > 120 {
		t.Errorf("said %v after %d pairs, though 100 were allowed", found, compared)
	}
}
