package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// github talks to the repository with the program gh, which has the token of the workflow.
type github struct{ repo string }

func gh(input any, args ...string) ([]byte, error) {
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

// pulls reads the open pull requests of the two programs that may open some here.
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
		if e.User.Login != dependabot && e.User.Login != actions {
			continue
		}
		p := pull{Number: e.Number, Author: e.User.Login, Draft: e.Draft, Base: e.Base.Ref, Head: e.Head.Ref, SHA: e.Head.SHA}
		p.Fork = e.Head.Repo == nil || e.Head.Repo.FullName != hub.repo
		for _, l := range e.Labels {
			p.Labels = append(p.Labels, l.Name)
		}
		if err := hub.details(&p); err != nil {
			return nil, err
		}
		pulls = append(pulls, p)
	}
	return pulls, nil
}

func (hub github) details(p *pull) error {
	commits, err := get[[]struct {
		SHA    string `json:"sha"`
		Author *login `json:"author"`
		Commit struct {
			Verification struct {
				Verified bool `json:"verified"`
			} `json:"verification"`
		} `json:"commit"`
	}](hub, fmt.Sprintf("pulls/%d/commits?per_page=100", p.Number))
	if err != nil {
		return err
	}
	for _, c := range slices.Concat(commits...) {
		one := commit{SHA: c.SHA, Verified: c.Commit.Verification.Verified}
		if c.Author != nil {
			one.Author = c.Author.Login
		}
		p.Commits = append(p.Commits, one)
	}
	files, err := get[[]struct {
		Name   string `json:"filename"`
		Status string `json:"status"`
		Patch  string `json:"patch"`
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
	if p.Author != actions || !strings.HasPrefix(p.Head, releaseHead) {
		return nil
	}
	latest, err := gh(nil, "api", "repos/"+hub.repo+"/releases/latest", "--jq", ".tag_name")
	if err != nil {
		return err
	}
	p.Released = strings.TrimPrefix(strings.TrimSpace(string(latest)), "v")
	code, err := gh(nil, "api", "-H", "Accept: application/vnd.github.raw", "repos/"+hub.repo+"/contents/version.go?ref="+p.SHA)
	if err != nil {
		return err
	}
	if m := regexp.MustCompile(`(?m)^\tVersion += "(.+)"$`).FindSubmatch(code); m != nil {
		p.Version = string(m[1])
	}
	return nil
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
	if err != nil {
		fmt.Println("not merged, the next run tries again:", err)
		return nil
	}
	if p.Author == actions && strings.HasPrefix(p.Head, releaseHead) {
		return hub.start("release.yml", "main")
	}
	return nil
}

func (hub github) start(workflow, branch string) error {
	return hub.send("POST", "actions/workflows/"+workflow+"/dispatches", map[string]string{"ref": branch})
}

const needsPerson = "needs a person"

// askPerson says once why a pull request is not merged by itself.
func (hub github) askPerson(p pull, reason string) error {
	if slices.Contains(p.Labels, needsPerson) {
		return nil
	}
	issue := fmt.Sprintf("issues/%d/", p.Number)
	if err := hub.send("POST", issue+"labels", map[string][]string{"labels": {needsPerson}}); err != nil {
		return err
	}
	return hub.send("POST", issue+"comments", map[string]string{"body": "This is not merged by itself: " + reason})
}

// proposal is a pull request that is opened here.
type proposal struct {
	Head, Title, Body, Label string
	Files                    map[string]string
}

// propose opens a pull request with one commit, which GitHub signs, and starts its checks. An older proposal of the
// same kind is closed. A branch that is there already means that this has been proposed.
func (hub github) propose(p proposal) error {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	base := strings.TrimSpace(string(out)) // the files come from this commit of main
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
	if err := hub.commit(p, base); err != nil {
		return err
	}
	pulls, err := hub.pulls()
	if err != nil {
		return err
	}
	for _, old := range pulls {
		if old.Author == actions && !old.Fork && strings.HasPrefix(old.Head, kind) && old.Head != p.Head {
			if err := hub.send("PATCH", fmt.Sprintf("pulls/%d", old.Number), map[string]string{"state": "closed"}); err != nil {
				return err
			}
			if err := hub.send("DELETE", "git/refs/heads/"+old.Head, struct{}{}); err != nil {
				return err
			}
		}
	}
	out, err = gh(map[string]string{"title": p.Title, "body": p.Body, "head": p.Head, "base": "main"},
		"api", "repos/"+hub.repo+"/pulls", "--input", "-", "--jq", ".number")
	if err != nil {
		return err
	}
	number := strings.TrimSpace(string(out))
	fmt.Println("opened", number, p.Title)
	if p.Label != "" {
		if err := hub.send("POST", "issues/"+number+"/labels", map[string][]string{"labels": {p.Label}}); err != nil {
			return err
		}
	}
	return hub.start("ci.yml", p.Head)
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

const issueTitle = "A known problem in the image has not been solved by itself"

// keepIssue keeps one issue about open problems: opened, brought up to date, and closed when there is nothing to say.
func (hub github) keepIssue(text string) error {
	type issue struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
	}
	pages, err := get[[]issue](hub, "issues?state=open&creator=github-actions%5Bbot%5D&labels=security&per_page=100")
	if err != nil {
		return err
	}
	for _, i := range slices.Concat(pages...) {
		if i.Title != issueTitle {
			continue
		}
		path := fmt.Sprintf("issues/%d", i.Number)
		switch {
		case text == "":
			if err := hub.send("POST", path+"/comments", map[string]string{"body": "Solved on main."}); err != nil {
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
	return hub.send("POST", "issues", map[string]any{"title": issueTitle, "body": text, "labels": []string{"security"}})
}
