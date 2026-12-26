package main

import (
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
		"code and its data":    {[]string{"geometry/walls.go", "geometry/testdata/dormer/nosquare.yaml", "draw/locales/de.yaml"}, []string{"./draw", "./geometry"}, false},
		"an example":           {[]string{"examples/office/model/building.yaml"}, []string{"./geometry"}, false},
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
	blocks := regexp.MustCompile("(?ms)^```sh\n(.*?)^```")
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
		for _, block := range blocks.FindAllStringSubmatch(text, -1) {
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
