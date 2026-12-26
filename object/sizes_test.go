package object

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func shapeOf(t *testing.T, given map[string]float64) *Shape {
	t.Helper()
	tpl := Library()["steps"]
	if err := tpl.Check(given); err != nil {
		t.Fatalf("%v: %v", given, err)
	}
	shape, err := tpl.Build(given, nil, false)
	if err != nil {
		t.Fatalf("%v: %v", given, err)
	}
	for _, p := range shape.Parts {
		for _, s := range p.Solids {
			if s.Bottom[0][2] < -0.1 || s.Top[0][2] <= s.Bottom[0][2] {
				t.Fatalf("%v: %v has no height", given, s)
			}
			for _, q := range slices.Concat(s.Bottom, s.Top) {
				if math.Abs(q[0]) > shape.Size[0]/2+0.2 || q[1] < -0.2 || q[1] > shape.Size[1]+0.2 || q[2] > shape.Size[2]+0.2 {
					t.Fatalf("%v: %v leaves the box %v", given, q, shape.Size)
				}
			}
		}
	}
	return shape
}

// One measure alone is enough, whichever it is: the usual values of the others fit themselves to it.
func TestUsualStepsFitToWhatWasEntered(t *testing.T) {
	for _, c := range []struct {
		given map[string]float64
		size  [3]float64
		steps int
	}{
		{nil, [3]float64{1000, 1500, 540}, 3},
		{map[string]float64{"depth": 700}, [3]float64{1000, 700, 540}, 3},
		{map[string]float64{"depth": 300}, [3]float64{1000, 300, 540}, 3},
		{map[string]float64{"landing": 1600}, [3]float64{1000, 2200, 540}, 3},
		{map[string]float64{"height": 180}, [3]float64{1000, 1200, 180}, 2},
		{map[string]float64{"height": 1050}, [3]float64{1000, 2400, 1050}, 6},
		{map[string]float64{"risers": 20}, [3]float64{1000, 6600, 540}, 20},
		{map[string]float64{"depth": 1000, "landing": 900}, [3]float64{1000, 1000, 540}, 3},
		{map[string]float64{"depth": 950, "landing": 900, "height": 1050}, [3]float64{1000, 950, 1050}, 2},
	} {
		shape := shapeOf(t, c.given)
		if shape.Size != c.size {
			t.Errorf("%v: size %v, expected %v", c.given, shape.Size, c.size)
		}
		tops := map[float64]bool{}
		for _, p := range shape.Parts {
			for _, s := range p.Solids {
				tops[math.Round(s.Top[0][2])] = true
			}
		}
		if len(tops) != c.steps {
			t.Errorf("%v: %d steps, expected %d", c.given, len(tops), c.steps)
		}
	}
}

// Every limit alone, and any limits together, either give steps in their box or say what does not fit.
func TestLimitsOfSteps(t *testing.T) {
	tpl := Library()["steps"]
	for _, p := range tpl.Params {
		for _, value := range []float64{*p.Min, *p.Max} {
			shapeOf(t, map[string]float64{p.Name: value})
		}
	}
	refused := 0
	for corner := range int(math.Pow(3, float64(len(tpl.Params)))) {
		given := map[string]float64{}
		for i, p := range tpl.Params {
			switch corner / int(math.Pow(3, float64(i))) % 3 {
			case 1:
				given[p.Name] = *p.Min
			case 2:
				given[p.Name] = *p.Max
			}
		}
		if err := tpl.Check(given); err == nil {
			shapeOf(t, given)
		} else if refused++; fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "into a depth of") {
			t.Errorf("%v: %v", given, err)
		}
	}
	if refused == 0 {
		t.Error("no sizes were refused, although 20 steps do not fit into 300 mm")
	}
}

// What cannot be is refused with what can be, in words and not in names of the template.
func TestSizesThatCannotBe(t *testing.T) {
	for _, c := range []struct {
		template, param string
		value           float64
		says            string
	}{
		{"steps", "risers", 0, "number of steps: 0 is not possible, only 2 to 20"},
		{"steps", "risers", 1, "number of steps: 1 is not possible, only 2 to 20"},
		{"steps", "risers", 500, "number of steps: 500 is not possible, only 2 to 20"},
		{"steps", "risers", 2.5, "number of steps: 2.5 is no whole number"},
		{"steps", "width", 100, "width: 100 mm is not possible, only"},
		{"partition", "width", 5, "thickness: 5 mm is not possible, only"},
		{"terrace-roof", "posts", 3.4, "number of posts: 3.4 is no whole number"},
		{"terrace-roof", "rafters", 4.5, "number of rafters: 4.5 is no whole number"},
		{"terrace-roof", "gutter", 0.4, "gutter, 1 or 0: 0.4 is no whole number"},
	} {
		tpl, given := Library()[c.template], map[string]float64{c.param: c.value}
		if err := tpl.Check(given); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s %v: %v", c.template, given, err)
		}
		if _, err := tpl.Build(given, nil, false); fault.CodeOf(err) != fault.Schema {
			t.Errorf("%s %v from a file: %v", c.template, given, err)
		}
	}
}

// A template of a building with the name of one of the library keeps its own defaults.
func TestOwnTemplateNamedStepsStaysAsItIs(t *testing.T) {
	tpl := *Library()["steps"]
	tpl.library = false
	given := map[string]float64{"depth": 1400}
	v, err := tpl.sizes(given)
	want := values{}
	for _, p := range tpl.Params {
		want[p.Name] = p.Default
	}
	want["depth"] = 1400
	if err != nil || !maps.Equal(v, want) {
		t.Errorf("%v %v", v, err)
	}
}
