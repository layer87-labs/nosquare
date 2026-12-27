package geometry_test

import (
	"math"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func TestAPlanTakesNothingOffWhatIsThere(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	for name, c := range map[string]struct {
		on   string
		want float64
	}{
		"planned surface":          {`{id: "e-x", type: "site:path", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`, 33.6},
		"planned garage":           {`{id: "e-x", type: "site:outbuilding", state: "planned", outline: [p-e1, p-e2, p-e3]}`, 33.6},
		"removed surface":          {`{id: "e-x", type: "site:path", state: "removed", outline: [p-e1, p-e2, p-e3, p-e4]}`, 33.6},
		"what is there":            {`{id: "e-x", type: "site:path", outline: [p-e1, p-e2, p-e3]}`, 16.8},
		"there, and planned on it": {`{id: "e-x", type: "site:path", outline: [p-e1, p-e2, p-e3]}` + "\n  - " + `{id: "e-y", type: "site:path", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`, 16.8},
	} {
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", old, old+"\n  - "+c.on)
		_, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-drive")
		if got := r.Geometry.AreaToday(t.Context(), a); got == nil || math.Abs(*got-c.want) > 0.1 {
			t.Errorf("%s: %v m², not %v", name, *got, c.want)
		}
		sum := 0.0
		for _, f := range r.Geometry.FacetsToday(plane.NewKit(t.Context()), a) {
			sum += plane.PlanRing(f).SquareMetres()
		}
		if math.Abs(sum-c.want) > 0.1 {
			t.Errorf("%s: its pieces have %v m²", name, sum)
		}
	}
}
