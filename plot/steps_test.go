package plot_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/plot"
)

// drainUnderSteps plans steps over the point D2 of the drain and returns their id.
func drainUnderSteps(t *testing.T, files *houses.House, day string) (id string) {
	t.Helper()
	change(t, files, day, func(c *plot.Change) (err error) {
		for name, at := range map[string][2]float64{"Q1": {6000, -3000}, "Q2": {7200, -3000}, "Q3": {7200, -1000}, "Q4": {6000, -1000}} {
			p, _, err := c.Point(name, "", nil)
			if err != nil {
				return err
			}
			c.Beside(p, "p-ground-x1", "p-ground-x2", &furniture.Measure{Value: at[0]}, furniture.Measure{Value: at[1]})
		}
		return nil
	})
	change(t, files, day, func(c *plot.Change) (err error) {
		id, err = c.Stairs(plot.Stairs{Low: [2]string{"Q1", "Q2"}, High: [2]string{"Q3", "Q4"}, Planned: true})
		return err
	})
	return id
}

// Threat: the old ground and a depth are entered on the day on which the steps are said to be built, and count from the
// new ground.
func TestNothingCanBeMeasuredOnTheDayItIsBuilt(t *testing.T) {
	files := houses.Slope(t)
	id := drainUnderSteps(t, files, "2027-01-11")
	built := func(day string) error {
		b, r := files.Derive()
		c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-02-01"})
		if err != nil {
			t.Fatal(err)
		}
		return c.Built(id, day, "")
	}
	change(t, files, "2027-01-12", ground("D1", 100)) // beside it
	if err := built("2027-01-12"); err != nil {
		t.Error(err)
	}
	change(t, files, "2027-01-13", ground("D2", 410))
	files.Add(houses.Row{"kind": "dimension", "target": "g-drain/p-d2", "param": "depth", "value": 690, "time": "2027-01-14T10:00:00Z"})
	for day, want := range map[string]bool{"2027-01-12": true, "2027-01-13": false, "2027-01-14": false, "2027-01-15": true} {
		if err := built(day); (err == nil) != want {
			t.Errorf("%s: %v", day, err)
		}
	}
}

// drain is the pipe at D2 and the points on both sides of it.
func drain(t *testing.T, g *geometry.Geometry) (z float64, at, before *geometry.Ground) {
	t.Helper()
	for _, s := range g.Systems {
		for _, x := range s.Segments {
			for i, p := range x.Ground {
				if x.ID == "g-drain" && p != nil && p.Point == "p-d2" {
					return x.Polyline[i][2], p, x.Ground[i-1]
				}
			}
		}
	}
	t.Fatal("no pipe")
	return 0, nil, nil
}

func ground(point string, below float64) func(*plot.Change) error {
	return func(c *plot.Change) error {
		_, err := c.Ground(point, furniture.Measure{Value: below})
		return err
	}
}

// Threat: steps are built over a pipe, and somebody digs down by the depth it had below the ground that was there before.
func TestADepthFromBeforeTheStepsIsUnknown(t *testing.T) {
	files := houses.Slope(t)
	change(t, files, "2027-01-10", ground("D2", 410))
	id := drainUnderSteps(t, files, "2027-01-11")
	place, was, _ := drain(t, change(t, files, "", nil))
	if was.Depth == nil || *was.Depth != 690 || was.StepAfter {
		t.Fatalf("planned steps change nothing yet: %+v", was)
	}
	g := change(t, files, "2027-05-01", func(c *plot.Change) error { return c.Built(id, "2027-05-01", "") })
	z, is, beside := drain(t, g)
	if is.Depth != nil || !beside.StepAfter || z != place {
		t.Errorf("built: %v %+v, beside %+v", z, is, beside)
	}
	if a := areaOf(g, id); a.State != building.Existing || a.Rise != nil {
		t.Errorf("%+v", a)
	}
	// a height read before that day and entered late says nothing about the new ground
	if _, is, _ = drain(t, change(t, files, "2027-04-30", ground("D2", 400))); is.Depth != nil {
		t.Errorf("a height from before: %+v", is)
	}
	z, is, _ = drain(t, change(t, files, "2027-05-02", ground("D2", 280)))
	if is.Depth == nil || math.Abs(*is.Depth-810) > 0.5 || math.Abs(z-place-10) > 0.5 {
		t.Errorf("measured again: %v %+v", z, is)
	}
	// the steps are replaced: the third ground, and heights from before the first are no part of the second
	next := ""
	g = change(t, files, "2028-01-10", func(c *plot.Change) (err error) {
		next, err = c.Stairs(plot.Stairs{Low: [2]string{"Q3", "Q4"}, High: [2]string{"Q1", "Q2"}, Planned: true})
		return err
	})
	if _, is, _ = drain(t, g); is.Depth == nil || areaOf(g, id).State != building.Existing || areaOf(g, next).State != building.Planned {
		t.Errorf("a planned replacement changes nothing yet: %+v", is)
	}
	g = change(t, files, "2028-05-01", func(c *plot.Change) error { return c.Built(next, "2028-05-01", "") })
	if _, is, _ = drain(t, g); is.Depth != nil {
		t.Errorf("replaced: %+v", is)
	}
	if a, b := areaOf(g, id), areaOf(g, next); a != nil && a.State != building.Removed || b.State != building.Existing || entry(t, files, id).Props["site.mistake"] != nil {
		t.Errorf("%+v %+v", a, b)
	}
	again, is, _ := drain(t, change(t, files, "2028-05-02", ground("D2", 380)))
	if is.Depth == nil || math.Abs(*is.Depth-710) > 0.5 || again != z {
		t.Errorf("measured a third time: %v %+v", again, is)
	}
	// taken back: the ground was measured since, so that from before does not come back
	_, is, _ = drain(t, change(t, files, "2028-05-03", func(c *plot.Change) error { return c.Drop(next) }))
	if is.Depth == nil || math.Abs(*is.Depth-710) > 0.5 {
		t.Errorf("taken back: %+v", is)
	}
}

func TestADepthStaysUnknownWhenNobodyMeasuredTheOldGround(t *testing.T) {
	files := houses.Slope(t)
	id := drainUnderSteps(t, files, "2027-01-11")
	change(t, files, "2027-05-01", func(c *plot.Change) error { return c.Built(id, "2027-05-01", "") })
	if _, is, _ := drain(t, change(t, files, "2027-05-02", ground("D2", 290))); is.Depth != nil {
		t.Errorf("%+v", is)
	}
	if _, is, _ := drain(t, change(t, files, "2027-05-03", func(c *plot.Change) error { return c.Drop(id) })); is.Depth != nil {
		t.Errorf("taken back without a height from before: %+v", is)
	}
	files.Add(houses.Row{"kind": "dimension", "target": "g-drain/p-d2", "param": "depth", "value": 550, "time": "2027-05-04"})
	if _, is, _ := drain(t, change(t, files, "", nil)); is.Depth == nil || *is.Depth != 550 {
		t.Errorf("measured from the new ground: %+v", is)
	}
}

func TestADayWithoutAMonthAndNoDayAtAll(t *testing.T) {
	for since, want := range map[string]bool{"2027": false, "2026": true, "2027-05": false, "2027-04": true, "2027-05-02": true, "2027-05-03": false, "soon": false} {
		day, changed := geometry.NewGroundSince(&building.Element{Type: geometry.StepsType, Outline: []string{"a", "b", "c", "d"}, Props: map[string]any{geometry.StepsSince: since}})
		if !changed || geometry.MeasuredBefore("2027-05-02", day) == want {
			t.Errorf("%s: %q %v", since, day, changed)
		}
	}
}

// Threat: how far a cover lay above the old ground is added to the height of the new one.
func TestACoverBesideNewSteps(t *testing.T) {
	files, shaft := houses.Slope(t), "n-shaft"
	change(t, files, "2027-01-08", ground("D2", 410))
	g := change(t, files, "2027-01-09", func(c *plot.Change) error { return c.Cover(shaft, furniture.Measure{Value: 50}) })
	if n, _ := shaftOf(g, shaft); n.Cover == nil || n.Cover.Value == nil || math.Abs(*n.Cover.Value+360) > 1 {
		t.Errorf("%+v", n.Cover)
	}
	id := drainUnderSteps(t, files, "2027-01-11")
	change(t, files, "2027-05-01", func(c *plot.Change) error { return c.Built(id, "2027-05-01", "") })
	g = change(t, files, "2027-05-02", ground("D2", 290)) // the cover is where it was, whatever the ground does
	if n, _ := shaftOf(g, shaft); n.Cover == nil || n.Cover.Value == nil || math.Abs(*n.Cover.Value+360) > 1 {
		t.Errorf("%+v", n.Cover)
	}
	g = change(t, files, "2027-05-03", func(c *plot.Change) error { return c.Cover(shaft, furniture.Measure{Value: 0}) })
	if n, _ := shaftOf(g, shaft); n.Cover.Value == nil || math.Abs(*n.Cover.Value+290) > 1 {
		t.Errorf("%+v", n.Cover)
	}
}

// Threat: a shaft is counted twice after its replacement, or lines at the old one are lost without a word.
func TestAShaftIsReplaced(t *testing.T) {
	files, old, id := houses.Slope(t), "", ""
	change(t, files, "2027-01-09", func(c *plot.Change) (err error) {
		old, err = c.Shaft(plot.Shaft{Water: "any", Name: "Old", At: "M1"})
		return err
	})
	files.Edit("model/systems/drain.yaml", "from: \"n-shaft/out\", to: \"n-street/in\"", "from: \"n-shaft/out\", to: \""+old+"/in\"")
	g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		if _, err := c.Shaft(plot.Shaft{Water: "any", At: "M1"}); err == nil {
			t.Error("two shafts that are there at one point")
		}
		id, err = c.Shaft(plot.Shaft{Water: "any", Name: "New", At: "M1", Planned: true})
		return err
	})
	lines := func(g *geometry.Geometry) (list []string) {
		for _, s := range g.Systems {
			for _, x := range s.Segments {
				if strings.HasPrefix(x.To, old+"/") {
					list = append(list, x.ID)
				}
			}
		}
		return list
	}
	if n, _ := shaftOf(g, old); n.State == building.Removed || len(lines(g)) != 1 {
		t.Errorf("a planned one changes nothing yet: %+v", n)
	}
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-11"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Shaft(plot.Shaft{Water: "any", At: "M1", Planned: true}); err == nil || !strings.Contains(err.Error(), "planned already") {
		t.Errorf("a second one planned: %v", err)
	}
	g = change(t, files, "2027-01-12", func(c *plot.Change) error { return c.Built(id, "", "") })
	was, _ := shaftOf(g, old)
	is, _ := shaftOf(g, id)
	if was != nil && was.State != building.Removed || is.State != building.Existing || len(lines(g)) != 1 {
		t.Errorf("%+v %+v %v", was, is, lines(g))
	}
	b, r = files.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, f := range found {
		if f.Rule == "line_at_removed_shaft" && f.Objects[0] == lines(g)[0] && f.Objects[1] == old {
			named++
		}
	}
	if named != 1 {
		t.Errorf("%d hints for the line at the old shaft", named)
	}
	// one that was only planned can be taken back, and the old one stays
	files = houses.Slope(t)
	change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		id, err = c.Stairs(plot.Stairs{Low: [2]string{"T1", "T2"}, High: [2]string{"T3", "T4"}, Planned: true})
		return err
	})
	g = change(t, files, "2027-01-11", func(c *plot.Change) error { return c.Drop(id) })
	if areaOf(g, "e-steps").State != building.Existing || areaOf(g, id) != nil && areaOf(g, id).State != building.Removed {
		t.Error("the old steps went with the planned ones")
	}
}

// Threat: another surface is planned over one that was built, and the heights of both grounds are mixed into one.
func TestAPlanOverANewSurfaceKeepsTheDepth(t *testing.T) {
	files, id := houses.Slope(t), ""
	change(t, files, "2027-01-10", ground("D2", 410))
	change(t, files, "2027-01-11", func(c *plot.Change) (err error) {
		id, err = c.Fall("e-drive", "E4", "E1", 2, nil)
		return err
	})
	change(t, files, "2027-05-01", func(c *plot.Change) error { return c.Built(id, "2027-05-01", "") })
	z, was, _ := drain(t, change(t, files, "2027-05-02", ground("D2", 290)))
	g := change(t, files, "2027-06-01", func(c *plot.Change) error {
		height := -100.0
		_, err := c.Fall(id, "E4", "E1", 3, &height)
		return err
	})
	again, is, _ := drain(t, g)
	if was.Depth == nil || is.Depth == nil || *is.Depth != *was.Depth || again != z || is.Planned == nil || is.Planned.Depth == nil ||
		math.Abs(*is.Planned.Depth-(*is.Planned.Terrain-z)) > 1 {
		t.Errorf("before %v %+v, after %v %+v", z, was, again, is)
	}
}

// Threat: a day in another form sorts before every other one, or nobody can tell which of two days came first, and a depth
// from the old ground is shown as known. The steps lie 300 mm above the old ground: the depth there is 990, never 690.
func TestADayThatNobodyCanRead(t *testing.T) {
	for since, known := range map[string]bool{"12.05.2027": false, "05/2027": false, "1.5.": false, "soon": false, "2027-13-01": false, "2027-05-12": true, "2027-05": true} {
		files := houses.Slope(t)
		change(t, files, "2027-01-10", ground("D2", 410))
		id := drainUnderSteps(t, files, "2027-01-11")
		change(t, files, "2027-05-12", func(c *plot.Change) error { return c.Built(id, "2027-05-12", "") })
		files.Edit(plot.File, "2027-05-12", since)
		_, is, _ := drain(t, change(t, files, "2027-06-02", ground("D2", 110)))
		if known != (is.Depth != nil) || known && math.Abs(*is.Depth-990) > 0.5 {
			t.Errorf("%s: %+v", since, is)
		}
		if named(t, files, "ground_day_unreadable", id) == known {
			t.Errorf("%s: check names it: %v", since, !known)
		}
	}
	// the time of a measurement, for steps and for a driveway
	for _, when := range []string{"31.03.2026", "31.03.2027", "", "spring", "2027", "2027-05", "2027-05-20"} {
		for _, steps := range []bool{true, false} {
			files := houses.Slope(t)
			change(t, files, "2027-01-10", ground("D2", 410))
			id := ""
			if steps {
				id = drainUnderSteps(t, files, "2027-01-11")
			} else {
				change(t, files, "2027-01-11", func(c *plot.Change) (err error) {
					id, err = c.Fall("e-drive", "E4", "E1", 2, nil)
					return err
				})
			}
			change(t, files, "2027-05-01", func(c *plot.Change) error { return c.Built(id, "2027-05-01", "") })
			if steps && when == "2027-05-20" { // only the month of the change is known, and it was measured in it
				files.Edit(plot.File, "2027-05-01", "2027-05")
			}
			row := houses.Row{"kind": "level_transfer", "from": "p-d2", "to": "s-ground", "value": 110}
			if when != "" {
				row["time"] = when
			}
			files.Add(row)
			_, is, _ := drain(t, change(t, files, "2027-06-02", ground("D2", 110)))
			if is.Depth == nil || math.Abs(*is.Depth-990) > 0.5 {
				t.Errorf("%q, steps %v: %+v", when, steps, is)
			}
			if unclear := steps || when != "2027-05-20"; named(t, files, "ground_undated", "p-d2") != unclear {
				t.Errorf("%q, steps %v: check names it: %v", when, steps, !unclear)
			}
		}
	}
}

func named(t *testing.T, files *houses.House, rule, id string) bool {
	t.Helper()
	b, r := files.Derive()
	found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(found, func(f check.Finding) bool { return f.Rule == rule && slices.Contains(f.Objects, id) })
}

// builtWith says that something is built, with an answer for what was measured on that day; "before" and "after" get the
// mark of the values that are there.
func builtWith(t *testing.T, files *houses.House, id, today, day, answer string) error {
	t.Helper()
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: today})
	if err != nil {
		t.Fatal(err)
	}
	if answer == plot.BeforeWork || answer == plot.AfterWork {
		answer += ":" + c.DayValues(id, day).Mark
	}
	if err := c.Built(id, day, answer); err != nil {
		return err
	}
	_, err = c.Write(t.Context(), files, today+"-plot")
	return err
}

// Threat: the advice for a day on which something was measured leads to a wrong depth.
func TestMeasuredOnTheDayOfTheWork(t *testing.T) {
	prepare := func() (files *houses.House, id string) {
		files = houses.Slope(t)
		change(t, files, "2027-01-10", ground("D2", 410))
		return files, drainUnderSteps(t, files, "2027-01-11")
	}
	depth := func(files *houses.House, want float64) {
		t.Helper()
		if _, is, _ := drain(t, change(t, files, "", nil)); want == 0 && is.Depth != nil || want > 0 && (is.Depth == nil || math.Abs(*is.Depth-want) > 0.5) {
			t.Errorf("not %v: %+v", want, is)
		}
	}
	refused := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: %v", want, err)
		}
	}
	// the new ground was measured in the evening
	files, id := prepare()
	change(t, files, "2027-05-01", ground("D2", 110))
	refused(builtWith(t, files, id, "2027-05-02", "2027-05-01", ""), "before the work, after it, or both")
	refused(builtWith(t, files, id, "2027-05-02", "2027-05-01", ""), "110 mm lower than the floor (")
	refused(builtWith(t, files, id, "2027-05-02", "2027-05-01", "after:"), "for exactly these values")
	if err := builtWith(t, files, id, "2027-05-02", "2027-05-01", "after"); err != nil {
		t.Fatal(err)
	}
	b, _ := files.Derive()
	if b.Element(id).Props["site.since"] != "2027-05-01" {
		t.Errorf("since %v", b.Element(id).Props["site.since"])
	}
	change(t, files, "2027-05-03", ground("D2", 110))
	if _, is, _ := drain(t, change(t, files, "", nil)); is.Depth != nil && math.Abs(*is.Depth-690) < 1 {
		t.Errorf("the old depth: %+v", is)
	}
	// the old ground was measured in the morning
	files, id = prepare()
	change(t, files, "2027-05-01", ground("D2", 400))
	refused(builtWith(t, files, id, "2027-05-01", "2027-05-01", "before"), "from tomorrow on")
	if err := builtWith(t, files, id, "2027-05-02", "2027-05-01", "before"); err != nil {
		t.Fatal(err)
	}
	depth(files, 0)
	change(t, files, "2027-05-02", ground("D2", 110))
	depth(files, 980) // 690 below the ground of the morning

	// twice at one place, replaced or as two rows: both before the work, both after it, or one before and one after
	twice := func(first, second float64, replaced bool) (*houses.House, string) {
		files, id := prepare()
		if replaced {
			change(t, files, "2027-05-01", ground("D2", first))
			change(t, files, "2027-05-01", ground("D2", second))
		} else {
			for i, value := range []float64{first, second} {
				files.Add(houses.Row{"kind": "level_transfer", "from": "p-d2", "to": "s-ground", "value": value, "time": fmt.Sprintf("2027-05-01T0%d:00:00.123456Z", 8+i)})
			}
		}
		return files, id
	}
	for _, replaced := range []bool{true, false} {
		files, id = twice(409, 411, replaced)
		if replaced {
			refused(builtWith(t, files, id, "2027-05-03", "2027-05-01", ""), "409 mm lower than the floor (Ground floor), 2027-05-01, replaced since")
		} else {
			refused(builtWith(t, files, id, "2027-05-03", "2027-05-01", ""), "2027-05-01 09:00 UTC")
		}
		if err := builtWith(t, files, id, "2027-05-03", "2027-05-01", "before"); err != nil {
			t.Fatal(err)
		}
		change(t, files, "2027-05-04", ground("D2", 110))
		if _, is, _ := drain(t, change(t, files, "", nil)); is.Depth == nil || math.Abs(*is.Depth-990) > 1.5 {
			t.Errorf("twice before, replaced %v: %+v", replaced, is)
		}

		// after the work, the old ground is the one from January, or nobody knows it any more
		files, id = twice(109, 111, replaced)
		if err := builtWith(t, files, id, "2027-05-03", "2027-05-01", "after"); err != nil {
			t.Fatal(err)
		}
		if _, is, _ := drain(t, change(t, files, "", nil)); is.Depth != nil && math.Abs(*is.Depth-990) > 1.5 {
			t.Errorf("twice after, replaced %v: %+v", replaced, is)
		}

		files, id = twice(410, 110, replaced)
		refused(builtWith(t, files, id, "2027-05-03", "2027-05-01", "both"), "with the day of today")
	}
	files, id = twice(140, 410, true) // a typing error
	if err := builtWith(t, files, id, "2027-05-03", "2027-05-01", "before"); err != nil {
		t.Fatal(err)
	}
	change(t, files, "2027-05-04", ground("D2", 110))
	depth(files, 990)

	// both, at two places: only somebody who was there knows
	files, id = prepare()
	change(t, files, "2027-05-01", ground("D2", 410))
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-05-02"})
	if err != nil {
		t.Fatal(err)
	}
	seen := "before:" + c.DayValues(id, "2027-05-01").Mark
	change(t, files, "2027-05-01", ground(corner(t, files, id), 100))
	refused(builtWith(t, files, id, "2027-05-02", "2027-05-01", seen), "for exactly these values") // one more since then
	refused(builtWith(t, files, id, "2027-05-02", "2027-05-01", "both"), "with the day of today")

	// the way out: the morning, built, and the evening entered again with the day of today
	files, id = prepare()
	change(t, files, "2027-05-01", ground("D2", 410))
	if err := builtWith(t, files, id, "2027-05-02", "2027-05-01", "before"); err != nil {
		t.Fatal(err)
	}
	change(t, files, "2027-05-02", ground("D2", 110))
	depth(files, 990)
}

// corner is the name of the first corner of an element.
func corner(t *testing.T, files *houses.House, id string) string {
	t.Helper()
	b, _ := files.Derive()
	return b.Element(id).Outline[0]
}

// Threat: a depth that was given for a whole line is not seen, because the line only ends in the steps.
func TestTheDepthOfAWholeLineIsSeen(t *testing.T) {
	for _, target := range []string{"g-drain", "g-drain/p-d2"} {
		files := houses.Slope(t)
		id := drainUnderSteps(t, files, "2027-01-11")
		files.Add(houses.Row{"kind": "dimension", "target": target, "param": "depth", "value": 690, "time": "2027-05-01"})
		b, r := files.Derive()
		c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-06-01"})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Built(id, "2027-05-01", ""); err == nil {
			t.Errorf("%s: a depth from this day was not seen", target)
		}
	}
}

func TestSinceWhenStepsAreThere(t *testing.T) {
	files := houses.Slope(t)
	change(t, files, "2027-02-01", ground("T1", 500))
	b, r := files.Derive()
	for day, want := range map[string]string{"2027-02-01": "at this time, at T1", "2027-02": "at this time, at T1", "2027-01-31": "", "2027": "at this time", "2027-07-01": "still to come", "": ""} {
		err := plot.CheckSince(b, r.Geometry, "e-steps", day, "2027-06-01")
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v", day, err)
		}
	}
}

// A replacement that stands a little beside the old steps does not replace them, and somebody has to say so.
func TestStepsBesideOthers(t *testing.T) {
	files, id := houses.Slope(t), ""
	id = drainUnderSteps(t, files, "2027-01-11")
	change(t, files, "2027-01-12", func(c *plot.Change) error { return c.Built(id, "2027-01-12", "") })
	if named(t, files, "steps_twice", id) {
		t.Error("alone")
	}
	other := ""
	change(t, files, "2027-01-13", func(c *plot.Change) error {
		for name, at := range map[string][2]float64{"U1": {6001, -3000}, "U2": {7201, -3000}, "U3": {7201, -1000}, "U4": {6001, -1000}} {
			p, _, err := c.Point(name, "", nil)
			if err != nil {
				return err
			}
			c.Beside(p, "p-ground-x1", "p-ground-x2", &furniture.Measure{Value: at[0]}, furniture.Measure{Value: at[1]})
		}
		return nil
	})
	change(t, files, "2027-01-14", func(c *plot.Change) (err error) {
		other, err = c.Stairs(plot.Stairs{Low: [2]string{"U1", "U2"}, High: [2]string{"U3", "U4"}, Planned: true})
		return err
	})
	if !named(t, files, "steps_twice", other) {
		t.Error("nobody says that the old steps stay")
	}
}

// A month that was over before the change is clear enough.
func TestAMonthBeforeTheChange(t *testing.T) {
	for when, known := range map[string]bool{"2026": true, "2027-01": true, "2027-05": false, "2027-06": false} {
		files := houses.Slope(t)
		id := drainUnderSteps(t, files, "2027-01-11")
		files.Add(houses.Row{"kind": "level_transfer", "from": "p-d2", "to": "s-ground", "value": 410, "time": when})
		change(t, files, "2027-05-01", func(c *plot.Change) error { return c.Built(id, "2027-05-01", "") })
		_, is, _ := drain(t, change(t, files, "2027-06-02", ground("D2", 110)))
		if known != (is.Depth != nil) || known && math.Abs(*is.Depth-990) > 0.5 {
			t.Errorf("%s: %+v", when, is)
		}
	}
}
