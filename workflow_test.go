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

// A fuzz target or a job that nobody adds to the lists in ci.yml would never run or never count.
func TestNothingIsMissingInCI(t *testing.T) {
	data, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Needs any `yaml:"needs"`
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

	listed := strings.Fields(string(data))
	target := regexp.MustCompile(`(?m)^func (Fuzz\w+)\(`)
	found := 0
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
	if found < 15 {
		t.Errorf("found only %d fuzz targets", found)
	}
}
