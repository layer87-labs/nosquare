package planning_test

import (
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/check"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/observation"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/storage"
)

func house(t *testing.T) map[string][]byte { return example(t, "detached-house") }

func example(t *testing.T, name string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	root := filepath.Join("..", "examples", name)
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
	return houses.Derive(t, storage.NewMemory(files))
}

// fresh is for a test that changes what it gets.
func fresh(t *testing.T, files map[string][]byte) (*building.Building, *geometry.Result) {
	t.Helper()
	return houses.Fresh(t, storage.NewMemory(files))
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
	return planning.Place{Room: room, Wall: r.Boundary[:2], Along: ptr(along), Height: ptr(height)}
}

func TestPlanALineBuildItAndTakeItBack(t *testing.T) {
	t.Parallel()
	files := house(t)
	delete(files, "model/elements/solar.yaml") // nothing planned yet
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
	at := planning.Place{Storey: there.Storeys[0], X: ptr(mid[0]), Y: ptr(mid[1]), Height: ptr(mid[2])}
	other := at
	other.X, other.Y = ptr(mid[0]+700), ptr(mid[1]+700)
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

func refused(t *testing.T, files map[string][]byte, r planning.Request) error {
	t.Helper()
	b, g := derive(t, files)
	_, _, err := planning.Apply(b, g.Geometry, files, r, "2026-12-24")
	if err == nil {
		t.Fatalf("not refused: %+v", r)
	}
	return err
}

func TestASingleDeviceOfATradeNobodyRecorded(t *testing.T) {
	files := house(t)
	b, _ := derive(t, files)
	planned, done := apply(t, files, planning.Request{Device: &planning.Device{Type: "plumb:wc", Place: wall(b, "r-kitchen", 500, 0)}})
	b, g := derive(t, planned) // the new system file loads
	if got := planning.List(b, g.Geometry, "en"); len(got.Devices) != 1 || got.Devices[0].ID != done.Created[0] {
		t.Fatalf("%+v", got)
	}
}

func TestAPointSomethingElseStandsOnStays(t *testing.T) {
	files := house(t)
	planned, done := apply(t, files, planning.Request{Line: &planning.Line{Type: "elec:cable",
		From: planning.End{Place: planning.Place{X: ptr(-3000), Y: ptr(1000)}}, Via: []planning.Place{{X: ptr(-3000), Y: ptr(3000)}},
		To: planning.End{Place: planning.Place{X: ptr(-4000), Y: ptr(3000)}}}})
	b, _ := derive(t, planned)
	point := ""
	for _, s := range segments(b) {
		if s.ID == done.Created[0] {
			point = s.Route[0].Via
		}
	}
	// somebody has put a tree on a point of the planned line
	planned["model/plot.yaml"] = append(planned["model/plot.yaml"], []byte("  - {id: \"e-tree-on-plan\", type: \"site:tree\", at: \""+point+"\"}\n")...)
	after, _ := apply(t, planned, planning.Request{Discard: true})
	if b, _ := derive(t, after); b.Point(point) == nil {
		t.Fatal("the point of the tree is gone")
	}
}

func TestANumberWithAConfirmationIsNotGivenAgain(t *testing.T) {
	files := house(t)
	line := &planning.Line{Type: "elec:cable", From: planning.End{Place: planning.Place{X: ptr(-3000), Y: ptr(1000)}},
		To: planning.End{Place: planning.Place{X: ptr(-4000), Y: ptr(3000)}}}
	_, first := apply(t, files, planning.Request{Line: line})
	files["findings.yaml"] = []byte("findings:\n  - id: \"f-planned-crosses-line-" + first.Created[0] + "-x\"\n")
	b, g := derive(t, house(t))
	_, second, err := planning.Apply(b, g.Geometry, files, planning.Request{Line: line}, "2026-12-24")
	if err != nil || second.Created[0] == first.Created[0] {
		t.Fatalf("%v %v %v", err, first.Created, second.Created)
	}
}

func TestWhatDoesNotFitIsRefused(t *testing.T) {
	files := house(t)
	// beside no room of the upper floor: not silently into the garden
	refused(t, files, planning.Request{Device: &planning.Device{Type: "elec:socket",
		Place: planning.Place{Storey: "s-upper", X: ptr(-9000), Y: ptr(-9000), Height: ptr(1100)}}})
	planned, done := apply(t, files, planning.Request{Line: &planning.Line{Type: "elec:cable",
		From: planning.End{Place: planning.Place{X: ptr(-3000), Y: ptr(1000)}}, To: planning.End{Place: planning.Place{X: ptr(-4000), Y: ptr(3000)}}}})
	from, _ := ends(t, planned, done.Created[0])
	refused(t, planned, planning.Request{Built: done.Created, Measured: []planning.Measure{{Point: from, Height: ptr(600)}}})
}

func TestDrawingAgainKeepsWhatWasRecorded(t *testing.T) {
	files := house(t)
	line := planning.Line{Type: "elec:cable", From: planning.End{Place: planning.Place{X: ptr(-3000), Y: ptr(1000)}},
		To: planning.End{Place: planning.Place{X: ptr(-4000), Y: ptr(3000)}}}
	planned, done := apply(t, files, planning.Request{Line: &line})
	name := "model/systems/planned-elec-circuit.yaml"
	planned[name] = []byte(strings.Replace(string(planned[name]), `type: "elec:cable"`, "type: \"elec:cable\"\n    props: {\"elec.cable\": \"NYY 3x2.5\"}", 1))
	line.ID = done.Created[0]
	from, to := ends(t, planned, line.ID)
	line.From, line.To = planning.End{Node: from}, planning.End{Node: to}
	again, _ := apply(t, planned, planning.Request{Line: &line})
	if !strings.Contains(string(again[name]), "NYY 3x2.5") {
		t.Fatalf("%s", again[name])
	}
}

// Outside one has to dig past whatever lies above, and a found line counts like a recorded one.
func TestWhatLiesInTheWayIsPointedOut(t *testing.T) {
	t.Parallel()
	files := house(t)
	b, g := derive(t, files)
	cross := func(line planning.Line, with string) {
		t.Helper()
		out, done := apply(t, files, planning.Request{Line: &line})
		b, g := derive(t, out)
		findings, err := check.Run(t.Context(), b, g, g.Geometry.InputHash)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(findings, func(f check.Finding) bool {
			return strings.HasPrefix(f.Rule, "planned_") && slices.Equal(f.Objects, []string{done.Created[0], with})
		}) {
			t.Errorf("no finding for %s: %+v", with, findings)
		}
	}
	// the wallbox cable in the garden, with the depth of the new pipe left out or well above the cable
	for _, s := range g.Geometry.Systems {
		for _, x := range s.Segments {
			if x.ID != "g-wallbox" {
				continue
			}
			for i := 0; i+1 < len(x.Polyline); i++ {
				p, q := x.Polyline[i], x.Polyline[i+1]
				if x.Ground[i] == nil || x.Ground[i+1] == nil {
					continue
				}
				mx, my := (p[0]+q[0])/2, (p[1]+q[1])/2
				l := math.Hypot(q[0]-p[0], q[1]-p[1])
				dx, dy := -(q[1]-p[1])/l*600, (q[0]-p[0])/l*600
				for _, depth := range []*float64{nil, ptr(300)} {
					cross(planning.Line{Type: "plumb:pipe", From: planning.End{Place: planning.Place{X: ptr(mx - dx), Y: ptr(my - dy), Depth: depth}},
						To: planning.End{Place: planning.Place{X: ptr(mx + dx), Y: ptr(my + dy), Depth: depth}}}, "g-wallbox")
				}
				break
			}
		}
	}
	// found-1 runs up the kitchen wall, between 1100 and 2200 above the floor
	board.Attach(b, g)
	for _, f := range g.Geometry.Found {
		if f.ID != "found-1" {
			continue
		}
		p := f.Points[0]
		z := p.P[2] + 500 - p.Floor // above the floor of that room
		wall := func(along float64) planning.Place {
			return planning.Place{Storey: p.Storey, X: ptr(p.P[0] + along), Y: ptr(p.P[1]), Height: ptr(z)}
		}
		cross(planning.Line{Type: "plumb:pipe", From: planning.End{Place: wall(-200)}, To: planning.End{Place: wall(200)}}, "found-1")
		return
	}
	t.Fatal("the example has no found line")
}

func segments(b *building.Building) (all []*building.Segment) {
	for _, s := range b.Systems {
		all = append(all, s.Segments...)
	}
	return all
}

func TestAPipeStaysInItsSystem(t *testing.T) {
	t.Parallel()
	files := house(t)
	system := func(f map[string][]byte, id string) string {
		b, _ := derive(t, f)
		for _, s := range b.Systems {
			if slices.ContainsFunc(s.Segments, func(g *building.Segment) bool { return g.ID == id }) {
				return s.Type
			}
		}
		return ""
	}
	pipe := planning.Line{Type: "plumb:pipe", System: "plumb:hot_water", Name: "to the sink",
		From: planning.End{Place: planning.Place{X: ptr(-3000), Y: ptr(1000)}}, To: planning.End{Place: planning.Place{X: ptr(-4000), Y: ptr(3000)}}}
	planned, done := apply(t, files, planning.Request{Line: &pipe})
	from, _ := ends(t, planned, done.Created[0])

	again := pipe
	again.ID, again.System, again.Name, again.Clear = done.Created[0], "", "", []string{"name"}
	again.From = planning.End{Node: from}
	redrawn, _ := apply(t, planned, planning.Request{Line: &again})
	if got := system(redrawn, again.ID); got != "plumb:hot_water" {
		t.Errorf("drawn again: %q", got)
	}
	if strings.Contains(string(redrawn["model/systems/planned-plumb-hot-water.yaml"]), "to the sink") {
		t.Error("the name was not emptied")
	}

	branch := planning.Line{Type: "plumb:pipe", From: planning.End{Node: from}, To: planning.End{Place: planning.Place{X: ptr(-5000), Y: ptr(1000)}}}
	joined, second := apply(t, planned, planning.Request{Line: &branch})
	if got := system(joined, second.Created[0]); got != "plumb:hot_water" {
		t.Errorf("a branch: %q", got)
	}
}

// A coordinate that is left out is not zero: the line would end up in the corner of the plot and look as if somebody
// had wanted it there.
func TestAPlaceWithoutCoordinatesIsRefused(t *testing.T) {
	files := house(t)
	b, g := derive(t, files)
	room := b.Room("r-kitchen")
	for name, c := range map[string]struct {
		place planning.Place
		ok    bool
	}{
		"nothing":             {planning.Place{}, false},
		"only y":              {planning.Place{Y: ptr(1000)}, false},
		"only x, in a room":   {planning.Place{Storey: "s-ground", X: ptr(1000), Height: ptr(300)}, false},
		"wall without along":  {planning.Place{Room: room.ID, Wall: room.Boundary[:2], Height: ptr(300)}, false},
		"room without height": {planning.Place{Storey: "s-ground", X: ptr(1000), Y: ptr(1000)}, false},
		"wall without height": {planning.Place{Room: room.ID, Wall: room.Boundary[:2], Along: ptr(500)}, false},
		"zero on purpose":     {planning.Place{X: ptr(0), Y: ptr(0)}, true},
		"at the corner":       {planning.Place{Room: room.ID, Wall: room.Boundary[:2], Along: ptr(0), Height: ptr(300)}, true},
	} {
		_, _, asDevice := planning.Apply(b, g.Geometry, files, planning.Request{Device: &planning.Device{Type: "elec:socket", Place: c.place}}, "2026-12-24")
		there := planning.Place{X: ptr(-4000), Y: ptr(3000)}
		_, _, onTheWay := planning.Apply(b, g.Geometry, files, planning.Request{Line: &planning.Line{Type: "elec:cable",
			From: planning.End{Place: there}, Via: []planning.Place{c.place}, To: planning.End{Place: planning.Place{X: ptr(-3000), Y: ptr(1000)}}}}, "2026-12-24")
		_, _, atTheStart := planning.Apply(b, g.Geometry, files, planning.Request{Line: &planning.Line{Type: "elec:cable",
			From: planning.End{Place: c.place}, To: planning.End{Place: there}}}, "2026-12-24")
		for where, err := range map[string]error{"device": asDevice, "via": onTheWay, "from": atTheStart} {
			if c.ok != (err == nil) {
				t.Errorf("%s, %s: %v", name, where, err)
			}
		}
	}
}

func TestRadioDataIsStoredWithItsSource(t *testing.T) {
	t.Parallel()
	files := house(t)
	power, gain, db := 17.04, 4.0, 11.0
	bands := []planning.RadioBand{{Band: "wlan_6", Power: &power, Gain: &gain}}
	x, y, storey := 0.0, 0.0, ""
	_, g := derive(t, files)
	for _, r := range g.Geometry.Rooms {
		if r.ID == "r-hall" {
			storey, x, y = r.Storey, r.Polygon[0][0]+600, r.Polygon[0][1]+600
		}
	}
	place := planning.Place{Storey: storey, X: &x, Y: &y, Height: ptr(2500)}
	files, done := apply(t, files, planning.Request{Device: &planning.Device{Type: "net:border_router", Place: place, RadioData: planning.RadioData{Bands: bands, Meant: "conducted", Source: "data sheet", Uplink: "radio"}}})
	id := done.Created[0]
	files, again := apply(t, files, planning.Request{Device: &planning.Device{Type: "net:radio_node", Place: place, RadioData: planning.RadioData{Same: id}}})
	props := func(id string) map[string]any {
		_, g := derive(t, files)
		for _, s := range g.Geometry.Systems {
			for _, n := range s.Nodes {
				if n.ID == id {
					return n.Props
				}
			}
		}
		return nil
	}
	for _, id := range []string{id, again.Created[0]} {
		if p := props(id); p["net.wlan_6_power"] != 17.0 || p["net.wlan_6_gain"] != 4.0 || p["net.radio_power_is"] != "conducted" || p["net.radio_source"] != "data sheet" {
			t.Errorf("%s: %v", id, p)
		}
	}
	// emptied: not known any more
	files, _ = apply(t, files, planning.Request{Radio: &planning.Radio{Device: id, RadioData: planning.RadioData{Bands: []planning.RadioBand{{Band: "wlan_6", Power: &power}}, Source: "data sheet"}}})
	if p := props(id); p["net.wlan_6_gain"] != nil || p["net.radio_power_is"] != nil || p["net.radio_uplink"] != "radio" {
		t.Errorf("%v", p)
	}
	sends := planning.RadioData{Bands: []planning.RadioBand{{Band: "wlan_5", Power: &power}}, Meant: "eirp", Source: "data sheet"}
	signal := planning.RadioSignal{Device: "n-ap-ground", Band: "wlan_5", Storey: storey, X: x, Y: y, Height: 1000, Signal: -60}
	measured := planning.Request{Radio: &planning.Radio{Measured: []planning.RadioSignal{signal, signal}}}
	refused(t, files, measured) // nobody has said what it sends with
	figures := planning.Radio{Device: "n-ap-ground", RadioData: sends}
	files, _ = apply(t, files, planning.Request{Radio: &figures})
	figures.Measured = measured.Radio.Measured
	refused(t, files, planning.Request{Radio: &figures}) // before or after the change?
	files, done = apply(t, files, measured)
	if len(done.Created) != 2 || done.Created[0] == done.Created[1] {
		t.Fatal(done)
	}
	b, _ := derive(t, files)
	count := func(b *building.Building) (n int) {
		for _, o := range b.Observations {
			if o.Kind == "signal" {
				n++
			}
		}
		return n
	}
	before := count(b)
	files, _ = apply(t, files, planning.Request{Radio: &planning.Radio{Forget: done.Created[:1]}})
	if b, _ = derive(t, files); count(b) != before-1 {
		t.Error("the signal is still there")
	}
	// a second of the same kind at once, and a signal of a device nobody can place
	loss := planning.RadioLoss{Barrier: "wall/x", Range: "5", DB: &db, Source: "data sheet"}
	refused(t, files, planning.Request{Radio: &planning.Radio{Losses: []planning.RadioLoss{loss, loss}}})
	i := slices.IndexFunc(b.Observations, func(o *observation.Observation) bool { return o.ID == done.Created[1] })
	if s := b.Observations[i].Sender; s == nil || s.Storey == "" || s.Height == nil || s.Radiated == nil || *s.Radiated != 17 {
		t.Errorf("where the device hung is not stored: %+v", s)
	}
	// a router that is there, as somebody says, and out again with its signals
	files, there := apply(t, files, planning.Request{Device: &planning.Device{Type: "net:access_point", Exists: true, Place: place, RadioData: sends}})
	signal.Device = there.Created[0]
	files, _ = apply(t, files, planning.Request{Radio: &planning.Radio{Measured: []planning.RadioSignal{signal}}})
	if b, _ = derive(t, files); b.Node(there.Created[0]).State == building.Planned {
		t.Error("what is there is planned")
	}
	before = count(b)
	files, _ = apply(t, files, planning.Request{Remove: there.Created})
	if b, _ = derive(t, files); b.Node(there.Created[0]) != nil || count(b) != before-1 {
		t.Error("the device or its signal is still there")
	}
	refused(t, files, planning.Request{Device: &planning.Device{Type: "elec:socket", Exists: true, Place: place}})
	refused(t, files, planning.Request{Remove: []string{"n-ap-ground"}})
	// more than the map can be computed from would make it fail for everybody
	full := *b
	for range 499 {
		full.Observations = append(full.Observations, &observation.Observation{Kind: observation.Signal})
	}
	if _, _, err := planning.Apply(&full, g.Geometry, files, planning.Request{Radio: &planning.Radio{Measured: []planning.RadioSignal{signal}}}, "2026-12-24"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Error("too many signals were taken", err)
	}
	files, _ = apply(t, files, planning.Request{Radio: &planning.Radio{Losses: []planning.RadioLoss{{Barrier: "wall/b-core", Range: "5", DB: &db, Source: "x"}, {Barrier: "wall/b-core", Range: "2.4", DB: &db, Source: "x"}}}})
	files, _ = apply(t, files, planning.Request{Radio: &planning.Radio{Losses: []planning.RadioLoss{{Barrier: "wall/b-core", Range: "5"}}}})
	if b, g = derive(t, files); len(b.RadioLosses) != 1 || b.RadioLosses[0].Range != "2.4" {
		t.Error("the wrong loss is there", b.RadioLosses)
	}
	planned := signal
	planned.Device = id
	outside := signal
	outside.X = -1e6
	loud := signal
	loud.Signal = 3
	huge := 99.0
	for name, r := range map[string]planning.Radio{
		"nothing":        {},
		"no source":      {Device: id, RadioData: planning.RadioData{Bands: bands}},
		"too strong":     {Device: id, RadioData: planning.RadioData{Source: "x", Bands: []planning.RadioBand{{Band: "wlan_5", Power: &huge}}}},
		"unknown band":   {Device: id, RadioData: planning.RadioData{Source: "x", Bands: []planning.RadioBand{{Band: "wlan_7", Power: &power}}}},
		"a socket":       {Device: "n-main-board", RadioData: planning.RadioData{Source: "x", Bands: bands}},
		"both":           {Device: id, RadioData: planning.RadioData{Same: again.Created[0], Bands: bands, Source: "x"}},
		"not there":      {Device: "n-none", RadioData: planning.RadioData{Source: "x", Bands: bands}},
		"loss, source":   {Losses: []planning.RadioLoss{{Barrier: "wall/b-core", Range: "5", DB: &db}}},
		"loss, range":    {Losses: []planning.RadioLoss{{Barrier: "wall/b-core", Range: "60", DB: &db, Source: "x"}}},
		"loss, too much": {Losses: []planning.RadioLoss{{Barrier: "wall/b-core", Range: "5", DB: &huge, Source: "x"}}},
		"only planned":   {Measured: []planning.RadioSignal{planned}},
		"in no room":     {Measured: []planning.RadioSignal{outside}},
		"above zero":     {Measured: []planning.RadioSignal{loud}},
		"no signal":      {Forget: []string{"o-none"}},
	} {
		if _, _, err := planning.Apply(b, g.Geometry, files, planning.Request{Radio: &r}, "2026-12-24"); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// A wall is named by its two corners, whatever door or window lies between them, and from either end.
func TestWallWithAWindow(t *testing.T) {
	t.Parallel()
	files := house(t)
	b, _ := derive(t, files)
	if n := len(b.Room("r-utility").Boundary); n != 6 {
		t.Fatalf("the utility room has %d points, so there is no window in its wall", n)
	}
	at := func(along float64, wall ...string) geometry.Point3 {
		out, done := apply(t, files, planning.Request{Device: &planning.Device{Type: "elec:socket",
			Place: planning.Place{Room: "r-utility", Wall: wall, Along: ptr(along), Height: ptr(300)}}})
		_, g := derive(t, out)
		return nodeOf(t, g, done.Created).Position
	}
	near := at(300, "p-utility-2", "p-utility-3")
	if whole, part := near, at(300, "p-utility-2", "p-utility-east-j1"); whole != part {
		t.Errorf("%v and %v", whole, part)
	}
	_, g := derive(t, files)
	var length float64
	{
		ends := map[string]geometry.Point2{}
		for _, p := range g.Geometry.Points {
			if p.X != nil && p.Y != nil {
				ends[p.ID] = geometry.Point2{*p.X, *p.Y}
			}
		}
		a, c := ends["p-utility-2"], ends["p-utility-3"]
		length = math.Hypot(a[0]-c[0], a[1]-c[1])
	}
	far := at(length-300, "p-utility-3", "p-utility-2")
	if math.Hypot(near[0]-far[0], near[1]-far[1]) > 1 {
		t.Errorf("from the other end: %v, not %v", far, near)
	}
	noPlace(t, files, planning.Place{Room: "r-utility", Wall: []string{"p-utility-1", "p-utility-3"}, Along: ptr(300), Height: ptr(300)},
		"no wall of the room", "p-utility-2 – p-utility-3")
	noPlace(t, files, planning.Place{Room: "r-utilty", Wall: []string{"p-utility-1", "p-utility-2"}, Along: ptr(300), Height: ptr(300)}, "r-utility")
	noPlace(t, files, planning.Place{Storey: "s-first", X: ptr(0), Y: ptr(0), Height: ptr(300)}, "s-ground, s-upper")
}

func nodeOf(t *testing.T, g *geometry.Result, ids []string) *geometry.Node {
	t.Helper()
	for _, s := range g.Geometry.Systems {
		for _, n := range s.Nodes {
			if slices.Contains(ids, n.ID) {
				return n
			}
		}
	}
	t.Fatalf("no device of %v", ids)
	return nil
}

func noPlace(t *testing.T, files map[string][]byte, place planning.Place, wants ...string) {
	t.Helper()
	b, g := derive(t, files)
	_, _, err := planning.Apply(b, g.Geometry, files, planning.Request{Device: &planning.Device{Type: "elec:socket", Place: place}}, "2026-12-24")
	for _, want := range wants {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, without %q", place, err, want)
		}
	}
}

// The height of a device outside was dropped without a word, and it stood on the ground.
func TestHeightOutside(t *testing.T) {
	t.Parallel()
	files := house(t)
	_, g := derive(t, files)
	i := slices.IndexFunc(g.Geometry.Points, func(p *geometry.Point) bool { return p.ID == "p-apple" })
	x, y := g.Geometry.Points[i].X, g.Geometry.Points[i].Y
	stand := func(height *float64) (map[string][]byte, planning.Done, *geometry.Node) {
		out, done := apply(t, files, planning.Request{Device: &planning.Device{Type: "hvac:heat_pump", Place: planning.Place{X: x, Y: y, Height: height}}})
		_, g := derive(t, out)
		return out, done, nodeOf(t, g, done.Created)
	}
	_, _, low := stand(nil)
	out, done, high := stand(ptr(2500))
	if got := high.Position[2] - low.Position[2]; got != 2500 {
		t.Errorf("%g mm above the ground", got)
	}
	device := high.ID
	built, _ := apply(t, out, planning.Request{Built: done.Created, Measured: []planning.Measure{{Point: device, Height: ptr(2300)}}})
	_, r := derive(t, built)
	if got := nodeOf(t, r, []string{device}).Position[2] - low.Position[2]; got != 2300 {
		t.Errorf("built %g mm above the ground", got)
	}
	noPlace(t, files, planning.Place{X: x, Y: y, Height: ptr(-500)}, "give depth")
	noPlace(t, files, planning.Place{X: x, Y: y, Depth: ptr(-2500)}, "give height")
	noPlace(t, files, planning.Place{X: x, Y: y, Height: ptr(500), Depth: ptr(500)}, "not both")
	noPlace(t, files, planning.Place{Room: "r-utility", Wall: []string{"p-utility-1", "p-utility-2"}, Along: ptr(300), Height: ptr(300), Depth: ptr(10)}, "below the ground")
	b, g := derive(t, files)
	_, _, err := planning.Apply(b, g.Geometry, files, planning.Request{Line: &planning.Line{Type: "elec:cable",
		From: planning.End{Place: planning.Place{X: x, Y: y}}, Via: []planning.Place{{X: ptr(*x + 1000), Y: y, Height: ptr(500)}},
		To: planning.End{Place: planning.Place{X: ptr(*x + 2000), Y: y}}}}, "2026-12-24")
	if err == nil || !strings.Contains(err.Error(), "point 1") {
		t.Errorf("a line above the ground: %v", err)
	}
}

// Threat: a planned device that is linked to another program can never be dropped again.
func TestADroppedDeviceTakesItsLinkAlong(t *testing.T) {
	t.Parallel()
	files := house(t)
	b, _ := derive(t, files)
	files, done := apply(t, files, planning.Request{Device: &planning.Device{Type: "elec:socket", Name: "Socket", Place: wall(b, "r-kitchen", 500, 300)}})
	const links = "model/bindings/test.yaml"
	files[links] = []byte("bindings:\n  - {target: \"" + done.Created[0] + "\", entity: \"switch.new\", role: \"state\"}\n  - {target: \"r-kitchen\", entity: \"sensor.old\", role: \"state\"}\n")
	files, _ = apply(t, files, planning.Request{Remove: done.Created})
	after, _ := derive(t, files)
	if after.Node(done.Created[0]) != nil || strings.Contains(string(files[links]), "switch.new") || !strings.Contains(string(files[links]), "sensor.old") {
		t.Errorf("%s", files[links])
	}
}

// The system a planned line came with goes when it holds nothing any more, and its link too.
func TestAnEmptySystemTakesItsLinkAlong(t *testing.T) {
	t.Parallel()
	files := house(t)
	b, _ := derive(t, files)
	files, done := apply(t, files, planning.Request{Device: &planning.Device{Type: "plumb:wc", Name: "Toilet", Place: wall(b, "r-kitchen", 500, 300)}})
	var system string
	for name, data := range files {
		if strings.HasPrefix(name, "model/systems/planned-") && strings.Contains(string(data), done.Created[0]) {
			_, rest, _ := strings.Cut(string(data), `id: "sys-`)
			id, _, _ := strings.Cut(rest, `"`)
			system = "sys-" + id
		}
	}
	if system == "" {
		t.Fatal("it went into a system that was there")
	}
	files["model/bindings/test.yaml"] = []byte("bindings:\n  - {target: \"" + system + "\", entity: \"sensor.toilet\", role: \"state\"}\n")
	files, _ = apply(t, files, planning.Request{Remove: done.Created})
	if derive(t, files); strings.Contains(string(files["model/bindings/test.yaml"]), "sensor.toilet") {
		t.Error("the link is left")
	}
}
