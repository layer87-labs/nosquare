package web_test

import (
	"bytes"
	"encoding/json"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// flat is a building of one room, made in the browser as somebody does who rents a room.
func (b *browser) flat(t *testing.T) string {
	t.Helper()
	made := b.post("/buildings/new/empty", "name", "Flat", "lang", "en")
	id := strings.TrimPrefix(made.Location, "/buildings/")
	if r := b.post("/buildings/"+id+"/rooms/new", "storey", "s-ground", "name", "Zimmer", "width", "420", "depth", "350", "height", "250",
		"outer", "30", "kind1", "door", "in1", "a", "width1", "90", "height1", "200"); r.Status != 303 {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	return id
}

func bedAt(x float64, more ...string) map[string]any {
	piece := map[string]any{"template": "bed", "x": x, "y": 2460, "turn": 180, "sizes": map[string]any{"width": "140cm", "depth": "208cm", "height": "90cm"}}
	for i := 0; i+1 < len(more); i += 2 {
		piece[more[i]] = more[i+1]
	}
	return piece
}

// Whoever may read may try, and a try leaves nothing behind. Only one who may write can store it, after a yes, and undo it.
func TestTryingFurnitureStoresNothing(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house := ada.flat(t)
	reading, writing := ada.connect(false, house), ada.connect(true, house)
	head := func() any {
		return at(reading.must("read_model", map[string]any{"building_id": house, "part": "overview"}), "head_version.id")
	}
	before := head()
	args := map[string]any{"building_id": house, "pieces": []any{bedAt(700)}}
	tried := reading.must("try_arrangement", args)
	if at(tried, "result.tried") != true || at(tried, "result.room.pieces.0.x") != 700.0 {
		t.Errorf("%v", tried)
	}
	if now := reading.must("try_arrangement", map[string]any{"building_id": house}); len(at(now, "result.room.pieces").([]any)) != 0 || head() != before {
		t.Errorf("something was stored: %v", now)
	}

	store := map[string]any{"building_id": house, "base_version": before, "operations": []any{map[string]any{"op": "arrange", "arrange": map[string]any{"pieces": args["pieces"]}}}}
	if _, problem := reading.call("edit_model", store); problem == "" {
		t.Error("a connection that may only read stores an arrangement")
	}
	preview := writing.must("edit_model", store)
	if at(preview, "result.applied") != false || head() != before {
		t.Errorf("stored without a yes: %v", preview)
	}
	store["confirm"] = preview["confirm"]
	other := map[string]any{"building_id": house, "base_version": before, "confirm": preview["confirm"],
		"operations": []any{map[string]any{"op": "arrange", "arrange": map[string]any{"pieces": []any{bedAt(900)}}}}}
	if _, problem := writing.call("edit_model", other); !strings.Contains(problem, "E_CONFIRM") {
		t.Errorf("the yes to one arrangement stores another: %s", problem)
	}
	writing.must("edit_model", store)
	if now := reading.must("try_arrangement", map[string]any{"building_id": house}); at(now, "result.room.pieces.0.id") != "e-bed-1" || head() == before {
		t.Errorf("not stored: %v", now)
	}
	delete(store, "confirm")
	if _, problem := writing.call("edit_model", store); !strings.Contains(problem, "E_VERSION_CONFLICT") {
		t.Errorf("stored on top of a version that nobody has read: %s", problem)
	}
}

func TestAStrangerCannotTryFurniture(t *testing.T) {
	i := start(t)
	i.publish()
	ada, eve := i.person("ada@example.org"), i.person("eve@example.org")
	house, own := ada.flat(t), eve.flat(t)
	for _, ai := range []*ai{eve.connect(false, own), eve.connect(true, own)} {
		a, problem := ai.call("try_arrangement", map[string]any{"building_id": house, "pieces": []any{bedAt(700)}})
		if !strings.Contains(problem, "E_NOT_FOUND") || strings.Contains(problem, "Zimmer") {
			t.Errorf("%v %s", a, problem)
		}
	}
}

// A name is a text of a stranger: hidden characters do not reach the model, and a long one does not fill its context.
func TestNamesOfFurnitureAreHarmless(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house := ada.flat(t)
	name := "Bed\u202e\u200b\U000e0041\u3164\ufe01\U000e0101 ❤\ufe0f <script>alert(1)</script>\n" + strings.Repeat("x", 5000)
	a, problem := ada.connect(false, house).call("try_arrangement", map[string]any{"building_id": house, "pieces": []any{bedAt(700, "name", name), bedAt(700, "name", name)}})
	data, _ := json.Marshal(a)
	if strings.ContainsAny(string(data)+problem, "\u202e\u200b\U000e0041\u3164\ufe01\ufe0f\U000e0101") || len(data)+len(problem) > 40000 {
		t.Errorf("%d bytes: %.300s %.300s", len(data), data, problem)
	}
}

// The answer has pictures that a client can show, and the text of the answer for one that reads no structured content.
func TestTheAnswerHasAPicture(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house := ada.flat(t)
	ai := ada.connect(false, house)
	for kind, want := range map[string]int{"": 2, "view": 1, "plan": 1, "none": 0} {
		args := map[string]any{"building_id": house, "pieces": []any{bedAt(700, "name", "<img src=x onerror=alert(1)>")}}
		if kind != "" {
			args["picture"] = kind
		}
		result, err := ai.CallTool(t.Context(), &mcp.CallToolParams{Name: "try_arrangement", Arguments: args})
		if err != nil || result.IsError {
			t.Fatalf("%q: %v %v", kind, err, result)
		}
		pictures := 0
		for _, content := range result.Content[1:] {
			img := content.(*mcp.ImageContent)
			if _, err := png.Decode(bytes.NewReader(img.Data)); err != nil || img.MIMEType != "image/png" {
				t.Errorf("%q: %s %v", kind, img.MIMEType, err)
			}
			pictures++
		}
		var text map[string]any
		if err := json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &text); err != nil || at(text, "result.tried") != true || result.StructuredContent == nil {
			t.Errorf("%q: %v %v", kind, err, text)
		}
		if pictures != want {
			t.Errorf("%q: %d pictures, want %d", kind, pictures, want)
		}
	}
	if _, problem := ai.call("try_arrangement", map[string]any{"building_id": house, "picture": "film"}); !strings.Contains(problem, "picture is both") {
		t.Error(problem)
	}
}

// Who has one room is asked nothing about a house, and reads that the AI can move furniture.
func TestABuildingOfOneRoom(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house := ada.flat(t)
	sheets := ada.get("/buildings/" + house + "/sheets").Body
	for text, want := range map[string]bool{`<details class="whole"><summary>Measuring sheet for outside`: true, "Only certain rooms": false} {
		if strings.Contains(sheets, text) != want {
			t.Errorf("with one room %q: %v", text, !want)
		}
	}
	if page := ada.get("/buildings/" + house).Body; !strings.Contains(page, "It can also try furniture.") {
		t.Error("nobody says that furniture can be tried")
	}
	large, _ := ada.create("detached-house")
	if sheets := ada.get("/buildings/" + large + "/sheets").Body; !strings.Contains(sheets, "Only certain rooms") || !strings.Contains(sheets, "<h2>Measuring sheet for outside") {
		t.Error("a house has lost its choice of rooms or its sheet for outside")
	}
}

// A thickness that the form suggests and nobody has changed is assumed. One that somebody has typed is what they say.
func TestTheThicknessNobodyHasMeasured(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	for outer, want := range map[string]string{"30": "assumption", "36": "statement"} {
		made := ada.post("/buildings/new/empty", "name", "Flat", "lang", "en")
		id := strings.TrimPrefix(made.Location, "/buildings/")
		if r := ada.post("/buildings/"+id+"/rooms/new", "storey", "s-ground", "name", "Zimmer", "width", "420", "depth", "350", "height", "250", "outer", outer); r.Status != 303 {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		found := map[string]int{}
		version := field(t, ada.api("GET", "/buildings/"+id, nil), "head")
		for path, data := range unzip(t, ada.api("GET", "/buildings/"+id+"/versions/"+version+"/archive", nil).Body) {
			if !strings.Contains(path, "observations/") {
				continue
			}
			for line := range strings.Lines(data) {
				var o struct{ At, Source string }
				if err := json.Unmarshal([]byte(line), &o); err != nil {
					t.Fatal(err)
				}
				if strings.HasPrefix(o.At, "p-ground-x") {
					found[o.Source]++
				} else if strings.HasPrefix(o.At, "p-zimmer-") && o.Source != "statement" {
					t.Errorf("a size that somebody has typed: %s", line)
				}
			}
		}
		if len(found) != 1 || found[want] != 4 {
			t.Errorf("%s cm: %v, want 4 times %s", outer, found, want)
		}
	}
}
