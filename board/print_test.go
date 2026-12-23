package board

import (
	"bytes"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
)

func detached(t *testing.T, lang string) *View {
	t.Helper()
	root := os.DirFS("../examples/detached-house")
	files := map[string][]byte{}
	err := fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files[path], err = fs.ReadFile(root, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	g, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return Of(b, g, lang)
}

// Nothing on the sheet lies on something else or runs out of its place, in both languages and both directions.
func TestSheetLayout(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		for _, landscape := range []bool{false, true} {
			v := detached(t, lang)
			doc, err := v.document(Print{Landscape: landscape})
			if err != nil {
				t.Fatal(err)
			}
			if clashes := doc.Clashes(); len(clashes) > 0 {
				t.Errorf("%s, landscape %v: %s", lang, landscape, strings.Join(clashes, "\n"))
			}
			// three boxes, the big one on two pages
			if n := doc.Pages(); n < 4 || n > 5 {
				t.Errorf("%s, landscape %v: %d pages", lang, landscape, n)
			}
			var content bytes.Buffer
			if err := doc.Write(&content); err != nil {
				t.Fatal(err)
			}
		}
	}
	v := detached(t, "en")
	if _, err := v.document(Print{Boards: []string{"n-nothing"}}); err == nil {
		t.Error("a sheet of no box")
	}
}

func TestRating(t *testing.T) {
	for want, d := range map[string]building.Device{
		"B16":            {Characteristic: "B", Rating: 16, Poles: 1},
		"C16 3p":         {Characteristic: "C", Rating: 16, Poles: 3},
		"40 A 30 mA 3+N": {Rating: 40, Residual: 30, Poles: 3, Neutral: true},
		"10000 A":        {Rating: 10000},
	} {
		if got := Rating(&d); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
