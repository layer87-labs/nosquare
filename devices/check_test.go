package devices

// The check of the list. Entries come from strangers and are read by one person, so every mistake is named with its
// place, all at once, and what is printed cannot do anything in a terminal or in the log of a workflow.

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/registry"
	"github.com/layer87-labs/nosquare/schema"
)

var update = flag.Bool("update", false, "write the files of the list in their canonical form")

const (
	maxFile = 16 << 10
	maxAll  = 8 << 20 // all of it is inside every program; think before you raise it
)

var slug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// reserved are names that no file can have on Windows, whatever its extension.
var reserved = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)

// hints say what a pattern means.
var hints = map[string]string{
	"maker": "only letters, digits, spaces and . , + & ( ) ' - are possible, beginning with a letter or digit",
	"model": "only letters, digits, spaces and . , + & ( ) ' - are possible, beginning with a letter or digit",
	"order": "only letters, digits, spaces and . , + & ( ) ' - are possible, beginning with a letter or digit",
	"id":    "small letters, digits and single hyphens, such as example-works-sample-one",
	"sheet": "a link that begins with https:// and the name of a host in small letters, without a user, a port, a # or two hyphens in a row as in xn--",
	"read":  "a day such as 2026-12-24",
}

// check returns every mistake in a list. today is a day such as 2026-12-24.
func check(files fs.FS, today string) (problems []string) {
	fail := func(place, format string, args ...any) {
		text := place + ": " + fmt.Sprintf(format, args...)
		problems = append(problems, strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return '?'
			}
			return r
		}, text))
	}
	kinds, err := readKinds(files)
	if err != nil {
		fail(kindsFile, "%v", err)
	}
	ids, makers, folders, all := map[string]string{}, map[string]string{}, map[string]string{}, int64(0)
	type version struct{ file, order string }
	models := map[string][]version{}
	err = fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		folder, base := path.Split(name)
		folder = strings.TrimSuffix(folder, "/")
		switch {
		case name == "." || name == kindsFile:
			return nil
		case reserved.MatchString(strings.TrimSuffix(base, ".yaml")):
			fail(name, "Windows cannot have a file or folder with this name; add a word to it")
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		case entry.IsDir() && folder == "" && slug.MatchString(base):
			return nil
		case entry.IsDir():
			fail(name, "a folder is named after a maker in small letters, digits and hyphens, and has no folders in it")
			return fs.SkipDir
		case !entry.Type().IsRegular() || folder == "" || !slug.MatchString(strings.TrimSuffix(base, ".yaml")) || path.Ext(base) != ".yaml":
			fail(name, "only files such as example-works/sample-one.yaml belong here")
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if all += info.Size(); info.Size() > maxFile {
			fail(name, "is larger than %d bytes; one file is for one device or a small family", maxFile)
			return nil
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		root, err := canon.ParseYAML(data, name)
		if err != nil {
			fail(name, "%v", err)
			return nil
		}
		if found := schema.Check(schema.Device, "", root, name); len(found) > 0 {
			for _, p := range found {
				place, _, _ := strings.Cut(p.Place, " (")
				if hint := hints[path.Base(place)]; hint != "" && strings.Contains(p.Message, "does not match the pattern") {
					p = fault.New(p.Code, p.Place, "%s", hint)
				}
				fail(p.Place, "%s", p.Message)
			}
			return nil
		}
		if line, _ := differs(root.YAML(), root.YAMLWithoutComments()); line > 0 {
			fail(name, "comments are not allowed, near line %d", line)
			return nil
		}
		if line, want := differs(data, root.YAML()); want != "" {
			fail(fmt.Sprintf("%s:%d", name, line), "is not in the canonical form, which begins this line with: %s (go test ./devices -update writes it)", want)
		}
		var f file
		if err := root.Decode(&f); err != nil {
			fail(name, "%v", err)
			return nil
		}
		if before := makers[folder]; before != "" && before != f.Maker {
			fail(name, "the maker is %q here and %q in other files of the folder", f.Maker, before)
		}
		makers[folder] = f.Maker
		plain := strings.Join(split(f.Maker), "")
		if before := folders[plain]; before != "" && before != folder {
			fail(name, "the maker %q has the folder %s already", f.Maker, before)
		} else {
			folders[plain] = folder
		}
		if kinds[f.Kind] == nil {
			fail(name, "the kind %s is missing in %s", f.Kind, kindsFile)
		}
		for _, d := range f.Devices {
			at := name + ": " + d.ID
			if !strings.HasPrefix(d.ID, folder+"-") {
				fail(at, "the id has to begin with the folder: %s-", folder)
			}
			if ids[d.ID] != "" {
				fail(at, "the id is used already in %s", ids[d.ID])
			}
			ids[d.ID] = name
			model := folder + " " + strings.ToLower(d.Model)
			for _, other := range models[model] {
				if d.Order == "" || other.order == "" || strings.EqualFold(d.Order, other.order) {
					fail(at, "the model is there already in %s; two versions of it need an order number each", other.file)
					break
				}
			}
			models[model] = append(models[model], version{name, d.Order})
			if _, err := time.Parse(time.DateOnly, d.Read); err != nil {
				fail(at, "read: there is no day %s", d.Read)
			} else if d.Read > today {
				fail(at, "read: %s is in the future", d.Read)
			}
			seen := map[string][]string{}
			for _, b := range d.AllRadio().Bands {
				if slices.Contains(seen[b.Band], b.Region) {
					fail(at, "the band %s is there twice for the same region", b.Band)
				} else if len(seen[b.Band]) > 0 && (b.Region == "" || slices.Contains(seen[b.Band], "")) {
					fail(at, "the band %s is there with a region and without one; name the region of both", b.Band)
				}
				seen[b.Band] = append(seen[b.Band], b.Region)
			}
		}
		return nil
	})
	if err != nil {
		fail(".", "%v", err)
	}
	if all > maxAll {
		fail(".", "the list is larger than %d bytes, and every program carries it", maxAll)
	}
	return problems
}

// differs returns the first line that is not as it should be, and the beginning of how it should be.
func differs(is, want []byte) (int, string) {
	if bytes.Equal(is, want) {
		return 0, ""
	}
	have, lines := strings.Split(string(is), "\n"), strings.Split(string(want), "\n")
	for i, line := range lines {
		if i >= len(have) || have[i] != line {
			if r := []rune(line); len(r) > 120 {
				line = string(r[:120])
			}
			return i + 1, fmt.Sprintf("%q", line)
		}
	}
	return len(lines), "nothing more"
}

func today() string { return time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly) } // it is tomorrow somewhere

// TestList is what a pull request with a new device has to pass.
func TestList(t *testing.T) {
	const dir = "catalogue"
	if *update {
		write(t, dir)
	}
	for _, problem := range check(os.DirFS(dir), today()) {
		t.Errorf("devices/%s/%s", dir, problem)
	}
	if _, err := All(); err != nil {
		t.Error(err)
	}
}

func write(t *testing.T, dir string) {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if root, err := canon.ParseYAML(data, name); err == nil { // a broken file is named by the check
			if err := os.WriteFile(name, root.YAML(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Whoever adds a kind to one of the places learns here what else it needs.
func TestKindsFitTogether(t *testing.T) {
	kinds, err := readKinds(os.DirFS("catalogue"))
	if err != nil {
		t.Fatal(err)
	}
	node, err := canon.ParseJSON(schema.Source(schema.Device), "")
	if err != nil {
		t.Fatal(err)
	}
	var published struct {
		Properties struct {
			Kind struct {
				Enum []string `json:"enum"`
			} `json:"kind"`
		} `json:"properties"`
		AllOf []struct {
			If struct {
				Properties struct {
					Kind struct {
						Const string `json:"const"`
					} `json:"kind"`
				} `json:"properties"`
			} `json:"if"`
		} `json:"allOf"`
	}
	if err := node.Decode(&published); err != nil {
		t.Fatal(err)
	}
	known, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	var figures []string
	for _, branch := range published.AllOf {
		figures = append(figures, branch.If.Properties.Kind.Const)
	}
	for kind := range kinds {
		if _, ok := known.Type(kind); !ok {
			t.Errorf("%s in kinds.yaml is no registered type, see registry/types", kind)
		}
		for _, key := range []string{"core.manufacturer", "core.model", "core.data_sheet", "core.data_sheet_date"} {
			if p, ok := known.Property(key); !ok || !p.Fits(kind, "node") && !p.Fits(kind, "opening") {
				t.Errorf("a building cannot record %s for %s, see registry/types/properties.yaml", key, kind)
			}
		}
		if !slices.Contains(published.Properties.Kind.Enum, kind) || !slices.Contains(figures, kind) {
			t.Errorf("schema/device.schema.json needs %s in the list of kinds and a branch that says what its figures are", kind)
		}
	}
	if len(kinds) != len(published.Properties.Kind.Enum) || len(kinds) != len(figures) {
		t.Errorf("kinds.yaml has %d kinds, the schema lists %d and describes the figures of %d", len(kinds), len(published.Properties.Kind.Enum), len(figures))
	}
}
