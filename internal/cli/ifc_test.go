package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeometryDoesNotChooseWhereTheFileGoes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "examples", "detached-house", "derived", "geometry.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	inside := filepath.Join(dir, "inside")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	hostile := strings.ReplaceAll(string(data), `"bldg-detached-house"`, `"../escaped"`)
	if err := os.WriteFile(filepath.Join(inside, "geometry.json"), []byte(hostile), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(inside)
	if code, _, text := runMain(t, "", "export", "ifc", "geometry.json"); code != 0 {
		t.Fatal(text)
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped.ifc")); err == nil {
		t.Error("the file was written outside")
	}
	if _, err := os.Stat("building.ifc"); err != nil {
		t.Error(err)
	}
	broken := strings.Replace(string(data), "\n \"walls\": [", "\n \"walls\": [null,", 1)
	if broken == string(data) {
		t.Fatal("no list of walls")
	}
	if err := os.WriteFile("geometry.json", []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runMain(t, "", "export", "ifc", "geometry.json"); code == 0 {
		t.Error("a list with null was accepted")
	}
}
