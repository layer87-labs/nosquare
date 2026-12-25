package canon_test

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
)

func examples(t testing.TB, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob("../examples/*/" + pattern)
	if err != nil || len(files) == 0 {
		t.Fatalf("no example files for %s: %v", pattern, err)
	}
	return files
}

func read(t testing.TB, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCanonicalFilesKeepTheirBytes(t *testing.T) {
	files := append(examples(t, "*.yaml"), append(examples(t, "model/*.yaml"), examples(t, "model/*/*.yaml")...)...)
	for _, path := range files {
		data := read(t, path)
		node, err := canon.ParseYAML(data, path)
		if err != nil {
			t.Fatal(err)
		}
		if got := node.YAML(); !bytes.Equal(got, data) {
			t.Errorf("%s changed", path)
		}
	}
	for _, path := range examples(t, "observations/*.jsonl") {
		data := read(t, path)
		nodes, _, err := canon.ParseJSONL(data, path)
		if err != nil {
			t.Fatal(err)
		}
		if got := canon.JSONL(nodes); !bytes.Equal(got, data) {
			t.Errorf("%s changed", path)
		}
	}
	for _, path := range examples(t, "derived/*.json") {
		data := read(t, path)
		node, err := canon.ParseJSON(data, path)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := canon.JSON(node); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s changed (%v)", path, err)
		}
	}
}

const commented = `# Measured by the owner.
# Second line.

storey: {id: "s-ground", outline: []}
# all corners
points:
  # north-west
  - {id: "p-1", kind: "corner"} # blocked by a cupboard
  - {id: "p-2", kind: "corner"}
rooms:
  # the oldest room
  - id: "r-a"
    # as the family calls it
    name: "A" # not B
    boundary: ["p-1", "p-2"]
    floor:
      # sags
      surface: "points"
  - {id: "r-b", name: "B"}
# end of rooms
walls: []
`

func TestCommentsSurvive(t *testing.T) {
	node, err := canon.ParseYAML([]byte(commented), "a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(node.YAML()); got != commented {
		t.Errorf("comments moved:\n%s", got)
	}
	if strings.Contains(string(node.YAMLWithoutComments()), "#") {
		t.Error("a comment is part of the hashed form")
	}
}

func TestYAMLIsReadAsVersion12Core(t *testing.T) {
	node, err := canon.ParseYAML([]byte("a: {on: [\"no\", yes, 010, 2026-01-10, 1.50, 2e3, -0.0, ~]}\n"), "a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := `a: {on: ["no", "yes", "010", "2026-01-10", 1.5, 2000, 0, null]}` + "\n"
	if got := string(node.YAML()); got != want {
		t.Errorf("got %s want %s", got, want)
	}
}

func TestRefusedInputNamesTheLine(t *testing.T) {
	for name, c := range map[string]struct {
		text  string
		code  fault.Code
		place string
	}{
		"duplicate key": {"a: 1\nb: 2\na: 3\n", fault.Parse, "f:3"},
		"anchor":        {"a: 1\nb: &x [1]\nc: *x\n", fault.Parse, "f:2"},
		"tag":           {"a: !!binary aGk=\n", fault.Parse, "f:1"},
		"syntax":        {"a: 1\nb: [1\n", fault.Parse, ""},
		"documents":     {"a: 1\n---\nb: 1\n", fault.Parse, "f"},
		"not a number":  {"a: 1e999\n", fault.Parse, "f:1"},
		"depth":         {"a: " + strings.Repeat("[", 100) + strings.Repeat("]", 100) + "\n", fault.Limit, "f:1"},
		"not text":      {"a: \"\xff\"\n", fault.Parse, "f"},
	} {
		_, err := canon.ParseYAML([]byte(c.text), "f")
		problems := fault.All(err)
		if len(problems) != 1 || problems[0].Code != c.code || c.place != "" && problems[0].Place != c.place {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, _, err := canon.ParseJSONL([]byte("{\"a\": 1}\n\n{\"a\": 1, \"a\": 2}\n"), "f")
	if err == nil || err.Error() != `E_PARSE f:3: duplicate key "a"` {
		t.Error(err)
	}
}

func TestNumbers(t *testing.T) {
	for _, c := range []struct {
		value float64
		want  string
	}{
		{2500, "2500"}, {0.1, "0.1"}, {math.Copysign(0, -1), "0"}, {-12.5, "-12.5"}, {0.0001, "0.0001"},
		{0.00001, "1e-05"}, {1e21, "1000000000000000000000"}, {123456789.125, "123456789.125"},
	} {
		if got := canon.FormatNumber(c.value); got != c.want {
			t.Errorf("%v: got %s want %s", c.value, got, c.want)
		}
	}
	if _, err := canon.JSON([]float64{math.NaN()}); fault.CodeOf(err) != fault.Geometry {
		t.Error("NaN must not be written")
	}
}

func FuzzYAML(f *testing.F) {
	f.Add([]byte(commented))
	f.Add([]byte("a: [1, {b: \"\\u2028\"}]\n\"x y\": |\n  text\n"))
	for _, path := range examples(f, "model/storeys/*.yaml") {
		f.Add(read(f, path))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		node, err := canon.ParseYAML(data, "f")
		if err != nil || node.Kind != canon.Map {
			return
		}
		first := node.YAMLWithoutComments()
		again, err := canon.ParseYAML(first, "f")
		if err != nil {
			t.Fatalf("own output is not readable: %v\n%s", err, first)
		}
		if second := again.YAMLWithoutComments(); !bytes.Equal(first, second) {
			t.Fatalf("not stable:\n%s\n%s", first, second)
		}
		if _, err := canon.ParseYAML(node.YAML(), "f"); err != nil {
			t.Fatalf("output with comments is not readable: %v\n%s", err, node.YAML())
		}
	})
}

func FuzzJSON(f *testing.F) {
	f.Add([]byte(`{"a": [1, 2.50, "x\u00e4\n", null, true], "b": {"c": -0}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		node, err := canon.ParseJSON(data, "f")
		if err != nil {
			return
		}
		first := canon.JSONL([]*canon.Node{node})
		again, err := canon.ParseJSON(first, "f")
		if err != nil || !bytes.Equal(first, canon.JSONL([]*canon.Node{again})) {
			t.Fatalf("not stable: %s (%v)", first, err)
		}
	})
}

// A struct that is embedded by a pointer to nothing has no fields, as with encoding/json.
func TestEmbeddedPointerToNothing(t *testing.T) {
	type Layer struct {
		Thickness float64 `json:"thickness"`
	}
	type part struct {
		ID string `json:"id"`
		*Layer
	}
	for want, x := range map[string]part{`{"id":"a"}`: {ID: "a"}, `{"id":"b","thickness":2}`: {ID: "b", Layer: &Layer{2}}} {
		got, err := canon.JSON(x)
		if err != nil || strings.Join(strings.Fields(string(got)), "") != want {
			t.Errorf("%s %v, want %s", got, err, want)
		}
	}
}
