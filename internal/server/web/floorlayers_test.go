package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func floorForm(head, do string, rows [][9]string, more ...string) url.Values {
	v := layersForm(head, do, rows, "room", "r-living", "part", "floor")
	v.Del("roof")
	for i := 0; i < len(more); i += 2 {
		v.Add(more[i], more[i+1])
	}
	return v
}

// Somebody finds the floor of a room, enters what it is made of, and does the same for the room beside it.
func TestFloorLayersByHand(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	id := field(t, ada.api("POST", "/buildings?name=House", archive(t, "detached-house", nil), "Content-Type", "application/zip"), "building")
	path := "/buildings/" + id + "/floors"
	if page := ada.get("/buildings/" + id); !strings.Contains(page.Body, `href="`+path+`"`) {
		t.Error("the building does not lead to the floors")
	}
	if page := ada.get(path); !strings.Contains(page.Body, "?room=r-living&amp;part=floor") || !strings.Contains(page.Body, "layers: 3") || !strings.Contains(page.Body, "nothing entered") {
		t.Fatalf("%s", page.Body)
	}
	page := ada.get(path + "?room=r-living&part=floor")
	head := hiddenField(t, page, "head")
	for _, want := range []string{"Floor: Living room", `id="layer-0"><fieldset><legend>1 · Floor covering`, "neither damp nor sound nor load", `value="r-kitchen"`} {
		if !strings.Contains(page.Body, want) {
			t.Errorf("%q is missing in %s", want, page.Body)
		}
	}
	rows := [][9]string{{"finish", "finish", "Oak", "15", "plan"}, {"", "joists", "Spruce", "200", "survey", "Mineral wool", "80", "700", "survey"}, {}}
	// Threat: a button of a row stores something, or a wrong value is stored.
	if a := ada.postForm(path, floorForm(head, "up:1", rows)); a.Status != http.StatusOK || !strings.Contains(a.Body, `id="layer-0"><fieldset><legend>1 · Beams`) {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	if a := ada.postForm(path, floorForm(head, "save", [][9]string{{"", "", "Oak <b>", "15", "plan"}})); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "Oak &lt;b&gt;") {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	if n := i.count(`select count(*) from versions`); n != 1 {
		t.Fatalf("%d versions", n)
	}
	// Threat: somebody who may only read changes a floor.
	vic := i.join(ada, id, "viewer@example.org", "viewer")
	if a := vic.postForm(path, floorForm(head, "save", rows)); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("%d", a.Status)
	}
	if a := ada.postForm(path, floorForm(head, "save", rows, "also", "r-kitchen")); a.Status != http.StatusSeeOther || !strings.HasPrefix(a.Location, path+"?") {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page = vic.get(path + "?room=r-kitchen&part=floor"); !strings.Contains(page.Body, "Spruce, between them Mineral wool, 80 mm wide") || !strings.Contains(page.Body, "200\u00a0mm (told)") || strings.Contains(page.Body, "<form method=\"post\" action=\""+path) {
		t.Errorf("%s", page.Body)
	}
	if page = ada.get(path + "?room=r-living&part=floor"); !strings.Contains(page.Body, `value="Mineral wool"`) || strings.Contains(page.Body, "layer-2") {
		t.Errorf("%s", page.Body)
	}
	if a := ada.postForm(path, floorForm(head, "save", rows)); a.Status != http.StatusPreconditionFailed {
		t.Errorf("an old page was stored: %d", a.Status)
	}
	client := ada.connect(true, id)
	heated := map[string]any{"building_id": id, "base_version": hiddenField(t, page, "head"), "rooms": []any{map[string]any{"rooms": []string{"r-study"}, "heated": true}}, "temperatures": map[string]any{"inside": 20, "ground": 10}}
	heated["confirm"] = client.must("write_heat", heated)["confirm"]
	client.must("write_heat", heated)
	heat := ada.get("/buildings/" + id + "/heat?part=floor%2Fground")
	for _, want := range []string{"the one that carries the floor or ceiling is not among them", `href="` + path + `?part=floor&amp;room=r-study"`, "<p>Insulate on top of the floor, in the room</p>", "Between the beams"} {
		if !strings.Contains(heat.Body, want) {
			t.Errorf("%q is missing in %s", want, heat.Body)
		}
	}
	if a := ada.get(path + "?room=r-nobody&part=floor"); a.Status == http.StatusOK {
		t.Error("there is no such room")
	}
}
