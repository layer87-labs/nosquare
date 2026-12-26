// Command privacy looks for things that do not belong into a public repository: secrets, addresses, private hosts,
// paths of somebody's machine and data hidden in pictures and documents.
//
//	go run ./internal/cmd/privacy [-history] [-words file] [-dir checkout]
//
// -words names a file outside of the repository with one word per line that must not occur (names of people, streets,
// companies). -history also reads every version of every file, all messages and all authors. Findings go to standard
// output only; exit code 1 when there are any. A person has to judge them.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type rule struct {
	name    string
	pattern *regexp.Regexp
	fine    *regexp.Regexp // matches that are no finding
}

var rules = []rule{
	{"secret: private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY`), nil},
	{"secret: token", regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{30,}|github_pat_\w{30,}|glpat-[\w-]{20,}|AKIA[0-9A-Z]{16}|sk-[A-Za-z0-9_-]{20,}|xox[abprs]-[\w-]{10,}|AIza[\w-]{35}|eyJ[\w-]{10,}\.eyJ[\w-]{10,}\.[\w-]{10,})`), nil},
	{"secret: assignment", regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api_?key)["']?\s*[:=]\s*["'][^"'\s$<{}]{8,}["']`), nil},
	{"secret: login in an address", regexp.MustCompile(`\b[a-z][a-z0-9+]*://[^/\s:@"'<>]+:[^/\s@"'<>${}]{4,}@[^\s"']+`), regexp.MustCompile(`(?i):(password|test|geheim|secret|\.\.\.)@`)},
	{"e-mail", regexp.MustCompile(`\b[\w.+-]+@[\w-]+(\.[\w-]+)*\.[a-z]{2,}\b`), regexp.MustCompile(`(?i)@([\w-]+\.)*(example\.(org|com|net)|example|invalid|test|users\.noreply\.github\.com)$|^git@github\.com$`)},
	{"path of a machine", regexp.MustCompile(`(/home/|/Users/|[A-Z]:\\Users\\)[A-Za-z][\w.-]+|/tmp/claude-\w+`), regexp.MustCompile(`^/home/(runner|user|nonroot|you)$`)},
	{"private host", regexp.MustCompile(`(?i)\b[a-z0-9][a-z0-9-]*(\.[a-z0-9-]+)*\.(lan|local|internal|intranet|corp|home\.arpa|fritz\.box|svc|cluster\.local)\b(?:[:/]|\s|$|["'])`), regexp.MustCompile(`^fault\.`)},
	{"address of a machine", regexp.MustCompile(`\b(\d{1,3}\.){3}\d{1,3}\b`), regexp.MustCompile(`^(127\.|0\.0\.0\.0|255\.|10\.0\.0\.[01]$|10\.1\.2\.3$|100\.64\.0\.|169\.254\.|172\.1[68]\.0\.|192\.0\.0\.0|192\.0\.2\.|192\.168\.0\.0$|192\.168\.1\.[01]$|192\.88\.99\.0|198\.1[89]\.|198\.51\.100\.|203\.0\.113\.|224\.0\.0\.1$|240\.0\.0\.[01]$|1\.1\.1\.1$|8\.8\.8\.8$)`)},
	{"street", regexp.MustCompile(`\b[A-ZÄÖÜ][a-zäöüß-]+(straße|strasse|str\.|weg|gasse|allee|platz) \d+[a-z]?\b`), nil},
	{"post code", regexp.MustCompile(`\b(D-)?\d{5} [A-ZÄÖÜ][a-zäöüß]{3,}\b`), nil},
	{"coordinates", regexp.MustCompile(`\b(4[7-9]|5[0-5])\.\d{4,}\s*[,;]\s*\d{1,2}\.\d{4,}`), nil},
	{"phone", regexp.MustCompile(`(\+49|\b0049)[\s/()-]?\d[\d\s/()-]{6,}\d`), nil},
	{"session link", regexp.MustCompile(`claude\.ai/(code|chat|artifact|public)/[\w-]+`), nil},
}

type finding struct{ place, rule, text string }

type search struct {
	found []finding
	seen  map[string]bool
	words *regexp.Regexp
}

func main() {
	dir := flag.String("dir", ".", "checkout to read")
	history := flag.Bool("history", false, "also every earlier version, message and author")
	words := flag.String("words", "", "file with words that must not occur, one per line")
	flag.Parse()
	s := &search{seen: map[string]bool{}}
	if err := s.run(*dir, *words, *history); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	slices.SortFunc(s.found, func(a, b finding) int {
		return cmp.Or(strings.Compare(a.rule, b.rule), strings.Compare(a.text, b.text), strings.Compare(a.place, b.place))
	})
	for _, f := range s.found {
		fmt.Printf("%s\t%s\t%s\n", f.rule, f.text, f.place)
	}
	fmt.Fprintf(os.Stderr, "%d findings\n", len(s.found))
	if len(s.found) > 0 {
		os.Exit(1)
	}
}

func git(dir string, args ...string) ([]byte, error) {
	command := exec.Command("git", append([]string{"-C", dir}, args...)...)
	command.Stderr = os.Stderr
	return command.Output()
}

func (s *search) run(dir, words string, history bool) error {
	if words != "" {
		data, err := os.ReadFile(words)
		if err != nil {
			return err
		}
		var all []string
		for _, w := range strings.Fields(string(data)) {
			all = append(all, regexp.QuoteMeta(w))
		}
		s.words = regexp.MustCompile(`(?i)` + strings.Join(all, "|"))
	}
	out, err := git(dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for name := range strings.SplitSeq(strings.TrimRight(string(out), "\x00"), "\x00") {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			continue // deleted, not committed
		} else if err != nil {
			return err
		}
		s.file("", name, data)
	}
	if !history {
		return nil
	}
	if out, err = git(dir, "log", "--all", "--format=%h%x00%an <%ae>%x00%cn <%ce>%x00%B%x01"); err != nil {
		return err
	}
	for entry := range strings.SplitSeq(string(out), "\x01") {
		if f := strings.SplitN(strings.TrimSpace(entry), "\x00", 4); len(f) == 4 {
			s.add("history", "author", f[1])
			s.add("history", "author", f[2])
			s.text("history", "message", f[3])
		}
	}
	return s.versions(dir)
}

// versions reads every file content that any branch or tag ever had.
func (s *search) versions(dir string) error {
	list, err := git(dir, "rev-list", "--objects", "--all")
	if err != nil {
		return err
	}
	names := map[string]string{}
	var ids bytes.Buffer
	for line := range strings.Lines(string(list)) {
		if id, name, ok := strings.Cut(strings.TrimSpace(line), " "); ok && name != "" {
			names[id] = name
			ids.WriteString(id + "\n")
		}
	}
	command := exec.Command("git", "-C", dir, "cat-file", "--batch")
	command.Stdin = &ids
	pipe, err := command.StdoutPipe()
	if err != nil {
		return err
	}
	if err := command.Start(); err != nil {
		return err
	}
	in := bufio.NewReader(pipe)
	for {
		head, err := in.ReadString('\n')
		if err == io.EOF {
			return command.Wait()
		} else if err != nil {
			return err
		}
		f := strings.Fields(head) // id type size
		if len(f) != 3 {
			return fmt.Errorf("git cat-file: %q", head)
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			return err
		}
		data := make([]byte, size+1)
		if _, err := io.ReadFull(in, data); err != nil {
			return err
		}
		if f[1] == "blob" {
			s.file("history:", names[f[0]], data[:size])
		}
	}
}

func (s *search) file(from, name string, data []byte) {
	s.text(from+name, "path", name)
	for _, m := range hidden(data) {
		s.add(from+name, "data in the file", m)
	}
	if path.Base(name) == "package-lock.json" || path.Base(name) == "go.sum" {
		return
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		if s.words != nil { // short words occur by chance in compressed data
			for _, m := range s.words.FindAll(data, -1) {
				if len(m) > 4 {
					s.add(from+name, "word in a binary file", string(m))
				}
			}
		}
		return
	}
	s.text(from+name, "", string(data))
}

func (s *search) text(place, kind, text string) {
	number := 0
	for line := range strings.Lines(text) {
		number++
		where := place
		if kind == "" {
			where = fmt.Sprintf("%s:%d", place, number)
		}
		for _, r := range rules {
			for _, m := range r.pattern.FindAllString(line, -1) {
				if m = strings.TrimSpace(m); r.fine == nil || !r.fine.MatchString(m) {
					s.add(where, r.name, m)
				}
			}
		}
		if s.words != nil {
			for _, at := range s.words.FindAllStringIndex(line, -1) {
				s.add(where, "word", strings.TrimSpace(line[max(0, at[0]-25):min(len(line), at[1]+25)]))
			}
		}
	}
}

// add keeps the first place of a finding; history repeats most of what is in the tree.
func (s *search) add(place, rule, text string) {
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r == utf8.RuneError {
			return ' '
		}
		return r
	}, text)
	if key := rule + "\x00" + text; !s.seen[key] {
		s.seen[key] = true
		s.found = append(s.found, finding{place, rule, text})
	}
}

var (
	pdfInfo = regexp.MustCompile(`/(Author|Creator|Producer|Title|Company)\s*\(((?:[^()\\]|\\.)*)\)`)
	xmp     = regexp.MustCompile(`(?s)<x:xmpmeta.{0,300}`)
)

// hidden returns what pictures and documents say about their origin.
func hidden(data []byte) []string {
	var result []string
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		for at := 8; at+8 <= len(data); {
			size, kind := int(binary.BigEndian.Uint32(data[at:])), string(data[at+4:at+8])
			if slices.Contains([]string{"tEXt", "iTXt", "zTXt", "eXIf", "tIME"}, kind) {
				result = append(result, fmt.Sprintf("PNG %s %.80q", kind, data[at+8:min(len(data), at+8+size)]))
			}
			at += size + 12
		}
	case bytes.HasPrefix(data, []byte("RIFF")) && len(data) > 12 && string(data[8:12]) == "WEBP":
		for at := 12; at+8 <= len(data); {
			size, kind := int(binary.LittleEndian.Uint32(data[at+4:])), string(data[at:at+4])
			if kind == "EXIF" || kind == "XMP " {
				result = append(result, fmt.Sprintf("WebP %s, %d bytes", kind, size))
			}
			at += 8 + size + size%2
		}
	case bytes.HasPrefix(data, []byte("\xff\xd8")):
		for _, mark := range []string{"Exif\x00", "http://ns.adobe.com/xap", "Photoshop 3.0"} {
			if bytes.Contains(data[:min(len(data), 1<<17)], []byte(mark)) {
				result = append(result, fmt.Sprintf("JPEG %q", mark))
			}
		}
	case bytes.HasPrefix(data, []byte("%PDF")):
		for _, m := range pdfInfo.FindAll(data, -1) {
			result = append(result, fmt.Sprintf("PDF %.120q", m))
		}
		if m := xmp.Find(data); m != nil {
			result = append(result, fmt.Sprintf("PDF %.120q", m))
		}
	}
	return result
}
