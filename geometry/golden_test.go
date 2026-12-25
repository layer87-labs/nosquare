package geometry_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/schema"
)

var update = flag.Bool("update", false, "write the derived files of the examples and test buildings")

// buildings are the examples and, in testdata, small invented ones for single cases.
func buildings(t *testing.T) []string {
	t.Helper()
	small, err := filepath.Glob(filepath.Join("testdata", "*", "nosquare.yaml"))
	if err != nil || len(small) == 0 {
		t.Fatal("no test buildings", err)
	}
	var dirs []string
	for _, name := range houses.Examples {
		dirs = append(dirs, filepath.Join(houses.Root(), "examples", name))
	}
	for _, file := range small {
		dirs = append(dirs, filepath.Dir(file))
	}
	return dirs
}

// The committed files are what every version, processor and run has to produce, byte by byte. The first ones were
// compared with the first implementation: docs/architecture.md has the deviations.
func TestDerivedFilesAreReproducedByteByByte(t *testing.T) {
	for _, dir := range buildings(t) {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()
			if testing.Short() && filepath.Base(dir) == "office" {
				t.Skip("large")
			}
			_, r := houses.Fresh(t, houses.Open(t, dir))
			for name, content := range map[string]any{"geometry.json": r.Geometry, "report.json": r.Report} {
				got, err := canon.JSON(content)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, "derived", name)
				if *update {
					if err := os.WriteFile(path, got, 0o644); err != nil {
						t.Fatal(err)
					}
					continue
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if line, a, b := firstDifference(string(got), string(want)); line > 0 {
					t.Errorf("%s:%d\ngot  %.300s\nwant %.300s", path, line, a, b)
				}
			}
		})
	}
}

func firstDifference(got, want string) (line int, a, b string) {
	if got == want {
		return 0, "", ""
	}
	x, y := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return i + 1, x[i], y[i]
		}
	}
	return min(len(x), len(y)), "end of file", "end of file"
}

func TestGeometryFollowsItsSchema(t *testing.T) {
	for _, dir := range buildings(t) {
		if strings.HasSuffix(dir, "office") {
			continue // nothing in it that the houses do not have, and large
		}
		data, err := os.ReadFile(filepath.Join(dir, "derived", "geometry.json"))
		if err != nil {
			t.Fatal(err)
		}
		node, err := canon.ParseJSON(data, dir)
		if err != nil {
			t.Fatal(err)
		}
		if problems := schema.Check(schema.Geometry, "", node, filepath.Base(dir)); len(problems) > 0 {
			t.Error(problems)
		}
	}
}

func TestOneBuildingCanBeDerivedAtTheSameTime(t *testing.T) {
	h := houses.Open(t, filepath.Join("testdata", "steel-ring-lintel"))
	b, _ := h.Derive()
	results := make([]string, 4)
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() {
			r, err := derive(t.Context(), b)
			if err != nil {
				t.Error(err)
				return
			}
			data, err := canon.JSON(r.Geometry)
			if err != nil {
				t.Error(err)
			}
			results[i] = string(data)
		})
	}
	group.Wait()
	for _, text := range results[1:] {
		if text != results[0] {
			t.Error("results differ")
		}
	}
}
