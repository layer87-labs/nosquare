package show

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/picture"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/registry"
)

func example(t *testing.T, name string) *geometry.Geometry {
	t.Helper()
	_, r := houses.Example(t, name).Derive()
	return r.Geometry
}

// own is for tests that change it.
func own(t *testing.T, name string) *geometry.Geometry {
	t.Helper()
	_, r := houses.Fresh(t, houses.Example(t, name))
	return r.Geometry
}

func draw(t *testing.T, g *geometry.Geometry, what What) ([]byte, *Seen) {
	t.Helper()
	data, seen, err := Picture(t.Context(), g, what, "en")
	if err != nil {
		t.Fatalf("%+v: %v", what, err)
	}
	return data, seen
}

// A person at the 3D view and an AI at a picture talk about the same colours.
func TestColoursOfThe3DView(t *testing.T) {
	data, err := os.ReadFile("../../viewer/src/scene/styles.ts")
	if err != nil {
		t.Fatal(err)
	}
	light := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^  (\w+): \['(#[0-9a-f]{6})', '#[0-9a-f]{6}'\]`).FindAllStringSubmatch(string(data), -1) {
		light[m[1]] = m[2]
	}
	if len(light) < 30 {
		t.Fatalf("only %d colours found in styles.ts", len(light))
	}
	for name, value := range tokens {
		if light[name] != value {
			t.Errorf("%s is %s here and %q in the 3D view", name, value, light[name])
		}
	}
}

// Everything in the examples can be looked at, and twice the same thing is twice the same picture.
func TestEverythingOfTheExamples(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house", "office"} {
		g := example(t, name)
		list := []What{{}, {From: "above"}, {From: "A"}, {Without: true}}
		for _, x := range g.Storeys {
			list = append(list, What{Storey: x.ID}, What{Storey: x.ID, From: "above"})
		}
		for i, r := range g.Rooms {
			if i < 6 {
				list = append(list, What{Room: r.ID}, What{Room: r.ID, From: "above"})
			}
		}
		for i, what := range list {
			data, seen := draw(t, g, what)
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil || img.Bounds().Dx() != width || img.Bounds().Dy() != height || len(data) > maxBytes/2 {
				t.Errorf("%s %+v: %d bytes, %v", name, what, len(data), err)
			}
			if seen.Of == "" || seen.From == "" || seen.Of != "house" && seen.ID == "" {
				t.Errorf("%s %+v: %+v", name, what, seen)
			}
			if i%5 == 0 {
				if again, _ := draw(t, g, what); !bytes.Equal(again, data) {
					t.Errorf("%s %+v: another picture of the same", name, what)
				}
			}
		}
	}
}

func TestPlannedIsToldApart(t *testing.T) {
	g := own(t, "terraced-house")
	with, seen := draw(t, g, What{})
	without, none := draw(t, g, What{Without: true})
	if len(seen.Planned) == 0 || len(none.Planned) != 0 || bytes.Equal(with, without) {
		t.Errorf("with %v, without %v", seen.Planned, none.Planned)
	}
	for _, w := range g.Walls {
		w.State = building.Planned
	}
	for _, r := range g.Roofs {
		r.Cheeks = nil // in the colour of the walls
	}
	s := parts(t, g, What{})
	i, planned := s.looks["facade dashed planned"]
	if _, there := s.looks["facade"]; there || !planned || s.parts[i].Clear != seePlanned || !s.parts[i].Dashed {
		t.Errorf("a planned wall looks like one that is there: %v", s.looks)
	}
}

// parts are what a picture is made of.
func parts(t *testing.T, g *geometry.Geometry, what What) *scene {
	t.Helper()
	s := newScene(g, what, "en")
	if err := s.choose(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.look(); err != nil {
		t.Fatal(err)
	}
	s.fill()
	return s
}

// What nobody knows well enough is never drawn like what is known, and the words name it.
func TestUnknownIsNotDrawnAsKnown(t *testing.T) {
	g := own(t, "detached-house")
	before := parts(t, g, What{Storey: "s-ground"})
	for _, w := range g.Walls {
		w.Determined = false
	}
	s := parts(t, g, What{Storey: "s-ground"})
	named := func(list []Thing, id string) bool {
		return slices.ContainsFunc(list, func(x Thing) bool { return x.ID == id })
	}
	if !strings.Contains(strings.Join(s.seen.Remarks, " "), "walls: 18 of 18") { // too many to name each
		t.Errorf("the walls are not told as estimates: %+v", s.seen)
	}
	for _, w := range g.Walls {
		w.Determined = w.ID != "w-living-hall"
	}
	if s := parts(t, g, What{Storey: "s-ground"}); !named(s.seen.Rough, "w-living-hall") {
		t.Errorf("a single wall is not named as an estimate: %+v", s.seen)
	}
	for name, i := range s.looks {
		if (name == "wall" || name == "facade") && len(s.parts[i].Faces) > 0 {
			t.Errorf("%s has closed edges", name)
		}
	}
	if _, ok := before.looks["wall"]; !ok {
		t.Error("known walls have no closed edges")
	}

	lost := g.Rooms[0]
	lost.Polygon, lost.Floor = nil, nil
	for _, what := range []What{{Room: lost.ID}, {Storey: lost.Storey}} {
		if s := parts(t, g, what); !named(s.seen.NotDrawn, lost.ID) {
			t.Errorf("%+v: a room without a place is not named: %+v", what, s.seen)
		}
	}
	if _, _, err := Picture(t.Context(), g, What{Room: lost.ID}, "en"); fault.CodeOf(err) != fault.Ref {
		t.Errorf("a picture of a room without a place: %v", err)
	}
}

// Furniture is what somebody wants or has, so it is solid; the words still say that it is planned.
func TestFurnitureAndPanelsAreSolid(t *testing.T) {
	g := own(t, "detached-house")
	planned := ""
	for _, e := range g.Elements {
		if g.Group(e) == "furniture" && e.Storey == "s-ground" {
			e.State, e.Determined, planned = building.Planned, false, e.ID
		}
	}
	s := parts(t, g, What{Storey: "s-ground"})
	if !slices.ContainsFunc(s.seen.Planned, func(x Thing) bool { return x.ID == planned }) {
		t.Errorf("%s is not named as planned", planned)
	}
	if i, ok := s.looks["dark_fabric"]; ok && (s.parts[i].Dashed || s.parts[i].Clear > 0) {
		t.Error("furniture is dashed")
	}
	house := parts(t, g, What{})
	for _, name := range []string{"solar", "solar_frame"} {
		if i, ok := house.looks[name]; !ok || house.parts[i].Dashed || house.parts[i].Clear > 0 {
			t.Errorf("%s is missing, dashed or see-through", name)
		}
	}
}

func TestWallsBeforeTheRoomStepBack(t *testing.T) {
	g := example(t, "detached-house")
	behind := func(what What) int { return len(parts(t, g, what).told) }
	if all, some := behind(What{Room: "r-living", From: "above"}), behind(What{Room: "r-living"}); some >= all {
		t.Errorf("%d things from above, %d from a corner", all, some)
	}
}

func TestQuestionsThatHaveNoPicture(t *testing.T) {
	g := example(t, "detached-house")
	for _, c := range []struct {
		what What
		code fault.Code
		says string
	}{
		{What{Of: "garage"}, fault.Usage, "house, storey or room"},
		{What{Storey: "s-cellar"}, fault.Ref, "s-ground, s-upper"},
		{What{Room: "r-ballroom"}, fault.Ref, "r-living"},
		{What{Of: "house", Room: "r-living"}, fault.Usage, "neither"},
		{What{From: "Z"}, fault.Usage, "A, B"},
		{What{From: "AC"}, fault.Usage, "corner"},
		{What{From: "ABC"}, fault.Usage, "corner"},
		{What{From: "Ä"}, fault.Usage, "corner"},
	} {
		_, _, err := Picture(t.Context(), g, c.what, "en")
		if fault.CodeOf(err) != c.code || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v: %v", c.what, err)
		}
	}
	if _, _, err := Picture(t.Context(), &geometry.Geometry{}, What{}, "en"); fault.CodeOf(err) != fault.Ref {
		t.Errorf("an empty building: %v", err)
	}
}

// Threat: many pieces of furniture with many parts each would take the memory of the process.
func TestTooMuchForOnePicture(t *testing.T) {
	g := own(t, "detached-house")
	for _, e := range g.Elements {
		if e.Object != "" && e.Storey == "s-ground" {
			for range 60_000 {
				g.Elements = append(g.Elements, e)
			}
			break
		}
	}
	_, _, err := Picture(t.Context(), g, What{Storey: "s-ground"}, "en")
	if fault.CodeOf(err) != fault.Limit {
		t.Errorf("%v", err)
	}
}

func TestDashes(t *testing.T) {
	line := []plane.P3{{0, 0, 0}, {1000, 0, 0}, {1000, 1000, 0}}
	total := 0.0
	for _, piece := range dashes(line, 100) {
		total += distance(piece[0], piece[1])
	}
	if total != 1000 {
		t.Errorf("%v mm of 2000 are drawn", total)
	}
}

func ids(list []Thing) (result []string) {
	for _, x := range list {
		result = append(result, x.ID)
	}
	return result
}

// What is only assumed has a place and a size, so it looks like what is known. The words must say it.
func TestAssumedIsToldAsAnEstimate(t *testing.T) {
	g := own(t, "detached-house")
	few := parts(t, g, What{Room: "r-kitchen"})
	for _, e := range g.Elements { // from a template, and nobody has said how large they are
		if e.Room != nil && *e.Room == "r-kitchen" && e.SizeProvenance == observation.Assumed && !slices.Contains(ids(few.seen.Rough), e.ID) {
			t.Errorf("%s has an assumed size and is not named: %v", e.ID, few.seen.Rough)
		}
	}
	for _, r := range g.Rooms {
		r.Provenance = observation.Assumed
	}
	for _, w := range g.Walls {
		w.Provenance = observation.Assumed
	}
	for _, r := range g.Roofs {
		r.Provenance = observation.Assumed
	}
	s := parts(t, g, What{})
	s.legend()
	words := strings.Join(s.seen.Remarks, " ")
	for _, want := range []string{"walls: 34 of 34", "floor constructions: 11 of 11", "only assumed"} {
		if !strings.Contains(words, want) {
			t.Errorf("%q is missing in %s", want, words)
		}
	}
	if !slices.Contains(ids(s.seen.Rough), "e-roof") {
		t.Errorf("the roof is not named: %v", s.seen.Rough)
	}
	if strings.Contains(words, "Dashed edges alone") {
		t.Error("nothing is dashed, and the words speak of it")
	}
}

// What cannot be drawn is no estimate that one could look for in the picture.
func TestWithoutABodyIsNotDrawn(t *testing.T) {
	g := own(t, "detached-house")
	g.Walls[0].Solids, g.Walls[0].Determined = nil, false
	g.Roofs[0].Planes, g.Roofs[0].Determined = nil, false
	s := parts(t, g, What{})
	for _, id := range []string{g.Walls[0].ID, g.Roofs[0].ID} {
		if !slices.Contains(ids(s.seen.NotDrawn), id) || slices.Contains(ids(s.seen.Rough), id) {
			t.Errorf("%s: not drawn %v, estimated %v", id, s.seen.NotDrawn, s.seen.Rough)
		}
	}
}

func TestPlannedInsideTheHouseIsNamed(t *testing.T) {
	g := own(t, "detached-house")
	var wanted []string
	for _, y := range g.Systems {
		for _, n := range y.Nodes {
			if n.Room == "r-kitchen" && n.Surface == nil && len(wanted) < 3 {
				n.State, wanted = building.Planned, append(wanted, n.ID)
			}
		}
	}
	with, without := parts(t, g, What{}), parts(t, g, What{Without: true})
	for _, id := range wanted {
		if !slices.Contains(ids(with.seen.NotDrawn), id) || slices.Contains(ids(without.seen.NotDrawn), id) {
			t.Errorf("%s: with the plan %v, without %v", id, with.seen.NotDrawn, without.seen.NotDrawn)
		}
	}
}

func TestHeatedFloorsAreNamed(t *testing.T) {
	g := example(t, "detached-house")
	for _, what := range []What{{Storey: "s-ground"}, {Room: "r-living"}} {
		if s := parts(t, g, what); !slices.Contains(ids(s.seen.NotDrawn), "n-ufh-living") {
			t.Errorf("%+v: %v", what, s.seen.NotDrawn)
		}
	}
}

// Threat: large things one behind the other take time for every pixel, and few of them are enough.
func TestLargeThingsBehindEachOther(t *testing.T) {
	g := own(t, "detached-house")
	bench := *g.Elements[slices.IndexFunc(g.Elements, func(e *geometry.Element) bool { return e.ID == "e-corner-bench-1" })]
	bench.Object, bench.Solids, bench.Size = "", nil, [3]float64{20_000, 20_000, 9000}
	for i := range 1000 {
		e := bench
		e.ID = "e-huge-" + strconv.Itoa(i)
		e.Position[0] += float64(i)
		g.Elements = append(g.Elements, &e)
	}
	for _, c := range []struct {
		what What
		says string
	}{{What{Storey: "s-ground"}, "in this storey for one picture; look at a room"}, {What{Room: "r-kitchen"}, "in this room for a picture"}} {
		_, _, err := Picture(t.Context(), g, c.what, "en")
		if fault.CodeOf(err) != fault.Limit || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%+v: %v", c.what, err)
		}
	}
}

// Threat: every long line of a storey is looked at in steps against every corner of the room.
func TestManyLongLinesBesideARoom(t *testing.T) {
	g := own(t, "detached-house")
	long := &geometry.Segment{ID: "g-long", Storeys: []string{"s-ground"}, Polyline: []geometry.Point3{{0, 5000, 100}, {100_000, 5000, 100}}, Determined: true}
	for range 20_000 {
		g.Systems[0].Segments = append(g.Systems[0].Segments, long)
	}
	if _, _, err := Picture(t.Context(), g, What{Room: "r-living"}, "en"); fault.CodeOf(err) != fault.Limit {
		t.Errorf("%v", err)
	}
}

// A place that lies far away because of a wrong measurement makes everything else too small to see.
func TestFarApartIsNoPicture(t *testing.T) {
	g := own(t, "detached-house")
	for i := range g.Roofs[0].Planes[0].Ring {
		g.Roofs[0].Planes[0].Ring[i][0] += 3e8
	}
	_, _, err := Picture(t.Context(), g, What{}, "en")
	if fault.CodeOf(err) != fault.Limit || !strings.Contains(err.Error(), "300 km apart") {
		t.Errorf("%v", err)
	}
}

func TestColourOfAType(t *testing.T) {
	if got := paint("#0aB1ff"); got != (color.RGBA{0x0a, 0xb1, 0xff, 255}) {
		t.Errorf("%v", got)
	}
	for _, wrong := range []string{"", "#", "#abc", "#aabbc", "#aabbccd", "#aabbccdd", "#aabbcg", "#+abbcc", "aabbcc", "#ääö"} {
		if got := paint(wrong); got != paint(usualObject) {
			t.Errorf("%q gives %v", wrong, got)
		}
	}
}

// A door with glass is drawn as a closed leaf, so the words have to say it.
func TestDoorsWithGlassAreNamed(t *testing.T) {
	g := own(t, "detached-house")
	i := slices.IndexFunc(g.Openings, func(o *geometry.Opening) bool { return o.Storey == "s-ground" && strings.Contains(o.Type, "door") })
	door := g.Openings[i]
	for _, glass := range []*geometry.DoorGlass{nil, {Kind: "full"}} {
		door.Glass = glass
		words := strings.Join(parts(t, g, What{Storey: "s-ground"}).seen.Remarks, " ")
		if named := regexp.MustCompile(`These doors have glass[^.]*\b` + door.ID + `\b`).MatchString(words); named != (glass != nil) {
			t.Errorf("glass %v: %s", glass, words)
		}
	}
}

// everyKind is a house with one of everything that a picture has to do something with, beside what the examples have.
func everyKind(t *testing.T) *geometry.Geometry {
	t.Helper()
	g := own(t, "detached-house")
	yes := true
	bench := *g.Elements[slices.IndexFunc(g.Elements, func(e *geometry.Element) bool { return e.ID == "e-corner-bench-1" })]
	bench.ID, bench.Fixed, bench.Determined = "e-built-in", &yes, false
	void := bench
	void.ID, void.Type, void.Object, void.Fixed = "e-void", "core:ceiling_void", "", nil
	beam := void
	beam.ID, beam.Type, beam.Position[2] = "e-beam", "core:beam", beam.Position[2]+2400
	beam.Solids = nil
	g.Elements = append(g.Elements, &bench, &void, &beam)
	n := 0
	for _, o := range g.Openings {
		if o.Storey != "s-ground" {
			continue
		}
		switch n++; n {
		case 1:
			box := geometry.Solid{Bottom: []geometry.Point3{{0, -100, 900}, {900, -100, 900}, {900, 0, 900}, {0, 0, 900}}, Top: []geometry.Point3{{0, -100, 1100}, {900, -100, 1100}, {900, 0, 1100}, {0, 0, 1100}}}
			o.Shutter = &geometry.Shutter{Kind: "roller", State: building.Planned, BoxSolid: &box, Assumed: []string{"box_width"}}
		case 2:
			o.Shutter = &geometry.Shutter{Kind: "roller", State: building.Existing}
		}
		if strings.Contains(o.Type, "door") {
			o.Glass = &geometry.DoorGlass{Kind: "part"} // without measures nobody knows how it looks
		}
	}
	for _, y := range g.Systems {
		for i, node := range y.Nodes {
			node.Hidden = i%5 == 4
			if i%5 == 3 {
				node.State = building.Planned
			}
		}
	}
	g.Site.Trenches = append(g.Site.Trenches, &geometry.Trench{SiteItem: geometry.SiteItem{ID: "e-trench"}})
	g.Walls[3].Solids = nil
	g.Rooms[2].Polygon, g.Rooms[2].Floor = nil, nil
	return g
}

// everyHouse is false with the race detector.
var everyHouse = true

// Whatever the geometry has is drawn, named or counted. A new kind of part that a picture forgets fails here.
func TestNothingIsLeftOutWithoutAWord(t *testing.T) {
	list := map[string]*geometry.Geometry{"every kind": everyKind(t), "slope": derived(houses.Slope(t))}
	if everyHouse {
		list["two parts"], list["no height"] = derived(houses.TwoParts(t)), derived(houses.WithoutHeight(t, "terraced-house", "s-attic"))
		for _, name := range []string{"detached-house", "terraced-house", "office"} {
			list[name] = example(t, name)
		}
		dirs, err := filepath.Glob("../../geometry/testdata/*/nosquare.yaml")
		if err != nil || len(dirs) == 0 {
			t.Fatal("no buildings for tests", err)
		}
		for _, x := range dirs {
			list[filepath.Base(filepath.Dir(x))] = derived(houses.Open(t, filepath.Dir(x)))
		}
	}
	for name, g := range list {
		look := func(what What, wanted []string) {
			t.Helper()
			s := parts(t, g, what)
			if s.seen.More > 0 {
				t.Errorf("%s %+v: the lists are full, so nobody can tell what is missing", name, what)
				return
			}
			for id := range s.told {
				if !s.drawn[id] && !slices.Contains(ids(s.seen.NotDrawn), id) {
					t.Errorf("%s %+v: %s counts as drawn and is not in the picture", name, what, id)
				}
			}
			for _, id := range wanted {
				if !s.drawn[id] && !s.left[id] && !slices.Contains(ids(s.seen.NotDrawn), id) {
					t.Errorf("%s %+v: nothing says that %s is not in the picture", name, what, id)
				}
			}
		}
		look(What{}, everything3D(g, func(string, []string) bool { return true }))
		for _, x := range g.Storeys {
			look(What{Storey: x.ID}, everything3D(g, func(storey string, more []string) bool { return storey == x.ID || slices.Contains(more, x.ID) }))
		}
		for i, r := range g.Rooms {
			if i > 12 || len(r.Polygon) == 0 {
				continue
			}
			for _, from := range []string{"", "above"} {
				var wanted []string
				for _, e := range g.Elements {
					if e.Room != nil && *e.Room == r.ID && e.State != building.Removed {
						wanted = append(wanted, e.ID)
					}
				}
				for _, o := range g.Openings {
					if slices.ContainsFunc(o.Rooms[:], func(x *string) bool { return x != nil && *x == r.ID }) && o.State != building.Removed {
						wanted = append(wanted, o.ID)
					}
				}
				for _, y := range g.Systems {
					for _, n := range y.Nodes {
						if n.Room == r.ID && n.Ground == nil && n.State != building.Removed {
							wanted = append(wanted, n.ID)
						}
					}
				}
				look(What{Room: r.ID, From: from}, append(wanted, r.ID))
			}
		}
	}
}

func derived(h *houses.House) *geometry.Geometry {
	_, r := h.Derive()
	return r.Geometry
}

// everything3D are the ids of a storey, or of the house with all that belongs to none. Points, axes, the edge of the plot,
// crossings and holes in slabs are no things of their own, and found lines are counted by who asks for the picture.
func everything3D(g *geometry.Geometry, in func(storey string, more []string) bool) (result []string) {
	house := in("", nil)
	add := func(id string, state building.State, yes bool) {
		if yes && state != building.Removed {
			result = append(result, id)
		}
	}
	for _, x := range g.Rooms {
		add(x.ID, x.State, in(x.Storey, nil))
	}
	for _, x := range g.Walls {
		add(x.ID, x.State, in(x.Storey, nil))
	}
	for _, x := range g.Openings {
		add(x.ID, x.State, in(x.Storey, x.Storeys))
	}
	for _, x := range g.Stairs {
		add(x.ID, x.State, in(x.From, nil))
	}
	for _, x := range g.Elements {
		add(x.ID, x.State, in(x.Storey, x.Storeys) && (house || x.On == nil))
	}
	for _, y := range g.Systems {
		for _, x := range y.Nodes {
			add(x.ID, x.State, in(x.Storey, nil))
		}
		for _, x := range y.Segments {
			add(x.ID, x.State, house || in("-", x.Storeys) && !rainwater(x))
		}
	}
	for _, x := range g.Roofs {
		add(x.ID, x.State, house)
	}
	for _, x := range g.Solar {
		add(x.ID, x.State, house)
	}
	for _, x := range g.Around {
		add(x.ID, x.State, house)
	}
	if g.Site != nil && house {
		for _, x := range g.Site.Areas {
			add(x.ID, x.State, true)
		}
		for _, x := range g.Site.Barriers {
			add(x.ID, x.State, true)
		}
		for _, x := range g.Site.Objects {
			add(x.ID, x.State, true)
		}
		for _, x := range g.Site.Trenches {
			add(x.ID, x.State, true)
		}
		for _, x := range g.Site.Banks {
			add(x.ID, x.State, true)
		}
		for _, x := range g.Site.Unplaced {
			add(x.ID, x.State, true)
		}
	}
	return result
}

// Built in is part of the house: it is dashed when its place is not known, and see-through when it is only planned.
func TestBuiltInIsNoFurniture(t *testing.T) {
	g := everyKind(t)
	bench := g.Elements[slices.IndexFunc(g.Elements, func(e *geometry.Element) bool { return e.ID == "e-built-in" })]
	bench.Provenance, bench.SizeProvenance, bench.Assumed = observation.Survey, observation.Survey, nil
	// only the bench, so that nothing else is dashed or planned
	drawn := func() *scene {
		s := parts(t, g, What{Room: "r-kitchen"})
		s.looks = map[string]int{}
		s.element(bench)
		return s
	}
	s := drawn()
	if !slices.Contains(ids(s.seen.Rough), "e-built-in") {
		t.Errorf("a place that is not known is no estimate: %+v", s.seen.Rough)
	}
	for name := range s.looks {
		if !strings.Contains(name, " dashed") {
			t.Errorf("%s: the edges are closed although nobody knows the place", name)
		}
	}
	bench.State = building.Planned
	s = drawn()
	if len(s.looks) == 0 {
		t.Error("the bench is not drawn")
	}
	for name := range s.looks {
		if !strings.Contains(name, " planned") {
			t.Errorf("%s: planned and built in, and drawn like what is there", name)
		}
	}
}

func TestShuttersAndEavesAreTold(t *testing.T) {
	s := parts(t, everyKind(t), What{Storey: "s-ground"})
	words := strings.Join(s.seen.Remarks, " ")
	for _, want := range []string{"only their boxes", "have shutters, which the picture does not show", "These doors have glass"} {
		if !strings.Contains(words, want) {
			t.Errorf("%q is missing in %s", want, words)
		}
	}
	if _, ok := s.looks["shutter dashed planned"]; !ok {
		t.Errorf("the box of the shutter is not drawn: %v", s.looks)
	}
	if !slices.ContainsFunc(s.seen.Planned, func(x Thing) bool { return x.Why == "only its shutter is planned" }) {
		t.Errorf("the shutter is not named as planned: %v", s.seen.Planned)
	}
	roof := parts(t, example(t, "detached-house"), What{})
	if !slices.ContainsFunc(roof.seen.Rough, func(x Thing) bool { return x.ID == "e-roof" && strings.Contains(x.Why, "eaves") }) {
		t.Errorf("the assumed cut of the eaves is not told: %v", roof.seen.Rough)
	}
}

// A drawing that worked for too long says the same as one that has too much in it.
func TestTooLongIsTooMuch(t *testing.T) {
	ctx, stop := context.WithCancelCause(t.Context())
	stop(picture.ErrTooMuch)
	if _, _, err := Picture(ctx, example(t, "detached-house"), What{Room: "r-kitchen"}, "en"); fault.CodeOf(err) != fault.Limit || !strings.Contains(err.Error(), "in this room for a picture") {
		t.Error(err)
	}
	gone, end := context.WithCancel(t.Context())
	end()
	if _, _, err := Picture(gone, example(t, "detached-house"), What{Room: "r-kitchen"}, "en"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

// As in the 3D view: a beam has the colour of its own kind of wood.
func TestTimbersHaveTheColourOfTheirWood(t *testing.T) {
	g := own(t, "detached-house")
	dark, beam := "#123456", &geometry.Element{Type: "core:beam", Props: map[string]any{"core.material": "test:oak"}}
	g.Materials = map[string]registry.MaterialDescription{"test:oak": {Category: "wood", Color: &dark, Registered: true}, "test:steel": {Category: "metal", Color: &dark, Registered: true}}
	if got := ofElement(g, beam); got != dark {
		t.Error(got)
	}
	if beam.Props["core.material"] = "test:steel"; ofElement(g, beam) != "metal" {
		t.Error(ofElement(g, beam))
	}
}

// The picture of the house sends people to that of the storey for what is planned inside, so that one has to name it.
func TestAPlannedBeamIsNamed(t *testing.T) {
	g := everyKind(t)
	for _, e := range g.Elements {
		if e.ID == "e-beam" {
			e.State = building.Planned
		}
	}
	for _, what := range []What{{}, {Storey: "s-ground"}, {Room: "r-kitchen", From: "above"}} {
		if s := parts(t, g, what); !slices.Contains(ids(s.seen.NotDrawn), "e-beam") {
			t.Errorf("%+v: %v", what, s.seen.NotDrawn)
		}
	}
}

// Nobody has to measure what the program could not compute.
func TestWhatCouldNotBeComputedIsNotCalledUnmeasured(t *testing.T) {
	b, r := houses.Fresh(t, houses.Example(t, "detached-house"))
	g := r.Geometry
	at := slices.IndexFunc(g.Openings, func(o *geometry.Opening) bool { return o.Storey == "s-ground" })
	id := g.Openings[at].ID
	g.Openings = slices.Delete(g.Openings, at, at+1)
	g.Broken = []*geometry.Broken{{ID: id, Rule: geometry.NotComputed}}
	s := parts(t, g, What{Storey: "s-ground", Model: b})
	if !slices.ContainsFunc(s.seen.NotDrawn, func(x Thing) bool { return x.ID == id && strings.Contains(x.Why, "could not compute") }) {
		t.Errorf("%s: %+v", id, s.seen.NotDrawn)
	}
}

func TestASurfacePlannedOverAnotherOne(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", old, old+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`)
	_, r := h.Derive()
	lost := func(seen *Seen) string {
		for _, x := range seen.NotDrawn {
			if x.ID == "e-drive" {
				return x.Why
			}
		}
		return ""
	}
	_, seen := draw(t, r.Geometry, What{})
	if why := lost(seen); !strings.Contains(why, "on top") {
		t.Errorf("the old one is covered, not unmeasured: %q", why)
	}
	if _, seen = draw(t, r.Geometry, What{Without: true}); lost(seen) != "" {
		t.Error("without the plan the old one is there")
	}
	reach := func(what What) float64 {
		s := newScene(r.Geometry, what, "en")
		s.corners = [2]plane.P3{{0, 0, 0}, {5200, 10800, 3000}}
		s.site()
		return s.corners[0][1]
	}
	if with, without := reach(What{From: above}), reach(What{From: above, Without: true}); with > -6900 || without != 0 {
		t.Errorf("the picture reaches to %v with the plan and to %v without it", with, without)
	}
}

// The colours that somebody has said for a roof are in the picture, and the words say what else there is to see in 3D.
func TestARoofHasItsColours(t *testing.T) {
	tokensOf := func(change func(*geometry.Roof)) []string {
		g := own(t, "detached-house")
		roof := houses.By(t, g.Roofs, func(x *geometry.Roof) string { return x.ID }, "e-roof")
		change(roof)
		s := parts(t, g, What{})
		if !strings.Contains(strings.Join(s.seen.Remarks, " "), "only the colours of a roof") {
			t.Errorf("no word about what is not drawn: %v", s.seen.Remarks)
		}
		alone := newScene(g, What{}, "en")
		alone.roof(roof)
		var found []string
		for name := range alone.looks {
			found = append(found, name)
		}
		slices.Sort(found)
		return found
	}
	white := building.Trim{Front: building.TrimWood, Below: building.BelowLevel, Color: "white"}
	for name, c := range map[string]struct {
		change func(*geometry.Roof)
		want   []string
	}{
		"nothing said":        {func(*geometry.Roof) {}, []string{"roof"}},
		"anthracite":          {func(r *geometry.Roof) { r.CoveringColor = "anthracite" }, []string{"roof_anthracite"}},
		"a colour of its own": {func(r *geometry.Roof) { r.CoveringColor = "#336699" }, []string{"#336699"}},
		"white boards":        {func(r *geometry.Roof) { r.CoveringColor, r.Trim = "red", &white }, []string{"roof_red", "roof_white"}},
		"rafters in sight":    {func(r *geometry.Roof) { r.Trim = &building.Trim{Front: building.TrimNone, Below: building.BelowOpen} }, []string{"light_wood", "roof", "trim_wood"}},
		"one edge of metal": {func(r *geometry.Roof) {
			r.Planes[0].Trims = []geometry.SideTrim{{Side: 0, Trim: building.Trim{Front: building.TrimMetal}}}
		}, []string{"roof", "trim_metal"}},
		"what is no colour": {func(r *geometry.Roof) {
			r.CoveringColor, r.Trim = "#12345z", &building.Trim{Front: building.TrimWood, Color: "url(x)"}
		}, []string{"roof", "trim_wood"}},
		"a colour of tokens": {func(r *geometry.Roof) { r.CoveringColor = "solar" }, []string{"roof"}},
	} {
		if got := tokensOf(c.change); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
