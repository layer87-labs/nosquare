package geometry_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/houses/estate"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/quantity"
	"github.com/layer87-labs/nosquare/storage"
)

func invented(t *testing.T, number uint64) *building.Building {
	t.Helper()
	files, err := estate.Files(number)
	if err != nil {
		t.Fatal(err)
	}
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Whatever people measure and draw has to open, as far as it can be read. The first ones did not in 0.14.2.
func TestEveryInventedHouseOpens(t *testing.T) {
	numbers := []uint64{39, 49, 156, 190, 255, 283}
	for i := range uint64(18) {
		numbers = append(numbers, i)
	}
	for _, number := range numbers {
		t.Run(fmt.Sprint(number), func(t *testing.T) {
			t.Parallel()
			b := invented(t, number)
			r, err := derive(t.Context(), b)
			if err != nil {
				t.Fatalf("does not open: %v", err)
			}
			if len(r.Geometry.Broken) > 0 {
				t.Errorf("could not be computed: %+v", *r.Geometry.Broken[0])
			}
			findings, err := check.Run(t.Context(), b, r, "")
			if err != nil {
				t.Fatalf("cannot be checked: %v", err)
			}
			for _, f := range findings {
				if f.Rule == "not_checked" {
					t.Errorf("%s: %s", f.ID, f.Message)
				}
			}
		})
	}
}

// Every part that may fail is made to, one after the other, also by a defect of the program. The building opens without
// it, says so, and nothing else that has a place of its own is lost; windows and rafters go with their roof.
func TestABuildingOpensWithoutWhatCannotBeComputed(t *testing.T) {
	eachFails(t, invented(t, 39), geometry.NotComputed, geometry.RoomIncomplete, geometry.ClosingsMissing, geometry.EavesNotCut, geometry.JunctionsMissing, geometry.ShapeSimplified)
}

// Built-in parts too: a partition, steps, a terrace roof and the glass of a door.
func TestABuildingOpensWithoutItsBuiltInParts(t *testing.T) {
	b, whole := houseWithParts(t).Derive()
	i := slices.IndexFunc(whole.Geometry.Openings, func(o *geometry.Opening) bool { return o.Glass != nil && o.Glass.Panes != nil })
	if i < 0 {
		t.Fatal("no door with glass")
	}
	door := whole.Geometry.Openings[i].ID
	made := eachFails(t, b, geometry.NotComputed, geometry.DetailMissing)
	for _, id := range []string{"e-steps", "e-split", "e-cover", "e-outside"} {
		if !slices.Contains(made[geometry.NotComputed], id) || !slices.Contains(made[geometry.DetailMissing], id) {
			t.Errorf("%s was not made to fail", id)
		}
	}
	if !slices.Contains(made[geometry.DetailMissing], door) {
		t.Errorf("the glass of %s was not made to fail", door)
	}
	r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(k *plane.Kit, rule, id string) {
		if rule == geometry.DetailMissing && (id == door || id == "e-steps") {
			k.Broken(fault.New(fault.Geometry, id, "spoiled"))
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if o := r.Geometry.Openings[i]; o.ID != door || o.Glass != nil {
		t.Errorf("the door without its glass: %+v", o)
	}
	if e := element(t, r.Geometry, "e-steps"); e.Steps != nil || e.Assumed != nil || len(r.Geometry.ObjectSolids(e)) == 0 {
		t.Errorf("the steps without what is said about them: %+v", e)
	}
}

func houseWithParts(t *testing.T) *houses.House {
	t.Helper()
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", "elements:\n"+stepsInKitchen+`  - {id: "e-split", type: "core:partition", object: "partition", placement: `+kitchenWall+`}}
`)
	h.Edit("model/plot.yaml", "elements:\n", `elements:
  - {id: "e-cover", type: "core:terrace_roof", object: "terrace-roof", at: "p-apple"}
  - {id: "e-outside", type: "core:step", object: "steps", at: "p-cherry"}
`)
	h.Edit("model/storeys/ground.yaml", "    type: \"core:door\"\n", "    type: \"core:door\"\n    props: {core.door_glass: \"full\"}\n")
	h.Edit("model/elements/roof.yaml", "    type: \"core:roof\"\n", "    type: \"core:roof\"\n    covering_color: \"grey\"\n    trim: {below: \"level\"}\n")
	h.Add(slices.Concat(measured("e-steps", nil), measured("e-split", nil))...)
	return h
}

// always are built-in parts that are made to fail whatever else is chosen.
var always = []string{"e-steps", "e-split", "e-cover", "e-outside", "op-living-door"}

// eachFails makes every part of a building that may fail do so, and returns by rule which ones there are.
func eachFails(t *testing.T, b *building.Building, rules ...string) map[string][]string {
	t.Helper()
	parts, made := map[string][]string{}, map[string][]string{}
	r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(_ *plane.Kit, rule, id string) {
		if rule != geometry.StepLost && !slices.Contains(parts[rule], id) { // a step takes more with it, see below
			parts[rule] = append(parts[rule], id)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	whole := r.Geometry
	for _, rule := range rules {
		if len(parts[rule]) == 0 {
			t.Errorf("nothing in this house can fail with %s", rule)
		}
	}
	count := func(g *geometry.Geometry) map[string]int {
		site := g.Site
		if site == nil {
			site = &geometry.Site{}
		}
		return map[string]int{"rooms": len(g.Rooms), "walls": len(g.Walls), "roofs": len(g.Roofs), "elements": len(g.Elements), "solar": len(g.Solar), "openings": len(g.Openings), "site": len(site.Objects)}
	}
	for _, rule := range slices.Sorted(maps.Keys(parts)) {
		ids := parts[rule]
		if step := len(ids) / 6; step > 1 { // some of each kind
			var some []string
			for i, id := range ids {
				if i%step == 0 || slices.Contains(always, id) {
					some = append(some, id)
				}
			}
			ids = some
		}
		made[rule] = ids
		for i, id := range ids {
			t.Run(rule+"/"+id, func(t *testing.T) {
				t.Parallel()
				r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(k *plane.Kit, in, at string) {
					if in != rule || at != id {
						return
					}
					if i%2 == 1 {
						panic("a defect")
					}
					k.Broken(fault.New(fault.Geometry, id, "spoiled"))
				}))
				if err != nil {
					t.Fatalf("does not open: %v", err)
				}
				g := r.Geometry
				if len(g.Broken) == 0 || !slices.ContainsFunc(g.Broken, func(x *geometry.Broken) bool { return x.ID == id && x.Rule == rule && x.Reason != "" }) {
					t.Fatalf("does not say what is missing: %+v", g.Broken)
				}
				want := "1.10"
				if slices.ContainsFunc(g.Roofs, func(x *geometry.Roof) bool { return x.CoveringColor != "" }) {
					want = "1.11"
				}
				if g.Version != want {
					t.Errorf("format %s, want %s", g.Version, want)
				}
				for name, n := range count(whole) {
					if lost := n - count(g)[name]; lost > 0 && (rule != geometry.NotComputed || lost > 1 && !strings.HasPrefix(id, "e-main") && id != "e-roof") {
						t.Errorf("%d %s are gone too", lost, name)
					}
				}
				findings, err := check.Run(t.Context(), b, r, "")
				if err != nil {
					t.Fatalf("cannot be checked: %v", err)
				}
				if !slices.ContainsFunc(findings, func(f check.Finding) bool {
					return f.Rule == rule && slices.Equal(f.Objects, []string{id}) && f.In("de").Message != f.In("en").Message
				}) {
					t.Error("check does not name it")
				}
				if _, err := canon.JSON(g); err != nil {
					t.Error(err)
				}
			})
		}
	}
	return made
}

// Input that is wrong still ends the whole, with the object at fault.
func TestWrongInputIsNoMissingPart(t *testing.T) {
	b := invented(t, 0)
	_, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(k *plane.Kit, rule, id string) {
		if rule == geometry.NotComputed && id == "e-main" {
			k.Fail(fault.New(fault.Geometry, id, "not possible"))
		}
	}))
	if list := fault.All(err); len(list) != 1 || list[0].Place != "e-main" || list[0].Code != fault.Geometry {
		t.Errorf("%v", err)
	}
}

// Panels that something far away keeps from being laid are left out alone: the house and the other fields are there.
func TestAFieldOfPanelsFailsAlone(t *testing.T) {
	b := invented(t, 39)
	whole, err := derive(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}
	id := whole.Geometry.Solar[0].ID
	r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(k *plane.Kit, rule, at string) {
		if at == id {
			k.Offset(plane.Polygon(plane.Ring{{0, 0}, {3e12, 0}, {3e12, 100}}), 1)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.Geometry.Solar); n != len(whole.Geometry.Solar)-1 || r.Geometry.Solar[0].ID == id {
		t.Errorf("%d of %d fields are left", n, len(whole.Geometry.Solar))
	}
	if !slices.ContainsFunc(r.Geometry.Broken, func(x *geometry.Broken) bool { return x.ID == id }) {
		t.Error("not named")
	}
}

// A body on the roof that cannot be taken apart keeps the panels away from all of its hull and is named; the panels stay.
func TestABodyThatCannotBeTakenApartKeepsPanelsAway(t *testing.T) {
	b := invented(t, 39)
	whole, err := derive(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}
	r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(k *plane.Kit, rule, id string) {
		if rule == geometry.ShapeSimplified {
			k.Broken(fault.New(fault.Geometry, id, "spoiled"))
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Geometry.Solar) != len(whole.Geometry.Solar) {
		t.Errorf("%d of %d fields", len(r.Geometry.Solar), len(whole.Geometry.Solar))
	}
	for i, f := range r.Geometry.Solar {
		before := whole.Geometry.Solar[i]
		for _, x := range before.KeptFree {
			if !slices.ContainsFunc(f.KeptFree, func(y geometry.KeptFree) bool { return y.ID == x.ID }) {
				t.Errorf("%s no longer keeps clear of %s", f.ID, x.ID)
			}
		}
		if len(f.Panels) > len(before.Panels) {
			t.Errorf("%s has more panels than before", f.ID)
		}
	}
}

// Walls that lean by nonsense, as one bad reading makes them, cross themselves. The panels keep clear of all they could
// take up, and the walls are named.
func TestPanelsAboveWallsThatCrossThemselves(t *testing.T) {
	named := 0
	for seed := range uint64(3) {
		h, random := houses.Example(t, "detached-house"), rand.New(rand.NewPCG(seed, 7))
		plain, whole := h.Derive()
		for _, s := range plain.Storeys {
			for _, x := range s.Walls {
				for _, f := range x.Faces {
					if f.Room != "" {
						h.Add(houses.Row{"kind": "level_reading", "length": 1000, "sigma": 1, "target": map[string]string{"wall": x.ID, "room": f.Room}, "value": random.IntN(601) - 300})
					}
				}
			}
		}
		_, r := h.Derive()
		g := r.Geometry
		if len(g.Solar) != len(whole.Geometry.Solar) {
			t.Errorf("%d: %d fields of %d", seed, len(g.Solar), len(whole.Geometry.Solar))
		}
		for _, x := range g.Broken {
			if x.Rule != geometry.ShapeSimplified || x.Type != "core:wall" {
				t.Errorf("%d: %+v", seed, *x)
				continue
			}
			named++
			if !slices.ContainsFunc(g.Solar, func(f *geometry.SolarField) bool {
				return slices.ContainsFunc(f.KeptFree, func(y geometry.KeptFree) bool { return y.ID == x.ID })
			}) {
				t.Errorf("%d: no field keeps clear of %s", seed, x.ID)
			}
		}
	}
	if named == 0 {
		t.Error("no wall crosses itself")
	}
}

// The smallest house that did not open in 0.14.2. Its attic wall ends below the roof with a pier whose outline had one
// corner twice, and the solar panels were the first to take such a body apart.
func TestPanelsAboveAPierBelowTheRoof(t *testing.T) {
	points := func(kind string, at map[string]string) (points, places string) {
		for i, id := range slices.Sorted(maps.Keys(at)) {
			points += fmt.Sprintf("  - {id: %q, kind: %q}\n", id, kind)
			places += fmt.Sprintf("{\"id\": \"o-%s-%d\", \"kind\": \"coordinate\", \"at\": %q, \"value\": [%s], \"sigma\": 30, \"source\": \"assumption\"}\n", kind, i+1, id, at[id])
		}
		return points, places
	}
	corners, one := points("corner", map[string]string{
		"p-a-1": "304, 385.9", "p-a-4": "342, 4342", "p-b-1": "3229, 306", "p-b-2": "7899.7, 342", "p-b-3": "7928, 4354", "p-b-4": "3230, 4374.9",
	})
	outline, two := points("outline", map[string]string{"p-x3": "8267.5, 9109", "p-x4": "42, 9097"})
	roof, three := points("roof", map[string]string{
		"p-r-1": "8225, 1602, 8270", "p-r-2": "8181, 4507.3, 12012", "p-r-3": "1103.6, 4552, 12038", "p-r-4": "7, 4526, 12012", "p-r-5": "3241, 4462, 11946", "p-r-6": "-13.5, 9366, 5849",
	})
	files := map[string]string{
		"nosquare.yaml": "schema: 1\nnosquare: \">=0.1\"\nlocale: en\ninstruments: {}\n",
		"model/building.yaml": `building: {id: "bldg-pier", name: "Pier", datum: {storey: "s-ground", point: "p-g-1", x_axis_to: "p-g-2"}}
storeys: [{id: "s-ground", name: "Ground"}, {id: "s-attic", name: "Attic"}]
`,
		"model/storeys/ground.yaml": "storey: {id: \"s-ground\", outline: []}\npoints: [{id: \"p-g-1\", kind: \"outline\"}, {id: \"p-g-2\", kind: \"outline\"}]\nrooms: []\nwalls: []\nopenings: []\n",
		"model/storeys/attic.yaml": `storey: {id: "s-attic", outline: ["p-x1", "p-x2", "p-x3", "p-x4"]}
points:
  - {id: "p-a-2", kind: "corner"}
  - {id: "p-x1", kind: "outline"}
  - {id: "p-x2", kind: "outline"}
` + corners + outline + `rooms:
  - {id: "r-a", name: "A", type: "core:room", lod: 2, boundary: ["p-a-1", "p-a-2", "p-a-4"], floor: {surface: "level"}, ceiling: {surface: "roof"}}
  - {id: "r-b", name: "B", type: "core:room", lod: 2, boundary: ["p-b-1", "p-b-2", "p-b-3", "p-b-4"], floor: {surface: "level"}, ceiling: {surface: "roof"}}
walls:
  - {id: "w-1", type: "core:wall", faces: [{room: "r-a", edge: ["p-a-1", "p-a-2"]}, {outline: "s-attic", edge: ["p-x1", "p-x2"]}]}
  - {id: "w-2", type: "core:wall", faces: [{room: "r-b", edge: ["p-b-1", "p-b-2"]}, {outline: "s-attic", edge: ["p-x1", "p-x2"]}]}
  - {id: "w-3", type: "core:wall", faces: [{room: "r-b", edge: ["p-b-2", "p-b-3"]}, {outline: "s-attic", edge: ["p-x2", "p-x3"]}]}
  - {id: "w-4", type: "core:wall", top: "roof", faces: [{room: "r-a", edge: ["p-a-4", "p-a-1"]}, {outline: "s-attic", edge: ["p-x4", "p-x1"]}]}
openings: []
`,
		"model/elements/roof.yaml": "points:\n" + roof + `elements:
  - id: "e-roof"
    type: "core:roof"
    planes: [{id: "above", points: ["p-r-1", "p-r-2", "p-r-3"]}, {id: "north", points: ["p-r-4", "p-r-5", "p-r-6"]}]
  - {id: "e-solar", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "north", size: [1134, 1762], gap: 20, edge: 0, clearance: 300}}
`,
		"observations/told.jsonl": one + two + three + `{"id": "o-level-1", "kind": "level_transfer", "from": "s-ground", "to": "s-attic", "value": 5920, "sigma": 30, "source": "assumption"}` + "\n",
	}
	content := map[string][]byte{}
	for path, text := range files {
		content[path] = []byte(text)
	}
	b, err := building.Load(t.Context(), storage.NewMemory(content), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := derive(t.Context(), b)
	if err != nil {
		t.Fatalf("does not open: %v", err)
	}
	if len(r.Geometry.Solar) != 1 || len(r.Geometry.Broken) != 0 {
		t.Errorf("%d fields, %+v", len(r.Geometry.Solar), r.Geometry.Broken)
	}
	for _, x := range r.Geometry.Walls {
		for _, s := range x.Solids {
			for i, p := range s.Bottom {
				if k := (i + 1) % len(s.Bottom); p == s.Bottom[k] && s.Top[i] == s.Top[k] {
					t.Errorf("%s has a corner twice: %v", x.ID, p)
				}
			}
		}
	}
}

// What is computed from everything together can meet a defect as well. The building opens, says so, and a panic is kept
// for the log only: what it was about can be content of the building.
func TestABuildingOpensWithoutWhatFollowsFromTheWhole(t *testing.T) {
	b := invented(t, 39)
	steps := 0
	if _, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(_ *plane.Kit, rule, _ string) {
		if rule == geometry.WholeIncomplete {
			steps++
		}
	})); err != nil {
		t.Fatal(err)
	}
	if steps != 10 {
		t.Errorf("%d steps", steps)
	}
	for chosen := range steps {
		n := 0
		r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(_ *plane.Kit, rule, _ string) {
			if rule == geometry.WholeIncomplete {
				if n++; n == chosen+1 {
					panic("name of a room")
				}
			}
		}))
		if err != nil {
			t.Fatalf("step %d: does not open: %v", chosen, err)
		}
		g := r.Geometry
		if len(g.Broken) != 1 || g.Broken[0].Rule != geometry.WholeIncomplete || g.Broken[0].Reason != fault.Defect || len(r.Defects) != 1 || len(r.Defects[0].Stack) == 0 {
			t.Errorf("step %d: %+v, %d defects", chosen, g.Broken, len(r.Defects))
		}
		if g.Version != "1.10" || g.InputHash == "" || g.Building.ID == "" || len(g.Walls) == 0 || g.Types == nil {
			t.Errorf("step %d: the head of the file is not whole", chosen)
		}
		if findings, err := check.Run(t.Context(), b, r, ""); err != nil || !slices.ContainsFunc(findings, func(f check.Finding) bool { return f.Rule == geometry.WholeIncomplete }) {
			t.Errorf("step %d: check says nothing: %v", chosen, err)
		}
	}
}

// A number that is none would only be noticed when the file is written, and then nothing opened any more.
func TestASolidWithoutAPlaceIsNoSolid(t *testing.T) {
	if err := geometry.PrismOf(plane.NewKit(t.Context()), geometry.Point3{0, 0, 1}); err != nil {
		t.Error(err)
	}
	for _, z := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if err := geometry.PrismOf(plane.NewKit(t.Context()), geometry.Point3{0, 0, z}); fault.CodeOf(err) != fault.Geometry {
			t.Errorf("%v: %v", z, err)
		}
	}
}

// A defect between the parts costs the step in which it happens, and nothing points into what is gone.
func TestABuildingOpensWithoutOneOfItsSteps(t *testing.T) {
	builtIn, _ := houseWithParts(t).Derive()
	for i, b := range []*building.Building{invented(t, 39), builtIn} {
		var steps []string
		r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(_ *plane.Kit, rule, name string) {
			if rule == geometry.StepLost {
				steps = append(steps, name)
			}
		}))
		if err != nil || len(steps) != 13 {
			t.Fatalf("%d steps, %v", len(steps), err)
		}
		findings, err := check.Run(t.Context(), b, r, "")
		if err != nil {
			t.Fatal(err)
		}
		before := map[string]bool{}
		for _, f := range findings {
			before[f.Rule+strings.Join(f.Objects, " ")] = true
		}
		whole, _ := idsAndTexts(t, r.Geometry)
		for _, name := range steps {
			t.Run(fmt.Sprintf("%d/%s", i, name), func(t *testing.T) {
				r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(_ *plane.Kit, rule, id string) {
					if rule == geometry.StepLost && id == name {
						panic("a defect")
					}
				}))
				if err != nil {
					t.Fatalf("does not open: %v", err)
				}
				at := slices.IndexFunc(r.Geometry.Broken, func(x *geometry.Broken) bool { return x.Rule == geometry.StepLost })
				if at < 0 || r.Geometry.Broken[at].Step != name || r.Geometry.Broken[at].Reason != fault.Defect {
					t.Errorf("not named: %+v", r.Geometry.Broken)
				}
				if slices.ContainsFunc(r.Geometry.Broken, func(x *geometry.Broken) bool { return x.Rule == geometry.WholeIncomplete }) {
					t.Errorf("says the same a second time: %+v", r.Geometry.Broken)
				}
				findings, err := check.Run(t.Context(), b, r, "")
				if err != nil {
					t.Fatal(err)
				}
				if !slices.ContainsFunc(findings, func(f check.Finding) bool { return f.Rule == geometry.StepLost && strings.Contains(f.Message, name) }) {
					t.Error("check says nothing")
				}
				for _, f := range findings { // nobody has to measure again, or to look for a contradiction, because the program failed
					if (f.Rule == "position_missing" || f.Rule == "undetermined" || f.Class == check.Contradiction || strings.HasPrefix(f.Rule, "roof_box_")) && !before[f.Rule+strings.Join(f.Objects, " ")] {
						t.Errorf("blames what was recorded: %s %v %s", f.Rule, f.Objects, f.Message)
					}
				}
				if _, err := quantity.Of(b, r, quantity.Selection{}, "en"); err != nil {
					t.Error(err)
				}
				if look := name == "look of the roofs"; look != (r.Geometry.Incomplete("en") == "") {
					t.Errorf("drawings and estimates say %q", r.Geometry.Incomplete("en"))
				} else if look {
					for _, x := range r.Geometry.Roofs {
						if x.CoveringColor != "" || x.Trim != nil || slices.ContainsFunc(x.Planes, func(p geometry.RoofPlane) bool { return len(p.Trims) > 0 }) {
							t.Errorf("half of the look is left: %+v", x)
						}
					}
				}
				r.Geometry.Broken = nil
				here, texts := idsAndTexts(t, r.Geometry)
				for id := range whole {
					// A system names its source and its switches also when nobody knows where they stand. The disciplines of
					// types are words, and some are the ids of layers as well.
					if name == "points of the plot" && (strings.HasPrefix(texts[id], ".systems ") || strings.HasPrefix(texts[id], ".types.")) {
						continue
					}
					// a trench goes on naming what lies in it: somebody may dig there
					if !here[id] && texts[id] != "" && !strings.HasPrefix(texts[id], ".site plot-garden.trenches ") {
						t.Errorf("%s points to %s, which is gone", texts[id], id)
					}
				}
			})
		}
	}
}

// everyPlace is 1 to try them all.
var everyPlace = 1

// Whatever the program computes with outlines can fail, at every place where it does so, also by a defect of the program.
// The building opens each time, everything that is missing is named, and nothing points to something that is not there.
func TestABuildingOpensWhereverSomethingFails(t *testing.T) {
	builtIn, _ := houseWithParts(t).Derive()
	sagging, _ := houses.Example(t, "terraced-house").Derive() // with a floor that lies lower than its storey
	known := map[string]bool{}                                 // places that the house before has been through are not tried again
	for i, b := range []*building.Building{invented(t, 39), builtIn, sagging} {
		name := []string{"estate", "detached-house", "terraced-house"}[i]
		var places []string
		r, err := geometry.Derive(t.Context(), b, geometry.Probed(func(*plane.Kit) {
			if at := caller(); !known[at] {
				known[at], places = true, append(places, at)
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		if len(places) < []int{60, 5, 5}[i] {
			t.Errorf("%s: only %d places", name, len(places))
		}
		whole, _ := idsAndTexts(t, r.Geometry)
		for i, place := range places {
			if i%everyPlace != 0 {
				continue
			}
			for _, defect := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/%t", name, place, defect), func(t *testing.T) {
					t.Parallel()
					failed := false
					r, err := geometry.Derive(t.Context(), b, geometry.Probed(func(k *plane.Kit) {
						if failed || caller() != place {
							return
						}
						if failed = true; defect {
							panic("a defect")
						}
						k.Broken(fault.New(fault.Geometry, "", "spoiled"))
					}))
					if err != nil {
						t.Fatalf("does not open: %v", err)
					}
					if len(r.Geometry.Broken) == 0 {
						t.Fatal("says nothing")
					}
					named := map[string]bool{}
					for _, x := range r.Geometry.Broken {
						named[x.ID] = true
					}
					list, err := quantity.Of(b, r, quantity.Selection{}, "en")
					if err != nil {
						t.Fatal(err)
					}
					for _, x := range r.Geometry.Broken {
						for _, l := range list.Lines {
							if (x.Rule == geometry.NotComputed || x.Rule == geometry.GoneWith) && slices.Contains(l.Objects, x.ID) {
								t.Errorf("%s is said to be missing from the quantities and is in them: %s", x.ID, l.Name)
							}
						}
					}
					r.Geometry.Broken = nil
					here, texts := idsAndTexts(t, r.Geometry)
					for id := range whole {
						if !here[id] && !named[id] && !named["r-"+strings.TrimPrefix(strings.TrimPrefix(id, "slab-"), "void-")] {
							t.Errorf("%s is gone and not named", id)
						}
						if !here[id] && texts[id] != "" {
							t.Errorf("%s points to %s, which is gone", texts[id], id)
						}
					}
				})
			}
		}
	}
}

// What stands out of a side of the roof is looked for once for all fields on it. When that fails for the first field, the
// next one must not lie on what was not found.
func TestTheNextFieldKeepsClearAfterOneIsLost(t *testing.T) {
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/solar.yaml", "elements:\n", `elements:
  - {id: "e-solar-0", type: "core:solar_panels", state: "planned", panels: {roof: "e-roof", plane: "south", size: [1134, 1762], upright: true, gap: 20, edge: 300, clearance: 200}}
`)
	points := ""
	for i, at := range [][3]float64{{3000, 1000, 5400}, {7000, 1000, 5400}, {7000, 3400, 6816}, {3000, 3400, 6816}} {
		id := fmt.Sprintf("p-dormer-%d", i+1)
		points += fmt.Sprintf("  - {id: %q, kind: \"roof\"}\n", id)
		h.Add(houses.Row{"kind": "coordinate", "at": id, "value": at, "source": "plan", "sigma": 30})
	}
	h.Edit("model/elements/roof.yaml", "elements:\n", points+"elements:\n  - id: \"e-dormer\"\n    type: \"core:roof\"\n    planes:\n      - {id: \"front\", points: [\"p-dormer-1\", \"p-dormer-2\", \"p-dormer-3\", \"p-dormer-4\"]}\n")
	b, whole := h.Derive()
	want := whole.Geometry.Solar[0]
	if want.ID != "e-solar-0" || !slices.ContainsFunc(want.KeptFree, func(x geometry.KeptFree) bool { return x.ID == "e-dormer" }) {
		t.Fatalf("%s does not keep clear of the dormer: %d things", want.ID, len(want.KeptFree))
	}
	for _, defect := range []bool{false, true} {
		failed := false
		r, err := geometry.Derive(t.Context(), b, geometry.Probed(func(k *plane.Kit) {
			if failed || !strings.HasSuffix(calledIn(), ".onSlope") {
				return
			}
			if failed = true; defect {
				panic("a defect")
			}
			k.Broken(fault.New(fault.Geometry, "", "spoiled"))
		}))
		if err != nil {
			t.Fatal(err)
		}
		g := r.Geometry
		if len(g.Broken) != 1 || g.Broken[0].ID != "e-solar-0" || len(g.Solar) != 1 {
			t.Fatalf("defect %t: %+v, %d fields", defect, *g.Broken[0], len(g.Solar))
		}
		if next := g.Solar[0]; len(next.Panels) != len(want.Panels) || len(next.KeptFree) != len(want.KeptFree) {
			t.Errorf("defect %t: %d panels beside %d things, not %d beside %d", defect, len(next.Panels), len(next.KeptFree), len(want.Panels), len(want.KeptFree))
		}
	}
}

// The walls below a floor that sags stay when nobody can tell where it sags, and that is said once.
func TestWallsStandWithoutTheSunkFloors(t *testing.T) {
	b, whole := houses.Example(t, "terraced-house").Derive()
	r, err := geometry.Derive(t.Context(), b, geometry.Probed(func(k *plane.Kit) {
		if within(".sunkFloors") {
			k.Broken(fault.New(fault.Geometry, "", "spoiled"))
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Geometry.Walls) != len(whole.Geometry.Walls) {
		t.Errorf("%d walls of %d", len(r.Geometry.Walls), len(whole.Geometry.Walls))
	}
	named := map[string]int{}
	for _, x := range r.Geometry.Broken {
		if named[x.ID]++; x.Rule != geometry.JunctionsMissing || named[x.ID] > 1 {
			t.Errorf("%+v", *x)
		}
	}
	if len(named) == 0 {
		t.Error("says nothing")
	}
}

// calledIn is the function of the geometry that asks for an operation.
func calledIn() string {
	pc := make([]uintptr, 40)
	frames := runtime.CallersFrames(pc[:runtime.Callers(2, pc)])
	for {
		f, more := frames.Next()
		if strings.Contains(f.File, "/geometry/") && !strings.HasSuffix(f.File, "_test.go") && !strings.Contains(f.Function, "geometry.Derive.") || !more {
			return f.Function
		}
	}
}

// within reports whether a function of this name is being run.
func within(function string) bool {
	pc := make([]uintptr, 40)
	frames := runtime.CallersFrames(pc[:runtime.Callers(2, pc)])
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, function) || strings.Contains(f.Function, function+".") {
			return true
		}
		if !more {
			return false
		}
	}
}

// caller is the place in the geometry at which an operation is asked for.
func caller() string {
	pc := make([]uintptr, 40)
	frames := runtime.CallersFrames(pc[:runtime.Callers(2, pc)])
	for {
		f, more := frames.Next()
		if strings.Contains(f.File, "/geometry/") && !strings.HasSuffix(f.File, "_test.go") && !strings.HasSuffix(f.Function, "geometry.union") && !strings.Contains(f.Function, "geometry.Derive.") || !more {
			return fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
		}
	}
}

// idsAndTexts are the ids of all things in the file, and every other text in it with where it was found last.
func idsAndTexts(t *testing.T, g *geometry.Geometry) (ids map[string]bool, texts map[string]string) {
	t.Helper()
	data, err := canon.JSON(g)
	if err != nil {
		t.Fatal(err)
	}
	var file any
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	ids, texts = map[string]bool{}, map[string]string{}
	var walk func(at string, x any)
	walk = func(at string, x any) {
		switch x := x.(type) {
		case string:
			texts[x] = at
		case []any:
			for _, v := range x {
				walk(at, v)
			}
		case map[string]any:
			if id, ok := x["id"].(string); ok {
				ids[id], at = true, at+" "+id
			}
			for key, v := range x {
				if key != "id" {
					walk(at+"."+key, v)
				}
			}
		}
	}
	walk("", file)
	return ids, texts
}
