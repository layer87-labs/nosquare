package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const firstFeature = "docs/first-feature.md"

// An edit is what a page tells the reader to do with a file. It stands in a comment, which readers do not see, before the
// code it is about: new FILE; in FILE, before: LINE; in FILE, after: LINE; in FILE, instead of: LINE; in FILE, at the end.
// LINE is a part that only one line of the file has. For a few words, in FILE, change "THIS" to "THAT" needs no code.
var (
	editLine   = regexp.MustCompile("(?ms)^<!-- (new|in) ([^ ,]+)(?:, (before|after|instead of|at the end)(?:: ([^\n]+?))?)? -->\n+```\\w+\n(.*?)^```")
	changeLine = regexp.MustCompile(`(?m)^<!-- in ([^ ,]+), change "([^\n]+)" to "([^\n]+)" -->$`)
	codeBlock  = regexp.MustCompile("(?m)^```(go|ts|yaml)$")
)

// applied gives the files as they are after a reader has done all that. read returns a file as it is now.
func applied(page string, read func(string) ([]byte, error)) (map[string]string, error) {
	files := map[string]string{}
	open := func(name string) (string, error) {
		if text, there := files[name]; there {
			return text, nil
		}
		data, err := read(name)
		return strings.ReplaceAll(string(data), "\r\n", "\n"), err
	}
	edits := editLine.FindAllStringSubmatch(page, -1)
	if blocks := len(codeBlock.FindAllString(page, -1)); blocks != len(edits) {
		return nil, fmt.Errorf("%d pieces of code, and for %d of them the page says where they go", blocks, len(edits))
	}
	for _, m := range edits {
		how, name, where, anchor, code := m[1], m[2], m[3], m[4], m[5]
		if how == "new" {
			if _, err := read(name); err == nil {
				return nil, fmt.Errorf("%s is there already", name)
			}
			files[name] = code
			continue
		}
		text, err := open(name)
		if err != nil {
			return nil, err
		}
		if where == "at the end" {
			files[name] = strings.TrimRight(text, "\n") + "\n" + code
			continue
		}
		at := strings.Index(text, anchor)
		if anchor == "" || strings.Count(text, anchor) != 1 {
			return nil, fmt.Errorf("%s: %q is there %d times, not once", name, anchor, strings.Count(text, anchor))
		}
		start := strings.LastIndex(text[:at], "\n") + 1
		end := at + strings.Index(text[at:]+"\n", "\n") + 1
		switch where {
		case "before":
			end = start
		case "after":
			start = end
		}
		files[name] = text[:start] + code + text[min(end, len(text)):]
	}
	for _, m := range changeLine.FindAllStringSubmatch(page, -1) {
		text, err := open(m[1])
		if err != nil {
			return nil, err
		}
		if strings.Count(text, m[2]) != 1 {
			return nil, fmt.Errorf("%s: %q is there %d times, not once", m[1], m[2], strings.Count(text, m[2]))
		}
		files[m[1]] = strings.Replace(text, m[2], m[3], 1)
	}
	return files, nil
}

// example does what docs/first-feature.md says, in this checkout: every edit, then its commands for tests.
func example(ctx context.Context, _ []string) error {
	if changes, err := output(ctx, "git", "status", "--porcelain"); err != nil {
		return err
	} else if changes != "" {
		return errors.New("this writes into the checkout, so it needs one without changes")
	}
	page, err := os.ReadFile(firstFeature)
	if err != nil {
		return err
	}
	text := strings.ReplaceAll(string(page), "\r\n", "\n")
	files, err := applied(text, func(name string) ([]byte, error) { return os.ReadFile(filepath.FromSlash(name)) })
	if err != nil {
		return err
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.FromSlash(name), []byte(data), 0o644); err != nil { //nolint:gosec // source code
			return err
		}
	}
	for _, words := range testLines(text) {
		if err := step(ctx, words[0], words[1:]...); err != nil {
			return err
		}
	}
	return nil
}

// testLines are the commands of a page that test something. One that comes again with -update fails before, on purpose.
func testLines(page string) (lines [][]string) {
	for _, block := range shellBlock.FindAllStringSubmatch(page, -1) {
		for line := range strings.Lines(block[1]) {
			line, _, _ = strings.Cut(line, "#")
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "go test ") && !strings.Contains(page, line+" -update") || line == "npm --prefix viewer test" || line == "npm --prefix viewer run typecheck" {
				lines = append(lines, strings.Fields(line))
			}
		}
	}
	return lines
}

var shellBlock = regexp.MustCompile("(?ms)^```sh\n(.*?)^```")
