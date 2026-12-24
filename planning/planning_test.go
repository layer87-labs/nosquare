package planning_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
)

func house(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	root := filepath.Join("..", "examples", "detached-house")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(name)], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func derive(t *testing.T, files map[string][]byte) (*building.Building, *geometry.Result) {
	t.Helper()
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	g, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return b, g
}

func apply(t *testing.T, files map[string][]byte, r planning.Request) (map[string][]byte, planning.Done) {
	t.Helper()
	b, g := derive(t, files)
	out, done, err := planning.Apply(b, g.Geometry, files, r, "2026-12-24")
	if err != nil {
		t.Fatal(err)
	}
	return out, done
}

func ptr(v float64) *float64 { return &v }

// The kitchen of the example house: 1.5 m along its first wall, 300 mm above the floor.
func wall(b *building.Building, room string, along, height float64) planning.Place {
	r := b.Room(room)
	return planning.Place{Room: room, Wall: r.Boundary[:2], Along: along, Height: ptr(height)}
}

func TestPlanALineBuildItAndTakeItBack(t *testing.T) {
	files := house(t)
	before, _ := derive(t, files)
	line := planning.Line{Type: "elec:cable", Size: ptr(2.5), Name: "Charger",
		From: planning.End{Type: "elec:socket", Place: wall(before, "r-kitchen", 500, 300)},
		Via:  []planning.Place{wall(before, "r-kitchen", 500, 2300), wall(before, "r-kitchen", 2500, 2300)},
		To:   planning.End{Type: "elec:socket", Place: wall(before, "r-kitchen", 2500, 300)},
	}
	planned, done := apply(t, files, planning.Request{Line: &line})
	b, g := derive(t, planned)
	plan := planning.List(b, g.Geometry, "de")
	// 2 m up, 2 m along, 2 m down
	if len(plan.Lines) != 1 || plan.Lines[0].ID != done.Created[0] || plan.Lines[0].Metres != 6 {
		t.Fatalf("lines = %+v", plan.Lines)
	}
	if len(plan.Devices) != 2 || len(plan.Material) != 2 || plan.Material[0].Quantity != 6 || plan.Material[0].What != "Leitung 2.5" || plan.Material[1].Quantity != 2 {
		t.Fatalf("devices = %+v, material = %+v", plan.Devices, plan.Material)
	}

	// drawn again with one point less, it keeps its id and leaves nothing behind
	line.ID, line.Via = done.Created[0], line.Via[:1]
	from, to := ends(t, planned, done.Created[0])
	line.From, line.To = planning.End{Node: from}, planning.End{Node: to}
	again, _ := apply(t, planned, planning.Request{Line: &line})
	b, g = derive(t, again)
	if got := planning.List(b, g.Geometry, "en"); len(got.Lines) != 1 || got.Lines[0].ID != done.Created[0] || len(got.Devices) != 2 {
		t.Fatalf("after drawing again: %+v", got)
	}

	built, _ := apply(t, again, planning.Request{Built: []string{done.Created[0]}})
	b, g = derive(t, built)
	if got := planning.List(b, g.Geometry, "en"); len(got.Lines)+len(got.Devices) != 0 {
		t.Fatalf("still planned after building: %+v", got)
	}

	dropped, _ := apply(t, again, planning.Request{Discard: true})
	b, g = derive(t, dropped)
	if got := planning.List(b, g.Geometry, "en"); len(got.Lines)+len(got.Devices) != 0 {
		t.Fatalf("still planned after discarding: %+v", got)
	}
	for name, data := range files {
		if string(dropped[name]) != string(data) && name != "observations/planning.jsonl" {
			t.Errorf("%s is not as it was before the plan", name)
		}
	}
}

func ends(t *testing.T, files map[string][]byte, id string) (from, to string) {
	t.Helper()
	b, _ := derive(t, files)
	for _, s := range b.Systems {
		for _, g := range s.Segments {
			if g.ID == id {
				from, _, _ = strings.Cut(g.From, "/")
				to, _, _ = strings.Cut(g.To, "/")
				return from, to
			}
		}
	}
	t.Fatalf("no line %s", id)
	return "", ""
}

func TestAPlannedLineOnARecordedOneIsPointedOut(t *testing.T) {
	files := house(t)
	_, g := derive(t, files)
	// a water pipe that starts in the middle of the first stretch of a recorded kitchen cable
	var there *geometry.Segment
	for _, s := range g.Geometry.Systems {
		if s.ID == "sys-circuit-kitchen" {
			there = s.Segments[0]
		}
	}
	a, c := there.Polyline[0], there.Polyline[1]
	mid := geometry.Point3{(a[0] + c[0]) / 2, (a[1] + c[1]) / 2, (a[2] + c[2]) / 2}
	at := planning.Place{Storey: there.Storeys[0], X: mid[0], Y: mid[1], Height: ptr(mid[2])}
	other := at
	other.X += 700
	other.Y += 700
	out, done := apply(t, files, planning.Request{Line: &planning.Line{Type: "plumb:pipe", From: planning.End{Place: at}, To: planning.End{Place: other}}})
	b, g := derive(t, out)
	findings, err := check.Run(t.Context(), b, g, g.Geometry.InputHash)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(findings, func(f check.Finding) bool {
		return f.Rule == "planned_crosses_line" && f.Objects[0] == done.Created[0] && f.Objects[1] == there.ID
	}) {
		t.Fatalf("not pointed out: %v", there.Polyline)
	}
}
