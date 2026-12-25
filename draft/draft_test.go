package draft_test

// The house in testdata/sheet-a.yaml is invented; every expected value is worked out by hand from its dimensions.

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/draft"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
)

var ctx = context.Background()

const hallDoor = `      - {id: hall-door, type: door, room: living, to: hall, span: [K, "K+1010"], height: 2300, sill: 0}` + "\n"

func sheet(t *testing.T, replace ...string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/sheet-a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(replace); i += 2 {
		if !strings.Contains(string(data), replace[i]) {
			t.Fatalf("the sheet has no %q", replace[i])
		}
		data = []byte(strings.Replace(string(data), replace[i], replace[i+1], 1))
	}
	return data
}

func house(t *testing.T) *storage.Memory {
	t.Helper()
	store := storage.NewMemory(nil)
	if _, err := building.Create(ctx, store, "New", "en"); err != nil {
		t.Fatal(err)
	}
	return store
}

func apply(t *testing.T, store *storage.Memory, data []byte, replace bool) *draft.Result {
	t.Helper()
	made, err := draft.Apply(ctx, store, data, "sheet.yaml", replace)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func derived(t *testing.T, store *storage.Memory) *geometry.Geometry {
	t.Helper()
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := geometry.Derive(ctx, b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r.Geometry
}

func content(t *testing.T, store *storage.Memory) map[string]string {
	t.Helper()
	names, err := store.List(ctx, ".")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, name := range names {
		file, err := store.Open(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = string(data)
	}
	return out
}

func room(t *testing.T, g *geometry.Geometry, id string) *geometry.Room {
	t.Helper()
	i := slices.IndexFunc(g.Rooms, func(r *geometry.Room) bool { return r.ID == id })
	if i < 0 {
		t.Fatal("no room", id)
	}
	return g.Rooms[i]
}

func opening(t *testing.T, g *geometry.Geometry, id string) *geometry.Opening {
	t.Helper()
	i := slices.IndexFunc(g.Openings, func(o *geometry.Opening) bool { return o.ID == id })
	if i < 0 {
		t.Fatal("no opening", id)
	}
	return g.Openings[i]
}

func TestRawChainsBecomeFinishedRooms(t *testing.T) {
	store := house(t)
	made := apply(t, store, sheet(t), false)
	if len(made.Rooms) != 5 || len(made.Walls) != 17 || len(made.Openings) != 3 || len(made.Remarks) != 0 {
		t.Fatalf("%d rooms, %d walls, %d openings, %v", len(made.Rooms), len(made.Walls), len(made.Openings), made.Remarks)
	}
	g := derived(t, store)
	// 3.97 x 4.97: 15 mm of plaster on every side of 4000 x 5000
	if area := *room(t, g, "r-living").Area.Value; area != 19.73 {
		t.Error("area", area)
	}
	// 1500 in the masonry, 15 mm of it behind the plaster of the corner
	if width := *opening(t, g, "op-garden").Width.Value; width != 1485 {
		t.Error("width", width)
	}
	// the stairwell window sits 1000 above the raw floor, which is 180 below the finished one
	if bottom := opening(t, g, "op-stair-window").QuadInside[0][2]; bottom != 820 {
		t.Error("window bottom", bottom)
	}
}

// issue 8: a raw door height counts from the raw floor also when the drawing names no sill
func TestDoorWithoutSillStandsOnTheRawFloor(t *testing.T) {
	store := house(t)
	apply(t, store, sheet(t, "floor_build_up: 180", "floor_build_up: 150",
		`span: [K, "K+1010"], height: 2300, sill: 0}`, `span: [K, "K+1010"], height: 2200}`), false)
	door := opening(t, derived(t, store), "op-hall-door")
	if bottom, top := door.QuadInside[0][2], door.QuadInside[2][2]; bottom != -150 || top != 2050 {
		t.Errorf("from %v to %v", bottom, top)
	}
}

// The ids of the storeys that a building has are named, and what the message says to do works.
func TestStoreyUnderAnotherID(t *testing.T) {
	const ground, first = "  - id: ground\n    name: \"Ground floor\"\n    elevation: 0", "  - id: eg\n    name: \"Ground floor\"\n    elevation: 0"
	store := house(t)
	before := content(t, store)
	_, err := draft.Apply(ctx, store, sheet(t, ground, first), "sheet.yaml", false)
	if fault.CodeOf(err) != fault.Ref || !strings.Contains(err.Error(), "there is no storey eg. Without rooms so far: ground.") ||
		!strings.Contains(err.Error(), "also list {id: ground, elevation: 0}") {
		t.Fatal(err)
	}
	if !maps.Equal(content(t, store), before) {
		t.Error("something was written")
	}
	// as a storey of its own, above the one that is there
	apply(t, store, sheet(t, ground, "  - {id: ground, elevation: 0}\n"+strings.Replace(first, "elevation: 0", "elevation: 500", 1)), false)
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range b.Storeys {
		ids = append(ids, s.ID)
	}
	if !slices.Equal(ids, []string{"s-ground", "s-eg", "s-upper"}) || b.Info.Datum.Storey != "s-ground" {
		t.Errorf("storeys %q, heights from %s", ids, b.Info.Datum.Storey)
	}
	if _, err := draft.Apply(ctx, house(t), sheet(t, ground, strings.Replace(first, "eg", strings.Repeat("eg", 200), 1)), "sheet.yaml", false); err == nil || len(err.Error()) > 500 {
		t.Errorf("a long id: %v", err)
	}
}

// A new storey that may be one the building has already is taken, but said.
func TestStoreyThatMayBeThereTwice(t *testing.T) {
	plan := func(number string, storeys ...string) []byte {
		text := "draft: 1\ndrawing: {number: " + number + ", issued: \"2026-03-02\"}\nchains:\n  - {axis: x, marks: [A, B], values: [3000]}\n  - {axis: y, marks: [K, N], values: [3000]}\nwalls:\n  - {id: outer, thickness: 300}\nstoreys:\n"
		for n, s := range storeys {
			text += fmt.Sprintf("  - {%s, rooms: [{id: box-%s-%d, name: Box, box: [A, K, B, N]}]}\n", s, strings.ToLower(number), n)
		}
		return []byte(text)
	}
	const ground, attic = "id: ground, elevation: 0", "id: attic, elevation: 5600"
	for name, test := range map[string]struct {
		before, then []byte
		want         []string
	}{
		"an empty one is left":       {plan("A", ground), plan("B", "id: og, elevation: 2800"), []string{"storey og is new; still without rooms: attic"}},
		"in the same sheet":          {nil, plan("B", ground, "id: og, elevation: 2800"), []string{"storey og is new; still without rooms: attic"}},
		"at the height of the first": {plan("A", ground, attic), plan("B", "id: eg, elevation: 0"), []string{"the storeys ground and eg lie at the same height"}},
		"two at one height":          {nil, plan("B", ground, "id: eg, elevation: 0", attic), []string{"the storeys ground and eg lie at the same height"}},
		"one of an earlier sheet":    {plan("A", ground, "id: upper, elevation: 2800"), plan("B", "id: og, elevation: 2800"), []string{"the storeys upper and og lie at the same height", "storey og is new; still without rooms: attic"}},
		"below the first":            {plan("A", "id: cellar, elevation: -2600", ground, attic), plan("B", "id: kg, elevation: -2500"), []string{"the storeys cellar and kg lie at the same height"}},
		"two sheets later":           {plan("A", ground, "id: upper, elevation: 2800", attic), plan("B", "id: top, elevation: 5500"), []string{"the storeys attic and top lie at the same height"}},
		"at a height nobody knows":   {plan("A", ground), plan("B", "id: eg, elevation: 0"), []string{"the storeys ground and eg lie at the same height", "storey eg is new; still without rooms: attic"}},
		"a split level":              {plan("A", ground, attic), plan("B", "id: half, elevation: 4200"), nil},
		"one that is only new":       {plan("A", ground, attic), plan("B", "id: og, elevation: 2800"), nil},
		"one that is there":          {plan("A", ground), plan("B", attic), nil},
	} {
		files := map[string][]byte{}
		for file, text := range content(t, house(t)) {
			files[file] = []byte(strings.Replace(text, "\npoints:\n", "\n  - {id: \"s-attic\", name: \"Attic\"}\npoints:\n", 1))
		}
		files["model/storeys/attic.yaml"] = []byte("storey: {id: \"s-attic\", outline: []}\npoints: []\nrooms: []\nwalls: []\nopenings: []\n")
		store := storage.NewMemory(files)
		if test.before != nil {
			apply(t, store, test.before, false)
		}
		var said []string
		for _, r := range apply(t, store, test.then, false).Remarks {
			if text := r.In("en"); strings.Contains(text, "storey") {
				said = append(said, text)
			}
		}
		if !slices.Equal(said, test.want) {
			t.Errorf("%s: %q, want %q", name, said, test.want)
		}
	}
}

func TestGapThatIsNoWallIsReported(t *testing.T) {
	made := apply(t, house(t), sheet(t, "values: [300, 4000, 175, 3000, 300], total: 7775",
		"values: [300, 4000, 600, 3000, 300]", hallDoor, ""), false)
	var said []string
	for _, r := range made.Remarks {
		said = append(said, r.In("en"))
	}
	if !slices.Contains(said, "no wall between r-living (east) and r-hall: 600 mm is none of the given thicknesses") {
		t.Error(said)
	}
}

func TestRefusedSheetLeavesTheBuildingAsItWas(t *testing.T) {
	store := house(t)
	apply(t, store, sheet(t), false)
	before := content(t, store)
	for want, data := range map[string][]byte{
		"already drafted": sheet(t),
		"op-garden":       sheet(t, "revision: a", "revision: b", "span: [F1, F2]", "span: [F1, X9]"),
		"E_SCHEMA":        sheet(t, "sizes: raw", "sizes: rough"),
		"overlap":         sheet(t, "revision: a", "revision: c", "box: [C, M, D, N]", "box: [C, K, D, N]"),
	} {
		_, err := draft.Apply(ctx, store, data, "sheet.yaml", false)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	after := content(t, store)
	for name, text := range after {
		if before[name] != text {
			t.Error("changed", name)
		}
	}
	apply(t, store, sheet(t), true)
}

func TestLaterRevisionReplacesWhatItDrewAndKeepsWhatWasAdded(t *testing.T) {
	store := house(t)
	apply(t, store, sheet(t), false)
	const ground = "model/storeys/ground.yaml"
	added := strings.Replace(content(t, store)[ground], `floor: {surface: "level"}`,
		`floor: {surface: "level", layers: [{id: "oak", function: "finish", material: "oak"}]}`, 1)
	if err := store.Write(ctx, ground, []byte(added)); err != nil {
		t.Fatal(err)
	}
	apply(t, store, sheet(t, "revision: a", "revision: b", `issued: "2026-03-02"`, `issued: "2026-04-01"`,
		"[300, 4000, 175, 3000, 300]", "[300, 4100, 175, 2900, 300]",
		hallDoor, ""), false)
	files := content(t, store)
	if !strings.Contains(files[ground], `material: "oak"`) || strings.Contains(files[ground], "op-hall-door") {
		t.Error(files[ground])
	}
	g := derived(t, store)
	// 300 + 4100 - 15
	right := 0.0
	for _, p := range room(t, g, "r-living").Polygon {
		right = max(right, p[0])
	}
	if right != 4385 || files["observations/drawing-a-101-a.jsonl"] == "" {
		t.Error("right side at", right)
	}
}

// Sheets are typed or generated by others: whatever they hold, the answer is a result or an error.
func FuzzApply(f *testing.F) {
	data, err := os.ReadFile("testdata/sheet-a.yaml")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		store := storage.NewMemory(nil)
		if _, err := building.Create(ctx, store, "New", "en"); err != nil {
			t.Fatal(err)
		}
		limited, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, _ = draft.Apply(limited, store, data, "sheet.yaml", false)
	})
}

// What a drawing shows of a door and a floor gets into the model.
func TestDoorSwingAndFloor(t *testing.T) {
	store := house(t)
	apply(t, store, sheet(t, hallDoor, strings.Replace(hallDoor, "sill: 0}", `sill: 0, opens_into: hall, hinge: "K+1010"}`, 1),
		`name: "Hall",`, `name: "Hall", floor: tiles,`), false)
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.Room("r-hall").Props["core.floor_covering"]; got != "tiles" {
		t.Errorf("floor of the hall: %v", got)
	}
	for _, s := range b.Storeys {
		for _, o := range s.Openings {
			if o.ID == "op-hall-door" && (o.Swing != "r-hall" || o.Hinge == "" || o.Hinge != o.Jambs.Inside[0] && o.Hinge != o.Jambs.Inside[1]) {
				t.Errorf("swing %q, hinge %q of %v", o.Swing, o.Hinge, o.Jambs.Inside)
			}
		}
	}
	for _, wrong := range []string{"opens_into: attic", "hinge: K+500"} {
		if _, err := draft.Apply(ctx, house(t), sheet(t, hallDoor, strings.Replace(hallDoor, "sill: 0}", `sill: 0, `+strings.Replace(wrong, "K+500", `"K+500"`, 1)+`}`, 1)), "sheet.yaml", false); err == nil {
			t.Errorf("%s is taken", wrong)
		}
	}
}

// problems of a sheet, each as its place and message
func problems(t *testing.T, store *storage.Memory, data []byte) []string {
	t.Helper()
	_, err := draft.Apply(ctx, store, data, "plan", false)
	var said []string
	for _, p := range fault.All(err) {
		said = append(said, p.Place+": "+p.Message)
	}
	return said
}

// Mistakes of all stages are named at once, and nothing that only follows from another mistake.
func TestMistakesAreNamedTogether(t *testing.T) {
	const garden, hall = "span: [F1, F2]", "type: door, room: living, to: hall"
	for name, test := range map[string]struct {
		change []string
		want   []string
	}{
		"format, geometry and types": {
			[]string{"plaster: 15", "plaster: thick", "id: living, name:", "id: living, colour: red, name:", garden, "span: [F1, X9]", hall, "type: gate, room: living, to: hall"},
			[]string{"plan: /plaster: got string, want number", "'colour' was unexpected", "openings/1/type (hall-door)", "plan (op-garden): X9 is no mark of a chain"},
		},
		"a room that cannot be read is not missed elsewhere": {
			[]string{"id: hall, name:", "id: hall, floor: 3, name:", garden, "span: [F1, X9]"},
			[]string{"(hall): ", "plan (op-garden): X9 is no mark of a chain"},
		},
		"nor a mark of a broken chain": {
			[]string{"values: [300, 4000, 175, 3000, 300], total: 7775", "values: [300, 4000, 175, 3000], total: 7775", hall, "type: door, room: living, to: nowhere"},
			[]string{"plan (chain 1 (x)): 4 dimensions need 5 marks, there are 6", "plan (op-hall-door): r-nowhere is no room of this storey"},
		},
		"rooms and openings": {
			[]string{"box: [C, M, D, N]", "box: [C, K, D, N]", garden, "span: [F1, X9]", hall, "type: door, room: living, to: nowhere"},
			[]string{"overlap", "X9 is no mark of a chain", "r-nowhere is no room of this storey"},
		},
		"a room with a wrong id": {
			[]string{"id: living, name:", "id: Living, name:"},
			[]string{"/id"},
		},
		"a number beyond all counting": {
			[]string{"total: 7775", "total: 7775, stated: [99999999999999999999]"},
			[]string{"/chains/0/stated/0: maximum"},
		},
		"an opening listed twice": {
			[]string{"{id: stair-window,", "{id: garden,"},
			[]string{"plan (op-garden): an opening is listed twice"},
		},
		"a storey listed twice": {
			[]string{"  - id: upper", "  - id: ground"},
			[]string{"plan (s-ground): a storey is listed twice"},
		},
		"nothing left to go on with": {[]string{"draft: 1", "draft: 2", garden, "span: [F1, X9]"}, []string{"plan: /draft: value must be 1"}},
	} {
		store := house(t)
		before := content(t, store)
		got := problems(t, store, sheet(t, test.change...))
		if len(got) != len(test.want) {
			t.Errorf("%s: %d problems, want %d: %q", name, len(got), len(test.want), got)
		}
		for _, want := range test.want {
			if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, want) }) {
				t.Errorf("%s: no %q in %q", name, want, got)
			}
		}
		if after := content(t, store); !maps.Equal(before, after) {
			t.Errorf("%s: something was written", name)
		}
	}
	store := house(t)
	apply(t, store, sheet(t), false)
	if got := problems(t, store, sheet(t, garden, "span: [F1, X9]")); len(got) != 2 || !strings.Contains(got[0], "already drafted") {
		t.Errorf("%q", got)
	}
}

// A value that somebody has said is not passed off as one of the drawing, and neither is what depends on it.
func TestStatedValues(t *testing.T) {
	const chain, heights, window = "[300, 4000, 175, 3000, 300], total: 7775}", "clear_height: 2700", "height: 2300, sill: 180}"
	store := house(t)
	apply(t, store, sheet(t, chain, "[300, 4000, 175, 3000, 300], total: 7775, stated: [2]}", heights, heights+"\n    stated: [clear_height]",
		window, "height: 2300, sill: 180, stated: [sill]}", "thickness: 115,", "thickness: 115, stated: [thickness],"), false)
	b, err := building.Load(ctx, store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	source := map[string]string{}
	for _, o := range b.Rows() {
		key := string(o.Kind) + " " + o.At + o.Target.ID + " " + o.Param
		source[key] = o.Source
		if told := o.Source == "statement"; told && (o.Sigma < 20 || o.Instrument != "" || o.Drawing != "A-101") {
			t.Errorf("%+v", o)
		}
		if o.Kind == "chain" && o.Axis == "x" && o.Values[1] == 4000 && o.Note != "stated by somebody, not read off the drawing: 4000 (A – B)" {
			t.Errorf("note %q", o.Note)
		}
	}
	for key, want := range map[string]string{
		"coordinate p-living-1 ":                      "statement", // its width is
		"coordinate p-hall-1 ":                        "plan",      // only its distance to the other end of the house
		"coordinate p-ground-x1 ":                     "statement",
		"coordinate p-stair-window-j1 ":               "plan",
		"clear_height p-living-1 ":                    "statement",
		"clear_height p-attic-1 ":                     "plan",
		"dimension op-garden sill_height":             "statement",
		"dimension op-garden height":                  "plan",
		"dimension b-partition/structure_2 thickness": "statement",
		"dimension b-partition/plaster_1 thickness":   "plan",
		"dimension b-bearing/structure_2 thickness":   "plan",
	} {
		if source[key] != want {
			t.Errorf("%s: %q, want %q", key, source[key], want)
		}
	}
	g := derived(t, store)
	if a, b := room(t, g, "r-living").Area.Provenance, room(t, g, "r-hall").Area.Provenance; a != "assumed" || b != "plan" {
		t.Errorf("areas: %s, %s", a, b)
	}

	got := problems(t, house(t), sheet(t, chain, "[300, 4000, 175, 3000, 300], total: 7775, stated: [6]}", hallDoor, strings.Replace(hallDoor, ", sill: 0}", ", stated: [sill]}", 1)))
	if want := []string{"plan (chain 1 (x)): there is no value 6 that could be stated", "plan (op-hall-door): sill is said to be stated, but has no value here"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	finished := house(t)
	apply(t, finished, sheet(t, "sizes: raw\nplaster: 15\n", "", "thickness: 115,", "thickness: 115, stated: [thickness],", chain, "[300, 4000, 175, 3000, 300], stated: [1, 2, 3, 4, 5]}"), false)
	rows := content(t, finished)["observations/drawing-a-101-a.jsonl"]
	if strings.Contains(rows, "partition 115") || !strings.Contains(rows, `"source": "statement", "kind": "thickness", "wall": "w-hall-stairs", "at": "p-hall-3", "reference": "finished", "value": 115`) || !strings.Contains(rows, `"source": "statement", "kind": "chain", "axis": "x"`) {
		t.Error(rows)
	}
}

// A thickness that somebody has stated makes the wall one that was told, wherever it was said, and nothing else.
func TestStatedWallThickness(t *testing.T) {
	const x, y = "[300, 4000, 175, 3000, 300], total: 7775", "[300, 2500, 115, 2385, 300], total: 5600"
	finished := []string{"sizes: raw\nplaster: 15\n", ""}
	kind := []string{"thickness: 115,", "thickness: 115, stated: [thickness],"}
	for name, test := range map[string]struct {
		change []string
		told   []string // of the inner walls
		wall   string   // the one whose thickness was stated
		value  float64
		rooms  []string // whose size holds the stated value
	}{
		"nothing":                       {},
		"in a chain":                    {[]string{x, x + ", stated: [3]"}, []string{"w-attic-landing", "w-living-hall", "w-living-stairs"}, "w-living-hall", 205, nil},
		"in a chain, finished sizes":    {append([]string{x, x + ", stated: [3]"}, finished...), []string{"w-attic-landing", "w-living-hall", "w-living-stairs"}, "w-living-hall", 175, nil},
		"in the other direction":        {[]string{y, y + ", stated: [3]"}, []string{"w-attic-landing", "w-hall-stairs", "w-living-hall", "w-living-stairs"}, "w-hall-stairs", 145, []string{"r-attic", "r-landing", "r-living"}},
		"of the kind":                   {kind, []string{"w-hall-stairs"}, "w-hall-stairs", 145, nil},
		"of the kind, finished sizes":   {append(finished, kind...), []string{"w-hall-stairs"}, "w-hall-stairs", 115, nil},
		"of the kind and in the chain":  {append([]string{y, y + ", stated: [3]"}, kind...), []string{"w-attic-landing", "w-hall-stairs", "w-living-hall", "w-living-stairs"}, "w-hall-stairs", 145, []string{"r-attic", "r-landing", "r-living"}},
		"the room beside it, not walls": {[]string{x, x + ", stated: [4]"}, []string{"w-attic-landing", "w-hall-stairs", "w-living-hall", "w-living-stairs"}, "", 0, []string{"r-hall", "r-landing", "r-stairs"}},
	} {
		store := house(t)
		apply(t, store, sheet(t, test.change...), false)
		g := derived(t, store)
		for _, w := range g.Walls {
			if strings.Contains(w.ID, "-out-") {
				continue
			}
			is := w.Thickness
			if told := is.Provenance == "assumed"; told != slices.Contains(test.told, w.ID) {
				t.Errorf("%s: %s is %s", name, w.ID, is.Provenance)
			} else if w.ID == test.wall && (is.Mean != test.value || is.Sigma < 20) {
				t.Errorf("%s: %s is %v ± %v, want %v ± 20", name, w.ID, is.Mean, is.Sigma, test.value)
			}
		}
		for _, r := range g.Rooms {
			if told := r.Area.Provenance == "assumed"; told != slices.Contains(test.rooms, r.ID) {
				t.Errorf("%s: %s is %s", name, r.ID, r.Area.Provenance)
			}
		}
	}
}

// What an older revision was told no longer counts when the next one shows it. Once somebody has measured the corners, a
// thickness that was told does not make the wall less certain.
func TestStatedWallThicknessInTheNextRevision(t *testing.T) {
	revision := func(name string, wall int, stated string) []byte {
		return fmt.Appendf(nil, "draft: 1\ndrawing: {number: g, revision: %s, issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [W, A, B, C, D, E], values: [300, 4000, %d, 3000, 300]%s}\n"+
			"  - {axis: y, marks: [S, K, N, O], values: [300, 3000, 300]}\nwalls:\n  - {id: outer, thickness: 300}\n  - {id: inner, thickness: %d}\n"+
			"storeys:\n  - {id: ground, elevation: 0, clear_height: 2500, outline: {box: [W, S, E, O]}, rooms: [{id: a, name: A, box: [A, K, B, N]}, {id: b, name: B, box: [C, K, D, N]}]}\n", name, wall, stated, wall)
	}
	is := func(store *storage.Memory, when string, value, sigma float64, provenance geometry.Provenance) {
		t.Helper()
		g := derived(t, store)
		i := slices.IndexFunc(g.Walls, func(w *geometry.Wall) bool { return w.ID == "w-a-b" })
		if w := g.Walls[i].Thickness; w.Mean != value || w.Sigma != sigma || w.Provenance != provenance {
			t.Errorf("%s: %v ± %v, %s; want %v ± %v, %s", when, w.Mean, w.Sigma, w.Provenance, value, sigma, provenance)
		}
		if a := *room(t, g, "r-a").Area.Value; a != 12 {
			t.Errorf("%s: the room beside it has %v m²", when, a)
		}
	}
	for _, next := range []int{115, 240} {
		store := house(t)
		apply(t, store, revision("a", 240, ", stated: [3]"), false)
		is(store, "told", 240, 20, "assumed")
		apply(t, store, revision("b", next, ""), false)
		is(store, "read off the next revision", float64(next), 10, "plan")
		apply(t, store, revision("c", next, ""), false)
		is(store, "and the one after", float64(next), 10, "plan")
		apply(t, store, revision("d", 175, ", stated: [3]"), false)
		is(store, "told again", 175, 20, "assumed")
	}
	store := house(t)
	apply(t, store, revision("a", 240, ", stated: [3]"), false)
	var rows string
	for n, p := range []struct {
		id   string
		x, y int
	}{{"p-a-2", 4300, 300}, {"p-a-3", 4300, 3300}, {"p-b-1", 4540, 300}, {"p-b-4", 4540, 3300}} {
		rows += fmt.Sprintf(`{"id": "o-m-%d", "source": "survey", "kind": "coordinate", "at": %q, "value": [%d, %d], "sigma": 3}`+"\n", n, p.id, p.x, p.y)
	}
	if err := store.Write(ctx, "observations/measured.jsonl", []byte(rows)); err != nil {
		t.Fatal(err)
	}
	g := derived(t, store)
	i := slices.IndexFunc(g.Walls, func(w *geometry.Wall) bool { return w.ID == "w-a-b" })
	if w := g.Walls[i].Thickness; w.Sigma >= 10 {
		t.Errorf("between measured corners: ± %v", w.Sigma)
	}
}

// What an older revision says about a wall no longer counts either when the next one names the corners otherwise.
func TestStatedWallThicknessWhenTheCornersAreNamedOtherwise(t *testing.T) {
	const box = "box: [A, K, B, N]"
	revision := func(name string, wall int, stated, first string) []byte {
		return []byte(strings.Replace(fmt.Sprintf("draft: 1\ndrawing: {number: g, revision: %s, issued: \"2026-12-24\"}\nchains:\n  - {axis: x, marks: [W, A, B, C, D, E], values: [300, 4000, %d, 3000, 300]%s}\n"+
			"  - {axis: y, marks: [S, K, N, O], values: [300, 3000, 300]}\nwalls:\n  - {id: outer, thickness: 300}\n  - {id: inner, thickness: %d}\n"+
			"storeys:\n  - {id: ground, elevation: 0, clear_height: 2500, outline: {box: [W, S, E, O]}, rooms: [{id: a, name: A, "+box+"}, {id: b, name: B, box: [C, K, D, N]}]}\n", name, wall, stated, wall), box, first, 1))
	}
	for name, corners := range map[string]string{
		"another order":   "corners: [[A, N], [A, K], [B, K], [B, N]]",
		"one corner more": "corners: [[A, K], [A+2000, K], [A+2000, K+500], [B, K+500], [B, N], [A, N]]",
	} {
		store := house(t)
		apply(t, store, revision("a", 240, ", stated: [3]", box), false)
		for _, next := range []string{"b", "c"} {
			apply(t, store, revision(next, 115, "", corners), false)
			b, err := building.Load(ctx, store, building.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			g, err := geometry.Derive(ctx, b, geometry.Options{})
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(g.Geometry.Walls, func(w *geometry.Wall) bool { return w.ID == "w-a-b" })
			if w := g.Geometry.Walls[i].Thickness; w.Mean != 115 || w.Sigma != 10 || w.Provenance != "plan" {
				t.Errorf("%s, revision %s: %+v", name, next, w)
			}
			for _, s := range g.Report.Skipped {
				t.Errorf("%s, revision %s: %s %v", name, next, s.Rule, s.Objects)
			}
		}
	}
}

// Every value that depends on a stated one is told, also over another chain, and its neighbours are not.
func TestWhatDependsOnStatedValues(t *testing.T) {
	const windows = "[300, 1500, 1200, 3500, 1275]"
	for name, test := range map[string]struct {
		change     []string
		told, plan []string
	}{
		"width of an opening": {[]string{windows, windows + ", stated: [2]"},
			[]string{"coordinate p-garden-j2"}, []string{"coordinate p-living-1", "coordinate p-ground-x1", "coordinate p-stair-window-j1"}},
		"distance of an opening from the corner, by a mark of another chain": {[]string{"[W, F1, F2, null, null, E], values: [300, 1500, 1200, 3500, 1275]", "[F1, F2, B], values: [1200, 1300], stated: [2]"},
			[]string{"coordinate p-garden-j1"}, []string{"coordinate p-living-1", "coordinate p-hall-1"}},
		"both ends behind the same stated value": {[]string{"[300, 4000, 175, 3000, 300], total: 7775", "[300, 4000, 175, 3000, 300], total: 7775, stated: [1]"},
			[]string{"coordinate p-ground-x1"}, []string{"coordinate p-living-1", "coordinate p-hall-1", "coordinate p-stair-window-j1"}},
		"clear height of one room": {[]string{`name: "Hall",`, `name: "Hall", clear_height: 2500, stated: [clear_height],`},
			[]string{"clear_height p-hall-1"}, []string{"clear_height p-living-1", "clear_height p-stairs-1"}},
		"height of an opening": {[]string{"height: 2300, sill: 180}", "height: 2300, sill: 180, stated: [height]}"},
			[]string{"dimension op-garden height"}, []string{"dimension op-garden sill_height", "dimension op-hall-door height"}},
	} {
		store := house(t)
		apply(t, store, sheet(t, test.change...), false)
		b, err := building.Load(ctx, store, building.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		source := map[string]string{}
		for _, o := range b.Rows() {
			source[strings.TrimSpace(string(o.Kind)+" "+o.At+o.Target.ID+" "+o.Param)] = o.Source
		}
		for want, keys := range map[string][]string{"statement": test.told, "plan": test.plan} {
			for _, key := range keys {
				if source[key] != want {
					t.Errorf("%s: %s has %q, want %q", name, key, source[key], want)
				}
			}
		}
	}
}

// The only drawing of a building also places its origin. Entered again it is the same file, however often.
func TestReplacedDrawingKeepsTheOrigin(t *testing.T) {
	store := house(t)
	apply(t, store, sheet(t), false)
	want := content(t, store)
	for range 2 {
		apply(t, store, sheet(t), true)
		if !maps.Equal(content(t, store), want) {
			t.Fatal("the same sheet gives another building")
		}
	}
}
