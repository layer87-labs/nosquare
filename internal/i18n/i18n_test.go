package i18n_test

// Every text that can reach a person has a German translation with the same placeholders. The texts are collected
// from the source: the literal formats of the calls that make messages, and the values of the tables of texts.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/i18n"
)

// position of the format in the arguments of a call
var calls = map[string]int{"fault.New": 2, "i18n.M": 0, "i18n.T": 1, "a.t": 0, "d.fail": 1, "d.remark": 0,
	"r.t": 0, "f.t": 0, "f.missing": 0, "f.add": 3, "r.say": 0, "s.t": 0, "s.remark": 0, "s.missing": 3, "s.guessed": 3}

// tables whose string values are texts
var tables = []string{"rules", "grades", "nextAfterError"}

// words that reach a translation through a variable
var words = []string{
	"error", "warning", "info", "open", "confirmed", "floor", "ceiling", "mm", "degrees", "mm/m",
	"south", "east", "north", "west", "sloping", "outside", "added", "would add",
	"distance", "height_below_line", "height_above_line", "clear_height", "level_transfer", "thickness", "offset",
	"dimension", "plumb", "slope", "angle",
	"read as metres", "approximate", "at least; not used as a measurement",
	"unit", "swapped_digits", "implausible", "was_replaced_before", "unreadable", "unknown_field",
	"no field values, flattened or photographed", "no field values, but ink annotations",
	"Please say whether the distance goes to the near or the far side of it.",
	"next:",
	"What is missing is entered with the layers of the roof.", "%s mm thick (%s)", "thickness not entered", "%s mm wide (%s)", "width not entered",
	"%s mm from one to the next (%s)", "spacing not entered",
}

func literal(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, err := strconv.Unquote(x.Value)
			return s, err == nil
		}
	case *ast.BinaryExpr:
		a, okA := literal(x.X)
		b, okB := literal(x.Y)
		return a + b, okA && okB && x.Op == token.ADD
	}
	return "", false
}

func texts(t *testing.T) []string {
	t.Helper()
	found := slices.Clone(words)
	add := func(e ast.Expr) {
		if s, ok := literal(e); ok && strings.ContainsAny(strings.ReplaceAll(s, "%s", ""), "abcdefghijklmnopqrstuvwxyz") {
			found = append(found, s)
		}
	}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "viewer" || d.Name() == "site" || strings.HasPrefix(d.Name(), ".") && d.Name() != "..") {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		// the server's pages and mails have texts of their own, by key
		ownTexts := slices.ContainsFunc(file.Imports, func(i *ast.ImportSpec) bool {
			return strings.HasSuffix(i.Path.Value, `/internal/server/i18n"`)
		})
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if f, ok := x.Fun.(*ast.SelectorExpr); ok {
					if receiver, ok := f.X.(*ast.Ident); ok && !(ownTexts && receiver.Name == "i18n") {
						name := receiver.Name + "." + f.Sel.Name
						if i, ok := calls[name]; ok && i < len(x.Args) {
							add(x.Args[i])
						}
						if name == "r.fail" && filepath.Base(filepath.Dir(path)) == "building" { // what does not fit together in a model
							add(x.Args[1])
						}
					}
				}
			case *ast.KeyValueExpr:
				if key, ok := x.Key.(*ast.Ident); ok && key.Name == "next" {
					add(x.Value)
				}
			case *ast.AssignStmt:
				if s, ok := x.Lhs[0].(*ast.SelectorExpr); ok && s.Sel.Name == "next" {
					add(x.Rhs[0])
				}
				if id, ok := x.Lhs[0].(*ast.Ident); ok && id.Name == "next" {
					add(x.Rhs[0])
				}
			case *ast.ValueSpec:
				if len(x.Names) == 1 && slices.Contains(tables, x.Names[0].Name) && len(x.Values) == 1 {
					ast.Inspect(x.Values[0], func(m ast.Node) bool {
						if kv, ok := m.(*ast.KeyValueExpr); ok {
							add(kv.Value)
							if c, ok := kv.Value.(*ast.CompositeLit); ok && len(c.Elts) == 2 {
								add(c.Elts[1])
							}
						}
						return true
					})
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	return slices.Compact(found)
}

var placeholder = regexp.MustCompile(`%[-0-9.]*[a-z%]`)

func TestEveryTextIsTranslated(t *testing.T) {
	all := texts(t)
	if len(all) < 150 {
		t.Fatal("only found", len(all))
	}
	for _, text := range all {
		if !i18n.Has(text) {
			t.Errorf("no German text for %q", text)
		} else if a, b := placeholder.FindAllString(text, -1), placeholder.FindAllString(translation(text), -1); !slices.Equal(a, b) {
			t.Errorf("placeholders of %q: %v, German %v", text, a, b)
		}
	}
}

func translation(text string) string { return i18n.Text{Format: text}.In("de") }
