package web_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestTheRadioMapInTheBrowser(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=house", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	if made.Status != http.StatusCreated {
		t.Fatalf("create: %d %.500s", made.Status, made.Body)
	}
	house := field(t, made, "building")
	eve := i.join(ada, house, "viewer@example.org", "viewer")
	stranger := i.person("stranger@example.org")
	path := "/buildings/" + house + "/radio"
	read := func(query string) (page, head string) {
		t.Helper()
		a := ada.get(path + query)
		m := regexp.MustCompile(`name="head" value="([^"]+)"`).FindStringSubmatch(a.Body)
		if a.Status != http.StatusOK || m == nil {
			t.Fatalf("%d %s", a.Status, a.Body)
		}
		return a.Body, m[1]
	}
	// Threat: somebody else's building.
	if a := stranger.get(path); a.Status != http.StatusNotFound {
		t.Errorf("stranger: %d", a.Status)
	}
	page, _ := read("")
	if !strings.Contains(page, "nothing can be computed") || strings.Contains(page, `class="big"`) || !strings.Contains(page, "No figures for this network") {
		t.Errorf("without a device: %s", page)
	}
	storeys := regexp.MustCompile(`(?s)<select name="storey">.*?</select>`).FindString(page)
	ids := regexp.MustCompile(`value="([^"]+)"`).FindAllStringSubmatch(storeys, -1)
	if len(ids) != 3 {
		t.Fatal(storeys)
	}
	bottom, top := ids[0][1], ids[2][1]
	place := func(page string) string {
		t.Helper()
		m := regexp.MustCompile(`(?s)data-place><option value="([^"]+)"`).FindStringSubmatch(page)
		if m == nil {
			t.Fatal("no place to choose")
		}
		return m[1]
	}
	query := "?band=wlan_5&storey=" + bottom
	page, head := read(query)
	device := []string{"head", head, "do", "device", "storey", bottom, "place", place(page), "type", "net:access_point", "name", "<i>Router</i>", "height", "100",
		"power.wlan_5", "17", "gain.wlan_5", "3", "power_is", "conducted", "source", "invented"}
	// Threat: a viewer or a stranger writes.
	if a := eve.post(path, device...); a.Status != http.StatusForbidden && a.Status != http.StatusNotFound {
		t.Errorf("viewer writes: %d", a.Status)
	}
	if a := stranger.post(path, device...); a.Status != http.StatusNotFound {
		t.Errorf("stranger writes: %d", a.Status)
	}
	if a := ada.post(path+query, device...); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	// Threat: a lost update from a page that was open before.
	if a := ada.post(path+query, device...); a.Status != http.StatusPreconditionFailed {
		t.Errorf("stale: %d", a.Status)
	}
	page, head = read(query)
	for _, want := range []string{"sends with 20 dBm", "&lt;i&gt;Router&lt;/i&gt;", "Have it measured on site", "url(#r-unknown)", "Without a value the map stays open", "is open because of it",
		`<clipPath id="r-room-0">`, `clip-path="url(#r-room-0)"`, "<th>not known</th>", "You can measure as soon as"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q", want)
		}
	}
	// where nearly nothing is known, the first sentence says so
	if first, _ := read("?band=wlan_5&storey=" + top); !regexp.MustCompile(`class="big">[^<]*good, [^<]*\d+ % not known<`).MatchString(first) {
		t.Errorf("%s", regexp.MustCompile(`class="big">[^<]*`).FindString(first))
	}
	if a := eve.get(path + query); a.Status != http.StatusOK || strings.Contains(a.Body, `method="post" action="`+path) || !strings.Contains(a.Body, "sends with 20 dBm") {
		t.Errorf("viewer: %d", a.Status)
	}
	// every wall gets a value; the floors take most
	losses := url.Values{"head": {head}, "do": {"losses"}, "range": {"5"}, "source": {"invented"}}
	for _, m := range regexp.MustCompile(`name="barrier" value="([^"]+)"><input type="hidden" name="had\.(\d+)"`).FindAllStringSubmatch(page, -1) {
		loss := "8"
		if strings.HasPrefix(m[1], "slab/") {
			loss = "35"
		}
		losses.Add("barrier", m[1])
		losses.Set("db."+m[2], loss)
	}
	if a := ada.postForm(path+query, losses); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	upstairs := "?band=wlan_5&storey=" + top
	page, head = read(upstairs)
	big := func(page string) string {
		m := regexp.MustCompile(`class="big">([^<]*)`).FindStringSubmatch(page)
		if m == nil {
			return ""
		}
		return m[1]
	}
	if !regexp.MustCompile(`about \d % good`).MatchString(big(page)) || !regexp.MustCompile(`probably no reception · ([89]\d|100|&gt; 99) %`).MatchString(page) {
		t.Errorf("one router for three storeys, at the top: %s %s", big(page), regexp.MustCompile(`(good|weak|reception|value) · [^<]*`).FindAllString(page, -1))
	}
	id := regexp.MustCompile(`<select name="same">.*?<option value="(n-[^"]+)"`).FindStringSubmatch(page)
	if id == nil {
		t.Fatal("no device to take the figures from")
	}
	if a := ada.post(path+upstairs, "head", head, "do", "device", "storey", top, "place", place(page), "type", "net:access_point", "height", "100", "same", id[1], "power_is", ""); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page, head = read(upstairs)
	if !regexp.MustCompile(`about ([3-9]\d|100|&gt; 99) % good`).MatchString(big(page)) {
		t.Error("a second device changes nothing:", big(page))
	}
	for what, values := range map[string][]string{
		"number":    {"do", "signal", "storey", top, "place", "1 1", "id", id[1], "band", "wlan_5", "signal", "loud", "height", "100"},
		"no number": {"do", "device", "storey", top, "place", "NaN NaN", "type", "net:access_point", "height", "100"},
		"endless":   {"do", "signal", "storey", top, "place", "1 +Inf", "id", id[1], "band", "wlan_5", "signal", "-60", "height", "100"},
		"place":     {"do", "device", "storey", top, "place", "here", "type", "net:access_point", "height", "100"},
		"planned":   {"do", "signal", "storey", top, "place", place(page), "id", id[1], "band", "wlan_5", "signal", "-60", "height", "100"},
		"wall":      {"do", "losses", "range", "5", "barrier", "wall/x", "db.0", "99", "source", "x"},
		"source":    {"do", "losses", "range", "5", "barrier", "wall/x", "db.0", "9"},
	} {
		if a := ada.post(path, append([]string{"head", head}, values...)...); a.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", what, a.Status)
		}
	}
	// built, it can be measured; the sign may be left out
	if a := ada.post("/buildings/"+house+"/planning", "head", head, "do", "built", "id", id[1]); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page, head = read(query)
	if a := ada.post(path+query, "head", head, "do", "signal", "storey", bottom, "place", place(page), "id", id[1], "band", "wlan_5", "signal", "41", "height", "100"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	if page, _ = read(query); !strings.Contains(page, "−41 dBm") || !strings.Contains(page, "1 measured signals") {
		t.Error("the measured signal is not there")
	}
	// the links of the table lead to the other storeys, and keep how somebody looks at them
	before, _ := read(query)
	kept, _ := read(query + "&now=1&raw=1&good=-60")
	link := regexp.MustCompile(`<td><a href="([^"]+)">`).FindStringSubmatch(kept)
	if link == nil {
		t.Fatal("no link to another storey")
	}
	next := ada.get(html.UnescapeString(link[1]))
	if next.Status != http.StatusOK || !strings.Contains(next.Body, `name="now" value="1" checked`) || strings.Contains(next.Body, `<option value="`+bottom+`" selected`) ||
		!strings.Contains(next.Body, `<option value="wlan_5" selected`) || !strings.Contains(html.UnescapeString(link[1]), "&raw=1") || !strings.Contains(next.Body, `name="good" value="−60"`) {
		t.Errorf("the link %s: %d", link[1], next.Status)
	}
	if !strings.Contains(kept, "from −60 dBm, your choice") || strings.Contains(before, "your choice") {
		t.Error("a limit of one's own is not in the legend")
	}
	if page := ada.get(path + query + "&good=x"); page.Status != http.StatusUnprocessableEntity {
		t.Errorf("a limit that is no number: %d", page.Status)
	}
}

// Somebody has a router and knows no loss of any wall.
func TestWhoHasOnlyARouterGetsAMap(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	made := ada.api("POST", "/buildings?name=house", archive(t, "terraced-house", nil), "Content-Type", "application/zip")
	path := "/buildings/" + field(t, made, "building") + "/radio"
	one := func(page, pattern string) string {
		t.Helper()
		m := regexp.MustCompile(pattern).FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no %s", pattern)
		}
		return m[1]
	}
	const head, place = `name="head" value="([^"]+)"`, `(?s)data-place><option value="([^"]+)"`
	page := ada.get(path).Body
	if !strings.Contains(page, `name="exists" value="1" checked`) {
		t.Error("the first step is not the router that is there")
	}
	storey := one(page, `<select name="storey"><option value="([^"]+)"`)
	if a := ada.post(path+"?band=wlan_5&storey="+storey, "head", one(page, head), "do", "device", "exists", "1", "storey", storey, "place", one(page, place), "type", "net:access_point", "height", "100",
		"power.wlan_5", "20", "power_is", "eirp", "source", "invented"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d %s", a.Status, a.Body)
	}
	page = ada.get(path + "?band=wlan_5").Body
	for _, want := range []string{"Measure at three places behind such a wall, then it goes on computing", `id="signals"`, `id="placesignal" open`, "More, without a value: ", `value="remove"`} {
		if !strings.Contains(page, want) {
			t.Errorf("not there: %s", want)
		}
	}
	if strings.Contains(page, `class="badge">planned`) || strings.Index(page, `id="signals"`) > strings.Index(page, `id="walls"`) {
		t.Error("the router is planned, or the walls come before the signals")
	}
}

// 34 access points on three storeys have to fit into the time and the memory of one request.
func TestTheRadioMapOfTheLargestExampleOpens(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	a := ada.api("POST", "/buildings?name=office", archive(t, "office", nil), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated {
		t.Fatalf("create: %d %.500s", a.Status, a.Body)
	}
	if page := ada.get("/buildings/" + field(t, a, "building") + "/radio"); page.Status != http.StatusOK || !strings.Contains(page.Body, "url(#r-weak)") {
		t.Fatalf("%d %.500s", page.Status, page.Body)
	} else {
		t.Log(len(page.Body), "bytes")
		if !strings.Contains(page.Body, "The values of its devices and walls are invented") {
			t.Error("nobody says that the values are invented")
		}
	}
	ada.post("/language", "language", "de")
	page := ada.get("/buildings/" + field(t, a, "building") + "/radio")
	if !strings.Contains(page.Body, "sind erfunden") || !strings.Contains(page.Body, "für dieses Beispiel erfunden") || strings.Contains(page.Body, "invented for this example") {
		t.Errorf("not in the language of the page: %d", page.Status)
	}
}
