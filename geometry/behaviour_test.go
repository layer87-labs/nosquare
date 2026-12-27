package geometry_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/solve"
)

func derive(ctx context.Context, b *building.Building) (*geometry.Result, error) {
	r, err := geometry.Derive(ctx, b, geometry.Options{})
	if err == nil {
		err = houses.Defect(r)
	}
	return r, err
}

func near(t *testing.T, what string, got, want, tolerance float64) {
	t.Helper()
	if !(math.Abs(got-want) <= tolerance) {
		t.Errorf("%s: got %v, want %v ± %v", what, got, want, tolerance)
	}
}

func point(t *testing.T, g *geometry.Geometry, id string) *geometry.Point {
	t.Helper()
	return houses.By(t, g.Points, func(p *geometry.Point) string { return p.ID }, id)
}

func room(t *testing.T, g *geometry.Geometry, id string) *geometry.Room {
	t.Helper()
	return houses.By(t, g.Rooms, func(r *geometry.Room) string { return r.ID }, id)
}

func wall(t *testing.T, g *geometry.Geometry, id string) *geometry.Wall {
	t.Helper()
	return houses.By(t, g.Walls, func(w *geometry.Wall) string { return w.ID }, id)
}

func stair(t *testing.T, g *geometry.Geometry, id string) *geometry.Stair {
	t.Helper()
	return houses.By(t, g.Stairs, func(s *geometry.Stair) string { return s.ID }, id)
}

func distance(p, q string, value float64) houses.Row {
	return houses.Row{"kind": "distance", "from": p, "to": q, "value": value}
}

func area(r []geometry.Point3) float64 {
	sum := 0.0
	for i, p := range r {
		q := r[(i+1)%len(r)]
		sum += p[0]*q[1] - q[0]*p[1]
	}
	return math.Abs(sum) / 2
}

func TestLaserOutweighsThePlan(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(distance("p-living-1", "p-living-2", 6380))
	_, r := h.Derive()
	p, q := point(t, r.Geometry, "p-living-1"), point(t, r.Geometry, "p-living-2")
	near(t, "width", *q.X-*p.X, 6380, 0.2)
	if p.Provenance != "survey" {
		t.Error(p.Provenance)
	}
}

func TestSpiritLevelReplacesTheAssumptionThatFloorAndWallAreTrue(t *testing.T) {
	h := houses.Example(t, "detached-house")
	_, before := h.Derive()
	floor := room(t, before.Geometry, "r-study").Floor
	if floor.Provenance != "assumed" || len(floor.Assumptions) != 1 || floor.Slope != nil {
		t.Errorf("before: %+v", floor)
	}
	const file = "model/storeys/ground.yaml"
	at := strings.Index(h.Text(file), `id: "r-study"`)
	rest := h.Text(file)[at:]
	study := rest[:strings.Index(rest, "ceiling:")]
	h.Edit(file, study, strings.Replace(study, `surface: "level"`, `surface: "plane"`, 1))
	level := func(row houses.Row) houses.Row {
		row["kind"], row["length"], row["sigma"] = "level_reading", 1000, 1
		return row
	}
	onFloor := map[string]string{"room": "r-study", "surface": "floor"}
	h.Add(
		level(houses.Row{"target": onFloor, "from": "p-study-1", "to": "p-study-2", "value": 8}),
		level(houses.Row{"target": onFloor, "from": "p-study-4", "to": "p-study-3", "value": 8}),
		level(houses.Row{"target": onFloor, "from": "p-study-1", "to": "p-study-4", "value": 0}),
		level(houses.Row{"target": map[string]string{"wall": "w-study-hall", "room": "r-study"}, "value": 5}),
	)
	_, r := h.Derive()
	floor = room(t, r.Geometry, "r-study").Floor
	if floor.Slope == nil || floor.Provenance != "survey" || len(floor.Assumptions) != 0 {
		t.Fatalf("after: %+v", floor)
	}
	near(t, "slope", floor.Slope.PerMetre, 8, 0.1)
	near(t, "direction", floor.Slope.Direction, 0, 0.5)
	w := wall(t, r.Geometry, "w-study-hall")
	near(t, "lean", *w.Faces[0].Lean.Value, 5, 0)
	for _, s := range w.Solids {
		if s.Role == "pier" {
			low, high := math.Inf(1), math.Inf(-1)
			for _, p := range s.Top {
				low, high = min(low, p[0]), max(high, p[0])
			}
			near(t, "face at the top", low, 3374, 0.2) // 3360 + 5 mm/m over 2.8 m
			near(t, "other face", high, 3505, 0)
			break
		}
	}
	if n := len(r.Report.OverriddenAssumptions); n != 2 {
		t.Errorf("%d overridden assumptions, want 2", n)
	}
}

func TestSlopeInPercent(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{
		"kind": "slope", "target": map[string]string{"room": "r-shower", "surface": "floor"},
		"from": "p-shower-1", "to": "p-shower-2", "value": 1, "unit": "percent", "sigma": 0.05,
	})
	_, r := h.Derive()
	near(t, "rise", *point(t, r.Geometry, "p-shower-2").ZFloor-*point(t, r.Geometry, "p-shower-1").ZFloor, 33.95, 0.3)
}

func TestRawDimensionsAreConverted(t *testing.T) {
	h := houses.Example(t, "detached-house")
	side := distance("p-study-1", "p-study-2", 3020)
	side["reference"] = "structural"
	diagonal := distance("p-study-1", "p-study-3", 5300)
	diagonal["reference"] = "structural"
	h.Add(side, diagonal, houses.Row{
		"kind": "thickness", "wall": "w-living-hall", "at": "op-living-door", "value": 180, "sigma": 1,
		"reference": "structural",
	})
	_, r := h.Derive()
	g := r.Geometry
	near(t, "side", *point(t, g, "p-study-2").X-*point(t, g, "p-study-1").X, 2990, 0.5) // 15 mm plaster on both sides
	near(t, "wall", wall(t, g, "w-living-hall").Thickness.Mean, 210, 2)                 // 180 masonry and 2 x 15 plaster
	if s := r.Report.Skipped; len(s) != 1 || s[0].ID != "o-test-2" || s[0].Rule != "reference_not_convertible" {
		t.Errorf("a raw diagonal has no conversion: %+v", s)
	}
}

func TestHeightsFromReferenceLinesOfTwoRooms(t *testing.T) {
	// line laser: 1000 above the hall floor; the line in the study lies 50 higher and 1010 above its floor
	h := houses.Example(t, "detached-house")
	for _, n := range []string{"1", "2", "3", "4"} {
		h.Add(houses.Row{"kind": "height_below_line", "at": "p-hall-" + n, "value": 1000, "sigma": 1},
			houses.Row{"kind": "height_below_line", "at": "p-study-" + n, "value": 1010, "sigma": 1})
	}
	h.Add(houses.Row{"kind": "level_transfer", "from": "r-hall", "to": "r-study", "value": 50, "sigma": 1},
		houses.Row{"kind": "height_above_line", "at": "p-study-1", "value": 1480, "sigma": 1})
	_, r := h.Derive()
	study, hall := point(t, r.Geometry, "p-study-1"), point(t, r.Geometry, "p-hall-1")
	near(t, "step", *study.ZFloor-*hall.ZFloor, 40, 0.3)
	near(t, "height", *study.ZCeiling-*study.ZFloor, 2490, 0.3)
}

func TestUnknownLayerIsTheRemainder(t *testing.T) {
	_, r := houses.Example(t, "terraced-house").Derive()
	w := wall(t, r.Geometry, "w-parlour-corridor")
	plaster, masonry := w.Layers[0], w.Layers[1]
	if *plaster.Thickness.Value != 20 || plaster.Remainder || !masonry.Remainder {
		t.Errorf("%+v", w.Layers)
	}
	near(t, "masonry", *masonry.Thickness.Value, w.Thickness.Mean-40, 0.1)
}

func TestHalfTurnWithWinders(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.Edit("model/elements/stairs.yaml", "risers: 1,", "risers: 4,")
	h.DropLines("observations/2026-01-10-a.jsonl", "p-stair-upper")
	for p, at := range map[string][2]float64{
		"p-stair-upper-3": {1000, 6200}, "p-stair-upper-4": {2000, 6200},
		"p-stair-upper-2": {1000, 5300}, "p-stair-upper-1": {4000, 5300},
	} {
		h.Add(houses.Row{"kind": "coordinate", "at": p, "value": at, "sigma": 0.01})
	}
	_, r := h.Derive()
	s := stair(t, r.Geometry, "e-stair-upper")
	if s.Risers != 18 {
		t.Errorf("%d risers, want 18", s.Risers)
	}
	total := 0.0
	low, high := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, winder := range s.Solids[11:14] {
		total += area(winder.Bottom)
		for _, p := range winder.Bottom {
			for i := range low {
				low[i], high[i] = min(low[i], p[i]), max(high[i], p[i])
			}
		}
	}
	near(t, "area", total, 850*1750, 15000)
	for i, want := range [][2]float64{{150, 1000}, {4875, 6625}} {
		near(t, "low", low[i], want[0], 2)
		near(t, "high", high[i], want[1], 2)
	}
}

func TestOpenStairHasThinTreadsBetweenStrings(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.Edit("model/elements/stairs.yaml", `to: "s-attic"`, "to: \"s-attic\"\n    construction: \"open\"")
	_, r := h.Derive()
	treads, strs := 0, 0
	for _, s := range stair(t, r.Geometry, "e-stair-upper").Solids {
		height := s.Top[0][2] - s.Bottom[0][2]
		switch s.Role {
		case "step":
			treads++
			near(t, "tread", height, 40, 0.1)
		case "string":
			strs++
			if height > 281 {
				t.Errorf("string is %v high", height)
			}
		}
	}
	if treads != 14 || strs == 0 {
		t.Errorf("%d treads, %d strings", treads, strs)
	}
}

func TestVoidOfUnknownHeightIsNotInvented(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.DropLines("observations/plan.jsonl", `"r-washroom/ceiling/space"`)
	_, r := h.Derive()
	if v := room(t, r.Geometry, "r-washroom").Ceiling.Void; v != nil {
		t.Errorf("%+v", v)
	}
}

func TestStairOfAFewRisersCannotFillTheMemory(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.Edit("model/elements/stairs.yaml", "risers: 1,", "risers: 100000000,")
	b, err := building.Load(t.Context(), h, building.Limits{})
	if err != nil {
		return // refused even earlier
	}
	if _, err = derive(t.Context(), b); fault.CodeOf(err) != fault.Limit {
		t.Errorf("got %v, want E_LIMIT", err)
	}
}

func TestDeriveStopsWithItsContext(t *testing.T) {
	b, _ := houses.Example(t, "detached-house").Derive()
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := derive(ctx, b); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

type broken struct{}

func (broken) Name() string { return "broken" }

func (broken) Solve(context.Context, *solve.Problem) (*solve.Solution, error) { panic("broken") }

func TestAPanicBecomesAnErrorWithACode(t *testing.T) {
	b, _ := small(t, "posts").Derive()
	r, err := geometry.Derive(t.Context(), b, geometry.Options{Solver: broken{}})
	var crash *fault.Panic
	if r != nil || fault.CodeOf(err) != fault.Internal || !errors.As(err, &crash) || len(crash.Stack) == 0 {
		t.Errorf("got %v, %v", r, err)
	}
}

// FuzzDerive feeds whatever still loads as a building into the geometry: nothing may panic or run away.
func FuzzDerive(f *testing.F) {
	for _, name := range []string{"surveyed-room", "dormer", "steel-ring-lintel"} {
		h := houses.Open(f, filepath.Join("testdata", name))
		files, _ := h.List(f.Context(), "model/storeys")
		sessions, _ := h.List(f.Context(), "observations")
		f.Add(name, []byte(h.Text(files[0])), []byte(h.Text(sessions[len(sessions)-1])))
	}
	f.Fuzz(func(t *testing.T, name string, storey, session []byte) {
		if strings.ContainsAny(name, `/\.*?[`) || name == "" {
			return
		}
		if found, _ := filepath.Glob(filepath.Join("testdata", name, "nosquare.yaml")); len(found) == 0 {
			return
		}
		h := houses.Open(t, filepath.Join("testdata", name))
		files, _ := h.List(t.Context(), "model/storeys")
		sessions, _ := h.List(t.Context(), "observations")
		_ = h.Write(t.Context(), files[0], storey)
		_ = h.Write(t.Context(), sessions[len(sessions)-1], session)
		b, err := building.Load(t.Context(), h, building.Limits{})
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		start := time.Now()
		_, err = derive(ctx, b)
		var crash *fault.Panic
		if errors.As(err, &crash) {
			t.Errorf("%v\n%s", crash, crash.Stack)
		}
		if spent := time.Since(start); spent > 20*time.Second {
			t.Errorf("took %v after a limit of 5 s", spent)
		}
	})
}

func small(t *testing.T, name string) *houses.House {
	t.Helper()
	return houses.Open(t, filepath.Join("testdata", name))
}

const drawing = "observations/drawing-a-101-a.jsonl"

func rafters(t *testing.T, r *geometry.Result) *geometry.Element {
	t.Helper()
	return houses.By(t, r.Geometry.Elements, func(e *geometry.Element) string { return e.ID }, "e-rafters")
}

func TestWallsStandOnTheRawSlab(t *testing.T) {
	h := small(t, "posts")
	h.Edit(drawing, `"param": "floor_build_up", "value": 180`, `"param": "floor_build_up", "value": 150`)
	h.Edit(drawing, `"param": "slab_thickness", "value": 250`, `"param": "slab_thickness", "value": 200`)
	_, r := h.Derive()
	strips := 0
	for _, slab := range r.Geometry.Slabs {
		for _, s := range slab.Solids {
			if slab.Storey == "s-ground" && s.Role == "under_wall" {
				strips++
				if s.Bottom[0][2] != -350 || s.Top[0][2] != -150 {
					t.Errorf("strip from %v to %v, want -350 to -150", s.Bottom[0][2], s.Top[0][2])
				}
			}
		}
	}
	w := wall(t, r.Geometry, "w-living-hall")
	if last := w.Solids[len(w.Solids)-1]; strips == 0 || last.Bottom[0][2] != -150 || last.Top[0][2] != 0 {
		t.Errorf("%d strips, the wall ends with %+v", strips, last)
	}
}

// A plan of one storey says nothing about the next one; the walls are there all the same, up to the ceiling.
func TestWallsWithoutTheHeightOfTheNextStorey(t *testing.T) {
	h := small(t, "posts")
	h.DropLines(drawing, `"kind": "level_transfer"`)
	_, r := h.Derive()
	for _, w := range r.Geometry.Walls {
		if w.Storey != "s-ground" {
			continue
		}
		highest := math.Inf(-1)
		for _, s := range w.Solids {
			for _, p := range s.Top {
				highest = max(highest, p[2])
			}
		}
		near(t, w.ID, highest, room(t, r.Geometry, "r-living").Ceiling.Facets[0][0][2], 60)
	}
}

// The edge of a door may be anywhere on its wall without changing the area. The bend of a recess is on a wall as well, and
// does change it.
func TestAreaNeedsTheBendsOfARoom(t *testing.T) {
	for _, c := range []struct {
		boundary string
		known    bool
	}{
		{`"p-hall-1", "p-hall-n1", "p-hall-n4", "p-hall-2"`, true},
		{`"p-hall-1", "p-hall-n1", "p-hall-n2", "p-hall-n3", "p-hall-n4", "p-hall-2"`, false},
	} {
		h := small(t, "posts")
		ground := "model/storeys/ground.yaml"
		h.Edit(ground, `boundary: ["p-hall-1", "p-hall-2"`, "boundary: ["+c.boundary)
		h.Edit(ground, `  - {id: "p-hall-2", kind: "corner"}`, `  - {id: "p-hall-2", kind: "corner"}
  - {id: "p-hall-n1", kind: "corner", on: ["p-hall-1", "p-hall-2"]}
  - {id: "p-hall-n2", kind: "corner"}
  - {id: "p-hall-n3", kind: "corner"}
  - {id: "p-hall-n4", kind: "corner", on: ["p-hall-1", "p-hall-2"]}`)
		at := func(point string, x, y float64) houses.Row {
			return houses.Row{"id": "o-" + point + "-1", "kind": "coordinate", "at": point, "value": []float64{x, y}, "source": "plan", "sigma": 10}
		}
		h.Add(at("p-hall-n2", 5000, 600), at("p-hall-n3", 6000, 600), houses.Row{"id": "o-tape-1", "kind": "distance", "from": "p-living-1", "to": "p-living-2", "value": 3975})
		_, r := h.Derive()
		if hall := room(t, r.Geometry, "r-hall"); hall.Area.Determined != c.known || hall.Determined {
			t.Errorf("%s: area known %t, room known %t", c.boundary, hall.Area.Determined, hall.Determined)
		}
	}
}

func TestSlabThicknessOfOneRoom(t *testing.T) {
	h := small(t, "posts")
	h.Add(houses.Row{"id": "o-more-1", "kind": "dimension", "target": "r-living", "param": "slab_thickness", "value": 300})
	_, r := h.Derive()
	for id, want := range map[string]float64{"slab-living": -480, "slab-hall": -430} {
		slab := houses.By(t, r.Geometry.Slabs, func(s *geometry.Slab) string { return s.ID }, id)
		body := houses.By(t, slab.Solids, func(s geometry.Solid) string { return s.Role }, "body")
		near(t, id, body.Bottom[0][2], want, 0)
	}
}

func TestNetAreaIsWithoutHolesInTheSlab(t *testing.T) {
	_, with := small(t, "shaft").Derive()
	h := small(t, "shaft")
	h.Edit("model/elements/test.yaml", `slabs: ["s-upper"]`, `slabs: ["s-ground"]`)
	_, without := h.Derive()
	var hole []geometry.Point3
	for _, p := range with.Geometry.SlabOpenings[0].Outline {
		hole = append(hole, p.At(0))
	}
	near(t, "net area", without.Geometry.Storeys[1].NetArea-with.Geometry.Storeys[1].NetArea, area(hole)/1e6, 0.011)
}

func TestWallHeightFromTheRawFloor(t *testing.T) {
	h := small(t, "posts")
	h.Edit("model/storeys/ground.yaml", `top: "storey"`, `top: "height"`)
	h.Add(houses.Row{"id": "o-more-1", "kind": "dimension", "target": "w-living-hall", "param": "height", "value": 2180, "datum": "raw"})
	_, r := h.Derive()
	top := 0.0
	for _, s := range wall(t, r.Geometry, "w-living-hall").Solids {
		top = max(top, s.Top[0][2])
	}
	near(t, "top", top, 2000, 0)
}

func TestEavesBelowTheFloorDoNotBelongToTheStoreyBelow(t *testing.T) {
	for _, test := range []struct{ low, high, storeys string }{
		{"[0, -700, 2400]", "[0, 3000, 6100]", "s-upper"},
		{"[0, 1000, 2000]", "[0, 3000, 6100]", "s-ground s-upper"}, // stands in the living room
	} {
		h := small(t, "rafters")
		h.Edit("observations/test.jsonl", "[0, 0, 5000]", test.low)
		h.Edit("observations/test.jsonl", "[0, 3000, 9000]", test.high)
		_, r := h.Derive()
		if got := strings.Join(rafters(t, r).Storeys, " "); got != test.storeys {
			t.Errorf("%s: %s, want %s", test.low, got, test.storeys)
		}
	}
}

func TestColumnOnTheRawSlabBelongsToTheStoreyAboveIt(t *testing.T) {
	const whole = `line: ["p-a", "p-b"], towards: "p-c"`
	for _, test := range []struct{ what, low, high, model, storeys string }{
		{"raw slab", "2720", "5500", whole, "s-upper"}, // the build-up of 130 ends at 2850
		{"finished floor", "2850", "5500", whole, "s-upper"},
		{"below the slab", "0", "2500", whole, "s-ground"},
		{"from below the build-up", "2500", "5500", whole, "s-ground s-upper"},
		{"raw slab of the lowest floor", "-180", "2500", whole, "s-ground"},
		{"passes", "2720", "5500", whole + `, passes: ["s-ground", "s-upper"]`, "s-ground s-upper"},
	} {
		h := small(t, "posts")
		h.Edit("observations/test.jsonl", "[0, 0, 2500]", "[0, 0, "+test.high+"]")
		h.Edit("observations/test.jsonl", "[0, 0, 0]", "[0, 0, "+test.low+"]")
		h.Edit("model/elements/test.yaml", whole, test.model)
		_, r := h.Derive()
		e := r.Geometry.Elements[0]
		if got := strings.Join(e.Storeys, " "); got != test.storeys || e.Storey != e.Storeys[0] {
			t.Errorf("%s: %s in %s, want %s", test.what, got, e.Storey, test.storeys)
		}
	}
}

func TestRowOfMembersThatRises(t *testing.T) {
	h := small(t, "rafters")
	_, level := h.Derive()
	h.Edit("observations/test.jsonl", "[6000, 0]", "[6000, 0, 5600]")
	_, sloping := h.Derive()
	a, b := rafters(t, level).Solids, rafters(t, sloping).Solids
	near(t, "400 from the beginning", b[0].Bottom[0][2]-a[0].Bottom[0][2], 40, 0.1)
	near(t, "last", b[len(b)-1].Bottom[0][2]-a[len(a)-1].Bottom[0][2], 600, 0.1)
}

func TestPartlyMeasuredRoomSaysWhatIsMissing(t *testing.T) {
	h := small(t, "room-without-diagonal") // 4.00 m x 3.00 m, all sides measured
	h.DropLines("observations/test.jsonl", "o-test-3")
	h.DropLines("observations/test.jsonl", "o-test-4")
	_, r := h.Derive()
	got := r.Geometry.Rooms[0].Measured
	if got == nil || !slices.Equal(got.Sides, [][2]string{{"p-a1", "p-a2"}, {"p-a2", "p-a3"}}) || got.Height ||
		!slices.Equal(got.Missing, []string{"diagonal", "height"}) {
		t.Errorf("two sides: %+v", got)
	}
	h.DropLines("observations/test.jsonl", "o-test-2")
	if _, r = h.Derive(); !slices.Equal(r.Geometry.Rooms[0].Measured.Missing, []string{"sides", "diagonal", "height"}) {
		t.Errorf("one side: %+v", r.Geometry.Rooms[0].Measured)
	}
}

// A storey whose height nobody knows is not at the height of the datum: nothing belongs to it for its height, and what is
// there stays where it was.
func TestAStoreyWithoutAHeightTakesNothingFromTheOthers(t *testing.T) {
	storeys := func(g *geometry.Geometry) map[string][]string {
		result := map[string][]string{}
		for _, e := range g.Elements {
			result[e.ID] = e.Storeys
		}
		for _, s := range g.Systems {
			for _, n := range s.Nodes {
				result[n.ID] = []string{n.Storey}
			}
			for _, x := range s.Segments {
				result[x.ID] = x.Storeys
			}
		}
		return result
	}
	_, before := houses.Example(t, "detached-house").Derive()
	h := houses.Example(t, "detached-house")
	const upper = `  - {id: "s-upper", name: "Attic storey", names: {de: "Dachgeschoss"}}
`
	h.Edit("model/building.yaml", upper, upper+`  - {id: "s-loft", name: "Loft"}
`)
	for path, text := range map[string]string{
		"model/storeys/loft.yaml": `storey: {id: "s-loft", outline: []}
points: []
rooms: []
walls: []
openings: []
`,
		"model/elements/loft.yaml": `points:
  - {id: "p-ladder-1", kind: "stair"}
  - {id: "p-ladder-2", kind: "stair"}
elements:
  - {id: "e-ladder", type: "core:stair", from: "s-upper", to: "s-loft", construction: "open", flights: [{line: ["p-ladder-1", "p-ladder-2"], risers: 12}]}
`,
	} {
		if err := h.Write(t.Context(), path, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	h.Add(houses.Row{"kind": "coordinate", "at": "p-ladder-1", "value": []float64{4000, 4500}},
		houses.Row{"kind": "coordinate", "at": "p-ladder-2", "value": []float64{6500, 4500}})
	_, r := h.Derive()
	was, is := storeys(before.Geometry), storeys(r.Geometry)
	if was["e-rafters-south"][0] != "s-upper" || was["e-lintel-front-door"][0] != "s-ground" {
		t.Fatal(was["e-rafters-south"], was["e-lintel-front-door"])
	}
	for id, want := range was {
		if !slices.Equal(is[id], want) {
			t.Errorf("%s belongs to %v, want %v", id, is[id], want)
		}
	}
	s := stair(t, r.Geometry, "e-ladder")
	if s.Rise.Value != nil || len(s.Solids) != 0 || len(s.Footprint) != 4 {
		t.Errorf("a ladder of unknown height rises %v per step, has %d solids and a plan of %d corners", s.Rise.Value, len(s.Solids), len(s.Footprint))
	}
	for _, p := range s.WalkingLine {
		near(t, "the ladder stands on the storey below", p[2], 2800, 0.2)
	}
}

// A knee wall is low, and that says nothing about the middle of the room, nor does a corner of it that is lower still.
func TestAKneeWallDoesNotLimitTheCeiling(t *testing.T) {
	const typed = 2500
	for _, x := range []struct {
		name     string
		measured []float64
		top      float64
	}{ // the roof is 1000 above the corners and 3500 at its ridge
		{"on the slope", []float64{1000, 1000, 1000, 1000}, typed},
		{"one lower", []float64{1000, 1000, 1000, 930}, typed},
		{"two lower", []float64{1000, 1000, 930, 930}, typed},
		{"a level part measured", []float64{1000, 1000, 2300, 2300}, 2300},
		{"none on the slope", []float64{920, 920, 920, 920}, 920}, // no different from a level ceiling
	} {
		h := houses.Open(t, "testdata/below-roof")
		h.DropLines("observations/test.jsonl", `"o-test-23"`)
		h.DropLines("observations/test.jsonl", `"o-test-24"`)
		for i, p := range []string{"p-attic-0d5-0d5", "p-attic-5d5-0d5", "p-attic-5d5-3d5", "p-attic-0d5-3d5"} {
			h.Add(houses.Row{"id": fmt.Sprintf("o-knee-%d", i), "kind": "clear_height", "at": p, "value": x.measured[i]},
				houses.Row{"id": fmt.Sprintf("o-typed-%d", i), "kind": "clear_height", "at": p, "value": typed, "source": "assumption", "sigma": 100})
		}
		_, r := h.Derive()
		c := room(t, r.Geometry, "r-attic").ClearHeight
		if math.Abs(c.Max-x.top) > 15 {
			t.Errorf("%s: the ceiling reaches %g, want %g", x.name, c.Max, x.top)
		}
	}
}

// Threat: the pipes of the example end beside their devices and run at a slant into the wall.
func TestThePipesOfTheExampleRunStraightToTheirDevices(t *testing.T) {
	_, r := houses.Example(t, "detached-house").Derive()
	seen := 0
	for _, s := range r.Geometry.Systems {
		if s.ID != "sys-hot-water" && s.ID != "sys-cold-water" {
			continue
		}
		for _, x := range s.Segments {
			if len(x.Polyline) == 2 { // straight from a valve to what stands beside it
				continue
			}
			seen++
			for i := range x.Polyline[1:] {
				a, b, along := x.Polyline[i], x.Polyline[i+1], 0
				for k := range a {
					if math.Abs(a[k]-b[k]) > 0.5 {
						along++
					}
				}
				if along != 1 {
					t.Errorf("%s runs at a slant from %v to %v", x.ID, a, b)
				}
			}
		}
	}
	if seen < 15 {
		t.Errorf("only %d pipes", seen)
	}
}

// A room whose sides and one diagonal are measured is known. Rough places for its corners change nothing about that.
func TestRoughPlacesOfTheCornersLeaveAMeasuredRoomKnown(t *testing.T) {
	for _, source := range []string{"assumption", "plan"} {
		h := houses.Open(t, filepath.Join("testdata", "surveyed-room"))
		for p, at := range map[string][]float64{"p-a1": {0, 0}, "p-a2": {4000, 0}, "p-a3": {4000, 3000}, "p-a4": {0, 3000}} {
			h.Add(houses.Row{"kind": "coordinate", "at": p, "value": at, "sigma": 300, "source": source})
		}
		_, r := h.Derive()
		if a := room(t, r.Geometry, "r-a"); !a.Determined || !a.Area.Determined || len(r.Report.UndeterminedPoints) > 0 {
			t.Errorf("%s: room known %t, area known %t, points missing %v", source, a.Determined, a.Area.Determined, r.Report.UndeterminedPoints)
		}
	}
}

// Each of the two parts has its place, but nobody knows how far one is from the other: what joins them is not known.
func TestWhatJoinsTwoPartsIsKnownOnlyWhenTheyAreTied(t *testing.T) {
	const file = "observations/a.jsonl"
	inside := []string{"r-a", "op-window", "slab-a", "n-a1", "n-a2", "g-within", "r-b", "slab-b", "n-b1"}
	joining := []string{"w-west", "w-south-a", "w-between", "op-door", "g-across"}
	for _, test := range []struct {
		name   string
		change func(h *houses.House)
		known  []string
	}{
		{"the room lies only roughly in the plan", func(*houses.House) {}, inside},
		{"the plan knows all of it well", func(h *houses.House) { h.Edit(file, `"sigma": 300`, `"sigma": 50`) }, slices.Concat(inside, joining)},
		{"measurements tie the rooms", func(h *houses.House) {
			h.Add(distance("p-a2", "p-b1", 150), distance("p-a3", "p-b4", 150), distance("p-a2", "p-b4", 4002.8))
		}, slices.Concat(inside, joining)},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := houses.TwoParts(t)
			test.change(h)
			_, r := h.Derive()
			g, got := r.Geometry, map[string]bool{}
			for _, x := range g.Rooms {
				got[x.ID] = x.Determined
				if x.Area.Determined != x.Determined {
					t.Errorf("%s and its area: %v, %v", x.ID, x.Determined, x.Area.Determined)
				}
			}
			for _, x := range g.Walls {
				got[x.ID] = x.Determined
				if x.Thickness.Determined != x.Determined {
					t.Errorf("%s and its thickness: %v, %v", x.ID, x.Determined, x.Thickness.Determined)
				}
			}
			for _, x := range g.Openings {
				got[x.ID] = x.Determined
			}
			for _, x := range g.Slabs {
				got[x.ID] = x.Determined
			}
			for _, s := range g.Systems {
				for _, x := range s.Nodes {
					got[x.ID] = x.Determined
				}
				for _, x := range s.Segments {
					got[x.ID] = x.Determined
				}
			}
			for _, id := range slices.Concat(inside, joining) {
				if want := slices.Contains(test.known, id); got[id] != want {
					t.Errorf("%s determined: %v, want %v", id, got[id], want)
				}
			}
			if len(r.Report.UndeterminedPoints) > 0 {
				t.Errorf("points without a place: %v", r.Report.UndeterminedPoints)
			}
		})
	}
}

// A door that only the plan places, in a room that is measured but lies only roughly in that plan: the room needs a
// value that ties the door to its corners, and says so.
func TestDoorKnownOnlyInThePlanIsAskedFor(t *testing.T) {
	const file = "observations/a.jsonl"
	h := houses.TwoParts(t)
	h.DropLines(file, `"p-door-a1"`)
	for p, y := range map[string]float64{"p-door-a1": 1000, "p-door-a2": 1900} {
		h.Add(houses.Row{"kind": "coordinate", "at": p, "value": []float64{5000, y}, "sigma": 50, "source": "assumption"})
	}
	b, r := h.Derive()
	a := room(t, r.Geometry, "r-a")
	if a.Determined || !a.Area.Determined || a.Measured == nil || !slices.Contains(a.Measured.Missing, "openings") {
		t.Errorf("room known %v, area known %v, measured %+v", a.Determined, a.Area.Determined, a.Measured)
	}
	missing, err := geometry.Undetermined(t.Context(), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"p-door-a1", "p-door-a2"} {
		if !missing[p] {
			t.Errorf("%s is not asked for: %v", p, missing)
		}
	}
	if missing["p-a1"] || missing["p-win-j1"] {
		t.Errorf("asked for although it is measured: %v", missing)
	}
}

// A yard measured from the outside corners is as near to them as it was measured, not to a room that nothing ties to them.
func TestGardenIsTiedToThePartItWasMeasuredFrom(t *testing.T) {
	for _, test := range []struct {
		name, from [2]string
		corner     string
		known      bool
	}{
		{[2]string{"measured outside", "the yard ends at an outside corner"}, [2]string{"p-x1", "p-x2"}, "p-x1", true},
		{[2]string{"measured outside", "the yard ends at the room"}, [2]string{"p-x1", "p-x2"}, "p-a1", false},
		{[2]string{"measured from the room", "the yard ends at the room"}, [2]string{"p-a1", "p-a2"}, "p-a1", true},
	} {
		h := houses.TwoParts(t)
		plot := `plot: {id: "plot-1", name: "Plot"}
points:
  - {id: "p-s1", kind: "site"}
  - {id: "p-s2", kind: "site"}
elements:
  - {id: "e-yard", type: "core:paving", outline: ["p-s1", "p-s2", "` + test.corner + `"]}
`
		if err := h.Write(t.Context(), "model/plot.yaml", []byte(plot)); err != nil {
			t.Fatal(err)
		}
		for p, along := range map[string]float64{"p-s1": 0, "p-s2": 3000} {
			h.Add(houses.Row{"kind": "offset", "at": p, "chord": test.from[:], "along": along, "value": -4000, "sigma": 20})
		}
		_, r := h.Derive()
		if got := r.Geometry.Site.Areas[0].Determined; got != test.known {
			t.Errorf("%s, %s: determined %v", test.name[0], test.name[1], got)
		}
	}
}
