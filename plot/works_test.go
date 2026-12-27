package plot

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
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

func TestWhatIsInTheWayOfANewSurface(t *testing.T) {
	measured := houses.Row{"kind": "level_transfer", "from": "p-d2", "to": "s-ground", "value": 410, "sigma": 10, "time": "2026-12-24"}
	b, g, a := newDrive(t, falling, measured)
	found, beyond, err := WhatIsInTheWay(t.Context(), b, g, a.ID, a.Ring)
	if err != nil || beyond != 0 {
		t.Fatal(err, beyond)
	}
	by := func(id string) InTheWay {
		t.Helper()
		return houses.By(t, found, func(x InTheWay) string { return x.ID }, id)
	}
	if old := by("e-drive"); old.Area == nil || math.Abs(*old.Area-33.6) > 0.1 || !old.Whole {
		t.Errorf("the old driveway goes: %+v", old)
	}
	if slices.ContainsFunc(found, func(x InTheWay) bool { return x.ID == "e-lawn" || x.ID == "e-new" }) {
		t.Error("too much is in the way")
	}
	by("n-shaft")
	known, open := 0, 0
	for _, p := range by("g-drain").Points {
		if p.At == "p-d2" {
			if p.Below == nil || p.Depth == nil || *p.Below <= *p.Depth {
				t.Errorf("the new surface lies higher there: %+v", p)
			}
			known++
		} else if p.Below == nil && p.Unknown != "" {
			open++
		}
	}
	if known != 1 || open == 0 {
		t.Errorf("%d known, %d open: %+v", known, open, by("g-drain"))
	}
}
