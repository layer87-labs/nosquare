package nosquare

import (
	"io/fs"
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
						Pick string `yaml:"pick"`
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

	listed := strings.Fields(string(data))
	target := regexp.MustCompile(`(?m)^func (Fuzz\w+)\(`)
	test := regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Example)\w*)\(`)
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
	if found < 15 || shared < 300 {
		t.Errorf("found only %d fuzz targets and %d tests of the server", found, shared)
	}
}
