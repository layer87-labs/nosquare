package nosquare

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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

// The short run of CI is for entries that are added or changed, and for nothing that comes with them.
func TestScopeOfAPullRequest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the job runs on Linux")
	}
	data, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs struct {
			Scope struct {
				Steps []struct {
					ID  string `yaml:"id"`
					Run string `yaml:"run"`
				} `yaml:"steps"`
			} `yaml:"scope"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	script := ""
	for _, s := range workflow.Jobs.Scope.Steps {
		if s.ID == "scope" {
			script = s.Run
		}
	}
	const entry = "devices/catalogue/example-works/sample.yaml"
	for name, c := range map[string]struct{ change, want string }{
		"added":      {"echo b > devices/catalogue/example-works/new.yaml", "false"},
		"changed":    {"echo b > " + entry, "false"},
		"deleted":    {"git rm -q " + entry, "true"},
		"renamed":    {"git mv " + entry + " devices/catalogue/example-works/other.yaml", "true"},
		"a link":     {"ln -sf /etc/passwd " + entry, "true"},
		"with code":  {"echo b > " + entry + "; echo b > main.go", "true"},
		"the kinds":  {"echo b > devices/catalogue/kinds.yaml", "true"},
		"only words": {"echo b > README.md", "false"},
	} {
		dir := t.TempDir()
		output := filepath.Join(dir, "output")
		run := func(text string) {
			t.Helper()
			command := exec.Command("bash", "-e", "-o", "pipefail", "-c", text)
			command.Dir = dir
			command.Env = append(os.Environ(), "EVENT=pull_request", "BASE=main", "DRAFT=false", "GITHUB_OUTPUT="+output, "GITHUB_STEP_SUMMARY=/dev/null",
				"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.org",
				"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.org")
			if out, err := command.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", name, err, out)
			}
		}
		run("git init -q . && mkdir -p devices/catalogue/example-works && echo a > " + entry + " && echo a > devices/catalogue/kinds.yaml && git add devices && git commit -qm one")
		run(c.change + "; git add -A . && git commit -qm two")
		run(script)
		got, err := os.ReadFile(output)
		if err != nil || !strings.Contains(string(got), "everything="+c.want+"\n") {
			t.Errorf("%s: %v, want everything=%s in\n%s", name, err, c.want, got)
		}
	}
}
