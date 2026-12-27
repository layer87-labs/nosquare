package check_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/advice"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/survey"
	"github.com/layer87-labs/nosquare/todo"
)

// findings of a fresh result, by rule and objects.
func findings(t *testing.T, h *houses.House) map[string]check.Finding {
	t.Helper()
	b, r := h.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]check.Finding{}
	for _, f := range found {
		result[f.Rule+" "+strings.Join(f.Objects, " ")] = f
	}
	return result
}

func TestFindingsOfSmallBuildings(t *testing.T) {
	const raw = "raw_height_not_convertible "
	common := []string{raw + "r-attic", raw + "r-landing", "open_question o-drawing-a-101-a-0082"}
	for name, want := range map[string][]string{
		"surveyed-room":         nil,
		"room-without-diagonal": {"undetermined r-a"},
		"small-cellar":          {"wall_gap s-cellar", "wall_gap s-ground"},
		"smaller-attic":         {"measurement_conflict o-test-19", "wall_gap s-attic"},
		"chimney":               common,
		"drawings-differ":       append(common, "chain_geometry_difference o-test-1 p-attic-1 p-attic-2"),
		"later-revision": append(common, raw+"op-garden", raw+"r-living", "open_question o-drawing-a-101-b-0077",
			// a wall has moved by 100 mm; it shows in twelve corners and two chains
			"drawing_difference o-drawing-a-101-a-0014 o-drawing-a-101-b-0012 p-living-2 p-living-3 p-hall-1 p-hall-4 "+
				"p-stairs-1 p-stairs-4 p-stair-window-j1 p-stair-window-j2 p-attic-2 p-attic-3 p-landing-1 p-landing-4 "+
				"p-living-1 p-hall-2"),
	} {
		var got []string
		for key := range findings(t, houses.Open(t, filepath.Join("..", "geometry", "testdata", name))) {
			got = append(got, key)
		}
		slices.Sort(got)
		want = slices.Sorted(slices.Values(want))
		if !slices.Equal(got, want) {
			t.Errorf("%s:\ngot  %q\nwant %q", name, got, want)
		}
	}
}

func posts(t *testing.T) *houses.House {
	t.Helper()
	return houses.Open(t, filepath.Join("..", "geometry", "testdata", "posts"))
}

// on is a row read from a drawing.
func on(id, drawing, revision string, row houses.Row) houses.Row {
	row["id"], row["drawing"], row["revision"], row["issued"], row["source"] = id, drawing, revision, "2026-05-01", "plan"
	return row
}

// differing returns the findings about drawings.
func differing(t *testing.T, h *houses.House) []check.Finding {
	t.Helper()
	var result []check.Finding
	for _, f := range findings(t, h) {
		if strings.HasPrefix(f.Rule, "drawing_") || strings.HasPrefix(f.Rule, "chain_") {
			result = append(result, f)
		}
	}
	return result
}

func TestSillFromRawAndFinishedFloorAgree(t *testing.T) {
	h := posts(t)
	h.Edit("observations/drawing-a-101-a.jsonl", `"floor_build_up", "value": 180`, `"floor_build_up", "value": 150`)
	sill := func(id, drawing string, value float64, datum string) houses.Row {
		return on(id, drawing, "a", houses.Row{
			"kind": "dimension", "target": "op-garden", "param": "sill_height", "value": value, "datum": datum,
		})
	}
	h.DropLines("observations/drawing-a-101-a.jsonl", `"op-garden", "param": "sill_height"`)
	h.Add(sill("o-more-1", "A-1", 1000, "raw"), sill("o-more-2", "A-2", 850, "finished"))
	if found := differing(t, h); len(found) > 0 {
		t.Errorf("%+v", found)
	}
	h.Add(sill("o-more-3", "A-3", 900, "finished"))
	if found := differing(t, h); len(found) == 0 {
		t.Error("900 and 850 are not the same")
	}
}

func TestLaterRevisionOfAChainWinsOnTheSameDay(t *testing.T) {
	h := posts(t)
	chain := func(id, revision string, value float64) houses.Row {
		return on(id, "A-1", revision, houses.Row{
			"kind": "chain", "axis": "x", "points": []string{"p-ground-x1", "p-ground-x2"}, "values": []float64{value},
			"reference": "structural",
		})
	}
	h.Add(chain("o-more-1", "a", 8300), chain("o-more-2", "b", 8200))
	var messages []string
	for _, f := range differing(t, h) {
		messages = append(messages, f.Message)
	}
	want := "A-1 a (2026-05-01) says 8300, A-1 b (2026-05-01) says 8200; the later one is used"
	if !slices.Contains(messages, want) {
		t.Errorf("%q", messages)
	}
}

func TestCornerOnTwoSheets(t *testing.T) {
	h := posts(t)
	for id, x := range map[string]float64{"o-more-1": 340, "o-more-2": 300} {
		h.Add(on(id, "A-"+id[len(id)-1:], "", houses.Row{"kind": "coordinate", "at": "p-c", "value": []float64{x, 1000}}))
	}
	found := differing(t, h)
	want := "A-1 (2026-05-01) says x = 340, A-2 (2026-05-01) says x = 300; both count, decide which one is right"
	if len(found) != 1 || !strings.HasSuffix(found[0].Message, "both count, decide which one is right") ||
		!strings.Contains(found[0].Message, "x = 340") || !strings.Contains(found[0].Message, "x = 300") {
		t.Errorf("%+v, want %s", found, want)
	}
}

func TestOneWrongDimensionIsOneFinding(t *testing.T) {
	h := posts(t)
	points := []string{"p-living-1", "p-living-2", "p-hall-1"}
	h.Add(
		on("o-more-1", "A-1", "", houses.Row{ // 4070 instead of 3970
			"kind": "chain", "axis": "x", "points": points, "values": []float64{4070, 205}, "total": 4175,
		}),
		on("o-more-2", "A-2", "", houses.Row{
			"kind": "chain", "axis": "x", "points": points, "values": []float64{3970, 205}, "total": 4175,
		}))
	found := differing(t, h)
	if len(found) != 1 || found[0].ID != "f-chain-not-closed-o-more-1" {
		t.Fatalf("%+v", found)
	}
	want := "dimensions add up to 4275 mm, the drawing says 4175 mm; " +
		"also p-living-1 to p-living-2 4070 against 3970, p-living-1 to p-living-2 4070, in the model 3970"
	if found[0].Message != want {
		t.Errorf("%q", found[0].Message)
	}
}

func TestExamplesHoldTogether(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house"} {
		b, r := houses.Example(t, name).Derive()
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil || check.Contradicts(found) || len(r.Report.Skipped) > 0 {
			t.Errorf("%s: %v %+v %+v", name, err, found, r.Report.Skipped)
		}
	}
}

func TestStaleGeometryComesFirst(t *testing.T) {
	b, r := houses.Example(t, "terraced-house").Derive()
	found, err := check.Run(t.Context(), b, r, "sha256:other")
	if err != nil || found[0].Rule != check.StaleGeometry || check.NextStep(found, survey.TextsFor("en")) != "nosquare derive" {
		t.Errorf("%v %+v", err, found[0])
	}
}

func TestLayersThatDoNotAddUp(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.Add(houses.Row{"kind": "dimension", "target": "w-parlour-corridor/masonry", "param": "thickness", "value": 240})
	f := findings(t, h)["layers_thickness_mismatch w-parlour-corridor"]
	if f.Value == nil || *f.Value != 280 || f.Severity != check.Error {
		t.Errorf("%+v", f)
	}
}

func TestConfirmationIsReopenedWhenTheValueLeavesItsBand(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	const key = "wall_out_of_plumb w-bedroom-out-1 r-bedroom"
	f := findings(t, h)[key]
	if f.Status != check.Confirmed {
		t.Fatalf("%+v", f)
	}
	text := h.Text("findings.yaml")
	start := strings.Index(text, "wall_out_of_plumb")
	entry := text[start:]
	at := strings.Index(entry, "valid_within: ")
	line := entry[at : at+strings.IndexAny(entry[at:], ",}\n")]
	h.Edit("findings.yaml", entry[:at]+line, entry[:at]+"valid_within: 0")
	value := entry[strings.Index(entry, "value: "):]
	value = value[:strings.IndexAny(value, ",}\n")]
	h.Edit("findings.yaml", value, "value: 5")
	f = findings(t, h)[key]
	if f.Status != check.Open || !strings.HasSuffix(f.Message, " (confirmed for 5, reopened)") {
		t.Errorf("%+v", f)
	}
}

func TestDeviceBelowTheFloor(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "position", "target": "n-washer", "along": 0, "height": -5000, "depth": 0, "sigma": 0.001})
	if _, ok := findings(t, h)["fixture_through_surface n-washer floor"]; !ok {
		t.Error("not found")
	}
}

// A wrong sill or height shows when the opening ends above the ceiling.
func TestWindowAboveTheCeiling(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "dimension", "target": "op-kitchen-south", "param": "sill_height", "value": 2500, "sigma": 0.001})
	if _, ok := findings(t, h)["opening_above_ceiling op-kitchen-south"]; !ok {
		t.Error("not found")
	}
	h = houses.Example(t, "detached-house")
	h.Add(houses.Row{"kind": "dimension", "target": "op-kitchen-south", "param": "sill_height", "value": 2500, "sigma": 0.001})
	h.Edit("model/storeys/ground.yaml", "    ceiling: {surface: \"level\"}\n    props: {core.use: \"kitchen\"}\n  - id: \"r-study\"",
		"    ceiling: {surface: \"none\"}\n    props: {core.use: \"kitchen\"}\n  - id: \"r-study\"")
	if _, ok := findings(t, h)["opening_above_ceiling op-kitchen-south"]; ok {
		t.Error("a room without a ceiling")
	}
}

func TestNetworkWithAMissingPiece(t *testing.T) {
	h := houses.Example(t, "detached-house")
	const file = "model/systems/circuit-kitchen.yaml"
	text := h.Text(file)
	from, to := strings.Index(text, `  - id: "g-circuit-kitchen-2"`), strings.Index(text, `  - id: "g-circuit-kitchen-3"`)
	h.Edit(file, text[from:to], "")
	f := findings(t, h)["network_disconnected sys-circuit-kitchen"]
	if f.Value == nil || *f.Value != 3 {
		t.Errorf("%+v", f)
	}
}

// When the program could not compute a part of a network, nobody has recorded anything that contradicts itself.
func TestNetworkWithAPartThatCouldNotBeComputed(t *testing.T) {
	b, r := houses.Fresh(t, houses.Example(t, "detached-house"))
	for _, s := range r.Geometry.Systems {
		if s.ID == "sys-circuit-kitchen" {
			s.Segments = slices.DeleteFunc(s.Segments, func(x *geometry.Segment) bool { return x.ID == "g-circuit-kitchen-2" })
		}
	}
	for _, broken := range [][]*geometry.Broken{nil, {{ID: "g-circuit-kitchen-2", Rule: geometry.NotComputed, Reason: "x"}}, {{ID: "e-else", Rule: geometry.NotComputed, Reason: "x"}}} {
		r.Geometry.Broken = broken
		found, err := check.Run(t.Context(), b, r, "")
		if err != nil {
			t.Fatal(err)
		}
		blamed := slices.ContainsFunc(found, func(f check.Finding) bool { return f.Rule == "network_disconnected" })
		if known := len(broken) == 1 && broken[0].ID == "g-circuit-kitchen-2"; blamed == known {
			t.Errorf("%v: blamed is %v", broken, blamed)
		}
	}
}

func TestNextMeasurement(t *testing.T) {
	b, r := houses.Open(t, filepath.Join("..", "geometry", "testdata", "room-without-diagonal")).Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	measures, err := advice.Next(t.Context(), b, r, 3)
	if err != nil {
		t.Fatal(err)
	}
	p := check.Survey(b, r, found, measures)
	if p.Rooms[0].Determined || p.Next != "measure height at p-a4 (A)" || p.Measurements != 4 {
		t.Errorf("%+v", p)
	}
}

func measurementFindings(t *testing.T, h *houses.House) []check.Finding {
	t.Helper()
	var result []check.Finding
	for _, f := range findings(t, h) {
		if strings.HasPrefix(f.Rule, "measurement") {
			result = append(result, f)
		}
	}
	return result
}

func TestDoubtfulValueIsARequestNotAnError(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.Add(houses.Row{"kind": "distance", "from": "p-parlour-1", "to": "p-parlour-3", "value": 5456, "instrument": "laser",
		"supersedes": "o-2026-01-10-a-0429"})
	found := measurementFindings(t, h)
	if len(found) != 1 || found[0].Rule != "measurement_doubtful" || found[0].Class != check.Recheck ||
		found[0].Severity != check.Warning || !slices.Contains(found[0].Objects, "o-test-1") ||
		!strings.HasPrefix(found[0].Message, "please measure again: ") {
		t.Errorf("%+v", found)
	}
}

func TestWrongValueIsAContradictionThatNamesAllWhoCouldBeIt(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.Add(houses.Row{"kind": "distance", "from": "p-parlour-1", "to": "p-parlour-3", "value": 5731, "instrument": "laser",
		"supersedes": "o-2026-01-10-a-0429"})
	found := measurementFindings(t, h)
	if len(found) != 1 || found[0].Rule != "measurement_conflict" || !slices.Contains(found[0].Objects, "o-test-1") ||
		!strings.HasPrefix(found[0].Message, "cannot be true together with the others, ") {
		t.Errorf("%+v", found)
	}
}

// 3180 with two digits swapped: the walls and diagonals of the room explain it equally well, one is to be repeated first.
func TestTheSwappedDigitsAreRepeatedFirst(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.Add(houses.Row{"kind": "distance", "from": "p-parlour-1", "to": "p-parlour-2", "value": 3810, "instrument": "laser",
		"supersedes": "o-2026-01-10-a-0425"})
	found := measurementFindings(t, h)
	if len(found) != 1 || found[0].Objects[0] != "o-test-1" || !strings.Contains(found[0].Message, "it would fit if it were 3180 mm: two digits swapped") {
		t.Fatalf("%+v", found)
	}
	b, r := h.Derive()
	for _, o := range b.Rows() {
		if o.ID == "o-test-1" && o.Value[0] != 3810 {
			t.Error("a guess changed the value")
		}
	}
	if c := r.Report.Conflicts[0]; len(c.Suspects) > 1 && c.RepeatFirst != "o-test-1" {
		t.Errorf("%+v", c)
	}
}

func TestAValueMeasuredTwiceIsNotRepeatedFirst(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	first := func() string { _, r := h.Derive(); return r.Report.Conflicts[0].RepeatFirst }
	wrong := houses.Row{"kind": "distance", "from": "p-studio-2", "to": "p-studio-5", "value": 6920, "instrument": "laser", "supersedes": "o-2026-01-10-a-0595"}
	h.Add(wrong)
	if got := first(); got != "o-test-1" {
		t.Errorf("%q first, want o-test-1", got)
	}
	wrong["note"], wrong["supersedes"] = "behind the shelf", "o-test-1"
	h.Add(wrong)
	if got := first(); got != "o-test-2" {
		t.Errorf("%q first: only the note was corrected", got)
	}
	delete(wrong, "note")
	wrong["value"], wrong["supersedes"] = 6922, "o-test-2"
	h.Add(wrong)
	if got := first(); got == "" || got == "o-test-3" {
		t.Errorf("%q first: it was measured twice", got)
	}
}

// A value along a wall with a door is 45 mm off. Which part of the wall it is, nothing tells: the wall is named, with the
// corners as the sheet numbers them, and an entry made of the finding stays tied to it whatever is named first.
func TestAWallWhosePartsCannotBeToldApartIsNamed(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	b, _ := h.Derive()
	var part *observation.Observation
	for _, o := range b.Observations {
		if o.Kind == observation.Distance && o.Source == "survey" && o.From == "p-parlour-1-j1" && o.To == "p-parlour-1-j2" {
			part = o
		}
	}
	if part == nil {
		t.Fatal("no part of a wall")
	}
	h.Add(houses.Row{"kind": "distance", "from": part.From, "to": part.To, "value": part.Value[0] + 45, "instrument": "laser", "supersedes": part.ID})
	b, r := h.Derive()
	if len(r.Report.Conflicts) != 1 || r.Report.Conflicts[0].Likely || len(r.Report.Conflicts[0].RepeatWall) != 2 || !slices.Contains(r.Report.Conflicts[0].RepeatParts, "o-test-1") {
		t.Fatalf("%+v", r.Report.Conflicts)
	}
	catalogue, err := survey.NewCatalogue(t.Context(), b, survey.FactsFrom(b, r))
	if err != nil {
		t.Fatal(err)
	}
	room, from, to := catalogue.WallNumbers(r.Report.Conflicts[0].RepeatWall)
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(found, func(f check.Finding) bool { return slices.Contains(f.Objects, "o-test-1") })
	f := found[i]
	for lang, want := range map[string]string{
		"en": "measure this wall again, all parts: " + room + ", from corner " + from + " to corner " + to,
		"de": "diese Wand neu messen, alle Teilstücke: " + room + ", von Ecke " + from + " bis Ecke " + to,
	} {
		if got := f.In(lang).Message; !strings.Contains(got, want) || strings.Contains(got, "would fit") {
			t.Errorf("%q, want %q", got, want)
		}
	}
	for _, order := range [][]int{{1, 0, 2, 3, 4}, {0, 3, 2, 1, 4}, {4, 3, 2, 1, 0}} {
		id := "f-measurement-conflict"
		for _, k := range order {
			id += "-" + f.Objects[k]
		}
		b.Entries = []building.Entry{{ID: "td-1", State: "open", Finding: id}}
		if items := todo.Of(b, r, found, todo.Filter{}, "en"); items[0].Now != "open" {
			t.Errorf("an entry about %s counts as %s", id, items[0].Now)
		}
		if _, err := todo.Take(b, found, f.ID, "en"); err == nil {
			t.Errorf("%s is on the list twice", id)
		}
	}
}

// state is a house with the entries of its list, as they count now.
func state(t *testing.T, h *houses.House, entries []building.Entry) (*building.Building, []check.Finding, []todo.Item) {
	t.Helper()
	b, r := h.Derive()
	b.Entries = entries
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	return b, found, todo.Of(b, r, found, todo.Filter{}, "en")
}

// again replaces a row of the terraced house by one that is off by so many mm.
func again(h *houses.House, id string, off float64) {
	b, _ := h.Derive()
	for _, o := range b.Observations {
		if o.ID == id {
			h.Add(houses.Row{"kind": "distance", "from": o.From, "to": o.To, "value": o.Value[0] + off, "instrument": "laser", "supersedes": id})
			return
		}
	}
	panic("no row " + id)
}

// In which order the values of a contradiction are named depends on everything else in the house. One was measured wrong in
// the parlour and one in the bathroom; when the bathroom is right again, the entry about the parlour is still open.
func TestAnEntryStaysOpenWhenAnotherRoomIsCorrected(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	again(h, "o-2026-01-10-a-0433", 45)
	again(h, "o-2026-01-10-a-0574", 1000)
	conflict := func(found []check.Finding) *check.Finding {
		i := slices.IndexFunc(found, func(f check.Finding) bool {
			return f.Rule == "measurement_conflict" && slices.Contains(f.Objects, "o-test-1")
		})
		if i < 0 {
			t.Fatal("no contradiction in the parlour")
		}
		return &found[i]
	}
	b, found, _ := state(t, h, nil)
	before := conflict(found)
	entry, err := todo.Take(b, found, before.ID, "en")
	if err != nil {
		t.Fatal(err)
	}
	entry.ID = "td-1"
	entries := []building.Entry{entry}
	again(h, "o-test-2", -1000)
	b, found, items := state(t, h, entries)
	after := conflict(found)
	if after.ID == before.ID || !slices.Equal(slices.Sorted(slices.Values(after.Objects)), slices.Sorted(slices.Values(before.Objects))) {
		t.Fatalf("this is no example of it: %s and %s", before.ID, after.ID)
	}
	if items[0].Now != "open" {
		t.Errorf("the entry counts as %s", items[0].Now)
	}
	if _, err := todo.Take(b, found, after.ID, "en"); err == nil {
		t.Error("it is on the list twice")
	}

	// one of the others is measured again with the same result, which gives it another id
	again(h, "o-2026-01-10-a-0432", 0)
	b, found, items = state(t, h, entries)
	if repeated := conflict(found); !slices.Contains(repeated.Objects, "o-test-4") || items[0].Now != "open" {
		t.Errorf("%v, the entry counts as %s", repeated.Objects, items[0].Now)
	}
	if _, err := todo.Take(b, found, conflict(found).ID, "en"); err == nil {
		t.Error("it is on the list twice")
	}

	// and another one, by hand with a tape: a millimetre more is the same result
	again(h, "o-2026-01-10-a-0431", 1)
	if _, found, items = state(t, h, entries); conflict(found) == nil || items[0].Now != "open" {
		t.Errorf("%v, the entry counts as %s", conflict(found).Objects, items[0].Now)
	}

	again(h, "o-test-1", -45)
	if _, _, items = state(t, h, entries); items[0].Now != "cleared" {
		t.Errorf("nothing contradicts any more, and the entry counts as %s", items[0].Now)
	}
}

// Which of several contradictions an old id means is never guessed.
func TestTies(t *testing.T) {
	b := &building.Building{Sessions: make([]building.Session, 1)}
	for _, id := range []string{"o-a", "o-a-1", "o-b", "o-c", "o-d", "o-e", "o-f"} {
		b.Sessions[0].Rows = append(b.Sessions[0].Rows, &observation.Observation{ID: id})
	}
	finding := func(rule string, status check.Status, objects ...string) check.Finding {
		return check.Finding{ID: "f-" + strings.ReplaceAll(rule, "_", "-") + "-" + strings.Join(objects, "-"), Rule: rule, Objects: objects, Status: status}
	}
	const conflict, doubtful = "measurement_conflict", "measurement_doubtful"
	one := finding(conflict, check.Open, "o-a", "o-b", "o-c")
	for _, c := range []struct {
		id    string
		found []check.Finding
		want  int
	}{
		{"f-measurement-conflict-o-a-o-b-o-c", []check.Finding{one}, 0},
		{"f-measurement-conflict-o-c-o-a-o-b", []check.Finding{one}, 0},
		{"f-measurement-conflict-o-c-o-a", []check.Finding{one}, 0},
		{"f-measurement-conflict-o-d-o-c-o-b-o-a", []check.Finding{one}, 0},
		{"f-measurement-conflict-o-a", []check.Finding{one}, -1},            // one value in common is too little
		{"f-measurement-conflict-o-a-o-b-o-d", []check.Finding{one}, -1},    // neither holds the other
		{"f-measurement-conflict-o-a-1-o-b-o-c", []check.Finding{one}, -1},  // o-a-1 is not o-a
		{"f-measurement-conflict-o-a-o-b-o-gone", []check.Finding{one}, -1}, // there is no such value
		{"f-measurement-doubtful-o-c-o-a-o-b", []check.Finding{one}, 0},     // chance can no longer explain it
		{"f-measurement-doubtful-o-c-o-a", []check.Finding{one}, -1},        // another rule and another set
		{"f-angle-not-right-o-c-o-a-o-b", []check.Finding{one}, -1},
		{"f-measurement-doubtful-o-c-o-b", []check.Finding{one, finding(doubtful, check.Open, "o-b", "o-c")}, 1},
		{"f-measurement-conflict-o-a-o-b", []check.Finding{one, finding(conflict, check.Open, "o-b", "o-a", "o-d")}, -1}, // two could be meant
		{"f-measurement-conflict-o-b-o-a", []check.Finding{finding(doubtful, check.Open, "o-a", "o-b"), finding(conflict, check.Open, "o-a", "o-b")}, 1},
		{"f-measurement-conflict-o-b-o-a", []check.Finding{one, finding(conflict, check.Open, "o-a", "o-b")}, 1}, // the very same set comes first
	} {
		if got := check.Ties(b, c.found)(c.id); got != c.want {
			t.Errorf("%s: %d, want %d", c.id, got, c.want)
		}
	}
}

func TestNonsenseNeverStopsTheCalculation(t *testing.T) {
	for _, row := range []houses.Row{
		{"from": "p-parlour-1", "to": "p-parlour-2", "value": 318},
		{"from": "p-bedroom-1", "to": "p-bedroom-2", "value": 20000},
		{"from": "p-kitchen-2", "to": "p-kitchen-3", "value": 40},
	} {
		h := houses.Example(t, "terraced-house")
		room, _ := strings.CutSuffix(row["from"].(string), "-"+row["from"].(string)[len(row["from"].(string))-1:])
		h.DropLines("observations/2026-01-10-a.jsonl", room+"-") // nothing left to correct it with
		row["kind"], row["instrument"] = "distance", "laser"
		h.Add(row)
		if _, r := h.Derive(); len(r.Geometry.Rooms) < 10 {
			t.Errorf("%v: %d rooms", row, len(r.Geometry.Rooms))
		}
		findings(t, h)
	}
}
