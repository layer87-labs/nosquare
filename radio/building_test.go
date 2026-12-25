package radio_test

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/radio"
	"github.com/layer87-labs/nosquare/storage"
)

func read(t *testing.T, files map[string][]byte) (*building.Building, *geometry.Geometry) {
	t.Helper()
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return b, r.Geometry
}

func example(t *testing.T, name string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	root := os.DirFS(filepath.Join("..", "examples", name))
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files[path], err = fs.ReadFile(root, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func plan(t *testing.T, files map[string][]byte, r planning.Request) map[string][]byte {
	t.Helper()
	b, g := read(t, files)
	after, _, err := planning.Apply(b, g, files, r, "2026-12-24")
	if err != nil {
		t.Fatal(err)
	}
	return after
}

func TestTheOfficeNamesItsKindsOfWalls(t *testing.T) {
	_, g := read(t, example(t, "office"))
	l, groups, err := radio.Of(g, "s-level-1", "en")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, x := range groups {
		names[x.ID] = x.Name
	}
	for id, want := range map[string]string{"slab/s-level-1": "Floor under: First floor", "wall/b-core": "Fair-faced reinforced concrete"} {
		if names[id] != want {
			t.Errorf("%s is called %q", id, names[id])
		}
	}
	if _, ok := names["slab/s-level-0"]; ok {
		t.Error("nobody sends from under the lowest floor")
	}
	if len(l.Devices) != 34 || len(l.Left) != 0 {
		t.Errorf("%d devices, left out %v", len(l.Devices), l.Left)
	}
	_, german, _ := radio.Of(g, "s-level-1", "de")
	if german[slices.IndexFunc(german, func(x radio.Group) bool { return x.ID == "slab/s-level-1" })].Name == "Floor under: First floor" {
		t.Error("not in German")
	}
	if _, _, err := radio.Of(g, "s-none", "en"); err == nil {
		t.Error("a storey that does not exist")
	}
}

// One router stands on the ground floor of a house with three storeys, and nothing arrives at the top. A second device
// up there changes that.
func TestOneRouterForAHouseWithThreeStoreys(t *testing.T) {
	files := example(t, "terraced-house")
	_, g := read(t, files)
	if len(g.Storeys) != 3 {
		t.Fatal(len(g.Storeys))
	}
	bottom, top := g.Storeys[0].ID, g.Storeys[2].ID
	middle := func(storey string) (x, y float64) {
		for _, r := range g.Rooms {
			if r.Storey == storey {
				for _, p := range r.Polygon {
					x, y = x+p[0]/float64(len(r.Polygon)), y+p[1]/float64(len(r.Polygon))
				}
				if r.Polygon.Contains(geometry.Point2{x, y}) {
					return x, y
				}
				x, y = 0, 0
			}
		}
		t.Fatal("no room")
		return
	}
	device := func(storey string) planning.Request {
		x, y := middle(storey)
		power, gain, height := 15.0, 3.0, 1000.0
		return planning.Request{Device: &planning.Device{Type: "net:access_point", Place: planning.Place{Storey: storey, X: &x, Y: &y, Height: &height},
			RadioData: planning.RadioData{Meant: "conducted", Source: "invented", Bands: []planning.RadioBand{{Band: "wlan_5", Power: &power, Gain: &gain}}}}}
	}
	losses := map[string]float64{}
	_, groups, err := radio.Of(g, top, "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range groups {
		losses[x.ID] = 8
		if strings.HasPrefix(x.ID, "slab/") {
			losses[x.ID] = 35
		}
	}
	band, _ := radio.BandOf("wlan_5")
	q := radio.Question{Band: band, Losses: losses, Height: 1000}
	files = plan(t, files, device(bottom))
	_, g = read(t, files)
	l, _, err := radio.Of(g, top, "en")
	if err != nil {
		t.Fatal(err)
	}
	before, err := l.Estimate(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if before.Shares.None != 1 || before.Sending != 1 {
		t.Errorf("at the top: %+v", before.Shares)
	}
	files = plan(t, files, device(top))
	_, g = read(t, files)
	if l, _, err = radio.Of(g, top, "en"); err != nil {
		t.Fatal(err)
	}
	after, err := l.Estimate(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	if after.Shares.Good < 0.5 || after.Shares.None > 0.1 {
		t.Errorf("with a second device: %+v", after.Shares)
	}
}

func TestRadioDataLeavesTheHouseAsItIs(t *testing.T) {
	files := example(t, "office")
	_, before := read(t, files)
	db := 12.0
	x, y := 0.0, 0.0
	var storey string
	for _, r := range before.Rooms {
		if r.ID == "r-open-w-0" {
			storey, x, y = r.Storey, r.Polygon[0][0]+500, r.Polygon[0][1]+500
		}
	}
	files = plan(t, files, planning.Request{Radio: &planning.Radio{
		Losses:   []planning.RadioLoss{{Barrier: "wall/b-wet", Range: "5", DB: &db, Source: "invented"}},
		Measured: []planning.RadioSignal{{Device: "n-ap-w-0-5", Band: "wlan_5", Storey: storey, X: x, Y: y, Height: 1000, Signal: -61}}}})
	b, after := read(t, files)
	if len(b.RadioLosses) == 0 || !slices.ContainsFunc(b.RadioLosses, func(l building.RadioLoss) bool {
		return l.Barrier == "wall/b-wet" && l.DB == 12 && l.Date == "2026-12-24"
	}) {
		t.Error("the loss is not stored")
	}
	strip := func(g *geometry.Geometry) string {
		data, err := json.Marshal(g)
		if err != nil {
			t.Fatal(err)
		}
		var all map[string]any
		if err := json.Unmarshal(data, &all); err != nil {
			t.Fatal(err)
		}
		maps.DeleteFunc(all, func(k string, _ any) bool { return k == "input_hash" })
		data, _ = json.Marshal(all)
		return string(data)
	}
	if strip(before) != strip(after) {
		t.Error("a measured signal changed the geometry")
	}
}

// Up to 30 cm a device counts as hanging where it hung.
func TestADeviceMayBeMeasuredALittleMoreExactly(t *testing.T) {
	floor, sends := 3000.0, 20.0
	height := 2000.0
	at := func(dx, dz, power float64) string {
		n := &geometry.Node{Storey: "s-a", Position: [3]float64{1000 + dx, 500, floor + height + dz}, Props: map[string]any{radio.PowerKey("wlan_5"): power, radio.MeantKey: radio.EIRP}}
		s := &geometry.Storey{ID: "s-a"}
		s.Elevation.Value = &floor
		return radio.Changed(&geometry.Geometry{Storeys: []*geometry.Storey{s}}, n, "wlan_5",
			&observation.Sender{Place: observation.Place{Storey: "s-a", X: 1000, Y: 500}, Height: &height, Radiated: &sends})
	}
	for _, x := range []struct {
		dx, dz, power float64
		want          string
	}{{299, 0, 20, ""}, {-301, 0, 20, "moved"}, {0, 299, 20, ""}, {0, -301, 20, "moved"}, {0, 0, 20.5, "figures"}} {
		if got := at(x.dx, x.dz, x.power); got != x.want {
			t.Errorf("%v: %q", x, got)
		}
	}
}
