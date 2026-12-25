package main

import (
	"fmt"
	"maps"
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

	Release proposed // only of a release
}

// proposed is what a proposal of a release has to look like when it was made from the present main.
type proposed struct {
	Released, Version string            // the version before, and the one in the pull request
	Stale             bool              // main has moved on since
	OnItsWay          bool              // a release runs or waits, so nobody knows yet what this one follows
	Stopped           string            // a version that is part of it and whose release a person has cancelled
	Blobs             map[string]string // the files that change, with the hashes that git gives them
}

type commit struct {
	SHA       string
	Author    string // taken from the address in the commit, so it proves nothing alone
	Committer string // web-flow: made and signed by GitHub, for the program that is the author
	Verified  bool
}

type file struct {
	Name   string
	Status string
	Patch  string // missing when it is very long
	Blob   string // hash of the new content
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
	stale  verdict = "stale"  // a release that main has overtaken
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
		if c.Author != p.Author || c.Committer != "web-flow" || !c.Verified {
			return person, "somebody has added a commit"
		}
	}
	if len(p.Files) == 0 {
		return person, "it changes no file"
	}
	if p.Release.OnItsWay {
		return wait, "a release is on its way"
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
	if p.Release.Stale {
		return stale, "main has moved on"
	}
	return checks(p.Checks, p.Needed)
}

func checks(all []check, needed string) (verdict, string) {
	latest := map[string]check{}
	for _, c := range all {
		latest[fmt.Sprint(c.App, " ", c.Name)] = c
	}
	names := slices.Sorted(maps.Keys(latest)) // the reason is always the same one
	for _, name := range names {
		if c := latest[name]; c.Status == "completed" && !slices.Contains([]string{"success", "skipped", "neutral"}, c.Conclusion) {
			return person, "a check failed: " + c.Name
		}
	}
	for _, name := range names {
		if c := latest[name]; c.Status != "completed" {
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
	return untried(files)
}

// The website of Nosquare is another repository with the same rules. Its website.yml checks and publishes; these are only
// used to publish.
var publishing = regexp.MustCompile(`^uses: (docker/login-action|actions/attest-build-provenance)@`)

// untried finds an action that runs with the right to write or to sign, but not in ci: a green check says nothing about
// it.
func untried(files []file) string {
	added := func(f file) (lines []string) {
		for line := range strings.Lines(f.Patch) {
			if strings.HasPrefix(line, "+") {
				lines = append(lines, strings.TrimLeft(strings.TrimSpace(line[1:]), "- "))
			}
		}
		return lines
	}
	var tried []string
	for _, f := range files {
		if f.Name == ".github/workflows/ci.yml" || f.Name == ".github/workflows/website.yml" {
			for _, line := range added(f) {
				if !publishing.MatchString(line) {
					tried = append(tried, line)
				}
			}
		}
	}
	for _, f := range files {
		switch f.Name {
		case ".github/workflows/release.yml", ".github/workflows/upkeep.yml", ".github/workflows/merge.yml",
			".github/workflows/mcp-registry.yml", ".github/workflows/pages.yml", ".github/workflows/website.yml":
			for _, line := range added(f) {
				if !slices.Contains(tried, line) {
					return "the checks do not try it: `" + line + "`"
				}
			}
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
		if !ok && strings.Contains(line, `"three": `) {
			return f.Name + ": `three` draws the picture; look at a building in the browser before you merge it"
		}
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

// release lets a patch release and one that solves a known problem through, if it changes nothing but what upkeep itself
// would change, byte for byte. New functions go out when somebody says so.
func release(p pull) string {
	before, err := parseVersion(p.Release.Released)
	if err != nil {
		return err.Error()
	}
	after, err := parseVersion(p.Release.Version)
	if err != nil {
		return err.Error()
	}
	if slices.Compare(after[:], before[:]) <= 0 {
		return fmt.Sprintf("%s does not follow %s", after, before)
	}
	if p.Release.Stopped != "" {
		return "somebody has cancelled the release of " + p.Release.Stopped + ", and this one has everything of it; merge it when that should go out"
	}
	if after[0] != before[0] || after[1] != before[1] && !slices.Contains(p.Labels, "security") {
		return "it has new functions; merge it when they should go out"
	}
	if p.Release.Stale {
		return "" // there is nothing to compare with
	}
	if len(p.Files) != len(p.Release.Blobs) {
		return fmt.Sprintf("a release changes %d files, not %d", len(p.Release.Blobs), len(p.Files))
	}
	for _, f := range p.Files {
		if f.Status != "modified" || f.Blob == "" || f.Blob != p.Release.Blobs[f.Name] {
			return "not what a release changes: " + f.Name
		}
	}
	return ""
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
