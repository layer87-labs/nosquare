package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare"
)

const (
	sha    = "0123456789012345678901234567890123456789"
	digest = "@sha256:0123456789012345678901234567890123456789012345678901234567890123"
)

func patch(lines ...string) string { return "@@ -1 +1 @@\n context\n" + strings.Join(lines, "\n") }

func one(name string, lines ...string) []file {
	return []file{{Name: name, Status: "modified", Patch: patch(lines...)}}
}

func fromDependabot(files []file) pull {
	return pull{
		Author: dependabot, Base: "main", Head: "dependabot/x", SHA: "b", Files: files,
		Commits: []commit{{"b", dependabot, "web-flow", true}}, Checks: []check{{"ci ok", actionsApp, "completed", "success"}}, Needed: "ci ok",
	}
}

func TestUpdatesThatMergeThemselves(t *testing.T) {
	for name, files := range map[string][]file{
		"go": {
			{Name: "go.mod", Status: "modified", Patch: patch("-\tgolang.org/x/text v0.37.0", "+\tgolang.org/x/text v0.45.0", "-\texample.org/old v1.0.0 // indirect", "+\texample.org/new v2.0.0 // indirect")},
			{Name: "go.sum", Status: "modified", Patch: ""},
		},
		"go, one": one("go.mod", "-require golang.org/x/text v0.37.0", "+require golang.org/x/text v0.45.0"),
		"npm":     {{Name: "viewer/package.json", Status: "modified", Patch: patch(`-    "vite": "7.1.0",`, `+    "vite": "7.3.2",`)}, {Name: "viewer/package-lock.json", Status: "modified", Patch: ""}},
		"action":  one(".github/workflows/ci.yml", "-      - uses: actions/setup-go@"+sha+" # v7.1.0", "+      - uses: actions/setup-go@"+strings.Repeat("a", 40)+" # v7.2.0"),
		"action, also in the release": append(
			one(".github/workflows/ci.yml", "-      - uses: actions/setup-go@"+sha+" # v7.1.0", "+      - uses: actions/setup-go@"+sha+" # v7.2.0"),
			one(".github/workflows/release.yml", "-      - uses: actions/setup-go@"+sha+" # v7.1.0", "+      - uses: actions/setup-go@"+sha+" # v7.2.0")...),
		"image":           one("Dockerfile", "-FROM cgr.dev/chainguard/static:latest"+digest, "+FROM cgr.dev/chainguard/static:latest"+strings.ReplaceAll(digest, "9", "8")),
		"image, stage":    one("Dockerfile", "-FROM --platform=$BUILDPLATFORM node:24-alpine"+digest+" AS viewer", "+FROM --platform=$BUILDPLATFORM node:24-alpine"+strings.ReplaceAll(digest, "9", "8")+" AS viewer"),
		"image, version":  one("ifc/testdata/Dockerfile", "-FROM python:3.12-slim"+digest, "+FROM python:3.14-slim"+digest),
		"image of a test": one("deploy/compose/compose.yaml", "-    image: postgres:18-alpine"+digest, "+    image: postgres:18-alpine"+strings.ReplaceAll(digest, "9", "8")),
	} {
		if result, reason := judge(fromDependabot(files)); result != merge {
			t.Errorf("%s: %s, %s", name, result, reason)
		}
	}
}

func TestUpdatesThatNeedAPerson(t *testing.T) {
	uses := "      - uses: actions/checkout@" + sha + " # v6"
	if _, reason := judge(fromDependabot(one("viewer/package.json", `-    "three": "0.187.0"`, `+    "three": "0.188.0"`))); !strings.Contains(reason, "look at a building in the browser") {
		t.Errorf("three: %s", reason)
	}
	for name, files := range map[string][]file{
		"major, go":                   one("go.mod", "-\texample.org/a v1.2.0", "+\texample.org/a v2.0.0"),
		"major, npm":                  one("viewer/package.json", `-    "vite": "7.1.0",`, `+    "vite": "8.0.0",`),
		"major, action":               one(".github/workflows/ci.yml", "-"+uses, "+      - uses: actions/checkout@"+sha+" # v7"),
		"major, image":                one("Dockerfile", "-FROM node:24-alpine"+digest, "+FROM node:26-alpine"+digest),
		"three":                       one("viewer/package.json", `-    "three": "0.187.0"`, `+    "three": "0.188.0"`),
		"new module":                  one("go.mod", "+\texample.org/a v1.2.0"),
		"replaced module":             one("go.mod", "-\texample.org/a v1.2.0", "+\texample.org/b v1.2.0"),
		"replace directive":           one("go.mod", "+replace example.org/a => example.org/b v1.2.0"),
		"language":                    one("go.mod", "-go 1.26.12", "+go 1.27.0"),
		"script":                      one("viewer/package.json", `-    "test": "vitest run",`, `+    "test": "curl example.org",`),
		"other action":                one(".github/workflows/ci.yml", "-"+uses, "+      - uses: example-org/checkout@"+sha+" # v6"),
		"action by tag":               one(".github/workflows/ci.yml", "-"+uses, "+      - uses: actions/checkout@v6"),
		"action without a tag":        one(".github/workflows/ci.yml", "-"+uses, "+      - uses: actions/checkout@"+sha),
		"permission":                  one(".github/workflows/ci.yml", "-"+uses, "+"+uses, "+  contents: write"),
		"one line less":               one(".github/workflows/ci.yml", "-"+uses, "-"+uses, "+"+uses),
		"own action":                  one(".github/workflows/ci.yml", "-"+uses, "+      - uses: ./other # v6"),
		"action elsewhere":            one(".github/actions/x/action.yml", "-"+uses, "+"+uses),
		"image without digest":        one("Dockerfile", "-FROM node:24-alpine"+digest, "+FROM node:24-alpine"),
		"other image":                 one("Dockerfile", "-FROM node:24-alpine"+digest, "+FROM example.org/node:24-alpine"+digest),
		"other variant":               one("Dockerfile", "-FROM node:24-alpine"+digest, "+FROM node:24-slim"+digest),
		"command":                     one("Dockerfile", "+RUN curl example.org"),
		"code":                        one("version.go", "+x"),
		"new workflow":                {{Name: ".github/workflows/new.yml", Status: "added", Patch: patch("+" + uses)}},
		"deleted":                     {{Name: "go.sum", Status: "removed", Patch: ""}},
		"too long to read":            {{Name: ".github/workflows/ci.yml", Status: "modified", Patch: ""}},
		"nothing":                     {},
		"action that ci does not run": one(".github/workflows/release.yml", "-      - uses: sigstore/cosign-installer@"+sha+" # v4.1.4", "+      - uses: sigstore/cosign-installer@"+sha+" # v4.1.5"),
		"action for the MCP Registry": one(".github/workflows/mcp-registry.yml", "-      - uses: sigstore/cosign-installer@"+sha+" # v4.1.4", "+      - uses: sigstore/cosign-installer@"+sha+" # v4.1.5"),
		"action of the site":          one(".github/workflows/pages.yml", "-      - uses: actions/deploy-pages@"+sha+" # v4.1.4", "+      - uses: actions/deploy-pages@"+sha+" # v4.1.5"),
		"action that only publishes":  one(".github/workflows/website.yml", "-      - uses: docker/login-action@"+sha+" # v4.1.4", "+      - uses: docker/login-action@"+sha+" # v4.1.5"),
	} {
		if result, reason := judge(fromDependabot(files)); result != person || reason == "" {
			t.Errorf("%s: %s, %s", name, result, reason)
		}
	}
}

func TestOnlyOwnPullRequestsAreMerged(t *testing.T) {
	files := one("go.mod", "-\tgolang.org/x/text v0.37.0", "+\tgolang.org/x/text v0.45.0")
	for name, c := range map[string]struct {
		change func(*pull)
		want   verdict
	}{
		"a person":       {func(p *pull) { p.Author = "somebody" }, ignore},
		"a name like it": {func(p *pull) { p.Author = "dependabot" }, ignore},
		"a fork":         {func(p *pull) { p.Fork = true }, ignore},
		"a draft":        {func(p *pull) { p.Draft = true }, ignore},
		"another base":   {func(p *pull) { p.Base = "other" }, ignore},
		"a foreign commit": {func(p *pull) {
			p.Commits = []commit{{"a", "somebody", "somebody", true}, {"b", dependabot, "web-flow", true}}
		}, person},
		"a commit in its name":  {func(p *pull) { p.Commits[0].Verified = false }, person},
		"signed by a person":    {func(p *pull) { p.Commits[0].Committer = "somebody" }, person},
		"a newer commit":        {func(p *pull) { p.SHA = "c" }, wait},
		"no checks":             {func(p *pull) { p.Checks = nil }, wait},
		"waiting for approval":  {func(p *pull) { p.Checks = []check{{"CodeQL", 2, "completed", "success"}} }, wait},
		"only a draft was seen": {func(p *pull) { p.Checks[0].Name = "ci ok (draft)" }, wait},
		"the app of others":     {func(p *pull) { p.Author, p.Commits[0].Author = "other[bot]", "other[bot]" }, ignore},
		"another one needed":    {func(p *pull) { p.Needed = "check" }, wait},
		"checks of others":      {func(p *pull) { p.Checks[0].App = 1 }, wait},
		"running":               {func(p *pull) { p.Checks = append(p.Checks, check{"ci ok", actionsApp, "in_progress", ""}) }, wait},
		"another check running": {func(p *pull) { p.Checks = append(p.Checks, check{"CodeQL", 2, "queued", ""}) }, wait},
		"red":                   {func(p *pull) { p.Checks[0].Conclusion = "failure" }, person},
		"another check is red":  {func(p *pull) { p.Checks = append(p.Checks, check{"CodeQL", 2, "completed", "failure"}) }, person},
		"red, then green":       {func(p *pull) { p.Checks = append([]check{{"ci ok", actionsApp, "completed", "failure"}}, p.Checks...) }, merge},
		"an unknown kind":       {func(p *pull) { p.Author = actions; p.Commits[0].Author = actions }, person},
	} {
		p := fromDependabot(files)
		c.change(&p)
		if result, reason := judge(p); result != c.want {
			t.Errorf("%s: %s, %s", name, result, reason)
		}
	}
}

func TestReleasesThatMergeThemselves(t *testing.T) {
	valid := func() pull {
		p := fromDependabot([]file{{Name: "CHANGELOG.md", Status: "modified", Blob: "1"}, {Name: "version.go", Status: "modified", Blob: "2"}})
		p.Author, p.Commits[0].Author, p.Head = actions, actions, "chore/release-0.6.2-0123456"
		p.Release = proposed{Released: "0.6.1", Version: "0.6.2", Blobs: map[string]string{"CHANGELOG.md": "1", "version.go": "2"}}
		return p
	}
	for name, c := range map[string]struct {
		change func(*pull)
		want   verdict
	}{
		"patch":                    {func(p *pull) {}, merge},
		"functions":                {func(p *pull) { p.Release.Version = "0.7.0" }, person},
		"functions and a solution": {func(p *pull) { p.Release.Version, p.Labels = "0.7.0", []string{"security"} }, merge},
		"1.0":                      {func(p *pull) { p.Release.Version, p.Labels = "1.0.0", []string{"security"} }, person},
		"back":                     {func(p *pull) { p.Release.Version = "0.6.0" }, person},
		"unreadable":               {func(p *pull) { p.Release.Version = "" }, person},
		"other content":            {func(p *pull) { p.Files[1].Blob = "3" }, person},
		"another file":             {func(p *pull) { p.Files[1].Name = "main.go" }, person},
		"one file more":            {func(p *pull) { p.Files = append(p.Files, file{Name: "main.go", Status: "modified"}) }, person},
		"one file less":            {func(p *pull) { p.Files = p.Files[:1] }, person},
		"overtaken":                {func(p *pull) { p.Release.Stale, p.Release.Blobs = true, nil }, stale},
		"release on its way":       {func(p *pull) { p.Release.OnItsWay = true }, wait},
		"on its way, overtaken":    {func(p *pull) { p.Release.OnItsWay, p.Release.Stale = true, true }, wait},
		"somebody stopped it":      {func(p *pull) { p.Release.Stopped = "0.6.1" }, person},
		"stopped, but a solution":  {func(p *pull) { p.Release.Stopped, p.Labels = "0.6.1", []string{"security"} }, person},
		"overtaken, functions":     {func(p *pull) { p.Release.Stale, p.Release.Version = true, "0.7.0" }, person},
	} {
		p := valid()
		c.change(&p)
		if result, reason := judge(p); result != c.want {
			t.Errorf("%s: %s, %s", name, result, reason)
		}
	}
}

func TestSameRelease(t *testing.T) {
	const head, old = "# Changelog\n\n", "## 0.6.1 — 2026-12-24\n\n- Old.\n"
	const present = head + "## Unreleased\n\n- New.\n\n" + old
	const note = "- New versions of parts with known problems: Go (CVE-2026-1)."
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"dated":            {head + "## 0.6.2 — 2027-01-02\n\n- New.\n\n" + old, true},
		"with a note":      {head + "## 0.6.2 — 2027-01-02\n\n" + note + "\n\n- New.\n\n" + old, true},
		"something else":   {head + "## 0.6.2 — 2027-01-02\n\n- Free beer.\n\n- New.\n\n" + old, false},
		"something less":   {head + "## 0.6.2 — 2027-01-02\n\n" + note + "\n\n" + old, false},
		"the past changed": {head + "## 0.6.2 — 2027-01-02\n\n- New.\n\n" + strings.Replace(old, "Old", "Older", 1), false},
		"another version":  {head + "## 0.6.3 — 2027-01-02\n\n- New.\n\n" + old, false},
		"not dated":        {present, false},
	} {
		if got := sameRelease(present, c.text, "0.6.2"); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if got := blob("hello\n"); got != "ce013625030ba8dba906f756967f9e9ca394464a" { // git hash-object
		t.Error(got)
	}
}

func TestNewGo(t *testing.T) {
	from := "-FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine" + digest + " AS build"
	to := "+FROM --platform=$BUILDPLATFORM golang:1.26.13-alpine" + digest + " AS build"
	for name, c := range map[string]struct {
		files []file
		want  bool
	}{
		"patch":     {[]file{{Name: "go.mod", Status: "modified", Patch: patch("-go 1.26.12", "+go 1.26.13")}, {Name: "Dockerfile", Status: "modified", Patch: patch(from, to)}}, true},
		"minor":     {one("go.mod", "-go 1.26.12", "+go 1.27.0"), false},
		"command":   {one("Dockerfile", from, to, "+RUN curl example.org"), false},
		"a module":  {one("go.mod", "+\texample.org/a v1.2.0"), false},
		"elsewhere": {one("version.go", "-go 1.26.12", "+go 1.26.13"), false},
	} {
		if reason := newGo(c.files); (reason == "") != c.want {
			t.Errorf("%s: %q", name, reason)
		}
	}
}

// A place that carries the version and is not in the list would keep the old one. This fails when somebody writes it by
// hand in one place only.
func TestVersionIsTheSameEverywhere(t *testing.T) {
	files, err := setVersion("../../..", nosquare.Version, "987.6.5")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 25 {
		t.Errorf("only %d files", len(files))
	}
	for name, text := range files {
		if !strings.Contains(text, "987.6.5") {
			t.Errorf("%s has not changed", name)
		}
	}
	if _, err := setVersion("../../..", "123.4.5", "987.6.5"); err == nil {
		t.Error("a version that stands nowhere was replaced")
	}
}

func TestChangelog(t *testing.T) {
	const head, old = "# Changelog\n\nText.\n\n", "## 0.6.1 — 2026-12-24\n\n- Old.\n"
	for name, c := range map[string]struct{ before, note, after string }{
		"notes":          {head + "## Unreleased\n\n- New.\n\n" + old, "", head + "## 0.7.0 — 2027-01-02\n\n- New.\n\n" + old},
		"notes and more": {head + "## Unreleased\n\n- New.\n\n" + old, "- Safe.\n", head + "## 0.7.0 — 2027-01-02\n\n- Safe.\n\n- New.\n\n" + old},
		"only a note":    {head + old, "- Safe.", head + "## 0.7.0 — 2027-01-02\n\n- Safe.\n\n" + old},
		"empty":          {head + "## Unreleased\n\n" + old, "- Safe.", head + "## 0.7.0 — 2027-01-02\n\n- Safe.\n\n" + old},
		"nothing":        {head + "## Unreleased\n\n" + old, "", ""},
		"nothing at all": {head + old, "", ""},
	} {
		after, err := dateChangelog(c.before, "0.7.0", "2027-01-02", c.note)
		if after != c.after || (err == nil) != (c.after != "") {
			t.Errorf("%s: %v\n%s", name, err, after)
		}
		if after != "" && topRelease(after) != "0.7.0" {
			t.Errorf("%s: %q is on top", name, topRelease(after))
		}
	}
	if v := topRelease(head + "## Unreleased\n\n" + old); v != "" {
		t.Errorf("%s would be released again", v)
	}
	real, err := os.ReadFile("../../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _, released := split(string(real))
	for _, line := range heading.FindAllString(released, -1) {
		if !dated.MatchString(line) {
			t.Errorf("relctl cannot read %q", line)
		}
	}
	if top := topRelease(released); top != nosquare.Version {
		t.Errorf("the newest release is %q, the program says %s", top, nosquare.Version)
	}
}

func TestNextVersion(t *testing.T) {
	for _, c := range [][3]string{
		{"0.6.1", "0.6.2", "0.6.2"}, {"0.6.1", "0.7.0", "0.7.0"}, {"0.6.1", "1.0.0", "0.7.0"}, {"1.2.3", "2.0.0", "2.0.0"},
		{"0.6.1", "0.6.1", ""}, {"0.6.1", "0.5.9", ""},
	} {
		current, _ := parseVersion(c[0])
		asked, _ := parseVersion(c[1])
		got, err := next(current, asked, false)
		if c[2] == "" && err == nil || c[2] != "" && got.String() != c[2] {
			t.Errorf("%s asked for %s: %s, %v", c[0], c[1], got, err)
		}
	}
	for _, text := range []string{"", "1.2", "1.2.x", "01.2.3", "1.2.3-rc.1", "-1.2.3"} {
		if v, err := parseVersion(text); err == nil {
			t.Errorf("%q became %s", text, v)
		}
	}
}

func TestReports(t *testing.T) {
	report := func(rows ...string) []byte { return []byte(`{"matches": [` + strings.Join(rows, ",") + `]}`) }
	row := func(id, name, severity, state, day string) string {
		return `{"vulnerability": {"id": "` + id + `", "severity": "` + severity + `", "fix": {"state": "` + state + `", "versions": ["2"], "available": [{"date": "` + day + `"}]}},
			"artifact": {"name": "` + name + `", "version": "1"}}`
	}
	now := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	read := func(data []byte) map[string]finding {
		found, err := fixable(data)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	released := read(report(row("CVE-1", "stdlib", "Low", "fixed", "2026-12-01"), row("CVE-3", "b", "High", "fixed", "2026-12-01"),
		row("CVE-2", "b", "High", "fixed", "2026-12-01"), row("CVE-4", "c", "Critical", "not-fixed", "")))
	if got, want := solved(released, read(report())), "- New versions of parts with known problems: `b` (CVE-2, CVE-3), Go (CVE-1)."; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if got := solved(released, released); got != "" {
		t.Errorf("a release that solves nothing: %s", got)
	}

	text := open(released, now)
	if strings.Count(text, "| CVE-") != 2 || strings.Contains(text, "CVE-1 ") || strings.Contains(text, "CVE-4") {
		t.Error(text)
	}
	for name, r := range map[string]string{
		"new fix":  row("CVE-1", "a", "Critical", "fixed", "2027-01-08"),
		"harmless": row("CVE-1", "a", "Medium", "fixed", "2026-12-01"),
	} {
		if text := open(read(report(r)), now); text != "" {
			t.Errorf("%s: %s", name, text)
		}
	}
	if text := open(read(report(row("CVE-1", "a", "Critical", "fixed", ""))), now); text == "" {
		t.Error("a fix without a date is old")
	}
	for _, name := range []string{"a\\n## 9.9.9", "a @b", "a`b"} {
		if _, err := fixable(report(row("CVE-1", name, "Low", "fixed", ""))); err == nil {
			t.Errorf("%q gets into the changelog", name)
		}
	}
	if _, err := fixable([]byte(`{}`)); err == nil {
		t.Error("an empty report says that all is well")
	}
}

func TestOwnApp(t *testing.T) {
	p := fromDependabot([]file{{Name: "CHANGELOG.md", Status: "modified", Patch: ""}})
	p.Author, p.Commits[0].Author, p.Head = "helper[bot]", "helper[bot]", "chore/release-0.6.2-0123456"
	p.Files[0].Blob = "1"
	p.Release = proposed{Released: "0.6.1", Version: "0.6.2", Blobs: map[string]string{"CHANGELOG.md": "1"}}
	if result, _ := judge(p); result != ignore {
		t.Errorf("an unknown app: %s", result)
	}
	t.Setenv("UPKEEP_BOT", "helper[bot]")
	if result, reason := judge(p); result != merge {
		t.Errorf("the own app: %s, %s", result, reason)
	}
	p.Commits[0].Author = actions
	if result, _ := judge(p); result != person {
		t.Errorf("a commit by another account: %s", result)
	}
}

// The address of a package stands beside its checksum, so the checksum alone says nothing about where it comes from.
func TestPackagesComeFromTheRegistry(t *testing.T) {
	for _, name := range []string{"viewer", "site"} {
		data, err := os.ReadFile("../../../" + name + "/package-lock.json")
		if err != nil {
			t.Fatal(err)
		}
		all := strings.Count(string(data), `"resolved": "`)
		if npm := strings.Count(string(data), `"resolved": "https://registry.npmjs.org/`); npm != all || all < 50 {
			t.Errorf("%s: %d of %d packages come from the registry", name, npm, all)
		}
	}
}
