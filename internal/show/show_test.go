package show

import (
	"bytes"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/observation"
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
		if g.Types[e.Type].Group == "furniture" && e.Storey == "s-ground" {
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
