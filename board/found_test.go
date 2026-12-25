package board_test

import (
	"math"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// A spot lies on its wall, so far from the anchor and so high above the floor.
func TestLocate(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	points := map[string]*geometry.Point{}
	for _, p := range r.Geometry.Points {
		points[p.ID] = p
	}
	from, to := points["p-kitchen-4"], points["p-kitchen-3"]
	along, height, far := 1200.0, 1100.0, 12000.0 // the last two have no place: no distance, and 12 m on a short wall
	spot := building.Spot{Room: "r-kitchen", Edge: []string{from.ID, to.ID}, Anchor: from.ID, Along: &along, Height: &height}
	got := board.Locate(b, r, &building.Found{Spots: []building.Spot{spot, {Room: "r-kitchen", Edge: spot.Edge, Anchor: from.ID, Along: &along},
		{Room: "r-kitchen", Edge: spot.Edge, Anchor: from.ID}, {Room: "r-kitchen", Edge: spot.Edge, Anchor: from.ID, Along: &far}}})
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
	if got[0].Spot != 0 || !got[0].HeightKnown || got[1].Spot != 1 || got[1].HeightKnown {
		t.Errorf("%+v", got)
	}
	wall := math.Hypot(*to.X-*from.X, *to.Y-*from.Y)
	p := got[0].Point
	a, c := math.Hypot(p[0]-*from.X, p[1]-*from.Y), math.Hypot(p[0]-*to.X, p[1]-*to.Y)
	if math.Abs(a-1200) > 1 || math.Abs(a+c-wall) > 1 || math.Abs(p[2]-*from.ZFloor-1100) > 1 {
		t.Errorf("%v: %.0f from the anchor, %.0f from the other end of %.0f", p, a, c, wall)
	}
}

// The edge of a window has no height of its own: the floor of the room counts there, and nothing where that is unknown.
func TestLocateFromTheEdgeOfAWindow(t *testing.T) {
	along := 300.0
	for name, c := range map[string]struct {
		house *houses.House
		known bool
	}{
		"known":      {houses.Example(t, "terraced-house"), true},
		"no heights": {houses.WithoutHeight(t, "terraced-house", "s-upper"), false},
	} {
		b, r := c.house.Derive()
		at := func(from, to string, height float64) board.Place {
			got := board.Locate(b, r, &building.Found{Spots: []building.Spot{{Room: "r-bedroom", Edge: []string{from, to}, Anchor: from, Along: &along, Height: &height}}})
			if len(got) != 1 {
				t.Fatalf("%s: %v", name, got)
			}
			return got[0]
		}
		for _, height := range []float64{-1500, 1000, 3500} {
			edge, corner := at("p-bedroom-1-j1", "p-bedroom-1-j2", height), at("p-bedroom-1", "p-bedroom-2", height)
			if edge.HeightKnown != c.known || corner.HeightKnown != c.known || math.Abs(edge.Point[2]-corner.Point[2]) > 5 || c.known == (edge.Point[2] == 0) {
				t.Errorf("%s, %v: %+v, from the corner %+v", name, height, edge, corner)
			}
		}
	}
}

// A room that is open to what is below has no floor, but its corners have a height: it counts at a window there too.
func TestLocateFromTheEdgeOfAWindowInAVoid(t *testing.T) {
	b, r := houses.Example(t, "office").Derive()
	along, height := 300.0, 1000.0
	for _, edge := range [][]string{{"p-glazing-1-33-j1", "p-glazing-1-33-j2"}, {"p-void-hall-1-1", "p-void-hall-1-2"}} {
		got := board.Locate(b, r, &building.Found{Spots: []building.Spot{{Room: "r-void-hall-1", Edge: edge, Anchor: edge[0], Along: &along, Height: &height}}})
		if len(got) != 1 || !got[0].HeightKnown || got[0].Point[2] != 4800 {
			t.Errorf("%s: %+v", edge[0], got)
		}
	}
}

// A line in a room that is only half measured is shown where the wall is known, and named where it is not.
func TestAttachInAHalfMeasuredRoom(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.DropLines("observations/plan.jsonl", `"at": "p-kitchen-2"`)
	b, r := h.Derive()
	along := 1200.0
	seen := func(from, to string) building.Spot {
		return building.Spot{Room: "r-kitchen", Edge: []string{from, to}, Anchor: from, Along: &along}
	}
	b.Found = []*building.Found{{ID: "found-7", Kind: "cable", Live: "unknown", Spots: []building.Spot{seen("p-kitchen-4", "p-kitchen-3"), seen("p-kitchen-2", "p-kitchen-3")}}}
	for _, room := range r.Geometry.Rooms {
		if room.ID == "r-kitchen" {
			t.Fatal("the kitchen is known after all")
		}
	}
	board.Attach(b, r)
	if got := r.Geometry.Found; len(got) != 1 || len(got[0].Points) != 1 || got[0].Points[0].Storey != "s-ground" {
		t.Errorf("%+v", got)
	}
	want := geometry.FoundUnplaced{ID: "found-7", Number: 7, Storey: "s-ground", Room: "r-kitchen", RoomName: "Kitchen"}
	if got := r.Geometry.FoundUnplaced; len(got) != 1 || got[0] != want {
		t.Errorf("%+v", got)
	}
}

// Whoever drills from the room behind meets the line as well: behind the wall that was named, or behind any wall.
func TestRoomsBehindAnUnplacedLine(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	for name, x := range map[string]struct {
		edge []string
		want string
	}{
		"one wall":              {[]string{"p-kitchen-4", "p-kitchen-3"}, "r-utility"},
		"an outer wall":         {[]string{"p-kitchen-1", "p-kitchen-2"}, ""},
		"beside the door":       {[]string{"p-kitchen-utility-j2", "p-kitchen-4"}, "r-utility"},
		"no wall named":         {nil, "r-living r-utility"},
		"a corner that is gone": {[]string{"p-kitchen-4", "p-kitchen-9"}, "r-living r-utility"},
	} {
		b.Found = []*building.Found{{ID: "found-7", Kind: "cable", Live: "unknown", Spots: []building.Spot{{Room: "r-kitchen", Edge: x.edge}}}}
		board.Attach(b, r)
		var got []string
		for _, f := range r.Geometry.FoundBehind {
			if got = append(got, f.Room); f.Number != 7 || f.RoomName != "Kitchen" {
				t.Errorf("%s: %+v", name, f)
			}
		}
		if strings.Join(got, " ") != x.want {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
	// a wall of the living room with two rooms behind it
	b.Found = []*building.Found{{ID: "found-7", Kind: "cable", Live: "unknown", Spots: []building.Spot{{Room: "r-living", Edge: []string{"p-living-3", "p-living-4"}}}}}
	if board.Attach(b, r); len(r.Geometry.FoundBehind) != 2 || r.Geometry.FoundBehind[0].Room != "r-hall" || r.Geometry.FoundBehind[1].Room != "r-study" {
		t.Errorf("%+v", r.Geometry.FoundBehind)
	}
}
