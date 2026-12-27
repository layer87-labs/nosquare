package ifc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// testdata/check.py reads the files with a foreign program and compares sizes and relations; CI runs it.

func load(t *testing.T, name string) *geometry.Geometry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "examples", name, "derived", "geometry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g geometry.Geometry
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return &g
}

func export(t *testing.T, g *geometry.Geometry, o Options) (string, Count) {
	t.Helper()
	var out bytes.Buffer
	count, err := Write(context.Background(), &out, g, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(count.Lost) > 0 {
		t.Errorf("lost: %+v", count.Lost)
	}
	return out.String(), count.Count
}

func TestTextsAreASCII(t *testing.T) {
	for text, want := range map[string]string{
		"Kitchen":    `'Kitchen'`,
		"Tom's":      `'Tom''s'`,
		`C:\plan`:    `'C:\\plan'`,
		"Küche":      `'K\X2\00FC\X0\che'`,
		"two\nlines": `'two lines'`,
		"🏠":          `'\X4\0001F3E0\X0\'`,
	} {
		if got := quoted(text); got != want {
			t.Errorf("%q: %s", text, got)
		}
	}
}

func TestNumbersHaveAPoint(t *testing.T) {
	for value, want := range map[float64]string{0: "0.", -0.0001: "0.", 2500: "2500.", 12.34567: "12.346", -450: "-450."} {
		if got := number(value); got != want {
			t.Errorf("%v: %s", value, got)
		}
	}
}

func TestObjectsKeepTheirIdentity(t *testing.T) {
	first, _ := export(t, load(t, "detached-house"), Options{})
	again, _ := export(t, load(t, "detached-house"), Options{})
	if first != again {
		t.Error("the same building gave two files")
	}
	g := load(t, "detached-house")
	g.Rooms, g.Walls = g.Rooms[1:], append(g.Walls[:1:1], g.Walls[4:]...)
	other, _ := export(t, g, Options{})
	window := regexp.MustCompile(`IFCWINDOW\('([0-3][0-9A-Za-z_$]{21})',\$,'Window',.*'op-living-south'`)
	a, b := window.FindStringSubmatch(first), window.FindStringSubmatch(other)
	if a == nil || b == nil || a[1] != b[1] {
		t.Errorf("a window is %v and, without some walls, %v", a, b)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`=IFC\w+\('([0-9A-Za-z_$]{22})',`).FindAllStringSubmatch(first, -1) {
		if seen[m[1]] {
			t.Errorf("%s is there twice", m[1])
		}
		seen[m[1]] = true
	}
}

// Rings may turn either way and lids need not be flat.
func TestBodiesAreClosedAndLookOutwards(t *testing.T) {
	ring := func(z ...float64) []p3 {
		plan := []p2{{0, 0}, {3000, 0}, {3000, 1000}, {1000, 1000}, {1000, 2000}, {0, 2000}} // 4 m²
		var r []p3
		for i, p := range plan {
			r = append(r, p.At(z[i]))
		}
		return r
	}
	level, warped := ring(0, 0, 0, 0, 0, 0), ring(1000, 1000, 1000, 1000, 1000, 1030)
	turned := func(r []p3) []p3 {
		var result []p3
		for i := range r {
			result = append(result, r[len(r)-1-i])
		}
		return result
	}
	for name, s := range map[string]geometry.Solid{
		"flat":      {Bottom: level, Top: ring(1000, 1000, 1000, 1000, 1000, 1000)},
		"warped":    {Bottom: level, Top: warped},
		"clockwise": {Bottom: turned(level), Top: turned(warped)},
		"on edge":   {Bottom: level, Top: ring(0, 1000, 1000, 1000, 1000, 0)},
		"double":    {Bottom: append(level[:1:1], level...), Top: append(warped[:1:1], warped...)},
	} {
		h := hullOf(context.Background(), s)
		open(t, name, h)
		if v := h.volume() / 1e9; v < 2 || v > 4.03 || name == "flat" && math.Abs(v-4) > 1e-9 {
			t.Errorf("%s has %.3f m³", name, v)
		}
	}
	if h := hullOf(context.Background(), geometry.Solid{Bottom: level, Top: level}); len(h.faces) != 0 {
		t.Error("a solid without height has faces")
	}
}

func TestOnlyWhatStandsIsWritten(t *testing.T) {
	g := load(t, "detached-house")
	_, all := export(t, g, Options{})
	want := Count{Storeys: 2, Spaces: 11, Walls: 34, Openings: 25, Windows: 16, Doors: 10, Slabs: 11, Roofs: 1, Stairs: 1, Elements: 9}
	if all != want {
		t.Errorf("%+v", all)
	}
	g.Walls[0].State = "planned"
	_, less := export(t, g, Options{})
	if less.Walls != 33 || less.Openings != 25-len(g.Walls[0].Openings) {
		t.Errorf("without a wall %+v", less)
	}
	// the panels are only planned; once they lie on the roof they are written
	g.Solar[0].State = "existing"
	if _, more := export(t, g, Options{}); more.Elements != 10 {
		t.Errorf("with panels %+v", more)
	}
}

// A list of areas in a BIM program must not count a room whose size is a guess.
func TestGuessedRoomHasNoArea(t *testing.T) {
	g := load(t, "detached-house")
	before, _ := export(t, g, Options{})
	g.Rooms[0].Determined = false
	after, _ := export(t, g, Options{})
	if a, b := strings.Count(before, "'NetFloorArea'"), strings.Count(after, "'NetFloorArea'"); a != 11 || b != 10 {
		t.Errorf("%d and %d areas", a, b)
	}
	if !strings.Contains(after, "IFCPROPERTYSINGLEVALUE('Determined',$,IFCBOOLEAN(.F.),$)") {
		t.Error("nothing says that the room is not determined")
	}
}

func TestNamesFollowTheLanguage(t *testing.T) {
	text, _ := export(t, load(t, "detached-house"), Options{Language: "de", Date: "2026-04-18"})
	for _, want := range []string{"'Wohnzimmer'", "'Einfamilienhaus'", "'Kalksandstein'", "'2026-04-18T00:00:00'", "FILE_SCHEMA(('IFC4'))"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s", want)
		}
	}
}

// A ring that is flat to a hundredth of a millimetre with its double point, and not without it.
func TestDoublePointAtTheEdgeOfFlat(t *testing.T) {
	plan := []p2{{2261, 0}, {2261, 0}, {375, 470}, {-396, 1734}, {-2128, 1025}, {-2084, -1003}, {-346, -1515}, {1040, -1304}}
	var s geometry.Solid
	for i, p := range plan {
		s.Bottom = append(s.Bottom, p.At(0))
		s.Top = append(s.Top, p.At(1000+map[int]float64{2: 0.0114, 3: 0.0061, 7: 0.0156}[i]))
	}
	open(t, "double point", hullOf(context.Background(), s))
}

func open(t *testing.T, name string, h hull) {
	t.Helper()
	edges := map[[2]int]int{}
	for _, f := range h.faces {
		for i, a := range f {
			edges[[2]int{a, f[(i+1)%len(f)]}]++
		}
	}
	for e, n := range edges {
		if n != 1 || edges[[2]int{e[1], e[0]}] != 1 {
			t.Errorf("%s: the edge %v is open", name, e)
		}
	}
	if len(h.faces) == 0 {
		t.Errorf("%s has no faces", name)
	}
}

func TestGuessedHeightHasNoVolume(t *testing.T) {
	g := load(t, "detached-house")
	g.Rooms[0].ClearHeight.Determined = false
	text, _ := export(t, g, Options{})
	if n := strings.Count(text, "'NetVolume'"); n != 10 {
		t.Errorf("%d volumes", n)
	}
	for _, want := range []string{"'ClearHeightDetermined',$,IFCBOOLEAN(.F.)", "'ClearHeightProvenance',$,IFCLABEL('assumed')"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s", want)
		}
	}
}

func TestBrokenGeometryIsRefused(t *testing.T) {
	for name, change := range map[string]func(*geometry.Geometry){
		"another format":   func(g *geometry.Geometry) { g.Format = "other" },
		"a later version":  func(g *geometry.Geometry) { g.Version = "2.0" },
		"no level":         func(g *geometry.Geometry) { g.Storeys[1].Elevation.Value = nil },
		"no storeys":       func(g *geometry.Geometry) { g.Storeys = nil },
		"a point far away": func(g *geometry.Geometry) { g.Walls[0].Solids[0].Top[0][0] = 1e308 },
	} {
		g := load(t, "detached-house")
		change(g)
		if _, err := Write(context.Background(), &bytes.Buffer{}, g, Options{}); err == nil {
			t.Errorf("%s was written", name)
		}
	}
}

// A wall takes its windows and doors along when its shape is lost. Each of them is named, for every wall that has any.
func TestALostWallNamesItsOpenings(t *testing.T) {
	g := load(t, "detached-house")
	in := map[string][]string{}
	for _, o := range g.Openings {
		if !existing(o.State) {
			continue
		}
		walls := o.Walls
		if len(walls) == 0 {
			walls = []string{o.Wall}
		}
		for _, id := range walls {
			in[id] = append(in[id], o.ID)
		}
	}
	middle := func(ring []geometry.Point3) (m geometry.Point3) { // of its last side
		for i := range m {
			m[i] = (ring[len(ring)-1][i] + ring[0][i]) / 2
		}
		return m
	}
	for _, x := range g.Walls { // a body whose top is uneven has to be cut into triangles, and only that can fail
		if s := &x.Solids[0]; len(in[x.ID]) > 0 {
			s.Bottom = append(slices.Clone(s.Bottom), middle(s.Bottom))
			s.Top = append(slices.Clone(s.Top), middle(s.Top))
			s.Top[len(s.Top)-1][2] += 40
		}
	}
	places := 0
	whole, err := Write(plane.Probed(t.Context(), func() { places++ }), io.Discard, g, Options{})
	if err != nil || len(whole.Lost) > 0 {
		t.Fatal(err, whole.Lost)
	}
	reached := map[string]bool{}
	for chosen := range places {
		n := 0
		var out bytes.Buffer
		w, err := Write(plane.Probed(t.Context(), func() {
			if n++; n == chosen+1 {
				panic("a defect")
			}
		}), &out, g, Options{})
		if err != nil || len(w.Lost) == 0 {
			t.Fatalf("operation %d: %v, %v", chosen, err, w.Lost)
		}
		wall := w.Lost[0].ID
		if len(in[wall]) == 0 {
			continue
		}
		reached[wall] = true
		var with []string
		for _, x := range w.Lost[1:] {
			if x.With != wall || !strings.Contains(out.String(), "'"+x.ID+"',$,IFCTEXT('It is in "+wall) {
				t.Errorf("%s: %+v", wall, x)
			}
			with = append(with, x.ID)
		}
		if slices.Sort(with); !slices.Equal(with, slices.Sorted(slices.Values(in[wall]))) {
			t.Errorf("without %s, %v are named and %v are missing", wall, with, in[wall])
		}
		if missing := whole.Windows + whole.Doors - w.Windows - w.Doors; missing > len(with) {
			t.Errorf("without %s, %d windows and doors are missing and %d named", wall, missing, len(with))
		}
	}
	if len(reached) != len(in) {
		t.Errorf("%d of %d walls with openings were lost once", len(reached), len(in))
	}
}

// Every operation fails once. The file is there, and says which shape is missing.
func TestOneShapeThatFailsLeavesTheRestOfTheFile(t *testing.T) {
	g := load(t, "detached-house")
	whole, all := export(t, g, Options{})
	places := 0
	if _, err := Write(plane.Probed(t.Context(), func() { places++ }), io.Discard, g, Options{}); err != nil || places == 0 {
		t.Fatal(err, places)
	}
	for chosen := 0; chosen < places; chosen += 1 + places/60 {
		n := 0
		var out bytes.Buffer
		w, err := Write(plane.Probed(t.Context(), func() {
			if n++; n == chosen+1 {
				panic("a defect")
			}
		}), &out, g, Options{Language: "de"})
		if err != nil {
			t.Fatalf("operation %d: %v", chosen, err)
		}
		if len(w.Lost) != 1 || len(w.Defects) != 1 || w.Lost[0].Reason != "das ist ein Fehler im Programm, bitte melde ihn" {
			t.Fatalf("operation %d: %+v, %d defects", chosen, w.Lost, len(w.Defects))
		}
		if w.Spaces != all.Spaces {
			t.Errorf("operation %d: %d rooms instead of %d", chosen, w.Spaces, all.Spaces)
		}
		file := out.String()
		if !strings.Contains(file, "Nosquare_Missing") || !strings.Contains(file, "'"+w.Lost[0].ID+"'") || strings.Contains(whole, "Nosquare_Missing") {
			t.Errorf("operation %d: the file does not name %s", chosen, w.Lost[0].ID)
		}
	}
}
