package planning_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/planning"
)

func lay(side string, width, length, gap float64) planning.Request {
	return planning.Request{Panels: &planning.Panels{Roof: "e-roof", Plane: side, Width: ptr(width), Length: ptr(length), Gap: ptr(gap)}}
}

// The file of e-solar-1 comes after the usual file for planned panels, and fields are laid in the order of the files.
func TestANewFieldTakesNoRoomFromAnOlderOne(t *testing.T) {
	files := house(t)
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: south, TakeAway: [][2]int{{1, 1}, {2, 1}, {3, 1}, {3, 2}, {3, 3}}}})
	before := placesOf(t, files, south)
	for range 2 {
		more, done := apply(t, files, lay("south", 400, 600, 20))
		if now := placesOf(t, more, south); !slices.Equal(now, before) {
			t.Fatalf("%d panels, before %d", len(now), len(before))
		}
		if field(t, more, done.Created[0]).Kilowatts != nil || done.Created[0] == south {
			t.Errorf("%+v", done)
		}
		files = more
	}
}

// A field that goes to another side is the newcomer there.
func TestAFieldThatChangesTheSideComesLast(t *testing.T) {
	files, done := apply(t, house(t), lay("north", 1000, 1700, 20))
	id, before := done.Created[0], placesOf(t, files, south)
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: id, Name: "Second row", Plane: "south"}})
	if now := placesOf(t, files, south); !slices.Equal(now, before) {
		t.Errorf("%d panels, before %d", len(now), len(before))
	}
	if f := field(t, files, id); f.Plane != "south" || f.Name != "Second row" || f.Width != 1000 {
		t.Errorf("%+v", f)
	}
	b, _ := derive(t, files)
	n := 0
	for _, x := range b.Elements {
		if x.ID == id {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%s is there %d times", id, n)
	}
}

// A field without room must not fill up because a panel of another one was moved, but can be laid again.
func TestAFieldWithoutRoomStaysEmptyAfterAMove(t *testing.T) {
	files, done := apply(t, house(t), lay("south", 300, 400, 20))
	id := done.Created[0]
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: id, Edge: ptr(5000)}})
	if f := field(t, files, id); f.Count != 0 {
		t.Fatalf("%+v", f)
	}
	files, _ = apply(t, files, move(0, 30, [2]int{3, 9}))
	b, _ := derive(t, files)
	if p := b.Element(id).Panels; p.Places == nil || len(p.Places) != 0 {
		t.Errorf("places: %v", p.Places)
	}
	if f := field(t, files, id); f.Count != 0 || !f.Fixed || f.Beyond || len(f.On) != 0 {
		t.Errorf("%+v", f)
	}
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: south, Straight: true}})
	b, _ = derive(t, files)
	if b.Element(id).Panels.Places != nil || b.Element(south).Panels.Places != nil {
		t.Error("still fixed")
	}
}

// Changing an older field can take room from a newer one. That is said.
func TestAChangeSaysWhichFieldLosesPanels(t *testing.T) {
	files, a, other := two(t, 20, 20)
	b, g := derive(t, files)
	after, done, err := planning.Apply(b, g.Geometry, files, planning.Request{Panels: &planning.Panels{ID: a, PutBack: [][2]int{{3, 9}, {2, 9}, {1, 9}}}}, "2026-12-24")
	if err != nil {
		t.Fatal(err)
	}
	_, h := derive(t, after)
	lines := planning.Fewer(b, g.Geometry, h.Geometry, done.Created, "en")
	if len(lines) != 1 || !strings.Contains(lines[0], other) || !strings.Contains(lines[0], "panels instead of 27") {
		t.Errorf("%q", lines)
	}
	if lines := planning.Fewer(b, h.Geometry, g.Geometry, nil, "en"); len(lines) != 1 || !strings.Contains(lines[0], a) {
		t.Errorf("the other way round: %q", lines)
	}
}
