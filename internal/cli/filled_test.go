package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/storage"
	"github.com/layer87-labs/nosquare/survey"
)

// fillSheet makes a sheet, fills every field with what the model expects there and imports the file.
func fillSheet(t *testing.T, root string, args ...string) {
	t.Helper()
	sheet, names := makeSheet(t, root, args...)
	store, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	c, err := survey.Open(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	placed := map[string][2]float64{} // as drawn: in order along each wall
	for _, p := range c.Derived.Geometry.Points {
		if p.X != nil && p.Y != nil {
			placed[p.ID] = [2]float64{*p.X, *p.Y}
		}
	}
	values := map[string]string{}
	for _, name := range names {
		item := c.Items[name]
		if item == nil {
			t.Fatal("no item for field", name)
		}
		mm := 1000.0
		switch expected := item.Expected; {
		case item.Template.Kind == observation.Distance:
			a, b := placed[item.Template.From], placed[item.Template.To]
			mm = math.Hypot(a[0]-b[0], a[1]-b[1])
		case expected != nil:
			mm = *expected
		case item.Guess != nil:
			mm = *item.Guess
		case item.Group == "slab":
			mm = 200
		case item.Group == "storey":
			mm = 2800
		case item.Group == "height" || item.Group == "underside":
			mm = 2400
		}
		values[name] = fmt.Sprintf("%.1f", mm/10)
	}
	filled := filepath.Join(root, "filled.pdf")
	fill(t, sheet, filled, values)
	// a value held for a second look (exit 1) is fine for a height, never for a distance that places something
	code, out := call(t, "obs", "import", filled, root, "--date", date)
	for _, h := range out.Held {
		if strings.HasPrefix(h.Key, "distance|") {
			t.Errorf("held: %s %s %s", h.Key, h.Text, h.Reason)
		}
	}
	if code > 1 || len(out.Errors) != 0 {
		t.Fatalf("import: %d, %+v", code, out.Errors)
	}
}

// unfinished lists the rooms that a drawing would still mark as partly measured.
func unfinished(t *testing.T, root string, rooms ...string) []string {
	t.Helper()
	store, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	b, err := building.Load(context.Background(), store, building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	result, err := geometry.Derive(context.Background(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	houses.Sound(t, result)
	var found []string
	for _, r := range result.Geometry.Rooms {
		if slices.Contains(rooms, r.ID) && !r.Determined {
			line, _ := json.Marshal(r.Measured)
			found = append(found, r.ID+" "+string(line))
		}
	}
	return found
}

func TestAFilledSheetLeavesNoRoomPartlyMeasured(t *testing.T) {
	t.Parallel()
	root := unmeasured(t)
	_, out := call(t, "obs", "parse", "Washroom: 143, 288", root)
	walls := map[string]string{}
	for _, a := range out.Assign {
		walls[a.Key] = fmt.Sprintf("%g", *a.Value/10)
	}
	values, err := json.Marshal(walls)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := importValues(t, root, string(values)); code != 0 || len(walls) != 2 {
		t.Fatal(code, len(walls), out.Errors)
	}
	store, err := storage.OpenDir(root)
	if err != nil {
		t.Fatal(err)
	}
	c, err := survey.Open(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	var rooms []string
	for _, r := range c.Rooms() {
		rooms = append(rooms, r.ID)
	}
	if before := unfinished(t, root, rooms...); len(before) == 0 {
		t.Fatal("nothing to measure")
	}
	fillSheet(t, root)
	if after := unfinished(t, root, rooms...); len(after) != 0 {
		t.Error(strings.Join(after, "\n"))
	}
}

// NOSQUARE_TRIAL names a copy of a building of one's own, NOSQUARE_TRIAL_ROOMS the rooms: the same proof for it.
func TestTrialOnACopy(t *testing.T) {
	root, rooms := os.Getenv("NOSQUARE_TRIAL"), strings.Split(os.Getenv("NOSQUARE_TRIAL_ROOMS"), ",")
	if root == "" {
		t.Skip("NOSQUARE_TRIAL is not set")
	}
	t.Log("before:", strings.Join(unfinished(t, root, rooms...), "; "))
	fillSheet(t, root, "--rooms", strings.Join(rooms, ","))
	if after := unfinished(t, root, rooms...); len(after) != 0 {
		t.Error(strings.Join(after, "\n"))
	}
}
