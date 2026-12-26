// Package houses gives tests the example buildings and changed copies of them.
package houses

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
)

// Examples are the buildings in examples/.
var Examples = []string{"detached-house", "terraced-house", "office"}

// Root is the directory of the repository.
func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// House is a copy of a building in memory.
type House struct {
	*storage.Memory
	t testing.TB
	n int
}

// Example returns a copy of an example without its derived files.
func Example(t testing.TB, name string) *House {
	t.Helper()
	return Open(t, filepath.Join(Root(), "examples", name))
}

// Open copies a building directory without its derived files.
func Open(t testing.TB, dir string) *House {
	t.Helper()
	return &House{Memory: storage.NewMemory(read(t, dir)), t: t}
}

func read(t testing.TB, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(name, building.DerivedDir) {
			return err
		}
		files[name], err = os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("no building in %s: %v", dir, err)
	}
	return files
}

// Text returns a file.
func (h *House) Text(name string) string {
	h.t.Helper()
	data, err := building.ReadFile(context.Background(), h, name, 1<<30)
	if err != nil {
		h.t.Fatal(err)
	}
	return string(data)
}

// Edit replaces every occurrence of a text, which has to exist.
func (h *House) Edit(name, old, changed string) {
	h.t.Helper()
	text := h.Text(name)
	if !strings.Contains(text, old) {
		h.t.Fatalf("%s does not contain %q", name, old)
	}
	if err := h.Write(context.Background(), name, []byte(strings.ReplaceAll(text, old, changed))); err != nil {
		h.t.Fatal(err)
	}
}

// DropLines removes all lines that contain a text.
func (h *House) DropLines(name, part string) {
	h.t.Helper()
	lines := strings.Split(h.Text(name), "\n")
	kept := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.Contains(l, part) })
	if len(kept) == len(lines) {
		h.t.Fatalf("%s has no line with %q", name, part)
	}
	if err := h.Write(context.Background(), name, []byte(strings.Join(kept, "\n"))); err != nil {
		h.t.Fatal(err)
	}
}

// WithoutHeight is an example of which nobody has measured how high one storey lies; everything on it is measured.
func WithoutHeight(t testing.TB, name, storey string) *House {
	t.Helper()
	h := Example(t, name)
	survey := map[string]string{"terraced-house": "observations/2026-01-10-a.jsonl"}[name]
	if survey == "" {
		survey = "observations/plan.jsonl"
	}
	h.DropLines(survey, `"to": "`+storey+`"`)
	if name == "terraced-house" && storey == "s-upper" { // the attic was measured from there
		h.DropLines(survey, `"from": "s-upper", "to": "s-attic"`)
		h.Add(Row{"kind": "level_transfer", "from": "s-ground", "to": "s-attic", "value": 5297})
	}
	return h
}

// Row is an observation; id, source (survey) and sigma (3) are added when they are missing.
type Row map[string]any

// Add appends observations with the ids o-test-1, o-test-2, …
func (h *House) Add(rows ...Row) {
	h.t.Helper()
	for _, row := range rows {
		h.n++
		full := Row{"id": fmt.Sprintf("o-test-%d", h.n), "source": "survey", "sigma": 3}
		for k, v := range row {
			full[k] = v
		}
		line, err := json.Marshal(full)
		if err != nil {
			h.t.Fatal(err)
		}
		if err := h.Append(context.Background(), "observations/test.jsonl", append(line, '\n')); err != nil {
			h.t.Fatal(err)
		}
	}
}

// Derive loads and derives the present state. The result is shared, see the function Derive.
func (h *House) Derive() (*building.Building, *geometry.Result) {
	h.t.Helper()
	return Derive(h.t, h)
}

// By finds an object by its id.
func By[T any](t testing.TB, items []T, id func(T) string, want string) T {
	t.Helper()
	i := slices.IndexFunc(items, func(x T) bool { return id(x) == want })
	if i < 0 {
		t.Fatalf("%s does not exist", want)
	}
	return items[i]
}

// Slope is the terraced house on an invented plot that rises to the back: a driveway that falls to the street, a garden
// on two levels with a wall between them, and a bank behind it.
func Slope(t testing.TB) *House {
	t.Helper()
	h := Example(t, "terraced-house")
	for name, data := range read(t, filepath.Join(Root(), "internal", "houses", "testdata", "slope")) {
		if err := h.Write(context.Background(), name, data); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// TwoParts is a storey with a measured room of which only rough coordinates tell where it lies in the plan, and beside
// it another room and the outside corners, which are only known in that plan. Nothing measured joins the two.
func TwoParts(t testing.TB) *House {
	t.Helper()
	return Open(t, filepath.Join(Root(), "internal", "houses", "testdata", "two-parts"))
}

// RaftersBelowPanels is a geometry with the roof, panels and rafters of a case in geometry/testdata/rafters-below-panels.json
// in the place of its own, and the id of the field of panels the case is about.
func RaftersBelowPanels(t testing.TB, g *geometry.Geometry, name string) (*geometry.Geometry, string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(Root(), "geometry", "testdata", "rafters-below-panels.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string
		Field    string
		Geometry geometry.Geometry
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Name == name {
			changed := *g
			changed.Roofs, changed.Solar, changed.Elements = c.Geometry.Roofs, c.Geometry.Solar, c.Geometry.Elements
			return &changed, c.Field
		}
	}
	t.Fatalf("no case %q", name)
	return nil, ""
}

// TwoWings is an invented house with a side wing, a gable, a dormer and a garage: 42 planned solar panels in 8 fields on 8
// sides of its roofs. A yield is entered for three of them. The main roof runs into that of the wing, which is steeper, with
// valleys on both sides. It has rafters on its south side, shortened at the valley, and all measures of
// its layers, with battens inside the rafters too; of the side wing only the thickness of the battens is there, as an
// assumption, and the other roofs have no layers.
func TwoWings(t testing.TB) *House {
	t.Helper()
	return Open(t, filepath.Join(Root(), "internal", "houses", "testdata", "two-wings"))
}
