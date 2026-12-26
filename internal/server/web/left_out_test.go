package web_test

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/survey/program"
)

// A new U-value takes the place of the old one together with the insulation that was named beside it. The form has that
// insulation filled in, so it is lost only when somebody empties the fields.
func TestInsulationIsNotLostWithANewUValue(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house := field(t, ada.api("POST", "/buildings?name=row", archive(t, "terraced-house", nil), "Content-Type", "application/zip"), "building")
	path := "/buildings/" + house + "/heat"
	head := ""
	read := func(query string) string {
		t.Helper()
		a := ada.get(path + query)
		if a.Status != http.StatusOK {
			t.Fatalf("%s: %d %.300s", query, a.Status, a.Body)
		}
		if m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body); m != nil {
			head = m[1]
		}
		return html.UnescapeString(a.Body)
	}
	send := func(form url.Values) string {
		t.Helper()
		form.Set("head", head)
		a := ada.postForm(path, form)
		if a.Status != http.StatusSeeOther {
			t.Fatalf("%v: %d %.300s", form, a.Status, a.Body)
		}
		return strings.TrimPrefix(a.Header.Get("Location"), path)
	}
	rooms := url.Values{"do": {"rooms"}}
	for _, m := range regexp.MustCompile(`name="room" value="([^"]+)"`).FindAllStringSubmatch(read(""), -1) {
		rooms.Add("room", m[1])
	}
	read(send(rooms))
	const wall, other = "wall/A/outside", "wall/C/outside"
	part := func(id string) string { return read("?part=" + url.QueryEscape(id)) }
	value := func(id string, more ...string) url.Values {
		form := url.Values{"do": {"value"}, "part": {id}, "u": {"1.4"}}
		for k := 0; k < len(more); k += 2 {
			form.Set(more[k], more[k+1])
		}
		return form
	}
	const kept = "10 cm are recorded so far. They count in addition to the new U-value."
	if page := part(wall); strings.Contains(page, "recorded so far") {
		t.Error("insulation that nobody named")
	}
	send(value(wall, "thickness", "10", "conductivity", "0.035"))
	page := part(wall)
	for _, want := range []string{kept, "They go to the other parts you tick as well."} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	for _, want := range []string{`name="thickness" value="10"`, `name="conductivity" value="0.035"`} {
		if !strings.Contains(page, want) {
			t.Errorf("not filled in: %s", want)
		}
	}
	if page = part(other); !strings.Contains(page, "so far with 10 cm of insulation added later") || strings.Contains(page, kept) || !strings.Contains(page, `name="thickness" value=""`) {
		t.Error("the other wall has insulation of its own, or does not name that of the first")
	}
	// what the form had is sent with the new value, and stays
	part(wall)
	send(value(wall, "u", "1.2", "thickness", "10", "conductivity", "0.035"))
	if page = part(wall); !strings.Contains(page, kept) {
		t.Error("the insulation is gone")
	}
	send(value(wall, "u", "0.24"))
	if page = part(wall); strings.Contains(page, "recorded so far") {
		t.Error("emptied, and it is there still")
	}
}

// A step at a door that comes back on a sheet and that an assumption holds back is not stored without a word.
func TestAHeightThatAnAssumptionHolds(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	house := field(t, ada.api("POST", "/buildings?name=row", archive(t, "terraced-house", nil), "Content-Type", "application/zip"), "building")
	base := "/buildings/" + house
	sheet := ada.pdf(base + "/sheets/pdf?everything=on")
	const step = "transfer|p-bath-door-j1|p-bath-door-j3"
	filled := program.Fill(t, sheet, map[string]string{step: "-42"})
	preview := ada.upload(base+"/sheets", filled, "date", "2026-12-22", "by", "Bob")
	page := html.UnescapeString(preview.Body)
	for _, want := range []string{"Held by an assumption", `name="follow" value="` + step + `"`, "Move the whole floor: Bathroom", "The model would only show -"} {
		if preview.Status != http.StatusOK || !strings.Contains(page, want) {
			t.Errorf("preview: %d, %q is missing", preview.Status, want)
		}
	}
	form := hiddenFields(preview.Body)
	if strings.Contains(page, `name="take" value="`+step+`"`) {
		form = append(form, "take", step)
	}
	if a := ada.post(base+"/sheets/values", append(form, "follow", step)...); a.Location != base {
		t.Fatalf("store: %d %.300s", a.Status, a.Body)
	}
	ai := ada.connect(false, house)
	room := ai.must("read_model", map[string]any{"building_id": house, "part": "object", "id": "r-bath"})
	if !strings.Contains(fmt.Sprint(room), "its height was entered") {
		t.Errorf("the floor does not follow: %.500s", fmt.Sprint(room))
	}
}
