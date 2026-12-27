package quantity_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/houses"
	"github.com/layer87-labs/nosquare/property"
	"github.com/layer87-labs/nosquare/quantity"
	"github.com/layer87-labs/nosquare/storage"
)

func house(t testing.TB) *storage.Memory {
	return example(t, "terraced-house")
}

func example(t testing.TB, name string) *storage.Memory {
	t.Helper()
	root := os.DirFS("../examples/" + name)
	files := map[string][]byte{}
	err := fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files[path], err = fs.ReadFile(root, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return storage.NewMemory(files)
}

func load(t testing.TB, store building.Reader) (*building.Building, *geometry.Result) {
	t.Helper()
	return houses.Derive(t, store)
}

func count(t *testing.T, sel quantity.Selection) (*quantity.List, map[string]float64) {
	t.Helper()
	b, g := load(t, house(t))
	list, err := quantity.Of(b, g, sel, "en")
	if err != nil {
		t.Fatal(err)
	}
	sums := map[string]float64{}
	for _, l := range list.Lines {
		sums[l.Type] += l.Count
		if l.Type == "frame" {
			sums[l.Details[0]] += l.Count
		}
		if l.Basis.Measured+l.Basis.Plan+l.Basis.Assumed != l.Count && l.Unit == "pcs" {
			t.Errorf("line %d: the basis %+v does not add up to %v", l.Number, l.Basis, l.Count)
		}
	}
	return list, sums
}

func gaps(l *quantity.List) []string {
	var result []string
	for _, g := range l.Gaps {
		result = append(result, g.Text)
	}
	return result
}

// Placed nodes and counted entries make one total, and what is not recorded is said.
func TestTerracedHouse(t *testing.T) {
	list, sums := count(t, quantity.Selection{})
	for kind, want := range map[string]float64{
		"core:window": 9, "core:door": 9, "elec:socket": 24, "elec:switch": 7, "3 gangs": 1, "2 gangs": 3, "1 gang": 25, "hvac:radiator": 9,
	} {
		if sums[kind] != want {
			t.Errorf("%s: %v, want %v", kind, sums[kind], want)
		}
	}
	want := []string{
		"Window: Frame not recorded for 6 of 9",
		"Socket: Socket kind not recorded for 15 of 24",
		"Switch: Switch kind not recorded for 4 of 7",
		"Data outlet: Outlet kind not recorded for 2 of 2",
	}
	for _, text := range want {
		if !slices.Contains(gaps(list), text) {
			t.Errorf("gap %q is missing in %q", text, gaps(list))
		}
	}
}

// The front door opens into the corridor, seen from there its hinges are on the right. The pair of sashes of a window
// is named from left to right.
func TestSideOfTheHinges(t *testing.T) {
	list, _ := count(t, quantity.Selection{Room: "r-corridor", Types: []string{"door"}})
	if len(list.Lines) == 0 || !slices.ContainsFunc(list.Lines, func(l quantity.Line) bool {
		return l.SizeText("en") == "101 × 208 cm (structural opening)" && slices.Equal(l.Details, []string{"hinges right"})
	}) {
		t.Errorf("front door: %+v", list.Lines)
	}
	list, _ = count(t, quantity.Selection{Room: "r-kitchen", Types: []string{"window"}})
	want := []string{"2 sashes: Turn, hinges left | Turn, hinges right", "Glazing: Single", "Frame: Wood"}
	if len(list.Lines) != 1 || !slices.Equal(list.Lines[0].Details, want) {
		t.Errorf("kitchen window: %+v", list.Lines)
	}
}

func TestSelection(t *testing.T) {
	list, sums := count(t, quantity.Selection{Storey: "s-ground", Types: []string{"window"}})
	if sums["core:window"] != 4 || len(sums) != 1 {
		t.Errorf("windows on the ground floor: %v", sums)
	}
	if !slices.Contains(list.Notes, "Sizes to be checked by the supplier on site before ordering.") {
		t.Errorf("notes: %q", list.Notes)
	}
	_, sums = count(t, quantity.Selection{Where: []property.Setting{{Key: "core.switch_kind", Value: "series"}}})
	if sums["elec:switch"] != 2 || len(sums) != 1 {
		t.Errorf("double rockers: %v", sums)
	}
}

func TestSetFittings(t *testing.T) {
	store := house(t)
	set := func(f building.Fitting) ([]building.Fitting, error) {
		b, _ := load(t, store)
		return b.SetFittings(t.Context(), store, []building.Fitting{f})
	}
	entry := building.Fitting{Type: "elec:socket", Room: "r-studio", Count: 3, Gangs: 2}
	first, err := set(entry)
	if err != nil || first[0].ID != "fit-studio-socket" {
		t.Fatal(first, err)
	}
	entry.Count = 4 // the same thing again says how many there are, it does not add
	if again, err := set(entry); err != nil || again[0].ID != "fit-studio-socket" {
		t.Fatal(again, err)
	}
	b, _ := load(t, store)
	if n := len(b.Fittings); n != 3 || b.Fittings[2].Count != 4 {
		t.Fatalf("%+v", b.Fittings)
	}
	entry.Count = 0
	if _, err := set(entry); err != nil {
		t.Fatal(err)
	}
	if b, _ := load(t, store); len(b.Fittings) != 2 {
		t.Fatalf("not removed: %+v", b.Fittings)
	}
	for name, bad := range map[string]building.Fitting{
		"no such room":   {Type: "elec:socket", Room: "r-nowhere", Count: 1},
		"no frame":       {Type: "hvac:radiator", Room: "r-studio", Count: 1, Gangs: 2},
		"too many":       {Type: "elec:socket", Room: "r-studio", Count: 1001},
		"not a type":     {Type: "socket", Room: "r-studio", Count: 1},
		"unknown source": {Type: "elec:socket", Room: "r-studio", Count: 1, Source: "guess"},
	} {
		if _, err := set(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if b, _ := load(t, store); len(b.Fittings) != 2 {
		t.Fatalf("a refused entry was kept: %+v", b.Fittings)
	}
}

// What people typed never becomes a formula in a spreadsheet.
func TestTables(t *testing.T) {
	list := &quantity.List{Lang: "en", Lines: []quantity.Line{{Number: 1, Group: quantity.Other, Name: `=HYPERLINK("x")`,
		Details: []string{"@cmd", "<b>&"}, Count: 2, Unit: "pcs", Places: []quantity.Place{{Name: "+1", Count: 2}}}}}
	var table bytes.Buffer
	if err := list.WriteCSV(&table); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&table).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if rows[1][2] != `'=HYPERLINK("x")` || rows[1][4] != "'@cmd; <b>&" || rows[1][7] != "'+1: 2" {
		t.Errorf("%q", rows[1])
	}
	var first, second bytes.Buffer
	if err := list.WriteXLSX(&first); err != nil {
		t.Fatal(err)
	}
	if err := list.WriteXLSX(&second); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Error("the same list gives other bytes")
	}
	z, err := zip.NewReader(bytes.NewReader(first.Bytes()), int64(first.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "<f>") {
			t.Error("the workbook has a formula")
		}
		for decoder := xml.NewDecoder(bytes.NewReader(data)); ; {
			if _, err := decoder.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
	}
}

func TestParse(t *testing.T) {
	b, _ := load(t, house(t))
	type entry struct {
		kind, room   string
		count, gangs int
		detail       any
	}
	for text, want := range map[string][]entry{
		"kitchen: three double sockets, one double rocker": {{"elec:socket", "r-kitchen", 3, 2, nil}, {"elec:switch", "r-kitchen", 1, 0, "series"}},
		"Küche: 3 Doppelsteckdosen und eine Doppelwippe.":  {{"elec:socket", "r-kitchen", 3, 2, nil}, {"elec:switch", "r-kitchen", 1, 0, "series"}},
		"in the kitchen there are two radiators":           {{"hvac:radiator", "r-kitchen", 2, 0, nil}},
		"two data outlets in the studio":                   {{"net:outlet", "r-studio", 2, 0, "data"}},
		"one smoke detector in the kitchen":                {{"elec:detector", "r-kitchen", 1, 0, "smoke"}},
		"Küche: 1 Rauchmelder":                             {{"elec:detector", "r-kitchen", 1, 0, "smoke"}},
	} {
		p := quantity.Parse(text, b)
		if p == nil || p.Ask("en") != "" {
			t.Errorf("%q: %+v", text, p)
			continue
		}
		var got []entry
		for _, f := range p.Entries {
			e := entry{f.Type, f.Room, f.Count, f.Gangs, nil}
			for _, value := range f.Props {
				e.detail = value
			}
			got = append(got, e)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	for text, ask := range map[string]string{
		"kitchen: two sockets, one thingamajig": "I did not understand: one thingamajig. What is it?",
		"three sockets":                         "In which room?",
	} {
		if p := quantity.Parse(text, b); p == nil || p.Ask("en") != ask || (ask != "In which room?" && len(p.Entries) > 0) {
			t.Errorf("%q: %+v", text, p)
		}
	}
	// sentences about other things are left to the other parsers
	for _, text := range []string{"all windows in the kitchen are double glazed", "kitchen: width three meters", "wall one 3.45", ""} {
		if p := quantity.Parse(text, b); p != nil {
			t.Errorf("%q: %+v", text, p)
		}
	}
}

func FuzzParse(f *testing.F) {
	b, _ := load(f, house(f))
	f.Add("kitchen: three double sockets, one double rocker")
	f.Add("in the : 9999999999999999999 x and and")
	f.Fuzz(func(t *testing.T, text string) {
		p := quantity.Parse(text, b)
		if p == nil {
			return
		}
		for _, e := range p.Entries {
			if e.Count < 1 || e.Count > building.MaxCount || e.Type == "" {
				t.Fatalf("%q gives %+v", text, e)
			}
		}
	})
}

// A line names what it counts, so that a page can show it; what was only counted has no place.
func TestObjectsOfALine(t *testing.T) {
	list, _ := count(t, quantity.Selection{Room: "r-corridor", Types: []string{"door", "socket"}})
	for _, l := range list.Lines {
		switch {
		case l.Type == "core:door" && l.SizeText("en") == "101 × 208 cm (structural opening)":
			if !slices.Equal(l.Objects, []string{"op-front-door"}) {
				t.Errorf("front door: %q", l.Objects)
			}
		case l.Type == "elec:socket":
			if l.Objects == nil || len(l.Objects) != 0 || l.Count != 6 {
				t.Errorf("counted sockets: %q, %v", l.Objects, l.Count)
			}
		}
	}
	list, _ = count(t, quantity.Selection{Room: "r-parlour", Types: []string{"switch", "frames"}})
	for _, l := range list.Lines {
		if l.Type == "frame" && l.Details[0] == "3 gangs" && !slices.Equal(l.Objects, []string{"n-parlour-frame-1", "n-parlour-frame-2", "n-parlour-frame-3"}) {
			t.Errorf("frame of three: %q", l.Objects)
		}
	}
}

// "How many" comes first, also storey by storey, and a kind nobody recorded is said in the line and comes last.
func TestTotals(t *testing.T) {
	list, _ := count(t, quantity.Selection{Types: []string{"window", "socket"}})
	var got []string
	for _, total := range list.Totals {
		got = append(got, total.Heading("en")+" / "+total.ByStorey("en"))
	}
	want := []string{"Windows: 9 / Ground floor 4, Upper floor 5", "Sockets: 24 / Ground floor 15, Upper floor 6, Attic 3"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	last := list.Lines[len(list.Lines)-1]
	if !last.Unrecorded || !slices.Equal(last.Details, []string{"kind not recorded"}) || last.Count != 15 {
		t.Errorf("last line: %+v", last)
	}
}

// surface gives the value of one kind of surface room by room.
func surface(t *testing.T, name, kind string) map[string]float64 {
	t.Helper()
	b, g := load(t, example(t, name))
	list, err := quantity.Of(b, g, quantity.Selection{Types: []string{kind}}, "en")
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]float64{}
	for _, l := range list.Lines {
		if l.Type != kind {
			t.Errorf("asked for %s, got %s", kind, l.Type)
		}
		for _, p := range l.Places {
			result[p.Room] = p.Count
		}
	}
	return result
}

// Values counted by hand from the geometry of the examples: under a slope the walls follow the ceiling edge by edge.
func TestSurfaces(t *testing.T) {
	for _, x := range []struct {
		example, kind string
		want          map[string]float64
	}{
		{"detached-house", "wall", map[string]float64{"r-bedroom": 30.24, "r-child-1": 30.44, "r-child-2": 24.38, "r-landing": 22, "r-bath": 26.48}},
		// the studio floor slopes by 52 mm, which counts: with the floor taken at one corner it would be 29.28
		{"terraced-house", "wall", map[string]float64{"r-studio": 28.66, "r-storage": 21.92, "r-parlour": 31.25}},
		// 17.75 m round the living room less its door, and 4.02 m of windows that reach the floor
		{"detached-house", "skirting", map[string]float64{"r-living": 13.73}},
		{"detached-house", "floor", map[string]float64{"r-living": 24.29}},
		// the threshold of the kitchen door is 102 mm above the hall side and 3 mm above the kitchen floor
		{"terraced-house", "skirting", map[string]float64{"r-kitchen": 10.68}},
	} {
		got := surface(t, x.example, x.kind)
		for room, want := range x.want {
			if got[room] != want {
				t.Errorf("%s of %s in %s: %v, want %v", x.kind, room, x.example, got[room], want)
			}
		}
	}
}

func TestUnknownType(t *testing.T) {
	b, g := load(t, house(t))
	for _, name := range []string{"sokcet", "walls", "elec:nothing"} {
		if _, err := quantity.Of(b, g, quantity.Selection{Types: []string{name}}, "en"); err == nil {
			t.Errorf("%q gives a list", name)
		}
	}
}

// A KNX push button sits in a cover frame like a switch, unless somebody says it has none.
func TestPushButtonFrames(t *testing.T) {
	store := example(t, "detached-house")
	frames := func() float64 {
		b, g := load(t, store)
		list, err := quantity.Of(b, g, quantity.Selection{Types: []string{"frame"}}, "en")
		if err != nil {
			t.Fatal(err)
		}
		return list.Totals[0].Count
	}
	if n := frames(); n != 41 {
		t.Errorf("%v frames, want 41", n)
	}
	b, _ := load(t, store)
	for _, f := range []building.Fitting{
		{Type: "net:knx_push_button", Room: "r-hall", Count: 2},
		{Type: "net:knx_push_button", Room: "r-study", Count: 5, Props: map[string]any{"core.cover_frame": false}},
	} {
		if _, err := b.SetFittings(t.Context(), store, []building.Fitting{f}); err != nil {
			t.Fatal(err)
		}
		b, _ = load(t, store)
	}
	if n := frames(); n != 43 {
		t.Errorf("%v frames, want 43", n)
	}
}

// By hand: two gutters of 11.07 m with 16 brackets each, two downpipes of 3.96 m with two bends and 3 brackets each.
func TestGuttersAndDownpipes(t *testing.T) {
	b, g := load(t, example(t, "detached-house"))
	for kind, want := range map[string]struct {
		unit  string
		count float64
	}{
		"plumb:gutter": {"m", 22.14}, "plumb:gutter_bracket": {"pcs", 32},
		"plumb:rain_pipe": {"m", 7.92}, "plumb:rain_pipe_bracket": {"pcs", 6}, "plumb:rain_pipe_bend": {"pcs", 4},
	} {
		list, err := quantity.Of(b, g, quantity.Selection{Types: []string{kind}}, "en")
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Totals) != 1 || list.Totals[0].Unit != want.unit || math.Abs(list.Totals[0].Count-want.count) > 0.03 {
			t.Errorf("%s: %+v, want %v %s", kind, list.Totals, want.count, want.unit)
		}
		// nobody recorded the way of the downpipes, so their bends are assumed
		if assumed := list.Lines[0].Basis.Assumed > 0; assumed != (kind == "plumb:rain_pipe_bend") {
			t.Errorf("%s: %+v", kind, list.Lines[0].Basis)
		}
	}
	// one that is led over a point of the plot still counts once
	store := example(t, "detached-house")
	const file = "model/systems/rain-water.yaml"
	in, err := store.Open(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(in)
	if err != nil {
		t.Fatal(err)
	}
	const pipe = "    to: \"n-downpipe/in\"\n    route: []"
	if !bytes.Contains(text, []byte(pipe)) {
		t.Fatal("no downpipe without a route")
	}
	if err := store.Write(t.Context(), file, bytes.Replace(text, []byte(pipe), []byte("    to: \"n-downpipe/in\"\n    route: [{via: \"p-rain-1\"}]"), 1)); err != nil {
		t.Fatal(err)
	}
	b, g = load(t, store)
	list, err := quantity.Of(b, g, quantity.Selection{Types: []string{"plumb:rain_pipe"}}, "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list.Lines {
		if x.Group != quantity.Plumbing {
			t.Errorf("counted again: %+v", x)
		}
	}
}

func TestRoofWindowsAndSolarPanels(t *testing.T) {
	b, g := load(t, example(t, "detached-house"))
	count := func(kind string) (n float64, lines []quantity.Line) {
		list, err := quantity.Of(b, g, quantity.Selection{Types: []string{kind}}, "en")
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list.Lines {
			n += x.Count
		}
		return n, list.Lines
	}
	n, lines := count("core:roof_window")
	if n != 3 || len(lines) != 2 { // 66 × 118 twice, 55 × 78 once
		t.Errorf("%v roof windows in %+v", n, lines)
	}
	n, lines = count("core:solar_panels")
	if n != 25 || len(lines) != 1 || !slices.Contains(lines[0].Details, "1134 × 1762 mm") || !slices.Contains(lines[0].Details, "planned") {
		t.Errorf("%v panels in %+v", n, lines)
	}
}

func TestCampus(t *testing.T) {
	b, g := load(t, example(t, "office"))
	list, err := quantity.Of(b, g, quantity.Selection{}, "en")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, l := range list.Lines {
		if l.Group == quantity.Outdoors {
			got[l.Type+" "+strings.Join(l.Details, ", ")] += l.Count
		}
	}
	for what, want := range map[string]float64{
		"site:parking Reserved for: Charging": 8, "site:parking Reserved for: Disabled persons": 2, "site:parking ": 15, "elec:charging_post ": 4,
		"elec:charging_post planned": 3, "core:table ": 5, "site:gate Opens: Barrier": 1,
	} {
		if got[what] != want {
			t.Errorf("%s: %v, want %v", what, got[what], want)
		}
	}
	for what := range got {
		if strings.HasPrefix(what, geometry.VehicleType) {
			t.Error("a parked car is on the list")
		}
	}
}

func TestStepsAndBanksOutside(t *testing.T) {
	b, r := houses.Slope(t).Derive()
	list, err := quantity.Of(b, r, quantity.Selection{}, "en")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]quantity.Line{}
	for _, l := range list.Lines {
		got[l.Type] = l
	}
	if l := got["site:steps"]; l.Count != 15 || l.Unit != "pcs" {
		t.Errorf("%+v", l)
	}
	if l := got["site:bank"]; l.Count != 11 || l.Unit != "m" || !slices.Contains(l.Details, "height 267 cm") {
		t.Errorf("%+v", l)
	}
}

func TestAnOldDrivewayIsCountedBesideANewOne(t *testing.T) {
	const old = `  - {id: "e-drive", type: "site:driveway", outline: [p-e1, p-e2, p-e3, p-e4], name: "Driveway"}`
	h := houses.Slope(t)
	h.Edit("model/plot.yaml", old, old+"\n"+`  - {id: "e-new", type: "site:driveway", state: "planned", outline: [p-e1, p-e2, p-e3, p-e4]}`)
	b, r := h.Derive()
	list, err := quantity.Of(b, r, quantity.Selection{}, "en")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, l := range list.Lines {
		if l.Type == "site:driveway" {
			got[l.Objects[0]] = l.Count
		}
	}
	if len(got) != 2 || got["e-drive"] != got["e-new"] || got["e-drive"] < 33 {
		t.Errorf("%v", got)
	}
}

func TestAPlannedShutterIsNotCountedAsOneThatIsThere(t *testing.T) {
	h := houses.Example(t, "detached-house")
	for param, value := range map[string]string{"core.shutter": "roller", "core.shutter_state": "planned"} {
		h.Add(houses.Row{"kind": "property", "target": "op-kitchen-south", "param": param, "value": value})
	}
	h.Add(houses.Row{"kind": "property", "target": "op-kitchen-east", "param": "core.shutter", "value": "roller"})
	b, g := load(t, h)
	list, err := quantity.Of(b, g, quantity.Selection{}, "en")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, l := range list.Lines {
		if len(l.Objects) == 1 && strings.HasPrefix(l.Objects[0], "op-kitchen-") {
			found[l.Objects[0]] = strings.Join(l.Details, "; ")
		}
	}
	if south, east := found["op-kitchen-south"], found["op-kitchen-east"]; !strings.Contains(south, "Roller shutter (planned)") ||
		!strings.Contains(east, "Roller shutter") || strings.Contains(east, "planned") {
		t.Errorf("%q", found)
	}
}

// Threat: somebody buys as much cable as the straight line is long, once it is recorded as built.
func TestAStraightCableIsNamed(t *testing.T) {
	store := example(t, "detached-house")
	const file, size, path = "model/systems/circuit-shed.yaml", `props: {elec.cable: "NYM-J 3x2.5", `, "straight line only, way not drawn yet"
	in, err := store.Open(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(in)
	if err != nil {
		t.Fatal(err)
	}
	cables := func() *quantity.List {
		b, g := load(t, store)
		list, err := quantity.Of(b, g, quantity.Selection{Types: []string{"elec:cable"}}, "en")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if list := cables(); len(list.Notes) != 0 {
		t.Errorf("%q", list.Notes)
	}
	if err := store.Write(t.Context(), file, bytes.Replace(text, []byte(size), []byte(size+"core.way_not_drawn: true, "), 1)); err != nil {
		t.Fatal(err)
	}
	list, marked := cables(), 0
	for _, l := range list.Lines {
		if slices.Contains(l.Details, path) {
			marked++
		}
	}
	if marked != 1 || !slices.Equal(list.Notes, []string{"Cable: 3.82 m of the sum are a straight line only. Nobody has drawn the way yet, so more is needed."}) {
		t.Errorf("%d lines, %q", marked, list.Notes)
	}
}

func TestLayersOfARoof(t *testing.T) {
	b, g := load(t, house(t))
	list, err := quantity.Of(b, g, quantity.Selection{Types: []string{"roof"}}, "en")
	if err != nil {
		t.Fatal(err)
	}
	details := map[string][]string{}
	for _, l := range list.Lines {
		details[l.Name] = l.Details
		if l.Group == quantity.Roofs && l.Count != 82.41 {
			t.Errorf("%s: %v m²", l.Name, l.Count)
		}
	}
	for name, want := range map[string][]string{
		"Rafters: Spruce":                {"140 mm thick (measured)", "90 mm wide, every 720 mm", "between them: Wood fibre"},
		"Battens: Spruce":                {"24 mm thick (stated)", "not known: width, spacing", "between them: Air"},
		"Membrane: Vapour control layer": {"thickness not known"},
	} {
		if !slices.Equal(details[name], want) {
			t.Errorf("%s: %q, want %q", name, details[name], want)
		}
	}
	for _, total := range list.Totals {
		if total.Group == quantity.Roofs && total.Count != 82.41 {
			t.Errorf("seven layers of one roof are not %v m² of roof", total.Count)
		}
	}
	if want := "Pitched roof: the layers add up to 250 mm, recorded for the whole are 250 mm (plan)."; !slices.Contains(list.Notes, want) {
		t.Errorf("no %q in %q", want, list.Notes)
	}
	if len(list.Gaps) != 0 {
		t.Errorf("a membrane without a thickness is no gap: %v", gaps(list))
	}
}

// The roof of the detached house without its three windows.
func TestLayersOfARoofEndAtItsWindows(t *testing.T) {
	store := example(t, "detached-house")
	add := func(name, old, new string) {
		file, err := store.Open(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Write(t.Context(), name, bytes.Replace(data, []byte(old), []byte(new), 1)); err != nil {
			t.Fatal(err)
		}
	}
	add("model/building.yaml", "build_ups:\n", "build_ups:\n  - {id: \"b-roof\", name: \"Roof\", layers: [{id: \"tiles\", function: \"covering\", material: \"clay tiles\"}]}\n")
	add("model/elements/roof.yaml", `type: "core:roof"`, "type: \"core:roof\"\n    build_up: \"b-roof\"")
	b, g := load(t, store)
	whole, windows := 0.0, 0.0
	for _, p := range g.Geometry.Roofs[0].Planes {
		whole += p.Area
	}
	for _, e := range g.Geometry.Elements {
		if e.Type == geometry.RoofWindowType {
			windows += e.Size[0] * e.Size[1] / 1e6
		}
	}
	list, err := quantity.Of(b, g, quantity.Selection{Types: []string{"roof"}}, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Lines) != 1 || windows < 1 || math.Abs(list.Lines[0].Count-(whole-windows)) > 0.03 {
		t.Errorf("%+v, want %v without %v m²", list.Lines, whole, windows)
	}
}

func TestGlassInADoorIsNamedAndItsSizeAskedFor(t *testing.T) {
	const gap = "Door: size of the glass not recorded for 1 of 1"
	said := func(rows ...houses.Row) *quantity.List {
		h := houses.Example(t, "detached-house")
		h.Add(rows...)
		b, r := h.Derive()
		list, err := quantity.Of(b, r, quantity.Selection{Room: "r-study", Types: []string{"door"}}, "en")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	row := func(key, value string) houses.Row {
		return houses.Row{"kind": "property", "target": "op-study-door", "param": key, "value": value}
	}
	for _, c := range []struct {
		rows    []houses.Row
		missing bool
	}{
		{nil, false},
		{[]houses.Row{row("core.glazing", "double")}, true},
		{[]houses.Row{row("core.door_glass", "part")}, true},
		{[]houses.Row{row("core.door_glass", "full")}, false},
		{[]houses.Row{row("core.glazing", "double"), row("core.door_glass", "none")}, false},
	} {
		if slices.Contains(gaps(said(c.rows...)), gap) != c.missing {
			t.Errorf("%v: %q", c.rows, gaps(said(c.rows...)))
		}
	}
}

func TestDetectorsAndDoubleBasins(t *testing.T) {
	list := func(rows ...houses.Row) *quantity.List {
		h := houses.Example(t, "detached-house")
		h.Edit("model/systems/circuit-lights.yaml", "    type: \"elec:luminaire\"", "    type: \"elec:detector\"")
		h.Add(rows...)
		b, r := h.Derive()
		list, err := quantity.Of(b, r, quantity.Selection{Types: []string{"elec:detector", "plumb:basin"}}, "en")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	details := func(l *quantity.List, kind string) (result []string) {
		for _, x := range l.Lines {
			if x.Type == kind {
				result = append(result, x.Details...)
			}
		}
		return result
	}
	silent := list()
	if !slices.Contains(gaps(silent), "Detector: Detects not recorded for 12 of 12") {
		t.Errorf("gaps: %q", gaps(silent))
	}
	for _, x := range details(silent, "plumb:basin") {
		if strings.HasPrefix(x, "Bowls") || strings.HasPrefix(x, "Taps") {
			t.Errorf("nobody counted them, but the list says %q", x)
		}
	}
	double := details(list(
		houses.Row{"kind": "property", "target": "n-basin-shower", "param": "plumb.bowls", "value": 2},
		houses.Row{"kind": "property", "target": "n-basin-shower", "param": "plumb.taps", "value": 2}), "plumb:basin")
	if !slices.Contains(double, "Bowls: 2") || !slices.Contains(double, "Taps: 2") {
		t.Errorf("double washbasin: %q", double)
	}
}
