package draw

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func slopeSheet(t *testing.T, kind, name string, change func(*houses.House)) *Sheet {
	t.Helper()
	h := houses.Slope(t)
	if change != nil {
		change(h)
	}
	_, r := h.Derive()
	return named(t, sheets(t, modelOf(t, r.Geometry, "en", 0), Request{Types: []string{kind}, Show: "plot"}), name)
}

func TestABankAndAWallOnTheSitePlan(t *testing.T) {
	s := slopeSheet(t, "site", "site", nil)
	missing(t, "texts", writtenOn(s.Drawing), "Bank", "2.67 m high", "+3.54", "+0.86", "+0.82", "-0.14")
	if n := onLayers(s.Drawing, "P-BANK"); n < 20 {
		t.Error("strokes of the bank:", n)
	}
}

// The facade ends at the ground as it was measured, not at one height all around.
func TestAnElevationFollowsTheGround(t *testing.T) {
	s := slopeSheet(t, "elevation", "elevation-2", nil)
	missing(t, "levels", writtenOn(s.Drawing), "Ground -0.50", "Ground -0.12")
	if slices.ContainsFunc(writtenOn(s.Drawing), func(x string) bool { return strings.Contains(x, "-0.15") }) {
		t.Error("the one height of the building is wrong on a slope")
	}
	dashed := 0
	for _, x := range s.Drawing.Items {
		if style := x.Look(); style.Layer == "A-FACADE" && style.Dash == "undetermined" {
			dashed++
		}
	}
	if dashed != 1 || !strings.Contains(onPaper(s), "nobody has recorded") {
		t.Errorf("%d dashed edges between the wall and the lower ground", dashed)
	}
}

func TestASectionTellsNoDepthInAStep(t *testing.T) {
	p, q := &geometry.Ground{Depth: new(float64), StepAfter: true}, &geometry.Ground{Depth: new(float64)}
	m := modelOf(t, load(t, "terraced-house"), "en", 0)
	if got := m.depthBetween(p, q, 0.5); got != "?" {
		t.Error(got)
	}
	if got := m.depthBetween(p, q, 0); got == "?" {
		t.Error("at the point itself it is known")
	}
}

// surfaces plans the driveway anew and measures the ground above the drain.
func surfaces(h *houses.House) {
	h.Edit("model/plot.yaml", "outline: [p-e1, p-e2, p-e3, p-e4]", `outline: [p-e1, p-e2, p-e3, p-e4], state: "planned", grade: {from: "p-e4", to: "p-e1", fall: 2}`)
	for id, z := range map[string]int{"p-d1": 220, "p-d2": 410, "p-d3": 620} {
		h.Add(houses.Row{"kind": "level_transfer", "from": id, "to": "s-ground", "value": z, "sigma": 10, "time": "2026-12-24"})
	}
}

func TestFallsOnTheSitePlan(t *testing.T) {
	missing(t, "texts", writtenOn(slopeSheet(t, "site", "site", nil).Drawing), "Fall 4.2 % (measured)", "Steps: 15, 17.8 cm each")
	h := houses.Slope(t)
	surfaces(h)
	_, r := h.Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	for planned, want := range map[bool]bool{true: true, false: false} {
		s := named(t, sheets(t, m, Request{Types: []string{"site"}, Show: "plot", Planned: planned}), "site")
		if slices.Contains(writtenOn(s.Drawing), "Fall 2.0 % (wanted)") != want {
			t.Errorf("with planned things %t", planned)
		}
		if !strings.Contains(onPaper(s), "Ask a professional") {
			t.Error("the sentence is missing")
		}
	}
}

// Whoever digs reads the depth from the ground as it is; the one after the work stands apart.
func TestDepthsBelowAPlannedSurface(t *testing.T) {
	h := houses.Slope(t)
	surfaces(h)
	_, r := h.Derive()
	m := modelOf(t, r.Geometry, "en", 0)
	s := named(t, sheets(t, m, Request{Types: []string{"outdoor"}, Show: "plot", Planned: true}), "outdoor-water")
	missing(t, "texts", writtenOn(s.Drawing), "D2: 69 / 70", "Fall 5.8 %", "Cover ?")
	missing(t, "table", textsOf(s.Paper, ""), "– below the planned surface", "81")
	section := named(t, sheets(t, m, Request{Types: []string{"section"}, Show: "plot", Planned: true, Section: &[2][2]float64{{2000, -2000}, {9500, -2000}}}), "section-a")
	if !strings.Contains(onPaper(section), "Dash-dotted: the surface that is planned.") {
		t.Error("the planned surface is not in the section")
	}
}
