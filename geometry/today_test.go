package geometry_test

import (
	"errors"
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
		if got := r.Geometry.Today(plane.NewKit(t.Context())).Area(a); got == nil || math.Abs(*got-c.want) > 0.1 {
			t.Errorf("%s: %v m², not %v", name, *got, c.want)
		}
		sum := 0.0
		for _, f := range r.Geometry.Today(plane.NewKit(t.Context())).Facets(a) {
			sum += plane.PlanRing(f).SquareMetres()
		}
		if math.Abs(sum-c.want) > 0.1 {
			t.Errorf("%s: its pieces have %v m²", name, sum)
		}
	}
}

// With a plan over everything each surface that is there is as large as without it: the house still stands on it, and what
// was recorded before it still lies below.
func TestAPlanOverThePlotChangesNoArea(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	areas := func(plan string) map[string]float64 {
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", old, `  - {id: "e-all", type: "site:meadow", outline: [p-s1, p-s2, p-s3, p-s4]}`+"\n"+old)
		h.Edit("model/plot.yaml", `  - {id: "e-trench"`, plan+`  - {id: "e-trench"`)
		_, r := h.Derive()
		k := plane.NewKit(t.Context())
		today, found := r.Geometry.Today(k), map[string]float64{}
		for _, a := range r.Geometry.Site.Areas {
			if a.State != "planned" {
				found[a.ID] = *today.Area(a)
			}
		}
		if k.Err() != nil {
			t.Fatal(k.Err())
		}
		return found
	}
	without, with := areas(""), areas(`  - {id: "e-x", type: "site:path", state: "planned", outline: [p-s1, p-s2, p-s3, p-s4]}`+"\n")
	if len(without) < 4 || without["e-all"] > 300 {
		t.Fatalf("the house and other surfaces lie on the meadow: %v", without)
	}
	for id, area := range without {
		if math.Abs(with[id]-area) > 0.02 {
			t.Errorf("%s has %v m² with a plan, %v without", id, with[id], area)
		}
	}
}

// A planned surface loses what a later plan covers, and nothing to what is there or gone.
func TestWhatTakesAreaOffAPlan(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	const half = `outline: [p-e1, p-e2, p-e3]}`
	for name, c := range map[string]struct {
		later string
		want  float64
	}{
		"gone":            {`{id: "e-x", type: "site:path", state: "removed", ` + half, 33.6},
		"there":           {`{id: "e-x", type: "site:lawn", ` + half, 33.6},
		"a shed is gone":  {`{id: "e-x", type: "site:outbuilding", state: "removed", ` + half, 33.6},
		"planned":         {`{id: "e-x", type: "site:path", state: "planned", ` + half, 16.8},
		"planned, a lawn": {`{id: "e-x", type: "site:path", state: "planned", ` + half + "\n  - " + `{id: "e-y", type: "site:lawn", outline: [p-e1, p-e2, p-e3, p-e4]}`, 16.8},
	} {
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", old, old+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`+"\n  - "+c.later)
		_, r := h.Derive()
		a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
		today, sum := r.Geometry.Today(plane.NewKit(t.Context())), 0.0
		for _, f := range today.Facets(a) {
			sum += plane.PlanRing(f).SquareMetres()
		}
		if got := *today.Area(a); math.Abs(got-c.want) > 0.1 || math.Abs(sum-c.want) > 0.1 {
			t.Errorf("%s: %v m², pieces %v m², not %v", name, got, sum, c.want)
		}
	}
}

// What cannot be computed is not known, and no smaller area takes its place.
func TestAnAreaThatFailsIsNotKnown(t *testing.T) {
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", `  - {id: "e-lawn"`, `  - {id: "e-x", type: "site:path", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`+"\n"+`  - {id: "e-lawn"`)
	_, r := h.Derive()
	by := func(id string) *geometry.SiteArea {
		return houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, id)
	}
	k := plane.NewKit(t.Context())
	k.Fail(errors.New("a defect"))
	if today := r.Geometry.Today(k); today.Area(by("e-drive")) != nil || today.Area(by("e-lawn")) == nil {
		t.Error("the driveway below the plan is unknown, the lawn beside it is known")
	}
}
