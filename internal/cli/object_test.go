package cli

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestObjectFromTemplateToPicture(t *testing.T) {
	t.Parallel()
	root := house(t, "detached-house")
	file := filepath.Join(t.TempDir(), "rack.yaml")
	if err := os.WriteFile(file, []byte(`object: {name: "Rack", type: "core:shelf"}
params: [{name: "width", default: 600}, {name: "depth", default: 300}, {name: "height", default: 1500}]
parts: [{shape: "board", size: ["width", "depth"], thickness: 20, repeat: [{count: 4, span: [0, 0, "height - 20"]}]}]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		want string
		args []string
	}{
		{"4 solids", []string{"object", "save", "rack", file, root}},
		{"added e-rack-1", []string{"object", "add", "rack", root, "--room", "Kitchen", "--wall", "4-1", "--from-corner", "1", "--distance", "0", "--set", "height=~1.8m,width=50cm", "--date", "2026-01-13"}},
		{"changed e-rack-1", []string{"object", "set", "e-rack-1", root, "--set", "height=1810", "--date", "2026-01-14"}},
		{"500 mm wide, 300 mm deep, 1810 mm high", []string{"object", "view", "e-rack-1", root, "-o", filepath.Join(root, "rack.png"), "--size", "200", "--corner", "2"}},
		{"1810 mm high; at least one measure is assumed or only told", []string{"object", "view", "e-rack-1", root, "-o", filepath.Join(root, "rack.png"), "--size", "200"}},
		{"e-rack-1 from 3295 to 3795, 0 to 1810 above the floor\n", []string{"object", "walls", root, "--room", "kitchen"}},
		{"e-kitchen-base-1 from 1195 to 3395, 0 to 900 above the floor (width or height assumed or only told)", []string{"object", "walls", root, "--room", "kitchen"}},
		{"added e-rack-2", []string{"object", "add", "rack", root, "--room", "Kitchen", "--wall", "4-1", "--from-corner", "1", "--distance", "~600", "--set", "height=1.8m,width=50cm", "--date", "2026-01-15"}},
		{"0 to 1800 above the floor (place on the wall or above the floor assumed or only told)", []string{"object", "walls", root, "--room", "kitchen"}},
		{"removed e-rack-1", []string{"object", "remove", "e-rack-1", root}},
		{"removed e-pipe-shaft", []string{"object", "remove", "e-pipe-shaft", root}},
	}
	for _, s := range steps {
		if code, out, err := runMain(t, "", s.args...); code != 0 || !strings.Contains(out, s.want) {
			t.Fatalf("%v: %d %s%s", s.args, code, out, err)
		}
	}
	model := mustRead(t, filepath.Join(root, "model/elements/furniture.yaml"))
	if !strings.Contains(model, `state: "removed"`) {
		t.Error(model)
	}
	rows := mustRead(t, filepath.Join(root, "observations/2026-01-13-objects.jsonl"))
	if !strings.Contains(rows, `"param": "height", "value": 1800, "sigma": 100, "source": "assumption"`) {
		t.Error(rows)
	}
	if rows = mustRead(t, filepath.Join(root, "observations/2026-01-14-objects.jsonl")); !strings.Contains(rows, `"supersedes": "o-2026-01-13-objects-002"`) {
		t.Error(rows)
	}
	picture, err := os.Open(filepath.Join(root, "rack.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer picture.Close()
	if config, err := png.DecodeConfig(picture); err != nil || config.Width != 200 || config.Height != 150 {
		t.Error(config, err)
	}
	for _, args := range [][]string{
		{"object", "add", "rack", root, "--room", "Kitchen", "--wall", "1-3", "--distance", "0"},
		{"object", "add", "rack", root, "--room", "Kitchen", "--wall", "1-2", "--distance", "0", "--set", "heigth=3"},
		{"object", "add", "nothing", root, "--room", "Kitchen", "--wall", "1-2", "--distance", "0"},
		{"object", "save", "../rack", file, root},
		{"object", "view", "e-table-1", root, "--corner", "9", "-o", filepath.Join(root, "x.png")},
	} {
		before := mustRead(t, filepath.Join(root, "model/elements/furniture.yaml"))
		if code, out, _ := runMain(t, "", args...); code != 2 || mustRead(t, filepath.Join(root, "model/elements/furniture.yaml")) != before {
			t.Errorf("%v: %d %s", args, code, out)
		}
	}
}

// The titles stand below each other, however long the names are.
func TestTemplatesInColumns(t *testing.T) {
	_, out, _ := runMain(t, "", "object", "list", t.TempDir(), "--lang", "en")
	lines := strings.Split(out, "\n")
	for name, title := range map[string]string{"chest-of-drawers": "Chest of drawers:", "corner-bench": "Corner bench:", "bed": "Bed:"} {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, name+" ") })
		if i < 0 || strings.Index(lines[i], title) != 17 {
			t.Errorf("%s: %q", name, lines)
		}
	}
}

func TestPropertiesFromASentence(t *testing.T) {
	root := house(t, "detached-house")
	code, out, _ := runMain(t, "", "obs", "parse", "alle Fenster in der Küche sind doppelt verglast", root, "--lang", "de")
	const command = "nosquare prop set op-kitchen-south op-kitchen-east glazing=double"
	if code != 0 || !strings.Contains(out, command) {
		t.Fatal(code, out)
	}
	args := append(strings.Fields(command)[1:], root, "--date", "2026-01-13", "--lang", "en")
	for _, want := range []string{"2 value(s) are new", "0 value(s) are new"} {
		if code, out, err := runMain(t, "", args...); code != 0 || !strings.Contains(out, want) {
			t.Fatal(code, out, err)
		}
	}
	if _, out, _ := runMain(t, "", "prop", "list", "op-kitchen-east", root); !strings.Contains(out, "Glazing: Double  [stated]") ||
		!strings.Contains(out, "Lock: not recorded") {
		t.Error(out)
	}
	if code, _, err := runMain(t, "", "prop", "set", "op-kitchen-east", "glazing=wood", root); code != 2 || !strings.Contains(err, "single, double, triple") {
		t.Error(code, err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// The hint about the place is about the place, the one about the size about the size.
func TestWallsSayWhoseNicheWasOnlyTold(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ told, want string }{
		{"", "e-niche-1 from 3000 to 3600, 200 to 700 above the floor\n"},
		{"offset", "above the floor (place on the wall or above the floor assumed or only told)\n"},
		{"sill_height", "above the floor (place on the wall or above the floor assumed or only told)\n"},
		{"depth", "e-niche-1 from 3000 to 3600, 200 to 700 above the floor\n"}, // it is not in the list
		{"width", "above the floor (width or height assumed or only told)\n"},
	} {
		root := house(t, "detached-house")
		if code, out, err := runMain(t, "", "fixture", "add", root, "--type", "core:niche", "--room", "r-kitchen", "--wall", "2-3", "--from-corner", "2",
			"--distance", "300", "--edge", "near", "--width", "60", "--height", "50", "--sill", "20", "--depth", "10"); code != 0 {
			t.Fatal(out, err)
		}
		files, err := filepath.Glob(filepath.Join(root, "observations/*.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		changed := 0
		for _, file := range files {
			lines := strings.Split(mustRead(t, file), "\n")
			for i, line := range lines {
				if strings.Contains(line, `"target": "e-niche-1", "param": "`+c.told+`"`) {
					lines[i] = strings.Replace(line, `"source": "survey"`, `"source": "statement"`, 1)
					changed++
				}
			}
			if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if (changed == 1) != (c.told != "") {
			t.Fatalf("%q: %d rows changed", c.told, changed)
		}
		if code, out, err := runMain(t, "", "object", "walls", root, "--room", "kitchen"); code != 0 || !strings.Contains(out+"\n", c.want) {
			t.Errorf("told %q: %d %s%s", c.told, code, out, err)
		}
	}
}
