package web_test

import (
	"bytes"
	"encoding/json"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func shown(t *testing.T, ai *ai, args map[string]any) (picture []byte, answer map[string]any) {
	t.Helper()
	result, err := ai.CallTool(t.Context(), &mcp.CallToolParams{Name: "show_building", Arguments: args})
	if err != nil || result.IsError || len(result.Content) != 2 {
		t.Fatalf("%v: %v %v", args, err, result)
	}
	img, ok := result.Content[1].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" {
		t.Fatalf("%v: %T", args, result.Content[1])
	}
	if _, err := png.Decode(bytes.NewReader(img.Data)); err != nil {
		t.Error(err)
	}
	if err := json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &answer); err != nil {
		t.Error(err)
	}
	return img.Data, answer
}

func TestPicturesOfABuilding(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("detached-house")
	reading := ada.connect(false, house)
	whole, answer := shown(t, reading, map[string]any{"building_id": house})
	remark, _ := answer["remark"].(string)
	if at(answer, "result.of") != "house" || at(answer, "result.planned.0.id") != "e-solar-1" || !strings.Contains(remark, "version 1.") || !strings.Contains(remark, "no basis for dimensions") {
		t.Errorf("%v", answer)
	}
	without, answer := shown(t, reading, map[string]any{"building_id": house, "planned": "without"})
	if len(at(answer, "result.planned").([]any)) != 0 || bytes.Equal(whole, without) {
		t.Errorf("without the plan: %v", answer)
	}
	if _, problem := reading.call("show_building", map[string]any{"building_id": house, "room": "r-none"}); !strings.Contains(problem, "E_REF") || !strings.Contains(problem, "r-living") {
		t.Error(problem)
	}

	// Threat: names of rooms are texts of strangers, and one can hold the address of a member.
	head := at(reading.must("list_buildings", nil), "buildings.0.head_version")
	writing := ada.connect(true, house)
	change := map[string]any{"building_id": house, "base_version": head, "operations": []any{map[string]any{"op": "set", "kind": "room", "id": "r-living", "values": map[string]any{"name": "Room of ada@example.org\u202e"}}}}
	change["confirm"] = writing.must("edit_model", change)["confirm"]
	writing.must("edit_model", change)
	_, answer = shown(t, reading, map[string]any{"building_id": house, "room": "r-living"})
	data, _ := json.Marshal(answer)
	if name, _ := at(answer, "result.name").(string); !strings.HasPrefix(name, "Room of") || strings.Contains(string(data), "ada@") || strings.ContainsRune(string(data), '\u202e') {
		t.Errorf("%s", data)
	}
	if remark, _ := answer["remark"].(string); !strings.Contains(remark, "version 2.") {
		t.Error(remark)
	}
}

func TestAStrangerGetsNoPicture(t *testing.T) {
	i := start(t)
	i.publish()
	ada, eve := i.person("ada@example.org"), i.person("eve@example.org")
	house, _ := ada.create("house")
	other, _ := ada.create("house")
	own, _ := eve.create("house")
	for name, ai := range map[string]*ai{"a stranger": eve.connect(true, own), "a connection to another building": ada.connect(true, other)} {
		if a, problem := ai.call("show_building", map[string]any{"building_id": house}); !strings.Contains(problem, "E_NOT_FOUND") {
			t.Errorf("%s: %v %s", name, a, problem)
		}
	}
	bob := i.join(ada, house, "bob@example.org", "viewer")
	ai := bob.connect(false, house)
	shown(t, ai, map[string]any{"building_id": house})
	ada.post("/buildings/"+house+"/members/"+i.account("bob@example.org"), "action", "remove")
	if _, problem := ai.call("show_building", map[string]any{"building_id": house}); problem == "" {
		t.Error("a picture after the membership has ended")
	}
}

// Threat: a client that draws on and on keeps the processes from everybody else.
func TestPicturesAreLimited(t *testing.T) {
	i := start(t)
	i.publish()
	ada, bob := i.person("ada@example.org"), i.person("bob@example.org")
	house, _ := ada.create("house")
	theirs, _ := bob.create("house")
	first, second := ada.connect(false, house), ada.connect(false, house) // a second connection has no share of its own
	refused := ""
	for k := range 60 {
		ai := first
		if k%2 == 1 {
			ai = second
		}
		// a side that does not exist: it counts as well and takes no time to draw
		if _, problem := ai.call("show_building", map[string]any{"building_id": house, "from": "no side"}); strings.Contains(problem, "E_RATE") {
			refused = problem
			if k < 5 {
				t.Errorf("only %d pictures at once", k)
			}
			break
		}
	}
	if !strings.Contains(refused, "10 pictures a minute") {
		t.Errorf("no limit: %q", refused)
	}
	first.must("building_status", map[string]any{"building_id": house}) // everything else goes on
	shown(t, bob.connect(false, theirs), map[string]any{"building_id": theirs})
}
