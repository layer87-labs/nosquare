package geometry_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/internal/plane"
)

const roofsFile = "testdata/roofs-over-walls.json"

// TestInventedRoofsForTheViewer keeps what viewer/tests/roofs.test.ts cuts through: invented houses with walls that end below
// their roofs in different ways. Only what these tests look at is in the file.
func TestInventedRoofsForTheViewer(t *testing.T) {
	type storey struct {
		ID        string            `json:"id"`
		Elevation geometry.Quantity `json:"elevation"`
		Outline   plane.Ring        `json:"outline"`
		Parts     []plane.Ring      `json:"outline_parts,omitempty"`
	}
	type wall struct {
		ID     string           `json:"id"`
		Storey string           `json:"storey"`
		State  building.State   `json:"state"`
		Solids []geometry.Solid `json:"solids"`
	}
	type house struct {
		Name    string           `json:"name"`
		Seed    uint64           `json:"seed"`
		Storeys []storey         `json:"storeys"`
		Walls   []wall           `json:"walls"`
		Roofs   []*geometry.Roof `json:"roofs"`
	}
	all := []*house{
		{Name: "two storeys and an attic", Seed: 1},
		{Name: "three storeys and a dormer", Seed: 17},
		{Name: "a wing with a low pitch", Seed: 22},
		{Name: "a hipped roof", Seed: 30},
		{Name: "walls of the attic that stand back", Seed: 54},
		{Name: "a wing whose eaves lie above the next floor", Seed: 96},
	}
	for _, h := range all {
		_, r := houses.Invent(h.Seed).Build(t).Derive()
		for _, s := range r.Geometry.Storeys {
			h.Storeys = append(h.Storeys, storey{s.ID, s.Elevation, s.Outline, s.OutlineParts})
		}
		for _, w := range r.Geometry.Walls {
			h.Walls = append(h.Walls, wall{w.ID, w.Storey, w.State, w.Solids})
		}
		h.Roofs = r.Geometry.Roofs
	}
	got, err := canon.JSON(all)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(roofsFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want, err := os.ReadFile(roofsFile); err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is not what was found (%v); go test ./geometry -run TestInventedRoofsForTheViewer -update writes it", roofsFile, err)
	}
}
