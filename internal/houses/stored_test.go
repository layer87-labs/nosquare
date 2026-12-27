package houses_test

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/houses/estate"
	"github.com/layer87-labs/nosquare/quantity"
	"github.com/layer87-labs/nosquare/storage"
)

// What a released version has stored opens with this one. The archives in testdata/stored hold invented houses as the
// released program of that version accepted them, with every type it knew, and in derived/shown.json the ids it showed.
// They never change. After a release, -store adds one, see docs/testing.md. Those with heat in their name hold what people
// had said about the heat of a house.
func TestBuildingsOfReleasedVersionsOpen(t *testing.T) {
	archives, err := filepath.Glob("testdata/stored/*.zip")
	if err != nil || len(archives) < 6 {
		t.Fatalf("%d archives, %v", len(archives), err)
	}
	warm := 0
	seen := map[string]bool{} // houses that did not change between two versions are looked at once
	for _, path := range archives {
		for name, files := range stored(t, path) {
			if text := fmt.Sprintf("%s %s", name, files); seen[text] {
				continue
			} else {
				seen[text] = true
			}
			if files["model/heat.yaml"] != nil {
				warm++
			}
			t.Run(strings.TrimSuffix(filepath.Base(path), ".zip")+"/"+name, func(t *testing.T) {
				t.Parallel()
				opens(t, files)
			})
		}
	}
	if warm < 2 {
		t.Errorf("%d houses with entries about heat", warm)
	}
}

// estimates looks at the heat loss, when something was entered for it.
func estimates(t *testing.T, b *building.Building, g *geometry.Geometry) {
	t.Helper()
	if b.Heat == nil {
		return
	}
	e, err := heat.Skin(t.Context(), b, g, "en")
	if err != nil {
		t.Fatalf("no estimate of the heat loss: %v", err)
	}
	if len(e.Parts) == 0 || e.Total.Area == 0 || len(e.Gone) > 0 || e.Plan == nil || len(b.Heat.Measures) < 3 || len(b.Heat.Values) < 3 {
		t.Errorf("%d parts, %v m², gone %v, plan %v", len(e.Parts), e.Total.Area, e.Gone, e.Plan)
	}
	for _, x := range e.Gaps {
		if x.Why == "lost" {
			t.Error(x.Text)
		}
	}
}

var store = flag.String("store", "", "write testdata/stored/VERSION.zip with houses as this program accepts them; only in the checkout of that release")

// TestStoreAVersion writes the archive of a release, and nothing without -store.
func TestStoreAVersion(t *testing.T) {
	if *store == "" {
		t.Skip("only with -store")
	}
	if nosquare.Version != *store {
		t.Fatalf("this is %s, not %s", nosquare.Version, *store)
	}
	all := map[string]map[string][]byte{}
	for name, h := range map[string]*houses.House{"detached-house": houses.Example(t, "detached-house"), "terraced-house": houses.Example(t, "terraced-house"),
		"slope": houses.Slope(t), "two-parts": houses.TwoParts(t), "invented-8": houses.Invent(8).Build(t), "invented-11": houses.Invent(11).Build(t)} {
		names, err := h.List(t.Context(), ".")
		if err != nil {
			t.Fatal(err)
		}
		all[name] = map[string][]byte{}
		for _, file := range names {
			r, err := h.Open(t.Context(), file)
			if err != nil {
				t.Fatal(err)
			}
			if all[name][file], err = io.ReadAll(r); err != nil {
				t.Fatal(err)
			}
			_ = r.Close()
		}
	}
	files, err := estate.Files(39)
	if err != nil {
		t.Fatal(err)
	}
	all["estate-39"] = files
	out, err := os.OpenFile(filepath.Join("testdata", "stored", *store+".zip"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // they never change
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(out)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		_, r := houses.Derive(t, storage.NewMemory(all[name]))
		shown, err := json.MarshalIndent(ids(t, r.Geometry), "", " ")
		if err != nil {
			t.Fatal(err)
		}
		all[name]["derived/shown.json"] = shown
		for _, file := range slices.Sorted(maps.Keys(all[name])) {
			w, err := archive.CreateHeader(&zip.FileHeader{Name: name + "/" + file, Method: zip.Deflate}) // without a time
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(all[name][file]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(archive.Close(), out.Close()); err != nil {
		t.Fatal(err)
	}
}

func stored(t *testing.T, path string) map[string]map[string][]byte {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = archive.Close() }()
	result := map[string]map[string][]byte{}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		name, file, _ := strings.Cut(f.Name, "/")
		if result[name] == nil {
			result[name] = map[string][]byte{}
		}
		result[name][file] = data
	}
	return result
}

func opens(t *testing.T, files map[string][]byte) {
	const shown = "derived/shown.json"
	var before map[string][]string
	if err := json.Unmarshal(files[shown], &before); err != nil {
		t.Fatal(err)
	}
	files = maps.Clone(files)
	delete(files, shown)
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{Stored: true})
	if err != nil {
		t.Fatalf("cannot be read: %v", err)
	}
	r, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatalf("does not open: %v", err)
	}
	houses.Sound(t, r)
	g := r.Geometry
	for _, x := range g.Broken {
		t.Errorf("%s is missing: %s, %s", x.ID, x.Rule, x.Reason)
	}
	now := ids(t, g)
	for kind, list := range before {
		for _, id := range list {
			if !slices.Contains(now[kind], id) {
				t.Errorf("%s %s was shown and is gone", kind, id)
			}
		}
	}
	findings, err := check.Run(t.Context(), b, r, "")
	if err != nil {
		t.Fatalf("cannot be checked: %v", err)
	}
	for _, f := range findings {
		if f.Rule == "not_checked" {
			t.Errorf("%s: %s", f.ID, f.Message)
		}
	}
	m, err := draw.New(t.Context(), g, "en", 1)
	if err != nil {
		t.Fatalf("cannot be drawn: %v", err)
	}
	var sheets atomic.Int32
	if _, err := m.Draw(t.Context(), draw.Request{Types: []string{"plan", "section", "elevation"}}, draw.Meta{}, func(_ int, s *draw.Sheet) error {
		if s.NotMade != "" {
			t.Errorf("%s is not drawn: %s", s.Name, s.NotMade)
		}
		sheets.Add(1)
		return nil
	}); err != nil {
		t.Errorf("cannot be drawn: %v", err)
	}
	if n := sheets.Load(); n < 3 {
		t.Errorf("%d sheets", n)
	}
	estimates(t, b, g)
	if list, err := quantity.Of(b, r, quantity.Selection{}, "en"); err != nil || len(list.Lines) == 0 {
		t.Errorf("no quantities: %v", err)
	}
}

// ids are the ids of everything that geometry.json shows, by kind.
func ids(t *testing.T, g *geometry.Geometry) map[string][]string {
	t.Helper()
	data, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	var kinds map[string]json.RawMessage
	if err := json.Unmarshal(data, &kinds); err != nil {
		t.Fatal(err)
	}
	result := map[string][]string{}
	add := func(name string, data json.RawMessage) {
		var list []struct{ ID string }
		if json.Unmarshal(data, &list) == nil {
			for _, x := range list {
				result[name] = append(result[name], x.ID)
			}
		}
	}
	for name, data := range kinds {
		add(name, data)
	}
	var site map[string]json.RawMessage
	if json.Unmarshal(kinds["site"], &site) == nil {
		for name, data := range site {
			add("site."+name, data)
		}
	}
	return result
}
