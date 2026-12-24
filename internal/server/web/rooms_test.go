package web_test

import (
	"net/http"
	"strings"
	"testing"
)

// Somebody without an AI client gets from an empty building to the measuring sheet of two rooms.
func TestRoomByHand(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	home := ada.post("/buildings/new/empty", "name", "Mill house", "storeys", "1").Location
	form := home + "/rooms/new"
	if page := ada.get(home); !strings.Contains(page.Body, `href="`+form+`"`) {
		t.Error("the first steps do not lead to the form")
	}
	if page := ada.get(form); page.Status != http.StatusOK || !strings.Contains(page.Body, `name="width"`) || strings.Contains(page.Body, `name="beside"`) {
		t.Errorf("%d: the first room has nothing beside it", page.Status)
	}
	sizes := []string{"storey", "s-ground", "name", "Kitchen", "width", "400", "depth", "300", "height", "250", "outer", "30"}
	a := ada.post(form, append(sizes, "kind1", "window", "in1", "c", "width1", "120", "height1", "120", "sill1", "90")...)
	if a.Status != http.StatusSeeOther || a.Location != home+"/sheets?new=r-kitchen" {
		t.Fatalf("%d %s %s", a.Status, a.Location, a.Body)
	}
	if page := ada.get(a.Location); !strings.Contains(page.Body, `href="`+home+`/sheets/pdf?room=r-kitchen"`) {
		t.Error("the new room does not lead to its measuring sheet")
	}
	if pdf := ada.get(home + "/sheets/pdf?room=r-kitchen"); pdf.Status != http.StatusOK || !strings.HasPrefix(pdf.Body, "%PDF") {
		t.Errorf("sheet: %d", pdf.Status)
	}
	page := ada.get(form + "?storey=s-ground&beside=r-kitchen")
	if !strings.Contains(page.Body, `name="wall" value="2-3"`) || !strings.Contains(page.Body, "Wall A is the one towards Kitchen.") {
		t.Error("no wall to choose")
	}
	hall := []string{"storey", "s-ground", "beside", "r-kitchen", "wall", "2-3", "from", "start", "shift", "-20", "between", "12",
		"name", "Hall", "width", "200", "depth", "500", "height", "250", "outer", "30", "kind1", "door", "in1", "a", "width1", "90", "height1", "201"}
	if a := ada.post(form, hall...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page = ada.get(home)
	if !strings.Contains(page.Body, "2 rooms") || !strings.Contains(page.Body, "Room Hall added") {
		t.Error("the second room is missing")
	}
	// the same place again, and a length in metres
	if a := ada.post(form, hall...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "would lie over Hall") {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	sizes[5] = "4,2"
	if a := ada.post(form, sizes...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "4,2") {
		t.Errorf("%d %s", a.Status, a.Body)
	}
	if a := i.person("eve@example.org").get(form); a.Status != http.StatusNotFound {
		t.Errorf("a stranger: %d", a.Status)
	}
}
