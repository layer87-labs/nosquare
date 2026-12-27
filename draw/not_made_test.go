package draw

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/plane"
)

func said(c *Canvas) string {
	var words []string
	for _, x := range c.Flat() {
		if t, ok := x.(Text); ok {
			words = append(words, t.Value)
		}
	}
	return strings.Join(words, " ")
}

// A defect in one drawing costs this sheet alone. It has its place and its title and says what happened, and all others are
// the same as without the defect.
func TestADefectCostsOneSheet(t *testing.T) {
	g := load(t, "detached-house")
	r := Request{Types: []string{"plan", "section", "elevation", "site", "room", "systems", "structure"}}
	good := modelOf(t, g, "de", 0)
	whole := sheets(t, good, r)
	jobs, err := good.jobs(r)
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range jobs { // the name and title of a blank sheet are those of the drawing
		if s := whole[i]; x.blank.name != s.Name && !strings.HasPrefix(s.Name, "structure-roof") || !strings.HasSuffix(s.Title, ": "+x.blank.title) {
			t.Errorf("sheet %d: %q, %q instead of %q, %q", i, x.blank.name, x.blank.title, s.Name, s.Title)
		}
	}
	var once sync.Once
	got := make([]*Sheet, len(whole))
	defects, err := good.Draw(plane.Probed(context.Background(), func() { once.Do(func() { panic("a defect") }) }), r, Meta{}, func(i int, s *Sheet) error {
		got[i] = s
		return nil
	})
	if err != nil || len(defects) != 1 || slices.Contains(got, nil) {
		t.Fatalf("%v, %d defects, %v", err, len(defects), slices.Index(got, nil))
	}
	lost := 0
	for i, s := range got {
		if s.NotMade == "" {
			if len(s.Drawing.Items) != len(whole[i].Drawing.Items) {
				t.Errorf("%s: %d items instead of %d", s.Name, len(s.Drawing.Items), len(whole[i].Drawing.Items))
			}
			continue
		}
		lost++
		if text := said(s.Drawing); !strings.Contains(text, "ließ sich nicht erstellen") || !strings.Contains(text, "Fehler im Programm") || s.Title != whole[i].Title {
			t.Errorf("%s, %s: %s", s.Name, s.Title, text)
		}
		if text := said(s.Paper); strings.Contains(text, "1:1") {
			t.Errorf("%s has a scale: %s", s.Name, text)
		}
		if low, high := s.Paper.bounds(); low[0] < 0 || low[1] < 0 || high[0] > s.Width || high[1] > s.Height {
			t.Errorf("%s: %v to %v does not fit on %v x %v", s.Name, low, high, s.Width, s.Height)
		}
	}
	if lost != 1 {
		t.Errorf("%d sheets are lost", lost)
	}
}

// When no drawing can be made there is nothing to hand over, and the reason is the answer.
func TestWithoutAnySheetThereIsAnError(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	_, err := m.Draw(plane.Probed(t.Context(), func() { panic("a defect") }), Request{Types: []string{"plan"}}, Meta{}, func(int, *Sheet) error {
		t.Error("a sheet")
		return nil
	})
	if fault.CodeOf(err) != fault.Internal || !errors.As(err, new(*fault.Panic)) {
		t.Error(err)
	}
	small, defects, err := m.Previews(plane.Probed(t.Context(), func() { panic("a defect") }), "plan", "section")
	if err != nil || len(defects) != 2 || strings.Count(string(small), "Could not be drawn") != 2 {
		t.Errorf("%v, %d defects: %s", err, len(defects), small)
	}
}

// What several sheets need is made before them. They go on without it and name it.
func TestAPartThatFailsBeforeTheSheetsIsNamed(t *testing.T) {
	g := load(t, "detached-house")
	places := 0
	if _, err := New(plane.Probed(t.Context(), func() { places++ }), g, "en", 0); err != nil || places == 0 {
		t.Fatal(err, places)
	}
	for chosen := 0; chosen < places; chosen += 1 + places/40 {
		n := 0
		m, err := New(plane.Probed(t.Context(), func() {
			if n++; n == chosen+1 {
				panic("a defect")
			}
		}), g, "en", 0)
		if err != nil || len(m.rough) != 1 || len(m.Defects()) != 1 {
			t.Fatalf("operation %d: %v", chosen, err)
		}
		if s := m.titleBlock(&drawing{canvas: newCanvas(1, m.numbers)}, 1, 1, Meta{}, "A4"); !strings.Contains(said(s), "Could not be computed, so it is missing here or not exact") {
			t.Errorf("operation %d: %s", chosen, said(s))
		}
		if low, _ := m.planDrawing("s-ground", 50, nil).canvas.bounds(); math.IsInf(low[0], 0) || m.kit.Err() != nil {
			t.Errorf("operation %d: %v", chosen, m.kit.Err())
		}
	}
}

// The layers of a wall are one part of a drawing. Without them the wall is drawn as one piece.
func TestWallsWithoutTheirLayersAreDrawn(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	clear(m.layers)
	for _, s := range sheets(t, m, Request{Types: []string{"plan", "section", "systems", "structure"}}) {
		if s.NotMade != "" {
			t.Errorf("%s: %s", s.Name, s.NotMade)
		}
	}
}
