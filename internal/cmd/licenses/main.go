// Command licenses collects the licence texts of everything that ends up in the program: the Go modules, the Go
// standard library, the fonts and the libraries inside the viewer. It names no versions, so that an update changes the
// file only when a licence changes or something new comes in. Somebody should look at that.
//
//	go run ./internal/cmd/licenses          writes internal/licenses/THIRD_PARTY.txt
//	go run ./internal/cmd/licenses -check   fails when that file is out of date
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const target = "internal/licenses/THIRD_PARTY.txt"

var licenceFile = regexp.MustCompile(`(?i)^(licen[sc]e|notice|copying|patents|third_party)`)

func main() {
	check := flag.Bool("check", false, "compare instead of writing")
	flag.Parse()
	if err := run(*check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(check bool) error {
	text, err := collect()
	if err != nil {
		return err
	}
	if !check {
		return os.WriteFile(target, text, 0o644)
	}
	present, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(present, text) {
		return errors.New(target + " is out of date: go run ./internal/cmd/licenses")
	}
	return nil
}

type part struct{ name, dir string }

func collect() ([]byte, error) {
	// every system that is released: some modules are only needed on one of them
	parts := map[string]part{}
	for _, system := range []string{"linux", "darwin", "windows"} {
		command := exec.Command("go", "list", "-deps", "-tags", "viewer", "-e", "-f",
			"{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Dir}}{{end}}{{end}}", "./cmd/...")
		command.Env = append(os.Environ(), "GOOS="+system, "GOARCH=amd64", "CGO_ENABLED=0")
		command.Stderr = os.Stderr
		out, err := command.Output()
		if err != nil {
			return nil, err
		}
		for line := range strings.Lines(string(out)) {
			if name, dir, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
				parts[name] = part{name, dir}
			}
		}
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return nil, err
	}
	all := []part{{"Go standard library", strings.TrimSpace(string(root))}}
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		all = append(all, parts[name])
	}
	all = append(all, part{"Barlow (font of the drawings)", "draw/fonts"}, part{"Libraries in the 3D viewer", "viewer/licenses"})

	var out bytes.Buffer
	out.WriteString("Software and fonts of other people that are part of this program, with their licences.\n")
	for _, p := range all {
		texts, err := read(p.dir, false)
		if err != nil {
			return nil, err
		}
		if len(texts) == 0 {
			return nil, fmt.Errorf("%s: no licence found in %s", p.name, p.dir)
		}
		fmt.Fprintf(&out, "\n%s\n%s\n", strings.Repeat("=", 100), p.name)
		for _, text := range texts {
			fmt.Fprintf(&out, "%s\n\n%s\n", strings.Repeat("-", 100), text)
		}
	}
	return out.Bytes(), nil
}

// read returns the licence files of a directory, or all its files.
func read(dir string, all bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var texts []string
	for _, e := range entries {
		if !all && !licenceFile.MatchString(e.Name()) && e.Name() != "OFL.txt" {
			continue
		}
		if e.IsDir() { // gonum has a directory of them
			more, err := read(filepath.Join(dir, e.Name()), true)
			if err != nil {
				return nil, err
			}
			texts = append(texts, more...)
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var lines []string
		for line := range strings.Lines(strings.ReplaceAll(string(data), "\r\n", "\n")) {
			lines = append(lines, strings.TrimRight(line, " \t\n"))
		}
		texts = append(texts, strings.Trim(strings.Join(lines, "\n"), "\n"))
	}
	return texts, nil
}
