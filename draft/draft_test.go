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
