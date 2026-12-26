package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare"
)

// fakeHub answers instead of GitHub: the first answer whose key is part of the request, and an empty page otherwise. It
// returns what would have been written. A key with $ at the end has to be the end of the request.
func fakeHub(t *testing.T, answers map[string]string) *[]string {
	t.Helper()
	var written []string
	before := gh
	t.Cleanup(func() { gh = before })
	gh = func(input any, args ...string) ([]byte, error) {
		request := strings.Join(args, " ")
		if input != nil {
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			request += " " + string(body)
			written = append(written, request)
		}
		for key, answer := range answers {
			if whole, end := strings.CutSuffix(key, "$"); strings.Contains(request, key) || end && strings.HasSuffix(request, whole) {
				if problem, bad := strings.CutPrefix(answer, "error: "); bad {
					return nil, errors.New(problem)
				}
				return []byte(answer), nil
			}
		}
		if strings.Contains(request, "/runs?") && !strings.Contains(request, "--slurp") {
			return []byte("{}"), nil
		}
		return []byte("[]"), nil
	}
	return &written
}

func wrote(written []string, parts ...string) int {
	n := 0
	for _, w := range written {
		if !slices.ContainsFunc(parts, func(part string) bool { return !strings.Contains(w, part) }) {
			n++
		}
	}
	return n
}

func TestLastResults(t *testing.T) {
	const release = ".github/workflows/release.yml"
	run := func(id int, path, event, conclusion string) workflowRun {
		return workflowRun{ID: id, Path: path, Event: event, Branch: "main", Status: "completed", Conclusion: conclusion, Title: "npm_and_yarn in /viewer - Update #" + fmt.Sprint(id)}
	}
	running := run(3, release, "push", "")
	running.Status = "in_progress"
	other := run(2, dependabotUpdates, "dynamic", "success")
	other.Title = "docker in /. - Update #2"
	tag := func(r workflowRun) workflowRun { r.Branch = "v1.2.3"; return r }
	for name, c := range map[string]struct {
		runs []workflowRun
		want string
	}{
		"nothing":            {nil, ""},
		"works":              {[]workflowRun{run(1, release, "push", "success")}, ""},
		"failed":             {[]workflowRun{run(1, release, "push", "success"), run(2, release, "workflow_dispatch", "failure")}, "release.yml on main"},
		"works again":        {[]workflowRun{run(2, release, "push", "success"), run(1, release, "push", "failure")}, ""},
		"too slow":           {[]workflowRun{run(1, release, "schedule", "timed_out")}, "release.yml on main"},
		"cannot start":       {[]workflowRun{run(1, release, "schedule", "startup_failure")}, "release.yml on main"},
		"skipped since":      {[]workflowRun{run(1, release, "workflow_run", "failure"), run(2, release, "workflow_run", "skipped")}, "release.yml on main"},
		"cancelled since":    {[]workflowRun{run(1, release, "workflow_run", "failure"), run(2, release, "workflow_run", "cancelled")}, "release.yml on main"},
		"running since":      {[]workflowRun{run(1, release, "push", "failure"), running}, "release.yml on main"},
		"a fork, red":        {[]workflowRun{run(1, release, "push", "success"), run(2, release, "pull_request", "failure")}, ""},
		"a fork, green":      {[]workflowRun{run(1, release, "push", "failure"), run(2, release, "pull_request", "success")}, "release.yml on main"},
		"a fork, target":     {[]workflowRun{run(1, release, "push", "failure"), run(2, release, "pull_request_target", "success")}, "release.yml on main"},
		"tag red, main then": {[]workflowRun{tag(run(1, release, "push", "failure")), run(2, release, "push", "success")}, "release.yml on v1.2.3"},
		"main red, tag then": {[]workflowRun{run(1, release, "push", "failure"), tag(run(2, release, "push", "success"))}, "release.yml on main"},
		"houses, other ones": {[]workflowRun{run(1, otherEveryTime, "schedule", "failure"), run(2, otherEveryTime, "schedule", "success")}, "houses.yml on main"},
		"houses, by hand":    {[]workflowRun{run(1, otherEveryTime, "schedule", "failure"), run(2, otherEveryTime, "workflow_dispatch", "success"), run(3, otherEveryTime, "schedule", "success")}, ""},
		"Dependabot":         {[]workflowRun{run(1, dependabotUpdates, "dynamic", "failure"), other}, "Dependabot: npm_and_yarn in /viewer"},
		"Dependabot, solved": {[]workflowRun{run(1, dependabotUpdates, "dynamic", "failure"), run(3, dependabotUpdates, "dynamic", "success")}, ""},
	} {
		var names []string
		for name, r := range lastResults(c.runs) {
			if r.failed() {
				names = append(names, name)
			}
		}
		if got := strings.Join(names, ", "); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	strange := workflowRun{Path: dependabotUpdates, Title: "npm for `x` | @a\n## [b](c) <img> - Update #1"}.name()
	text := failureText(map[string]failure{strange: {strange, "2027-01-01", "https://example.org/1"}})
	if strings.Contains(text, "## ") || strings.Contains(text, "<") || strings.Contains(text, "](") || len(readFailures(text)) != 1 {
		t.Errorf("a title changes the issue: %s", text)
	}
}

func TestReportFailures(t *testing.T) {
	now := time.Date(2027, 1, 15, 4, 0, 0, 0, time.UTC)
	hub := github{"example/repo"}
	runs := func(path, branch, conclusion string) string {
		return `{"workflow_runs": [{"id": 1, "path": "` + path + `", "display_title": "docker in /. - Update #1", "event": "push", "head_branch": "` + branch + `", "status": "completed", "conclusion": "` + conclusion + `", "html_url": "https://example.org/1"}]}`
	}
	issue := func(names ...string) string {
		rows := map[string]failure{}
		for _, name := range names {
			rows[name] = failure{name, "2026-10-01", "https://example.org/old"}
		}
		body, _ := json.Marshal(failureText(rows))
		return `[[{"number": 7, "title": "` + failures.title + `", "body": ` + string(body) + `}, {"number": 8, "title": "` + problems.title + `", "body": "other"}]]`
	}
	const (
		site, onMain, onTag  = ".github/workflows/website.yml", "website.yml on main", "website.yml on v1.2.3"
		push, pushTag, robot = "website.yml/runs?branch=main&event=push", "website.yml/runs?branch=v1.2.3&event=push", "actions/runs?branch=main&event=dynamic"
		openIssue, closedOne = "issues?state=open", "issues?state=closed"
	)
	settled := strings.ReplaceAll(issue(onMain), "example.org/old", "example.org/1")
	for name, c := range map[string]struct {
		answers map[string]string
		want    []string // rows of the issue afterwards; nil: nothing is written
		closed  bool
	}{
		"all is well":                 {map[string]string{push: runs(site, "main", "success")}, nil, false},
		"red":                         {map[string]string{push: runs(site, "main", "failure")}, []string{onMain}, false},
		"red on the tag":              {map[string]string{push: runs(site, "main", "success"), pushTag: runs(site, "v1.2.3", "failure")}, []string{onTag}, false},
		"red, strangers skip merge":   {map[string]string{"event=workflow_run&per_page=1&status=failure": runs(site, "main", "failure")}, []string{onMain}, false},
		"works again":                 {map[string]string{push: runs(site, "main", "success"), openIssue: issue(onMain)}, nil, true},
		"main works, the tag did not": {map[string]string{push: runs(site, "main", "success"), openIssue: issue(onMain, onTag)}, []string{onTag}, false},
		"nothing newer is known":      {map[string]string{openIssue: issue(onMain)}, nil, false},
		"Dependabot, long ago":        {map[string]string{openIssue: issue("Dependabot: docker in /ifc/testdata")}, nil, false},
		"Dependabot, again":           {map[string]string{robot: "[" + runs(dependabotUpdates, "main", "failure") + "]"}, []string{"Dependabot: docker in /."}, false},
		"Dependabot works":            {map[string]string{robot: "[" + runs(dependabotUpdates, "main", "success") + "]", openIssue: issue("Dependabot: docker in /.")}, nil, true},
		"an older tag":                {map[string]string{openIssue: issue("website.yml on v1.2.2")}, nil, true},
		"closed by a person":          {map[string]string{push: runs(site, "main", "failure"), closedOne: settled}, nil, false},
		"closed, started again, red":  {map[string]string{push: strings.Replace(runs(site, "main", "failure"), `"id": 1`, `"id": 1, "run_attempt": 2`, 1), closedOne: settled}, []string{onMain}, false},
		"red after it was closed":     {map[string]string{push: runs(site, "main", "failure"), closedOne: issue(onMain)}, []string{onMain}, false},
	} {
		c.answers["releases/latest"] = "v1.2.3"
		written := fakeHub(t, c.answers)
		if err := hub.reportFailures([]string{"website.yml"}, "success", "", now); err != nil {
			t.Fatal(err)
		}
		if n := wrote(*written, "PATCH", "issues/7 ", "closed"); (n == 1) != c.closed || wrote(*written, "issues/8") != 0 {
			t.Errorf("%s: closed %d times: %q", name, n, *written)
		}
		if c.want == nil {
			if !c.closed && len(*written) != 0 {
				t.Errorf("%s: %q", name, *written)
			}
			continue
		}
		if len(*written) != 1 || strings.Count((*written)[0], "\\n| `") != len(c.want) {
			t.Errorf("%s: %q", name, *written)
		}
		for _, row := range c.want {
			if wrote(*written, "| `"+row+"` |") != 1 {
				t.Errorf("%s: %s is missing: %q", name, row, *written)
			}
		}
	}

	// some tasks of Dependabot run once a month
	var asked string
	fakeHub(t, map[string]string{"releases/latest": "v1.2.3"})
	fake := gh
	gh = func(input any, args ...string) ([]byte, error) {
		if request := strings.Join(args, " "); strings.Contains(request, robot) {
			asked = request
		}
		return fake(input, args...)
	}
	if err := hub.reportFailures(nil, "success", "", now); err != nil || !strings.Contains(asked, "created=%3E%3D2026-12-11") {
		t.Errorf("%v: %s", err, asked)
	}

	t.Setenv("GITHUB_RUN_ID", "42")
	for _, look := range []string{"failure", "cancelled", "skipped", ""} {
		written := fakeHub(t, map[string]string{"releases/latest": "v1.2.3"})
		if err := hub.reportFailures([]string{"upkeep.yml"}, look, "", now); err != nil {
			t.Fatal(err)
		}
		if wrote(*written, "`upkeep.yml on main`", "actions/runs/42") != 1 {
			t.Errorf("looking was %q: %q", look, *written)
		}
	}

	written := fakeHub(t, map[string]string{"releases/latest": "v1.2.3", "actions/runs?": "error: (HTTP 502)", openIssue: issue(onMain)})
	if err := hub.reportFailures(nil, "success", "", now); err == nil || len(*written) != 0 {
		t.Errorf("without an answer nothing is known, but the issue was touched: %q", *written)
	}
}

const (
	stuckTop   = "# Changelog\n\n## 0.9.0 — 2027-01-02\n\n- Stuck.\n\n### Roof\n\n- Tiles.\n\n"
	stuckLast  = "## 0.8.0 — 2026-12-24\n\n- Old.\n"
	stuckBelow = "# Changelog\n\n## Unreleased\n\n- New.\n\n### Door\n\n- Handle.\n\n## 0.9.0 — 2027-01-02\n\n- Stuck.\n\n### Roof\n\n- Tiles.\n\n" + stuckLast
	released   = "git/ref/tags/v0.8.0"
	notThere   = "error: (HTTP 404)"
	releaseRun = "release.yml/runs?branch=main&per_page=100"
)

// A version that is dated and has no tag stays in the issue, whatever later runs of the release say.
func TestStuckReleaseIsReported(t *testing.T) {
	hub := github{"example/repo"}
	row, _ := json.Marshal(failureText(map[string]failure{"release of 0.9.0": {"release of 0.9.0", "2027-01-02", "https://github.com/example/repo/actions/workflows/release.yml"}}))
	known := `[[{"number": 7, "title": "` + failures.title + `", "body": ` + string(row) + `}]]`
	run := func(status, conclusion string) string {
		return `{"workflow_runs": [{"id": 1, "path": ".github/workflows/release.yml", "event": "push", "head_branch": "main", "status": "` + status + `", "conclusion": "` + conclusion + `"}]}`
	}
	for name, c := range map[string]struct {
		changelog, runs, open string
		out                   bool
		opened, closed        int
	}{
		"nothing to do since":     {stuckBelow, run("completed", "success"), "[]", false, 1, 0},
		"pushed aside":            {stuckBelow, run("completed", "cancelled"), "[]", false, 1, 0},
		"on top, failed":          {stuckTop + stuckLast, run("completed", "failure"), "[]", false, 1, 0},
		"on top, stopped":         {stuckTop + stuckLast, run("completed", "cancelled"), "[]", false, 1, 0},
		"on its way":              {stuckTop + stuckLast, run("in_progress", ""), "[]", false, 0, 0},
		"on its way once more":    {stuckTop + stuckLast, run("in_progress", ""), known, false, 0, 0},
		"known, green since":      {stuckBelow, run("completed", "success"), known, false, 0, 0},
		"out":                     {stuckBelow, run("completed", "success"), known, true, 0, 1},
		"passed over":             {"# Changelog\n\n## 0.9.1 — 2027-01-03\n\n- All.\n\n" + stuckLast, run("in_progress", ""), known, false, 0, 1},
		"no version waits":        {"# Changelog\n\n" + stuckLast, run("completed", "success"), "[]", false, 0, 0},
		"a repository without it": {"", run("completed", "success"), "[]", false, 0, 0},
	} {
		tag := notThere
		if c.out {
			tag = "{}"
		}
		written := fakeHub(t, map[string]string{"releases/latest": "v0.8.0", "tags/v0.9.": tag, "issues?state=open": c.open, releaseRun: c.runs, "contents/CHANGELOG.md": c.changelog})
		if err := hub.reportFailures(nil, "success", c.changelog, time.Now()); err != nil {
			t.Fatal(err)
		}
		if n := wrote(*written, "issues ", "`release of 0.9.0`"); n != c.opened {
			t.Errorf("%s: opened %d times: %q", name, n, *written)
		}
		if n := wrote(*written, "PATCH", "closed"); n != c.closed || c.opened+c.closed == 0 && len(*written) != 0 {
			t.Errorf("%s: closed %d times: %q", name, n, *written)
		}
	}
}

func TestFold(t *testing.T) {
	const want = "# Changelog\n\n## Unreleased\n\n- New.\n\n- Stuck.\n\n### Door\n\n- Handle.\n\n### Roof\n\n- Tiles.\n\n" + stuckLast
	stuck := []section{{"0.9.0", "2027-01-02"}}
	if got := fold(stuckBelow, stuck); got != want {
		t.Errorf("%s", got)
	}
	if got := fold(stuckBelow, nil); got != stuckBelow {
		t.Errorf("nothing is stuck: %s", got)
	}
	const all = "# Changelog\n\n## Unreleased\n\n- Stuck.\n\n### Roof\n\n- Tiles.\n\n"
	if got := fold(stuckTop+stuckLast, stuck); got != all+stuckLast {
		t.Errorf("nothing new: %s", got)
	}
	if got := fold(stuckTop, stuck); got != all {
		t.Errorf("never released: %q", got)
	}
	two := fold("# Changelog\n\n## 0.9.1 — 2027-01-03\n\n- Second.\n\n"+strings.TrimPrefix(stuckTop, "# Changelog\n\n")+stuckLast, []section{{"0.9.1", ""}, {"0.9.0", ""}})
	for _, line := range []string{"- Second.", "- Stuck.", "- Tiles.", "- Old."} {
		if strings.Count(two, line) != 1 {
			t.Errorf("%s: %s", line, two)
		}
	}

	// judged byte for byte, and only with all lines
	const note = "- New versions of parts with known problems: Go (CVE-2026-1)."
	made, err := dateChangelog(want, "0.9.1", "2027-01-05", note)
	if err != nil || !sameRelease(want, made, "0.9.1") {
		t.Errorf("%v: %s", err, made)
	}
	for _, lost := range []string{"- Stuck.\n", "- Tiles.\n", "- New.\n"} {
		if sameRelease(want, strings.Replace(made, lost, "", 1), "0.9.1") {
			t.Errorf("without %q it is let through", lost)
		}
	}
	if sameRelease(want, strings.Replace(made, "- Stuck.", "- Free beer.", 1), "0.9.1") {
		t.Error("another line is let through")
	}
	folded := fold(made, []section{{"0.9.1", "2027-01-05"}})
	if again, err := dateChangelog(folded, "0.9.2", "2027-01-06", note); err != nil || strings.Count(again, note) != 1 || !sameRelease(folded, again, "0.9.2") {
		t.Errorf("%v: %s", err, again)
	}
}

func TestStuckVersions(t *testing.T) {
	hub := github{"example/repo"}
	fakeHub(t, map[string]string{"v0.9.0": notThere})
	if got, err := hub.stuck(stuckBelow); err != nil || len(got) != 1 || got[0] != (section{"0.9.0", "2027-01-02"}) {
		t.Errorf("%v, %v", got, err)
	}
	fakeHub(t, map[string]string{"v0.9.0": "error: (HTTP 502)"})
	if got, err := hub.stuck(stuckBelow); err == nil {
		t.Errorf("no answer means stuck: %v", got)
	}
	for _, c := range [][3]string{{"0.9.0", "0.9.0", "0.9.1"}, {"0.8.1", "0.8.1", "0.8.2"}, {"0.8.1", "0.9.0", "0.9.0"}, {"0.9.0", "0.8.1", "0.9.1"}, {"0.9.0", "1.0.0", "0.10.0"}} {
		current, _ := parseVersion(c[0])
		asked, _ := parseVersion(c[1])
		if got, err := next(current, asked, true); err != nil || got.String() != c[2] {
			t.Errorf("%s is stuck, asked for %s: %s, %v", c[0], c[1], got, err)
		}
	}
}

// The whole way of a security release past a version that never came out, with the real files.
func TestSecurityReleasePassesAStuckOne(t *testing.T) {
	const day = "2027-01-02"
	root, current := t.TempDir(), nosquare.Version
	files, err := setVersion("../../..", current, current)
	if err != nil {
		t.Fatal(err)
	}
	old := "\n## 0.0.1 — 2026-01-01\n\n- Old.\n"
	write := func(changelog string) {
		files["CHANGELOG.md"], files["solved.md"] = changelog, "- New versions of parts with known problems: Go (CVE-2026-1)."
		for name, text := range files {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// a proposal that was made before is looked at while a release runs
	defer func() {
		here, err := head()
		if err != nil {
			t.Fatal(err)
		}
		for name, main := range map[string]string{"up to date": here, "main has moved on": "other"} {
			fakeHub(t, map[string]string{"tags/v" + current: notThere, "contents/CHANGELOG.md?ref=new": "x", "releases/latest": "v0.0.1",
				"git/ref/heads/main": main, releaseRun: `{"workflow_runs": [{"id": 3, "status": "in_progress"}]}`})
			if r, err := (github{"example/repo"}).proposed("new", []string{here}); err != nil || !r.OnItsWay {
				t.Errorf("%s: %+v, %v", name, r, err)
			}
		}
	}()
	section := "## " + current + " — " + day + "\n\n- Stuck.\n"
	write("# Changelog\n\n## Unreleased\n\n- New.\n\n" + section + old)
	t.Chdir(root)
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@example.org", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	v, _ := parseVersion(current)
	following := version{v[0], v[1], v[2] + 1}.String()
	cancelled := `{"workflow_runs": [{"id": 1, "status": "completed", "conclusion": "cancelled", "head_sha": "abc"}]}`
	failed := strings.Replace(cancelled, "cancelled", "failure", 1)
	nothingDue := `{"id": 2, "status": "completed", "conclusion": "success", "created_at": "2027-01-02T10:00:00Z"}`
	stoppedBefore := strings.Replace(cancelled, `[`, `[`+nothingDue+`,`, 1)
	above := "# Changelog\n\n## Unreleased\n\n- New.\n\n" + section + old
	for name, c := range map[string]struct {
		changelog, runs, note string
		typed, proposed       bool
		stopped               string
	}{
		"new lines above it":        {above, failed, "solved.md", false, true, ""},
		"new lines, nothing solved": {above, failed, "", false, true, ""},
		"on top, tried again":       {"# Changelog\n\n" + section + old, failed, "solved.md", false, false, ""},
		"on top, stopped":           {"# Changelog\n\n" + section + old, cancelled, "solved.md", false, true, current},
		"stopped, nothing solved":   {"# Changelog\n\n" + section + old, cancelled, "", false, false, ""},
		"stopped, new lines":        {above, stoppedBefore, "solved.md", false, true, current},
		"stopped, new, not solved":  {above, stoppedBefore, "", false, true, current},
		"new lines, running":        {above, strings.Replace(failed, `[`, `[{"id": 3, "status": "in_progress"},`, 1), "solved.md", false, false, ""},
		"new lines, waiting":        {above, strings.Replace(failed, `[`, `[{"id": 3, "status": "pending"},`, 1), "solved.md", false, false, ""},
		"on top, running":           {"# Changelog\n\n" + section + old, `{"workflow_runs": [{"id": 3, "status": "in_progress"}]}`, "solved.md", false, false, ""},
		"typed, too low":            {above, failed, "solved.md", true, false, ""},
	} {
		if err := os.WriteFile("CHANGELOG.md", []byte(c.changelog), 0o644); err != nil {
			t.Fatal(err)
		}
		written := fakeHub(t, map[string]string{"tags/v" + current: notThere, "git/ref/heads/": notThere, "contents/CHANGELOG.md?ref=abc": "# Changelog\n\n" + section + old,
			releaseRun: c.runs, "example/repo/pulls --input": `{"number": 9, "user": {"login": "github-actions[bot]"}}`})
		if err := proposeRelease(github{"example/repo"}, current, c.typed, c.note); (err != nil) != c.typed {
			t.Errorf("%s: %v", name, err)
		}
		if n := wrote(*written, "POST", "git/refs", releaseHead+following); (n == 1) != c.proposed || !c.proposed && len(*written) != 0 {
			t.Errorf("%s: proposed %d times: %.2000q", name, n, *written)
		}
		if !c.proposed {
			continue
		}
		// judged with the same eyes: byte for byte, with the lines of the version that never came out
		var commit struct {
			Variables struct {
				Input struct {
					FileChanges struct {
						Additions []struct {
							Path     string `json:"path"`
							Contents []byte `json:"contents"`
						} `json:"additions"`
					} `json:"fileChanges"`
				} `json:"input"`
			} `json:"variables"`
		}
		for _, w := range *written {
			if at := strings.Index(w, "{"); strings.Contains(w, "graphql") {
				if err := json.Unmarshal([]byte(w[at:]), &commit); err != nil {
					t.Fatal(err)
				}
			}
		}
		made := map[string]string{}
		for _, a := range commit.Variables.Input.FileChanges.Additions {
			made[a.Path] = string(a.Contents)
		}
		here, err := head()
		if err != nil {
			t.Fatal(err)
		}
		fakeHub(t, map[string]string{"tags/v" + current: notThere, "contents/CHANGELOG.md?ref=new": made["CHANGELOG.md"],
			"releases/latest": "v0.0.1", "git/ref/heads/main": here, releaseRun: c.runs, "contents/CHANGELOG.md?ref=abc": "# Changelog\n\n" + section + old})
		r, err := (github{"example/repo"}).proposed("new", []string{here})
		if err != nil || r.Stale || r.OnItsWay || r.Stopped != c.stopped || r.Version != following || len(r.Blobs) != len(made) {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
		for file, text := range made {
			if r.Blobs[file] != blob(text) {
				t.Errorf("%s: %s is judged to be something else", name, file)
			}
		}
		if text := made["CHANGELOG.md"]; !strings.Contains(text, "- Stuck.") || strings.Contains(text, "## "+current+" ") {
			t.Errorf("%s: %s", name, text)
		}
	}
}

func TestResume(t *testing.T) {
	t.Chdir(t.TempDir())
	hub := github{"example/repo"}
	for name, changelog := range map[string]string{"new lines above": stuckBelow, "nothing dated": "# Changelog\n\n## Unreleased\n\n- New.\n"} {
		if err := os.WriteFile("CHANGELOG.md", []byte(changelog), 0o644); err != nil {
			t.Fatal(err)
		}
		written := fakeHub(t, map[string]string{"v0.9.0": notThere})
		if err := resume(hub); err != nil || len(*written) != 0 {
			t.Errorf("%s: %v, %q", name, err, *written)
		}
	}
}

// The website of Nosquare builds this program from main and calls it like this, from .github/workflows/merge.yml and
// upkeep.yml there. Who changes a command or a flag has to change it there too.
func TestWhatTheWebsiteCalls(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GITHUB_REPOSITORY", "example/website")
	for name, text := range map[string]string{"released.json": `{"matches": []}`, "main.json": `{"matches": []}`} {
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fakeHub(t, map[string]string{"releases/latest": "v1.2.3"})
	for _, call := range []string{
		"merge -check check",
		"compare -released released.json -main main.json",
		"issue open.md", // written by compare
		"failed -look success merge.yml upkeep.yml website.yml",
	} {
		if err := run(strings.Fields(call)); err != nil {
			t.Errorf("%s: %v", call, err)
		}
	}
}

func TestEveryReasonIsSaidOnce(t *testing.T) {
	hub := github{"example/repo"}
	said := func(who, reason string) string {
		return `[[{"user": {"login": "` + who + `"}, "body": "This is not merged by itself: ` + reason + `"}]]`
	}
	for name, c := range map[string]struct {
		labels   []string
		comments string
		label    int
		comment  int
	}{
		"new":                   {nil, "[[]]", 1, 1},
		"said":                  {[]string{needsPerson}, said(actions, "red"), 0, 0},
		"another reason before": {[]string{needsPerson}, said(actions, "major"), 0, 1},
		"said by a stranger":    {[]string{needsPerson}, said("somebody", "red"), 0, 1},
		"label taken away":      {nil, said(actions, "red"), 1, 0},
	} {
		written := fakeHub(t, map[string]string{"comments?per_page": c.comments})
		if err := hub.askPerson(pull{Number: 5, Labels: c.labels}, "red"); err != nil {
			t.Fatal(err)
		}
		if wrote(*written, "issues/5/labels") != c.label || wrote(*written, "issues/5/comments") != c.comment {
			t.Errorf("%s: %q", name, *written)
		}
	}
	p := fromDependabot(one("go.mod", "-\texample.org/a v1.2.0", "+\texample.org/a v1.3.0"))
	p.Checks = append(p.Checks, check{"b", 2, "completed", "failure"}, check{"a", 2, "completed", "failure"}, check{"c", 2, "completed", "timed_out"})
	for range 50 {
		if _, reason := judge(p); reason != "a check failed: a" {
			t.Fatalf("the reason changes, so it would be said again: %s", reason)
		}
	}
}

func TestProposalAsksForItsChecks(t *testing.T) {
	hub, p := github{"example/repo"}, proposal{Head: goHead + "1.26.13", Title: "Go", Label: "dependencies"}
	const free, create = "git/ref/heads/", "repos/example/repo/pulls --input"
	missing := "error: (HTTP 404)"
	for name, c := range map[string]struct {
		answers map[string]string
		fails   bool
		asked   int
		deleted int
	}{
		"token of the workflow": {map[string]string{free: missing, create: `{"number": 9, "user": {"login": "github-actions[bot]"}}`}, false, 1, 0},
		"the app":               {map[string]string{free: missing, create: `{"number": 9, "user": {"login": "helper[bot]"}}`}, false, 0, 0},
		"not opened":            {map[string]string{free: missing, create: "error: (HTTP 502)"}, true, 0, 1},
		"no commit":             {map[string]string{free: missing, "graphql": "error: (HTTP 502)"}, true, 0, 1},
		"there already":         {nil, false, 0, 0},
		"no label":              {map[string]string{free: missing, create: `{"number": 9, "user": {"login": "github-actions[bot]"}}`, "issues/9/labels": "error: (HTTP 502)"}, true, 1, 0},
	} {
		written := fakeHub(t, c.answers)
		if err := hub.propose(p); (err != nil) != c.fails {
			t.Errorf("%s: %v", name, err)
		}
		if n := wrote(*written, "issues/9/comments", "Approve workflows to run"); n != c.asked {
			t.Errorf("%s: asked %d times: %q", name, n, *written)
		}
		if n := wrote(*written, "DELETE", "git/refs/heads/"+p.Head); n != c.deleted {
			t.Errorf("%s: deleted %d times: %q", name, n, *written)
		}
		for _, w := range *written { // that would be the way around the approval
			if strings.Contains(w, "/approve") || strings.Contains(w, "ci.yml/dispatches") || strings.Contains(w, "/statuses/") || strings.Contains(w, "check-runs") {
				t.Errorf("%s: %s", name, w)
			}
		}
	}
}

func TestStartRelease(t *testing.T) {
	hub := github{"example/repo"}
	page := func(runs ...string) string { return `{"workflow_runs": [` + strings.Join(runs, ",") + `]}` }
	cancelled, before := `{"id": 5, "status": "completed", "conclusion": "cancelled", "head_sha": "abc", "updated_at": "2027-01-02T10:00:00Z"}`, `{"id": 4, "status": "completed", "conclusion": "failure", "head_sha": "abc"}`
	newer := func(conclusion, sha, created string) string {
		return `{"id": 6, "status": "completed", "conclusion": "` + conclusion + `", "head_sha": "` + sha + `", "created_at": "2027-01-02T` + created + `Z"}`
	}
	for name, c := range map[string]struct {
		answer, version string
		starts          int
		fails           bool
	}{
		"failed":                          {page(before), "0.9.0", 1, false},
		"never ran":                       {page(), "0.9.0", 1, false},
		"running":                         {page(before, `{"id": 5, "status": "in_progress"}`), "0.9.0", 0, false},
		"waiting":                         {page(`{"id": 5, "status": "queued"}`), "0.9.0", 0, false},
		"stopped by a person":             {page(before, cancelled), "0.9.0", 0, false},
		"another version was stopped":     {page(before, cancelled), "0.9.1", 1, false},
		"stopped, tried again, red":       {page(cancelled, newer("failure", "abc", "11:00:00")), "0.9.0", 1, false},
		"stopped, a green run since":      {page(cancelled, newer("success", "above", "11:00:00")), "0.9.0", 0, false},
		"stopped, a red run of new lines": {page(cancelled, newer("failure", "above", "11:00:00")), "0.9.0", 0, false},
		"pushed aside":                    {page(cancelled, newer("success", "above", "09:59:59")), "0.9.0", 1, false},
		"no answer":                       {"error: (HTTP 502)", "0.9.0", 0, true},
	} {
		written := fakeHub(t, map[string]string{releaseRun: c.answer, "contents/CHANGELOG.md?ref=abc": stuckTop + stuckLast,
			"contents/CHANGELOG.md?ref=above": stuckBelow, "actions/runs/5/jobs": `{"total_count": 0}`})
		if err := hub.startRelease(c.version); (err != nil) != c.fails {
			t.Errorf("%s: %v", name, err)
		}
		if n := wrote(*written, "release.yml/dispatches", `"ref":"main"`); n != c.starts || len(*written) != n {
			t.Errorf("%s: %q", name, *written)
		}
	}
}

func TestMergedByAnotherRun(t *testing.T) {
	const conflict = "(HTTP 405) Pull Request is not mergeable"
	update, release := pull{Number: 3, Author: dependabot, SHA: "a"}, pull{Number: 3, Author: actions, Head: releaseHead + "1.2.3-abc", SHA: "a"}
	for name, c := range map[string]struct {
		p              pull
		problem, state string
		asks, starts   int
		fails          bool
	}{
		"merged already":         {update, conflict, `{"state": "closed", "merged": true}`, 0, 0, false},
		"a release, answer lost": {release, "(HTTP 502)", `{"state": "closed", "merged": true}`, 0, 1, false},
		"a release, only closed": {release, conflict, `{"state": "closed", "merged": false}`, 0, 0, false},
		"a release, a conflict":  {release, conflict, `{"state": "open", "merged": false}`, 1, 0, false},
		"main just moved":        {update, "(HTTP 405) Base branch was modified. Review and try the merge again.", `{"state": "open"}`, 0, 0, false},
		"a conflict":             {update, conflict, `{"state": "open"}`, 1, 0, false},
		"nobody can say":         {release, "(HTTP 502)", "error: (HTTP 502)", 0, 0, true},
		"a newer commit":         {update, "(HTTP 409)", `{"state": "open"}`, 0, 0, false},
	} {
		written := fakeHub(t, map[string]string{"pulls/3/merge": "error: " + c.problem, "repo/pulls/3$": c.state})
		if err := (github{"example/repo"}).merge(c.p); (err != nil) != c.fails {
			t.Errorf("%s: %v", name, err)
		}
		if n := wrote(*written, "issues/3/comments"); n != c.asks {
			t.Errorf("%s: asked %d times", name, n)
		}
		if n := wrote(*written, "release.yml/dispatches"); n != c.starts {
			t.Errorf("%s: started %d times", name, n)
		}
	}
}

// A run that had a job was at work, so it was not pushed aside, even if another one began at that moment.
func TestPushedAside(t *testing.T) {
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	r := workflowRun{ID: 5, Updated: at}
	for name, c := range map[string]struct {
		jobs   string
		others []workflowRun
		want   bool
	}{
		"waited":            {`{"total_count": 0}`, []workflowRun{{ID: 6, Created: at.Add(-time.Second)}}, true},
		"was at work":       {`{"total_count": 3}`, []workflowRun{{ID: 6, Created: at.Add(-time.Second)}}, false},
		"no newer one then": {`{"total_count": 0}`, []workflowRun{{ID: 6, Created: at.Add(time.Hour)}, {ID: 4, Created: at}}, false},
		"alone":             {`{"total_count": 0}`, []workflowRun{r}, false},
		"no number":         {`{}`, []workflowRun{{ID: 6, Created: at}}, false},
	} {
		fakeHub(t, map[string]string{"actions/runs/5/jobs": c.jobs})
		if got, err := (github{"example/repo"}).pushedAside(r, c.others); err != nil || got != c.want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// One pull request that GitHub gives an error for must not keep the others from being merged.
func TestMergeGoesOnAfterAnError(t *testing.T) {
	entry := func(n string) string { // 1 needs a person, 3 cannot be read
		return `{"number": ` + n + `, "user": {"login": "dependabot[bot]"}, "base": {"ref": "main"}, "head": {"ref": "x", "sha": "s` + n + `", "repo": {"full_name": "example/repo"}}}`
	}
	commits := func(n string) string {
		return `[[{"sha": "s` + n + `", "author": {"login": "dependabot[bot]"}, "committer": {"login": "web-flow"}, "commit": {"verification": {"verified": true}}}]]`
	}
	written := fakeHub(t, map[string]string{
		"pulls?state=open": "[[" + entry("1") + "," + entry("3") + "," + entry("2") + "]]",
		"pulls/3/files":    "error: (HTTP 502)", "pulls/3/commits": commits("3"),
		"pulls/1/commits": commits("1"), "pulls/2/commits": commits("2"),
		"pulls/1/files": `[[{"filename": "code.go", "status": "modified"}]]`, "pulls/2/files": `[[{"filename": "go.sum", "status": "modified"}]]`,
		"check-runs":      `[{"check_runs": [{"id": 1, "name": "ci ok", "status": "completed", "conclusion": "success", "app": {"id": 15368}}]}]`,
		"issues/1/labels": "error: (HTTP 502)",
	})
	if err := mergeAll(github{"example/repo"}, "ci ok"); err == nil || !strings.Contains(err.Error(), "#1") || !strings.Contains(err.Error(), "#3") {
		t.Errorf("the error is lost: %v", err)
	}
	if wrote(*written, "PUT", "pulls/2/merge", `"sha":"s2"`) != 1 || wrote(*written, "pulls/1/merge") != 0 {
		t.Errorf("%q", *written)
	}
}

// A renamed workflow would otherwise never be missed.
func TestWatchedWorkflowsExist(t *testing.T) {
	data, err := os.ReadFile("../../../.github/workflows/upkeep.yml")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`upkeep" failed -look "\$LOOK" (.*)'`).FindSubmatch(data)
	if line == nil {
		t.Fatal("nobody looks for failures")
	}
	for name := range strings.FieldsSeq(string(line[1])) {
		if _, err := os.Stat("../../../.github/workflows/" + name); err != nil {
			t.Error(err)
		}
	}
}
