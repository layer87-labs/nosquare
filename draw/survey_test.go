package draw

// Buildings as they come from a survey: wings, rooms that are only partly measured, labels close to each other.

import (
	"context"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/draft"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
	"github.com/layer87-labs/nosquare/storage"
)

// courtyard is an invented house of 12.00 m x 8.00 m with a courtyard of 2.60 m x 3.00 m in its south side.
func courtyard(t *testing.T) *geometry.Geometry {
	t.Helper()
	ctx, store := context.Background(), storage.NewMemory(nil)
	if _, err := building.Create(ctx, store, "Courtyard", "en"); err != nil {
		t.Fatal(err)
	}
	sheet, err := os.ReadFile("testdata/courtyard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := draft.Apply(ctx, store, sheet, "courtyard.yaml", false); err != nil {
		t.Fatal(err)
	}
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := geometry.Derive(ctx, b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	houses.Sound(t, r)
	return r.Geometry
}

func planOf(t *testing.T, g *geometry.Geometry) *Sheet {
	t.Helper()
	r := Request{Types: []string{"plan"}, Scale: 50, Storey: g.Storeys[0].ID}
	return sheets(t, modelOf(t, g, "en", 0), r)[0]
}

func room(t *testing.T, g *geometry.Geometry, id string) *geometry.Room {
	t.Helper()
	i := slices.IndexFunc(g.Rooms, func(r *geometry.Room) bool { return r.ID == id })
	if i < 0 {
		t.Fatalf("no room %s", id)
	}
	return g.Rooms[i]
}

// collisions are the pairs of texts that lie on top of each other.
func collisions(c *Canvas) []string {
	type written struct {
		Text
		place     ring
		low, high p2
	}
	var all []written
	for _, x := range c.Flat() {
		if t, ok := x.(Text); ok && t.Value != "" {
			slim := t
			slim.Height *= 0.8
			w := written{Text: t, place: slim.box(-t.Height * 0.05)}
			w.low, w.high = w.place.Bounds()
			all = append(all, w)
		}
	}
	var result []string
	for i, a := range all {
		for _, b := range all[:i] {
			if a.low[0] < b.high[0] && b.low[0] < a.high[0] && a.low[1] < b.high[1] && b.low[1] < a.high[1] &&
				overlap(a.place, b.place) {
				result = append(result, a.Value+" | "+b.Value)
			}
		}
	}
	return result
}

func TestTextsDoNotLieOnEachOther(t *testing.T) {
	t.Parallel()
	if found := collisions(planOf(t, courtyard(t)).Drawing); len(found) > 0 {
		t.Errorf("courtyard: %q", found)
	}
	for _, x := range []struct {
		name  string
		kinds []string
	}{
		{"detached-house", Types()},
		{"terraced-house", []string{"plan", "section", "elevation", "room", "systems"}},
		{"office", []string{"plan"}}, // its many rooms take long and look like those of the houses
	} {
		if testing.Short() && x.name != "detached-house" {
			continue
		}
		for _, kind := range x.kinds {
			for _, s := range drawnOf(t, x.name, kind, 0, "de") {
				if found := collisions(s.Drawing); len(found) > 0 {
					t.Errorf("%s %s: %q", x.name, s.Name, found)
				}
			}
		}
	}
}

func TestEveryPartOfAFacadeHasItsOwnDimensions(t *testing.T) {
	s := planOf(t, courtyard(t))
	outside := dimensions(s, "A-DIMS")
	// the south side in three parts, the courtyard, and the whole house once in each direction
	missing(t, "outside", values(outside), "12.00", "8.00", "5.00", "2.60", "4.40", "3.00")
	for _, whole := range []string{"12.00", "8.00"} {
		if n := times(values(outside), whole); n != 1 {
			t.Errorf("%s is written %d times", whole, n)
		}
	}
	house := area{{{5000, 0}, {5000, 3000}, {7600, 3000}, {7600, 0}, {12000, 0}, {12000, 8000}, {0, 8000}, {0, 0}}}
	for _, d := range outside {
		for _, part := range []float64{0.1, 0.5, 0.9} {
			if at := (side{d.Base, d.Base.Add(plane.Dist(d.P, d.Q), turned(d.Angle))}).at(part); house.Contains(at) {
				t.Errorf("%s stands inside the house at %v", d.Label.Value, at)
			}
		}
		// the rows of a facade begin right in front of it; those of the back of the courtyard stand before the wings
		away := math.Abs(d.Base.Sub(d.P).Dot(plane.Left(turned(d.Angle))))
		if back := d.P[1] == 3000 && d.Q[1] == 3000; !back && away > 50*40 {
			t.Errorf("%s stands %.0f mm in front of what it measures", d.Label.Value, away/50)
		}
	}
}

func TestDimensionsOfThreeFacadesDoNotCross(t *testing.T) {
	outside := dimensions(planOf(t, courtyard(t)), "A-DIMS")
	run := func(d Dimension) side { return side{d.Base, d.Base.Add(plane.Dist(d.P, d.Q), turned(d.Angle))} }
	for i, a := range outside {
		for _, b := range outside[:i] {
			x, y := run(a), run(b)
			if across := turned(a.Angle).Cross(turned(b.Angle)); math.Abs(across) > 0.5 && segmentGap(x.p, x.q, y.p, y.q) < 50*5 {
				t.Errorf("%s crosses or touches %s", a.Label.Value, b.Label.Value)
			}
		}
	}
}

func TestFurnitureIsShownOnRequest(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	pieces := func(r Request) map[string]bool {
		result := map[string]bool{}
		for _, x := range sheets(t, m, r)[0].Drawing.Items {
			if x.Look().Layer == "A-FURNITURE" {
				if result[x.Look().ID] = true; x.Look().Pen != "dim" {
					t.Errorf("%s is drawn with the pen %s", x.Look().ID, x.Look().Pen)
				}
			}
		}
		return result
	}
	plan := Request{Types: []string{"plan"}, Storey: "s-ground"}
	if got := pieces(plan); len(got) != 0 {
		t.Errorf("without the option: %v", got)
	}
	plan.Furniture = true
	if got := pieces(plan); !got["e-table-1"] || !got["e-sofa-1"] || got["e-bed-1"] { // the bed stands upstairs
		t.Errorf("ground floor: %v", got)
	}
	if got := pieces(Request{Types: []string{"room"}, Room: "r-kitchen", Furniture: true}); !got["e-table-1"] || got["e-sofa-1"] {
		t.Errorf("kitchen: %v", got)
	}
}

// member is an upright box with the size as the geometry gives it.
func member(id, kind, section string, size [3]float64) *geometry.Element {
	at := func(z float64) []p3 { return []p3{{0, 0, z}, {900, 0, z}, {900, 250, z}, {0, 250, z}} }
	return &geometry.Element{
		ID: id, Type: kind, Storey: "s-ground", Storeys: []string{"s-ground"}, Section: section, Size: size,
		SizeProvenance: observation.Plan, Direction: p2{1, 0}, Determined: true, State: building.Existing,
		Solids: []geometry.Solid{{Role: "body", Bottom: at(0), Top: at(2700)}},
	}
}

func TestMembersHaveTheirCrossSectionAndTheirLength(t *testing.T) {
	g := courtyard(t)
	for _, kind := range []string{"column", "post", "beam", "lintel"} {
		g.Types["core:"+kind] = registry.Description{Group: "structure"}
	}
	line, placed := "rectangle", "" // a member along a line is length, width, height; a placed one is a box
	g.Elements = []*geometry.Element{
		member("e-1", "core:column", line, [3]float64{2700, 900, 250}),
		member("e-2", "core:column", placed, [3]float64{400, 300, 2500}),
		member("e-3", "core:post", line, [3]float64{2600, 120, 140}),
		member("e-4", "core:post", placed, [3]float64{160, 180, 2400}),
		member("e-5", "core:beam", line, [3]float64{4000, 200, 320}),
		member("e-6", "core:beam", placed, [3]float64{3000, 220, 340}),
		member("e-7", "core:lintel", line, [3]float64{1500, 300, 240}),
	}
	m := modelOf(t, g, "en", 0)
	s := m.structure()
	var got []string
	for _, row := range s.rows(s.members) {
		got = append(got, row[2]+" "+row[3])
	}
	want := []string{
		"90/25 2.70", "40/30 2.50", "12/14 2.60", "16/18 2.40", "20/32 4.00", "22/34 3.00", "30/24 1.50",
	}
	if !slices.Equal(got, want) {
		t.Errorf("cross-section and length: %v, want %v", got, want)
	}
}

func TestRoofWindowHasItsOutlineInAnElevation(t *testing.T) {
	g := load(t, "detached-house")
	g.Elements = slices.DeleteFunc(g.Elements, func(e *geometry.Element) bool { return e.On != nil }) // only the window of this test
	roof := g.Roofs[0].Planes[0]
	fit, ring := plane.Fit(roof.Ring), plane.PlanRing(roof.Ring)
	low, high := ring.Bounds()
	middle := plane.Mid(low, high)
	pane := geometry.RoofPlane{ID: "pane", Thickness: roof.Thickness, Pitch: roof.Pitch}
	for _, d := range []p2{{-400, -500}, {400, -500}, {400, 500}, {-400, 500}} {
		at := middle.Add(1, d)
		pane.Ring = append(pane.Ring, at.At(fit.Z(at)))
		pane.Underside = append(pane.Underside, at.At(fit.Z(at)-100))
	}
	g.Types["core:roof_window"] = registry.Description{Group: "opening", Appearance: "glass"}
	g.Roofs = append(g.Roofs, &geometry.Roof{
		ID: "e-pane", Type: "core:roof_window", Planes: []geometry.RoofPlane{pane}, State: building.Existing,
		Determined: true,
	})
	rise := 1000 * math.Tan(roof.Pitch*math.Pi/180)
	found := false
	for _, s := range sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"elevation"}, Scale: 50}) {
		length := map[bool]float64{} // of level lines and of upright ones
		for _, x := range s.Drawing.Items {
			if path, ok := x.(Path); ok && path.Look().Layer == "A-ROOF-WINDOW" {
				l := line(path.Points)
				if path.Closed {
					l = append(slices.Clone(l), l[0])
				}
				for i := 1; i < len(l); i++ {
					length[math.Abs(l[i][1]-l[i-1][1]) < 1] += plane.Dist(l[i-1], l[i])
				}
			}
		}
		if math.Abs(length[true]-1600) < 10 && math.Abs(length[false]-2*rise) < 10 {
			found = true
		}
	}
	if !found {
		t.Errorf("no elevation shows a window 800 wide and %.0f high", rise)
	}
}

// What lies on the roof is seen from outside and from above, and a section goes through the hole of a window.
func TestWhatLiesOnTheRoofIsDrawn(t *testing.T) {
	count := func(g *geometry.Geometry, r Request, layer string) (most int) {
		for _, s := range sheets(t, modelOf(t, g, "en", 0), r) {
			n := 0
			for _, x := range s.Drawing.Items {
				if path, ok := x.(Path); ok && path.Look().Layer == layer {
					n++
				}
			}
			most = max(most, n)
		}
		return most
	}
	g := load(t, "detached-house")
	elevation := Request{Types: []string{"elevation"}, Scale: 50}
	if n := count(g, elevation, "A-SOLAR"); n != 0 {
		t.Errorf("%d planned panels without being asked", n)
	}
	elevation.Planned = true
	if n := count(g, elevation, "A-SOLAR"); n < 25 {
		t.Errorf("%d panels in the elevations", n)
	}
	section := Request{Types: []string{"section"}, Scale: 50, Section: &[2][2]float64{{7600, -1000}, {7600, 10000}}} // through the window of a child
	with := count(g, section, "A-OPENING")
	g.Elements = slices.DeleteFunc(g.Elements, func(e *geometry.Element) bool { return e.On != nil })
	if without := count(g, section, "A-OPENING"); with != without+1 {
		t.Errorf("%d and %d pieces of windows in the sections", with, without)
	}
}

// garage adds a second building beside the first: the walls and openings of the first one, so far to the right.
func garage(t *testing.T, g *geometry.Geometry, far float64) {
	t.Helper()
	move := func(points []p2) []p2 {
		result := slices.Clone(points)
		for i := range result {
			result[i][0] += far
		}
		return result
	}
	s := g.Storeys[0]
	s.OutlineParts = append(s.OutlineParts, move(s.Outline))
	for _, w := range slices.Clone(g.Walls) {
		twin := *w
		twin.ID += "-2"
		twin.Openings = slices.Clone(w.Openings)
		for i := range twin.Openings {
			twin.Openings[i] += "-2"
		}
		twin.Solids, twin.Faces = nil, slices.Clone(w.Faces)
		for i := range twin.Faces {
			twin.Faces[i].Line = move(w.Faces[i].Line)
		}
		g.Walls = append(g.Walls, &twin)
	}
	for _, o := range slices.Clone(g.Openings) {
		twin := *o
		twin.ID, twin.Wall = o.ID+"-2", o.Wall+"-2"
		for i := range 4 {
			twin.QuadInside[i][0] += far
			twin.QuadOutside[i][0] += far
		}
		g.Openings = append(g.Openings, &twin)
	}
}

func TestEveryPartOfTheBuildingHasOuterDimensions(t *testing.T) {
	one, two := courtyard(t), courtyard(t)
	garage(t, two, 20000)
	once, twice := values(dimensions(planOf(t, one), "A-DIMS")), dimensions(planOf(t, two), "A-DIMS")
	beside := 0
	for _, d := range twice {
		if d.Base[0] > 15000 {
			beside++
		}
	}
	if len(twice) != 2*len(once) || beside != len(once) {
		t.Errorf("%d dimensions, %d at the second building, want %d and %d", len(twice), beside, 2*len(once), len(once))
	}
}

func TestPartsThatTouchHaveOneOverallSize(t *testing.T) {
	g := courtyard(t)
	garage(t, g, 12010) // a joint of 10 mm; two windows of the second part look at the first one
	got := values(dimensions(planOf(t, g), "A-DIMS"))
	missing(t, "both parts together", got, "24.01")
	for value, want := range map[string]int{"5.00": 4, "24.01": 1} { // twice in front of each, once beside each window
		if n := times(got, value); n != want {
			t.Errorf("%s is shown %d times, want %d", value, n, want)
		}
	}
}

func turned(angle float64) p2 { sin, cos := sincos(angle); return p2{cos, sin} }

func times(all []string, wanted string) int {
	n := 0
	for _, x := range all {
		if x == wanted {
			n++
		}
	}
	return n
}

func TestPartlyMeasuredRoomShowsWhatIsKnown(t *testing.T) {
	g := courtyard(t)
	west, middle := room(t, g, "r-west"), room(t, g, "r-middle")
	// two sides and the height of one room were measured, nothing of the other one, the third is from the plan
	west.Determined, west.Area.Determined, west.Provenance = false, false, observation.Survey
	west.ClearHeight.Provenance = observation.Survey
	west.Measured = &geometry.Measured{
		Sides:  [][2]string{{corner(west, 300, 300), corner(west, 4700, 300)}},
		Height: true, Missing: []string{"sides", "diagonal"},
	}
	middle.Determined, middle.Provenance = false, observation.Assumed
	s := planOf(t, g)
	text := onPaper(s) + " " + strings.Join(textsOf(s.Drawing, ""), " ")
	for _, wanted := range []string{"~32.56 m²", "CH 2.50", "missing: sides, diagonal", "not measured",
		"0 of 3 rooms fully measured on site, 1 partly, the others from a plan or assumed."} {
		if !strings.Contains(text, wanted) {
			t.Errorf("no %q in %q", wanted, text)
		}
	}
	if n := strings.Count(text, "not measured"); n != 2 { // the stamp of the middle room and the explanation
		t.Errorf("%d times not measured", n)
	}
	// the side nobody measured, 7.40, has no dimension inside the room
	for _, d := range dimensions(s, "A-DIMS-INSIDE") {
		if d.Style.ID == "r-west" && d.Label.Value != "4.40" {
			t.Errorf("dimension %s in the partly measured room", d.Label.Value)
		}
	}
}

func corner(r *geometry.Room, x, y float64) string {
	for i, q := range r.Polygon {
		if plane.Dist(q, p2{x, y}) < 1 {
			return r.Points[i]
		}
	}
	return ""
}

// sameLine reports whether two texts read as one: in one line and closer than 2 mm on paper.
func sameLine(c *Canvas, a, b Text) bool { return overlap(a.wide(c.mm(1)), b.wide(c.mm(1))) }

func labels(c *Canvas, layer string) []Text {
	var result []Text
	for _, x := range c.Flat() {
		if t, ok := x.(Text); ok && t.Style.Layer == layer {
			result = append(result, t)
		}
	}
	return result
}

func apart(t *testing.T, c *Canvas, layer string, wanted ...string) {
	t.Helper()
	all := labels(c, layer)
	var texts []string
	for i, a := range all {
		texts = append(texts, a.Value)
		for _, b := range all[:i] {
			if sameLine(c, a, b) {
				t.Errorf("%q and %q read as one text", a.Value, b.Value)
			}
		}
	}
	missing(t, layer, texts, wanted...)
}

func TestNeighbouringLabelsDoNotReadAsOne(t *testing.T) {
	g := courtyard(t)
	beam := func(id string, from, to, z, height float64) *geometry.Element {
		axis := [2]p3{{from, 5500, z}, {to, 5500, z}}
		ring := []p3{{from, 5420, z}, {to, 5420, z}, {to, 5580, z}, {from, 5580, z}}
		top := make([]p3, 4)
		for i, q := range ring {
			top[i] = p3{q[0], q[1], z + height}
		}
		return &geometry.Element{
			ID: id, Type: "core:beam", State: building.Existing, Storeys: []string{g.Storeys[0].ID}, Axis: &axis,
			Size: [3]float64{to - from, 160, height}, Solids: []geometry.Solid{{Role: "body", Bottom: ring, Top: top}},
		}
	}
	g.Elements = append(g.Elements, beam("e-1", 7900, 9050, 2360, 80), beam("e-2", 9050, 10200, 2100, 140))
	c := planOf(t, g).Drawing
	apart(t, c, "A-OPENING-TEXT", "SH 10", "SH 88")
	apart(t, c, "A-ABOVE-TEXT", "16/8, U/S 2.36", "16/14, U/S 2.10")
}

func TestStairsAboveEachOtherHaveOneLabelEach(t *testing.T) {
	g := load(t, "detached-house")
	up := g.Stairs[0]
	down := *up // the same flight again, one storey deeper and with other steps
	down.ID, down.From, down.To, down.Risers = "e-stair-below", "s-cellar", up.From, 15
	rise := 160.0
	down.Rise.Value = &rise
	below := func(points []p3) []p3 {
		points = slices.Clone(points)
		for i := range points {
			points[i][2] -= 2800
		}
		return points
	}
	down.WalkingLine, down.Solids = below(up.WalkingLine), slices.Clone(up.Solids)
	for i, x := range down.Solids {
		down.Solids[i].Bottom, down.Solids[i].Top = below(x.Bottom), below(x.Top)
	}
	cellar := *g.Storeys[0]
	level := -2800.0
	cellar.ID, cellar.Elevation.Value = "s-cellar", &level
	g.Storeys, g.Stairs = append([]*geometry.Storey{&cellar}, g.Storeys...), append(g.Stairs, &down)
	r := Request{Types: []string{"plan"}, Scale: 50, Storey: up.From}
	c := sheets(t, modelOf(t, g, "en", 0), r)[0].Drawing
	apart(t, c, "A-STAIR-TEXT", "16 R 17⁵/27", "down 15 R 16/27")
	if n := len(labels(c, "A-STAIR-TEXT")); n != 2 {
		t.Errorf("%d labels", n)
	}
}

func TestSectionThroughUnmeasuredWallsAndRooms(t *testing.T) {
	section := func(g *geometry.Geometry) *Sheet {
		r := Request{Types: []string{"section"}, Scale: 50, Section: &[2][2]float64{{2500, -500}, {2500, 9500}}}
		return sheets(t, modelOf(t, g, "en", 0), r)[0]
	}
	g := load(t, "detached-house")
	for _, w := range g.Walls {
		w.Determined, w.Provenance = false, observation.Assumed
	}
	for _, r := range g.Rooms {
		if r.Storey == "s-upper" {
			r.Determined, r.Provenance = false, observation.Assumed
		}
	}
	s := section(g)
	filled, edges := 0, 0
	for _, x := range s.Drawing.Items {
		if x.Look().Layer != "A-UNDETERMINED" {
			continue
		}
		switch h := x.(type) {
		case Hatch:
			filled += len(h.Areas)
		case Path:
			edges++
		}
	}
	if filled < 4 || edges < 4 { // both outside walls on two storeys
		t.Errorf("%d areas and %d edges of assumed walls", filled, edges)
	}
	// no dimension from the ceiling of the ground floor to the ridge across a storey nobody measured
	ridge := 0.0
	for _, d := range dimensions(s, "A-DIMS") {
		ridge = max(ridge, d.P[1], d.Q[1])
	}
	for _, d := range dimensions(s, "A-DIMS") {
		if low, high := min(d.P[1], d.Q[1]), max(d.P[1], d.Q[1]); high == ridge && low > 100 && low != 2800 {
			t.Errorf("%s from %v to the ridge", d.Label.Value, low)
		}
	}
}
