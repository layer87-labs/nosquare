// Command upkeep does the work on this repository that nobody should have to think of. The workflows upkeep, merge and
// release start it, always from main and never with code of a pull request.
//
//	upkeep merge [-check "ci ok"]             merges updates and patch releases that need no person
//	upkeep go                                 proposes the newest patch version of Go
//	upkeep compare -released a.json,b.json -main c.json,d.json
//	                                          what a release would solve, and what is still open (reports of grype)
//	upkeep issue text.md                      keeps the one issue about open problems
//	upkeep waiting                            fails when the changelog has nothing to release
//	upkeep release -version 1.2.3 [-typed] [-note f]
//	                                          proposes a release; typed: a person has asked for this version
//	upkeep resume                             starts the release again that is due and did not come out
//	upkeep failed [-look success] ci.yml …    keeps the one issue about these workflows and Dependabot, when they failed
//	upkeep due                                prints the version that is ready to be released, or nothing
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("what?")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	needed := flags.String("check", "ci ok", "the check that has to be green")
	released := flags.String("released", "", "reports about the release")
	main := flags.String("main", "", "reports about main")
	asked := flags.String("version", "", "version to release")
	typed := flags.Bool("typed", false, "a person has asked for this version")
	note := flags.String("note", "", "file with a note about security")
	look := flags.String("look", "success", "result of the job before, of the same run")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	hub := github{os.Getenv("GITHUB_REPOSITORY")}
	if hub.repo == "" && args[0] != "compare" {
		return errors.New("GITHUB_REPOSITORY is not set")
	}
	switch args[0] {
	case "merge":
		return mergeAll(hub, *needed)
	case "go":
		return proposeGo(hub)
	case "compare":
		return compare(*released, *main)
	case "issue":
		text, err := os.ReadFile(flags.Arg(0))
		if err != nil {
			return err
		}
		return hub.keepIssue(problems, string(text))
	case "failed":
		changelog, err := os.ReadFile("CHANGELOG.md")
		if err != nil && !errors.Is(err, os.ErrNotExist) { // the website has none
			return err
		}
		return hub.reportFailures(flags.Args(), *look, string(changelog), time.Now())
	case "resume":
		return resume(hub)
	case "release":
		return proposeRelease(hub, *asked, *typed, *note)
	case "waiting":
		changelog, err := os.ReadFile("CHANGELOG.md")
		if err != nil {
			return err
		}
		if _, waiting, _ := split(string(changelog)); waiting == "" {
			return errors.New("nothing to release")
		}
		return nil
	case "due":
		return due(hub)
	}
	return fmt.Errorf("unknown: %s", args[0])
}

// compare writes solved.md and open.md; an empty file means there is nothing to say.
func compare(released, main string) error {
	read := func(names string) (map[string]finding, error) {
		var reports [][]byte
		for name := range strings.SplitSeq(names, ",") {
			data, err := os.ReadFile(name)
			if err != nil {
				return nil, err
			}
			reports = append(reports, data)
		}
		return fixable(reports...)
	}
	before, err := read(released)
	if err != nil {
		return err
	}
	now, err := read(main)
	if err != nil {
		return err
	}
	if err := os.WriteFile("solved.md", []byte(solved(before, now)), 0o644); err != nil {
		return err
	}
	return os.WriteFile("open.md", []byte(open(now, time.Now())), 0o644)
}

func proposeRelease(hub github, asked string, typed bool, noteFile string) error {
	var note string
	if noteFile != "" {
		text, err := os.ReadFile(noteFile)
		if err != nil {
			return err
		}
		note = strings.TrimSpace(string(text))
	}
	changelog, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		return err
	}
	stuck, err := hub.stuck(string(changelog))
	if err != nil {
		return err
	}
	onItsWay, stoppedVersion, err := hub.releaseStates(stuck)
	if err != nil {
		return err
	}
	if onItsWay { // also with new lines above it: a version without a tag is not stuck before its release is over
		fmt.Println("a release is on its way")
		return nil
	}
	// The version on top comes out with everything on main, solved problems too. Only if somebody has stopped it, it will not.
	if top := topRelease(string(changelog)); top != "" && len(stuck) > 0 && (stoppedVersion != top || note == "") {
		fmt.Println(top, "is not released yet")
		return nil
	}
	text := fold(string(changelog), stuck)
	if _, waiting, _ := split(text); waiting == "" && note == "" {
		fmt.Println("nothing to release")
		return nil
	}
	current, err := parseVersion(nosquare.Version)
	if err != nil {
		return err
	}
	to, err := parseVersion(asked)
	if err != nil {
		return err
	}
	if to, err = next(current, to, len(stuck) > 0 && !typed); err != nil {
		return err
	}
	files, err := setVersion(".", current.String(), to.String())
	if err != nil {
		return err
	}
	if files["CHANGELOG.md"], err = dateChangelog(text, to.String(), time.Now().UTC().Format(time.DateOnly), note); err != nil {
		return err
	}
	p := proposal{
		Head:  releaseHead + to.String(),
		Title: "chore: release " + to.String(),
		Body: "Sets the version and dates the changelog. When this is merged, the release is tested, built, signed and published without " +
			"another step.\n\nA patch release, or one that solves a known problem, merges by itself when the checks are green. " +
			"One with new functions waits until somebody merges it.\n",
		Files: files,
	}
	for _, s := range stuck {
		p.Body += "\n" + s.version + " stood in the changelog but never came out. Its lines are part of this release.\n"
	}
	if note != "" {
		p.Label = "security"
	}
	return hub.propose(p)
}

// due prints the version that dueVersion finds.
func due(hub github) error {
	version, err := dueVersion(hub)
	if err == nil && version != "" {
		fmt.Println(version)
	}
	return err
}

// dueVersion is the version on top of the changelog if it is dated, stands in the program and is not released, or "".
func dueVersion(hub github) (string, error) {
	changelog, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		return "", err
	}
	top := topRelease(string(changelog))
	if top == "" {
		return "", nil
	}
	if released, err := hub.isReleased(top); err != nil {
		return "", err
	} else if released {
		if there, err := hub.exists("releases/tags/v" + top); err == nil && !there {
			fmt.Fprintf(os.Stderr, "::warning::v%s has a tag but no release\n", top)
		}
		return "", nil
	}
	if _, err := setVersion(".", top, top); err != nil {
		return "", err
	}
	return top, nil
}

// resume starts the release again when it was decided and has not come out, because it failed or was never started. It
// tests everything anew and publishes nothing twice, so this decides nothing. When new lines are waiting above the version,
// main has more than it says; then nothing is due, and the next proposal passes it over.
func resume(hub github) error {
	version, err := dueVersion(hub)
	if err != nil || version == "" {
		return err
	}
	return hub.startRelease(version)
}

func (hub github) startRelease(version string) error {
	state, err := hub.releaseState(version)
	if err != nil {
		return err
	}
	switch state {
	case running:
		fmt.Println(version, "is on its way")
		return nil
	case stopped:
		fmt.Println("somebody has stopped the release of", version)
		return nil
	}
	fmt.Println(version, "is due, starting the release")
	return hub.send("POST", "actions/workflows/release.yml/dispatches", map[string]string{"ref": "main"})
}

func mergeAll(hub github, needed string) error {
	open, err := hub.pulls()
	if err != nil {
		return err
	}
	var pulls []pull
	var problems []error // one pull request must not hold up the others
	for _, p := range open {
		if err := hub.details(&p); err != nil {
			problems = append(problems, fmt.Errorf("#%d: %w", p.Number, err))
			continue
		}
		pulls = append(pulls, p)
	}
	// A release was judged against main as it is now, so it goes first: what is merged after it is not in it.
	slices.SortStableFunc(pulls, func(a, b pull) int { return -cmp.Compare(len(a.Release.Version), len(b.Release.Version)) })
	for _, p := range pulls {
		p.Needed = needed
		result, reason := judge(p)
		fmt.Printf("#%d %s: %s %s\n", p.Number, p.Head, result, reason)
		var err error
		switch result {
		case merge:
			err = hub.merge(p)
		case stale:
			err = hub.again(p)
		case person:
			err = hub.askPerson(p, reason)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("#%d: %w", p.Number, err))
		}
	}
	return errors.Join(problems...)
}
