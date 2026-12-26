package geometry_test

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

// what stands in the house of these tests: slopes of 45 degrees, eaves at 3500 and the ridge at 6500 mm.
const (
	roofFile = "model/elements/roof.yaml"
	roofRows = "observations/test.jsonl"
	total    = "o-test-22" // the thickness of the whole roof
)

const issueRoof = `build_ups:
  - id: "b-roof"
    name: "Roof"
    layers:
      - {id: "board", function: "boards", material: "gypsum board"}
      - {id: "battens_in", function: "battens", material: "spruce", between: "air"}
      - {id: "vapour", function: "membrane", material: "vapour control layer"}
      - {id: "rafters", function: "rafters", material: "spruce", between: "wood fibre"}
      - {id: "sarking", function: "sarking", material: "wood fibre board"}
      - {id: "counter", function: "counter_battens", material: "spruce", between: "air"}
      - {id: "battens", function: "battens", material: "spruce", between: "air"}
      - {id: "tiles", function: "covering", material: "clay tiles"}
  - id: "b-thin"
    name: "Dormer"
    layers:
      - {id: "board", function: "boards", material: "gypsum board"}
      - {id: "rafters", function: "rafters", material: "spruce"}
`

// roofHouse is a house in testdata whose roof has the layers of the build-ups above, without a thickness for the whole.
func roofHouse(t *testing.T, name string) *houses.House {
	t.Helper()
	h := houses.Open(t, filepath.Join("testdata", name))
	h.Edit("model/building.yaml", "storeys:\n", issueRoof+"storeys:\n")
	h.Edit(roofFile, `type: "core:roof"`, "type: \"core:roof\"\n    build_up: \"b-roof\"")
	h.DropLines(roofRows, total)
	return h
}

func thick(target string, value float64, source string) houses.Row {
	return houses.Row{"id": "o-" + strings.NewReplacer("/", "-", "_", "-").Replace(target) + "-" + source + "-1", "kind": "dimension", "target": target, "param": "thickness", "value": value, "sigma": 1, "source": source}
}

// issue are the thicknesses of the example in issue #114.
func issue() []houses.Row {
	return []houses.Row{
		thick("b-roof/board", 12.5, "survey"), thick("b-roof/battens_in", 30, "survey"), thick("b-roof/rafters", 160, "survey"),
		thick("b-roof/sarking", 60, "plan"), thick("b-roof/counter", 30, "statement"), thick("b-roof/battens", 30, "statement"),
		thick("b-roof/tiles", 50, "assumption"),
	}
}

func roofOf(t *testing.T, h *houses.House) (*building.Element, *geometry.Roof, *geometry.Geometry) {
	t.Helper()
	b, r := h.Derive()
	return b.Element("e-roof"), houses.By(t, r.Geometry.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof"), r.Geometry
}

func TestRoofIsAsThickAsItsLayers(t *testing.T) {
	h := roofHouse(t, "below-roof")
	h.Add(issue()...)
	_, r, g := roofOf(t, h)
	for _, p := range r.Planes {
		if v := p.Thickness; v.Value == nil || *v.Value != 372.5 || !v.Determined || v.Provenance != "assumed" {
			t.Errorf("%s: %+v, want 372.5 mm, as weak as its weakest layer", p.ID, v)
		}
		if p.BuildUp == nil || *p.BuildUp != "b-roof" || p.Total != nil || p.Material == nil || *p.Material != "clay tiles" {
			t.Errorf("%s: build-up %v, total %v, material %v", p.ID, p.BuildUp, p.Total, p.Material)
		}
	}
	p := r.Planes[0]
	near(t, "ridge", p.Ring[1][2], 6500, 0)
	near(t, "ridge inside", p.Underside[1][2], 5973.2, 0.1) // 372.5 × 1.41421
	near(t, "eaves inside", p.Underside[0][2], 2973.2, 0.1)
	var ids, sources []string
	for _, l := range p.Layers {
		ids, sources = append(ids, l.ID), append(sources, l.Source)
	}
	if got := strings.Join(ids, " "); got != "board battens_in vapour rafters sarking counter battens tiles" {
		t.Error("layers from inside to outside:", got)
	}
	if got := strings.Join(sources, " "); got != "survey survey  survey plan statement statement assumption" {
		t.Error("sources:", got)
	}
	if v := p.Layers[2]; v.Thickness.Value != nil || v.Remainder {
		t.Errorf("nobody said how thick the membrane is: %+v", v)
	}
	rafters := p.Layers[3]
	if rafters.Between == nil || *rafters.Between != "wood fibre" || rafters.Width.Value != nil || rafters.Spacing.Value != nil {
		t.Errorf("rafters: %+v", rafters)
	}
	if g.Version != "1.10" || g.Materials["wood fibre"].Names["de"] != "Holzfaser" {
		t.Error(g.Version, g.Materials["wood fibre"])
	}

	h.Add(houses.Row{"id": "o-width-1", "kind": "dimension", "target": "b-roof/rafters", "param": "width", "value": 80},
		houses.Row{"id": "o-spacing-1", "kind": "dimension", "target": "b-roof/rafters", "param": "spacing", "value": 700},
		houses.Row{"id": "o-vapour-1", "kind": "dimension", "target": "b-roof/vapour", "param": "thickness", "value": 0.5},
		thick("e-roof/sarking", 80, "survey")) // this roof differs from others with the same build-up
	_, r, _ = roofOf(t, h)
	rafters = r.Planes[1].Layers[3]
	near(t, "width", *rafters.Width.Value, 80, 0)
	near(t, "spacing", *rafters.Spacing.Value, 700, 0)
	near(t, "with a membrane that was measured and thicker sarking", *r.Planes[1].Thickness.Value, 393, 0)
	if s := r.Planes[1].Layers[4].Source; s != "survey" {
		t.Error("source of the sarking of this roof:", s)
	}
}

func TestUnknownLayerOfARoofStaysUnknown(t *testing.T) {
	h := roofHouse(t, "below-roof")
	h.Add(issue()[:6]...) // without the tiles
	_, r, _ := roofOf(t, h)
	p := r.Planes[0]
	if p.Thickness.Determined || p.Layers[7].Thickness.Value != nil {
		t.Errorf("nobody knows how thick the tiles are: %+v %+v", p.Thickness, p.Layers[7])
	}
	near(t, "drawn at least as thick as what is known", *p.Thickness.Value, 322.5, 0)

	h.Add(thick("e-roof", 370, "survey"))
	_, r, _ = roofOf(t, h)
	p = r.Planes[0]
	near(t, "measured", *p.Thickness.Value, 370, 0)
	near(t, "what the others leave for the tiles", *p.Layers[7].Thickness.Value, 47.5, 0)
	if !p.Layers[7].Remainder || p.Layers[7].Source != "" || p.Layers[2].Thickness.Value != nil || p.Total == nil || !p.Thickness.Determined {
		t.Errorf("%+v", p)
	}

	h.DropLines(roofRows, "b-roof/sarking")
	_, r, _ = roofOf(t, h)
	if l := r.Planes[0].Layers; l[4].Thickness.Value != nil || l[7].Thickness.Value != nil {
		t.Error("two layers are unknown, so nobody can share out the rest")
	}
}

func TestOnePlaneOfARoofMayDiffer(t *testing.T) {
	h := roofHouse(t, "dormer")
	h.Edit(roofFile, `{id: "plane-2", `, `{id: "plane-2", build_up: "b-thin", `)
	h.Add(issue()...)
	h.Add(thick("e-roof", 372, "survey"), thick("e-roof/board", 25, "survey"), thick("b-thin/board", 12.5, "survey"))
	_, r, _ := roofOf(t, h)
	near(t, "main roof as measured, which is better known than tiles that are assumed", *r.Planes[0].Thickness.Value, 372, 0)
	dormer := r.Planes[2]
	if dormer.Thickness.Determined || dormer.Total != nil || dormer.Layers[1].Thickness.Value != nil {
		t.Errorf("what was measured on the roof says nothing about the dormer: %+v", dormer)
	}
	near(t, "board of the dormer", *dormer.Layers[0].Thickness.Value, 12.5, 0)

	h.Add(thick("e-roof/plane-2", 150, "survey")) // measured on the dormer
	_, r, _ = roofOf(t, h)
	near(t, "main roof as measured, which is better known than tiles that are assumed", *r.Planes[0].Thickness.Value, 372, 0)
	near(t, "dormer", *r.Planes[2].Thickness.Value, 150, 0)
	near(t, "rafters of the dormer", *r.Planes[2].Layers[1].Thickness.Value, 137.5, 0)
}

func TestRoofWithoutLayersIsWrittenAsBefore(t *testing.T) {
	h := houses.Open(t, filepath.Join("testdata", "below-roof"))
	_, r, g := roofOf(t, h)
	if p := r.Planes[0]; g.Version != "1.7" || p.BuildUp != nil || p.Layers != nil || p.Total != nil {
		t.Error(g.Version, p)
	}
}

// 60 mm more are 84.9 mm straight up in a slope of 45 degrees.
func TestWhatStaysWhenARoofGetsAnotherLayer(t *testing.T) {
	outside := thick("b-roof/sarking", 60, "survey") // a layer on the rafters
	inside := thick("b-roof/battens_in", 60, "survey")
	for _, test := range []struct {
		name, corners, stays string
		added                houses.Row
		eaves                float64 // recorded, and
		by                   float64 // how much that has to change
		outside, inside      [2]float64
	}{
		// 200 mm before, 260 after: 282.8 and 367.7 mm straight down
		{"covering measured, insulation on top", "", "inside", outside, 3500, 84.9, [2]float64{3584.9, 6584.9}, [2]float64{3217.2, 6217.2}},
		{"covering measured, lined inside", "", "outside", inside, 3500, 0, [2]float64{3500, 6500}, [2]float64{3132.3, 6132.3}},
		{"underside given, insulation on top", "inside", "inside", outside, 3500, 0, [2]float64{3867.7, 6867.7}, [2]float64{3500, 6500}},
		{"underside given, lined inside", "inside", "outside", inside, 3500, -84.9, [2]float64{3782.8, 6782.8}, [2]float64{3415.1, 6415.1}},
		// the slope was measured from the floor at 3000 and 6000 mm, and the corners on the covering computed from it
		{"measured inside, corners computed", "", "inside", outside, 3282.8, 84.9, [2]float64{3367.7, 6367.7}, [2]float64{3000, 6000}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := roofHouse(t, "below-roof")
			if test.corners != "" {
				h.Edit(roofFile, `build_up: "b-roof"`, `build_up: "b-roof"`+"\n    corners: \""+test.corners+`"`)
			}
			recorded := [2]string{"3500.0", "6500.0"}
			record := func(eaves float64) {
				for i, z := range []float64{eaves, eaves + 3000} {
					text := strconv.FormatFloat(z, 'f', 1, 64)
					h.Edit(roofRows, ", "+recorded[i]+"]", ", "+text+"]")
					recorded[i] = text
				}
			}
			record(test.eaves)
			for _, x := range []string{"sarking", "battens_in", "counter", "battens"} { // what is not there yet has no thickness
				h.Edit("model/building.yaml", `      - {id: "`+x+`"`, `      #- {id: "`+x+`"`)
			}
			h.Add(thick("b-roof/board", 10, "survey"), thick("b-roof/rafters", 140, "survey"), thick("b-roof/tiles", 50, "survey"))
			_, before, _ := roofOf(t, h)
			layer := strings.TrimPrefix(test.added["target"].(string), "b-roof/")
			h.Edit("model/building.yaml", `      #- {id: "`+layer+`"`, `      - {id: "`+layer+`"`)
			h.Add(test.added)
			e, after, _ := roofOf(t, h)
			change, err := geometry.ChangeRoof(e, before, after, test.stays)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"p-roof-0-0", "p-roof-3-0", "p-roof-6-4"} {
				near(t, id, change.Corners[id], test.by, 0.11)
			}
			if len(change.Corners) != 6 || len(change.Planes) != 2 {
				t.Errorf("%d corners, %d planes", len(change.Corners), len(change.Planes))
			}
			compare := func(what string, got *[2]float64, want [2]float64) {
				near(t, what+" at the eaves", got[0], want[0], 0.15)
				near(t, what+" at the ridge", got[1], want[1], 0.15)
			}
			plane := change.Planes[0]
			near(t, "thickness before", *plane.Before.Thickness.Value, 200, 0)
			near(t, "thickness after", *plane.After.Thickness.Value, 260, 0)
			compare("outside", plane.After.Outside, test.outside)
			compare("inside", plane.After.Inside, test.inside)
			if test.stays == "inside" {
				compare("inside, which stays,", plane.Before.Inside, test.inside)
			} else {
				compare("outside, which stays,", plane.Before.Outside, test.outside)
			}

			// recorded like that, the roof is where the preview said
			record(test.eaves + change.Corners["p-roof-0-0"])
			_, stored, _ := roofOf(t, h)
			compare("stored outside", &[2]float64{stored.Planes[0].Ring[0][2], stored.Planes[0].Ring[1][2]}, test.outside)
			compare("stored inside", &[2]float64{stored.Planes[0].Underside[0][2], stored.Planes[0].Underside[1][2]}, test.inside)
		})
	}
}

func TestOtherSideOfARoofOfUnknownThickness(t *testing.T) {
	h := roofHouse(t, "below-roof")
	_, before, _ := roofOf(t, h)
	h.Add(issue()...)
	e, after, _ := roofOf(t, h)
	if _, err := geometry.ChangeRoof(e, before, after, "inside"); err == nil || !strings.Contains(err.Error(), "thickness of the roof is not known") {
		t.Error("the inside was never known:", err)
	}
	change, err := geometry.ChangeRoof(e, before, after, "outside")
	if err != nil {
		t.Fatal(err)
	}
	if p := change.Planes[0]; change.Corners["p-roof-0-0"] != 0 || p.Before.Inside != nil || p.After.Inside == nil || p.Before.Outside == nil {
		t.Errorf("%+v", p)
	}
}

func TestPlanesThatMeetCannotMoveByDifferentHeights(t *testing.T) {
	h := roofHouse(t, "below-roof")
	h.Add(issue()...)
	_, before, _ := roofOf(t, h)
	h.Edit(roofFile, `{id: "plane-1", `, `{id: "plane-1", build_up: "b-thin", `)
	h.Add(thick("b-thin/board", 12.5, "survey"), thick("b-thin/rafters", 100, "survey"))
	e, after, _ := roofOf(t, h)
	if _, err := geometry.ChangeRoof(e, before, after, "inside"); err == nil || !strings.Contains(err.Error(), "planes that meet at p-roof-3-0") {
		t.Error("the ridge belongs to both:", err)
	}
	if _, err := geometry.ChangeRoof(e, before, after, "outside"); err != nil {
		t.Error(err)
	}
}

func TestGutterHangsAtTheCoveringOfARoofGivenFromInside(t *testing.T) {
	g, _ := hung(t, 0, func(h *houses.House) {
		h.Edit(roofFile, `build_up: "b-roof"`, `build_up: "b-roof"`+"\n    corners: \"inside\"")
	})
	yard := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof").Planes[1]
	near(t, "eaves inside as recorded", yard.Inside()[3][2], 5653.6, 0)
	near(t, "eaves outside, 250 mm in a slope of 44.7 degrees", yard.Ring[3][2], 6005.1, 0.3)
	near(t, "50 mm below the eaves", segment(t, g, "g-gutter").Polyline[0][2], yard.Ring[3][2]-50, 0.2)
}

func TestBetterKnownThicknessPlacesTheRoof(t *testing.T) {
	for _, test := range []struct {
		name        string
		layers, sum string // sources
		sigma       float64
		want        float64
		class       geometry.Provenance
	}{
		{"measured whole, a layer told", "statement", "survey", 3, 260, "survey"},
		{"measured layers, whole from a plan", "survey", "plan", 1, 250, "survey"},
		{"both measured, whole more exact", "survey", "survey", 0.5, 260, "survey"},
		{"both measured, layers more exact", "survey", "survey", 5, 250, "survey"},
		{"both the same", "plan", "plan", 1.4, 250, "plan"}, // the layers are 1 and 1 mm uncertain
	} {
		t.Run(test.name, func(t *testing.T) {
			h := roofHouse(t, "below-roof")
			h.Edit(roofFile, `build_up: "b-roof"`, `build_up: "b-thin"`)
			whole := thick("e-roof", 260, test.sum)
			whole["sigma"] = test.sigma
			h.Add(thick("b-thin/board", 50, test.layers), thick("b-thin/rafters", 200, "survey"), whole)
			_, r, _ := roofOf(t, h)
			p := r.Planes[0]
			near(t, "thickness", *p.Thickness.Value, test.want, 0)
			if p.Thickness.Provenance != test.class || p.Total == nil || *p.Total.Value != 260 || p.TotalSource != test.sum {
				t.Errorf("%+v, total %+v %s", p.Thickness, p.Total, p.TotalSource)
			}
			if sum, complete := p.LayerSum(); sum != 250 || !complete {
				t.Errorf("layers add up to %v, %v", sum, complete)
			}
		})
	}
}

// Only the side that was given is known without a thickness.
func TestOuterSideOfARoofGivenFromInside(t *testing.T) {
	for _, test := range []struct {
		name, corners, source string
		determined            bool
		class                 geometry.Provenance
		version               string
	}{
		{"thickness unknown", "inside", "", false, "assumed", "1.10"},
		{"from a plan", "inside", "plan", true, "plan", "1.10"},
		{"measured", "inside", "survey", true, "survey", "1.10"},
		{"given on the covering", "outside", "", true, "survey", "1.10"},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := houses.Open(t, filepath.Join("testdata", "below-roof"))
			h.Edit(roofFile, `type: "core:roof"`, "type: \"core:roof\"\n    corners: \""+test.corners+`"`)
			h.DropLines(roofRows, total)
			if test.source != "" {
				h.Add(thick("e-roof", 300, test.source))
			}
			_, r, g := roofOf(t, h)
			if r.Determined != test.determined || r.Provenance != test.class || r.OutsideKnown(&r.Planes[0]) != test.determined || g.Version != test.version {
				t.Errorf("determined %v, %s, version %s", r.Determined, r.Provenance, g.Version)
			}
		})
	}
}

func TestGutterAtARoofOfUnknownThickness(t *testing.T) {
	inside := func(rows ...houses.Row) func(*houses.House) {
		return func(h *houses.House) {
			h.Edit(roofFile, `build_up: "b-roof"`, `corners: "inside"`)
			h.DropLines("observations/plan.jsonl", "o-plan-0110")
			h.DropLines("observations/2026-12-14-roof.jsonl", "b-roof/")
			h.Add(rows...)
		}
	}
	node := func(g *geometry.Geometry, id string) *geometry.Node {
		var all []*geometry.Node
		for _, s := range g.Systems {
			all = append(all, s.Nodes...)
		}
		return houses.By(t, all, func(n *geometry.Node) string { return n.ID }, id)
	}
	g, _ := hung(t, 0, inside())
	if node(g, "n-end").Determined {
		t.Error("nobody knows how high the edge of the covering is")
	}
	if !node(g, "n-foot").Determined {
		t.Error("the foot of the pipe is measured from the ground, wherever the covering may be")
	}
	g, _ = hung(t, 0, inside(thick("e-roof", 250, "statement")))
	if n := node(g, "n-end"); !n.Determined || n.Provenance != "assumed" {
		t.Errorf("as weak as the thickness: %v, %s", n.Determined, n.Provenance)
	}
}

func TestSourceOfALayerIsThatOfItsValue(t *testing.T) {
	h := roofHouse(t, "below-roof")
	h.Add(issue()...)
	h.Add(houses.Row{"id": "o-tiles-1", "kind": "dimension", "target": "b-roof/battens", "param": "thickness", "value": 38, "sigma": 0.1, "source": "survey"})
	_, r, _ := roofOf(t, h) // told as 30 before
	l := r.Planes[0].Layers[6]
	if l.Source != "survey" || l.Thickness.Provenance != "survey" {
		t.Errorf("%+v", l)
	}
}

// The two slopes of the terraced house have 44.4 and 44.7 degrees: 300 mm more are 419.9 and 422.1 mm straight up.
func TestRidgeBetweenSlopesOfDifferentPitch(t *testing.T) {
	h := houses.Example(t, "terraced-house")
	h.DropLines("observations/plan.jsonl", "o-plan-0110")
	_, before, _ := roofOf(t, h)
	h.Add(thick("e-roof/rafters", 440, "survey"))
	e, after, _ := roofOf(t, h)
	change, err := geometry.ChangeRoof(e, before, after, "inside")
	if err != nil {
		t.Fatal(err)
	}
	street, ridge, yard := change.Corners["p-roof-1"], change.Corners["p-roof-3"], change.Corners["p-roof-6"]
	near(t, "street", street, 419.9, 0.3)
	near(t, "yard", yard, 422.1, 0.4)
	near(t, "ridge", ridge, (street+yard)/2, 0.1)
}

// Another layer makes the thickness that was measured before the work worthless, however well it was measured.
func TestOldThicknessOfTheWholeAfterWork(t *testing.T) {
	roofs := func(change func(*houses.House)) (*building.Element, *geometry.Roof, *geometry.Roof) {
		h := roofHouse(t, "below-roof")
		h.Edit(roofFile, `build_up: "b-roof"`, `build_up: "b-thin"`)
		h.Add(thick("b-thin/board", 50, "survey"), thick("b-thin/rafters", 200, "survey"), thick("e-roof", 250, "survey"))
		_, before, _ := roofOf(t, h)
		change(h)
		e, after, _ := roofOf(t, h)
		return e, before, after
	}
	sarking := func(h *houses.House) {
		h.Edit("model/building.yaml", `      - {id: "rafters", function: "rafters", material: "spruce"}`, `      - {id: "rafters", function: "rafters", material: "spruce"}`+"\n"+`      - {id: "on_top", function: "sarking", material: "wood fibre board"}`)
	}
	const refused = "250 mm recorded for the whole describe the roof before its layers changed"
	for name, test := range map[string]struct {
		change func(*houses.House)
		want   string
		up     float64
	}{
		"a layer that does not fit":    {func(h *houses.House) { sarking(h); h.Add(thick("b-thin/on_top", 60, "survey")) }, refused, 0},
		"a thin layer that would fit":  {func(h *houses.House) { sarking(h); h.Add(thick("b-thin/on_top", 3, "survey")) }, refused, 0},
		"a layer of unknown thickness": {sarking, refused, 0},
		"measured again": {func(h *houses.House) {
			sarking(h)
			h.Add(thick("b-thin/on_top", 60, "survey"), houses.Row{"id": "o-again-1", "kind": "dimension", "target": "e-roof", "param": "thickness", "value": 310, "sigma": 1, "supersedes": "o-e-roof-survey-1"})
		}, "", 84.9},
		"withdrawn": {func(h *houses.House) {
			sarking(h)
			h.Add(thick("b-thin/on_top", 60, "survey"), houses.Row{"id": "o-again-1", "kind": "note", "note": "before the work", "supersedes": "o-e-roof-survey-1"})
		}, "", 84.9},
		"nothing": {func(*houses.House) {}, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			e, before, after := roofs(test.change)
			change, err := geometry.ChangeRoof(e, before, after, "inside")
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Errorf("got %v, want %s", err, test.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			near(t, "up", change.Corners["p-roof-0-0"], test.up, 0.11)
		})
	}
}

// Both slopes have 45 degrees: what one side gets more than the other is 1.41 times as much straight up.
func TestHowFarPlanesMayDisagreeAboutTheirRidge(t *testing.T) {
	for _, test := range []struct {
		name         string
		sigma, extra float64
		ok           bool
	}{
		{"4.2 mm, ridge exact", 1, 3, true},
		{"8.5 mm, ridge exact", 1, 6, false},
		{"8.5 mm, ridge known to 9 mm", 3, 6, true},
		{"14.1 mm, ridge known to 9 mm", 3, 10, false},
		{"14.1 mm, ridge from an old plan", 80, 10, true},
		{"28.3 mm, ridge from an old plan", 80, 20, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := houses.Open(t, filepath.Join("testdata", "below-roof"))
			h.DropLines(roofRows, total)
			for _, at := range []string{"p-roof-3-0", "p-roof-3-4"} {
				h.Edit(roofRows, `"sigma": 1, "kind": "coordinate", "at": "`+at+`"`, `"sigma": `+strconv.FormatFloat(test.sigma, 'f', -1, 64)+`, "kind": "coordinate", "at": "`+at+`"`)
			}
			h.Add(thick("e-roof", 200, "survey"))
			_, before, _ := roofOf(t, h)
			h.Add(thick("e-roof/plane-0", 260, "survey"), thick("e-roof/plane-1", 260+test.extra, "survey"))
			e, after, _ := roofOf(t, h)
			change, err := geometry.ChangeRoof(e, before, after, "inside")
			if (err == nil) != test.ok {
				t.Fatal(err)
			}
			if err != nil {
				return
			}
			for id, z := range map[string]float64{"p-roof-0-0": 3500, "p-roof-0-4": 3500, "p-roof-6-0": 3500, "p-roof-6-4": 3500, "p-roof-3-0": 6500, "p-roof-3-4": 6500} {
				row := `"at": "` + id + `", "value": [` + map[byte]string{'0': "0", '3': "3000", '6': "6000"}[id[7]] + ", " + map[byte]string{'0': "0", '4': "4000"}[id[9]] + ", "
				h.Edit(roofRows, row+strconv.FormatFloat(z, 'f', 1, 64)+"]", row+strconv.FormatFloat(z+change.Corners[id], 'f', 1, 64)+"]")
			}
			_, stored, _ := roofOf(t, h)
			for i, p := range change.Planes {
				for what, x := range map[string]struct {
					told *[2]float64
					ring []geometry.Point3
				}{"outside": {p.After.Outside, stored.Planes[i].Ring}, "inside": {p.After.Inside, stored.Planes[i].Underside}} {
					low, high := x.ring[0][2], x.ring[0][2]
					for _, q := range x.ring {
						low, high = min(low, q[2]), max(high, q[2])
					}
					near(t, p.Plane+" eaves "+what, x.told[0], low, 0)
					near(t, p.Plane+" ridge "+what, x.told[1], high, 0)
				}
			}
		})
	}
}

func TestChangeOfARoofReadFromTheFile(t *testing.T) {
	h := roofHouse(t, "below-roof")
	h.Add(issue()...)
	e, r, _ := roofOf(t, h)
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var read geometry.Roof
	if err := json.Unmarshal(data, &read); err != nil {
		t.Fatal(err)
	}
	if _, err := geometry.ChangeRoof(e, &read, r, "inside"); err == nil || !strings.Contains(err.Error(), "read from geometry.json") {
		t.Error(err)
	}
}

// Joists of a floor say what lies between them, like the rafters of a roof. Without that the file stays as it was.
func TestJoistsSayWhatLiesBetweenThem(t *testing.T) {
	floor := func(function, between string) *houses.House {
		h := houses.Open(t, filepath.Join("testdata", "small-cellar"))
		h.Edit("model/storeys/ground.yaml", "\"p-ground-0d3-3d7\"]\n    floor: {surface: \"level\"}", "\"p-ground-0d3-3d7\"]\n    floor: {surface: \"level\", layers: [{id: \"beams\", function: \""+function+"\", material: \"spruce\""+between+"}]}")
		return h
	}
	beams := func(h *houses.House) (geometry.SurfaceLayer, *geometry.Geometry) {
		_, r := h.Derive()
		return houses.By(t, r.Geometry.Rooms, func(x *geometry.Room) string { return x.ID }, "r-west").Floor.Layers[0], r.Geometry
	}
	if l, g := beams(floor("joists", "")); g.Version != "1.7" || l.Between != nil || l.Width != nil || l.Spacing != nil {
		t.Error("nothing new in it:", g.Version, l)
	}
	h := floor("joists", `, between: "wood fibre"`)
	h.Add(houses.Row{"id": "o-spacing-1", "kind": "dimension", "target": "r-west/floor/beams", "param": "spacing", "value": 700, "source": "survey", "sigma": 5})
	l, g := beams(h)
	if g.Version != "1.9" || l.Between == nil || *l.Between != "wood fibre" || l.Width != nil || l.Spacing == nil || *l.Spacing.Value != 700 || g.Materials["wood fibre"].Names["de"] != "Holzfaser" {
		t.Error(g.Version, l, g.Materials["wood fibre"])
	}
	if _, err := building.Load(t.Context(), floor("boards", `, between: "wood fibre"`), building.Limits{}); err == nil || !strings.Contains(err.Error(), "only joists have something between them") {
		t.Error(err)
	}
}
