package main

import (
	"cmp"
	"fmt"
	"maps"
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
	Branch     string    `json:"head_branch"` // or the tag
	SHA        string    `json:"head_sha"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	URL        string    `json:"html_url"`
	Attempt    int       `json:"run_attempt"`
	Created    time.Time `json:"created_at"`
	Updated    time.Time `json:"updated_at"`
}

const dependabotUpdates = "dynamic/dependabot/dependabot-updates"

// The workflow houses looks at other houses every week. That these are fine says nothing about the one that was not.
const otherEveryTime = ".github/workflows/houses.yml"

// dependabotDays is how far to look back for Dependabot: some of its tasks run once a month. The other workflows are
// asked for their last results, however old these are.
const dependabotDays = 35

var (
	updateNumber = regexp.MustCompile(` - Update #\d+$`)
	notPlain     = regexp.MustCompile(`[^\w@.,+~:/ -]`)
)

func (r workflowRun) name() string {
	if r.Path == dependabotUpdates {
		return "Dependabot: " + notPlain.ReplaceAllString(updateNumber.ReplaceAllString(r.Title, ""), "")
	}
	return strings.TrimPrefix(r.Path, ".github/workflows/") + " on " + notPlain.ReplaceAllString(r.Branch, "")
}

// page is the address of the run. One that was started again has the same number but failed anew, so it is another one.
func (r workflowRun) page() string {
	if r.Attempt > 1 {
		return fmt.Sprintf("%s/attempts/%d", r.URL, r.Attempt)
	}
	return r.URL
}

// lastResults returns the last run of each workflow that came to a result, by name. main and a tag count apart: that main
// is green says nothing about what a tag should have published. Dependabot has one workflow for all its work, so there
// every task counts for itself. Runs of a pull request are the matter of that pull request; one from a fork could
// otherwise report a failure here or hide one, as its branch may be called main too. A run that was skipped or cancelled
// says nothing: most of them had nothing to do or were overtaken.
func lastResults(runs []workflowRun) map[string]workflowRun {
	last := map[string]workflowRun{}
	for _, r := range runs {
		if strings.HasPrefix(r.Event, "pull_request") || r.Status != "completed" || r.Conclusion != "success" && !r.failed() {
			continue
		}
		if r.Path == otherEveryTime && r.Event == "schedule" && !r.failed() {
			continue // only somebody who looks at the same houses again settles it
		}
		if before, there := last[r.name()]; !there || before.ID < r.ID {
			last[r.name()] = r
		}
	}
	return last
}

func (r workflowRun) failed() bool {
	return slices.Contains([]string{"failure", "timed_out", "startup_failure"}, r.Conclusion)
}

// failure is a row of the issue about what failed. The issue is also the memory: a row stays until something says that it
// is over, not until the run has become old.
type failure struct{ name, day, url string }

func (f failure) String() string { return fmt.Sprintf("| `%s` | %s | %s |", f.name, f.day, f.url) }

var failureRow = regexp.MustCompile("(?m)^\\| `([^`\n]+)` \\| ([0-9-]+) \\| (\\S+) \\|\r?$")

func readFailures(body string) map[string]failure {
	rows := map[string]failure{}
	for _, m := range failureRow.FindAllStringSubmatch(body, -1) {
		rows[m[1]] = failure{m[1], m[2], m[3]}
	}
	return rows
}

// failureText is the text of the issue, or "".
func failureText(failed map[string]failure) string {
	if len(failed) == 0 {
		return ""
	}
	var rows []string
	for _, name := range slices.Sorted(maps.Keys(failed)) {
		rows = append(rows, failed[name].String())
	}
	return "These ran by themselves and failed the last time. Until they work, fixes may not come in or not go out. " +
		"Most of them run again within a day. If one stays here, open its run and read the red step. " +
		"`houses.yml` looks at other houses every week, so it stays here until somebody has started it by hand with the same first number and it was green.\n\n" +
		"| What | Day | Run |\n|---|---|---|\n" + strings.Join(rows, "\n") +
		"\n\nA release stands here when the changelog has its version and nothing came out. It is started again, unless somebody " +
		"has cancelled it or new lines wait above it; then the next release takes its lines along.\n\n" +
		"The workflow `upkeep` keeps this issue up to date and closes it. Something that will never run again you can settle by " +
		"closing it yourself; what fails after that comes back, and so does a release that is not out.\n"
}

const releaseRow = "release of "

// reportFailures looks at the workflows named here, on main and on the tag of the newest release, at Dependabot, and at
// versions in the changelog that never came out. look is the result of the job before this one, whose own run is not over
// yet.
func (hub github) reportFailures(workflows []string, look, changelog string, now time.Time) error {
	tag, err := hub.text("repos/"+hub.repo+"/releases/latest", "--jq", ".tag_name")
	if err != nil {
		return err
	}
	runs, err := hub.results(workflows, tag, now)
	if err != nil {
		return err
	}
	stuck, err := hub.stuck(changelog)
	if err != nil {
		return err
	}
	known, settled, err := hub.knownFailures()
	if err != nil {
		return err
	}
	last := lastResults(runs)
	failed := map[string]failure{}
	for name, f := range known {
		_, seen := last[name]
		_, branch, there := strings.Cut(name, ".yml on ")
		if !seen && !strings.HasPrefix(name, releaseRow) && (!there || branch == "main" || branch == tag) {
			failed[name] = f // nothing newer is known
		}
	}
	for name, r := range last {
		if r.failed() && !settled[r.page()] {
			failed[name] = failure{name, r.Created.UTC().Format(time.DateOnly), r.page()}
		}
	}
	if look != "success" {
		const name = "upkeep.yml on main"
		failed[name] = failure{name, now.UTC().Format(time.DateOnly), hub.page("actions/runs/" + os.Getenv("GITHUB_RUN_ID"))}
	}
	if len(stuck) > 0 {
		onItsWay, _, err := hub.releaseStates(stuck)
		if err != nil {
			return err
		}
		for _, s := range stuck {
			name := releaseRow + s.version
			// one that has just been started is no news, but does not settle the matter either
			if _, before := known[name]; before || !onItsWay {
				failed[name] = failure{name, s.day, hub.page("actions/workflows/release.yml")}
			}
		}
	}
	text := failureText(failed)
	fmt.Print(text)
	return hub.keepIssue(failures, text)
}

func (hub github) page(path string) string { return "https://github.com/" + hub.repo + "/" + path }

// results asks GitHub for the newest runs, by the event that started them. Together in one list, strangers could push a
// failure out of it: with pull requests from a branch called main, or with the runs of merge that every end of ci starts
// and that are skipped. So for these only results are asked for.
func (hub github) results(workflows []string, tag string, now time.Time) ([]workflowRun, error) {
	var runs []workflowRun
	for _, name := range workflows {
		for _, branch := range []string{"main", tag} {
			queries := []string{"push&per_page=100", "workflow_dispatch&per_page=100"}
			if branch == "main" {
				queries = append(queries, "schedule&per_page=100")
				for _, result := range []string{"success", "failure", "timed_out", "startup_failure"} {
					queries = append(queries, "workflow_run&per_page=1&status="+result)
				}
			}
			for _, query := range queries {
				page, err := getOne[workflowRuns](hub, "actions/workflows/"+name+"/runs?branch="+branch+"&event="+query)
				if err != nil {
					return nil, err
				}
				runs = append(runs, page.Runs...)
			}
		}
	}
	since := now.AddDate(0, 0, -dependabotDays).UTC().Format(time.DateOnly)
	pages, err := get[workflowRuns](hub, "actions/runs?branch=main&event=dynamic&actor=dependabot%5Bbot%5D&created=%3E%3D"+since+"&per_page=100")
	if err != nil {
		return nil, err
	}
	for _, page := range pages {
		for _, r := range page.Runs {
			if r.Path == dependabotUpdates {
				runs = append(runs, r)
			}
		}
	}
	return runs, nil
}

// knownFailures reads the rows of the open issue, and the runs in closed ones. A run in a closed one is settled: either it
// worked later, or a person has closed the issue.
func (hub github) knownFailures() (known map[string]failure, settled map[string]bool, err error) {
	settled = map[string]bool{}
	for _, state := range []string{"open", "closed"} {
		pages, err := get[[]struct {
			Title string `json:"title"`
			Body  string `json:"body"`
		}](hub, issuesOf(failures, state))
		if err != nil {
			return nil, nil, err
		}
		for _, i := range slices.Concat(pages...) {
			if i.Title != failures.title {
				continue
			}
			rows := readFailures(i.Body)
			if state == "open" {
				known = rows
				continue
			}
			for _, f := range rows {
				settled[f.url] = true
			}
		}
	}
	return known, settled, nil
}

// state is how far the release of a version is that is not out.
type state string

const (
	running state = "running"
	stopped state = "stopped" // somebody has cancelled it, or it ran out of time
	over    state = "over"    // failed, or never started
)

// releaseState looks at the runs of the release. While one runs or waits, a version without a tag is on its way, whatever
// stands on top of the changelog by now. Otherwise the last run that was about this version decides.
func (hub github) releaseState(version string) (state, error) {
	page, err := getOne[workflowRuns](hub, "actions/workflows/release.yml/runs?branch=main&per_page=100")
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(page.Runs, func(r workflowRun) bool { return r.Status != "completed" }) {
		return running, nil
	}
	slices.SortFunc(page.Runs, func(a, b workflowRun) int { return -cmp.Compare(a.ID, b.ID) })
	for _, r := range page.Runs {
		if r.Conclusion == "success" || r.Conclusion == "skipped" {
			continue // the version has no tag, so there was nothing to do
		}
		changelog, err := hub.text("-H", "Accept: application/vnd.github.raw", "repos/"+hub.repo+"/contents/CHANGELOG.md?ref="+r.SHA)
		if err != nil {
			return "", err
		}
		if top := topRelease(changelog); top == "" {
			continue
		} else if top != version {
			return over, nil // before the time of this version
		}
		if r.Conclusion != "cancelled" {
			return over, nil
		}
		if aside, err := hub.pushedAside(r, page.Runs); err != nil {
			return "", err
		} else if !aside {
			return stopped, nil
		}
	}
	return over, nil
}

// pushedAside tells whether GitHub has cancelled a waiting run because a newer one of the same group came: it never had a
// job, and it ended when the other one began. In doubt a person has done it.
func (hub github) pushedAside(r workflowRun, all []workflowRun) (bool, error) {
	if !slices.ContainsFunc(all, func(n workflowRun) bool { return n.ID > r.ID && n.Created.Sub(r.Updated).Abs() < 10*time.Second }) {
		return false, nil
	}
	jobs, err := getOne[struct {
		Total *int `json:"total_count"`
	}](hub, fmt.Sprintf("actions/runs/%d/jobs", r.ID))
	return jobs.Total != nil && *jobs.Total == 0, err
}

// releaseStates sums up the versions that are not out: whether one is on its way, and which one a person has stopped.
func (hub github) releaseStates(stuck []section) (onItsWay bool, stoppedVersion string, err error) {
	for _, s := range stuck {
		state, err := hub.releaseState(s.version)
		if err != nil {
			return false, "", err
		}
		onItsWay = onItsWay || state == running
		if state == stopped && stoppedVersion == "" {
			stoppedVersion = s.version
		}
	}
	return onItsWay, stoppedVersion, nil
}
