package plot_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
)

// planned is the plot with a new driveway along a course.
func planned(t *testing.T) *houses.House {
	t.Helper()
	files, k := houses.Slope(t), quarter()
	k.Fall = new(2.0)
	lay(t, files, k)
	return files
}

// refused tells why something planned cannot be taken away.
func refused(t *testing.T, files *houses.House, id string) error {
	t.Helper()
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Date: "2027-02-01"})
	if err == nil {
		err = c.Drop(id)
	}
	if err == nil {
		_, err = c.Write(t.Context(), files, "2027-02-01-plot")
	}
	return err
}

// Threat: something was said about a planned surface, and so nobody can discard it any more; or its hundred computed
// corners stay in the garden for ever.
func TestDiscardingTakesAlongWhatHangsOnIt(t *testing.T) {
	files := planned(t)
	before, _ := houses.Slope(t).Derive()
	row := func(id, kind string, more houses.Row) houses.Row {
		r := houses.Row{"id": id, "kind": kind, "sigma": 5, "by": "test", "source": "assumption", "time": "2027-01-10T10:00:00Z"}
		for k, v := range more {
			r[k] = v
		}
		return r
	}
	files.Add(
		row("o-new-1", "dimension", houses.Row{"target": "e-new", "param": "thickness", "value": 400}),
		row("o-new-2", "dimension", houses.Row{"target": "e-new", "param": "thickness", "value": 450, "supersedes": "o-new-1"}),
		row("o-new-3", "dimension", houses.Row{"target": "e-drive", "param": "thickness", "value": 300, "supersedes": "o-new-2"}),
		row("o-new-4", "property", houses.Row{"target": "e-new", "param": "site.surface", "value": "gravel"}),
		row("o-new-5", "note", houses.Row{"target": "e-new", "note": "ask the neighbour"}),
	)
	if err := files.Write(t.Context(), "model/bindings/garden.yaml", []byte("bindings:\n  - {target: \"e-new\", entity: \"sensor.drive\", role: \"state\"}\n  - {target: \"e-drive\", entity: \"sensor.old\", role: \"state\"}\n")); err != nil {
		t.Fatal(err)
	}
	if err := refused(t, files, "e-new"); err != nil {
		t.Fatal(err)
	}
	after, _ := files.Derive()
	if after.Element("e-new") != nil || len(after.Plot.Points) != len(before.Plot.Points) {
		t.Errorf("%d points are left, there were %d without the driveway", len(after.Plot.Points), len(before.Plot.Points))
	}
	if targets := after.Bindings; len(targets) != len(before.Bindings)+1 || slices.ContainsFunc(targets, func(x building.Binding) bool { return x.Target == "e-new" }) {
		t.Errorf("links to other programs: %+v", after.Bindings)
	}
	kept := false
	for _, o := range after.Rows() {
		kept = kept || o.ID == "o-new-3" && o.Supersedes == ""
		if slices.ContainsFunc(o.Mentioned(), func(id string) bool { return strings.HasPrefix(id, "p-new-") || id == "e-new" }) {
			t.Errorf("%s is about what is gone", o.ID)
		}
	}
	if !kept {
		t.Error("a measurement of something else went along")
	}
}

// A corner where somebody has measured the ground, or where something stands, is no longer only that of the driveway.
func TestDiscardingLeavesWhatIsUsedElsewhere(t *testing.T) {
	files := planned(t)
	change(t, files, "2027-01-11", func(c *plot.Change) error {
		if _, err := c.Ground("p-new-1", furniture.Measure{Value: 300}); err != nil {
			return err
		}
		_, err := c.Element("tree", "Tree", []string{"p-new-2"}, false, building.Existing, nil)
		return err
	})
	for name, text := range map[string]string{
		"model/found.yaml": "found:\n  - {id: found-1, kind: cable, live: unknown, spots: [{point: p-new-3}]}\n",
		"todo.yaml":        "entries:\n  - {id: td-1, kind: job, state: open, place: p-new-4, text: \"Look here\"}\n",
	} {
		if err := files.Write(t.Context(), name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := refused(t, files, "e-new"); err != nil {
		t.Fatal(err)
	}
	b, _ := files.Derive()
	var left []string
	for _, p := range b.Plot.Points {
		if strings.HasPrefix(p.ID, "p-new-") {
			left = append(left, p.ID)
		}
	}
	if !slices.Equal(left, []string{"p-new-1", "p-new-2", "p-new-3", "p-new-4"}) {
		t.Error(left)
	}
	if !slices.ContainsFunc(b.Rows(), func(o *observation.Observation) bool {
		return o.Kind == observation.LevelTransfer && slices.Contains(o.Mentioned(), "p-new-1")
	}) {
		t.Error("the measured height is gone")
	}
}

func TestDiscardingWhatSomethingElseStandsOn(t *testing.T) {
	files := houses.Slope(t)
	files.Edit("model/plot.yaml", "elements:", `elements:
  - {id: "e-carport", type: "site:outbuilding", state: "planned", outline: [p-m1, p-m2, p-r3]}
  - {id: "e-frame", type: "site:planter", state: "planned", outline: [p-m1, p-m2, p-r3], around: "e-carport"}`)
	if err := refused(t, files, "e-carport"); err == nil || !strings.Contains(err.Error(), "e-frame stands on it") {
		t.Errorf("%v", err)
	}
}
