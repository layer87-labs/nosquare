package heat

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

func box(x, y, length, width float64) plane.Ring {
	return plane.Ring{{x, y}, {x + length, y}, {x + length, y + width}, {x, y + width}}
}

// block is a house of storeys that are one room each, in the order bottom, clear height, plan.
type block struct {
	name          string
	bottom, clear float64
	plan          plane.Ring
}

func blocks(t *testing.T, all ...block) (*building.Building, *geometry.Geometry) {
	t.Helper()
	b, _ := testdata(t, "parts-and-terrace").Derive()
	g := &geometry.Geometry{}
	for _, x := range all {
		id := "r-" + x.name
		g.Storeys = append(g.Storeys, &geometry.Storey{ID: "s-" + x.name, Elevation: mm(x.bottom), Outline: x.plan, Rooms: []string{id}})
		g.Rooms = append(g.Rooms, &geometry.Room{ID: id, Storey: "s-" + x.name, Polygon: x.plan, ClearHeight: geometry.ClearHeight{Max: x.clear}, Area: mm(0)})
	}
	return b, g
}

// A house of 10 x 8 m with two storeys, and beside it a garage of 4 x 6 m that is a storey of its own.
func TestStoreysBesideEachOther(t *testing.T) {
	house := []block{{"ground", 0, 2500, box(0, 0, 10000, 8000)}, {"upper", 2800, 2500, box(0, 0, 10000, 8000)}}
	for _, x := range []struct {
		bottom        float64
		ground, upper float64 // height that the garage stands against each storey, in m
	}{{-300, 2.2, 0}, {0, 2.5, 0}, {300, 2.5, 0}, {600, 2.2, 0.3}} {
		t.Run(fmt.Sprint(x.bottom), func(t *testing.T) {
			b, g := blocks(t, append([]block{{"garage", x.bottom, 2500, box(10000, 0, 4000, 6000)}}, house...)...)
			pieces, gaps, err := faces(context.Background(), b, g)
			if err != nil || len(gaps) > 0 {
				t.Fatal(err, gaps)
			}
			open, shared := 0.0, map[string]float64{}
			for _, f := range pieces {
				if !f.paired {
					open += f.area
					if f.kind == Floor && f.other != Ground {
						t.Errorf("%s does not lie on the ground", f.object)
					}
					continue
				}
				one, two := min(f.room, f.beside), max(f.room, f.beside)
				shared[f.kind+" "+one+" "+two] += f.area
			}
			near(t, "ceiling between the storeys", shared["ceiling r-ground r-upper"], 80, 0.01)
			near(t, "wall to the garage below", shared["inner_wall r-garage r-ground"], 6*x.ground, 0.01)
			near(t, "wall to the garage above", shared["inner_wall r-garage r-upper"], 6*x.upper, 0.01)
			// floors and ceilings, walls of the house and of the garage without what they share
			near(t, "outside", open, 2*80+2*24+36*5.3+20*2.5-2*6*(x.ground+x.upper), 0.01)
			b.Heat = all(g, func(room string) bool { return room != "r-garage" })
			near(t, "envelope of the house alone", skin(t, b, g).Total.Area, 2*80+36*5.3, 0.02)
		})
	}
}

// The upper storey reaches 2 m over a yard: below it is air and no room.
func TestStoreyOverAYard(t *testing.T) {
	b, g := blocks(t, block{"low", 0, 2500, box(0, 0, 4000, 4000)}, block{"middle", 2800, 2500, box(0, 0, 4000, 4000)},
		block{"annex", 0, 2500, box(4000, 0, 2000, 4000)}, block{"high", 5600, 2500, box(0, 0, 6000, 4000)})
	b.Heat = all(g, always)
	e := skin(t, b, g)
	// floors 24 on the ground, 8 in the air; ceilings 8 and 24; walls 16 m x 5.6 m + 8 m x 2.5 m - 2 x 4 m x 2.5 m + 4 m x 2.5 m
	want := 24.0 + 8 + 8 + 24 + 16*5.6 + 12*2.5 - 2*4*2.5 + 20*2.5
	near(t, "all", e.Total.Area, want, 0.02)
}

// Inner walls are as long as their middle line, up to the outside of the house. They belong half to each room, so that a room
// has the plan up to that line.
func TestInnerWallsBelongHalfToEachSide(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	pieces, _, err := faces(context.Background(), b, r.Geometry)
	if err != nil {
		t.Fatal(err)
	}
	between, floor := 0.0, 0.0
	for _, f := range pieces {
		if f.paired && min(f.room, f.beside) == "r-kitchen" && max(f.room, f.beside) == "r-utility" {
			between += f.area
		}
		if f.kind == Floor && f.room == "r-utility" {
			floor = f.area
		}
	}
	// the wall to the hall is 205 mm thick, with its middle at x = 6862.5; the outside of the house is at x = 10720
	near(t, "from the outside to the middle of the hall wall", between, (10.72-6.8625)*2.8, 0.15)
	near(t, "plan of the utility room", floor, (10.72-6.8625)*(6.5325-4.2575), 0.05)
}

func TestGapsHaveNames(t *testing.T) {
	b, g := blocks(t, block{"ground", 0, 2500, box(0, 0, 4000, 4000)}, block{"attic", 2800, 2500, box(0, 0, 4000, 4000)}, block{"sunk", 0, 2500, box(4000, 0, 2000, 4000)})
	g.Storeys[1].Elevation = geometry.Quantity{}
	attic := "Attic"
	g.Storeys[1].Name = &attic
	low := -400.0
	g.Rooms[2].Floor = &geometry.Surface{Facets: [][]geometry.Point3{{{4000, 0, low}, {6000, 0, low}, {6000, 4000, low}}}}
	b.Heat = all(g, always)
	e := skin(t, b, g)
	if len(e.Gaps) != 2 || e.Gaps[0].Text != "Attic: the height is not known, so it is not in the areas." || !strings.HasPrefix(e.Gaps[1].Text, "r-sunk: the floor lies higher or lower") {
		t.Errorf("%+v", e.Gaps)
	}
}

// Above a ceiling without a roof nobody knows what is there; it is asked, and not taken for a loft.
func TestCeilingWithNothingRecordedAbove(t *testing.T) {
	b, g := blocks(t, block{"ground", 0, 2500, box(0, 0, 4000, 4000)})
	b.Heat = all(g, always)
	for _, x := range skin(t, b, g).Groups {
		if x.Kind == Ceiling && (x.Other != Unknown || !x.Open) {
			t.Errorf("%+v", x)
		}
	}
}

// Where a size is only assumed, the area is too, and the sums say how much of it.
func TestAreasFromEstimatedSizes(t *testing.T) {
	b, g := blocks(t, block{"ground", 0, 2500, box(0, 0, 4000, 4000)})
	b.Heat = all(g, always)
	for known, want := range map[bool]float64{true: 0, false: 2*16 + 16*2.5} {
		g.Rooms[0].Determined, g.Rooms[0].Provenance = known, observation.Survey
		near(t, "estimated", skin(t, b, g).Total.Unsure, want, 0.01)
	}
}

// A terrace on the roof is a storey without walls of its own. Nothing of the house is missing there.
func TestATerraceIsNoGap(t *testing.T) {
	b, g := blocks(t, block{"ground", 0, 2500, box(0, 0, 4000, 4000)}, block{"deck", 2800, 0, box(0, 0, 4000, 4000)})
	g.Rooms[1].Type = "core:terrace"
	b.Heat = all(g, always)
	e := skin(t, b, g)
	if len(e.Gaps) != 0 {
		t.Errorf("%+v", e.Gaps)
	}
	top := 0.0
	for _, p := range e.Parts {
		if p.Kind == Ceiling {
			top += p.Area
		}
	}
	near(t, "ceiling below the terrace", top, 16, 0.01)
}

// The height of the storey is known here, so the gap must not say that it is not.
func TestAPlaceWithoutARoomIsNotAStoreyWithoutAHeight(t *testing.T) {
	b, g := blocks(t, block{"ground", 0, 0, box(0, 0, 4000, 4000)})
	g.Rooms[0].Polygon = box(0, 0, 3000, 4000)
	b.Heat = all(g, always)
	for _, x := range skin(t, b, g).Gaps {
		if x.Object == "s-ground" && !strings.Contains(x.Text, "no room with a known height") {
			t.Errorf("%+v", x)
		}
	}
}

func TestNotKnownBehindASideWithAWindow(t *testing.T) {
	b, r := houses.Example(t, "terraced-house").Derive()
	b.Heat = all(r.Geometry, always)
	e := skin(t, b, r.Geometry)
	for _, id := range sideWalls(e, "A") {
		if !e.Assumable(id) {
			t.Errorf("%s is not assumed", id)
		}
		b.Heat.Beyond = append(b.Heat.Beyond, building.Beyond{Object: id, Is: Unknown})
	}
	e = skin(t, b, r.Geometry)
	for _, x := range e.Groups {
		if x.Kind == Wall && x.Side == "A" && (x.Other != Unknown || !x.Said || x.Assumed || !x.Assumable) {
			t.Errorf("%+v", x)
		}
	}
}
