package nosquare

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// A fuzz target or a job that nobody adds to the lists in ci.yml would never run or never count, and neither would a
// test of the server that no part of its job picks.
func TestNothingIsMissingInCI(t *testing.T) {
	data, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Needs    any `yaml:"needs"`
			Strategy struct {
				Matrix struct {
					Include []struct {
						Pick  string `yaml:"pick"`
						Alone string `yaml:"alone"`
						In    string `yaml:"in"`
					} `yaml:"include"`
				} `yaml:"matrix"`
			} `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	counted, _ := workflow.Jobs["ok"].Needs.([]any)
	for job := range workflow.Jobs {
		if job != "ok" && job != "macos" && !slices.Contains(counted, any(job)) {
			t.Errorf("the job %s does not count for ci ok", job)
		}
	}

	// the parts of the job server
	type part struct {
		runs    bool // or skips
		pattern *regexp.Regexp
	}
	var parts []part
	for _, each := range workflow.Jobs["server"].Strategy.Matrix.Include {
		option, pattern, _ := strings.Cut(each.Pick, " ")
		if option != "-run" && option != "-skip" {
			t.Fatalf("a part of the job server picks its tests with %q", each.Pick)
		}
		parts = append(parts, part{option == "-run", regexp.MustCompile(pattern)})
	}

	// Where a test of the job race runs alone. All other steps leave it out, so it has to be found there and only there.
	alone := map[string][]string{}
	for _, each := range workflow.Jobs["race"].Strategy.Matrix.Include {
		for _, name := range strings.Split(each.Alone, "|") {
			if alone[name] != nil {
				t.Errorf("%s runs alone in two parts of the job race", name)
			}
			alone[name] = strings.Fields(each.In)
		}
	}
	timed := map[string]int{}

	listed := strings.Fields(string(data))
	target := regexp.MustCompile(`(?m)^func (Fuzz\w+)\(`)
	test := regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Example)\w*)\(`)
	limited := regexp.MustCompile(`(?s)time\.Since\(.*time\.Second`)
	body := regexp.MustCompile(`(?ms)^func ((?:Test|Fuzz|Example)\w*)\(.*?^}`)
	found, shared := 0, 0
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		code, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(filepath.ToSlash(path), "internal/server/") {
			for _, m := range test.FindAllStringSubmatch(string(code), -1) {
				shared++
				times := 0
				for _, p := range parts {
					if p.pattern.MatchString(m[1]) == p.runs {
						times++
					}
				}
				if times != 1 {
					t.Errorf("%s in %s runs in %d parts of the job server", m[1], path, times)
				}
			}
		} else {
			for _, m := range body.FindAllStringSubmatch(string(code), -1) {
				packages, known := alone[m[1]]
				if known {
					timed[m[1]]++
					if dir := "./" + filepath.ToSlash(filepath.Dir(path)); !slices.Contains(packages, dir) {
						t.Errorf("%s would not run in the job race, because %s is not among %q", m[1], dir, packages)
					}
				} else if limited.MatchString(m[0]) {
					t.Errorf("%s in %s has to be through in time, so the job race has to run it alone", m[1], path)
				}
			}
		}
		for _, m := range target.FindAllStringSubmatch(string(code), -1) {
			found++
			if name := "./" + filepath.ToSlash(filepath.Dir(path)) + ":" + m[1]; !slices.Contains(listed, name) {
				t.Errorf("%s is not in the lists of the job fuzz", name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range alone {
		if timed[name] != 1 {
			t.Errorf("%d tests are called %q, which the job race runs alone", timed[name], name)
		}
	}
	if found < 15 || shared < 300 {
		t.Errorf("found only %d fuzz targets and %d tests of the server", found, shared)
	}
}

// What stands in the MCP Registry can never be changed, and only the workflow says which version it is.
func TestEntryInTheMCPRegistry(t *testing.T) {
	data, err := os.ReadFile("server.json")
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		Name        string  `json:"name"`
		Title       string  `json:"title"`
		Description string  `json:"description"`
		Version     *string `json:"version"`
		Packages    any     `json:"packages"`
		Remotes     []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"remotes"`
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Name != "io.github.layer87-labs/nosquare" { // GitHub vouches for this name and no other
		t.Errorf("the name is %q", entry.Name)
	}
	if n := len([]rune(entry.Description)); entry.Title == "" || n == 0 || n > 100 {
		t.Errorf("title %q, description of %d characters; the registry takes 100", entry.Title, n)
	}
	if entry.Version != nil || entry.Packages != nil {
		t.Error("the version comes from the release, and there is no package that runs by itself")
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(entry.Remotes) != 1 || entry.Remotes[0].Type != "streamable-http" || !strings.Contains(string(readme), "--transport http nosquare "+entry.Remotes[0].URL+"\n") {
		t.Errorf("not the address in the README: %+v", entry.Remotes)
	}

	data, err = os.ReadFile(".github/workflows/mcp-registry.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		On          map[string]any    `yaml:"on"`
		Permissions map[string]string `yaml:"permissions"`
		Jobs        map[string]struct {
			If          string            `yaml:"if"`
			Needs       string            `yaml:"needs"`
			Permissions map[string]string `yaml:"permissions"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	if on := slices.Sorted(maps.Keys(workflow.On)); !slices.Equal(on, []string{"schedule", "workflow_dispatch", "workflow_run"}) {
		t.Errorf("started by %q", on)
	}
	if first := workflow.Jobs["due"].If; !strings.HasPrefix(first, "github.repository == 'layer87-labs/nosquare' && github.ref == 'refs/heads/main' &&") {
		t.Errorf("runs elsewhere too: %s", first)
	}
	if len(workflow.Permissions) != 0 || len(workflow.Jobs) != 2 || workflow.Jobs["publish"].Needs != "due" ||
		!maps.Equal(workflow.Jobs["due"].Permissions, map[string]string{"contents": "read"}) ||
		!maps.Equal(workflow.Jobs["publish"].Permissions, map[string]string{"contents": "read", "id-token": "write"}) {
		t.Errorf("may do more than it needs: %+v", workflow)
	}
	if strings.Contains(string(data), "secrets.") {
		t.Error("there is no secret")
	}
}
