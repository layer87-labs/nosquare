package heat

import (
	"context"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func near(t *testing.T, what string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s: %.3f, want %.3f", what, got, want)
	}
}

func testdata(t *testing.T, name string) *houses.House {
	t.Helper()
	if slices.Contains(houses.Examples, name) {
		return houses.Example(t, name)
	}
	return houses.Open(t, filepath.Join(houses.Root(), "geometry", "testdata", name))
}

// all says of every room whether it is heated.
func all(g *geometry.Geometry, heated func(room string) bool) *building.Heat {
	h := &building.Heat{}
	for _, r := range g.Rooms {
		h.Rooms = append(h.Rooms, building.HeatRoom{Room: r.ID, Heated: heated(r.ID)})
	}
	return h
}

func always(string) bool { return true }

func skin(t *testing.T, b *building.Building, g *geometry.Geometry) *Envelope {
	t.Helper()
	e, err := Skin(context.Background(), b, g, "en")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// The surface of the heated volume is closed: what looks up has the plan of what looks down, and what looks one way has the
// size of what looks the other way. A part that is lost or counted twice breaks that. The totals are worked out by hand.
func TestSurfaceIsClosed(t *testing.T) {
	flat := func(length, width, height float64) float64 { return 2*length*width + 2*(length+width)*height }
	for name, total := range map[string]float64{
		"detached-house": 0, "terraced-house": 0,
		// 6 x 4 m, 3 m high rooms with a flat ceiling 2.5 m over the floor, on a cellar of 3 x 4 m that is 3 m deep:
		// floors and ceilings 40 m² each, walls 14 m x 3 m and 28 m x 2.5 m
		"small-cellar": 2*40 + 14*3 + 28*2.5,
		// two houses of 4 x 4 and 3 x 4 m, 2.5 m high
		"parts-and-terrace": flat(4, 4, 2.5) + flat(3, 4, 2.5),
		// 6 x 4 m under a gable of 45 degrees from 3.5 m to 6.5 m; the attic adds nothing
		"smaller-attic": 24 + 24*math.Sqrt2 + 2*4*3.5 + 2*6*(3.5+6.5)/2,
	} {
		t.Run(name, func(t *testing.T) {
			b, r := testdata(t, name).Derive()
			cut, err := faces(context.Background(), b, r.Geometry)
			if err != nil || len(cut.gaps) > 0 {
				t.Fatal(err, cut)
			}
			pitch := map[string]float64{}
			for _, x := range r.Geometry.Roofs {
				for _, p := range x.Planes {
					pitch[x.ID+"/"+p.ID] = p.Pitch
				}
			}
			for _, x := range r.Geometry.Elements {
				if x.On != nil {
					pitch[x.ID] = pitch[x.On.Roof+"/"+x.On.Plane]
				}
			}
			var east, north, up, sum float64
			for _, f := range cut.faces {
				if f.paired {
					continue
				}
				if f.area < 0 {
					t.Errorf("%s has %g m²", f.object, f.area)
				}
				sum += f.area
				slope, upright := pitch[f.object]*math.Pi/180, 0.0
				switch f.kind {
				case Floor:
					up -= f.area
				case Ceiling, RoofPart, RoofWindow:
					up += f.area * math.Cos(slope)
					upright = math.Sin(slope)
				default:
					upright = 1
				}
				if f.direction != nil {
					east += f.area * upright * math.Cos(*f.direction*math.Pi/180)
					north += f.area * upright * math.Sin(*f.direction*math.Pi/180)
				}
			}
			near(t, "along x", east, 0, 0.2)
			near(t, "along y", north, 0, 0.2)
			near(t, "up and down", up, 0, 0.05) // a pitch is rounded to a tenth of a degree
			if total > 0 {
				near(t, "all together", sum, total, 0.01)
			}
		})
	}
}

// Whatever is between a heated and an unheated room belongs to both envelopes, everything else to one of them.
func TestSharedPartsCountOnBothSides(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house"} {
		b, r := houses.Example(t, name).Derive()
		cold := map[string]bool{}
		for i, room := range r.Geometry.Rooms {
			cold[room.ID] = i%3 == 0
		}
		sum := func(heated func(string) bool) (total, between float64) {
			b.Heat = all(r.Geometry, heated)
			for _, p := range skin(t, b, r.Geometry).Parts {
				total += p.Area
				if p.Beside != "" {
					between += p.Area
				}
			}
			return total, between
		}
		whole, none := sum(always)
		one, shared := sum(func(id string) bool { return !cold[id] })
		two, sharedToo := sum(func(id string) bool { return cold[id] })
		near(t, name+": inside a heated house", none, 0, 0)
		if shared < 20 {
			t.Errorf("%s: only %g m² between the rooms", name, shared)
		}
		near(t, name+": from both sides", shared, sharedToo, 1e-9)
		near(t, name+": both envelopes", one+two-2*shared, whole, 0.3) // every area is rounded
	}
}

func TestPartsOfTheDetachedHouse(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	b.Heat = all(r.Geometry, always)
	e := skin(t, b, r.Geometry)
	area := map[string]float64{}
	for _, x := range e.Groups {
		area[x.ID] = x.Area
	}
	near(t, "floor", area["floor/ground"], 10.72*8.72, 0.05)
	// south side: 10.72 m x 2.8 m, and the upper storey up to the underside of the roof at the outside of the wall:
	// 3312 mm at the eaves, 500 mm further out, rising 3888 mm on 4860 mm
	upper := 3.312 + 0.5*3.888/4.860 - 2.8
	near(t, "south side", area["wall/A/outside"]+area["window/A"], 10.72*(2.8+upper), 0.05)
	// the ceilings are at 5200 mm; the slopes reach that 1860 mm inside, on both sides
	near(t, "slopes with their windows", area["e-roof/south"]+area["e-roof/north"]+area["roof_window"], 2*10.72*1.86*math.Hypot(1, 0.8), 0.05)
	near(t, "ceilings below the loft", area["ceiling/loft"], 10.72*(8.72-2*1.86), 0.05)
	for _, x := range e.Parts {
		if x.Other == Unknown {
			t.Errorf("%s: other side not known though every side has a window", x.ID)
		}
	}
	for _, x := range e.Groups {
		if x.Kind == Wall && (!x.Assumed || !x.Open || !strings.Contains(x.Beyond, "outside air, assumed")) {
			t.Errorf("%s: nobody has said what is there: %+v", x.Name, x)
		}
	}
	if len(e.Unsaid) != 0 || len(e.Gone) != 0 {
		t.Error(e.Unsaid, e.Gone)
	}
	names := map[string]bool{}
	for _, x := range e.Groups {
		if names[x.Name] {
			t.Errorf("two groups are called %s", x.Name)
		}
		names[x.Name] = true
	}
}

// The long sides of a terraced house have no window: the model cannot know that neighbours stand there.
func TestTheOtherSideIsAskedNotGuessed(t *testing.T) {
	b, r := houses.Example(t, "terraced-house").Derive()
	b.Heat = all(r.Geometry, always)
	others := func() map[string]map[string]bool {
		found := map[string]map[string]bool{}
		for _, p := range skin(t, b, r.Geometry).Parts {
			if p.Kind == Wall {
				if found[p.Side] == nil {
					found[p.Side] = map[string]bool{}
				}
				found[p.Side][p.Other] = true
			}
		}
		return found
	}
	before := others()
	for side, want := range map[string]string{"A": Outside, "B": Unknown, "C": Outside, "D": Unknown} {
		if got := slices.Collect(maps.Keys(before[side])); len(got) != 1 || got[0] != want {
			t.Errorf("side %s: %v, want %s", side, got, want)
		}
	}
	for _, w := range r.Geometry.Walls {
		if w.External {
			b.Heat.Beyond = append(b.Heat.Beyond, building.Beyond{Object: w.ID, Is: NeighbourHeated})
		}
	}
	if after := others(); !after["B"][NeighbourHeated] || after["B"][Unknown] {
		t.Errorf("after somebody has said it: %v", after)
	}
}

func TestWithoutAWordNothingIsAssumed(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	e := skin(t, b, r.Geometry)
	if len(e.Parts) != 0 || len(e.Unsaid) != len(e.Rooms) {
		t.Errorf("%d parts, %d of %d rooms unsaid", len(e.Parts), len(e.Unsaid), len(e.Rooms))
	}
	b.Heat = &building.Heat{Rooms: []building.HeatRoom{{Room: "r-living", Heated: true}, {Room: "r-gone", Heated: true}},
		Beyond: []building.Beyond{{Object: "w-gone", Is: Outside}}}
	e = skin(t, b, r.Geometry)
	if !slices.Equal(e.Gone, []string{"r-gone", "w-gone"}) {
		t.Errorf("gone: %v", e.Gone)
	}
	for _, p := range e.Parts {
		if p.Room != "r-living" || p.Beside != "" && p.Other != Unknown {
			t.Errorf("%+v", p)
		}
	}
}

func TestWallsInTheGround(t *testing.T) {
	h := testdata(t, "small-cellar")
	b, r := h.Derive()
	ground := 2000.0
	r.Geometry.Building.Ground = &geometry.Quantity{Value: &ground, Determined: true}
	b.Heat = all(r.Geometry, func(id string) bool { return id == "r-cellar" })
	sum := map[string]float64{}
	for _, p := range skin(t, b, r.Geometry).Parts {
		sum[p.Kind+" "+p.Other] += p.Area
	}
	near(t, "in the ground", sum["wall ground"], 14*2, 0.01)
	near(t, "above it", sum["wall unknown"], 14*1, 0.01)
	near(t, "to the rooms above", sum["ceiling unheated"], 12, 0.01)
	near(t, "floor", sum["floor ground"], 12, 0.01)
}

func TestHeatIsWrittenAndReadAgain(t *testing.T) {
	ctx := context.Background()
	h := houses.Example(t, "detached-house")
	b, _ := h.Derive()
	want := building.Heat{Rooms: []building.HeatRoom{{Room: "r-study", Heated: false}, {Room: "r-hall", Heated: true}},
		Beyond: []building.Beyond{{Object: "w-study-out-2", Is: NeighbourHeated}, {Object: "r-hall/floor", Is: Ground}}}
	if err := b.SetHeat(ctx, h, want); err != nil {
		t.Fatal(err)
	}
	b, _ = h.Derive()
	if b.Heat == nil || len(b.Heat.Rooms) != 2 || b.Heat.Rooms[0].Room != "r-hall" || b.Heat.Beyond[1].Is != NeighbourHeated {
		t.Fatalf("read back: %+v", b.Heat)
	}
	first := h.Text("model/heat.yaml")
	slices.Reverse(want.Rooms)
	if err := b.SetHeat(ctx, h, want); err != nil || h.Text("model/heat.yaml") != first {
		t.Errorf("the same content in another order makes another file: %v", err)
	}
	want.Beyond[0].Is = "the sea"
	if err := b.SetHeat(ctx, h, want); err == nil || !strings.Contains(err.Error(), "heat.yaml") {
		t.Errorf("nonsense was stored: %v", err)
	}
	if h.Text("model/heat.yaml") != first {
		t.Error("after a refusal the file is another one")
	}
}

// Every operation fails once, as a defect and as a shape that cannot be computed. The estimate goes on, and names what is not
// in it.
func TestOneFailureLeavesTheRestOfTheHouse(t *testing.T) {
	for _, name := range []string{"small-cellar", "smaller-attic", "parts-and-terrace"} {
		b, r := testdata(t, name).Derive()
		b.Heat = all(r.Geometry, always)
		whole := skin(t, b, r.Geometry)
		places := 0
		if _, err := Cut(plane.Probed(t.Context(), func() { places++ }), b, r.Geometry); err != nil || places == 0 {
			t.Fatal(err, places)
		}
		step := 1
		if testing.Short() {
			step = 7
		}
		for chosen := 0; chosen < places; chosen += step {
			for _, defect := range []bool{true, false} {
				n, defects := 0, 0
				cut, err := Cut(plane.ProbedKit(t.Context(), func(k *plane.Kit) {
					if n++; n == chosen+1 && defect {
						defects = 1
						panic("a defect")
					} else if n == chosen+1 {
						k.Broken(fault.New(fault.Geometry, "", "a shape that cannot be computed"))
					}
				}), b, r.Geometry)
				if err != nil {
					t.Fatalf("%s, operation %d: %v", name, chosen, err)
				}
				e := cut.Skin(b, r.Geometry, "en")
				if len(cut.Defects) != defects || !slices.ContainsFunc(e.Gaps, func(x Gap) bool {
					return x.Why == "lost" && x.Name != "" && strings.Contains(x.Text, "could not be computed")
				}) {
					t.Errorf("%s, operation %d: %d defects, gaps %+v", name, chosen, len(cut.Defects), e.Gaps)
				}
				if len(r.Geometry.Rooms) > 1 && e.Total.Area == 0 && len(r.Geometry.Storeys) > 1 {
					t.Errorf("%s, operation %d: nothing is left", name, chosen)
				}
				if e.Total.Area > whole.Total.Area*1.5 {
					t.Errorf("%s, operation %d: %v m² instead of %v", name, chosen, e.Total.Area, whole.Total.Area)
				}
				if !e.Partial || e.Lacking == "" || len(e.Gone) > 0 || e.Total.Known() && e.Total.Text != "" && !strings.Contains(e.Total.Text, ", without ") {
					t.Errorf("%s, operation %d: the total stands alone: %q %q, gone %v", name, chosen, e.Total.Text, e.Lacking, e.Gone)
				}
			}
		}
	}
}

// Half a house must not look like a whole one: wherever a figure of all of it stands, it names the storey that is missing. What
// was recorded there is not gone.
func TestAHouseWithoutAStoreySaysSoBesideEveryFigure(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	b.Heat = all(r.Geometry, always)
	e := skin(t, b, r.Geometry)
	b.Heat.Temperatures, b.Heat.Values = cold(), everywhere(e, 1)
	var outer []string
	for _, p := range e.Parts {
		if p.Kind == Wall && p.Other == Outside && !slices.Contains(outer, p.Object) {
			outer = append(outer, p.Object)
		}
	}
	b.Heat.Measures = []building.Measure{insulation(OutsideWall, 140, 0.035, outer...)}
	whole := skin(t, b, r.Geometry)
	if whole.Partial || whole.Lacking != "" || strings.Contains(whole.Total.Text, "without") || len(whole.Gone) > 0 {
		t.Fatalf("a whole house: %q %q %v", whole.Total.Text, whole.Lacking, whole.Gone)
	}
	for chosen := 0; ; chosen++ {
		n := 0
		cut, err := Cut(plane.Probed(t.Context(), func() {
			if n++; n == chosen+1 {
				panic("a defect")
			}
		}), b, r.Geometry)
		if err != nil {
			t.Fatal(err)
		}
		if len(cut.Defects) == 0 {
			t.Fatal("no operation costs the ground floor")
		}
		e := cut.Skin(b, r.Geometry, "en")
		if !slices.ContainsFunc(e.Gaps, func(x Gap) bool { return x.Object == "s-ground" }) {
			continue
		}
		if e.Total.Watts.High > whole.Total.Watts.High*0.8 {
			t.Errorf("%v W without a storey, %v W with it", e.Total.Watts, whole.Total.Watts)
		}
		for where, text := range map[string]string{"total": e.Total.Text, "before": e.Plan.Before.Text, "after": e.Plan.After.Text, "sentence": e.Lacking} {
			if !strings.Contains(text, "Ground floor") {
				t.Errorf("%s: %q", where, text)
			}
		}
		if len(e.Gone) > 0 || !e.Uncomputed("w-living-out-1") || !e.Uncomputed("r-living/floor") || e.Uncomputed("w-none") {
			t.Errorf("gone: %v", e.Gone)
		}
		if len(e.Plan.Open) == 0 || !strings.Contains(e.Plan.Open[0], "too small here") {
			t.Errorf("the plan: %v", e.Plan.Open)
		}
		return
	}
}
