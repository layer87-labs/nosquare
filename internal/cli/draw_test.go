package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDraw(t *testing.T) {
	root, out := house(t, "detached-house"), t.TempDir()
	// without its furniture, properties and garden the house is a plan without a day
	for _, name := range []string{"model/elements/furniture.yaml", "observations/2026-01-12-objects.jsonl", "observations/2026-01-12-properties.jsonl",
		"observations/2026-04-18-garden.jsonl", "model/plot.yaml", "model/systems/irrigation.yaml", "model/systems/rain-water.yaml",
		"model/systems/circuit-outdoors.yaml", "observations/2026-12-05-garden.jsonl", "observations/2026-12-12-roof-windows.jsonl", "observations/2026-12-12-place.jsonl", "model/systems/garden-water.yaml", "model/systems/circuit-shed.yaml", "model/systems/supply-shed.yaml",
		"model/systems/circuit-front-garden.yaml", "model/systems/circuit-wallbox.yaml", "model/systems/circuit-cistern-pump.yaml", "model/systems/gate-control.yaml", "model/boards.yaml"} {
		if err := os.Remove(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, text := runMain(t, "", "draw", root, "--type", "site", "--format", "svg", "--out", out); code != 0 {
		t.Fatal(text)
	}
	page, err := os.ReadFile(filepath.Join(out, "site.svg"))
	if err != nil || !strings.Contains(string(page), "Site sketch") { // the building's own language
		t.Errorf("%v: no title in the site sketch", err)
	}
	if strings.Contains(string(page), "Date") { // no empty field
		t.Error("the title block has a date nobody recorded")
	}
	measured := house(t, "terraced-house") // last measured in the session 2026-12-14-roof
	if code, _, text := runMain(t, "", "draw", measured, "--type", "site", "--format", "svg", "--lang", "de"); code != 0 {
		t.Fatal(text)
	}
	if page, _ := os.ReadFile(filepath.Join(measured, "drawings", "site.svg")); !strings.Contains(string(page), "14.12.2026") {
		t.Error("the title block lacks the day of the last observation")
	}
	file := filepath.Join(root, "derived", "geometry.json") // it is enough by itself
	code, text, _ := runMain(t, "", "draw", file, "--room", "r-shower", "--lang", "de", "--json")
	if code != 0 || !strings.Contains(text, `"scale": "1:25"`) || !strings.Contains(text, "Maßstabsleiste") {
		t.Errorf("%d %s", code, text)
	}
	if _, err := os.Stat(filepath.Join(root, "derived", "drawings", "room-shower.pdf")); err != nil {
		t.Error(err)
	}
	for _, x := range []struct{ args, code string }{
		{"--room r-none", "E_REF"}, {"--scale 1:75", "E_USAGE"}, {"--at 0,0,0,0", "E_USAGE"}, {"--precision 0", "E_USAGE"},
		{"--type map", "E_USAGE"}, {"--format dwg", "E_USAGE"},
	} {
		code, _, text := runMain(t, "", append([]string{"draw", file, "--out", out}, strings.Fields(x.args)...)...)
		if code != 2 || !strings.Contains(text, x.code) {
			t.Errorf("%s: exit code %d, %s, want %s", x.args, code, text, x.code)
		}
	}
}

func TestDrawSeveralTypes(t *testing.T) {
	geometry, out := filepath.Join("..", "..", "examples", "detached-house", "derived", "geometry.json"), t.TempDir()
	code, _, errs := runMain(t, "", "draw", geometry, "--type", "site", "--type", "elevation", "--type", "site",
		"--format", "svg", "--out", out)
	if code != 0 {
		t.Fatal(errs)
	}
	files, err := filepath.Glob(filepath.Join(out, "*.svg"))
	if err != nil || len(files) != 5 || filepath.Base(files[4]) != "site.svg" {
		t.Errorf("%v %v, want four elevations and one site sketch", files, err)
	}
}

func TestDrawAcceptsFlagsInAnyPlace(t *testing.T) {
	geometry := filepath.Join("..", "..", "examples", "detached-house", "derived", "geometry.json")
	for _, args := range [][]string{
		{"--lang", "en", "--json", "draw", geometry, "--type", "elevation", "--format", "svg"},
		{"--json", "--lang=en", "draw", "--type", "elevation", geometry, "--format", "svg"},
		{"draw", geometry, "--type", "elevation", "--format", "svg", "--json", "--lang", "en"},
	} {
		code, out, errs := runMain(t, "", append(args, "--out", t.TempDir())...)
		if code != 0 || !strings.Contains(out, `"title": "`) {
			t.Errorf("%v: %d %s %s", args, code, out, errs)
		}
	}
	if code, _, errs := runMain(t, "", "--lang", "de"); code != 2 || !strings.Contains(errs, "--lang") {
		t.Errorf("no command: %d %s", code, errs)
	}
}
