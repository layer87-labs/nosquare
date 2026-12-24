package main

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	dependabot  = "dependabot[bot]"
	actions     = "github-actions[bot]"
	actionsApp  = 15368
	releaseHead = "chore/release-"
	goHead      = "chore/go-"
)

// own are the accounts under which upkeep opens pull requests: the token of a workflow, and the app of the repository if
// it has one.
func own(login string) bool {
	return login == actions || login != "" && login == os.Getenv("UPKEEP_BOT")
}

// pull is what decides whether a pull request may be merged without a person.
type pull struct {
	Number int
	Author string
	Fork   bool
	Draft  bool
	Base   string
	Head   string // name of the branch
	SHA    string
	Labels []string

	Commits []commit
	Files   []file
	Checks  []check // oldest first
	Needed  string  // the check that has to be green in any case

	Released, Version string // of a release: the version before, and the one in the pull request
}

type commit struct {
	SHA      string
	Author   string
	Verified bool
}

type file struct {
	Name   string
	Status string
	Patch  string // missing when it is very long
}

type check struct {
	Name       string
	App        int
	Status     string
	Conclusion string
}

type verdict string

const (
	merge  verdict = "merge"
	wait   verdict = "wait"   // checks are not through yet
	person verdict = "person" // somebody has to look
	ignore verdict = "ignore" // not ours
)

// judge decides. In doubt a person looks. It trusts nothing but what GitHub itself vouches for: who opened the pull
// request, who signed each commit, which files change, and the checks of exactly this commit.
func judge(p pull) (verdict, string) {
	if p.Author != dependabot && !own(p.Author) {
		return ignore, "opened by a person"
	}
	if p.Fork || p.Base != "main" || p.Draft {
		return ignore, "not a pull request for main from this repository"
	}
	if len(p.Commits) == 0 || p.Commits[len(p.Commits)-1].SHA != p.SHA {
		return wait, "it is just changing"
	}
	for _, c := range p.Commits {
		if c.Author != p.Author || !c.Verified {
			return person, "somebody has added a commit"
		}
	}
	if len(p.Files) == 0 {
		return person, "it changes no file"
	}
	var reason string
	switch {
	case p.Author == dependabot:
		reason = update(p.Files)
	case strings.HasPrefix(p.Head, releaseHead):
		reason = release(p)
	case strings.HasPrefix(p.Head, goHead):
		reason = newGo(p.Files)
	default:
		reason = "an unknown kind of pull request"
	}
	if reason != "" {
		return person, reason
	}
	return checks(p.Checks, p.Needed)
}

func checks(all []check, needed string) (verdict, string) {
	latest := map[string]check{}
	for _, c := range all {
		latest[fmt.Sprint(c.App, " ", c.Name)] = c
	}
	for _, c := range latest {
		if c.Status == "completed" && !slices.Contains([]string{"success", "skipped", "neutral"}, c.Conclusion) {
			return person, "a check failed: " + c.Name
		}
	}
	for _, c := range latest {
		if c.Status != "completed" {
			return wait, "a check is running: " + c.Name
		}
	}
	if latest[fmt.Sprint(actionsApp, " ", needed)].Conclusion != "success" {
		return wait, "the check has not run: " + needed
	}
	return merge, ""
}

// step is one line that names something with a version. Lines with the same what are the same thing.
type step struct{ what, major string }

var (
	goModule = regexp.MustCompile(`^(?:require )?\s*([\w./~-]+) v(\d+)\.\S+( // indirect)?$`)
	npm      = regexp.MustCompile(`^(\s+"[@\w./-]+": ")[~^]?(\d+)\.[\d.]+",?$`)
	action   = regexp.MustCompile(`^(\s*(?:- )?uses: [\w.-]+/[\w./-]+@)[0-9a-f]{40} # v?(\d+)[\d.]*$`)
	image    = regexp.MustCompile(`^(\s*image: |FROM (?:--platform=\$BUILDPLATFORM )?)([a-z0-9./-]+)(?::(\d*)([\w.-]*))?@sha256:[0-9a-f]{64}( AS [a-z]+)?$`)
	numbers  = regexp.MustCompile(`^[\d.]*`)
)

func goStep(line string) (step, bool) {
	m := goModule.FindStringSubmatch(line)
	if m == nil {
		return step{}, false
	}
	return step{m[1] + m[3], m[2]}, true
}

func npmStep(line string) (step, bool) {
	m := npm.FindStringSubmatch(line)
	// the picture of a building depends on three, and it has never had a major version
	if m == nil || strings.TrimSpace(m[1]) == `"three": "` {
		return step{}, false
	}
	return step{m[1], m[2]}, true
}

func actionStep(line string) (step, bool) {
	m := action.FindStringSubmatch(line)
	if m == nil {
		return step{}, false
	}
	return step{m[1], m[2]}, true
}

func imageStep(line string) (step, bool) {
	m := image.FindStringSubmatch(line)
	if m == nil {
		return step{}, false
	}
	return step{m[1] + m[2] + ":" + numbers.ReplaceAllString(m[4], "") + m[5], m[3]}, true
}

// update says why an update of dependencies needs a person, or "". Every changed line has to be a known kind of line in
// a known file, name the same thing as before, and stay within the major version. So nothing else can come along: no
// other action, no permission, no script, no new direct dependency.
func update(files []file) string {
	for _, f := range files {
		if f.Status != "modified" {
			return f.Name + " is " + f.Status
		}
		var read func(string) (step, bool)
		switch dir, base := path.Split(f.Name); {
		case f.Name == "go.sum", f.Name == "viewer/package-lock.json", f.Name == "site/package-lock.json":
			continue // belongs to the file beside it; ci fails when it does not fit
		case f.Name == "go.mod":
			read = goStep
		case f.Name == "viewer/package.json", f.Name == "site/package.json":
			read = npmStep
		case dir == ".github/workflows/" && path.Ext(base) == ".yml":
			read = actionStep
		case base == "Dockerfile", dir == "deploy/compose/":
			read = imageStep
		default:
			return "it changes " + f.Name
		}
		if reason := sameThings(f, read); reason != "" {
			return reason
		}
	}
	return ""
}

func sameThings(f file, read func(string) (step, bool)) string {
	before, after := map[string][]string{}, map[string][]string{}
	for line := range strings.Lines(f.Patch) {
		line = strings.TrimRight(line, "\n")
		if line == "" || line[0] != '+' && line[0] != '-' {
			continue
		}
		s, ok := read(line[1:])
		if !ok {
			return fmt.Sprintf("%s: `%s`", f.Name, strings.TrimSpace(line[1:]))
		}
		if line[0] == '-' {
			before[s.what] = append(before[s.what], s.major)
		} else {
			after[s.what] = append(after[s.what], s.major)
		}
	}
	if len(before)+len(after) == 0 {
		return f.Name + ": the change cannot be read"
	}
	indirect := func(what string) bool { return strings.HasSuffix(what, " // indirect") }
	for what, majors := range after {
		old := before[what]
		if len(old) == 0 && indirect(what) {
			continue // brought along; the job lint finds a new licence
		}
		if len(old) != len(majors) {
			return fmt.Sprintf("%s: new is `%s`", f.Name, strings.TrimSpace(what))
		}
		if !slices.Equal(old, majors) {
			return fmt.Sprintf("%s: a new major version of `%s`", f.Name, strings.TrimSpace(what))
		}
	}
	for what := range before {
		if len(after[what]) == 0 && !indirect(what) {
			return fmt.Sprintf("%s: gone is `%s`", f.Name, strings.TrimSpace(what))
		}
	}
	return ""
}

// release lets a patch release and one that solves a known problem through. New functions go out when somebody says so.
func release(p pull) string {
	for _, f := range p.Files {
		if f.Status != "modified" || f.Name != "CHANGELOG.md" && !carriesVersion(f.Name) {
			return "a release does not change " + f.Name
		}
	}
	before, err := parseVersion(p.Released)
	if err != nil {
		return err.Error()
	}
	after, err := parseVersion(p.Version)
	if err != nil {
		return err.Error()
	}
	if slices.Compare(after[:], before[:]) <= 0 {
		return fmt.Sprintf("%s does not follow %s", after, before)
	}
	if after[0] == before[0] && (after[1] == before[1] || slices.Contains(p.Labels, "security")) {
		return ""
	}
	return "it has new functions; merge it when they should go out"
}

func carriesVersion(name string) bool {
	return slices.ContainsFunc(places, func(p place) bool {
		base, end, deep := strings.Cut(p.glob, "/**/")
		return name == p.glob || deep && strings.HasPrefix(name, base+"/") && strings.HasSuffix(name, "/"+end)
	})
}

var goLine = regexp.MustCompile(`^(?:go |FROM --platform=\$BUILDPLATFORM golang:)(\d+\.\d+)\.\d+(?:-alpine@sha256:[0-9a-f]{64} AS build)?$`)

func newGo(files []file) string {
	minor := map[string]bool{}
	for _, f := range files {
		if f.Status != "modified" || f.Name != "go.mod" && f.Name != "Dockerfile" {
			return "a new version of Go does not change " + f.Name
		}
		for line := range strings.Lines(f.Patch) {
			line = strings.TrimRight(line, "\n")
			if line == "" || line[0] != '+' && line[0] != '-' {
				continue
			}
			m := goLine.FindStringSubmatch(line[1:])
			if m == nil {
				return fmt.Sprintf("%s: `%s`", f.Name, line[1:])
			}
			minor[m[1]] = true
		}
	}
	if len(minor) != 1 {
		return "a new minor version of Go"
	}
	return ""
}
