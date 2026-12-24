package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// place is a line that carries the version. In a glob, a last part behind /**/ is looked for in every folder below.
type place struct{ glob, line string }

var places = []place{
	{"version.go", "\tVersion         = \"%s\"\n"},
	{"viewer/package.json", "\n  \"version\": \"%s\",\n"},
	{"viewer/package-lock.json", "\n  \"version\": \"%s\",\n"},
	{"viewer/package-lock.json", "\n    \"\": {\n      \"name\": \"@nosquare/viewer\",\n      \"version\": \"%s\",\n"},
	{"site/package.json", "\n  \"version\": \"%s\",\n"},
	{"site/package-lock.json", "\n  \"version\": \"%s\",\n"},
	{"site/package-lock.json", "\n    \"\": {\n      \"name\": \"@nosquare/site\",\n      \"version\": \"%s\",\n"},
	{"deploy/helm/nosquare/Chart.yaml", "\nversion: %s\n"},
	{"deploy/helm/nosquare/Chart.yaml", "\nappVersion: \"%s\"\n"},
	{"docs/self-hosting.md", "/nosquare:%s' >> .env"},
	{"docs/self-hosting.md", "(`...:%s@sha256:...`)"},
	{"site/src/content/docs/guide/installation.md", "/cmd/nosquare@v%s\n"},
	{"examples/**/derived/geometry.json", "\"tool\": \"nosquare\", \"version\": \"%s\"}"},
	{"geometry/testdata/**/derived/geometry.json", "\"tool\": \"nosquare\", \"version\": \"%s\"}"},
}

// setVersion returns the files that carry the version, with the new one in them. It refuses to do half of it.
func setVersion(root, from, to string) (map[string]string, error) {
	changed := map[string]string{}
	for _, p := range places {
		files, err := find(root, p.glob)
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			return nil, fmt.Errorf("%s: no such file", p.glob)
		}
		for _, file := range files {
			text, read := changed[file]
			if !read {
				data, err := os.ReadFile(filepath.Join(root, file))
				if err != nil {
					return nil, err
				}
				text = string(data)
			}
			old := fmt.Sprintf(p.line, from)
			if n := strings.Count(text, old); n != 1 {
				return nil, fmt.Errorf("%s: %q stands there %d times, not once", file, old, n)
			}
			changed[file] = strings.Replace(text, old, fmt.Sprintf(p.line, to), 1)
		}
	}
	return changed, nil
}

func find(root, glob string) ([]string, error) {
	base, end, deep := strings.Cut(glob, "/**/")
	if !deep {
		return []string{glob}, nil
	}
	var files []string
	err := fs.WalkDir(os.DirFS(root), base, func(path string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, "/"+end) {
			files = append(files, path)
		}
		return err
	})
	return files, err
}

const unreleased = "## Unreleased"

var (
	heading = regexp.MustCompile(`(?m)^## .*$`)
	dated   = regexp.MustCompile(`^## (\d+\.\d+\.\d+) — (\d{4}-\d{2}-\d{2})$`)
)

// split takes the changelog apart: what stands before the first version, what waits to be released, what was released.
func split(changelog string) (before, waiting, released string) {
	at := heading.FindAllStringIndex(changelog, 2)
	if len(at) == 0 {
		return changelog, "", ""
	}
	before, released = changelog[:at[0][0]], changelog[at[0][0]:]
	if changelog[at[0][0]:at[0][1]] != unreleased {
		return before, "", released
	}
	waiting, released = changelog[at[0][1]:], ""
	if len(at) > 1 {
		waiting, released = changelog[at[0][1]:at[1][0]], changelog[at[1][0]:]
	}
	return before, strings.TrimSpace(waiting), released
}

// dateChangelog makes a release out of what is waiting, with a note about security in front if there is one.
func dateChangelog(changelog, version, day, note string) (string, error) {
	before, waiting, released := split(changelog)
	note = strings.TrimSpace(note)
	if note != "" && slices.Contains(strings.Split(waiting, "\n"), note) {
		note = "" // a version that never came out has said the same
	}
	text := strings.TrimSpace(note + "\n\n" + waiting)
	if text == "" {
		return "", errors.New("the changelog has nothing to release")
	}
	return before + "## " + version + " — " + day + "\n\n" + text + "\n\n" + released, nil
}

var securityNote = regexp.MustCompile(`^- New versions of parts with known problems: [^\n]+\.$`)

// sameRelease tells whether a changelog is the present one with its waiting part dated, and at most the note about
// security in front.
func sameRelease(present, proposed, version string) bool {
	m := regexp.MustCompile(`(?m)^## ` + regexp.QuoteMeta(version) + ` — (\d{4}-\d{2}-\d{2})\n\n(.*)\n`).FindStringSubmatch(proposed)
	if m == nil {
		return false
	}
	for _, note := range []string{"", m[2]} {
		if note != "" && !securityNote.MatchString(note) {
			continue
		}
		if text, err := dateChangelog(present, version, m[1], note); err == nil && text == proposed {
			return true
		}
	}
	return false
}

// section is a version that the changelog says is out.
type section struct{ version, day string }

func sections(changelog string) []section {
	var all []section
	for _, line := range heading.FindAllString(changelog, -1) {
		if m := dated.FindStringSubmatch(line); m != nil {
			all = append(all, section{m[1], m[2]})
		}
	}
	return all
}

// fold puts the lines of versions that never came out to what is waiting, as if they had not been dated, so that the next
// release has all of them. The versions are the newest of the changelog.
func fold(changelog string, stuck []section) string {
	if len(stuck) == 0 {
		return changelog
	}
	before, waiting, released := split(changelog)
	texts := []string{waiting}
	for range stuck {
		at := heading.FindAllStringIndex(released, 2)
		text, rest := released[at[0][1]:], ""
		if len(at) > 1 {
			text, rest = released[at[0][1]:at[1][0]], released[at[1][0]:]
		}
		texts, released = append(texts, text), rest
	}
	// lines without a heading of their own come first, or they would end up below a foreign one
	var plain, titled []string
	for _, text := range texts {
		text = strings.TrimSpace(text)
		at := len(text)
		if i := strings.Index("\n"+text, "\n### "); i >= 0 {
			at = i
		}
		plain, titled = append(plain, strings.TrimSpace(text[:at])), append(titled, strings.TrimSpace(text[at:]))
	}
	parts := slices.DeleteFunc(append(plain, titled...), func(part string) bool { return part == "" })
	return before + unreleased + "\n\n" + strings.Join(parts, "\n\n") + "\n\n" + released
}

// topRelease returns the version on top of the changelog, or "" while it is not dated.
func topRelease(changelog string) string {
	if m := dated.FindStringSubmatch(heading.FindString(changelog)); m != nil {
		return m[1]
	}
	return ""
}

type version [3]int

func parseVersion(text string) (version, error) {
	var v version
	parts := strings.Split(text, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("%q is no version", text)
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || strconv.Itoa(n) != part {
			return v, fmt.Errorf("%q is no version", text)
		}
		v[i] = n
	}
	return v, nil
}

func (v version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// next checks the version the commits ask for. Before 1.0 a breaking change makes a new minor version; the step to 1.0
// is taken by a person who asks for that version. The commits are counted from the last release, so when the current
// version never came out they ask for the same one again; its number is left out then.
func next(current, asked version, stuck bool) (version, error) {
	if stuck && slices.Compare(asked[:], current[:]) <= 0 {
		return version{current[0], current[1], current[2] + 1}, nil
	}
	if slices.Compare(asked[:], current[:]) <= 0 {
		return asked, fmt.Errorf("%s does not follow %s", asked, current)
	}
	if current[0] == 0 && asked[0] == 1 {
		return version{0, current[1] + 1, 0}, nil
	}
	return asked, nil
}
