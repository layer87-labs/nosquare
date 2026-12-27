package plot_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/plot"
)

func lay(t *testing.T, files *houses.House, k plot.Course) (*plot.Laid, *geometry.SiteArea) {
	t.Helper()
	var laid *plot.Laid
	g := change(t, files, "2027-01-10", func(c *plot.Change) (err error) {
		laid, err = c.Lay(k)
		return err
	})
	return laid, houses.By(t, g.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, laid.ID)
}

// 3 m straight on, a quarter of a circle with 7 m and 3 m straight on again, 4 m wide.
func quarter() plot.Course {
	return plot.Course{ID: "e-new", Width: 4000, Radius: 7000, Along: []plot.Way{{At: "7200,-20000"}, {At: "7200,-10000"}, {At: "17200, -10000"}}}
}

func TestACourseBecomesAnOutline(t *testing.T) {
	files := houses.Slope(t)
	laid, area := lay(t, files, quarter())
	if want := math.Round(6000 + 7000*math.Pi/2); laid.Length != want || laid.Narrow != 4000 {
		t.Errorf("%v mm long and %v wide, not %v and 4000", laid.Length, laid.Narrow, want)
	}
	if laid.Inner == nil || *laid.Inner != 5000 || laid.Outer == nil || *laid.Outer != 9000 {
		t.Errorf("the edges have the radii 5 m and 9 m: %+v", laid)
	}
	if bend := laid.Places[1]; bend.Turn != 90 || bend.To != "right" || *bend.Middle != 7000 {
		t.Errorf("a quarter to the right: %+v", bend)
	}
	// 4 m times 16.996 m; the straight pieces take away a little outside and add a little inside
	if math.Abs(*area.Area.Value-67.98) > 0.25 {
		t.Errorf("%v m²", *area.Area.Value)
	}
	centre, inside, outside := plane.P2{14200, -17000}, 0, 0
	for _, p := range plane.PlanRing(area.Ring) {
		if p[0] < 14200 && p[1] > -17000 {
			switch away := plane.Dist(p, centre); {
			case math.Abs(away-5000) < 1:
				inside++
			case math.Abs(away-9000) < 1:
				outside++
			default:
				t.Errorf("%v lies on neither edge", p)
			}
		}
	}
	if inside < 5 || inside != outside {
		t.Errorf("%d corners inside and %d outside", inside, outside)
	}
	b, _ := files.Derive()
	for _, o := range b.Rows() {
		if o.Kind == observation.Coordinate && strings.HasPrefix(o.At, "p-new-") && (o.Provenance() != observation.Assumed || o.Note == "") {
			t.Errorf("%s was worked out, nobody has measured it", o.At)
		}
	}
}

func TestACourseWithoutARadiusHasCorners(t *testing.T) {
	k := quarter()
	k.Radius = 0
	k.Along[2].Width = 3000
	laid, area := lay(t, houses.Slope(t), k)
	if *laid.Inner != 0 || laid.Outer != nil || laid.Narrow != 3000 || len(area.Ring) != 6 {
		t.Errorf("%+v with %d corners", laid, len(area.Ring))
	}
	ring := plane.PlanRing(area.Ring)
	for _, p := range []plane.P2{{5200, -20000}, {9200, -20000}, {9200, -12000}, {5200, -8000}, {17200, -8500}, {17200, -11500}} {
		if !slices.Contains(ring, p) {
			t.Errorf("no corner at %v: %v", p, ring)
		}
	}
}

// It begins on the boundary and ends exactly at two points that are there, in whatever order they are named.
func TestWhereACourseEnds(t *testing.T) {
	for _, between := range [][2]string{{"E3", "E4"}, {"p-e4", "p-e3"}} {
		laid, area := lay(t, houses.Slope(t), plot.Course{Name: "New drive", Width: 3000, Along: []plot.Way{{At: "7300,-7000"}, {Between: between}}})
		if laid.ID != "e-new-drive" || laid.Ends[1].Left != "p-e4" || laid.Ends[1].Right != "p-e3" || !slices.Contains(area.Points, "p-e3") {
			t.Errorf("it ends at E4 and E3: %+v", laid)
		}
		road := laid.Ends[0].Nearby
		if len(road) == 0 || road[0].What != "boundary" || !road[0].Meets || road[0].Left != 0 {
			t.Errorf("it begins on the boundary: %+v", road)
		}
	}
	laid, _ := lay(t, houses.Slope(t), plot.Course{Width: 3000, Along: []plot.Way{{At: "7300,-7300"}, {At: "2600,-400"}}})
	if m := laid.Ends[0].Nearby[0]; m.Meets || m.Left > 0 && m.Right > 0 {
		t.Errorf("it begins in the road: %+v", m)
	}
	house := slices.IndexFunc(laid.Ends[1].Nearby, func(m plot.Met) bool { return m.What == "house" })
	if house < 0 || laid.Ends[1].Nearby[house].Meets {
		t.Errorf("it ends before the house: %+v", laid.Ends[1])
	}
}

func TestACourseFalls(t *testing.T) {
	k := quarter()
	k.Fall, k.Height = new(-2.0), new(-600.0)
	files := houses.Slope(t)
	_, area := lay(t, files, k)
	b, _ := files.Derive()
	i := slices.IndexFunc(b.Plot.Elements, func(e *building.Element) bool { return e.ID == "e-new" })
	// 14.142 m from end to end, and it rises
	if g := b.Plot.Elements[i].Grade; g == nil || g.From != "p-new-to" || g.To != "p-new-from" || g.Fall != 2 || g.Height == nil || *g.Height != -317 {
		t.Errorf("%+v", g)
	}
	if len(area.Planned) == 0 {
		t.Error("no surface with a height")
	}
	k.Fall, k.Height, k.Along[0].At = nil, nil, "7200,-21000"
	_, area = lay(t, files, k)
	b, r := files.Derive()
	p := houses.By(t, r.Geometry.Points, func(p *geometry.Point) string { return p.ID }, "p-new-from")
	if b.Plot.Elements[i].Grade == nil || *p.Y != -21000 || len(area.Planned) == 0 {
		t.Error("the fall stays, and its end moves with the course")
	}
}

func TestAnotherCourseForTheSameSurface(t *testing.T) {
	files := houses.Slope(t)
	_, before := lay(t, files, quarter())
	k := quarter()
	k.Width, k.Radius = 3500, 0
	laid, area := lay(t, files, k)
	if len(area.Points) != 6 || !slices.Equal(area.Points, before.Points[:6]) || len(laid.Leftover) != len(before.Points)-6 {
		t.Errorf("%v, %v left over", area.Points, laid.Leftover)
	}
}

func TestACourseThatCannotBe(t *testing.T) {
	bend := func(width, radius float64, at ...string) plot.Course {
		k := plot.Course{ID: "e-new", Width: width, Radius: radius}
		for _, x := range at {
			k.Along = append(k.Along, plot.Way{At: x})
		}
		return k
	}
	middle := quarter()
	middle.Along[1] = plot.Way{Between: [2]string{"E3", "E4"}}
	there := quarter()
	there.ID = "e-drive"
	along := plot.Course{Width: 3000, Along: []plot.Way{{At: "0,-3000"}, {Between: [2]string{"5000,-3000", "9000,-3000"}}}}
	for why, k := range map[string]plot.Course{
		"has no room here":           bend(4000, 7000, "0,-20000", "0,-15000", "9000,-15000"),
		"at least 2100 mm":           bend(4000, 2000, "0,-20000", "0,-10000", "9000,-10000"),
		"turns back here by 180":     bend(4000, 0, "0,-20000", "0,-10000", "0,-15000"),
		"the two edges cross":        bend(4000, 0, "0,-20000", "0,-10000", "1000,-10000", "1000,-20000"),
		"2 to 50 places":             bend(4000, 0, "0,-20000"),
		"the width is missing":       bend(0, 0, "0,-20000", "0,-10000"),
		"less than 30 cm":            bend(4000, 0, "0,-20000", "0,-20100"),
		"only for the first and the": middle,
		"is there already":           there,
		"runs along these two":       along,
	} {
		b, r := houses.Slope(t).Derive()
		c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "statement"})
		if err != nil {
			t.Fatal(err)
		}
		if laid, err := c.Lay(k); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, %+v", why, err, laid)
		}
	}
}

// A point of somebody else and one at which a height was measured stay where they are; the course takes the next number.
func TestACourseLeavesMeasuredPointsAlone(t *testing.T) {
	files := houses.Slope(t)
	files.Edit("model/plot.yaml", "points:\n", "points:\n  - {id: \"p-new-1\", kind: \"site\", label: \"Mine\"}\n")
	files.Add(houses.Row{"kind": "coordinate", "at": "p-new-1", "value": []float64{1000, -3000}})
	_, area := lay(t, files, quarter())
	if slices.Contains(area.Points, "p-new-1") || area.Points[0] != "p-new-2" {
		t.Errorf("%v", area.Points)
	}
	files.Add(houses.Row{"kind": "level_transfer", "from": "p-new-2", "to": "s-ground", "value": 700})
	k := quarter()
	k.Along[0].At, k.Radius = "7200,-22000", 0
	laid, area := lay(t, files, k)
	_, r := files.Derive()
	p := houses.By(t, r.Geometry.Points, func(p *geometry.Point) string { return p.ID }, "p-new-2")
	if *p.Y != -20000 || p.Ground == nil || slices.Contains(area.Points, "p-new-2") || slices.Contains(laid.Leftover, "p-new-2") {
		t.Errorf("the height was measured there: %v, %v, %v", *p.Y, area.Points, laid.Leftover)
	}
}
