package web_test

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestBoardEnteredInTheBrowser(t *testing.T) {
	i := start(t)
	ada, bo := i.person("ada@example.org"), i.person("bo@example.org")
	house, _ := ada.create("detached-house")
	path := "/buildings/" + house + "/boards/edit"
	sent := regexp.MustCompile(`data-board="([^"]*)"`)
	type form struct {
		Head  string
		There struct {
			Boxes []struct {
				Node, Name string
				Devices    []struct{ ID, Label string }
			}
			Rooms []struct {
				ID    string
				Walls []struct{ Edge []string }
			}
		}
	}
	read := func() (f form) {
		t.Helper()
		page := ada.get(path)
		m := sent.FindStringSubmatch(page.Body)
		if page.Status != http.StatusOK || m == nil {
			t.Fatalf("%d %s", page.Status, page.Body)
		}
		if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := read()
	// a new box, on a wall of the kitchen: two breakers, one without a purpose
	board, err := json.Marshal(map[string]any{"board": "Garage box", "rows": 1, "modules": 12,
		"new": map[string]any{"room": "r-kitchen", "edge": f.There.Rooms[0].Walls[0].Edge},
		"devices": []map[string]any{
			{"kind": "breaker", "label": "F1", "row": 1, "slot": 1, "width": 1, "rating": 16, "characteristic": "B", "text": "sockets", "state": "assumed"},
			{"kind": "breaker", "label": "F2", "row": 1, "slot": 2, "width": 1, "state": "assumed"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range f.There.Rooms {
		if r.ID == "r-kitchen" {
			board = []byte(strings.Replace(string(board), `"edge":["`+f.There.Rooms[0].Walls[0].Edge[0]+`","`+f.There.Rooms[0].Walls[0].Edge[1]+`"]`, `"edge":["`+r.Walls[0].Edge[0]+`","`+r.Walls[0].Edge[1]+`"]`, 1))
		}
	}
	values := []string{"head", f.Head, "board", string(board), "name", "Garage box"}
	// Threat: somebody who may only look writes a box.
	if a := bo.post(path, values...); a.Status == http.StatusSeeOther || a.Status == http.StatusOK {
		t.Fatalf("a stranger: %d", a.Status)
	}
	if a := ada.post(path, values...); a.Status != http.StatusSeeOther || !strings.Contains(a.Location, "saved=1") {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page := ada.get("/buildings/" + house + "/boards")
	for _, want := range []string{"Garage box", "F1", "sockets", "F2"} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("no %s", want)
		}
	}
	// one of them has no purpose: one question
	todo := ada.get("/buildings/" + house + "/todo?" + url.Values{"state": {"open"}}.Encode()).Body
	if !strings.Contains(todo, "F2") || strings.Count(todo, "F1:") > 0 {
		t.Errorf("to-do list: %s", todo)
	}
	// Threat: a lost update. The form that was open before the save is refused.
	if a := ada.post(path, values...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	// Threat: a draft from before brings a new device with a number that somebody else has used meanwhile. It must not
	// take over that device.
	f2 := read()
	node, first := "", ""
	for _, x := range f2.There.Boxes {
		if x.Name == "Garage box" {
			node, first = x.Node, x.Devices[0].ID
		}
	}
	send := func(board map[string]any) int {
		t.Helper()
		data, err := json.Marshal(board)
		if err != nil {
			t.Fatal(err)
		}
		return ada.post(path, "head", read().Head, "board", string(data), "name", "Garage box").Status
	}
	for _, label := range []string{"f1", first} { // the id finds the device as well
		if code := send(map[string]any{"board": node, "devices": []map[string]any{{"kind": "breaker", "label": label, "text": "greenhouse", "row": 1, "slot": 1, "width": 1}}}); code != http.StatusUnprocessableEntity {
			t.Errorf("%s twice: %d", label, code)
		}
	}
	if page := ada.get("/buildings/" + house + "/boards").Body; !strings.Contains(page, "sockets") || strings.Contains(page, "greenhouse") {
		t.Error("the device that was there has changed")
	}
	// a corner twice, two corners without a wall between them, a name without end
	wall := f2.There.Rooms[0].Walls
	for what, box := range map[string]map[string]any{
		"one corner": {"board": "B", "new": map[string]any{"room": f2.There.Rooms[0].ID, "edge": []string{wall[0].Edge[0], wall[0].Edge[0]}}},
		"no wall":    {"board": "B", "new": map[string]any{"room": f2.There.Rooms[0].ID, "edge": []string{wall[0].Edge[0], wall[1].Edge[1]}}},
		"long name":  {"board": strings.Repeat("x", 81), "new": map[string]any{"room": f2.There.Rooms[0].ID, "edge": wall[0].Edge}},
	} {
		if code := send(box); code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, code)
		}
	}
	if len(read().There.Boxes) != len(f.There.Boxes)+1 {
		t.Error("the new box is not offered for changing")
	}
}
