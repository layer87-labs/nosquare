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
	if all := boardsOf(t, p, files, `{}`); len(all.Boards) != 3 {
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
