package main

import (
	"cmp"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

type workflowRuns struct {
	Runs []workflowRun `json:"workflow_runs"`
}

type workflowRun struct {
	ID         int       `json:"id"`
	Path       string    `json:"path"`
	Title      string    `json:"display_title"`
	Event      string    `json:"event"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	URL        string    `json:"html_url"`
	Created    time.Time `json:"created_at"`
}

const dependabotUpdates = "dynamic/dependabot/dependabot-updates"

// since is the beginning of the time that counts, as GitHub searches for it. Everything watched runs once a week or more.
func since(now time.Time) string {
	return "%3E%3D" + now.AddDate(0, 0, -14).UTC().Format(time.DateOnly)
}

var (
	updateNumber = regexp.MustCompile(` - Update #\d+$`)
	notPlain     = regexp.MustCompile(`[^\w@.,+~:/ -]`)
)

// broken returns the last run of each workflow that came to a result, where that was a failure. Dependabot has one
// workflow for all its work, so there every task counts for itself. Runs of a pull request are the matter of that pull
// request; one from a fork could otherwise report a failure here, as its branch may be called main too. A run that was
// skipped or cancelled says nothing: most of them had nothing to do or were overtaken.
func broken(runs []workflowRun) []workflowRun {
	runs = slices.Clone(runs)
	slices.SortFunc(runs, func(a, b workflowRun) int { return -cmp.Compare(a.ID, b.ID) })
	seen := map[string]bool{}
	var failed []workflowRun
	for _, r := range runs {
		if strings.HasPrefix(r.Event, "pull_request") || r.Status != "completed" {
			continue
		}
		bad := slices.Contains([]string{"failure", "timed_out", "startup_failure"}, r.Conclusion)
		if !bad && r.Conclusion != "success" {
			continue
		}
		key := r.name()
		if !seen[key] && bad {
			failed = append(failed, r)
		}
		seen[key] = true
	}
	slices.SortFunc(failed, func(a, b workflowRun) int { return cmp.Compare(a.name(), b.name()) })
	return failed
}

func (r workflowRun) name() string {
	if r.Path == dependabotUpdates {
		return "Dependabot: " + notPlain.ReplaceAllString(updateNumber.ReplaceAllString(r.Title, ""), "")
	}
	return strings.TrimPrefix(r.Path, ".github/workflows/")
}

// failureText is the text of the issue about failed runs, or "".
func failureText(failed []workflowRun) string {
	if len(failed) == 0 {
		return ""
	}
	var rows []string
	for _, r := range failed {
		rows = append(rows, fmt.Sprintf("| `%s` | %s | %s |", r.name(), r.Created.UTC().Format(time.DateOnly), r.URL))
	}
	return "These ran by themselves and failed the last time. Until they work, fixes may not come in or not go out. " +
		"Most of them run again within a day. If one stays here, open its run and read the red step.\n\n" +
		"| What | Day | Run |\n|---|---|---|\n" + strings.Join(rows, "\n") +
		"\n\nThe workflow `upkeep` keeps this issue up to date and closes it.\n"
}

// reportFailures looks at the workflows named here, on main and on the tag of the newest release, and at Dependabot. look
// is the result of the job before this one, whose own run is not over yet.
func (hub github) reportFailures(workflows []string, look string, now time.Time) error {
	tag, err := hub.text("repos/"+hub.repo+"/releases/latest", "--jq", ".tag_name")
	if err != nil {
		return err
	}
	var paths []string
	for _, name := range workflows {
		if look != "success" && name == "upkeep.yml" {
			continue // reported below
		}
		for _, branch := range []string{"main", tag} {
			paths = append(paths, "actions/workflows/"+name+"/runs?branch="+branch)
		}
	}
	paths = append(paths, "actions/runs?branch=main&event=dynamic")
	var runs []workflowRun
	for _, path := range paths {
		pages, err := get[workflowRuns](hub, path+"&created="+since(now)+"&per_page=100")
		if err != nil {
			return err
		}
		for _, page := range pages {
			for _, r := range page.Runs {
				if r.Event != "dynamic" || r.Path == dependabotUpdates {
					runs = append(runs, r)
				}
			}
		}
	}
	failed := broken(runs)
	if look != "success" {
		failed = append(failed, workflowRun{Path: "upkeep.yml", Created: now,
			URL: "https://github.com/" + hub.repo + "/actions/runs/" + os.Getenv("GITHUB_RUN_ID")})
	}
	text := failureText(failed)
	fmt.Print(text)
	return hub.keepIssue(failures, text)
}
