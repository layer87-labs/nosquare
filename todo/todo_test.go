package todo_test

import (
	"bytes"
	"encoding/csv"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/todo"
)

const sloping = "f-surface-not-level-r-studio-floor"

func house(t testing.TB) *storage.Memory {
	t.Helper()
	root := os.DirFS("../examples/terraced-house")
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
	return storage.NewMemory(files)
}

func load(t testing.TB, store building.Reader) (*building.Building, *geometry.Result, []check.Finding) {
	t.Helper()
	b, err := building.Load(t.Context(), store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	g, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	found, err := check.Run(t.Context(), b, g, g.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	return b, g, found
}

func TestListAndPlaces(t *testing.T) {
	b, g, found := load(t, house(t))
	var got []string
	for _, x := range todo.Of(b, g, found, todo.Filter{}, "en") {
		got = append(got, x.Where+" "+x.Now)
	}
	want := []string{"Kitchen, Window open", "Washroom open", "Studio open"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if items := todo.Of(b, g, found, todo.Filter{Room: "r-kitchen", State: "open", Who: "Structural Engineer"}, "en"); len(items) != 1 || items[0].Number != 1 {
		t.Errorf("filtered: %+v", items)
	}
}

// An entry tied to a finding closes itself when the check is content and comes back when it is not.
func TestFollowsTheCheck(t *testing.T) {
	b, g, found := load(t, house(t))
	studio := func(findings []check.Finding) todo.Item {
		return todo.Of(b, g, findings, todo.Filter{Room: "r-studio"}, "en")[0]
	}
	gone := slices.DeleteFunc(slices.Clone(found), func(f check.Finding) bool { return f.ID == sloping })
	if x := studio(gone); x.Now != "cleared" || x.State != "open" || x.Note != "the check no longer reports it" {
		t.Errorf("gone: %+v", x)
	}
	for i := range b.Entries {
		b.Entries[i].State = "cleared"
	}
	if x := studio(found); x.Now != "open" || x.Note != "the check still reports it" {
		t.Errorf("still there: %+v", x)
	}
	for i := range b.Entries {
		b.Entries[i].State = "dropped"
	}
	if x := studio(found); x.Now != "dropped" {
		t.Errorf("dropped: %+v", x)
	}
}

func TestTakeAndSet(t *testing.T) {
	store := house(t)
	b, _, found := load(t, store)
	if _, err := todo.Take(b, found, sloping, "en"); err == nil {
		t.Error("a finding was taken twice")
	}
	entry, err := todo.Take(b, found, "f-angle-not-right-r-bath", "en")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Kind != "question" || entry.Finding != "f-angle-not-right-r-bath" || entry.Place != "r-bath" {
		t.Fatalf("%+v", entry)
	}
	saved, err := b.SetEntry(t.Context(), store, entry)
	if err != nil || saved.ID != "td-4" {
		t.Fatal(saved, err)
	}
	b, _, _ = load(t, store)
	for name, bad := range map[string]building.Entry{
		"no text":  {Kind: "job"},
		"no kind":  {Kind: "wish", Text: "x"},
		"no place": {Kind: "job", Text: "x", Place: "r-nowhere"},
		"no date":  {Kind: "job", Text: "x", Due: "soon"},
		"too long": {Kind: "job", Text: strings.Repeat("x", building.MaxEntryText+1)},
		"no entry": {ID: "td-99", Kind: "job", Text: "x"},
	} {
		if _, err := b.SetEntry(t.Context(), store, bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if b, _, _ := load(t, store); len(b.Entries) != 4 {
		t.Errorf("%d entries", len(b.Entries))
	}
}

func TestExports(t *testing.T) {
	store := house(t)
	b, _, _ := load(t, store)
	if _, err := b.SetEntry(t.Context(), store, building.Entry{Kind: "job", Text: "=1+1\n" + strings.Repeat("long ", 700), Who: "@all"}); err != nil {
		t.Fatal(err)
	}
	b, g, found := load(t, store)
	items := todo.Of(b, g, found, todo.Filter{}, "en")
	var table bytes.Buffer
	if err := todo.WriteCSV(&table, items, "en"); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&table).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if last := rows[len(rows)-1]; !strings.HasPrefix(last[3], "'=1+1") || last[4] != "'@all" {
		t.Errorf("%q", last[:5])
	}
	var document bytes.Buffer
	if err := todo.WritePDF(&document, g, b, items, todo.Letter{Date: "2026-01-02"}, "de"); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(document.Bytes(), []byte("%PDF-")) {
		t.Error("not a PDF")
	}
}

// The object of an entry may be gone from the model: the entry can still be answered, but not moved to nowhere.
func TestAnswerWhenTheObjectIsGone(t *testing.T) {
	store := house(t)
	if err := store.Write(t.Context(), "todo.yaml", []byte(`entries: [{id: "td-1", kind: "job", text: "x", state: "open", place: "r-gone"}]`)); err != nil {
		t.Fatal(err)
	}
	b, _, _ := load(t, store)
	entry := b.Entries[0]
	entry.SetState("cleared", "2026-04-01")
	if _, err := b.SetEntry(t.Context(), store, entry); err != nil {
		t.Fatal(err)
	}
	entry.Place = "r-also-gone"
	if _, err := b.SetEntry(t.Context(), store, entry); err == nil {
		t.Error("moved to an object that is not there")
	}
}

// Somebody opens an entry again although the check has nothing to report: it stays open, without the answer date.
func TestReopen(t *testing.T) {
	store := house(t)
	b, _, _ := load(t, store)
	entry := b.Entries[2]
	entry.SetState("cleared", "2026-04-01")
	if entry.Answered != "2026-04-01" {
		t.Fatalf("%+v", entry)
	}
	entry.SetState("open", "2026-04-02")
	if _, err := b.SetEntry(t.Context(), store, entry); err != nil {
		t.Fatal(err)
	}
	b, g, found := load(t, store)
	found = slices.DeleteFunc(found, func(f check.Finding) bool { return f.ID == sloping })
	x := todo.Of(b, g, found, todo.Filter{Room: "r-studio"}, "en")[0]
	if x.Now != "open" || x.Answered != "" || x.Note != "" {
		t.Errorf("%+v", x)
	}
}
