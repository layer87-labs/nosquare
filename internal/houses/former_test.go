package houses_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/survey"
)

// What people keep on their disks was written under the first name of the product and has to stay readable.
const (
	firstFile     = "aufmass.yaml"
	firstConfig   = "aufmass: \">=0.1,<0.2\"\n"
	firstGeometry = "aufmass-geometry"
	firstSheets   = "../pdf/testdata/pypdf-inc2.pdf" // its keywords begin with nosquare-sheet:
)

func TestBuildingOfTheFirstNameStaysReadable(t *testing.T) {
	h := houses.Example(t, "detached-house")
	today, _ := h.Derive()

	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(houses.Root(), "examples", "detached-house"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, nosquare.ConfigFile)); err != nil {
		t.Fatal(err)
	}
	config := "schema: 1\n" + firstConfig + "locale: \"en\"\ninstruments:\n  laser: {sigma: 3}\n"
	if err := os.WriteFile(filepath.Join(dir, firstFile), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	old, r := houses.Fresh(t, houses.Open(t, dir))
	if len(old.Observations) != len(today.Observations) || old.Config.Locale != "en" || len(r.Geometry.Rooms) == 0 {
		t.Error("the building is not read as it was")
	}
	if _, err := building.Create(t.Context(), houses.Open(t, dir), "Another", "en"); err == nil {
		t.Error("init has to refuse a directory that is a building already")
	}

	r.Geometry.Format = firstGeometry
	if _, err := draw.New(t.Context(), r.Geometry, "en", 0); err != nil {
		t.Errorf("a stored geometry is refused: %v", err)
	}
}

func TestSheetOfTheFirstNameIsRecognised(t *testing.T) {
	data, err := os.ReadFile(firstSheets)
	if err != nil {
		t.Fatal(err)
	}
	back, err := survey.ReadReturned("sheet.pdf", data)
	if err != nil || back.Building != "x" || back.Sheet != "abc" {
		t.Errorf("%+v, %v", back, err)
	}
}
