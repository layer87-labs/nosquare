package survey

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

func partOf(t *testing.T, p *Pool, files map[string][]byte, id string) (map[string]PartValue, PartsAnswer) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolParts, Language: "en", Args: []byte(`{}`)})
	var a PartsAnswer
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	for _, x := range a.Placed {
		if x.ID == id {
			return x.Sizes, a
		}
	}
	return nil, a
}

// What somebody said keeps where it came from when another measure changes, and what nobody said stays unsaid.
func TestPartsKeepWhereAMeasureCameFrom(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	write := func(args string) {
		t.Helper()
		_, r := asked(t, p, files, Tool{Name: ToolPart, Language: "en", Confirmed: true, Args: []byte(args)})
		files = maps.Clone(files)
		for path, data := range r.Files {
			if data == nil {
				delete(files, path)
			} else {
				files[path] = data
			}
		}
	}
	_, a := partOf(t, p, files, "")
	outside := map[string]bool{}
	for _, w := range a.Walls {
		if w.Room == "r-living" {
			outside[w.Wall] = w.Outside
		}
	}
	if outside["1-2"] || !outside["3-4"] {
		t.Fatalf("outside walls of the living room: %v", outside)
	}
	write(`{"template":"terrace-roof","room":"r-living","wall":"3-4","distance":700,"sizes":{"width":4000,"gutter":1},"source":"statement"}`)
	write(`{"id":"e-terrace-roof-1","sizes":{"width":4200,"gutter":1},"source":"survey"}`)
	sizes, _ := partOf(t, p, files, "e-terrace-roof-1")
	if sizes["width"] != (PartValue{4200, "survey"}) || sizes["gutter"] != (PartValue{1, "statement"}) || sizes["posts"].Source != "" {
		t.Errorf("%v", sizes)
	}
}

// A box is furniture until somebody says that it is built in; saying what its type says leaves no trace.
func TestAnObjectThatIsBuiltIn(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	for _, want := range []bool{true, false} {
		args, _ := json.Marshal(PartArgs{ID: "e-shelf-1", Fixed: &want})
		_, r := asked(t, p, files, Tool{Name: ToolPart, Language: "en", Confirmed: true, Args: args})
		files = maps.Clone(files)
		maps.Copy(files, r.Files)
		_, a := partOf(t, p, files, "")
		i := slices.IndexFunc(a.Others, func(x PartOther) bool { return x.ID == "e-shelf-1" })
		if i < 0 || a.Others[i].Fixed != want {
			t.Errorf("%v: %v", want, a.Others)
		}
		if stored := strings.Contains(string(files["model/elements/furniture.yaml"]), "fixed: true"); stored != want {
			t.Errorf("%v: stored %v", want, stored)
		}
	}
}
