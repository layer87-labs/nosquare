package planning_test

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/planning"
)

func sunOf(t *testing.T, files map[string][]byte) *planning.Sunshine {
	t.Helper()
	b, g := derive(t, files)
	s, err := planning.Sun(t.Context(), b, g.Geometry, "en")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWithoutNorthOrLatitudeNothingIsSaidAboutTheSun(t *testing.T) {
	b, g := derive(t, house(t))
	g.Geometry.Building.North, g.Geometry.Building.Latitude = nil, nil
	s, err := planning.Sun(t.Context(), b, g.Geometry, "en")
	if err != nil || !slices.Equal(s.Missing, []string{"latitude", "north"}) || len(s.Fields) != 0 {
		t.Errorf("%v %+v", err, s)
	}
}

func TestNorthFromACompass(t *testing.T) {
	t.Parallel()
	files := house(t)
	_, g := derive(t, files)
	sides := planning.Sides(g.Geometry, "en")
	if len(sides) != 4 || sides[0].Letter != "A" || sides[0].Length < 7000 {
		t.Fatalf("%+v", sides)
	}
	// whoever stands with the back to side A and reads 180 looks south: north lies behind the wall
	files, _ = apply(t, files, planning.Request{Sky: &planning.Sky{Latitude: ptr(48.137), Facing: &planning.Facing{Side: "a", Degrees: 180}, Estimated: true}})
	_, g = derive(t, files)
	if got := planning.Sides(g.Geometry, "en")[0].Facing; got != "faces south" {
		t.Errorf("side A %s", got)
	}
	if v := g.Geometry.Building.Latitude; v == nil || *v.Value != 48.1 {
		t.Errorf("latitude %+v", v)
	}
	if s := sunOf(t, files); !s.NorthAssumed || len(s.Fields) != 1 || s.Note == "" {
		t.Errorf("%+v", s)
	}
	// measured later, it is no estimate any more
	files, _ = apply(t, files, planning.Request{Sky: &planning.Sky{Facing: &planning.Facing{Side: "A", Degrees: 200}}})
	if s := sunOf(t, files); s.NorthAssumed {
		t.Error("still an estimate")
	}
	for _, bad := range []planning.Sky{{}, {Latitude: ptr(50), Estimated: true}, {North: ptr(1), Facing: &planning.Facing{Side: "A", Degrees: 10}}, {Latitude: ptr(80)}, {Latitude: ptr(math.NaN())}, {Facing: &planning.Facing{Side: "Z", Degrees: 10}}, {Facing: &planning.Facing{Side: "A", Degrees: 400}}} {
		refused(t, files, planning.Request{Sky: &bad})
	}
}

// A building that touches the house, sticks out to the front and is higher takes the sun from the panels beside it.
func TestABuildingNextDoorTakesTheSun(t *testing.T) {
	t.Parallel()
	files := house(t)
	files, _ = apply(t, files, planning.Request{Discard: true})
	delete(files, "model/elements/around.yaml")                                                         // begin without the one of the example
	files, _ = apply(t, files, planning.Request{Sky: &planning.Sky{Latitude: ptr(51), North: ptr(90)}}) // y points north
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{Roof: "e-roof", Plane: "south", Width: ptr(1134), Length: ptr(1762)}})
	open := sunOf(t, files).Fields[0]
	if open.Lost > 0.03 || len(open.Shaded) != 0 {
		t.Fatalf("something shades the open roof: %+v", open)
	}
	_, g := derive(t, files)
	var east planning.Side
	for _, s := range planning.Sides(g.Geometry, "en") {
		if s.Facing == "faces east" {
			east = s
		}
	}
	files, done := apply(t, files, planning.Request{Shade: &planning.Shade{Name: "House next door", Height: ptr(14_000), Eaves: ptr(12_000),
		Beside: &planning.Beside{Side: east.Letter, Start: -4000, Width: 12_000, Depth: 8000}}})
	b, g := derive(t, files)
	i := slices.IndexFunc(g.Geometry.Around, func(x *geometry.Around) bool { return x.ID == done.Created[0] })
	if i < 0 || len(g.Geometry.Around[i].Solids) != 2 || g.Geometry.Around[i].Size != [3]float64{8000, 12000, 14000} {
		t.Fatalf("%+v", g.Geometry.Around)
	}
	low := math.Inf(1)
	for _, s := range g.Geometry.Around[i].Solids {
		for _, p := range s.Bottom {
			low = min(low, p[1])
		}
	}
	if math.Abs(low-(east.From[1]-4000)) > 1 {
		t.Errorf("it begins at %.0f, the house at %.0f", low, east.From[1])
	}
	near := sunOf(t, files).Fields[0]
	if near.Lost < 0.1 || len(near.Shaded) == 0 || near.Good == 0 || near.Good+len(near.Shaded) != len(g.Geometry.Solar[0].Panels) {
		t.Fatalf("lost %v, %d good, %d shaded", near.Lost, near.Good, len(near.Shaded))
	}
	for _, x := range near.Shaded { // those beside it, not those on the other end
		if x.Column < 4 {
			t.Errorf("panel %d/%d far from it loses %v", x.Row, x.Column, x.Lost)
		}
	}
	// it is in the east: in March the shade is there in the morning and gone in the afternoon
	march := near.Seasons[1].Hours
	if first, last := march[0], march[len(march)-1]; first.Lost < 0.3 || last.Lost != 0 {
		t.Errorf("first %+v, last %+v", first, last)
	}
	// it is part of nothing
	if slices.ContainsFunc(g.Geometry.Elements, func(e *geometry.Element) bool { return e.ID == done.Created[0] }) || slices.Contains(planning.Planned(b), done.Created[0]) {
		t.Error("the building next door counts as something of the house")
	}
	files, _ = apply(t, files, planning.Request{Remove: done.Created})
	if again := sunOf(t, files).Fields[0]; again.Lost != open.Lost {
		t.Errorf("still %v", again.Lost)
	}
	if _, there := files["model/elements/around.yaml"]; there {
		t.Error("an empty file is left")
	}
}

func TestATreeNextDoorAndWhatIsRefused(t *testing.T) {
	t.Parallel()
	files := house(t)
	tree := planning.Shade{Crown: 8000, Height: ptr(15_000), Beside: &planning.Beside{Side: "A", Start: 5000, Distance: 6000}}
	planted, done := apply(t, files, planning.Request{Shade: &tree})
	b, _ := derive(t, planted)
	if e := b.Element(done.Created[0]); e.Type != geometry.TreeType || e.Shade.At == nil || e.State != "" && e.State != building.Existing {
		t.Errorf("%+v", e)
	}
	tree.ID, tree.Height = done.Created[0], ptr(9000)
	planted, again := apply(t, planted, planning.Request{Shade: &tree})
	if b, _ = derive(t, planted); again.Created[0] != done.Created[0] || b.Element(done.Created[0]).Shade.Height != 9000 {
		t.Error("the tree was not replaced")
	}
	square := [][2]float64{{0, 20000}, {5000, 20000}, {5000, 25000}, {0, 25000}}
	for what, s := range map[string]planning.Shade{
		"height 0":        {Outline: square, Height: ptr(0)},
		"nothing":         {Height: ptr(5000)},
		"no height":       {Outline: square},
		"not a number":    {Outline: square, Height: ptr(math.NaN())},
		"eaves too high":  {Outline: square, Height: ptr(5000), Eaves: ptr(6000)},
		"three corners":   {Outline: square[:3], Height: ptr(5000), Eaves: ptr(3000)},
		"crossing":        {Outline: [][2]float64{square[0], square[2], square[1], square[3]}, Height: ptr(5000)},
		"far away":        {Outline: [][2]float64{{0, 0}, {1, 0}, {0, 1e9}}, Height: ptr(5000)},
		"no width":        {Height: ptr(5000), Beside: &planning.Beside{Side: "A", Width: 0, Depth: 10}},
		"no such side":    {Height: ptr(5000), Beside: &planning.Beside{Side: "Q", Width: 10, Depth: 10}},
		"a tree and both": {Height: ptr(5000), Crown: 100, Outline: square},
		"both places":     {Outline: square, Height: ptr(5000), Beside: &planning.Beside{Side: "A", Width: 10, Depth: 10}},
		"a tree's eaves":  {Height: ptr(5000), Crown: 4000, Eaves: ptr(3000), Beside: &planning.Beside{Side: "A"}},
		"a tree's width":  {Height: ptr(5000), Crown: 4000, Beside: &planning.Beside{Side: "A", Width: 10}},
		"a flat ridge":    {Outline: square, Height: ptr(5000), Away: true},
		"unknown":         {ID: "e-roof", Height: ptr(5000), Outline: square},
	} {
		if err := refused(t, files, planning.Request{Shade: &s}); err == nil {
			t.Error(what, "was taken")
		}
	}
}

// Something next door without a shape must not look as if it cast no shade.
func TestWhatHasNoShapeIsNamedBesideTheResult(t *testing.T) {
	files := house(t)
	files["model/elements/around.yaml"] = []byte(`elements:
  - {id: "e-knot", name: "Barn", type: "core:neighbour", shade: {outline: [[-5000, 0], [-9000, 4000], [-5000, 4000], [-9000, 0]], height: 9000}}
`)
	s := sunOf(t, files)
	if !slices.Equal(s.Uncounted, []string{"Barn"}) || len(s.Fields) != 1 {
		t.Errorf("%+v", s)
	}
}

// What a change does not name stays, and what is given empty goes. A change of the height alone took the name, and made a
// flat roof of a pitched one.
func TestChangeOneThingNextDoor(t *testing.T) {
	t.Parallel()
	files := house(t)
	files, done := apply(t, files, planning.Request{Shade: &planning.Shade{Name: "Barn", Height: ptr(9000), Eaves: ptr(5000), Away: true,
		Beside: &planning.Beside{Side: "A", Start: 1000, Distance: 6000, Width: 8000, Depth: 5000}}})
	house := done.Created[0]
	files, done = apply(t, files, planning.Request{Shade: &planning.Shade{Name: "Lime", Height: ptr(9000), Crown: 4000, Beside: &planning.Beside{Side: "A", Start: 1000, Distance: 6000}}})
	tree := done.Created[0]
	change := func(text string) building.Element {
		t.Helper()
		var r planning.Request
		if err := json.Unmarshal([]byte(`{"shade":`+text+`}`), &r); err != nil {
			t.Fatal(err)
		}
		again, err := json.Marshal(r) // as a tool passes it on
		if err != nil {
			t.Fatal(err)
		}
		r = planning.Request{}
		if err := json.Unmarshal(again, &r); err != nil {
			t.Fatal(err)
		}
		out, _ := apply(t, files, r)
		b, _ := derive(t, out)
		return *b.Element(r.Shade.ID)
	}
	b, _ := derive(t, files)
	was, lime := b.Element(house), b.Element(tree)
	name := func(x building.Element) string { return cmp.Or(value(&x), "none") }
	if x := change(`{"id":"` + house + `","height":9500}`); name(x) != "Barn" || x.Shade.Height != 9500 || *x.Shade.Eaves != 5000 || x.Shade.Ridge != "second" || !slices.Equal(x.Shade.Outline, was.Shade.Outline) {
		t.Errorf("only the height: %s %+v", name(x), x.Shade)
	}
	if x := change(`{"id":"` + house + `","name":"Shed"}`); name(x) != "Shed" || x.Shade.Height != 9000 || *x.Shade.Eaves != 5000 {
		t.Errorf("only the name: %s %+v", name(x), x.Shade)
	}
	if x := change(`{"id":"` + house + `","beside":{"side":"A","start":1000,"distance":7000}}`); name(x) != "Barn" || slices.Equal(x.Shade.Outline, was.Shade.Outline) || x.Shade.Ridge != "second" ||
		math.Hypot(x.Shade.Outline[0][0]-x.Shade.Outline[1][0], x.Shade.Outline[0][1]-x.Shade.Outline[1][1]) != 8000 {
		t.Errorf("only the distance: %s %+v", name(x), x.Shade)
	}
	if x := change(`{"id":"` + house + `","name":"","eaves":null}`); name(x) != "none" || x.Shade.Eaves != nil || x.Shade.Ridge != "" {
		t.Errorf("emptied: %s %+v", name(x), x.Shade)
	}
	if x := change(`{"id":"` + house + `","clear":["away"]}`); name(x) != "Barn" || x.Shade.Ridge != "first" {
		t.Errorf("the ridge along the side: %s %+v", name(x), x.Shade)
	}
	if x := change(`{"id":"` + tree + `","height":11000}`); name(x) != "Lime" || x.Shade.Crown != 4000 || x.Shade.At == nil || *x.Shade.At != *lime.Shade.At {
		t.Errorf("only the height of a tree: %s %+v", name(x), x.Shade)
	}
	refused(t, files, planning.Request{Shade: &planning.Shade{ID: house, Clear: []string{"height"}}})
	refused(t, files, planning.Request{Shade: &planning.Shade{ID: house, Height: ptr(0)}}) // it is no way to leave it out
}
