package survey

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/fault"
)

func boardsOf(t *testing.T, p *Pool, files map[string][]byte, args string) (a BoardAnswer) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolBoards, Language: "en", Args: []byte(args)})
	if err := json.Unmarshal(r.Answer, &a); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.Notice, "no proof that anything is dead") {
		t.Errorf("%s: no notice", args)
	}
	return a
}

// ways are the answers to "which breaker" as text: devices, nearest first, and what is behind them.
func ways(a BoardAnswer) (all []string) {
	for _, p := range a.Before {
		var devices, objects []string
		for _, x := range p.Devices {
			devices = append(devices, x.Device.Label)
		}
		for _, x := range p.Objects {
			objects = append(objects, x.Name)
		}
		all = append(all, p.Breaker+": "+strings.Join(devices, " ")+": "+strings.Join(objects, ", "))
	}
	return all
}

func TestWhichBreaker(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	for object, want := range map[string][]string{
		"n-so-kitchen-2": {"dev-f2: F2 Q2 Q1: Socket 2"},
		// the actuator switches the light, the breaker in front of it is named once
		"n-light-kitchen":     {"dev-f6: A1 F6 Q3 Q1: Light kitchen"},
		"g-circuit-kitchen-3": {"dev-f2: F2 Q2 Q1: Socket 1, Socket 2, Socket 3, Socket 4"},
		"sys-circuit-kitchen": {"dev-f2: F2 Q2 Q1: Socket 1, Socket 2, Socket 3, Socket 4"},
		"n-board-upper":       {"dev-f8: F8 Q1: Sub-board upper floor"},
	} {
		if got := ways(boardsOf(t, p, files, `{"object":"`+object+`"}`)); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", object, got, want)
		}
	}
	// a room: every way once, and by name too
	room := boardsOf(t, p, files, `{"object":"Kitchen"}`)
	if got := ways(room); !slices.Contains(got, "dev-f2: F2 Q2 Q1: Socket 1, Socket 2, Socket 3, Socket 4") || room.Asked.ID != "r-kitchen" {
		t.Errorf("kitchen: %q", got)
	}
	// what nobody has assigned is named, not guessed
	files["model/boards.yaml"] = bytes.Replace(files["model/boards.yaml"], []byte(`circuits: ["sys-circuit-kitchen"]`), []byte(`circuits: []`), 1)
	if a := boardsOf(t, p, files, `{"object":"n-so-kitchen-2"}`); len(a.Before) != 0 || len(a.Unknown) != 1 || a.Unknown[0].ID != "n-so-kitchen-2" {
		t.Errorf("an unassigned socket: %+v", a)
	}
}

func TestWhatGoesOff(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	a := boardsOf(t, p, files, `{"device":"f8"}`)
	var behind []string
	for _, x := range a.Off.Devices {
		behind = append(behind, x.Device.Label)
	}
	if a.Boards != nil || !slices.Contains(behind, "F9") || !slices.Contains(behind, "Q4") || !slices.Contains(a.Off.Circuits, "Sockets attic storey, south") {
		t.Errorf("F8: %q %q", behind, a.Off.Circuits)
	}
	if all := boardsOf(t, p, files, `{}`); len(all.Boards) != 4 {
		t.Errorf("%d boards", len(all.Boards))
	}
	if one := boardsOf(t, p, files, `{"board":"n-board-upper"}`); len(one.Boards) != 1 || one.Boards[0].FedBy == "" {
		t.Errorf("%+v", one.Boards)
	}
	for args, code := range map[string]fault.Code{`{"device":"F99"}`: fault.Ref, `{"board":"n-none"}`: fault.Ref, `{"object":"Ballroom"}`: fault.Ref,
		`{"object":"op-kitchen-south"}`: fault.Usage, `{"device":"F2","board":"n-board-upper"}`: fault.Ref} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolBoards, Args: []byte(args)}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
	// a label that two boxes use needs the box
	files["model/boards.yaml"] = bytes.Replace(files["model/boards.yaml"], []byte(`label: "F9"`), []byte(`label: "F2"`), 1)
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolBoards, Args: []byte(`{"device":"F2"}`)}}); fault.CodeOf(err) != fault.Usage || !strings.Contains(err.Error(), "dev-f9") {
		t.Errorf("two F2: %v", err)
	}
	if a := boardsOf(t, p, files, `{"device":"F2","board":"n-board"}`); a.Off.Item.Device.ID != "dev-f2" {
		t.Errorf("%+v", a.Off.Item)
	}
}

func TestSheetForTheDoor(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	_, r := asked(t, p, files, Tool{Name: ToolBoxes, Language: "de", Args: []byte(`{"board":"n-board","format":"pdf","landscape":true}`)})
	if !bytes.HasPrefix(r.Document, []byte("%PDF-")) || r.Files != nil {
		t.Errorf("%.40q", r.Document)
	}
	if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolBoxes, Args: []byte(`{"format":"exe"}`)}}); fault.CodeOf(err) != fault.Usage {
		t.Errorf("a format that does not exist: %v", err)
	}
}

// A socket whose place nobody has measured is a socket all the same.
func TestBreakerWithoutAPlace(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	const rows = "observations/plan.jsonl"
	var kept [][]byte
	for _, row := range bytes.Split(files[rows], []byte("\n")) {
		if !bytes.Contains(row, []byte(`"n-so-kitchen-2"`)) {
			kept = append(kept, row)
		}
	}
	files[rows] = bytes.Join(kept, []byte("\n"))
	if got := ways(boardsOf(t, p, files, `{"object":"n-so-kitchen-2"}`)); !slices.Equal(got, []string{"dev-f2: F2 Q2 Q1: Socket 2"}) {
		t.Errorf("the socket: %q", got)
	}
	if got := ways(boardsOf(t, p, files, `{"object":"r-kitchen"}`)); !slices.Contains(got, "dev-f2: F2 Q2 Q1: Socket 1, Socket 2, Socket 3, Socket 4") {
		t.Errorf("the kitchen: %q", got)
	}
}

// Who asks for a socket on two breakers has to learn that both must be off.
func TestSeveralBreakers(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	files["model/boards.yaml"] = bytes.Replace(files["model/boards.yaml"], []byte(`{name: "B", nodes: ["n-light-kitchen"]}`), []byte(`{name: "B", nodes: ["n-light-kitchen", "n-so-kitchen-2"]}`), 1)
	for _, object := range []string{"n-so-kitchen-2", "sys-circuit-kitchen", "r-kitchen"} {
		a := boardsOf(t, p, files, `{"object":"`+object+`"}`)
		if got := strings.Join(ways(a), "; "); len(a.Several) != 1 || a.Several[0].ID != "n-so-kitchen-2" || !strings.Contains(got, "dev-f2: ") || !strings.Contains(got, "dev-f6: ") {
			t.Errorf("%s: %s, several: %v", object, got, a.Several)
		}
	}
	if a := boardsOf(t, p, files, `{"object":"n-light-kitchen"}`); a.Several != nil {
		t.Errorf("an actuator and its breaker are one way: %v", a.Several)
	}
}

func TestNumbered(t *testing.T) {
	objects := []Object{{"a", "Socket"}, {"b", "Socket"}, {"c", "Socket 1"}, {"d", "Light"}}
	numbered(objects)
	if want := []Object{{"a", "Socket 2"}, {"b", "Socket 3"}, {"c", "Socket 1"}, {"d", "Light"}}; !slices.Equal(objects, want) {
		t.Errorf("%v", objects)
	}
}

// A second supply often comes by a cable of another circuit that ends at the socket.
func TestSecondBreakerByACable(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	const circuit = "model/systems/circuit-utility.yaml"
	files[circuit] = append(files[circuit], []byte(`  - id: "g-second"
    type: "elec:cable"
    from: "n-so-shower-1/in"
    to: "n-so-kitchen-2/in"
    route: []
`)...)
	for _, object := range []string{"n-so-kitchen-2", "sys-circuit-kitchen", "sys-circuit-utility", "r-kitchen"} {
		a := boardsOf(t, p, files, `{"object":"`+object+`"}`)
		if got := strings.Join(ways(a), "; "); len(a.Several) != 1 || a.Several[0].ID != "n-so-kitchen-2" || !strings.Contains(got, "dev-f2: ") || !strings.Contains(got, "dev-f3: ") {
			t.Errorf("%s: %s, several: %v", object, got, a.Several)
		}
	}
	a := boardsOf(t, p, files, `{"device":"F3"}`)
	if !slices.Contains(a.Off.Nodes, "n-so-kitchen-2") || len(a.Off.AlsoFedBy) != 1 || a.Off.AlsoFedBy[0].Device.ID != "dev-f2" {
		t.Errorf("F3: %v, also %v", a.Off.Nodes, a.Off.AlsoFedBy)
	}
}

// changedBoard is what the core makes of a call: the answer, and the content of the boards afterwards.
func changedBoard(t *testing.T, p *Pool, files map[string][]byte, args string, confirmed bool) (Change, map[string][]byte) {
	t.Helper()
	_, r := asked(t, p, files, Tool{Name: ToolBoard, Language: "en", Args: []byte(args), Confirmed: confirmed})
	var c Change
	if err := json.Unmarshal(r.Answer, &c); err != nil {
		t.Fatal(err)
	}
	return c, r.Files
}

func TestWriteBoard(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	// two new devices that name each other, and one that is there
	c, after := changedBoard(t, p, files, `{"board":"Sub-board upper floor","devices":[
		{"kind":"rcbo","label":"F20","row":2,"rating":16,"characteristic":"B","residual_ma":30,"poles":1,"neutral":true,"fed_by":"Q4","circuits":["Sockets kitchen"]},
		{"kind":"relay","label":"K2","row":2,"fed_by":"F20"},
		{"label":"F11","text":"Reserve"}],"remove":["dev-free-3"]}`, false)
	if !c.NeedsConfirm || len(c.Devices) != 3 || c.Devices[0].Feeder != "Q4" || c.Devices[1].Feeder != "F20" || c.Devices[1].Device.Slot != 3 || c.Devices[1].Residual != "F20" {
		t.Errorf("%+v", c.Devices)
	}
	if d := c.Devices[2].Device; d.ID != "dev-f11" || d.Text != "Reserve" || d.Rating != 16 || d.State != "unknown" {
		t.Errorf("what was left out does not stay: %+v", d)
	}
	var changed []string
	for _, x := range c.Difference.Added {
		changed = append(changed, x.ID)
	}
	for _, x := range c.Difference.Removed {
		changed = append(changed, x.ID)
	}
	for _, x := range c.Difference.Changed {
		changed = append(changed, x.ID)
	}
	if want := []string{"dev-f20", "dev-k2", "dev-free-3", "n-board-upper", "dev-f11"}; !slices.Equal(changed, want) {
		t.Errorf("changed: %q, want %q", changed, want)
	}
	if got := ways(boardsOf(t, p, after, `{"object":"n-so-kitchen-2"}`)); !slices.Equal(got, []string{"dev-f2: F2 Q2 Q1: Socket 2", "dev-f20: F20 Q4 F8 Q1: Socket 2"}) {
		t.Errorf("the kitchen on two breakers: %q", got)
	}
	if other := boardsOf(t, p, after, `{"board":"n-board"}`); len(other.Boards[0].Items) != 21 {
		t.Errorf("the other box has %d devices now", len(other.Boards[0].Items))
	}
	if confirmed, _ := changedBoard(t, p, files, `{"board":"n-board","note":"checked"}`, true); confirmed.NeedsConfirm {
		t.Error("asks again")
	}
	// what a misread photo looks like
	if c, _ := changedBoard(t, p, files, `{"board":"n-board","devices":[{"kind":"breaker","label":"F30","row":2,"slot":8}]}`, false); !strings.Contains(strings.Join(c.Remarks, "\n"), "overlap in row 2") {
		t.Errorf("%q", c.Remarks)
	}
	for args, code := range map[string]fault.Code{
		`{"board":"n-none"}`: fault.Ref,
		`{"board":"n-board","devices":[{"label":"F99","text":"new without a kind"}]}`:  fault.Usage,
		`{"board":"n-board","devices":[{"label":"F2","circuits":["Sockets kitchn"]}]}`: fault.Ref,
		`{"board":"n-board","devices":[{"label":"F2","fed_by":"Q99"}]}`:                fault.Ref,
		`{"board":"n-board","devices":[{"kind":"toaster","label":"F31"}]}`:             fault.Usage,
		// the same device twice, by its label and by its id
		`{"board":"n-board","devices":[{"kind":"breaker","label":"F40","rating":16},{"kind":"breaker","label":"F40","rating":10}]}`: fault.Usage,
		`{"board":"n-board","devices":[{"label":"F2","rating":10},{"id":"dev-f2","text":"x"}]}`:                                     fault.Usage,
		`{"board":"n-board-upper","devices":[{"label":"F11","fed_by":"Q2"}]}`:                                                       fault.Ref,   // a device of the other box
		`{"board":"n-so-kitchen-2","rows":1}`:                                                                                       fault.Usage, // a socket
		`{"board":"n-board","remove":["F99"]}`:                                                                                      fault.Ref,
	} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolBoard, Args: []byte(args), Time: "2026-12-24T01:00:00+00:00"}}); fault.CodeOf(err) != code {
			t.Errorf("%s: %v", args, err)
		}
	}
	// a device that others name, and one that would feed itself
	for _, args := range []string{`{"board":"n-board","remove":["Q2"]}`, `{"board":"n-board","devices":[{"label":"Q1","fed_by":"F2"}]}`} {
		if _, err := p.Derive(t.Context(), "ada", Input{Files: files, Tool: &Tool{Name: ToolBoard, Args: []byte(args), Time: "2026-12-24T01:00:00+00:00"}}); err == nil {
			t.Errorf("%s works", args)
		}
	}
}

// What a call changes about the box itself is in the preview, and a changed connection is no longer known for certain.
func TestWriteBoardShowsAll(t *testing.T) {
	p, files := pool(usual()), example(t, "detached-house")
	files["model/systems/loft.yaml"] = []byte(`system: {id: "sys-loft", type: "elec:circuit", name: "Loft"}
nodes:
  - {id: "n-board-loft", name: "Box in the loft", type: "elec:board", ports: [{id: "in", role: "in"}],
     placement: {host: {room: "r-utility", edge: ["p-utility-4", "p-utility-1"]}, anchor: "p-utility-4"}}
segments: []
`)
	c, after := changedBoard(t, p, files, `{"board":"n-board-loft","fed_by":"F2","rows":3,"modules":18,"note":"hello","devices":[{"kind":"breaker","label":"F50","state":"known"}]}`, true)
	if x := c.Box; x == nil || x.Node != "n-board-loft" || x.Rows != 3 || x.Modules != 18 || x.Note != "hello" || !strings.Contains(x.FedBy, "F2") {
		t.Fatalf("%+v", c.Box)
	}
	c, after = changedBoard(t, p, after, `{"board":"n-board-loft","devices":[{"label":"F50","text":"Light"}]}`, true)
	if c.Devices[0].Device.State != "known" {
		t.Errorf("a text changes the state to %s", c.Devices[0].Device.State)
	}
	c, _ = changedBoard(t, p, after, `{"board":"n-board-loft","devices":[{"label":"F50","fed_by":"dev-q3"}]}`, false)
	if remarks := strings.Join(c.Remarks, "\n"); c.Devices[0].Device.State != "assumed" || !strings.Contains(remarks, "F50 was known") || !strings.Contains(remarks, "F50 is fed by Q3 in another box") {
		t.Errorf("%s, %q", c.Devices[0].Device.State, c.Remarks)
	}
}
