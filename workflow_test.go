package nosquare

import (
	"encoding/json"
	"io/fs"
	"maps"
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

// A fuzz target or a job that nobody adds to the lists in ci.yml would never run or never count, and neither would a
// test of the server or a package that no part of its job picks.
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
	alone, partOf := map[string][]string{}, map[string]int{}
	var packages []part // of the job race
	for i, each := range workflow.Jobs["race"].Strategy.Matrix.Include {
		option, pattern, _ := strings.Cut(each.Pick, " /")
		if option != "grep -E" && option != "grep -vE" {
			t.Fatalf("a part of the job race picks its packages with %q", each.Pick)
		}
		packages = append(packages, part{option == "grep -E", regexp.MustCompile("/" + pattern)})
		for _, name := range strings.Split(each.Alone, "|") {
			if alone[name] != nil {
				t.Errorf("%s runs alone in two parts of the job race", name)
			}
			alone[name], partOf[name] = strings.Fields(each.In), i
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
			dir := filepath.ToSlash(filepath.Dir(path))
			in, times := 0, 0
			for i, p := range packages {
				if p.pattern.MatchString("/"+dir) == p.runs {
					in, times = i, times+1
				}
			}
			if times != 1 {
				t.Errorf("%s runs in %d parts of the job race", dir, times)
			}
			for _, m := range body.FindAllStringSubmatch(string(code), -1) {
				where, known := alone[m[1]]
				if known {
					timed[m[1]]++
					if !slices.Contains(where, "./"+dir) {
						t.Errorf("%s would not run in the job race, because %s is not among %q", m[1], dir, where)
					}
					if partOf[m[1]] != in {
						t.Errorf("%s runs alone in part %d of the job race and with others in part %d", m[1], partOf[m[1]]+1, in+1)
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

// Threat: an answer nobody expected passes for "not there", and something is published that can never be taken back.
func TestWhatIsPublishedInTheMCPRegistry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the step runs on Linux")
	}
	data, err := os.ReadFile(".github/workflows/mcp-registry.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				ID  string `yaml:"id"`
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	script := ""
	for _, step := range workflow.Jobs["due"].Steps {
		if step.ID == "due" {
			script = step.Run
		}
	}
	if script == "" {
		t.Fatal("no step decides what is due")
	}
	programs := t.TempDir()
	for name, text := range map[string]string{
		"gh":   "#!/usr/bin/env bash\necho v1.2.3\n",
		"curl": "#!/usr/bin/env bash\nwhile [ \"$1\" != --output ]; do shift; done\nprintf %s \"$BODY\" > \"$2\"\nprintf %s \"$STATUS\"\n",
	} {
		if err := os.WriteFile(filepath.Join(programs, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	const byHand, schedule, release = "workflow_dispatch", "schedule", "workflow_run"
	const other, same = `{"servers": [{"server": {"version": "1.2.2"}}]}`, `{"servers": [{"server": {"version": "1.2.3"}}, {"server": {"version": "1.2.2"}}]}`
	for _, c := range []struct {
		status, body string
		publishes    []string // the others end quietly
		fails        bool
	}{
		{status: "404", body: `{"status": 404}`, publishes: []string{byHand}},
		{status: "200", body: `{"servers": []}`, publishes: []string{byHand}},
		{status: "200", body: other, publishes: []string{byHand, schedule, release}},
		{status: "200", body: same},
		{status: "200", body: "", fails: true},
		{status: "200", body: "{}", fails: true},
		{status: "200", body: "null", fails: true},
		{status: "200", body: "<html></html>", fails: true},
		{status: "200", body: "[{}]", fails: true},
		{status: "200", body: `{"servers": null}`, fails: true},
		{status: "200", body: `{"servers": [{}]}`, fails: true},
		{status: "200", body: `{"servers": [{"server": {"version": "1.2.2"}}, {}]}`, fails: true},
		{status: "200", body: other + other, fails: true},
		{status: "500", body: other, fails: true},
	} {
		for _, event := range []string{byHand, schedule, release} {
			dir := t.TempDir()
			output := filepath.Join(dir, "output")
			step := exec.Command("bash", "-e", "-c", script)
			step.Env = append(os.Environ(), "PATH="+programs+string(os.PathListSeparator)+os.Getenv("PATH"), "STATUS="+c.status, "BODY="+c.body,
				"RUNNER_TEMP="+dir, "GITHUB_OUTPUT="+output, "GITHUB_STEP_SUMMARY="+filepath.Join(dir, "summary"),
				"GITHUB_EVENT_NAME="+event, "GITHUB_REPOSITORY=example/repo")
			said, err := step.CombinedOutput()
			written, _ := os.ReadFile(output) // it is missing when nothing is due
			want := ""
			if slices.Contains(c.publishes, event) {
				want = "version=1.2.3\n"
			}
			if string(written) != want || (err != nil) != c.fails {
				t.Errorf("%s %s, %s: %q, %v\n%s", c.status, c.body, event, written, err, said)
			}
		}
	}
}
