package draw

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func TestFoundLineInPlan(t *testing.T) {
	g := load(t, "detached-house")
	storey, zero := g.Storeys[0], 0.0
	g.Found = []*geometry.Found{{
		ID: "found-1", Number: 1, Kind: "cable", Look: "NYM", Live: "dead", By: "a neighbour", OpenStart: true, OpenEnd: true,
		Points: []*geometry.FoundPoint{
			{P: geometry.Point3{1000, 1000, zero + 300}, HeightKnown: true, Storey: storey.ID},
			{P: geometry.Point3{3000, 1000, zero}, Storey: storey.ID},
		},
	}}
	var label string
	for _, x := range sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"plan"}, Storey: storey.ID, Scale: 50})[0].Drawing.Flat() {
		if text, ok := x.(Text); ok && strings.HasPrefix(text.Value, "Found ") {
			label = text.Value
		}
	}
	want := "Found 1 · NYM · h 0.30 / ? m · said to be dead (a neighbour) · goes on, unknown"
	if label != want {
		t.Errorf("label %q, want %q", label, want)
	}
}

// notesOf are the texts of the title block as one line, because long notes are wrapped.
func notesOf(t *testing.T, g *geometry.Geometry, r Request) string {
	t.Helper()
	var all []string
	for _, x := range sheets(t, modelOf(t, g, "en", 0), r)[0].Paper.Flat() {
		if text, ok := x.(Text); ok {
			all = append(all, text.Value)
		}
	}
	return strings.Join(all, " ")
}

// What a drawing cannot show is named on it: a line behind the plaster that is missing silently is the worst case.
func TestWhatIsMissingIsNamed(t *testing.T) {
	g := load(t, "detached-house")
	g.FoundUnplaced = []geometry.FoundUnplaced{{ID: "found-7", Number: 7, Storey: g.Storeys[0].ID, Room: "r-kitchen", RoomName: "Kitchen"}}
	attic := "Attic"
	g.Storeys = append(g.Storeys, &geometry.Storey{ID: "s-attic", Named: building.Named{Name: &attic}})
	up := *g.Stairs[0]
	ladder := "Ladder"
	up.ID, up.To, up.Name, up.Names, up.Rise = "st-attic", "s-attic", &ladder, nil, geometry.Quantity{}
	g.Stairs = append(g.Stairs, &up)
	lines, height := "whose place has not been measured yet: Found 7 (Kitchen).", "Not drawn because the height is not known: Attic, Ladder."
	for kind, want := range map[string][]string{"plan": {lines, height}, "section": {height}, "elevation": {height}} {
		notes := notesOf(t, g, Request{Types: []string{kind}, Scale: 50})
		for _, w := range want {
			if !strings.Contains(notes, w) {
				t.Errorf("%s lacks %q: %s", kind, w, notes)
			}
		}
	}
}

// People drill by the sheet of a room, so it warns as well, and only about its own lines.
func TestTheSheetOfARoomWarnsOfItsLines(t *testing.T) {
	g := load(t, "detached-house")
	for n := 1; n <= 23; n++ {
		g.FoundUnplaced = append(g.FoundUnplaced, geometry.FoundUnplaced{ID: "found-" + strconv.Itoa(n), Number: n, Storey: "s-ground", Room: "r-kitchen", RoomName: "Kitchen"})
	}
	for room, want := range map[string]bool{"r-kitchen": true, "r-living": false} {
		notes := notesOf(t, g, Request{Types: []string{"room"}, Room: room, Scale: 50})
		if strings.Contains(notes, "WARNING") != want || strings.Contains(notes, "Found 20 (Kitchen), and 3 more.") != want {
			t.Errorf("%s: %s", room, notes)
		}
	}
}

// A wall has two sides: the sheet of the room behind it warns as well, and says where the line was found.
func TestTheSheetOfTheRoomBehindWarnsToo(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.DropLines("observations/plan.jsonl", `"at": "p-kitchen-2"`) // half measured: neither the room nor its walls are drawn
	b, r := h.Derive()
	b.Found = []*building.Found{
		{ID: "found-7", Kind: "cable", Live: "unknown", Spots: []building.Spot{{Room: "r-kitchen", Edge: []string{"p-kitchen-3", "p-kitchen-4"}, Anchor: "p-kitchen-3"}}},
		{ID: "found-8", Kind: "cable", Live: "unknown", Spots: []building.Spot{{Room: "r-kitchen"}}},
	}
	board.Attach(b, r)
	for room, want := range map[string]string{
		"r-utility": "whose place has not been measured yet: Found 7 (Kitchen), Found 8 (Kitchen).",
		"r-living":  "whose place has not been measured yet: Found 8 (Kitchen).",
	} {
		if notes := notesOf(t, r.Geometry, Request{Types: []string{"room"}, Room: room, Scale: 50}); !strings.Contains(notes, want) {
			t.Errorf("%s lacks %q: %s", room, want, notes)
		}
	}
	board.AttachIn("de", b, r)
	if notes := notesOf(t, r.Geometry, Request{Types: []string{"room"}, Room: "r-utility", Scale: 50}); !strings.Contains(notes, "Found 7 (Küche)") {
		t.Errorf("the kitchen has a German name: %s", notes)
	}
	if notes := notesOf(t, r.Geometry, Request{Types: []string{"room"}, Room: "r-study", Scale: 50}); strings.Contains(notes, "WARNING") {
		t.Errorf("the study has no wall in common with the kitchen: %s", notes)
	}
}

// A thin wall that juts into a room has that room on both faces. What was seen on one face is met from the other as well,
// and stays off the walls that only meet it at a corner.
func TestFoundLineInAWallThatJutsIntoTheRoom(t *testing.T) {
	g := load(t, "detached-house")
	i := slices.IndexFunc(g.Rooms, func(r *geometry.Room) bool { return r.ID == "r-kitchen" })
	kitchen := *g.Rooms[i]
	low, high := kitchen.Polygon[0], kitchen.Polygon[0]
	for _, p := range kitchen.Polygon {
		low, high = p2{min(low[0], p[0]), min(low[1], p[1])}, p2{max(high[0], p[0]), max(high[1], p[1])}
	}
	x := low[0] + 1500
	kitchen.Polygon = plane.Ring{low, {x, low[1]}, {x, low[1] + 1200}, {x + 100, low[1] + 1200}, {x + 100, low[1]}, {high[0], low[1]}, high, {low[0], high[1]}}
	g.Rooms[i] = &kitchen
	at := func(room string, height float64) []*geometry.FoundPoint {
		return []*geometry.FoundPoint{{P: geometry.Point3{x, low[1] + 700, height}, HeightKnown: true, Storey: "s-ground", Room: room}}
	}
	g.Found = []*geometry.Found{{ID: "found-1", Number: 1, Points: at("r-kitchen", 900)}}
	m := modelOf(t, g, "en", 0)
	got := map[p2]string{} // by the direction somebody looks in who stands before the wall
	for _, w := range m.wallsOf(m.room["r-kitchen"]) {
		c := newCanvas(20, m.numbers)
		w.foundLines(c)
		for _, item := range c.Flat() {
			if text, ok := item.(Text); ok {
				got[w.frame.look] += text.Value
			}
		}
	}
	want := map[p2]string{{1, 0}: "Found 1 · h 0.90 m", {-1, 0}: "Found 1 · h 0.90 m · seen from the other side"}
	if !maps.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// The walls are what people drill into: a line is where it was seen, whole only between places seen on the same wall.
func TestFoundLinesOnTheWalls(t *testing.T) {
	g := load(t, "detached-house")
	var kitchen *geometry.Room
	for _, r := range g.Rooms {
		if r.ID == "r-kitchen" {
			kitchen = r
		}
	}
	a, b := kitchen.Polygon[0], kitchen.Polygon[1]
	u := plane.Unit(a, b)
	at := func(along, height float64) *geometry.FoundPoint {
		p := a.Add(along, u)
		return &geometry.FoundPoint{P: geometry.Point3{p[0], p[1], height}, HeightKnown: height > 0, Joined: true, Storey: "s-ground", Room: "r-kitchen"}
	}
	next := b.Add(800, plane.Unit(b, kitchen.Polygon[2]))
	far := &geometry.FoundPoint{P: geometry.Point3{next[0], next[1], 300}, HeightKnown: true, Storey: "s-ground", Room: "r-kitchen"}
	g.Found = []*geometry.Found{
		{ID: "found-1", Number: 1, Kind: "cable", Look: "NYM", OpenEnd: true, Points: []*geometry.FoundPoint{at(500, 1100), at(1700, 1100)}},
		{ID: "found-2", Number: 2, Kind: "pipe", Points: []*geometry.FoundPoint{at(2500, 0)}},
		{ID: "found-3", Number: 3, Kind: "cable", Points: []*geometry.FoundPoint{far}},
	}
	m := modelOf(t, g, "en", 0)
	seen := map[string][]string{} // by line and style: the walls
	labels := map[string]int{}
	for _, w := range m.wallsOf(m.room["r-kitchen"]) {
		c := newCanvas(20, m.numbers)
		w.foundLines(c)
		for _, x := range c.Flat() {
			if p, ok := x.(Path); ok && p.Stroke && p.Fill == "" {
				key := p.Style.ID + " " + p.Style.Dash
				seen[key] = append(seen[key], strconv.Itoa(int(math.Round(plane.Dist(p.Points[0], p.Points[1])))))
			}
			if x, ok := x.(Text); ok {
				labels[x.Value]++
			}
		}
	}
	height := strconv.Itoa(int(math.Round(m.room["r-kitchen"].ClearHeight.Max)))
	want := map[string][]string{"found-1 ": {"1200"}, "found-1 undetermined": {"350"}, "found-2 undetermined": {height}}
	if !maps.EqualFunc(seen, want, slices.Equal[[]string]) {
		t.Errorf("%v, want %v", seen, want)
	}
	for _, label := range []string{"Found 1 · NYM · h 1.10 / 1.10 m · goes on, unknown", "Found 2 · h ? m", "Found 3 · h 0.30 m"} {
		if labels[label] != 1 {
			t.Errorf("%q stands on %d walls: %v", label, labels[label], labels)
		}
	}
}

// Whoever drills from here also meets what was seen from the room behind, but not what is in the wall after that.
func TestFoundLinesSeenFromTheOtherSide(t *testing.T) {
	g := load(t, "detached-house")
	m := modelOf(t, g, "en", 0)
	var wall *roomWall
	for _, w := range m.wallsOf(m.room["r-kitchen"]) {
		if w.letter == "A" {
			wall = w
		}
	}
	at := func(along, depth float64, known bool, storey string) *geometry.FoundPoint {
		p := wall.p.Add(along, wall.u).Add(depth, plane.Left(wall.u))
		return &geometry.FoundPoint{P: geometry.Point3{p[0], p[1], 900}, HeightKnown: known, Joined: true, Storey: storey, Room: "r-living"}
	}
	g.Found = []*geometry.Found{
		{ID: "found-1", Number: 1, Points: []*geometry.FoundPoint{at(500, 205, true, "s-ground")}},
		{ID: "found-2", Number: 2, Points: []*geometry.FoundPoint{at(500, 900, true, "s-ground")}},
		{ID: "found-3", Number: 3, Points: []*geometry.FoundPoint{at(500, 205, true, "s-upper")}},
		{ID: "found-4", Number: 4, Points: []*geometry.FoundPoint{at(500, 205, false, "s-ground"), at(2500, 205, false, "s-ground")}},
	}
	m = modelOf(t, g, "en", 0)
	var got []string
	stretches := 0
	for _, w := range m.wallsOf(m.room["r-kitchen"]) {
		c := newCanvas(20, m.numbers)
		w.foundLines(c)
		for _, x := range c.Flat() {
			if x, ok := x.(Text); ok {
				got = append(got, w.letter+": "+x.Value)
			}
			if p, ok := x.(Path); ok && p.Style.Dash == "undetermined" && math.Abs(p.Points[0][0]-p.Points[1][0]) > 1999 {
				stretches++
			}
		}
	}
	want := []string{"A: Found 1 · h 0.90 m · seen from the other side", "A: Found 4 · h ? / ? m · seen from the other side"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if stretches != 2 {
		t.Errorf("%d broken lines between two places without a height, want one at the floor and one at the ceiling", stretches)
	}
}

// A storey whose only room is half measured has no outline, so its plan has nothing to draw. The plan is not left out
// without a word: it says so, and names the found lines on the storey.
func TestStoreyWithOnlyAHalfMeasuredRoomIsNamed(t *testing.T) {
	g := load(t, "detached-house")
	var kitchen *geometry.Room
	for _, r := range g.Rooms {
		if r.ID == "r-kitchen" {
			kitchen = r
		}
	}
	name := "Annex"
	annex := *g.Storeys[0]
	annex.ID, annex.Named, annex.Outline, annex.OutlineParts, annex.Rooms = "s-annex", building.Named{Name: &name}, nil, nil, []string{"r-annex"}
	room := *kitchen
	room.ID, room.Storey, room.Named, room.Polygon, room.Points, room.Determined = "r-annex", annex.ID, building.Named{Name: &name}, nil, nil, false
	room.Measured = &geometry.Measured{Sides: [][2]string{{"a", "b"}}, Missing: []string{"diagonal"}}
	g.Storeys = []*geometry.Storey{&annex}
	g.Rooms = []*geometry.Room{&room}
	g.Walls, g.Openings, g.Slabs, g.Stairs, g.Elements, g.Systems, g.Roofs, g.SlabOpenings, g.Site = nil, nil, nil, nil, nil, nil, nil, nil, nil
	g.FoundUnplaced = []geometry.FoundUnplaced{{ID: "found-3", Number: 3, Storey: annex.ID, Room: room.ID, RoomName: name}}
	r := Request{Types: []string{"plan"}, Storey: annex.ID, Scale: 50}
	var drawn []string
	for _, x := range sheets(t, modelOf(t, g, "en", 0), r)[0].Drawing.Flat() {
		if text, ok := x.(Text); ok {
			drawn = append(drawn, text.Value)
		}
	}
	if want := "Not drawn: the outline of this storey is not known yet."; !slices.Contains(drawn, want) {
		t.Errorf("the plan lacks %q: %q", want, drawn)
	}
	if notes := notesOf(t, g, r); !strings.Contains(notes, "Found 3 (Annex)") {
		t.Errorf("the notes lack the found line: %s", notes)
	}
}

// The first room of a new building is half measured, and nothing else has a place. There is nothing to be seen from
// outside, and that stops neither the plan nor the sections, which name the found lines.
func TestABuildingWithOnlyAHalfMeasuredRoomIsDrawn(t *testing.T) {
	h := houses.Open(t, "../geometry/testdata/room-without-diagonal")
	b, r := h.Derive()
	g := r.Geometry
	g.Rooms, g.Slabs = nil, nil // as when no side was measured
	b.Found = []*building.Found{{ID: "found-1", Kind: "cable", Live: "unknown", Spots: []building.Spot{{Room: "r-a"}}}}
	board.Attach(b, r)
	var names []string
	for _, s := range sheets(t, modelOf(t, g, "en", 0), Request{Types: Types()}) {
		if names = append(names, s.Name); !strings.Contains(onPaper(s), "Found 1 (A).") {
			t.Errorf("%s: %s", s.Name, onPaper(s))
		}
	}
	if want := []string{"plan-ground", "section-a", "section-b"}; !slices.Equal(names, want) {
		t.Errorf("%q, want %q", names, want)
	}
}

// The plan of the lines and devices of a storey is what people drill by as well.
func TestServicesPlansNameFoundLines(t *testing.T) {
	g := load(t, "detached-house")
	at := func(storey string) []*geometry.FoundPoint {
		return []*geometry.FoundPoint{{P: geometry.Point3{1000, 1000, 300}, HeightKnown: true, Storey: storey, Room: "r-living"}}
	}
	g.Found = []*geometry.Found{{ID: "found-1", Number: 1, Points: at("s-ground")}, {ID: "found-2", Number: 2, Points: at("s-upper")}, {ID: "found-3", Number: 3, Points: at("s-ground")}}
	g.FoundUnplaced = []geometry.FoundUnplaced{{ID: "found-4", Number: 4, Storey: "s-ground", Room: "r-kitchen", RoomName: "Kitchen"}}
	count := 0
	for _, s := range sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"systems"}, Storey: "s-ground"}) {
		count++
		for _, want := range []string{"found lines are not drawn here: Found 1, Found 3. They are on the floor plan.", "has not been measured yet: Found 4 (Kitchen)."} {
			if !strings.Contains(onPaper(s), want) {
				t.Errorf("%s lacks %q", s.Name, want)
			}
		}
	}
	if count == 0 {
		t.Error("no services plan")
	}
}

// A storey on which only the corners of a room are named is in the geometry without the room. Its plan says so in letters
// that can be read, also beside the marks and posts that are drawn there, and the drawings of the whole house name it.
func TestStoreyWithoutAnOutlineIsNamedOnEveryDrawing(t *testing.T) {
	t.Parallel()
	g := load(t, "detached-house")
	loft, room := "Loft", "r-loft"
	up := &geometry.Storey{ID: "s-loft", Named: building.Named{Name: &loft}, Order: 2, Elevation: geometry.Quantity{Value: new(5600.0)}}
	g.Storeys = append(g.Storeys, up)
	g.Points = append(g.Points, &geometry.Point{ID: "p-loft-1", Kind: "corner", Storey: &up.ID, Room: &room})
	g.FoundUnplaced = []geometry.FoundUnplaced{{ID: "found-3", Number: 3, Storey: up.ID, Room: room, RoomName: loft}}
	const line, left = "whose place has not been measured yet: Found 3 (Loft).", "Not drawn because the outline is not known yet: Loft."
	for _, kind := range []string{"plan", "section", "elevation"} {
		r := Request{Types: []string{kind}, Scale: 50}
		if kind == "plan" {
			r.Storey = up.ID
		}
		if notes := notesOf(t, g, r); !strings.Contains(notes, line) || !strings.Contains(notes, left) {
			t.Errorf("%s: %s", kind, notes)
		}
	}
	up.Elevation = geometry.Quantity{} // as when a storey is new: there is no sheet for it, so all others name its lines
	for _, kind := range []string{"plan", "section", "elevation"} {
		notes := notesOf(t, g, Request{Types: []string{kind}, Scale: 50})
		if !strings.Contains(notes, line) || !strings.Contains(notes, "Not drawn because the height is not known: Loft.") {
			t.Errorf("%s without the height: %s", kind, notes)
		}
	}
	up.Elevation = geometry.Quantity{Value: new(5600.0)}
	for _, scale := range []float64{50, 100} {
		sheet := sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"plan"}, Storey: up.ID, Scale: scale})[0]
		marks, found := 0, false
		for _, x := range sheet.Drawing.Flat() {
			if x.Look().Layer == "A-SECTION-MARK" {
				marks++
			}
			if text, ok := x.(Text); ok && text.Value == "Not drawn: the outline of this storey is not known yet." {
				if found = true; text.Height < 1.8*scale {
					t.Errorf("1:%g: letters of %.2f mm on paper", scale, text.Height/scale)
				}
			}
		}
		if marks == 0 || !found {
			t.Errorf("1:%g: %d section marks, note %t", scale, marks, found)
		}
	}
}

// What a page or a measuring sheet says about the lines in a room is what the drawing of its walls shows.
func TestFoundInIsWhatTheSheetOfTheRoomShows(t *testing.T) {
	b, r := houses.Example(t, "detached-house").Derive()
	board.Attach(b, r)
	m := modelOf(t, r.Geometry, "en", 0)
	for _, room := range r.Geometry.Rooms {
		if !m.Unrolls(room.ID) {
			t.Errorf("%s has no drawing", room.ID)
			continue
		}
		var shown []int
		for _, w := range m.wallsOf(m.room[room.ID]) {
			c := newCanvas(20, m.numbers)
			w.foundLines(c)
			for _, x := range c.Flat() {
				if text, ok := x.(Text); ok && strings.HasPrefix(text.Value, "Found ") {
					n, _ := strconv.Atoi(strings.Fields(text.Value)[1])
					shown = append(shown, n)
				}
			}
		}
		slices.Sort(shown)
		shown = slices.Compact(shown)
		if got := m.FoundIn(room.ID); !slices.Equal(got, shown) {
			t.Errorf("%s: %v, the drawing has %v", room.ID, got, shown)
		}
	}
	if m.Unrolls("r-none") || len(m.FoundIn("r-none")) > 0 {
		t.Error("a room that is not there")
	}
}

// Somebody who plans a line wants to see it on the walls when asking for what is planned, and only then.
func TestPlannedLinesOnTheWallsOfARoom(t *testing.T) {
	g := load(t, "detached-house")
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			x.State = building.Planned
		}
	}
	for _, planned := range []bool{false, true} {
		s := sheets(t, modelOf(t, g, "en", 0), Request{Types: []string{"room"}, Room: "r-kitchen", Scale: 50, Planned: planned})[0]
		n := 0
		for _, x := range s.Drawing.Flat() {
			if p, ok := x.(Path); ok && p.Style.Dash == plannedDash {
				n++
			}
		}
		if n > 0 != planned {
			t.Errorf("planned %v: %d lines", planned, n)
		}
	}
}

// wallsWith draws the found lines on the walls of a room: the solid, the broken stretches and the labels.
func wallsWith(m *Model, room string) (solid, broken []float64, labels []string) {
	for _, w := range m.wallsOf(m.room[room]) {
		c := newCanvas(20, m.numbers)
		w.foundLines(c)
		for _, x := range c.Flat() {
			if p, ok := x.(Path); ok && p.Stroke && p.Fill == "" && len(p.Points) == 2 {
				length := math.Round(plane.Dist(p.Points[0], p.Points[1]))
				if p.Style.Dash == "" {
					solid = append(solid, length)
				} else {
					broken = append(broken, length)
				}
			}
			if text, ok := x.(Text); ok && strings.HasPrefix(text.Value, "Found ") {
				labels = append(labels, text.Value)
			}
		}
	}
	return solid, broken, labels
}

func seenAt(t *testing.T, house, room string, edge [2]string, height float64, along ...float64) *Model {
	t.Helper()
	b, r := houses.Example(t, house).Derive()
	line := &building.Found{ID: "found-1", Kind: "cable", Live: "unknown"}
	for _, a := range along {
		line.Spots = append(line.Spots, building.Spot{Room: room, Edge: edge[:], Anchor: edge[0], Along: &a, Height: &height})
	}
	b.Found = []*building.Found{line}
	board.Attach(b, r)
	return modelOf(t, r.Geometry, "en", 0)
}

// Threat: somebody drills in a room behind the middle of a line that was seen at two places, neither of them in reach.
func TestALineBetweenTwoPlacesIsInEveryRoomBehind(t *testing.T) {
	t.Parallel()
	m := seenAt(t, "office", "r-corridor-s-0", [2]string{"p-corridor-s-0-1", "p-corridor-s-0-2"}, 300, 1000, 19000)
	for _, room := range []string{"r-south-1-0", "r-south-2-0", "r-south-3-0"} {
		solid, broken, labels := wallsWith(m, room)
		if !slices.Equal(m.FoundIn(room), []int{1}) || len(solid) != 1 || solid[0] < 1000 || len(labels) != 1 || !strings.Contains(labels[0], "h 0.30 / 0.30 m") {
			t.Errorf("%s: %v %v %v %q", room, m.FoundIn(room), solid, broken, labels)
		}
	}
	if solid, broken, _ := wallsWith(m, "r-south-2-0"); len(broken) > 0 {
		t.Errorf("the line is known along the whole room: %v %v", solid, broken)
	}
	if got := m.FoundIn("r-south-8-0"); len(got) > 0 {
		t.Errorf("far from the line: %v", got)
	}

	// known behind a part of the study only
	m = seenAt(t, "detached-house", "r-living", [2]string{"p-living-4", "p-living-3"}, 300, 500, 6000)
	solid, broken, labels := wallsWith(m, "r-study")
	if len(solid) != 1 || solid[0] < 2000 {
		t.Errorf("study: %v %v %q", solid, broken, labels)
	}
}

// Behind the end of a partition no room begins; people on both sides of it can drill there.
func TestALineBehindTheEndOfAPartition(t *testing.T) {
	m := seenAt(t, "detached-house", "r-living", [2]string{"p-living-4", "p-living-3"}, 1100, 3000)
	place := m.g.Found[0].Points[0]
	start := place.P[0] - 3000
	for along := 0.0; along <= 6400; along += 10 {
		place.P[0] = start + along
		study, hall := len(m.FoundIn("r-study")) > 0, len(m.FoundIn("r-hall")) > 0
		if !study && !hall {
			t.Errorf("%v mm: in no room behind", along)
		}
		if (along == 3070 || along == 3080) && !(study && hall) {
			t.Errorf("%v mm, behind the partition: study %v, hall %v", along, study, hall)
		}
	}
}

// What was seen high up beside the stairs is in the wall of the storey above, and what was seen low is not.
func TestALineBesideTheStairsIsInTheStoreyAbove(t *testing.T) {
	for height, want := range map[float64]bool{1100: false, 3200: true} {
		m := seenAt(t, "detached-house", "r-hall", [2]string{"p-hall-2", "p-hall-3"}, height, 1500)
		for _, room := range []string{"r-landing", "r-bath"} {
			if got := len(m.FoundIn(room)) > 0; got != want {
				t.Errorf("%v mm, %s: %v", height, room, got)
			}
		}
	}
}

// A lift shaft has no floor on the upper storeys. Its walls there begin at the height of the storey, not at zero.
func TestALineBesideAShaftIsOnItsOwnStorey(t *testing.T) {
	t.Parallel()
	for height, want := range map[float64][]string{
		300:  {"r-lift-w-0"},
		4100: {"r-lift-w-0", "r-lift-w-1"}, // seen from the ground floor, above the floor of the next storey
	} {
		m := seenAt(t, "office", "r-corridor-s-0", [2]string{"p-corridor-s-0-4", "p-corridor-s-0-3"}, height, 4000)
		var got []string
		for _, room := range []string{"r-lift-w-0", "r-lift-w-1", "r-lift-w-2"} {
			if len(m.FoundIn(room)) > 0 {
				got = append(got, room)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%v mm: %q, want %q", height, got, want)
		}
		if height > 4000 {
			if _, _, labels := wallsWith(m, "r-lift-w-1"); len(labels) != 1 || !strings.Contains(labels[0], "h 0.30 m") {
				t.Errorf("above the floor of the storey: %q", labels)
			}
		}
	}
	m := seenAt(t, "office", "r-corridor-s-1", [2]string{"p-corridor-s-1-4", "p-corridor-s-1-3"}, 300, 4000)
	if len(m.FoundIn("r-lift-w-1")) == 0 || len(m.FoundIn("r-lift-w-0")) > 0 || len(m.FoundIn("r-lift-w-2")) > 0 {
		t.Errorf("found on the upper storey: %v %v %v", m.FoundIn("r-lift-w-0"), m.FoundIn("r-lift-w-1"), m.FoundIn("r-lift-w-2"))
	}
}

// Over the ceiling of the room behind there is no wall to draw on: the label stays, on the wall, and says how high.
func TestALineOverTheCeilingOfTheRoomBehind(t *testing.T) {
	m := seenAt(t, "detached-house", "r-hall", [2]string{"p-hall-2", "p-hall-3"}, 3200, 500, 1500)
	drawn := 0
	for _, w := range m.wallsOf(m.room["r-utility"]) {
		c := newCanvas(20, m.numbers)
		w.foundLines(c)
		for _, x := range c.Flat() {
			switch x := x.(type) {
			case Path:
				for _, p := range x.Points {
					if x.Fill == "" && p[1] > 2501 {
						t.Errorf("drawn at %v", p)
					}
				}
			case Text:
				if drawn++; !strings.Contains(x.Value, "h 3.20 / 3.20 m") || x.At[1] > 2500 {
					t.Errorf("%q at %v", x.Value, x.At)
				}
			}
		}
	}
	if drawn != 1 || !slices.Equal(m.FoundIn("r-utility"), []int{1}) {
		t.Errorf("%d labels, %v", drawn, m.FoundIn("r-utility"))
	}
}

// Threat: a cable above the ceiling is not mentioned upstairs, because nobody has measured how high its storey lies.
func TestALineAboveTheCeilingWhenAHeightIsMissing(t *testing.T) {
	t.Parallel()
	for _, missing := range []bool{false, true} {
		for height, above := range map[float64]bool{300: false, 4100: true, -300: false, -1500: false} {
			h := houses.Example(t, "office")
			if missing { // of the storey in the middle; the one above it is known from the ground floor
				h = houses.WithoutHeight(t, "office", "s-level-1")
				h.DropLines("observations/plan.jsonl", `"to": "s-level-2"`)
				h.Add(houses.Row{"kind": "level_transfer", "from": "s-level-0", "to": "s-level-2", "value": 7600})
			}
			b, r := h.Derive()
			along := 4000.0
			b.Found = []*building.Found{{ID: "found-1", Kind: "cable", Live: "unknown", Spots: []building.Spot{{Room: "r-corridor-s-1",
				Edge: []string{"p-corridor-s-1-4", "p-corridor-s-1-3"}, Anchor: "p-corridor-s-1-4", Along: &along, Height: &height}}}}
			board.Attach(b, r)
			var named []string
			for _, f := range r.Geometry.FoundOver {
				named = append(named, f.Room)
			}
			want := missing && above
			if slices.Contains(named, "r-lift-w-2") != want || slices.Contains(named, "r-lift-w-1") || slices.Contains(named, "r-north-1-2") {
				t.Errorf("height missing %v, %v mm: %q", missing, height, named)
			}
			if height < 0 && slices.Contains(named, "r-lift-w-0") != missing { // below the floor: nothing above, but the storey below
				t.Errorf("height missing %v, %v mm: %q", missing, height, named)
			}
			m := modelOf(t, r.Geometry, "en", 0)
			for _, room := range []string{"r-lift-w-2", ""} { // the sheet of the room and the floor plan
				notes := strings.Join(m.lostLines("s-level-2", room), " ")
				if strings.Contains(notes, "the height of a storey is missing") != want {
					t.Errorf("height missing %v, %v mm: %q", missing, height, notes)
				}
			}
		}
	}
}

// Threat: a line high up in a hall through two storeys is below the ceiling of the hall, and yet in the walls upstairs.
func TestALineInAHighHallWhenAHeightIsMissing(t *testing.T) {
	t.Parallel()
	low, high, higher := 1100.0, 3200.0, 4100.0
	for name, c := range map[string]struct {
		ceiling int // of the hall
		height  *float64
		want    bool
	}{
		"low":                        {5300, &low, false},
		"high":                       {5300, &high, true},
		"higher":                     {5300, &higher, true},
		"nobody knows":               {5300, nil, true},
		"nobody knows, 3 m":          {3000, nil, true},
		"nobody knows, 3.5 m":        {3500, nil, true},
		"nobody knows, a usual room": {2500, nil, false},
		"above the ceiling":          {2500, &high, true},
	} {
		for _, missing := range []bool{false, true} {
			h := houses.Example(t, "detached-house")
			if missing {
				h = houses.WithoutHeight(t, "detached-house", "s-upper")
			}
			h.Edit("observations/plan.jsonl", `"at": "p-hall-1", "value": 2500`, fmt.Sprintf(`"at": "p-hall-1", "value": %d`, c.ceiling))
			b, r := h.Derive()
			if got := r.Geometry.Rooms[slices.IndexFunc(r.Geometry.Rooms, func(r *geometry.Room) bool { return r.ID == "r-hall" })].ClearHeight.Max; math.Abs(got-float64(c.ceiling)) > 50 {
				t.Fatalf("%s: the hall is %v high", name, got)
			}
			along := 1500.0
			b.Found = []*building.Found{{ID: "found-1", Kind: "cable", Live: "unknown", Spots: []building.Spot{{Room: "r-hall", Edge: []string{"p-hall-2", "p-hall-3"}, Anchor: "p-hall-2", Along: &along, Height: c.height}}}}
			board.Attach(b, r)
			named := map[string]bool{}
			for _, f := range r.Geometry.FoundOver {
				named[f.Room] = true
			}
			if len(named) > 0 != (missing && c.want) {
				t.Errorf("%s, height missing %v: %v", name, missing, named)
			}
			if missing && c.want && (!named["r-landing"] || !named["r-bath"]) {
				t.Errorf("%s: %v", name, named)
			}
			// the upper storey has no plan of its own then: that of the ground floor says so, and which storey is meant
			notes := strings.Join(modelOf(t, r.Geometry, "en", 0).withoutSheet(), " ")
			if strings.Contains(notes, "may also run in Attic storey: Found 1 (") != (missing && c.want) {
				t.Errorf("%s, height missing %v: %q", name, missing, notes)
			}
		}
	}
}

// Threat: whoever drills on the ground floor is not told of a cable that was seen below the floor of the room above, in the
// wall or over the ceiling.
func TestALineBelowTheFloorIsInTheStoreyBelow(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		height float64
		label  string  // on the ground floor
		at     float64 // where it is marked on the wall; 0 when it is only named
	}{
		"in the wall":         {-1500, "h 2.30 m", 2300},
		"lower":               {-2000, "h 1.80 m", 1800},
		"over the ceiling":    {-800, "h 3.00 m", 0},
		"right below the top": {-300, "h 3.50 m", 0},
		"above its floor":     {300, "", 0},
	} {
		m := seenAt(t, "office", "r-corridor-s-2", [2]string{"p-corridor-s-2-4", "p-corridor-s-2-3"}, c.height, 4000)
		if !slices.Equal(m.FoundIn("r-corridor-s-2"), []int{1}) {
			t.Errorf("%s: the room itself", name)
		}
		for _, room := range []string{"r-corridor-s-1", "r-lift-w-1"} {
			if got := slices.Equal(m.FoundIn(room), []int{1}); got != (c.label != "") {
				t.Errorf("%s: %s names %v", name, room, m.FoundIn(room))
			}
			labels, marked := "", false
			for _, w := range m.wallsOf(m.room[room]) {
				canvas := newCanvas(20, m.numbers)
				w.foundLines(canvas)
				for _, x := range canvas.Flat() {
					switch x := x.(type) {
					case Text:
						labels += x.Value
					case Arc:
						marked = marked || math.Abs(x.Center[1]-c.at) < 30
					case Path:
						for _, p := range x.Points {
							if x.Fill == "" && p[1] > w.room.ClearHeight.Max+1 {
								t.Errorf("%s: %s: drawn over the dimensions at %v", name, room, p)
							}
						}
					}
				}
			}
			if !strings.Contains(labels, c.label) || labels == "" != (c.label == "") || c.at > 0 && !marked {
				t.Errorf("%s: %s says %q marked %v", name, room, labels, marked)
			}
		}
		// two storeys further down there is nothing of it, and no line of another storey reaches so far
		for _, room := range []string{"r-corridor-s-0", "r-lift-w-0"} {
			if got := m.FoundIn(room); len(got) > 0 {
				t.Errorf("%s: %s names %v", name, room, got)
			}
		}
	}
	// Threat: the floor of a room lies a little below that of its storey, and that is taken for the next storey.
	low := seenAt(t, "terraced-house", "r-studio", [2]string{"p-studio-1", "p-studio-2"}, -150, 300)
	if room := low.room["r-bedroom"]; low.wallsOf(room)[0].zero >= *low.storey[room.Storey].Elevation.Value {
		t.Fatal("the floor of the bedroom is not below that of its storey any more")
	}
	if got := low.FoundIn("r-bedroom"); !slices.Equal(got, []int{1}) {
		t.Errorf("between the ceiling and the floor above: %v", got)
	}
	// the example of the issue
	for _, height := range []float64{-300, -800, -1500, -2000} {
		m := seenAt(t, "office", "r-corridor-s-1", [2]string{"p-corridor-s-1-4", "p-corridor-s-1-3"}, height, 4000)
		for _, room := range []string{"r-corridor-s-0", "r-lift-w-0"} {
			if got := m.FoundIn(room); !slices.Equal(got, []int{1}) {
				t.Errorf("%v mm: %s names %v", height, room, got)
			}
		}
	}
}

// Threat: a sum of cables counts what is only planned or gone as there, or a straight line as the way of a cable.
func TestLengthsOfWhatIsThereAndOfWaysNobodyHasDrawn(t *testing.T) {
	g := load(t, "detached-house")
	i := slices.IndexFunc(g.Systems, func(s *geometry.System) bool { return s.Name != nil && *s.Name == "Sockets kitchen" })
	s := g.Systems[i]
	x := s.Segments[0]
	notes := func(state building.State, straight, planned bool) (string, float64) {
		x.State, x.Props = state, map[string]any{geometry.WayNotDrawn: straight}
		m := modelOf(t, g, "en", 0)
		m.planned = planned
		text := ""
		for _, sheet := range sheets(t, m, Request{Types: []string{"systems"}, Storey: x.Storeys[0], Planned: planned}) {
			if strings.Contains(sheet.Name, "-power-") {
				text = onPaper(sheet)
			}
		}
		return text, m.lengthOf(s)
	}
	const remark = "Counted in a straight line, because nobody has drawn the way yet: "
	text, all := notes(building.Existing, false, false)
	if strings.Contains(text, remark) || math.Abs(all-s.Length) > 1 {
		t.Errorf("%.0f, %.0f: %s", all, s.Length, text)
	}
	for _, c := range []struct {
		state           building.State
		planned, counts bool
	}{{building.Existing, false, true}, {building.Planned, false, false}, {building.Planned, true, true}, {building.Removed, true, false}} {
		text, length := notes(c.state, true, c.planned)
		if strings.Contains(text, remark+*s.Name) != c.counts || (math.Abs(length-all) < 1) != c.counts {
			t.Errorf("%+v: %.0f of %.0f, %s", c, length, all, text)
		}
	}
}

// A flat roof is drawn level when nobody knows its fall, and the sheet says so.
func TestAnUnknownFallIsSaid(t *testing.T) {
	const want = "the fall is not known, so the roof is drawn level."
	g := load(t, "detached-house")
	for _, unknown := range []bool{false, true} {
		g.Roofs[0].FallUnknown = unknown
		for _, kind := range []string{"section", "elevation"} {
			if notes := notesOf(t, g, Request{Types: []string{kind}, Scale: 50}); strings.Contains(notes, want) != unknown {
				t.Errorf("%s, %v: %s", kind, unknown, notes)
			}
		}
	}
}

// The height of a line counts from the edge of a window as from a corner, so also in the storeys above and below.
func TestALineFromTheEdgeOfAWindowIsNamedAboveAndBelow(t *testing.T) {
	for height, room := range map[float64]string{-1500: "r-parlour", 3500: "r-studio", 1000: ""} {
		for _, edge := range [][2]string{{"p-bedroom-1-j1", "p-bedroom-1-j2"}, {"p-bedroom-1", "p-bedroom-2"}} {
			m := seenAt(t, "terraced-house", "r-bedroom", edge, height, 300)
			for _, other := range []string{"r-parlour", "r-studio"} {
				if got := slices.Equal(m.FoundIn(other), []int{1}); got != (other == room) {
					t.Errorf("%v from %s, %s: %v", height, edge[0], other, m.FoundIn(other))
				}
			}
		}
	}
}
