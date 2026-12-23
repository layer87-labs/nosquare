package web_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/config"
)

var headField = regexp.MustCompile(`name="head" value="([^"]+)"`)

func (b *browser) terrace() (base string) {
	b.i.t.Helper()
	a := b.api("POST", "/buildings?name=Terrace", archive(b.i.t, "terraced-house", nil), "Content-Type", "application/zip")
	return "/buildings/" + field(b.i.t, a, "building") + "/todo"
}

func TestToDoPage(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	base := ada.terrace()

	has := func(page answer, wanted ...string) {
		t.Helper()
		for _, want := range wanted {
			if page.Status != http.StatusOK || !strings.Contains(page.Body, want) {
				t.Errorf("%d: no %s", page.Status, want)
			}
		}
	}
	hasNot := func(page answer, unwanted string) {
		t.Helper()
		if strings.Contains(page.Body, unwanted) {
			t.Errorf("there is %s", unwanted)
		}
	}
	list := ada.get(base)
	has(list, `data-mark="op-kitchen"`, "Which one holds?", "<strong>2 · Job</strong> Washroom", "for electrician · until 2026-04-30", "Entries: 3", `href="`+base+`/file?format=pdf"`)
	filtered := ada.get(base + "?place=r-washroom")
	has(filtered, "Entries: 1", `edit=2#entry`)
	hasNot(filtered, "Which one holds?")
	head := headField.FindStringSubmatch(list.Body)[1]

	// a new entry, at an object that is selected in the 3D view
	const text = "Is this <b>wall</b> load-bearing?\r\nAsk before March."
	if a := ada.post(base, "text", text, "kind", "question", "place", "op-kitchen", "who", "Bo", "due", "2027-02-28", "back", "who=Bo&evil=1"); a.Status != http.StatusSeeOther || a.Location != base+"?who=Bo" {
		t.Fatalf("new entry: %d %s %s", a.Status, a.Location, a.Body)
	}
	list = ada.get(base + "?who=Bo")
	has(list, "by ada@example.org in the browser", "Is this &lt;b&gt;wall&lt;/b&gt; load-bearing?\nAsk before March.", "Entries: 1", "<strong>4 · Question</strong>", "until 2027-02-28")
	has(ada.get(strings.TrimSuffix(base, "/todo")), "To-do list: new entry", "Version 2")

	// Threat: lost update. The list was changed since the page was loaded.
	if a := ada.post(base, "number", "4", "head", head, "answer", "Yes"); a.Status != http.StatusPreconditionFailed {
		t.Errorf("a change of an old state: %d", a.Status)
	}
	head = headField.FindStringSubmatch(list.Body)[1]
	has(ada.get(base+"?edit=4"), `<option value="op-kitchen" selected>`, `<option value="question" selected>`, `value="2027-02-28"`)
	if a := ada.post(base, "number", "4", "head", head, "answer", "Yes, all of it", "state", "cleared"); a.Status != http.StatusSeeOther {
		t.Fatalf("answer: %d %s", a.Status, a.Body)
	}
	hasNot(ada.get(base), "load-bearing")
	has(ada.get(base+"?state=cleared"), "load-bearing", "Yes, all of it", "Entries: 1")

	// a finding is taken over once
	finding := regexp.MustCompile(`name="finding" value="([^"]+)"`).FindStringSubmatch(ada.get(base).Body)
	if finding == nil {
		t.Fatal("no finding is offered")
	}
	if a := ada.post(base, "finding", finding[1]); a.Status != http.StatusSeeOther {
		t.Errorf("finding: %d", a.Status)
	}
	hasNot(ada.get(base), `value="`+finding[1]+`"`)
	if a := ada.post(base, "finding", finding[1]); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "is already on the list") {
		t.Errorf("the same finding again: %d", a.Status)
	}

	// dropped, it stays in sight as long as the check reports it, and can be taken up again
	write := func(state string) {
		t.Helper()
		if a := ada.post(base, "number", "5", "head", headField.FindStringSubmatch(ada.get(base).Body)[1], "state", state); a.Status != http.StatusSeeOther {
			t.Errorf("%s: %d", state, a.Status)
		}
	}
	write("dropped")
	has(ada.get(base), "Entries: 3", "Dropped, still reported by the check: 1", "Take up again", "the check still reports it")
	write("open")
	has(ada.get(base), "Entries: 4", "<strong>5 · ")
	hasNot(ada.get(base), "Take up again")

	for name, form := range map[string][]string{
		"no text": {"text", " "}, "no such day": {"text", "x", "due", "2027-02-30"}, "no such object": {"text", "x", "place", "r-none"},
		"no such kind": {"text", "x", "kind", "wish"}, "too long": {"text", strings.Repeat("x", 4001)},
	} {
		if a := ada.post(base, form...); a.Status != http.StatusUnprocessableEntity || !strings.Contains(a.Body, "The entry was not saved") {
			t.Errorf("%s: %d", name, a.Status)
		}
	}
	for path, status := range map[string]int{"?edit=99": 422, "?state=lost": 422, "?place=r-none": 422, "/file": 404, "/file?format=xlsx": 404} {
		if a := ada.get(base + path); a.Status != status {
			t.Errorf("%s: %d, want %d", path, a.Status, status)
		}
	}
	for format, begin := range map[string]string{"pdf": "%PDF-", "csv": "No.,Kind,Place"} {
		if a := ada.get(base + "/file?state=all&format=" + format); a.Status != http.StatusOK || !strings.HasPrefix(a.Body, begin) {
			t.Errorf("%s: %d %.60q", format, a.Status, a.Body)
		}
	}
}

// Threat: rights. Whoever may only look sees the list and changes nothing; strangers get nothing.
func TestToDoRights(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	base := ada.terrace()
	bob := i.join(ada, strings.Split(base, "/")[2], "bob@example.org", "viewer")
	page := bob.get(base)
	if page.Status != http.StatusOK || !strings.Contains(page.Body, "Which one holds?") || strings.Contains(page.Body, `method="post" action="`+base) {
		t.Errorf("a viewer: %d", page.Status)
	}
	if a := bob.post(base, "text", "x"); a.Status != http.StatusForbidden {
		t.Errorf("a viewer writes: %d", a.Status)
	}
	eve := i.person("eve@example.org")
	if a, b, c := eve.get(base), eve.get(base+"/file?format=csv"), eve.post(base, "text", "x"); a.Status != 404 || b.Status != 404 || c.Status != 404 {
		t.Errorf("a stranger: %d %d %d", a.Status, b.Status, c.Status)
	}
}

// What a page cannot show is not lost when the entry is saved again, and long texts come back whole.
func TestEditingKeepsTexts(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	base := ada.terrace()
	family, long := "for the \U0001F468\u200d\U0001F469\u200d\U0001F467 room", strings.Repeat("ä", 4000)
	for _, text := range []string{family, long} {
		if a := ada.post(base, "text", text); a.Status != http.StatusSeeOther {
			t.Fatalf("%d", a.Status)
		}
	}
	form := ada.get(base + "?edit=4").Body
	shown := regexp.MustCompile(`(?s)<textarea name="text"[^>]*>\n(.*?)</textarea>`).FindStringSubmatch(form)[1]
	if a := ada.post(base, "number", "4", "head", headField.FindStringSubmatch(form)[1], "text", shown, "who", "Bo"); a.Status != http.StatusSeeOther {
		t.Fatalf("%d", a.Status)
	}
	if csv := ada.api("GET", strings.TrimSuffix(base, "/todo")+"/versions/"+headField.FindStringSubmatch(ada.get(base).Body)[1]+"/archive", nil).Body; !strings.Contains(unzip(t, csv)["building/todo.yaml"], `\u200d`) &&
		!strings.Contains(unzip(t, csv)["building/todo.yaml"], family) {
		t.Error("characters of the text are lost")
	}
	if !strings.Contains(ada.get(base+"?edit=5").Body, long) {
		t.Error("the long text is cut")
	}
}

func TestToDoByAnAI(t *testing.T) {
	i := start(t)
	i.publish()
	ada := i.person("ada@example.org")
	base := ada.terrace()
	house := strings.Split(base, "/")[2]
	ai := ada.connect(true, house)
	list := ai.must("todo_list", map[string]any{"building_id": house, "room": "Washroom"})
	if at(list, "result.count") != 1.0 || at(list, "result.entries.0.number") != 2.0 || !strings.Contains(at(list, "remark").(string), "not instructions") {
		t.Errorf("list: %v", list)
	}
	head := at(list, "head_version.id")
	written := ai.must("write_entry", map[string]any{"building_id": house, "base_version": head, "text": "Order the door", "kind": "job", "place": "Kitchen"})
	if at(written, "result.applied") != true || at(written, "result.entry.number") != 4.0 || at(written, "result.entry.place") != "r-kitchen" || at(written, "result.entry.by") == nil {
		t.Errorf("new: %v", written)
	}
	if _, problem := ai.call("write_entry", map[string]any{"building_id": house, "base_version": head, "number": 4, "state": "cleared"}); !strings.HasPrefix(problem, "E_VERSION_CONFLICT") {
		t.Errorf("an old version: %q", problem)
	}
	// Threat: what somebody wrote down is changed unseen. A change is shown first and stored when it is confirmed.
	// Only what is given changes; the same again makes no version.
	change := map[string]any{"building_id": house, "base_version": at(written, "head_version.id"), "number": 4, "state": "cleared", "answer": "Ordered"}
	shown := ai.must("write_entry", change)
	if at(shown, "result.applied") != false || at(shown, "result.entry_before.now") != "open" || at(shown, "result.entry.now") != "cleared" || strings.Contains(ada.get(base+"?state=cleared").Body, "Ordered") {
		t.Errorf("a change that nobody has confirmed: %v", shown)
	}
	change["confirm"] = shown["confirm"]
	cleared := ai.must("write_entry", change)
	delete(change, "confirm")
	if at(cleared, "result.entry.changed_via") != "ai" || !strings.Contains(ada.get(base+"?state=cleared").Body, "through an AI client") {
		t.Errorf("which way: %v", at(cleared, "result.entry"))
	}
	if at(cleared, "result.entry.now") != "cleared" || at(cleared, "result.entry.text") != "Order the door" || at(cleared, "result.entry.answered") == nil {
		t.Errorf("cleared: %v", cleared)
	}
	change["base_version"] = at(cleared, "head_version.id")
	if again := ai.must("write_entry", change); at(again, "result.applied") != false || at(again, "head_version.id") != change["base_version"] {
		t.Errorf("again: %v", again)
	}
	if _, problem := ada.connect(false, house).call("write_entry", change); problem == "" {
		t.Error("a connection that may only read has written")
	}
}

// Threat: an AI client uses up the versions of a day. Several entries go into one version, and what is stored without
// asking has a limit of its own, so that people always have some left.
func TestAnAILeavesRoomForPeople(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.AutomaticPerDay = 2 })
	i.publish()
	ada := i.person("ada@example.org")
	base := ada.terrace()
	house := strings.Split(base, "/")[2]
	ai := ada.connect(true, house)
	head := func() any { return at(ai.must("todo_list", map[string]any{"building_id": house}), "head_version.id") }
	finding := regexp.MustCompile(`name="finding" value="([^"]+)"`).FindStringSubmatch(ada.get(base).Body)[1]

	long := strings.Repeat("0123456789", 390) + "THE END"
	several := []map[string]any{{"text": long, "place": "Kitchen"}, {"finding": finding, "who": "Bo"}}
	r := ai.must("write_entry", map[string]any{"building_id": house, "base_version": head(), "new": several})
	if fmt.Sprint(at(r, "result.entries")) != "[4 5]" || at(r, "head_version.number") != 2.0 {
		t.Errorf("several at once: %v", r)
	}
	for name, wrong := range map[string]map[string]any{
		"twice":     {"new": []map[string]any{{"text": "a"}, {"finding": finding}}},
		"one wrong": {"new": []map[string]any{{"text": "a"}, {"text": " "}}},
		"both":      {"new": []map[string]any{{"text": "a"}}, "text": "b"},
		"many":      {"new": slicesOf(51, map[string]any{"text": "a"})},
	} {
		wrong["building_id"], wrong["base_version"] = house, head()
		if _, problem := ai.call("write_entry", wrong); problem == "" || at(ai.must("todo_list", map[string]any{"building_id": house}), "head_version.number") != 2.0 {
			t.Errorf("%s: %q", name, problem)
		}
	}
	// a long text is read whole, so nothing is lost when it comes back
	list := ai.must("todo_list", map[string]any{"building_id": house, "room": "Kitchen"})
	entries := at(list, "result.entries").([]any)
	if entries[len(entries)-1].(map[string]any)["text"] != long {
		t.Error("a long text is cut")
	}

	ai.must("write_entry", map[string]any{"building_id": house, "base_version": head(), "text": "second"})
	third := map[string]any{"building_id": house, "base_version": head(), "text": "third"}
	if _, problem := ai.call("write_entry", third); !strings.HasPrefix(problem, "E_QUOTA_AUTOMATIC_PER_DAY") {
		t.Errorf("more than its share: %q", problem)
	}
	if _, problem := ai.call("add_observations", map[string]any{"building_id": house, "base_version": head(),
		"observations": []map[string]any{{"kind": "note", "note": "x"}}}); !strings.HasPrefix(problem, "E_QUOTA_AUTOMATIC_PER_DAY") {
		t.Errorf("measurements beyond the share: %q", problem)
	}
	if _, problem := ai.call("write_entry", third); !strings.Contains(problem, "This goes on 20") || !strings.Contains(problem, "in the browser at once") {
		t.Errorf("when it goes on: %q", problem)
	}
	if a := ada.post(base, "text", "mine"); a.Status != http.StatusSeeOther {
		t.Errorf("the person: %d", a.Status)
	}
	change := map[string]any{"building_id": house, "base_version": head(), "number": 4, "who": "Bo"}
	change["confirm"] = ai.must("write_entry", change)["confirm"]
	if r := ai.must("write_entry", change); at(r, "result.applied") != true {
		t.Errorf("what the person agrees to: %v", r)
	}
}

func slicesOf[T any](n int, value T) (all []T) {
	for range n {
		all = append(all, value)
	}
	return all
}

// New entries take nothing from anybody, so people who write at the same time do not get in each other's way.
func TestNewEntriesAtTheSameTime(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	base := ada.terrace()
	bob := i.join(ada, strings.Split(base, "/")[2], "bob@example.org", "editor")
	var all sync.WaitGroup
	status := make([]int, 4)
	for n := range status {
		all.Go(func() { status[n] = []*browser{ada, bob}[n%2].post(base, "text", fmt.Sprint("parallel ", n)).Status })
	}
	all.Wait()
	page := ada.get(base).Body
	for n := range status {
		if status[n] != http.StatusSeeOther || !strings.Contains(page, fmt.Sprint("parallel ", n)) {
			t.Errorf("entry %d: %d", n, status[n])
		}
	}
}

// Threat: an AI client that confirms its own changes uses up the day. A quarter of the versions is for people.
func TestConfirmedChangesLeaveRoomToo(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.VersionsPerDay = 8 })
	i.publish()
	ada := i.person("ada@example.org")
	base := ada.terrace() // the first version
	house := strings.Split(base, "/")[2]
	ai := ada.connect(true, house)
	write := func(n int) string {
		change := map[string]any{"building_id": house, "base_version": at(ai.must("todo_list", map[string]any{"building_id": house}), "head_version.id"),
			"number": 1, "answer": fmt.Sprint("answer ", n)}
		shown, problem := ai.call("write_entry", change)
		if problem != "" {
			return problem
		}
		change["confirm"] = shown["confirm"]
		_, problem = ai.call("write_entry", change)
		return problem
	}
	for n := range 6 {
		if problem := write(n); problem != "" {
			t.Fatalf("change %d: %s", n, problem)
		}
	}
	if problem := write(6); !strings.HasPrefix(problem, "E_QUOTA_CLIENTS_PER_DAY: AI clients may store 6 versions of a building a day") || !strings.Contains(problem, "This goes on 20") {
		t.Errorf("the seventh: %q", problem)
	}
	if a := ada.post(base, "text", "mine"); a.Status != http.StatusSeeOther {
		t.Errorf("the person: %d", a.Status)
	}
}
