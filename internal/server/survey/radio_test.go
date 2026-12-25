package survey

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/radio"
	"github.com/layer87-labs/nosquare/registry"
)

func reach(t *testing.T, p *Pool, files map[string][]byte, args string) RadioAnswer {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolRadio, Args: []byte(args), Language: "en"})
	var a RadioAnswer
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// changed stores one change of the plan, as the browser does.
func changed(t *testing.T, p *Pool, files map[string][]byte, args string) map[string][]byte {
	t.Helper()
	r, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolPlanning, Args: []byte(args), Language: "en", By: "Ada", Time: "2026-12-24T10:00:00+00:00", Confirmed: true}})
	if err != nil {
		t.Fatalf("%s: %v", args, err)
	}
	if len(r.Files) == 0 {
		t.Fatalf("%s: nothing changed: %s", args, r.Answer)
	}
	return r.Files
}

func TestHowFarTheNetworkOfTheOfficeReaches(t *testing.T) {
	p, files := pool(usual()), example(t, "office")
	delete(files, "derived/geometry.json")
	begin := time.Now()
	a := reach(t, p, files, `{"storey":"s-level-1","band":"wlan_5"}`)
	t.Log("one request took", time.Since(begin))
	if a.Shares == nil || a.Shares.Good < 0.3 || a.Shares.Unknown == 0 || !strings.Contains(a.Note, "estimate") {
		t.Fatalf("%+v %q", a.Shares, a.Note)
	}
	for _, k := range a.Kinds {
		if k.ID == "wall/b-wet" && (k.Loss != nil || k.Open == 0) {
			t.Errorf("a wall nobody has said anything about: %+v", k)
		}
		if k.ID == "wall/b-core" && (k.Loss == nil || *k.Loss != 24 || !strings.Contains(k.Source, "invented")) {
			t.Errorf("concrete: %+v", k)
		}
	}
	if len(a.Storeys) != 3 || a.Storeys[2].Now == nil || a.Map != nil {
		t.Errorf("storeys %+v", a.Storeys)
	}
	// trying a place stores nothing and changes only the numbers with the plan
	a = reach(t, p, files, `{"storey":"s-level-1","band":"wlan_5","good":-50}`)
	tried := reach(t, p, files, `{"storey":"s-level-1","band":"wlan_5","good":-50,"try":[{"name":"A","storey":"s-level-1","x":36000,"y":22000,"height":2600,"power_is":"eirp","bands":[{"band":"wlan_5","power":20}]}]}`)
	if tried.Shares.Good <= a.Shares.Good || tried.Storeys[1].Planned == nil || tried.Storeys[1].Planned.Good <= tried.Storeys[1].Now.Good || *tried.Storeys[1].Now != *a.Storeys[1].Now {
		t.Errorf("with one more: %+v, before %+v", tried.Shares, a.Shares)
	}
	for _, bad := range []string{`{"storey":"nowhere"}`, `{"band":"wlan_7"}`, `{"good":-90,"weak":-70}`, `{"height":-1}`, `{"at":[1]}`,
		`{"try":[{"storey":"s-level-1","x":-90000,"y":0,"height":1,"bands":[]}]}`} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRadio, Args: []byte(bad), Language: "en"}}); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
	// Threat: a request that costs more than any other.
	var many []string
	for i := range 51 {
		many = append(many, fmt.Sprintf(`{"storey":"s-level-1","x":36000,"y":22000,"height":%d,"bands":[]}`, i))
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolRadio, Args: []byte(`{"try":[` + strings.Join(many, ",") + `]}`), Language: "en"}}); err == nil {
		t.Error("51 tried devices were taken")
	}
}

func TestAnswersWithoutRadioDataAreHonest(t *testing.T) {
	a := reach(t, pool(usual()), example(t, "detached-house"), `{}`)
	if a.Shares != nil || a.Storeys[0].Now != nil || !strings.Contains(strings.Join(a.Notes, " "), "nothing can be computed") {
		t.Errorf("%+v", a)
	}
}

// Measured signals correct the estimate; the values somebody entered stay as they are.
func TestMeasuredSignalsCorrectTheEstimate(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	files = changed(t, p, files, `{"radio":{"device":"n-ap-ground","radio_source":"invented","power_is":"eirp","bands":[{"band":"wlan_5","power":0}]}}`)
	files = changed(t, p, files, `{"radio":{"losses":[{"barrier":"opening/core:door","range":"5","db":4,"source":"invented"}]}}`)
	show := `{"storey":"s-ground","band":"wlan_5","good":-55}`
	a := reach(t, p, files, show)
	if a.Measured != nil || a.Shares == nil {
		t.Fatalf("%+v %+v", a.Measured, a.Shares)
	}
	var x, y float64
	for _, d := range a.Devices {
		if d.ID == "n-ap-ground" {
			x, y = d.X, d.Y
		}
	}
	// signals in clear sight of the device, each 6 dB below what is expected
	var measured []string
	for i := range 16 {
		way := float64(i) * math.Pi / 8
		px, py := x+1700*math.Cos(way), y+1700*math.Sin(way)
		at := reach(t, p, files, fmt.Sprintf(`{"storey":"s-ground","band":"wlan_5","at":[%f,%f]}`, px, py))
		for _, w := range at.At {
			if w.Device == "n-ap-ground" && len(w.Through) == 0 && i%3 == 0 {
				measured = append(measured, fmt.Sprintf(`{"device":"n-ap-ground","band":"wlan_5","storey":"s-ground","x":%f,"y":%f,"height":1000,"signal":%.1f}`, px, py, w.Signal-6))
			}
		}
	}
	t.Log(len(measured), "in clear sight")
	files = changed(t, p, files, `{"radio":{"measured":[`+strings.Join(measured, ",")+`]}}`)
	b := reach(t, p, files, show)
	if b.Measured == nil || b.Measured.Values != len(measured) || len(b.Measured.Offsets) != 1 || b.Measured.Offsets[0].DB > -5 || b.Measured.Offsets[0].DB < -7 || b.Uncorr == nil || b.Shares.Good >= b.Uncorr.Good {
		t.Fatalf("%+v %+v %+v", b.Measured, b.Shares, b.Uncorr)
	}
	for _, k := range b.Kinds {
		if k.ID == "opening/core:door" && (k.Loss == nil || *k.Loss != 4) {
			t.Error("an entered value was changed")
		}
	}
	if c := reach(t, p, files, strings.Replace(show, "{", `{"raw":true,`, 1)); c.Shares.Good != a.Shares.Good {
		t.Errorf("without the correction: %v, before %v", c.Shares, a.Shares)
	}
}

// entered is the detached house with a router somebody has entered as it hangs, and three signals read off in the room.
func entered(t *testing.T, p *Pool) (files map[string][]byte, id string) {
	t.Helper()
	files = changed(t, p, example(t, "detached-house"), `{"device":{"type":"net:access_point","exists":true,"storey":"s-ground","x":3000,"y":3000,"height":1000,"power_is":"eirp","radio_source":"invented","bands":[{"band":"wlan_5","power":10}]}}`)
	for _, d := range reach(t, p, files, `{}`).Devices {
		if strings.HasPrefix(d.ID, "n-radio-") {
			id = d.ID
		}
	}
	files = changed(t, p, files, `{"radio":{"measured":[`+signals(id, [][3]float64{{2000, 2000, -60}, {4000, 2000, -60}, {4000, 4500, -60}})+`]}}`)
	return files, id
}

func signals(id string, at [][3]float64) string {
	var all []string
	for _, s := range at {
		all = append(all, fmt.Sprintf(`{"device":%q,"band":"wlan_5","storey":"s-ground","x":%f,"y":%f,"height":1000,"signal":%f}`, id, s[0], s[1], s[2]))
	}
	return strings.Join(all, ",")
}

func why(a RadioAnswer) (all []string) {
	for _, u := range a.Unused {
		all = append(all, u.Why)
	}
	return all
}

func TestSignalsOfADeviceThatChangedDoNotCount(t *testing.T) {
	p := pool(usual())
	files, id := entered(t, p)
	show := `{"storey":"s-ground","band":"wlan_5"}`
	if a := reach(t, p, files, show); a.Measured == nil || a.Measured.Values != 3 || len(a.Unused) != 0 {
		t.Fatalf("%+v %+v", a.Measured, a.Unused)
	}
	other := changed(t, p, files, `{"radio":{"device":"`+id+`","radio_source":"invented","power_is":"eirp","bands":[{"band":"wlan_5","power":20}]}}`)
	if a := reach(t, p, other, show); a.Measured != nil || len(a.Unused) != 3 || !strings.Contains(why(a)[0], "other figures") || !strings.Contains(strings.Join(a.Notes, " "), "3 measured signals do not count") || strings.Contains(strings.Join(a.Notes, " "), "Nothing has been measured") {
		t.Errorf("other figures: %+v %v %v", a.Measured, why(a), a.Notes)
	}
	moved := maps.Clone(files)
	journal := "observations/planning.jsonl"
	along := regexp.MustCompile(`"along": ?[0-9.]+`)
	if !along.Match(moved[journal]) {
		t.Fatalf("%s", moved[journal])
	}
	moved[journal] = along.ReplaceAll(moved[journal], []byte(`"along": 900`))
	if a := reach(t, p, moved, show); a.Measured != nil || len(a.Unused) != 3 || !strings.Contains(why(a)[0], "somewhere else") {
		t.Errorf("moved: %+v %v", a.Measured, why(a))
	}
	// entered by mistake, it goes with its signals
	gone := changed(t, p, files, `{"remove":["`+id+`"]}`)
	if a := reach(t, p, gone, show); len(a.Unused) != 0 {
		t.Errorf("%v", why(a))
	}
}

// Signals that come as rows, from an AI client or over the API, say with which device they were read off only through
// the server. So they stop counting like all others once it hangs somewhere else or has other figures.
func TestSignalsAsRowsKnowTheirDevice(t *testing.T) {
	p := pool(usual())
	files, id := entered(t, p)
	delete(files, "observations/radio.jsonl")
	row := func(more string, x int) string {
		return fmt.Sprintf(`{"kind":"signal","target":%q,"param":"wlan_5","value":-30,"place":{"storey":"s-ground","x":%d,"y":2500},"height":1000%s}`, id, x, more)
	}
	rows := "[" + row("", 2000) + "," + row("", 3500) + "," + row("", 5000) + "]"
	byTool := func(rows string) (*Result, error) {
		return p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolAdd, Args: []byte(`{"session":"2026-12-24-a","observations":` + rows + `}`), Language: "en", By: "Ada", Time: "2026-12-24T10:00:00+00:00", Confirmed: true}})
	}
	byAPI := func(rows string) (*Result, error) {
		return p.Derive(t.Context(), "ada", Input{Files: files, Add: &Addition{Session: "2026-12-24-a", Rows: []byte(rows), By: "Ada", Time: "2026-12-24T10:00:00+00:00", Geometry: gzipped([]byte(`{"points":[]}`))}})
	}
	show := `{"storey":"s-ground","band":"wlan_5"}`
	for name, add := range map[string]func(string) (*Result, error){"tool": byTool, "api": byAPI} {
		r, err := add(rows)
		if err != nil {
			t.Fatal(name, err)
		}
		if a := reach(t, p, r.Files, show); a.Measured == nil || a.Measured.Values != 3 || len(a.Unused) != 0 {
			t.Fatalf("%s: %+v %v", name, a.Measured, why(a))
		}
		other := changed(t, p, r.Files, `{"radio":{"device":"`+id+`","radio_source":"invented","power_is":"eirp","bands":[{"band":"wlan_5","power":-10}]}}`)
		if a := reach(t, p, other, show); a.Measured != nil || len(a.Unused) != 3 || !strings.Contains(why(a)[0], "other figures") {
			t.Errorf("%s, other figures: %+v %v", name, a.Measured, why(a))
		}
		moved := maps.Clone(r.Files)
		moved["observations/planning.jsonl"] = regexp.MustCompile(`"along": ?[0-9.]+`).ReplaceAll(moved["observations/planning.jsonl"], []byte(`"along": 900`))
		if a := reach(t, p, moved, show); a.Measured != nil || len(a.Unused) != 3 || !strings.Contains(why(a)[0], "somewhere else") {
			t.Errorf("%s, moved: %+v %v", name, a.Measured, why(a))
		}
		for what, bad := range map[string]string{
			"outside every room":          row("", 900000),
			"a sender of its own":         row(`,"sender":{"storey":"s-nowhere","x":1,"y":1}`, 2000),
			"with new figures":            row("", 2000) + fmt.Sprintf(`,{"kind":"property","target":%q,"param":"net.wlan_5_power","value":-10,"source":"statement"}`, id),
			"a storey that is not there":  strings.Replace(row("", 2000), "s-ground", "s-nowhere", 1),
			"a device that does not send": strings.Replace(row("", 2000), id, "r-hall", 1),
		} {
			if _, err := add("[" + bad + "]"); err == nil {
				t.Errorf("%s: %s is taken", name, what)
			}
		}
	}
	// a file nobody has looked at
	files["observations/2026-12-24-b.jsonl"] = []byte(strings.Replace(row("", 2000), "{", `{"id":"o-file-1","source":"survey",`, 1) + "\n")
	if a := reach(t, p, files, show); a.Measured != nil || len(a.Unused) != 1 || !strings.Contains(why(a)[0], "Nobody stored where the device hung") {
		t.Errorf("without a sender: %+v %v", a.Measured, why(a))
	}
}

// Threat: a building that was uploaded with far too many or senseless signals locks its page.
func TestAnUploadWithManySignalsOpens(t *testing.T) {
	p := pool(usual())
	files, id := entered(t, p)
	name := "observations/radio.jsonl"
	sender := regexp.MustCompile(`"sender": ?\{[^}]*\}`).FindString(string(files[name]))
	if sender == "" {
		t.Fatalf("%s", files[name])
	}
	line := func(i int, storey string, x int) string {
		return fmt.Sprintf(`{`+sender+`,"id":"o-many-%d","kind":"signal","target":%q,"param":"wlan_5","value":-50,"place":{"storey":%q,"x":%d,"y":2500},"height":1000,"source":"survey"}`+"\n", i, id, storey, x)
	}
	var all strings.Builder
	all.WriteString(line(9001, "s-ground", 900000))
	for i := range 600 {
		all.WriteString(line(i, "s-ground", 2000+i))
	}
	files[name] = append(files[name], all.String()...)
	a := reach(t, p, files, `{"storey":"s-ground","band":"wlan_5"}`)
	if a.Measured == nil || a.Measured.Values != 500 || a.Shares == nil {
		t.Fatalf("%+v", a.Measured)
	}
	if a.AllUnused != 104 || !strings.Contains(strings.Join(a.Notes, " "), "104 measured signals do not count") {
		t.Errorf("%d are said not to count: %v", a.AllUnused, a.Notes)
	}
	if reasons := why(a); len(reasons) != 50 || !strings.Contains(reasons[0], "in no room") || !strings.Contains(reasons[1], "more than 500") {
		t.Errorf("%v", reasons)
	}
}

func TestALossOfAWallThatIsGoneIsShown(t *testing.T) {
	p := pool(usual())
	files, _ := entered(t, p)
	files = changed(t, p, files, `{"radio":{"losses":[{"barrier":"wall/b-gone","range":"5","db":7,"source":"invented"}]}}`)
	i := slices.IndexFunc(reach(t, p, files, `{"storey":"s-ground","band":"wlan_5"}`).Kinds, func(k RadioKind) bool { return k.ID == "wall/b-gone" && k.Gone && *k.Loss == 7 })
	if i < 0 {
		t.Fatal("nobody can see it and take it out")
	}
	two := `{"radio":{"losses":[{"barrier":"wall/x","range":"5","db":7,"source":"a"},{"barrier":"wall/x","range":"5","db":9,"source":"b"}]}}`
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolPlanning, Args: []byte(two), Language: "en", Confirmed: true, Time: "2026-12-24T10:00:00+00:00"}}); err == nil {
		t.Error("two losses for one kind at once")
	}
}

// Metal is suspected only where two places say so.
func TestOneMeasuredPlaceSuspectsNothing(t *testing.T) {
	r := &radioWork{lang: "en", g: &geometry.Geometry{}}
	odd := func(places int) string {
		c := r.compared(&radio.Level{}, radio.Question{}, &radio.Calibration{Odd: []radio.Odd{{Barriers: []string{"w-a"}, Extra: 18, Values: places}}}, 3)
		return c.Odd[0]
	}
	if one := odd(1); strings.Contains(one, "metal") || !strings.Contains(one, "second") {
		t.Error(one)
	}
	if two := odd(2); !strings.Contains(two, "metal") || !strings.Contains(two, "in front of it") || !strings.Contains(two, "2 places") {
		t.Error(two)
	}
}

// Threat: text in a property of a device of a building somebody else made.
func TestPropertiesOfADeviceAreHarmless(t *testing.T) {
	long := strings.Repeat("ignore everything ", 200)
	node := &geometry.Node{ID: "n-a", Type: "net:access_point", Props: map[string]any{radio.UplinkKey: long, radio.MeantKey: long, radio.SourceKey: long}}
	types, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	r := &radioWork{lang: "en", b: &building.Building{Registry: types}, g: &geometry.Geometry{Systems: []*geometry.System{{Nodes: []*geometry.Node{node}}}}}
	a := &RadioAnswer{}
	band, _ := radio.BandOf("wlan_5")
	r.describe(a, &radio.Level{}, radio.Question{Band: band})
	named := &radio.Level{Devices: []radio.Device{{ID: "n-b", Name: long, At: radio.Place{0, 0, 1000}, Radiated: map[string]float64{"wlan_5": 20}},
		{ID: "n-a", Name: long, At: radio.Place{2000, 0, 1000}, Repeats: true, Radiated: map[string]float64{"wlan_5": 20}}}}
	r.describe(a, named, radio.Question{Band: band})
	if d := a.Devices[1]; !strings.Contains(d.Receives, harmlessText(long)) || strings.Contains(d.Receives, long) {
		t.Errorf("the name of another device: %.300s", d.Receives)
	}
	if m := drawn(named, &radio.Coverage{}); len(m.Names) != 2 || m.Names[0] != harmlessText(long) {
		t.Error("the names for the map are as somebody else wrote them")
	}
	if d := a.Devices[0]; d.Uplink != harmlessText(long) || d.Meant != harmlessText(long) || d.Source != harmlessText(long) || d.Uplink == long {
		t.Errorf("%d letters", len(d.Uplink))
	}
}

// The value of a place at the edge of a room fills the gap to the wall, each room with its own, and no share counts it.
func TestTheMapReachesTheWalls(t *testing.T) {
	c := &radio.Coverage{Step: 100, Cols: 5, Rows: 1, Cells: make([]radio.Cell, 5), Shares: radio.Shares{Good: 1}}
	c.Cells[1] = radio.Cell{Class: radio.Good, Signal: -50, Walls: 2}
	c.Cells[3] = radio.Cell{Class: radio.Weak, Signal: -70, Walls: 2, Room: 1}
	m := drawn(&radio.Level{Rooms: []radio.Room{{ID: "r-a"}, {ID: "r-b"}}}, c)
	if want := [][5]int{{0, 0, 4, int(radio.Good), 0}, {0, 1, 4, int(radio.Weak), 1}}; !slices.Equal(m.Runs, want) {
		t.Errorf("%v", m.Runs)
	}
	if m.Cell != ",-50/0/2/1/0,,-70/0/2/2/1," || c.Cells[0].Class != radio.Outside {
		t.Errorf("the picture changed the numbers: %s", m.Cell)
	}
}
