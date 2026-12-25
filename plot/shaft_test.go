package plot_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/plot"
	"github.com/layer87-labs/nosquare/storage"
)

func shaftOf(g *geometry.Geometry, id string) (*geometry.Node, string) {
	for _, s := range g.Systems {
		for _, n := range s.Nodes {
			if n.ID == id {
				return n, s.Type
			}
		}
	}
	return nil, ""
}

func areaOf(g *geometry.Geometry, id string) *geometry.SiteArea {
	if i := slices.IndexFunc(g.Site.Areas, func(a *geometry.SiteArea) bool { return a.ID == id }); i >= 0 {
		return g.Site.Areas[i]
	}
	return nil
}

func TestStepsAreEnteredCountedAndTakenBack(t *testing.T) {
	count := func(n float64) *float64 { return &n }
	for name, high := range map[string][2]string{"one way": {"T3", "T4"}, "the other way": {"T4", "T3"}} {
		t.Run(name, func(t *testing.T) {
			files := houses.Slope(t)
			change(t, files, "2027-01-09", func(c *plot.Change) error { return c.Drop("e-steps") })
			var id string
			g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
				id, err = c.Stairs(plot.Stairs{Name: "To the top", Low: [2]string{"T1", "T2"}, High: high})
				return err
			})
			if areaOf(g, "e-steps") != nil {
				t.Error("the steps that were taken back are still there")
			}
			if a := areaOf(g, id); a == nil || a.Rise != nil || a.Props[plot.StepsCount] != nil {
				t.Fatalf("nobody has counted them: %+v", a)
			}
			g = change(t, files, "2027-01-11", func(c *plot.Change) error { return c.Count(id, 15) })
			if a := areaOf(g, id); a.Rise == nil || *a.Rise < 177 || *a.Rise > 179 {
				t.Errorf("rise %v", a.Rise)
			}
			g = change(t, files, "2027-01-12", func(c *plot.Change) error { return c.Count(id, 10) })
			if a := areaOf(g, id); a.Rise == nil || *a.Rise < 266 || *a.Rise > 268 || g.PropertySources[id][plot.StepsCount] != "survey" {
				t.Errorf("rise %v, source %q", a.Rise, g.PropertySources[id][plot.StepsCount])
			}
		})
	}
	b, r := houses.Slope(t).Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-10"})
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]plot.Stairs{
		"one point twice": {Low: [2]string{"T1", "T1"}, High: [2]string{"T3", "T4"}},
		"no such point":   {Low: [2]string{"T1", "nowhere"}, High: [2]string{"T3", "T4"}},
		"one line":        {Low: [2]string{"M1", "M2"}, High: [2]string{"C1", "C1"}},
		"half a step":     {Low: [2]string{"T1", "T2"}, High: [2]string{"T3", "T4"}, Count: count(2.5)},
		"no step":         {Low: [2]string{"T1", "T2"}, High: [2]string{"T3", "T4"}, Count: count(0)},
		"too many":        {Low: [2]string{"T1", "T2"}, High: [2]string{"T3", "T4"}, Count: count(101)},
	} {
		if _, err := c.Stairs(s); err == nil {
			t.Error(name, "was taken")
		}
	}
	for _, id := range []string{"e-drive", "e-nothing"} {
		if c.Count(id, 3) == nil {
			t.Error(id, "has no steps")
		}
	}
}

func TestShaftsAreEnteredMeasuredAndTakenBack(t *testing.T) {
	files := houses.Slope(t)
	ids := map[string]string{}
	kinds := map[string]string{"waste": "plumb:waste_water", "rain": "plumb:rain_water", "any": "plumb:drainage"}
	g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		for water := range kinds {
			if ids[water], err = c.Shaft(plot.Shaft{Water: water, At: "R1"}); err != nil {
				return err
			}
		}
		ids["second"], err = c.Shaft(plot.Shaft{Water: "waste", Name: "At the gate", At: "M1", Above: &furniture.Measure{Value: -30}})
		return err
	})
	for water, kind := range kinds {
		if n, system := shaftOf(g, ids[water]); n == nil || system != kind || n.Cover == nil || n.Cover.Value != nil {
			t.Errorf("%s: %+v in %s, its cover was never measured", water, n, system)
		}
	}
	ground := func(g *geometry.Geometry) float64 {
		n, _ := shaftOf(g, ids["second"])
		if n == nil || n.Cover == nil || n.Cover.Value == nil {
			t.Fatalf("no height: %+v", n)
		}
		return *n.Cover.Value - n.Ground.Terrain
	}
	if up := ground(g); up != -30 {
		t.Errorf("%g", up)
	}
	g = change(t, files, "2027-01-11", func(c *plot.Change) error { return c.Cover(ids["second"], furniture.Measure{Value: 20}) })
	if up := ground(g); up != 20 {
		t.Errorf("%g", up)
	}
	g = change(t, files, "2027-01-12", func(c *plot.Change) error { return c.Drop(ids["second"]) })
	if n, _ := shaftOf(g, ids["second"]); n != nil {
		t.Error("still there")
	}
	if n, _ := shaftOf(g, ids["waste"]); n == nil {
		t.Error("the other one is gone as well")
	}

	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-13"})
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]plot.Shaft{
		"no kind": {At: "R1"}, "a wrong kind": {Water: "oil", At: "R1"}, "no point": {Water: "waste"},
		"inside": {Water: "waste", At: "p-ground-x1/../r"}, "a long name": {Water: "waste", At: "R1", Name: strings.Repeat("a", 500)},
		"far up": {Water: "waste", At: "R1", Above: &furniture.Measure{Value: 2001}},
	} {
		if _, err := c.Shaft(s); err == nil {
			t.Error(name, "was taken")
		}
	}
	if err := c.Drop("n-shaft"); err == nil {
		t.Error("a shaft with pipes was taken away")
	}
	for _, id := range []string{"n-gully", ids["second"], "e-drive", "n-nothing"} {
		if c.Cover(id, furniture.Measure{}) == nil {
			t.Error(id, "is no shaft that is there")
		}
	}
}

// The cover of a shaft may have been recorded as a depth. What is measured now replaces it.
func TestTheHeightOfACoverReplacesItsDepth(t *testing.T) {
	files := houses.Slope(t)
	files.Add(houses.Row{"kind": "dimension", "target": "n-shaft", "param": "depth", "value": 100})
	before, _ := shaftOf(change(t, files, "", nil), "n-shaft")
	g := change(t, files, "2027-01-10", func(c *plot.Change) error { return c.Cover("n-shaft", furniture.Measure{Value: 0}) })
	after, _ := shaftOf(g, "n-shaft")
	if after.Ground.Depth != nil || before.Ground.Depth == nil || *before.Ground.Depth != 100 {
		t.Errorf("before %+v, after %+v", before.Ground, after.Ground)
	}
}

type full struct {
	building.Store
	after int
}

func (f *full) Remove(ctx context.Context, path string) error {
	return f.Store.(building.Remover).Remove(ctx, path)
}

func (f *full) Write(ctx context.Context, path string, data []byte) error {
	if f.after--; f.after == -1 {
		return errors.New("the disk is full")
	}
	return f.Store.Write(ctx, path, data)
}

// When the second file cannot be written, the first one is as it was.
func TestAChangeThatFailsHalfwayLeavesTheFilesAlone(t *testing.T) {
	const shafts = "model/systems/shafts-any.yaml"
	files := houses.Slope(t)
	change(t, files, "2027-01-09", func(c *plot.Change) error {
		_, err := c.Shaft(plot.Shaft{Water: "any", At: "M1"})
		return err
	})
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-10"})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(c.Drop("n-shaft-2"), c.Drop("e-steps")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(t.Context(), &full{files, 1}, "x"); err == nil {
		t.Fatal("no error")
	}
	if text := []byte(files.Text(shafts)); bytes.Contains(text, []byte("site.mistake")) {
		t.Errorf("%s", text)
	}
}

// With real files too, a change that fails leaves no new file behind, wherever it stops.
func TestAChangeThatFailsLeavesNoNewFile(t *testing.T) {
	for after := range 2 {
		files := houses.Slope(t)
		dir, err := storage.OpenDir(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = dir.Close() })
		names, err := files.List(t.Context(), ".")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if err := dir.Write(t.Context(), name, []byte(files.Text(name))); err != nil {
				t.Fatal(err)
			}
		}
		before, _ := dir.List(t.Context(), ".")
		b, r := files.Derive()
		c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-10"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Shaft(plot.Shaft{Water: "any", At: "M1"}); err != nil {
			t.Fatal(err)
		}
		if err := c.Drop("e-steps"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write(t.Context(), &full{dir, after}, "x"); err == nil {
			t.Fatal("no error")
		}
		if now, _ := dir.List(t.Context(), "."); !slices.Equal(now, before) {
			t.Errorf("stopped after %d: %v, before %v", after, now, before)
		}
	}
}

func TestNothingIsEnteredTwiceAtOnePlace(t *testing.T) {
	files := houses.Slope(t)
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-10"})
	if err != nil {
		t.Fatal(err)
	}
	_, steps := c.Stairs(plot.Stairs{Low: [2]string{"T2", "T1"}, High: [2]string{"T3", "T4"}, Planned: true})
	_, shaft := c.Shaft(plot.Shaft{Water: "waste", At: "D2"})
	for _, err := range []error{steps, shaft} {
		if err == nil || !strings.Contains(err.Error(), "there is \"") {
			t.Errorf("%v", err)
		}
	}
	change(t, files, "2027-01-10", func(c *plot.Change) error { return c.Drop("e-steps") })
	change(t, files, "2027-01-11", func(c *plot.Change) error { // what was taken back is no hindrance
		_, err := c.Stairs(plot.Stairs{Low: [2]string{"T1", "T2"}, High: [2]string{"T3", "T4"}})
		return err
	})
}

func TestAPlannedShaftIsBuilt(t *testing.T) {
	files, id := houses.Slope(t), ""
	g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		id, err = c.Shaft(plot.Shaft{Water: "rain", At: "M1", Planned: true})
		return err
	})
	if n, _ := shaftOf(g, id); n.State != building.Planned {
		t.Fatal(n.State)
	}
	g = change(t, files, "2027-01-11", func(c *plot.Change) error { return c.Built(id, "") })
	if n, _ := shaftOf(g, id); n.State != building.Existing {
		t.Error(n.State)
	}
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-12"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Built(id, "") == nil {
		t.Error("built twice")
	}
}

// broken refuses every write after the first ones, also those that would put a file back.
type broken struct {
	building.Store
	after int
}

func (f *broken) Write(ctx context.Context, path string, data []byte) error {
	if f.after--; f.after < 0 {
		return errors.New("no " + path)
	}
	return f.Store.Write(ctx, path, data)
}

func (f *broken) Remove(ctx context.Context, path string) error {
	return f.Store.(building.Remover).Remove(ctx, path)
}

func TestAFileThatCannotBePutBackDoesNotStopTheOthers(t *testing.T) {
	files := houses.Slope(t)
	files.DropLines("observations/slope.jsonl", "g-drain")
	files.Edit("model/systems/drain.yaml", "from: \"n-shaft/out\", to: \"n-street/in\"", "from: \"n-gully/out\", to: \"n-street/in\"")
	files.Edit("model/systems/drain.yaml", "to: \"n-shaft/in\"", "to: \"n-street/in\"")
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-10"})
	if err != nil {
		t.Fatal(err)
	}
	_, entered := c.Shaft(plot.Shaft{Water: "any", At: "M1"})
	if err := errors.Join(c.Drop("n-shaft"), entered, c.Drop("e-steps")); err != nil {
		t.Fatal(err)
	}
	_, err = c.Write(t.Context(), &broken{files, 2}, "x") // the plot fails, then putting back the first file
	if all := fault.All(err); len(all) != 2 || all[0].Place != "model/plot.yaml" || all[1].Place != "model/systems/drain.yaml" {
		t.Errorf("%v", all)
	}
	if names, _ := files.List(t.Context(), "model/systems"); slices.Contains(names, "model/systems/shafts-any.yaml") {
		t.Error("the new file was left behind")
	}
}

func TestAFileThatCameInTheMeantimeIsLeftAlone(t *testing.T) {
	const name, other = "model/systems/shafts-any.yaml", "somebody else's"
	files := houses.Slope(t)
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-10"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Shaft(plot.Shaft{Water: "any", At: "M1"}); err != nil {
		t.Fatal(err)
	}
	if err := files.Write(t.Context(), name, []byte(other)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(t.Context(), files, "x"); err == nil {
		t.Error("no error")
	}
	if got := files.Text(name); got != other {
		t.Errorf("%s", got)
	}
}

// A name in Persian needs a character that nobody sees. The refusal shows the name as it is, without control characters.
func TestTheNameOfTheOneThatIsThereIsReadable(t *testing.T) {
	const name = "\u0645\u06cc\u200c\u0631\u0648\u062f"
	files := houses.Slope(t)
	change(t, files, "2027-01-10", func(c *plot.Change) error {
		_, err := c.Shaft(plot.Shaft{Water: "any", Name: name, At: "M1"})
		return err
	})
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-11"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Shaft(plot.Shaft{Water: "any", At: "M1"})
	for _, lang := range []string{"en", "de"} {
		if all := fault.All(err); len(all) != 1 || !strings.Contains(all[0].In(lang).Message, `"`+name+`"`) {
			t.Errorf("%s: %v", lang, all)
		}
	}
}
