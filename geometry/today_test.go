package geometry_test

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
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

// Three things over each other, in every order and state: a surface is never larger than its outline, has the size that is
// computed on its own from what was recorded after it, and is as in geometry.json when nothing is planned or gone. The same
// holds for a file that was written and read again, as for drawings.
func TestEveryOrderOfWhatCoversTheGround(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	outlines := map[string]string{"path": "p-e2, p-e3, p-d2", "outbuilding": "p-e1, p-e2, p-e3", "lawn": "p-e1, p-e2, p-e4", "terrace_roof": "p-e1, p-e3, p-e4"}
	kinds := [][3]string{
		{"path", "outbuilding", "lawn"}, {"path", "lawn", "outbuilding"}, {"outbuilding", "path", "lawn"},
		{"outbuilding", "lawn", "path"}, {"lawn", "path", "outbuilding"}, {"lawn", "outbuilding", "path"}, {"terrace_roof", "path", "lawn"},
	}
	states := []building.State{building.Existing, building.Planned, building.Removed}
	there := func(s building.State) bool { return s == building.Existing }
	typed := func(kind string) string {
		if kind == "terrace_roof" {
			return geometry.TerraceRoofType
		}
		return "site:" + kind
	}
	name := func(kind string) string {
		if kind == "drive" {
			return "e-drive"
		}
		return "e-x-" + strings.ReplaceAll(kind, "_", "-")
	}
	for _, order := range kinds {
		for n := range 27 {
			state := [3]building.State{states[n%3], states[n/3%3], states[n/9]}
			text := ""
			for i, kind := range order {
				text += "\n" + `  - {id: "` + name(kind) + `", type: "` + typed(kind) + `", state: "` + string(state[i]) + `", outline: [` + outlines[kind] + `]}`
			}
			h := houses.Slope(t)
			h.Edit("model/plot.yaml", old, old+text)
			_, r := h.Derive()
			data, err := json.Marshal(r.Geometry)
			if err != nil {
				t.Fatal(err)
			}
			again := &geometry.Geometry{}
			if err := json.Unmarshal(data, again); err != nil {
				t.Fatal(err)
			}
			for from, g := range map[string]*geometry.Geometry{"": r.Geometry, "read again: ": again} {
				k := plane.NewKit(t.Context())
				today := g.Today(k)
				whole := map[string]plane.Shape{}
				for _, a := range g.Site.Areas {
					whole[a.ID] = k.Sound(plane.PlanRing(a.Ring))
				}
				for _, o := range g.Site.Objects {
					if len(o.Ring) > 2 {
						whole[o.ID] = k.Sound(plane.PlanRing(o.Ring))
					}
				}
				for i, kind := range append([]string{"drive"}, order[:]...) {
					id := name(kind)
					at := slices.IndexFunc(g.Site.Areas, func(a *geometry.SiteArea) bool { return a.ID == id })
					if at < 0 {
						continue
					}
					a, mine := g.Site.Areas[at], building.Existing
					if i > 0 {
						mine = state[i-1]
					}
					if mine == building.Removed {
						continue
					}
					var off []plane.Shape // none of it lies below the house
					for j, other := range order {
						area := other == "path" || other == "lawn"
						covers := j+1 > i && there(state[j])
						if mine == building.Planned {
							covers = other == "outbuilding" && state[j] != building.Removed || area && j+1 > i && state[j] == building.Planned
						}
						if covers && other != kind {
							off = append(off, whole[name(other)])
						}
					}
					want := k.Difference(whole[id], k.Union(off...)).Area() / 1e6
					got, sum := today.Area(a), 0.0
					for _, f := range today.Facets(a) {
						sum += plane.PlanRing(f).SquareMetres()
					}
					switch {
					case got == nil || math.Abs(*got-want) > 0.02 || math.Abs(sum-want) > 0.05:
						t.Errorf("%s%v %v: %s has %v m², pieces %v, not %v", from, order, state, id, *got, sum, want)
					case (from == "" || n > 0) && there(mine) && math.Abs(today.Extent(a).Area()/1e6-want) > 0.02:
						t.Errorf("%s%v %v: %s has an extent of %v m², not %v", from, order, state, id, today.Extent(a).Area()/1e6, want)
					case *got > whole[id].Area()/1e6+0.01:
						t.Errorf("%s%v %v: %s is larger than its outline", from, order, state, id)
					case n == 0 && *got != *a.Area.Value:
						t.Errorf("%s%v: %s has %v m², %v in the file", from, order, id, *got, *a.Area.Value)
					}
				}
				if k.Err() != nil {
					t.Fatal(k.Err())
				}
			}
		}
	}
}

// Only what somebody has to know is in the file, which is then of the new format.
func TestAShedBelowASurfaceIsInTheFile(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	const shed = `  - {id: "e-shed", type: "site:outbuilding", outline: [p-e1, p-e2, p-e3]}`
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"nothing planned": {shed + "\n" + old, false},
		"on top of all":   {old + "\n" + `  - {id: "e-x", type: "site:path", state: "planned", outline: [p-e1, p-e2, p-e3]}`, false},
		"below one":       {shed + "\n" + old + "\n" + `  - {id: "e-x", type: "site:path", state: "planned", outline: [p-e1, p-e2, p-e3]}`, true},
	} {
		h := houses.Slope(t)
		h.Edit("model/plot.yaml", old, c.text)
		_, r := h.Derive()
		has := slices.ContainsFunc(r.Geometry.Site.Objects, func(x *geometry.SiteObject) bool { return x.AreasBelow != nil })
		if has != c.want || (r.Geometry.Version == "1.11") != c.want {
			t.Errorf("%s: %v, format %s", name, has, r.Geometry.Version)
		}
	}
}

// The ground ends at the boundary, or without one at the outline of what is recorded; the strip around that belongs to nothing.
func TestOnlyKnownGroundIsCovered(t *testing.T) {
	for name, from := range map[string]string{"with a boundary": "", "without one": ", boundary: [p-s1, p-s2, p-s3, p-s4]"} {
		h := houses.Slope(t)
		if from != "" {
			h.Edit("model/plot.yaml", from, "")
		}
		_, r := h.Derive()
		k := plane.NewKit(t.Context())
		square := k.Sound(plane.Ring{{5700, -9000}, {7700, -9000}, {7700, -5000}, {5700, -5000}}) // up to 2 m beyond the plot
		sum := 0.0
		for _, f := range r.Geometry.Today(k).OnTerrain(square) {
			sum += plane.PlanRing(f).SquareMetres()
		}
		if (from != "") != (r.Geometry.Site.Terrain.Outline != nil) || math.Abs(sum-4) > 0.05 || k.Err() != nil {
			t.Errorf("%s: %v m², not 4", name, sum)
		}
	}
}

// A roof on posts takes nothing off a terrace that is planned below it, a shed does.
func TestARoofOverATerraceTakesNothingOff(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	for kind, want := range map[string]float64{"core:terrace_roof": 33.6, "site:outbuilding": 16.8} {
		for _, state := range []string{"existing", "planned"} {
			h := houses.Slope(t)
			h.Edit("model/plot.yaml", old, old+"\n"+`  - {id: "e-new", type: "site:terrace", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`+"\n"+`  - {id: "e-over", type: "`+kind+`", state: "`+state+`", outline: [p-e1, p-e2, p-e3]}`)
			_, r := h.Derive()
			a := houses.By(t, r.Geometry.Site.Areas, func(a *geometry.SiteArea) string { return a.ID }, "e-new")
			today := r.Geometry.Today(plane.NewKit(t.Context()))
			if extent, area := today.Extent(a).Area()/1e6, *today.Area(a); math.Abs(extent-want) > 0.1 || math.Abs(area-want) > 0.1 {
				t.Errorf("%s, %s: %v m² and %v m², not %v", kind, state, extent, area, want)
			}
		}
	}
}
