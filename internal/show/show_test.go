package show

import (
	"bytes"
	"image/png"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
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
		if _, frames := light["solar_frame"]; !frames && strings.HasPrefix(name, "solar") {
			continue // the 3D view gets the panels in a frame on its own; from then on these count too
		}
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
	for _, w := range g.Walls {
		if w.Storey == "s-ground" && !named(s.seen.Rough, w.ID) && s.seen.More == 0 {
			t.Errorf("%s is not named as an estimate", w.ID)
		}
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
