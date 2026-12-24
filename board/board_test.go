package board_test

import (
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/storage"
)

// view of the detached house; change edits its files first.
func view(t *testing.T, change func(files map[string][]byte)) *board.View {
	t.Helper()
	root := os.DirFS("../examples/detached-house")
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
	if change != nil {
		change(files)
	}
	b, err := building.Load(t.Context(), storage.NewMemory(files), building.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	g, err := geometry.Derive(t.Context(), b, geometry.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return board.Of(b, g, "en")
}

func labels(items []*board.Item) []string {
	result := []string{}
	for _, x := range items {
		result = append(result, board.Label(x.Device))
	}
	return result
}

// Counted by hand from the invented box of the example.
func TestOff(t *testing.T) {
	v := view(t, nil)
	q3 := v.Off("dev-q3")
	if got := labels(q3.Devices); !slices.Equal(got, []string{"A1", "F6", "F12"}) {
		t.Errorf("behind Q3: %q", got)
	}
	if len(q3.Nodes) != 15 || len(q3.Rooms) != 11 { // the actuator, twelve lights, the gate and the garage
		t.Errorf("Q3 serves %d nodes in %d rooms", len(q3.Nodes), len(q3.Rooms))
	}
	// the breaker that feeds the sub-board takes all of it with it
	f8 := v.Off("dev-f8")
	if len(f8.Devices) != 6 || len(f8.Nodes) != 10 || !slices.Equal(f8.Circuits, []string{"Sockets attic storey, south", "Sockets attic storey, north"}) {
		t.Errorf("behind F8: %q, %d nodes, %q", labels(f8.Devices), len(f8.Nodes), f8.Circuits)
	}
	if n := len(v.Off("dev-q1").Devices); n != 26 {
		t.Errorf("behind the main switch: %d devices", n)
	}
	if v.Off("dev-nothing") != nil {
		t.Error("an unknown device feeds something")
	}
}

func TestFor(t *testing.T) {
	v := view(t, nil)
	for node, want := range map[string][][]string{
		"n-so-kitchen-1":  {{"F2", "Q2", "Q1"}},
		"n-so-south-1":    {{"F9", "Q4", "F8", "Q1"}},
		"n-light-kitchen": {{"A1", "F6", "Q3", "Q1"}, {"F6", "Q3", "Q1"}},
		"n-power-entry":   {},
	} {
		got := [][]string{}
		for _, chain := range v.For(node) {
			got = append(got, labels(chain))
		}
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s: %q, want %q", node, got, want)
		}
	}
}

func TestItems(t *testing.T) {
	v := view(t, nil)
	x := v.Item("dev-f3")
	if x.What == "" || x.Residual != "Q2" || x.Feeder != "Q2" || !slices.Equal(x.Phases, []string{"L2"}) ||
		!slices.Equal(x.Rooms, []string{"Utility room", "Shower room"}) {
		t.Errorf("%+v", x)
	}
	if upper := v.Box("n-board-upper"); upper.FedBy != "F8 · Distribution board" {
		t.Errorf("fed by %q", upper.FedBy)
	}
	if port := v.Item("dev-pp1").Channels[2]; port.Name != "3" || !slices.Equal(port.Rooms, []string{"Living room"}) {
		t.Errorf("%+v", port)
	}
}

func TestLoads(t *testing.T) {
	v := view(t, func(files map[string][]byte) {
		const file = "model/systems/circuit-cooker.yaml"
		changed := strings.Replace(string(files[file]), `type: "elec:connection"`, `type: "elec:connection"
    props: {elec.power: 7200}`, 1)
		if changed == string(files[file]) {
			t.Fatal("no connection for the cooker")
		}
		files[file] = []byte(changed)
	})
	// a third of the cooker (7200 W) and of the wallbox (11000 W), and on L1 three path lights of 7 W
	for i, want := range []struct {
		watt  float64
		known int
	}{{6088, 5}, {6067, 2}, {6067, 2}} {
		if load := v.Loads()[i]; math.Round(load.Watt) != want.watt || load.Known != want.known {
			t.Errorf("%+v, want %+v", load, want)
		}
	}
}

// Switching a device off may not be enough: what it serves may hang on another one too.
func TestAlsoFedBy(t *testing.T) {
	if got := labels(view(t, nil).Off("dev-f2").AlsoFedBy); len(got) != 0 {
		t.Errorf("F2: %q", got)
	}
	// the actuator switches lights that the breaker in front of it feeds directly
	if got := labels(view(t, nil).Off("dev-a1").AlsoFedBy); !slices.Equal(got, []string{"F6"}) {
		t.Errorf("A1: %q", got)
	}
	twice := view(t, func(files map[string][]byte) {
		const file = "model/boards.yaml"
		changed := strings.Replace(string(files[file]), "sys-circuit-utility", "sys-circuit-kitchen", 1)
		if changed == string(files[file]) {
			t.Fatal("no circuit to change")
		}
		files[file] = []byte(changed)
	})
	if got := labels(twice.Off("dev-f2").AlsoFedBy); !slices.Equal(got, []string{"F3"}) {
		t.Errorf("F2 with the kitchen on F3 too: %q", got)
	}
}

// While a box is being recorded a circuit may have no sockets yet; a second feed of it must show all the same.
func TestAlsoFedByEmptyCircuit(t *testing.T) {
	v := view(t, func(files map[string][]byte) {
		files["model/systems/circuit-new.yaml"] = []byte(`system: {id: "sys-circuit-new", type: "elec:circuit", name: "New", source: "n-board"}
points: []
nodes: []
segments: []
`)
		const file = "model/boards.yaml"
		changed := string(files[file])
		for _, circuit := range []string{"sys-circuit-utility", "sys-circuit-living"} { // F3 and F4
			changed = strings.Replace(changed, circuit, "sys-circuit-new", 1)
		}
		files[file] = []byte(changed)
	})
	if got := labels(v.Off("dev-f3").AlsoFedBy); !slices.Equal(got, []string{"F4"}) {
		t.Errorf("F3: %q", got)
	}
}

// A cable of one circuit that ends at a socket of another is a second supply of that socket.
func TestSecondSupplyThroughACable(t *testing.T) {
	v := view(t, func(files map[string][]byte) {
		const file = "model/systems/circuit-utility.yaml"
		changed := strings.Replace(string(files[file]), "segments:\n",
			"segments:\n  - {id: \"g-second\", type: \"elec:cable\", from: \"n-board/out-5\", to: \"n-so-kitchen-2/in\", route: []}\n", 1)
		if changed == string(files[file]) {
			t.Fatal("no segments to add to")
		}
		files[file] = []byte(changed)
	})
	var before []string
	for _, chain := range v.For("n-so-kitchen-2") {
		before = append(before, board.Label(chain[0].Device))
	}
	if !slices.Equal(before, []string{"F2", "F3"}) {
		t.Errorf("in front of the socket: %q", before)
	}
	off := v.Off("dev-f3")
	if !slices.Contains(off.Nodes, "n-so-kitchen-2") {
		t.Errorf("F3 does not list the socket: %q", off.Nodes)
	}
	if got := labels(off.AlsoFedBy); !slices.Contains(got, "F2") {
		t.Errorf("F3 also fed by %q", got)
	}
}
