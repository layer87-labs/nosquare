package building_test

import (
	"bytes"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/storage"
)

// hut is the small house with a node that can carry a box.
func hut(t testing.TB) map[string][]byte {
	files := small(t)
	files["model/systems/power.yaml"] = []byte(`system: {id: "sys-power", type: "elec:circuit", name: "Power", source: "n-board"}
points: []
nodes:
  - {id: "n-board", type: "elec:board", placement: {host: {room: "r-kitchen", edge: ["p-a", "p-b"]}, anchor: "p-a"}, ports: [{id: "out", role: "out"}]}
segments: []
`)
	return files
}

func TestSetBoard(t *testing.T) {
	store := storage.NewMemory(hut(t))
	before := load(t, store).InputHash()
	written, err := load(t, store).SetBoard(t.Context(), store, building.Board{Node: "n-board", Rows: 2, Modules: 12, Devices: []*building.Device{
		{Kind: "breaker", Label: "F1", Row: 2, Slot: 1, Poles: 3},
		{Kind: "rcd", Label: "Q1", Row: 1, Slot: 1, Poles: 3, Neutral: true},
		{Kind: "breaker", Label: "F1.1", Row: 1, Slot: 5},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range written.Devices {
		got = append(got, d.ID+" "+d.State)
	}
	// sorted by row and place, ids from the labels, 3+N takes four modules, three poles take three phases
	if len(got) != 3 || got[0] != "dev-q1 assumed" || got[1] != "dev-f1-1 assumed" || got[2] != "dev-f1 assumed" {
		t.Errorf("%q", got)
	}
	if q, f := written.Devices[0], written.Devices[2]; q.Width != 4 || f.Width != 3 || len(f.Phases) != 3 {
		t.Errorf("%+v %+v", q, f)
	}
	b := load(t, store)
	if x := b.Board("n-board"); x == nil || len(x.Devices) != 3 {
		t.Fatalf("%+v", b.Boards)
	}
	if b.InputHash() != before {
		t.Error("the content of a box is no input of the geometry")
	}
	if _, err := b.SetBoard(t.Context(), store, building.Board{Node: "n-board"}); err != nil {
		t.Fatal(err)
	}
	if x := load(t, store).Boards; len(x) != 0 {
		t.Errorf("not removed: %+v", x)
	}
}

func TestBoardRefuses(t *testing.T) {
	one := func(d building.Device) building.Board {
		return building.Board{Node: "n-board", Rows: 1, Modules: 12, Devices: []*building.Device{&d}}
	}
	breaker := building.Device{ID: "dev-a", Kind: "breaker", Label: "F1", Row: 1, Slot: 1}
	with := func(change func(*building.Device)) building.Board {
		d := breaker
		change(&d)
		return one(d)
	}
	for name, x := range map[string]building.Board{
		"no node":        {Node: "n-nothing", Rows: 1, Modules: 12},
		"feeds itself":   with(func(d *building.Device) { d.FedBy = "dev-a" }),
		"feeder unknown": with(func(d *building.Device) { d.FedBy = "dev-b" }),
		"no circuit":     with(func(d *building.Device) { d.Circuits = []string{"sys-nothing"} }),
		"kind":           with(func(d *building.Device) { d.Kind = "fuse box" }),
		"phase":          with(func(d *building.Device) { d.Phases = []string{"L4"} }),
		"label twice": {Node: "n-board", Rows: 1, Modules: 12, Devices: []*building.Device{
			{Kind: "breaker", Label: "F1", Row: 1, Slot: 1}, {Kind: "breaker", Label: "F1", Row: 1, Slot: 2}}},
	} {
		store := storage.NewMemory(hut(t))
		if _, err := load(t, store).SetBoard(t.Context(), store, x); fault.CodeOf(err) == "" {
			t.Errorf("%s: %v", name, err)
		}
		if after := load(t, store); len(after.Boards) != 0 {
			t.Errorf("%s: something was written", name)
		}
	}
}

// A long chain of devices is refused at once, not walked from every one of them.
func TestLongChainOfFeeders(t *testing.T) {
	chain := func(n int) *storage.Memory {
		var text strings.Builder
		text.WriteString(`boards: [{node: "n-board", rows: 1, modules: 12, devices: [`)
		for i := range n {
			from := ""
			if i > 0 {
				from = fmt.Sprintf(`, fed_by: "dev-%d"`, i-1)
			}
			fmt.Fprintf(&text, `{id: "dev-%d", kind: "breaker", row: 1, slot: 1, width: 1, state: "known"%s},`, i, from)
		}
		files := hut(t)
		files["model/boards.yaml"] = []byte(strings.TrimSuffix(text.String(), ",") + "]}]\n")
		return storage.NewMemory(files)
	}
	// 32 devices in front of the last one are the most
	if _, err := building.Load(t.Context(), chain(33), building.Limits{}); err != nil {
		t.Error(err)
	}
	if _, err := building.Load(t.Context(), chain(34), building.Limits{}); err == nil {
		t.Error("34 in a row are accepted")
	}
	long := chain(500)
	start := time.Now()
	if _, err := building.Load(t.Context(), long, building.Limits{}); err == nil {
		t.Error("500 in a row are accepted")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
}

// Whatever model/boards.yaml holds is refused or loads; what loads can be written and loads again.
func FuzzBoards(f *testing.F) {
	files := hut(f)
	f.Add([]byte(`boards: [{node: "n-board", rows: 1, modules: 12, devices: [{id: "dev-a", kind: "breaker", row: 1, slot: 1, width: 1, state: "known"}]}]`))
	f.Add([]byte(`boards: [{node: "n-board", rows: 1, modules: 1, fed_by: "dev-a", devices: [{id: "dev-a", kind: "rcd", row: 1, slot: 1, width: 1, state: "known", fed_by: "dev-a"}]}]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		changed := maps.Clone(files)
		changed["model/boards.yaml"] = bytes.Clone(data)
		memory := storage.NewMemory(changed)
		b, err := building.Load(t.Context(), memory, building.Limits{})
		if err != nil || len(b.Boards) == 0 {
			return
		}
		written, err := b.SetBoard(t.Context(), memory, *b.Boards[0])
		if err != nil {
			return // e.g. a date that is none
		}
		after, err := building.Load(t.Context(), memory, building.Limits{})
		if err != nil || written.Rows != 0 && len(after.Board(written.Node).Devices) != len(written.Devices) {
			t.Fatalf("%q: written it is %v", data, err)
		}
	})
}

func TestRecordFound(t *testing.T) {
	store := storage.NewMemory(hut(t))
	b := load(t, store)
	before := b.InputHash()
	along := 500.0
	found := building.Found{Kind: "cable", Spots: []building.Spot{{Room: "r-kitchen", Edge: []string{"p-a", "p-b"}, Anchor: "p-a", Along: &along}}}

	first, err := b.RecordFound(t.Context(), store, found, "Where does it lead?", "2026-01-02", "cli")
	if err != nil {
		t.Fatal(err)
	}
	after := load(t, store)
	if first.ID != "found-1" || first.Live != "unknown" || first.OpenEnds() != 2 || after.InputHash() != before {
		t.Errorf("%+v", first)
	}
	if len(after.Entries) != 1 || after.Entries[0].Kind != "question" || after.Entries[0].Finding != building.OpenEndRule("found-1") {
		t.Fatalf("to-do: %+v", after.Entries)
	}

	// a second record of the same line asks no second question
	known := *first
	known.From = "n-board"
	if _, err = after.RecordFound(t.Context(), store, known, "Where does it lead?", "2026-01-03", "cli"); err != nil {
		t.Fatal(err)
	}
	after = load(t, store)
	if len(after.Found) != 1 || after.Found[0].OpenEnds() != 1 || len(after.Entries) != 1 {
		t.Errorf("%d lines, %d entries", len(after.Found), len(after.Entries))
	}

	second, err := after.SetFound(t.Context(), store, found)
	if err != nil || second.ID != "found-2" {
		t.Fatalf("%v %v", second, err)
	}
}

func TestFoundRefuses(t *testing.T) {
	store := storage.NewMemory(hut(t))
	b := load(t, store)
	spot := []building.Spot{{Room: "r-kitchen", Edge: []string{"p-a", "p-b"}, Anchor: "p-a"}}
	for name, found := range map[string]building.Found{
		"no spot":          {Kind: "cable"},
		"unknown kind":     {Kind: "rope", Spots: spot},
		"anchor elsewhere": {Kind: "cable", Spots: []building.Spot{{Room: "r-kitchen", Edge: []string{"p-a", "p-b"}, Anchor: "p-c"}}},
		"no such node":     {Kind: "cable", Spots: spot, To: "n-nothing"},
		"no such number":   {ID: "found-9", Kind: "cable", Spots: spot},
	} {
		if _, err := b.SetFound(t.Context(), store, found); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if after := load(t, store); len(after.Found) != 0 {
		t.Errorf("%d lines written", len(after.Found))
	}
}

// The to-do entry of a removed line stays; its number must not come back and inherit it.
func TestFoundNumbersAreNotUsedAgain(t *testing.T) {
	store := storage.NewMemory(hut(t))
	found := building.Found{Kind: "cable", Spots: []building.Spot{{Room: "r-kitchen", Edge: []string{"p-a", "p-b"}, Anchor: "p-a"}}}
	first, err := load(t, store).RecordFound(t.Context(), store, found, "Where does it lead?", "2026-01-02", "cli")
	if err != nil {
		t.Fatal(err)
	}
	if err = load(t, store).RemoveFound(t.Context(), store, first.ID); err != nil {
		t.Fatal(err)
	}
	second, err := load(t, store).RecordFound(t.Context(), store, found, "And this one?", "2026-01-03", "cli")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != "found-2" || len(load(t, store).Entries) != 2 {
		t.Errorf("%s, %d entries", second.ID, len(load(t, store).Entries))
	}
}
