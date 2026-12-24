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
