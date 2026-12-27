package building_test

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/storage"
)

func example(t testing.TB, name string) *storage.Memory {
	t.Helper()
	root := filepath.Join("..", "examples", name)
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return storage.NewMemory(files)
}

func read(t testing.TB, store building.Store, name string) string {
	t.Helper()
	data, err := building.ReadFile(t.Context(), store, name, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func edit(t testing.TB, store building.Store, name, old, changed string) {
	t.Helper()
	text := read(t, store, name)
	if !strings.Contains(text, old) {
		t.Fatalf("%s does not contain %q", name, old)
	}
	if err := store.Write(t.Context(), name, []byte(strings.Replace(text, old, changed, 1))); err != nil {
		t.Fatal(err)
	}
}

func load(t testing.TB, store building.Reader) *building.Building {
	t.Helper()
	b, err := building.Load(t.Context(), store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLoadExamples(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house", "office"} {
		b := load(t, example(t, name))
		var stored struct {
			InputHash string `json:"input_hash"`
		}
		node, err := canon.ParseJSON([]byte(read(t, example(t, name), "derived/geometry.json")), name)
		if err != nil {
			t.Fatal(err)
		}
		if err := node.Decode(&stored); err != nil {
			t.Fatal(err)
		}
		if got := b.InputHash(); got != stored.InputHash {
			t.Errorf("%s: input hash %s, stored is %s", name, got, stored.InputHash)
		}
	}
}

func TestRefused(t *testing.T) {
	const ground, water, rain, row = "model/storeys/ground.yaml", "model/systems/cold-water.yaml", "model/systems/rain-water.yaml", "observations/test.jsonl"
	for _, test := range []struct{ name, file, old, changed, want string }{
		{"schema error names file, path and object", ground, `name: "Kitchen"`, "name: 7",
			"E_SCHEMA model/storeys/ground.yaml: /rooms/1/name (r-kitchen)"},
		{"unknown key", ground, `name: "Kitchen"`, "name: \"Kitchen\"\n    heigth: 2500",
			"E_SCHEMA model/storeys/ground.yaml: /rooms/1 (r-kitchen)"},
		{"broken reference", water, `to: "n-kitchen-sink/in"`, `to: "n-kitchen-zink/in"`,
			"E_REF model/systems/cold-water.yaml (g-cold-water-14) to: n-kitchen-zink does not exist"},
		{"missing port", water, `to: "n-kitchen-sink/in"`, `to: "n-kitchen-sink/inlet"`,
			"n-kitchen-sink has no port inlet"},
		{"duplicate id", "model/storeys/upper.yaml", `id: "r-bath"`, `id: "r-kitchen"`,
			"E_DUPLICATE_ID model/storeys/upper.yaml: r-kitchen is already used in model/storeys/ground.yaml"},
		{"other schema version", "nosquare.yaml", "schema: 1", "schema: 2", "E_VERSION"},
		{"repeated key", ground, `name: "Kitchen"`, "name: \"Kitchen\"\n    name: \"Kitchen\"", "E_PARSE model/storeys/ground.yaml:"},
		{"not a number", "nosquare.yaml", "sigma: 3", "sigma: .nan", "E_SCHEMA nosquare.yaml:"},
		{"a gutter across the roof", rain, `edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1"`, `edge: ["p-roof-1", "p-roof-3"]}, anchor: "p-roof-1"`,
			"(n-gutter-south-end): e-roof has no plane with the edge p-roof-1 and p-roof-3"},
		{"a gutter measured from elsewhere", rain, `edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-1"`, `edge: ["p-roof-1", "p-roof-2"]}, anchor: "p-roof-4"`,
			"anchor p-roof-4 is not an end of the host edge"},
		{"a socket below the eaves", "model/systems/circuit-living.yaml", `anchor: "p-living-2"}`, `anchor: "p-living-2", from: "eaves"}`,
			"only at the edge of a roof heights count from the eaves"},
		{"an object that looks at itself", "model/plot.yaml", "elements:\n", "elements:\n  - {id: \"e-bench\", type: \"core:bench\", object: \"bench\", at: \"p-stone-1\", towards: \"p-stone-1\"}\n",
			"(e-bench): the front of an object looks to another point"},
		{"a tree next door that is called a building", "model/elements/around.yaml", `outline: [[-4500, 4520], [-4500, -5480], [-13500, -5480], [-13500, 4520]]`, `at: [4000, -6000], crown: 8000`,
			"(e-next-door): a building next door has an outline and nothing of a tree"},
		{"a building next door with the place of a tree", "model/elements/around.yaml", `outline: [`, `at: [4000, -6000], outline: [`,
			"(e-next-door): a building next door has an outline and nothing of a tree"},
		{"a tree next door with an outline", "model/elements/around.yaml", `"core:neighbour"`, `"site:tree"`,
			"(e-next-door): a tree next door is a site:tree with at and crown"},
		{"a wall with rafters", "model/building.yaml", `function: "structure"`, `between: "air", function: "structure"`,
			"has a layer of two materials; that is only for roofs"},
		{"something between that is not between anything", "model/building.yaml", `function: "insulation"`, `between: "air", function: "insulation"`,
			"only rafters, battens and counter battens have something between them"},
		{"a roof of unknown layers", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    build_up: \"b-none\"",
			"b-none does not exist"},
		{"a thickness of a roof layer that is not there", row, "", `{"id":"o-test-1","kind":"dimension","target":"e-roof/tiles","param":"thickness","value":50,"source":"survey","sigma":3}`,
			"e-roof has no layer tiles"},
		{"layers of something without planes", "model/elements/furniture.yaml", "elements:\n", "elements:\n  - {id: \"e-bench\", type: \"core:bench\", corners: \"inside\"}\n",
			"(e-bench): only a roof with planes has layers and corners"},
		{"eaves of something without planes", "model/elements/furniture.yaml", "elements:\n", "elements:\n  - {id: \"e-bench\", type: \"core:bench\", eaves_cut: \"plumb\"}\n",
			"(e-bench): only a roof with planes has eaves"},
		{"eaves cut in a way that is not known", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    eaves_cut: \"round\"",
			"E_SCHEMA model/elements/roof.yaml"},
		{"eaves across the roof", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    eaves: [{edge: [\"p-roof-1\", \"p-roof-3\"], cut: \"plumb\"}]",
			"p-roof-1 and p-roof-3 do not follow each other around a plane of the roof"},
		{"eaves at the ridge", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    eaves: [{edge: [\"p-roof-3\", \"p-roof-4\"], cut: \"plumb\"}]",
			"two planes of the roof meet between p-roof-3 and p-roof-4"},
		{"the same eaves twice", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    eaves: [{edge: [\"p-roof-1\", \"p-roof-2\"], cut: \"plumb\"}, {edge: [\"p-roof-2\", \"p-roof-1\"], cut: \"level\"}]",
			"the eaves between p-roof-2 and p-roof-1 is there twice"},
		{"trim of something without planes", "model/elements/furniture.yaml", "elements:\n", "elements:\n  - {id: \"e-bench\", type: \"core:bench\", trim: {front: \"wood\"}}\n",
			"(e-bench): only a roof with planes has a covering and trim"},
		{"trim that is not known", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    trim: {front: \"gold\"}",
			"E_SCHEMA model/elements/roof.yaml"},
		{"trim across the roof", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    trims: [{edge: [\"p-roof-1\", \"p-roof-3\"], front: \"wood\"}]",
			"p-roof-1 and p-roof-3 do not follow each other around a plane of the roof"},
		{"the same trim twice", "model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    trims: [{edge: [\"p-roof-1\", \"p-roof-2\"], front: \"wood\"}, {edge: [\"p-roof-2\", \"p-roof-1\"], front: \"metal\"}]",
			"between p-roof-2 and p-roof-1 is there twice"},
		{"three ends of a rafter", "model/elements/structure.yaml", `ends: ["square", "plumb"]`, `ends: ["square", "plumb", "plumb"]`,
			"E_SCHEMA model/elements/structure.yaml"},
		{"thickness without reference surface", row, "", `{"id":"o-test-1","kind":"thickness","wall":"w-study-hall","at":"op-study-door","value":145,"source":"survey","sigma":3}`,
			"E_SCHEMA observations/test.jsonl:1: / (o-test-1)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := example(t, "detached-house")
			if test.old == "" {
				if err := store.Write(t.Context(), test.file, []byte(test.changed+"\n")); err != nil {
					t.Fatal(err)
				}
			} else {
				edit(t, store, test.file, test.old, test.changed)
			}
			_, err := building.Load(t.Context(), store, building.Limits{})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func rows(t *testing.T, text string) []*canon.Node {
	t.Helper()
	nodes, _, err := canon.ParseJSONL([]byte(text), "test")
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

func TestAdd(t *testing.T) {
	store := example(t, "detached-house")
	b := load(t, store)
	added, err := b.Add(t.Context(), store, "2026-12-23-a", rows(t,
		`{"kind":"distance","from":"p-ground-x1","to":"p-ground-x2","value":10000,"instrument":"laser"}`+"\n"+
			`{"kind":"note","note":"rain"}`), building.AddOptions{By: "tester", Time: "2026-12-23T10:00:00+00:00"})
	if err == nil && len(added) == 2 {
		got := read(t, store, "observations/2026-12-23-a.jsonl")
		for _, want := range []string{`{"id": "o-2026-12-23-a-001", "kind": "distance"`, `"by": "tester"`, `"sigma": 3`, `"o-2026-12-23-a-002"`} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %s in\n%s", want, got)
			}
		}
	} else {
		t.Fatalf("%d rows, %v", len(added), err)
	}
	b = load(t, store)
	if added, err = b.Add(t.Context(), store, "2026-12-23-a", rows(t, `{"kind":"note","note":"sun"}`), building.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := added[0].Get("id").Text; got != "o-2026-12-23-a-003" {
		t.Errorf("numbering does not continue: %s", got)
	}
}

func TestAddIsAllOrNothing(t *testing.T) {
	expect := func(string, string) (float64, bool) { return 4000, true }
	good := `{"kind":"distance","from":"p-ground-x1","to":"p-ground-x2","value":4010,"sigma":3}` + "\n"
	for name, test := range map[string]struct {
		session, row string
		confirmed    bool
		want         fault.Code
	}{
		"unknown point":        {"a", good + `{"kind":"distance","from":"p-ground-x1","to":"p-nowhere","value":4010,"sigma":3}`, false, fault.Ref},
		"wrong digit":          {"a", good + `{"kind":"distance","from":"p-ground-x1","to":"p-ground-x2","value":1400,"sigma":3}`, false, fault.Expectation},
		"confirmed":            {"a", good + `{"kind":"distance","from":"p-ground-x1","to":"p-ground-x2","value":1400,"sigma":3}`, true, ""},
		"session leaves tree":  {"../a", good, false, fault.Schema},
		"supersedes something": {"a", good + `{"kind":"note","note":"x","supersedes":"o-none-1"}`, false, fault.Ref},
	} {
		t.Run(name, func(t *testing.T) {
			store := example(t, "detached-house")
			before, _ := store.List(t.Context(), ".")
			_, err := load(t, store).Add(t.Context(), store, test.session, rows(t, test.row),
				building.AddOptions{Expect: expect, Confirmed: test.confirmed})
			if got := fault.CodeOf(err); got != test.want {
				t.Fatalf("got %q (%v), want %q", got, err, test.want)
			}
			after, _ := store.List(t.Context(), ".")
			if test.want != "" && !slices.Equal(before, after) {
				t.Error("something was written")
			}
		})
	}
}

func TestCreate(t *testing.T) {
	store := storage.NewMemory(nil)
	if _, err := building.Create(t.Context(), store, `A "quoted" name`, "de"); err != nil {
		t.Fatal(err)
	}
	if b := load(t, store); b.Info.Name == nil || *b.Info.Name != `A "quoted" name` {
		t.Errorf("name is %v", b.Info.Name)
	}
	other := storage.NewMemory(nil)
	if _, err := building.Create(t.Context(), other, "another", "de"); err != nil {
		t.Fatal(err)
	}
	if one, two := load(t, store).Info.ID, load(t, other).Info.ID; one == two || len(one) != len("bldg-0123456789ab") {
		t.Errorf("ids %s and %s: measuring sheets could not be told apart", one, two)
	}
	if _, err := building.Create(t.Context(), store, "again", "de"); fault.CodeOf(err) != fault.Exists {
		t.Errorf("a second init: %v", err)
	}
}

func TestLoadStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := building.Load(ctx, example(t, "office"), building.Limits{}); err == nil {
		t.Error("loaded with a cancelled context")
	}
}

func FuzzLoad(f *testing.F) {
	store := example(f, "detached-house")
	names, err := store.List(f.Context(), ".")
	if err != nil {
		f.Fatal(err)
	}
	files := map[string][]byte{}
	for _, name := range names {
		if !strings.HasPrefix(name, "derived/") {
			files[name] = []byte(read(f, store, name))
		}
	}
	for _, name := range []string{"model/storeys/ground.yaml", "model/systems/cold-water.yaml", "findings.yaml", "nosquare.yaml"} {
		f.Add(name, files[name])
	}
	f.Add("model/fittings.yaml", []byte(`fittings: [{id: "fit-a", type: "elec:socket", room: "r-kitchen", count: 3, gangs: 2}]`))
	f.Add("todo.yaml", []byte(`entries: [{id: "td-1", kind: "job", text: "x", state: "open", place: "r-kitchen"}]`))
	f.Add("observations/x.jsonl", files["observations/plan.jsonl"][:2000])
	f.Fuzz(func(t *testing.T, name string, data []byte) {
		changed := map[string][]byte{}
		for k, v := range files {
			changed[k] = v
		}
		changed[name] = bytes.Clone(data)
		b, err := building.Load(t.Context(), storage.NewMemory(changed), building.Limits{})
		if err == nil {
			b.InputHash()
		}
	})
}

// small is a house of one room, so that the fuzzer gets through many files a second.
func small(t testing.TB) map[string][]byte {
	t.Helper()
	store := storage.NewMemory(nil)
	if _, err := building.Create(t.Context(), store, "Hut", "en"); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(t.Context(), "model/storeys/ground.yaml", []byte(`storey: {id: "s-ground", outline: []}
points:
  - {id: "p-a", kind: "corner"}
  - {id: "p-b", kind: "corner"}
  - {id: "p-c", kind: "corner"}
rooms:
  - {id: "r-kitchen", name: "Kitchen", type: "core:room", lod: 2, boundary: ["p-a", "p-b", "p-c"], floor: {surface: "level"}, ceiling: {surface: "level"}}
walls: []
openings: []
`)); err != nil {
		t.Fatal(err)
	}
	load(t, store)
	names, err := store.List(t.Context(), ".")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, name := range names {
		files[name] = []byte(read(t, store, name))
	}
	return files
}

// Whatever model/fittings.yaml holds is refused or loads; what loads can be written and loads again.
func FuzzFittings(f *testing.F) {
	f.Add([]byte(`fittings: [{id: "fit-a", type: "elec:socket", room: "r-kitchen", count: 3, gangs: 2}]`))
	f.Add([]byte("fittings:\n  - {id: fit-a, type: \"x:y\", room: r-kitchen, count: 1, props: {a.b: [1, {c: null}]}, note: \"=1\"}\n"))
	files := small(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		changed := maps.Clone(files)
		changed["model/fittings.yaml"] = bytes.Clone(data)
		memory := storage.NewMemory(changed)
		b, err := building.Load(t.Context(), memory, building.Limits{})
		if err != nil {
			return
		}
		if _, err := b.SetFittings(t.Context(), memory, nil); err != nil {
			t.Fatalf("%q loads but cannot be written: %v", data, err)
		}
		after, err := building.Load(t.Context(), memory, building.Limits{})
		if err != nil || len(after.Fittings) != len(b.Fittings) {
			t.Fatalf("%q: written it is %v", data, err)
		}
	})
}

// A kind of file that has no entry in the definition is refused at once. Otherwise it would work on the command line
// and get lost in every archive.
func TestOnlyFilesOfABuildingAreRead(t *testing.T) {
	for name, want := range map[string]bool{
		"nosquare.yaml": true, "findings.yaml": true, "todo.yaml": true, "model/fittings.yaml": true, "types/a/b/own.yaml": true, "sheets/latest": true,
		"model/new.yaml": false, "new.yaml": false, "model/storeys/a/b.yaml": false, "evidence/photo.jpg": false, "derived/geometry.json": false,
	} {
		if got := building.IsFile(name); got != want {
			t.Errorf("IsFile(%q) is %v", name, got)
		}
	}
	store := storage.NewMemory(map[string][]byte{"model/new.yaml": []byte("a: 1\n"), "derived/geometry.json": []byte("{}")})
	if _, err := building.ReadFile(t.Context(), store, "model/new.yaml", 100); err == nil {
		t.Error("a file that archives do not know was read")
	}
	if _, err := building.ReadFile(t.Context(), store, "derived/geometry.json", 100); err != nil {
		t.Error(err)
	}
}

// Whatever todo.yaml holds is refused or loads; what loads can be written and loads again.
func FuzzEntries(f *testing.F) {
	f.Add([]byte(`entries: [{id: "td-1", kind: "job", text: "x", state: "open", place: "r-kitchen", reopened: true}]`))
	f.Add([]byte("entries:\n  - {id: td-7, kind: question, text: \"=1\\n2\", state: cleared, place: r-gone, answered: \"2026-13-40\"}\n"))
	files := small(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		changed := maps.Clone(files)
		changed["todo.yaml"] = bytes.Clone(data)
		memory := storage.NewMemory(changed)
		b, err := building.Load(t.Context(), memory, building.Limits{})
		if err != nil {
			return
		}
		// one more entry writes all of them again
		if _, err := b.SetEntry(t.Context(), memory, building.Entry{Kind: "job", Text: "x"}); err != nil {
			return // full, or the numbers are used up
		}
		after, err := building.Load(t.Context(), memory, building.Limits{})
		if err != nil || len(after.Entries) != len(b.Entries)+1 {
			t.Fatalf("%q: written it is %v", data, err)
		}
	})
}

// A height of thousands of kilometres is a slip of the hand, and drawings of it would take minutes.
func TestAnAbsurdHeightIsRefused(t *testing.T) {
	for _, c := range []struct {
		row string
		ok  bool
	}{
		{`"kind": "level_transfer", "from": "s-ground", "to": "p-ground-x1", "value": 9e15`, false},
		{`"kind": "level_transfer", "from": "s-ground", "to": "p-ground-x1", "value": -1000001`, false},
		{`"kind": "level_transfer", "from": "s-ground", "to": "p-ground-x1", "value": -400`, true},
		{`"kind": "dimension", "target": "bldg-terraced-house", "param": "ground", "value": 9e15`, false},
	} {
		house := example(t, "terraced-house")
		if err := house.Append(t.Context(), "observations/test.jsonl", []byte(`{"id": "o-test-1", "sigma": 5, "source": "survey", `+c.row+"}\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := building.Load(t.Context(), house, building.Limits{}); (err == nil) != c.ok || err != nil && !strings.Contains(err.Error(), "at most 1 km") {
			t.Errorf("%s: %v", c.row, err)
		}
	}
}

func TestLayersOfARoofThatCannotBe(t *testing.T) {
	for _, test := range []struct{ name, layer, target, want string }{
		{"a layer named like a plane", "yard", "", "a layer of b-roof has the same id as the plane yard"},
		{"a layer thinner than nothing", "tiles", "b-roof/tiles", "b-roof/tiles cannot be thinner than nothing"},
		{"thinner than nothing in this roof", "tiles", "e-roof/tiles", "e-roof/tiles cannot be thinner than nothing"},
		{"a whole side thinner than nothing", "tiles", "e-roof/yard", "e-roof/yard cannot be thinner than nothing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := example(t, "terraced-house")
			edit(t, store, "model/building.yaml", `{id: "tiles"`, `{id: "`+test.layer+`"`)
			if test.target != "" {
				row := `{"id":"o-test-1","kind":"dimension","target":"` + test.target + `","param":"thickness","value":-5,"source":"survey","sigma":3}`
				if err := store.Write(t.Context(), "observations/test.jsonl", []byte(row+"\n")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := building.Load(t.Context(), store, building.Limits{}); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got  %v\nwant %s", err, test.want)
			}
		})
	}
}

func TestRoofWithTooManyLayers(t *testing.T) {
	store := example(t, "terraced-house")
	more := ""
	for i := range 44 { // seven are there
		more += "      - {id: \"more_" + strconv.Itoa(i) + "\", function: \"insulation\", material: \"wood fibre\"}\n"
	}
	edit(t, store, "model/building.yaml", `      - {id: "tiles"`, more+`      - {id: "tiles"`)
	if _, err := building.Load(t.Context(), store, building.Limits{}); err == nil || !strings.Contains(err.Error(), "b-roof has 51 layers, a roof has at most 50") {
		t.Error(err)
	}
}

func TestNegativeThicknessOfARoof(t *testing.T) {
	const wrong = `{"id":"o-test-1","kind":"dimension","target":"e-roof","param":"thickness","value":-250,"source":"survey","sigma":3}` + "\n"
	const right = `{"id":"o-test-2","kind":"dimension","target":"e-roof","param":"thickness","value":250,"source":"survey","sigma":3,"supersedes":"o-test-1"}` + "\n"
	store := example(t, "terraced-house")
	edit(t, store, "model/elements/roof.yaml", "    build_up: \"b-roof\"\n", "")
	edit(t, store, "model/elements/roof.yaml", `{id: "yard", `, `{id: "yard", build_up: "b-roof", `) // only one plane has layers
	for rows, want := range map[string]string{wrong: "e-roof cannot be thinner than nothing", wrong + right: ""} {
		if err := store.Write(t.Context(), "observations/test.jsonl", []byte(rows)); err != nil {
			t.Fatal(err)
		}
		_, err := building.Load(t.Context(), store, building.Limits{})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
