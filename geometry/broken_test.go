package geometry_test

import (
	"fmt"
	"maps"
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
			r, err := geometry.Derive(t.Context(), b, geometry.Options{})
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
	h := houses.Example(t, "detached-house")
	h.Edit("model/elements/furniture.yaml", "elements:\n", "elements:\n"+stepsInKitchen+`  - {id: "e-split", type: "core:partition", object: "partition", placement: `+kitchenWall+`}}
`)
	h.Edit("model/plot.yaml", "elements:\n", `elements:
  - {id: "e-cover", type: "core:terrace_roof", object: "terrace-roof", at: "p-apple"}
  - {id: "e-outside", type: "core:step", object: "steps", at: "p-cherry"}
`)
	h.Edit("model/storeys/ground.yaml", "    type: \"core:door\"\n", "    type: \"core:door\"\n    props: {core.door_glass: \"full\"}\n")
	h.Add(slices.Concat(measured("e-steps", nil), measured("e-split", nil))...)
	b, whole := h.Derive()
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

// always are built-in parts that are made to fail whatever else is chosen.
var always = []string{"e-steps", "e-split", "e-cover", "e-outside", "op-living-door"}

// eachFails makes every part of a building that may fail do so, and returns by rule which ones there are.
func eachFails(t *testing.T, b *building.Building, rules ...string) map[string][]string {
	t.Helper()
	parts, made := map[string][]string{}, map[string][]string{}
	r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(_ *plane.Kit, rule, id string) {
		if !slices.Contains(parts[rule], id) {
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
				if g.Version != "1.10" {
					t.Errorf("format %s", g.Version)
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
	whole, err := geometry.Derive(t.Context(), b, geometry.Options{})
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
	whole, err := geometry.Derive(t.Context(), b, geometry.Options{})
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
	r, err := geometry.Derive(t.Context(), b, geometry.Options{})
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
