package geometry

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/internal/plane"
	"github.com/layer87-labs/nosquare/storage"
)

// A field of panels that cannot be computed is left out and named. The building and the other fields are there.
func TestPanelsThatCannotBeComputedDoNotStopTheBuilding(t *testing.T) {
	ctx := context.Background()
	dir, err := storage.OpenDir(filepath.Join("..", "internal", "houses", "testdata", "two-wings"))
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	b, err := building.Load(ctx, dir, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	whole, err := Derive(ctx, b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(b)
	h, err := m.solveHeights(ctx, whole.Plan.XY, Options{}.withDefaults().MaxHeights)
	if err != nil {
		t.Fatal(err)
	}
	out := *whole.Geometry
	out.Solar = nil
	// what stands on the garage reaches farther than areas can be computed
	far := *whole.Geometry.Elements[0]
	ring := func(z float64) []Point3 {
		return []Point3{{-3e7, 1000, z}, {-2000, 1000, z}, {-2000, 2000, z}, {-3e7, 2000, z}}
	}
	far.ID, far.Solids = "e-far", []Solid{{Role: "body", Top: ring(9000), Bottom: ring(2000)}}
	out.Elements = append(slices.Clone(out.Elements), &far)
	w := &work{model: m, Kit: plane.NewKit(ctx), ctx: ctx, options: Options{}.withDefaults(), heights: h, out: &out}
	w.solar()
	if w.Err() != nil {
		t.Fatalf("one field stops everything: %v", w.Err())
	}
	if len(out.Solar) != len(whole.Geometry.Solar)-1 {
		t.Errorf("%d of %d fields are left", len(out.Solar), len(whole.Geometry.Solar))
	}
	if len(w.skipped) != 1 || w.skipped[0].ID != "e-solar-garage" || w.skipped[0].Rule != "solar_failed" {
		t.Errorf("not named: %+v", w.skipped)
	}
}
