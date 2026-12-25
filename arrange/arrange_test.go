package arrange_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/arrange"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
)

func decoded(t *testing.T, data []byte, err error) image.Image {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// Every room of the examples can be looked at, crooked ones and those with stairs, chimneys and slopes too, and twice
// the same room is twice the same picture.
func TestEveryRoomOfTheExamples(t *testing.T) {
	for _, name := range []string{"detached-house", "terraced-house", "office"} {
		b, r := houses.Example(t, name).Derive()
		found, err := check.Run(t.Context(), b, r, r.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		pieces := 0
		for i, room := range r.Geometry.Rooms {
			if name == "office" && i%25 != 0 {
				continue
			}
			x, err := arrange.Of(b, r.Geometry, room.ID, nil, found, "de")
			if err != nil {
				if len(room.Polygon) > 2 {
					t.Errorf("%s: %v", room.ID, err)
				}
				continue
			}
			pieces += len(x.Pieces)
			start := time.Now()
			x.Facts()
			view, err := x.View("")
			decoded(t, view, err)
			plan, err := x.Plan()
			if size := decoded(t, plan, err).Bounds(); size.Dx() != 960 || size.Dy() != 720 {
				t.Errorf("%s: %v", room.ID, size)
			}
			if took := time.Since(start); len(view)+len(plan) > 400<<10 || took > 20*time.Second {
				t.Errorf("%s: %d and %d bytes in %s", room.ID, len(view), len(plan), took)
			}
			if again, _ := x.View(""); !bytes.Equal(again, view) {
				t.Errorf("%s: another picture of the same room", room.ID)
			}
		}
		t.Log(name, pieces, "pieces")
	}
}

// furnished is a room of an example with a piece in it.
func furnished(t *testing.T) (*building.Building, *geometry.Geometry, *arrange.Room) {
	t.Helper()
	b, r := houses.Example(t, "detached-house").Derive()
	for _, room := range r.Geometry.Rooms {
		if x, err := arrange.Of(b, r.Geometry, room.ID, map[string]string{room.Points[0]: "1"}, nil, "en"); err == nil && len(x.Pieces) > 0 {
			return b, r.Geometry, x
		}
	}
	t.Fatal("no room with furniture")
	return nil, nil, nil
}

// Names are texts of strangers. They cannot make a picture large or slow, and nothing invisible gets in.
func TestNamesInAPicture(t *testing.T) {
	_, _, x := furnished(t)
	plain, err := x.Plan()
	decoded(t, plain, err)
	for _, name := range []string{strings.Repeat("W", 1<<20), "\u202e\u200b\U000e0041", "a\x00\n\t\x1b[31m", "寝台 مرحبا", "<svg onload=alert(1)>", strings.Repeat("\u0301", 1000)} {
		x.Name, x.Pieces[0].Name = name, name
		start := time.Now()
		view, err := x.View("")
		decoded(t, view, err)
		plan, err := x.Plan()
		decoded(t, plan, err)
		if len(view)+len(plan) > 400<<10 || time.Since(start) > 20*time.Second {
			t.Errorf("%.20q: %d bytes in %s", name, len(view)+len(plan), time.Since(start))
		}
	}
	x.Name, x.Pieces[0].Name = "Room", "Bed"
	want, _ := x.Plan()
	x.Name, x.Pieces[0].Name = "Ro\u200bom", "B\u202eed"
	if got, _ := x.Plan(); !bytes.Equal(got, want) {
		t.Error("characters that nobody sees change the picture")
	}
}

func TestCornerThatThereIsNot(t *testing.T) {
	_, _, x := furnished(t)
	var problem *fault.Error
	if _, err := x.View("99"); !errors.As(err, &problem) || problem.Code != fault.Usage {
		t.Error(err)
	}
	one, err := x.View("1")
	decoded(t, one, err)
}

// A size that nobody knows is missing in the answer, not zero and not the usual one.
func TestSizesNobodyKnows(t *testing.T) {
	_, _, x := furnished(t)
	for _, p := range x.Pieces {
		for param, value := range map[string]float64{"width": p.Width, "depth": p.Depth, "height": p.Height} {
			if (p.Sizes[param] == "unknown") != (value == 0) {
				t.Errorf("%s: %s is %v and %v", p.ID, param, value, p.Sizes[param])
			}
		}
		if keys := slices.Sorted(maps.Keys(p.Sizes)); !slices.Equal(keys, []string{"depth", "height", "width"}) {
			t.Error(keys)
		}
	}
}

// Walls of a room whose height nobody knows end somewhere, and the picture says so.
func TestARoomWithoutAHeight(t *testing.T) {
	_, _, x := furnished(t)
	before, err := x.View("")
	decoded(t, before, err)
	x.Height = 0
	after, err := x.View("")
	decoded(t, after, err)
	if _, unknown := x.Facts(); bytes.Equal(before, after) || !slices.Contains(unknown, "The height of the room is not known.") {
		t.Error(unknown)
	}
}
