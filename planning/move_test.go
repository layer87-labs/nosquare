package planning_test

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/planning"
)

const south = "e-solar-1" // of the detached house

// placesOf are the centres of the panels as derived.
func placesOf(t *testing.T, files map[string][]byte, id string) [][2]float64 {
	t.Helper()
	_, g := derive(t, files)
	i := slices.IndexFunc(g.Geometry.Solar, func(f *geometry.SolarField) bool { return f.ID == id })
	if i < 0 {
		t.Fatalf("%s is not there", id)
	}
	x := planeOf(t, g.Geometry, g.Geometry.Solar[i])
	var result [][2]float64
	for _, p := range g.Geometry.Solar[i].Panels {
		result = append(result, x.Place(p))
	}
	return result
}

func planeOf(t *testing.T, g *geometry.Geometry, f *geometry.SolarField) *geometry.RoofPlane {
	t.Helper()
	for i := range g.Roofs {
		for j := range g.Roofs[i].Planes {
			if g.Roofs[i].ID == f.Roof && g.Roofs[i].Planes[j].ID == f.Plane {
				return &g.Roofs[i].Planes[j]
			}
		}
	}
	t.Fatal("no such side of the roof")
	return nil
}

func move(right, up float64, panels ...[2]int) planning.Request {
	return planning.Request{Panels: &planning.Panels{ID: south, Move: &planning.Move{Panels: panels, Right: right, Up: up}}}
}

func TestMoveAPanelAndTheOthersStay(t *testing.T) {
	files := house(t)
	before := placesOf(t, files, south)
	f := field(t, files, south)
	last := f.Rows[len(f.Rows)-1]
	at := [2]int{last.Row, last.Columns[len(last.Columns)-1]}
	below := [2]int{f.Rows[0].Row, f.Rows[0].Columns[len(f.Rows[0].Columns)-1]}
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: south, TakeAway: [][2]int{below}}})
	start := placesOf(t, files, south)
	files, _ = apply(t, files, move(0, 40, at))
	after := placesOf(t, files, south)
	if len(after) != len(before)-1 {
		t.Fatalf("%d panels, before %d", len(after), len(before))
	}
	moved := 0
	for _, p := range start {
		if !slices.ContainsFunc(after, func(q [2]float64) bool { return math.Hypot(p[0]-q[0], p[1]-q[1]) < 0.2 }) {
			moved++
		}
	}
	if moved != 1 {
		t.Errorf("%d panels have another place", moved)
	}
	g := field(t, files, south)
	if !g.Fixed || g.Beyond || len(g.On) != 0 || len(g.Without) != 1 || *g.Power != *f.Power {
		t.Errorf("%+v", g)
	}
	// the power is no layout, so nothing falls back
	files, _ = apply(t, files, planning.Request{Panels: &planning.Panels{ID: south, Power: ptr(455)}})
	if !slices.Equal(placesOf(t, files, south), after) {
		t.Error("another power moved panels")
	}
	put, _ := apply(t, files, planning.Request{Panels: &planning.Panels{ID: south, PutBack: g.Without}})
	if h := field(t, put, south); h.Count != f.Count || !h.Fixed {
		t.Errorf("put back: %+v", h)
	}
	built, _ := apply(t, files, planning.Request{Built: []string{south}})
	if !slices.Equal(placesOf(t, built, south), after) {
		t.Error("built elsewhere than planned")
	}
	straight, _ := apply(t, put, planning.Request{Panels: &planning.Panels{ID: south, Straight: true}})
	if !slices.Equal(placesOf(t, straight, south), before) || field(t, straight, south).Fixed {
		t.Error("not in straight rows again")
	}
	other, _ := apply(t, files, planning.Request{Panels: &planning.Panels{ID: south, Gap: ptr(30)}})
	if field(t, other, south).Fixed {
		t.Error("another gap, but the old places")
	}
}

func TestWhyAPanelCannotGoThere(t *testing.T) {
	files := house(t)
	f := field(t, files, south)
	if len(f.Rows) != 3 || !slices.Contains(f.Rows[0].Columns, 6) || slices.Contains(f.Rows[0].Columns, 7) {
		t.Fatalf("the window is not beside column 6 any more: %+v", f.Rows)
	}
	for what, c := range map[string]struct {
		request planning.Request
		want    string
	}{
		"nowhere": {move(0, 0, [2]int{1, 1}), "between 1 mm"},
		"nan":     {move(math.NaN(), 0, [2]int{1, 1}), "between 1 mm"},
		"far":     {move(1e9, 0, [2]int{1, 1}), "between 1 mm"},
		"none":    {move(10, 0), "at a time"},
		"unknown": {move(10, 0, [2]int{99, 1}), "no panel in row 99"},
		"edge":    {move(-5000, 0, [2]int{1, 1}), "beyond the edge"},
		"other":   {move(300, 0, [2]int{1, 1}), "on the one in row 1, column 2"},
		"window":  {move(400, 0, [2]int{1, 6}), "something else on the roof (Window south"},
	} {
		err := refused(t, files, c.request)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	var e *fault.Error
	if err := refused(t, files, move(400, 0, [2]int{1, 6})); !errors.As(err, &e) || !strings.Contains(e.In("de").Message, "(Dachfenster Süd)") {
		t.Errorf("%v", err)
	}
	both := move(10, 0, [2]int{1, 1})
	both.Panels.TakeAway = [][2]int{{1, 2}}
	refused(t, files, both)
	both = move(10, 0, [2]int{1, 1})
	both.Panels.Gap = ptr(50)
	refused(t, files, both)
}

func TestMoveARowOrOntoAnEmptyPlace(t *testing.T) {
	files := house(t)
	f := field(t, files, south)
	var row [][2]int
	for _, column := range f.Rows[2].Columns {
		row = append(row, [2]int{3, column})
	}
	before := placesOf(t, files, south)
	moved, _ := apply(t, files, move(0, 30, row...))
	n := 0
	for i, p := range placesOf(t, moved, south) {
		if math.Abs(p[1]-before[i][1]-30) < 0.2 && math.Abs(p[0]-before[i][0]) < 0.2 {
			n++
		} else if math.Hypot(p[0]-before[i][0], p[1]-before[i][1]) > 0.2 {
			t.Errorf("%v came to %v", before[i], p)
		}
	}
	if g := field(t, moved, south); n != len(row) || g.Count != f.Count || g.Beyond || len(g.On) != 0 {
		t.Errorf("%d of %d moved, %+v", n, len(row), g)
	}
	// the last of the row into the place of the one that was taken away
	empty, _ := apply(t, files, planning.Request{Panels: &planning.Panels{ID: south, TakeAway: [][2]int{{3, 9}}}})
	step := before[len(before)-1][0] - before[len(before)-2][0]
	taken, _ := apply(t, empty, move(step, 0, [2]int{3, 8}))
	if g := field(t, taken, south); g.Count != f.Count-1 || len(g.Without) != 0 || g.Unmet != 0 {
		t.Errorf("%+v", g)
	}
}

// Moved panels stay when something else changes on the roof later. Then it is said.
func TestSomethingComesWhereMovedPanelsAre(t *testing.T) {
	files, _ := apply(t, house(t), move(0, 30, [2]int{3, 9}))
	places := placesOf(t, files, south)
	shift := func(i int, right float64) map[string][]byte {
		changed, done := maps.Clone(files), false
		for file, data := range changed {
			from, to := fmt.Sprintf("[%v, %v]", places[i][0], places[i][1]), fmt.Sprintf("[%v, %v]", places[i][0]+right, places[i][1])
			if strings.Contains(string(data), "places:") && strings.Contains(string(data), from) {
				changed[file], done = []byte(strings.Replace(string(data), from, to, 1)), true
			}
		}
		if !done {
			t.Fatalf("no place %v", places[i])
		}
		return changed
	}
	if f := field(t, shift(0, -300), south); !f.Beyond || len(f.On) != 0 {
		t.Errorf("beside the edge: %+v", f)
	}
	if f := field(t, shift(5, 600), south); f.Beyond || !slices.Equal(f.On, []string{"Window south"}) {
		t.Errorf("on the window: %+v", f)
	}
}

func TestChangeWhatStandsNextDoor(t *testing.T) {
	files := house(t)
	b, g := derive(t, files)
	list := planning.List(b, g.Geometry, "en")
	i := slices.IndexFunc(list.Around, func(n planning.Next) bool { return n.ID == "e-next-door" })
	if i < 0 || list.Around[i].Beside == nil || list.Around[i].Tree || list.Around[i].Unnamed {
		t.Fatalf("%+v", list.Around)
	}
	next := list.Around[i]
	old := *b.Element(next.ID)
	// only the height, with the place as the page has it: nothing else moves, not by a millimetre
	changed, _ := apply(t, files, planning.Request{Shade: &planning.Shade{ID: next.ID, Name: next.Name, Height: 9000, Beside: next.Beside}})
	c, _ := derive(t, changed)
	now := c.Element(next.ID)
	if now.Shade.Height != 9000 || !slices.Equal(now.Shade.Outline, old.Shade.Outline) || now.Names["de"] != old.Names["de"] {
		t.Errorf("%+v, before %+v", now, old)
	}
	// without a place it stays too
	changed, _ = apply(t, files, planning.Request{Shade: &planning.Shade{ID: next.ID, Name: "Barn", Height: 9000}})
	if c, _ = derive(t, changed); !slices.Equal(c.Element(next.ID).Shade.Outline, old.Shade.Outline) || c.Element(next.ID).Names["de"] == old.Names["de"] {
		t.Errorf("%+v", c.Element(next.ID))
	}
	farther := *next.Beside
	farther.Distance += 2000
	changed, _ = apply(t, files, planning.Request{Shade: &planning.Shade{ID: next.ID, Height: 9000, Beside: &farther}})
	c, g = derive(t, changed)
	if got := planning.List(c, g.Geometry, "en").Around[i].Beside; got == nil || *got != farther {
		t.Errorf("%+v, not %+v", got, farther)
	}
	// a tree, also one that stands past the end of the wall
	for _, start := range []float64{3000, -2500, 30_000} {
		made, done := apply(t, files, planning.Request{Shade: &planning.Shade{Height: 12_000, Crown: 6000, Beside: &planning.Beside{Side: "A", Start: start, Distance: 4000}}})
		c, g = derive(t, made)
		around := planning.List(c, g.Geometry, "en").Around
		tree := around[slices.IndexFunc(around, func(n planning.Next) bool { return n.ID == done.Created[0] })]
		if !tree.Tree || !tree.Unnamed || tree.Crown != 6000 || tree.Beside == nil {
			t.Fatalf("%+v", tree)
		}
		place := *c.Element(tree.ID).Shade.At
		higher, _ := apply(t, made, planning.Request{Shade: &planning.Shade{ID: tree.ID, Height: 15_000, Crown: 7000, Beside: tree.Beside}})
		c, _ = derive(t, higher)
		if x := c.Element(tree.ID); *x.Shade.At != place || x.Shade.Height != 15_000 || x.Shade.Crown != 7000 || value(x) != "" {
			t.Errorf("%+v, it stood at %v", x, place)
		}
		if _, there := higher["model/elements/planned-panels.yaml"]; there {
			t.Error("a second file")
		}
	}
	refused(t, files, planning.Request{Shade: &planning.Shade{ID: "w-living-hall", Height: 9000}})
	refused(t, files, planning.Request{Shade: &planning.Shade{ID: "e-nobody", Height: 9000}})
	refused(t, files, planning.Request{Shade: &planning.Shade{ID: next.ID, Height: 12_000, Crown: 6000}}) // a house is no tree
}

func value(x *building.Element) string {
	if x.Name == nil {
		return ""
	}
	return *x.Name
}

// They stand on a line of their own, in the browser and in the terminal.
func TestNotesAboutTheSunBeginWithACapital(t *testing.T) {
	texts := []string{planning.AssumedNorth, sunOf(t, house(t)).Note}
	for _, missing := range [][]string{{"north"}, {"latitude"}, {"latitude", "north"}} {
		texts = append(texts, planning.MissingText(&planning.Sunshine{Missing: missing}))
	}
	for _, text := range texts {
		for _, s := range []string{text, i18n.T("de", text)} {
			if first, _ := utf8.DecodeRuneInString(s); !unicode.IsUpper(first) {
				t.Errorf("%q", s)
			}
		}
	}
}
