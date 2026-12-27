package draw

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/geometry"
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
	jobs, err := good.fork(t.Context()).jobs(r)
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

// Which sheets there are is computed as well. Every operation of that fails once: whatever then is not in the list has a sheet
// in its place, and all others are there.
func TestADefectWhileTheSheetsAreListedCostsNoOther(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	for _, r := range []Request{{Types: Types(), Planned: true}, {Types: []string{"systems"}}, {Types: []string{"plan", "outdoor"}, Show: Plot}} {
		names := func(jobs []job) (made, lost []string) {
			for _, x := range jobs {
				if x.lost != nil {
					lost = append(lost, x.blank.name)
				} else {
					made = append(made, x.blank.name)
				}
			}
			return made, lost
		}
		places := 0
		jobs, err := m.fork(plane.Probed(t.Context(), func() { places++ })).jobs(r)
		if err != nil || places == 0 {
			t.Fatal(err, places)
		}
		whole, _ := names(jobs)
		dropped := 0
		for chosen := range places {
			n := 0
			list := m.fork(plane.Probed(t.Context(), func() {
				if n++; n == chosen+1 {
					panic("a defect")
				}
			}))
			jobs, err := list.jobs(r)
			if err != nil || len(list.Defects()) != 1 {
				t.Fatalf("%v, operation %d: %v, %d defects", r.Types, chosen, err, len(list.Defects()))
			}
			made, lost := names(jobs)
			dropped += len(lost)
			for _, name := range whole {
				if !slices.Contains(made, name) && !slices.ContainsFunc(lost, func(x string) bool { return strings.HasPrefix(name, x) }) {
					t.Errorf("%v, operation %d: %s is gone without a word", r.Types, chosen, name)
				}
			}
			if len(lost) > 1 {
				t.Errorf("%v, operation %d: lost %v", r.Types, chosen, lost)
			}
		}
		if dropped == 0 {
			t.Errorf("%v: nothing was lost", r.Types)
		}
	}
}

// The first operation of all is one of the list. Nothing gets out of Draw, and nothing out of the small pictures.
func TestDrawGoesOnWhenTheListFails(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	r := Request{Types: []string{"section", "systems"}}
	places := 0
	if _, err := m.fork(plane.Probed(t.Context(), func() { places++ })).jobs(r); err != nil {
		t.Fatal(err)
	}
	for _, chosen := range []int{0, places / 4, places - 1} {
		var n atomic.Int64
		lost := 0
		var mu sync.Mutex
		defects, err := m.Draw(plane.Probed(t.Context(), func() {
			if n.Add(1) == int64(chosen+1) {
				panic("a defect")
			}
		}), r, Meta{}, func(_ int, s *Sheet) error {
			mu.Lock()
			defer mu.Unlock()
			if s.NotMade != "" {
				lost++
			}
			return nil
		})
		if err != nil || len(defects) != 1 || chosen > 0 && lost != 1 {
			t.Errorf("operation %d: %v, %d defects, %d lost", chosen, err, len(defects), lost)
		}
	}
	var once sync.Once
	small, defects, err := m.Previews(plane.Probed(t.Context(), func() { once.Do(func() { panic("a defect") }) }), "systems", "site")
	if err != nil || len(defects) != 1 || !strings.Contains(string(small), "<path") {
		t.Errorf("%v, %d defects: %.200s", err, len(defects), small)
	}
}

// Without the places of the sections the floor plans have no marks of them, and say so.
func TestPlansWithoutSectionMarksSaySo(t *testing.T) {
	m := modelOf(t, load(t, "detached-house"), "en", 0)
	// The outline of the stair crosses itself, so whatever looks at it for a section needs an operation. That one panics. A nil
	// pointer would be an exception of the processor, and recovering from one can end a program on Windows (golang/go#81238).
	stair := *m.stairs[0]
	stair.Footprint = slices.Clone(stair.Footprint)
	stair.Footprint[0], stair.Footprint[1] = stair.Footprint[1], stair.Footprint[0]
	m.stairs = append([]*geometry.Stair{&stair}, m.stairs[1:]...)
	list := m.fork(plane.Probed(t.Context(), func() { panic("a defect") }))
	jobs, err := list.jobs(Request{Types: []string{"plan", "section"}})
	if err != nil || jobs[len(jobs)-1].blank.name != "section" || !errors.As(jobs[len(jobs)-1].lost, new(*fault.Panic)) || len(list.Defects()) != 1 {
		t.Fatalf("%v, %+v", err, jobs)
	}
	m = modelOf(t, load(t, "detached-house"), "en", 0)
	fork := m.fork(t.Context())
	d, err := jobs[0].draw(fork)
	if err != nil {
		t.Fatal(err)
	}
	if text := said(fork.titleBlock(d, 1, 1, Meta{}, "A4")); !strings.Contains(text, "Could not be computed, so it is missing here or not exact: Section") || len(m.rough) > 0 {
		t.Error(text)
	}
}
