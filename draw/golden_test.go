package draw

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write testdata/sheets.txt")

// testdata/sheets.txt holds a checksum of every sheet of the examples. The first ones were compared with those of
// the first implementation. After an intended change: go test ./draw -run Golden -update, and look at
// the sheets that `nosquare draw` writes before and after. PDF is left out: its compression may change with Go.
func TestGoldenSheets(t *testing.T) {
	t.Parallel()
	path := "testdata/sheets.txt"
	stored, err := os.ReadFile(path)
	if err != nil && !*update {
		t.Fatal(err)
	}
	want := map[string]string{}
	for line := range strings.Lines(string(stored)) {
		sum, name, _ := strings.Cut(strings.TrimSpace(line), "  ")
		want[name] = sum
	}
	var list strings.Builder
	for _, example := range []struct {
		name, language string
		types, formats []string
	}{
		{"detached-house", "de", Types(), []string{"svg", "dxf"}},
		{"detached-house", "en", Types(), []string{"svg"}},
		{"terraced-house", "de", Types(), []string{"svg", "dxf"}},
		{"office", "de", []string{"plan", "section"}, []string{"svg"}},
	} {
		if testing.Short() && !*update && example.name == "office" {
			continue
		}
		m := modelOf(t, load(t, example.name), example.language, 0)
		for _, sheet := range sheets(t, m, Request{Types: example.types}) {
			for _, format := range example.formats {
				var file bytes.Buffer
				if err := sheet.Write(&file, format); err != nil {
					t.Fatal(err)
				}
				name := fmt.Sprintf("%s/%s/%s.%s", example.name, example.language, sheet.Name, format)
				sum := fmt.Sprintf("%x", sha256.Sum256(file.Bytes()))
				fmt.Fprintf(&list, "%s  %s\n", sum, name)
				if !*update && want[name] != sum {
					t.Errorf("%s has changed", name)
				}
				delete(want, name)
			}
		}
	}
	if *update {
		if err := os.WriteFile(path, []byte(list.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	for name := range want {
		if !testing.Short() || !strings.HasPrefix(name, "office/") {
			t.Errorf("%s is not drawn any more", name)
		}
	}
}

// Processors differ in the last bits of a computed number: some multiply and add in one step. This test stands in for
// all of them. Coordinates that are off by a ten-billionth of a millimetre have to give the same drawing; otherwise
// something is compared, rounded or put in order by those bits. The cure is to do that with settled numbers.
func TestLastBitsDecideNothing(t *testing.T) {
	t.Parallel()
	const noise = 1e-10
	for _, example := range []string{"detached-house", "terraced-house"} {
		exact := sheets(t, modelOf(t, load(t, example), "de", 0), Request{Types: Types()})
		for _, pattern := range []float64{1.1, 3.7} {
			g := load(t, example)
			shake(reflect.ValueOf(g), func(x float64) float64 { return x + noise*math.Sin(pattern*x) })
			for i, s := range sheets(t, modelOf(t, g, "de", 0), Request{Types: Types()}) {
				var want, got bytes.Buffer
				if err := errors.Join(exact[i].Write(&want, "svg"), s.Write(&got, "svg")); err != nil {
					t.Fatal(err)
				}
				a, b := strings.Split(want.String(), "\n"), strings.Split(got.String(), "\n")
				for n := range min(len(a), len(b)) {
					if a[n] != b[n] {
						t.Errorf("%s, %s, line %d:\n%.300s\n%.300s", example, s.Name, n+1, a[n], b[n])
						break
					}
				}
			}
		}
	}
}

// shake moves the coordinates of all points; equal ones stay equal.
func shake(v reflect.Value, move func(float64) float64) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			shake(v.Elem(), move)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				shake(v.Field(i), move)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if x := v.Index(i); v.Kind() == reflect.Array && x.Kind() == reflect.Float64 && x.CanSet() {
				x.SetFloat(move(x.Float()))
			} else {
				shake(x, move)
			}
		}
	}
}
