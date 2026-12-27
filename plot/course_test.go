package plot_test

import (
	"fmt"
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
	for _, p := range []plane.P2{{5200, -20000}, {9200, -20000}, {9200, -12000}, {5200, -7900}, {17200, -8500}, {17200, -11500}} {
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

// Which side of the boundary the surface begins on decides the sign of what is missing.
func TestWhatIsMissingToTheBoundary(t *testing.T) {
	for _, x := range []struct {
		at  string
		gap float64
	}{{"7200,-6400", 600}, {"7200,-7400", -400}} {
		laid, _ := lay(t, houses.Slope(t), plot.Course{Width: 3000, Along: []plot.Way{{At: x.at}, {At: "7200,-1500"}}})
		if m := laid.Ends[0].Nearby[0]; m.What != "boundary" || m.Left != x.gap || m.Right != x.gap || m.Meets || m.Guessed || laid.Boundary != plot.BoundaryRecorded {
			t.Errorf("from %s: %+v, %s", x.at, m, laid.Boundary)
		}
	}
}

// A bend needs room for the greatest width in it, and its edges have the width of every place in it.
func TestABendWithAnotherWidth(t *testing.T) {
	k := quarter()
	k.Along[0].Width, k.Along[2].Width = 2000, 6000
	laid, area := lay(t, houses.Slope(t), k)
	centre, widths := plane.P2{14200, -17000}, []float64{}
	ring := plane.PlanRing(area.Ring)
	for i := range len(ring) / 2 {
		right, left := ring[i], ring[len(ring)-1-i]
		if right[0] < 14100 && right[1] > -16900 {
			widths = append(widths, plane.Dist(left, centre)-plane.Dist(right, centre))
		}
	}
	if len(widths) < 4 || !slices.IsSorted(widths) || widths[len(widths)-1]-widths[0] < 1200 {
		t.Errorf("it gets wider all the way through the bend: %v", widths)
	}
	if *laid.Inner >= 5000 {
		t.Errorf("%v at the widest place of the bend", *laid.Inner)
	}
	k.Radius = 2100
	b, r := houses.Slope(t).Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{Source: "statement"})
	if err != nil {
		t.Fatal(err)
	}
	if laid, err := c.Lay(k); err == nil || !strings.Contains(err.Error(), "has to be at least") {
		t.Errorf("4 m in the middle and more after it need more than 2.1 m: %+v, %v", laid, err)
	}
}

// Where a bend begins at the start, or where the one before ends, there is one corner on each side and not two.
func TestABendWithoutAStraightPieceBefore(t *testing.T) {
	for _, along := range [][]plot.Way{
		{{At: "0,-40000"}, {At: "5000,-40000"}, {At: "5000,-30000"}},
		{{At: "0,-40000"}, {At: "10000,-40000"}, {At: "10000,-30000"}, {At: "20000,-30000"}},
	} {
		_, area := lay(t, houses.Slope(t), plot.Course{Width: 3000, Radius: 5000, Along: along})
		ring := plane.PlanRing(area.Ring)
		for i, p := range ring {
			if plane.Dist(p, ring[(i+1)%len(ring)]) < 100 {
				t.Errorf("twice at %v", p)
			}
		}
	}
}

// What stands at an end is there, planned, only assumed, or somewhere nobody knows; the answer tells them apart.
func TestACourseSaysHowSureItIsOfABuilding(t *testing.T) {
	shed := func(points, state string) *houses.House {
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", "\nelements:\n", "\n  - {id: \"p-g1\", kind: \"site\"}\n  - {id: \"p-g2\", kind: \"site\"}\n  - {id: \"p-g3\", kind: \"site\"}\nelements:\n  - {id: \"e-garage\", type: \"site:outbuilding\", outline: [p-g1, p-g2, p-g3]"+state+"}\n")
		for id, at := range map[string][]float64{"p-g1": {5000, -14000}, "p-g2": {9000, -14000}, "p-g3": {9000, -10000}} {
			if points != "" {
				h.Add(houses.Row{"kind": "coordinate", "at": id, "value": at, "source": points})
			}
		}
		return h
	}
	k := plot.Course{ID: "e-new", Width: 3000, Along: []plot.Way{{At: "7200,-20000"}, {At: "7200,-14300"}}}
	for _, x := range []struct {
		points, state    string
		planned, guessed bool
	}{{"survey", "", false, false}, {"survey", ", state: planned", true, false}, {"assumption", "", false, true}} {
		laid, _ := lay(t, shed(x.points, x.state), k)
		near := laid.Ends[1].Nearby
		i := slices.IndexFunc(near, func(m plot.Met) bool { return m.ID == "e-garage" })
		if i < 0 || near[i].Planned != x.planned || near[i].Guessed != x.guessed || near[i].Left != 300 || laid.Unknown != nil {
			t.Errorf("%+v: %+v, %v", x, near, laid.Unknown)
		}
	}
	if laid, _ := lay(t, shed("", ""), k); !slices.Equal(laid.Unknown, []string{"e-garage"}) {
		t.Errorf("nobody knows where it is: %+v", laid)
	}
	if laid, _ := lay(t, shed("", ", state: removed"), k); laid.Unknown != nil {
		t.Errorf("it is gone: %+v", laid.Unknown)
	}
	files := houses.Slope(t)
	again := plot.Course{ID: "e-new", Width: 3000, Along: []plot.Way{{At: "7200,-6400"}, {At: "7200,-1500"}}}
	for range 2 {
		laid, _ := lay(t, files, again)
		if near := laid.Ends[0].Nearby; len(near) == 0 || near[0].What != "boundary" || near[0].Guessed {
			t.Errorf("its own corners are where the course puts them, also the second time: %+v", near)
		}
	}
	for _, measured := range []bool{true, false} {
		h := houses.Slope(t)
		if !measured {
			h.Edit("observations/2026-01-10-a.jsonl", `"source": "survey"`, `"source": "assumption"`)
		}
		laid, _ := lay(t, h, plot.Course{ID: "e-new", Width: 1500, Along: []plot.Way{{At: "2600,-5000"}, {At: "2600,-300"}}})
		near := laid.Ends[1].Nearby
		if i := slices.IndexFunc(near, func(m plot.Met) bool { return m.What == "house" }); i < 0 || near[i].Guessed == measured {
			t.Errorf("the house is measured: %v, %+v", measured, near)
		}
	}
	// it ends at two points whose place is assumed, so what is missing to the measured boundary is a guess too
	files = houses.Slope(t)
	files.Edit("model/plot.yaml", "\nelements:\n", "\n  - {id: \"p-g1\", kind: \"site\"}\n  - {id: \"p-g2\", kind: \"site\"}\nelements:\n")
	files.Add(houses.Row{"kind": "coordinate", "at": "p-g1", "value": []float64{5700, -6400}, "source": "assumption"},
		houses.Row{"kind": "coordinate", "at": "p-g2", "value": []float64{8700, -6400}, "source": "assumption"})
	laid, _ := lay(t, files, plot.Course{ID: "e-new", Width: 3000, Along: []plot.Way{{At: "7200,-1500"}, {Between: [2]string{"p-g1", "p-g2"}}}})
	if near := laid.Ends[1].Nearby; len(near) == 0 || near[0].What != "boundary" || !near[0].Guessed || laid.Boundary != plot.BoundaryRecorded {
		t.Errorf("where the course ends is assumed: %+v", near)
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
		"no room for an edge":        bend(4000, 0, "0,-20000", "0,-10000", "1000,-10000", "1000,-20000"),
		"an edge between this place": bend(3500, 0, "0,-40000", "1500,-40000", "-4000,-36000"),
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

// A wall on two corners of the surface does not move with it, neither does what ends at one of them.
func TestACourseLeavesPointsAloneThatSomethingStandsOn(t *testing.T) {
	straight := func(x string) plot.Course {
		return plot.Course{ID: "e-new", Width: 3000, Along: []plot.Way{{At: x + ",-20000"}, {At: x + ",-14000"}}}
	}
	files := houses.Slope(t)
	_, before := lay(t, files, straight("7200"))
	files.Edit("model/plot.yaml", "\nelements:\n", "\nelements:\n  - {id: \"e-new-wall\", type: \"site:garden_wall\", line: [\"p-new-1\", \"p-new-2\"]}\n")
	laid, after := lay(t, files, straight("10200"))
	_, r := files.Derive()
	for id, y := range map[string]float64{"p-new-1": -20000, "p-new-2": -14000} {
		p := houses.By(t, r.Geometry.Points, func(p *geometry.Point) string { return p.ID }, id)
		if *p.X != 8700 || *p.Y != y {
			t.Errorf("the wall has moved: %s at %v,%v", id, *p.X, *p.Y)
		}
	}
	if len(before.Points) != 4 || !slices.Equal(laid.Stay, []string{"p-new-1", "p-new-2"}) || slices.Contains(after.Points, "p-new-1") || slices.Contains(after.Points, "p-new-2") {
		t.Errorf("%v, %+v", after.Points, laid)
	}
}

// A lamp of another file and a point that lies between two others need their corners as well, and a point of the fall at
// which a height was measured stays too.
func TestACourseLeavesPointsAloneThatAreNamedElsewhere(t *testing.T) {
	straight := func(x string) plot.Course {
		return plot.Course{ID: "e-new", Width: 3000, Along: []plot.Way{{At: x + ",-20000"}, {At: x + ",-14000"}}}
	}
	for what, x := range map[string]struct {
		change func(*houses.House)
		stay   []string
	}{
		"a lamp": {func(h *houses.House) {
			h.Edit("model/systems/garden-light.yaml", `{point: "p-w2"}`, `{point: "p-new-2"}`)
		}, []string{"p-new-2"}},
		"a point between": {func(h *houses.House) {
			h.Edit("model/plot.yaml", "\nelements:\n", "\n  - {id: \"p-middle\", kind: \"site\", on: [\"p-new-1\", \"p-new-2\"]}\nelements:\n")
		}, []string{"p-new-1", "p-new-2"}},
		"a height": {func(h *houses.House) {
			h.Add(houses.Row{"kind": "level_transfer", "from": "p-new-to", "to": "s-ground", "value": 700})
		}, []string{"p-new-to"}},
	} {
		files := houses.Slope(t)
		k := straight("7200")
		k.Fall = new(2.0)
		lay(t, files, k)
		x.change(files)
		laid, area := lay(t, files, straight("10200"))
		_, r := files.Derive()
		for _, id := range x.stay {
			p := houses.By(t, r.Geometry.Points, func(p *geometry.Point) string { return p.ID }, id)
			if *p.X > 9000 || slices.Contains(area.Points, id) {
				t.Errorf("%s: %s has moved to %v", what, id, *p.X)
			}
		}
		if !slices.Equal(laid.Stay, x.stay) {
			t.Errorf("%s: %v stay", what, laid.Stay)
		}
	}
}

// The corner of a sharp turn without a radius sticks out, to whichever side; a flat turn says nothing.
func TestHowFarACornerSticksOut(t *testing.T) {
	for _, x := range []struct {
		to           string
		first, wants float64
	}{{"17200,-10000", 4000, 0}, {"15200,-18000", 4000, 5226}, {"-800,-18000", 4000, 5226}, {"15200,-18000", 6000, 5226}, {"-800,-18000", 6000, 5226}} { // by 90 and 135 degrees
		k := quarter()
		k.Radius, k.Along[0], k.Along[2].At = 0, plot.Way{At: "7200,-25000", Width: x.first}, x.to
		laid, area := lay(t, houses.Slope(t), k)
		far := 0.0
		for _, p := range plane.PlanRing(area.Ring) {
			if p[1] > -10000 {
				far = max(far, plane.Dist(p, plane.P2{7200, -10000}))
			}
		}
		if got := laid.Places[1].Corner; got != x.wants || got > 0 && math.Abs(got-far) > 2 {
			t.Errorf("%+v: %v, the corner lies %v away", x, got, far)
		}
	}
}

// Without a place for one corner of the boundary, or with a guessed one, the answer says so.
func TestACourseSaysWhatIsKnownAboutTheBoundary(t *testing.T) {
	k := plot.Course{ID: "e-new", Width: 3000, Along: []plot.Way{{At: "7200,-6400"}, {At: "7200,-1500"}}}
	const bound = "boundary: [p-s1, p-s2, p-s3, p-s4]"
	none := houses.Slope(t)
	unplaced := houses.Slope(t)
	unplaced.Edit("model/plot.yaml", "points:\n", "points:\n  - {id: \"p-nowhere\", kind: \"boundary_stone\"}\n")
	unplaced.Edit("model/plot.yaml", bound, "boundary: [p-s1, p-s2, p-s3, p-s4, p-nowhere]")
	none.Edit("model/plot.yaml", ", "+bound, "")
	half := houses.Slope(t)
	half.DropLines("observations/slope.jsonl", `"at": "p-s3"`)
	half.Add(houses.Row{"kind": "distance", "from": "p-s2", "to": "p-s3", "value": 31000})
	for files, want := range map[*houses.House]string{unplaced: plot.BoundaryUnknown, half: plot.BoundaryUnknown, none: plot.BoundaryMissing} {
		laid, _ := lay(t, files, k)
		if laid.Boundary != want || slices.ContainsFunc(laid.Ends[0].Nearby, func(m plot.Met) bool { return m.What == "boundary" }) {
			t.Errorf("%s: %s, %+v", want, laid.Boundary, laid.Ends[0].Nearby)
		}
	}
	guessed := houses.Example(t, "terraced-house")
	_, r := guessed.Derive()
	wall := plot.Walls(r.Geometry)[0]
	p, err := propose(t, guessed, plot.Rough{Area: 900, Width: 25000, Street: 6000, Wall: [2]string{wall.From, wall.To}})
	if err != nil {
		t.Fatal(err)
	}
	from := p.Corners[0].Add(0.5, p.Corners[1].Sub(p.Corners[0]))
	to := from.Add(4000, plane.Unit(p.Corners[1], p.Corners[2]))
	at := func(p plane.P2) plot.Way { return plot.Way{At: fmt.Sprintf("%.0f,%.0f", p[0], p[1])} }
	laid, _ := lay(t, guessed, plot.Course{Width: 3000, Along: []plot.Way{at(from), at(to)}})
	if near := laid.Ends[0].Nearby; laid.Boundary != plot.BoundaryGuessed || len(near) == 0 || near[0].What != "boundary" || !near[0].Guessed {
		t.Errorf("%s, %+v", laid.Boundary, near)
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
