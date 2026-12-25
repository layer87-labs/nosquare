package plot_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/furniture"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/plot"
)

func propose(t *testing.T, files *houses.House, r plot.Rough) (p *plot.Proposal, err error) {
	t.Helper()
	b, result := files.Derive()
	c, err := plot.Begin(b, result.Geometry, furniture.Origin{Source: "survey", Date: "2027-01-10"})
	if err != nil {
		t.Fatal(err)
	}
	if p, err = c.Propose(r); err != nil {
		return nil, err
	}
	if _, err := c.Write(t.Context(), files, "2027-01-10-plot"); err != nil {
		t.Fatal(err)
	}
	return p, nil
}

func ringOf(g *geometry.Geometry) plane.Ring {
	if g.Site == nil || g.Site.Boundary == nil {
		return nil
	}
	return plane.PlanRing(g.Site.Boundary.Ring)
}

// A rectangle from area, width and the distance to the street stands on the right side of the house, whatever wall
// faces the street and in whatever order its corners are named, and nothing of it counts as measured.
func TestARoughPlot(t *testing.T) {
	_, empty := houses.Example(t, "terraced-house").Derive()
	house, _ := plot.House(empty.Geometry)
	walls := plot.Walls(empty.Geometry)
	if len(walls) < 4 {
		t.Fatalf("walls: %v", walls)
	}
	for _, w := range walls {
		for _, turned := range []bool{false, true} {
			name := [2]string{w.From, w.To}
			if turned {
				name = [2]string{w.To, w.From}
			}
			files := houses.Example(t, "terraced-house")
			left := 2000.0
			p, err := propose(t, files, plot.Rough{Area: 700, Width: 20000, Street: 6000, Wall: name, Left: &left, Note: "a guess"})
			if err != nil {
				t.Fatal(name, err)
			}
			if p.Depth != 35000 || p.Middle || math.Abs(p.Left+p.House[0]+p.Right-20000) > 1 || math.Abs(p.Street+p.House[1]+p.Behind-35000) > 1 {
				t.Errorf("%v: %+v", name, p)
			}
			b, r := files.Derive()
			ring := ringOf(r.Geometry)
			if len(ring) != 4 || math.Abs(ring.SquareMetres()-700) > 0.1 {
				t.Fatalf("%v: %v", name, ring)
			}
			for i, want := range []float64{p.Street, p.Right, p.Behind, p.Left} { // the edges, as seen from the street
				a, u := p.Corners[i], plane.Unit(p.Corners[i], p.Corners[(i+1)%4])
				near := math.Inf(1)
				for _, q := range house[0] {
					near = min(near, math.Abs(q.Sub(a).Cross(u)))
				}
				if math.Abs(near-want) > 1 {
					t.Errorf("%v: edge %d lies %.0f from the house, not %.0f", name, i, near, want)
				}
				if x := r.Geometry.Points[slices.IndexFunc(r.Geometry.Points, func(x *geometry.Point) bool { return x.ID == p.Points[i] })]; plane.Dist(plane.P2{*x.X, *x.Y}, a) > 1 {
					t.Errorf("%v: %s lies at %v, %v, not at %v", name, x.ID, *x.X, *x.Y, a)
				}
			}
			_, corners := plot.House(empty.Geometry)
			for _, k := range corners {
				if off := math.Abs(k.At.Sub(p.Corners[0]).Cross(plane.Unit(p.Corners[0], p.Corners[1]))); slices.Contains(name[:], k.Mark) && math.Abs(off-6000) > 1 {
					t.Errorf("%v: corner %s lies %.0f from the street", name, k.Mark, off)
				}
			}
			about := r.Geometry.Site.Boundary
			if about.Provenance != "assumed" || about.Sigma < 900 || !plot.GuessedBoundary(b) {
				t.Errorf("%v: %s ± %v", name, about.Provenance, about.Sigma)
			}
			for _, o := range b.Rows() {
				if b.Outside(o.At) && (o.Source != "assumption" || o.Note != "a guess") {
					t.Errorf("%s: %s %q", o.ID, o.Source, o.Note)
				}
			}
		}
	}
}

// Seen from the street, left is left.
func TestLeftOfARoughPlot(t *testing.T) {
	left := 1000.0
	files := houses.Example(t, "terraced-house")
	_, r := files.Derive()
	house, corners := plot.House(r.Geometry)
	low, _ := house[0].Bounds()
	var front [2]string // the wall at the bottom of the plan: from the street west is on the left
	for i, a := range corners {
		if b := corners[(i+1)%len(corners)]; a.At[1] < low[1]+10 && b.At[1] < low[1]+10 {
			front = [2]string{a.Mark, b.Mark}
		}
	}
	p, err := propose(t, files, plot.Rough{Area: 600, Width: 20000, Street: 5000, Wall: front, Left: &left})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(p.Corners[0][0]-(low[0]-1000)) > 1 || math.Abs(p.Corners[0][1]-(low[1]-5000)) > 1 {
		t.Errorf("front left corner %v, house from %v", p.Corners[0], low)
	}
}

func TestWhatContradictsARoughPlot(t *testing.T) {
	files := houses.Example(t, "terraced-house")
	_, r := files.Derive()
	w := plot.Walls(r.Geometry)[0]
	name := [2]string{w.From, w.To}
	far := 15000.0
	for want, r := range map[string]plot.Rough{
		"wide along the street":   {Area: 600, Width: 3000, Street: 5000, Wall: name},
		"already need":            {Area: 200, Width: 20000, Street: 5000, Wall: name},
		"more than the":           {Area: 600, Width: 20000, Street: 5000, Wall: name, Left: &far},
		"no wall of the house":    {Area: 600, Width: 20000, Street: 5000, Wall: [2]string{"A", "C"}},
		"no such point":           {Area: 600, Width: 20000, Street: 5000, Wall: [2]string{"A", "Z9"}},
		"the area of a plot":      {Area: math.NaN(), Width: 20000, Street: 5000, Wall: name},
		"the width of a plot":     {Area: 600, Width: math.Inf(1), Street: 5000, Wall: name},
		"the distance from the":   {Area: 600, Width: 20000, Street: -1, Wall: name},
		"one of the two is wrong": {Area: 10, Width: 900000, Street: 0, Wall: name},
	} {
		if _, err := propose(t, files, r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if b, _ := files.Derive(); b.Plot != nil {
		t.Error("something was stored")
	}
}

// Threat: a guess takes the place of a boundary that somebody has measured, without a word.
func TestAGuessDoesNotReplaceABoundary(t *testing.T) {
	files := houses.Slope(t)
	b, r := files.Derive()
	w := plot.Walls(r.Geometry)[0]
	rough := plot.Rough{Area: 900, Width: 30000, Street: 5000, Wall: [2]string{w.From, w.To}}
	if _, err := propose(t, files, rough); err == nil || !strings.Contains(err.Error(), "not guessed") {
		t.Fatal(err)
	}
	was := b.Plot.Boundary
	rough.Replace = true
	p, err := propose(t, files, rough)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.Before, " ") != "S1 S2 S3 S4" {
		t.Errorf("before: %v", p.Before)
	}
	b, _ = files.Derive()
	for _, id := range was {
		if b.Point(id) == nil || slices.Contains(b.Plot.Boundary, id) {
			t.Errorf("%s: the measured point is gone or was moved", id)
		}
	}
	if !plot.GuessedBoundary(b) {
		t.Error("the new boundary does not count as guessed")
	}
	// another guess moves the four corners of the last one
	points := len(b.Plot.Points)
	if _, err := propose(t, files, plot.Rough{Area: 1000, Width: 30000, Street: 5000, Wall: rough.Wall}); err == nil {
		t.Fatal("replaced without asking")
	}
	rough.Area, rough.Wall = 1000, [2]string{w.To, w.From}
	if _, err = propose(t, files, rough); err != nil {
		t.Fatal(err)
	}
	b, r = files.Derive()
	if len(b.Plot.Points) != points || math.Abs(ringOf(r.Geometry).SquareMetres()-1000) > 0.1 {
		t.Errorf("%d points, %v m²", len(b.Plot.Points), ringOf(r.Geometry).SquareMetres())
	}
}

// A corner that is measured later lies where it was measured, however wrong the guess was.
func TestMeasuringReplacesAGuess(t *testing.T) {
	files := houses.Example(t, "terraced-house")
	_, r := files.Derive()
	w := plot.Walls(r.Geometry)[0]
	p, err := propose(t, files, plot.Rough{Area: 600, Width: 20000, Street: 5000, Wall: [2]string{w.From, w.To}})
	if err != nil {
		t.Fatal(err)
	}
	truth := p.Corners[0].Add(1, plane.P2{3000, -2500})
	_, corners := plot.House(r.Geometry)
	g := change(t, files, "2027-02-01", func(c *plot.Change) error {
		for _, k := range corners[:3] {
			if err := c.Distance(k.Point, p.Points[0], furniture.Measure{Value: math.Round(plane.Dist(k.At, truth))}); err != nil {
				return err
			}
		}
		return nil
	})
	for _, x := range g.Points {
		if x.ID == p.Points[0] {
			if off := plane.Dist(plane.P2{*x.X, *x.Y}, truth); off > 20 || x.Provenance != "survey" || *x.SigmaXY > 200 {
				t.Errorf("%.0f mm off, %s, ± %v", off, x.Provenance, *x.SigmaXY)
			}
		}
	}
	b, r := files.Derive()
	if len(r.Report.Suspects) > 0 || plot.GuessedBoundary(b) {
		t.Errorf("suspects: %v", r.Report.Suspects)
	}
}

func TestABoundaryNeedsThreePoints(t *testing.T) {
	files := houses.Slope(t)
	b, r := files.Derive()
	c, err := plot.Begin(b, r.Geometry, furniture.Origin{})
	if err != nil {
		t.Fatal(err)
	}
	for want, points := range map[string][]string{"at least three": {"S1", "S2"}, "each point once": {"S1", "S2", "S3", "S1"}, "no such point": {"S1", "S2", "nowhere"}} {
		if err := c.Boundary(points); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", points, err)
		}
	}
	if err := c.Name(strings.Repeat("ä", 81)); err == nil {
		t.Error("a name of 81 characters")
	}
}

// Threat: another part of the house stands nearer to the street than the wall somebody has named, and the shown sum does
// not add up.
func TestARoughPlotAroundAnAngledHouse(t *testing.T) {
	b, r := houses.Fresh(t, houses.Example(t, "detached-house"))
	g := r.Geometry
	x := func(v float64) *float64 { return &v }
	corners := plane.Ring{{0, 0}, {10720, 0}, {10720, 5000}, {6000, 5000}, {6000, 8720}, {0, 8720}}
	storey := ""
	for _, p := range g.Points {
		if p.ID == "p-ground-x1" {
			storey = *p.Storey
		}
	}
	for _, s := range g.Storeys {
		if s.ID == storey {
			s.Outline, s.OutlineParts = corners, nil
		}
	}
	for i, at := range corners[2:5] {
		g.Points = append(g.Points, &geometry.Point{ID: "p-angle-" + string(rune('1'+i)), Storey: &storey, X: x(at[0]), Y: x(at[1])})
	}
	walls := plot.Walls(g)
	if len(walls) != 6 {
		t.Fatalf("%+v", walls)
	}
	set := 0
	for _, w := range walls {
		c, err := plot.Begin(b, g, furniture.Origin{Source: "assumption", Date: "2027-01-10"})
		if err != nil {
			t.Fatal(err)
		}
		p, err := c.Propose(plot.Rough{Area: 900, Width: 25000, Street: 6000, Wall: [2]string{w.From, w.To}, Replace: true})
		if err != nil {
			t.Errorf("%v: %v", w, err)
			continue
		}
		back := 0.0
		for _, q := range corners {
			along := plane.Unit(p.Corners[0], p.Corners[1])
			back = max(back, math.Abs(q.Sub(p.Corners[0]).Cross(along)))
		}
		if math.Abs(p.Depth-p.Street-p.House[1]-p.Behind) > 1 || math.Abs(p.Depth-back-p.Behind) > 1 {
			t.Errorf("%v: %v - %v - %v = %v, and %v from the street to the back of the house", w, p.Depth, p.Street, p.House[1], p.Behind, back)
		}
		if p.House[1] < 8000 {
			set++
		}
	}
	if set == 0 {
		t.Error("no wall stands back: this tests nothing")
	}
}
