package main

import (
	"bytes"
	"cmp"
	"crypto/sha1" // as git does
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare"
)

// github talks to the repository with the program gh, which has the token of the workflow.
type github struct{ repo string }

// gh is a variable so that the tests can stand in for GitHub.
var gh = func(input any, args ...string) ([]byte, error) {
	command := exec.Command("gh", args...)
	var problem bytes.Buffer
	command.Stderr = &problem
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		command.Stdin = bytes.NewReader(data)
	}
	out, err := command.Output()
	if err != nil {
		return out, fmt.Errorf("gh %s: %w: %s", strings.Join(args[:min(4, len(args))], " "), err, strings.TrimSpace(problem.String()))
	}
	return out, nil
}

// get reads all pages into a list.
func get[T any](hub github, path string) ([]T, error) {
	out, err := gh(nil, "api", "--paginate", "--slurp", "repos/"+hub.repo+"/"+path)
	if err != nil {
		return nil, err
	}
	var pages []T
	return pages, json.Unmarshal(out, &pages)
}

// getOne reads one page, or one thing.
func getOne[T any](hub github, path string) (T, error) {
	var one T
	out, err := gh(nil, "api", "repos/"+hub.repo+"/"+path)
	if err != nil {
		return one, err
	}
	return one, json.Unmarshal(out, &one)
}

func (hub github) send(method, path string, body any) error {
	_, err := gh(body, "api", "-X", method, "repos/"+hub.repo+"/"+path, "--input", "-")
	return err
}

// exists is only sure of an answer. What GitHub cannot say right now is an error, not a no.
func (hub github) exists(path string) (bool, error) {
	_, err := gh(nil, "api", "repos/"+hub.repo+"/"+path)
	if err != nil && strings.Contains(err.Error(), "(HTTP 404)") {
		return false, nil
	}
	return err == nil, err
}

// stuck are the versions on top of the changelog that say they are out and have no tag, newest first.
func (hub github) stuck(changelog string) ([]section, error) {
	var stuck []section
	for _, s := range sections(changelog) {
		if released, err := hub.isReleased(s.version); err != nil {
			return nil, err
		} else if released {
			break
		}
		stuck = append(stuck, s)
	}
	return stuck, nil
}

func (hub github) isReleased(version string) (bool, error) {
	there, err := hub.exists("releases/tags/v" + version)
	if there || err != nil {
		return there, err
	}
	return hub.exists("git/ref/tags/v" + version)
}

type login struct {
	Login string `json:"login"`
}

// pulls lists the open pull requests of the programs that may open some here; details reads the rest of one.
func (hub github) pulls() ([]pull, error) {
	type entry struct {
		Number int   `json:"number"`
		User   login `json:"user"`
		Draft  bool  `json:"draft"`
		Base   struct {
			Ref string `json:"ref"`
		} `json:"base"`
		Head struct {
			Ref  string `json:"ref"`
			SHA  string `json:"sha"`
			Repo *struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	pages, err := get[[]entry](hub, "pulls?state=open&per_page=100")
	if err != nil {
		return nil, err
	}
	var pulls []pull
	for _, e := range slices.Concat(pages...) {
		if e.User.Login != dependabot && !own(e.User.Login) {
			continue
		}
		p := pull{Number: e.Number, Author: e.User.Login, Draft: e.Draft, Base: e.Base.Ref, Head: e.Head.Ref, SHA: e.Head.SHA}
		p.Fork = e.Head.Repo == nil || e.Head.Repo.FullName != hub.repo
		for _, l := range e.Labels {
			p.Labels = append(p.Labels, l.Name)
		}
		pulls = append(pulls, p)
	}
	return pulls, nil
}

func (hub github) details(p *pull) error {
	commits, err := get[[]struct {
		SHA       string `json:"sha"`
		Author    *login `json:"author"`
		Committer *login `json:"committer"`
		Parents   []struct {
			SHA string `json:"sha"`
		} `json:"parents"`
		Commit struct {
			Verification struct {
				Verified bool `json:"verified"`
			} `json:"verification"`
		} `json:"commit"`
	}](hub, fmt.Sprintf("pulls/%d/commits?per_page=100", p.Number))
	if err != nil {
		return err
	}
	var parents []string
	for _, c := range slices.Concat(commits...) {
		for _, parent := range c.Parents {
			parents = append(parents, parent.SHA)
		}
		one := commit{SHA: c.SHA, Verified: c.Commit.Verification.Verified}
		if c.Author != nil {
			one.Author = c.Author.Login
		}
		if c.Committer != nil {
			one.Committer = c.Committer.Login
		}
		p.Commits = append(p.Commits, one)
	}
	files, err := get[[]struct {
		Name   string `json:"filename"`
		Status string `json:"status"`
		Patch  string `json:"patch"`
		Blob   string `json:"sha"`
	}](hub, fmt.Sprintf("pulls/%d/files?per_page=100", p.Number))
	if err != nil {
		return err
	}
	for _, f := range slices.Concat(files...) {
		p.Files = append(p.Files, file(f))
	}
	pages, err := get[checkRuns](hub, "commits/"+p.SHA+"/check-runs?per_page=100")
	if err != nil {
		return err
	}
	var all []checkRun
	for _, page := range pages {
		all = append(all, page.Runs...)
	}
	slices.SortFunc(all, func(a, b checkRun) int { return cmp.Compare(a.ID, b.ID) })
	for _, r := range all {
		p.Checks = append(p.Checks, check{r.Name, r.App.ID, r.Status, r.Conclusion})
	}
	if !own(p.Author) || !strings.HasPrefix(p.Head, releaseHead) {
		return nil
	}
	p.Release, err = hub.proposed(p.SHA, parents)
	return err
}

func (hub github) text(args ...string) (string, error) {
	out, err := gh(nil, append([]string{"api"}, args...)...)
	return strings.TrimSpace(string(out)), err
}

// proposed makes the release again that a pull request proposes, from the files of main here.
func (hub github) proposed(sha string, parents []string) (proposed, error) {
	tag, err := hub.text("repos/"+hub.repo+"/releases/latest", "--jq", ".tag_name")
	if err != nil {
		return proposed{}, err
	}
	r := proposed{Released: strings.TrimPrefix(tag, "v")}
	out, err := gh(nil, "api", "-H", "Accept: application/vnd.github.raw", "repos/"+hub.repo+"/contents/CHANGELOG.md?ref="+sha)
	if err != nil {
		return r, err
	}
	changelog := string(out)
	r.Version = topRelease(changelog)
	present, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		return r, err
	}
	stuck, err := hub.stuck(string(present))
	if err != nil {
		return r, err
	}
	if r.OnItsWay, r.Stopped, err = hub.releaseStates(stuck); err != nil {
		return r, err
	}
	main, err := hub.text("repos/"+hub.repo+"/git/ref/heads/main", "--jq", ".object.sha")
	if err != nil {
		return r, err
	}
	here, err := head()
	if err != nil {
		return r, err
	}
	if main != here || !slices.Equal(parents, []string{here}) {
		r.Stale = true
		return r, nil
	}
	files, err := setVersion(".", nosquare.Version, r.Version)
	if err != nil {
		return r, err
	}
	if sameRelease(fold(string(present), stuck), changelog, r.Version) {
		files["CHANGELOG.md"] = changelog
	} else {
		files["CHANGELOG.md"] = "" // no hash fits
	}
	r.Blobs = map[string]string{}
	for name, text := range files {
		r.Blobs[name] = blob(text)
	}
	return r, nil
}

func head() (string, error) {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	return strings.TrimSpace(string(out)), err
}

// blob is the hash that git gives a file.
func blob(text string) string {
	return fmt.Sprintf("%x", sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(text), text)))
}

type checkRuns struct {
	Runs []checkRun `json:"check_runs"`
}

type checkRun struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	App        struct {
		ID int `json:"id"`
	} `json:"app"`
}

// merge merges exactly the commit that was judged. GitHub refuses if it is no longer the last one. What a workflow does
// starts no other workflow by itself, so the release is started here.
func (hub github) merge(p pull) error {
	err := hub.send("PUT", fmt.Sprintf("pulls/%d/merge", p.Number), map[string]string{"sha": p.SHA, "merge_method": "squash", "commit_message": ""})
	if err != nil && strings.Contains(err.Error(), "(HTTP 409)") {
		fmt.Println("it has just changed, the next run looks again")
		return nil
	}
	if err != nil {
		// another run of this program may have been faster, or only the answer got lost
		now, unknown := getOne[struct {
			State  string `json:"state"`
			Merged bool   `json:"merged"`
		}](hub, fmt.Sprintf("pulls/%d", p.Number))
		if unknown != nil {
			return errors.Join(err, unknown)
		}
		if now.Merged {
			fmt.Println("it is merged already")
			return hub.afterMerge(p) // starting a release twice does no harm: the second finds nothing to do
		}
		if now.State != "open" {
			fmt.Println("it is closed already")
			return nil
		}
		if strings.Contains(err.Error(), "Base branch was modified") {
			fmt.Println("main has just changed, the next run tries again")
			return nil
		}
		fmt.Println(err)
		return hub.askPerson(p, "GitHub refuses to merge it, maybe because of a conflict.")
	}
	return hub.afterMerge(p)
}

func (hub github) afterMerge(p pull) error {
	if own(p.Author) && strings.HasPrefix(p.Head, releaseHead) {
		return hub.send("POST", "actions/workflows/release.yml/dispatches", map[string]string{"ref": "main"})
	}
	return nil
}

// again closes a proposal that main has overtaken, and has a new one made.
func (hub github) again(p pull) error {
	if err := hub.close(p); err != nil {
		return err
	}
	return hub.send("POST", "actions/workflows/upkeep.yml/dispatches", map[string]string{"ref": "main"})
}

func (hub github) close(p pull) error {
	if err := hub.send("PATCH", fmt.Sprintf("pulls/%d", p.Number), map[string]string{"state": "closed"}); err != nil {
		return err
	}
	return hub.send("DELETE", "git/refs/heads/"+p.Head, struct{}{})
}

const needsPerson = "needs a person"

// askPerson says why a pull request is not merged by itself, once for each reason: a second one must not be lost because
// there was a first.
func (hub github) askPerson(p pull, reason string) error {
	return hub.tell(p, "This is not merged by itself: "+reason)
}

func (hub github) tell(p pull, body string) error {
	issue := fmt.Sprintf("issues/%d/", p.Number)
	var unlabelled error // the words matter more than the label
	if !slices.Contains(p.Labels, needsPerson) {
		unlabelled = hub.send("POST", issue+"labels", map[string][]string{"labels": {needsPerson}})
	}
	pages, err := get[[]struct {
		User login  `json:"user"`
		Body string `json:"body"`
	}](hub, issue+"comments?per_page=100")
	if err != nil {
		return errors.Join(unlabelled, err)
	}
	for _, c := range slices.Concat(pages...) {
		if own(c.User.Login) && strings.TrimSpace(c.Body) == strings.TrimSpace(body) {
			return unlabelled
		}
	}
	return errors.Join(unlabelled, hub.send("POST", issue+"comments", map[string]string{"body": body}))
}

// allowChecks is said when a pull request is opened with the token of a workflow. GitHub then keeps its checks back, and
// nothing in the repository may let them run: checks that a workflow starts itself do not count for the rule of main.
const allowChecks = "The checks wait for you: read the change, then press **Approve workflows to run** at the bottom of this page. " +
	"When they are green, this is merged within the hour, unless another comment here says that it waits for something else.\n\n" +
	"The button is not needed when `upkeep` has its own GitHub app: " +
	"https://github.com/layer87-labs/nosquare/blob/main/docs/architecture.md#what-happens-without-a-person"

// proposal is a pull request that is opened here.
type proposal struct {
	Head, Title, Body, Label string
	Files                    map[string]string
}

// propose opens a pull request with one commit, which GitHub signs. An older proposal of the same kind is closed. A branch
// that is there already means that this has been proposed. The checks run like for any other pull request; opened with the
// token of a workflow, somebody has to allow them first and is told so.
func (hub github) propose(p proposal) (err error) {
	base, err := head() // the files come from this commit of main
	if err != nil {
		return err
	}
	kind := goHead
	if strings.HasPrefix(p.Head, releaseHead) {
		kind = releaseHead
		p.Head += "-" + base[:7] // what has come to main since belongs into the release
	}
	if there, err := hub.exists("git/ref/heads/" + p.Head); err != nil {
		return err
	} else if there {
		fmt.Println(p.Head, "is there already")
		return nil
	}
	if err := hub.send("POST", "git/refs", map[string]string{"ref": "refs/heads/" + p.Head, "sha": base}); err != nil {
		return err
	}
	opened := false
	defer func() {
		if err != nil && !opened { // a branch alone would look like a proposal and prevent the next attempt
			err = errors.Join(err, hub.send("DELETE", "git/refs/heads/"+p.Head, struct{}{}))
		}
	}()
	if err := hub.commit(p, base); err != nil {
		return err
	}
	pulls, err := hub.pulls()
	if err != nil {
		return err
	}
	for _, old := range pulls {
		if own(old.Author) && !old.Fork && strings.HasPrefix(old.Head, kind) && old.Head != p.Head {
			if err := hub.close(old); err != nil {
				return err
			}
		}
	}
	out, err := gh(map[string]string{"title": p.Title, "body": p.Body, "head": p.Head, "base": "main"},
		"api", "repos/"+hub.repo+"/pulls", "--input", "-")
	if err != nil {
		return err
	}
	opened = true
	var made struct {
		Number int   `json:"number"`
		User   login `json:"user"`
	}
	if err := json.Unmarshal(out, &made); err != nil {
		return err
	}
	fmt.Println("opened", made.Number, p.Title)
	var unlabelled error // that must not keep the request below from being made
	if p.Label != "" {
		unlabelled = hub.send("POST", fmt.Sprintf("issues/%d/labels", made.Number), map[string][]string{"labels": {p.Label}})
	}
	if made.User.Login != actions {
		return unlabelled // the app: its checks run
	}
	return errors.Join(unlabelled, hub.tell(pull{Number: made.Number}, allowChecks))
}

func (hub github) commit(p proposal, base string) error {
	type addition struct {
		Path     string `json:"path"`
		Contents []byte `json:"contents"` // base64 in JSON
	}
	var additions []addition
	for _, name := range slices.Sorted(maps.Keys(p.Files)) {
		additions = append(additions, addition{name, []byte(p.Files[name])})
	}
	_, err := gh(map[string]any{
		"query": "mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }",
		"variables": map[string]any{"input": map[string]any{
			"branch":          map[string]string{"repositoryNameWithOwner": hub.repo, "branchName": p.Head},
			"message":         map[string]string{"headline": p.Title},
			"expectedHeadOid": base,
			"fileChanges":     map[string]any{"additions": additions},
		}},
	}, "api", "graphql", "--input", "-")
	return err
}

// notice is an issue that exists as long as there is something to say.
type notice struct{ title, label, done string }

var (
	problems = notice{"A known problem in the image has not been solved by itself", "security", "Solved on main."}
	failures = notice{"Something that should run by itself has failed", needsPerson, "It works again, or a newer release has taken its place."}
)

func issuesOf(n notice, state string) string {
	return "issues?state=" + state + "&creator=github-actions%5Bbot%5D&labels=" + url.QueryEscape(n.label) + "&per_page=100"
}

// keepIssue keeps one issue of a kind: opened, brought up to date, and closed when there is nothing to say.
func (hub github) keepIssue(n notice, text string) error {
	type issue struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
	}
	pages, err := get[[]issue](hub, issuesOf(n, "open"))
	if err != nil {
		return err
	}
	for _, i := range slices.Concat(pages...) {
		if i.Title != n.title {
			continue
		}
		path := fmt.Sprintf("issues/%d", i.Number)
		switch {
		case text == "":
			if err := hub.send("POST", path+"/comments", map[string]string{"body": n.done}); err != nil {
				return err
			}
			return hub.send("PATCH", path, map[string]string{"state": "closed"})
		case strings.TrimSpace(i.Body) != strings.TrimSpace(text):
			return hub.send("PATCH", path, map[string]string{"body": text})
		}
		return nil
	}
	if text == "" {
		return nil
	}
	return hub.send("POST", "issues", map[string]any{"title": n.title, "body": text, "labels": []string{n.label}})
}
