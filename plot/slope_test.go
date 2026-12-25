package plot_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/plot"
)

// change writes to the invented house on a slope and reads it again.
func change(t *testing.T, files *houses.House, day string, do func(*plot.Change) error) *geometry.Geometry {
	t.Helper()
	b, result := files.Derive()
	if do == nil {
		return result.Geometry
	}
	c, err := plot.Begin(b, result.Geometry, furniture.Origin{Source: "survey", Date: day})
	if err == nil {
		err = do(c)
	}
	if err == nil {
		_, err = c.Write(t.Context(), files, day+"-plot")
	}
	if err != nil {
		t.Fatal(err)
	}
	return change(t, files, day, nil)
}

// Seen from either end, the lower side of a wall is the same one.
func TestTheLowerSideOfAWall(t *testing.T) {
	for _, left := range []bool{true, false} {
		files := houses.Slope(t)
		var id string
		g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
			for name, x := range map[string]float64{"U1": 2000, "U2": 6000} {
				p, _, err := c.Point(name, "", nil)
				if err != nil {
					return err
				}
				c.Beside(p, "p-ground-x1", "p-ground-x2", &furniture.Measure{Value: x}, furniture.Measure{Value: -9000})
				if _, err := c.Ground(name, furniture.Measure{Value: 300}); err != nil {
					return err
				}
			}
			id, err = c.Step(plot.Step{Kind: "wall", From: "U1", To: "U2", Left: left, Away: furniture.Measure{Value: 240}, Down: [2]furniture.Measure{{Value: 700}, {Value: 650}}})
			return err
		})
		i := slices.IndexFunc(g.Site.Barriers, func(b *geometry.Barrier) bool { return b.ID == id })
		if i < 0 {
			t.Fatal("no wall")
		}
		b := g.Site.Barriers[i]
		if len(b.Foot) != 2 {
			t.Fatalf("no foot: %+v", b)
		}
		along := b.Line[1].Plan().Sub(b.Line[0].Plan())
		for n, down := range []float64{700, 650} {
			side := along.Cross(b.Foot[n].Plan().Sub(b.Line[n].Plan()))
			if side > 0 != left || b.Line[n][2]-b.Foot[n][2] < down-1 || b.Line[n][2]-b.Foot[n][2] > down+1 {
				t.Errorf("left %v, end %d: %v %v", left, n, b.Line[n], b.Foot[n])
			}
		}
	}
}

// Somebody plans a driveway, builds it and measures the new ground. The pipe under it stays where it is.
func TestTheHeightFromBeforeStaysKnown(t *testing.T) {
	files := houses.Slope(t)
	pipe := func(g *geometry.Geometry) (geometry.Point3, *geometry.Ground) {
		for _, s := range g.Systems {
			for _, x := range s.Segments {
				for _, p := range x.Ground {
					if x.ID == "g-drain" && p != nil && p.Point == "p-d2" {
						return x.Polyline[len(x.Polyline)-2], p
					}
				}
			}
		}
		t.Fatal("no pipe")
		return geometry.Point3{}, nil
	}
	var id string
	g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		if _, err = c.Ground("D2", furniture.Measure{Value: 410}); err == nil {
			id, err = c.Fall("e-drive", "E4", "E1", 2, nil)
		}
		return err
	})
	place, was := pipe(g)
	change(t, files, "2027-05-01", func(c *plot.Change) error { return c.Built(id, "2027-05-01", "") })
	g = change(t, files, "2027-05-02", func(c *plot.Change) error {
		_, err := c.Ground("D2", furniture.Measure{Value: 290})
		return err
	})
	now, is := pipe(g)
	if place != now || was.Depth == nil || is.Depth == nil || *is.Depth-*was.Depth < 119 || *is.Depth-*was.Depth > 121 {
		t.Errorf("before %v %+v, after %v %+v", place, was, now, is)
	}
	// a second reading of the new ground corrects the first one, not that from before
	g = change(t, files, "2027-05-03", func(c *plot.Change) error {
		_, err := c.Ground("D2", furniture.Measure{Value: 280})
		return err
	})
	if now, is = pipe(g); place != now || is.Depth == nil || *is.Depth-*was.Depth < 129 {
		t.Errorf("corrected: %v %+v", now, is)
	}
	b, _ := files.Derive()
	if o := plot.GroundAt(b, "p-d2"); o == nil || o.Value.Number() != 280 {
		t.Errorf("%+v", o)
	}
	if strings.Count(files.Text(plot.File), "removed") != 1 {
		t.Error("the old surface is still there")
	}
}

func TestNothingIsBuiltOnADayToCome(t *testing.T) {
	files := houses.Slope(t)
	var id string
	change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		id, err = c.Fall("e-drive", "E4", "E1", 2, nil)
		return err
	})
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-11"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Built(id, "2027-01-12", ""); err == nil {
		t.Error("nobody can know that yet")
	}
	if err := c.Built(id, "2027-01-11", ""); err != nil {
		t.Error(err)
	}
}

// A wall that was entered by mistake goes with the heights of its foot: the ground is as it was before.
func TestAWallEnteredByMistakeIsTakenBack(t *testing.T) {
	files := houses.Slope(t)
	level := func(g *geometry.Geometry) float64 {
		return plane.NewSurface(g.Site.Terrain.Facets).Z(plane.P2{4000, 19500})
	}
	before := level(change(t, files, "", nil))
	var id string
	g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		for name, x := range map[string]float64{"U1": 2000, "U2": 6000} {
			p, _, err := c.Point(name, "", nil)
			if err != nil {
				return err
			}
			c.Beside(p, "p-ground-x1", "p-ground-x2", &furniture.Measure{Value: x}, furniture.Measure{Value: 20000})
			if _, err := c.Ground(name, furniture.Measure{Value: -before}); err != nil {
				return err
			}
		}
		id, err = c.Step(plot.Step{Kind: "wall", From: "U1", To: "U2", Away: furniture.Measure{Value: 500}, Down: [2]furniture.Measure{{Value: 700}, {Value: 700}}})
		return err
	})
	if level(g) > before-300 {
		t.Fatalf("no step: %g, before %g", level(g), before)
	}
	g = change(t, files, "2027-01-11", func(c *plot.Change) error { return c.Drop(id) })
	if e := entry(t, files, id); e.State.Or() != building.Removed || e.Props["site.mistake"] != true {
		t.Errorf("%+v", e)
	}
	if now := level(g); now < before-30 || now > before+30 {
		t.Errorf("the ground is at %g, it was at %g", now, before)
	}
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-12"})
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{id, "e-drive", "e-nothing"} {
		if err := c.Drop(wrong); err == nil {
			t.Error(wrong, "was taken away")
		}
	}
}

func entry(t *testing.T, files *houses.House, id string) *building.Element {
	t.Helper()
	b, _ := files.Derive()
	e := b.Element(id)
	if e == nil {
		t.Fatal("no", id)
	}
	return e
}

func TestAGardenWallOnLevelGround(t *testing.T) {
	files := houses.Slope(t)
	files.Edit("model/plot.yaml", "elements:\n", "elements:\n  - {id: \"e-low\", type: \"site:garden_wall\", line: [p-c1, p-c2]}\n")
	for _, level := range []bool{true, false} {
		change(t, files, "2027-01-10", func(c *plot.Change) error { return c.LevelWall("e-low", level) })
		if got := entry(t, files, "e-low").Props["site.level"]; got != level {
			t.Errorf("%v, want %t", got, level)
		}
	}
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "statement", Date: "2027-01-11"})
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"e-wall", "e-bank", "e-drive", "e-nothing"} {
		if err := c.LevelWall(wrong, true); err == nil {
			t.Error(wrong, "is no garden wall on level ground")
		}
	}
}
