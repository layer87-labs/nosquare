package arrange

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// The number is what tells two pieces apart, so it stays when a long name is cut.
func TestALongNameKeepsItsNumber(t *testing.T) {
	name := strings.Repeat("Wardrobe ", 5)
	r := Room{Pieces: []Piece{{Name: name}, {Name: name}}}
	r.tellApart()
	for i, end := range []string{" 1", " 2"} {
		if got := r.Pieces[i].label(); !strings.HasSuffix(got, end) || len([]rune(got)) > nameLength {
			t.Errorf("%q", got)
		}
	}
}

// Under a slope the walls end where the ceiling is.
func TestWallsEndAtTheCeiling(t *testing.T) {
	b, d := houses.Example(t, "terraced-house").Derive()
	r, err := Of(b, d.Geometry, "r-studio", nil, nil, "en")
	if err != nil {
		t.Fatal(err)
	}
	lowest, highest := math.Inf(1), 0.0 // above the lowest place of the floor, which is not quite level
	for i, p := range r.ring {
		face := r.wall(p, r.ring[(i+1)%len(r.ring)])
		if len(face) > 8 {
			t.Errorf("%d corners", len(face))
		}
		for _, q := range face[2:] {
			lowest, highest = min(lowest, q[2]-r.floor), max(highest, q[2]-r.floor)
			if over := q[2] - r.ceiling.Z(q.Plan()); math.Abs(over) > 1 {
				t.Errorf("a wall ends %.0f mm above the ceiling", over)
			}
		}
	}
	if math.Abs(lowest-r.Lowest) > 60 || math.Abs(highest-r.Height) > 60 {
		t.Errorf("walls from %.0f to %.0f mm, ceiling from %.0f to %.0f", lowest, highest, r.Lowest, r.Height)
	}
}

// The numbers of the corners at the back are above the walls, where no furniture is.
func TestCornersAtTheBack(t *testing.T) {
	r := Room{ring: plane.Ring{{0, 0}, {4000, 0}, {4000, 3000}, {0, 3000}}}
	eye := plane.P2{2000, -5000}
	for i, want := range []bool{false, false, true, true} {
		if got := r.behind(r.ring[i], eye); got != want {
			t.Errorf("corner %d: %v", i+1, got)
		}
	}
}

// Below a lining the room is as high as its clear height, and one that is open to the storey above has no height that
// anybody knows.
func TestCeilingsThatAreNotTheSurface(t *testing.T) {
	b, d := houses.Example(t, "detached-house").Derive()
	of := func() *Room {
		t.Helper()
		r, err := Of(b, d.Geometry, "r-kitchen", nil, nil, "en")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	i := slices.IndexFunc(d.Geometry.Rooms, func(r *geometry.Room) bool { return r.ID == "r-kitchen" })
	before := of()
	room := *d.Geometry.Rooms[i]
	d.Geometry.Rooms = slices.Clone(d.Geometry.Rooms)
	d.Geometry.Rooms[i] = &room
	room.ClearHeight.Min, room.ClearHeight.Max = room.ClearHeight.Min-200, room.ClearHeight.Max-200
	r, at := of(), before.ring[0]
	if lower := before.top(at) - r.top(at); math.Abs(lower-200) > 1 || r.Height != before.Height-200 {
		t.Errorf("the ceiling is %.0f mm lower, the room %v instead of %v high", lower, r.Height, before.Height)
	}
	ceiling := *room.Ceiling
	ceiling.Facets = nil
	room.Ceiling = &ceiling
	if r := of(); r.Height != 0 || r.ceiling != nil {
		t.Errorf("a height that nobody knows: %v", r.Height)
	}
}
