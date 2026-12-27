package geometry_test

import (
	"bytes"
	"encoding/json"
	"sync"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/draw"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/heat"
	"github.com/layer87-labs/nosquare/ifc"
	"github.com/layer87-labs/nosquare/internal/plane"
)

// The look of a roof is for the 3D view alone. Drawings, the IFC file and the heat estimate are the same without it, down to
// the last byte, and do not say that something is missing.
func TestOnlyTheViewNoticesALostLook(t *testing.T) {
	b, whole := houseWithParts(t).Derive()
	want := paper(t, b, whole.Geometry)
	for name, lost := range map[string]func(rule, id string) bool{
		"a box":    func(rule, _ string) bool { return rule == geometry.LookMissing },
		"the step": func(rule, id string) bool { return rule == geometry.StepLost && id == "look of the roofs" },
	} {
		r, err := geometry.Derive(t.Context(), b, geometry.Spoiled(func(_ *plane.Kit, rule, id string) {
			if lost(rule, id) {
				panic("a defect")
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Geometry.Broken) != 1 || !r.Geometry.Broken[0].OnlyLook() {
			t.Fatalf("%s: %+v", name, r.Geometry.Broken)
		}
		for what, got := range paper(t, b, r.Geometry) {
			if !bytes.Equal(got, want[what]) {
				t.Errorf("%s: %s is not the same", name, what)
			}
		}
	}
}

// paper is what is made of a house beside the 3D view.
func paper(t *testing.T, b *building.Building, g *geometry.Geometry) map[string][]byte {
	t.Helper()
	var file bytes.Buffer
	made := map[string][]byte{}
	var lock sync.Mutex // several are drawn at once
	if _, err := ifc.Write(t.Context(), &file, g, ifc.Options{Date: "2026-01-01"}); err != nil {
		t.Fatal(err)
	}
	m, err := draw.New(t.Context(), g, "en", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Draw(t.Context(), draw.Request{Types: []string{"plan", "section", "elevation"}}, draw.Meta{Date: "2026-01-01"}, func(_ int, s *draw.Sheet) error {
		var sheet bytes.Buffer
		err := s.Write(&sheet, "svg")
		lock.Lock()
		defer lock.Unlock()
		made["drawing "+s.Name] = sheet.Bytes()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e, err := heat.Skin(t.Context(), b, g, "en")
	if err != nil {
		t.Fatal(err)
	}
	loss, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if e.Uncomputed("e-roof/none") {
		loss = append(loss, " the roof may be missing"...)
	}
	if len(made) < 5 {
		t.Fatalf("only %d drawings", len(made))
	}
	made["IFC file"], made["heat estimate"] = file.Bytes(), loss
	return made
}
