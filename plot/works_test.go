package plot

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/dig"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
)

const oldDrive = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`

// newDrive plans a driveway over the old one. The ground there is a plane: E1 -620, E2 -640, E3 -200, E4 -180 mm, on
// 3.2 by 10.5 m.
func newDrive(t *testing.T, grade string, rows ...houses.Row) (*building.Building, *geometry.Geometry, *geometry.SiteArea) {
	t.Helper()
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+grade+`}`)
	h.Add(rows...)
	b, r := h.Derive()
	return b, r.Geometry, houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
}

const falling = `, grade: {from: "p-e4", to: "p-e1", fall: 2, height: -180}`

func TestHeightsAndEarthOfANewSurface(t *testing.T) {
	b, g, a := newDrive(t, falling)
	w, err := WorksOf(t.Context(), b, g, a)
	if w == nil || err != nil {
		t.Fatal("nothing computed", err)
	}
	// on average it lies (0+20+230+250)/4 = 125 mm above the ground, on 33.6 m²
	if w.Surface == nil || w.Surface.Dig != 0 || math.Abs(w.Surface.Fill-4.2) > 0.1 {
		t.Errorf("earth: %+v", w.Surface)
	}
	if w.Thickness != nil || w.Bottom != nil || w.Layers != nil {
		t.Error("nobody has entered a thickness")
	}
	for i, above := range []float64{230, 250, 20, 0} {
		if c := w.Corners[i]; !c.Measured || c.Above == nil || math.Abs(*c.Above-above) > 2 {
			t.Errorf("%s: %+v", c.At, c)
		}
	}
	for i, fall := range []float64{0, -2, 0, 2} { // E1-E2, E2-E3, E3-E4, E4-E1
		if s := w.Sides[i]; math.Abs(s.Fall-fall) > 0.05 {
			t.Errorf("%s to %s: %v %%", s.From, s.To, s.Fall)
		}
	}

	b, g, a = newDrive(t, falling, houses.Row{"kind": "dimension", "target": "e-new", "param": "thickness", "value": 450, "source": "statement"})
	if w, err = WorksOf(t.Context(), b, g, a); err != nil {
		t.Fatal(err)
	}
	// 450 mm less 125 mm that the new surface lies higher
	if w.Bottom == nil || math.Abs(w.Bottom.Dig-10.9) > 0.1 || w.Bottom.Fill != 0 || w.Layers == nil || math.Abs(*w.Layers-15.1) > 0.1 {
		t.Errorf("with layers: %+v %v", w.Bottom, w.Layers)
	}
	b, g, a = newDrive(t, "")
	if w, _ = WorksOf(t.Context(), b, g, a); w != nil {
		t.Error("without a wanted fall nobody knows its height")
	}
}

// Marking the old driveway as gone digs nothing: the ground is as high as it was measured.
func TestARemovedSurfaceLeavesItsHeights(t *testing.T) {
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", oldDrive, strings.Replace(oldDrive, "outline:", `state: "removed", outline:`, 1)+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
	b, r := h.Derive()
	a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
	w, err := WorksOf(t.Context(), b, r.Geometry, a)
	if err != nil || math.Abs(w.Surface.Fill-4.2) > 0.1 {
		t.Errorf("%+v %v", w, err)
	}
}

func TestAPieceThatIsPartlyDugOff(t *testing.T) {
	piece := []geometry.Point3{{0, 0, -100}, {2000, 0, 100}, {2000, 1000, 100}, {0, 1000, -100}}
	// each half is 1 m² and 50 mm on average
	if got := earth([][]geometry.Point3{piece}, plane.Plane{}); *got != (Earth{0.1, 0.1}) {
		t.Errorf("%+v", got)
	}
	over := make([]plane.P3, 0, len(piece))
	for _, p := range piece {
		over = append(over, plane.P3(p))
	}
	if got := above(over) / 1e9; math.Abs(got-0.05) > 1e-9 {
		t.Error(got)
	}
}

// inTheWay looks at the new driveway after changes of the plot, with further files.
func inTheWay(t *testing.T, grade, plan string, files map[string]string, rows ...houses.Row) (map[string]InTheWay, *float64) {
	t.Helper()
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+grade+`}`+"\n"+plan)
	for name, text := range files {
		if err := h.Write(t.Context(), name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	h.Add(rows...)
	b, r := h.Derive()
	a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
	list, beyond, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
	if err != nil {
		t.Fatal(err)
	}
	found, rest := map[string]InTheWay{}, false
	for _, x := range list {
		if found[x.ID].ID != "" {
			t.Errorf("%s is there twice", x.ID)
		}
		if found[x.ID] = x; !x.InGround() {
			rest = true
		} else if rest {
			t.Errorf("%s stands behind what is not in the ground", x.ID)
		}
	}
	return found, beyond
}

// cable is a system with one line between two new points, and with their places.
func cable(state string, from, to [2]float64) (files map[string]string, points string, rows []houses.Row) {
	files = map[string]string{"model/systems/test.yaml": `system: {id: "sys-test", type: "elec:circuit", name: "Test", source: "n-u1"}
nodes:
  - {id: "n-u1", type: "elec:junction_box", placement: {host: {point: "p-u1"}}, ports: [{id: "out", role: "out"}]}
  - {id: "n-u2", type: "elec:light", placement: {host: {point: "p-u2"}}, ports: [{id: "in", role: "in"}]}
segments:
  - {id: "g-u", type: "elec:cable", from: "n-u1/out", to: "n-u2/in", route: []` + state + `}
`}
	points = "points:\n" + `  - {id: "p-u1", kind: "site", label: "U1"}` + "\n" + `  - {id: "p-u2", kind: "site", label: "U2"}` + "\n"
	return files, points, []houses.Row{place("p-u1", from, 20), place("p-u2", to, 20)}
}

func place(point string, at [2]float64, sigma float64) houses.Row {
	return houses.Row{"kind": "coordinate", "at": point, "value": []float64{at[0], at[1]}, "sigma": sigma}
}

func deep(target string, value, sigma float64, source string) houses.Row {
	return houses.Row{"kind": "dimension", "target": target, "param": "depth", "value": value, "sigma": sigma, "source": source}
}

func ground(point string, height, sigma float64, source string) houses.Row {
	return houses.Row{"kind": "level_transfer", "from": "s-ground", "to": point, "value": height, "sigma": sigma, "source": source}
}

func layers(mm float64) houses.Row {
	return houses.Row{"kind": "dimension", "target": "e-new", "param": "thickness", "value": mm, "source": "statement"}
}

// withCable is inTheWay with a cable. The points stand before those of the plot.
func withCable(t *testing.T, grade, state string, from, to [2]float64, more ...houses.Row) (map[string]InTheWay, InTheWay) {
	t.Helper()
	files, points, rows := cable(state, from, to)
	h := houses.Slope(t)
	files["model/plot.yaml"] = strings.Replace(h.Text("model/plot.yaml"), "points:\n", points, 1)
	for name, text := range files {
		if err := h.Write(t.Context(), name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+grade+`}`)
	h.Add(append(rows, more...)...)
	b, r := h.Derive()
	a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
	list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]InTheWay{}
	for _, x := range list {
		found[x.ID] = x
	}
	return found, found["g-u"]
}

func TestWhatIsInTheWayOfANewSurface(t *testing.T) {
	const more = `  - {id: "e-gone", type: "site:path", state: "removed", outline: [p-e1, p-e2, p-e3, p-e4]}
  - {id: "e-fence", type: "site:fence", line: [p-e1, p-e3]}
  - {id: "e-slope", type: "site:bank", line: [p-e4, p-e3], foot: [p-e1, p-e2]}
  - {id: "e-tree", type: "site:tree", at: "p-d2"}
  - {id: "e-far", type: "site:tree", at: "p-m1"}
`
	found, beyond := inTheWay(t, falling, more, nil, layers(450), houses.Row{"kind": "level_transfer", "from": "p-d2", "to": "s-ground", "value": 410, "sigma": 10, "time": "2026-12-24"})
	if beyond == nil || *beyond != 0 {
		t.Error("all of it lies in the plot", beyond)
	}
	if old := found["e-drive"]; old.Area == nil || math.Abs(*old.Area-33.6) > 0.1 || !old.Whole {
		t.Errorf("the old driveway goes: %+v", old)
	}
	for id, kind := range map[string]string{"e-fence": "wall", "e-slope": "bank", "e-tree": "object", "n-shaft": "device", "g-drain": "line", "g-cable": "line", "e-trench": "trench"} {
		if found[id].Kind != kind {
			t.Errorf("%s: %+v", id, found[id])
		}
	}
	if l := found["e-fence"].Length; l == nil || math.Abs(*l-10977) > 20 {
		t.Error("length of the fence", l)
	}
	for _, id := range []string{"e-lawn", "e-new", "e-gone", "e-far", "g-garden"} {
		if found[id].ID != "" {
			t.Errorf("%s is not in the way", id)
		}
	}
	drain := found["g-drain"]
	at := map[string]dig.Spot{}
	for _, p := range drain.Points {
		at[p.At] = p
	}
	// p-d2: ground -410, new surface about -290, so 690 below the ground is about 810 below the new surface
	if p := at["p-d2"]; p.Below == nil || *p.Depth != 690 || math.Abs(*p.Below-810) > 5 || p.BelowSigma == nil || *p.BelowSigma < 30 || p.Unknown != "" || p.Layers != dig.No {
		t.Errorf("at the shaft: %+v", p)
	}
	if p := at["p-d1"]; p.Depth == nil || p.Below != nil || p.Unknown == "" || p.Layers != dig.Unsaid {
		t.Errorf("nobody has measured the ground there: %+v", p)
	}
	if drain.Layers != dig.Unsaid {
		t.Error("not all of it is known:", drain.Layers)
	}
	if x, _ := inTheWay(t, falling, "", nil); x["g-drain"].Points[0].Layers != dig.Unsaid {
		t.Error("nobody has entered layers")
	}
}

// A line of which one point has no place is no line the geometry could draw, but it is there.
func TestALineWithoutAllItsPlacesIsInTheWay(t *testing.T) {
	found, x := withCable(t, falling, "", [2]float64{7300, -1000}, [2]float64{7300, -3000})
	if x.Kind != "line" || x.Unknown != nil || found["n-u1"].Kind != "device" {
		t.Errorf("both places are known: %+v", x)
	}
	for name, inside := range map[string]bool{"one end lies in it": true, "the known end lies elsewhere": false} {
		h := houses.Slope(t)
		files, points, _ := cable("", [2]float64{}, [2]float64{})
		h.Edit("model/plot.yaml", "points:\n", points)
		h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
		if err := h.Write(t.Context(), "model/systems/test.yaml", []byte(files["model/systems/test.yaml"])); err != nil {
			t.Fatal(err)
		}
		if inside {
			h.Add(place("p-u1", [2]float64{7300, -1000}, 20))
		} else {
			h.Add(place("p-u1", [2]float64{0, 20000}, 20))
		}
		b, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
		if err != nil {
			t.Fatal(err)
		}
		x := houses.By(t, list, func(x InTheWay) string { return x.ID }, "g-u")
		if x.Kind != "line" || len(x.Missing) != 1 || x.Missing[0].ID != "p-u2" && x.Missing[0].ID != "n-u2" || x.Unknown == nil || x.Layers != dig.Unsaid || inside != (len(x.Points) > 0) {
			t.Errorf("%s: %+v", name, x)
		}
	}
}

func TestAFoundLineIsInTheWay(t *testing.T) {
	const points = "points:\n" + `  - {id: "p-u1", kind: "site"}` + "\n" + `  - {id: "p-u2", kind: "site"}` + "\n"
	for name, c := range map[string]struct {
		at     [2][2]float64
		listed bool
		inside bool
	}{
		"in it":           {[2][2]float64{{7300, -4000}, {7300, -2000}}, true, true},
		"some way beside": {[2][2]float64{{1700, -4000}, {1700, -2000}}, true, false},
		"far away":        {[2][2]float64{{7300, 26000}, {5000, 26000}}, false, false},
	} {
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", "points:\n", points)
		h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
		if err := h.Write(t.Context(), "model/found.yaml", []byte(`found:
  - {id: "found-1", kind: "cable", live: "live", spots: [{point: "p-u1"}, {point: "p-u2"}]}
`)); err != nil {
			t.Fatal(err)
		}
		h.Add(place("p-u1", c.at[0], 20), place("p-u2", c.at[1], 20))
		b, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list, func(x InTheWay) bool { return x.ID == "found-1" })
		if (i >= 0) != c.listed {
			t.Errorf("%s: %+v", name, list)
			continue
		}
		if i < 0 {
			continue
		}
		if x := list[i]; x.Kind != dig.Found || x.Type != "cable" || x.Unknown == nil || x.Layers != dig.Unsaid || c.inside != (len(x.Points) > 1) || c.inside == (x.Beside != nil) {
			t.Errorf("%s: %+v", name, x)
		}
	}
}

// The ground at both ends is 200 above the cable, the new surface lies higher where it crosses.
func TestALineThatOnlyCrossesHasItsDepth(t *testing.T) {
	west, east := [2]float64{5000, -5000}, [2]float64{9300, -5000}
	known := []houses.Row{ground("p-u1", -560, 3, "survey"), ground("p-u2", -560, 3, "survey"), deep("g-u/p-u1", 200, 10, "survey"), deep("g-u/p-u2", 220, 10, "survey")}
	_, x := withCable(t, falling, "", west, east, append(known, layers(480))...)
	if x.Length == nil || math.Abs(*x.Length-3200) > 5 || len(x.Points) == 0 {
		t.Fatalf("%+v", x)
	}
	p := x.Points[0]
	if p.Depth == nil || math.Abs(*p.Depth-203) > 1 || p.Below == nil || math.Abs(*p.Below-413) > 3 || len(p.Between) != 2 || p.Place == nil || math.Abs(p.Place[0]-5700) > 5 || p.Source != observation.Survey || p.Layers != dig.Yes || x.Layers != dig.Yes {
		t.Errorf("where it lies highest: %+v, %s", p, x.Layers)
	}
	if _, x = withCable(t, falling, "", west, east, append(known, layers(300))...); x.Layers != dig.No {
		t.Errorf("deeper than the layers all the way: %+v", x)
	}
	if _, x = withCable(t, falling, "", west, east, known[2:]...); len(x.Points) == 0 || x.Points[0].Below != nil || x.Points[0].Unknown == "" || x.Layers != dig.Unsaid {
		t.Errorf("without the ground at its ends: %+v", x)
	}
	if _, x = withCable(t, falling, "", west, east, known[:3]...); len(x.Points) == 0 || x.Points[0].Depth != nil || x.Points[0].Unknown == "" || x.Layers != dig.Unsaid {
		t.Errorf("one depth is not enough: %+v", x)
	}
	if found, _ := withCable(t, falling, `, state: "removed"`, west, east, known...); found["g-u"].ID != "" {
		t.Error("it is gone")
	}
}

// Behind a wall the depth of the next point says nothing.
func TestALineAcrossAWallHasAReason(t *testing.T) {
	_, g, a := newDrive(t, falling)
	s := &geometry.Segment{ID: "g-x", Type: "elec:cable", State: building.Existing, Polyline: []geometry.Point3{{5000, -5000, -760}, {9300, -5000, -760}},
		Ground: []*geometry.Ground{{Point: "p-a", Depth: new(200.0), StepAfter: true}, {Point: "p-b", Depth: new(200.0)}}}
	changed := *g
	changed.Systems = []*geometry.System{{ID: "sys", Segments: []*geometry.Segment{s}}}
	list := dig.Under(&changed, a.Ring, dig.Surface{ID: a.ID})
	x := houses.By(t, list, func(x dig.Below) string { return x.ID }, "g-x")
	if len(x.Points) == 0 || x.Points[0].Depth != nil || !strings.Contains(x.Points[0].Unknown, "wall") {
		t.Errorf("%+v", x)
	}
}

func TestWhatIsAssumedIsSaid(t *testing.T) {
	west, east := [2]float64{5000, -5000}, [2]float64{9300, -5000}
	rows := func(source string, sigma, mm float64) []houses.Row {
		return []houses.Row{ground("p-u1", -560, 3, "survey"), ground("p-u2", -560, 3, "survey"), deep("g-u", 200, sigma, source), layers(mm)}
	}
	for name, c := range map[string]struct {
		source string
		sigma  float64
		mm     float64
		want   string
		class  geometry.Provenance
	}{
		"assumed, deeper":     {"assumption", 5, 300, dig.Unsaid, observation.Assumed},
		"assumed, reached":    {"assumption", 5, 480, dig.Yes, observation.Assumed},
		"read off, deeper":    {"plan", 5, 300, dig.No, observation.Plan},
		"measured, but rough": {"survey", 200, 300, dig.Unsaid, observation.Survey},
		"rough, perhaps":      {"survey", 200, 480, dig.Unsaid, observation.Survey},
	} {
		_, x := withCable(t, falling, "", west, east, rows(c.source, c.sigma, c.mm)...)
		if x.Layers != c.want || len(x.Points) == 0 || x.Points[0].Source != c.class || x.Points[0].BelowSource != c.class || *x.Points[0].Sigma != c.sigma {
			t.Errorf("%s: %+v", name, x)
		}
	}
	// the ground was only guessed
	guessed := []houses.Row{ground("p-u1", -560, 3, "assumption"), ground("p-u2", -560, 3, "assumption"), deep("g-u", 200, 5, "survey"), layers(300)}
	if _, x := withCable(t, falling, "", west, east, guessed...); x.Points[0].Source != observation.Survey || x.Points[0].BelowSource != observation.Assumed || x.Layers != dig.Unsaid {
		t.Errorf("the ground is assumed: %+v", x)
	}
}

func TestALineBesideAnOutline(t *testing.T) {
	from, to := [2]float64{9100, -6000}, [2]float64{9100, 2000} // the edge is at 8900
	if _, x := withCable(t, falling, "", from, to); x.ID != "" {
		t.Errorf("20 cm beside and well known: %+v", x)
	}
	files, points, _ := cable("", from, to)
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", "points:\n", points)
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
	if err := h.Write(t.Context(), "model/systems/test.yaml", []byte(files["model/systems/test.yaml"])); err != nil {
		t.Fatal(err)
	}
	h.Add(place("p-u1", from, 200), place("p-u2", to, 200))
	b, r := h.Derive()
	a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
	list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
	if err != nil {
		t.Fatal(err)
	}
	if x := houses.By(t, list, func(x InTheWay) string { return x.ID }, "g-u"); x.Beside == nil || math.Abs(*x.Beside-200) > 5 || x.Length != nil || x.Unknown == nil || x.Sigma < 200 || x.Layers != dig.Unsaid {
		t.Errorf("it may lie here: %+v", x)
	}
}

// Whoever plans a surface without a wanted fall still gets a word on every depth.
func TestWithoutAHeightEveryDepthHasAReason(t *testing.T) {
	found, _ := inTheWay(t, "", "", nil)
	for _, id := range []string{"g-drain", "g-cable", "n-shaft", "e-trench"} {
		for _, p := range found[id].Points {
			if p.Below == nil && p.Unknown == "" {
				t.Errorf("%s: %+v", id, p)
			}
		}
	}
}

func TestOutsideTheBoundary(t *testing.T) {
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", "boundary: [p-s1, p-s2, p-s3, p-s4]", "boundary: [p-e1, p-e2, p-e3]")
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`)
	for _, c := range []struct {
		from, to string
		want     *float64
	}{{"p-e1", "p-e1", new(16.8)}, {", boundary: [p-e1, p-e2, p-e3]", "", nil}} {
		h.Edit("model/plot.yaml", c.from, c.to)
		b, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		_, beyond, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
		if err != nil || (beyond == nil) != (c.want == nil) || beyond != nil && math.Abs(*beyond-*c.want) > 0.1 {
			t.Errorf("%v m², not %v: %v", beyond, c.want, err)
		}
	}
}

// What was recorded after a planned surface takes nothing off it, unless it stands on it.
func TestANewSurfaceIsComputedForItself(t *testing.T) {
	const half = `outline: [p-e1, p-e2, p-e3]}`
	for name, c := range map[string]struct {
		on   string
		over float64
		also int
	}{
		"nothing":              {"", 33.6, 0},
		"a lawn that is there": {`{id: "e-x", type: "site:lawn", ` + half, 33.6, 0},
		"a path that is gone":  {`{id: "e-x", type: "site:path", state: "removed", ` + half, 33.6, 0},
		"a second variant":     {`{id: "e-x", type: "site:driveway", state: "planned", ` + half, 33.6, 1},
		"a shed that is gone":  {`{id: "e-x", type: "site:outbuilding", state: "removed", ` + half, 33.6, 0},
		"a planned shed":       {`{id: "e-x", type: "site:outbuilding", state: "planned", ` + half, 16.8, 0},
	} {
		h := houses.Slope(t)
		text := oldDrive + "\n" + `  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]` + falling + `}`
		if c.on != "" {
			text += "\n  - " + c.on
		}
		h.Edit("model/plot.yaml", oldDrive, text)
		h.Add(layers(450))
		b, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		w, err := WorksOf(t.Context(), b, r.Geometry, a)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(w.Over-c.over) > 0.1 || len(w.Also) != c.also || c.also > 0 && math.Abs(w.Also[0].Area-16.8) > 0.1 {
			t.Errorf("%s: %v m², also %+v", name, w.Over, w.Also)
		}
		if c.over > 30 && (math.Abs(w.Surface.Fill-4.2) > 0.1 || math.Abs(w.Bottom.Dig-10.9) > 0.1 || math.Abs(*w.Layers-15.1) > 0.1) {
			t.Errorf("%s: %+v %+v %v", name, w.Surface, w.Bottom, *w.Layers)
		}
	}
}

// Volumes need the ground at three places in the surface or near it; what they rest on is said.
func TestEarthNeedsTheGround(t *testing.T) {
	without := func(points ...string) *houses.House {
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
		for _, p := range points {
			h.DropLines("observations/slope.jsonl", `"from": "`+p+`", "to": "s-ground"`)
		}
		h.Add(layers(450))
		return h
	}
	works := func(h *houses.House) *Works {
		b, r := h.Derive()
		w, err := WorksOf(t.Context(), b, r.Geometry, houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new"))
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if w := works(without()); w.Heights != 4 || w.Unsure != 0 || w.Source != observation.Survey || w.NoEarth != "" || w.Outside != 0 || w.Corners[0].Source != observation.Survey || *w.Corners[0].Sigma != 15 {
		t.Errorf("%+v", w)
	}
	none := works(without("p-e1", "p-e2", "p-e3", "p-e4", "p-s1", "p-s2", "p-ground-x2"))
	if none.Surface != nil || none.Bottom != nil || none.NoEarth == "" || none.Heights != 0 || none.Layers == nil || none.Source != "" {
		t.Errorf("all heights are far away: %+v", none)
	}
	for _, c := range none.Corners {
		if c.Ground != nil || c.Above != nil || c.Measured {
			t.Errorf("nobody knows the ground at %+v", c)
		}
	}
	if w := works(without("p-e3", "p-e4", "p-ground-x2")); w.Heights != 2 || w.Surface != nil || w.NoEarth == "" {
		t.Errorf("two heights at the street: %+v", w)
	}
	if w := works(without("p-e4")); w.Heights != 3 || w.Surface == nil || w.Corners[3].Ground == nil || w.Corners[3].Measured || w.Corners[3].Source != "" {
		t.Errorf("one corner is computed: %+v", w)
	}
	h := without("p-e1", "p-e2", "p-e3", "p-e4")
	h.Add(ground("p-e1", -620, 300, "assumption"), ground("p-e2", -640, 300, "assumption"), ground("p-e3", -200, 300, "assumption"), ground("p-e4", -180, 300, "assumption"))
	if w := works(h); w.Heights != 0 || w.Unsure != 4 || w.Source != observation.Assumed || w.Corners[0].Measured || w.Corners[0].Source != observation.Assumed || *w.Corners[0].Sigma != 300 {
		t.Errorf("assumed heights: %+v", w)
	}
}

// Beyond the boundary nobody knows the ground: the m³ say for how many m² they hold, and why not for the rest.
func TestEarthEndsAtTheBoundary(t *testing.T) {
	road := func(at float64, more ...houses.Row) *Works {
		t.Helper()
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", "points:\n", "points:\n"+`  - {id: "p-h1", kind: "site"}`+"\n"+`  - {id: "p-h2", kind: "site"}`+"\n")
		h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-h1, p-h2, p-e3, p-e4]`+falling+`}`)
		h.Add(append([]houses.Row{place("p-h1", [2]float64{5700, at}, 10), place("p-h2", [2]float64{8900, at}, 10), layers(450)}, more...)...)
		b, r := h.Derive()
		w, err := WorksOf(t.Context(), b, r.Geometry, houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new"))
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	first := road(-8000)
	for _, at := range []float64{-8000, -10000, -14000} {
		w := road(at)
		beyond := 3.2 * (-7000 - at) / 1000 // the boundary is at -7000
		if math.Abs(w.Left-beyond) > 0.1 || w.WhyLeft != noGround || math.Abs(w.Over+w.Left-w.Area) > 0.02 || w.Over != first.Over || *w.Surface != *first.Surface || *w.Bottom != *first.Bottom {
			t.Errorf("to %v: %+v %+v", at, w, w.Surface)
		}
		if math.Abs(*w.Layers-0.45*w.Area) > 0.1 || w.Outside > w.Over {
			t.Errorf("to %v: layers %v m³ on %v m², %v m² beyond the heights", at, *w.Layers, w.Area, w.Outside)
		}
		if c := w.Corners[0]; c.Ground != nil || c.Above != nil {
			t.Errorf("nobody knows the ground on the road: %+v", c)
		}
	}
	// somebody has measured the road
	if w := road(-10000, ground("p-h1", -680, 5, "survey"), ground("p-h2", -700, 5, "survey")); w.Left != 0 || w.WhyLeft != "" || w.Over != w.Area || math.Abs(w.Bottom.Dig-first.Bottom.Dig-2) > 0.3 /* 210 mm more on 9.6 m² */ {
		t.Errorf("with heights on the road: %v of %v, left %v, %q, %+v after %+v", w.Over, w.Area, w.Left, w.WhyLeft, w.Bottom, first.Bottom)
	}
	if w := road(-10000, ground("p-h1", -680, 5, "survey")); math.Abs(w.Left-9.6) > 0.1 || w.Over != first.Over {
		t.Errorf("one height is not enough: %+v", w)
	}
}

func TestASurfaceBeyondTheBoundaryHasNoEarth(t *testing.T) {
	h := houses.Slope(t)
	points, rows := "points:\n", []houses.Row{layers(450), ground("p-h1", -700, 5, "survey")}
	for i, at := range [][2]float64{{5700, -7500}, {8900, -7500}, {8900, -9000}, {5700, -9000}} {
		id := "p-h" + string(rune('1'+i))
		points += `  - {id: "` + id + `", kind: "site"}` + "\n"
		rows = append(rows, place(id, at, 10))
	}
	h.Edit("model/plot.yaml", "points:\n", points)
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-h1, p-h2, p-h3, p-h4], grade: {from: "p-h1", to: "p-h4", fall: 2, height: -700}}`)
	h.Add(rows...)
	b, r := h.Derive()
	w, err := WorksOf(t.Context(), b, r.Geometry, houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new"))
	if err != nil || w.Surface != nil || w.Bottom != nil || w.NoEarth != noGround || w.Over != 0 || math.Abs(w.Left-4.8) > 0.1 || w.Layers == nil {
		t.Errorf("%v of %v, left %v, earth %+v %q, %v", w.Over, w.Area, w.Left, w.Surface, w.NoEarth, err)
	}
}

// Up to the boundary the ground runs on from the last heights, and how much of it that is has to be said.
func TestWhatLiesBeyondTheHeightsIsSaid(t *testing.T) {
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
	for _, p := range []string{"p-e1", "p-e2", "p-s1", "p-s2"} {
		h.DropLines("observations/slope.jsonl", `"from": "`+p+`", "to": "s-ground"`)
	}
	b, r := h.Derive()
	w, err := WorksOf(t.Context(), b, r.Geometry, houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new"))
	if err != nil || w.Surface == nil || w.Outside < 1 || w.Outside > w.Over {
		t.Errorf("%+v %v", w, err)
	}
}

func TestReasonsForNoEarthHaveAGermanText(t *testing.T) {
	for _, text := range []string{NoEarth, noGround, noPlot} {
		if !i18n.Has(text) {
			t.Errorf("no German text for %q", text)
		}
	}
}

// A cable with one end in the surface and the other one nowhere: what somebody measured at the known end counts.
func TestADepthAtTheOnlyKnownPointCounts(t *testing.T) {
	h := houses.Slope(t)
	files, points, _ := cable("", [2]float64{}, [2]float64{})
	h.Edit("model/plot.yaml", "points:\n", points)
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
	if err := h.Write(t.Context(), "model/systems/test.yaml", []byte(files["model/systems/test.yaml"])); err != nil {
		t.Fatal(err)
	}
	h.Add(place("p-u1", [2]float64{7300, -1000}, 20), ground("p-u1", -400, 3, "survey"), deep("g-u/p-u1", 150, 10, "survey"), layers(450))
	b, r := h.Derive()
	a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
	list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
	if err != nil {
		t.Fatal(err)
	}
	x := houses.By(t, list, func(x InTheWay) string { return x.ID }, "g-u")
	if len(x.Points) != 2 || x.Points[0].Depth == nil || *x.Points[0].Depth != 150 || x.Points[0].Source != observation.Survey || x.Layers != dig.Yes || len(x.Missing) != 1 {
		t.Errorf("%+v", x)
	}
}

// Both ends are held by two distances and an estimate on the wrong side: the line is drawn at 15.5 m, but it may run through
// the middle of the outline at 7.5 m.
func TestALineWithTwoPossiblePlacesIsNamed(t *testing.T) {
	h := houses.Slope(t)
	files, points, _ := cable("", [2]float64{}, [2]float64{})
	const from = `  - {id: "p-a", kind: "site"}` + "\n" + `  - {id: "p-b", kind: "site"}` + "\n"
	h.Edit("model/plot.yaml", "points:\n", points+from)
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
	if err := h.Write(t.Context(), "model/systems/test.yaml", []byte(files["model/systems/test.yaml"])); err != nil {
		t.Fatal(err)
	}
	rows := []houses.Row{place("p-a", [2]float64{11500, -6000}, 5), place("p-b", [2]float64{11500, 3000}, 5), layers(450)}
	for id, y := range map[string]float64{"p-u1": -4000, "p-u2": 1000} {
		guess := place(id, [2]float64{15300, y}, 1000)
		guess["source"] = "assumption"
		rows = append(rows, guess,
			houses.Row{"kind": "distance", "from": "p-a", "to": id, "value": math.Hypot(4000, y+6000), "sigma": 10},
			houses.Row{"kind": "distance", "from": "p-b", "to": id, "value": math.Hypot(4000, y-3000), "sigma": 10})
	}
	h.Add(rows...)
	b, r := h.Derive()
	a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
	list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"g-u", "n-u1"} {
		x := houses.By(t, list, func(x InTheWay) string { return x.ID }, id)
		if x.Beside == nil || *x.Beside < 6000 || !slices.Contains(x.Two, "p-u1") || x.Unknown == nil || x.Layers != dig.Unsaid {
			t.Errorf("%s: %+v", id, x)
		}
	}
	answer := dig.At(r.Geometry, dig.Place{At: plane.P2{7500, -2000}, Certain: true}, dig.Within, nil)
	answer.Beside(r.Geometry, TwoPlaces(b, r))
	x := houses.By(t, answer.Elsewhere, func(x geometry.Unplaced) string { return x.ID }, "g-u")
	if len(x.Missing) != 2 || slices.ContainsFunc(answer.Elsewhere, func(x geometry.Unplaced) bool { return x.ID == "g-drain" }) {
		t.Errorf("%+v", answer.Elsewhere)
	}
	// a third distance settles both ends
	for id, y := range map[string]float64{"p-u1": -4000, "p-u2": 1000} {
		h.Add(houses.Row{"kind": "distance", "from": "p-e2", "to": id, "value": math.Hypot(15500-8900, y+7000), "sigma": 10})
	}
	b, r = h.Derive()
	if two := TwoPlaces(b, r); two["p-u1"] || two["p-u2"] {
		t.Error("settled:", two)
	}
}

// Whatever the question before digging finds in the outline is in the list of what is in the way, with a depth if it has one.
func TestTheListHasWhatDiggingFinds(t *testing.T) {
	random := rand.New(rand.NewPCG(258, 286))
	depths := 0
	for garden := range 12 {
		h := houses.Slope(t)
		points, nodes, lines := "points:\n", "", ""
		var rows []houses.Row
		for i := range 6 {
			a, z := fmt.Sprintf("p-a%d", i), fmt.Sprintf("p-z%d", i)
			for k, id := range []string{a, z} {
				points += fmt.Sprintf("  - {id: %q, kind: \"site\"}\n", id)
				if k == 0 || random.IntN(4) > 0 { // some ends have no place
					rows = append(rows, place(id, [2]float64{math.Round(4500 + 5500*random.Float64()), math.Round(-7000 + 11000*random.Float64())}, 20))
				}
				if random.IntN(3) > 0 {
					rows = append(rows, deep(fmt.Sprintf("g-%d/%s", i, id), math.Round(100+900*random.Float64()), 20, "survey"))
				}
			}
			nodes += fmt.Sprintf("  - {id: \"n-a%d\", type: \"elec:junction_box\", placement: {host: {point: %q}}, ports: [{id: \"out\", role: \"out\"}]}\n", i, a)
			nodes += fmt.Sprintf("  - {id: \"n-z%d\", type: \"elec:light\", placement: {host: {point: %q}}, ports: [{id: \"in\", role: \"in\"}]}\n", i, z)
			lines += fmt.Sprintf("  - {id: \"g-%d\", type: \"elec:cable\", from: \"n-a%d/out\", to: \"n-z%d/in\", route: []}\n", i, i, i)
		}
		h.Edit("model/plot.yaml", "points:\n", points)
		h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
		if err := h.Write(t.Context(), "model/systems/test.yaml", []byte("system: {id: \"sys-test\", type: \"elec:circuit\", name: \"Test\", source: \"n-a0\"}\nnodes:\n"+nodes+"segments:\n"+lines)); err != nil {
			t.Fatal(err)
		}
		h.Add(rows...)
		b, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
		if err != nil {
			t.Fatal(err)
		}
		listed := map[string]InTheWay{}
		for _, x := range list {
			listed[x.ID] = x
		}
		ring := plane.PlanRing(a.Ring)
		for x := 5750.0; x < 8900; x += 150 {
			for y := -6950.0; y < 3500; y += 150 {
				if !ring.Contains(plane.P2{x, y}) {
					continue
				}
				for _, f := range dig.At(r.Geometry, dig.Place{At: plane.P2{x, y}, Certain: true}, 1, nil).Found {
					if f.Distance > 1 {
						continue
					}
					in := listed[f.ID]
					if in.ID == "" {
						t.Errorf("garden %d: %s is missing", garden, f.ID)
					} else if f.Depth != nil && !slices.ContainsFunc(in.Points, func(s dig.Spot) bool { return s.Depth != nil && *s.Depth <= *f.Depth+1 }) {
						t.Errorf("garden %d: %s lies %v mm deep at %v, %v: %+v", garden, f.ID, *f.Depth, x, y, in)
					} else if f.Depth != nil {
						depths++
					}
				}
			}
		}
		for _, x := range r.Geometry.Points { // and at every point itself
			if x.X == nil || x.Y == nil || !ring.Contains(plane.P2{*x.X, *x.Y}) {
				continue
			}
			for _, f := range dig.At(r.Geometry, dig.Place{At: plane.P2{*x.X, *x.Y}, Certain: true}, 1, nil).Found {
				if f.Distance <= 1 && f.Depth != nil && !slices.ContainsFunc(listed[f.ID].Points, func(s dig.Spot) bool { return s.Depth != nil && *s.Depth <= *f.Depth+1 }) {
					t.Errorf("garden %d: %s lies %v mm deep at %s: %+v", garden, f.ID, *f.Depth, x.ID, listed[f.ID])
				} else if f.Depth != nil {
					depths++
				}
			}
		}
	}
	if depths < 20 {
		t.Error("too few depths to compare:", depths)
	}
}

// A surface that starts from the height of the ground is no surer than that height.
func TestTheHeightASurfaceStartsFromCounts(t *testing.T) {
	const level = `, grade: {from: "p-e4", to: "p-e1", fall: 2}`
	for name, c := range map[string]struct {
		sigma  float64
		source string
		want   string
	}{"well known": {5, "survey", dig.No}, "rough": {150, "survey", dig.Unsaid}, "assumed": {5, "assumption", dig.Unsaid}} {
		h := houses.Slope(t)
		files, points, rows := cable("", [2]float64{5000, -5000}, [2]float64{9300, -5000})
		h.Edit("model/plot.yaml", "points:\n", points)
		h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+level+`}`)
		h.DropLines("observations/slope.jsonl", `"from": "p-e4", "to": "s-ground"`)
		if err := h.Write(t.Context(), "model/systems/test.yaml", []byte(files["model/systems/test.yaml"])); err != nil {
			t.Fatal(err)
		}
		h.Add(append(rows, ground("p-e4", -180, c.sigma, c.source), ground("p-u1", -560, 3, "survey"), ground("p-u2", -560, 3, "survey"), deep("g-u", 200, 5, "survey"), layers(300))...)
		b, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
		if err != nil {
			t.Fatal(err)
		}
		if x := houses.By(t, list, func(x InTheWay) string { return x.ID }, "g-u"); x.Layers != c.want {
			t.Errorf("%s: %+v", name, x)
		}
	}
}

// A cable lies deep enough at both ends, but there it comes up to a box and to a lamp, through the layers.
func TestALineThatComesUpToADeviceIsNotCleared(t *testing.T) {
	deepAt := func(west, east [2]float64) []houses.Row {
		return []houses.Row{ground("p-u1", -560, 3, "survey"), ground("p-u2", -300, 3, "survey"), deep("g-u", 1200, 10, "survey"), layers(450)}
	}
	from, to := [2]float64{7000, -5000}, [2]float64{7000, 1000}
	_, x := withCable(t, falling, "", from, to, deepAt(from, to)...)
	depths, reasons := 0, 0
	for _, p := range x.Points {
		if p.Depth != nil && *p.Depth == 1200 && p.At != "" {
			depths++
		}
		if p.Unknown != "" && p.Layers == dig.Unsaid && p.Place != nil {
			reasons++
		}
	}
	if x.Layers != dig.Unsaid || depths != 2 || reasons != 2 {
		t.Errorf("both ends in the outline: %+v", x)
	}
	from, to = [2]float64{5000, -5000}, [2]float64{9300, -5000}
	if _, x = withCable(t, falling, "", from, to, deepAt(from, to)...); x.Layers != dig.No {
		t.Errorf("both devices stand outside: %+v", x)
	}
}

// Whenever a line enters the space of the layers inside the outline, wherever it rises, the answer is not no.
func TestANoIsNeverFalse(t *testing.T) {
	random := rand.New(rand.NewPCG(286, 3))
	cleared, enters := 0, 0
	for garden := range 12 {
		h := houses.Slope(t)
		points, nodes, lines := "points:\n", "", ""
		rows := []houses.Row{layers(450)}
		for i := range 8 {
			var ids []string
			across := i%2 == 0 // from one side to the other, with both devices outside
			for k := range 3 {
				x := 4500 + 5500*random.Float64()
				if across {
					x = []float64{4600, 7300, 9300}[k] + 600*random.Float64()
				}
				id := fmt.Sprintf("p-v%d-%d", i, k)
				ids = append(ids, id)
				points += fmt.Sprintf("  - {id: %q, kind: \"site\"}\n", id)
				y := -6900 + 10000*random.Float64() // the ground is as even as at the corners
				rows = append(rows, place(id, [2]float64{math.Round(x), math.Round(y)}, 5),
					ground(id, math.Round(-180-440*(3500-y)/10500-20*(x-5700)/3200), 3, "survey"), deep(fmt.Sprintf("g-%d/%s", i, id), math.Round(400+1300*random.Float64()), 5, "survey"))
			}
			nodes += fmt.Sprintf("  - {id: \"n-a%d\", type: \"elec:junction_box\", placement: {host: {point: %q}}, ports: [{id: \"out\", role: \"out\"}]}\n", i, ids[0])
			nodes += fmt.Sprintf("  - {id: \"n-z%d\", type: \"elec:light\", placement: {host: {point: %q}}, ports: [{id: \"in\", role: \"in\"}]}\n", i, ids[2])
			lines += fmt.Sprintf("  - {id: \"g-%d\", type: \"elec:cable\", from: \"n-a%d/out\", to: \"n-z%d/in\", route: [{via: %q}]}\n", i, i, i, ids[1])
		}
		h.Edit("model/plot.yaml", "points:\n", points)
		h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]`+falling+`}`)
		if err := h.Write(t.Context(), "model/systems/test.yaml", []byte("system: {id: \"sys-test\", type: \"elec:circuit\", name: \"Test\", source: \"n-a0\"}\nnodes:\n"+nodes+"segments:\n"+lines)); err != nil {
			t.Fatal(err)
		}
		h.Add(rows...)
		b, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		list, _, err := WhatIsInTheWay(t.Context(), b, r, a.ID, a.Ring)
		if err != nil {
			t.Fatal(err)
		}
		answers := map[string]string{}
		for _, x := range list {
			answers[x.ID] = x.Layers
		}
		ring, level := plane.PlanRing(a.Ring), plane.Fit(a.Planned)
		for _, system := range r.Geometry.Systems {
			for _, s := range system.Segments {
				if system.ID != "sys-test" {
					continue
				}
				in := false
				for i := 1; i < len(s.Polyline); i++ {
					for step := range 201 {
						f := float64(step) / 200
						p, q := s.Polyline[i-1], s.Polyline[i]
						at := plane.P2{p[0] + f*(q[0]-p[0]), p[1] + f*(q[1]-p[1])}
						in = in || ring.Contains(at) && p[2]+f*(q[2]-p[2]) > level.Z(at)-450
					}
				}
				if in {
					enters++
				}
				if answers[s.ID] == dig.No {
					if cleared++; in {
						t.Errorf("garden %d: %s is in the layers, and the answer is no", garden, s.ID)
					}
				}
			}
		}
	}
	if cleared < 3 || enters < 20 {
		t.Errorf("too little to compare: %d cleared, %d in the layers", cleared, enters)
	}
}

// The question before digging has the same trap: the depth at the point is not that of the way up.
func TestDiggingAtADeviceIsWarnedOfTheWayUp(t *testing.T) {
	files, points, rows := cable("", [2]float64{7000, -5000}, [2]float64{7000, 1000})
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", "points:\n", points)
	if err := h.Write(t.Context(), "model/systems/test.yaml", []byte(files["model/systems/test.yaml"])); err != nil {
		t.Fatal(err)
	}
	h.Add(append(rows, ground("p-u1", -560, 3, "survey"), ground("p-u2", -300, 3, "survey"), deep("g-u", 1200, 10, "survey"))...)
	_, r := h.Derive()
	for y, rises := range map[float64]bool{-5000: true, -4500: true, -2000: false, 1000: true} {
		answer := dig.At(r.Geometry, dig.Place{At: plane.P2{7000, y}, Certain: true}, dig.Within, nil)
		x := houses.By(t, answer.Found, func(x dig.Buried) string { return x.ID }, "g-u")
		if x.Rises != rises || x.Depth == nil || *x.Depth != 1200 {
			t.Errorf("at %v: %+v", y, x)
		}
	}
}

// Without a boundary the ground is known between the recorded heights, and the corners of the plan are none.
func TestWithoutABoundaryTheGroundEndsAtTheHeights(t *testing.T) {
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", ", boundary: [p-s1, p-s2, p-s3, p-s4]", "")
	h.Edit("model/plot.yaml", "points:\n", "points:\n"+`  - {id: "p-h1", kind: "site"}`+"\n"+`  - {id: "p-h2", kind: "site"}`+"\n")
	h.Edit("model/plot.yaml", oldDrive, oldDrive+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-h1, p-h2, p-e3, p-e4]`+falling+`}`)
	h.Add(place("p-h1", [2]float64{5700, -14000}, 10), place("p-h2", [2]float64{8900, -14000}, 10), layers(450))
	b, r := h.Derive()
	w, err := WorksOf(t.Context(), b, r.Geometry, houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new"))
	if err != nil || math.Abs(w.Area-56) > 0.1 || math.Abs(w.Over-33.6) > 0.1 || math.Abs(w.Left-22.4) > 0.1 || w.WhyLeft != noPlot || w.Outside != 0 || math.Abs(w.Bottom.Dig-10.9) > 0.1 || w.Corners[0].Ground != nil {
		t.Errorf("%v of %v m², left %v, %q, beyond %v, %+v, %v", w.Over, w.Area, w.Left, w.WhyLeft, w.Outside, w.Bottom, err)
	}
}

// Where a surface with a measured fall reaches beyond the boundary, its plane is the ground there, and nothing behind it is.
func TestAnOldSurfaceTellsTheGroundBeyondTheBoundary(t *testing.T) {
	for end, c := range map[float64]struct{ over, left float64 }{-9000: {40, 0}, -11000: {43.2, 3.2}} { // the old one ends at -10000
		points, rows := "points:\n", []houses.Row{ground("p-h1", -746, 5, "survey"), ground("p-h2", -766, 5, "survey"), layers(450)}
		for id, at := range map[string][2]float64{"p-h1": {5700, -10000}, "p-h2": {8900, -10000}, "p-n1": {5700, end}, "p-n2": {8900, end}} {
			points += `  - {id: "` + id + `", kind: "site"}` + "\n"
			rows = append(rows, place(id, at, 5))
		}
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", "points:\n", points)
		h.Edit("model/plot.yaml", oldDrive, strings.Replace(oldDrive, "p-e1, p-e2", "p-h1, p-h2", 1)+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-n1, p-n2, p-e3, p-e4]`+falling+`}`)
		h.Add(rows...)
		b, r := h.Derive()
		w, err := WorksOf(t.Context(), b, r.Geometry, houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new"))
		if err != nil || math.Abs(w.Left-c.left) > 0.1 || math.Abs(w.Over-c.over) > 0.1 {
			t.Errorf("to %v: %v m², left %v, %v", end, w.Over, w.Left, err)
		}
		if g := w.Corners[0].Ground; (g != nil) != (c.left == 0) || g != nil && math.Abs(*g+704) > 5 || w.Corners[0].Measured {
			t.Errorf("to %v: %+v", end, w.Corners[0])
		}
	}
}

// Two distances alone fit two places, and what is measured from such a point hangs on it.
func TestPointsWithTwoPlacesAndWhatHangsOnThem(t *testing.T) {
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", "points:\n", "points:\n"+`  - {id: "p-u", kind: "site"}`+"\n"+`  - {id: "p-h", kind: "site"}`+"\n"+`  - {id: "p-sure", kind: "site"}`+"\n")
	h.Add(houses.Row{"kind": "distance", "from": "p-e1", "to": "p-u", "value": 5000, "sigma": 10}, houses.Row{"kind": "distance", "from": "p-e4", "to": "p-u", "value": 8000, "sigma": 10},
		houses.Row{"kind": "offset", "at": "p-h", "chord": []string{"p-e1", "p-u"}, "along": 1000, "value": 500, "sigma": 10}, place("p-sure", [2]float64{0, -3000}, 10))
	b, r := h.Derive()
	if !slices.ContainsFunc(r.Report.Skipped, func(s geometry.Skipped) bool { return s.Rule == "plot_point_ambiguous" && s.ID == "p-u" }) {
		t.Fatal("p-u is meant to be ambiguous")
	}
	if two := TwoPlaces(b, r); !two["p-u"] || !two["p-h"] || two["p-sure"] || two["p-e1"] {
		t.Errorf("%v", two)
	}
}
