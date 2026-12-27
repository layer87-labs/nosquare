package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestAffected(t *testing.T) {
	tested := []string{".", "geometry", "draw", "viewer", "internal/server/web", "internal/houses"}
	hasTests := func(dir string) bool { return slices.Contains(tested, dir) }
	for name, c := range map[string]struct {
		files, want []string
		viewer      bool
	}{
		"code and its data":    {[]string{"geometry/walls.go", "geometry/testdata/dormer/nosquare.yaml", "draw/locales/de.yaml"}, []string{"./draw", "./geometry", "./internal/houses"}, false},
		"an example":           {[]string{"examples/office/model/building.yaml"}, []string{"./geometry", "./internal/houses"}, false},
		"3D view":              {[]string{"viewer/src/ui/detail.ts"}, nil, true},
		"3D view, Go":          {[]string{"viewer/viewer.go"}, []string{"./viewer"}, false},
		"page":                 {[]string{"internal/server/web/assets/app.css"}, []string{"./internal/server/web"}, false},
		"root and workflows":   {[]string{"version.go", ".github/workflows/ci.yml"}, []string{"."}, false},
		"nothing that has any": {[]string{"docs/why.md", "deploy/compose/compose.yaml"}, nil, false},
	} {
		got, viewer := affected(c.files, hasTests)
		for i, p := range got {
			got[i] = strings.TrimSuffix(p, "/")
		}
		if !slices.Equal(got, c.want) || viewer != c.viewer {
			t.Errorf("%s: %q, 3D view %v; want %q, %v", name, got, viewer, c.want, c.viewer)
		}
	}
}

func TestMajor(t *testing.T) {
	for said, want := range map[string]int{"postgres (PostgreSQL) 18.1 (Ubuntu 18.1-1.pgdg24.04+2)": 18, "postgres (PostgreSQL) 19beta1": 0, "postgres (PostgreSQL) 9.6.24": 9, "": 0} {
		if got := major(said); got != want {
			t.Errorf("%q: %d, want %d", said, got, want)
		}
	}
}

// Whoever is new does what the instructions say. Every command, test and file they name has to be there.
func TestInstructionsAreTrue(t *testing.T) {
	const root = "../../.."
	links := regexp.MustCompile(`\]\(([^)#:]+)(#[^)]*)?\)`)
	paths := regexp.MustCompile("`((?:[a-z]+/)+[A-Za-z_.-]+\\.[a-z]+)`")
	calls := regexp.MustCompile(`\./internal/cmd/dev ([a-z0-9]+)`)
	seen := map[string]int{}
	for _, name := range []string{"CONTRIBUTING.md", "AGENTS.md", "docs/testing.md", "docs/first-feature.md"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		is := func(what string, from ...string) {
			if _, err := os.Stat(filepath.Join(append([]string{root}, from...)...)); err != nil {
				t.Errorf("%s: %s is not there", name, what)
			}
		}
		for _, m := range links.FindAllStringSubmatch(text, -1) {
			is(m[1], filepath.Dir(name), m[1])
		}
		if strings.HasPrefix(name, "docs/") {
			for _, m := range paths.FindAllStringSubmatch(text, -1) {
				if !strings.Contains(m[1], "windowarea") { // the example of the first feature makes it
					is(m[1], m[1])
				}
			}
		}
		for _, m := range calls.FindAllStringSubmatch(text, -1) {
			if commands[m[1]] == nil {
				t.Errorf("%s: dev has no command %s", name, m[1])
			}
			seen[m[1]]++
		}
		for _, block := range shellBlock.FindAllStringSubmatch(text, -1) {
			for line := range strings.Lines(block[1]) {
				line, _, _ = strings.Cut(line, "#")
				words := strings.Fields(line)
				if i := slices.Index(words, "test"); i > 0 && (words[i-1] == "go" || words[i-1] == "./internal/cmd/dev") {
					testIsThere(t, name, text, words[i+1:])
				}
			}
		}
	}
	for _, command := range []string{"setup", "quick", "full", "test", "e2e", "houses"} {
		if seen[command] == 0 {
			t.Errorf("no text tells of dev %s", command)
		}
	}
}

// testIsThere looks for the tests of a line like ./draw -run Golden -update, also in the text itself: the example of the
// first feature brings its own.
func testIsThere(t *testing.T, name, text string, args []string) {
	t.Helper()
	dir, pattern := "", ""
	for i, a := range args {
		if strings.HasPrefix(a, "./") {
			dir = a
		} else if a == "-run" && i+1 < len(args) {
			pattern = strings.Trim(args[i+1], "'\"")
		}
	}
	if dir == "" || strings.HasSuffix(dir, "...") {
		return
	}
	files, _ := filepath.Glob(filepath.Join("../../..", dir, "*_test.go"))
	if len(files) == 0 {
		t.Errorf("%s: %s has no tests", name, dir)
		return
	}
	pattern, _, _ = strings.Cut(pattern, "/")
	wanted, names := regexp.MustCompile(pattern), regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)\w+)\(`)
	all := []string{text}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, string(data))
	}
	for _, code := range all {
		for _, m := range names.FindAllStringSubmatch(code, -1) {
			if wanted.MatchString(m[1]) {
				return
			}
		}
	}
	t.Errorf("%s: no test in %s is called like %s", name, dir, pattern)
}

// The machine that install.sh makes is the one the other texts speak of.
func TestInstallScriptIsReadable(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
	if said, err := exec.Command("sh", "-n", "../../../.devcontainer/install.sh").CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, said)
	}
}

func TestHasTests(t *testing.T) {
	t.Chdir("../../..")
	for dir, want := range map[string]bool{"draw": true, "deploy/helm": false, "docs": false, "not/there": false} { // the chart needs a tag
		if hasTests(dir) != want {
			t.Errorf("%s: %v", dir, !want)
		}
	}
}

func TestDatabaseWhereItIsNeeded(t *testing.T) {
	const root = "../../.."
	var found []string
	if err := filepath.WalkDir(filepath.Join(root, "internal", "server"), func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		if dir, _ := filepath.Rel(root, filepath.Dir(path)); strings.Contains(string(data), "internal/server/testdb") {
			found = append(found, filepath.ToSlash(dir))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	if found = slices.Compact(found); !slices.Equal(found, withDatabase) {
		t.Errorf("tests of %q use a database, the list has %q", found, withDatabase)
	}
	for name, want := range map[string]bool{
		"./internal/server/web": true, "./internal/server/web/": true, "github.com/layer87-labs/nosquare/internal/server/store": true, "./internal/server/...": true,
		"./...": true, "./internal/...": true, "github.com/layer87-labs/nosquare/...": true, "./internal/server": true,
		"./internal/server/survey": false, "./draw": false, "./draw/...": false, "-run": false, "TestWeb": false,
	} {
		if usesDatabase(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

// The code of the first feature goes where the page says, and compiles. The command example also runs its tests.
func TestFirstFeature(t *testing.T) {
	t.Chdir("../../..")
	page, err := os.ReadFile(firstFeature)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(page), "\r\n", "\n")
	files, err := applied(text, func(name string) ([]byte, error) { return os.ReadFile(filepath.FromSlash(name)) })
	if err != nil {
		t.Fatal(err)
	}
	dir, replace := t.TempDir(), map[string]string{}
	packages := []string{"vet", "-overlay", filepath.Join(dir, "overlay.json")}
	for name, data := range files {
		here := filepath.Join(dir, strings.ReplaceAll(name, "/", "_"))
		if err := os.WriteFile(here, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		there, err := filepath.Abs(filepath.FromSlash(name))
		if err != nil {
			t.Fatal(err)
		}
		replace[there] = here
		if folder := "./" + filepath.ToSlash(filepath.Dir(name)); strings.HasSuffix(name, ".go") && !slices.Contains(packages, folder) {
			packages = append(packages, folder)
		}
	}
	data, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if said, err := exec.Command("go", packages...).CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, said)
	}
	if n := len(testLines(text)); n < 7 {
		t.Errorf("only %d commands for tests found", n)
	}
}

func TestLacking(t *testing.T) {
	said := "Browser logs:\n[err] /x/chrome-headless-shell: error while loading shared libraries: libglib-2.0.so.0: cannot open shared object file"
	if got := lacking(&exec.ExitError{Stderr: []byte(said)}); got != ", libglib-2.0.so.0 is missing" {
		t.Errorf("%q", got)
	}
	if got := lacking(&exec.ExitError{Stderr: []byte("closed")}); got != "" {
		t.Errorf("%q", got)
	}
}
