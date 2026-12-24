package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeHub answers instead of GitHub: the first answer whose key is part of the request, and an empty page otherwise. It
// returns what would have been written.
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
			if strings.Contains(request, key) {
				if problem, bad := strings.CutPrefix(answer, "error: "); bad {
					return nil, errors.New(problem)
				}
				return []byte(answer), nil
			}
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

func TestBroken(t *testing.T) {
	const release = ".github/workflows/release.yml"
	run := func(id int, path, event, conclusion string) workflowRun {
		return workflowRun{ID: id, Path: path, Event: event, Status: "completed", Conclusion: conclusion, Title: "npm_and_yarn in /viewer - Update #" + fmt.Sprint(id)}
	}
	running := run(3, release, "push", "")
	running.Status = "in_progress"
	other := run(2, dependabotUpdates, "dynamic", "success")
	other.Title = "docker in /. - Update #2"
	for name, c := range map[string]struct {
		runs []workflowRun
		want string
	}{
		"nothing":            {nil, ""},
		"works":              {[]workflowRun{run(1, release, "push", "success")}, ""},
		"failed":             {[]workflowRun{run(1, release, "push", "success"), run(2, release, "workflow_dispatch", "failure")}, "release.yml"},
		"works again":        {[]workflowRun{run(2, release, "push", "success"), run(1, release, "push", "failure")}, ""},
		"too slow":           {[]workflowRun{run(1, release, "schedule", "timed_out")}, "release.yml"},
		"cannot start":       {[]workflowRun{run(1, release, "schedule", "startup_failure")}, "release.yml"},
		"skipped since":      {[]workflowRun{run(1, release, "workflow_run", "failure"), run(2, release, "workflow_run", "skipped")}, "release.yml"},
		"cancelled since":    {[]workflowRun{run(1, release, "workflow_run", "failure"), run(2, release, "workflow_run", "cancelled")}, "release.yml"},
		"running since":      {[]workflowRun{run(1, release, "push", "failure"), running}, "release.yml"},
		"a fork, red":        {[]workflowRun{run(1, release, "push", "success"), run(2, release, "pull_request", "failure")}, ""},
		"a fork, green":      {[]workflowRun{run(1, release, "push", "failure"), run(2, release, "pull_request", "success")}, "release.yml"},
		"a fork, target":     {[]workflowRun{run(1, release, "push", "failure"), run(2, release, "pull_request_target", "success")}, "release.yml"},
		"Dependabot":         {[]workflowRun{run(1, dependabotUpdates, "dynamic", "failure"), other}, "Dependabot: npm_and_yarn in /viewer"},
		"Dependabot, solved": {[]workflowRun{run(1, dependabotUpdates, "dynamic", "failure"), run(3, dependabotUpdates, "dynamic", "success")}, ""},
	} {
		var names []string
		for _, r := range broken(c.runs) {
			names = append(names, r.name())
		}
		if got := strings.Join(names, ", "); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	strange := workflowRun{Path: dependabotUpdates, Title: "npm for `x` | @a\n## [b](c) <img> - Update #1"}
	if text := failureText([]workflowRun{strange}); strings.Contains(text, "## ") || strings.Contains(text, "<") || strings.Contains(text, "](") || strings.Count(text, "`") != 4 {
		t.Errorf("a title changes the issue: %s", text)
	}
}

func TestReportFailures(t *testing.T) {
	now := time.Date(2027, 1, 15, 4, 0, 0, 0, time.UTC)
	red := `[{"workflow_runs": [{"id": 1, "path": ".github/workflows/release.yml", "event": "push", "status": "completed", "conclusion": "failure", "html_url": "https://example.org/1"}]}]`
	hub := github{"example/repo"}

	written := fakeHub(t, map[string]string{"release.yml/runs?branch=main&created=%3E%3D2027-01-01": red, "releases/latest": "v1.2.3"})
	if err := hub.reportFailures([]string{"release.yml"}, "success", now); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 || wrote(*written, "POST repos/example/repo/issues ", failures.title, "`release.yml`", "https://example.org/1") != 1 {
		t.Errorf("a failure: %q", *written)
	}

	written = fakeHub(t, map[string]string{"release.yml/runs?branch=v1.2.3": red, "releases/latest": "v1.2.3"})
	if err := hub.reportFailures([]string{"release.yml"}, "success", now); err != nil || len(*written) != 1 {
		t.Errorf("a failure on the tag: %q, %v", *written, err)
	}

	open := `[[{"number": 7, "title": "` + failures.title + `", "body": "old"}, {"number": 8, "title": "` + problems.title + `", "body": "other"}]]`
	written = fakeHub(t, map[string]string{"issues?state=open": open, "releases/latest": "v1.2.3"})
	if err := hub.reportFailures([]string{"release.yml"}, "success", now); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 2 || wrote(*written, "issues/7/comments", failures.done) != 1 || wrote(*written, "PATCH", "issues/7 ", "closed") != 1 {
		t.Errorf("all is well again: %q", *written)
	}

	t.Setenv("GITHUB_RUN_ID", "42")
	for _, look := range []string{"failure", "cancelled", "skipped", ""} {
		written = fakeHub(t, map[string]string{"releases/latest": "v1.2.3"})
		if err := hub.reportFailures([]string{"upkeep.yml"}, look, now); err != nil {
			t.Fatal(err)
		}
		if wrote(*written, "`upkeep.yml`", "actions/runs/42") != 1 {
			t.Errorf("looking was %q: %q", look, *written)
		}
	}

	written = fakeHub(t, map[string]string{"releases/latest": "v1.2.3", "actions/runs?": "error: (HTTP 502)", "issues?state=open": open})
	if err := hub.reportFailures(nil, "success", now); err == nil || len(*written) != 0 {
		t.Errorf("without an answer nothing is known, but the issue was touched: %q", *written)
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
	for name, c := range map[string]struct {
		answer string
		starts int
		fails  bool
	}{
		"failed":    {`[{"workflow_runs": [{"status": "completed", "conclusion": "failure"}]}]`, 1, false},
		"never ran": {`[{"workflow_runs": []}]`, 1, false},
		"running":   {`[{"workflow_runs": [{"status": "completed"}, {"status": "in_progress"}]}]`, 0, false},
		"waiting":   {`[{"workflow_runs": [{"status": "queued"}]}]`, 0, false},
		"no answer": {"error: (HTTP 502)", 0, true},
	} {
		written := fakeHub(t, map[string]string{"release.yml/runs": c.answer})
		if err := hub.startRelease("1.2.3"); (err != nil) != c.fails {
			t.Errorf("%s: %v", name, err)
		}
		if n := wrote(*written, "release.yml/dispatches", `"ref":"main"`); n != c.starts || len(*written) != n {
			t.Errorf("%s: %q", name, *written)
		}
	}
}

// One pull request that GitHub gives an error for must not keep the others from being merged.
func TestMergeGoesOnAfterAnError(t *testing.T) {
	entry := func(n string) string {
		return `{"number": ` + n + `, "user": {"login": "dependabot[bot]"}, "base": {"ref": "main"}, "head": {"ref": "x", "sha": "s` + n + `", "repo": {"full_name": "example/repo"}}}`
	}
	commits := func(n string) string {
		return `[[{"sha": "s` + n + `", "author": {"login": "dependabot[bot]"}, "committer": {"login": "web-flow"}, "commit": {"verification": {"verified": true}}}]]`
	}
	written := fakeHub(t, map[string]string{
		"pulls?state=open": "[[" + entry("1") + "," + entry("2") + "]]",
		"pulls/1/commits":  commits("1"), "pulls/2/commits": commits("2"),
		"pulls/1/files": `[[{"filename": "code.go", "status": "modified"}]]`, "pulls/2/files": `[[{"filename": "go.sum", "status": "modified"}]]`,
		"check-runs":      `[{"check_runs": [{"id": 1, "name": "ci ok", "status": "completed", "conclusion": "success", "app": {"id": 15368}}]}]`,
		"issues/1/labels": "error: (HTTP 502)",
	})
	if err := mergeAll(github{"example/repo"}, "ci ok"); err == nil || !strings.Contains(err.Error(), "#1") {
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
